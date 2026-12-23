package query

import (
	"encoding/json"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
)

// The measurements behind two decisions, kept as tests so the numbers in
// docs/findings-inbox/query.md stay true: the rule of not_for matching
// (finding Q12, with Q9) and what one-letter and two-letter terms do to the
// scores (findings Q1 and Q12). The input is the 30 natural questions of the
// interoperability harness and the recorded answers of the reference tools.

type interopQuestions struct {
	AsOf      string `json:"as_of"`
	Questions []struct {
		Name     string `json:"name"`
		Manifest string `json:"manifest"`
		Question string `json:"question"`
	} `json:"questions"`
}

func readQuestions(t testing.TB) interopQuestions {
	t.Helper()
	var qs interopQuestions
	data, err := os.ReadFile("../testdata/interop/questions.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &qs); err != nil {
		t.Fatal(err)
	}
	if len(qs.Questions) != 30 {
		t.Fatalf("%d questions, want 30", len(qs.Questions))
	}
	return qs
}

// referenceRecord is one recorded query of a reference tool.
type referenceRecord struct {
	Case  string `json:"case"`
	Query struct {
		Error   string `json:"error"`
		Results []struct {
			ID      string `json:"id"`
			Score   int    `json:"score"`
			Caution string `json:"caution"`
		} `json:"results"`
	} `json:"query"`
}

func readRecords(t testing.TB, subject string) map[string]referenceRecord {
	t.Helper()
	data, err := os.ReadFile("../testdata/interop/records/" + subject + "/query.json")
	if err != nil {
		t.Fatal(err)
	}
	var list []referenceRecord
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	out := make(map[string]referenceRecord, len(list))
	for _, r := range list {
		out[r.Case] = r
	}
	return out
}

func (r referenceRecord) top(n int) []string {
	var out []string
	for i := 0; i < n && i < len(r.Query.Results); i++ {
		out = append(out, r.Query.Results[i].ID)
	}
	return out
}

