package sync

import (
	"strconv"
	"strings"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
	"github.com/descoped/dkcp/yamledit"
)

// ReviewField is the extension field that marks a unit whose fields no
// person has confirmed since they, or the content, changed.
const ReviewField = "x-dkcp-review"

// The values of ReviewField. A sync writes ReviewChanged only.
const (
	// ReviewScaffold: the fields come from file names and headings.
	ReviewScaffold = "scaffold"
	// ReviewDraft: the fields were written by a model.
	ReviewDraft = "draft"
	// ReviewChanged: the content changed after the fields were confirmed.
	ReviewChanged = "changed"
)

// MethodEstimated is the token_estimate_method of an estimate that sync
// computes, and the default of the specification (SPEC.md:2580).
const MethodEstimated = "estimated"

// estimate is the token estimate of content with the given size: a quarter
// of the bytes, rounded up.
func estimate(size int64) int64 {
	n := size / 4
	if size%4 != 0 {
		n++
	}
	return n
}

// unit plans the changes of one unit and returns the token estimate the
// unit has after the run. All the changes of a unit are made or none, and ok
// is false when the unit was skipped.
func (p *planner) unit(i int, u *manifest.Unit, node *document.Node, content validate.UnitContent) (after manifest.Opt[int64], ok bool) {
	hints := u.Hints.Value()
	skip := func(why string) (manifest.Opt[int64], bool) {
		p.report(diag.SeverityWarning, diag.SyncUnitSkipped, i, u, "", "no computed field was written: %s", why)
		return hints.TokenEstimate, false
	}
	if content.Digest.IsZero() {
		return skip(content.Reason)
	}
	if u.Hints.IsInvalid() {
		p.report(diag.SeverityWarning, diag.SyncNotEditable, i, u, "hints", "hints is not a mapping")
		return skip("hints is not a mapping")
	}
	id := u.ID.Value()
	base := yamledit.Path{yamledit.Key("units"), yamledit.Index(i)}
	at := func(keys ...string) yamledit.Path {
		path := base[:len(base):len(base)]
		for _, key := range keys {
			path = append(path, yamledit.Key(key))
		}
		return path
	}
	var changes []Change
	var edits []yamledit.Edit
	changed := false

	digest := content.Digest
	switch declared, ok := u.ContentHash.Get(); {
	case ok:
		// Hex in upper case is the same digest, and is left as written.
		if old := declared.Value.Value(); !strings.EqualFold(old, digest.Value) {
			changed = true
			changes = append(changes, Change{
				Index: i, Unit: id, Field: "content_hash",
				Old: declared.Algorithm.Value() + ":" + old, New: digest.String(), Reason: ReasonContentChanged,
				path: []string{"content_hash", "value"}, value: digest.Value,
			})
			edits = append(edits, yamledit.Set(at("content_hash", "value"), yamledit.String(digest.Value)))
		}
	case p.opts.Hashes == HashAll && !p.omit:
		algorithm := string(digest.Algorithm)
		changes = append(changes, Change{
			Index: i, Unit: id, Field: "content_hash", New: digest.String(), Reason: ReasonAbsent,
			path: []string{"content_hash"}, value: map[string]any{"algorithm": algorithm, "value": digest.Value},
		})
		edits = append(edits, yamledit.Set(at("content_hash"), yamledit.Map(
			yamledit.F("algorithm", yamledit.String(algorithm)), yamledit.F("value", yamledit.String(digest.Value)))))
	}
	hashWritten := len(changes) > 0

	// Without a hash the declared size is the one thing that can say that
	// the content is not the one the manifest describes. A change that
	// keeps the size stays unseen. The size of a directory has no
	// definition in the specification (finding SY3), so it is no evidence.
	if size, ok := hints.SizeBytes.Get(); ok && !u.ContentHash.IsSet() && !content.Directory && size != content.Size {
		changed = true
	}

	h := p.newHints(i, id, node)
	h.integer("size_bytes", hints.SizeBytes, content.Size)
	after = hints.TokenEstimate
	method, declaredMethod := hints.TokenEstimateMethod.Get()
	kept := hints.TokenEstimateMethod.IsInvalid() || declaredMethod && method != MethodEstimated
	if !kept {
		n := estimate(content.Size)
		h.integer("token_estimate", hints.TokenEstimate, n)
		if !declaredMethod && !(p.omit && hints.TokenEstimate.IsAbsent()) {
			h.text("token_estimate_method", MethodEstimated)
		}
		after = manifest.Some(n)
	}
	changes = append(changes, h.changes...)
	edits = append(edits, h.edits()...)

	marker := u.Extra[ReviewField]
	if changed {
		switch {
		case marker == nil || marker.IsNull():
			changes = append(changes, Change{
				Index: i, Unit: id, Field: ReviewField, New: ReviewChanged, Reason: ReasonContentChanged,
				path: []string{ReviewField}, value: ReviewChanged,
			})
			edits = append(edits, yamledit.Set(at(ReviewField), yamledit.String(ReviewChanged)))
		case marker.Kind == document.ScalarKind &&
			(marker.Text == ReviewScaffold || marker.Text == ReviewDraft || marker.Text == ReviewChanged):
			// The unit is marked as not confirmed already.
		default:
			// Refreshing the hash or the size would remove the one sign that
			// the content changed, and the marker cannot take its place.
			p.report(diag.SeverityWarning, diag.SyncReviewMarkerUnknown, i, u, ReviewField,
				"the content changed, but the review marker is not scaffold, draft or changed; the unit was not changed, so that the drift stays visible")
			return skip("the content changed, and the review marker is unknown")
		}
	}

	if err := p.file.Check(edits...); err != nil {
		p.report(diag.SeverityWarning, diag.SyncNotEditable, i, u, "", "the unit cannot be edited exactly: %s", clip(err.Error()))
		return skip("the unit cannot be edited exactly")
	}
	p.accept(changes, edits)

	if kept {
		// The size is compared too: a unit may have no hash to tell by. The
		// marker tells after the run that refreshed the hash, for as long as
		// no person has confirmed the unit.
		size, hasSize := hints.SizeBytes.Get()
		marked := marker != nil && marker.Kind == document.ScalarKind && marker.Text == ReviewChanged
		if changed || marked || hasSize && size != content.Size {
			p.report(diag.SeverityWarning, diag.SyncEstimateStale, i, u, "hints.token_estimate",
				"the content changed, and the estimate was not computed by sync; update it manually")
		} else {
			p.report(diag.SeverityInfo, diag.SyncEstimateKept, i, u, "hints.token_estimate",
				"the estimate was not computed by sync and was not changed")
		}
	}
	if hashWritten && content.CRLF {
		p.report(diag.SeverityWarning, diag.SyncContentCRLF, i, u, "content_hash",
			"the hashed text file has CRLF line endings; if they come from line ending conversion on checkout, the hash does not match on other checkouts")
	}
	return after, true
}

