package validate_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/validate"
)

// tree describes a directory to create for a test. The manifest of the case
// is written to it as knowledge.yaml unless files names one.
type tree struct {
	// files maps a path to its content. A path that ends in "/" is an
	// empty directory.
	files map[string]string
	// symlinks maps a path to the target of a symbolic link there. A case
	// with links is skipped where the platform cannot create them.
	symlinks map[string]string
	// hardlinks maps a path to the existing file it is a second name of.
	hardlinks map[string]string
	// setup does what the fields above cannot, such as a named pipe or a
	// file mode. It may skip the test.
	setup func(t *testing.T, dir string)
}

// build creates the tree under a new directory and opens it as a root. The
// root sits one level down in the test's own directory, so that a link to
// "../outside" has somewhere harmless to point. The root is closed before
// the directory is removed.
func (tr tree) build(t *testing.T, manifestSrc string) (*os.Root, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "root")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"knowledge.yaml": manifestSrc}
	for name, content := range tr.files {
		files[name] = content
	}
	for _, name := range sortedNames(files) {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(files[name]), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range sortedNames(tr.hardlinks) {
		if err := os.Link(filepath.Join(dir, filepath.FromSlash(tr.hardlinks[name])), filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			t.Skipf("cannot create a hard link here: %v", err)
		}
	}
	for _, name := range sortedNames(tr.symlinks) {
		if err := os.Symlink(filepath.FromSlash(tr.symlinks[name]), filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			t.Skipf("cannot create a symbolic link here: %v", err)
		}
	}
	if tr.setup != nil {
		tr.setup(t, dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root, dir
}

func sortedNames(m map[string]string) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// at renders a valid unit with the given id and path, followed by extra
// fields.
func at(id, path string, fields ...string) string {
	s := "  - id: " + id + "\n    path: " + strconv.Quote(path) + "\n    intent: i\n    scope: global\n    audience: [agent]\n"
	for _, field := range fields {
		for _, line := range strings.Split(strings.TrimRight(field, "\n"), "\n") {
			s += "    " + line + "\n"
		}
	}
	return s
}

// sha is the SHA-256 digest of content in hexadecimal, computed here and
// not by the code under test.
func sha(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// dirSHA is the SHA-256 digest of a directory as SPEC §4.21.1 defines it,
// computed here: one line per file, sorted bytewise. files maps a path
// relative to the directory to its content.
func dirSHA(files map[string]string) string {
	var lines []string
	for name, content := range files {
		lines = append(lines, name+"\x00"+sha(content)+"\n")
	}
	sort.Strings(lines)
	return sha(strings.Join(lines, ""))
}

func hash(value string) string {
	return "content_hash: {algorithm: sha256, value: \"" + value + "\"}"
}

const signed = "trust: {content_integrity: {signing: {enabled: true, method: jws, key_id: k1}}}"

// envelope is a signature envelope that parses. The file system rules read
// its form only, so the key and the signature are placeholders.
func envelope(keyID string) string {
	return `{"key_id":"` + keyID + `","algorithm":"EdDSA","public_key":"AAAA","signature":"AAAA"}`
}

// fileCase is one tree and one manifest, and whether the rule is reported
// for them.
type fileCase struct {
	name string
	tree tree
	src  string
	hit  bool
	// opts changes the options; Root is always the tree.
	opts func(*validate.Options)
}

type fileRule struct {
	code     diag.Code
	severity diag.Severity
	cases    []fileCase
}

func (c fileCase) run(t *testing.T) []diag.Diagnostic {
	t.Helper()
	root, _ := c.tree.build(t, c.src)
	m, parseDiags := manifest.Parse([]byte(c.src), document.Limits{})
	if m == nil {
		t.Fatalf("the test manifest is refused: %v", parseDiags)
	}
	opts := validate.Options{Root: root}
	if c.opts != nil {
		c.opts(&opts)
	}
	return validate.Validate(m, opts)
}

// TestFileRules has one entry per file system rule. Each rule has trees
// where it must be reported, with its severity, and trees close to them
// where it must not.
func TestFileRules(t *testing.T) {
	for _, r := range fileRules {
		t.Run(string(r.code), func(t *testing.T) {
			for _, c := range r.cases {
				t.Run(c.name, func(t *testing.T) {
					diags := c.run(t)
					var found []diag.Diagnostic
					for _, d := range diags {
						if d.Code == r.code {
							found = append(found, d)
						}
					}
					if !c.hit {
						if len(found) > 0 {
							t.Errorf("must not be reported: %v", found)
						}
						return
					}
					if len(found) == 0 {
						t.Fatalf("not reported; got %v", diags)
					}
					for _, d := range found {
						if d.Severity != r.severity {
							t.Errorf("severity = %s, want %s: %v", d.Severity, r.severity, d)
						}
						if d.Message == "" {
							t.Errorf("a diagnostic needs a message: %+v", d)
						}
					}
				})
			}
		})
	}
}

// TestEveryFileSystemCodeHasARule reads the code registry and fails when a
// code of the file system rules has no entry in the table, so a rule cannot
// be added without a test.
func TestEveryFileSystemCodeHasARule(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "../diag/codes.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	tested := map[string]bool{}
	for _, r := range fileRules {
		if tested[string(r.code)] {
			t.Errorf("code %q has two entries in the rule table", r.code)
		}
		tested[string(r.code)] = true
		hit, miss := false, false
		for _, c := range r.cases {
			hit, miss = hit || c.hit, miss || !c.hit
		}
		if !hit {
			t.Errorf("code %q has no case where it is reported", r.code)
		}
		if !miss {
			t.Errorf("code %q has no case where it is not reported", r.code)
		}
	}
	seen := 0
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST || gen.Doc == nil || !strings.Contains(gen.Doc.Text(), "file system rules") {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			value, err := strconv.Unquote(vs.Values[0].(*ast.BasicLit).Value)
			if err != nil {
				t.Fatal(err)
			}
			seen++
			if vs.Doc == nil {
				t.Errorf("code %s has no documentation", vs.Names[0].Name)
			}
			if !tested[value] {
				t.Errorf("code %s (%q) has no entry in the rule table", vs.Names[0].Name, value)
			}
		}
	}
	if seen == 0 {
		t.Fatal("found no codes of the file system rules in ../diag/codes.go")
	}
	if seen != len(fileRules) {
		t.Errorf("the registry has %d codes of the file system rules, the rule table has %d entries", seen, len(fileRules))
	}
}

// fileCodes returns the codes of the file system rules.
func fileCodes() map[diag.Code]bool {
	codes := map[diag.Code]bool{}
	for _, r := range fileRules {
		codes[r.code] = true
	}
	return codes
}

// TestNilRootChangesNothing: with no root the file system rules do not run,
// whatever the other new options hold, and the diagnostics are exactly
// those of the static rules. The two golden files under
// conformance/testdata pin the same for the whole upstream suite.
func TestNilRootChangesNothing(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	sources := []string{one(), one(hash(sha("x"))), root(signed), doc("", at("a", "missing.md"), at("b", "missing.md"))}
	for _, r := range rules {
		for _, c := range r.cases {
			sources = append(sources, c.src)
		}
	}
	codes := fileCodes()
	for _, src := range sources {
		m, _ := manifest.Parse([]byte(src), document.Limits{MaxBytes: 16 << 20, MaxNodes: 8_000_000})
		if m == nil {
			continue
		}
		plain := validate.Validate(m, validate.Options{})
		other := validate.Validate(m, validate.Options{
			ManifestPath: "../elsewhere/knowledge.yaml",
			Context:      cancelled,
			Files:        validate.FileLimits{MaxEntries: 1, MaxDirEntries: 1, MaxHashBytes: 1},
		})
		if !reflect.DeepEqual(plain, other) {
			t.Fatalf("options that need a root changed the result without one:\n%v\n%v", plain, other)
		}
		for _, d := range plain {
			if codes[d.Code] {
				t.Fatalf("a file system code without a root: %v", d)
			}
		}
	}
}

// TestSameTreeSameDiagnostics: two runs over one tree give the same list in
// the same order.
func TestSameTreeSameDiagnostics(t *testing.T) {
	src := doc(signed,
		at("a", "docs/a.md", hash(sha("other"))),
		at("b", "docs/A.md"),
		at("c", "missing/x.md"),
		at("d", "docs"),
		at("e", "docs/a.md"),
		at("f", "what?.md"),
		at("g", "docs/", hash(sha("no"))),
	)
	root, _ := tree{files: map[string]string{"docs/a.md": "a\n", "docs/b.md": "b\n", "knowledge.yaml.sig": "{}"}}.build(t, src)
	m, _ := manifest.Parse([]byte(src), document.Limits{})
	first := validate.Validate(m, validate.Options{Root: root})
	if len(first) < 8 {
		t.Fatalf("the tree should give many diagnostics, got %v", first)
	}
	for i := 0; i < 5; i++ {
		if again := validate.Validate(m, validate.Options{Root: root}); !reflect.DeepEqual(first, again) {
			t.Fatalf("run %d differs:\n%v\n%v", i, first, again)
		}
	}
	for i := 1; i < len(first); i++ {
		a, b := first[i-1], first[i]
		if a.Line > b.Line || (a.Line == b.Line && a.Column > b.Column) {
			t.Fatalf("not sorted by position: %v before %v", a, b)
		}
	}
}

// TestOneFileNamedManyTimesIsReadOnce: the work follows the tree, not the
// length of the unit list. 100,000 units name one file and declare its
// hash. The limits allow one entry to be examined and the bytes of that
// file to be hashed once, so a second lookup or a second read would show
// as a notice that something was skipped.
func TestOneFileNamedManyTimesIsReadOnce(t *testing.T) {
	const units = 100_000
	content := strings.Repeat("0123456789abcdef", 1<<16) // 1 MiB
	src := head + "x-unit: &unit {id: a, path: big.bin, intent: i, scope: global, audience: [agent], content_hash: {algorithm: sha256, value: " + sha(content) + "}}\n" +
		"units:\n" + strings.Repeat("  - *unit\n", units)
	root, _ := tree{files: map[string]string{"big.bin": content, "knowledge.yaml": "x"}}.build(t, src)
	m, parseDiags := manifest.Parse([]byte(src), document.Limits{MaxBytes: 8 << 20, MaxNodes: 4_000_000})
	if m == nil {
		t.Fatal(parseDiags)
	}
	if got := len(m.Units.Value()); got != units {
		t.Fatalf("%d units, want %d", got, units)
	}
	start := time.Now()
	diags := validate.Validate(m, validate.Options{
		Root:           root,
		MaxDiagnostics: 4 * units,
		Files:          validate.FileLimits{MaxEntries: 1, MaxDirEntries: 2, MaxHashBytes: int64(len(content))},
	})
	if elapsed := time.Since(start); elapsed > slowdown*5*time.Second {
		t.Errorf("validating %d units that name one file took %v", units, elapsed)
	}
	duplicates := 0
	for _, d := range diags {
		switch d.Code {
		case diag.DuplicateUnitPath:
			duplicates++
		case diag.DuplicateUnitID:
			// The units are one unit repeated through a YAML alias.
		default:
			t.Fatalf("unexpected diagnostic: %v", d)
		}
	}
	if duplicates != units-1 {
		t.Errorf("%d units reported as naming a file already named, want %d", duplicates, units-1)
	}
}

// TestFileLimits: when a limit is reached or the context ends, the rest is
// not checked, the manifest is not made invalid, and one info notice says
// so.
func TestFileLimits(t *testing.T) {
	files := map[string]string{"a.md": "a\n", "b.md": "b\n", "c.md": "c\n", "d/e.md": "e\n"}
	src := doc("",
		at("a", "a.md", hash(sha("a\n"))),
		at("b", "b.md", hash(sha("b\n"))),
		at("c", "c.md", hash(sha("c\n"))),
		at("e", "d/e.md", hash(sha("e\n"))),
	)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	expired, cancelExpired := context.WithDeadline(context.Background(), time.Unix(0, 0))
	defer cancelExpired()

	cases := []struct {
		name string
		opts validate.Options
		// skipped is whether the notice is expected, and text is a part of
		// its message that says what was counted.
		skipped bool
		text    string
	}{
		{"defaults", validate.Options{}, false, ""},
		{"entries", validate.Options{Files: validate.FileLimits{MaxEntries: 1}}, true, "units whose path was not examined: 3, declared hashes not verified: 3"},
		{"directory entries", validate.Options{Files: validate.FileLimits{MaxDirEntries: 3}}, true, "units whose path could not be compared with the names on disk and was not checked further: 4, declared hashes not verified: 4"},
		{"bytes hashed", validate.Options{Files: validate.FileLimits{MaxHashBytes: 3}}, true, "declared hashes not verified: 3"},
		{"cancelled", validate.Options{Context: cancelled}, true, "the context was cancelled; units whose path was not examined: 4, declared hashes not verified: 4"},
		{"deadline", validate.Options{Context: expired}, true, "the deadline of the context passed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root, _ := tree{files: files}.build(t, src)
			m, _ := manifest.Parse([]byte(src), document.Limits{})
			c.opts.Root = root
			diags := validate.Validate(m, c.opts)
			if diag.HasErrors(diags) || len(diag.WithSeverity(diags, diag.SeverityWarning)) > 0 {
				t.Errorf("a limit must not make the manifest invalid or add a warning: %v", diags)
			}
			var notices []diag.Diagnostic
			for _, d := range diags {
				if d.Code == diag.FileChecksSkipped {
					notices = append(notices, d)
				}
			}
			if !c.skipped {
				if len(notices) != 0 {
					t.Fatalf("nothing was skipped: %v", notices)
				}
				return
			}
			if len(notices) != 1 {
				t.Fatalf("want one notice, got %v", diags)
			}
			if !strings.Contains(notices[0].Message, c.text) {
				t.Errorf("the notice %q does not say %q", notices[0].Message, c.text)
			}
		})
	}
}

// TestHashLimitOfOneUnitIsAnError: content beyond the limits for one unit
// is reported for that unit as an error, because its hash is then never
// verified, however often the validator runs.
func TestHashLimitOfOneUnitIsAnError(t *testing.T) {
	src := doc("", at("a", "a.md", hash(sha("0123456789"))), at("b", "b.md", hash(sha("b"))))
	root, _ := tree{files: map[string]string{"a.md": "0123456789", "b.md": "b"}}.build(t, src)
	m, _ := manifest.Parse([]byte(src), document.Limits{})
	diags := validate.Validate(m, validate.Options{Root: root, Files: validate.FileLimits{Hasher: integrity.Hasher{MaxFileSize: 4}}})
	if len(diags) != 1 || diags[0].Code != diag.ContentHashNotVerified || diags[0].Unit != "a" || diags[0].Severity != diag.SeverityError {
		t.Fatalf("want one content_hash_not_verified for unit a, got %v", diags)
	}
	if !strings.Contains(diags[0].Message, integrity.CodeTooLarge) {
		t.Errorf("the message does not name the code of the limit: %s", diags[0].Message)
	}
}

// TestManifestInASubdirectory: unit paths are relative to the manifest, and
// the rules are confined to its directory even when the root is wider.
func TestManifestInASubdirectory(t *testing.T) {
	src := doc("", at("a", "a.md"), at("up", "link.md"), at("all", ".", hash(sha("no"))))
	tr := tree{
		files:    map[string]string{"top.md": "top\n", "docs/a.md": "a\n", "docs/knowledge.yaml": src},
		symlinks: map[string]string{"docs/link.md": "../top.md"},
	}
	root, _ := tr.build(t, "the manifest of another directory\n")
	m, _ := manifest.Parse([]byte(src), document.Limits{})
	diags := validate.Validate(m, validate.Options{Root: root, ManifestPath: "docs/knowledge.yaml"})
	var got []string
	for _, d := range diags {
		got = append(got, d.Unit+" "+string(d.Code))
	}
	// The link stays inside the root and leaves the manifest's directory.
	want := []string{"up path_symlink_escapes_root", "all hash_covers_manifest"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// TestManifestNeedNotExist: a manifest that is not saved yet is validated
// against the directory it will sit in.
func TestManifestNeedNotExist(t *testing.T) {
	src := doc("", at("a", "a.md"), at("b", "b.md"))
	root, dir := tree{files: map[string]string{"a.md": "a\n"}}.build(t, src)
	if err := os.Remove(filepath.Join(dir, "knowledge.yaml")); err != nil {
		t.Fatal(err)
	}
	m, _ := manifest.Parse([]byte(src), document.Limits{})
	diags := validate.Validate(m, validate.Options{Root: root})
	if len(diags) != 1 || diags[0].Code != diag.PathNotFound || diags[0].Unit != "b" {
		t.Fatalf("got %v", diags)
	}
}

// TestPathOfAManifestBuiltInCode: Parse refuses a path that breaks the
// lexical rule, so only a manifest built in code can hold one. The file
// system rules report it with the code of that rule and look nothing up.
func TestPathOfAManifestBuiltInCode(t *testing.T) {
	root, _ := tree{}.build(t, "x")
	cases := map[string]diag.Code{
		"../outside.md":  diag.PathEscapesRoot,
		"/etc/passwd":    diag.PathAbsolute,
		`a\b.md`:         diag.PathBackslash,
		"https://h/x.md": diag.PathHasScheme,
		"a/%2e%2e/b.md":  diag.PathPercentEncoded,
		"a\x00.md":       diag.PathControlCharacter,
	}
	for p, code := range cases {
		m := &manifest.Manifest{Units: manifest.Some([]manifest.Unit{{
			ID:   manifest.Some("a"),
			Path: manifest.Some(p),
			ContentHash: manifest.Some(manifest.Hash{
				Algorithm: manifest.Some("sha256"),
				Value:     manifest.Some(sha("x")),
			}),
		}})}
		diags := validate.Validate(m, validate.Options{Root: root})
		var got []diag.Code
		for _, d := range diags {
			if d.Code == code || fileCodes()[d.Code] {
				got = append(got, d.Code)
				if d.Severity != diag.SeverityError {
					t.Errorf("%q: %v is not an error", p, d)
				}
			}
		}
		if !reflect.DeepEqual(got, []diag.Code{code, diag.ContentHashNotVerified}) && !reflect.DeepEqual(got, []diag.Code{diag.ContentHashNotVerified, code}) {
			t.Errorf("%q: got %v, want %s and %s", p, got, code, diag.ContentHashNotVerified)
		}
	}
}

// FuzzUnitPath gives the file system rules any text as a unit path, in a
// manifest built in code so that the lexical rule of Parse is not in the
// way. Nothing panics, two runs agree, a path the lexical rule refuses is
// reported with that rule's code, and nothing outside the root is read: the
// file beside the root is never reported as found. A path the rules have
// nothing to say about is, for the root, the file its cleaned form names:
// the rules work on the cleaned path and must not describe another file
// than the one the operating system opens.
func FuzzUnitPath(f *testing.F) {
	for _, seed := range []string{"a.md", "docs/a.md", "docs/", ".", "./", "a/../a.md", "../outside.md", "/abs", "A.MD", "what?.md",
		"aux.txt", "docs//a.md", "a.md/", "a.md/x", "link.md", "out.md", "docs/./a.md", "é.md", "e\u0301.md", "a\\b", "C:/x", "%2e%2e/x", "a\x00b", strings.Repeat("d/", 300) + "x",
		"docs/../a.md", "docs/..", "ld/../a.md", "ld/..", "ld/../docs/a.md", "missing/../a.md", "a.md/../a.md", "ld/sub/../a.md", "docs/sub/../../ld/../a.md"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, p string) {
		dir := filepath.Join(t.TempDir(), "root")
		for name, content := range map[string]string{"a.md": "a\n", "docs/a.md": "a\n", "docs/sub/b.md": "b\n", "knowledge.yaml": "x"} {
			full := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "..", "outside.md"), []byte("outside\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		// Links are part of the tree where the platform has them.
		os.Symlink("a.md", filepath.Join(dir, "link.md"))
		os.Symlink(filepath.Join("..", "outside.md"), filepath.Join(dir, "out.md"))
		os.Symlink(filepath.Join("docs", "sub"), filepath.Join(dir, "ld"))
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()

		m := &manifest.Manifest{Units: manifest.Some([]manifest.Unit{{
			ID:   manifest.Some("a"),
			Path: manifest.Some(p),
			ContentHash: manifest.Some(manifest.Hash{
				Algorithm: manifest.Some("sha256"),
				Value:     manifest.Some(sha("outside\n")),
			}),
		}})}
		first := validate.Validate(m, validate.Options{Root: root})
		if again := validate.Validate(m, validate.Options{Root: root}); !reflect.DeepEqual(first, again) {
			t.Fatalf("two runs differ for %q:\n%v\n%v", p, first, again)
		}
		code, _ := manifest.CheckPath(p)
		verified := p != ""
		aboutPath := false
		for _, d := range first {
			aboutPath = aboutPath || strings.HasPrefix(string(d.Code), "path_")
			if d.Code == diag.ContentHashMismatch || d.Code == diag.ContentHashNotVerified || d.Code == diag.HashCoversManifest {
				verified = false
			}
			if code != "" && fileCodes()[d.Code] && d.Code != diag.ContentHashNotVerified {
				t.Fatalf("%q breaks the lexical rule %s and was still looked up: %v", p, code, d)
			}
		}
		if code != "" && !diag.Has(first, code) {
			t.Fatalf("%q breaks the lexical rule %s, which is not reported: %v", p, code, first)
		}
		// The declared hash is that of the file beside the root. No path
		// may verify against it.
		if verified {
			t.Fatalf("%q verified against the content of a file outside the root: %v", p, first)
		}
		if p != "" && !aboutPath {
			written, errWritten := root.Stat(filepath.FromSlash(p))
			cleaned, errCleaned := root.Stat(filepath.FromSlash(path.Clean(p)))
			if errWritten != nil || errCleaned != nil || !os.SameFile(written, cleaned) {
				t.Fatalf("no rule reports the path %q, and the root does not open its cleaned form for it: %v, %v\n%v", p, errWritten, errCleaned, first)
			}
		}
	})
}

var update = flag.Bool("update", false, "rewrite the golden file with the current diagnostics, and the signature file of the project tree")

// projectSigningSeed is the seed of the Ed25519 key that signs the manifest
// of the project tree. It is a test key: the seed is this text, anyone can
// read it, and the key must never sign or be trusted for anything else.
const projectSigningSeed = "dkcp test key, not a secret 0001"

// projectSigningKeyID is the key id in the signature file. The manifest of
// the tree names an older one, parcel-2025, on purpose: that is the
// signature_key_id_mismatch line of the golden file.
const projectSigningKeyID = "parcel-2026"

// projectSignature signs the manifest of the project tree with the test
// key and returns the content of its signature file. Ed25519 signatures
// are deterministic, so the same manifest always gives the same bytes.
func projectSignature(t *testing.T, manifestBytes []byte) []byte {
	t.Helper()
	if len(projectSigningSeed) != ed25519.SeedSize {
		t.Fatalf("the seed has %d bytes, want %d", len(projectSigningSeed), ed25519.SeedSize)
	}
	// The signature package reads a private key from a PKCS#8 PEM file and
	// from nothing else, so the seed takes that way in.
	der, err := x509.MarshalPKCS8PrivateKey(ed25519.NewKeyFromSeed([]byte(projectSigningSeed)))
	if err != nil {
		t.Fatal(err)
	}
	key, err := signature.ParsePrivateKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := signature.Sign(manifestBytes, signature.Signer{KeyID: projectSigningKeyID, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	return envelope
}

// TestProjectTreeSignatureFile shows where the signature file of the
// project tree comes from: it is the manifest of the tree signed with the
// test key above, by the signature package's own signer, byte for byte.
// The file verifies against the manifest.
//
// Run with -update after the manifest of the tree changes, to sign it
// again. The test is before TestProjectTree, which reads the file.
func TestProjectTreeSignatureFile(t *testing.T) {
	const manifestFile = "testdata/files/project/knowledge.yaml"
	const signatureFile = manifestFile + signature.EnvelopeSuffix
	src, err := os.ReadFile(manifestFile)
	if err != nil {
		t.Fatal(err)
	}
	want := projectSignature(t, src)
	if *update {
		if err := os.WriteFile(signatureFile, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(signatureFile)
	if err != nil {
		t.Fatalf("%v (run the test with -update to create it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s is not the manifest signed with the test key (run with -update to sign it again):\n--- got\n%s--- want\n%s", signatureFile, got, want)
	}
	r := signature.Verify(src, got)
	if !r.Verified || len(r.Candidates) != 1 || r.Candidates[0].KeyID != projectSigningKeyID {
		t.Errorf("the signature file does not verify against the manifest: %+v", r)
	}
}

// TestProjectTree validates the committed tree under testdata/files/project
// against its manifest and compares every diagnostic, without its message,
// with the golden file. The tree is a small project with the usual slips: a
// file edited after its hash was written, a name in another letter case, a
// file not written yet, a directory named without its slash, one file named
// by two units, a stale size and a signature made with a newer key than the
// manifest names. The digests in the manifest were computed with shasum;
// the signature file is made by TestProjectTreeSignatureFile.
//
// Run with -update to accept new diagnostics.
func TestProjectTree(t *testing.T) {
	const dir, golden = "testdata/files/project", "testdata/files/project.golden"
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	src, err := root.ReadFile("knowledge.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m, parseDiags := manifest.Parse(src, document.Limits{})
	if m == nil || len(parseDiags) != 0 {
		t.Fatalf("the manifest must parse cleanly: %v", parseDiags)
	}
	if static := validate.Validate(m, validate.Options{}); len(static) != 0 {
		t.Fatalf("the manifest must pass the static rules, so that every line of the golden file is a file system rule: %v", static)
	}
	var b strings.Builder
	for _, d := range validate.Validate(m, validate.Options{Root: root}) {
		line := fmt.Sprintf("%-7s %-28s %3d:%-3d %-38s %s", d.Severity, d.Code, d.Line, d.Column, d.Path, d.Unit)
		b.WriteString(strings.TrimRight(line, " ") + "\n")
	}
	got := b.String()
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run the test with -update to create it)", err)
	}
	if got != string(want) {
		t.Errorf("the diagnostics differ from %s (run with -update to accept):\n--- got\n%s--- want\n%s", golden, got, want)
	}
}
