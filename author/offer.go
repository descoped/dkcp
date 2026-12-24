package author

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/sync"
	"github.com/descoped/dkcp/validate"
)

// A draft is checked by the code that checks a manifest file. The drafted
// unit is written as YAML into a manifest with the other units, the bytes
// are read by the document and manifest packages under their normal limits,
// and the validator judges the result. This package has no reading of a
// manifest of its own: what it adds are the rules the validator does not
// have (the characters of a text, the imperative lint, the limits the
// specification does not give, and that a model never grants).

// The review marker (design: "The review marker"). A unit that carries it
// has fields a person has not confirmed. Every drafted unit carries it, and
// a command that signs a manifest refuses one that does.
const (
	// ReviewMarker is the extension field that marks a unit.
	ReviewMarker = sync.ReviewField
	// ReviewDraft is its value for a unit whose fields a model wrote.
	ReviewDraft = sync.ReviewDraft
)

// unitsIndent is the indent of the entries of the units list, as the writer
// places a list under its key.
const unitsIndent = 2

// maxDiagnosticViolations is how many diagnostics of the validator one
// refusal lists. A hostile answer can earn one per entry of a long list.
const maxDiagnosticViolations = 50

// Limits on the manifest around a unit. They are checked before anything of
// it is written, because the size limit of the document package is applied
// only to a text that exists, and the text is written twice for a draft.
// They are set close to what that size limit (1 MiB) lets through, so that
// they refuse almost nothing that could have been read.
const (
	// maxSurroundOthers bounds the other units. The smallest stub is 92
	// bytes, so a text within the size limit holds at most 11,397.
	maxSurroundOthers = 10_000
	// maxSurroundDependsOn bounds the depends_on entries of all the other
	// units together. An entry is 11 bytes and its id: 50,000 entries with
	// ids of ten characters fill the size limit alone.
	maxSurroundDependsOn = 50_000
)

// placeholder is the text of a required field that a stub does not know.
const placeholder = "-"

// surround is the manifest a draft is checked in: the project, the other
// units as stubs and the unit itself, last. A stub has the id and the
// dependencies of its unit, which is all that a rule about the drafted unit
// reads from another unit, and a fixed text in the other required fields.
type surround struct {
	project string
	unit    Unit
	others  []Other
	// before counts the diagnostics of the manifest with the unit as a stub.
	// A draft answers only for what it adds to them, and for every cycle
	// that runs through the unit.
	before map[finding]int
}

// finding is a diagnostic without its position and its words.
type finding struct {
	code     diag.Code
	severity diag.Severity
	path     string
}

// reading is what the read path made of one manifest text.
type reading struct {
	text  []byte
	doc   *document.Document
	model *manifest.Manifest
	diags []diag.Diagnostic
}

// read is the read path of a manifest file: document.Parse and
// manifest.FromDocument, which together are manifest.Parse, and then
// validate.Validate. The limits are the defaults of the document package.
//
// Strict is set: a tool that writes a manifest holds every MUST. No time is
// given, because the one rule that needs it judges a validity window and
// nothing written here has one.
func read(text []byte) reading {
	r := reading{text: text}
	doc, diags := document.Parse(text, document.DefaultLimits())
	r.diags = diags
	if doc == nil {
		return r
	}
	r.doc = doc
	model, diags := manifest.FromDocument(doc)
	r.diags = append(r.diags, diags...)
	if model == nil {
		return r
	}
	r.model = model
	r.diags = append(r.diags, validate.Validate(model, validate.Options{Strict: true})...)
	return r
}

// newSurround reads the manifest around a unit, before anything is sent. It
// fails when that manifest is over a limit or cannot be read, or the unit is
// not one a draft can be written for: the check of the answer would have
// nothing to stand on.
func newSurround(project string, unit Unit, others []Other) (*surround, error) {
	if err := checkSurroundSize(others); err != nil {
		return nil, err
	}
	s := &surround{project: project, unit: unit, others: others, before: map[finding]int{}}
	tree := s.tree(s.stub(unit.ID, unit.Path, nil))
	r := read(writeYAML(tree))
	own := s.unitPath()
	var reasons []Code
	for _, d := range r.diags {
		s.before[findingOf(d)]++
		broken := d.Severity == diag.SeverityError && (r.model == nil || d.Path == own || strings.HasPrefix(d.Path, own+"."))
		if broken || d.Code == diag.DiagnosticsTruncated {
			reasons = append(reasons, Code(d.Code))
		}
	}
	// No model and no reason for it, or a manifest that was not read back
	// as written: both mean that this package cannot say what it checked.
	unexplained := r.model == nil && len(reasons) == 0
	altered := r.doc != nil && !sameTree(r.doc.Root(), tree)
	if unexplained || altered {
		reasons = append(reasons, CodeRoundTrip)
	}
	if len(reasons) > 0 {
		return nil, &NotSentError{Code: CodeManifestUnreadable, Reasons: reasons,
			Message: "the manifest around the unit cannot be read, so a draft could not be checked"}
	}
	return s, nil
}

