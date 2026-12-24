package interop

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/descoped/dkcp/diag"
)

// The comparison of dkcp with the reference tools.
//
// Compare, which the files under diffs/ come from, sets two subjects side by side and counts messages. This
// comparison is for a report: it knows which conditions a message states, it splits a query result into the
// parts that have different causes, and it leaves out what a tool was not asked or cannot answer, with the
// reason. Every difference that is left must be in the classification file with its finding.

// A Class says what is known about a difference.
type Class string

// The classes of a difference. A difference is in exactly one.
const (
	// ClassExpected: the difference is explained by a finding of docs/spec-findings.md.
	ClassExpected Class = "expected"
	// ClassNotComparable: the two answers are not answers to the same question; the reason is given.
	ClassNotComparable Class = "not comparable"
	// ClassUnclassified: nobody has looked at the difference yet. It makes `just interop` and the tests fail.
	ClassUnclassified Class = "unclassified"
)

// A Classified is one difference with its class.
type Classified struct {
	Difference
	// Tool is the reference subject; A is dkcp's answer and B is the tool's.
	Tool  string
	Class Class
	// Finding is the id in docs/spec-findings.md, for ClassExpected.
	Finding string
	// Why is one sentence: the cause of an expected difference, or the reason two answers do not compare.
	Why string
}

// name is how the classification file and the report name the input: the case, or the manifest.
func (d Difference) name() string {
	if d.Case != "" {
		return d.Case
	}
	return d.Input
}

// A Rule explains one group of differences that have one cause. The inputs are written out, so that a new
// difference is never taken for a known one, and a difference that is gone leaves a name that matches nothing.
type Rule struct {
	Operation Operation `json:"operation"`
	Field     string    `json:"field"`
	Class     Class     `json:"class"`
	Finding   string    `json:"finding,omitempty"`
	Why       string    `json:"why"`
	// Where lists the inputs by reference subject.
	Where map[string][]string `json:"where"`
}

// Classification is testdata/interop/classification.json.
type Classification struct {
	Description string `json:"description"`
	Rules       []Rule `json:"rules"`
}

const (
	classificationFile = "classification.json"
	findingsFile       = "docs/spec-findings.md"
)

// ReadClassification reads the committed classification.
func ReadClassification(root string) (Classification, error) {
	var c Classification
	err := readJSON(filepath.Join(root, filepath.FromSlash(DataDir), classificationFile), &c)
	return c, err
}

// A Comparison is dkcp against one reference tool in one operation.
type Comparison struct {
	Operation Operation
	Tool      string
	// Inputs is the number of inputs both sides have a record for, and Same the number of them on which nothing
	// that was compared differs.
	Inputs, Same int
	// NotCompared lists the inputs whose answers do not compare at all, each with the reason, in the form of a
	// difference without values.
	NotCompared []Classified
	Differences []Classified
}

type classKey struct {
	op                Operation
	tool, field, name string
}

