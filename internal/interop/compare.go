package interop

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// A Difference is one field of one input on which two subjects disagree, or an input only one of them has a
// record for.
type Difference struct {
	// Operation, Input and Case name the input.
	Operation Operation
	Input     string
	Case      string
	// Field names what differs: "verdict", "unit_count", "results", ... or "record" when one side has none.
	Field string
	// A and B are the two values, as text.
	A, B string
}

// Compare pairs the records of two subjects by operation, input and case, and returns every difference, in the
// canonical order of the records and a fixed order of fields. Records of an operation that one of the two
// subjects has no records for at all are left out: a subject without a query is not different on each query.
//
// For a validation the compared fields are the verdict, whether the parse failed, the error and warning counts
// and, where both tools print them, the unit and relationship counts. Message texts are not compared; each
// implementation words its own. For a query they are the error, whether a message was printed in place of
// results, and the ordered results: id, score, reasons and caution of each rank.
func Compare(a, b []Record) []Difference {
	index := func(recs []Record) (map[string]Record, map[Operation]bool) {
		byKey, ops := map[string]Record{}, map[Operation]bool{}
		for _, r := range recs {
			byKey[r.key()] = r
			ops[r.Operation] = true
		}
		return byKey, ops
	}
	aByKey, aOps := index(a)
	bByKey, bOps := index(b)

	all := slices.Concat(a, b)
	SortRecords(all)
	var diffs []Difference
	seen := map[string]bool{}
	for _, r := range all {
		if seen[r.key()] || !aOps[r.Operation] || !bOps[r.Operation] {
			continue
		}
		seen[r.key()] = true
		ra, inA := aByKey[r.key()]
		rb, inB := bByKey[r.key()]
		add := func(field, va, vb string) {
			if va != vb {
				diffs = append(diffs, Difference{Operation: r.Operation, Input: r.Input, Case: r.Case, Field: field, A: va, B: vb})
			}
		}
		switch {
		case !inA:
			add("record", "(none)", "present")
		case !inB:
			add("record", "present", "(none)")
		case r.Operation == OpValidate && ra.Validation != nil && rb.Validation != nil:
			va, vb := ra.Validation, rb.Validation
			add("input_sha256", ra.InputSHA256, rb.InputSHA256)
			add("verdict", va.Verdict, vb.Verdict)
			add("parse_error", strconv.FormatBool(va.ParseError), strconv.FormatBool(vb.ParseError))
			add("error_count", strconv.Itoa(va.ErrorCount), strconv.Itoa(vb.ErrorCount))
			add("warning_count", strconv.Itoa(va.WarningCount), strconv.Itoa(vb.WarningCount))
			if va.UnitCount != nil && vb.UnitCount != nil {
				add("unit_count", strconv.Itoa(*va.UnitCount), strconv.Itoa(*vb.UnitCount))
			}
			if va.RelationshipCount != nil && vb.RelationshipCount != nil {
				add("relationship_count", strconv.Itoa(*va.RelationshipCount), strconv.Itoa(*vb.RelationshipCount))
			}
		case r.Operation == OpQuery && ra.Query != nil && rb.Query != nil:
			qa, qb := ra.Query, rb.Query
			add("input_sha256", ra.InputSHA256, rb.InputSHA256)
			add("request_fields_not_accepted", strings.Join(qa.NotAccepted, ","), strings.Join(qb.NotAccepted, ","))
			add("error", qa.Error, qb.Error)
			add("message_in_place_of_results", strconv.FormatBool(qa.Message != "" && len(qa.Results) == 0),
				strconv.FormatBool(qb.Message != "" && len(qb.Results) == 0))
			add("results", formatResults(qa.Results), formatResults(qb.Results))
		}
	}
	return diffs
}

// formatResults writes ordered results on one line: "id=score[reason,reason]" for each rank, with "!caution"
// after a result that carries one.
func formatResults(results []Result) string {
	if len(results) == 0 {
		return "(none)"
	}
	parts := make([]string, len(results))
	for i, r := range results {
		parts[i] = fmt.Sprintf("%s=%d[%s]", r.ID, r.Score, strings.Join(r.MatchReason, ","))
		if r.Caution != "" {
			parts[i] += "!" + strconv.Quote(r.Caution)
		}
	}
	return strings.Join(parts, " ")
}

// WriteDifferences prints differences in a stable text form: a header naming the two subjects, then one block
// per input with one line per subject and field, and a count at the end.
func WriteDifferences(w io.Writer, nameA, nameB string, diffs []Difference) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s against %s\n", nameA, nameB)
	width := max(len(nameA), len(nameB))
	last := ""
	inputs := 0
	for _, d := range diffs {
		label := Record{Operation: d.Operation, Input: d.Input, Case: d.Case}.label()
		if label != last {
			fmt.Fprintf(&b, "\n%s\n", label)
			last = label
			inputs++
		}
		fmt.Fprintf(&b, "  %s\n", d.Field)
		fmt.Fprintf(&b, "    %-*s  %s\n", width, nameA, d.A)
		fmt.Fprintf(&b, "    %-*s  %s\n", width, nameB, d.B)
	}
	fmt.Fprintf(&b, "\n%d differences in %d inputs\n", len(diffs), inputs)
	_, err := io.WriteString(w, b.String())
	return err
}
