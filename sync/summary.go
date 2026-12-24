package sync

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
	"github.com/descoped/dkcp/yamledit"
)

// SummaryDir is the directory of the summaries, relative to the manifest.
const SummaryDir = ".kcp/summaries"

// SummaryID returns the id of the unit that holds the summary of a unit.
func SummaryID(id string) string { return id + "-summary" }

// SummaryPath returns the path of the summary of a unit, and false when the
// id gives no file name that every platform has.
func SummaryPath(id string) (string, bool) {
	name := id + ".md"
	return SummaryDir + "/" + name, id != "" && !strings.ContainsAny(name, "/\\") && validate.PortablePath(name)
}

// summaryMark starts the first line of a summary file. The rest of the line
// is the digest of the content that was summarized.
const summaryMark = "<!-- dkcp summary of "

// SummaryFile returns the content of a summary file: a comment that names the
// digest of the source, and the text.
func SummaryFile(source integrity.Digest, text string) []byte {
	return []byte(summaryMark + source.String() + " -->\n\n" + strings.TrimSpace(text) + "\n")
}

// SummarySource returns the digest a summary file was written from, and false
// when the content is not that of a file SummaryFile wrote.
func SummarySource(content []byte) (integrity.Digest, bool) {
	line, _, _ := bytes.Cut(content, []byte("\n"))
	text, ok := strings.CutPrefix(string(line), summaryMark)
	if !ok {
		return integrity.Digest{}, false
	}
	text, ok = strings.CutSuffix(text, " -->")
	algorithm, value, _ := strings.Cut(text, ":")
	digest, err := integrity.Parse(algorithm, value)
	return digest, ok && err == nil
}

// Summarized is a summary to describe in the manifest: the position of the
// summarized unit in units, and the content of the file at SummaryPath.
type Summarized struct {
	Unit    int
	Content []byte
}

// NewSummaries returns the changes that describe summaries in a manifest: a
// unit SummaryID at the end of the list for each, with hints.summary_of and
// the marker ReviewDraft, and hints.summary_available and hints.summary_unit
// on the summarized unit (SPEC §4.10). Of a unit that has its summary already
// the hash and the size are refreshed, and the summary is marked as a draft
// again, also when a person had accepted or declared it: a model wrote the
// text that is there now. Only text with the hash of an unmarked summary
// changes nothing, because a person has accepted it. No file is read and
// nothing is written.
//
// A summary says what its document says, so it is never more open: the new
// unit has a copy of every field of the summarized one, but for those listed
// in notCopied, which identify or describe the document or grant something.
// A summary that is there and whose copied fields are other ones is not
// refreshed.
//
// A unit is left as it is, and Plan.Left names it, when its kind is not
// knowledge, schema or policy, it is a summary itself or discovery says that
// it is withdrawn (diag.SummaryNotSupported), when another unit or file is in
// the place of its summary (diag.SummaryUnitConflict), when the summary that
// is there has other limits (diag.SummaryLimitsDiffer) or cannot be marked as
// a draft (diag.DraftDiscoveryKept, diag.SyncReviewMarkerUnknown), or when
// one of the two units cannot be edited exactly (diag.SyncNotEditable,
// diag.SyncUnitSkipped).
func NewSummaries(src []byte, now time.Time, summaries []Summarized) (*Plan, error) {
	p, err := read(src, now)
	if err != nil {
		return nil, err
	}
	units := p.m.Units.Value()
	estimates := make([]manifest.Opt[int64], len(units))
	for i := range units {
		estimates[i] = units[i].Hints.Value().TokenEstimate
	}
	s := &summarizer{planner: p, estimates: estimates}
	for _, summary := range summaries {
		if summary.Unit < 0 || summary.Unit >= len(units) {
			return nil, &Error{Code: diag.SyncResultInvalid, Detail: "a summary names no unit of the manifest"}
		}
		if d := s.add(summary.Unit, summary.Content); d != nil {
			p.found.Add(*d)
			p.kept = append(p.kept, summary.Unit)
		}
	}
	if len(s.added) > 0 {
		p.edits = append(p.edits, s.added...)
	}
	// The sums are kept true when the manifest has them; to add them is the
	// work of a sync.
	hints := p.m.Hints.Value()
	if len(p.changes) > 0 && (!hints.UnitCount.IsAbsent() || !hints.TotalTokenEstimate.IsAbsent()) {
		p.rootHints(s.estimates)
	}
	p.updated()
	return p.finish(), nil
}

