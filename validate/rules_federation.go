package validate

import (
	"fmt"
	"net/netip"
	"net/url"
	"strings"

	"github.com/descoped/descoped-kcp/diag"
	"github.com/descoped/descoped-kcp/manifest"
)

// checkDelegationAndCompliance applies the rules for the delegation and
// compliance blocks at the root and on units (SPEC §3.4, §3.5).
func checkDelegationAndCompliance(c *checker) {
	root, hasRoot := c.m.Delegation.Get()
	if hasRoot {
		c.delegation(root, "delegation")
	}
	if compliance, ok := c.m.Compliance.Get(); ok {
		c.complianceSensitivity(compliance, "compliance")
	}
	c.eachUnit(func(_ int, u *manifest.Unit, path string) {
		if compliance, ok := u.Compliance.Get(); ok {
			c.complianceSensitivity(compliance, path+".compliance")
		}
		own, ok := u.Delegation.Get()
		if !ok {
			return
		}
		path += ".delegation"
		c.delegation(own, path)
		if !hasRoot {
			return
		}
		// A unit block may tighten the root constraints, never relax them.
		unitDepth, unitHas := own.MaxDepth.Get()
		rootDepth, rootHas := root.MaxDepth.Get()
		if unitHas && rootHas && unitDepth > rootDepth {
			c.errorf(diag.DelegationDepthExceedsRoot, at(own.MaxDepth), path+".max_depth",
				"the unit max_depth %d exceeds the root max_depth %d", unitDepth, rootDepth)
		}
		for name, pair := range map[string][2]manifest.Opt[bool]{
			"require_capability_attenuation": {root.RequireCapabilityAttenuation, own.RequireCapabilityAttenuation},
			"require_delegation_proof":       {root.RequireDelegationProof, own.RequireDelegationProof},
			"audit_chain":                    {root.AuditChain, own.AuditChain},
			"human_in_the_loop.required": {
				root.HumanInTheLoop.Value().Required, own.HumanInTheLoop.Value().Required,
			},
		} {
			if unit, set := pair[1].Get(); set && !unit && pair[0].Or(false) {
				c.warnf(diag.DelegationRelaxed, at(pair[1]), path+"."+name,
					"the unit sets %s to false where the root requires it; a unit may not relax a root constraint", name)
			}
		}
	})
}

func (c *checker) delegation(d manifest.Delegation, path string) {
	if depth, ok := d.MaxDepth.Get(); ok && depth < 0 {
		c.warnf(diag.NegativeValue, at(d.MaxDepth), path+".max_depth", "max_depth is %d; it cannot be negative", depth)
	}
	hitl, ok := d.HumanInTheLoop.Get()
	if !ok {
		return
	}
	path += ".human_in_the_loop"
	mechanism, ok := hitl.ApprovalMechanism.Get()
	if !ok {
		return
	}
	// An error by upstream's fixture level3/invalid-hitl-bad-value; the
	// specification does not say what an unknown value means.
	if !contains(approvalMechanisms, mechanism) {
		c.errorf(diag.ApprovalMechanismInvalid, at(hitl.ApprovalMechanism), path+".approval_mechanism",
			"the approval_mechanism %q must be one of %s", mechanism, list(approvalMechanisms))
	}
	if mechanism == "custom" && !hitl.DocsURL.IsSet() {
		c.warnf(diag.RequiredFieldMissing, at(hitl.ApprovalMechanism), path+".docs_url",
			"docs_url is required when the approval_mechanism is custom")
	}
}

// complianceSensitivity makes an unknown compliance.sensitivity an error, as
// upstream's fixture level3/invalid-compliance-sensitivity-bad-value
// expects. The same unknown value in the unit's own sensitivity field is a
// warning, as §4.12 says.
func (c *checker) complianceSensitivity(compliance manifest.Compliance, path string) {
	if value, ok := compliance.Sensitivity.Get(); ok && !contains(sensitivities, value) {
		c.errorf(diag.ComplianceSensitivityInvalid, at(compliance.Sensitivity), path+".sensitivity",
			"the sensitivity %q must be one of %s", value, list(sensitivities))
	}
}

