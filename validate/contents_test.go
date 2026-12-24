package validate_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
)

const contentsManifest = `kcp_version: "0.34"
project: p
units:
  - {id: file, path: a.md, intent: i, scope: global, audience: [agent]}
  - {id: sha512, path: a.md, intent: i, scope: global, audience: [agent], content_hash: {algorithm: sha512, value: "00"}}
  - {id: dir, path: d/, intent: i, scope: global, audience: [agent]}
  - {id: crlf, path: crlf.md, intent: i, scope: global, audience: [agent]}
  - {id: gone, path: gone.md, intent: i, scope: global, audience: [agent], content_hash: {algorithm: sha256, value: "00"}}
  - {id: self, path: knowledge.yaml, intent: i, scope: global, audience: [agent]}
  - {id: undeclared, path: d, intent: i, scope: global, audience: [agent]}
  - {id: repo, path: r/, intent: i, scope: global, audience: [agent]}
`

func contents(t *testing.T, src string, tr tree, opts validate.Options) ([]validate.UnitContent, []diag.Diagnostic) {
	t.Helper()
	opts.Root, _ = tr.build(t, src)
	m, ds := manifest.Parse([]byte(src), document.Limits{})
	if m == nil {
		t.Fatal(ds)
	}
	return validate.Contents(m, opts)
}

// Rule: Contents gives every unit its digest and size from one read, or the
// reason it has none, and never both.
func TestContents(t *testing.T) {
	tr := tree{files: map[string]string{
		"a.md": "abc", "d/x.md": "12345", "d/s/y.md": "678", "crlf.md": "a\r\n", "r/.git/HEAD": "x", "r/a.md": "a",
	}}
	got, ds := contents(t, contentsManifest, tr, validate.Options{})
	root, _ := tr.build(t, contentsManifest)
	want := []struct {
		path      string
		algorithm integrity.Algorithm
		size      int64
		directory bool
		crlf      bool
		reason    string
		exists    bool
	}{
		{"a.md", integrity.SHA256, 3, false, false, "", true},
		{"a.md", integrity.SHA512, 3, false, false, "", true},
		{"d", integrity.SHA256, 8, true, false, "", true},
		{"crlf.md", integrity.SHA256, 3, false, true, "", true},
		{reason: "does not exist"},
		{reason: "includes the manifest", exists: true},
		{reason: "names a directory", exists: true},
		{reason: ".git", exists: true},
	}
	if len(got) != len(want) {
		t.Fatalf("%d contents, want %d", len(got), len(want))
	}
	for i, w := range want {
		g := got[i]
		if w.reason != "" {
			if !strings.Contains(g.Reason, w.reason) || g.Limited || !g.Digest.IsZero() || g.Size != 0 || g.Exists != w.exists {
				t.Errorf("unit %d: %+v, want the reason %q", i, g, w.reason)
			}
			continue
		}
		digest, err := integrity.Hash(context.Background(), root, w.path, w.algorithm)
		if err != nil {
			t.Fatal(err)
		}
		if g != (validate.UnitContent{Digest: digest, Size: w.size, Directory: w.directory, CRLF: w.crlf, Exists: w.exists}) {
			t.Errorf("unit %d: %+v", i, g)
		}
	}
	// A declared hash is never compared, and one of a missing file is
	// reported as the validator does.
	var listed []string
	for _, d := range ds {
		listed = append(listed, string(d.Code)+":"+d.Unit)
	}
	if got, want := strings.Join(listed, " "), "duplicate_unit_path:sha512 path_not_found:gone content_hash_not_verified:gone duplicate_unit_path:undeclared path_is_directory:undeclared"; got != want {
		t.Errorf("diagnostics:\n got %s\nwant %s", got, want)
	}
}

