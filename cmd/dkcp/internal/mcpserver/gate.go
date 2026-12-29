package mcpserver

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/codes"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/trust"
)

// Path names one way a unit can reach a client. Every path asks the gate.
// The gate table test has one probe per path, so a new path without a probe
// fails the test.
type Path int

// The paths of the server.
const (
	// PathResourceList is resources/list.
	PathResourceList Path = iota
	// PathResourceRead is resources/read of a unit.
	PathResourceRead
	// PathManifestIndex is resources/read of the manifest index.
	PathManifestIndex
	// PathSearch is the tool search_knowledge.
	PathSearch
	// PathGetUnit is the tool get_unit.
	PathGetUnit

	pathCount
)

// Paths returns every path of the server.
func Paths() []Path {
	paths := make([]Path, 0, pathCount)
	for p := Path(0); p < pathCount; p++ {
		paths = append(paths, p)
	}
	return paths
}

// String returns the name of the path as the gate table prints it.
func (p Path) String() string {
	switch p {
	case PathResourceList:
		return "resource_list"
	case PathResourceRead:
		return "resource_read"
	case PathManifestIndex:
		return "manifest_index"
	case PathSearch:
		return "search_knowledge"
	case PathGetUnit:
		return "get_unit"
	default:
		return fmt.Sprintf("path(%d)", int(p))
	}
}

// Credential is what a credential check decides on.
type Credential struct {
	// Presented is the attestation argument of the tool call. It is empty on
	// a path that has no such argument, such as a resource read.
	Presented string
	// Requirements is trust.agent_requirements of the unit's manifest, or nil.
	Requirements *Attestation
	// Unit names the restricted unit.
	Unit UnitRef
}

// CredentialCheck decides whether a client may read an access: restricted
// unit. It is a protocol step of SPEC.md §16.5 C20, not access control: the
// server cannot verify who the client is. Real access control is transport
// authentication (finding T8).
type CredentialCheck func(ctx context.Context, c Credential) bool

// CredentialPresented is the check C20 describes: it accepts any credential
// that is not empty and verifies nothing.
func CredentialPresented(_ context.Context, c Credential) bool { return c.Presented != "" }

// Refusal says why the server does not serve something.
type Refusal struct {
	// Code is one of the Code constants.
	Code string
	// Message is for people. It never contains unit content.
	Message string
	// Data is added to the error the client sees, for example the declared
	// attestation requirements. It may be nil.
	Data map[string]any
}

// Warning accompanies a result.
type Warning struct {
	// Code is one of the Warn constants, or a refusal code used as a warning.
	Code string `json:"code"`
	// Message is for people.
	Message string `json:"message"`
	// UnitID names the unit the warning is about, when there is one. A
	// warning of the query engine can be about several: this is the first.
	UnitID string `json:"unit_id,omitempty"`
	// Field is the field the warning is about, when there is one.
	Field string `json:"field,omitempty"`
	// SourceManifest is the id of the federation source the warning is about;
	// it is left out for the primary manifest.
	SourceManifest string `json:"source_manifest,omitempty"`
}

// window is a closed interval of time that a validity window is compared
// with: a whole UTC day for a date, one instant for a datetime.
type window struct{ start, end time.Time }

// dayWindow returns the UTC day that contains t.
func dayWindow(t time.Time) window {
	t = t.UTC()
	start := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return window{start: start, end: start.AddDate(0, 0, 1).Add(-time.Nanosecond)}
}

// equal reports whether two windows cover the same time.
func (w window) equal(o window) bool { return w.start.Equal(o.start) && w.end.Equal(o.end) }

// activeIn reports whether the validity window and w overlap. A nil window
// always holds; an invalid one never does. A bound that is declared and has
// no instant is read as invalid, and a window that ends before it starts
// holds for no time at all, so it does not overlap a day that contains both
// ends.
func (t *Temporal) activeIn(w window) bool {
	if t == nil {
		return true
	}
	if t.Invalid ||
		(t.ValidFrom != "" && t.NotBefore.IsZero() && !startsAtZeroTime(t.ValidFrom)) ||
		(t.ValidUntil != "" && t.NotAfter.IsZero()) ||
		(!t.NotBefore.IsZero() && !t.NotAfter.IsZero() && t.NotAfter.Before(t.NotBefore)) {
		return false
	}
	if !t.NotBefore.IsZero() && t.NotBefore.After(w.end) {
		return false
	}
	if !t.NotAfter.IsZero() && t.NotAfter.Before(w.start) {
		return false
	}
	return true
}

// startsAtZeroTime reports whether the text is a bound whose first instant is
// the zero time.Time: 0001-01-01 is a date like any other.
func startsAtZeroTime(text string) bool {
	b, err := temporal.ParseBound(text)
	return err == nil && b.First().IsZero()
}

// sensitivityRank orders the sensitivity levels of SPEC.md §4.12. ok is
// false for an undeclared or unknown value.
func sensitivityRank(s string) (rank int, ok bool) {
	switch s {
	case "public":
		return 0, true
	case "internal":
		return 1, true
	case "confidential":
		return 2, true
	case "restricted":
		return 3, true
	default:
		return 0, false
	}
}

// entry is one unit as the server holds it.
type entry struct {
	ref    UnitRef
	unit   Unit
	source *source
	uri    string
}

// trustTier is the tier of the manifest the unit comes from: the one value
// that every path reports. The tier of an included unit is the one the catalog
// gives it, and never above that of the manifest that includes it.
func (e *entry) trustTier() string {
	tier := tierWord(e.source.manifest.Trust.Tier)
	if in := e.unit.Included; in != nil && tierRank(in.Tier) < tierRank(tier) {
		return tierWord(in.Tier)
	}
	return tier
}

