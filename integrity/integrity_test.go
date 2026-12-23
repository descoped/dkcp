package integrity

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// newTree creates files under a new root directory and opens it. A name
// that ends in "/" is an empty directory.
func newTree(t *testing.T, files map[string]string) (*os.Root, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "root")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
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
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return openRoot(t, dir), dir
}

const (
	emptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	// SHA-256 of "abc", FIPS 180-4 appendix B.1.
	abcSHA256 = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
)

// Rule: a declared content_hash is an exact algorithm name and the hex
// digest of that algorithm; hex case does not matter and is written lower.
func TestParse(t *testing.T) {
	upper := strings.ToUpper(abcSHA256)
	valid := []struct {
		algorithm, value, want string
	}{
		{"sha256", abcSHA256, abcSHA256},
		{"sha256", upper, abcSHA256},
		{"sha256", abcSHA256[:10] + upper[10:], abcSHA256},
		{"sha384", strings.Repeat("aB", 48), strings.Repeat("ab", 48)},
		{"sha512", strings.Repeat("0F", 64), strings.Repeat("0f", 64)},
	}
	for _, c := range valid {
		d, err := Parse(c.algorithm, c.value)
		if err != nil {
			t.Errorf("Parse(%s, %s): %v", c.algorithm, c.value, err)
			continue
		}
		if string(d.Algorithm) != c.algorithm || d.Value != c.want {
			t.Errorf("Parse(%s, %s) = %+v", c.algorithm, c.value, d)
		}
		if d.String() != c.algorithm+":"+c.want || d.IsZero() {
			t.Errorf("String = %q", d.String())
		}
	}
	invalid := []struct {
		algorithm, value, code string
	}{
		{"", abcSHA256, CodeAlgorithmUnsupported},
		{"md5", "900150983cd24fb0d6963f7d28e17f72", CodeAlgorithmUnsupported},
		{"sha1", "a9993e364706816aba3e25717850c26c9cd0d89d", CodeAlgorithmUnsupported},
		{"SHA256", abcSHA256, CodeAlgorithmUnsupported},
		{"sha-256", abcSHA256, CodeAlgorithmUnsupported},
		{"sha256 ", abcSHA256, CodeAlgorithmUnsupported},
		{"sha3-256", abcSHA256, CodeAlgorithmUnsupported},
		{"sha256", "", CodeValueMalformed},
		{"sha256", abcSHA256[:63], CodeValueMalformed},
		{"sha256", abcSHA256 + "0", CodeValueMalformed},
		{"sha256", " " + abcSHA256[1:], CodeValueMalformed},
		{"sha256", "g" + abcSHA256[1:], CodeValueMalformed},
		{"sha256", "0x" + abcSHA256[2:], CodeValueMalformed},
		{"sha256", "sha256:" + abcSHA256[7:], CodeValueMalformed},
		{"sha256", strings.Repeat("\u00e9", 32), CodeValueMalformed},
		{"sha384", abcSHA256, CodeValueMalformed},
		{"sha512", abcSHA256, CodeValueMalformed},
		{"sha256", strings.Repeat("0", 96), CodeValueMalformed},
	}
	for _, c := range invalid {
		d, err := Parse(c.algorithm, c.value)
		if codeOf(err) != c.code {
			t.Errorf("Parse(%q, %q): %v, want code %s", c.algorithm, c.value, err, c.code)
		}
		if !d.IsZero() || d.String() != "" {
			t.Errorf("Parse(%q, %q) returned a digest with the error: %+v", c.algorithm, c.value, d)
		}
	}
}

