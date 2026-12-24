package sync

import (
	"bytes"
	"encoding/json"
	"slices"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/yamledit"
)

// Drafted is the draft of one unit: the position of the unit in units, and a
// unit that holds the drafted fields. Only intent, triggers, not_for, kind,
// audience, scope and depends_on are read from it, whatever else it has.
type Drafted struct {
	Unit   int
	Fields manifest.Unit
}

// NewDrafting returns the changes that write drafts into a manifest. A
// drafted unit gets the fields, the discovery block of a draft and the marker
// ReviewDraft, so it stays unconfirmed until NewAcceptance. A list that the
// draft leaves empty is removed. A unit without a marker and a discovery block
// whose fields the draft does not change stays accepted. No file is read and nothing is written.
//
// The fields come from a model that has read a document, and nobody has
// confirmed them yet, so a draft never opens a unit. A field that would is
// left as it is, with the notice diag.DraftFieldKept:
//
//   - an audience with a reader the unit does not name;
//   - the kind of a unit that is not knowledge, schema or policy: a skill or
//     a service must not become a document that every consumer loads;
//   - with not_for_strict, a not_for that lost an entry.
//
// A unit is left as it is, and Plan.Left names it, when its discovery block
// is not that of a draft (diag.DraftDiscoveryKept), when its review marker is
// unknown (diag.SyncReviewMarkerUnknown) or when it cannot be edited exactly
// (diag.SyncNotEditable).
func NewDrafting(src []byte, now time.Time, drafts []Drafted) (*Plan, error) {
	return newDrafting(src, now, drafts, false)
}

// NewTuning is NewDrafting for the two fields that lead a question to a unit:
// triggers and not_for are written, and every other field of a draft is not
// read. The rest is as for a draft: the unit gets its discovery block and the
// marker ReviewDraft, also when a person had accepted it, because nobody has
// confirmed what it says now; it is never opened; and the same units are left.
func NewTuning(src []byte, now time.Time, tuned []Drafted) (*Plan, error) {
	return newDrafting(src, now, tuned, true)
}

func newDrafting(src []byte, now time.Time, drafts []Drafted, tuning bool) (*Plan, error) {
	p, err := read(src, now)
	if err != nil {
		return nil, err
	}
	units := p.m.Units.Value()
	for _, d := range drafts {
		if d.Unit < 0 || d.Unit >= len(units) {
			return nil, &Error{Code: diag.SyncResultInvalid, Detail: "a draft names no unit of the manifest"}
		}
		p.draftUnit(d.Unit, &units[d.Unit], &d.Fields, tuning)
	}
	p.updated()
	return p.finish(), nil
}

// Left returns the indexes of the units that NewDrafting, NewTuning or
// NewSummaries was asked to change and left as they are. A diagnostic says why.
func (p *Plan) Left() []int { return slices.Clone(p.kept) }

// draftKinds are the kinds a draft may replace: each is a document that is
// read, so none is more open than another.
var draftKinds = []string{manifest.KindKnowledge, manifest.KindSchema, manifest.KindPolicy}

// draftUnit plans the changes of one unit. With tuning only triggers and
// not_for change.
func (p *planner) draftUnit(i int, u, draft *manifest.Unit, tuning bool) {
	leave := func(code diag.Code, field, format string, args ...any) {
		p.report(diag.SeverityWarning, code, i, u, field, format, args...)
		p.kept = append(p.kept, i)
	}
	if code, field, why := p.undraftable(i, u); code != "" {
		leave(code, field, "%s; the unit was left as it is", why)
		return
	}

	w := unitWriter{index: i, id: u.ID.Value(), reason: ReasonDrafted}
	unreadable := u.UnreadableFields()
	keep := func(field, drafted, why string) {
		p.report(diag.SeverityInfo, diag.DraftFieldKept, i, u, field, "the drafted %s %s was not written: %s", field, clip(drafted), why)
	}

	if tuning {
		w.reason = ReasonTuned
	} else {
		w.text("intent", u.Intent, draft.Intent.Value())
		w.text("scope", u.Scope, draft.Scope.Value())
		audience, was := draft.Audience.Value(), u.Audience.Value()
		if slices.Contains(unreadable, "audience") || !u.Audience.IsAbsent() && !subset(audience, was) {
			keep("audience", listText(audience), "it adds a reader the unit does not name")
		} else {
			w.list("audience", u.Audience, audience)
		}
		w.list("depends_on", u.DependsOn, draft.DependsOn.Value())
	}
	w.list("triggers", u.Triggers, draft.Triggers.Value())
	if u.NotForStrict.Or(!u.NotForStrict.IsAbsent()) && (slices.Contains(unreadable, "not_for") || !subset(u.NotFor.Value(), draft.NotFor.Value())) {
		keep("not_for", listText(draft.NotFor.Value()), "with not_for_strict an entry keeps the unit out of results, and this removes one")
	} else {
		w.list("not_for", u.NotFor, draft.NotFor.Value())
	}
	switch kind := draft.Kind.Value(); {
	case tuning || kind == "" || kind == u.KindOrDefault():
	case u.Kind.IsInvalid() || !slices.Contains(draftKinds, u.KindOrDefault()) || !slices.Contains(draftKinds, kind):
		keep("kind", kind, "only knowledge, schema and policy replace one another")
	default:
		w.text("kind", u.Kind, kind)
	}
	if _, marked := Marker(u); !marked && !p.hasDiscovery(i) && len(w.changes) == 0 {
		return // The draft says what an accepted unit says already.
	}
	p.markDraft(&w, u)
	if err := p.file.Check(w.edits...); err != nil {
		leave(diag.SyncNotEditable, "", "the unit cannot be edited exactly: %s", clip(err.Error()))
		return
	}
	p.accept(w.changes, w.edits)
}

