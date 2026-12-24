package compose

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// tree writes the files under a new directory and opens it as a root. The
// root is closed before the directory is removed.
func tree(t *testing.T, files map[string]string) (*os.Root, string) {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root, dir
}

func loadCode(err error) diag.Code {
	var le *LoadError
	if errors.As(err, &le) {
		return le.Code
	}
	if err != nil {
		return "not a LoadError"
	}
	return ""
}

// Rule: a source is a relative reference, resolved against the directory of
// the manifest that declares it, and must stay inside the root.
func TestRootLoaderResolve(t *testing.T) {
	root, _ := tree(t, nil)
	loader := NewRootLoader(root, document.Limits{})
	tests := []struct {
		from, ref string
		want      string
		code      diag.Code
	}{
		{"", "knowledge.yaml", "knowledge.yaml", ""},
		{"", "./a/../knowledge.yaml", "knowledge.yaml", ""},
		{"knowledge.yaml", "./base/knowledge.yaml", "base/knowledge.yaml", ""},
		{"eu/knowledge.yaml", "../platform/knowledge.yaml", "platform/knowledge.yaml", ""},
		{"eu/knowledge.yaml", "base.yaml", "eu/base.yaml", ""},
		{"a/b/c.yaml", "../../d.yaml", "d.yaml", ""},
		{"a/b/c.yaml", "./x:y.yaml", "a/b/x:y.yaml", ""},
		{"knowledge.yaml", "../outside.yaml", "", diag.PathEscapesRoot},
		{"eu/knowledge.yaml", "../../outside.yaml", "", diag.PathEscapesRoot},
		{"", "../knowledge.yaml", "", diag.PathEscapesRoot},
		{"knowledge.yaml", "/etc/passwd", "", diag.PathAbsolute},
		{"knowledge.yaml", "//host/share/k.yaml", "", diag.PathAbsolute},
		{"knowledge.yaml", `base\knowledge.yaml`, "", diag.PathBackslash},
		{"knowledge.yaml", "C:/k.yaml", "", diag.PathHasScheme},
		{"knowledge.yaml", "file:k.yaml", "", diag.PathHasScheme},
		{"knowledge.yaml", "a/%2e%2e/%2E%2E/k.yaml", "", diag.PathPercentEncoded},
		{"knowledge.yaml", "a%2Fk.yaml", "", diag.PathPercentEncoded},
		{"knowledge.yaml", "a\x00.yaml", "", diag.PathControlCharacter},
		{"knowledge.yaml", "https://example.com/knowledge.yaml", "", diag.CompositionRemoteUnsupported},
		{"knowledge.yaml", "http://example.com/knowledge.yaml", "", diag.CompositionRemoteUnsupported},
		{"knowledge.yaml", "file:///etc/passwd", "", diag.CompositionRemoteUnsupported},
		{"knowledge.yaml", "", "", diag.CompositionSourceUnreadable},
		{"knowledge.yaml", ".", "", diag.CompositionSourceUnreadable},
		{"knowledge.yaml", "base/", "", diag.CompositionSourceUnreadable},
	}
	for _, tt := range tests {
		id, err := loader.Resolve(Identity{Name: tt.from}, tt.ref)
		if got := loadCode(err); got != tt.code || id.Name != tt.want || id.Remote {
			t.Errorf("Resolve(%q, %q) = %q, %q; want %q, %q", tt.from, tt.ref, id.Name, got, tt.want, tt.code)
		}
	}
	if _, err := loader.Resolve(Identity{Name: "https://example.com/k.yaml", Remote: true}, "x.yaml"); loadCode(err) != diag.CompositionRemoteUnsupported {
		t.Errorf("a remote base: %v", err)
	}
}

