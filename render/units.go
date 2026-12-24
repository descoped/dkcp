package render

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/descoped/dkcp/compose"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/trust"
)

func indexed(name string, i int) string { return fmt.Sprintf("%s[%d]", name, i) }

// units renders the units in their order.
func (r *renderer) units() (list, error) {
	if r.root != nil {
		full := r.in.ManifestPath
		if full == "" {
			full = integrity.DefaultManifest
		}
		base, err := r.root.OpenRoot(path.Dir(full))
		if err != nil {
			return nil, refuse(diag.RenderOptionInvalid, "the directory of the manifest cannot be opened: %v", err)
		}
		defer base.Close()
		r.base = base
	}
	defer func() {
		for _, base := range r.bases {
			base.Close()
		}
	}()
	out := list{}
	units := r.m.Units.Value()
	for i := range units {
		if err := r.ctx.Err(); err != nil {
			return nil, refuse(diag.RenderCancelled, "%v", err)
		}
		u, where := &units[i], indexed("units", i)
		count := max(1, leavesOf(reflect.ValueOf(*u)))
		if id := u.ID.Value(); id != "" && r.first[id] != i {
			r.drop(where, ReasonDuplicateUnitID, count)
			continue
		}
		if r.aboveCeiling(u) {
			r.drop(where, ReasonSensitivityAboveMax, count)
			continue
		}
		out = append(out, r.unit(i, u, where))
		if limit, most := r.hasher.Budget.Exceeded(); limit != "" {
			// The unit was judged without its content, so there is no answer.
			return nil, refuse(diag.RenderHashBudgetExceeded, "checking the content hashes needs more than %d %s", most, limit)
		}
	}
	if err := r.ctx.Err(); err != nil {
		return nil, refuse(diag.RenderCancelled, "%v", err)
	}
	return out, nil
}

// unit renders one unit: its fields of the schema, then what the renderer found.
func (r *renderer) unit(i int, u *manifest.Unit, where string) object {
	v := r.verdict(i, u)
	quarantined := len(r.quarantines)
	var o object
	id := ""
	for name, f := range fields(reflect.ValueOf(*u)) {
		at := join(where, name)
		switch {
		case name == "id":
			if value, ok := r.value(at, name, f); ok {
				id, _ = value.(string)
				o = append(o, member{name, value})
			}
		case name == "kind" && v.unknownKind:
			r.drop(at, ReasonUnknownKind, leaves(f))
		case name == "triggers" && f.IsSet():
			o = append(o, r.triggers(at, u)...)
		case name == "content_structure" && f.IsSet():
			if value := r.block(at, f, structureFields); len(value) > 0 {
				o = append(o, member{name, value})
			}
		case name == "content_hash" && v.contentVerified == trust.ContentVerifiedMismatch:
			d := Drop{Path: at, Reason: ReasonContentHashMismatch, Observed: "unreadable"}
			if !v.hash.Declared.IsZero() {
				d.Algorithm, d.Expected = string(v.hash.Declared.Algorithm), v.hash.Declared.Value
			}
			if !v.hash.Observed.IsZero() {
				d.Observed = v.hash.Observed.Value
			}
			r.dropAs(d, leaves(f))
		case slices.Contains(unitFields, name):
			if value, ok := r.value(at, name, f); ok {
				o = append(o, member{name, value})
			}
		default:
			r.dropField(at, f)
		}
	}
	r.extra(where, reflect.ValueOf(*u))

	reasons := v.reasons
	if len(r.quarantines) > quarantined || id == "" {
		reasons = append(reasons, string(diag.UnitHeldForReview))
	}
	// The tier comes last: every unit of a manifest below trusted has it, so as the first reason it would hide what
	// is particular to the unit.
	if r.in.Decision.Tier != trust.TierTrusted {
		reasons = append(reasons, string(diag.UnitTierBelowTrusted))
	}
	if v.approved && id != "" {
		r.approved = append(r.approved, id)
	}
	eligible := len(reasons) == 0
	o = append(o, member{"load_eligible", eligible})
	if v.governed && !eligible {
		o = append(o, member{"invocation", "explicit"})
	}
	if v.contentVerified == trust.ContentVerifiedTrue {
		o = append(o, member{"content_verified", true})
	} else {
		o = append(o, member{"content_verified", string(v.contentVerified)})
	}
	if r.attest && u.EffectiveAccess() == manifest.AccessRestricted {
		o = append(o, member{"requires_attestation", true})
	}
	r.outUnits = append(r.outUnits, Unit{ID: id, Index: i, Included: r.included(i), LoadEligible: eligible, Reasons: reasons,
		Restrictions: restrictionNames(v.restrictions)})
	return o
}

// triggers renders the triggers a consumer reads (SPEC.md §4.9), and records that the list was cut. The whole list as
// written is judged, so a trigger beyond the limit cannot carry an instruction past the record.
func (r *renderer) triggers(at string, u *manifest.Unit) object {
	written, effective := u.Triggers.Value(), u.EffectiveTriggers()
	value, ok := r.value(at, "triggers", u.Triggers)
	if !ok {
		return nil
	}
	if !slices.Equal(written, effective) {
		r.drop(at, ReasonOverLimit, 0)
		value = effective
	}
	return object{{"triggers", value}}
}