// Rule: the three algorithms give their standard digests.
func TestSumKnownAnswers(t *testing.T) {
	// FIPS 180-4 examples for "abc".
	want := map[Algorithm]string{
		SHA256: abcSHA256,
		SHA384: "cb00753f45a35e8bb5a03d699ac65007272c32ab0eded1631a8b605a43ff5bed8086072ba1e7cc2358baeca134c825a7",
		SHA512: "ddaf35a193617abacc417349ae20413112e6fa4e89a97ea20a9eeee64b55d39a2192992a274fc1a836ba3c23a3feebbd454d4423643ce80e2a9ac94fa54ca49f",
	}
	root, _ := newTree(t, map[string]string{"abc.txt": "abc"})
	for algorithm, value := range want {
		d, err := Sum(algorithm, []byte("abc"))
		if err != nil || d.Value != value || d.Algorithm != algorithm {
			t.Errorf("Sum(%s) = %+v, %v", algorithm, d, err)
		}
		f, err := HashFile(root, "abc.txt", algorithm)
		if err != nil || f != d {
			t.Errorf("HashFile(%s) = %+v, %v", algorithm, f, err)
		}
		if !algorithm.Supported() || algorithm.hexLen() != len(value) {
			t.Errorf("%s: Supported or hexLen is wrong", algorithm)
		}
	}
	if _, err := Sum("md5", nil); codeOf(err) != CodeAlgorithmUnsupported {
		t.Errorf("Sum(md5): %v", err)
	}
	for _, name := range []string{"HashFile", "HashDir", "Hash"} {
		fn := map[string]func(*os.Root, string, Algorithm) (Digest, error){"HashFile": HashFile, "HashDir": HashDir, "Hash": Hash}[name]
		if _, err := fn(root, "abc.txt", "sha1"); codeOf(err) != CodeAlgorithmUnsupported {
			t.Errorf("%s(sha1): %v", name, err)
		}
	}
}

// Rule: every read is bounded: the size of a file, the sum of the sizes
// under a directory, the number of entries and the depth (rule 5, P7).
func TestLimits(t *testing.T) {
	root, _ := newTree(t, map[string]string{
		"ten.txt":         "0123456789",
		"eleven.txt":      "0123456789a",
		"three/a":         "0123456789",
		"three/b":         "0123456789",
		"three/c":         "0123456789",
		"entries/1":       "",
		"entries/2":       "",
		"entries/sub/3":   "",
		"entries/hollow/": "",
		"deep/1/2/3/f":    "x",
	})
	cases := []struct {
		name string
		h    Hasher
		path string
		code string
	}{
		{"file at the size limit", Hasher{MaxFileSize: 10}, "ten.txt", ""},
		{"file over the size limit", Hasher{MaxFileSize: 10}, "eleven.txt", CodeTooLarge},
		{"file over the limit inside a directory", Hasher{MaxFileSize: 9}, "three", CodeTooLarge},
		{"directory at the total limit", Hasher{MaxTotalSize: 30}, "three", ""},
		{"directory over the total limit", Hasher{MaxTotalSize: 29}, "three", CodeTooLarge},
		{"total limit applies to a single file too", Hasher{MaxTotalSize: 9}, "ten.txt", CodeTooLarge},
		// entries holds 1, 2, sub, sub/3 and hollow: five entries.
		{"directory at the entry limit", Hasher{MaxEntries: 5}, "entries", ""},
		{"directory over the entry limit", Hasher{MaxEntries: 4}, "entries", CodeTooManyFiles},
		{"entry limit of one", Hasher{MaxEntries: 1}, "entries", CodeTooManyFiles},
		// deep/1/2/3 is depth 3 below the unit deep.
		{"directory at the depth limit", Hasher{MaxDepth: 3}, "deep", ""},
		{"directory over the depth limit", Hasher{MaxDepth: 2}, "deep", CodeTreeTooDeep},
		{"defaults", Hasher{}, ".", ""},
		{"negative limits mean the defaults", Hasher{MaxFileSize: -1, MaxTotalSize: -1, MaxEntries: -1, MaxDepth: -1}, ".", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, err := c.h.Hash(root, c.path, SHA256)
			if codeOf(err) != c.code {
				t.Fatalf("error = %v, want code %q", err, c.code)
			}
			if (c.code == "") == d.IsZero() {
				t.Errorf("digest %q with error %v", d, err)
			}
			// Verify reports the same code.
			r := c.h.Verify(root, c.path, Digest{SHA256, emptySHA256})
			if c.code != "" && (r.Status != StatusError || r.Code != c.code) {
				t.Errorf("Verify: %+v", r)
			}
		})
	}
	d := Hasher{}.withDefaults()
	if d.MaxFileSize != 64<<20 || d.MaxTotalSize != 1<<30 || d.MaxEntries != 10000 || d.MaxDepth != 64 || d.Manifest != "knowledge.yaml" {
		t.Errorf("defaults: %+v", d)
	}
}

