package query

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

const fixtureDir = "../conformance/proposed/query"

// fixtureCase is the manifest and the request of one proposed query fixture.
type fixtureCase struct {
	name              string
	manifest, request []byte
}

// fixtureCases reads every case of the proposed query fixtures. The expected
// files are not read here: the conformance runner compares them. These tests
// use the cases as a body of realistic input.
func fixtureCases(t testing.TB) []fixtureCase {
	t.Helper()
	entries, err := os.ReadDir(fixtureDir)
	if err != nil {
		t.Fatal(err)
	}
	var cases []fixtureCase
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		m, err := os.ReadFile(filepath.Join(fixtureDir, e.Name(), "knowledge.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		r, err := os.ReadFile(filepath.Join(fixtureDir, e.Name(), "request.json"))
		if err != nil {
			t.Fatal(err)
		}
		cases = append(cases, fixtureCase{name: e.Name(), manifest: m, request: r})
	}
	if len(cases) < 100 {
		t.Fatalf("only %d fixture cases found in %s", len(cases), fixtureDir)
	}
	return cases
}

// parseRequest reads the request of the case. ok is false for a case that is
// about a request that cannot be read, which the conformance runner covers;
// any other failure to read a request fails the test.
func (c fixtureCase) parseRequest(t testing.TB) (req Request, ok bool) {
	t.Helper()
	req, err := ParseRequest(c.request)
	if err == nil {
		return req, true
	}
	if !strings.HasPrefix(c.name, "error-request-") {
		t.Fatalf("%s: %v", c.name, err)
	}
	return Request{}, false
}

// TestRunIsDeterministic runs every fixture case several times, on one Index
// and on a second Index built from a second parse of the same bytes, from
// several goroutines at once, and requires the same bytes of JSON each time.
// Under the race detector it also shows that an Index is safe to share.
func TestRunIsDeterministic(t *testing.T) {
	for _, c := range fixtureCases(t) {
		req, ok := c.parseRequest(t)
		if !ok {
			continue
		}
		first, _ := manifest.Parse(c.manifest, document.Limits{})
		second, _ := manifest.Parse(c.manifest, document.Limits{})
		shared := NewIndex(first)
		want, err := json.Marshal(shared.Run(req))
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		outputs := make([][]byte, 8)
		for i := range outputs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ix := shared
				if i%2 == 1 {
					ix = NewIndex(second)
				}
				outputs[i], _ = json.Marshal(ix.Run(req))
			}()
		}
		wg.Wait()
		for i, got := range outputs {
			if !bytes.Equal(got, want) {
				t.Errorf("%s: run %d differs:\n%s\n%s", c.name, i, got, want)
			}
		}
	}
}

// TestResponseSharesNothingWithTheIndex overwrites every field of a response
// and checks that the next query on the same Index is not affected.
func TestResponseSharesNothingWithTheIndex(t *testing.T) {
	m := parse(t, goldenManifest)
	ix := NewIndex(m)
	requests := []Request{
		{Terms: []string{"deploy", "legacy"}, MaxTokenBudget: new(int64(2000)), Now: testNow},
		{IncludeAllTemporal: true, Limit: new(0), Now: testNow},
	}
	for _, req := range requests {
		want, err := json.Marshal(ix.Run(req))
		if err != nil {
			t.Fatal(err)
		}
		resp := ix.Run(req)
		if len(resp.Results) == 0 || len(resp.Warnings) == 0 {
			t.Fatalf("the response has nothing to overwrite: %s", want)
		}
		for i := range resp.Results {
			r := &resp.Results[i]
			if r.TokenEstimate != nil {
				*r.TokenEstimate = -1
			}
			if r.SummaryUnit != nil {
				*r.SummaryUnit = "overwritten"
			}
			if r.Temporal != nil {
				*r.Temporal = Temporal{SupersededBy: "overwritten"}
			}
			for j := range r.MatchReason {
				r.MatchReason[j] = "overwritten"
			}
			*r = Result{}
		}
		for i := range resp.Excluded {
			resp.Excluded[i] = Exclusion{}
		}
		for i := range resp.LoadOrder {
			resp.LoadOrder[i] = "overwritten"
		}
		for i := range resp.Warnings {
			resp.Warnings[i] = diag.Diagnostic{}
		}
		got, _ := json.Marshal(ix.Run(req))
		if !bytes.Equal(got, want) {
			t.Errorf("the next query changed:\n got %s\nwant %s", got, want)
		}
	}
}