// includedFrom and includeIntegrity are what every path shows of the origin
// of an included unit. Both are empty for a unit that the served manifest
// declares itself.
func (e *entry) includedFrom() string {
	if e.unit.Included == nil {
		return ""
	}
	return e.unit.Included.From
}

func (e *entry) includeIntegrity() string {
	switch {
	case e.unit.Included == nil:
		return ""
	case e.unit.Included.Verified:
		return "verified"
	}
	return "unverified"
}

// ask is what a request brings to the gate.
type ask struct {
	// at is the time the request is evaluated at.
	at window
	// allTemporal is include_all_temporal of a search.
	allTemporal bool
	// includeDeprecated is exclude_deprecated: false of a search.
	includeDeprecated bool
	// credential is the attestation argument, or empty.
	credential string
}

// verdict is the gate's decision on one unit, on one path, for one request.
type verdict struct {
	// hidden means the unit does not exist for this client. Nothing about it
	// is returned on any path.
	hidden bool
	// listed means the unit appears in the listing this path returns.
	listed bool
	// candidate means that a search gives the unit to the query engine. The
	// engine applies the filters of a request itself, because a unit that
	// one of them leaves out can still supersede another unit. So a unit
	// that is only deprecated or outside its own window is a candidate and
	// not listed. A unit of a federation source that is not served is
	// neither: the engine does not know the window of a source.
	candidate bool
	// refusal is why the unit's content is not served, or nil when it may
	// be read. The checks that need the bytes (hash and size) come later,
	// in read.
	refusal *Refusal
	// needsAttestation marks a restricted unit whose content this request
	// would not get.
	needsAttestation bool
	// outsideWindow marks a unit that a search with include_all_temporal
	// returns although it is outside its validity window.
	outsideWindow bool
	// warnings accompany the unit when it is returned.
	warnings []Warning
}

// policy is the operator's configuration as the gate uses it.
type policy struct {
	agentOnly      bool
	hasCeiling     bool
	ceiling        int
	requireTrusted bool
	noDeprecated   bool
	maxBytes       int64
	credential     CredentialCheck
	// approved are the ids of units of the primary manifest, and respected
	// the names of processing restrictions; see Config.
	approved  []string
	respected []string
}

// gate holds the catalog. Nothing else in the package does, so a handler
// can reach a unit only through the methods below, and each of them calls
// decide.
type gate struct {
	catalog Catalog
	policy  policy
	log     *slog.Logger

	primary *Manifest
	// entries is every unit of every manifest, hidden ones too, in load
	// order. The listing paths walk it and ask decide about each.
	entries []*entry
	// claims holds, for each name a client can use, the units that have it, in
	// the order in which they get it (see claimant), and byURI the id behind
	// each resource URI. Only a unit that is not hidden is in them: a hidden
	// unit claims no id, no alias and no URI, so it cannot be found and cannot
	// take a name from a unit that is served.
	claims map[string][]claim
	byURI  map[string]string
	// hiddenIDs holds the ids of hidden units, so that a reference to one
	// (a dependency, a summary unit, a successor) is not shown.
	hiddenIDs map[string]bool
	// federation is the primary manifest's manifests block by id, and
	// ambiguousID the ids that two entries of the block have.
	federation  map[string]*FederationEntry
	ambiguousID map[string]bool
	// sources are the federation sources the catalog gave, by id, and earlier
	// the ids of the entries before each entry that have the same address.
	sources map[string]*source
	earlier map[string][]string
	// hiddenManifests holds the ids of the entries of the manifests block that
	// do not exist for a client (see hidesManifest).
	hiddenManifests map[string]bool
}

// claim is one unit that has a name, as its id or as an alias.
type claim struct {
	e     *entry
	alias bool
}

// manifestRefusal returns why a manifest is not served, or nil. An unknown
// tier is read as failed: a field that grants is read as its most
// restrictive value.
func (p policy) manifestRefusal(m *Manifest) *Refusal {
	switch m.Trust.Tier {
	case TierTrusted:
		return nil
	case TierKnown, TierUnsigned:
		if p.requireTrusted {
			return &Refusal{
				Code:    CodeManifestUntrusted,
				Message: "the trust tier of the manifest is " + m.Trust.Tier + "; the server requires trusted",
				Data:    map[string]any{"trust_tier": m.Trust.Tier, "reasons": cleanList(m.Trust.Reasons, maxReasonRunes)},
			}
		}
		return nil
	default:
		return &Refusal{
			Code:    CodeManifestRefused,
			Message: "the trust tier of the manifest is failed; none of its units is served",
			Data:    map[string]any{"trust_tier": TierFailed, "reasons": cleanList(m.Trust.Reasons, maxReasonRunes)},
		}
	}
}

// sourceActive reports whether the federation source a manifest was loaded
// from is servable in w: inside its own window and not superseded by a
// source that is inside its window (C18). The primary manifest has no
// window. An id that two entries of the manifests block have names no one
// window, so it is never active, and what it supersedes or succeeds is read
// the restrictive way.
func (g *gate) sourceActive(manifestID string, w window) bool {
	if g.ambiguousID[manifestID] {
		return false
	}
	src := g.federation[manifestID]
	if src == nil || src.Temporal == nil {
		return true
	}
	if !src.Temporal.activeIn(w) {
		return false
	}
	if next := src.Temporal.SupersededBy; next != "" && next != manifestID {
		if succ, ok := g.federation[next]; ok && (g.ambiguousID[next] || succ.Temporal.activeIn(w)) {
			return false
		}
	}
	return true
}

