package cli

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/catalog"
	"github.com/descoped/dkcp/cmd/dkcp/internal/composed"
	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/cmd/dkcp/internal/terms"
	"github.com/descoped/dkcp/cmd/dkcp/internal/truststate"
	"github.com/descoped/dkcp/cmd/dkcp/internal/usage"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/trust"
)

// defaultManifest is the manifest served when none is named, as in the
// reference server.
const defaultManifest = "knowledge.yaml"

// maxTokenFileBytes bounds the read of a bearer token file.
const maxTokenFileBytes = 8 << 10

// usageBusyTimeout is how long the usage log may wait for another process's
// lock on its database. It is short because a client waits for the server to
// start.
const usageBusyTimeout = time.Second

// openCatalog opens the manifest at path as the catalog the server reads. A
// test puts another catalog in.
var openCatalog = func(ctx context.Context, path string, opts catalog.Options) (mcpserver.Catalog, error) {
	c, err := catalog.Open(ctx, path, opts)
	if err != nil {
		// Not c: a nil *catalog.Catalog in the interface would not be nil.
		return nil, err
	}
	return c, nil
}

// serveContext returns the context that ends the server: it is cancelled
// by an interrupt or a termination signal. On Windows only the interrupt
// (Ctrl+C) is ever delivered; SIGTERM exists there as a name and nothing
// sends it. A test replaces it.
var serveContext = func() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// listFlag is a flag that may be given more than once.
type listFlag []string

// String implements flag.Value.
func (l *listFlag) String() string { return strings.Join(*l, ",") }

// Set implements flag.Value.
func (l *listFlag) Set(v string) error {
	*l = append(*l, v)
	return nil
}

func mcpCommand() *Command {
	return &Command{
		Name:    "mcp",
		Summary: "Serve a manifest's units to MCP clients, over stdio or HTTP.",
		Usage:   "[flags] [knowledge.yaml]",
		Run:     runMCP,
	}
}