// notCopied are the fields that a summary unit does not take over: what
// identifies and describes the document, and what grants. Every other field,
// one this package does not know included, may limit the document and so
// limits its summary. A document that discovery withdraws has no summary: the
// block of a draft takes the place of that statement.
var notCopied = []string{
	"id", "aliases", "path", "intent", "kind", "format", "content_type", "content_structure",
	"triggers", "depends_on", "external_depends_on", "supersedes", "hints", "content_hash", "validated", "discovery",
	"load_eligible", "action_scope", "steps", "authority_level", "charter", ReviewField,
}

// summarizer is the state of one NewSummaries.
type summarizer struct {
	*planner
	// estimates has the estimate of every unit after the run, the new ones
	// at the end.
	estimates []manifest.Opt[int64]
	// added are the edits that append units. They follow all others, so
	// that the positions they are planned against are those of the file.
	added []yamledit.Edit
}

// add plans the summary of unit i. It returns why there is none, or nil. One
// rule holds for a new unit and for one that is there: the text is a draft
// until a person accepts it, and never more open than its document.
func (s *summarizer) add(i int, content []byte) *diag.Diagnostic {
	units := s.m.Units.Value()
	u, node := &units[i], s.nodes[i]
	id, hints := u.ID.Value(), u.Hints.Value()
	path, ok := SummaryPath(id)
	newID := SummaryID(id)
	switch {
	case !slices.Contains(draftKinds, u.KindOrDefault()) || u.Kind.IsInvalid():
		return s.about(i, u, diag.SummaryNotSupported, "kind", "only a unit of kind knowledge, schema or policy is summarized")
	case !hints.SummaryOf.IsAbsent():
		return s.about(i, u, diag.SummaryNotSupported, "hints.summary_of", "the unit is a summary itself")
	case s.m.EffectiveDiscovery(u).VerificationStatus.Value() == "deprecated":
		return s.about(i, u, diag.SummaryNotSupported, "discovery", "discovery says that what the unit describes is gone, and a summary would not say so")
	case !ok:
		return s.about(i, u, diag.SummaryNotSupported, "id", "the id is no file name that every platform has")
	case u.Hints.IsInvalid():
		return s.about(i, u, diag.SyncNotEditable, "hints", "hints is not a mapping")
	case !hints.SummaryUnit.IsAbsent() && hints.SummaryUnit.Value() != newID:
		return s.about(i, u, diag.SummaryUnitConflict, "hints.summary_unit", "the unit names another summary unit than %q", clip(newID))
	}
	have := -1
	for at := range units {
		other := &units[at]
		if other.ID.Value() == newID || other.Path.Value() == path {
			if have >= 0 || other.ID.Value() != newID || other.Path.Value() != path || other.Hints.Value().SummaryOf.Value() != id {
				return s.about(i, u, diag.SummaryUnitConflict, "", "unit %q is in the place of the summary: its id, its path or its hints.summary_of are other ones", clip(other.ID.Value()))
			}
			have = at
		}
	}
	h := newHints(i, id, node)
	if available, ok := hints.SummaryAvailable.Get(); !ok || !available {
		h.add("summary_available", hints.SummaryAvailable.Raw(), "true", ReasonSummarized, true, yamledit.Bool(true))
	}
	if hints.SummaryUnit.Value() != newID {
		h.add("summary_unit", "", newID, ReasonSummarized, newID, yamledit.String(newID))
	}
	edits := h.edits()
	if err := s.file.Check(edits...); err != nil {
		return s.about(i, u, diag.SyncNotEditable, "hints", "the unit cannot be edited exactly: %s", clip(err.Error()))
	}

	if have >= 0 {
		if field, same := sameLimits(node, s.nodes[have]); !same {
			return s.about(have, &units[have], diag.SummaryLimitsDiffer, field, "the summary of unit %q does not have the same value here; correct it, or remove the summary unit and its file to have both written again", clip(id))
		}
		return s.refresh(i, have, content, h.changes, edits)
	}

	digest, err := integrity.Sum(integrity.SHA256, content)
	if err != nil {
		return s.about(i, u, diag.SyncResultInvalid, "", "the summary has no digest: %s", clip(err.Error()))
	}
	size := int64(len(content))
	added := &addedUnit{index: len(s.estimates), id: newID}
	added.text("id", newID)
	added.text("path", path)
	added.text("intent", "In short: "+strings.TrimSpace(u.Intent.Value()))
	added.text("format", "markdown")
	for _, entry := range node.Entries {
		if slices.Contains(notCopied, entry.Key.Text) {
			continue
		}
		written, ok := copied(entry.Value)
		if !ok {
			return s.about(i, u, diag.SyncNotEditable, entry.Key.Text, "the field has a YAML tag and cannot be copied to the summary")
		}
		added.add(entry.Key.Text, textOf(entry.Value.Value()), entry.Value.Value(), written)
	}
	tokens := estimate(size)
	added.add("content_hash", digest.String(), map[string]any{"algorithm": string(digest.Algorithm), "value": digest.Value},
		yamledit.Map(yamledit.F("algorithm", yamledit.String(string(digest.Algorithm))), yamledit.F("value", yamledit.String(digest.Value))))
	added.add("hints", fmt.Sprintf("summary_of %s, %d bytes, %d tokens", id, size, tokens),
		map[string]any{"summary_of": id, "size_bytes": size, "token_estimate": tokens, "token_estimate_method": MethodEstimated},
		yamledit.Map(yamledit.F("summary_of", yamledit.String(id)), yamledit.F("size_bytes", yamledit.Int(size)),
			yamledit.F("token_estimate", yamledit.Int(tokens)), yamledit.F("token_estimate_method", yamledit.String(MethodEstimated))))
	value, written := draftDiscovery()
	added.add("discovery", DraftSource, value, written)
	added.text(ReviewField, ReviewDraft)

	edit := yamledit.Append(yamledit.Path{yamledit.Key("units")}, yamledit.Map(added.fields...))
	if err := s.file.Check(edit); err != nil {
		return s.about(i, u, diag.SyncNotEditable, "", "a unit cannot be added to the list: %s", clip(err.Error()))
	}
	s.accept(h.changes, edits)
	s.accept(added.changes, nil)
	s.added = append(s.added, edit)
	s.estimates = append(s.estimates, manifest.Some(tokens))
	return nil
}