// held reports whether an earlier entry of the manifests block has the same
// address and is active for the request. The manifest is then that entry's, and
// this source adds nothing: a url is resolved once in a session (SPEC.md:940-942).
// It depends on the request, because two entries can name one url for different
// periods (finding FD35).
func (g *gate) held(manifestID string, a ask) bool {
	return slices.ContainsFunc(g.earlier[manifestID], func(id string) bool {
		return a.allTemporal || g.sourceActive(id, a.at)
	})
}

// claimant returns the unit that a name stands for in this request: the first
// one, in load order, whose source is active. So the unit of a manifest that
// has expired does not keep the name from that of its successor. When no source
// is active, the first unit has the name. The primary manifest is always active
// and first, so no other manifest takes a name from it.
func (g *gate) claimant(name string, a ask) claim {
	var first claim
	for _, c := range g.claims[name] {
		id := c.e.ref.Manifest
		if g.held(id, a) {
			continue
		}
		if g.sourceActive(id, a.at) {
			return c
		}
		if first.e == nil {
			first = c
		}
	}
	return first
}

// hidesManifest reports whether an entry of the manifests block does not exist
// for a client, because its id, address and label can name a private project.
// With a sensitivity ceiling an entry is shown only if the ceiling clears at
// least one unit of its manifest. The entry itself has no sensitivity in KCP, so
// a manifest that is not loaded, refused or without units is undeclared, which
// is above any ceiling (rule R3). The answer does not depend on the request.
func (g *gate) hidesManifest(id string) bool {
	if !g.policy.hasCeiling {
		return false
	}
	// The manifest of an entry can be loaded for an earlier one with the same
	// address (see held).
	return !slices.ContainsFunc(append([]string{id}, g.earlier[id]...), func(id string) bool {
		src := g.sources[id]
		return src != nil && src.refusal == nil && slices.ContainsFunc(src.units, func(u Unit) bool { return g.policy.clears(u.Sensitivity) })
	})
}

// clears reports whether the sensitivity ceiling lets a unit be shown. An
// undeclared or unknown sensitivity is above any ceiling (rule R3).
func (p policy) clears(sensitivity string) bool {
	rank, ok := sensitivityRank(sensitivity)
	return !p.hasCeiling || ok && rank <= p.ceiling
}

// entryRefusal is the code of why the manifest of an entry of the manifests
// block is not served, or empty.
func (g *gate) entryRefusal(f *FederationEntry) string {
	if src := g.sources[f.ID]; src != nil {
		if src.refusal != nil {
			return src.refusal.Code
		}
		return ""
	}
	if f.Refusal == "" {
		return ""
	}
	return cmp.Or(g.engineWord(f.Refusal), CodeCatalogInvalid)
}

// governing is an entry of the manifests block whose manifest puts a floor on
// the attestation requirements of the primary manifest.
type governing struct {
	id    string
	floor *Floor
}

// floors returns the floors on the primary manifest for a request (C21, finding
// FD36), in the order of the manifests block. An entry that is not active has
// none, and the manifest of an entry is that of an earlier active one with the
// same address (see held). A manifest that is not served has none either:
// nothing it says is shown, and scopeWarnings tells that it is missing.
func (g *gate) floors(a ask) []governing {
	var out []governing
	active := func(id string) bool { return a.allTemporal || g.sourceActive(id, a.at) }
	for i := range g.primary.Federation {
		f := &g.primary.Federation[i]
		if !f.MayGovern || !active(f.ID) {
			continue
		}
		holder := f.ID
		if first := slices.IndexFunc(g.earlier[f.ID], active); first >= 0 {
			holder = g.earlier[f.ID][first]
		}
		if src := g.sources[holder]; src != nil && src.refusal == nil && src.manifest.Floor != nil {
			out = append(out, governing{id: f.ID, floor: src.manifest.Floor})
		}
	}
	return out
}

// floorWarnings says that the primary manifest asks for less attestation than a
// manifest that governs it. It does not identify a hidden manifest.
func (g *gate) floorWarnings(a ask) []Warning {
	var out []Warning
	for _, by := range g.floors(a) {
		if by.floor.Weaker == "" {
			continue
		}
		w := Warning{Code: string(diag.GovernedAttestationWeaker), Field: "manifests", SourceManifest: by.id,
			Message: "the manifest in source_manifest governs the served manifest, which declares weaker attestation requirements: " + by.floor.Weaker}
		if g.hiddenManifests[by.id] {
			w.SourceManifest = ""
			w.Message = "a federated manifest governs the served manifest, which declares weaker attestation requirements"
		}
		out = append(out, w)
	}
	return out
}

// sourceWarnings are what every answer says about the declared manifests at its
// date.
func (g *gate) sourceWarnings(a ask) []Warning {
	return append(g.scopeWarnings(a), g.floorWarnings(a)...)
}

// scopeWarnings says that an answer lacks the units of a declared manifest that
// should take part and does not: federation_scope_local when none takes part,
// and otherwise federation_scope_partial (SPEC.md §15.8, finding FD30). An entry
// that is not active is not reported, "identical to a sub-manifest with no
// matching units" (SPEC.md §3.6), and neither is a source whose units are all
// hidden.
func (g *gate) scopeWarnings(a ask) []Warning {
	missing, served, listed := false, false, true
	for i := range g.primary.Federation {
		f := &g.primary.Federation[i]
		if !a.allTemporal && !g.sourceActive(f.ID, a.at) || g.held(f.ID, a) {
			continue
		}
		if g.entryRefusal(f) != "" {
			missing, listed = true, listed && !g.hiddenManifests[f.ID]
		} else if g.sources[f.ID] != nil {
			served = true
		}
	}
	if !missing {
		return nil
	}
	w := Warning{Code: string(diag.FederationScopePartial), Field: "manifests",
		Message: "the response does not include the units of one or more federated manifests"}
	if !served {
		w.Code = string(diag.FederationScopeLocal)
		w.Message = "the response includes only units of the served manifest, because none of its federated manifests is served"
	}
	if listed {
		w.Message += "; list_manifests returns the reason for each"
	}
	return []Warning{w}
}