// TestNotForRuleMeasured fires the terms of the 30 questions against the 19
// not_for entries that the spec and RFC-0015 give as examples, under each
// candidate rule, and pins the counts. No manifest of the upstream corpus
// declares not_for, so the questions cannot be measured on their own
// manifests; the entries of the examples are the only ones written by the
// authors of the field.
//
// A pair is one question and one entry; it fires when any term of the
// question fires the entry. None of the questions is about the subject of
// an entry in the way the entry means, so nearly every pair that fires is a
// unit demoted, or with not_for_strict removed, for a question it could
// answer.
func TestNotForRuleMeasured(t *testing.T) {
	qs := readQuestions(t)
	var file struct {
		Entries []struct {
			Entry  string `json:"entry"`
			Source string `json:"source"`
		} `json:"entries"`
	}
	data, err := os.ReadFile("testdata/not-for-entries.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Entries) != 19 {
		t.Fatalf("%d entries, want 19", len(file.Entries))
	}

	rules := []struct {
		name          string
		rule          notForRule
		wantPairs     int
		wantQuestions int
		wantTerms     string
	}{
		{"substring, as the reference tools", notForRule{}, 345, 29,
			"a:126 an:24 analytics:1 and:6 architecture:1 authentication:2 database:1 do:32 for:4 from:1 how:20 i:224 implementation:1 in:12 it:3 kcp:3 migration:1 not:1 patterns:1 run:1 the:18 to:4 v2:1 work:2"},
		{"substring, terms of 2 or more", notForRule{minLength: 2}, 130, 29, ""},
		{"substring, terms of 3 or more", notForRule{minLength: 3}, 61, 28,
			"analytics:1 and:6 architecture:1 authentication:2 database:1 for:4 from:1 how:20 implementation:1 kcp:3 migration:1 not:1 patterns:1 run:1 the:18 work:2"},
		{"substring, terms of 4 or more", notForRule{minLength: 4}, 11, 8,
			"analytics:1 architecture:1 authentication:2 database:1 from:1 implementation:1 migration:1 patterns:1 work:2"},
		{"whole words (the rule of Run)", notForRule{wholeWords: true}, 43, 25,
			"analytics:1 and:6 architecture:1 authentication:2 database:1 for:4 from:1 how:20 implementation:1 kcp:3 migration:1 patterns:1 to:3 v2:1"},
		{"whole words, terms of 4 or more", notForRule{wholeWords: true, minLength: 4}, 9, 6,
			"analytics:1 architecture:1 authentication:2 database:1 from:1 implementation:1 migration:1 patterns:1"},
	}
	if defaultNotForRule != rules[4].rule {
		t.Errorf("the rule of Run is %+v; the measurement describes %+v", defaultNotForRule, rules[4].rule)
	}
	for _, r := range rules {
		pairs, questions := 0, 0
		byTerm := map[string]int{}
		for _, q := range qs.Questions {
			terms := SplitQuestion(q.Question)
			any := false
			for _, e := range file.Entries {
				entry := Normalize(e.Entry)
				fired := false
				for _, term := range terms {
					if r.rule.fires(entry, term) {
						byTerm[term]++
						fired = true
					}
				}
				if fired {
					pairs++
					any = true
				}
			}
			if any {
				questions++
			}
		}
		var terms []string
		for term, n := range byTerm {
			terms = append(terms, term+":"+strconv.Itoa(n))
		}
		sort.Strings(terms)
		got := strings.Join(terms, " ")
		t.Logf("%-34s %3d of 570 pairs, %2d of 30 questions; firing terms: %s", r.name, pairs, questions, got)
		if pairs != r.wantPairs || questions != r.wantQuestions {
			t.Errorf("%s: %d pairs and %d questions, want %d and %d", r.name, pairs, questions, r.wantPairs, r.wantQuestions)
		}
		if r.wantTerms != "" && got != r.wantTerms {
			t.Errorf("%s: firing terms\n got %s\nwant %s", r.name, got, r.wantTerms)
		}
	}
}

// TestNotForProbesAgainstReference runs the not_for probes of the harness
// and compares with the recorded answers of the reference bridge.
func TestNotForProbesAgainstReference(t *testing.T) {
	bridge := readRecords(t, "kcp-mcp")
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	run := func(probe, question string) Response {
		resp := Run(interopManifest(t, probe), Request{Terms: SplitQuestion(question), Now: now, Limit: new(0)})
		if resp.Error != nil {
			t.Fatal(resp.Error)
		}
		return resp
	}
	recorded := func(name string) map[string]string {
		rec, ok := bridge[name]
		if !ok {
			t.Fatalf("no record %s", name)
		}
		out := map[string]string{}
		for _, r := range rec.Query.Results {
			out[r.ID] = r.Caution
		}
		return out
	}

	// The defect of finding Q12. The question has no word in common with
	// the entry "End-user login and session management". In the bridge the
	// word "I" fires it: the strict unit is gone and the soft one carries a
	// caution. Here neither happens.
	ref := recorded("probe-not-for-strict/without-the-word")
	if _, returned := ref["api-authentication"]; returned || ref["api-authentication-soft"] == "" {
		t.Errorf("the record no longer shows the defect: %v", ref)
	}
	resp := run("probe-not-for-strict", "how do I configure api tokens")
	if code, out := excluded(resp)["api-authentication"]; out {
		t.Errorf("the strict unit is left out (%s) for a question without a word of its not_for entry", code)
	}
	for _, r := range resp.Results {
		if r.Caution != "" {
			t.Errorf("%s carries a caution: %s", r.UnitID, r.Caution)
		}
	}

	// What whole words do not solve (finding Q9). The question is about API
	// tokens and shares the word "login" with the entry. The strict unit is
	// left out here as in the bridge.
	ref = recorded("probe-not-for-strict/shared-word")
	if _, returned := ref["api-authentication"]; returned {
		t.Errorf("the record changed: %v", ref)
	}
	resp = run("probe-not-for-strict", "how do I configure api login tokens")
	wantExcluded(t, resp, "api-authentication", ExcludedNotForStrict)

	// Direction and demotion: the same outcome as the bridge.
	ref = recorded("probe-not-for-direction/one-term")
	resp = run("probe-not-for-direction", "login")
	for _, r := range resp.Results {
		if (r.Caution != "") != (ref[r.UnitID] != "") {
			t.Errorf("%s: caution %q here, %q in the bridge", r.UnitID, r.Caution, ref[r.UnitID])
		}
	}

	// The tie of finding Q9: in the bridge the unit "control" (score 1, no
	// not_for match) is last, after two demoted units of the same score.
	// Here an uncautioned unit comes before a cautioned one of equal score.
	rec := bridge["probe-not-for-soft/demotion"]
	if got := rec.top(5); len(got) != 5 || got[4] != "control" {
		t.Errorf("the record changed: %v", got)
	}
	resp = run("probe-not-for-soft", "ledger")
	position := map[string]int{}
	for i, r := range resp.Results {
		position[r.UnitID] = i
	}
	for _, r := range resp.Results {
		if r.Score == 1 && r.Caution != "" && position[r.UnitID] < position["control"] {
			t.Errorf("the demoted %s is ranked before control at the same score", r.UnitID)
		}
	}
}

