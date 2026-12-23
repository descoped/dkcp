package dkcp_test

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The vendored upstream material must stay byte for byte what upstream
// published: conformance results mean nothing if a fixture was edited.
func TestVendoredUpstreamIsUnchanged(t *testing.T) {
	for _, dir := range []string{"conformance/upstream", "testdata/corpus/upstream"} {
		t.Run(dir, func(t *testing.T) {
			want := readSums(t, filepath.Join(dir, "SHA256SUMS"))
			got := map[string]string{}
			err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() || d.Name() == "SHA256SUMS" || d.Name() == "PROVENANCE.md" {
					return nil
				}
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				rel, err := filepath.Rel(dir, path)
				if err != nil {
					return err
				}
				sum := sha256.Sum256(data)
				got["./"+filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(want) == 0 {
				t.Fatal("SHA256SUMS is empty")
			}
			for name, sum := range want {
				switch g, ok := got[name]; {
				case !ok:
					t.Errorf("%s: listed in SHA256SUMS but missing", name)
				case g != sum:
					t.Errorf("%s: content changed", name)
				}
			}
			for name := range got {
				if _, ok := want[name]; !ok {
					t.Errorf("%s: not listed in SHA256SUMS", name)
				}
			}
		})
	}
}

func readSums(t *testing.T, path string) map[string]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sums := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		sum, name, ok := strings.Cut(sc.Text(), "  ")
		if !ok {
			t.Fatalf("%s: malformed line %q", path, sc.Text())
		}
		sums[name] = sum
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return sums
}