// Rule: a unit that a limit or the context kept from being read says so, and
// is told apart from a unit whose content cannot be used.
func TestContentsLimits(t *testing.T) {
	src := "project: p\nunits:\n" +
		"  - {id: a, path: a.md, intent: i, scope: global, audience: [agent]}\n" +
		"  - {id: b, path: b.md, intent: i, scope: global, audience: [agent]}\n"
	tr := tree{files: map[string]string{"a.md": "1234", "b.md": "5678"}}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tt := range []struct {
		name    string
		opts    validate.Options
		read    [2]bool
		limited [2]bool // the rest of the units that were not read are over their own limit
	}{
		{"budget", validate.Options{Files: validate.FileLimits{MaxHashBytes: 5}}, [2]bool{true, false}, [2]bool{false, true}},
		{"entries", validate.Options{Files: validate.FileLimits{MaxEntries: 1}}, [2]bool{true, false}, [2]bool{false, true}},
		{"directory entries", validate.Options{Files: validate.FileLimits{MaxDirEntries: 1}}, [2]bool{}, [2]bool{true, true}},
		{"context", validate.Options{Context: cancelled}, [2]bool{}, [2]bool{true, true}},
		{"size of one unit", validate.Options{Files: validate.FileLimits{Hasher: integrity.Hasher{MaxFileSize: 3}}}, [2]bool{}, [2]bool{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, ds := contents(t, src, tr, tt.opts)
			for i, c := range got {
				if c.Digest.IsZero() == tt.read[i] || c.Limited != tt.limited[i] || (c.Reason == "") != tt.read[i] || c.Unread == tt.read[i] {
					t.Errorf("unit %d: %+v", i, c)
				}
			}
			if !diag.Has(ds, diag.FileChecksSkipped) {
				t.Errorf("diagnostics: %v", ds)
			}
		})
	}
}

// Rule: the budget for hashing counts the entries of directories, because an
// empty file has no bytes and still has to be opened, and one directory is
// read once, whatever the number of units and links that lead to it. A unit
// that did not fit is counted and never taken as compared.
func TestHashBudgetCountsEntries(t *testing.T) {
	const units, files = 6, 5
	src := "project: p\nunits:\n"
	tr := tree{files: map[string]string{}, symlinks: map[string]string{}}
	for i := range units {
		// Every unit has its own directory (own), and a link to one (link).
		src += fmt.Sprintf("  - {id: u%d, path: DIR%d/, intent: i, scope: global, audience: [agent], content_hash: {algorithm: sha256, value: \"%s\"}}\n", i, i, strings.Repeat("0", 64))
		tr.symlinks[fmt.Sprintf("link%d", i)] = "own0"
		for f := range files {
			tr.files[fmt.Sprintf("own%d/f%d", i, f)] = ""
		}
	}
	for _, tt := range []struct {
		dir     string
		entries int
		skipped int
	}{
		{"own", 0, 0}, {"own", units * files, 0}, {"own", units*files - 1, 1}, {"own", 2 * files, units - 2},
		{"link", files, 0}, {"link", files - 1, units},
	} {
		t.Run(fmt.Sprintf("%s/%d", tt.dir, tt.entries), func(t *testing.T) {
			src, opts := strings.ReplaceAll(src, "DIR", tt.dir), validate.Options{Files: validate.FileLimits{MaxHashEntries: tt.entries}}
			got, ds := contents(t, src, tr, opts)
			unread := 0
			for _, c := range got {
				if c.Limited != c.Unread || c.Unread != c.Digest.IsZero() {
					t.Errorf("%+v", c)
				}
				if c.Unread {
					unread++
				}
			}
			if unread != tt.skipped || diag.Has(ds, diag.FileChecksSkipped) != (tt.skipped > 0) {
				t.Errorf("Contents: %d units not read, want %d\n%v", unread, tt.skipped, ds)
			}

			root, _ := tr.build(t, src)
			m, _ := manifest.Parse([]byte(src), document.Limits{})
			opts.Root = root
			ds = validate.Validate(m, opts)
			mismatches, notice := 0, ""
			for _, d := range ds {
				switch d.Code {
				case diag.ContentHashMismatch:
					mismatches++
				case diag.FileChecksSkipped:
					notice = d.Message
				}
			}
			want := ""
			if tt.skipped > 0 {
				want = fmt.Sprintf("the limit on directory entries hashed (%d) was reached; declared hashes not verified: %d", tt.entries, tt.skipped)
			}
			if mismatches != units-tt.skipped || notice != want {
				t.Errorf("Validate: %d mismatches, notice %q; want %d and %q", mismatches, notice, units-tt.skipped, want)
			}
		})
	}
}