// Rule: a directory with more entries than the limit is refused without
// reading all of it, and one with exactly the limit is hashed.
func TestEntryLimitOnALargeDirectory(t *testing.T) {
	files := map[string]string{}
	for i := 0; i < 2500; i++ {
		files[fmt.Sprintf("many/%04d", i)] = ""
	}
	root, _ := newTree(t, files)
	if _, err := (Hasher{MaxEntries: 2500}).HashDir(root, "many", SHA256); err != nil {
		t.Fatalf("2500 entries with a limit of 2500: %v", err)
	}
	if _, err := (Hasher{MaxEntries: 2499}).HashDir(root, "many", SHA256); codeOf(err) != CodeTooManyFiles {
		t.Fatalf("2500 entries with a limit of 2499: %v", err)
	}
	if _, err := (Hasher{MaxEntries: 10}).HashDir(root, "many", SHA256); codeOf(err) != CodeTooManyFiles {
		t.Fatalf("2500 entries with a limit of 10: %v", err)
	}
}

// Rule: a file is streamed. A file larger than the read buffer gives the
// same digest as hashing its bytes at once.
func TestLargeFileIsStreamed(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789abcdef"), 40000) // 640 kB, ten buffers
	root, _ := newTree(t, map[string]string{"big.bin": string(data)})
	want, _ := Sum(SHA256, data)
	got, err := HashFile(root, "big.bin", SHA256)
	if err != nil || got != want {
		t.Fatalf("HashFile = %v, %v, want %v", got, err, want)
	}
}

// Rule: crlf_suspected is given for a text file with CRLF and for nothing
// else (finding T2).
func TestTextScan(t *testing.T) {
	cases := []struct {
		name   string
		chunks []string
		want   bool
	}{
		{"empty", nil, false},
		{"lf only", []string{"a\nb\n"}, false},
		{"crlf", []string{"a\r\nb\r\n"}, true},
		{"lone cr", []string{"a\rb\r"}, false},
		{"lf then cr", []string{"a\n\rb"}, false},
		{"crlf across two writes", []string{"a\r", "\nb"}, true},
		{"cr at the end of a write, no lf", []string{"a\r", "b\n"}, false},
		{"cr, empty write, lf", []string{"a\r", "", "\n"}, true},
		{"crlf late in a large text", []string{strings.Repeat("x", 20000), "\r\n"}, true},
		{"nul in the head: binary", []string{"\x89PNG\r\n\x1a\n\x00\x00"}, false},
		{"nul in the head, crlf later", []string{"\x00", "a\r\nb"}, false},
		{"nul at byte 7999: binary", []string{strings.Repeat("x", 7999) + "\x00", "\r\n"}, false},
		{"nul at byte 8000: text", []string{strings.Repeat("x", 8000) + "\x00", "\r\n"}, true},
		{"nul after the head, split writes", []string{strings.Repeat("x", 5000), strings.Repeat("x", 3000), "\x00\r\n"}, true},
		{"nul in the head, split writes", []string{strings.Repeat("x", 5000), strings.Repeat("x", 2999) + "\x00", "\r\n"}, false},
	}
	for _, c := range cases {
		var s textScan
		for _, chunk := range c.chunks {
			if n, err := s.Write([]byte(chunk)); n != len(chunk) || err != nil {
				t.Fatalf("%s: Write = %d, %v", c.name, n, err)
			}
		}
		if got := s.crlfText(); got != c.want {
			t.Errorf("%s: crlfText = %v, want %v", c.name, got, c.want)
		}
	}
}

// Rule: the CRLF hint is found also when the line ending falls on the edge
// of the read buffer, and only a mismatch carries it.
func TestCRLFHintOnBufferEdge(t *testing.T) {
	const buffer = 64 << 10
	edge := strings.Repeat("x", buffer-1) + "\r\n" + "tail\n"
	root, _ := newTree(t, map[string]string{"edge.txt": edge, "lf.txt": "a\nb\n"})
	r := Verify(root, "edge.txt", Digest{SHA256, emptySHA256})
	if r.Status != StatusMismatch || len(r.Hints) != 1 || r.Hints[0] != HintCRLFSuspected {
		t.Fatalf("mismatch with CRLF on the buffer edge: %+v", r)
	}
	ok := Verify(root, "edge.txt", r.Observed)
	if !ok.Verified() || len(ok.Hints) != 0 || ok.Code != "" {
		t.Fatalf("a verified file has no hint: %+v", ok)
	}
	if r := Verify(root, "lf.txt", Digest{SHA256, emptySHA256}); r.Status != StatusMismatch || len(r.Hints) != 0 {
		t.Fatalf("mismatch without CRLF: %+v", r)
	}
}