// hiddenByPolicy reports whether a unit does not exist for any client of
// this server. It is the first four rules of the gate. They depend only on
// the unit, its manifest and the operator's configuration: never on the
// request and never on the clock. That is what lets the server apply them
// once, when it is built, to decide which units get an id, an alias and a
// resource URI at all. A rule that depends on time or on the request
// belongs in decide, after the call to this function.
func (g *gate) hiddenByPolicy(e *entry) bool {
	u := &e.unit
	// 1. A refused manifest serves nothing.
	if e.source.refusal != nil {
		return true
	}
	// 2. Audience: with agent-only, a unit not written for agents does not
	// exist for the client.
	if g.policy.agentOnly && !slices.Contains(u.Audience, "agent") {
		return true
	}
	// 3. Sensitivity ceiling.
	if !g.policy.clears(u.Sensitivity) {
		return true
	}
	// 4. Deprecated: when the server does not serve deprecated units they
	// do not exist for the client.
	return (u.Deprecated || u.Withdrawn) && g.policy.noDeprecated
}

// decide is the gate. Every path that returns a unit, or says that one
// exists, calls it; it and hiddenByPolicy are the only places where the
// rules are written.
//
// The order is fixed: the rules that hide come first, so that a rule that
// refuses with a reason can never confirm that a hidden unit exists.
func (g *gate) decide(ctx context.Context, p Path, e *entry, a ask) verdict {
	u := &e.unit

	// 1 to 4. The rules that hide.
	if g.hiddenByPolicy(e) {
		return verdict{hidden: true}
	}

	// 4, continued. One name stands for one unit at a time, and Read is asked
	// by name: a unit whose id stands for another one does not exist for this
	// request, and neither does one whose manifest another entry has.
	if g.held(e.ref.Manifest, a) || g.claimant(u.ID, a).e != e {
		return verdict{hidden: true}
	}

	// 4, continued. A deprecated unit that is served is left out of a
	// search unless the search asks for it, and every path marks it.
	v := verdict{listed: true, candidate: true}
	if u.Deprecated {
		if p == PathSearch && !a.includeDeprecated {
			v.listed = false
		}
		v.warnings = append(v.warnings, Warning{
			Code: CodeUnitDeprecated, Message: "the unit is deprecated", UnitID: u.ID,
		})
	} else if u.Withdrawn {
		// The filter exclude_deprecated names the field deprecated alone
		// (SPEC.md:4080), so the unit is a result and says so (finding RD27).
		v.warnings = append(v.warnings, Warning{
			Code: CodeUnitDeprecated, Message: "the unit describes something deprecated (discovery.verification_status); do not use it for live operation", UnitID: u.ID,
		})
	}

	// Trust passes from no manifest to another (SPEC.md §16.4), so every
	// result names the tier of the unit's own manifest. When that tier is
	// below the primary manifest's, a warning says so too: a client that
	// looks only at the tier of the served manifest would read more into the
	// unit than its publisher proved.
	if own := e.trustTier(); tierRank(own) < tierRank(g.primary.Trust.Tier) {
		v.warnings = append(v.warnings, Warning{
			Code: WarnSourceTrustLower,
			Message: "the unit is from another manifest with the lower trust tier " + own +
				"; the tier of the served manifest is " + tierWord(g.primary.Trust.Tier),
			UnitID: u.ID,
		})
	}

	// 5. Validity: the federation source first, then the unit (C18).
	sourceActive := g.sourceActive(e.ref.Manifest, a.at)
	if !sourceActive || !u.Temporal.activeIn(a.at) {
		if p == PathSearch && a.allTemporal {
			v.outsideWindow = true
			v.warnings = append(v.warnings, Warning{
				Code:    WarnTemporalFilterBypassed,
				Message: "the unit is outside its validity window; its content is not served",
				UnitID:  u.ID,
			})
		} else {
			v.listed, v.candidate = false, sourceActive
		}
		v.refuse(CodeTemporallyUnavailable, "the unit is outside its validity window", nil)
	}

	// 6. Kind: some kinds are pointers, not content.
	if !servableKind(u.Kind) {
		v.refuse(CodeKindNotServable, "the server does not serve the content of units of this kind", nil)
	}

	// 6, continued. What a unit of an included manifest may not do (SPEC.md
	// §3.11, C17). The catalog refuses the read as well; here the refusal is
	// known before one, so a search result names it.
	if in := u.Included; in != nil && in.Refusal != "" {
		r := codedRefusal(in.Refusal)
		v.refuse(r.Code, r.Message, nil)
	}

	// 7. What the author says against an agent that loads the content.
	if r := g.policy.loadRefusal(e); r != nil {
		v.refuse(r.Code, r.Message, r.Data)
	}
	if names := e.unit.Load.Restrictions; len(names) > 0 {
		v.warnings = append(v.warnings, Warning{Code: WarnRestrictionsApply, Message: "the manifest restricts the processing of the unit content: " + restrictionsText(names), UnitID: u.ID})
	}

	// 8. Restricted access. An unknown access value is read as restricted.
	if isRestricted(u.Access) {
		req := e.source.manifest.Attestation
		switch {
		case g.policy.credential == nil:
			v.needsAttestation = true
			v.refuse(CodeRestrictedNotServed,
				"the unit has access: restricted, and the server does not accept attestation", nil)
		case !g.policy.credential(ctx, Credential{Presented: a.credential, Requirements: req, Unit: e.ref}):
			v.needsAttestation = true
			v.refuse(CodeAttestationRequired,
				"the unit has access: restricted; call get_unit with a non-empty attestation argument. "+
					"The server does not verify the value: "+
					"this is a protocol step, not access control",
				g.requirements(e, a))
		default:
			v.warnings = append(v.warnings, Warning{
				Code: WarnAttestationNotVerified,
				Message: "the unit has access: restricted; the attestation argument was accepted without verification. " +
					"This is a protocol step, not access control",
				UnitID: u.ID,
			})
		}
	}

	// 9. What the catalog refuses at every request. It comes last: what the
	// author says about the unit is the better reason.
	if u.Refusal != "" {
		r := codedRefusal(u.Refusal)
		v.refuse(r.Code, r.Message, nil)
	}
	return v
}

