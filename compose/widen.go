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
//   - sensitivity: public, internal, confidential, restricted, compared
//     only when both sides declare one;
//   - each action of authority: initiative, requires_approval, denied;
//   - load_eligible: a grant that was not there;
//   - indexing: any change away from a declared value, unless the old value
//     was open or the new one is none, because the keywords and the
//     structured form have no common order;
//   - delegation: a higher max_depth or a constraint switched off;
//   - temporal: a bound of the validity window removed or moved outwards.
func widened(before, after *manifest.Unit) []string {
	// Both units carry their own values, so the root has nothing to add.
	var flat manifest.Manifest
	var out []string

	if accessRank(after.EffectiveAccess()) < accessRank(before.EffectiveAccess()) {
		out = append(out, "access")
	}
	was, declared := flat.EffectiveSensitivity(before).Get()
	now, still := flat.EffectiveSensitivity(after).Get()
	if declared && still && sensitivityRank(now) < sensitivityRank(was) {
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

	if was := flat.EffectiveIndexing(before); !was.IsAbsent() {
		now := flat.EffectiveIndexing(after)
		wasOpen := was.Value().Mode.Value() == manifest.IndexingOpen
		nowNone := now.IsSet() && now.Value().Mode.Value() == manifest.IndexingNone
		if !wasOpen && !nowNone && !sameIndexing(was.Value(), now.Value()) {
			out = append(out, "indexing")
		}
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

	wasWindow, nowWindow := flat.EffectiveTemporal(before), flat.EffectiveTemporal(after)
	if boundWidened(wasWindow.ValidFrom, nowWindow.ValidFrom, false) {
		out = append(out, "temporal.valid_from")
	}
	if boundWidened(wasWindow.ValidUntil, nowWindow.ValidUntil, true) {
		out = append(out, "temporal.valid_until")
	}
	return out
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
	before, errBefore := temporal.ParseBound(was.Value())
	after, errAfter := temporal.ParseBound(now.Value())
	switch {
	case now.IsInvalid() || errAfter != nil:
		return false
	case was.IsInvalid() || errBefore != nil:
		return true
	case until:
		return after.Last().After(before.Last())
	}
	return after.First().Before(before.First())
}