// checkFederation applies the rules for the manifests block, for
// external_depends_on and for external_relationships (SPEC §3.6).
func checkFederation(c *checker) {
	refs := c.m.Manifests.Value()
	index := map[string]int{}
	for i, ref := range refs {
		path := fmt.Sprintf("manifests[%d]", i)
		here := atBlock(ref.Block)

		switch id, ok := ref.ID.Get(); {
		case !ok || id == "":
			c.errorf(diag.ManifestRefIDInvalid, at(ref.ID).or(here), path+".id", "the manifest reference has no id")
		case !isLocalID(id):
			c.errorf(diag.ManifestRefIDInvalid, at(ref.ID), path+".id",
				"the id %q may contain only lowercase letters, digits, dots and hyphens", id)
		default:
			if first, dup := index[id]; dup {
				c.errorf(diag.ManifestRefIDDuplicate, at(ref.ID), path+".id",
					"the id %q is already used by manifests[%d]", id, first)
			} else {
				index[id] = i
			}
		}

		switch target, ok := ref.URL.Get(); {
		case !ok || target == "":
			c.errorf(diag.ManifestRefURLInvalid, at(ref.URL).or(here), path+".url", "the manifest reference has no url")
		case !isHTTPS(target):
			c.errorf(diag.ManifestRefURLInvalid, at(ref.URL), path+".url", "the url %q must use https", target)
		case privateHost(target):
			c.warnf(diag.PrivateAddress, at(ref.URL), path+".url",
				"the url %q names a loopback, private or link-local address; a consumer refuses to fetch it", target)
		}

		c.oneOf(ref.Relationship, manifestRelations, diag.UnknownValue, path+".relationship")
		c.oneOf(ref.UpdateFrequency, updateFrequencies, diag.UnknownUpdateFrequency, path+".update_frequency")
		c.oneOf(ref.VersionPolicy, versionPolicies, diag.UnknownValue, path+".version_policy")
		if auth, ok := ref.Auth.Get(); ok {
			c.auth(auth, path+".auth")
		}
		if context, ok := ref.Context.Get(); ok && len(context) == 0 {
			c.warnf(diag.ContextEmpty, at(ref.Context), path+".context",
				"context is an empty list, so the reference applies in no environment; leave the field out to apply in all")
		}
		if identity, ok := ref.AgentIdentity.Get(); ok {
			hint, hasHint := identity.CredentialHint.Get()
			if identity.Required.Or(false) && !hasHint {
				c.warnf(diag.AgentIdentityIncomplete, at(identity.Required), path+".agent_identity.credential_hint",
					"agent_identity is required but no credential_hint says which credential")
			}
			if identity.IssuerHint.IsSet() && hint != "oauth2" {
				c.warnf(diag.AgentIdentityIncomplete, at(identity.IssuerHint), path+".agent_identity.issuer_hint",
					"issuer_hint only has meaning when the credential_hint is oauth2")
			}
		}
		if window, ok := ref.Temporal.Get(); ok {
			temporalPath := path + ".temporal"
			c.moment(window.ValidFrom, temporalPath+".valid_from")
			c.moment(window.ValidUntil, temporalPath+".valid_until")
			c.window(window.ValidFrom, window.ValidUntil, window.SupersededBy.IsSet(), atBlock(window.Block), temporalPath)
		}
	}

	// The superseded_by chain among the references.
	successor := make([]int, len(refs))
	for i, ref := range refs {
		successor[i] = -1
		window := ref.Temporal.Value()
		target, ok := window.SupersededBy.Get()
		if !ok {
			continue
		}
		if next, known := index[target]; known {
			successor[i] = next
		} else {
			c.warnf(diag.UnknownManifestRef, at(window.SupersededBy), fmt.Sprintf("manifests[%d].temporal.superseded_by", i),
				"superseded_by names the unknown manifest id %q", target)
		}
	}
	for _, i := range cycleStarts(successor) {
		c.errorf(diag.ManifestRefSupersededCycle, at(refs[i].Temporal.Value().SupersededBy),
			fmt.Sprintf("manifests[%d].temporal.superseded_by", i),
			"the superseded_by chain from manifest reference %q leads back to itself", refs[i].ID.Value())
	}

	declared := func(o manifest.Opt[string], path string) {
		if id, ok := o.Get(); ok {
			if _, known := index[id]; !known {
				c.warnf(diag.UnknownManifestRef, at(o), path, "references unknown manifest id %q", id)
			}
		}
	}

	c.eachUnit(func(_ int, u *manifest.Unit, path string) {
		for j, dep := range u.ExternalDependsOn.Value() {
			depPath := fmt.Sprintf("%s.external_depends_on[%d]", path, j)
			here := atBlock(dep.Block)
			if c.required(dep.Manifest, here, depPath+".manifest") {
				declared(dep.Manifest, depPath+".manifest")
			}
			c.required(dep.Unit, here, depPath+".unit")
			c.oneOf(dep.OnFailure, onFailureValues, diag.UnknownValue, depPath+".on_failure")
		}
	})

	for i, r := range c.m.ExternalRelationships.Value() {
		path := fmt.Sprintf("external_relationships[%d]", i)
		here := atBlock(r.Block)
		declared(r.FromManifest, path+".from_manifest")
		declared(r.ToManifest, path+".to_manifest")
		if !r.FromManifest.IsSet() && !r.ToManifest.IsSet() {
			c.warnf(diag.ExternalRelationshipLocal, here, path,
				"neither from_manifest nor to_manifest is set; a relationship inside this manifest belongs in relationships")
		}
		// An end with no manifest named is a unit of this manifest.
		for _, end := range []struct {
			name     string
			unit     manifest.Opt[string]
			external bool
		}{
			{"from_unit", r.FromUnit, r.FromManifest.IsSet()},
			{"to_unit", r.ToUnit, r.ToManifest.IsSet()},
		} {
			if c.required(end.unit, here, path+"."+end.name) && !end.external && !c.hasUnit(end.unit.Value()) {
				c.warnf(diag.DanglingRelationship, at(end.unit), path+"."+end.name,
					"%s names the unknown unit %q", end.name, end.unit.Value())
			}
		}
		if c.required(r.Type, here, path+".type") {
			c.oneOf(r.Type, relationshipTypes, diag.UnknownRelationshipType, path+".type")
		}
	}
}