func runMCP(app *App, fs *flag.FlagSet, args []string) int {
	var (
		manifest    = fs.String("manifest", "", "path of the manifest to serve (default \""+defaultManifest+"\")")
		rootDir     = fs.String("root", "", "the directory that holds the manifest and the manifests it includes (default: the directory of the manifest). An include outside it is refused")
		federation  = fs.String("federation-scope", query.FederationLocal, "the `scope` local or declared: the units of the manifest alone, or also those of the manifests it declares, from their local mirrors. Nothing is fetched. A unit of a mirror is served only when its file has the content_hash it declares")
		transport   = fs.String("transport", "stdio", "transport: stdio or http")
		listen      = fs.String("listen", "", "address of the HTTP transport, host:port (default \""+mcpserver.DefaultListen+"\")")
		port        = fs.Int("port", 0, "port of the HTTP transport on 127.0.0.1; short for --listen 127.0.0.1:<port>")
		agentOnly   = fs.Bool("agent-only", false, "hide every unit whose audience does not include agent, on every path")
		sensitivity = fs.String("sensitivity-max", "", "hide every unit above this sensitivity: public, internal, confidential or restricted; a unit that declares none is hidden")
		trusted     = fs.Bool("require-trusted", false, "refuse a manifest whose trust tier is not trusted")
		noDeprec    = fs.Bool("no-deprecated", false, "hide deprecated units on every path")
		maxBytes    = fs.Int64("max-content-bytes", mcpserver.DefaultMaxContentBytes, "largest unit content returned, in bytes")
		callTimeout = fs.Duration("call-timeout", mcpserver.DefaultCallTimeout, "longest time one request may take")
		attestation = fs.Bool("accept-attestation", false, "serve access: restricted units to a client that sends any attestation argument; the value is not verified, so this is a protocol step and not access control")
		tokenEnv    = fs.String("bearer-token-env", "", "name of the environment variable that holds the bearer token of the HTTP transport")
		tokenFile   = fs.String("bearer-token-file", "", "path of the file that holds the bearer token of the HTTP transport. Keep it readable by its owner only: on Unix the command warns when it is not; on Windows it cannot tell, so protect the file with an ACL")
		allowlist   = fs.String("allowlist", "", "path of your allowlist of signing keys (default ~/.kcp/"+trust.AllowlistFileName+", if it exists). A file named here must exist")
		origin      = fs.String("origin", "", "where the manifest comes from, such as github.com/Acme/lib; the scopes of the allowlist are compared with it (default: the remote named origin in the checkout's .git/config, which counts as weaker evidence)")
		derived     = fs.Bool("allow-derived-origin", false, "let an origin read from the checkout satisfy a scope for the tier trusted; whoever made the directory controls that value")
		scorer      = fs.String("scorer", terms.ScorerAuto, "how search terms are matched: "+query.ScorerGuarded+" matches short words as whole words, "+query.ScorerBaseline+" is the text of the specification, "+terms.ScorerAuto+" uses guarded for a question and baseline for explicit terms. The scorer "+query.ScorerHybrid+" of \"dkcp query\" is not offered here: it sends each question to a provider")
		rollback    = fs.Bool("rollback-check", false, "refuse a signed manifest that is older than one accepted before from the same origin and key, and remember this one in ~/.kcp/"+truststate.FileName+" (default: on when $"+truststate.EnvPath+" is set, which also names the file). It is not made for the manifests of --federation-scope declared: they are at most known (rollback_not_checked), so --require-trusted serves none of them. See dkcp render --help")
		usageLog    = fs.Bool("usage-log", false, "record searches and units read in the local usage database that dkcp stats reads (default: on when $"+usage.EnvPath+" is set, which also names the file; else ~/.kcp/usage.db)")
		usageText   = fs.Bool("usage-log-text", false, "store the text of each search in the usage database, not a keyed hash of it")
		approved    listFlag
		respected   listFlag
		origins     listFlag
		hosts       listFlag
	)
	fs.Var(&approved, "approved-unit", "the `id` of a unit that a person approved for the clients of this server; may be repeated. The content of any other unit that needs an approval is refused")
	fs.Var(&respected, "respects-restriction", "the `name` of a processing restriction that the environment of the clients respects, such as no-external-llm; may be repeated. The content of a unit with any other restriction is refused, except for no-ai-training, which does not limit reading")
	fs.Var(&origins, "allow-origin", "an Origin the HTTP transport accepts, scheme://host[:port]; may be repeated. Every other Origin is refused")
	fs.Var(&hosts, "allow-host", "a Host the HTTP transport accepts besides the loopback names, host[:port]; may be repeated")

	// The reference server takes the manifest as a positional argument
	// before or after the flags.
	positional, exit, stopped := app.parseInterleaved(fs, args)
	if stopped {
		return exit
	}
	fail := func(r *refusal) int { return app.fail("mcp", false, r) }
	usageError := func(format string, a ...any) int { return fail(refuse(ExitUsage, CodeUsage, format, a...)) }
	path := defaultManifest
	switch {
	case len(positional) > 1:
		return usageError("one manifest at most, got %d", len(positional))
	case len(positional) == 1 && *manifest != "":
		return usageError("the manifest is given twice: as an argument and with --manifest")
	case len(positional) == 1:
		path = positional[0]
	case *manifest != "":
		path = *manifest
	}

	cfg := mcpserver.Config{
		Version:         app.Version,
		AgentOnly:       *agentOnly,
		SensitivityMax:  *sensitivity,
		RequireTrusted:  *trusted,
		NoDeprecated:    *noDeprec,
		MaxContentBytes: *maxBytes,
		CallTimeout:     *callTimeout,

		ApprovedUnits:         approved,
		RespectedRestrictions: respected,
		// The protocol stream owns standard output; the log goes to
		// standard error.
		Logger: slog.New(slog.NewTextHandler(app.errText(), &slog.HandlerOptions{Level: slog.LevelWarn})),
	}
	if *attestation {
		cfg.Credential = mcpserver.CredentialPresented
	}
	if *maxBytes <= 0 {
		return usageError("--max-content-bytes must be above zero")
	}
	if *callTimeout <= 0 {
		return usageError("--call-timeout must be above zero")
	}
	given := setFlags(fs)
	// An empty value is most likely a variable that is not set. Reading it as
	// "not given" would trust something else than the operator asked for.
	for _, name := range []string{"allowlist", "origin", "root", "manifest", "sensitivity-max", "federation-scope", "bearer-token-env", "bearer-token-file"} {
		if given[name] && fs.Lookup(name).Value.String() == "" {
			return usageError("--%s is empty", name)
		}
	}
	if *federation != query.FederationLocal && *federation != query.FederationDeclared {
		return usageError("--federation-scope must be %s or %s", query.FederationLocal, query.FederationDeclared)
	}
	record := *usageLog || !given["usage-log"] && os.Getenv(usage.EnvPath) != ""
	if *usageText && !record {
		return usageError("--usage-log-text needs --usage-log")
	}

	var httpCfg mcpserver.HTTPConfig
	switch *transport {
	case "stdio":
		if *listen != "" || *port != 0 || *tokenEnv != "" || *tokenFile != "" || len(origins) > 0 || len(hosts) > 0 {
			return usageError("--listen, --port, --bearer-token-env, --bearer-token-file, --allow-origin and --allow-host need --transport http")
		}
	case "http":
		switch {
		case *listen != "" && *port != 0:
			return usageError("give --listen or --port, not both")
		case *port < 0 || *port > 65535:
			return usageError("--port must be 1 to 65535")
		case *port != 0:
			httpCfg.Listen = net.JoinHostPort("127.0.0.1", strconv.Itoa(*port))
		default:
			httpCfg.Listen = *listen
		}
		token, r := bearerToken(*tokenEnv, *tokenFile, app.err())
		if r != nil {
			return fail(r)
		}
		httpCfg.BearerToken = token
		httpCfg.AllowedOrigins = origins
		httpCfg.AllowedHosts = hosts
	default:
		return usageError("unknown transport %q: stdio or http", *transport)
	}

	ctx, stop := serveContext()
	defer stop()

	recorder := openRecorder(ctx, app, record, !*usageText)
	// Closing writes what is still in the queue.
	defer func() {
		if err := recorder.Close(); err != nil {
			app.warn("mcp", string(usage.CodeOf(err)), "%v", err)
		}
	}()
	opts := catalog.Options{
		Root:               *rootDir,
		Allowlist:          *allowlist,
		Origin:             originFlag(*origin).Value,
		AllowDerivedOrigin: *derived,
		Federated:          *federation == query.FederationDeclared,
		Scorer:             *scorer,
		Recorder:           recorder,
		Logger:             cfg.Logger,
	}
	if *rollback || !given["rollback-check"] && truststate.Enabled() {
		store, err := truststate.Default()
		if err != nil {
			return fail(refuse(ExitUsage, string(truststate.CodeOf(err)), "%v", err))
		}
		opts.Rollback = &store
	}
	if opts.Allowlist == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return usageError("there is no home directory to read the allowlist from; name it with --allowlist: %v", err)
		}
		opts.Allowlist = filepath.Join(home, ".kcp", trust.AllowlistFileName)
		opts.AllowlistOptional = true
	} else if real, err := filepath.EvalSymlinks(opts.Allowlist); err == nil {
		// A file that cannot be resolved is refused by the catalogue, with its own code.
		tree := opts.Root
		if tree == "" {
			tree = filepath.Dir(path)
		}
		if r := allowlistOutside(opts.Allowlist, real, tree); r != nil {
			return fail(r)
		}
	}
	cat, err := openCatalog(ctx, path, opts)
	if err != nil {
		return startFailure(app, err)
	}
	if c, ok := cat.(*catalog.Catalog); ok {
		defer c.Close()
		for _, w := range c.Warnings() {
			app.warn("mcp", w.Code, "%s", w.Message)
		}
	}
	srv, err := mcpserver.New(ctx, cat, cfg)
	if err != nil {
		return startFailure(app, err)
	}

	if *transport == "stdio" {
		err = srv.RunIO(ctx, app.Stdin, app.Stdout)
	} else {
		var hs *mcpserver.HTTPServer
		hs, err = srv.ListenHTTP(ctx, httpCfg)
		if err != nil {
			return startFailure(app, err)
		}
		app.errf("dkcp mcp: listening on %s\n", hs.URL())
		if !hs.Loopback() {
			app.errf("dkcp mcp: the address is not loopback and the transport is plain HTTP: " +
				"the bearer token and the content are readable on the network unless a proxy with TLS is in front\n")
		}
		err = hs.Serve(ctx)
	}
	// A signal and a client that closes its end are the two ordinary ways
	// for the server to stop.
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, io.EOF) {
		return fail(refuse(ExitUsage, CodeSessionFailed, "%v", err))
	}
	return ExitOK
}