// rankGuarded ranks the units of an index for the terms as Run does with no
// filter but the defaults, with one change to the scorer: a term of fewer
// than three code points matches a field only as a whole word. It exists to
// measure that change; the engine does not use it.
func rankGuarded(t testing.TB, ix *Index, terms []string, now time.Time) []string {
	t.Helper()
	req := Request{Terms: terms, Now: now}
	s, err := req.check()
	if err != nil {
		t.Fatal(err)
	}
	match := func(field, term string) bool {
		if utf8.RuneCountInString(term) < 3 {
			return containsWord(field, term)
		}
		return contains(field, term)
	}
	anyMatch := func(fields []string, term string) bool {
		for _, field := range fields {
			if match(field, term) {
				return true
			}
		}
		return false
	}
	type scored struct {
		id    string
		score int
	}
	var ranked []scored
	today := temporal.Day(now)
	for i := range ix.units {
		u := &ix.units[i]
		if u.failsPredicate(s, today, today) != "" {
			continue
		}
		score := 0
		for _, term := range s.terms {
			if anyMatch(u.triggers, term) {
				score += 5
			}
			if match(u.intentNormal, term) {
				score += 3
			}
			if match(u.idNormal, term) || match(u.pathNormal, term) || anyMatch(u.aliasesNormal, term) {
				score++
			}
		}
		if score > 0 {
			ranked = append(ranked, scored{u.id, score})
		}
	}
	sort.SliceStable(ranked, func(a, b int) bool { return ranked[a].score > ranked[b].score })
	out := make([]string, len(ranked))
	for i, r := range ranked {
		out[i] = r.id
	}
	return out
}

