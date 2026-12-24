package diag_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
)

func warning(i int) diag.Diagnostic {
	return diag.Diagnostic{Code: "w", Severity: diag.SeverityWarning, Message: fmt.Sprint(i), Line: i}
}

func problem(i int) diag.Diagnostic {
	return diag.Diagnostic{Code: "e", Severity: diag.SeverityError, Message: fmt.Sprint(i), Line: i}
}

// TestCollectorLimitHolds: the limit is the number of entries returned, the
// notice included, for every limit and every number of diagnostics.
func TestCollectorLimitHolds(t *testing.T) {
	for limit := 0; limit <= 6; limit++ {
		effective := max(limit, diag.MinLimit)
		for n := 0; n <= 12; n++ {
			for errorAt := -1; errorAt < n; errorAt++ {
				c := diag.NewCollector(limit)
				for i := 0; i < n; i++ {
					if i == errorAt {
						c.Add(problem(i))
					} else {
						c.Add(warning(i))
					}
				}
				got := c.Diagnostics()
				name := fmt.Sprintf("limit %d, %d added, error at %d", limit, n, errorAt)
				if len(got) > effective {
					t.Fatalf("%s: %d entries returned", name, len(got))
				}
				if n <= effective {
					if len(got) != n || diag.Has(got, diag.DiagnosticsTruncated) {
						t.Fatalf("%s: everything fits, got %v", name, got)
					}
					continue
				}
				last := got[len(got)-1]
				want := fmt.Sprintf("%d more diagnostics are not listed", n-(effective-1))
				if len(got) != effective || last.Code != diag.DiagnosticsTruncated || last.Severity != diag.SeverityInfo || last.Message != want {
					t.Fatalf("%s: got %d entries, last %v; want the notice %q", name, len(got), last, want)
				}
				if (errorAt >= 0) != diag.HasErrors(got) {
					t.Fatalf("%s: the verdict changed: %v", name, got)
				}
			}
		}
	}
}

func TestCollectorKeepsTheFirstDiagnostics(t *testing.T) {
	c := diag.NewCollector(4)
	for i := 1; i <= 9; i++ {
		c.Add(warning(i))
	}
	got := c.Diagnostics()
	for i := 0; i < 3; i++ {
		if got[i].Line != i+1 {
			t.Fatalf("kept %v, want the first three", got)
		}
	}
}

func TestCollectorFullAndAccepts(t *testing.T) {
	c := diag.NewCollector(3)
	if c.Full() || !c.Accepts(diag.SeverityWarning) {
		t.Fatal("an empty collector is not full")
	}
	c.Add(warning(1))
	c.Add(warning(2))
	c.Add(warning(3))
	if !c.Full() || c.Accepts(diag.SeverityWarning) {
		t.Fatal("a collector at its limit is full for warnings")
	}
	if !c.Accepts(diag.SeverityError) {
		t.Fatal("the first error is always accepted")
	}
	c.Add(problem(4))
	if c.Accepts(diag.SeverityError) {
		t.Fatal("a second error is not accepted once full")
	}
	got := c.Diagnostics()
	if len(got) != 3 || got[0].Line != 1 || got[1].Line != 4 || got[2].Message != "2 more diagnostics are not listed" {
		t.Fatalf("got %v", got)
	}
}

func TestCollectorOmit(t *testing.T) {
	c := diag.NewCollector(3)
	c.Add(warning(1))
	c.Add(warning(2))
	c.Add(warning(3))
	c.Omit(10)
	c.Omit(0)
	got := c.Diagnostics()
	if len(got) != 3 || got[2].Message != "11 more diagnostics are not listed" {
		t.Fatalf("got %v", got)
	}
}

func TestCollectorSort(t *testing.T) {
	c := diag.NewCollector(10)
	c.Add(warning(3))
	c.Add(problem(2))
	c.Add(warning(1))
	c.Sort()
	got := c.Diagnostics()
	if got[0].Line != 1 || got[1].Line != 2 || got[2].Line != 3 {
		t.Fatalf("got %v", got)
	}
	if empty := diag.NewCollector(10).Diagnostics(); empty != nil {
		t.Fatalf("an empty collector returns nil, got %v", empty)
	}
}