// TestInvariantsOnFixtures checks the invariants of a response on every
// fixture case, and on every fixture manifest under a set of other requests.
func TestInvariantsOnFixtures(t *testing.T) {
	others := []Request{
		{Now: testNow},
		{Now: testNow, Terms: []string{"deploy", "login", "policy"}, Limit: new(0)},
		{Now: testNow, Terms: []string{"e"}, MaxTokenBudget: new(int64(700))},
		{Now: testNow, MaxTokenBudget: new(int64(700)), OnMissingEstimate: EstimateSizeBytes},
		{Now: testNow, Terms: []string{"a", "i"}, MaxTokenBudget: new(int64(0)), OnMissingEstimate: EstimateExclude},
		{Now: testNow, IncludeAllTemporal: true, Limit: new(1)},
		{Now: testNow, Audience: "agent", SensitivityMax: "internal", ExcludeStale: true, HasCapabilities: []string{}},
		{Now: testNow, Terms: []string{"deploy"}, MaxTokenBudget: new(int64(1000)), IncludeSummaries: new(false), Limit: new(2)},
		{Now: testNow, Terms: []string{"a", "is", "deploy"}, Scorer: ScorerGuarded, MaxTokenBudget: new(int64(700))},
	}
	for _, c := range fixtureCases(t) {
		m, _ := manifest.Parse(c.manifest, document.Limits{})
		req, ok := c.parseRequest(t)
		if !ok {
			req = Request{Now: testNow}
		}
		for i, r := range append([]Request{req}, others...) {
			if problem := checkInvariants(m, r, Run(m, r)); problem != "" {
				t.Errorf("%s, request %d: %s", c.name, i, problem)
			}
		}
	}
}

var exclusionCodes = map[string]bool{
	ExcludedAudience: true, ExcludedScope: true, ExcludedKind: true, ExcludedFormat: true,
	ExcludedDeprecated: true, ExcludedSensitivity: true, ExcludedSensitivityUnknown: true,
	ExcludedCapabilities: true, ExcludedStale: true, ExcludedOutsideValidity: true, ExcludedNoMatch: true,
	ExcludedNotForStrict: true, ExcludedSuperseded: true, ExcludedEstimateMissing: true,
	ExcludedOverBudget: true, ExcludedLimit: true, ExcludedPathInvalid: true, ExcludedNotForUnreadable: true,
}

