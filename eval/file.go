package eval

import (
	"fmt"
	"strings"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
)

const (
	// DefaultFile is where the file of cases is, relative to the directory of
	// the manifest.
	DefaultFile = ".kcp/eval.yaml"
	// MaxFileBytes is the largest file of cases that is read.
	MaxFileBytes = 4 << 20
	// MaxCases is the most cases of one file. Each case costs one query.
	MaxCases = 10_000

	// ReviewField marks a case that no person has confirmed. It is the field
	// that marks a unit of a manifest (sync.ReviewField).
	ReviewField = "x-dkcp-review"
	// ReviewDraft is the one value of ReviewField in a case: a model wrote it.
	ReviewDraft = "draft"

	// maxDiagnostics is the most diagnostics kept for one file.
	maxDiagnostics = 1000
)

// Suite is a file of cases that was read without an error.
type Suite struct {
	// Cases are the cases, in the order of the file. There is at least one.
	Cases []Case
}

// Case is one question and the units it should and should not lead to.
type Case struct {
	// ID names the case. It is unique in the file.
	ID string
	// Question is asked as it is written.
	Question string
	// Expect are the units that should answer the question. One of them is
	// enough for a hit.
	Expect []UnitRef
	// NotExpect are the units that must not be among the results.
	NotExpect []UnitRef
	// Draft says that a model wrote the case and no person has confirmed it.
	Draft bool
	// Line and Column are the 1-based position of the question in the file.
	Line, Column int
}

// UnitRef is the id of a unit, and where the file names it.
type UnitRef struct {
	ID           string
	Line, Column int
}

// Parse reads a file of cases. The format is in the documentation of the
// package.
//
// It returns a suite or at least one diagnostic, never both. Every diagnostic
// is an error and has a position, where there is one: an unknown field, an id
// that two cases have, a case that names no unit or names one twice, and a
// value that cannot be read are never skipped, because the numbers would then
// be about other cases than the file has. The file is YAML under the limits
// and refusals of package document. Parse does not panic on any input.
func Parse(data []byte) (*Suite, []diag.Diagnostic) {
	doc, ds := document.Parse(data, document.Limits{MaxBytes: MaxFileBytes})
	if doc == nil {
		return nil, ds
	}
	r := reader{out: diag.NewCollector(maxDiagnostics)}
	suite := r.suite(doc.Root())
	if ds := r.out.Diagnostics(); len(ds) > 0 {
		return nil, ds
	}
	return suite, nil
}

// reader collects what is wrong with a file.
type reader struct{ out *diag.Collector }

func (r *reader) refuse(at *document.Node, code diag.Code, path, format string, args ...any) {
	r.out.Add(diag.Diagnostic{Code: code, Severity: diag.SeverityError, Path: path,
		Message: fmt.Sprintf(format, args...), Line: at.Line, Column: at.Column})
}

func (r *reader) suite(root *document.Node) *Suite {
	if root.Kind != document.MappingKind {
		r.refuse(root, diag.RootNotMapping, "", "the top level of a test case file must be a mapping with the field cases")
		return nil
	}
	var list *document.Node
	for _, e := range root.Entries {
		if e.Key.Text == "cases" {
			list = e.Value
			continue
		}
		name := diag.Clip(e.Key.Text, diag.MaxValueLength)
		r.refuse(e.Key, diag.EvalFieldUnknown, name, "unknown field %q; the only field of a test case file is cases", name)
	}
	switch {
	case list == nil:
		r.refuse(root, diag.EvalCasesMissing, "cases", "the field cases is missing")
		return nil
	case list.Kind != document.SequenceKind || len(list.Items) == 0:
		r.refuse(list, diag.EvalCasesMissing, "cases", "cases must be a list with at least one test case")
		return nil
	case len(list.Items) > MaxCases:
		r.refuse(list, diag.EvalTooManyCases, "cases", "the file has %d test cases; the limit is %d", len(list.Items), MaxCases)
		return nil
	}
	s := &Suite{Cases: make([]Case, len(list.Items))}
	lines := make(map[string]int, len(list.Items))
	for i, item := range list.Items {
		path := fmt.Sprintf("cases[%d]", i)
		if item.Kind != document.MappingKind {
			r.refuse(item, diag.EvalCaseInvalid, path, "a test case must be a mapping")
			continue
		}
		id := r.readCase(item, path, &s.Cases[i])
		if id == nil {
			continue
		}
		if first, taken := lines[id.Text]; taken {
			r.refuse(id, diag.EvalCaseDuplicate, path+".id", "the test case in line %d already has the id %q",
				first, diag.Clip(id.Text, diag.MaxValueLength))
			continue
		}
		lines[id.Text] = id.Line
	}
	return s
}