// Rule: a symbolic link inside a directory unit is never followed, wherever
// it points, and a path component that leaves the root is refused.
func TestSymlinksInsideADirectory(t *testing.T) {
	root, dir := newTree(t, map[string]string{"unit/a.md": "a\n", "other/b.md": "b\n"})
	if err := os.WriteFile(filepath.Join(dir, "..", "outside.txt"), []byte("secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	plain, err := HashDir(root, "unit", SHA256)
	if err != nil {
		t.Fatal(err)
	}
	links := map[string]string{
		"unit/to-outside":   "../../outside.txt",
		"unit/to-absolute":  "/etc/hosts",
		"unit/to-sibling":   "../other/b.md",
		"unit/to-directory": "../other",
		"unit/to-itself":    "to-itself",
		"unit/to-parent":    "..",
		"escape":            "..",
	}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			t.Skipf("cannot create a symbolic link here: %v", err)
		}
	}
	withLinks, err := HashDir(root, "unit", SHA256)
	if err != nil {
		t.Fatalf("links inside the directory must be skipped, not fail: %v", err)
	}
	if withLinks != plain {
		t.Errorf("the links changed the digest: %s, want %s", withLinks, plain)
	}
	for _, p := range []string{"escape", "escape/outside.txt", "unit/to-outside", "unit/to-absolute"} {
		if _, err := Hash(root, p, SHA256); codeOf(err) != CodeEscapesRoot {
			t.Errorf("%s: %v, want code %s", p, err, CodeEscapesRoot)
		}
	}
	// ".." after a link: Unix resolves the link first and the path leaves the
	// root; Windows cleans the path first and finds nothing at unit/outside.txt.
	// Neither reads the file outside.
	if _, err := Hash(root, "unit/to-parent/../outside.txt", SHA256); codeOf(err) != CodeEscapesRoot && codeOf(err) != CodeNotFound {
		t.Errorf("a path through a link to the parent: %v", err)
	}
	// A link that stays inside the root is followed when it is the unit path.
	if d, err := Hash(root, "unit/to-sibling", SHA256); err != nil || d.Value == "" {
		t.Errorf("a link inside the root: %v, %v", d, err)
	}
	if _, err := Hash(root, "unit/to-itself", SHA256); codeOf(err) != CodeUnreadable {
		t.Errorf("a link to itself: %v, want code %s", err, CodeUnreadable)
	}
}

// Rule: the manifest is found under a unit by what file it is, so a hard
// link to it under another name is found too.
func TestManifestFoundByIdentity(t *testing.T) {
	root, dir := newTree(t, map[string]string{"knowledge.yaml": "units: []\n", "docs/a.md": "a\n"})
	if _, err := HashDir(root, "docs", SHA256); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(dir, "knowledge.yaml"), filepath.Join(dir, "docs", "copy.yaml")); err != nil {
		t.Skipf("cannot create a hard link here: %v", err)
	}
	_, err := HashDir(root, "docs", SHA256)
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeCoversManifest || e.Observed.IsZero() {
		t.Fatalf("a hard link to the manifest: %v", err)
	}
	// Without the manifest in the root there is nothing to find.
	other, _ := newTree(t, map[string]string{"docs/a.md": "a\n"})
	if _, err := HashDir(other, ".", SHA256); err != nil {
		t.Fatalf("no manifest in the root: %v", err)
	}
}

