package drift_test

// One test for each defect the review confirmed. See
// docs/findings-inbox/sync-review.md for the evidence and the fixes.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/drift"
	"github.com/descoped/dkcp/scaffold"
	"github.com/descoped/dkcp/validate"
)

// rvMany is a tree with n files in src, which no scan finds, and one unit
// for each, with extra on every unit. The diagnostics about these units fill
// the list before the unit under test has its turn.
func rvMany(n int, extra string) (tree, string) {
	tr, b := tree{"src/last.txt": "last\n"}, strings.Builder{}
	b.WriteString(head + units)
	for i := range n {
		name := fmt.Sprintf("src/f%d.txt", i)
		tr[name] = "abcd"
		b.WriteString(unit(fmt.Sprintf("u%d", i), name, extra))
	}
	return tr, b.String()
}

const rvMeasured = "    hints: {token_estimate: 7, token_estimate_method: measured}\n"

func rvHas(ds []diag.Diagnostic, code diag.Code) bool { return diag.Has(ds, code) }

// Finding R1. The content of a unit changed, and its marker is unknown, so
// the mismatch is the only sign (SY1). A thousand notices about other units
// come first, the plan of the sync leaves the warning out, and the check is
// clean and complete.
func TestReviewTruncatedPlanHidesAChange(t *testing.T) {
	tr, src := rvMany(validate.DefaultMaxDiagnostics+10, rvMeasured)
	root := tr.build(t)
	src = synced(t, root, src+unit("last", "src/last.txt", hash("other\n")+"    x-dkcp-review: odd\n"))
	r := check(t, root, src, drift.Options{})
	if !r.Drifted(false) {
		t.Errorf("no drift, complete %v, and the content of the last unit is not that of its hash", r.Complete)
	}
}

// Finding R1. The same for a unit whose file is missing, behind a thousand
// warnings about paths.
func TestReviewTruncatedPlanHidesAMissingFile(t *testing.T) {
	root := tree{"src/last.txt": "last\n"}.build(t)
	var b strings.Builder
	b.WriteString(head + units)
	for i := range validate.DefaultMaxDiagnostics + 10 {
		b.WriteString(unit(fmt.Sprintf("u%d", i), "src/last.txt", "")) // duplicate_unit_path
	}
	src := synced(t, root, b.String()+unit("gone", "src/gone.txt", ""))
	r := check(t, root, src, drift.Options{})
	if !r.Drifted(false) {
		t.Errorf("no drift, complete %v, and a file is missing", r.Complete)
	}
}

// Finding R1. The same for a reference, behind a thousand warnings of the
// validator.
func TestReviewTruncatedValidatorHidesAReference(t *testing.T) {
	tr, src := rvMany(validate.DefaultMaxDiagnostics+10, "    kind: odd\n")
	root := tr.build(t)
	src = synced(t, root, src+unit("last", "src/last.txt", "    depends_on: [nobody]\n"))
	r := check(t, root, src, drift.Options{})
	if !r.Drifted(false) {
		t.Errorf("no drift, complete %v, and a reference names no unit", r.Complete)
	}
}

// Finding R2. With strict a warning is drift, whatever the limit on the
// list. The list keeps an error over its limit, and a warning it does not.
func TestReviewStrictDependsOnTheLimit(t *testing.T) {
	tr, src := rvMany(5, rvMeasured)
	root := tr.build(t)
	src = synced(t, root, src+unit("last", "src/last.txt", "    x-dkcp-review: scaffold\n"))
	if r := check(t, root, src, drift.Options{}); !r.Drifted(true) {
		t.Fatal("the marker is a warning")
	}
	if r := check(t, root, src, drift.Options{MaxDiagnostics: 4}); !r.Drifted(true) {
		t.Error("the marker is not drift under a limit of 4 diagnostics")
	}
}

// Finding R3. A path that differs from the file in letter case names nothing
// on a file system that tells the two apart, and the unit is not compared at
// all. CL15 calls a path that names no file drift.
//
// The answer has to be the same on a file system that ignores letter case and
// on one that does not. The rule compares the name with the listing of the
// directory, and not with what the file system opens, so the code below is
// the same one on both. This test therefore names the code, and it runs on
// both kinds: macOS and Windows ignore case, Linux in CI does not. A name
// that the listing does not have in any case is path_not_found on both. A
// name in another Unicode form has two codes, by the file system, and both
// are drift.
func TestReviewPathThatNamesNoFile(t *testing.T) {
	root := tree{"a.md": "a\n", "src/x.go": "x\n", "caf\u00e9/y.go": "y\n"}.build(t)
	for name, codes := range map[string][]diag.Code{
		"src/X.go":         {diag.PathCaseMismatch},
		"SRC/x.go":         {diag.PathCaseMismatch},
		"src/y.go":         {diag.PathNotFound},
		"src/gone/../x.go": {diag.PathAmbiguous},
		"src/aux.md":       {diag.PathNotPortable},
		"cafe\u0301/y.go":  {diag.PathNameMismatch, diag.PathNotFound},
	} {
		src := synced(t, root, head+units+unit("a", "a.md", "")+unit("x", name, ""))
		r := check(t, root, src, drift.Options{})
		if !r.Drifted(false) || !r.Complete || !slices.ContainsFunc(errorsOf(r), func(d diag.Diagnostic) bool { return slices.Contains(codes, d.Code) }) {
			t.Errorf("%s: drift %v, want the error %v\n%s", name, r.Drifted(false), codes, found(r))
		}
	}
}

