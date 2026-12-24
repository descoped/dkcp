package trust

import (
	"context"
	"os"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
)

// Included is what a composition says about a unit that an included manifest declares (SPEC.md §3.11). The compose
// package finds it; this package does not read a composition.
type Included struct {
	// Verified says that every include entry the unit passed through has a manifest_hash, and that each of those
	// manifests has it. An include without a hash is not verified.
	Verified bool
	// Path is the path of the unit as written, relative to the directory of the manifest that wrote it. The path of
	// a composed unit is relative to the composing manifest and is not used.
	Path string
}

// IncludeReasons returns the codes of every reason why a unit of an included manifest is not load-eligible, whatever
// its content is and whatever the tier of the composing manifest. It is empty for a unit that the tier of the
// composing manifest covers as it covers the manifest's own units. It is the one place where the rule for an included
// unit is written: the trusted render and [Decision.ForIncluded] both use it.
//
//   - A kind that is never served is not served from an include either.
//   - An eligibility grant counts only as the statement of the manifest that the consumer trusts, so the grant of an
//     included skill or playbook does not count, and trust in the composing manifest is not trust in the statement of
//     another one (RFC-0022 §2.2, no transitive trust).
//   - The signature of the composing manifest covers the bytes of an included one only through the manifest_hash of
//     the include entry (SPEC.md:1275-1282, C17).
func IncludeReasons(u *manifest.Unit, verified bool) []string {
	var codes []string
	if u == nil {
		return []string{CodeUnitMissing}
	}
	code, _, governed := kindRule(u)
	switch {
	case code != "":
		codes = append(codes, code)
	case governed:
		codes = append(codes, string(diag.UnitIncludeGrant))
	}
	if !verified {
		codes = append(codes, string(diag.UnitIncludeUnverified))
	}
	return codes
}

// IncludedRefusal returns the code and the text of the refusal of an included unit that no content can change, or
// "". It is IncludeReasons for the serving of content on request. The two differ in one case: below trusted, an
// include that is not verified is no reason to refuse. The signature that a hash would extend gives no standing there
// (RFC-0022 §2.2: the rule is a no-op), and the content is served with the tier of [Decision.IncludedTier].
func (d Decision) IncludedRefusal(u *manifest.Unit, verified bool) (code, detail string) {
	if !d.ServingAllowed() {
		return CodeManifestFailed, "the manifest's trust tier is failed; nothing is served from it"
	}
	for _, code := range IncludeReasons(u, verified) {
		switch code {
		case string(diag.UnitIncludeGrant):
			return code, "an eligibility grant in an included manifest does not count"
		case string(diag.UnitIncludeUnverified):
			if d.Tier == TierTrusted {
				return code, "the manifest that declares the unit was included without a verified manifest_hash"
			}
		case CodeUnitMissing:
			return code, "no unit was given"
		default:
			_, detail, _ := kindRule(u)
			return code, detail
		}
	}
	return "", ""
}

// IncludedTier is the trust tier to show for content of an included manifest. The tier of the decision is about the
// bytes of the composing manifest. It covers an included manifest whose bytes those bytes fix with a manifest_hash,
// and says nothing about any other: that one is unsigned to the consumer.
func (d Decision) IncludedTier(verified bool) Tier {
	if verified || !d.ServingAllowed() {
		return d.Tier
	}
	return TierUnsigned
}

// ForIncluded is [Decision.ForUnit] for a unit that the judged manifest includes from another one. u is the unit as
// composed, with the overrides applied, and dir the directory of the manifest that wrote its path. The caller states
// with from that a composition of the judged bytes gave the unit; nothing here can check that.
//
// The rules are those of ForUnit with two differences. Rule 2 does not apply, because no judged manifest lists the
// unit. Rule 3 is [Decision.IncludedRefusal].
func (d Decision) ForIncluded(ctx context.Context, dir *os.Root, u *manifest.Unit, from Included, opts ServeOptions) UnitDecision {
	return d.forUnit(ctx, dir, u, &from, opts)
}

// LoadIncluded is [Decision.Load] for a unit that the judged manifest includes from another one, by the rules of
// [Decision.ForIncluded].
func (d Decision) LoadIncluded(ctx context.Context, dir *os.Root, u *manifest.Unit, from Included, opts ServeOptions) ([]byte, UnitDecision) {
	return d.load(ctx, dir, u, &from, opts)
}
