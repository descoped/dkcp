package validate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
)

// newTestChecker creates files under a new root and returns a file checker
// for it. The root is closed before the directory is removed.
func newTestChecker(t *testing.T, files map[string]string, lim FileLimits) (*fileChecker, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "root")
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	c := &checker{m: &manifest.Manifest{}, opts: Options{Root: root, Files: lim}, diags: diag.NewCollector(100)}
	f, problem := newFileChecker(c)
	if problem != "" {
		t.Fatal(problem)
	}
	return f, dir
}

// Rule: two names have one fold key exactly when they differ only in
// letter case by Unicode simple case folding, which is what
// strings.EqualFold decides.
func TestFoldKey(t *testing.T) {
	cases := []struct {
		a, b string
		same bool
	}{
		{"README.md", "readme.md", true},
		{"ReadMe.MD", "rEADmE.md", true},
		{"BLÅBÆR", "blåbær", true},
		{"ΣΊΣΥΦΟΣ", "σίσυφος", true}, // a final sigma folds with the others
		{"K", "\u212a", true},        // the Kelvin sign folds with k
		{"s", "\u017f", true},        // the long s folds with s
		{"straße", "STRASSE", false}, // full case folding is not applied
		{"I", "ı", false},            // dotless i is not i
		{"é", "e\u0301", false},      // normal forms are not applied
		{"a.md", "b.md", false},
		{"a", "a ", false},
		{"", "", true},
	}
	for _, c := range cases {
		if got := foldKey(c.a) == foldKey(c.b); got != c.same {
			t.Errorf("foldKey(%q) == foldKey(%q) is %v, want %v", c.a, c.b, got, c.same)
		}
		if got := strings.EqualFold(c.a, c.b); got != c.same {
			t.Errorf("the case is wrong: strings.EqualFold(%q, %q) is %v", c.a, c.b, got)
		}
	}
}

// FuzzFoldKey: for any two names that are valid UTF-8, the fold keys are
// equal exactly when strings.EqualFold says the names are.
func FuzzFoldKey(f *testing.F) {
	f.Add("README.md", "readme.md")
	f.Add("K", "\u212a")
	f.Add("straße", "STRASSE")
	f.Add("ǅ", "ǆ")
	f.Add("é", "e\u0301")
	f.Fuzz(func(t *testing.T, a, b string) {
		if !utf8.ValidString(a) || !utf8.ValidString(b) {
			return
		}
		if got, want := foldKey(a) == foldKey(b), strings.EqualFold(a, b); got != want {
			t.Fatalf("foldKey(%q) == foldKey(%q) is %v, strings.EqualFold is %v", a, b, got, want)
		}
	})
}

// Rule: a name that is not UTF-8 has no case variant and is none.
func TestCaseVariantOfNamesThatAreNotUTF8(t *testing.T) {
	names := &listing{names: map[string]struct{}{"a\xff.md": {}, "B.md": {}, "b.MD": {}}}
	if real, ok := names.caseVariant("a\xfe.md"); ok {
		t.Errorf("a name that is not UTF-8 matched %q", real)
	}
	if real, ok := names.caseVariant("A\ufffd.md"); ok {
		t.Errorf("the replacement character matched the invalid name %q", real)
	}
	// Of two candidates the bytewise smaller is given, whatever the order
	// the directory was read in.
	for i := 0; i < 20; i++ {
		names.folded = nil
		if real, ok := names.caseVariant("b.md"); !ok || real != "B.md" {
			t.Fatalf("caseVariant(b.md) = %q, %v; want B.md", real, ok)
		}
	}
}

// Rule: a path segment that is not a file name on every platform is found
// from its text alone.
func TestNotPortable(t *testing.T) {
	bad := []string{
		"a<b", "a>b", "a:b", `a"b`, "a|b", "a?b", "a*b",
		"a.", "a ", "docs./x", "x/ ", "...",
		"con", "CON", "Con.txt", "prn", "aux", "nul", "NUL.tar.gz", "nul .txt",
		"com1", "COM9.log", "lpt1", "LPT9", "com\u00b9", "lpt\u00b3.txt", "conin$", "CONOUT$",
		"docs/aux/x.md", "x/y/nul",
	}
	for _, p := range bad {
		if segment, reason := notPortable(p); reason == "" || segment == "" {
			t.Errorf("%q is portable, want a refusal", p)
		}
	}
	good := []string{
		".", "a.md", "docs/a.md", ".config/x", "..hidden", "a b.md", "a.b.c",
		"console", "com", "com0", "com10", "lpt", "nulls", "aux-1", "auxiliary.md", "connect/con1.md",
		"blåbær.md", "日本語/ファイル.md", "a%20b.md", "a#b.md", "a'b.md", "a+b,c;d=e@f[g]{h}.md",
	}
	for _, p := range good {
		if segment, reason := notPortable(p); reason != "" {
			t.Errorf("%q: segment %q has %s, want portable", p, segment, reason)
		}
	}
}