// restrictionNames returns the names that a report shows. A name the specification does not define is text of the
// author, and the report is not the place to repeat it.
func restrictionNames(restrictions []string) []string {
	var names []string
	for _, name := range restrictions {
		if !manifest.IsRestriction(name) {
			name = "unknown"
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// verdict is what the rules say about one unit, before its texts are judged.
type verdict struct {
	reasons []string
	// restrictions are the processing restrictions behind the reason unit_restriction_not_cleared.
	restrictions []string
	// approved says that the unit needs an approval and the consumer stated one.
	approved        bool
	contentVerified trust.ContentVerified
	hash            integrity.Result
	// unknownKind says the kind is not one of the specification. governed says content of the kind is invoked
	// rather than read: any kind but knowledge, schema and policy.
	unknownKind, governed bool
}

func (r *renderer) included(i int) bool { return r.composed != nil && r.composed.Units[i].Included }

func (r *renderer) verdict(i int, u *manifest.Unit) verdict {
	var v verdict
	kind := u.KindOrDefault()
	switch {
	case u.Kind.IsInvalid():
		v.unknownKind, v.governed = true, true
	case kind == manifest.KindKnowledge, kind == manifest.KindSchema, kind == manifest.KindPolicy:
	case kind == manifest.KindService, kind == manifest.KindExecutable, kind == manifest.KindSkill, kind == manifest.KindPlaybook:
		v.governed = true
	default:
		v.unknownKind, v.governed = true, true
	}
	if r.included(i) {
		r.judgeIncluded(i, u, &v)
	} else {
		r.judgeOwn(u, &v)
	}
	limits := r.m.LoadLimits(u)
	approved := slices.Contains(r.in.Options.ApprovedUnits, u.ID.Value())
	// No restriction is cleared here: a render is read by any agent, at any model, in any place.
	for _, code := range limits.Refusals(approved, nil) {
		v.reasons = append(v.reasons, string(code))
	}
	v.restrictions, v.approved = limits.Uncleared(nil), approved && limits.NeedsApproval
	if reason := r.sensitivityReason(u); reason != "" {
		v.reasons = append(v.reasons, reason)
	}
	// "SHOULD NOT be loaded by agents for live operation" (SPEC §4.18) is said of a capability that is gone.
	withdrawn := r.m.EffectiveDiscovery(u).VerificationStatus.Value() == "deprecated"
	if u.IsDeprecated() || u.Deprecated.IsInvalid() || withdrawn {
		v.reasons = append(v.reasons, string(diag.UnitDeprecated))
	}
	if reason := r.temporalReason(u); reason != "" {
		v.reasons = append(v.reasons, reason)
	}
	return v
}

// judgeOwn asks package trust, whose answer for standing context is the answer of the render schema's load_eligible.
func (r *renderer) judgeOwn(u *manifest.Unit, v *verdict) {
	hasher := r.hasher
	hasher.Manifest = r.name
	d := r.in.Decision.ForUnit(r.ctx, r.base, u,
		trust.ServeOptions{RequireUnitHashes: r.in.Options.RequireUnitHashes, Hasher: hasher, Manifests: r.manifests()})
	v.contentVerified, v.hash = d.ContentVerified, d.Integrity
	switch {
	case d.Outcome != trust.Served:
		v.reasons = append(v.reasons, d.Code)
	case r.in.Decision.Tier == trust.TierTrusted && !d.StandingContext:
		v.reasons = append(v.reasons, string(diag.UnitHashRequired))
	}
	if v.contentVerified == "" {
		// The unit was refused before its hash was looked at. Every declared hash is verified, also that of a
		// pointer (C11).
		r.verifyHash(u, r.base, u.Path.Value(), hasher, v)
	}
}

// judgeIncluded gives every reason why a unit of an included manifest is not load-eligible: those of package trust,
// which the MCP server applies too, and those of its content.
func (r *renderer) judgeIncluded(i int, u *manifest.Unit, v *verdict) {
	from := r.composed.Units[i]
	refuse := func(code string) { v.reasons = append(v.reasons, code) }
	v.reasons = append(v.reasons, trust.IncludeReasons(u, from.Integrity == compose.Verified)...)
	at, ok := r.composed.Location(i)
	var root *os.Root
	switch {
	case !ok:
		refuse(trust.CodeUnitPathMissing)
	case at.Remote:
		refuse(string(diag.CompositionRemoteUnsupported))
	case r.root == nil:
		refuse(trust.CodeRootMissing)
	default:
		var err error
		if root, err = r.includeBase(from.PathBase); err != nil {
			refuse(statCode(err))
		}
	}
	name, hasher := from.DeclaredPath, r.hasher
	hasher.Manifest = path.Base(r.composed.Sources[from.PathBase].ID.Name)
	r.verifyHash(u, root, name, hasher, v)
	if root != nil && (trust.ServeOptions{Hasher: hasher, Manifests: r.manifests()}).NamesManifest(root, name) {
		refuse(trust.CodeUnitNamesManifest)
	}
	switch v.contentVerified {
	case trust.ContentVerifiedMismatch:
		if root != nil {
			refuse(v.hash.Code)
		}
	case trust.ContentVerifiedAbsent:
		if root != nil {
			if info, err := root.Stat(name); err != nil {
				refuse(statCode(err))
			} else if !info.Mode().IsRegular() && !info.IsDir() {
				refuse(integrity.CodeNotRegular)
			}
		}
		if r.in.Options.RequireUnitHashes || r.in.Decision.RequireUnitHashes {
			refuse(string(diag.UnitHashRequired))
		}
	}
}

// manifests are the files of the composition that no unit may name, looked up once.
func (r *renderer) manifests() []fs.FileInfo {
	if r.sources != nil || r.composed == nil || r.root == nil {
		return r.sources
	}
	r.sources = []fs.FileInfo{}
	for _, source := range r.composed.Sources {
		if source.ID.Remote {
			continue
		}
		if info, err := r.root.Stat(filepath.FromSlash(source.ID.Name)); err == nil {
			r.sources = append(r.sources, info)
		}
	}
	return r.sources
}

// includeBase opens the directory of a manifest of the composition, once. The content of a unit is read below the
// directory of the manifest that wrote its path and nowhere else, as for a unit of the manifest itself.
func (r *renderer) includeBase(source int) (*os.Root, error) {
	if base := r.bases[source]; base != nil {
		return base, nil
	}
	base, err := r.root.OpenRoot(filepath.FromSlash(path.Dir(r.composed.Sources[source].ID.Name)))
	if err != nil {
		return nil, err
	}
	if r.bases == nil {
		r.bases = map[int]*os.Root{}
	}
	r.bases[source] = base
	return base, nil
}

func statCode(err error) string {
	if errors.Is(err, os.ErrNotExist) {
		return integrity.CodeNotFound
	}
	return integrity.CodeUnreadable
}

// verifyHash checks the declared content hash. A hash that cannot be checked is a mismatch, never absent.
func (r *renderer) verifyHash(u *manifest.Unit, root *os.Root, name string, hasher integrity.Hasher, v *verdict) {
	if u.ContentHash.IsAbsent() {
		v.contentVerified = trust.ContentVerifiedAbsent
		return
	}
	v.contentVerified = trust.ContentVerifiedMismatch
	hash := u.ContentHash.Value()
	declared, err := integrity.Parse(hash.Algorithm.Or(""), hash.Value.Or(""))
	if err != nil {
		v.hash = integrity.Result{Status: integrity.StatusError, Code: integrity.CodeValueMalformed, Err: err}
		var e *integrity.Error
		if errors.As(err, &e) {
			v.hash.Code = e.Code
		}
		return
	}
	if root == nil || name == "" {
		v.hash = integrity.Result{Status: integrity.StatusError, Code: integrity.CodeNotFound, Declared: declared}
		return
	}
	v.hash = hasher.Verify(r.ctx, root, name, declared)
	if v.hash.Verified() {
		v.contentVerified = trust.ContentVerifiedTrue
	}
}

// temporalReason judges the validity window of the unit, and then whether its successor is active (SPEC.md §4.22).
func (r *renderer) temporalReason(u *manifest.Unit) string {
	active, judged := r.activeOn(u)
	if !judged {
		return string(diag.UnitValidityNotJudged)
	}
	if !active {
		return string(diag.UnitOutsideValidity)
	}
	successor := r.m.EffectiveTemporal(u).SupersededBy
	if successor.IsInvalid() || u.Temporal.Value().SupersededBy.IsInvalid() {
		// The author replaced the unit, and nobody can tell by which one.
		return string(diag.UnitSuperseded)
	}
	next, ok := r.first[successor.Value()]
	if !ok || r.first[u.ID.Value()] == next {
		return ""
	}
	active, judged = r.activeOn(&r.m.Units.Value()[next])
	switch {
	case !judged:
		return string(diag.UnitValidityNotJudged)
	case active:
		return string(diag.UnitSuperseded)
	}
	return ""
}

// activeOn reports whether the unit is active at the instant of the render. judged is false when the unit has a
// window that can be read and there is no instant.
func (r *renderer) activeOn(u *manifest.Unit) (active, judged bool) {
	t := r.m.EffectiveTemporal(u)
	if t.ValidFrom.IsAbsent() && t.ValidUntil.IsAbsent() {
		return true, true
	}
	window, err := temporal.ParseWindow(t.ValidFrom, t.ValidUntil)
	if err != nil {
		return false, true
	}
	if r.in.Options.AsOf.IsZero() {
		return false, false
	}
	return window.ActiveOn(r.in.Options.AsOf), true
}
