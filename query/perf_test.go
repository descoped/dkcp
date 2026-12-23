package query

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// largeManifest builds a manifest of n units. Every unit has an intent, five
// triggers, two aliases, a not_for entry, a cost, a dependency on the unit
// before it and a summary unit, so every step of the pipeline has work.
func largeManifest(tb testing.TB, n int) *manifest.Manifest {
	tb.Helper()
	largeMu.Lock()
	defer largeMu.Unlock()
	if m := largeBuilt[n]; m != nil {
		return m
	}
	topics := []string{"deploy", "rollback", "authentication", "billing", "backup", "monitoring", "release", "incident"}
	var b strings.Builder
	b.WriteString("kcp_version: \"0.34\"\nproject: large\nversion: \"1.0.0\"\nunits:\n")
	for i := 0; i < n; i++ {
		topic := topics[i%len(topics)]
		fmt.Fprintf(&b, "  - id: unit-%05d\n", i)
		fmt.Fprintf(&b, "    path: docs/%s/unit-%05d.md\n", topic, i)
		fmt.Fprintf(&b, "    intent: \"How does %s work for service %d, and what must an operator check first?\"\n", topic, i)
		fmt.Fprintf(&b, "    audience: [agent, operator]\n")
		fmt.Fprintf(&b, "    triggers: [%s, service-%d, runbook, \"how to %s\", checklist]\n", topic, i, topic)
		fmt.Fprintf(&b, "    aliases: [u%d, %s-%d]\n", i, topic, i)
		fmt.Fprintf(&b, "    not_for: [\"Legacy %s of service %d\"]\n", topic, i)
		fmt.Fprintf(&b, "    hints: {token_estimate: %d, summary_unit: unit-%05d}\n", 100+i%900, (i+1)%n)
		if i > 0 {
			fmt.Fprintf(&b, "    depends_on: [unit-%05d]\n", i-1)
		}
	}
	m, diags := manifest.Parse([]byte(b.String()), document.Limits{MaxBytes: 64 << 20, MaxNodes: 10_000_000})
	if m == nil || diag.HasErrors(diags) {
		tb.Fatalf("the large manifest does not parse: %v", diags)
	}
	largeBuilt[n] = m
	return m
}

// A manifest is read-only once parsed, so the tests and benchmarks share one
// of each size: parsing 10,000 units costs far more than querying them.
var (
	largeMu    sync.Mutex
	largeBuilt = map[int]*manifest.Manifest{}
)

// heavyRequest has eight terms, every filter and a budget, so no step is
// skipped.
func heavyRequest() Request {
	return Request{
		Terms:           []string{"deploy", "rollback", "service-42", "operator", "how to", "legacy", "checklist", "zzz"},
		Audience:        "agent",
		SensitivityMax:  "",
		HasCapabilities: []string{"kubectl"},
		ExcludeStale:    true,
		MaxTokenBudget:  new(int64(50_000)),
		Now:             testNow,
	}
}

// TestTenThousandUnits bounds the time of a query over a manifest of 10,000
// units, the size the specification suggests as the largest a consumer must
// accept (SPEC §3.6). The bounds are generous, so that a loaded machine and
// the race detector do not make the test fail: the measured times are a few
// milliseconds. A change that makes the work quadratic in the number of
// units takes far longer and fails.
func TestTenThousandUnits(t *testing.T) {
	const units = 10_000
	m := largeManifest(t, units)

	start := time.Now()
	ix := NewIndex(m)
	built := time.Since(start)
	if ix.Len() != units {
		t.Fatalf("Len() = %d", ix.Len())
	}

	start = time.Now()
	resp := ix.Run(heavyRequest())
	ran := time.Since(start)
	if resp.Error != nil {
		t.Fatal(resp.Error)
	}
	if len(resp.Results) == 0 || len(resp.Results)+len(resp.Excluded) != units {
		t.Fatalf("%d results and %d excluded of %d units", len(resp.Results), len(resp.Excluded), units)
	}
	if problem := checkInvariants(m, heavyRequest(), resp); problem != "" {
		t.Error(problem)
	}

	// No limit and no terms: every unit is a result and the load order
	// walks the whole dependency chain.
	start = time.Now()
	all := ix.Run(Request{Now: testNow, Limit: new(0)})
	ranAll := time.Since(start)
	if len(all.Results) != units || len(all.LoadOrder) != units {
		t.Fatalf("%d results, %d in the load order", len(all.Results), len(all.LoadOrder))
	}

	t.Logf("%d units: index %v, query with 8 terms and a budget %v, query for everything %v", units, built, ran, ranAll)
	const bound = 5 * time.Second
	if built > bound || ran > bound || ranAll > bound {
		t.Errorf("slower than %v: index %v, query %v, everything %v", bound, built, ran, ranAll)
	}
}

// TestCostGrowsWithTheManifest checks the shape of the cost, not its size:
// ten times the units must not cost a hundred times the time. It compares
// best-of-five timings and allows a factor of 40 where 10 is expected, so
// only a quadratic step fails it.
func TestCostGrowsWithTheManifest(t *testing.T) {
	if testing.Short() {
		t.Skip("timing test")
	}
	best := func(ix *Index) time.Duration {
		fastest := time.Duration(1 << 62)
		for i := 0; i < 5; i++ {
			start := time.Now()
			ix.Run(heavyRequest())
			if d := time.Since(start); d < fastest {
				fastest = d
			}
		}
		return fastest
	}
	small := best(NewIndex(largeManifest(t, 1_000)))
	large := best(NewIndex(largeManifest(t, 10_000)))
	t.Logf("1,000 units: %v; 10,000 units: %v; ratio %.1f", small, large, float64(large)/float64(small))
	if large > 40*small+50*time.Millisecond {
		t.Errorf("10,000 units take %v, 1,000 take %v: the cost is not linear in the manifest", large, small)
	}
}

// BenchmarkRun10000 measures one query over a prepared index of 10,000
// units: eight terms, the filters and a budget.
func BenchmarkRun10000(b *testing.B) {
	ix := NewIndex(largeManifest(b, 10_000))
	req := heavyRequest()
	b.ReportAllocs()
	for b.Loop() {
		if resp := ix.Run(req); resp.Error != nil {
			b.Fatal(resp.Error)
		}
	}
}

// BenchmarkRunTop5 measures the common query: three terms, no budget, the
// first five results.
func BenchmarkRunTop5(b *testing.B) {
	ix := NewIndex(largeManifest(b, 10_000))
	req := Request{Terms: []string{"deploy", "service-42", "checklist"}, Now: testNow}
	b.ReportAllocs()
	for b.Loop() {
		if resp := ix.Run(req); resp.Error != nil {
			b.Fatal(resp.Error)
		}
	}
}

// BenchmarkNewIndex10000 measures preparing a manifest of 10,000 units.
func BenchmarkNewIndex10000(b *testing.B) {
	m := largeManifest(b, 10_000)
	b.ReportAllocs()
	for b.Loop() {
		NewIndex(m)
	}
}