// checkSurroundSize applies the two limits on the manifest around a unit. It
// counts and writes nothing.
func checkSurroundSize(others []Other) error {
	refuse := func(what string, limit int) error {
		return &NotSentError{Code: CodeManifestUnreadable, Reasons: []Code{CodeSurroundTooLarge},
			Message: fmt.Sprintf("the manifest around the unit has more than %d %s, so a draft could not be checked", limit, what)}
	}
	if len(others) > maxSurroundOthers {
		return refuse("other units", maxSurroundOthers)
	}
	dependencies := 0
	for _, other := range others {
		dependencies += len(other.DependsOn)
	}
	if dependencies > maxSurroundDependsOn {
		return refuse("depends_on entries", maxSurroundDependsOn)
	}
	return nil
}

func findingOf(d diag.Diagnostic) finding {
	return finding{code: d.Code, severity: d.Severity, path: d.Path}
}

// unitPath is the diagnostic path of the unit: it is the last of the units.
func (s *surround) unitPath() string { return "units[" + strconv.Itoa(len(s.others)) + "]" }

// tree is the manifest with the given mapping as the unit.
func (s *surround) tree(unit yamlMap) yamlMap {
	units := make(yamlList, 0, len(s.others)+1)
	for _, other := range s.others {
		units = append(units, s.stub(other.ID, placeholder, other.DependsOn))
	}
	units = append(units, unit)
	return yamlMap{
		{"kcp_version", yamlText(validate.SpecVersion)},
		{"project", textOf(s.project)},
		{"units", units},
	}
}

// stub is a unit with its id, its dependencies and nothing a rule could
// object to in the other required fields.
func (s *surround) stub(id, path string, dependsOn []string) yamlMap {
	m := yamlMap{
		{"id", textOf(id)},
		{"path", textOf(path)},
		{"intent", yamlText(placeholder)},
		{"scope", yamlText(manifest.ScopeGlobal)},
		{"audience", yamlList{yamlText("agent")}},
	}
	if len(dependsOn) > 0 {
		m = append(m, yamlEntry{"depends_on", textsOf(dependsOn)})
	}
	return m
}

// drafted is the unit as it is offered: its id and path, the fields the
// model drafted, the discovery block that says a model wrote them and the
// review marker. Nothing else is ever written, so a drafted unit has no
// field that grants: no access, sensitivity, indexing, authority,
// load_eligible, action_scope, trust or signature. A list that is empty is
// left out, but for audience, which a unit must have.
func (s *surround) drafted(f Fields) yamlMap {
	m := yamlMap{
		{"id", textOf(s.unit.ID)},
		{"path", textOf(s.unit.Path)},
		{"kind", textOf(f.Kind)},
		{"intent", textOf(f.Intent)},
		{"scope", textOf(f.Scope)},
		{"audience", textsOf(f.Audience)},
	}
	for _, list := range []struct {
		key   string
		items []string
	}{{"depends_on", f.DependsOn}, {"triggers", f.Triggers}, {"not_for", f.NotFor}} {
		if len(list.items) > 0 {
			m = append(m, yamlEntry{list.key, textsOf(list.items)})
		}
	}
	return append(m,
		yamlEntry{"discovery", yamlMap{
			{"verification_status", yamlText(DiscoveryStatus)},
			{"source", yamlText(DiscoverySource)},
			{"confidence", yamlNumber(strconv.FormatFloat(DiscoveryConfidence, 'f', -1, 64))},
		}},
		yamlEntry{ReviewMarker, yamlText(ReviewDraft)},
	)
}

// offer is a drafted unit that passed the read path.
type offer struct {
	// yaml is the unit as it stood in the manifest text that was read.
	yaml string
	// unit is the model of that text.
	unit manifest.Unit
}