// hintsPlan collects the changes of one hints block, of a unit or of the
// root.
type hintsPlan struct {
	index   int
	unit    string
	changes []Change
	fields  []yamledit.Field
	// whole is true when the block is absent, null or empty. Its fields are
	// then written with one edit: two edits cannot create one mapping.
	whole bool
	// omit is true when absent numbers stay absent (ComputedField).
	omit bool
}

// newHints prepares the plan for the hints of owner, a unit or the root.
func (p *planner) newHints(index int, unit string, owner *document.Node) *hintsPlan {
	block := owner.Get("hints")
	return &hintsPlan{index: index, unit: unit, whole: block == nil || len(block.Entries) == 0, omit: p.omit}
}

func (h *hintsPlan) add(name, old, new string, reason Reason, value any, written yamledit.Value) {
	h.changes = append(h.changes, Change{
		Index: h.index, Unit: h.unit, Field: "hints." + name, Old: old, New: new, Reason: reason,
		path: []string{"hints", name}, value: value,
	})
	h.fields = append(h.fields, yamledit.F(name, written))
}

// integer plans the field to hold n, unless it does.
func (h *hintsPlan) integer(name string, declared manifest.Opt[int64], n int64) {
	old, reason := declared.Raw(), ReasonStale
	switch value, ok := declared.Get(); {
	case ok && value == n:
		return
	case ok:
		old = strconv.FormatInt(value, 10)
	case declared.IsAbsent():
		if h.omit {
			return
		}
		reason = ReasonAbsent
	}
	h.add(name, old, strconv.FormatInt(n, 10), reason, n, yamledit.Int(n))
}

// text plans an absent field to hold s.
func (h *hintsPlan) text(name, s string) { h.add(name, "", s, ReasonAbsent, s, yamledit.String(s)) }

// edits returns the edits that make the changes.
func (h *hintsPlan) edits() []yamledit.Edit {
	if len(h.fields) == 0 {
		return nil
	}
	path := yamledit.Path{}
	if h.index >= 0 {
		path = yamledit.Path{yamledit.Key("units"), yamledit.Index(h.index)}
	}
	path = append(path, yamledit.Key("hints"))
	if h.whole {
		return []yamledit.Edit{yamledit.Set(path, yamledit.Map(h.fields...))}
	}
	var out []yamledit.Edit
	for _, field := range h.fields {
		out = append(out, yamledit.Set(append(path[:len(path):len(path)], yamledit.Key(field.Key)), field.Value))
	}
	return out
}