// startFailure reports why the server did not start, with the code of the
// mcpserver.StartError. A manifest that is refused is a finding about the
// manifest; anything else is a usage error. An error that is no StartError
// comes from opening the catalog.
func startFailure(app *App, err error) int {
	r := refuse(ExitUsage, mcpserver.CodeCatalogFailed, "%v", err)
	var start *mcpserver.StartError
	if errors.As(err, &start) && start != nil {
		r.code, r.message = start.Code, strings.TrimPrefix(start.Error(), start.Code+": ")
		switch start.Code {
		case mcpserver.CodeManifestRefused, mcpserver.CodeManifestUntrusted,
			catalog.CodeManifestInvalid, string(diag.TooLarge):
			r.exit = ExitFindings
		default:
			if composed.Forbids(start.Code) {
				r.exit = ExitFindings
			}
		}
	}
	return app.fail("mcp", false, r)
}

// openRecorder returns the recorder of the usage log, which stores nothing
// when record is false. A usage log that cannot be opened does not keep the
// server from serving: it is reported and the server records nothing.
func openRecorder(ctx context.Context, app *App, record, hash bool) usage.Recorder {
	if !record {
		return usage.Nop{}
	}
	path, err := usage.DefaultPath()
	if err == nil {
		var r usage.Recorder
		r, err = usage.New(ctx, usage.Config{Enabled: true, Path: path, HashQueries: hash, BusyTimeout: usageBusyTimeout})
		if err == nil {
			return r
		}
	}
	app.warn("mcp", string(usage.CodeOf(err)), "the usage log is off: %v", err)
	return usage.Nop{}
}

