package compose

import (
	"maps"
	"slices"

	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
)

// widened names the limiting fields that an override made more permissive:
// before is the included unit with the defaults of its own manifest written
// onto it, after is the unit once the override is applied.
//
// The specification lets an override replace any field (SPEC §3.11), so a
// wider value is applied; the caller reports it. The fields judged are the
// ones the manifest package treats as limiting, each by its own order:
//
//   - access: public, authenticated, restricted;
//   - sensitivity: public, internal, confidential, restricted. A unit
//     that declares none is of unknown sensitivity (SPEC §4.12), which no
//     ceiling admits, so declaring one where there was none is wider too;
//   - each action of authority: initiative, requires_approval, denied;
//   - load_eligible: a grant that was not there;
//   - indexing: any change away from a declared value, unless the old value
//     was open or the new one is none, because the keywords and the
//     structured form have no common order; and a permission declared where
//     there was none, because a unit without the field declares no
//     permission (SPEC §4.6c);
//   - delegation: a higher max_depth or a constraint switched off;
//   - compliance: a regulation or a restriction removed, or any change to a
//     declared data_residency list;
//   - not_for_strict: switched off, and while it is on, an entry of not_for
//     removed: an entry then keeps the unit out of a result (SPEC §4.20);
//   - freshness_policy: a higher max_age_days, or none where there was one;
//   - temporal: a bound of the validity window removed or moved outwards.
//
// A field of the unit model is judged here, or is named in uncompared, or
// describes. TestEveryUnitFieldIsClassified fails for a field that is none
// of the three.
func widened(before, after *manifest.Unit) []string {
	// Both units carry their own values, so the root has nothing to add.
	var flat manifest.Manifest
	var out []string

	if accessRank(after.EffectiveAccess()) < accessRank(before.EffectiveAccess()) {
		out = append(out, "access")
	}
	was, declared := flat.EffectiveSensitivity(before).Get()
	now, still := flat.EffectiveSensitivity(after).Get()
	if still && (!declared || sensitivityRank(now) < sensitivityRank(was)) {
		out = append(out, "sensitivity")
	}

	wasAuthority, nowAuthority := flat.EffectiveAuthority(before).Value(), flat.EffectiveAuthority(after).Value()
	actions := []string{"read", "summarize", "modify", "share_externally", "execute"}
	custom := map[string]bool{}
	for key := range wasAuthority.Extra {
		custom[key] = true
	}
	for key := range nowAuthority.Extra {
		custom[key] = true
	}
	actions = append(actions, slices.Sorted(maps.Keys(custom))...)
	for _, action := range actions {
		if permissionRank(nowAuthority.Permission(action)) < permissionRank(wasAuthority.Permission(action)) {
			out = append(out, "authority."+action)
		}
	}

	if after.IsLoadEligible() && !before.IsLoadEligible() {
		out = append(out, "load_eligible")
	}

	wasIndexing, nowIndexing := flat.EffectiveIndexing(before), flat.EffectiveIndexing(after)
	nowNone := nowIndexing.IsSet() && nowIndexing.Value().Mode.Value() == manifest.IndexingNone
	switch {
	case nowNone:
	case wasIndexing.IsAbsent():
		if !nowIndexing.IsAbsent() {
			out = append(out, "indexing")
		}
	case wasIndexing.Value().Mode.Value() != manifest.IndexingOpen && !sameIndexing(wasIndexing.Value(), nowIndexing.Value()):
		out = append(out, "indexing")
	}

	wasDelegation, nowDelegation := flat.EffectiveDelegation(before), flat.EffectiveDelegation(after)
	if depth, limited := wasDelegation.MaxDepth.Get(); limited {
		if now, still := nowDelegation.MaxDepth.Get(); !still || now > depth {
			out = append(out, "delegation.max_depth")
		}
	}
	flags := []struct {
		name     string
		was, now manifest.Opt[bool]
	}{
		{"delegation.require_capability_attenuation", wasDelegation.RequireCapabilityAttenuation, nowDelegation.RequireCapabilityAttenuation},
		{"delegation.require_delegation_proof", wasDelegation.RequireDelegationProof, nowDelegation.RequireDelegationProof},
		{"delegation.audit_chain", wasDelegation.AuditChain, nowDelegation.AuditChain},
		{"delegation.human_in_the_loop.required", wasDelegation.HumanInTheLoop.Value().Required, nowDelegation.HumanInTheLoop.Value().Required},
	}
	for _, flag := range flags {
		if flag.was.Or(false) && !flag.now.Or(false) {
			out = append(out, flag.name)
		}
	}

	// Compliance: a regulation or a restriction that is gone. The regions
	// of data_residency have no order, so any change to a declared list
	// counts.
	wasCompliance, nowCompliance := flat.EffectiveCompliance(before), flat.EffectiveCompliance(after)
	if lacks(nowCompliance.Regulations.Value(), wasCompliance.Regulations.Value()) {
		out = append(out, "compliance.regulations")
	}
	if lacks(nowCompliance.Restrictions.Value(), wasCompliance.Restrictions.Value()) {
		out = append(out, "compliance.restrictions")
	}
	if was := wasCompliance.DataResidency.Value(); len(was) > 0 {
		now := nowCompliance.DataResidency.Value()
		if lacks(now, was) || lacks(was, now) {
			out = append(out, "compliance.data_residency")
		}
	}
	if before.NotForStrict.Or(false) && !after.NotForStrict.Or(false) {
		out = append(out, "not_for_strict")
	} else if before.NotForStrict.Or(false) && lacks(after.NotFor.Value(), before.NotFor.Value()) {
		out = append(out, "not_for")
	}

	if limit, limited := flat.EffectiveFreshnessPolicy(before).Value().MaxAgeDays.Get(); limited {
		if now, still := flat.EffectiveFreshnessPolicy(after).Value().MaxAgeDays.Get(); !still || now > limit {
			out = append(out, "freshness_policy.max_age_days")
		}
	}

	wasWindow, nowWindow := flat.EffectiveTemporal(before), flat.EffectiveTemporal(after)
	if boundWidened(wasWindow.ValidFrom, nowWindow.ValidFrom, false) {
		out = append(out, "temporal.valid_from")
	}
	if boundWidened(wasWindow.ValidUntil, nowWindow.ValidUntil, true) {
		out = append(out, "temporal.valid_until")
	}
	return out
}