// Rule: a file name that is not valid UTF-8 has no defined entry in a
// directory digest and is an error (finding T4).
func TestNameNotUTF8(t *testing.T) {
	root, dir := newTree(t, map[string]string{"unit/ok.md": "ok\n"})
	if err := os.WriteFile(filepath.Join(dir, "unit", "bad-\xff.md"), nil, 0o644); err != nil {
		// APFS refuses such a name; ext4 and most others accept it.
		t.Skipf("this file system refuses a name that is not UTF-8: %v", err)
	}
	// Windows stores names as UTF-16, so the invalid byte is replaced when the
	// file is created and no name that is not UTF-8 can exist there.
	entries, err := os.ReadDir(filepath.Join(dir, "unit"))
	if err != nil {
		t.Fatal(err)
	}
	stored := false
	for _, e := range entries {
		if !utf8.ValidString(e.Name()) {
			stored = true
		}
	}
	if !stored {
		t.Skip("this file system rewrote the name into valid UTF-8")
	}
	_, err := HashDir(root, "unit", SHA256)
	if codeOf(err) != CodeNameNotUTF8 {
		t.Fatalf("error = %v, want code %s", err, CodeNameNotUTF8)
	}
	if r := Verify(root, "unit", Digest{SHA256, emptySHA256}); r.Code != CodeNameNotUTF8 || r.Status != StatusError {
		t.Fatalf("Verify: %+v", r)
	}
}

// Rule: nothing panics, and a value that cannot be used gives an error with
// a code.
func TestBadArguments(t *testing.T) {
	root, _ := newTree(t, map[string]string{"a.md": "a\n", "d/b.md": "b\n"})
	good := Digest{SHA256, emptySHA256}
	cases := []struct {
		name     string
		root     *os.Root
		path     string
		declared Digest
		code     string
	}{
		{"nil root", nil, "a.md", good, CodeUnreadable},
		{"empty path", root, "", good, CodeNotFound},
		{"zero digest", root, "a.md", Digest{}, CodeAlgorithmUnsupported},
		{"digest without a value", root, "a.md", Digest{Algorithm: SHA256}, CodeValueMalformed},
		{"missing", root, "nope/nope.md", good, CodeNotFound},
		{"file with a trailing slash", root, "a.md/", good, CodeNotFound},
		{"parent", root, "..", good, CodeEscapesRoot},
		{"absolute", root, "/", good, CodeEscapesRoot},
	}
	for _, c := range cases {
		r := Verify(c.root, c.path, c.declared)
		if r.Status != StatusError || r.Code != c.code || r.Err == nil || r.Verified() {
			t.Errorf("%s: %+v, want code %s", c.name, r, c.code)
		}
		var e *Error
		if !errors.As(r.Err, &e) || !strings.HasPrefix(e.Error(), c.code) {
			t.Errorf("%s: the message %q does not start with the code", c.name, r.Err)
		}
	}
	if _, err := HashFile(nil, "a.md", SHA256); codeOf(err) != CodeUnreadable {
		t.Errorf("HashFile with a nil root: %v", err)
	}
	// An error keeps the error of the operating system for errors.Is.
	_, err := HashFile(root, "nope.md", SHA256)
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the cause is lost: %v", err)
	}
	// A failure that is not an *Error still fails closed.
	if r := failed(good, errors.New("x")); r.Status != StatusError || r.Code != CodeUnreadable {
		t.Errorf("failed: %+v", r)
	}
}

// Rule: a file that cannot be read is an error with a code, alone or inside
// a directory.
func TestUnreadableFile(t *testing.T) {
	root, dir := newTree(t, map[string]string{"unit/a.md": "a\n", "unit/locked.md": "secret\n"})
	locked := filepath.Join(dir, "unit", "locked.md")
	if err := os.Chmod(locked, 0); err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o644) })
	if f, err := os.Open(locked); err == nil {
		f.Close()
		t.Skip("permissions do not stop this user")
	}
	for _, p := range []string{"unit/locked.md", "unit"} {
		if _, err := Hash(root, p, SHA256); codeOf(err) != CodeUnreadable {
			t.Errorf("%s: %v, want code %s", p, err, CodeUnreadable)
		}
	}
}

