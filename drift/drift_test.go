package drift_test

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/drift"
	"github.com/descoped/dkcp/scaffold"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/sync"
	"github.com/descoped/dkcp/validate"
)

var now = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

// tree is a directory to create: a path to its content.
type tree map[string]string

func (tr tree) build(t testing.TB) *os.Root {
	t.Helper()
	dir := t.TempDir()
	for name, content := range tr {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}

const head = "kcp_version: \"0.34\"\nproject: p\nversion: 1.0.0\n"

// unit is one unit as text; extra is indented by the caller.
func unit(id, path, extra string) string {
	return fmt.Sprintf("  - id: %s\n    path: %s\n    intent: \"What is %s?\"\n    scope: global\n    audience: [agent]\n    validated: \"2026-12-01\"\n%s", id, path, id, extra)
}

func hash(content string) string {
	h := sha256.Sum256([]byte(content))
	return "    content_hash: {algorithm: sha256, value: \"" + hex.EncodeToString(h[:]) + "\"}\n"
}

// synced returns the manifest with true computed fields.
func synced(t testing.TB, root *os.Root, src string) string {
	t.Helper()
	p, err := sync.NewPlan(context.Background(), []byte(src), sync.Options{Root: root, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Apply()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func check(t testing.TB, root *os.Root, src string, opts drift.Options) *drift.Report {
	t.Helper()
	opts.Root = root
	if opts.Now.IsZero() {
		opts.Now = now
	}
	r, err := drift.Check(context.Background(), []byte(src), opts)
	if err != nil {
		t.Fatalf("no report: %v", err)
	}
	return r
}

// found renders the report, one diagnostic as "severity code where", with
// the unit, the source or the path of the field.
func found(r *drift.Report) string {
	var out []string
	for _, d := range r.Diagnostics {
		where := d.Unit
		if where == "" {
			where = d.Source
		}
		if where == "" {
			where = d.Path
		}
		out = append(out, fmt.Sprintf("%s %s %s", d.Severity, d.Code, where))
	}
	return strings.Join(out, "\n")
}

func expect(t *testing.T, r *drift.Report, drifted, strict bool, want ...string) {
	t.Helper()
	if got := found(r); got != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
	if r.Drifted(false) != drifted || r.Drifted(true) != strict {
		t.Errorf("drifted %v, strict %v", r.Drifted(false), r.Drifted(true))
	}
}

var files = tree{"a.md": "a\n", "docs/b.md": "b\n"}

const units = "units:\n"

// Rule: a manifest whose fields are true, whose files are there and that
// names every document has no drift.
func TestClean(t *testing.T) {
	root := files.build(t)
	src := synced(t, root, head+units+unit("a", "a.md", "")+unit("b", "docs/b.md", ""))
	r := check(t, root, src, drift.Options{})
	expect(t, r, false, false)
	if !r.Complete {
		t.Error("not complete")
	}
}

// Rule: every field a sync would write is reported once, and its marker and
// the date of the manifest are not.
func TestComputedFields(t *testing.T) {
	root := files.build(t)
	src := head + units + unit("a", "a.md", hash("old\n")) + unit("b", "docs/b.md", hash("b\n")+"    hints: {size_bytes: 9}\n")
	r := check(t, root, src, drift.Options{})
	expect(t, r, true, true,
		"error computed_field_absent hints.total_token_estimate",
		"error computed_field_absent hints.unit_count",
		"error computed_field_absent a",
		"error computed_field_absent a",
		"error computed_field_absent a",
		"error content_hash_mismatch a",
		"error computed_field_absent b",
		"error computed_field_absent b",
		"error computed_field_stale b",
	)
	for _, d := range r.Diagnostics {
		if d.Code == diag.ContentHashMismatch && !strings.Contains(d.Message, "validated 2026-12-01") {
			t.Errorf("the message does not say since when: %s", d.Message)
		}
	}
}

// Rule: a unit without a hash is drift unless only the existing hashes are
// asked for.
func TestHashPolicy(t *testing.T) {
	root := files.build(t)
	src := synced(t, root, head+units+unit("a", "a.md", "")+unit("b", "docs/b.md", ""))
	src = strings.Replace(src, hashBlock(src), "", 1)
	expect(t, check(t, root, src, drift.Options{}), true, true, "error computed_field_absent a")
	expect(t, check(t, root, src, drift.Options{Hashes: sync.HashExisting}), false, false)
}

// hashBlock returns the first content_hash block of a synced manifest.
func hashBlock(src string) string {
	from := strings.Index(src, "    content_hash:")
	to := strings.Index(src[from:], "    hints:")
	return src[from : from+to]
}

// Rule: a review marker is a warning: it fails a strict check only.
func TestReviewMarkers(t *testing.T) {
	root := files.build(t)
	src := synced(t, root, head+units+unit("a", "a.md", "    x-dkcp-review: scaffold\n")+unit("b", "docs/b.md", "    x-dkcp-review: changed\n"))
	expect(t, check(t, root, src, drift.Options{}), false, true, "warning unit_not_reviewed a", "warning unit_content_changed b")
}

// Rule: a unit whose file is missing is an error, and is reported once.
func TestMissingFile(t *testing.T) {
	root := files.build(t)
	src := synced(t, root, head+units+unit("a", "a.md", "")+unit("b", "docs/b.md", ""))
	if err := root.Remove("a.md"); err != nil {
		t.Fatal(err)
	}
	r := check(t, root, src, drift.Options{})
	if got := found(r); !strings.Contains(got, "error path_not_found a") || strings.Contains(got, "sync_unit_skipped") || !r.Drifted(false) {
		t.Error(got)
	}
}

// Rule: a file the scan finds is covered by the unit that names it or a
// directory above it.
func TestUnlistedFiles(t *testing.T) {
	root := tree{"a.md": "a\n", "new.md": "n\n", "docs/b.md": "b\n", "docs/c/d.md": "d\n", "docs/e.md": "e\n", "x/y.md": "y\n"}.build(t)
	src := synced(t, root, head+units+unit("a", "./a.md", "")+unit("b", "docs/b.md", "")+unit("c", "docs/c/", ""))
	expect(t, check(t, root, src, drift.Options{}), true, true, "error unlisted_file docs/e.md", "error unlisted_file new.md")
	expect(t, check(t, root, src, drift.Options{Scan: scaffold.ScanOptions{Exclude: []string{"new.md", "docs/e*"}}}), false, false)
	expect(t, check(t, root, src, drift.Options{Scan: scaffold.ScanOptions{Include: []string{"x/**"}}}), true, true, "error unlisted_file x/y.md")
	all := synced(t, root, head+units+unit("all", ".", ""))
	if got := found(check(t, root, all, drift.Options{})); strings.Contains(got, "unlisted_file") {
		t.Errorf("a unit for the whole directory: %s", got)
	}
}

// Rule: a manifest in a subdirectory of the root is compared with the files
// beside it.
func TestManifestBelowTheRoot(t *testing.T) {
	root := tree{"a.md": "a\n", "sub/k.yaml": "", "sub/b.md": "b\n", "sub/c.md": "c\n"}.build(t)
	p, err := sync.NewPlan(context.Background(), []byte(head+units+unit("b", "b.md", "")), sync.Options{Root: root, ManifestPath: "sub/k.yaml", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	src, err := p.Apply()
	if err != nil {
		t.Fatal(err)
	}
	expect(t, check(t, root, string(src), drift.Options{ManifestPath: "sub/k.yaml"}), true, true, "error unlisted_file c.md")
}

// Rule: a unit older than its freshness policy allows is drift, a policy
// without an age says nothing, and a unit's policy replaces the root's.
func TestFreshness(t *testing.T) {
	root := files.build(t)
	policy := "freshness_policy: {max_age_days: 10}\n"
	src := synced(t, root, head+policy+units+unit("a", "a.md", "")+unit("b", "docs/b.md", "    freshness_policy: {max_age_days: 90}\n"))
	expect(t, check(t, root, src, drift.Options{}), true, true, "error unit_stale a")
	expect(t, check(t, root, src, drift.Options{Now: time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)}), false, false)
}

// Rule: a reference to a unit that does not exist is drift, unless an
// included manifest may supply it. Then it was not checked, and that is said.
func TestDanglingReferences(t *testing.T) {
	root := files.build(t)
	body := units + unit("a", "a.md", "    depends_on: [gone]\n") + unit("b", "docs/b.md", "")
	expect(t, check(t, root, synced(t, root, head+body), drift.Options{}), true, true, "error dangling_depends_on a")
	for include, want := range map[string]string{
		"{source: part/knowledge.yaml}":               "info included_reference_unchecked a",
		"{source: part/knowledge.yaml, as: \"part\"}": "error dangling_depends_on a",
	} {
		composed := synced(t, root, head+"composition: {includes: ["+include+"]}\n"+body)
		if got := found(check(t, root, composed, drift.Options{})); !strings.Contains(got, want) || strings.Contains(got, "error") != strings.HasPrefix(want, "error") {
			t.Errorf("%s: %s", include, got)
		}
	}
}

const signing = "trust: {content_integrity: {signing: {enabled: true, method: jws}}}\n"

func sign(t *testing.T, src string) string {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize)))
	if err != nil {
		t.Fatal(err)
	}
	key, err := signature.ParsePrivateKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := signature.Sign([]byte(src), signature.Signer{KeyID: "k1", Key: key})
	if err != nil {
		t.Fatal(err)
	}
	return string(envelope)
}

// Rule: a declared signature file that is missing, malformed or over other
// bytes is drift. One in an algorithm this build does not have was not
// compared, so the check is not complete, and no drift either.
func TestSignature(t *testing.T) {
	root := files.build(t)
	src := synced(t, root, head+signing+units+unit("a", "a.md", "")+unit("b", "docs/b.md", ""))
	envelope := sign(t, src)
	put := func(content string) {
		t.Helper()
		if err := root.WriteFile("knowledge.yaml.sig", []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const at = "trust.content_integrity.signing"
	expect(t, check(t, root, src, drift.Options{}), true, true, "error signature_file_missing "+at+".enabled")
	put(envelope)
	expect(t, check(t, root, src, drift.Options{}), false, false)
	expect(t, check(t, root, src+"# a comment\n", drift.Options{}), true, true, "error signature_stale "+at)
	put(strings.Replace(envelope, "EdDSA", "FutureAlgorithm", 1))
	r := check(t, root, src, drift.Options{})
	expect(t, r, false, false, "info signature_not_checked "+at)
	if r.Complete {
		t.Error("complete, and nothing says that the signature covers the manifest")
	}
	put("{}")
	expect(t, check(t, root, src, drift.Options{}), true, true, "error signature_envelope_malformed "+at)
}

// Rule: a check that a limit ended says so, and a unit that was not read is
// no finding.
func TestIncomplete(t *testing.T) {
	root := files.build(t)
	src := synced(t, root, head+units+unit("a", "a.md", "")+unit("b", "docs/b.md", ""))
	for name, opts := range map[string]drift.Options{
		"content": {Files: validate.FileLimits{MaxHashBytes: 2}}, "scan": {Scan: scaffold.ScanOptions{MaxEntries: 1}},
	} {
		r := check(t, root, src, opts)
		if got := found(r); r.Complete || r.Drifted(true) || !strings.Contains(got, "info file_checks_skipped") {
			t.Errorf("%s: complete %v\n%s", name, r.Complete, got)
		}
	}
}

func TestRefusals(t *testing.T) {
	root := files.build(t)
	src := []byte(head + units + unit("a", "a.md", ""))
	var refused *sync.Error
	if _, err := drift.Check(context.Background(), []byte("units: ["), drift.Options{Root: root, Now: now}); !errors.As(err, &refused) || refused.Code != diag.SyncManifestInvalid {
		t.Error(err)
	}
	if _, err := drift.Check(context.Background(), src, drift.Options{Now: now}); !errors.As(err, &refused) || refused.Code != diag.RootUnusable {
		t.Error(err)
	}
	var pattern *scaffold.Error
	if _, err := drift.Check(context.Background(), src, drift.Options{Root: root, Now: now, Scan: scaffold.ScanOptions{Include: []string{"["}}}); !errors.As(err, &pattern) || pattern.Code != scaffold.CodePatternInvalid {
		t.Error(err)
	}
}

// Rule: a report has at most MaxDiagnostics entries and says that it was
// cut, and it still counts as drift.
func TestMaxDiagnostics(t *testing.T) {
	root := files.build(t)
	r := check(t, root, head+units+unit("a", "a.md", ""), drift.Options{MaxDiagnostics: 3})
	if len(r.Diagnostics) != 3 || !r.Drifted(false) {
		t.Errorf("%s", found(r))
	}
}

// Property: a scaffolded manifest has no drift. What a check says about it
// is the marker of each unit and nothing else.
func TestScaffoldHasNoDrift(t *testing.T) {
	for name, root := range map[string]*os.Root{"small": files.build(t), "this repository": openRepository(t)} {
		made, err := scaffold.Build(context.Background(), scaffold.Options{Root: root, Project: "p", Now: now})
		if err != nil {
			t.Fatal(err)
		}
		r := check(t, root, string(made.Manifest), drift.Options{Now: now.AddDate(1, 0, 0)})
		markers := strings.Count(found(r), "warning unit_not_reviewed ")
		if markers != made.Units || len(r.Diagnostics) != markers || r.Drifted(false) || !r.Drifted(true) || !r.Complete {
			t.Errorf("%s: %d units\n%s", name, made.Units, found(r))
		}
	}
}

func openRepository(t *testing.T) *os.Root {
	t.Helper()
	root, err := os.OpenRoot("..")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}

// Rule: in a manifest that omits the computed fields, one that is absent is
// no drift; a missing file, a new file and a field that is wrong are.
func TestOmittedComputedFields(t *testing.T) {
	root := tree{"a.md": "a\n", "docs/b.md": "b\n", "c.txt": "c\n", "new.md": "n\n"}.build(t)
	src := head + "x-dkcp-computed: omit\n" + units + unit("a", "a.md", "") + unit("b", "docs/b.md", "")
	expect(t, check(t, root, src, drift.Options{Scan: scaffold.ScanOptions{Exclude: []string{"new.md"}}}), false, false)
	expect(t, check(t, root, src+unit("gone", "gone.md", "")+unit("wrong", "c.txt", "    hints: {size_bytes: 9}\n"), drift.Options{}), true, true,
		"error unlisted_file new.md", "error path_not_found gone", "error computed_field_stale wrong")
}

// Rule: the patterns of the manifest are those of the check. A pattern in the
// options replaces the list in the manifest, and patterns that cannot be read
// refuse the check.
func TestPatternsOfTheManifest(t *testing.T) {
	root := tree{"a.md": "a\n", "docs/b.md": "b\n", "notes/c.md": "c\n"}.build(t)
	with := func(field string) string {
		return synced(t, root, head+"x-dkcp-scan: "+field+"\n"+units+unit("a", "a.md", ""))
	}
	expect(t, check(t, root, with("{exclude: [docs]}"), drift.Options{}), false, false)
	expect(t, check(t, root, with("{include: ['notes/*'], exclude: [docs]}"), drift.Options{}), true, true, "error unlisted_file notes/c.md")
	expect(t, check(t, root, with("{include: ['notes/*'], exclude: [docs]}"), drift.Options{Scan: scaffold.ScanOptions{Include: []string{"a.md"}}}), false, false)
	expect(t, check(t, root, with("{exclude: [docs]}"), drift.Options{Scan: scaffold.ScanOptions{Exclude: []string{"x"}}}), true, true, "error unlisted_file docs/b.md")
	_, err := drift.Check(context.Background(), []byte(with("[docs]")), drift.Options{Root: root, Now: now})
	var refused *scaffold.Error
	if !errors.As(err, &refused) || refused.Code != scaffold.CodePatternInvalid {
		t.Errorf("%v", err)
	}
}
