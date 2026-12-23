package integrity

import (
	"os"
	"path/filepath"
	"testing"
)

// Review finding: a directory unit path that goes up from a symbolic link
// is resolved two ways in one run. The root resolves "link/.." as the
// operating system does: the parent of the link's target. The walk then
// builds the path of each child with filepath.Join, which cleans
// "link/../x.md" to "x.md" as text. So the names are listed from one
// directory and the bytes are read from another.
//
// SPEC §14.1 (SPEC.md:3943) refuses only ".." paths that leave the root;
// this one stays inside.
//
// The effect on Verify is a wrong "verified": the digest covers the twin
// files at the root, while a reader of link/../x.md gets the file in a.
func TestReviewDirectoryUnitAboveALink(t *testing.T) {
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
	// The premise: the root reads link/../x.md as a/x.md.
	// (Not filepath.Join, which would clean the path as text.)
	data, err := root.ReadFile(filepath.FromSlash("link/../x.md"))
	if err != nil || string(data) != "the unit's file\n" {
		t.Fatalf("link/../x.md read as %q, %v: the premise of the test does not hold here", data, err)
	}

	want, err := HashDir(bg, root, "a", SHA256)
	if err != nil {
		t.Fatal(err)
	}
	got, err := HashDir(bg, root, "link/..", SHA256)
	if err != nil {
		// A refusal would be a correct answer too.
		return
	}
	if got != want {
		t.Errorf("HashDir(link/..) = %s, want the digest of a, %s", got, want)
	}

	// The file unit at the same place is read correctly, so the two disagree.
	file, err := HashFile(bg, root, "link/../x.md", SHA256)
	if err != nil {
		t.Fatal(err)
	}
	if sum, _ := Sum(SHA256, []byte("the unit's file\n")); file != sum {
		t.Errorf("HashFile(link/../x.md) = %s, want %s", file, sum)
	}

	// Verify accepts the digest of the twins for the unit.
	twins, _ := newTree(t, map[string]string{"x.md": "not the unit's file\n", "b/keep.md": "keep\n"})
	wrong, err := HashDir(bg, twins, ".", SHA256)
	if err != nil {
		t.Fatal(err)
	}
	if r := Verify(bg, root, "link/..", wrong); r.Verified() {
		t.Errorf("Verify(link/..) is verified for the digest of files outside the unit: %+v", r)
	}
}

// The same cause in the manifest check: the unit path is compared with the
// manifest path after path.Clean, which reads "link/../knowledge.yaml" as
// the manifest. The file is a/knowledge.yaml, another directory's manifest
// and ordinary content (finding I1). The refusal is on the safe side, but
// its code is wrong and the unit cannot be verified.
func TestReviewFileUnitAboveALinkIsNotTheManifest(t *testing.T) {
	root, dir := newTree(t, map[string]string{
		"knowledge.yaml":   "the manifest\n",
		"a/knowledge.yaml": "another directory's manifest\n",
		"a/b/keep.md":      "keep\n",
	})
	if err := os.Symlink(filepath.Join("a", "b"), filepath.Join(dir, "link")); err != nil {
		t.Skipf("cannot create a symbolic link here: %v", err)
	}
	want, _ := Sum(SHA256, []byte("another directory's manifest\n"))
	got, err := HashFile(bg, root, "link/../knowledge.yaml", SHA256)
	if err != nil || got != want {
		t.Fatalf("HashFile(link/../knowledge.yaml) = %v, %v, want %s: the file is a/knowledge.yaml, not the manifest", got, err, want)
	}
}
