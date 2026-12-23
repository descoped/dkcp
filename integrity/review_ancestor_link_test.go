package integrity

import (
	"os"
	"path/filepath"
	"testing"
)

// Review finding: the walk refuses an entry that became a symbolic link
// after it was listed (TestEntryReplacedByLink), but only for the last
// component of the path. Every file is opened by its full path from the
// root, so a directory that was listed and checked a moment ago can be
// replaced by a link before its files are opened. The open then follows the
// link, sameEntry looks the same path up through the same link and finds
// the same file, and content from outside the unit enters the digest under
// a path inside it.
//
// SPEC §4.21.1: "symlinks not followed". HashDir: "Symbolic links inside
// the directory are not followed and contribute nothing".
func TestReviewAncestorReplacedByLink(t *testing.T) {
	root, dir := newTree(t, map[string]string{
		"unit/sub/x.md": "inside the unit\n",
		"other/x.md":    "outside the unit\n",
	})
	// What the unit hashes to when unit/sub/x.md holds the bytes of
	// other/x.md: the digest a followed link produces.
	followed, _ := newTree(t, map[string]string{"unit/sub/x.md": "outside the unit\n"})
	wantNot, err := HashDir(bg, followed, "unit", SHA256)
	if err != nil {
		t.Fatal(err)
	}

	w, err := Hasher{}.newWalker(bg, root, "unit", SHA256)
	if err != nil {
		t.Fatal(err)
	}
	swapped := false
	w.beforeOpen = func(osName string) {
		// unit and unit/sub have been listed and checked. Just before the
		// file in unit/sub is opened, unit/sub becomes a link to ../other.
		if swapped || osName != filepath.Join("unit", "sub", "x.md") {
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
	if err == nil {
		if got == wantNot {
			t.Fatalf("the walk followed a symbolic link below the unit: digest %s is that of other/x.md under the path sub/x.md", got)
		}
		t.Fatalf("the walk returned %s without an error although unit/sub became a symbolic link", got)
	}
}