// TestQuestionsAgainstReference runs the 30 questions through SplitQuestion
// and the engine and pins three measurements.
//
//  1. How many units a question matches at all. With substring matching, a
//     one-letter or two-letter word of the question is contained in almost
//     every text, so almost every unit scores above 0 and "no match" removes
//     almost nothing.
//  2. How the first result and the first five change when the short terms
//     stop matching inside words: once by leaving out the terms shorter than
//     three characters, which is what the reference CLI does, and once by
//     matching those terms as whole words only.
//  3. How often the first result and the first five are those of the
//     reference CLI and of the reference bridge. The bridge answers only 14
//     of the 30: it refuses the 16 questions over upstream's own manifest,
//     whose signature does not verify at the tag (finding SG1).
//
// For five questions the expected unit is beyond doubt, because one unit of
// the manifest is about exactly what is asked. The test pins where that unit
// ranks under each of the three ways.
func TestQuestionsAgainstReference(t *testing.T) {
	qs := readQuestions(t)
	cli, bridge := readRecords(t, "kcp-cli"), readRecords(t, "kcp-mcp")
	now, err := time.Parse(time.RFC3339, qs.AsOf+"T12:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	indexes := map[string]*Index{}
	first := func(list []string, n int) []string {
		if len(list) > n {
			list = list[:n]
		}
		return list
	}
	sameSet := func(a, b []string) bool {
		a, b = append([]string(nil), a...), append([]string(nil), b...)
		sort.Strings(a)
		sort.Strings(b)
		return equal(a, b)
	}
	rankOf := func(list []string, id string) int {
		for i, got := range list {
			if got == id {
				return i + 1
			}
		}
		return 0
	}
	// The unit each of these questions is about, and its rank (0: not
	// returned) with all terms, without the short terms, and with the short
	// terms matched as whole words.
	obvious := map[string]struct {
		unit string
		want [3]int
	}{
		"q11": {"parser-python", [3]int{1, 1, 1}},        // How do I install the Python parser?
		"q12": {"parser-java", [3]int{6, 1, 1}},          // Is there a Java implementation?
		"q16": {"bridge-typescript", [3]int{1, 1, 1}},    // Where is the MCP bridge?
		"q17": {"iam-sso", [3]int{2, 1, 1}},              // How do I set up single sign-on?
		"q28": {"analytics-export-api", [3]int{2, 1, 1}}, // Can I export analytics in bulk?
	}

	var pairs, matched, matchedLong, matchedGuarded int
	var longFirst, longFive, guardedFirst, guardedFive int // unchanged from all terms
	var cliFirst, cliFive int                              // equal to the CLI
	var bridgeAnswered, bridgeFirst, bridgeFive int        // equal to the bridge
	for _, q := range qs.Questions {
		ix := indexes[q.Manifest]
		if ix == nil {
			data, err := os.ReadFile("../" + q.Manifest)
			if err != nil {
				t.Fatal(err)
			}
			m, _ := manifest.Parse(data, document.Limits{})
			if m == nil {
				t.Fatalf("%s does not parse", q.Manifest)
			}
			ix = NewIndex(m)
			indexes[q.Manifest] = ix
		}
		terms := SplitQuestion(q.Question)
		var long []string
		for _, term := range terms {
			if utf8.RuneCountInString(term) >= 3 {
				long = append(long, term)
			}
		}
		allResp := ix.Run(Request{Terms: terms, Now: now, Limit: new(0)})
		longResp := ix.Run(Request{Terms: long, Now: now, Limit: new(0)})
		if allResp.Error != nil || longResp.Error != nil {
			t.Fatal(allResp.Error, longResp.Error)
		}
		all, withoutShort, guarded := ids(allResp), ids(longResp), rankGuarded(t, ix, terms, now)

		pairs += ix.Len()
		matched += len(all)
		matchedLong += len(withoutShort)
		matchedGuarded += len(guarded)
		if equal(first(all, 1), first(withoutShort, 1)) {
			longFirst++
		}
		if sameSet(first(all, 5), first(withoutShort, 5)) {
			longFive++
		}
		if equal(first(all, 1), first(guarded, 1)) {
			guardedFirst++
		}
		if sameSet(first(all, 5), first(guarded, 5)) {
			guardedFive++
		}
		c := cli["corpus/"+q.Name]
		if equal(first(all, 1), c.top(1)) {
			cliFirst++
		}
		if sameSet(first(all, 5), c.top(5)) {
			cliFive++
		}
		if b := bridge["corpus/"+q.Name]; b.Query.Error == "" {
			bridgeAnswered++
			if equal(first(all, 1), b.top(1)) {
				bridgeFirst++
			}
			if sameSet(first(all, 5), b.top(5)) {
				bridgeFive++
			}
		}
		if o, ok := obvious[q.Name]; ok {
			got := [3]int{rankOf(all, o.unit), rankOf(withoutShort, o.unit), rankOf(guarded, o.unit)}
			t.Logf("%s %q: %s ranks %d with all terms, %d without the short terms, %d with short terms as whole words",
				q.Name, q.Question, o.unit, got[0], got[1], got[2])
			if got != o.want {
				t.Errorf("%s: %s ranks %v, want %v", q.Name, o.unit, got, o.want)
			}
		}
	}
	t.Logf("units matched, of %d: %d with all terms, %d without the terms shorter than 3, %d with those terms as whole words",
		pairs, matched, matchedLong, matchedGuarded)
	t.Logf("without the short terms: the first result is unchanged for %d of 30 questions, the first five for %d", longFirst, longFive)
	t.Logf("short terms as whole words: the first result is unchanged for %d of 30 questions, the first five for %d", guardedFirst, guardedFive)
	t.Logf("reference CLI: same first result for %d of 30, same first five for %d", cliFirst, cliFive)
	t.Logf("reference bridge: answered %d of 30; same first result for %d, same first five for %d", bridgeAnswered, bridgeFirst, bridgeFive)

	got := []int{pairs, matched, matchedLong, matchedGuarded, longFirst, longFive, guardedFirst, guardedFive,
		cliFirst, cliFive, bridgeAnswered, bridgeFirst, bridgeFive}
	want := []int{1001, 926, 718, 769, 23, 9, 23, 10, 15, 8, 14, 10, 10}
	names := []string{"unit-question pairs", "matched", "matched without short terms", "matched with short terms as words",
		"first unchanged without short terms", "five unchanged without short terms",
		"first unchanged with short terms as words", "five unchanged with short terms as words",
		"CLI first", "CLI five", "bridge answered", "bridge first", "bridge five"}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("%s: %d, want %d", names[i], got[i], want[i])
		}
	}
}

