package validate

import (
	"net/netip"
	"net/url"
	"strings"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/federation/netguard"
	"github.com/descoped/dkcp/manifest"
)

// checkDelegationAndCompliance applies the rules for the delegation and
// compliance blocks at the root and on units (SPEC §3.4, §3.5).
func checkDelegationAndCompliance(c *checker) {
	written, ok := c.m.Delegation.Get()
	if ok {
		c.delegation(written, field("delegation"))
	}
	// The units are compared with the root as a consumer reads it: a root
	// limit that cannot be read is the strictest one (finding P1), and a
	// unit that goes past it is not let through because of a slip there.
	hasRoot := !c.m.Delegation.IsAbsent()
	root := c.m.EffectiveDelegation(&manifest.Unit{})
	if compliance, ok := c.m.Compliance.Get(); ok {
		c.complianceSensitivity(compliance, field("compliance"))
	}
	c.eachUnit(func(_ int, u *manifest.Unit, path loc) {
		if compliance, ok := u.Compliance.Get(); ok {
			c.complianceSensitivity(compliance, path.field("compliance"))
		}
		own, ok := u.Delegation.Get()
		if !ok {
			return
		}
		path = path.field("delegation")
		c.delegation(own, path)
		if !hasRoot {
			return
		}
		// A unit block may tighten the root constraints, never relax them.
		unitDepth, unitHas := own.MaxDepth.Get()
		rootDepth, rootHas := root.MaxDepth.Get()
		if unitHas && rootHas && unitDepth > rootDepth {
			why := ""
			if !written.MaxDepth.IsSet() {
				why = ", which cannot be read and counts as the strictest value"
			}
			c.errorf(diag.DelegationDepthExceedsRoot, at(own.MaxDepth), path.field("max_depth"),
				"the unit max_depth %d exceeds the root max_depth %d%s", unitDepth, rootDepth, why)
		}
		for _, flag := range []struct {
			name               string
			root, written, own manifest.Opt[bool]
		}{
			{"require_capability_attenuation", root.RequireCapabilityAttenuation, written.RequireCapabilityAttenuation, own.RequireCapabilityAttenuation},
			{"require_delegation_proof", root.RequireDelegationProof, written.RequireDelegationProof, own.RequireDelegationProof},
			{"audit_chain", root.AuditChain, written.AuditChain, own.AuditChain},
			{"human_in_the_loop.required", root.HumanInTheLoop.Value().Required, written.HumanInTheLoop.Value().Required, own.HumanInTheLoop.Value().Required},
		} {
			if unit, set := flag.own.Get(); set && !unit && flag.root.Or(false) {
				why := "the root requires it"
				if !flag.written.IsSet() {
					why = "the root value cannot be read and counts as required"
				}
				c.warnf(diag.DelegationRelaxed, at(flag.own), path.field(flag.name),
					"the unit sets %s to false where %s; a unit may not relax a root constraint", flag.name, why)
			}
		}
	})
}

func (c *checker) delegation(d manifest.Delegation, path loc) {
	if depth, ok := d.MaxDepth.Get(); ok && depth < 0 {
		c.warnf(diag.NegativeValue, at(d.MaxDepth), path.field("max_depth"), "max_depth is %d; it cannot be negative", depth)
	}
	hitl, ok := d.HumanInTheLoop.Get()
	if !ok {
		return
	}
	path = path.field("human_in_the_loop")
	mechanism, ok := hitl.ApprovalMechanism.Get()
	if !ok {
		return
	}
	// An error by upstream's fixture level3/invalid-hitl-bad-value; the
	// specification does not say what an unknown value means.
	if !contains(approvalMechanisms, mechanism) {
		c.errorf(diag.ApprovalMechanismInvalid, at(hitl.ApprovalMechanism), path.field("approval_mechanism"),
			"the approval_mechanism %q must be one of %s", mechanism, list(approvalMechanisms))
	}
	if mechanism == "custom" && !hitl.DocsURL.IsSet() {
		c.warnf(diag.RequiredFieldMissing, at(hitl.ApprovalMechanism), path.field("docs_url"),
			"docs_url is required when the approval_mechanism is custom")
	}
}

