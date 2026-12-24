package integrity

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// unknown is a digest that no content of these tests has, so that every run
// that reads its content in full ends in a mismatch.
var unknown = Digest{SHA256, strings.Repeat("0", 64)}

// symlink makes a symbolic link in the tree, or skips the test.
func symlink(t *testing.T, target, dir, name string) {
	t.Helper()
	if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
		t.Skipf("cannot create a symbolic link here: %v", err)
	}
}

// Rule: a result says how many directory entries the run listed, also when
// it failed, so that a caller can bound the work of many runs.
func TestResultCountsEntriesListed(t *testing.T) {
	root, _ := newTree(t, map[string]string{"a.md": "abc", "unit/x": "", "unit/sub/y": "", "unit/sub/z": ""})
	for _, c := range []struct {
		name, path string
		h          Hasher
		code       string
		entries    int
	}{
		{"a file", "a.md", Hasher{}, CodeMismatch, 0},
		{"a directory", "unit", Hasher{}, CodeMismatch, 4},
		// One more than the limit is listed, to know that there are more.
		{"too many entries", "unit", Hasher{MaxEntries: 1}, CodeTooManyFiles, 2},
		{"too many entries below", "unit", Hasher{MaxEntries: 3}, CodeTooManyFiles, 4},
		{"too deep", "unit/", Hasher{MaxDepth: 1, MaxFileSize: 1}, CodeMismatch, 4},
	} {
		if r := c.h.Verify(bg, root, c.path, unknown); r.Code != c.code || r.Entries != c.entries {
			t.Errorf("%s: code %s, %d entries; want %s and %d", c.name, r.Code, r.Entries, c.code, c.entries)
		}
	}
}

// Rule: the budget bounds all runs together. It counts bytes and directory
// entries, and what does not fit is refused with one code, which is never a
// verdict on the content. Nothing new is hashed after that.
func TestBudgetBoundsAllRuns(t *testing.T) {
	files := map[string]string{"small": "1", "empty": ""}
	for d := range 3 {
		for i := range 4 {
			files[fmt.Sprintf("hollow%d/f%d", d, i)] = ""
			files[fmt.Sprintf("full%d/f%d", d, i)] = "12"
		}
		files[fmt.Sprintf("eight%d", d)] = "12345678"
	}
	root, _ := newTree(t, files)
	const over, read = CodeBudgetExceeded, CodeMismatch
	for _, c := range []struct {
		name   string
		budget Budget
		paths  []string
		codes  []string
		limit  Limit
		most   int64
	}{
		{"the defaults", Budget{}, []string{"eight0", "hollow0", "full0"}, []string{read, read, read}, "", 0},
		{"bytes of files", Budget{MaxBytes: 20}, []string{"eight0", "eight1", "eight2", "small"}, []string{read, read, over, over}, LimitBytes, 20},
		{"bytes used up to the last", Budget{MaxBytes: 16}, []string{"eight0", "eight1"}, []string{read, read}, "", 0},
		{"no byte left, and an empty file", Budget{MaxBytes: 8}, []string{"eight0", "empty"}, []string{read, over}, LimitBytes, 8},
		{"bytes of directories", Budget{MaxBytes: 13}, []string{"full0", "full1", "hollow0"}, []string{read, over, over}, LimitBytes, 13},
		{"entries of directories of empty files", Budget{MaxEntries: 9}, []string{"hollow0", "hollow1", "hollow2", "small"}, []string{read, read, over, over}, LimitEntries, 9},
		{"entries used up to the last", Budget{MaxEntries: 8}, []string{"hollow0", "hollow1", "eight0"}, []string{read, read, read}, "", 0},
		{"no entry left", Budget{MaxEntries: 4}, []string{"hollow0", "eight0", "hollow1"}, []string{read, read, over}, LimitEntries, 4},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := c.budget
			h := Hasher{Budget: &b}
			var bytes int64
			var entries int
			for i, path := range c.paths {
				r := h.Verify(bg, root, path, unknown)
				if r.Code != c.codes[i] || r.Verified() {
					t.Errorf("%s: status %s, code %q, want %s", path, r.Status, r.Code, c.codes[i])
				}
				if r.Code == over && (r.Status != StatusError || !r.Observed.IsZero()) {
					t.Errorf("%s: a run that the budget ended has an answer: %+v", path, r)
				}
				bytes, entries = bytes+r.Bytes, entries+r.Entries
			}
			if limit, most := b.Exceeded(); limit != c.limit || most != c.most {
				t.Errorf("exceeded %q (%d), want %q (%d)", limit, most, c.limit, c.most)
			}
			if bytes > b.maxBytes() || entries > b.maxEntries()+1 {
				t.Errorf("%d bytes and %d entries were read over the budget %+v", bytes, entries, c.budget)
			}
		})
	}
}

