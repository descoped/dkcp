package validate

import (
	"strings"
	"time"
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

func list(values []string) string { return strings.Join(values, ", ") }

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

// isDate reports whether s is a calendar date written YYYY-MM-DD.
func isDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil && len(s) == len("2006-01-02")
}

// moment is a point or a day on the time line, read from a temporal field.
type moment struct {
	// start and end bound the value: equal for a datetime, the first and
	// the last instant of the UTC day for a date.
	start, end time.Time
}

// parseMoment reads an ISO 8601 date or datetime. A date means the whole UTC
// day. A datetime without a zone is read as UTC.
func parseMoment(s string) (moment, bool) {
	if isDate(s) {
		day, _ := time.Parse("2006-01-02", s)
		return moment{start: day, end: day.Add(24*time.Hour - time.Nanosecond)}, true
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02T15:04"} {
		if t, err := time.Parse(layout, s); err == nil {
			return moment{start: t, end: t}, true
		}
	}
	return moment{}, false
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

// isSemver reports whether v has the MAJOR.MINOR.PATCH core of Semantic
// Versioning 2.0.0, with an optional pre-release and build part.
func isSemver(v string) bool {
	core := v
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		core = v[:i]
		if i == len(v)-1 {
			return false
		}
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return false
	}
	for _, p := range parts {
		if p == "" || (len(p) > 1 && p[0] == '0') {
			return false
		}
		for i := 0; i < len(p); i++ {
			if p[i] < '0' || p[i] > '9' {
				return false
			}
		}
	}
	return true
}
