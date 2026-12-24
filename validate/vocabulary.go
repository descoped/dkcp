package validate

import (
	"strings"

	"github.com/descoped/dkcp/temporal"
)

// The vocabularies of the specification. An unknown value never makes a
// manifest invalid unless a rule says so; it is reported as a warning.
var (
	kinds             = []string{"knowledge", "schema", "service", "policy", "executable", "skill", "playbook"}
	scopes            = []string{"global", "project", "module"}
	audiences         = []string{"human", "agent", "developer", "architect", "operator", "devops"}
	formats           = []string{"markdown", "pdf", "openapi", "json-schema", "jupyter", "html", "asciidoc", "rst", "vtt", "yaml", "json", "csv", "text"}
	updateFrequencies = []string{"hourly", "daily", "weekly", "monthly", "rarely", "never"}
	accessLevels      = []string{"public", "authenticated", "restricted"}
	sensitivities     = []string{"public", "internal", "confidential", "restricted"}
	indexingModes     = []string{"open", "read-only", "no-train", "none"}
	relationshipTypes = []string{"enables", "context", "supersedes", "contradicts", "depends_on", "governs"}
	permissions       = []string{"initiative", "requires_approval", "denied"}
	authorityLevels   = []string{"observe", "explain", "suggest", "prepare", "commit"}
	hashAlgorithms    = []string{"sha256", "sha384", "sha512"}

	verificationStatuses = []string{"rumored", "declared", "observed", "verified", "deprecated"}
	discoverySources     = []string{"manual", "web_traversal", "openapi", "llm_inference", "manifest-self-description"}

	modalities         = []string{"prose", "table", "code", "list", "diagram", "reference", "mixed"}
	structureDensities = []string{"sparse", "normal", "dense"}

	loadStrategies  = []string{"eager", "lazy", "never"}
	priorities      = []string{"critical", "supplementary", "reference"}
	hintDensities   = []string{"dense", "standard", "verbose"}
	estimateMethods = []string{"measured", "estimated"}

	authMethodTypes     = []string{"none", "oauth2", "api_key", "bearer_token", "spiffe", "did", "http_signature"}
	approvalMechanisms  = []string{"oauth_consent", "uma", "custom"}
	manifestRelations   = []string{"child", "foundation", "governs", "peer", "archive"}
	versionPolicies     = []string{"exact", "minimum", "compatible"}
	onFailureValues     = []string{"skip", "warn", "degrade"}
	stepOnFailureValues = []string{"abort", "continue", "escalate"}
	escalationTriggers  = []string{"requires_approval", "insufficient_authority_level", "confidence_below_threshold"}
	onStaleValues       = []string{"warn", "degrade", "block"}
	paymentTiers        = []string{"free", "metered", "subscription"}
	paymentMethodTypes  = []string{"free", "x402", "meter", "subscription"}
	backoffValues       = []string{"linear", "exponential", "none"}
	signingMethods      = []string{"jws", "http_signature"}
)

// hexDigits is the length of a digest in hexadecimal, by algorithm.
var hexDigits = map[string]int{"sha256": 64, "sha384": 96, "sha512": 128}

func contains(list []string, value string) bool {
	for _, v := range list {
		if v == value {
			return true
		}
	}
	return false
}

// vocabulary is a list of values for a message. It is joined only when the
// message is built, which is not the case for a diagnostic over the limit.
type vocabulary []string

func (v vocabulary) String() string { return strings.Join(v, ", ") }

func list(values []string) vocabulary { return values }

func isHTTPS(url string) bool {
	return len(url) > len("https://") && strings.EqualFold(url[:len("https://")], "https://")
}

// isLocalID reports whether id matches ^[a-z0-9.\-]+$, the pattern of a unit
// id and of a federation entry id (SPEC §4.2, §3.6).
func isLocalID(id string) bool {
	if id == "" {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !(c >= 'a' && c <= 'z') && !(c >= '0' && c <= '9') && c != '.' && c != '-' {
			return false
		}
	}
	return true
}