// Classify compares dkcp's records with those of every reference tool and gives each difference its class.
//
// The second result lists what is wrong with the classification itself: a rule that names a difference that
// does not occur, two rules for one difference, a rule without a finding or a reason. Both an unclassified
// difference and a stale rule are failures; see Problems.
func Classify(bySubject map[string][]Record, c Classification) ([]Comparison, []string, error) {
	var stale []string
	rules, used := map[classKey]Rule{}, map[classKey]bool{}
	for i, r := range c.Rules {
		at := fmt.Sprintf("rule %d (%s %s %s)", i+1, r.Operation, r.Field, r.Finding)
		switch {
		case r.Class != ClassExpected && r.Class != ClassNotComparable:
			stale = append(stale, fmt.Sprintf("%s: class %q is not one a rule can give", at, r.Class))
		case r.Class == ClassExpected && r.Finding == "":
			stale = append(stale, at+": an expected difference names no finding")
		case r.Class == ClassNotComparable && r.Finding != "":
			stale = append(stale, at+": a difference that does not compare names a finding")
		case r.Why == "":
			stale = append(stale, at+": no sentence that says why")
		case len(r.Where) == 0:
			stale = append(stale, at+": no input")
		}
		for _, tool := range slices.Sorted(maps.Keys(r.Where)) {
			for _, name := range r.Where[tool] {
				k := classKey{r.Operation, tool, r.Field, name}
				if _, twice := rules[k]; twice {
					stale = append(stale, fmt.Sprintf("%s: %s: %s is named by another rule too", at, tool, name))
				}
				rules[k] = r
			}
		}
	}

	mine := bySubject[DkcpName]
	if len(mine) == 0 {
		return nil, nil, fmt.Errorf("no records of %s", DkcpName)
	}
	var out []Comparison
	for _, op := range Operations {
		for _, tool := range slices.Sorted(maps.Keys(bySubject)) {
			if tool == DkcpName {
				continue
			}
			cmp, err := compareWith(mine, bySubject[tool], op, tool)
			if err != nil {
				return nil, nil, err
			}
			if cmp.Inputs == 0 {
				continue
			}
			for i := range cmp.Differences {
				d := &cmp.Differences[i]
				k := classKey{op, tool, d.Field, d.name()}
				r, ok := rules[k]
				if !ok {
					d.Class = ClassUnclassified
					continue
				}
				used[k] = true
				d.Class, d.Finding, d.Why = r.Class, r.Finding, r.Why
			}
			out = append(out, cmp)
		}
	}
	for k := range rules {
		if !used[k] {
			stale = append(stale, fmt.Sprintf("%s %s: %s: %s is classified and does not differ", k.op, k.field, k.tool, k.name))
		}
	}
	slices.Sort(stale)
	return out, stale, nil
}

// findingID matches the id of a finding where docs/spec-findings.md defines it: in a heading, or in the first
// column of a table.
var findingID = regexp.MustCompile(`(?m)^(?:### ([A-Z]+-?[0-9]+)\. |\| ([A-Z]+-?[0-9]+) \|)`)

// UnknownFindings lists the findings the classification names that the register does not have.
func UnknownFindings(c Classification, register []byte) []string {
	known := map[string]bool{}
	for _, m := range findingID.FindAllSubmatch(register, -1) {
		known[string(m[1])+string(m[2])] = true
	}
	var out []string
	for _, r := range c.Rules {
		if r.Finding != "" && !known[r.Finding] {
			out = append(out, fmt.Sprintf("%s %s names the finding %s, which %s does not have",
				r.Operation, r.Field, r.Finding, findingsFile))
			known[r.Finding] = true
		}
	}
	return out
}

// Problems lists what makes a run fail: every unclassified difference, and everything Classify found wrong with
// the classification.
func Problems(comparisons []Comparison, stale []string) []string {
	var out []string
	for _, c := range comparisons {
		for _, d := range c.Differences {
			if d.Class == ClassUnclassified {
				out = append(out, fmt.Sprintf("unclassified: %s %s: %s: %s\n    dkcp: %s\n    %s: %s",
					d.Operation, d.Field, d.Tool, d.name(), d.A, d.Tool, d.B))
			}
		}
	}
	for _, s := range stale {
		out = append(out, "stale: "+s)
	}
	return out
}

