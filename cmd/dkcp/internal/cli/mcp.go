package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
)

// defaultManifest is the manifest served when none is named, as in the
// reference server.
const defaultManifest = "knowledge.yaml"

// maxTokenFileBytes bounds the read of a bearer token file.
const maxTokenFileBytes = 8 << 10

// errCatalogNotAvailable is what openCatalog returns until the manifest
// parser and the query engine exist. A program matches its code,
// mcpserver.CodeCatalogNotAvailable, not its message.
var errCatalogNotAvailable = &mcpserver.StartError{
	Code:    mcpserver.CodeCatalogNotAvailable,
	Message: "serving a manifest is not available yet: this build has no manifest parser and no query engine",
}

// openCatalog opens the manifest at path as the catalog the server reads.
// It is a variable so that the real constructor replaces it in one place,
// and a test can put a catalog in.
var openCatalog = func(ctx context.Context, path string) (mcpserver.Catalog, error) {
	return nil, errCatalogNotAvailable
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
		transport   = fs.String("transport", "stdio", "transport: stdio or http")
		listen      = fs.String("listen", "", "address of the HTTP transport, host:port (default \""+mcpserver.DefaultListen+"\")")
		port        = fs.Int("port", 0, "port of the HTTP transport on 127.0.0.1; short for --listen 127.0.0.1:<port>")
		agentOnly   = fs.Bool("agent-only", false, "hide every unit whose audience does not include agent, on every path")
		sensitivity = fs.String("sensitivity-max", "", "hide every unit above this sensitivity: public, internal, confidential or restricted; a unit that declares none is hidden")
		trusted     = fs.Bool("require-trusted", false, "refuse a manifest whose trust tier is not trusted")
		noDeprec    = fs.Bool("no-deprecated", false, "hide deprecated units on every path")
		maxBytes    = fs.Int64("max-content-bytes", mcpserver.DefaultMaxContentBytes, "largest unit content returned, in bytes")
		attestation = fs.Bool("accept-attestation", false, "serve access: restricted units to a client that sends any attestation argument; the value is not verified, so this is a protocol step and not access control")
		tokenEnv    = fs.String("bearer-token-env", "", "name of the environment variable that holds the bearer token of the HTTP transport")
		tokenFile   = fs.String("bearer-token-file", "", "path of the file that holds the bearer token of the HTTP transport. Keep it readable by its owner only: on Unix the command warns when it is not; on Windows it cannot tell, so protect the file with an ACL")
		origins     listFlag
		hosts       listFlag
	)
	fs.Var(&origins, "allow-origin", "an Origin the HTTP transport accepts, scheme://host[:port]; may be repeated. Every other Origin is refused")
	fs.Var(&hosts, "allow-host", "a Host the HTTP transport accepts besides the loopback names, host[:port]; may be repeated")

	// The reference server takes the manifest as a positional argument
	// before or after the flags. The flag package stops at the first
	// argument that is not a flag, so the rest is parsed again.
	var positional []string
	for rest := args; ; {
		if ok, help := app.Parse(fs, rest); !ok {
			if help {
				return ExitOK
			}
			return ExitUsage
		}
		if fs.NArg() == 0 {
			break
		}
		positional = append(positional, fs.Arg(0))
		rest = fs.Args()[1:]
	}

	usage := func(format string, a ...any) int {
		app.errf("dkcp mcp: "+format+"\n", a...)
		return ExitUsage
	}
	path := defaultManifest
	switch {
	case len(positional) > 1:
		return usage("one manifest at most, got %d", len(positional))
	case len(positional) == 1 && *manifest != "":
		return usage("the manifest is given twice: as an argument and with --manifest")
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
		// The protocol stream owns standard output; the log goes to
		// standard error.
		Logger: slog.New(slog.NewTextHandler(app.errText(), &slog.HandlerOptions{Level: slog.LevelWarn})),
	}
	if *attestation {
		cfg.Credential = mcpserver.CredentialPresented
	}
	if *maxBytes <= 0 {
		return usage("--max-content-bytes must be above zero")
	}

	var httpCfg mcpserver.HTTPConfig
	switch *transport {
	case "stdio":
		if *listen != "" || *port != 0 || *tokenEnv != "" || *tokenFile != "" || len(origins) > 0 || len(hosts) > 0 {
			return usage("--listen, --port, --bearer-token-env, --bearer-token-file, --allow-origin and --allow-host need --transport http")
		}
	case "http":
		switch {
		case *listen != "" && *port != 0:
			return usage("give --listen or --port, not both")
		case *port < 0 || *port > 65535:
			return usage("--port must be 1 to 65535")
		case *port != 0:
			httpCfg.Listen = net.JoinHostPort("127.0.0.1", strconv.Itoa(*port))
		default:
			httpCfg.Listen = *listen
		}
		token, err := bearerToken(*tokenEnv, *tokenFile, app.errText())
		if err != nil {
			return usage("%v", err)
		}
		httpCfg.BearerToken = token
		httpCfg.AllowedOrigins = origins
		httpCfg.AllowedHosts = hosts
	default:
		return usage("unknown transport %q: stdio or http", *transport)
	}

	ctx, stop := serveContext()
	defer stop()

	catalog, err := openCatalog(ctx, path)
	if err != nil {
		return startFailure(app, err)
	}
	srv, err := mcpserver.New(ctx, catalog, cfg)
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
		app.errf("dkcp mcp: %v\n", err)
		return ExitUsage
	}
	return ExitOK
}