// complianceSensitivity makes an unknown compliance.sensitivity an error, as
// upstream's fixture level3/invalid-compliance-sensitivity-bad-value
// expects. The same unknown value in the unit's own sensitivity field is a
// warning, as §4.12 says.
func (c *checker) complianceSensitivity(compliance manifest.Compliance, path loc) {
	if value, ok := compliance.Sensitivity.Get(); ok && !contains(sensitivities, value) {
		c.errorf(diag.ComplianceSensitivityInvalid, at(compliance.Sensitivity), path.field("sensitivity"),
			"the sensitivity %q must be one of %s", value, list(sensitivities))
	}
}

// checkFederation applies the rules for the manifests block, for
// external_depends_on and for external_relationships (SPEC §3.6).
func checkFederation(c *checker) {
	// An empty mapping in the list is a reference with no id and no url,
	// which is an error; an entry that is not a mapping is no better.
	c.malformed(c.m.Manifests, field("manifests"), "a manifest reference is a mapping with id and url")
	refs := c.m.Manifests.Value()
	index := map[string]int{}
	for i, ref := range refs {
		path := field("manifests").item(i)
		here := atBlock(ref.Block)

		switch id, ok := ref.ID.Get(); {
		case !ok || blank(id):
			c.errorf(diag.ManifestRefIDInvalid, at(ref.ID).or(here), path.field("id"), "the manifest reference has no id")
		case !isLocalID(id):
			c.errorf(diag.ManifestRefIDInvalid, at(ref.ID), path.field("id"),
				"the id %q may contain only lowercase letters, digits, dots and hyphens", id)
		default:
			if first, dup := index[id]; dup {
				c.errorf(diag.ManifestRefIDDuplicate, at(ref.ID), path.field("id"),
					"the id %q is already used by manifests[%d]", id, first)
			} else {
				index[id] = i
			}
		}

		switch target, ok := ref.URL.Get(); {
		case !ok || blank(target):
			c.errorf(diag.ManifestRefURLInvalid, at(ref.URL).or(here), path.field("url"), "the manifest reference has no url")
		case !isHTTPS(target):
			c.errorf(diag.ManifestRefURLInvalid, at(ref.URL), path.field("url"), "the url %q must use https", target)
		default:
			switch unreadable, private := urlHost(target); {
			case unreadable:
				c.errorf(diag.ManifestRefURLInvalid, at(ref.URL), path.field("url"),
					"the url %q cannot be parsed, so no host can be read from it", target)
			case private != "":
				c.warnf(diag.PrivateAddress, at(ref.URL), path.field("url"),
					"the url %q names %s; a consumer refuses to connect to it", target, private)
			}
		}

		c.oneOf(ref.Relationship, manifestRelations, diag.UnknownValue, path.field("relationship"))
		c.oneOf(ref.UpdateFrequency, updateFrequencies, diag.UnknownUpdateFrequency, path.field("update_frequency"))
		c.oneOf(ref.VersionPolicy, versionPolicies, diag.UnknownValue, path.field("version_policy"))
		if auth, ok := ref.Auth.Get(); ok {
			c.auth(auth, path.field("auth"))
		}
		if context, ok := ref.Context.Get(); ok && len(context) == 0 {
			c.warnf(diag.ContextEmpty, at(ref.Context), path.field("context"),
				"context is an empty list, so the reference applies in no environment; leave the field out to apply in all")
		}
		if identity, ok := ref.AgentIdentity.Get(); ok {
			hint, hasHint := identity.CredentialHint.Get()
			if identity.Required.Or(false) && !hasHint {
				c.warnf(diag.AgentIdentityIncomplete, at(identity.Required), path.field("agent_identity.credential_hint"),
					"agent_identity is required but no credential_hint says which credential")
			}
			if identity.IssuerHint.IsSet() && hint != "oauth2" {
				c.warnf(diag.AgentIdentityIncomplete, at(identity.IssuerHint), path.field("agent_identity.issuer_hint"),
					"issuer_hint only has meaning when the credential_hint is oauth2")
			}
		}
		if window, ok := ref.Temporal.Get(); ok {
			temporalPath := path.field("temporal")
			c.bound(window.ValidFrom, temporalPath.field("valid_from"))
			c.bound(window.ValidUntil, temporalPath.field("valid_until"))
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
			c.warnf(diag.UnknownManifestRef, at(window.SupersededBy), field("manifests").item(i).field("temporal.superseded_by"),
				"superseded_by names the unknown manifest id %q", target)
		}
	}
	for _, i := range cycleStarts(successor) {
		c.errorf(diag.ManifestRefSupersededCycle, at(refs[i].Temporal.Value().SupersededBy),
			field("manifests").item(i).field("temporal.superseded_by"),
			"the superseded_by chain from manifest reference %q leads back to itself", refs[i].ID.Value())
	}

	declared := func(o manifest.Opt[string], path loc) {
		if id, ok := o.Get(); ok {
			if _, known := index[id]; !known {
				c.warnf(diag.UnknownManifestRef, at(o), path, "references unknown manifest id %q", id)
			}
		}
	}

	c.eachUnit(func(_ int, u *manifest.Unit, path loc) {
		for j, dep := range u.ExternalDependsOn.Value() {
			depPath := path.field("external_depends_on").item(j)
			here := atBlock(dep.Block)
			if c.required(dep.Manifest, here, depPath.field("manifest")) {
				declared(dep.Manifest, depPath.field("manifest"))
			}
			c.required(dep.Unit, here, depPath.field("unit"))
			c.oneOf(dep.OnFailure, onFailureValues, diag.UnknownValue, depPath.field("on_failure"))
		}
	})

	for i, r := range c.m.ExternalRelationships.Value() {
		path := field("external_relationships").item(i)
		here := atBlock(r.Block)
		declared(r.FromManifest, path.field("from_manifest"))
		declared(r.ToManifest, path.field("to_manifest"))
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
			if c.required(end.unit, here, path.field(end.name)) && !end.external && !c.hasUnit(end.unit.Value()) &&
				!c.maybeIncluded(end.unit.Value(), at(end.unit), path.field(end.name)) {
				c.warnf(diag.DanglingRelationship, at(end.unit), path.field(end.name),
					"%s names the unknown unit %q", end.name, end.unit.Value())
			}
		}
		if c.required(r.Type, here, path.field("type")) {
			c.oneOf(r.Type, relationshipTypes, diag.UnknownRelationshipType, path.field("type"))
		}
	}
}