// compareWith compares the records of one operation.
func compareWith(mine, theirs []Record, op Operation, tool string) (Comparison, error) {
	out := Comparison{Operation: op, Tool: tool}
	byKey := map[string]Record{}
	for _, r := range theirs {
		if r.Operation == op {
			byKey[r.key()] = r
		}
	}
	if len(byKey) == 0 {
		return out, nil
	}
	sorted := slices.Clone(mine)
	SortRecords(sorted)
	matched := 0
	for _, a := range sorted {
		if a.Operation != op {
			continue
		}
		b, ok := byKey[a.key()]
		if !ok {
			return out, fmt.Errorf("%s has no record for %s", tool, a.label())
		}
		matched++
		if a.InputSHA256 != b.InputSHA256 {
			return out, fmt.Errorf("%s: the records of dkcp and %s are of different bytes", a.label(), tool)
		}
		out.Inputs++
		fields, reason, err := compareAnswers(a, b)
		if err != nil {
			return out, fmt.Errorf("%s: %w", a.label(), err)
		}
		base := Difference{Operation: op, Input: a.Input, Case: a.Case}
		if reason != "" {
			out.NotCompared = append(out.NotCompared,
				Classified{Difference: base, Tool: tool, Class: ClassNotComparable, Why: reason})
			continue
		}
		if len(fields) == 0 {
			out.Same++
		}
		for _, f := range fields {
			d := base
			d.Field, d.A, d.B = f.name, f.a, f.b
			out.Differences = append(out.Differences, Classified{Difference: d, Tool: tool})
		}
	}
	if matched != len(byKey) {
		return out, fmt.Errorf("%s has %d %s records, dkcp has %d", tool, len(byKey), op, matched)
	}
	return out, nil
}

// fieldDiff is one part of an answer that differs.
type fieldDiff struct{ name, a, b string }

// The reasons for which two answers are not compared at all.
const (
	reasonRefusedValues = "dkcp, the tool or both refuse the manifest while reading it, so there are no values to compare; the verdicts are compared under validation"
	reasonRequestFields = "the tool has no way to receive a field of the request"
	reasonCommandLine   = "the case is about the arguments of one command-line tool, not about a query"
)

// compareAnswers compares one answer with another. It returns the parts that differ, or the reason the two do
// not compare.
func compareAnswers(a, b Record) (diffs []fieldDiff, notComparable string, err error) {
	add := func(name, va, vb string) {
		if va != vb {
			diffs = append(diffs, fieldDiff{name, va, vb})
		}
	}
	switch a.Operation {
	case OpValidate:
		diffs, err = compareValidations(a, b)
	case OpValues:
		if a.Values.ParseError || b.Values.ParseError {
			return nil, reasonRefusedValues, nil
		}
		diffs = compareValues(a.Values.Values, b.Values.Values)
	case OpQuery:
		if slices.Contains(a.Query.NotAccepted, "raw_cli_args") {
			return nil, reasonCommandLine, nil
		}
		if len(b.Query.NotAccepted) > 0 {
			return nil, reasonRequestFields + ": " + strings.Join(b.Query.NotAccepted, ", "), nil
		}
		diffs = compareQueries(a.Query, b.Query)
	case OpSignature:
		add("result", a.Signature.Result, b.Signature.Result)
		add("candidates", orNone(a.Signature.Candidates), orNone(b.Signature.Candidates))
	case OpDigest:
		text := func(d *DigestOutcome) string {
			if d.Error != "" {
				return "no digest"
			}
			return d.Digest
		}
		add("digest", text(a.Digest), text(b.Digest))
	case OpComposition:
		ca, cb := a.Composition, b.Composition
		refusal := func(c *CompositionOutcome) string {
			if c.Error != "" {
				return "refused: " + c.Error
			}
			return orNone(c.Units)
		}
		if ca.Error == "" || cb.Error == "" {
			add("units", refusal(ca), refusal(cb))
		}
		add("includes", orNone(ca.Includes), orNone(cb.Includes))
	default:
		err = fmt.Errorf("no comparison for the operation %s", a.Operation)
	}
	return diffs, "", err
}

func orNone(list []string) string {
	if len(list) == 0 {
		return "(none)"
	}
	return strings.Join(list, ", ")
}