// refresh plans that the summary unit at have describes content, together with
// the changes of unit i, the document. It returns why it cannot, or nil; no
// change is then planned for either unit.
func (s *summarizer) refresh(i, have int, content []byte, changes []Change, edits []yamledit.Edit) *diag.Diagnostic {
	units := s.m.Units.Value()
	summary := units[have]
	declared, hashed := summary.ContentHash.Get()
	algorithm := integrity.SHA256
	if hashed {
		algorithm = integrity.Algorithm(declared.Algorithm.Value())
	}
	digest, err := integrity.Sum(algorithm, content)
	if err != nil {
		return s.about(have, &units[have], diag.SyncResultInvalid, "content_hash", "the summary has no digest: %s", clip(err.Error()))
	}
	warning := func(d *diag.Diagnostic) *diag.Diagnostic {
		d.Severity = diag.SeverityWarning
		return d
	}

	// A person accepted the text that an unmarked unit declares the hash of.
	// Any other text is one that a model wrote and nobody has read.
	w := unitWriter{index: have, id: summary.ID.Value(), reason: ReasonSummarized}
	if _, marked := Marker(&summary); marked || !hashed || !strings.EqualFold(declared.Value.Value(), digest.Value) {
		if code, field, why := s.undraftable(have, &summary); code != "" {
			return warning(s.about(have, &units[have], code, field, "%s; the summary of unit %q was left as it is", why, clip(units[i].ID.Value())))
		}
		s.markDraft(&w, &summary)
		// With the marker in place the refresh does not write one of its own.
		extra := map[string]*document.Node{}
		maps.Copy(extra, summary.Extra)
		extra[ReviewField] = &document.Node{Kind: document.ScalarKind, Text: ReviewDraft}
		summary.Extra = extra
	}

	hadChanges, hadEdits := len(s.changes), len(s.edits)
	s.accept(changes, edits)
	after, ok := s.unit(have, &summary, s.nodes[have], validate.UnitContent{Digest: digest, Size: int64(len(content)), Exists: true})
	s.accept(w.changes, w.edits)
	err = s.file.Check(s.edits[hadEdits:]...)
	if ok && err == nil {
		s.estimates[have] = after
		return nil
	}
	s.changes, s.edits = s.changes[:hadChanges], s.edits[:hadEdits]
	if !ok {
		return warning(s.about(i, &units[i], diag.SyncUnitSkipped, "hints.summary_unit", "its summary unit %q cannot be refreshed, so both were left as they are", clip(summary.ID.Value())))
	}
	return s.about(have, &units[have], diag.SyncNotEditable, "", "the unit cannot be edited exactly: %s", clip(err.Error()))
}