// Rule: only a regular file inside the root is read, and never more than
// the size limit.
func TestRootLoaderRead(t *testing.T) {
	root, dir := tree(t, map[string]string{
		"knowledge.yaml":  "project: p\n",
		"base/k.yaml":     "project: base\n",
		"big.yaml":        strings.Repeat("#", 200),
		"exact.yaml":      strings.Repeat("#", 100),
		"file/inside.txt": "x",
	})
	loader := NewRootLoader(root, document.Limits{MaxBytes: 100})
	tests := []struct {
		name string
		code diag.Code
	}{
		{"knowledge.yaml", ""},
		{"base/k.yaml", ""},
		{"exact.yaml", ""},
		{"big.yaml", diag.TooLarge},
		{"missing.yaml", diag.CompositionSourceNotFound},
		{"missing/k.yaml", diag.CompositionSourceNotFound},
		{"base", diag.CompositionSourceUnreadable},
		{"../" + filepath.Base(dir) + "/knowledge.yaml", diag.PathEscapesRoot},
	}
	for _, tt := range tests {
		data, err := loader.Read(bg, Identity{Name: tt.name})
		if got := loadCode(err); got != tt.code {
			t.Errorf("Read(%q) = %q (%v), want %q", tt.name, got, err, tt.code)
		}
		if tt.code == "" && len(data) == 0 {
			t.Errorf("Read(%q) returned no bytes", tt.name)
		}
	}
	// A file where a directory is expected: nothing is there. Systems
	// differ in the error they give, so both refusals are accepted.
	if _, err := loader.Read(bg, Identity{Name: "knowledge.yaml/k.yaml"}); loadCode(err) != diag.CompositionSourceNotFound &&
		loadCode(err) != diag.CompositionSourceUnreadable {
		t.Errorf("a file used as a directory: %v", err)
	}
	if _, err := loader.Read(bg, Identity{Name: "https://example.com/k.yaml", Remote: true}); loadCode(err) != diag.CompositionRemoteUnsupported {
		t.Errorf("a remote identity: %v", err)
	}
	// The default limit is the document limit.
	if _, err := NewRootLoader(root, document.Limits{}).Read(bg, Identity{Name: "big.yaml"}); err != nil {
		t.Errorf("under the default limit: %v", err)
	}
	var le *LoadError
	_, err := loader.Read(bg, Identity{Name: "missing.yaml"})
	if !errors.As(err, &le) || le.Error() == "" || le.Unwrap() == nil {
		t.Errorf("error = %#v", err)
	}
}