// compareValidations compares the verdict, the counts and the conditions that were reported.
//
// At which stage a manifest is refused is not compared: the suite allows both (parse_error_also_acceptable).
// A tool that refuses while reading stops at the first error, so the conditions compare only when neither side
// did; when both refuse and one did so while reading, its error must be among the conditions of the other.
func compareValidations(a, b Record) ([]fieldDiff, error) {
	var diffs []fieldDiff
	add := func(name, va, vb string) {
		if va != vb {
			diffs = append(diffs, fieldDiff{name, va, vb})
		}
	}
	va, vb := a.Validation, b.Validation
	add("verdict", va.Verdict, vb.Verdict)
	if va.Verdict == VerdictError || vb.Verdict == VerdictError {
		return diffs, nil
	}
	ca, err := conditions(a)
	if err != nil {
		return nil, err
	}
	cb, err := conditions(b)
	if err != nil {
		return nil, err
	}
	if va.ParseError || vb.ParseError {
		if va.Verdict != vb.Verdict {
			return diffs, nil
		}
		refusal, other := ca, cb
		if !va.ParseError {
			refusal, other = cb, ca
		}
		for code := range refusal {
			if _, ok := other[code]; ok {
				return diffs, nil
			}
		}
		list := func(m map[diag.Code]string) string {
			var out []string
			for _, code := range slices.Sorted(maps.Keys(m)) {
				out = append(out, string(code))
			}
			return orNone(out)
		}
		add("reason", list(ca), list(cb))
		return diffs, nil
	}
	if va.UnitCount != nil && vb.UnitCount != nil {
		add("unit_count", strconv.Itoa(*va.UnitCount), strconv.Itoa(*vb.UnitCount))
	}
	if va.RelationshipCount != nil && vb.RelationshipCount != nil {
		add("relationship_count", strconv.Itoa(*va.RelationshipCount), strconv.Itoa(*vb.RelationshipCount))
	}
	all := maps.Clone(ca)
	maps.Copy(all, cb)
	for _, code := range slices.Sorted(maps.Keys(all)) {
		text := func(m map[diag.Code]string) string {
			if s := m[code]; s != "" {
				return s
			}
			return "not reported"
		}
		add(string(code), text(ca), text(cb))
	}
	return diffs, nil
}

// maxListed bounds how many differing values of one field are written out.
const maxListed = 3

// compareValues compares what the fields parsed to, one difference per field of the specification.
func compareValues(a, b map[string]any) []fieldDiff {
	ids := func(m map[string]any) string {
		var out []string
		for i := 0; ; i++ {
			prefix := "units." + strconv.Itoa(i) + "."
			if _, ok := m[prefix+"path"]; !ok {
				if _, ok := m[prefix+"id"]; !ok {
					return orNone(out)
				}
			}
			out = append(out, valueText(m[prefix+"id"]))
		}
	}
	// With another list of units the paths below name other units, so nothing below them compares.
	unitsDiffer := ids(a) != ids(b)
	type pair struct{ where, a, b string }
	byField := map[string][]pair{}
	all := maps.Clone(a)
	if all == nil {
		all = map[string]any{}
	}
	maps.Copy(all, b)
	for _, path := range slices.SortedFunc(maps.Keys(all), comparePaths) {
		if unitsDiffer && strings.HasPrefix(path, "units.") {
			continue
		}
		ta, tb := valueText(a[path]), valueText(b[path])
		if ta == tb {
			continue
		}
		if la, lb, ok := withoutCommonStart(a[path], b[path]); ok {
			ta, tb = la, lb
		}
		field, where := path, ""
		if parts := strings.SplitN(path, ".", 3); len(parts) == 3 {
			field, where = parts[0]+"[]."+parts[2], parts[0]+"["+parts[1]+"] "
		}
		byField[field] = append(byField[field], pair{where, ta, tb})
	}
	var diffs []fieldDiff
	if unitsDiffer {
		diffs = append(diffs, fieldDiff{"units", ids(a), ids(b)})
	}
	for _, field := range slices.Sorted(maps.Keys(byField)) {
		pairs := byField[field]
		var la, lb []string
		for i, p := range pairs {
			if i == maxListed {
				more := fmt.Sprintf("and %d more", len(pairs)-maxListed)
				la, lb = append(la, more), append(lb, more)
				break
			}
			la, lb = append(la, p.where+p.a), append(lb, p.where+p.b)
		}
		diffs = append(diffs, fieldDiff{field, strings.Join(la, "; "), strings.Join(lb, "; ")})
	}
	return diffs
}