// loadRefusal is why the author's own limits keep the content of a unit from
// a client, or nil. The rule is manifest.LoadLimits, which the trusted render
// applies too. It depends on the unit and the operator's configuration only,
// never on the request or the clock, and holds at every trust tier.
func (p policy) loadRefusal(e *entry) *Refusal {
	approved := e.ref.Manifest == "" && slices.Contains(p.approved, e.ref.Unit)
	refusals := e.unit.Load.Refusals(approved, p.respected)
	if len(refusals) == 0 {
		return nil
	}
	r := codedRefusal(string(refusals[0]))
	if refusals[0] == diag.UnitRestrictionNotCleared {
		r.Data = map[string]any{"restrictions": cleanList(e.unit.Load.Uncleared(p.respected), maxReasonRunes)}
	}
	return r
}

// restrictionsText names restrictions in the words of the server: those that
// the specification defines. Any other name is text of the publisher, and
// only the data of a refusal carries it, for the operator who has to give it
// to the server as it is written.
func restrictionsText(names []string) string {
	var known []string
	for _, name := range names {
		if manifest.IsRestriction(name) {
			known = append(known, name)
		}
	}
	if len(known) < len(names) {
		known = append(known, "a restriction that the specification does not define")
	}
	return strings.Join(known, ", ")
}

// refuse records the first reason the content is not served.
func (v *verdict) refuse(code, message string, data map[string]any) {
	if v.refusal == nil {
		v.refusal = &Refusal{Code: code, Message: message, Data: data}
	}
}

// servableKind reports whether a unit of this kind has content to serve.
// skill, service, executable and every unknown kind are pointers.
func servableKind(kind string) bool {
	switch kind {
	case "", "knowledge", "schema", "policy", "playbook":
		return true
	default:
		return false
	}
}

// isRestricted reports whether the access value needs a credential check.
func isRestricted(access string) bool {
	switch access {
	case "", "public", "authenticated":
		return false
	default:
		return true
	}
}

// attestationData is the declared requirement as the client sees it.
func attestationData(a *Attestation) map[string]any {
	data := map[string]any{"require_attestation": true}
	if a == nil {
		return data
	}
	if len(a.TrustedProviders) > 0 {
		data["trusted_providers"] = a.TrustedProviders
	}
	if a.AttestationURL != "" {
		data["attestation_url"] = a.AttestationURL
	}
	if a.AttestationJWKS != "" {
		data["attestation_jwks"] = a.AttestationJWKS
	}
	return data
}

// requirements is the data of the refusal of a restricted unit: what its own
// manifest requires and, for a unit of the primary manifest, what the manifests
// that govern it require.
func (g *gate) requirements(e *entry, a ask) map[string]any {
	data := map[string]any{"agent_requirements": attestationData(e.source.manifest.Attestation)}
	if e.ref.Manifest != "" {
		return data
	}
	var by []map[string]any
	for _, f := range g.floors(a) {
		required := attestationData(&f.floor.Attestation)
		if !g.hiddenManifests[f.id] {
			required["source_manifest"] = f.id
		}
		by = append(by, required)
	}
	if by != nil {
		data["governing_requirements"] = by
	}
	return data
}

// listed is a unit that passed the gate on a listing path.
type listed struct {
	e *entry
	v verdict
}

// list returns the units the path may show for this request, in catalog
// order.
func (g *gate) list(ctx context.Context, p Path, a ask) []listed {
	out := make([]listed, 0, len(g.entries))
	for _, e := range g.entries {
		if v := g.decide(ctx, p, e, a); !v.hidden && v.listed {
			out = append(out, listed{e: e, v: v})
		}
	}
	return out
}

// listedURI returns the unit that a resource URI stands for in the resource
// list now, or nil. shared says that another unit has the URI at another time.
func (g *gate) listedURI(ctx context.Context, uri string, a ask) (e *entry, shared bool) {
	id := g.byURI[uri]
	if e = g.claimant(id, a).e; e == nil {
		return nil, false
	}
	if v := g.decide(ctx, PathResourceList, e, a); v.hidden || !v.listed || e.uri != uri {
		return nil, false
	}
	return e, len(g.claims[id]) > 1
}

// names reports whether an id may be shown as a reference: a dependency, a
// summary unit, a successor, an end of a relationship. An id that only a
// hidden unit has is not shown. An id that names no unit at all is kept,
// since it says nothing about a unit.
//
// The answer does not depend on the request or on the clock. The resource
// descriptions are built once, when the server starts, and rely on that.
func (g *gate) names(id string) bool {
	if slices.ContainsFunc(g.claims[id], func(c claim) bool { return !c.alias }) {
		return true
	}
	return !g.hiddenIDs[id]
}

// served is the content of a unit that passed every gate.
type served struct {
	e *entry
	// alias is the alias the client asked for, when it did not use the id.
	alias string
	data  []byte
	mime  string
	// digest is the hash of data: in the declared algorithm when the unit
	// declares a hash, else SHA-256.
	digest Hash
	// verified is true when the unit declares a hash and data matches it.
	verified bool
	warnings []Warning
}