// isQualifiedID reports whether id is one or more prefixes and a unit id,
// joined by colons, each part matching the id pattern. It is the form of a
// unit id after composition (SPEC §3.11).
func isQualifiedID(id string) bool {
	for part := range strings.SplitSeq(id, ":") {
		if !isLocalID(part) {
			return false
		}
	}
	return true
}

// isAlias reports whether a matches ^[a-z0-9][a-z0-9._-]*$ (SPEC §4.2a).
func isAlias(a string) bool {
	if a == "" {
		return false
	}
	for i := 0; i < len(a); i++ {
		c := a[i]
		alnum := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		if !alnum && (i == 0 || (c != '.' && c != '_' && c != '-')) {
			return false
		}
	}
	return true
}

func isHex(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'f') && !(c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// isDate reports whether s is a calendar date written YYYY-MM-DD, by the
// rule of package temporal.
func isDate(s string) bool {
	b, err := temporal.ParseBound(s)
	return err == nil && b.IsDate()
}

// versionKnown reports whether v is a version of the specification this
// package knows: 0.1 to SpecVersion, without 0.15, which was never a spec
// version (SPEC §6.1).
func versionKnown(v string) bool {
	minor, ok := strings.CutPrefix(v, "0.")
	if !ok || minor == "" || len(minor) > 2 || (len(minor) == 2 && minor[0] == '0') {
		return false
	}
	n := 0
	for i := 0; i < len(minor); i++ {
		if minor[i] < '0' || minor[i] > '9' {
			return false
		}
		n = n*10 + int(minor[i]-'0')
	}
	return n >= 1 && n <= 34 && n != 15
}

// isSemver reports whether v is a version by the grammar of Semantic
// Versioning 2.0.0 (semver.org, "Backus-Naur Form Grammar for Valid SemVer
// Versions"):
//
//	<valid semver> ::= <version core>
//	                 | <version core> "-" <pre-release>
//	                 | <version core> "+" <build>
//	                 | <version core> "-" <pre-release> "+" <build>
//
// The core is three numeric identifiers joined by dots. A pre-release and a
// build are one or more identifiers joined by dots, each of ASCII letters,
// digits and hyphens and never empty. A numeric identifier, in the core or
// in a pre-release, has no leading zero; a build identifier may have one.
func isSemver(v string) bool {
	// The first "+" starts the build, and a build holds no "+".
	rest, build, hasBuild := strings.Cut(v, "+")
	if hasBuild && !semverIdentifiers(build, false) {
		return false
	}
	// The first "-" after the core starts the pre-release, which may hold
	// more hyphens. The core holds none.
	core, pre, hasPre := strings.Cut(rest, "-")
	if hasPre && !semverIdentifiers(pre, true) {
		return false
	}
	parts := strings.SplitN(core, ".", 4)
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if !semverNumeric(part) {
			return false
		}
	}
	return true
}

// semverIdentifiers reports whether s is one or more identifiers joined by
// dots. noLeadingZero applies the rule for numeric pre-release identifiers.
func semverIdentifiers(s string, noLeadingZero bool) bool {
	for {
		id, rest, more := strings.Cut(s, ".")
		if id == "" {
			return false
		}
		digitsOnly := true
		for i := 0; i < len(id); i++ {
			ch := id[i]
			switch {
			case ch >= '0' && ch <= '9':
			case (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '-':
				digitsOnly = false
			default:
				return false
			}
		}
		if noLeadingZero && digitsOnly && len(id) > 1 && id[0] == '0' {
			return false
		}
		if !more {
			return true
		}
		s = rest
	}
}

// semverNumeric reports whether s is a numeric identifier: 0, or digits
// with no leading zero.
func semverNumeric(s string) bool {
	if s == "" || (len(s) > 1 && s[0] == '0') {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