// readCase reads one case into c and returns the node of its id, or nil when
// it has none that can be used.
func (r *reader) readCase(n *document.Node, path string, c *Case) (id *document.Node) {
	var question *document.Node
	// broken is set when a list or a field was refused, so that a misspelled
	// expect is not reported as an absent one as well.
	broken := false
	seen := map[string]bool{}
	for _, e := range n.Entries {
		at := path + "." + diag.Clip(e.Key.Text, diag.MaxValueLength)
		switch e.Key.Text {
		case "id", "question":
			if !isText(e.Value) {
				r.refuse(e.Value, diag.EvalCaseInvalid, at, "%s must be a non-empty string", e.Key.Text)
				continue
			}
			if e.Key.Text == "id" {
				id, c.ID = e.Value, e.Value.Text
			} else {
				question, c.Question = e.Value, e.Value.Text
				c.Line, c.Column = e.Value.Line, e.Value.Column
			}
		case "expect", "not_expect":
			refs, ok := r.units(e.Value, at, seen)
			broken = broken || !ok
			if e.Key.Text == "expect" {
				c.Expect = refs
			} else {
				c.NotExpect = refs
			}
		case ReviewField:
			if e.Value.Kind != document.ScalarKind || e.Value.Text != ReviewDraft {
				r.refuse(e.Value, diag.EvalCaseInvalid, at, "%s must be %s; omit it for a reviewed test case",
					ReviewField, ReviewDraft)
				continue
			}
			c.Draft = true
		default:
			broken = true
			r.refuse(e.Key, diag.EvalFieldUnknown, at, "unknown field; the fields of a test case are id, question, expect, not_expect and %s", ReviewField)
		}
	}
	if id == nil && n.Get("id") == nil {
		r.refuse(n, diag.EvalCaseInvalid, path, "the test case has no id")
	}
	if question == nil && n.Get("question") == nil {
		r.refuse(n, diag.EvalCaseInvalid, path, "the test case has no question")
	}
	if len(seen) == 0 && !broken {
		r.refuse(n, diag.EvalCaseInvalid, path, "the test case has no unit in expect or not_expect")
	}
	return id
}

// units reads a list of unit ids. seen holds the ids the case has named so far,
// in either list.
func (r *reader) units(n *document.Node, path string, seen map[string]bool) (refs []UnitRef, ok bool) {
	if n.Kind != document.SequenceKind {
		r.refuse(n, diag.EvalCaseInvalid, path, "the value must be a list of unit ids")
		return nil, false
	}
	ok = true
	for i, item := range n.Items {
		at := fmt.Sprintf("%s[%d]", path, i)
		switch {
		case !isText(item):
			r.refuse(item, diag.EvalCaseInvalid, at, "an entry must be a unit id")
			ok = false
		case seen[item.Text]:
			r.refuse(item, diag.EvalCaseInvalid, at, "the test case contains the unit %q twice", diag.Clip(item.Text, diag.MaxValueLength))
			ok = false
		default:
			seen[item.Text] = true
			refs = append(refs, UnitRef{ID: item.Text, Line: item.Line, Column: item.Column})
		}
	}
	return refs, ok
}

// isText reports whether the node is a scalar with something in it. A number is
// text here, as an id in a manifest is.
func isText(n *document.Node) bool {
	return n.Kind == document.ScalarKind && !n.IsNull() && strings.TrimSpace(n.Text) != ""
}