// Rule: a file that cannot be opened was not read, and that is said. A path
// that names nothing has no content that could be read.
func TestContentsUnreadable(t *testing.T) {
	src := "project: p\nunits:\n" +
		"  - {id: a, path: a.md, intent: i, scope: global, audience: [agent]}\n" +
		"  - {id: b, path: b.md, intent: i, scope: global, audience: [agent]}\n"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.md"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "a.md"), 0); err != nil {
		t.Fatal(err)
	}
	if f, err := os.Open(filepath.Join(dir, "a.md")); err == nil {
		f.Close()
		t.Skip("this user and system can read a file without permission bits")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	m, _ := manifest.Parse([]byte(src), document.Limits{})
	got, ds := validate.Contents(m, validate.Options{Root: root, ManifestPath: "knowledge.yaml"})
	if len(got) != 2 || !got[0].Unread || got[0].Limited || got[1].Unread || !diag.Has(ds, diag.FileChecksSkipped) {
		t.Errorf("%+v\n%v", got, ds)
	}
}

// Rule: a root that cannot be used gives no contents and the error
// root_unusable.
func TestContentsUnusableRoot(t *testing.T) {
	m, _ := manifest.Parse([]byte(contentsManifest), document.Limits{})
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, opts := range []validate.Options{{}, {Root: root, ManifestPath: "/k.yaml"}} {
		got, ds := validate.Contents(m, opts)
		if got != nil || len(ds) != 1 || ds[0].Code != diag.RootUnusable {
			t.Errorf("%v, %v", got, ds)
		}
	}
}

// Rule: SignatureFile returns the envelope of a well-formed signature file
// and nothing of another, with the diagnostics of Validate.
func TestSignatureFile(t *testing.T) {
	const signed = "trust: {content_integrity: {signing: {enabled: true, method: jws}}}\n"
	for _, tc := range []struct{ name, src, file, want string }{
		{"declared", contentsManifest + signed, envelope("k1"), ""},
		{"not declared", contentsManifest, envelope("k1"), "signature_not_declared"},
		{"missing", contentsManifest + signed, "", "signature_file_missing"},
		{"neither", contentsManifest, "", ""},
		{"malformed", contentsManifest + signed, "{}", "signature_envelope_malformed"},
	} {
		tr := tree{files: map[string]string{"a.md": "a"}}
		if tc.file != "" {
			tr.files["knowledge.yaml.sig"] = tc.file
		}
		root, _ := tr.build(t, tc.src)
		m, _ := manifest.Parse([]byte(tc.src), document.Limits{})
		data, ds := validate.SignatureFile(m, validate.Options{Root: root})
		var codes []string
		for _, d := range ds {
			codes = append(codes, string(d.Code))
		}
		wellFormed := tc.file == envelope("k1")
		if got := strings.Join(codes, " "); got != tc.want || (string(data) == tc.file) != wellFormed && tc.file != "" || (data != nil) != wellFormed {
			t.Errorf("%s: %q, %s", tc.name, data, got)
		}
	}
	m, _ := manifest.Parse([]byte(contentsManifest), document.Limits{})
	if _, ds := validate.SignatureFile(m, validate.Options{}); !diag.Has(ds, diag.RootUnusable) {
		t.Errorf("no root: %v", ds)
	}
}