// startFailure reports why the server did not start. A manifest that is
// refused is a finding about the manifest; anything else is a usage error.
func startFailure(app *App, err error) int {
	app.errf("dkcp mcp: %v\n", err)
	var start *mcpserver.StartError
	if errors.As(err, &start) && start != nil &&
		(start.Code == mcpserver.CodeManifestRefused || start.Code == mcpserver.CodeManifestUntrusted) {
		return ExitFindings
	}
	return ExitUsage
}

// tokenText strips one line break from the end of a token's source, which is
// what an editor or echo adds. Anything else around the token stays: the
// server then refuses the token (mcpserver.CodeBearerTokenWeak), because a
// space that is dropped here in silence is a token the operator did not
// write.
func tokenText(s string) string {
	s = strings.TrimSuffix(s, "\n")
	return strings.TrimSuffix(s, "\r")
}

// bearerToken reads the bearer token from the environment variable or the
// file the operator named; it returns "" when neither is named. There is
// no flag that takes the token itself: a command line is visible to every
// user of the machine in the process list.
func bearerToken(envName, file string, stderr io.Writer) (string, error) {
	switch {
	case envName != "" && file != "":
		return "", errors.New("give --bearer-token-env or --bearer-token-file, not both")
	case envName != "":
		token := tokenText(os.Getenv(envName))
		if strings.TrimSpace(token) == "" {
			return "", fmt.Errorf("the environment variable %s named by --bearer-token-env is empty or not set", envName)
		}
		return token, nil
	case file != "":
		f, err := os.Open(file)
		if err != nil {
			return "", fmt.Errorf("--bearer-token-file: %v", err)
		}
		defer f.Close()
		// The check is made only where the permission bits mean something;
		// see tokenFileIsPrivate.
		if info, err := f.Stat(); err == nil {
			if private, known := tokenFileIsPrivate(info); known && !private {
				terminal{stderr}.printf("dkcp mcp: warning: the bearer token file %s can be read by other users (mode %04o)\n",
					file, info.Mode().Perm())
			}
		}
		data, err := io.ReadAll(io.LimitReader(f, maxTokenFileBytes+1))
		if err != nil {
			return "", fmt.Errorf("--bearer-token-file: %v", err)
		}
		if len(data) > maxTokenFileBytes {
			return "", fmt.Errorf("--bearer-token-file: the file is larger than %d bytes", maxTokenFileBytes)
		}
		token := tokenText(string(data))
		if strings.TrimSpace(token) == "" {
			return "", errors.New("--bearer-token-file: the file is empty")
		}
		return token, nil
	}
	return "", nil
}
