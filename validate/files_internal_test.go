package validate

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
)

// newTestChecker creates files under a new root and returns a file checker
// for it. The root is closed before the directory is removed.
func newTestChecker(t *testing.T, files map[string]string, lim FileLimits) (*fileChecker, string) {
	t.Helper()
	return newTestCheckerFor(t, files, lim, "")
}

// newTestCheckerFor is newTestChecker for the manifest in src.
func newTestCheckerFor(t *testing.T, files map[string]string, lim FileLimits, src string) (*fileChecker, string) {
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
	m := &manifest.Manifest{}
	if src != "" {
		var parseDiags []diag.Diagnostic
		if m, parseDiags = manifest.Parse([]byte(src), document.Limits{}); m == nil {
			t.Fatal(parseDiags)
		}
	}
	c := &checker{m: m, opts: Options{Root: root, Files: lim}, units: m.Units.Value(), diags: diag.NewCollector(100)}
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
	if e := g.lookup("caf\u00e9.md"); e.state != entryFound {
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

// link creates a symbolic link, or skips the test.
func link(t *testing.T, target, name string) {
	t.Helper()
	if err := os.Symlink(filepath.FromSlash(target), name); err != nil {
		t.Skipf("cannot create a symbolic link here: %v", err)
	}
}

// Rule: a ".." is removed from a path only where that gives the directory
// the operating system reaches: after a directory that is not a symbolic
// link. After a link, a file or a name that does not exist the path is
// reported, with the path the ".." goes up from.
func TestResolve(t *testing.T) {
	f, dir := newTestChecker(t, map[string]string{"x.md": "root\n", "docs/x.md": "docs\n", "docs/sub/b.md": "b\n", "Case/a.md": "a\n"}, FileLimits{})
	link(t, "docs/sub", filepath.Join(dir, "link"))
	link(t, "gone", filepath.Join(dir, "nowhere"))
	link(t, "..", filepath.Join(dir, "up"))
	cases := []struct {
		written, clean, from, what string
		stopped                    entryState
	}{
		{written: "docs/../x.md", clean: "x.md"},
		{written: "./docs//sub/.././../x.md", clean: "x.md"},
		{written: "docs/sub/..", clean: "docs"},
		{written: "docs/sub/../", clean: "docs"},
		{written: "docs/..", clean: "."},
		{written: "docs/sub/../../docs/sub/../x.md", clean: "docs/x.md"},
		// Not looked up when no ".." follows: the lookup of the whole path
		// reports what is there.
		{written: "docs/../missing/x.md", clean: "missing/x.md"},
		{written: "docs/../link/b.md", clean: "link/b.md"},
		{written: "link/../x.md", from: "link", what: "which is a symbolic link"},
		{written: "link/..", from: "link", what: "which is a symbolic link"},
		{written: "docs/../link/../x.md", from: "link", what: "which is a symbolic link"},
		{written: "nowhere/../x.md", from: "nowhere", what: "which is a symbolic link"},
		{written: "missing/../x.md", from: "missing", what: "which does not exist"},
		{written: "missing/more/../../x.md", from: "missing/more", what: "which does not exist"},
		{written: "x.md/../x.md", from: "x.md", what: "which is not a directory"},
		{written: "x.md/more/../x.md", from: "x.md/more", what: "which does not exist"},
		{written: "up/../x.md", stopped: entryEscapes},
		{written: "case/../x.md", stopped: entryCaseMismatch},
	}
	for _, c := range cases {
		clean, stopped, from, what := f.resolve(c.written)
		switch {
		case c.stopped != 0:
			if stopped == nil || stopped.state != c.stopped || what != "" {
				t.Errorf("resolve(%q) = %q, %+v, %q; want a stop with state %d", c.written, clean, stopped, what, c.stopped)
			}
		case stopped != nil || clean != c.clean || string(from) != c.from || string(what) != c.what:
			t.Errorf("resolve(%q) = %q, %+v, %q, %q; want %q, %q, %q", c.written, clean, stopped, from, what, c.clean, c.from, c.what)
		}
		// Where the path is cleaned, the root opens the same file for the
		// path as written and for the cleaned path.
		if c.what == "" && c.stopped == 0 {
			a, errA := f.root.Stat(filepath.FromSlash(c.written))
			b, errB := f.root.Stat(filepath.FromSlash(clean))
			if (errA == nil) != (errB == nil) || errA == nil && !os.SameFile(a, b) {
				t.Errorf("%q and %q are not the same file for the root: %v, %v", c.written, clean, errA, errB)
			}
		}
	}
}

func digestOf(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

const swapManifest = "kcp_version: \"0.34\"\nproject: p\nunits:\n" +
	"  - {id: a, path: \"%s\", intent: i, scope: global, audience: [agent], content_hash: {algorithm: sha256, value: \"%s\"}}\n"

func codesOf(f *fileChecker) []string {
	f.c.diags.Sort()
	var codes []string
	for _, d := range f.c.diags.Diagnostics() {
		codes = append(codes, string(d.Code))
	}
	return codes
}

// Rule: the lookup and the hash are two reads of the path. When the path
// leads to another file or directory at the second read, the declared hash
// is not verified, also when the digest of what is there now matches. The
// tree is changed at each of the two points between the reads.
func TestPathReplacedBetweenLookupAndHash(t *testing.T) {
	dirDigest := digestOf("a.md\x00" + digestOf("a\n") + "\n")
	cases := []struct {
		name, path, digest string
		// swap replaces the unit with a link to a twin with the same bytes.
		swap func(t *testing.T, dir string)
	}{
		{"a directory replaced by a link to its twin", "docs/", dirDigest, func(t *testing.T, dir string) {
			if err := os.Rename(filepath.Join(dir, "docs"), filepath.Join(dir, "moved")); err != nil {
				t.Fatal(err)
			}
			link(t, "twin", filepath.Join(dir, "docs"))
		}},
		{"a directory on the way replaced by a link", "docs/a.md", digestOf("a\n"), func(t *testing.T, dir string) {
			if err := os.Rename(filepath.Join(dir, "docs"), filepath.Join(dir, "moved")); err != nil {
				t.Fatal(err)
			}
			link(t, "twin", filepath.Join(dir, "docs"))
		}},
		{"a file replaced by a link to its twin", "docs/a.md", digestOf("a\n"), func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, "docs", "a.md")); err != nil {
				t.Fatal(err)
			}
			link(t, "../twin/a.md", filepath.Join(dir, "docs", "a.md"))
		}},
		{"a file replaced by a copy", "docs/a.md", digestOf("a\n"), func(t *testing.T, dir string) {
			// Written beside it and moved into place, so that it is another
			// file and not the old one with new bytes.
			if err := os.Rename(filepath.Join(dir, "docs", "a.md"), filepath.Join(dir, "moved.md")); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "docs", "a.md"), []byte("a\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
	}
	files := map[string]string{"docs/a.md": "a\n", "twin/a.md": "a\n"}
	for _, c := range cases {
		src := fmt.Sprintf(swapManifest, c.path, c.digest)
		clean := strings.TrimSuffix(c.path, "/")

		t.Run(c.name+"/unchanged", func(t *testing.T) {
			f, _ := newTestCheckerFor(t, files, FileLimits{}, src)
			f.c.eachUnit(f.checkUnit)
			if codes := codesOf(f); len(codes) != 0 {
				t.Fatalf("the premise is wrong, the hash does not verify: %v", codes)
			}
		})
		t.Run(c.name+"/after the lookup", func(t *testing.T) {
			f, dir := newTestCheckerFor(t, files, FileLimits{}, src)
			f.lookup(clean)
			c.swap(t, dir)
			f.c.eachUnit(f.checkUnit)
			want := []string{string(diag.PathUnreadable), string(diag.ContentHashNotVerified)}
			if codes := codesOf(f); !slices.Equal(codes, want) {
				t.Fatalf("diagnostics %v, want %v", codes, want)
			}
		})
		t.Run(c.name+"/after the open", func(t *testing.T) {
			f, dir := newTestCheckerFor(t, files, FileLimits{}, src)
			f.open(f.lookup(clean), clean)
			c.swap(t, dir)
			f.c.eachUnit(f.checkUnit)
			want := []string{string(diag.ContentHashNotVerified)}
			if codes := codesOf(f); !slices.Equal(codes, want) {
				t.Fatalf("diagnostics %v, want %v", codes, want)
			}
			// The budget has kept the result of the run, so this reads nothing.
			if r := f.lim.Hasher.Verify(f.ctx, f.root, clean, integrity.Digest{Algorithm: integrity.SHA256, Value: digestOf("x")}); r.Observed.IsZero() || r.Bytes != 0 {
				t.Error("nothing was hashed: the case did not reach the comparison of the two reads")
			}
		})
	}
}

// Rule: limits of the largest value do not overflow, and such a run checks
// everything.
func TestLargestFileLimits(t *testing.T) {
	src := fmt.Sprintf(swapManifest, "docs/a.md", digestOf("a\n"))
	lim := FileLimits{MaxEntries: math.MaxInt, MaxDirEntries: math.MaxInt, MaxHashBytes: math.MaxInt64,
		Hasher: integrity.Hasher{MaxFileSize: math.MaxInt64, MaxTotalSize: math.MaxInt64, MaxEntries: math.MaxInt, MaxDepth: math.MaxInt}}
	f, _ := newTestCheckerFor(t, map[string]string{"docs/a.md": "a\n", "docs/empty/keep": ""}, lim, src)
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.c.eachUnit(f.checkUnit)
		f.reportSkipped()
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("the run did not end")
	}
	if codes := codesOf(f); len(codes) != 0 {
		t.Fatalf("diagnostics %v, want none", codes)
	}
}
