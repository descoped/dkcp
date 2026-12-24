// Command agentcontext shows how a Go host uses the dkcp library to choose the units of a knowledge.yaml for a task and
// to hand their content to an agent as untrusted context. The part to copy is context.go.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/descoped/dkcp/trust"
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], time.Now(), os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, now time.Time, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("agentcontext", flag.ContinueOnError)
	flags.SetOutput(stderr)
	name := flags.String("manifest", "knowledge.yaml", "the manifest to read")
	task := flags.String("task", "", "the question the units have to answer")
	limit := flags.Int("limit", defaultLimit, "the most units")
	budget := flags.Int64("budget", defaultTokenBudget, "the most tokens, by the estimates in the manifest")
	allowlist := flags.String("allowlist", "", "the file of accepted signing keys (default ~/.kcp/"+trust.AllowlistFileName+")")
	origin := flags.String("origin", "", "where the manifest comes from, such as github.com/acme/handbook")
	asJSON := flags.Bool("json", false, "print JSON")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	keys, err := readAllowlist(*allowlist)
	if err != nil {
		fmt.Fprintln(stderr, "agentcontext:", err)
		return 1
	}
	root, err := os.OpenRoot(filepath.Dir(*name))
	if err != nil {
		fmt.Fprintln(stderr, "agentcontext:", err)
		return 1
	}
	defer root.Close()

	req := Request{
		Root: root, Manifest: filepath.Base(*name), Task: *task, Now: now, Limit: *limit, TokenBudget: *budget,
		Allowlist: keys,
	}
	if *origin != "" {
		req.Origin = trust.Origin{Value: *origin, Evidence: trust.EvidenceAsserted}
	}
	res, err := Build(ctx, req)
	if err != nil {
		fmt.Fprintln(stderr, "agentcontext:", printable(err.Error()))
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		err = enc.Encode(res)
	} else {
		_, err = io.WriteString(stdout, text(res))
	}
	if err != nil {
		fmt.Fprintln(stderr, "agentcontext:", err)
		return 1
	}
	return 0
}

// readAllowlist reads the consumer's keys: the file that was named, or the default one when it exists.
// trust.ReadAllowlist takes a missing file for a consumer without an allowlist, so a mistyped name would turn every pin
// off. A file that was named has to exist.
func readAllowlist(name string) (trust.Allowlist, error) {
	named := name != ""
	if !named {
		home, err := os.UserHomeDir()
		if err != nil {
			return trust.Allowlist{}, fmt.Errorf("name the allowlist with -allowlist: %w", err)
		}
		name = filepath.Join(home, ".kcp", trust.AllowlistFileName)
	}
	if _, err := os.Lstat(name); errors.Is(err, fs.ErrNotExist) && !named {
		return trust.Allowlist{}, nil
	} else if err != nil {
		return trust.Allowlist{}, err
	}
	dir, err := os.OpenRoot(filepath.Dir(name))
	if err != nil {
		return trust.Allowlist{}, err
	}
	defer dir.Close()
	// A file that cannot be parsed gives an allowlist that refuses every manifest, with the reason.
	keys, _ := trust.ReadAllowlist(dir, filepath.Base(name))
	return keys, nil
}

// text is the result for a person. The content is marked line by line, so it cannot pass for output of the program.
func text(r *Result) string {
	var b strings.Builder
	fmt.Fprintf(&b, "trust tier: %s\n", r.Tier)
	for _, u := range r.Context {
		fmt.Fprintf(&b, "\nuntrusted context from %q, %d bytes:\n", u.Source, len(u.Content))
		for line := range strings.Lines(u.Content) {
			fmt.Fprintf(&b, "  | %s\n", printable(line))
		}
	}
	for _, list := range []struct {
		title string
		notes []Note
	}{{"held back", r.HeldBack}, {"left out by the query", r.LeftOut}, {"warnings", r.Warnings}} {
		if len(list.notes) > 0 {
			fmt.Fprintf(&b, "\n%s:\n", list.title)
		}
		for _, n := range list.notes {
			fmt.Fprintln(&b, strings.TrimRight(fmt.Sprintf("  %-20s %s  %s", printable(n.Unit), n.Code, printable(n.Detail)), " "))
		}
	}
	return b.String()
}

// printable replaces what a terminal would act on: the text is that of the publisher.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' || unicode.IsPrint(r) {
			return r
		}
		return '\uFFFD'
	}, strings.TrimRight(s, "\r\n"))
}