// urlHost reads the host of an https URL from its text and says whether a
// consumer would refuse to connect to it. unreadable is true when the URL
// cannot be parsed or has no host. private names the kind of host when it
// is one a consumer refuses, and is empty otherwise.
//
// This is a lexical warning for the author and nothing more. It resolves no
// name, and a name that resolves to a private address passes it. The
// control is the address guard of package federation/netguard, which checks
// the address a connection is made to, at connect time (SPEC §14.3). The
// set of addresses is that guard's: netguard.Classify decides.
//
// A host that cannot be judged counts against the URL: a URL that does not
// parse is unreadable, never "not private".
func urlHost(raw string) (unreadable bool, private string) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return true, ""
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false, "this machine (localhost)"
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if verdict := netguard.Classify(addr); !verdict.Allowed {
			return false, "an address that is not public (" + verdict.Reason + ")"
		}
		return false, ""
	}
	// Software that follows the WHATWG URL standard, or the C function
	// inet_aton, reads a host whose last label is a number as an IPv4
	// address, in spellings ParseAddr refuses: 127.1, 2130706433,
	// 0x7f.0.0.1, 0177.0.0.1 and 0 are all the loopback interface or this
	// machine. No public host is written that way, so each counts as not
	// public.
	if last := host[strings.LastIndexByte(host, '.')+1:]; isNumber(last) {
		return false, "an IPv4 address in a spelling that hides which one"
	}
	return false, ""
}

