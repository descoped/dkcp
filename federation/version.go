package federation

import "strings"

// Policy is how a version_pin is compared with the version of the manifest
// that was read (SPEC §3.6 "Version pinning").
type Policy string

// The three policies of the specification.
const (
	// PolicyExact: "Remote version MUST equal version_pin."
	PolicyExact Policy = "exact"
	// PolicyMinimum: "Remote version MUST be >= version_pin (semver
	// comparison)."
	PolicyMinimum Policy = "minimum"
	// PolicyCompatible: "Remote major version must match version_pin's
	// major version." It is the default.
	PolicyCompatible Policy = "compatible"
)

// Pin is the version expectation of a manifests entry.
type Pin struct {
	// Version is version_pin as written, and "" when the entry has none.
	Version string
	// Policy is the policy that applies. An absent version_policy and a
	// value outside the vocabulary are both PolicyCompatible, as the
	// specification requires ("Unknown values MUST be treated as
	// compatible").
	Policy Policy
	// Declared is version_policy as written, and "" when it is absent.
	Declared string
}

// IsZero reports whether the entry has no version_pin.
func (p Pin) IsZero() bool { return p.Version == "" }

// PinCode is the outcome of comparing a pin with a version.
type PinCode string

// The outcomes of a pin. They are stable codes.
const (
	// PinNone: the entry has no version_pin.
	PinNone PinCode = ""
	// PinSatisfied: the version satisfies the pin under its policy.
	PinSatisfied PinCode = "version_pin_satisfied"
	// PinNotSatisfied: both are versions and the policy does not hold.
	PinNotSatisfied PinCode = "version_pin_not_satisfied"
	// PinInvalid: version_pin is not a Semantic Versioning 2.0.0 version,
	// so nothing can satisfy it.
	PinInvalid PinCode = "version_pin_invalid"
	// PinUnverifiable: the manifest declares no version, or one that is
	// not a Semantic Versioning 2.0.0 version, so the pin cannot be shown
	// to hold.
	PinUnverifiable PinCode = "version_pin_unverifiable"
)

// PinResult is the outcome of the pin of one source.
type PinResult struct {
	// Code is the outcome. Every code but PinNone and PinSatisfied is the
	// warning of SPEC §3.6: "Version pin mismatch produces a WARNING,
	// never an error."
	Code PinCode
	// Version is the version field of the manifest that was read, as
	// written, and "" when it has none.
	Version string
}

// Satisfied reports whether there is no pin, or the pin holds.
func (r PinResult) Satisfied() bool { return r.Code == PinNone || r.Code == PinSatisfied }

// CheckPin compares the version of a manifest with a pin. Both are read by
// the grammar of Semantic Versioning 2.0.0 and compared by its precedence
// rule (semver.org, section 11), under every policy:
//
//   - exact: the two have the same precedence. Build metadata is not part
//     of precedence, so 1.0.0+a equals 1.0.0+b.
//   - minimum: the version's precedence is not lower than the pin's. A
//     pre-release is lower than its release: 2.1.0-rc.1 does not satisfy a
//     minimum of 2.1.0.
//   - compatible: the two have the same major version, and nothing else is
//     compared. That is the specification's text; it lets 2.0.0 satisfy a
//     pin of 2.1.0, and 0.9.0 satisfy a pin of 0.1.0.
//
// A pin that is not a version satisfies nothing (PinInvalid). A manifest
// with no version, or with one that is not a version, cannot be shown to
// satisfy a pin (PinUnverifiable). Neither is ever read as satisfied.
func CheckPin(pin Pin, version string) PinResult {
	if pin.IsZero() {
		return PinResult{Version: version}
	}
	want, ok := parseVersion(pin.Version)
	if !ok {
		return PinResult{Code: PinInvalid, Version: version}
	}
	got, ok := parseVersion(version)
	if !ok {
		return PinResult{Code: PinUnverifiable, Version: version}
	}
	var holds bool
	switch pin.Policy {
	case PolicyExact:
		holds = got.compare(want) == 0
	case PolicyMinimum:
		holds = got.compare(want) >= 0
	default:
		holds = got.major == want.major
	}
	if holds {
		return PinResult{Code: PinSatisfied, Version: version}
	}
	return PinResult{Code: PinNotSatisfied, Version: version}
}

