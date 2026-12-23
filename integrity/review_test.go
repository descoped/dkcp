package integrity

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestDirectoryUnitAboveALinkIsOneDirectory is the review's input: a
// directory unit path that goes up from a symbolic link. The root resolved
// "link/.." as the operating system does (the parent of the link's target),
// and the walk then built the path of each child with filepath.Join, which
// reads "link/../x.md" as "x.md". The names were listed from one directory
// and the bytes were read from another, and Verify reported "verified" for
// files that are not the unit's.
//
// Rule: the names and the bytes of a directory unit come from one
// directory, the one the file system opens for the unit path. SPEC §14.1
// (SPEC.md:3943) refuses only a ".." that leaves the root.
func TestDirectoryUnitAboveALinkIsOneDirectory(t *testing.T) {
	root, dir := newTree(t, map[string]string{
		// The unit: link/.. is the directory a.
		"a/x.md":      "the unit's file\n",
		"a/b/keep.md": "keep\n",
		// Twins at the root, with other bytes.
		"x.md":      "not the unit's file\n",
		"b/keep.md": "keep\n",
	})
	if err := os.Symlink(filepath.Join("a", "b"), filepath.Join(dir, "link")); err != nil {
		t.Skipf("cannot create a symbolic link here: %v", err)
	}
	// The premise: the root reads link/../x.md as a/x.md. (Not built with
	// filepath.Join, which would clean the path as text.)
	data, err := root.ReadFile(filepath.FromSlash("link/../x.md"))
	if err != nil || string(data) != "the unit's file\n" {
		t.Skipf("link/../x.md is read as %q, %v: this system resolves .. as text", data, err)
	}

	want, err := HashDir(bg, root, "a", SHA256)
	if err != nil {
		t.Fatal(err)
	}
	for _, unit := range []string{"link/..", "link/../", "link/../.", "a/b/..", "./link/.."} {
		got, err := HashDir(bg, root, unit, SHA256)
		if err != nil || got != want {
			t.Errorf("HashDir(%s) = %s, %v, want the digest of a, %s", unit, got, err, want)
		}
		if r := Verify(bg, root, unit, want); !r.Verified() {
			t.Errorf("Verify(%s) with the digest of a: %+v", unit, r)
		}
	}

	// The file unit at the same place is the same file.
	file, err := HashFile(bg, root, "link/../x.md", SHA256)
	if sum, _ := Sum(SHA256, []byte("the unit's file\n")); err != nil || file != sum {
		t.Errorf("HashFile(link/../x.md) = %s, %v, want %s", file, err, sum)
	}

	// The digest of the twins is a mismatch for the unit.
	twins, _ := newTree(t, map[string]string{"x.md": "not the unit's file\n", "b/keep.md": "keep\n"})
	wrong, err := HashDir(bg, twins, ".", SHA256)
	if err != nil {
		t.Fatal(err)
	}
	if r := Verify(bg, root, "link/..", wrong); r.Status != StatusMismatch || r.Observed != want {
		t.Errorf("Verify(link/..) with the digest of the files at the root: %+v, want a mismatch that observed %s", r, want)
	}

	// An error names the unit path as it was given, not a cleaned form that
	// would point at the root.
	_, err = Hasher{MaxFileSize: 1}.HashDir(bg, root, "link/..", SHA256)
	var e *Error
	if codeOf(err) != CodeTooLarge || !errors.As(err, &e) || e.Path != "link/../x.md" && e.Path != "link/../b/keep.md" {
		t.Errorf("error = %v, want %s with a path under link/..", err, CodeTooLarge)
	}
}

// TestFileUnitAboveALinkIsNotTheManifest is the review's input: the unit
// path was compared with the manifest path after path.Clean, which reads
// "link/../knowledge.yaml" as the manifest. The file is a/knowledge.yaml,
// another directory's manifest and ordinary content (finding I1).
//
// Rule: a file is the manifest when it is the same file, never because its
// path is spelled alike.
func TestFileUnitAboveALinkIsNotTheManifest(t *testing.T) {
	root, dir := newTree(t, map[string]string{
		"knowledge.yaml":   "the manifest\n",
		"a/knowledge.yaml": "another directory's manifest\n",
		"a/b/keep.md":      "keep\n",
	})
	if err := os.Symlink(filepath.Join("a", "b"), filepath.Join(dir, "link")); err != nil {
		t.Skipf("cannot create a symbolic link here: %v", err)
	}
	if data, err := root.ReadFile(filepath.FromSlash("link/../knowledge.yaml")); err != nil || string(data) != "another directory's manifest\n" {
		t.Skipf("link/../knowledge.yaml is read as %q, %v: this system resolves .. as text", data, err)
	}
	want, _ := Sum(SHA256, []byte("another directory's manifest\n"))
	got, err := HashFile(bg, root, "link/../knowledge.yaml", SHA256)
	if err != nil || got != want {
		t.Fatalf("HashFile(link/../knowledge.yaml) = %v, %v, want %s: the file is a/knowledge.yaml, not the manifest", got, err, want)
	}
	// The directory that holds it is ordinary content too.
	if _, err := HashDir(bg, root, "link/..", SHA256); err != nil {
		t.Errorf("HashDir(link/..): %v", err)
	}
	// And the manifest is still found under any spelling of its own path.
	for _, unit := range []string{"knowledge.yaml", "a/../knowledge.yaml", "link/../../knowledge.yaml", "."} {
		if _, err := Hash(bg, root, unit, SHA256); codeOf(err) != CodeCoversManifest {
			t.Errorf("Hash(%s): %v, want code %s", unit, err, CodeCoversManifest)
		}
	}
}