// check puts the drafted fields through the read path. It returns the unit
// as it is offered, or the violations: one for every diagnostic that the
// manifest with the draft has and the manifest without it has not, with the
// validator's code. Errors, warnings and notices refuse alike. A reader
// recovers from a warning; a tool that writes does not write what a reader
// has to recover from.
//
// The comparison is by code, severity and path. It is exact for every rule
// whose finding stands at the field that caused it: the manifest without
// the draft has no finding under the unit (newSurround refuses the errors,
// and a stub earns nothing less), so none can hide one of the draft's. A
// dependency cycle is the one finding that a draft can cause at another
// unit, so it is judged by closingEntries and not by the comparison.
//
// prefix is "" for a draft and "draft." for the draft inside a review.
func (s *surround) check(prefix string, f Fields) (*offer, []Violation) {
	unit := s.drafted(f)
	tree := s.tree(unit)
	r := read(writeYAML(tree))

	var violations []Violation
	more := 0
	left := make(map[finding]int, len(s.before))
	for key, n := range s.before {
		left[key] = n
	}
	add := func(v Violation) {
		if len(violations) == maxDiagnosticViolations {
			more++
			return
		}
		violations = append(violations, v)
	}
	for _, d := range r.diags {
		if d.Code == diag.DependsOnCycle {
			continue
		}
		key := findingOf(d)
		// A cut list of diagnostics may hide what the draft added, so the
		// notice of the cut always counts as the draft's.
		if left[key] > 0 && d.Code != diag.DiagnosticsTruncated {
			left[key]--
			continue
		}
		add(Violation{
			Code:      Code(d.Code),
			Field:     s.field(prefix, d.Path),
			Validator: true,
			Message:   "the manifest validator reports this as " + severityWords[d.Severity],
		})
	}
	for _, i := range s.closingEntries(r.model) {
		add(Violation{
			Code:      Code(diag.DependsOnCycle),
			Field:     fmt.Sprintf("%sdepends_on[%d]", prefix, i),
			Validator: true,
			Message:   "the dependency leads back to the unit; the manifest validator reports a cycle as " + severityWords[diag.SeverityInfo],
		})
	}
	if more > 0 {
		violations = append(violations, Violation{
			Code:      Code(diag.DiagnosticsTruncated),
			Field:     strings.TrimSuffix(prefix, "."),
			Validator: true,
			Message:   fmt.Sprintf("%d more findings of the manifest validator are not listed", more),
		})
	}
	if len(violations) > 0 {
		return nil, violations
	}
	// What was read must be what was written, key for key. This is also
	// the last guard of "a model never grants": a text that got out of its
	// quotes and became a field is a difference here.
	if r.doc == nil || r.model == nil || !sameTree(r.doc.Root(), tree) {
		return nil, []Violation{{Code: CodeRoundTrip, Field: strings.TrimSuffix(prefix, "."),
			Message: "the draft, written as YAML and read back, is not the draft"}}
	}
	units := r.model.Units.Value()
	if len(units) != len(s.others)+1 {
		return nil, []Violation{{Code: CodeRoundTrip, Field: strings.TrimSuffix(prefix, "."),
			Message: "the manifest that was read does not have the units that were written"}}
	}
	// The unit is the last entry of the units list, so its text is the end
	// of the manifest text: the bytes offered are bytes that were read.
	var entry strings.Builder
	yamlList{unit}.block(&entry, unitsIndent)
	if !strings.HasSuffix(string(r.text), entry.String()) {
		return nil, []Violation{{Code: CodeRoundTrip, Field: strings.TrimSuffix(prefix, "."),
			Message: "the text of the drafted unit is not the end of the manifest text"}}
	}
	return &offer{yaml: entry.String(), unit: units[len(units)-1]}, nil
}

// closingEntries returns the indexes of the depends_on entries of the
// drafted unit that lead back to it: each one closes a cycle that runs
// through the unit.
//
// The validator reports a cycle at the entry a consumer drops, and that
// entry depends on the order of its walk (finding A10). One dropped entry
// can break two cycles, so a draft can close a cycle and add no notice; and
// a draft can move the notice of a cycle it is not on to another entry. So
// the notices say that there are cycles, and the graph as written says
// which of them are the draft's. Ids are resolved as the validator does:
// the first unit with an id has it, and an unknown id leads nowhere.
func (s *surround) closingEntries(m *manifest.Manifest) []int {
	if m == nil || len(m.Units.Value()) != len(s.others)+1 {
		return nil // refused as a violation of its own
	}
	units, own := m.Units.Value(), len(s.others)
	index := make(map[string]int, len(units))
	for i := range units {
		id := units[i].ID.Value()
		if _, taken := index[id]; !taken && id != "" {
			index[id] = i
		}
	}
	// dependents[i] are the units that depend on units[i].
	dependents := make([][]int, len(units))
	for i := range units {
		if first, known := index[units[i].ID.Value()]; !known || first != i {
			continue
		}
		for _, id := range units[i].DependsOn.Value() {
			if target, known := index[id]; known {
				dependents[target] = append(dependents[target], i)
			}
		}
	}
	// leadsBack holds the unit and every unit that depends on it, directly
	// or through others.
	leadsBack := make([]bool, len(units))
	leadsBack[own] = true
	for queue := []int{own}; len(queue) > 0; queue = queue[1:] {
		for _, i := range dependents[queue[0]] {
			if !leadsBack[i] {
				leadsBack[i] = true
				queue = append(queue, i)
			}
		}
	}
	var closing []int
	for i, id := range units[own].DependsOn.Value() {
		if target, known := index[id]; known && leadsBack[target] {
			closing = append(closing, i)
		}
	}
	return closing
}

var severityWords = map[diag.Severity]string{
	diag.SeverityError:   "an error",
	diag.SeverityWarning: "a warning",
	diag.SeverityInfo:    "a notice",
}

// field turns a diagnostic path into a place in the answer. A path under
// the drafted unit loses that prefix ("units[4].triggers[2]" becomes
// "triggers[2]"). A path under another unit names it by its index in the
// Others that were given ("others[1].depends_on[0]"). Any other path is
// about the manifest as a whole.
func (s *surround) field(prefix, path string) string {
	own := s.unitPath()
	switch {
	case path == own:
		return strings.TrimSuffix(prefix, ".")
	case strings.HasPrefix(path, own+"."):
		return prefix + strings.TrimPrefix(path, own+".")
	case strings.HasPrefix(path, "units["):
		return "others[" + strings.TrimPrefix(path, "units[")
	case path == "":
		return "manifest"
	}
	return fmt.Sprintf("manifest.%s", path)
}
