package trust

import "strings"

// Evidence is the evidence class of an origin: who controls the bytes the origin was read from (SPEC.md §16.2,
// RFC-0019 §4.1).
type Evidence string

const (
	// EvidenceAsserted: the consumer or its harness named the origin, as with an --origin argument.
	EvidenceAsserted Evidence = "asserted"
	// EvidenceFetched: the origin is the URL the consumer's own channel fetched the manifest from.
	EvidenceFetched Evidence = "fetched"
	// EvidenceDerived: the origin was read from the checkout's own .git/config, bytes the producer of the
	// directory controls.
	EvidenceDerived Evidence = "derived"
	// EvidenceNone: no origin could be derived.
	EvidenceNone Evidence = "none"
)

// UnknownOrigin is the value recorded for a manifest with no derivable origin. No scope matches it: an origin
// with this value is the unknown origin whatever evidence comes with it, so a scope domain "unknown" can never
// be satisfied by a manifest that has no origin.
const UnknownOrigin = "unknown"

// Origin is where a manifest was loaded from, with the evidence for it. The zero Origin is the unknown origin.
//
// Pinning accepts any evidence class, because a pin only ever moves a result toward failed. Reaching trusted
// through a scope does not: only asserted and fetched evidence satisfy a scope for that (C13).
type Origin struct {
	// Value is the origin, such as "github.com/Acme/lib": a host and a path, with no scheme. Use
	// [NormalizeOrigin] to make one from the URL of a git remote or of a fetch.
	Value string
	// Evidence is the evidence class.
	Evidence Evidence
	// Corroborated says the evidence is fetched only because a derived origin was fetched and its manifest
	// compared equal (kcp render --corroborate). A trusted tier that rests on it gives standing-context
	// eligibility only to units with a verified content hash (C14).
	Corroborated bool
}

// Known reports whether the origin names a place a scope can match.
func (o Origin) Known() bool {
	return o.Value != "" && o.Value != UnknownOrigin && o.Evidence != EvidenceNone
}

// effective returns the origin as the rules use it. An origin with no value or with evidence none is the unknown
// origin, whatever else it holds. An evidence class that is not one of the four is read as derived, the weakest
// class that still names an origin: its pins apply and it cannot raise a tier.
func (o Origin) effective() Origin {
	if !o.Known() {
		return Origin{Value: UnknownOrigin, Evidence: EvidenceNone}
	}
	switch o.Evidence {
	case EvidenceAsserted, EvidenceFetched, EvidenceDerived:
	default:
		o.Evidence = EvidenceDerived
	}
	if o.Evidence != EvidenceFetched {
		o.Corroborated = false
	}
	return o
}

// escalates reports whether the evidence may satisfy a scope for the trusted tier (C13).
func (o Origin) escalates(allowDerived bool) bool {
	switch o.Evidence {
	case EvidenceAsserted, EvidenceFetched:
		return true
	case EvidenceDerived:
		return allowDerived
	}
	return false
}

// NormalizeOrigin turns the URL of a git remote, or of a fetched manifest's repository, into an origin string:
// the scheme and the credentials are removed, the host is put in lower case, and trailing slashes and a .git
// suffix are removed from the path (SPEC.md §16.2, RFC-0018 §4.1). The path keeps its case.
//
// The scp-like remote form "git@github.com:Acme/lib.git" has no scheme; its host and path are joined with a
// slash, so it gives the same origin as the https form, "github.com/Acme/lib". A port is kept as written, and an
// empty port is removed. Only ASCII letters are put in lower case, so no other byte of the input changes.
//
// The result is empty when the input has no host, or a host with white space, a control character or a port
// that is not a number. Normalising an origin again gives the same origin.
func NormalizeOrigin(remote string) string {
	s := strings.Trim(remote, asciiSpace)
	if i := schemeEnd(s); i >= 0 {
		s = s[i:]
	} else if host, path, ok := scpLike(s); ok {
		s = host + "/" + path
	}
	authority, path, _ := strings.Cut(s, "/")
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		authority = authority[at+1:]
	}
	authority, ok := hostPort(authority)
	if !ok {
		return ""
	}
	for {
		trimmed := strings.TrimRight(path, "/"+asciiSpace)
		if len(trimmed) >= 4 && asciiLower(trimmed[len(trimmed)-4:]) == ".git" {
			trimmed = trimmed[:len(trimmed)-4]
		}
		if trimmed == path {
			break
		}
		path = trimmed
	}
	if path == "" {
		return authority
	}
	return authority + "/" + path
}

const asciiSpace = " \t\r\n"

// hostPort checks the host and the optional port of a URL and returns them with the host in lower case. An
// IPv6 address is written in brackets.
func hostPort(authority string) (string, bool) {
	for i := 0; i < len(authority); i++ {
		if authority[i] <= ' ' || authority[i] == 0x7f {
			return "", false
		}
	}
	host, port := authority, ""
	if strings.HasPrefix(authority, "[") {
		end := strings.Index(authority, "]")
		if end < 0 {
			return "", false
		}
		host, port = authority[:end+1], authority[end+1:]
		if port != "" && port[0] != ':' {
			return "", false
		}
		port = strings.TrimPrefix(port, ":")
	} else if i := strings.Index(authority, ":"); i >= 0 {
		host, port = authority[:i], authority[i+1:]
	}
	if host == "" || strings.Trim(port, "0123456789") != "" {
		return "", false
	}
	if port == "" {
		return asciiLower(host), true
	}
	return asciiLower(host) + ":" + port, true
}

// asciiLower puts the ASCII letters of s in lower case and leaves every other byte as it is. Host names and
// scheme names are ASCII; Unicode case folding would also turn the Kelvin sign into "k" and the long s into "s".
func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 'A' && c <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if b[j] >= 'A' && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

// schemeEnd returns the index after "scheme://" at the start of s, or -1 when s does not start with a scheme.
func schemeEnd(s string) int {
	i := strings.Index(s, "://")
	if i <= 0 {
		return -1
	}
	for j := 0; j < i; j++ {
		c := s[j]
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		if letter || j > 0 && (c >= '0' && c <= '9' || c == '+' || c == '.' || c == '-') {
			continue
		}
		return -1
	}
	return i + 3
}

// scpLike splits the remote form "[user@]host:path". It is not that form when a slash comes before the colon,
// or the host or the path is empty. Without a user, "host:8443/team/lib" is read as a host with a port, so that
// an origin that is already normalised stays as it is.
func scpLike(s string) (host, path string, ok bool) {
	before, after, found := strings.Cut(s, ":")
	if !found || before == "" || after == "" || before[0] == '[' || strings.ContainsAny(before, "/"+asciiSpace) {
		return "", "", false
	}
	if !strings.Contains(before, "@") {
		first, _, _ := strings.Cut(after, "/")
		if first != "" && strings.Trim(first, "0123456789") == "" {
			return "", "", false
		}
	}
	return before, strings.TrimLeft(after, "/"), true
}
