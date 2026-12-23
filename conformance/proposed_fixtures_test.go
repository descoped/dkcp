package conformance_test

import (
	"path/filepath"
	"strings"
	"testing"
)

const proposedFixturesDir = "proposed/fixtures"

// The totals for the proposed validation pairs. A pair whose expected file
// has "_open": true pins an outcome that its finding does not settle: it is
// run and reported, and it never fails the test, whichever way it goes. The
// counts of open pairs are asserted all the same, so that a change in what
// this implementation does with an open question is seen.
//
// A change in these numbers means a pair or the implementation changed. Find
// out which; never adjust the numbers, or a pair, to make the test pass.
const (
	wantProposedPassed        = 57
	wantProposedOpenAgreeing  = 13
	wantProposedOpenDiffering = 0
	wantProposedFailed        = 0
)

// TestConformanceProposedFixtures runs every pair under
// conformance/proposed/fixtures through runFixture, the code that judges the
// upstream suite, so a proposed pair is held to exactly the rules an
// upstream pair is. The format is upstream's with three more keys:
// warning_count, effective and _open
// (conformance/proposed/fixtures/README.md).
func TestConformanceProposedFixtures(t *testing.T) {
	var passed, openAgreeing, openDiffering, failed int
	for _, path := range fixtureFiles(t, proposedFixturesDir) {
		name := filepath.ToSlash(strings.TrimPrefix(path, proposedFixturesDir+string(filepath.Separator)))
		o := runFixture(path)
		problems := append(append([]string{}, o.failures...), o.waived...)
		switch {
		case o.skipped:
			// Every YAML file here is half of a pair.
			failed++
			t.Errorf("FAIL %s\n        - no expected file", name)
		case o.open && len(problems) == 0:
			openAgreeing++
			t.Logf("OPEN, agrees  %s%s", name, o.detail)
		case o.open:
			openDiffering++
			t.Logf("OPEN, differs %s\n        - %s", name, strings.Join(problems, "\n        - "))
		case len(problems) > 0:
			// The cross-impl waiver of upstream's runners is not for these
			// pairs: a check it would excuse is a failure.
			failed++
			t.Errorf("FAIL %s\n        - %s", name, strings.Join(problems, "\n        - "))
		default:
			passed++
			t.Logf("PASS %s%s", name, o.detail)
		}
	}

	t.Logf("Results: %d passed, %d open and agreeing, %d open and differing, %d failed",
		passed, openAgreeing, openDiffering, failed)
	if failed != wantProposedFailed {
		t.Errorf("%d pairs failed, want %d", failed, wantProposedFailed)
	}
	if passed != wantProposedPassed || openAgreeing != wantProposedOpenAgreeing || openDiffering != wantProposedOpenDiffering {
		t.Errorf("totals: %d passed, %d open and agreeing, %d open and differing; want %d, %d and %d",
			passed, openAgreeing, openDiffering, wantProposedPassed, wantProposedOpenAgreeing, wantProposedOpenDiffering)
	}
}