// undraftable says why unit i cannot be marked as a draft, or returns no code.
func (p *planner) undraftable(i int, u *manifest.Unit) (code diag.Code, field, why string) {
	marker, marked := Marker(u)
	if marked && marker != ReviewScaffold && marker != ReviewDraft && marker != ReviewChanged {
		return diag.SyncReviewMarkerUnknown, ReviewField, "the marker has a value that is not scaffold, draft or changed"
	}
	declared := p.hasDiscovery(i)
	if declared && !p.draftedDiscovery(i) || !declared && p.m.EffectiveDiscovery(u).VerificationStatus.Value() == "deprecated" {
		return diag.DraftDiscoveryKept, "discovery", "somebody said in discovery how far this unit can be trusted, and a draft would replace that"
	}
	return "", "", ""
}

func (p *planner) hasDiscovery(i int) bool {
	block := p.nodes[i].Get("discovery")
	return block != nil && !block.IsNull()
}

// markDraft plans the two marks of a draft, the discovery block and the
// marker, on a unit that undraftable has nothing against.
func (p *planner) markDraft(w *unitWriter, u *manifest.Unit) {
	if !p.hasDiscovery(w.index) {
		w.discovery()
	}
	if marker, _ := Marker(u); marker != ReviewDraft {
		w.set(ReviewField, marker, ReviewDraft, ReviewDraft, yamledit.String(ReviewDraft))
	}
}

// subset reports whether every entry of a is in b.
func subset(a, b []string) bool {
	return !slices.ContainsFunc(a, func(s string) bool { return !slices.Contains(b, s) })
}

// unitWriter collects the changes of the fields of one unit.
type unitWriter struct {
	index   int
	id      string
	reason  Reason
	changes []Change
	edits   []yamledit.Edit
}

func (w *unitWriter) at(field string) yamledit.Path {
	return yamledit.Path{yamledit.Key("units"), yamledit.Index(w.index), yamledit.Key(field)}
}

func (w *unitWriter) set(field, old, new string, value any, written yamledit.Value) {
	w.changes = append(w.changes, Change{Index: w.index, Unit: w.id, Field: field, Old: old, New: new, Reason: w.reason,
		path: []string{field}, value: value})
	w.edits = append(w.edits, yamledit.Set(w.at(field), written))
}

func (w *unitWriter) text(field string, declared manifest.Opt[string], s string) {
	old, ok := declared.Get()
	if ok && old == s {
		return
	}
	if !ok {
		old = declared.Raw()
	}
	w.set(field, old, s, s, yamledit.String(s))
}

// list plans the field to hold items, and to be gone when there are none.
func (w *unitWriter) list(field string, declared manifest.Opt[[]string], items []string) {
	was, ok := declared.Get()
	old := listText(was)
	if !ok {
		old = declared.Raw()
	}
	switch {
	case declared.IsAbsent() && len(items) == 0, ok && declared.Dropped() == 0 && slices.Equal(was, items):
	case len(items) == 0:
		w.changes = append(w.changes, Change{Index: w.index, Unit: w.id, Field: field, Old: old, Reason: w.reason, path: []string{field}, remove: true})
		w.edits = append(w.edits, yamledit.Delete(w.at(field)))
	default:
		value := make([]any, len(items))
		for i, item := range items {
			value[i] = item
		}
		w.set(field, old, listText(items), value, yamledit.Strings(items...))
	}
}

// discovery plans the block that says that a model wrote the fields.
func (w *unitWriter) discovery() {
	value, written := draftDiscovery()
	w.set("discovery", "", DraftSource, value, written)
}

// draftDiscovery returns the discovery block of a draft, as plain values and
// as they are written.
func draftDiscovery() (map[string]any, yamledit.Value) {
	return map[string]any{"verification_status": DraftVerificationStatus, "source": DraftSource, "confidence": DraftConfidence},
		yamledit.Map(yamledit.F("verification_status", yamledit.String(DraftVerificationStatus)),
			yamledit.F("source", yamledit.String(DraftSource)), yamledit.F("confidence", yamledit.Plain("0.6")))
}

// listText is a list for a person: JSON, because an entry may hold a comma.
func listText(items []string) string {
	if len(items) == 0 {
		return ""
	}
	return jsonText(items)
}

func jsonText(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return ""
	}
	return string(bytes.TrimSpace(b.Bytes()))
}