// TestCollectorOmittedCountDoesNotOverflow: the count of diagnostics not
// listed was a plain sum. A rule may omit the product of two counts in one
// call, and a sum that wrapped to a negative number made the Collector read
// as not full and the notice name a negative number.
//
// Rule: the count stops at the largest int.
func TestCollectorOmittedCountDoesNotOverflow(t *testing.T) {
	c := diag.NewCollector(3)
	for i := 0; i < 3; i++ {
		c.Add(warning(i))
	}
	c.Omit(math.MaxInt)
	c.Omit(math.MaxInt)
	c.Add(warning(4))
	if !c.Full() {
		t.Error("the Collector is not full after more than it can list")
	}
	got := c.Diagnostics()
	if len(got) != 3 {
		t.Fatalf("%d diagnostics, want the limit of 3", len(got))
	}
	notice := got[len(got)-1]
	if notice.Code != diag.DiagnosticsTruncated || !strings.HasPrefix(notice.Message, fmt.Sprint(math.MaxInt)+" ") {
		t.Errorf("the notice: %v", notice)
	}
}

// TestCollectorAddNotice: a diagnostic about the run as a whole is listed
// for every limit of 3 or more and every number of diagnostics before it,
// the first error stays listed beside it, and the limit and the count of
// what is not listed hold.
func TestCollectorAddNotice(t *testing.T) {
	for _, severity := range []diag.Severity{diag.SeverityInfo, diag.SeverityError} {
		about := diag.Diagnostic{Code: "about", Severity: severity}
		for limit := diag.MinLimit; limit <= 6; limit++ {
			for n := 0; n <= 12; n++ {
				for errorAt := -1; errorAt < n; errorAt++ {
					c := diag.NewCollector(limit)
					for i := 0; i < n; i++ {
						if i == errorAt {
							c.Add(problem(i))
						} else {
							c.Add(warning(i))
						}
					}
					c.AddNotice(about)
					c.Sort()
					got := c.Diagnostics()
					name := fmt.Sprintf("severity %s, limit %d, %d before, error at %d", severity, limit, n, errorAt)
					if len(got) != min(n+1, limit) {
						t.Fatalf("%s: %d entries returned", name, len(got))
					}
					if errorAt >= 0 && !diag.Has(got, "e") {
						t.Fatalf("%s: the first error is not listed: %v", name, got)
					}
					if (limit > diag.MinLimit || errorAt < 0) && !diag.Has(got, "about") {
						t.Fatalf("%s: the notice is not listed: %v", name, got)
					}
					if n+1 > limit {
						want := fmt.Sprintf("%d more diagnostics are not listed", n+1-(limit-1))
						if last := got[len(got)-1]; last.Message != want {
							t.Fatalf("%s: last %v, want %q", name, last, want)
						}
					}
				}
			}
		}
	}
}

// Rule: a list that is shortened keeps its order and says how many entries
// it left out. An error stays before a warning, a warning before an info,
// and the notice that files were not checked before all but one error.
func TestCollectorShortened(t *testing.T) {
	notice := diag.Diagnostic{Code: diag.FileChecksSkipped, Severity: diag.SeverityInfo, Line: 3}
	info := func(i int) diag.Diagnostic { return diag.Diagnostic{Code: "i", Severity: diag.SeverityInfo, Line: i} }
	c := diag.NewCollector(100)
	for _, d := range []diag.Diagnostic{info(1), warning(2), notice, problem(4), warning(5), problem(6)} {
		c.Add(d)
	}
	for limit, want := range map[int]string{
		0: "4", 2: "4", 3: "3 4", 4: "3 4 6", 5: "2 3 4 6", 6: "1 2 3 4 5 6", 7: "1 2 3 4 5 6",
	} {
		got := c.Shortened(limit)
		var lines []string
		for _, d := range got {
			if d.Code != diag.DiagnosticsTruncated {
				lines = append(lines, fmt.Sprint(d.Line))
			}
		}
		if strings.Join(lines, " ") != want || len(got) > max(limit, diag.MinLimit) {
			t.Errorf("limit %d: %v", limit, got)
		}
		if left := 6 - len(lines); left > 0 && got[len(got)-1].Message != fmt.Sprintf("%d more diagnostics are not listed", left) {
			t.Errorf("limit %d: %v", limit, got[len(got)-1])
		}
	}
	if c.Truncated() {
		t.Error("nothing was dropped")
	}
	// What a full collector dropped counts too.
	c = diag.NewCollector(4)
	for i := range 10 {
		c.Add(warning(i))
	}
	if got := c.Shortened(3); !c.Truncated() || len(got) != 3 || got[2].Message != "8 more diagnostics are not listed" {
		t.Errorf("%v", got)
	}
}
