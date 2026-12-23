package interop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// A transcript records a short session with the reference tools that is neither a validation nor a query: what
// a command prints, what a generator writes. Each is a text file under testdata/interop/transcripts, made of
// the commands that were run and what they printed.
//
// Unlike the raw output kept for the records, a transcript is edited for reading: colour codes are removed, and
// the temporary directory, the home directory and every date are replaced by <tmp>, <home> and <date>, because
// several of these commands print the day they run on.

// transcript writes one session.
type transcript struct {
	env Env
	tmp string
	b   strings.Builder
}

var isoDate = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}\b`)

func (t *transcript) clean(b []byte) string {
	b = replacePaths(b, map[string]string{t.env.Root: "<root>", t.env.Home: "<home>", t.tmp: "<tmp>"})
	return isoDate.ReplaceAllString(stripANSI(string(b)), "<date>")
}

// note writes a line of explanation.
func (t *transcript) note(format string, args ...any) {
	fmt.Fprintln(&t.b, strings.TrimRight("# "+fmt.Sprintf(format, args...), " "))
}

// command runs a tool in the temporary directory and writes what it printed. display is the command as a user
// would type it.
func (t *transcript) command(ctx context.Context, display, name string, args ...string) error {
	raw, err := t.env.runIn(ctx, t.tmp, name, args...)
	if err != nil {
		return fmt.Errorf("%s: %w", display, err)
	}
	fmt.Fprintf(&t.b, "\n$ %s\n", display)
	if raw.TimedOut > 0 {
		fmt.Fprintf(&t.b, "[no result within %s]\n", raw.TimedOut)
		return nil
	}
	fmt.Fprintf(&t.b, "[exit %d]\n", *raw.ExitCode)
	t.stream("stdout", raw.Stdout)
	t.stream("stderr", raw.Stderr)
	return nil
}

func (t *transcript) stream(name string, content []byte) {
	if len(content) == 0 {
		return
	}
	text := t.clean(content)
	fmt.Fprintf(&t.b, "--- %s\n%s", name, text)
	if !strings.HasSuffix(text, "\n") {
		t.b.WriteString("\n")
	}
}

// file writes the content of a file a command produced.
func (t *transcript) file(rel string) error {
	content, err := readBounded(filepath.Join(t.tmp, filepath.FromSlash(rel)), maxInputFile)
	if err != nil {
		return err
	}
	fmt.Fprintf(&t.b, "\n$ cat %s\n", rel)
	t.stream("content", content)
	return nil
}

// exists writes whether a path exists.
func (t *transcript) exists(display, path string) {
	_, err := os.Stat(path)
	fmt.Fprintf(&t.b, "\n# %s exists: %t\n", display, err == nil)
}

// put writes an input file into the temporary directory.
func (t *transcript) put(rel, content string) error {
	return writeFile(filepath.Join(t.tmp, filepath.FromSlash(rel)), []byte(content))
}

// WriteTranscripts runs every session and replaces testdata/interop/transcripts. A session whose tool is not
// built is left out.
func WriteTranscripts(ctx context.Context, env Env, built map[string]bool) error {
	cli := NewCLI(env)
	py := NewPython(env)
	java := NewJava(env)
	mcp := NewMCP(env)
	kcp := func(t *transcript, args ...string) error {
		return t.command(ctx, "kcp "+strings.Join(args, " "), "node", append([]string{cli.script()}, args...)...)
	}

	sessions := []struct {
		name  string
		needs []string
		run   func(t *transcript) error
	}{
		{"cli-usage", []string{"kcp-cli"}, func(t *transcript) error {
			t.note("The usage text of the TypeScript command-line tool. It names the version and every documented flag.")
			return kcp(t, "--help")
		}},
		{"cli-stats", []string{"kcp-cli", "kcp-mcp"}, func(t *transcript) error {
			t.note("Finding X9: `kcp stats` reads <home>/.kcp/usage.db. The home directory is empty at the start.")
			if err := kcp(t, "stats"); err != nil {
				return err
			}
			if err := kcp(t, "stats", "--json"); err != nil {
				return err
			}
			t.note("")
			t.note("The TypeScript bridge then serves a manifest: one search_knowledge call and one get_unit call.")
			if err := t.put("knowledge.yaml", transcriptManifest); err != nil {
				return err
			}
			if err := t.put("README.md", "# Readme\n"); err != nil {
				return err
			}
			sess, err := mcp.open(ctx, filepath.Join(t.tmp, "knowledge.yaml"))
			if err != nil {
				return err
			}
			for _, call := range []map[string]any{
				{"name": "search_knowledge", "arguments": map[string]any{"query": "readme"}},
				{"name": "get_unit", "arguments": map[string]any{"unit_id": "readme"}},
			} {
				line, err := sess.call("tools/call", call)
				if err != nil {
					sess.close()
					return err
				}
				text, isError, err := mcpToolText(line)
				if err != nil {
					sess.close()
					return err
				}
				fmt.Fprintf(&t.b, "\n> tools/call %s\n[isError %t]\n", call["name"], isError)
				t.stream("text", []byte(text))
			}
			sess.close()
			t.exists("<home>/.kcp/usage.db", filepath.Join(env.Home, ".kcp", "usage.db"))
			t.exists("<home>/.kcp", filepath.Join(env.Home, ".kcp"))
			return kcp(t, "stats")
		}},
		{"cli-import-okf", []string{"kcp-cli"}, func(t *transcript) error {
			t.note("Findings X10 and X11: `kcp import-okf` on a bundle of two documents, one linking to the other.")
			t.note("The documents have titles that differ from their file names.")
			for name, content := range okfBundle {
				if err := t.put("okf/"+name, content); err != nil {
					return err
				}
			}
			for _, name := range []string{"events.md", "orders.md"} {
				if err := t.file("okf/" + name); err != nil {
					return err
				}
			}
			if err := kcp(t, "import-okf", "okf"); err != nil {
				return err
			}
			if err := t.file("okf/knowledge.yaml"); err != nil {
				return err
			}
			return kcp(t, "validate", "okf/knowledge.yaml")
		}},
		{"init-kcp-version", []string{"kcp-cli", "kcp-python", "kcp-java"}, func(t *transcript) error {
			t.note("Finding X11: the kcp_version each tool's init command writes into a new manifest.")
			for _, dir := range []string{"ts", "py", "java"} {
				if err := t.put(dir+"/README.md", "# Readme\n"); err != nil {
					return err
				}
			}
			parser, snakeyaml, err := java.jars()
			if err != nil {
				return err
			}
			steps := []struct {
				display, name string
				args          []string
				out           string
			}{
				{"kcp init ts/knowledge.yaml --yes", "node", []string{cli.script(), "init", "ts/knowledge.yaml", "--yes"}, "ts/knowledge.yaml"},
				{"python -m kcp init py", py.python(), []string{"-m", "kcp", "init", "py"}, "py/knowledge.yaml"},
				{"java no.cantara.kcp.KcpCli init java", "java", []string{
					"-Dstdout.encoding=UTF-8", "-Dstderr.encoding=UTF-8",
					"-cp", parser + string(filepath.ListSeparator) + snakeyaml, "no.cantara.kcp.KcpCli", "init", "java",
				}, "java/knowledge.yaml"},
			}
			for _, s := range steps {
				if err := t.command(ctx, s.display, s.name, s.args...); err != nil {
					return err
				}
				if err := t.file(s.out); err != nil {
					return err
				}
			}
			return nil
		}},
		{"mcp-handshake", []string{"kcp-mcp"}, func(t *transcript) error {
			t.note("Findings X8 and X11: what the TypeScript bridge says about itself when a client connects.")
			if err := t.put("knowledge.yaml", transcriptManifest); err != nil {
				return err
			}
			if err := t.put("README.md", "# Readme\n"); err != nil {
				return err
			}
			version, err := mcp.Version(ctx)
			if err != nil {
				return err
			}
			info, fields, err := mcp.Handshake(ctx, filepath.Join(t.tmp, "knowledge.yaml"))
			if err != nil {
				return err
			}
			fmt.Fprintf(&t.b, "\nversion in package.json of kcp-mcp:        %s\n", version)
			fmt.Fprintf(&t.b, "serverInfo.name in the initialize result:   %s\n", info.Name)
			fmt.Fprintf(&t.b, "serverInfo.version in the initialize result: %s\n", info.Version)
			fmt.Fprintf(&t.b, "protocolVersion in the initialize result:   %s (the harness offered %s)\n",
				info.ProtocolVersion, mcpProtocol)
			fmt.Fprintf(&t.b, "\ninput fields declared by the search_knowledge tool (tools/list):\n")
			for _, f := range fields {
				fmt.Fprintf(&t.b, "  %s\n", f)
			}
			return nil
		}},
	}

	dir := filepath.Join(env.Root, filepath.FromSlash(DataDir), "transcripts")
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	for _, s := range sessions {
		missing := false
		for _, need := range s.needs {
			missing = missing || !built[need]
		}
		if missing {
			continue
		}
		parent, err := os.MkdirTemp("", "interop-transcript-")
		if err != nil {
			return err
		}
		// A fixed name: `kcp init` takes the project name from the directory it runs in.
		tmp := filepath.Join(parent, "work")
		if err := os.Mkdir(tmp, 0o755); err != nil {
			return err
		}
		t := &transcript{env: env, tmp: tmp}
		err = s.run(t)
		// A bridge that gives no answer in time ends the session, and that is what the transcript then says:
		// as for a command, no answer is a result.
		var late *mcpTimeoutError
		if errors.As(err, &late) {
			fmt.Fprintf(&t.b, "\n[the bridge gave no result within %s]\n", late.after)
			err = nil
		}
		_ = os.RemoveAll(parent)
		// A session may leave files in the shared home; the next one starts with an empty home again.
		if rmErr := emptyDir(env.Home); err == nil {
			err = rmErr
		}
		if err != nil {
			return fmt.Errorf("transcript %s: %w", s.name, err)
		}
		if err := writeFile(filepath.Join(dir, s.name+".txt"), []byte(t.b.String())); err != nil {
			return err
		}
	}
	return nil
}

// emptyDir removes everything inside dir.
func emptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// transcriptManifest is a one-unit manifest whose file exists, for sessions that need a server to start.
const transcriptManifest = `kcp_version: "0.34"
project: transcript
version: 1.0.0
units:
  - id: readme
    path: README.md
    intent: "What is in the readme?"
    scope: global
    audience: [agent]
    hints:
      token_estimate: 10
`

// okfBundle is a two-document OKF bundle. The second document links to the first by file name, and the titles
// are not the file names.
var okfBundle = map[string]string{
	"events.md": `---
type: table
title: Event Catalogue
description: Every event the platform emits.
---

# Event Catalogue

One row per event.
`,
	"orders.md": `---
type: table
title: Order Ledger
description: Orders and their state.
---

# Order Ledger

Each order row refers to an event in the [event catalogue](events.md).
`,
}