// policyOf reads version_policy. Absent and unknown are both compatible.
func policyOf(declared string) Policy {
	switch Policy(declared) {
	case PolicyExact:
		return PolicyExact
	case PolicyMinimum:
		return PolicyMinimum
	}
	return PolicyCompatible
}

// semver is a parsed Semantic Versioning 2.0.0 version. The numeric parts
// are kept as text: the grammar sets no upper bound on them, and comparing
// digit strings by length and then by text needs no integer type.
type semver struct {
	major, minor, patch string
	// pre holds the pre-release identifiers, and is empty for a release.
	pre []string
}

// parseVersion reads s by the grammar of Semantic Versioning 2.0.0
// ("Backus-Naur Form Grammar for Valid SemVer Versions"):
//
//	<valid semver> ::= <version core>
//	                 | <version core> "-" <pre-release>
//	                 | <version core> "+" <build>
//	                 | <version core> "-" <pre-release> "+" <build>
//
// The core is three numeric identifiers joined by dots. A pre-release and a
// build are identifiers joined by dots, each of ASCII letters, digits and
// hyphens and never empty. A numeric identifier, in the core or in a
// pre-release, has no leading zero. Nothing else is accepted: no "v", no
// surrounding space, no missing part.
func parseVersion(s string) (semver, bool) {
	// The first "+" starts the build, which holds no "+". The build is
	// checked and then dropped: it has no part in precedence.
	rest, build, hasBuild := strings.Cut(s, "+")
	if hasBuild {
		if _, ok := identifiers(build, false); !ok {
			return semver{}, false
		}
	}
	// The first "-" after the core starts the pre-release, which may hold
	// more hyphens. The core holds none.
	core, pre, hasPre := strings.Cut(rest, "-")
	var v semver
	if hasPre {
		ids, ok := identifiers(pre, true)
		if !ok {
			return semver{}, false
		}
		v.pre = ids
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return semver{}, false
	}
	for _, part := range parts {
		if !numeric(part) || (len(part) > 1 && part[0] == '0') {
			return semver{}, false
		}
	}
	v.major, v.minor, v.patch = parts[0], parts[1], parts[2]
	return v, true
}

// identifiers splits s at dots and checks each identifier. noLeadingZero is
// the rule for a numeric identifier of a pre-release.
func identifiers(s string, noLeadingZero bool) ([]string, bool) {
	ids := strings.Split(s, ".")
	for _, id := range ids {
		if id == "" {
			return nil, false
		}
		for i := 0; i < len(id); i++ {
			ch := id[i]
			if !(ch >= '0' && ch <= '9') && !(ch >= 'a' && ch <= 'z') && !(ch >= 'A' && ch <= 'Z') && ch != '-' {
				return nil, false
			}
		}
		if noLeadingZero && numeric(id) && len(id) > 1 && id[0] == '0' {
			return nil, false
		}
	}
	return ids, true
}

// numeric reports whether s is one or more ASCII digits.
func numeric(s string) bool {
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

// compareNumeric orders two numeric identifiers without leading zeros: the
// longer is the larger, and equal lengths order as text.
func compareNumeric(a, b string) int {
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

// compare returns -1, 0 or 1 by the precedence rule of Semantic Versioning
// 2.0.0, section 11: major, minor and patch numerically; a pre-release
// lower than its release; pre-release identifiers left to right, numeric
// ones numerically and lower than alphanumeric ones, alphanumeric ones in
// ASCII order; and with all shared identifiers equal, the longer list
// higher.
func (v semver) compare(o semver) int {
	for _, pair := range [][2]string{{v.major, o.major}, {v.minor, o.minor}, {v.patch, o.patch}} {
		if c := compareNumeric(pair[0], pair[1]); c != 0 {
			return c
		}
	}
	switch {
	case len(v.pre) == 0 && len(o.pre) == 0:
		return 0
	case len(v.pre) == 0:
		return 1
	case len(o.pre) == 0:
		return -1
	}
	for i := 0; i < len(v.pre) && i < len(o.pre); i++ {
		a, b := v.pre[i], o.pre[i]
		an, bn := numeric(a), numeric(b)
		var c int
		switch {
		case an && bn:
			c = compareNumeric(a, b)
		case an:
			c = -1
		case bn:
			c = 1
		default:
			c = strings.Compare(a, b)
		}
		if c != 0 {
			return c
		}
	}
	switch {
	case len(v.pre) < len(o.pre):
		return -1
	case len(v.pre) > len(o.pre):
		return 1
	}
	return 0
}