// notFound is the one answer for an unknown unit and for a hidden one.
func notFound() *Refusal {
	return &Refusal{Code: CodeUnitNotFound, Message: "no unit with this id"}
}

// lookup finds the unit that a name stands for in this request. alias is set
// when the name is an alias of the unit.
func (g *gate) lookup(name string, a ask) (e *entry, alias string) {
	c := g.claimant(name, a)
	if c.alias {
		alias = name
	}
	return c.e, alias
}

// readByID serves get_unit: the content of the unit with this id or alias.
func (g *gate) readByID(ctx context.Context, id string, a ask) (*served, *Refusal, error) {
	e, alias := g.lookup(id, a)
	return g.read(ctx, PathGetUnit, e, alias, a)
}

// contentRefusal is the code of why get_unit, asked for the id of e with a,
// does not give the content of e, or "".
func (g *gate) contentRefusal(ctx context.Context, e *entry, a ask) string {
	switch now, _ := g.lookup(e.unit.ID, a); now {
	case e:
	case nil:
		return CodeUnitNotFound
	default:
		// The id is that of another manifest's unit at the date of a.
		return CodeTemporallyUnavailable
	}
	switch v := g.decide(ctx, PathGetUnit, e, a); {
	case v.hidden:
		return CodeUnitNotFound
	case v.refusal != nil:
		return v.refusal.Code
	}
	return ""
}

// readByURI serves resources/read of a unit.
func (g *gate) readByURI(ctx context.Context, uri string, a ask) (*served, *Refusal, error) {
	e, alias := g.lookup(g.byURI[uri], a)
	if alias != "" {
		// The unit whose id this is does not have the name now.
		return nil, notFound(), nil
	}
	return g.read(ctx, PathResourceRead, e, "", a)
}

// read is the only caller of Catalog.Read. It asks decide first, then
// checks what can only be checked on the bytes: the size and the hash.
// The error is non-nil only when the request was cancelled.
func (g *gate) read(ctx context.Context, p Path, e *entry, alias string, a ask) (*served, *Refusal, error) {
	if e == nil {
		return nil, notFound(), nil
	}
	v := g.decide(ctx, p, e, a)
	if v.hidden {
		return nil, notFound(), nil
	}
	if v.refusal != nil {
		return nil, v.refusal, nil
	}

	limit := g.policy.maxBytes
	content, err := g.catalog.Read(ctx, e.ref, limit)
	switch {
	case err == nil:
	case ctx.Err() != nil:
		return nil, nil, ctx.Err()
	case errors.Is(err, ErrTooLarge):
		return nil, tooLarge(limit), nil
	case errors.Is(err, ErrOutsideRoot):
		return nil, &Refusal{Code: CodePathOutsideRoot, Message: "the unit path is outside the manifest directory"}, nil
	default:
		// The error text may hold a file system path; it stays in the log.
		g.log.Warn("unit content unavailable", "unit", logged(e.ref.Unit), "manifest", logged(e.ref.Manifest), "error", logged(err.Error()))
		return nil, readRefusal(err), nil
	}
	if int64(len(content.Data)) > limit {
		return nil, tooLarge(limit), nil
	}
	// The bytes are copied before they are hashed: what is served is then
	// what was hashed, also when the catalog writes to its buffer again.
	data := bytes.Clone(content.Data)

	digest, verified, refusal := verifyHash(e.unit.Hash, data)
	if refusal != nil {
		return nil, refusal, nil
	}
	return &served{
		e:        e,
		alias:    alias,
		data:     data,
		mime:     mimeOf(e.unit),
		digest:   digest,
		verified: verified,
		warnings: v.warnings,
	}, nil, nil
}

func tooLarge(limit int64) *Refusal {
	return &Refusal{
		Code:    CodeContentTooLarge,
		Message: fmt.Sprintf("the unit content exceeds the limit of %d bytes", limit),
		Data:    map[string]any{"limit_bytes": limit},
	}
}

// verifyHash hashes the bytes about to be served and compares them with
// the declared hash (C12). With no declared hash it returns the SHA-256.
func verifyHash(declared *Hash, data []byte) (digest Hash, verified bool, refusal *Refusal) {
	if declared == nil {
		sum := sha256.Sum256(data)
		return Hash{Algorithm: "sha256", Value: hex.EncodeToString(sum[:])}, false, nil
	}
	var h hash.Hash
	switch declared.Algorithm {
	case "sha256":
		h = sha256.New()
	case "sha384":
		h = sha512.New384()
	case "sha512":
		h = sha512.New()
	default:
		return Hash{}, false, &Refusal{
			Code:    CodeContentHashUnsupported,
			Message: "the algorithm of the declared content_hash is not supported",
		}
	}
	want, err := hex.DecodeString(strings.TrimSpace(declared.Value))
	if err != nil || len(want) != h.Size() {
		return Hash{}, false, &Refusal{
			Code:    CodeContentHashUnsupported,
			Message: "the declared content_hash is not a valid digest of its algorithm",
		}
	}
	h.Write(data)
	got := h.Sum(nil)
	observed := hex.EncodeToString(got)
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return Hash{}, false, &Refusal{
			Code:    CodeContentHashMismatch,
			Message: "the unit content does not match the declared content_hash",
			Data: map[string]any{
				"algorithm": declared.Algorithm,
				"expected":  hex.EncodeToString(want),
				"observed":  observed,
			},
		}
	}
	return Hash{Algorithm: declared.Algorithm, Value: observed}, true, nil
}

// hit is one search result with the unit it names.
type hit struct {
	listed
	result SearchResult
}

// searchOutcome is a search response that passed the gate.
type searchOutcome struct {
	hits          []hit
	excluded      map[string]int // the number of units by code
	loadOrder     []UnitRef
	scoring       string
	budgetInexact bool
	warnings      []Warning
}

