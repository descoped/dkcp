package federation

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// symlink creates a symbolic link under dir and skips the test where the
// system does not allow one (Windows without the privilege).
func symlink(t *testing.T, target, dir, name string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, full); err != nil {
		t.Skipf("symbolic links are not available: %v", err)
	}
}

const mirrored = `local_mirror: "./mirrors/a.yaml"`

// Rule: a mirror path that leaves the root directory through a symbolic
// link is refused by the operating system, and the url is not fetched in
// its place.
func TestMirrorSymlinkLeavingTheRoot(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside.yaml")
	if err := os.WriteFile(outside, []byte(doc("outside")), 0o644); err != nil {
		t.Fatal(err)
	}
	root := tree(t, map[string]string{"knowledge.yaml": doc("hub")})
	symlink(t, outside, root.Name(), "mirrors/a.yaml")
	f := newFake(nil).serve("a", doc("a-from-url"))
	res := resolve(t, doc("hub", ref("a", mirrored)), Options{Root: root, Fetcher: f})
	a := only(t, res, "a")
	if a.State != StateMirrorRefused || a.Cause != CauseEscapesRoot || a.Manifest != nil || a.Bytes() != nil {
		t.Errorf("a: %s (%s)", a.State, a.Cause)
	}
	if asked := f.asked(); len(asked) != 0 {
		t.Errorf("the url was fetched in place of the refused mirror: %v", asked)
	}
}

// Rule: a symbolic link that stays inside the root directory is followed.
func TestMirrorSymlinkInsideTheRoot(t *testing.T) {
	root := tree(t, map[string]string{"store/a-v2.yaml": doc("a-v2")})
	symlink(t, filepath.Join("..", "store", "a-v2.yaml"), root.Name(), "mirrors/a.yaml")
	res := resolve(t, doc("hub", ref("a", mirrored)), Options{Root: root})
	a := only(t, res, "a")
	if a.State != StateResolvedMirror || a.Manifest.Project.Value() != "a-v2" || a.MirrorPath != "mirrors/a.yaml" {
		t.Errorf("a: %s (%s %s)", a.State, a.Cause, a.Detail)
	}
}

// Rule: a link to nothing is a file that does not exist, so the url is
// fetched (SPEC §3.6, resolution order 2).
func TestMirrorDanglingSymlink(t *testing.T) {
	root := tree(t, map[string]string{"knowledge.yaml": doc("hub")})
	symlink(t, "nowhere.yaml", root.Name(), "mirrors/a.yaml")
	f := newFake(nil).serve("a", doc("a-from-url"))
	res := resolve(t, doc("hub", ref("a", mirrored)), Options{Root: root, Fetcher: f})
	if a := only(t, res, "a"); a.State != StateResolvedURL {
		t.Errorf("a: %s (%s)", a.State, a.Cause)
	}
}

// Rule: a mirror is held to the size limit of a fetched manifest, and a
// mirror over it is not replaced by the url.
func TestMirrorTooLarge(t *testing.T) {
	root := tree(t, map[string]string{
		"mirrors/a.yaml": strings.Repeat("#", 500) + "\n" + doc("a"),
		"mirrors/b.yaml": strings.Repeat("#", 499-len(doc("b"))) + "\n" + doc("b"),
	})
	f := newFake(nil).serve("a", doc("a-from-url"))
	res := resolve(t, doc("hub", ref("a", mirrored), ref("b", `local_mirror: "./mirrors/b.yaml"`)),
		Options{Root: root, Fetcher: f, Limits: Limits{MaxBytes: 500}})
	if a := only(t, res, "a"); a.State != StateTooLarge || a.MirrorPath != "mirrors/a.yaml" {
		t.Errorf("a: %s", a.State)
	}
	// A file of exactly the limit is read.
	if b := only(t, res, "b"); b.State != StateResolvedMirror || len(b.Bytes()) != 500 {
		t.Errorf("b: %s, %d bytes", b.State, len(b.Bytes()))
	}
	if asked := f.asked(); len(asked) != 0 {
		t.Errorf("requests: %v", asked)
	}
}