// sameLimits compares the copied fields of a unit with those of its summary
// and names one that differs.
func sameLimits(u, summary *document.Node) (field string, same bool) {
	for _, pair := range [][2]*document.Node{{u, summary}, {summary, u}} {
		for _, entry := range pair[0].Entries {
			name := entry.Key.Text
			if !slices.Contains(notCopied, name) && jsonText(entry.Value.Value()) != jsonText(pair[1].Get(name).Value()) {
				return name, false
			}
		}
	}
	return "", true
}

// addedUnit collects the fields of a unit that is added to the list.
type addedUnit struct {
	index   int
	id      string
	changes []Change
	fields  []yamledit.Field
}

func (a *addedUnit) add(field, text string, value any, written yamledit.Value) {
	a.changes = append(a.changes, Change{Index: a.index, Unit: a.id, Field: field, New: text, Reason: ReasonSummarized,
		path: []string{field}, value: value})
	a.fields = append(a.fields, yamledit.F(field, written))
}

func (a *addedUnit) text(field, s string) { a.add(field, s, s, yamledit.String(s)) }

// textOf is a value for a person: text as it is, anything else as JSON.
func textOf(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return jsonText(v)
}

// copied returns a node as a value to write, and false for one with a tag
// that would be lost. Comments and anchors are not copied.
func copied(n *document.Node) (yamledit.Value, bool) {
	if n.Tag != "" {
		return yamledit.Value{}, false
	}
	switch n.Kind {
	case document.MappingKind:
		fields := make([]yamledit.Field, len(n.Entries))
		for i, entry := range n.Entries {
			value, ok := copied(entry.Value)
			if !ok {
				return yamledit.Value{}, false
			}
			fields[i] = yamledit.F(entry.Key.Text, value)
		}
		return yamledit.Map(fields...), true
	case document.SequenceKind:
		items := make([]yamledit.Value, len(n.Items))
		for i, item := range n.Items {
			value, ok := copied(item)
			if !ok {
				return yamledit.Value{}, false
			}
			items[i] = value
		}
		return yamledit.Seq(items...), true
	}
	if n.IsNull() {
		return yamledit.Plain("null"), true
	}
	if _, text := n.Value().(string); text {
		return yamledit.String(n.Text), true
	}
	return yamledit.Plain(n.Text), true
}