// checkInvariants checks what must hold for every response, whatever the
// manifest and the request. It returns the first violation, or "".
//
//  1. A response is an error and nothing else, or an answer and no error.
//  2. Every unit of the manifest (the first of each id) is in the results or
//     in the excluded list, once. Each exclusion has a known code, and the
//     list is in declaration order.
//  3. The results are sorted: score, highest first; at equal score a result
//     without a caution before one with; under the hybrid scorer the better
//     place by words; then declaration order, where a
//     substitute stands at the place of the unit it replaces.
//  4. With a limit there are no more results than the limit.
//  5. With a budget, the summed cost of the results is budget_used and is
//     not more than the budget. This holds whether or not budget_exact is
//     true, because a unit of unknown cost counts 0. The warning
//     budget_estimate_missing is there exactly when budget_exact is false.
//  6. The load order is the results in another order, with every unit after
//     the units it depends on.
//  7. The response is the same when the query is run again.
func checkInvariants(m *manifest.Manifest, req Request, resp Response) string {
	if resp.Error != nil {
		if resp.Results != nil || resp.Excluded != nil || resp.LoadOrder != nil || resp.Warnings != nil ||
			resp.BudgetExact != nil || resp.BudgetUsed != nil || resp.Scoring != "" {
			return "a refused request carries more than its error"
		}
		if resp.Error.Code == "" || resp.Error.Message == "" {
			return "an error without a code or a message"
		}
		return ""
	}
	if resp.Results == nil || resp.Excluded == nil || resp.LoadOrder == nil || resp.Warnings == nil {
		return "an answer with a nil list"
	}

	// The units of the manifest, the first of each id, with their position.
	position := map[string]int{}
	var declared []string
	units := map[string]*manifest.Unit{}
	written := m.Units.Value()
	for i := range written {
		id, ok := written[i].ID.Get()
		if !ok || id == "" {
			continue
		}
		if _, seen := position[id]; seen {
			continue
		}
		position[id] = len(declared)
		declared = append(declared, id)
		units[id] = &written[i]
	}

	// 2.
	where := map[string]string{}
	for _, r := range resp.Results {
		if _, known := position[r.UnitID]; !known {
			return fmt.Sprintf("the result %q is not a unit of the manifest", r.UnitID)
		}
		if where[r.UnitID] != "" {
			return fmt.Sprintf("%q is returned twice", r.UnitID)
		}
		where[r.UnitID] = "result"
	}
	last := -1
	for _, e := range resp.Excluded {
		pos, known := position[e.UnitID]
		if !known {
			return fmt.Sprintf("the excluded %q is not a unit of the manifest", e.UnitID)
		}
		if where[e.UnitID] != "" {
			return fmt.Sprintf("%q is listed as %s and as excluded", e.UnitID, where[e.UnitID])
		}
		where[e.UnitID] = "excluded"
		if !exclusionCodes[e.Code] {
			return fmt.Sprintf("%q has the unknown exclusion code %q", e.UnitID, e.Code)
		}
		if pos < last {
			return "the excluded list is not in declaration order"
		}
		last = pos
	}
	for _, id := range declared {
		if where[id] == "" {
			return fmt.Sprintf("%q is neither a result nor excluded", id)
		}
	}

	// 3.
	rank := func(r Result) int {
		if r.SubstitutedFor != "" {
			return position[r.SubstitutedFor]
		}
		return position[r.UnitID]
	}
	byWords := func(r Result) int {
		switch {
		case r.Ranks == nil:
			return 0
		case r.Ranks.Lexical == nil:
			return math.MaxInt
		}
		return *r.Ranks.Lexical
	}
	for i := 1; i < len(resp.Results); i++ {
		a, b := resp.Results[i-1], resp.Results[i]
		switch {
		case a.Score < b.Score:
			return fmt.Sprintf("%q (%d) is ranked before %q (%d)", a.UnitID, a.Score, b.UnitID, b.Score)
		case a.Score > b.Score:
		case a.Caution != "" && b.Caution == "":
			return fmt.Sprintf("the cautioned %q is ranked before %q at the same score", a.UnitID, b.UnitID)
		case (a.Caution == "") != (b.Caution == ""):
		case byWords(a) != byWords(b):
			if byWords(a) > byWords(b) {
				return fmt.Sprintf("%q is ranked before %q, which has the better place by words", a.UnitID, b.UnitID)
			}
		case rank(a) > rank(b):
			return fmt.Sprintf("%q is ranked before %q against declaration order", a.UnitID, b.UnitID)
		}
	}
	for _, r := range resp.Results {
		if r.MatchReason == nil || !sort.StringsAreSorted(r.MatchReason) {
			return fmt.Sprintf("%q: match_reason %v is nil or not sorted", r.UnitID, r.MatchReason)
		}
		if r.SubstitutedFor != "" {
			if _, known := position[r.SubstitutedFor]; !known {
				return fmt.Sprintf("%q substitutes for the unknown %q", r.UnitID, r.SubstitutedFor)
			}
			if where[r.SubstitutedFor] != "excluded" {
				return fmt.Sprintf("%q substitutes for %q, which is not excluded", r.UnitID, r.SubstitutedFor)
			}
		}
		if len(req.Terms) == 0 && (r.Score != 0 || len(r.MatchReason) != 0) {
			return fmt.Sprintf("%q has a score or a reason without terms", r.UnitID)
		}
		if r.Score < 0 {
			return fmt.Sprintf("%q has a negative score", r.UnitID)
		}
	}

	// 4.
	limit := DefaultLimit
	if req.MaxTokenBudget != nil {
		limit = 0
	}
	if req.Limit != nil {
		limit = *req.Limit
	}
	if limit > 0 && len(resp.Results) > limit {
		return fmt.Sprintf("%d results with a limit of %d", len(resp.Results), limit)
	}

	// 5.
	if (req.MaxTokenBudget != nil) != (resp.BudgetExact != nil) || (resp.BudgetExact != nil) != (resp.BudgetUsed != nil) {
		return "the budget fields do not follow the request"
	}
	if req.MaxTokenBudget != nil {
		var sum int64
		exact := true
		for _, r := range resp.Results {
			cost, known := costOf(units[r.UnitID], req.OnMissingEstimate)
			if !known {
				exact = false
			}
			if cost > *req.MaxTokenBudget-sum {
				return fmt.Sprintf("the results cost more than the budget of %d", *req.MaxTokenBudget)
			}
			sum += cost
		}
		if sum != *resp.BudgetUsed {
			return fmt.Sprintf("budget_used is %d, the results cost %d", *resp.BudgetUsed, sum)
		}
		if exact != *resp.BudgetExact {
			return fmt.Sprintf("budget_exact is %v, want %v", *resp.BudgetExact, exact)
		}
		warned := slices.ContainsFunc(resp.Warnings, func(w diag.Diagnostic) bool { return w.Code == diag.BudgetEstimateMissing })
		if warned == exact {
			return fmt.Sprintf("budget_exact is %v and the warning %s is %v", exact, CodeBudgetEstimateMissing, warned)
		}
	}

	// 6.
	if len(resp.LoadOrder) != len(resp.Results) {
		return "the load order is not the results"
	}
	at := map[string]int{}
	for i, id := range resp.LoadOrder {
		if where[id] != "result" {
			return fmt.Sprintf("the load order names %q, which is not a result", id)
		}
		if _, twice := at[id]; twice {
			return fmt.Sprintf("the load order names %q twice", id)
		}
		at[id] = i
	}
	for from, deps := range m.Dependencies().Kept {
		for _, to := range deps {
			a, okA := at[from]
			b, okB := at[to]
			if okA && okB && b > a {
				return fmt.Sprintf("%q is loaded before %q, which it depends on", from, to)
			}
		}
	}

	// 7.
	first, err := json.Marshal(resp)
	if err != nil {
		return "the response does not marshal: " + err.Error()
	}
	second, _ := json.Marshal(Run(m, req))
	if !bytes.Equal(first, second) {
		return "a second run gives another response"
	}
	for _, w := range resp.Warnings {
		if w.Code == "" || w.Severity != diag.SeverityWarning {
			return "a warning without a code or with another severity"
		}
	}
	return ""
}

