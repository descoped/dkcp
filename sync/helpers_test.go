package sync_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/sync"
)

// now is the clock of every test that does not say otherwise.
var now = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

// tree is a directory to create: a path to its content. A path that ends
// in "/" is an empty directory, and content that starts with "-> " is the
// target of a symbolic link.
type tree map[string]string

// build creates the tree, one level down in the test's own directory so that
// a link to "../outside" has somewhere harmless to point.
func (tr tree) build(t testing.TB) (*os.Root, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "root")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(tr))
	for name := range tr {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		write(t, dir, name, tr[name])
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root, dir
}

func write(t testing.TB, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if strings.HasSuffix(name, "/") {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if target, ok := strings.CutPrefix(content, "-> "); ok {
		if err := os.Symlink(filepath.FromSlash(target), p); err != nil {
			t.Skipf("cannot create a symbolic link here: %v", err)
		}
		return
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func sum(content string) string {
	h := sha256.Sum256([]byte(content))
	return hex.EncodeToString(h[:])
}

// head is a manifest up to its list of units.
const head = "kcp_version: \"0.34\"\nproject: p\nversion: 1.0.0\nupdated: \"2026-01-01\"\nunits:\n"

// unit is one unit as text. extra is added to it, indented by the caller.
func unit(id, path, extra string) string {
	return fmt.Sprintf("  - id: %s\n    path: %s\n    intent: \"What is %s?\"\n    scope: global\n    audience: [agent]\n    validated: \"2026-01-01\"\n%s", id, path, id, extra)
}

func hash(content string) string {
	return "    content_hash:\n      algorithm: sha256\n      value: \"" + sum(content) + "\"\n"
}

func plan(t testing.TB, root *os.Root, src string, opts sync.Options) *sync.Plan {
	t.Helper()
	opts.Root = root
	if opts.Now.IsZero() {
		opts.Now = now
	}
	p, err := sync.NewPlan(context.Background(), []byte(src), opts)
	if err != nil {
		t.Fatalf("no plan: %v", err)
	}
	return p
}

func apply(t testing.TB, p *sync.Plan) string {
	t.Helper()
	out, err := p.Apply()
	if err != nil {
		t.Fatalf("the plan was not applied: %v", err)
	}
	return string(out)
}

func parse(t testing.TB, src string) *manifest.Manifest {
	t.Helper()
	m, ds := manifest.Parse([]byte(src), document.Limits{})
	if m == nil || diag.HasErrors(ds) {
		t.Fatalf("the manifest is refused: %v\n%s", ds, src)
	}
	return m
}

// lines renders the changes, one on a line: "a hints.size_bytes 1 -> 2 (stale)".
func lines(changes []sync.Change) string {
	var b strings.Builder
	for _, c := range changes {
		where := c.Unit
		if c.Index < 0 {
			where = "root"
		}
		fmt.Fprintf(&b, "%s %s %q -> %q (%s)\n", where, c.Field, c.Old, c.New, c.Reason)
	}
	return b.String()
}

// codes renders the diagnostics as "code:unit", in order.
func codes(ds []diag.Diagnostic) string {
	var out []string
	for _, d := range ds {
		out = append(out, string(d.Code)+":"+d.Unit)
	}
	return strings.Join(out, " ")
}

// fieldsOf returns the fields the plan changes on a unit, or on the root
// for "".
func fieldsOf(changes []sync.Change, id string) string {
	var out []string
	for _, c := range changes {
		if c.Unit == id && (id != "" || c.Index < 0) {
			out = append(out, c.Field)
		}
	}
	return strings.Join(out, " ")
}