// tokenText strips one line break, LF or CR LF, from the end of a token's
// source, which is what an editor or echo adds. Anything else, a CR alone
// included, around the token stays: the
// server then refuses the token (mcpserver.CodeBearerTokenWeak), because a
// space that is dropped here in silence is a token the operator did not
// write.
func tokenText(s string) string {
	line, found := strings.CutSuffix(s, "\n")
	if !found {
		return s
	}
	return strings.TrimSuffix(line, "\r")
}

// bearerToken reads the bearer token from the environment variable or the
// file the operator named; it returns "" when neither is named. There is
// no flag that takes the token itself: a command line is visible to every
// user of the machine in the process list. No refusal holds the token.
func bearerToken(envName, file string, warnings terminal) (string, *refusal) {
	unreadable := func(format string, a ...any) (string, *refusal) {
		return "", refuse(ExitUsage, CodeTokenUnreadable, format, a...)
	}
	switch {
	case envName != "" && file != "":
		return "", refuse(ExitUsage, CodeUsage, "give --bearer-token-env or --bearer-token-file, not both")
	case envName != "":
		token := tokenText(os.Getenv(envName))
		if strings.TrimSpace(token) == "" {
			return unreadable("the environment variable %s named by --bearer-token-env is empty or not set", envName)
		}
		return token, nil
	case file != "":
		f, err := os.Open(file)
		if err != nil {
			return unreadable("--bearer-token-file: %v", err)
		}
		defer f.Close()
		// The check is made only where the permission bits mean something;
		// see tokenFileIsPrivate.
		if info, err := f.Stat(); err == nil {
			if private, known := tokenFileIsPrivate(info); known && !private {
				warnings.printf("dkcp mcp: warning: the bearer token file %s can be read by other users (mode %04o) [%s]\n",
					file, info.Mode().Perm(), CodeTokenFilePermissive)
			}
		}
		data, err := io.ReadAll(io.LimitReader(f, maxTokenFileBytes+1))
		if err != nil {
			return unreadable("--bearer-token-file: %v", err)
		}
		if len(data) > maxTokenFileBytes {
			return unreadable("--bearer-token-file: the file is larger than %d bytes", maxTokenFileBytes)
		}
		token := tokenText(string(data))
		if strings.TrimSpace(token) == "" {
			return unreadable("--bearer-token-file: the file is empty")
		}
		return token, nil
	}
	return "", nil
}