// Rule: content over a limit for one unit has the code of that limit, as it
// has without a budget, as far as that is known without reading more.
func TestUnitLimitComesBeforeTheBudget(t *testing.T) {
	root, _ := newTree(t, map[string]string{"first": "123", "large": "123456789", "tree/large": "123456789", "many/a": "", "many/b": "", "many/c": ""})
	for _, c := range []struct {
		name, path string
		budget     Budget
		code       string
	}{
		{"a file, with the budget spent", "large", Budget{MaxBytes: 3}, CodeTooLarge},
		{"a file in a directory", "tree", Budget{MaxBytes: 4}, CodeTooLarge},
		{"a directory, with the budget spent", "tree", Budget{MaxBytes: 3}, CodeBudgetExceeded},
		{"as many entries left as one unit may have", "many", Budget{MaxEntries: 2}, CodeTooManyFiles},
		{"fewer entries left than one unit may have", "many", Budget{MaxEntries: 1}, CodeBudgetExceeded},
	} {
		h := Hasher{MaxFileSize: 5, MaxEntries: 2, Budget: &c.budget}
		h.Verify(bg, root, "first", unknown)
		if r := h.Verify(bg, root, c.path, unknown); r.Code != c.code {
			t.Errorf("%s: %s, want %s", c.name, r.Code, c.code)
		}
	}
	h := Hasher{MaxTotalSize: 5, Budget: &Budget{MaxBytes: 3}}
	h.Verify(bg, root, "first", unknown)
	if r := h.Verify(bg, root, "large", unknown); r.Code != CodeTooLarge {
		t.Errorf("a file over the total, with the budget spent: %s", r.Code)
	}
}

// Rule: with a budget the content behind one path, and one file or directory
// behind many paths, is read once for each algorithm. Every declared digest
// is still judged on its own.
func TestBudgetReadsContentOnce(t *testing.T) {
	root, dir := newTree(t, map[string]string{"a.md": "abc", "copy.md": "abc", "crlf.md": "a\r\n", "unit/x": "12", "unit/y": ""})
	symlink(t, "a.md", dir, "link.md")
	symlink(t, "unit", dir, "linked")
	if err := os.Link(filepath.Join(dir, "a.md"), filepath.Join(dir, "hard.md")); err != nil {
		t.Skipf("cannot create a hard link here: %v", err)
	}
	right := Digest{SHA256, abcSHA256}
	long, err := Hash(bg, root, "a.md", SHA512)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := Hash(bg, root, "unit", SHA256)
	if err != nil {
		t.Fatal(err)
	}
	h := Hasher{Budget: &Budget{}}
	for i, c := range []struct {
		path     string
		declared Digest
		status   Status
		bytes    int64
		entries  int
		size     int64
	}{
		{"a.md", right, StatusVerified, 3, 0, 3},
		{"a.md", right, StatusVerified, 0, 0, 3},
		{"a.md", unknown, StatusMismatch, 0, 0, 3},
		{"./a.md", right, StatusVerified, 0, 0, 3},
		{"link.md", right, StatusVerified, 0, 0, 3},
		{"hard.md", unknown, StatusMismatch, 0, 0, 3},
		{"a.md", long, StatusVerified, 3, 0, 3},
		{"copy.md", right, StatusVerified, 3, 0, 3}, // another file with the same content
		{"linked", unknown, StatusMismatch, 2, 2, 2},
		{"unit", tree, StatusVerified, 0, 0, 2},
	} {
		r := h.Verify(bg, root, c.path, c.declared)
		if r.Status != c.status || r.Bytes != c.bytes || r.Entries != c.entries || r.Size != c.size || r.Opened == nil {
			t.Errorf("%d, %s: status %s, %d bytes, %d entries, size %d, opened %v; want %+v", i, c.path, r.Status, r.Bytes, r.Entries, r.Size, r.Opened != nil, c)
		}
	}

	// The cause of a mismatch is known also when the first unit with the
	// content verified.
	crlf, err := Hash(bg, root, "crlf.md", SHA256)
	if err != nil {
		t.Fatal(err)
	}
	if r := h.Verify(bg, root, "crlf.md", crlf); !r.Verified() || len(r.Hints) != 0 {
		t.Errorf("the right digest: %+v", r)
	}
	if r := h.Verify(bg, root, "crlf.md", unknown); len(r.Hints) != 1 || r.Bytes != 0 {
		t.Errorf("a wrong digest for content that was verified: %+v", r)
	}
}

