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
		Summary: "Serve the units of a manifest to MCP clients over stdio or HTTP.",
		Usage:   "[flags] [knowledge.yaml]",
		Run:     runMCP,
	}
}

func runMCP(app *App, fs *flag.FlagSet, args []string) int {
	var (
		manifest    = fs.String("manifest", "", "path of the manifest (default \""+defaultManifest+"\")")
		rootDir     = fs.String("root", "", "root directory of the manifest and its included manifests (default: the directory of the manifest). An include outside it is refused")
		federation  = fs.String("federation-scope", query.FederationLocal, "federation `scope`: local serves the units of the manifest; declared also serves the units of its federated manifests from their local mirrors, without network requests. A unit of a mirror requires a content_hash that matches its file")
		transport   = fs.String("transport", "stdio", "transport: stdio or http")
		listen      = fs.String("listen", "", "listen address of the HTTP transport, host:port (default \""+mcpserver.DefaultListen+"\")")
		port        = fs.Int("port", 0, "port of the HTTP transport; short for --listen 127.0.0.1:<port>")
		agentOnly   = fs.Bool("agent-only", false, "hide units whose audience does not include agent from all tools and resources")
		sensitivity = fs.String("sensitivity-max", "", "hide units above this sensitivity level: public, internal, confidential or restricted. Units without a sensitivity are also hidden")
		trusted     = fs.Bool("require-trusted", false, "refuse a manifest with a trust tier other than trusted")
		noDeprec    = fs.Bool("no-deprecated", false, "hide deprecated units from all tools and resources")
		maxBytes    = fs.Int64("max-content-bytes", mcpserver.DefaultMaxContentBytes, "maximum content size of a unit, in bytes")
		callTimeout = fs.Duration("call-timeout", mcpserver.DefaultCallTimeout, "timeout per request")
		attestation = fs.Bool("accept-attestation", false, "serve units with access: restricted to clients that send a non-empty attestation argument. The value is not verified: this is a protocol step, not access control")
		tokenEnv    = fs.String("bearer-token-env", "", "name of the environment variable with the bearer token of the HTTP transport")
		tokenFile   = fs.String("bearer-token-file", "", "path of the file with the bearer token of the HTTP transport. Restrict read access to the owner: on Unix the command warns if other users can read the file; on Windows it does not check, so set an ACL")
		allowlist   = fs.String("allowlist", "", "path of the allowlist of signing keys; the file must exist (default ~/.kcp/"+trust.AllowlistFileName+", if it exists)")
		origin      = fs.String("origin", "", "origin of the manifest, such as github.com/Acme/lib, compared with the scopes of the allowlist (default: the remote origin in .git/config of the checkout, which is weaker evidence)")
		derived     = fs.Bool("allow-derived-origin", false, "accept the origin from .git/config for the trust tier trusted. The creator of the directory controls this value")
		scorer      = fs.String("scorer", terms.ScorerAuto, "ranking algorithm: "+query.ScorerGuarded+" matches short terms as whole words only, "+query.ScorerBaseline+" is the algorithm of the KCP specification, "+terms.ScorerAuto+" uses guarded for the argument query and baseline for the argument terms. Not supported: "+query.ScorerHybrid+", which sends each query to a provider")
		rollback    = fs.Bool("rollback-check", false, "enable rollback protection: refuse a signed manifest with a lower version than the last accepted one from the same origin and key, and record this version in ~/.kcp/"+truststate.FileName+" (default: enabled if $"+truststate.EnvPath+" is set, which also sets the path). Federated manifests are not checked: their trust tier is at most known (rollback_not_checked), so --require-trusted excludes them. See dkcp render --help")
		usageLog    = fs.Bool("usage-log", false, "log searches and content reads to the local usage database for dkcp stats (default: enabled if $"+usage.EnvPath+" is set, which also sets the path; otherwise ~/.kcp/usage.db)")
		usageText   = fs.Bool("usage-log-text", false, "store the query text in the usage log instead of a keyed hash")
		approved    listFlag
		respected   listFlag
		origins     listFlag
		hosts       listFlag
	)
	fs.Var(&approved, "approved-unit", "`id` of a unit with human approval for all clients of the server; repeatable. The content of other units that require an approval is refused")
	fs.Var(&respected, "respects-restriction", "`name` of a processing restriction that all clients comply with, such as no-external-llm; repeatable. The content of units with other restrictions is refused, except no-ai-training, which does not limit reading")
	fs.Var(&origins, "allow-origin", "allowed Origin header of the HTTP transport, scheme://host[:port]; repeatable. Requests with another Origin are refused")
	fs.Var(&hosts, "allow-host", "allowed Host header of the HTTP transport besides the loopback names, host[:port]; repeatable")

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
		return usageError("at most one manifest is supported, got %d", len(positional))
	case len(positional) == 1 && *manifest != "":
		return usageError("the manifest is set twice: as an argument and with --manifest")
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
		return usageError("--usage-log-text requires --usage-log")
	}

	var httpCfg mcpserver.HTTPConfig
	switch *transport {
	case "stdio":
		if *listen != "" || *port != 0 || *tokenEnv != "" || *tokenFile != "" || len(origins) > 0 || len(hosts) > 0 {
			return usageError("--listen, --port, --bearer-token-env, --bearer-token-file, --allow-origin and --allow-host require --transport http")
		}
	case "http":
		switch {
		case *listen != "" && *port != 0:
			return usageError("--listen and --port are mutually exclusive")
		case *port < 0 || *port > 65535:
			return usageError("--port must be between 1 and 65535")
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
		return usageError("unknown transport %q; expected stdio or http", *transport)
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
			return usageError("no home directory for the default allowlist; set --allowlist: %v", err)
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
			app.errf("dkcp mcp: the listen address is not loopback and the server uses plain HTTP: " +
				"terminate TLS in a reverse proxy, or the bearer token and the content are readable on the network\n")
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
	app.warn("mcp", string(usage.CodeOf(err)), "the usage log is disabled: %v", err)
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
		return "", refuse(ExitUsage, CodeUsage, "--bearer-token-env and --bearer-token-file are mutually exclusive")
	case envName != "":
		token := tokenText(os.Getenv(envName))
		if strings.TrimSpace(token) == "" {
			return unreadable("the environment variable %s of --bearer-token-env is empty or not set", envName)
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
				warnings.printf("dkcp mcp: warning: the bearer token file %s is readable by other users (mode %04o) [%s]\n",
					file, info.Mode().Perm(), CodeTokenFilePermissive)
			}
		}
		data, err := io.ReadAll(io.LimitReader(f, maxTokenFileBytes+1))
		if err != nil {
			return unreadable("--bearer-token-file: %v", err)
		}
		if len(data) > maxTokenFileBytes {
			return unreadable("--bearer-token-file: the file exceeds %d bytes", maxTokenFileBytes)
		}
		token := tokenText(string(data))
		if strings.TrimSpace(token) == "" {
			return unreadable("--bearer-token-file: the file is empty")
		}
		return token, nil
	}
	return "", nil
}