// Rule: local_mirror is relative to the manifest that declares it. For a
// primary manifest in a subdirectory of the root, that is the subdirectory.
func TestMirrorRelativeToThePrimary(t *testing.T) {
	root := tree(t, map[string]string{
		"team/mirrors/a.yaml": doc("a-of-team"),
		"mirrors/a.yaml":      doc("a-of-root"),
	})
	primary := parse(t, doc("hub", ref("a", mirrored)))
	res, err := Resolve(t.Context(), Primary{Manifest: primary, Path: "team/knowledge.yaml"}, Options{At: day, Root: root})
	if err != nil {
		t.Fatal(err)
	}
	a := only(t, res, "a")
	if a.State != StateResolvedMirror || a.MirrorPath != "team/mirrors/a.yaml" || a.Manifest.Project.Value() != "a-of-team" {
		t.Errorf("a: %s from %q", a.State, a.MirrorPath)
	}
}

// Rule: a mirror that holds the primary manifest's own bytes is the primary
// manifest: a cycle, whatever the entry's url says.
func TestMirrorThatIsThePrimary(t *testing.T) {
	primary := doc("hub", ref("a", `local_mirror: "./knowledge.yaml"`))
	root := tree(t, map[string]string{"knowledge.yaml": primary})
	res := resolve(t, primary, Options{Root: root, Follow: FollowAll})
	a := only(t, res, "a")
	if a.State != StateCycle || a.SameAs != primaryIndex || a.Manifest != nil {
		t.Errorf("a: %s", a.State)
	}
	if len(res.Sources) != 1 {
		t.Errorf("the entries of the primary manifest were read again:\n%s", states(res))
	}
}

// Rule: the signature file of a mirror is the file beside it, read under
// the limit of an envelope. A file that cannot be read is "not known",
// never "unsigned".
func TestMirrorSignatureFile(t *testing.T) {
	root := tree(t, map[string]string{
		"mirrors/signed.yaml":       doc("signed"),
		"mirrors/signed.yaml.sig":   `{"key_id":"k"}`,
		"mirrors/unsigned.yaml":     doc("unsigned"),
		"mirrors/huge.yaml":         doc("huge"),
		"mirrors/huge.yaml.sig":     strings.Repeat("s", int(MaxSignatureBytes)+1),
		"mirrors/dir.yaml":          doc("dir"),
		"mirrors/dir.yaml.sig/keep": "",
	})
	entry := func(name string) string { return ref(name, `local_mirror: "./mirrors/`+name+`.yaml"`) }
	res := resolve(t, doc("hub", entry("signed"), entry("unsigned"), entry("huge"), entry("dir")), Options{Root: root})
	for id, want := range map[string]SignatureState{
		"signed": SignatureFound, "unsigned": SignatureAbsent, "huge": SignatureUnavailable, "dir": SignatureUnavailable,
	} {
		s := only(t, res, id)
		if s.State != StateResolvedMirror || s.SignatureState != want || s.SignatureFrom != "mirrors/"+id+".yaml.sig" {
			t.Errorf("%s: %s, signature %s at %q (%s)", id, s.State, s.SignatureState, s.SignatureFrom, s.SignatureCause)
		}
	}
	if got := string(only(t, res, "signed").Signature); got != `{"key_id":"k"}` {
		t.Errorf("signature bytes: %q", got)
	}
	if got := only(t, res, "huge").SignatureCause; got != string(StateTooLarge) {
		t.Errorf("huge: cause %q", got)
	}
}