// matchReasons are the scoring rules a result may name.
var matchReasons = []string{"trigger", "intent", "id", "path", "alias", "semantic"}

// cautionPrefix starts the caution of SPEC.md §15.3. The not_for entry
// follows it in single quotes.
const cautionPrefix = "not_for match: "

// maxCautionRunes bounds the not_for entry in a caution.
const maxCautionRunes = 200

// maxWordBytes bounds a word of the query engine.
const maxWordBytes = 64

// engineWords are the scorers and every code of dkcp (package codes), those of
// its query engine included. They pass whatever the ids of the hidden units
// are: if a hidden unit with the id "limit" changed how the code limit is
// shown, the change would tell that the unit exists.
var engineWords = func() map[string]bool {
	words := map[string]bool{query.ScorerBaseline: true, query.ScorerGuarded: true}
	for _, e := range codes.All() {
		words[e.Code] = true
	}
	return words
}()

// engineWord returns s when it is a word the engine may put in a response
// on its own: the name of a scorer, an exclusion code or an error code. That
// is one of engineWords, or any other word of lower-case letters, digits,
// "_", "-" and ".", at most maxWordBytes long, that is not the id of a
// hidden unit. Anything else becomes "".
func (g *gate) engineWord(s string) string {
	if engineWords[s] {
		return s
	}
	if s == "" || len(s) > maxWordBytes || g.hiddenIDs[s] {
		return ""
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' && c != '-' && c != '.' {
			return ""
		}
	}
	return s
}

// satisfies reports whether a unit passes the filters of the request that
// the server can check itself: audience, scope and the sensitivity ceiling.
// The engine applies them; a result that does not pass is its mistake.
func (r *SearchRequest) satisfies(u *Unit) bool {
	if r.Audience != "" && !manifest.HasAudience(u.Audience, r.Audience) {
		return false
	}
	if r.Scope != "" && u.Scope != r.Scope {
		return false
	}
	if r.SensitivityMax != "" {
		ceiling, known := sensitivityRank(r.SensitivityMax)
		rank, declared := sensitivityRank(u.Sensitivity)
		return known && declared && rank <= ceiling
	}
	return true
}

// checkResult returns a result with only what the server can vouch for.
// The engine reads whole manifests, hidden units included, so every text it
// returns could name one:
//
//   - MatchReason keeps the known reasons, each once;
//   - MatchedAlias is kept when it is an alias by which a client gets this
//     very unit;
//   - Caution is kept when it quotes an entry of this unit's own not_for;
//   - SubstitutedFor is kept when it names a unit of the same manifest that
//     this search may return.
func (g *gate) checkResult(e *entry, r SearchResult, allowed map[UnitRef]listed, a ask) SearchResult {
	out := SearchResult{Ref: r.Ref, Score: r.Score}
	for _, known := range matchReasons {
		if slices.Contains(r.MatchReason, known) {
			out.MatchReason = append(out.MatchReason, known)
		}
	}
	if found, alias := g.lookup(r.MatchedAlias, a); found == e && alias != "" {
		out.MatchedAlias = alias
	}
	if quoted, ok := strings.CutPrefix(r.Caution, cautionPrefix); ok {
		for _, entry := range e.unit.NotFor {
			if quoted == "'"+entry+"'" {
				out.Caution = cautionPrefix + "'" + clean(entry, maxCautionRunes) + "'"
				break
			}
		}
	}
	if _, ok := allowed[UnitRef{Manifest: r.Ref.Manifest, Unit: r.SubstitutedFor}]; ok {
		out.SubstitutedFor = r.SubstitutedFor
	}
	if out.MatchedAlias != r.MatchedAlias || out.SubstitutedFor != r.SubstitutedFor || (out.Caution == "") != (r.Caution == "") {
		g.log.Error("removed search result text that does not belong to the unit", "unit", logged(r.Ref.Unit))
	}
	return out
}

// search is the only caller of Catalog.Search. It gives the engine every unit
// that decide does not hide as its only candidates, so that the engine
// answers as "dkcp query" does on a manifest without the hidden units
// (finding MC5). It then checks every unit the engine names: a result has to
// be one that decide lists for this request, only candidates are counted as
// excluded, and the load order and the warnings can name candidates only. A
// hidden unit therefore cannot come back, whatever the engine does.
// checkResult and engineWord do the same for the texts in the response.
func (g *gate) search(ctx context.Context, a ask, req SearchRequest) (searchOutcome, error) {
	allowed, candidate := map[UnitRef]listed{}, map[UnitRef]bool{}
	req.Candidates = make([]UnitRef, 0, len(g.entries))
	for _, e := range g.entries {
		v := g.decide(ctx, PathSearch, e, a)
		if v.hidden || !v.candidate {
			continue
		}
		candidate[e.ref] = true
		req.Candidates = append(req.Candidates, e.ref)
		if v.listed {
			allowed[e.ref] = listed{e: e, v: v}
		}
	}

	resp, err := g.catalog.Search(ctx, req)
	if err != nil {
		return searchOutcome{}, err
	}

	out := searchOutcome{scoring: g.engineWord(resp.Scoring), budgetInexact: resp.BudgetInexact}
	seen := make(map[UnitRef]bool, len(allowed))
	for _, r := range resp.Results {
		c, ok := allowed[r.Ref]
		if !ok || seen[r.Ref] || !req.satisfies(&c.e.unit) {
			g.log.Error("dropped an unexpected or duplicate unit from the search results", "unit", logged(r.Ref.Unit))
			continue
		}
		seen[r.Ref] = true
		out.hits = append(out.hits, hit{listed: c, result: g.checkResult(c.e, r, allowed, a)})
	}
	// Each unit is counted once and is in the load order once, so the answer is
	// bounded by the number of candidates and not by the engine.
	excluded := map[UnitRef]bool{}
	out.excluded = map[string]int{}
	for _, x := range resp.Excluded {
		if candidate[x.Ref] && !excluded[x.Ref] {
			excluded[x.Ref] = true
			out.excluded[cmp.Or(g.engineWord(x.Code), CodeExcluded)]++
		}
	}
	ordered := map[UnitRef]bool{}
	for _, ref := range resp.LoadOrder {
		if seen[ref] && !ordered[ref] {
			ordered[ref] = true
			out.loadOrder = append(out.loadOrder, ref)
		}
	}
	out.warnings = append(g.checkWarnings(resp.Warnings, func(ref UnitRef) bool { return candidate[ref] }), g.sourceWarnings(a)...)
	return out, nil
}