// Rule: no declared value and no path makes Parse or Verify panic, and
// Verify never reports verified for a digest the content does not have.
func FuzzVerify(f *testing.F) {
	f.Add("sha256", emptySHA256, "empty.txt")
	f.Add("sha512", "00", "d")
	f.Add("SHA256", strings.ToUpper(abcSHA256), "abc.txt")
	f.Add("sha256", abcSHA256, "../abc.txt")
	f.Add("sha384", "", "d/../abc.txt")
	f.Add("sha256", abcSHA256, "/")
	dir := filepath.Join(f.TempDir(), "root")
	for name, content := range map[string]string{"abc.txt": "abc", "empty.txt": "", "d/x.txt": "x\r\n"} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			f.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			f.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(func() { root.Close() })
	f.Fuzz(func(t *testing.T, algorithm, value, name string) {
		d, err := Parse(algorithm, value)
		if (err == nil) == d.IsZero() {
			t.Fatalf("Parse(%q, %q) = %+v, %v", algorithm, value, d, err)
		}
		if err == nil {
			again, err := Parse(string(d.Algorithm), d.Value)
			if err != nil || again != d {
				t.Fatalf("a parsed digest does not parse to itself: %+v", d)
			}
		}
		r := Verify(root, name, Digest{Algorithm(algorithm), value})
		switch r.Status {
		case StatusVerified:
			if r.Observed != r.Declared || r.Code != "" || r.Err != nil || !strings.EqualFold(r.Declared.Value, value) {
				t.Fatalf("verified: %+v", r)
			}
		case StatusMismatch:
			if r.Observed == r.Declared || r.Observed.IsZero() || r.Code != CodeMismatch || r.Err != nil {
				t.Fatalf("mismatch: %+v", r)
			}
		case StatusError:
			if r.Code == "" || r.Err == nil {
				t.Fatalf("error: %+v", r)
			}
		default:
			t.Fatalf("status %q", r.Status)
		}
	})
}

// Rule: inside a directory unit a file is hashed only when the opened file
// is the directory entry itself. An entry that is replaced by a symbolic
// link after the directory was listed is refused, not followed.
func TestEntryReplacedByLink(t *testing.T) {
	root, dir := newTree(t, map[string]string{"a.md": "a\n", "b.md": "b\n", "d/x.md": "x\n"})
	if err := os.Symlink("a.md", filepath.Join(dir, "link.md")); err != nil {
		t.Skipf("cannot create a symbolic link here: %v", err)
	}
	if err := os.Symlink("d", filepath.Join(dir, "linkdir")); err != nil {
		t.Skip(err)
	}
	w := &walker{root: root, unit: "."}
	stat := func(name string) os.FileInfo {
		f, err := root.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	if err := w.sameEntry("a.md", "a.md", stat("a.md")); err != nil {
		t.Errorf("the entry itself: %v", err)
	}
	if err := w.sameEntry("d", "d", stat("d")); err != nil {
		t.Errorf("a directory entry itself: %v", err)
	}
	// Opening link.md gives a.md: what a walk would get had a.md's entry
	// been replaced by a link after it was listed.
	for name, opened := range map[string]string{"link.md": "link.md", "linkdir": "linkdir", "b.md": "a.md"} {
		if err := w.sameEntry(name, name, stat(opened)); codeOf(err) != CodeUnreadable {
			t.Errorf("%s opened as %s: %v, want code %s", name, opened, err, CodeUnreadable)
		}
	}
	if err := w.sameEntry("gone.md", "gone.md", stat("a.md")); codeOf(err) != CodeNotFound {
		t.Errorf("an entry that vanished: %v, want code %s", err, CodeNotFound)
	}
	// The same checks hold through the walk: file and readDir refuse a link
	// when told the path came from a listing.
	w = &walker{lim: Hasher{}.withDefaults(), root: root, algorithm: SHA256, unit: ".", buf: make([]byte, 1024)}
	if _, err := w.file("link.md", "link.md", true); codeOf(err) != CodeUnreadable {
		t.Errorf("file through a link: %v", err)
	}
	if _, err := w.file("link.md", "link.md", false); err != nil {
		t.Errorf("a unit path may be a link: %v", err)
	}
	if _, err := w.readDir("linkdir", "linkdir", true); codeOf(err) != CodeUnreadable {
		t.Errorf("readDir through a link: %v", err)
	}
	if _, err := w.readDir("linkdir", "linkdir", false); err != nil {
		t.Errorf("a unit path may be a link to a directory: %v", err)
	}
}