// Rule: two files share a digest only when they are one file. The same size,
// time and permissions, as every file of a checkout or an archive can have,
// do not make them one.
func TestBudgetSharesByFileIdentityOnly(t *testing.T) {
	root, dir := newTree(t, map[string]string{"right.md": "abc", "other.md": "abd", "one/x": "abc", "two/x": "abd"})
	when := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	for _, name := range []string{"right.md", "other.md", "one/x", "two/x", "one", "two"} {
		if err := os.Chtimes(filepath.Join(dir, filepath.FromSlash(name)), when, when); err != nil {
			t.Fatal(err)
		}
	}
	h := Hasher{Budget: &Budget{}}
	for _, pair := range [][2]string{{"right.md", "other.md"}, {"one", "two"}} {
		declared, err := Hash(bg, root, pair[0], SHA256)
		if err != nil {
			t.Fatal(err)
		}
		if r := h.Verify(bg, root, pair[0], declared); r.Status != StatusVerified {
			t.Errorf("%s: %+v", pair[0], r)
		}
		if r := h.Verify(bg, root, pair[1], declared); r.Status != StatusMismatch || r.Bytes != 3 {
			t.Errorf("%s has other content than %s: status %s, %d bytes read", pair[1], pair[0], r.Status, r.Bytes)
		}
	}
}

// Rule: a kept result is used only where it is the answer. An error names
// the path that was asked for, "the manifest is in it" depends on the
// manifest, and a run that was cancelled says nothing about the content.
func TestBudgetKeepsOnlyWhatHolds(t *testing.T) {
	root, dir := newTree(t, map[string]string{"unit/knowledge.yaml": "abc", "unit/other.yaml": "abc", "late.md": "abc"})
	symlink(t, "unit", dir, "linked")
	h := Hasher{Manifest: "unit/knowledge.yaml", Budget: &Budget{}}
	for i, path := range []string{"unit", "linked", "linked"} {
		r := h.Verify(bg, root, path, unknown)
		var e *Error
		if r.Code != CodeCoversManifest || !errors.As(r.Err, &e) || e.Path != path || r.Observed.IsZero() || (r.Entries == 0) != (i > 0) {
			t.Errorf("%d, %s: %+v", i, path, r)
		}
	}
	h.Manifest = "elsewhere.yaml"
	if r := h.Verify(bg, root, "linked", unknown); r.Code != CodeMismatch {
		t.Errorf("a unit that does not hold this manifest: %s", r.Code)
	}
	if r := h.Verify(bg, root, "unit/gone", unknown); r.Code != CodeNotFound {
		t.Errorf("a missing path: %s", r.Code)
	}

	ctx, cancel := context.WithCancel(bg)
	cancel()
	if r := h.Verify(ctx, root, "late.md", unknown); r.Code != CodeCancelled {
		t.Errorf("a cancelled run: %s", r.Code)
	}
	if r := h.Verify(bg, root, "late.md", unknown); r.Code != CodeMismatch {
		t.Errorf("after a cancelled run: %s", r.Code)
	}

	// What is kept still answers after the budget is spent.
	h = Hasher{Budget: &Budget{MaxBytes: 3}}
	for i, want := range []struct{ path, code string }{
		{"late.md", CodeMismatch}, {"unit/other.yaml", CodeBudgetExceeded}, {"late.md", CodeMismatch}, {"unit/other.yaml", CodeBudgetExceeded},
	} {
		if r := h.Verify(bg, root, want.path, unknown); r.Code != want.code {
			t.Errorf("%d, %s: %s, want %s", i, want.path, r.Code, want.code)
		}
	}
}