// Finding R4. A file over the limit on one file was not read. The check
// still says that everything was compared and that nothing drifted.
func TestReviewFileOverTheLimit(t *testing.T) {
	root := tree{"a.md": "a\n", "src/big.bin": "12345678"}.build(t)
	src := synced(t, root, head+units+unit("a", "a.md", "")) + ""
	src = strings.Replace(src, "hints:\n  total", unit("big", "src/big.bin", "")+"hints:\n  total", 1)
	src = strings.Replace(src, "unit_count: 1", "unit_count: 2", 1)
	opts := drift.Options{Scan: scaffold.ScanOptions{}}
	opts.Files.Hasher.MaxFileSize = 4
	r := check(t, root, src, opts)
	if r.Drifted(true) || r.Complete || !rvHas(r.Diagnostics, diag.FileChecksSkipped) {
		t.Errorf("drift %v, complete %v\n%s", r.Drifted(true), r.Complete, found(r))
	}
	// A declared hash that was not compared is not a hash that is wrong.
	hashed := strings.Replace(src, "    path: src/big.bin\n", "    path: src/big.bin\n"+hash("other"), 1)
	if r := check(t, root, hashed, opts); r.Drifted(true) || r.Complete {
		t.Errorf("with a hash: drift %v, complete %v\n%s", r.Drifted(true), r.Complete, found(r))
	}
	// Drift that was found is drift.
	if r := check(t, root, strings.Replace(src, "size_bytes: 2", "size_bytes: 3", 1), opts); !r.Drifted(false) || r.Complete {
		t.Errorf("with drift: drift %v, complete %v\n%s", r.Drifted(false), r.Complete, found(r))
	}
}

// Findings R1 and R2. The limit shortens the list and changes nothing else:
// the counts, the verdict and Complete are the same under every limit, and a
// list that was cut says so.
func TestReviewLimitOnlyShortensTheList(t *testing.T) {
	tr, src := rvMany(6, rvMeasured)
	root := tr.build(t)
	src = synced(t, root, src+unit("last", "src/last.txt", "    x-dkcp-review: scaffold\n"))
	src = strings.Replace(src, "path: src/f5.txt", "path: src/gone.txt", 1)
	all := check(t, root, src, drift.Options{})
	if all.Counts.Error == 0 || all.Counts.Warning == 0 || all.Counts.Info == 0 {
		t.Fatalf("the case needs every severity: %+v", all.Counts)
	}
	total := all.Counts.Error + all.Counts.Warning + all.Counts.Info
	if total != len(all.Diagnostics) {
		t.Fatalf("%+v and %d diagnostics", all.Counts, len(all.Diagnostics))
	}
	for limit := diag.MinLimit; limit <= total; limit++ {
		r := check(t, root, src, drift.Options{MaxDiagnostics: limit})
		if r.Counts != all.Counts || r.Complete != all.Complete || r.Drifted(false) != all.Drifted(false) || r.Drifted(true) != all.Drifted(true) {
			t.Errorf("limit %d: %+v, complete %v", limit, r.Counts, r.Complete)
		}
		if cut := limit < total; len(r.Diagnostics) > limit || rvHas(r.Diagnostics, diag.DiagnosticsTruncated) != cut || len(errorsOf(r)) == 0 {
			t.Errorf("limit %d: %d listed\n%s", limit, len(r.Diagnostics), found(r))
		}
	}
}

// The digest in the message about a unit nobody has confirmed is the one an
// acceptance takes.
func TestReviewMarkerNamesTheDigest(t *testing.T) {
	root := tree{"a.md": "a\n"}.build(t)
	src := synced(t, root, head+units+unit("a", "a.md", "    x-dkcp-review: draft\n"))
	r := check(t, root, src, drift.Options{})
	h := sha256.Sum256([]byte("a\n"))
	if want := "sha256:" + hex.EncodeToString(h[:]); len(r.Diagnostics) != 1 || !strings.Contains(r.Diagnostics[0].Message, want) {
		t.Errorf("%v", r.Diagnostics)
	}
}