// TestAncestorReplacedByLinkIsNotFollowed is the review's input: a
// directory below the unit that was listed and checked, and is replaced by
// a symbolic link before its files are opened. Every file was opened by its
// full path from the root, so the open followed the link and content from
// outside the unit entered the digest under a path inside it.
//
// Rule: every entry is opened by its name through the handle of the
// directory it was listed in, so nothing that happens to the path of that
// directory redirects the open (SPEC §4.21.1: "symlinks not followed").
func TestAncestorReplacedByLinkIsNotFollowed(t *testing.T) {
	root, dir := newTree(t, map[string]string{
		"unit/sub/x.md":      "inside the unit\n",
		"unit/sub/deep/y.md": "deeper\n",
		"other/x.md":         "outside the unit\n",
		"other/deep/y.md":    "outside too\n",
	})
	// The unit as it was listed.
	want, err := HashDir(bg, root, "unit", SHA256)
	if err != nil {
		t.Fatal(err)
	}

	w, err := Hasher{}.newWalker(bg, root, "unit", SHA256)
	if err != nil {
		t.Fatal(err)
	}
	swapped := false
	w.beforeOpen = func(osName string) {
		// unit and unit/sub have been listed. Just before the first entry
		// of unit/sub is opened, unit/sub becomes a link to ../other.
		if swapped || filepath.Dir(osName) != filepath.Join("unit", "sub") {
			return
		}
		swapped = true
		sub := filepath.Join(dir, "unit", "sub")
		if err := os.Rename(sub, filepath.Join(dir, "moved")); err != nil {
			t.Error(err)
		}
		if err := os.Symlink(filepath.Join("..", "other"), sub); err != nil {
			t.Skipf("cannot create a symbolic link here: %v", err)
		}
	}
	got, _, err := w.run("unit", wantEither)
	if !swapped {
		t.Fatal("the directory was never swapped: the test did not test anything")
	}
	// The handle still names the directory that was listed, wherever it
	// was moved to, so the digest is that of the unit as listed. An error
	// would be a correct answer too; a digest with other bytes is not.
	if err == nil && got != want {
		t.Fatalf("digest %s, want %s: the walk read files that are not in the directory it listed", got, want)
	}
}

// Rule: the check that a unit does not hold the manifest compares files, so
// a manifest path that cannot be looked up ends the run. A path that does
// not exist is no manifest and no error.
func TestManifestPathThatCannotBeLookedUpEndsTheRun(t *testing.T) {
	root, _ := newTree(t, map[string]string{"knowledge.yaml": "k\n", "unit/a.md": "abc"})
	for manifest, code := range map[string]string{
		"../knowledge.yaml":         CodeEscapesRoot,
		"/etc/knowledge.yaml":       CodeEscapesRoot,
		"know\x00ledge.yaml":        CodeUnreadable,
		"missing/knowledge.yaml":    "",
		"unit/a.md/knowledge.yaml":  "",
		"./knowledge.yaml":          "",
		"unit/../knowledge.yaml":    "",
		"unit/../other/missing.yml": "",
	} {
		h := Hasher{Manifest: manifest}
		_, err := h.HashDir(bg, root, "unit", SHA256)
		if codeOf(err) != code {
			t.Errorf("Manifest %q: error = %v, want code %q", manifest, err, code)
		}
		if r := h.Verify(bg, root, "unit/a.md", Digest{SHA256, abcSHA256}); r.Verified() != (code == "") {
			t.Errorf("Manifest %q: Verify = %+v", manifest, r)
		}
	}
	// A manifest named by another spelling of its path is still the manifest.
	for _, manifest := range []string{"./knowledge.yaml", "unit/../knowledge.yaml"} {
		if _, err := (Hasher{Manifest: manifest}).Hash(bg, root, ".", SHA256); codeOf(err) != CodeCoversManifest {
			t.Errorf("Manifest %q: %v, want code %s", manifest, err, CodeCoversManifest)
		}
	}
}

