package main

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/descoped/dkcp/cmd/dkcp/internal/codes"
)

// TestGeneratedFilesAreCurrent generates the list again and compares it
// with table_gen.go and docs/diagnostics.md as they are on disk. It fails
// when a code was added, removed or described anew and the generator was
// not run: "go generate ./..." in cmd/dkcp.
//
// Both files have LF line endings on every system (.gitattributes), so the
// comparison is byte for byte.
func TestGeneratedFilesAreCurrent(t *testing.T) {
	root, err := repositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	files, err := generate(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("the generator returned %d files", len(files))
	}
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("%s is stale: run \"go generate ./...\" in cmd/dkcp", name)
		}
	}
}

// TestGenerateIsRepeatable: a second run in the same process gives the
// same files, so the generator keeps no state between runs.
func TestGenerateIsRepeatable(t *testing.T) {
	root, err := repositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	first, err := generate(root)
	if err != nil {
		t.Fatal(err)
	}
	second, err := generate(root)
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Errorf("the second run differs from the first: %v", err)
	}
}

func parse(t *testing.T, src string) []codes.Entry {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "codes.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	return readFile(file)
}

// TestReadFile has one case for each way a code is declared in the
// packages the generator reads.
func TestReadFile(t *testing.T) {
	const src = `package p

type Code string

// Codes of the reader. All are errors.
const (
	// TooLarge: the file is larger than the limit.
	TooLarge Code = "too_large"
	// NotUTF8: the file is not valid UTF-8 (SPEC §2).
	NotUTF8 Code = "not_utf8"
)

// Codes of the rules.
const (
	// Units (SPEC §4).

	// DuplicateID (warning, strict): two units share an id. The first
	// wins.
	DuplicateID Code = "duplicate_id"
	// ScopeDefaulted (info): no scope; global applies.
	ScopeDefaulted Code = "scope_defaulted"

	// Unknown values (all warnings).

	// UnknownKind: an unknown kind (SPEC.md:1700, finding P3).
	UnknownKind Code = "unknown_kind"
)

const (
	// CodeMismatch: content_hash.value is not the digest (RFC-0019 §3).
	CodeMismatch = "mismatch"
	// WarnInexact says a budget was inexact.
	WarnInexact = "inexact"
	// MaxSize is not a code.
	MaxSize = "64"
	// Algorithm names are not codes either.
	SHA256 Algorithm = "sha256"
)

// HintCRLF is attached to a mismatch (finding T2).
const HintCRLF = "crlf"

const (
	// CodeNoData means the database file does not exist.
	CodeNoData Code = "no_data"
)
`
	want := []codes.Entry{
		{Code: "too_large", Name: "TooLarge", Severity: "error", Text: "The file is larger than the limit."},
		{Code: "not_utf8", Name: "NotUTF8", Severity: "error", Text: "The file is not valid UTF-8 (SPEC §2).", Refs: []string{"SPEC §2"}},
		{Code: "duplicate_id", Name: "DuplicateID", Severity: "warning", Strict: true, Text: "Two units share an id. The first wins.", Refs: []string{"SPEC §4"}},
		{Code: "scope_defaulted", Name: "ScopeDefaulted", Severity: "info", Text: "No scope; global applies.", Refs: []string{"SPEC §4"}},
		{Code: "unknown_kind", Name: "UnknownKind", Severity: "warning", Text: "An unknown kind (SPEC.md:1700, finding P3).", Refs: []string{"SPEC.md:1700", "finding P3"}},
		{Code: "mismatch", Name: "CodeMismatch", Text: "content_hash.value is not the digest (RFC-0019 §3).", Refs: []string{"RFC-0019 §3"}},
		{Code: "inexact", Name: "WarnInexact", Severity: "warning", Text: "WarnInexact says a budget was inexact."},
		{Code: "crlf", Name: "HintCRLF", Severity: "hint", Text: "HintCRLF is attached to a mismatch (finding T2).", Refs: []string{"finding T2"}},
		{Code: "no_data", Name: "CodeNoData", Text: "The database file does not exist."},
	}
	got := parse(t, src)
	if len(got) != len(want) {
		t.Fatalf("%d entries, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("entry %d:\n got %+v\nwant %+v", i, got[i], want[i])
		}
	}
}

func TestReferences(t *testing.T) {
	for _, tc := range []struct {
		text string
		want []string
	}{
		{"no reference", nil},
		{"Units (SPEC §4).", []string{"SPEC §4"}},
		{"The root (SPEC §3.1, §6).", []string{"SPEC §3.1, §6"}},
		{"Skills (SPEC §4.3a to §4.3d).", []string{"SPEC §4.3a to §4.3d"}},
		{"a query (SPEC.md §15.13).", []string{"SPEC §15.13"}},
		{"the spec's word (SPEC.md:1484).", []string{"SPEC.md:1484"}},
		{"lines SPEC.md:4599-4609 and RFC-0033 §5.3.", []string{"SPEC.md:4599-4609", "RFC-0033 §5.3"}},
		{"Ed25519 per RFC 8032 §5.1.7 is not a KCP reference", nil},
		{"see finding T2 and finding SG4", []string{"finding T2", "finding SG4"}},
	} {
		if got := references(tc.text); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("references(%q) = %q, want %q", tc.text, got, tc.want)
		}
	}
}

// TestEveryPackageWithCodesIsRead: a package that declares a code is in
// sources, or here with the reason it is not. Without this a new package is
// missing from the list of codes and nothing says so.
func TestEveryPackageWithCodesIsRead(t *testing.T) {
	notRead := map[string]string{}
	root, err := repositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	read := map[string]bool{}
	for _, src := range sources {
		read[src.dir] = true
	}
	found := map[string]bool{}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "testdata" || name == "bin") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		if len(readFile(file)) == 0 {
			return nil
		}
		dir, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		found[filepath.ToSlash(dir)] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for dir := range found {
		if !read[dir] && notRead[dir] == "" {
			t.Errorf("%s declares codes and is not in sources", dir)
		}
	}
	for dir := range notRead {
		if !found[dir] || read[dir] {
			t.Errorf("%s: the exception is not needed", dir)
		}
	}
}

// TestOneLine: a description is one line, and only the brackets of a Go doc
// link are removed.
func TestOneLine(t *testing.T) {
	for _, tt := range []struct{ name, text, want string }{
		{"line breaks", "The file\n exceeds  the limit.\n", "The file exceeds the limit."},
		{"doc link", "The limit is [MaxBytes].", "The limit is MaxBytes."},
		{"doc link with a package", "See [trust.Decide].", "See trust.Decide."},
		{"diagnostic code", "It is refused [file_unreadable].", "It is refused [file_unreadable]."},
		{"index", "The scope of units[0] is empty.", "The scope of units[0] is empty."},
		{"list", "The value is [a, B].", "The value is [a, B]."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := oneLine(tt.text); got != tt.want {
				t.Errorf("oneLine(%q) = %q, want %q", tt.text, got, tt.want)
			}
		})
	}
}