// Rule: a file that the file system finds, while no entry of the directory
// has its name or a case variant of it, is reported as found under another
// name. Only a file system that ignores the Unicode normal form, or one
// with short names, does that, so the test gives the checker a listing
// that lacks the name. That is all such a file system would show.
func TestNameFoundUnderAnotherSpelling(t *testing.T) {
	f, _ := newTestChecker(t, map[string]string{"caf\u00e9.md": "c\n", "d/x.md": "x\n"}, FileLimits{})
	f.dirs["."] = &listing{names: map[string]struct{}{"cafe\u0301.md": {}, "d": {}}}
	if e := f.lookup("caf\u00e9.md"); e.state != entryNameMismatch || e.at != "caf\u00e9.md" {
		t.Fatalf("state %d at %q, want a name mismatch", e.state, e.at)
	}
	// A longer path through a mismatch stops there.
	f.dirs["."] = &listing{names: map[string]struct{}{"D\u0301": {}}}
	if e := f.lookup("d/x.md"); e.state != entryNameMismatch || e.at != "d" {
		t.Fatalf("state %d at %q, want a name mismatch at the directory", e.state, e.at)
	}
	// With the true listing the same lookups are plain.
	g, _ := newTestChecker(t, map[string]string{"caf\u00e9.md": "c\n"}, FileLimits{})
	if e := g.lookup("caf\u00e9.md"); e.state != entryFound || e.nameUnknown {
		t.Fatalf("state %d, want found", e.state)
	}
}

// Rule: each entry is examined once, each directory listed once, and a path
// that fails shares the entry it failed at. The work follows the tree, not
// the number of lookups.
func TestEntriesAreExaminedOnce(t *testing.T) {
	f, _ := newTestChecker(t, map[string]string{"docs/a.md": "a\n", "docs/b.md": "b\n", "c.md": "c\n"}, FileLimits{})
	paths := []string{"docs/a.md", "docs/b.md", "docs", "c.md", "docs/a.md", "docs/missing/x/y/z.md", "docs/missing/other.md", "c.md/x", "."}
	for i := 0; i < 100; i++ {
		for _, p := range paths {
			f.lookup(p)
		}
	}
	// docs, docs/a.md, docs/b.md, c.md and docs/missing.
	if f.examined != 5 {
		t.Errorf("%d entries examined, want 5", f.examined)
	}
	// The root and docs.
	if len(f.dirs) != 2 {
		t.Errorf("%d directories listed, want 2", len(f.dirs))
	}
	if a, b := f.lookup("docs/missing/x/y/z.md"), f.lookup("docs/missing/other.md"); a != b || a.state != entryMissing || a.at != "docs/missing" {
		t.Errorf("two paths through one missing directory: %+v and %+v", a, b)
	}
	if e := f.lookup("c.md/x"); e.state != entryMissing || !e.parentIsFile {
		t.Errorf("a path through a file: %+v", e)
	}
}

// Rule: a deep path costs one lookup, not one per segment, when its first
// directory does not exist; and one that exists costs no more than the
// limit on entries.
func TestDeepPathIsBounded(t *testing.T) {
	f, _ := newTestChecker(t, map[string]string{"d/d/d/d/d/x.md": "x\n"}, FileLimits{MaxEntries: 3})
	if e := f.lookup(strings.Repeat("missing/", 100_000) + "x.md"); e.state != entryMissing || f.examined != 1 {
		t.Fatalf("state %d after %d lookups", e.state, f.examined)
	}
	if e := f.lookup("d/d/d/d/d/x.md"); e.state != entrySkipped || f.examined != 3 {
		t.Fatalf("state %d after %d lookups, want skipped at the limit of 3", e.state, f.examined)
	}
	if len(f.reasons) != 1 {
		t.Errorf("reasons: %v", f.reasons)
	}
}

// Rule: the algorithms the static rules accept are the ones package
// integrity implements, so a hash that passes the static rules can always
// be computed.
func TestHashAlgorithmsAreIntegritys(t *testing.T) {
	for _, name := range hashAlgorithms {
		if !integrity.Algorithm(name).Supported() {
			t.Errorf("the static rules accept %q, which integrity does not implement", name)
		}
	}
	for _, a := range []integrity.Algorithm{integrity.SHA256, integrity.SHA384, integrity.SHA512} {
		if !contains(hashAlgorithms, string(a)) {
			t.Errorf("integrity implements %q, which the static rules refuse", a)
		}
	}
	if len(hashAlgorithms) != 3 {
		t.Errorf("%d algorithms, want the three of SPEC §4.21", len(hashAlgorithms))
	}
}