// Finding L2 of docs/findings-inbox/leaf-review.md, confirmed: a regular
// file whose bytes are a directory's entry list has that directory's
// digest, because SPEC §4.21.1 hashes both in one domain. This test pins
// today's answer; the digest cannot change without breaking every other
// implementation. A path written with a trailing slash is not affected: the
// operating system refuses to open a file by such a path.
func TestFileAndDirectoryDigestsShareOneDomain(t *testing.T) {
	root, dir := newTree(t, map[string]string{"unit/a.md": "abc"})
	declared, err := HashDir(bg, root, "unit", SHA256)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "unit")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unit"), []byte("a.md\x00"+abcSHA256+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := Verify(bg, root, "unit", declared); !r.Verified() {
		t.Errorf("a file with the bytes of the entry list: %+v, want verified (open, L2)", r)
	}
	if r := Verify(bg, root, "unit/", declared); r.Code != CodeNotFound {
		t.Errorf("the same file by a path with a trailing slash: %+v, want code %s", r, CodeNotFound)
	}
	// A caller that knows the unit is a directory can say so.
	if _, err := HashDir(bg, root, "unit", SHA256); codeOf(err) != CodeNotDirectory {
		t.Errorf("HashDir of the file: %v, want code %s", err, CodeNotDirectory)
	}
}

// Finding L4 of docs/findings-inbox/leaf-review.md, confirmed on a volume
// that ignores case: two names that differ only in case are two entries of
// a directory digest on one volume and one entry on another, so a tree that
// holds both has two digests.
func TestNamesThatDifferOnlyInCaseAreOneEntryOnSomeVolumes(t *testing.T) {
	root, dir := newTree(t, map[string]string{"unit/README.md": "upper\n"})
	if err := os.WriteFile(filepath.Join(dir, "unit", "readme.md"), []byte("lower\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "unit"))
	if err != nil {
		t.Fatal(err)
	}
	line := func(name, content string) string {
		d, _ := Sum(SHA256, []byte(content))
		return name + "\x00" + d.Value + "\n"
	}
	two, _ := Sum(SHA256, []byte(line("README.md", "upper\n")+line("readme.md", "lower\n")))
	got, err := HashDir(bg, root, "unit", SHA256)
	if err != nil {
		t.Fatal(err)
	}
	switch len(entries) {
	case 2:
		t.Log("this volume keeps both names")
		if got != two {
			t.Errorf("digest %s, want %s", got, two)
		}
	case 1:
		// The second write went into the first file, which keeps its name.
		t.Logf("this volume ignores case: the directory holds %q only", entries[0].Name())
		one, _ := Sum(SHA256, []byte(line(entries[0].Name(), "lower\n")))
		if got != one || got == two {
			t.Errorf("digest %s, want %s, the digest of the one entry", got, one)
		}
	default:
		t.Fatalf("%d entries", len(entries))
	}
}

// Finding L3 of docs/findings-inbox/leaf-review.md: a symbolic link in a
// directory unit contributes nothing to the digest, and the same tree
// checked out by Git with core.symlinks=false (the default on Windows
// without the right to make links) holds a regular file in its place,
// whose content is the target of the link. That file is an entry, so the
// tree has two digests.
//
// The two digests are those of a run on macOS: a repository with unit/a.md
// ("abc") and unit/link.md -> a.md, cloned with and without
// core.symlinks=false, each hashed with expected.sh of the proposed
// vectors. A run on Windows is not made.
func TestLinkCheckedOutAsAFileChangesTheDigest(t *testing.T) {
	const (
		withLink = "a792bd06752e01b405b161662293054ffe36687527ee856a13d91785e227fa11"
		asFile   = "63eb3e6a46af70c0f4f5b5528b85352c8a1158808ec5d7b53bfaa7ea5344a056"
	)
	root, dir := newTree(t, map[string]string{
		"linked/unit/a.md":       "abc",
		"flattened/unit/a.md":    "abc",
		"flattened/unit/link.md": "a.md",
	})
	if got, err := HashDir(bg, root, "flattened/unit", SHA256); err != nil || got.Value != asFile {
		t.Errorf("the link checked out as a file: %v, %v, want %s", got, err, asFile)
	}
	if err := os.Symlink("a.md", filepath.Join(dir, "linked", "unit", "link.md")); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	if got, err := HashDir(bg, root, "linked/unit", SHA256); err != nil || got.Value != withLink {
		t.Errorf("the link as a link: %v, %v, want %s", got, err, withLink)
	}
}