// Rule: a symbolic link that stays inside the root is followed, and one
// that leaves it is refused by the operating system.
func TestRootLoaderSymlinks(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.yaml"), []byte("project: secret\nunits: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, dir := tree(t, map[string]string{
		"knowledge.yaml": doc(includes("source: inside.yaml", "source: escape.yaml")),
		"real.yaml":      doc("", u("a")),
	})
	if err := os.Symlink("real.yaml", filepath.Join(dir, "inside.yaml")); err != nil {
		t.Skipf("cannot create a symbolic link here: %v", err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.yaml"), filepath.Join(dir, "escape.yaml")); err != nil {
		t.Skipf("cannot create a symbolic link here: %v", err)
	}
	loader := NewRootLoader(root, document.Limits{})
	if data, err := loader.Read(bg, Identity{Name: "inside.yaml"}); err != nil || !strings.Contains(string(data), "id: a") {
		t.Errorf("a link inside the root: %v", err)
	}
	if _, err := loader.Read(bg, Identity{Name: "escape.yaml"}); loadCode(err) != diag.PathEscapesRoot {
		t.Errorf("a link that leaves the root: %v", err)
	}
	res := Compose(bg, loader, "knowledge.yaml", Options{})
	checkInvariants(t, res)
	if got := find(res.Diagnostics, diag.PathEscapesRoot); len(got) != 1 || got[0].Severity != diag.SeverityError || res.Manifest != nil {
		t.Errorf("diagnostics = %v", res.Diagnostics)
	}
}

// Rule: a source that is a URL is refused with a code when the loader does
// not fetch. It is never skipped.
func TestRemoteSourceWithoutALoaderForIt(t *testing.T) {
	root, _ := tree(t, map[string]string{
		"knowledge.yaml": doc(includes("source: https://example.com/platform/knowledge.yaml\nas: platform"), u("local")),
	})
	res := Compose(bg, NewRootLoader(root, document.Limits{}), "knowledge.yaml", Options{})
	checkInvariants(t, res)
	wantCodes(t, res, diag.CompositionRemoteUnsupported)
	d := res.Diagnostics[0]
	if d.Severity != diag.SeverityError || d.Source != "knowledge.yaml" || d.Path != "composition.includes[0].source" || d.Line == 0 {
		t.Errorf("diagnostic = %+v", d)
	}
	if len(res.Includes) != 1 || res.Includes[0].Source != -1 || res.Includes[0].Ref != "https://example.com/platform/knowledge.yaml" {
		t.Errorf("includes = %+v", res.Includes)
	}
}

// Rule: every source that is refused or cannot be read fails the
// composition with the code of the refusal, at the include entry.
func TestSourceRefusals(t *testing.T) {
	root, _ := tree(t, map[string]string{"dir/x.yaml": "project: p\n"})
	tests := map[string]diag.Code{
		"missing.yaml":       diag.CompositionSourceNotFound,
		"dir":                diag.CompositionSourceUnreadable,
		"../outside.yaml":    diag.PathEscapesRoot,
		"/abs.yaml":          diag.PathAbsolute,
		`back\slash.yaml`:    diag.PathBackslash,
		"a/%2e%2e/b.yaml":    diag.PathPercentEncoded,
		"C:/drive.yaml":      diag.PathHasScheme,
		"ftp://host/k.yaml":  diag.CompositionRemoteUnsupported,
		"https://host/k.yml": diag.CompositionRemoteUnsupported,
	}
	for source, code := range tests {
		entry := doc("composition:\n  includes:\n    - source: '" + source + "'\n")
		res := ComposeBytes(bg, NewRootLoader(root, document.Limits{}), "knowledge.yaml", []byte(entry), Options{})
		checkInvariants(t, res)
		if got := codesOf(res.Diagnostics); len(got) != 1 || got[0] != code || res.Diagnostics[0].Severity != diag.SeverityError {
			t.Errorf("source %q: diagnostics = %v, want %s", source, res.Diagnostics, code)
		}
	}
}

// Rule: ComposeBytes composes the bytes it is given; the loader is not asked
// to read the manifest again.
func TestComposeBytes(t *testing.T) {
	loader := newMem(map[string]string{
		"sub/knowledge.yaml": "this is not what was verified",
		"sub/base.yaml":      doc("", u("a")),
	})
	res := ComposeBytes(bg, loader, "sub/knowledge.yaml", []byte(doc(includes("source: base.yaml"), u("local"))), Options{})
	checkInvariants(t, res)
	wantIDs(t, res, "a", "local")
	if loader.reads["sub/knowledge.yaml"] != 0 || res.Sources[0].ID.Name != "sub/knowledge.yaml" {
		t.Errorf("reads = %v, entry = %v", loader.reads, res.Sources[0].ID)
	}
	if res := ComposeBytes(bg, loader, "../k.yaml", nil, Options{}); !diag.Has(res.Diagnostics, diag.PathEscapesRoot) {
		t.Errorf("diagnostics = %v", res.Diagnostics)
	}
	if res := Compose(bg, loader, "../k.yaml", Options{}); !diag.Has(res.Diagnostics, diag.PathEscapesRoot) {
		t.Errorf("diagnostics = %v", res.Diagnostics)
	}
}

// Rule: the path of an included unit is rewritten to be relative to the
// composing manifest, and the provenance keeps the path as written with the
// manifest it is relative to.
func TestPathsAreRebased(t *testing.T) {
	root, _ := tree(t, map[string]string{
		"eu/knowledge.yaml": doc(includes("source: ./base/knowledge.yaml\nas: base", "source: ../platform/knowledge.yaml\nas: platform")+
			"  overrides:\n    - id: platform:moved\n      path: local/moved.md\n", u("local")),
		"eu/base/knowledge.yaml": doc(includes("source: deep/k.yaml"), "  - id: a\n    path: docs/a.md\n    intent: i\n", "  - id: dir\n    path: docs/\n    intent: i\n",
			// Not a URL: a path whose second segment ends in a colon. It is
			// rebased like any other, so it cannot name a file of the
			// composing manifest's own tree.
			"  - id: odd\n    path: \"d/a://../../keys.md\"\n    intent: i\n"),
		"eu/base/deep/k.yaml":           doc("", "  - id: d\n    path: x/../d.md\n    intent: i\n"),
		"platform/knowledge.yaml":       doc(includes("source: shared/k.yaml"), "  - id: p\n    path: p.md\n    intent: i\n", "  - id: moved\n    path: old.md\n    intent: i\n"),
		"platform/shared/k.yaml":        doc("", "  - id: s\n    path: s.md\n    intent: i\n", "  - id: nopath\n    intent: i\n"),
		"platform/shared/unrelated.txt": "x",
	})
	res := Compose(bg, NewRootLoader(root, document.Limits{}), "eu/knowledge.yaml", Options{})
	checkInvariants(t, res)
	if res.Manifest == nil {
		t.Fatalf("diagnostics = %v", res.Diagnostics)
	}
	tests := []struct {
		id, path, declared, base, location string
	}{
		{"base:a", "base/docs/a.md", "docs/a.md", "eu/base/knowledge.yaml", "eu/base/docs/a.md"},
		{"base:dir", "base/docs/", "docs/", "eu/base/knowledge.yaml", "eu/base/docs/"},
		{"base:d", "base/deep/d.md", "x/../d.md", "eu/base/deep/k.yaml", "eu/base/deep/d.md"},
		{"base:odd", "base/keys.md", "d/a://../../keys.md", "eu/base/knowledge.yaml", "eu/base/keys.md"},
		{"platform:p", "../platform/p.md", "p.md", "platform/knowledge.yaml", "platform/p.md"},
		{"platform:s", "../platform/shared/s.md", "s.md", "platform/shared/k.yaml", "platform/shared/s.md"},
		{"platform:nopath", "", "", "platform/shared/k.yaml", ""},
		// A path written on an override is relative to the file the
		// override is in.
		{"platform:moved", "local/moved.md", "local/moved.md", "eu/knowledge.yaml", "eu/local/moved.md"},
		{"local", "local.md", "local.md", "eu/knowledge.yaml", "eu/local.md"},
	}
	for _, tt := range tests {
		un, p := unitOf(t, res, tt.id)
		if un.Path.Value() != tt.path || p.DeclaredPath != tt.declared || res.Sources[p.PathBase].ID.Name != tt.base {
			t.Errorf("%s: path %q, declared %q relative to %q; want %q, %q, %q",
				tt.id, un.Path.Value(), p.DeclaredPath, res.Sources[p.PathBase].ID.Name, tt.path, tt.declared, tt.base)
		}
		at := slices.Index(ids(res), tt.id)
		if where, found := res.Location(at); where.Name != tt.location || where.Remote || found != (tt.location != "") {
			t.Errorf("%s: location %q (%v), want %q", tt.id, where.Name, found, tt.location)
		}
	}
	if _, found := res.Location(-1); found {
		t.Error("a location for unit -1")
	}
	if _, found := res.Location(len(res.Units)); found {
		t.Error("a location past the last unit")
	}
	// A unit outside the directory of the composing manifest has a path
	// that the lexical rule refuses, so it cannot be opened there by
	// mistake.
	if un, _ := unitOf(t, res, "platform:p"); firstCode(manifest.CheckPath(un.Path.Value())) != diag.PathEscapesRoot {
		t.Errorf("path %q passes the path rule", un.Path.Value())
	}
}

func firstCode(code diag.Code, _ string) diag.Code { return code }

// Rule: with a loader that accepts it, a remote manifest is composed like a
// local one. The path of its units becomes an absolute URL, which no reader
// of local files can open by mistake.
func TestRemoteSourceThroughALoader(t *testing.T) {
	const platform = "https://example.com/kcp/platform/knowledge.yaml"
	base := doc(includes("source: ./auth/knowledge.yaml\nas: auth"), "  - id: x\n    path: docs/x.md\n    intent: i\n")
	loader := newMem(map[string]string{
		"knowledge.yaml": doc(includes("source: "+platform+"\nas: platform\n"+pin("sha256", sha256Of(base))), u("local")),
		platform:         base,
		"https://example.com/kcp/platform/auth/knowledge.yaml": doc("", "  - id: login\n    path: login.md\n    intent: i\n"),
	})
	res := Compose(bg, loader, "knowledge.yaml", Options{})
	checkInvariants(t, res)
	wantIDs(t, res, "platform:auth:login", "platform:x", "local")
	x, p := unitOf(t, res, "platform:x")
	if x.Path.Value() != "https://example.com/kcp/platform/docs/x.md" || p.DeclaredPath != "docs/x.md" ||
		!res.Sources[p.Source].ID.Remote || p.Integrity != Verified {
		t.Errorf("x: path %q, provenance %+v", x.Path.Value(), p)
	}
	login, p := unitOf(t, res, "platform:auth:login")
	if login.Path.Value() != "https://example.com/kcp/platform/auth/login.md" || p.Integrity != Unverified {
		t.Errorf("login: path %q, provenance %+v", login.Path.Value(), p)
	}
	if where, found := res.Location(slices.Index(ids(res), "platform:x")); !found || !where.Remote || where.Name != x.Path.Value() {
		t.Errorf("location = %+v", where)
	}
	if firstCode(manifest.CheckPath(x.Path.Value())) != diag.PathHasScheme {
		t.Error("the path of a remote unit passes the path rule")
	}
	if res.Sources[1].ID != (Identity{Name: platform, Remote: true}) || res.Sources[1].ID.String() != platform {
		t.Errorf("source = %+v", res.Sources[1].ID)
	}
}

// Rule: a remote manifest cannot include a local file, whatever the loader
// would resolve the reference to.
func TestRemoteManifestCannotIncludeALocalFile(t *testing.T) {
	const remote = "https://example.com/knowledge.yaml"
	loader := localizingLoader{newMem(map[string]string{
		"knowledge.yaml": doc(includes("source: " + remote)),
		remote:           doc(includes("source: secrets.yaml")),
		"secrets.yaml":   doc("", u("secret")),
	})}
	res := Compose(bg, loader, "knowledge.yaml", Options{})
	checkInvariants(t, res)
	got := find(res.Diagnostics, diag.PathEscapesRoot)
	if len(got) != 1 || got[0].Source != remote || res.Manifest != nil || loader.reads["secrets.yaml"] != 0 {
		t.Errorf("diagnostics = %v, reads = %v", res.Diagnostics, loader.reads)
	}
}

// localizingLoader resolves the references of a remote manifest to local
// names, which no sound loader does.
type localizingLoader struct{ *memLoader }

func (l localizingLoader) Resolve(from Identity, ref string) (Identity, error) {
	if from.Remote {
		return Identity{Name: ref}, nil
	}
	return l.memLoader.Resolve(from, ref)
}

// Rule: a loader error that carries no code is reported as unreadable.
func TestLoaderErrorWithoutCode(t *testing.T) {
	loader := failingLoader{newMem(map[string]string{"knowledge.yaml": doc(includes("source: a.yaml", "source: b.yaml"))})}
	res := Compose(bg, loader, "knowledge.yaml", Options{})
	checkInvariants(t, res)
	wantCodes(t, res, diag.CompositionSourceUnreadable, diag.CompositionSourceUnreadable)
}

type failingLoader struct{ *memLoader }

func (l failingLoader) Resolve(from Identity, ref string) (Identity, error) {
	if ref == "a.yaml" {
		return Identity{}, errors.New("plain error")
	}
	return l.memLoader.Resolve(from, ref)
}

func (l failingLoader) Read(ctx context.Context, id Identity) ([]byte, error) {
	if id.Name == "b.yaml" {
		return nil, &LoadError{}
	}
	return l.memLoader.Read(ctx, id)
}

// growingFile is a file that is longer when it is read than Stat said.
type growingFile struct {
	fs.File
	data strings.Reader
}

func (f *growingFile) Read(p []byte) (int, error) { return f.data.Read(p) }

// Rule: a file that grows while it is read is refused when it passes the
// limit, and is never cut short: the first part of a manifest is another
// manifest.
func TestFileThatGrowsWhileItIsRead(t *testing.T) {
	small, err := fstest.MapFS{"a.yaml": {Data: []byte("project: p\n")}}.Open("a.yaml")
	if err != nil {
		t.Fatal(err)
	}
	l := NewRootLoader(nil, document.Limits{MaxBytes: 100})
	for size, refused := range map[int]bool{100: false, 101: true, 5000: true} {
		data, err := l.readOpen(&growingFile{File: small, data: *strings.NewReader(strings.Repeat("x", size))}, "a.yaml")
		var le *LoadError
		if refused && (!errors.As(err, &le) || le.Code != diag.TooLarge || data != nil) {
			t.Errorf("%d bytes: %d read, %v", size, len(data), err)
		}
		if !refused && (err != nil || len(data) != size) {
			t.Errorf("%d bytes: %d read, %v", size, len(data), err)
		}
	}
}
