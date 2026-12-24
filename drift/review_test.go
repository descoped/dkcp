package drift_test

// One failing test for each defect the review confirmed. See
// docs/findings-inbox/drift-review.md for the evidence and the fixes.

import (
	"fmt"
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
func TestReviewPathThatNamesNoFile(t *testing.T) {
	root := tree{"a.md": "a\n", "src/x.go": "x\n"}.build(t)
	for _, name := range []string{"src/X.go", "src/gone/../x.go"} {
		src := synced(t, root, head+units+unit("a", "a.md", "")+unit("x", name, ""))
		if r := check(t, root, src, drift.Options{}); !r.Drifted(false) {
			t.Errorf("%s: no drift\n%s", name, found(r))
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
	if !r.Drifted(false) && r.Complete {
		t.Errorf("no drift and complete\n%s", found(r))
	}
}