// privateHost reports whether the host of a URL is written as a loopback,
// private, link-local or unspecified address, or as localhost. It reads the
// text only and resolves nothing; the check after DNS resolution belongs to
// the code that fetches (SPEC §14.3).
func privateHost(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsUnspecified()
}

// checkComposition applies the static rules for the composition block
// (SPEC §3.11). Resolving the includes, and with it a circular include, a
// pin that does not match and most override and exclude targets, needs the
// included files and is not done here.
func checkComposition(c *checker) {
	composition, ok := c.m.Composition.Get()
	if !ok {
		return
	}
	includes := composition.Includes.Value()
	prefixes := map[string]bool{}
	for i, include := range includes {
		path := fmt.Sprintf("composition.includes[%d]", i)
		c.required(include.Source, atBlock(include.Block), path+".source")
		if source, ok := include.Source.Get(); ok && hasScheme(source) && !isHTTPS(source) {
			c.warnf(diag.HTTPSRequired, at(include.Source), path+".source",
				"the source %q is a URL that does not use https", source)
		}
		if prefix, ok := include.As.Get(); ok {
			if prefixes[prefix] {
				c.warnf(diag.DuplicateIncludePrefix, at(include.As), path+".as",
					"the prefix %q is used by more than one include", prefix)
			}
			prefixes[prefix] = true
		}
		if pin, ok := include.Integrity.Value().ManifestHash.Get(); ok {
			c.hash(pin, path+".integrity.manifest_hash")
		}
	}

	// A target can be judged here only when no include can supply it: there
	// are no includes at all, or the id carries a prefix no include declares.
	// Local units are merged last and are not targets.
	target := func(id manifest.Opt[string], block manifest.Block, path, what string) {
		if !c.required(id, atBlock(block), path+".id") {
			return
		}
		prefix, _, prefixed := strings.Cut(id.Value(), ":")
		if len(includes) == 0 || (prefixed && !prefixes[prefix]) {
			c.warnf(diag.CompositionTargetUnknown, at(id), path+".id",
				"the %s names unit %q, which no include supplies", what, id.Value())
		}
	}
	for i, override := range composition.Overrides.Value() {
		target(override.ID, override.Block, fmt.Sprintf("composition.overrides[%d]", i), "override")
	}
	for i, exclude := range composition.Excludes.Value() {
		target(exclude.ID, exclude.Block, fmt.Sprintf("composition.excludes[%d]", i), "exclude")
	}
}