// warningFields are the fields a warning can name. Any other text is left out,
// because a field name that the catalog makes up could name a hidden unit.
var warningFields = map[string]bool{
	"depends_on": true, "deprecated": true, "hints.token_estimate": true, "kind": true,
	"manifests": true, "not_for": true, "not_for_strict": true, "scope": true, "temporal": true, "temporal.superseded_by": true,
}

// checkWarnings returns the warnings of the catalog as the client sees them,
// each once: the code, and the meaning of the code as the message. The text of
// the catalog goes to the log. A warning about a unit that is not shown is
// dropped as a whole, because the code alone would tell of the unit.
func (g *gate) checkWarnings(warnings []CatalogWarning, shown func(UnitRef) bool) []Warning {
	var out []Warning
	seen := map[Warning]bool{}
	for _, w := range warnings {
		code := g.engineWord(w.Code)
		if code == "" || w.Ref.Unit != "" && !shown(w.Ref) {
			g.log.Error("dropped a catalog warning that must not be sent to clients", "code", logged(w.Code), "unit", logged(w.Ref.Unit), "message", logged(w.Message))
			continue
		}
		v := Warning{Code: code, Message: meaning(code), UnitID: w.Ref.Unit, SourceManifest: w.Ref.Manifest}
		if warningFields[w.Field] {
			v.Field = w.Field
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
			g.log.Info("catalog warning", "code", code, "unit", logged(w.Ref.Unit), "message", logged(w.Message))
		}
	}
	return out
}

// manifestWarnings returns the warnings of a manifest that is served.
func (g *gate) manifestWarnings(m *Manifest) []Warning {
	ws := slices.Clone(m.Warnings)
	for i := range ws {
		// They are about the manifest and never about a unit.
		ws[i].Ref = UnitRef{Manifest: m.ID}
	}
	return g.checkWarnings(ws, nil)
}

// meaning is what dkcp explain prints for a code.
func meaning(code string) string {
	if entries := codes.Lookup(code); len(entries) > 0 {
		return entries[0].Text
	}
	return "there is no description for this code"
}

// readMessages words the refusals of a read that a client meets. A code that
// is not here has a general message.
var readMessages = map[string]string{
	integrity.CodeMismatch:                 "the unit content does not match the declared content_hash",
	integrity.CodeAlgorithmUnsupported:     "the algorithm of the declared content_hash is not supported",
	integrity.CodeValueMalformed:           "the declared content_hash cannot be parsed",
	integrity.CodeNotFound:                 "the file of the unit does not exist",
	integrity.CodeNotRegular:               "the unit path is not a regular file",
	trust.CodeUnitPathMissing:              "the unit has no valid path",
	trust.CodeKindNeverServed:              "units of the kinds service and executable have no servable content",
	trust.CodeKindUnknown:                  "the kind of the unit is unknown; its content is not served",
	trust.CodeKindRequiresGrant:            "a skill or playbook is served only if it declares load_eligible: true",
	trust.CodeGrantWithoutActionScope:      "the unit declares load_eligible without an action_scope; its content is not served",
	trust.CodeGrantRequiresTrusted:         "a skill or playbook is served only from a manifest with the trust tier trusted",
	trust.CodeUnitNamesManifest:            "the unit path refers to a manifest or a signature envelope, which is not served",
	CodeFileOfPrimary:                      "the file belongs to a unit of the served manifest, whose access rules apply; request that unit",
	string(diag.UnitHashRequired):          "the unit is from the local mirror of a federated manifest and declares no content_hash, so its content cannot be verified",
	string(diag.UnitReadDenied):            "the manifest denies read access to the unit content",
	string(diag.UnitApprovalRequired):      "the unit content requires human approval, and the server operator has not declared an approval",
	string(diag.UnitRestrictionNotCleared): "the manifest restricts the processing of the unit content, and the server operator has not declared compliance with the restrictions",
	string(diag.UnitIncludeGrant):          "the unit is a skill or playbook of an included manifest, where load_eligible has no effect; its content is not served",
	string(diag.UnitIncludeUnverified):     "the unit is from an included manifest that is not verified by a manifest_hash; its content is not served",
}

// readRefusal is the refusal for an error of Catalog.Read. The code of an
// *Error reaches the client when it is one of dkcp's codes; no other word does
// and no text of the error does.
func readRefusal(err error) *Refusal {
	var coded *Error
	if !errors.As(err, &coded) || coded == nil {
		return codedRefusal("")
	}
	return codedRefusal(coded.Code)
}

// codedRefusal is the refusal of a unit's content with a code of the catalog,
// or content_unavailable when the word is not one of dkcp's codes.
func codedRefusal(code string) *Refusal {
	r := &Refusal{Code: CodeContentUnavailable, Message: "the unit content cannot be read"}
	if len(codes.Lookup(code)) == 0 {
		return r
	}
	r.Code = code
	if text := readMessages[code]; text != "" {
		r.Message = text
	}
	return r
}