// interopCase is one request of the interoperability harness, in the form
// the harness gives to the reference tools.
type interopCase struct {
	Name    string `json:"name"`
	Request struct {
		Question           string   `json:"question"`
		AsOf               string   `json:"as_of"`
		Audience           string   `json:"audience"`
		Scope              string   `json:"scope"`
		SensitivityMax     string   `json:"sensitivity_max"`
		MaxTokenBudget     *int64   `json:"max_token_budget"`
		IncludeSummaries   *bool    `json:"include_summaries"`
		ExcludeDeprecated  *bool    `json:"exclude_deprecated"`
		ExcludeStale       bool     `json:"exclude_stale"`
		HasCapabilities    []string `json:"has_capabilities"`
		FederationScope    string   `json:"federation_scope"`
		IncludeAllTemporal bool     `json:"include_all_temporal"`
		RawCLIArgs         []string `json:"raw_cli_args"`
	} `json:"request"`
}

// outcome writes a response or a reference record as one line: the error, or
// "id score" for each result in order, with "!" after a cautioned one.
func outcome(resp Response) string {
	if resp.Error != nil {
		return "error " + resp.Error.Code
	}
	parts := make([]string, len(resp.Results))
	for i, r := range resp.Results {
		parts[i] = r.UnitID + " " + strconv.Itoa(r.Score)
		if r.Caution != "" {
			parts[i] += "!"
		}
	}
	return strings.Join(parts, ", ")
}

func (r referenceRecord) outcome() string {
	if r.Query.Error != "" {
		return "error"
	}
	parts := make([]string, len(r.Query.Results))
	for i, res := range r.Query.Results {
		parts[i] = res.ID + " " + strconv.Itoa(res.Score)
		if res.Caution != "" {
			parts[i] += "!"
		}
	}
	return strings.Join(parts, ", ")
}

func (r referenceRecord) ids() string {
	if r.Query.Error != "" {
		return "error"
	}
	return strings.Join(r.top(len(r.Query.Results)), ",")
}

