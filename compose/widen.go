package compose

import (
	"maps"
	"slices"

	"github.com/descoped/dkcp/integrity"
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
//   - sensitivity: public, internal, confidential, restricted, both as the
//     label of the unit and as what a ceiling is compared with, which the
//     visibility and the compliance block decide too. A unit that declares
//     none is of unknown sensitivity (SPEC §4.12), which no ceiling admits,
//     so declaring one where there was none is wider too;
//   - audience: a reader added (SPEC §15.2 leaves out a unit whose audience
//     does not name the reader);
//   - kind: a kind that is invoked replaced by one that is read (knowledge,
//     schema, policy), which a consumer may load without a grant;
//   - deprecated: switched off;
//   - discovery: the verification_status deprecated removed or replaced,
//     which keeps a unit from being loaded as deprecated does (SPEC §4.18).
//     The other states and fields of the block say how certain the unit is;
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
//     removed: an entry then keeps the unit out of a result (SPEC §4.20). In
//     this list and in the three of compliance, an entry that could not be read
//     counts as removed: nobody knows what it was, so the new list cannot be
//     shown to have it;
//   - freshness_policy: a higher max_age_days, or none where there was one,
//     and a weaker on_stale (block, degrade, warn);
//   - temporal: a bound of the validity window removed or moved outwards, or
//     superseded_by removed or changed, because an active successor keeps
//     the unit from being selected (SPEC §4.22).
//
// written says whether the override wrote one of the named fields. A field
// it did not write is not compared: each of many overrides of a unit would
// otherwise cost the size of every list the unit has.
//
// A field of the unit model is judged here, or is named in uncompared, or
// describes. TestEveryUnitFieldIsClassified fails for a field that is none
// of the three.
func widened(before, after *manifest.Unit, written func(names ...string) bool) []string {
	// Both units carry their own values, so the root has nothing to add.
	var flat manifest.Manifest
	var out []string

	if written("access") && accessRank(after.EffectiveAccess()) < accessRank(before.EffectiveAccess()) {
		out = append(out, "access")
	}
	if written("sensitivity", "compliance", "visibility") {
		was, declared := flat.EffectiveSensitivity(before).Get()
		now, still := flat.EffectiveSensitivity(after).Get()
		if still && (!declared || sensitivityRank(now) < sensitivityRank(was)) || ceilingRank(after) < ceilingRank(before) {
			out = append(out, "sensitivity")
		}
	}
	if written("audience") && lacks(before.Audience.Value(), after.Audience.Value()) {
		out = append(out, "audience")
	}
	if written("kind") && isRead(after) && !isRead(before) {
		out = append(out, "kind")
	}
	if written("deprecated") && !after.IsDeprecated() && (before.IsDeprecated() || before.Deprecated.IsInvalid()) {
		out = append(out, "deprecated")
	}
	if written("discovery") && isWithdrawn(before) && !isWithdrawn(after) {
		out = append(out, "discovery.verification_status")
	}
	if written("authority") {
		out = append(out, widerAuthority(flat.EffectiveAuthority(before).Value(), flat.EffectiveAuthority(after).Value())...)
	}
	// Not only when load_eligible is written: a changed kind makes a grant that was without effect count. It costs the
	// same for every unit.
	if after.IsLoadEligible() && !before.IsLoadEligible() {
		out = append(out, "load_eligible")
	}
	if written("indexing") && widerIndexing(flat.EffectiveIndexing(before), flat.EffectiveIndexing(after)) {
		out = append(out, "indexing")
	}
	if written("delegation") {
		out = append(out, widerDelegation(flat.EffectiveDelegation(before), flat.EffectiveDelegation(after))...)
	}
	if written("compliance") {
		out = append(out, widerCompliance(flat.EffectiveCompliance(before), flat.EffectiveCompliance(after))...)
	}
	if written("not_for", "not_for_strict") && before.NotForStrict.Or(false) {
		if !after.NotForStrict.Or(false) {
			out = append(out, "not_for_strict")
		} else if written("not_for") && removed(before.NotFor, after.NotFor) {
			out = append(out, "not_for")
		}
	}
	if written("freshness_policy") {
		was, now := flat.EffectiveFreshnessPolicy(before).Value(), flat.EffectiveFreshnessPolicy(after).Value()
		if limit, limited := was.MaxAgeDays.Get(); limited {
			if age, still := now.MaxAgeDays.Get(); !still || age > limit {
				out = append(out, "freshness_policy.max_age_days")
			}
		}
		if staleRank(now.OnStale.Value()) < staleRank(was.OnStale.Value()) {
			out = append(out, "freshness_policy.on_stale")
		}
	}
	if written("temporal") {
		was, now := flat.EffectiveTemporal(before), flat.EffectiveTemporal(after)
		if boundWidened(was.ValidFrom, now.ValidFrom, false) {
			out = append(out, "temporal.valid_from")
		}
		if boundWidened(was.ValidUntil, now.ValidUntil, true) {
			out = append(out, "temporal.valid_until")
		}
		if successor := was.SupersededBy.Value(); successor != "" && successor != now.SupersededBy.Value() {
			out = append(out, "temporal.superseded_by")
		}
	}
	return out
}

// compared are the unit fields that widened judges.
var compared = []string{
	"access", "sensitivity", "audience", "kind", "deprecated", "authority", "load_eligible", "indexing",
	"delegation", "compliance", "not_for", "not_for_strict", "freshness_policy", "temporal", "discovery",
}

// limiting returns the names that are fields which grant or limit: those
// that widened judges and those that are named in uncompared.
func limiting(names []string) []string {
	return slices.DeleteFunc(names, func(name string) bool {
		return !slices.Contains(compared, name) && !slices.Contains(uncompared, name)
	})
}

// unreadableLimits names the limiting fields that an override writes and
// that cannot be read in full. The same value on a unit denies: a unit whose
// requires_capabilities cannot be read is served to nobody.
func unreadableLimits(o *manifest.Unit) []string {
	out := limiting(o.UnreadableFields())
	add := func(name string, bad bool) {
		if bad && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	if d := o.Discovery; d.IsSet() && !d.Value().VerificationStatus.IsInvalid() {
		// Of this block the status limits, and the rest describes.
		out = slices.DeleteFunc(out, func(name string) bool { return name == "discovery" })
	}
	window := o.Temporal.Value()
	_, from := temporal.ParseField(window.ValidFrom)
	_, until := temporal.ParseField(window.ValidUntil)
	_, validated := temporal.ParseField(o.Validated)
	add("temporal", from != nil || until != nil)
	add("validated", validated != nil)
	if hash, ok := o.ContentHash.Get(); ok {
		_, err := integrity.Parse(hash.Algorithm.Value(), hash.Value.Value())
		add("content_hash", err != nil)
	}
	return out
}

func widerAuthority(was, now manifest.Authority) []string {
	custom := map[string]bool{}
	for key := range was.Extra {
		custom[key] = true
	}
	for key := range now.Extra {
		custom[key] = true
	}
	actions := append([]string{"read", "summarize", "modify", "share_externally", "execute"}, slices.Sorted(maps.Keys(custom))...)
	var out []string
	for _, action := range actions {
		if permissionRank(now.Permission(action)) < permissionRank(was.Permission(action)) {
			out = append(out, "authority."+action)
		}
	}
	return out
}

func widerIndexing(was, now manifest.Opt[manifest.Indexing]) bool {
	switch {
	case now.IsSet() && now.Value().Mode.Value() == manifest.IndexingNone:
		return false
	case was.IsAbsent():
		return !now.IsAbsent()
	}
	return was.Value().Mode.Value() != manifest.IndexingOpen && !sameIndexing(was.Value(), now.Value())
}

func widerDelegation(was, now manifest.Delegation) []string {
	var out []string
	if depth, limited := was.MaxDepth.Get(); limited {
		if to, still := now.MaxDepth.Get(); !still || to > depth {
			out = append(out, "delegation.max_depth")
		}
	}
	for _, flag := range []struct {
		name     string
		was, now manifest.Opt[bool]
	}{
		{"delegation.require_capability_attenuation", was.RequireCapabilityAttenuation, now.RequireCapabilityAttenuation},
		{"delegation.require_delegation_proof", was.RequireDelegationProof, now.RequireDelegationProof},
		{"delegation.audit_chain", was.AuditChain, now.AuditChain},
		{"delegation.human_in_the_loop.required", was.HumanInTheLoop.Value().Required, now.HumanInTheLoop.Value().Required},
	} {
		if flag.was.Or(false) && !flag.now.Or(false) {
			out = append(out, flag.name)
		}
	}
	return out
}

// widerCompliance names a list that lost a regulation or a restriction. The
// regions of data_residency have no order, so any change to a declared list
// counts. The sensitivity is judged with the other fields that state one.
func widerCompliance(was, now manifest.Compliance) []string {
	var out []string
	if removed(was.Regulations, now.Regulations) {
		out = append(out, "compliance.regulations")
	}
	if removed(was.Restrictions, now.Restrictions) {
		out = append(out, "compliance.restrictions")
	}
	if removed(was.DataResidency, now.DataResidency) ||
		len(was.DataResidency.Value()) > 0 && lacks(was.DataResidency.Value(), now.DataResidency.Value()) {
		out = append(out, "compliance.data_residency")
	}
	return out
}

// ceilingRank orders what a sensitivity ceiling is compared with. An unknown
// sensitivity is above every ceiling.
func ceilingRank(u *manifest.Unit) int {
	var flat manifest.Manifest
	if level, known := flat.SensitivityForCeiling(u); known {
		return sensitivityRank(level)
	}
	return 4
}

// isWithdrawn reports whether discovery says that what the unit describes is
// gone. The unit carries its own value here, that of its root included (see
// widened), so the block at the root is not asked.
func isWithdrawn(u *manifest.Unit) bool {
	return u.Discovery.Value().VerificationStatus.Value() == "deprecated"
}

// isRead reports whether the content of the unit is read, and not invoked,
// by its kind. A kind that cannot be read or is unknown is not.
func isRead(u *manifest.Unit) bool {
	if u.Kind.IsInvalid() {
		return false
	}
	switch u.KindOrDefault() {
	case manifest.KindKnowledge, manifest.KindSchema, manifest.KindPolicy:
		return true
	}
	return false
}

// staleRank orders on_stale. Its default is warn (SPEC §3.7).
func staleRank(v string) int {
	switch v {
	case "degrade":
		return 1
	case "block":
		return 2
	}
	return 0
}

// removed reports whether a list that limits lost an entry: one that now does
// not have, or one that could not be read before the override replaced it.
func removed(was, now manifest.Opt[[]string]) bool {
	return was.IsInvalid() || was.Dropped() > 0 || lacks(now.Value(), was.Value())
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
// took from the root of its manifest, and that an override replaced. Whether
// the new value is wider is not judged here.
//
// Three are named also where the unit had none, because there absence is the
// strictest value: nothing is allowed without an action_scope (SPEC §4.3a), a
// playbook without steps does nothing, and a condition of a visibility block
// can grant.
func replacedBounds(before, after *manifest.Unit, written func(names ...string) bool) []string {
	declared := map[string]bool{
		"action_scope":          true,
		"authority_level":       !before.AuthorityLevel.IsAbsent(),
		"charter":               !before.Charter.IsAbsent(),
		"steps":                 true,
		"visibility":            !before.Visibility.IsAbsent() || !after.Visibility.Value().Conditions.IsAbsent(),
		"auth":                  !before.Auth.IsAbsent(),
		"auth_scope":            !before.AuthScope.IsAbsent(),
		"requires_capabilities": !before.RequiresCapabilities.IsAbsent(),
		"content_hash":          !before.ContentHash.IsAbsent(),
		"validated":             !before.Validated.IsAbsent(),
	}
	var out []string
	for _, name := range uncompared {
		if declared[name] && written(name) {
			out = append(out, name)
		}
	}
	return out
}