// isNumber reports whether s is a number as inet_aton reads one: decimal
// or octal digits, or hexadecimal digits after 0x.
func isNumber(s string) bool {
	if rest, ok := strings.CutPrefix(s, "0x"); ok {
		return rest == "" || isHex(rest)
	}
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// checkComposition applies the static rules for the composition block
// (SPEC §3.11). Resolving the includes, and with it a circular include, a
// pin that does not match and most override and exclude targets, needs the
// included files and is not done here.
func checkComposition(c *checker) {
	// What cannot be read here fails the composition (findings K17 and K14):
	// a dropped exclude or override may have been a limit, and a pin that
	// nobody can read holds for nothing.
	c.malformed(c.m.Composition, field("composition"), "composition is a mapping with includes, overrides and excludes")
	composition, ok := c.m.Composition.Get()
	if !ok {
		return
	}
	c.malformed(composition.Includes, field("composition.includes"), "an include is a mapping with source")
	c.malformed(composition.Overrides, field("composition.overrides"), "an override is a mapping with id")
	c.malformed(composition.Excludes, field("composition.excludes"), "an exclude is a mapping with id")
	includes := composition.Includes.Value()
	prefixes := map[string]bool{}
	for i, include := range includes {
		path := field("composition.includes").item(i)
		c.needed(include.Source, atBlock(include.Block), path.field("source"), "the include has no source")
		if source, ok := include.Source.Get(); ok && hasScheme(source) {
			if !isHTTPS(source) {
				c.warnf(diag.HTTPSRequired, at(include.Source), path.field("source"),
					"the source %q is a URL that does not use https", source)
			} else if unreadable, private := urlHost(source); unreadable || private != "" {
				if unreadable {
					private = "no host that can be read"
				}
				c.warnf(diag.PrivateAddress, at(include.Source), path.field("source"),
					"the source %q names %s; a consumer refuses to connect to it", source, private)
			}
		}
		if prefix, ok := include.As.Get(); !include.As.IsAbsent() && (!ok || !manifest.IsIncludePrefix(prefix)) {
			c.errorf(diag.CompositionPrefixInvalid, at(include.As), path.field("as"),
				"the prefix is not usable: it must be 1 to 64 lowercase letters, digits, dots and hyphens")
		} else if ok {
			if prefixes[prefix] {
				c.warnf(diag.DuplicateIncludePrefix, at(include.As), path.field("as"),
					"the prefix %q is used by more than one include", prefix)
			}
			prefixes[prefix] = true
		}
		c.malformed(include.Integrity, path.field("integrity"), "integrity is a mapping with manifest_hash or expected_signer")
		pins := include.Integrity.Value()
		if pin, ok := pins.ManifestHash.Get(); ok {
			if algorithm, value := pin.Algorithm.Value(), pin.Value.Value(); isHex(value) && contains(hashAlgorithms, algorithm) && len(value) != hexDigits[algorithm] {
				// No file has this digest, so the include would always be
				// refused.
				c.errorf(diag.ContentHashMalformed, at(pin.Value), path.field("integrity.manifest_hash.value"),
					"a %s digest has %d hexadecimal digits; the value has %d", algorithm, hexDigits[algorithm], len(value))
			} else {
				c.hash(pin, path.field("integrity.manifest_hash"))
			}
		} else if !pins.ManifestHash.IsAbsent() {
			c.errorf(diag.ContentHashMalformed, at(pins.ManifestHash), path.field("integrity.manifest_hash"),
				"the manifest_hash must be a mapping with algorithm and value")
		}
		if signer, ok := pins.ExpectedSigner.Get(); !pins.ExpectedSigner.IsAbsent() && (!ok || signer == "") {
			c.errorf(diag.ListEntryMalformed, at(pins.ExpectedSigner), path.field("integrity.expected_signer"),
				"expected_signer is empty or not text; it is the id of a key")
		}
	}

	// A target can be judged here only when no include can supply it. Local
	// units are merged last and are not targets.
	target := func(id manifest.Opt[string], block manifest.Block, path loc, what string) {
		if !c.needed(id, atBlock(block), path.field("id"), "the "+what+" has no id") {
			return
		}
		if !c.includes.supply(id.Value()) {
			c.warnf(diag.CompositionTargetUnknown, at(id), path.field("id"),
				"the %s names unit %q, which no include supplies", what, id.Value())
		}
	}
	for i, override := range composition.Overrides.Value() {
		target(override.ID, override.Block, field("composition.overrides").item(i), "override")
	}
	for i, exclude := range composition.Excludes.Value() {
		target(exclude.ID, exclude.Block, field("composition.excludes").item(i), "exclude")
	}
}

// needed reports a field without which an entry of the composition cannot be
// applied. The composition fails then (finding K17), so it is an error.
func (c *checker) needed(o manifest.Opt[string], parent pos, path loc, problem string) bool {
	if value, ok := o.Get(); ok && !blank(value) {
		return true
	}
	c.errorf(diag.ListEntryMalformed, at(o).or(parent), path, "%s", problem)
	return false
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
func (c *checker) hash(h manifest.Hash, path loc) {
	algorithm, hasAlgorithm := h.Algorithm.Get()
	value, hasValue := h.Value.Get()
	switch {
	case !hasAlgorithm || !hasValue:
		c.errorf(diag.ContentHashMalformed, atBlock(h.Block), path, "a hash needs both algorithm and value")
	case !contains(hashAlgorithms, algorithm):
		c.errorf(diag.ContentHashAlgorithm, at(h.Algorithm), path.field("algorithm"),
			"the algorithm %q must be one of %s", algorithm, list(hashAlgorithms))
	case !isHex(value):
		c.errorf(diag.ContentHashMalformed, at(h.Value), path.field("value"), "the value is not a hexadecimal digest")
	case len(value) != hexDigits[algorithm]:
		c.warnf(diag.ContentHashLength, at(h.Value), path.field("value"),
			"a %s digest has %d hexadecimal digits; the value has %d", algorithm, hexDigits[algorithm], len(value))
	}
}

// checkServing applies SPEC §3.12: every entry of serving.manifest and
// serving.mcp is an HTTPS URL. The specification names http:// as the
// error; any other entry that is not HTTPS breaks the same MUST and is
// refused the same way, because a verifier could never match it.
func checkServing(c *checker) {
	c.malformed(c.m.Serving, field("serving"), "serving is a mapping with the lists manifest and mcp")
	serving, ok := c.m.Serving.Get()
	if !ok {
		return
	}
	for _, list := range []struct {
		name    string
		entries manifest.Opt[[]string]
	}{{"manifest", serving.Manifest}, {"mcp", serving.MCP}} {
		path := field("serving").field(list.name)
		if list.entries.IsInvalid() {
			c.errorf(diag.ServingNotHTTPS, at(list.entries), path,
				"the value is not a list; it must be a list of https URLs")
		}
		// An entry that is not text is not an https URL either.
		if n := list.entries.Dropped(); n > 0 {
			c.errorf(diag.ServingNotHTTPS, at(list.entries), path,
				"%d of the serving entries are not text; every entry must be an https URL", n)
		}
		for i, entry := range list.entries.Value() {
			if !isHTTPS(entry) {
				c.errorf(diag.ServingNotHTTPS, at(list.entries), path.item(i),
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
		c.https(trust.Provenance.Value().PublisherURL, field("trust.provenance.publisher_url"))

		integrity := trust.ContentIntegrity.Value()
		if hash, ok := integrity.ManifestHash.Get(); ok {
			c.hash(hash, field("trust.content_integrity.manifest_hash"))
		} else if !integrity.ManifestHash.IsAbsent() {
			c.errorf(diag.ContentHashMalformed, at(integrity.ManifestHash), field("trust.content_integrity.manifest_hash"),
				"the manifest_hash must be a mapping with algorithm and value")
		}
		if signing, ok := integrity.Signing.Get(); ok {
			path := field("trust.content_integrity.signing")
			c.oneOf(signing.Method, signingMethods, diag.UnknownValue, path.field("method"))
			if signing.Enabled.Or(false) {
				c.required(signing.Method, atBlock(signing.Block), path.field("method"))
			}
		}

		requirements := trust.AgentRequirements.Value()
		c.https(requirements.AttestationURL, field("trust.agent_requirements.attestation_url"))
		if requirements.AttestationURL.IsSet() && !requirements.RequireAttestation.Or(false) {
			c.warnf(diag.AttestationNotRequired, at(requirements.AttestationURL), field("trust.agent_requirements.attestation_url"),
				"attestation_url is set but require_attestation is not true")
		}
	}

	if auth, ok := c.m.Auth.Get(); ok {
		c.auth(auth, field("auth"))
	}
	c.eachUnit(func(_ int, u *manifest.Unit, path loc) {
		if auth, ok := u.Auth.Get(); ok {
			c.auth(auth, path.field("auth"))
		}
	})
}

// auth checks one auth block: root, unit or manifest reference.
func (c *checker) auth(a manifest.Auth, path loc) {
	recognised := false
	for i, method := range a.Methods.Value() {
		methodPath := path.field("methods").item(i)
		here := atBlock(method.Block)
		if !c.required(method.Type, here, methodPath.field("type")) {
			continue
		}
		// An unknown type is ignored without a message (SPEC §3.3); only a
		// block with no usable method at all is reported, below.
		if contains(authMethodTypes, method.Type.Value()) {
			recognised = true
		}
		switch method.Type.Value() {
		case "oauth2":
			if c.required(method.Issuer, here, methodPath.field("issuer")) {
				c.https(method.Issuer, methodPath.field("issuer"))
			}
		case "api_key":
			c.required(method.Header, here, methodPath.field("header"))
		case "spiffe":
			c.required(method.TrustDomain, here, methodPath.field("trust_domain"))
		}
	}
	if !recognised {
		c.warnf(diag.AuthNoRecognisedMethod, at(a.Methods).or(atBlock(a.Block)), path.field("methods"),
			"the auth block declares no method of a known type")
	}
}

// checkPaymentAndLimits applies the rules for payment, rate_limits and
// freshness_policy at the root and on units (SPEC §4.14, §4.15, §3.7).
func checkPaymentAndLimits(c *checker) {
	if payment, ok := c.m.Payment.Get(); ok {
		c.payment(payment, field("payment"))
	}
	if limits, ok := c.m.RateLimits.Get(); ok {
		c.rateLimits(limits, field("rate_limits"))
	}
	if policy, ok := c.m.FreshnessPolicy.Get(); ok {
		c.freshness(policy, field("freshness_policy"))
	}
	c.eachUnit(func(_ int, u *manifest.Unit, path loc) {
		if payment, ok := u.Payment.Get(); ok {
			c.payment(payment, path.field("payment"))
		}
		if limits, ok := u.RateLimits.Get(); ok {
			c.rateLimits(limits, path.field("rate_limits"))
		}
		if policy, ok := u.FreshnessPolicy.Get(); ok {
			c.freshness(policy, path.field("freshness_policy"))
		}
	})
}

func (c *checker) payment(p manifest.Payment, path loc) {
	c.oneOf(p.DefaultTier, paymentTiers, diag.UnknownValue, path.field("default_tier"))
	for i, method := range p.Methods.Value() {
		methodPath := path.field("methods").item(i)
		here := atBlock(method.Block)
		if !c.required(method.Type, here, methodPath.field("type")) {
			continue
		}
		c.oneOf(method.Type, paymentMethodTypes, diag.UnknownValue, methodPath.field("type"))
		if method.Type.Value() == "x402" {
			c.required(method.Currency, here, methodPath.field("currency"))
			c.required(method.PricePerRequest, here, methodPath.field("price_per_request"))
		}
		if n, ok := method.FreeRequestsPerDay.Get(); ok && n < 0 {
			c.warnf(diag.NegativeValue, at(method.FreeRequestsPerDay), methodPath.field("free_requests_per_day"),
				"free_requests_per_day is %d; it cannot be negative", n)
		}
	}
}

func (c *checker) rateLimits(r manifest.RateLimits, path loc) {
	c.oneOf(r.Backoff, backoffValues, diag.UnknownValue, path.field("backoff"))
	count := func(o manifest.Opt[manifest.Count], path loc) {
		if n, ok := o.Get(); ok && !n.Unlimited && n.N < 1 {
			c.warnf(diag.NegativeValue, at(o), path, "the limit is %d; a limit is a positive number or unlimited", n.N)
		}
	}
	tokens := r.Tokens.Value()
	for _, tier := range []struct {
		name     string
		requests manifest.Opt[manifest.RateTier]
		tokens   manifest.Opt[manifest.TokenTier]
	}{
		{"default", r.Default, tokens.Default},
		{"authenticated", r.Authenticated, tokens.Authenticated},
		{"premium", r.Premium, tokens.Premium},
	} {
		requests := tier.requests.Value()
		count(requests.RequestsPerMinute, path.field(tier.name).field("requests_per_minute"))
		count(requests.RequestsPerHour, path.field(tier.name).field("requests_per_hour"))
		count(requests.RequestsPerDay, path.field(tier.name).field("requests_per_day"))
		perTier := tier.tokens.Value()
		count(perTier.TokensPerMinute, path.field("tokens").field(tier.name).field("tokens_per_minute"))
		count(perTier.TokensPerDay, path.field("tokens").field(tier.name).field("tokens_per_day"))
	}
}

func (c *checker) freshness(p manifest.FreshnessPolicy, path loc) {
	c.oneOf(p.OnStale, onStaleValues, diag.UnknownValue, path.field("on_stale"))
	if days, ok := p.MaxAgeDays.Get(); ok && days < 0 {
		c.warnf(diag.NegativeValue, at(p.MaxAgeDays), path.field("max_age_days"), "max_age_days is %d; it cannot be negative", days)
	}
}