// TestProbesAgainstReference runs every probe and worked example of the
// interoperability harness through SplitQuestion and the engine, and counts
// how often the answer is the one a reference tool recorded: the same units
// in the same order, and those with the same scores too. The test logs every
// case, so "go test -v -run TestProbesAgainstReference" prints the whole
// comparison; docs/findings-inbox/query.md explains the differences by
// family.
//
// The reference tools read the wall clock for "today", so the harness gives
// each probe its evaluation date as as_of. The engine takes that date as
// Request.Now, which also sets the day staleness is judged on. A probe with
// include_all_temporal has no evaluation date, or names one to provoke the
// conflict; there the engine is given 23 December 2026, after every date in
// the probes.
func TestProbesAgainstReference(t *testing.T) {
	cli, bridge := readRecords(t, "kcp-cli"), readRecords(t, "kcp-mcp")
	dirs, err := os.ReadDir("../testdata/interop/queries")
	if err != nil {
		t.Fatal(err)
	}
	type tally struct{ cases, sameUnits, sameScores int }
	var withCLI, withBridge tally
	compare := func(tl *tally, mine Response, ref referenceRecord) string {
		tl.cases++
		myIDs := strings.Join(ids(mine), ",")
		if mine.Error != nil {
			myIDs = "error"
		}
		switch {
		case myIDs != ref.ids():
			return "differs"
		case outcome(mine) != ref.outcome() && mine.Error == nil:
			tl.sameUnits++
			return "same units"
		}
		tl.sameUnits++
		tl.sameScores++
		return "same"
	}
	for _, dir := range dirs {
		data, err := os.ReadFile("../testdata/interop/queries/" + dir.Name() + "/requests.json")
		if err != nil {
			t.Fatal(err)
		}
		var file struct {
			Cases []interopCase `json:"cases"`
		}
		if err := json.Unmarshal(data, &file); err != nil {
			t.Fatal(err)
		}
		m := interopManifest(t, dir.Name())
		for _, c := range file.Cases {
			if c.Request.RawCLIArgs != nil {
				continue // a probe of the CLI's argument parsing, not a query
			}
			name := dir.Name() + "/" + c.Name
			in := c.Request
			now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
			if len(in.AsOf) >= 10 && !in.IncludeAllTemporal {
				if now, err = time.Parse(time.RFC3339, in.AsOf[:10]+"T12:00:00Z"); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
			}
			resp := Run(m, Request{
				Terms: SplitQuestion(in.Question), Audience: in.Audience, Scope: in.Scope,
				SensitivityMax: in.SensitivityMax, MaxTokenBudget: in.MaxTokenBudget,
				IncludeSummaries: in.IncludeSummaries, ExcludeDeprecated: in.ExcludeDeprecated,
				ExcludeStale: in.ExcludeStale, HasCapabilities: in.HasCapabilities,
				FederationScope: in.FederationScope, AsOf: in.AsOf,
				IncludeAllTemporal: in.IncludeAllTemporal, Now: now,
			})
			c1, ok1 := cli[name]
			c2, ok2 := bridge[name]
			if !ok1 || !ok2 {
				t.Fatalf("%s: no record", name)
			}
			t.Logf("%s\n      dkcp   %s\n      CLI    %s (%s)\n      bridge %s (%s)", name,
				outcome(resp), c1.outcome(), compare(&withCLI, resp, c1), c2.outcome(), compare(&withBridge, resp, c2))
		}
	}
	t.Logf("CLI: %d cases, the same units in order in %d, with the same scores in %d", withCLI.cases, withCLI.sameUnits, withCLI.sameScores)
	t.Logf("bridge: %d cases, the same units in order in %d, with the same scores in %d", withBridge.cases, withBridge.sameUnits, withBridge.sameScores)
	if want := (tally{57, 27, 19}); withCLI != want {
		t.Errorf("CLI: %+v, want %+v", withCLI, want)
	}
	if want := (tally{57, 34, 23}); withBridge != want {
		t.Errorf("bridge: %+v, want %+v", withBridge, want)
	}
}
