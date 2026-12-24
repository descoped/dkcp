package federated

import (
	"fmt"
	"slices"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/federation"
	"github.com/descoped/dkcp/manifest"
)

// Floor is what a governing manifest requires of the attestation for the
// restricted units of a manifest that it governs (C21, SPEC.md:4798-4803).
type Floor struct {
	RequireAttestation bool
	TrustedProviders   []string
	AttestationURL     string
	AttestationJWKS    string
	// Weaker says what the governed manifest lacks, in words of dkcp and
	// without text of a manifest. It is "" when that manifest meets the floor.
	Weaker string
}

// FloorOf returns the floor that governing puts on governed, or nil when it
// passes no requirement on (propagate_to_governed).
//
// trusted_providers and attestation_url with its attestation_jwks are two ways
// to satisfy the requirement, and "either is sufficient" (SPEC.md:351). So the
// governed manifest is weaker when it does not require attestation, when it
// names no way and the governing one does, or when it names a way that is not
// one of the governing manifest: a provider that is not in its list, another
// endpoint, or other keys for the same endpoint. To name one of two ways, or
// fewer providers, is no less.
//
// What cannot be read in governing is the strictest reading, and in governed it
// is not declared (finding FD36). So a floor only adds a requirement, and the
// signature of governing is not asked for.
func FloorOf(governing, governed *manifest.Manifest) *Floor {
	block := governing.Trust.Value().AgentRequirements
	want := block.Value()
	unreadable := governing.Trust.IsInvalid() || block.IsInvalid()
	binds := func(o manifest.Opt[bool]) bool { return unreadable || o.IsInvalid() || o.Or(false) }
	names := !want.TrustedProviders.IsAbsent() || !want.AttestationURL.IsAbsent()
	if !binds(want.PropagateToGoverned) || !binds(want.RequireAttestation) && !names {
		return nil
	}
	f := &Floor{
		RequireAttestation: binds(want.RequireAttestation),
		TrustedProviders:   want.TrustedProviders.Value(),
		AttestationURL:     want.AttestationURL.Or(""),
		AttestationJWKS:    want.AttestationJWKS.Or(""),
	}
	have := governed.Trust.Value().AgentRequirements.Value()
	providers, url := have.TrustedProviders.Value(), have.AttestationURL.Or("")
	// A list whose every entry was unreadable declares nothing; one that is
	// written empty accepts nobody.
	listed := have.TrustedProviders.IsSet() && (len(providers) > 0 || have.TrustedProviders.Dropped() == 0)
	is := func(want manifest.Opt[string], text string) bool { return !want.IsInvalid() && want.Or("") == text }
	switch {
	case unreadable:
		f.Weaker = "what the governing manifest requires cannot be read, so nothing shows that it is met"
	case f.RequireAttestation && have.RequireAttestation.IsInvalid():
		// dkcp mcp reads it as required, but another consumer may not.
		f.Weaker = "its require_attestation cannot be read, so nothing shows that it requires attestation"
	case f.RequireAttestation && !have.RequireAttestation.Or(false):
		f.Weaker = "it does not require attestation"
	case !names:
	case !listed && url == "":
		f.Weaker = "it names neither trusted_providers nor an attestation_url, and the governing manifest does"
	case slices.ContainsFunc(providers, func(p string) bool { return !slices.Contains(f.TrustedProviders, p) }):
		f.Weaker = "it trusts a provider that the governing manifest does not list"
	case url != "" && !is(want.AttestationURL, url):
		f.Weaker = "it names an attestation_url that the governing manifest does not"
	case url != "" && !is(want.AttestationJWKS, have.AttestationJWKS.Or("")):
		f.Weaker = "it verifies the answers of the attestation_url with other keys than the governing manifest (attestation_jwks)"
	}
	return f
}

// WeakerThanFloor is the text of the warning diag.GovernedAttestationWeaker
// about the entry at index i, or "" when there is nothing to warn of. primary
// is what the command calls the first manifest.
//
// The declared manifest governs the one that declares it (SPEC.md:774), under
// governs and under a relationship that cannot be read (finding FD13). An entry
// whose manifest another entry was given has the floor all the same. One
// that is not used, as its signature or its validation refuses it, has none.
func (r *Resolution) WeakerThanFloor(i int, primary string) string {
	s := &r.Sources[i]
	holder, resolved := r.Holder(i)
	if !s.Entry.Relation.MayGovern() || !resolved {
		return ""
	}
	governed, name := r.primary, primary
	if s.Parent != federation.PrimaryIndex {
		governed, name = r.Sources[s.Parent].Manifest, quoted(&r.Sources[s.Parent])
	}
	governing := r.primary
	if holder != federation.PrimaryIndex {
		if !r.Sources[holder].Usable() {
			return ""
		}
		governing = r.Sources[holder].Manifest
	}
	if governing == governed {
		return ""
	}
	floor := FloorOf(governing, governed)
	if floor == nil || floor.Weaker == "" {
		return ""
	}
	how := "governs"
	if !s.Entry.Relation.Governs() {
		how = "has a relationship that is not known, which counts as governs, to"
	}
	return fmt.Sprintf("the manifest declared as %s %s %s and passes its attestation requirements on (propagate_to_governed), and %s declares weaker ones: %s",
		quoted(s), how, name, name, floor.Weaker)
}

func quoted(s *Source) string { return "'" + diag.Clip(s.Entry.ID, diag.MaxValueLength) + "'" }
