package integrity

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
)

const vectorDir = "../conformance/proposed/vectors/content-hash/"

// The number of vectors the file holds. A test that reads fewer has lost
// cases.
const wantContentHashVectors = 59

// The number of vectors marked open: they pin today's answer on a point the
// spec leaves open.
const wantOpenContentHashVectors = 1

type vectorFile struct {
	Tree      string   `json:"tree"`
	TreePaths []string `json:"tree_paths"`
	Vectors   []vector `json:"vectors"`
}

type vector struct {
	Name      string       `json:"name"`
	Files     []vectorNode `json:"files"`
	Manifest  string       `json:"manifest"`
	Path      string       `json:"path"`
	Algorithm string       `json:"algorithm"`
	Declared  *string      `json:"declared"`
	Expect    string       `json:"expect"`
	Digest    string       `json:"digest"`
	Code      string       `json:"code"`
	Hints     []string     `json:"hints"`
	// Open marks a vector that pins today's answer on a point the spec
	// leaves open.
	Open bool `json:"open"`
	// SkipOn names the operating systems the vector is not run on.
	SkipOn []string `json:"skip_on"`
}

type vectorNode struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	Symlink   string `json:"symlink"`
	Directory bool   `json:"directory"`
}

func readVectorFile(t *testing.T) vectorFile {
	t.Helper()
	data, err := os.ReadFile(vectorDir + "content-hash.json")
	if err != nil {
		t.Fatal(err)
	}
	var file vectorFile
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	return file
}

func openRoot(t *testing.T, dir string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}