// Rule: the path rule is applied to a mirror path whatever built the
// manifest. Each of these is refused before any file is opened, by its text
// alone, so the result is the same on every system: a backslash and a drive
// letter are refused on Unix too, where they could be part of a file name.
func TestMirrorPathRule(t *testing.T) {
	root := tree(t, map[string]string{"mirrors/a.yaml": doc("a")})
	for mirror, cause := range map[string]string{
		"../outside.yaml":         "path_escapes_root",
		"mirrors/../../a.yaml":    "path_escapes_root",
		"/etc/passwd":             "path_absolute",
		"//host/share/a.yaml":     "path_absolute",
		"mirrors\\a.yaml":         "path_backslash",
		"\\mirrors\\a.yaml":       "path_backslash",
		"..\\outside.yaml":        "path_backslash",
		"\\\\host\\share\\a.yaml": "path_backslash",
		"C:\\mirrors\\a.yaml":     "path_backslash",
		"C:/mirrors/a.yaml":       "path_has_scheme",
		"C:mirrors/a.yaml":        "path_has_scheme",
		"c:a.yaml":                "path_has_scheme",
		"file:mirrors/a.yaml":     "path_has_scheme",
		"mirrors/%2e%2e/a.yaml":   "path_percent_encoded",
		"mirrors%5Ca.yaml":        "path_percent_encoded",
		"mirrors/a.yaml\x00.yaml": "path_control_character",
	} {
		built := &manifest.Manifest{Manifests: manifest.Some([]manifest.ManifestRef{
			{ID: manifest.Some("a"), URL: manifest.Some(site("a")), LocalMirror: manifest.Some(mirror)},
		})}
		f := newFake(nil).serve("a", doc("a-from-url"))
		res, err := Resolve(t.Context(), Primary{Manifest: built}, Options{At: day, Root: root, Fetcher: f})
		if err != nil {
			t.Fatal(err)
		}
		a := only(t, res, "a")
		if a.State != StateMirrorRefused || a.Cause != cause {
			t.Errorf("%q: %s (%s), want %s (%s)", mirror, a.State, a.Cause, StateMirrorRefused, cause)
		}
		if len(f.asked()) != 0 {
			t.Errorf("%q: the url was fetched", mirror)
		}
	}
}

// Rule: a local_mirror that the parser refused is refused by Resolve too,
// for a caller that resolves a manifest in spite of its errors. It never
// reads as "no mirror": the url is not fetched in its place.
func TestMirrorRefusedByTheParserIsNotSkipped(t *testing.T) {
	root := tree(t, map[string]string{"mirrors/a.yaml": doc("a")})
	for written, cause := range map[string]string{
		`"mirrors\\a.yaml"`:      "path_backslash",
		`"C:\\mirrors\\a.yaml"`:  "path_backslash",
		`"C:/mirrors/a.yaml"`:    "path_has_scheme",
		`"../mirrors/a.yaml"`:    "path_escapes_root",
		`"/mirrors/a.yaml"`:      "path_absolute",
		`[mirrors/a.yaml]`:       CauseMirrorNotText,
		`{path: mirrors/a.yaml}`: CauseMirrorNotText,
	} {
		// The manifest is used whatever the parser reported.
		m, _ := manifest.Parse([]byte(doc("hub", ref("a", "local_mirror: "+written))), document.Limits{})
		if m == nil {
			t.Fatalf("%s: no manifest", written)
		}
		f := newFake(nil).serve("a", doc("a-from-url"))
		res, err := Resolve(t.Context(), Primary{Manifest: m}, Options{At: day, Root: root, Fetcher: f})
		if err != nil {
			t.Fatal(err)
		}
		a := only(t, res, "a")
		if a.State != StateMirrorRefused || a.Cause != cause {
			t.Errorf("%s: %s (%s), want %s (%s)", written, a.State, a.Cause, StateMirrorRefused, cause)
		}
		if len(f.asked()) != 0 {
			t.Errorf("%s: the url was fetched", written)
		}

		// With no root directory no mirror is consulted, whatever it says.
		res, err = Resolve(t.Context(), Primary{Manifest: m}, Options{At: day, Fetcher: f})
		if err != nil {
			t.Fatal(err)
		}
		if a := only(t, res, "a"); a.State != StateResolvedURL || !a.MirrorIgnored {
			t.Errorf("%s with no root: %s, mirror ignored %v", written, a.State, a.MirrorIgnored)
		}
	}
}
