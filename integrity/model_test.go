package integrity

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The model is a second statement of the directory digest of SPEC §4.21.1
// that shares no code with the package: the walk is filepath.WalkDir, which
// goes by path and does not follow symbolic links, where the package goes
// by directory handle. A difference between the two is a defect in one of
// them.

// modelDigest returns the SHA-256 digest of the directory dir.
func modelDigest(t *testing.T, dir string) string {
	t.Helper()
	var entries []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil // a directory to walk into, or a link to leave out
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		entries = append(entries, filepath.ToSlash(rel)+"\x00"+hex.EncodeToString(sum[:])+"\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(entries) // Go compares strings byte by byte
	sum := sha256.Sum256([]byte(strings.Join(entries, "")))
	return hex.EncodeToString(sum[:])
}

// modelNames are the names a generated tree draws from. No two differ only
// in case or in Unicode normalization, so the tree is the same on every
// file system; they do differ in how bytewise order and other orders sort
// them.
var modelNames = []string{
	"a", "b", "c.md", "d d", "-e", ".f", "g.txt", "h_h", "i+i", "é.txt", "ø", "zz", "0", "10", "9", "~k", "l,l", "m=m", "æ-n", "o.tar.gz",
	"Q", "Xy", "Zeta.MD", "_r", "É2",
}

// buildModelTree creates a tree under dir from the seed: files with and
// without content, directories, also empty ones, and symbolic links to a
// file, to a directory, to nothing and to a place outside the tree. It
// returns the directories it made, as slash paths relative to dir.
func buildModelTree(t *testing.T, dir string, seed uint64) []string {
	t.Helper()
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	dirs := []string{"."}
	var fill func(rel string, depth int)
	fill = func(rel string, depth int) {
		names := rng.Perm(len(modelNames))[:rng.IntN(7)]
		for _, i := range names {
			name := modelNames[i]
			child := name
			if rel != "." {
				child = rel + "/" + name
			}
			p := filepath.Join(dir, filepath.FromSlash(child))
			switch kind := rng.IntN(10); {
			case kind < 5:
				content := make([]byte, []int{0, 1, 3, 100, 5000, 70_000}[rng.IntN(6)])
				for j := range content {
					content[j] = byte(rng.IntN(256))
				}
				if rng.IntN(3) == 0 {
					content = []byte(strings.Repeat("line\r\n", len(content)/6))
				}
				if err := os.WriteFile(p, content, 0o644); err != nil {
					t.Fatal(err)
				}
			case kind < 8 && depth < 4:
				if err := os.Mkdir(p, 0o755); err != nil {
					t.Fatal(err)
				}
				dirs = append(dirs, child)
				fill(child, depth+1)
			default:
				target := []string{"a", ".", "..", "missing", "../..", filepath.Dir(dir), "g.txt"}[rng.IntN(7)]
				// Where links cannot be made the tree is the smaller for
				// it; the model and the package still read the same tree.
				_ = os.Symlink(target, p)
			}
		}
	}
	fill(".", 0)
	return dirs
}

// hashDirAgreesWithModel builds the tree of the seed and compares HashDir
// with the model for every directory in it, each as a unit of its own.
func hashDirAgreesWithModel(t *testing.T, seed uint64) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "root")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	dirs := buildModelTree(t, dir, seed)
	root := openRoot(t, dir)
	for i, unit := range dirs {
		want := modelDigest(t, filepath.Join(dir, filepath.FromSlash(unit)))
		name := unit
		if i%2 == 1 {
			name += "/" // a trailing slash names the same directory
		}
		got, err := HashDir(bg, root, name, SHA256)
		if err != nil || got.Value != want {
			t.Fatalf("seed %d, unit %q: HashDir = %v, %v; the model says %s", seed, name, got, err, want)
		}
		// Hash chooses the rule by what is on disk, and gives the same.
		if got, err := Hash(bg, root, name, SHA256); err != nil || got.Value != want {
			t.Fatalf("seed %d, unit %q: Hash = %v, %v; the model says %s", seed, name, got, err, want)
		}
	}
}

// Rule: the digest of a directory is the digest the model computes, for
// any tree.
func TestHashDirAgreesWithModel(t *testing.T) {
	for seed := uint64(0); seed < 150; seed++ {
		hashDirAgreesWithModel(t, seed)
	}
}

// FuzzHashDirAgainstModel is the same comparison on trees the fuzzer picks.
func FuzzHashDirAgainstModel(f *testing.F) {
	for _, seed := range []uint64{0, 1, 2, 42, 1 << 40} {
		f.Add(seed)
	}
	f.Fuzz(hashDirAgreesWithModel)
}