// lacks reports whether list is missing an entry of want.
func lacks(list, want []string) bool {
	if len(want) == 0 {
		return false
	}
	have := make(map[string]bool, len(list))
	for _, entry := range list {
		have[entry] = true
	}
	for _, entry := range want {
		if !have[entry] {
			return true
		}
	}
	return false
}

func accessRank(v string) int {
	switch v {
	case manifest.AccessPublic:
		return 0
	case manifest.AccessAuthenticated:
		return 1
	}
	return 2
}

func sensitivityRank(v string) int {
	switch v {
	case manifest.SensitivityPublic:
		return 0
	case manifest.SensitivityInternal:
		return 1
	case manifest.SensitivityConfidential:
		return 2
	}
	return 3
}

func permissionRank(v string) int {
	switch v {
	case manifest.PermissionInitiative:
		return 0
	case manifest.PermissionRequiresApproval:
		return 1
	}
	return 2
}

func sameIndexing(a, b manifest.Indexing) bool {
	return a.Mode.IsSet() == b.Mode.IsSet() && a.Mode.Value() == b.Mode.Value() &&
		slices.Equal(a.Allow.Value(), b.Allow.Value()) && slices.Equal(a.Deny.Value(), b.Deny.Value())
}

// boundWidened reports whether one end of a validity window moved outwards.
// A bound that is written and cannot be read keeps the unit from ever being
// active, so it is the narrowest value; an absent bound leaves the end open.
func boundWidened(was, now manifest.Opt[string], until bool) bool {
	if was.IsAbsent() {
		return false
	}
	if now.IsAbsent() {
		return true
	}
	// ParseField reads a bound that is written and is not text as invalid,
	// the same reading the consumer view takes.
	before, errBefore := temporal.ParseField(was)
	after, errAfter := temporal.ParseField(now)
	switch {
	case errAfter != nil:
		return false
	case errBefore != nil:
		return true
	case until:
		return after.Last().After(before.Last())
	}
	return after.First().Before(before.First())
}

// uncompared are the unit fields that bound what an agent may do, who may
// reach the unit or whether its content counts, and whose values have no
// order this package can compare: a scope is a set of patterns, a level is a
// place on a scale the manifest may declare, a visibility block is a list of
// conditions, an auth block a list of methods (SPEC §4.3a, §4.3b, §4.3d,
// §4.23, §4.16, §4.11), a content hash names the one content that may be
// loaded (SPEC §4.21), and validated is the date an age limit counts from,
// which is the statement of a person.
var uncompared = []string{
	"action_scope", "authority_level", "charter", "steps",
	"visibility", "auth", "auth_scope", "requires_capabilities",
	"content_hash", "validated",
}

// replacedBounds names the fields of uncompared that the unit declared, or
// took from the root of its manifest, and that an override replaced. fields
// are the names applyOverride returned. Whether the new value is wider is
// not judged here.
func replacedBounds(before *manifest.Unit, fields []string) []string {
	declared := map[string]bool{
		"action_scope":          !before.ActionScope.IsAbsent(),
		"authority_level":       !before.AuthorityLevel.IsAbsent(),
		"charter":               !before.Charter.IsAbsent(),
		"steps":                 !before.Steps.IsAbsent(),
		"visibility":            !before.Visibility.IsAbsent(),
		"auth":                  !before.Auth.IsAbsent(),
		"auth_scope":            !before.AuthScope.IsAbsent(),
		"requires_capabilities": !before.RequiresCapabilities.IsAbsent(),
		"content_hash":          !before.ContentHash.IsAbsent(),
		"validated":             !before.Validated.IsAbsent(),
	}
	var out []string
	for _, name := range uncompared {
		if declared[name] && slices.Contains(fields, name) {
			out = append(out, name)
		}
	}
	return out
}