// hasScheme reports whether s starts with a URL scheme followed by "://".
func hasScheme(s string) bool {
	i := strings.Index(s, "://")
	if i <= 0 {
		return false
	}
	for j := 0; j < i; j++ {
		ch := s[j]
		letter := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
		if !letter && (j == 0 || !((ch >= '0' && ch <= '9') || ch == '+' || ch == '-' || ch == '.')) {
			return false
		}
	}
	return true
}

// hash checks the shape of a manifest hash: a trust pin that names an
// unknown algorithm or is not a hexadecimal digest can never be verified,
// so it is an error, as it is for a unit's content_hash.
func (c *checker) hash(h manifest.Hash, path string) {
	algorithm, hasAlgorithm := h.Algorithm.Get()
	value, hasValue := h.Value.Get()
	switch {
	case !hasAlgorithm || !hasValue:
		c.errorf(diag.ContentHashMalformed, atBlock(h.Block), path, "a hash needs both algorithm and value")
	case !contains(hashAlgorithms, algorithm):
		c.errorf(diag.ContentHashAlgorithm, at(h.Algorithm), path+".algorithm",
			"the algorithm %q must be one of %s", algorithm, list(hashAlgorithms))
	case !isHex(value):
		c.errorf(diag.ContentHashMalformed, at(h.Value), path+".value", "the value is not a hexadecimal digest")
	case len(value) != hexDigits[algorithm]:
		c.warnf(diag.ContentHashLength, at(h.Value), path+".value",
			"a %s digest has %d hexadecimal digits; the value has %d", algorithm, hexDigits[algorithm], len(value))
	}
}

// checkServing applies SPEC §3.12: every entry of serving.manifest and
// serving.mcp is an HTTPS URL. The specification names http:// as the
// error; any other entry that is not HTTPS breaks the same MUST and is
// refused the same way, because a verifier could never match it.
func checkServing(c *checker) {
	serving, ok := c.m.Serving.Get()
	if !ok {
		return
	}
	for name, entries := range map[string]manifest.Opt[[]string]{"manifest": serving.Manifest, "mcp": serving.MCP} {
		for i, entry := range entries.Value() {
			if !isHTTPS(entry) {
				c.errorf(diag.ServingNotHTTPS, at(entries), fmt.Sprintf("serving.%s[%d]", name, i),
					"the serving entry %q must be an https URL", entry)
			}
		}
	}
}

// checkTrustAndAuth applies the rules for the trust block and for every
// auth block (SPEC §3.2, §3.3). The specification states these as MUSTs
// without saying a manifest is rejected for them, so all are warnings.
func checkTrustAndAuth(c *checker) {
	if trust, ok := c.m.Trust.Get(); ok {
		c.https(trust.Provenance.Value().PublisherURL, "trust.provenance.publisher_url")

		integrity := trust.ContentIntegrity.Value()
		if hash, ok := integrity.ManifestHash.Get(); ok {
			c.hash(hash, "trust.content_integrity.manifest_hash")
		}
		if signing, ok := integrity.Signing.Get(); ok {
			path := "trust.content_integrity.signing"
			c.oneOf(signing.Method, signingMethods, diag.UnknownValue, path+".method")
			if signing.Enabled.Or(false) {
				c.required(signing.Method, atBlock(signing.Block), path+".method")
			}
		}

		requirements := trust.AgentRequirements.Value()
		c.https(requirements.AttestationURL, "trust.agent_requirements.attestation_url")
		if requirements.AttestationURL.IsSet() && !requirements.RequireAttestation.Or(false) {
			c.warnf(diag.AttestationNotRequired, at(requirements.AttestationURL), "trust.agent_requirements.attestation_url",
				"attestation_url is set but require_attestation is not true")
		}
	}

	if auth, ok := c.m.Auth.Get(); ok {
		c.auth(auth, "auth")
	}
	c.eachUnit(func(_ int, u *manifest.Unit, path string) {
		if auth, ok := u.Auth.Get(); ok {
			c.auth(auth, path+".auth")
		}
	})
}