// costOf computes the cost of a unit under a budget from the manifest, apart
// from the engine: token_estimate, else a quarter of size_bytes rounded up
// unless onMissing is the default, else unknown and 0. A negative figure is
// not a cost.
func costOf(u *manifest.Unit, onMissing string) (cost int64, known bool) {
	hints, ok := u.Hints.Get()
	if !ok {
		return 0, false
	}
	if estimate, ok := hints.TokenEstimate.Get(); ok && estimate >= 0 {
		return estimate, true
	}
	bySize := onMissing == EstimateSizeBytes || onMissing == EstimateExclude
	if size, ok := hints.SizeBytes.Get(); bySize && ok && size >= 0 {
		return size/4 + min(size%4, 1), true
	}
	return 0, false
}

// FuzzRun feeds the engine a request in JSON and a small manifest, and
// checks that it does not panic and that the invariants of a response hold.
// The seeds are the proposed fixtures.
func FuzzRun(f *testing.F) {
	for _, c := range fixtureCases(f) {
		f.Add(c.request, c.manifest)
	}
	f.Add([]byte(`{"now":"2026-07-01T12:00:00Z","terms":["a"],"max_token_budget":3,"limit":1}`), []byte(`
project: p
units:
  - {id: a, path: a.md, intent: a, hints: {token_estimate: 5, summary_unit: b}, temporal: {superseded_by: c}}
  - {id: b, path: b.md, intent: a, hints: {size_bytes: 9}, depends_on: [a], not_for: [a]}
  - {id: c, path: c.md, intent: a, temporal: {superseded_by: a}, not_for: [a], not_for_strict: true}
  - {id: a, path: d.md, intent: a}
  - {path: e.md, intent: a}
`))
	f.Fuzz(func(t *testing.T, request, yaml []byte) {
		req, rerr := ParseRequest(request)
		if rerr != nil {
			if rerr.Code != CodeRequestInvalid {
				t.Fatalf("ParseRequest: code %s", rerr.Code)
			}
			return
		}
		m, _ := manifest.Parse(yaml, document.Limits{MaxBytes: 16 << 10, MaxNodes: 4096})
		if m == nil {
			if resp := Run(m, req); resp.Error == nil || resp.Error.Code != CodeManifestMissing {
				t.Fatalf("no manifest: %+v", resp)
			}
			return
		}
		// The query runs on a manifest whatever a validator would say of
		// it: a consumer has to answer for the file it was given.
		if problem := checkInvariants(m, req, Run(m, req)); problem != "" {
			t.Fatalf("%s\nrequest: %s\nmanifest:\n%s", problem, request, yaml)
		}
	})
}