// materialise creates the tree of a vector in a new directory and returns
// it. The root sits one level down, so that a link to "../outside" stays
// inside the test's own directory.
func materialise(t *testing.T, nodes []vectorNode) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "root")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range nodes {
		p := filepath.Join(dir, filepath.FromSlash(n.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		var err error
		switch {
		case n.Directory:
			err = os.MkdirAll(p, 0o755)
		case n.Symlink != "":
			if err = os.Symlink(n.Symlink, p); err != nil {
				t.Skipf("cannot create a symbolic link here: %v", err)
			}
		default:
			err = os.WriteFile(p, []byte(n.Content), 0o644)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func codeOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// Rule: digests are computed exactly as SPEC §4.21.1 defines them, and
// Verify reports match, mismatch with the observed digest, or an error code
// (findings T4 and T2). The expected digests come from find, sort and
// shasum, not from this package.
func TestConformanceContentHashVectors(t *testing.T) {
	file := readVectorFile(t)
	ran, open := 0, 0
	for _, v := range file.Vectors {
		if v.Open {
			open++
		}
		t.Run(v.Name, func(t *testing.T) {
			if slices.Contains(v.SkipOn, runtime.GOOS) {
				t.Skipf("not run on %s", runtime.GOOS)
			}
			dir := vectorDir + file.Tree
			if v.Files != nil {
				dir = materialise(t, v.Files)
			}
			root := openRoot(t, dir)
			h := Hasher{Manifest: v.Manifest}

			if v.Declared != nil {
				checkVerify(t, h, root, v, *v.Declared)
				return
			}
			got, err := h.Hash(bg, root, v.Path, Algorithm(v.Algorithm))
			switch v.Expect {
			case "digest":
				if err != nil {
					t.Fatal(err)
				}
				if got.Value != v.Digest || string(got.Algorithm) != v.Algorithm {
					t.Fatalf("digest = %s, want %s", got, v.Digest)
				}
				checkFileOrDir(t, h, root, v, got)
				// The digest verifies against itself, in any case of hex.
				checkVerify(t, h, root, vector{Path: v.Path, Algorithm: v.Algorithm, Expect: "verified", Digest: v.Digest}, strings.ToUpper(v.Digest))
			case "error":
				if codeOf(err) != v.Code {
					t.Fatalf("error = %v, want code %s", err, v.Code)
				}
				if !got.IsZero() {
					t.Errorf("a digest was returned with the error: %s", got)
				}
				var e *Error
				errors.As(err, &e)
				if e.Observed.Value != v.Digest {
					t.Errorf("Observed = %q, want %q", e.Observed.Value, v.Digest)
				}
				// Verify gives the same code, whatever is declared.
				declared := strings.Repeat("0", Algorithm(v.Algorithm).hexLen())
				checkVerify(t, h, root, v, declared)
			default:
				t.Fatalf("unknown expect %q", v.Expect)
			}
		})
		ran++
	}
	if ran != wantContentHashVectors {
		t.Fatalf("ran %d vectors, want %d", ran, wantContentHashVectors)
	}
	if open != wantOpenContentHashVectors {
		t.Fatalf("%d vectors are marked open, want %d", open, wantOpenContentHashVectors)
	}
}

func checkVerify(t *testing.T, h Hasher, root *os.Root, v vector, declared string) {
	t.Helper()
	r := h.Verify(bg, root, v.Path, Digest{Algorithm: Algorithm(v.Algorithm), Value: declared})
	wantStatus := map[string]Status{"verified": StatusVerified, "mismatch": StatusMismatch, "error": StatusError}[v.Expect]
	if r.Status != wantStatus {
		t.Fatalf("Verify status = %s (code %q, err %v), want %s", r.Status, r.Code, r.Err, wantStatus)
	}
	if r.Code != v.Code {
		t.Errorf("Verify code = %q, want %q", r.Code, v.Code)
	}
	if r.Observed.Value != v.Digest {
		t.Errorf("Verify observed = %q, want %q", r.Observed.Value, v.Digest)
	}
	if r.Verified() != (v.Expect == "verified") {
		t.Errorf("Verified() = %v", r.Verified())
	}
	if (r.Err != nil) != (v.Expect == "error") {
		t.Errorf("Err = %v with status %s", r.Err, r.Status)
	}
	if v.Expect != "error" || !strings.HasPrefix(v.Code, "content_hash_") {
		// The declaration was accepted: it comes back in lower case.
		if want := strings.ToLower(declared); r.Declared.Value != want {
			t.Errorf("Declared = %q, want %q", r.Declared.Value, want)
		}
	}
	if !slices.Equal(r.Hints, v.Hints) && (len(r.Hints) != 0 || len(v.Hints) != 0) {
		t.Errorf("hints = %v, want %v", r.Hints, v.Hints)
	}
}

// checkFileOrDir checks that HashFile and HashDir agree with Hash for the
// kind of thing at the path, and refuse the other kind with a code.
func checkFileOrDir(t *testing.T, h Hasher, root *os.Root, v vector, want Digest) {
	t.Helper()
	info, err := root.Stat(filepath.FromSlash(v.Path))
	if err != nil {
		t.Fatal(err)
	}
	fileDigest, fileErr := h.HashFile(bg, root, v.Path, want.Algorithm)
	dirDigest, dirErr := h.HashDir(bg, root, v.Path, want.Algorithm)
	if info.IsDir() {
		if dirErr != nil || dirDigest != want {
			t.Errorf("HashDir = %s, %v", dirDigest, dirErr)
		}
		if codeOf(fileErr) != CodeNotRegular {
			t.Errorf("HashFile of a directory: %v, want code %s", fileErr, CodeNotRegular)
		}
	} else {
		if fileErr != nil || fileDigest != want {
			t.Errorf("HashFile = %s, %v", fileDigest, fileErr)
		}
		if codeOf(dirErr) != CodeNotDirectory {
			t.Errorf("HashDir of a file: %v, want code %s", dirErr, CodeNotDirectory)
		}
	}
}

// Rule: bytes are bytes (R6). The committed tree must be what the vectors
// were computed from: version control must not have converted the CRLF
// file, dropped the empty file or changed the form of the non-ASCII name.
func TestCommittedTreeIsIntact(t *testing.T) {
	file := readVectorFile(t)
	dir := vectorDir + file.Tree
	var got []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, err := filepath.Rel(dir, p)
			if err != nil {
				return err
			}
			got = append(got, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(got)
	if !sort.StringsAreSorted(file.TreePaths) {
		t.Error("tree_paths is not in bytewise order")
	}
	if !slices.Equal(got, file.TreePaths) {
		t.Fatalf("the tree holds\n  %q\nwant\n  %q", got, file.TreePaths)
	}
	if len(got) != 12 {
		t.Fatalf("the tree holds %d files, want 12", len(got))
	}
	crlf, err := os.ReadFile(filepath.Join(dir, "crlf.txt"))
	if err != nil || !bytes.Equal(crlf, []byte("first line\r\nsecond line\r\n")) {
		t.Errorf("crlf.txt was changed: %q, %v", crlf, err)
	}
	if info, err := os.Stat(filepath.Join(dir, "empty.txt")); err != nil || info.Size() != 0 {
		t.Errorf("empty.txt: %v, %v", info, err)
	}
	if !slices.Contains(got, "bl\u00e5b\u00e6r.md") {
		t.Error("the non-ASCII name is not in NFC")
	}
}

// Rule: HashDir and HashFile give the digest an independent computation
// gives. The vectors hold such values; this test also runs the computation
// (find, sort, shasum) now, on the committed tree and on a tree made here.
func TestMatchesShellComputation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	for _, tool := range []string{"sh", "find", "sort", "sed", "cut", "shasum"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	script, err := filepath.Abs(vectorDir + "expected.sh")
	if err != nil {
		t.Fatal(err)
	}
	made := materialise(t, []vectorNode{
		{Path: "a.txt", Content: "a\n"},
		{Path: "Z.txt", Content: "upper\n"},
		{Path: "dir/b.txt", Content: "b\r\n"},
		{Path: "dir/sub/c with space.txt", Content: ""},
		{Path: "dir.txt", Content: "beside dir\n"},
		{Path: "\u00f8l.md", Content: "\u00f8l\n"},
		{Path: "link", Symlink: "a.txt"},
		{Path: "hollow/inner", Directory: true},
	})
	committed, err := filepath.Abs(vectorDir + "tree")
	if err != nil {
		t.Fatal(err)
	}
	ran := 0
	for _, dir := range []string{committed, made} {
		root := openRoot(t, dir)
		for _, target := range []string{".", "dir", "nested", "a.txt", "README.md"} {
			if _, err := os.Stat(filepath.Join(dir, target)); err != nil {
				continue
			}
			for algorithm, bits := range map[Algorithm]string{SHA256: "256", SHA384: "384", SHA512: "512"} {
				out, err := exec.Command("sh", script, filepath.Join(dir, target), bits).Output()
				if err != nil {
					t.Fatalf("expected.sh: %v", err)
				}
				want := strings.TrimSpace(string(out))
				got, err := Hash(bg, root, target, algorithm)
				if err != nil {
					t.Fatal(err)
				}
				if got.Value != want {
					t.Errorf("%s %s %s: %s, the shell computes %s", dir, target, algorithm, got.Value, want)
				}
				ran++
			}
		}
	}
	// Four targets exist in one tree and three in the other, with three
	// algorithms each.
	if ran != 18 {
		t.Fatalf("compared %d digests, want 18", ran)
	}
}