// auth checks one auth block: root, unit or manifest reference.
func (c *checker) auth(a manifest.Auth, path string) {
	recognised := false
	for i, method := range a.Methods.Value() {
		methodPath := fmt.Sprintf("%s.methods[%d]", path, i)
		here := atBlock(method.Block)
		if !c.required(method.Type, here, methodPath+".type") {
			continue
		}
		// An unknown type is ignored without a message (SPEC §3.3); only a
		// block with no usable method at all is reported, below.
		if contains(authMethodTypes, method.Type.Value()) {
			recognised = true
		}
		switch method.Type.Value() {
		case "oauth2":
			if c.required(method.Issuer, here, methodPath+".issuer") {
				c.https(method.Issuer, methodPath+".issuer")
			}
		case "api_key":
			c.required(method.Header, here, methodPath+".header")
		case "spiffe":
			c.required(method.TrustDomain, here, methodPath+".trust_domain")
		}
	}
	if !recognised {
		c.warnf(diag.AuthNoRecognisedMethod, at(a.Methods).or(atBlock(a.Block)), path+".methods",
			"the auth block declares no method of a known type")
	}
}

// checkPaymentAndLimits applies the rules for payment, rate_limits and
// freshness_policy at the root and on units (SPEC §4.14, §4.15, §3.7).
func checkPaymentAndLimits(c *checker) {
	if payment, ok := c.m.Payment.Get(); ok {
		c.payment(payment, "payment")
	}
	if limits, ok := c.m.RateLimits.Get(); ok {
		c.rateLimits(limits, "rate_limits")
	}
	if policy, ok := c.m.FreshnessPolicy.Get(); ok {
		c.freshness(policy, "freshness_policy")
	}
	c.eachUnit(func(_ int, u *manifest.Unit, path string) {
		if payment, ok := u.Payment.Get(); ok {
			c.payment(payment, path+".payment")
		}
		if limits, ok := u.RateLimits.Get(); ok {
			c.rateLimits(limits, path+".rate_limits")
		}
		if policy, ok := u.FreshnessPolicy.Get(); ok {
			c.freshness(policy, path+".freshness_policy")
		}
	})
}

func (c *checker) payment(p manifest.Payment, path string) {
	c.oneOf(p.DefaultTier, paymentTiers, diag.UnknownValue, path+".default_tier")
	for i, method := range p.Methods.Value() {
		methodPath := fmt.Sprintf("%s.methods[%d]", path, i)
		here := atBlock(method.Block)
		if !c.required(method.Type, here, methodPath+".type") {
			continue
		}
		c.oneOf(method.Type, paymentMethodTypes, diag.UnknownValue, methodPath+".type")
		if method.Type.Value() == "x402" {
			c.required(method.Currency, here, methodPath+".currency")
			c.required(method.PricePerRequest, here, methodPath+".price_per_request")
		}
		if n, ok := method.FreeRequestsPerDay.Get(); ok && n < 0 {
			c.warnf(diag.NegativeValue, at(method.FreeRequestsPerDay), methodPath+".free_requests_per_day",
				"free_requests_per_day is %d; it cannot be negative", n)
		}
	}
}

func (c *checker) rateLimits(r manifest.RateLimits, path string) {
	c.oneOf(r.Backoff, backoffValues, diag.UnknownValue, path+".backoff")
	count := func(o manifest.Opt[manifest.Count], path string) {
		if n, ok := o.Get(); ok && !n.Unlimited && n.N < 1 {
			c.warnf(diag.NegativeValue, at(o), path, "the limit is %d; a limit is a positive number or unlimited", n.N)
		}
	}
	for name, tier := range map[string]manifest.Opt[manifest.RateTier]{
		"default": r.Default, "authenticated": r.Authenticated, "premium": r.Premium,
	} {
		t := tier.Value()
		count(t.RequestsPerMinute, path+"."+name+".requests_per_minute")
		count(t.RequestsPerHour, path+"."+name+".requests_per_hour")
		count(t.RequestsPerDay, path+"."+name+".requests_per_day")
	}
	tokens := r.Tokens.Value()
	for name, tier := range map[string]manifest.Opt[manifest.TokenTier]{
		"default": tokens.Default, "authenticated": tokens.Authenticated, "premium": tokens.Premium,
	} {
		t := tier.Value()
		count(t.TokensPerMinute, path+".tokens."+name+".tokens_per_minute")
		count(t.TokensPerDay, path+".tokens."+name+".tokens_per_day")
	}
}

func (c *checker) freshness(p manifest.FreshnessPolicy, path string) {
	c.oneOf(p.OnStale, onStaleValues, diag.UnknownValue, path+".on_stale")
	if days, ok := p.MaxAgeDays.Get(); ok && days < 0 {
		c.warnf(diag.NegativeValue, at(p.MaxAgeDays), path+".max_age_days", "max_age_days is %d; it cannot be negative", days)
	}
}