// withoutCommonStart writes two lists without the entries they share at the start, and says how many those are.
func withoutCommonStart(a, b any) (string, string, bool) {
	la, okA := a.([]any)
	lb, okB := b.([]any)
	if !okA || !okB {
		return "", "", false
	}
	same := 0
	for same < min(len(la), len(lb)) && valueText(la[same]) == valueText(lb[same]) {
		same++
	}
	if same == 0 {
		return "", "", false
	}
	text := func(list []any) string {
		parts := []string{fmt.Sprintf("%d that are the same", same)}
		for _, v := range list[same:] {
			parts = append(parts, valueText(v))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return text(la), text(lb), true
}

// comparePaths orders dotted paths with their numbers as numbers.
func comparePaths(x, y string) int {
	px, py := strings.Split(x, "."), strings.Split(y, ".")
	return slices.CompareFunc(px, py, func(a, b string) int {
		na, errA := strconv.Atoi(a)
		nb, errB := strconv.Atoi(b)
		if errA == nil && errB == nil {
			return na - nb
		}
		return strings.Compare(a, b)
	})
}

// valueText is a value as JSON text, so that the text "1.0" and the number 1 are told apart and the numbers 1
// and 1.0 are not: a number type is a matter of the language a parser is written in.
func valueText(v any) string {
	switch n := v.(type) {
	case nil:
		return "undeclared"
	case float64:
		if n == math.Trunc(n) && math.Abs(n) < 1<<53 {
			return strconv.FormatInt(int64(n), 10)
		}
		return strconv.FormatFloat(n, 'g', -1, 64)
	case []any:
		parts := make([]string, len(n))
		for i, e := range n {
			parts[i] = valueText(e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	out, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	var plain string
	if json.Unmarshal(out, &plain) == nil {
		return strconv.Quote(plain)
	}
	return string(out)
}

// compareQueries compares two answers to one query. The units and their order are one part; for the units both
// return, the score, the places a term was found and the caution are three more. The parts have different causes.
func compareQueries(a, b *QueryOutcome) []fieldDiff {
	var diffs []fieldDiff
	add := func(name, va, vb string) {
		if va != vb {
			diffs = append(diffs, fieldDiff{name, va, vb})
		}
	}
	if a.Error != "" || b.Error != "" {
		answer := func(q *QueryOutcome) string {
			if q.Error == "" {
				return "answers"
			}
			return "refuses: " + lastLine(q.Error)
		}
		if a.Error == "" || b.Error == "" {
			add("refusal", answer(a), answer(b))
		}
		return diffs
	}
	ids := func(q *QueryOutcome) string {
		var out []string
		for _, r := range q.Results {
			out = append(out, r.ID)
		}
		return orNone(out)
	}
	add("units", ids(a), ids(b))

	first := func(q *QueryOutcome) map[string]Result {
		out := map[string]Result{}
		for _, r := range q.Results {
			if _, seen := out[r.ID]; !seen {
				out[r.ID] = r
			}
		}
		return out
	}
	inA, inB := first(a), first(b)
	for _, part := range []struct {
		name string
		text func(Result) string
	}{
		{"scores", func(r Result) string { return strconv.Itoa(r.Score) }},
		{"match_reason", func(r Result) string {
			return "[" + strings.Join(slices.Sorted(slices.Values(r.MatchReason)), ", ") + "]"
		}},
		{"caution", func(r Result) string {
			if r.Caution == "" {
				return "no caution"
			}
			return strconv.Quote(r.Caution)
		}},
	} {
		var la, lb []string
		for _, r := range a.Results {
			other, both := inB[r.ID]
			if ta, tb := part.text(inA[r.ID]), part.text(other); both && ta != tb {
				la, lb = append(la, r.ID+" "+ta), append(lb, r.ID+" "+tb)
			}
		}
		add(part.name, strings.Join(la, ", "), strings.Join(lb, ", "))
	}
	return diffs
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	return s[strings.LastIndexByte(s, '\n')+1:]
}
