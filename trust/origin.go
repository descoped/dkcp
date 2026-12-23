package trust

import (
	"fmt"
	"strings"
)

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
	// [NormalizeOrigin] to make one from the URL of a git remote or of a fetch. [Decide] refuses a value that is
	// not in that form, because a scope is compared with it as text: an origin written another way would be
	// outside every scope, and so outside every pin, without anyone seeing why.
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

// originProblem says why an origin value cannot be compared with a scope, or returns "" for a value that can. A
// value must be what [NormalizeOrigin] gives, and must not name port 443.
//
// Port 443 is the one port refused. An origin has no scheme, so "github.com:443/Acme" may be the https default
// port written out, which names the place that "github.com/Acme" names, or another service on that port, which
// does not. The two cannot be told apart from the text, so the value is neither rewritten nor compared: the
// consumer names the origin without the port, or asserts the one it means. Every other port is a part of the
// origin and makes it a different one.
func originProblem(value string) string {
	normal := NormalizeOrigin(value)
	switch {
	case normal == "":
		return fmt.Sprintf("no origin can be read from %q", clip(value))
	case normal != value:
		return fmt.Sprintf("the origin %q is not in normal form; a scope is compared with it as text, and its "+
			"normal form is %q", clip(value), clip(normal))
	}
	authority, _, _ := strings.Cut(value, "/")
	if host, isDefault := strings.CutSuffix(authority, ":443"); isDefault {
		return fmt.Sprintf("the origin %q names port 443, the default port of https; a scope for the same place "+
			"is written without it, so this origin would be outside every such scope and its pin: give the origin "+
			"as %q", clip(value), clip(host+value[len(authority):]))
	}
	return ""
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

// NormalizeOrigin turns the URL of a git remote, or of a fetched manifest, into an origin string: the host and
// the path, as the place a client of that URL contacts (SPEC.md §16.2, RFC-0018 §4.1).
//
//   - The scheme and the credentials are removed. The scp-like remote form "git@github.com:Acme/lib.git" has no
//     scheme; its host and path are joined with a slash, so it gives the origin of the https form.
//   - The host ends at the first "/", "?" or "#" (RFC 3986). Its ASCII letters are put in lower case and a
//     trailing dot is removed. A port is kept as written, and an empty port is removed. A port makes another
//     origin: "git.example:8443/a" is not "git.example/a". That holds for ":443" too, which is kept here and
//     which [Decide] refuses with a text that says why (see [Origin]).
//   - The query and the fragment are removed: an origin is a host and a path.
//   - Dot segments of the path, also written as "%2e", are resolved as a client resolves them before it sends
//     the request, so "github.com/Acme/../Evil/lib" is the origin "github.com/Evil/lib" and no scope of Acme
//     covers it.
//   - Trailing slashes and a ".git" suffix are removed from the path. The path keeps its case.
//
// The result is empty, which means no origin, when the input has no host, when the host has a character that
// no host name has or a port that is not a number, when the input holds a backslash or an ASCII control
// character anywhere, and when an input without a scheme holds "?" or "#": clients disagree on what such a URL
// names. Normalising an origin again gives the same
// origin.
func NormalizeOrigin(remote string) string {
	s := strings.Trim(remote, asciiSpace)
	for i := 0; i < len(s); i++ {
		if s[i] < ' ' || s[i] == 0x7f || s[i] == '\\' {
			return ""
		}
	}
	if i := schemeEnd(s); i >= 0 {
		// The query and the fragment end the authority and are no part of the origin.
		s = s[i:]
		if cut := strings.IndexAny(s, "?#"); cut >= 0 {
			s = s[:cut]
		}
	} else {
		// Without a scheme there is no query: git reads "a?@host:path" as the user "a?" at the host, and a
		// reader of URLs reads "a" as the host. No origin is derived from a text that names two places.
		if strings.ContainsAny(s, "?#") {
			return ""
		}
		if host, path, ok := scpLike(s); ok {
			s = host + "/" + path
		}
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
		next := strings.TrimRight(removeDotSegments(path), "/"+asciiSpace)
		if len(next) >= 4 && asciiLower(next[len(next)-4:]) == ".git" {
			next = next[:len(next)-4]
		}
		if next == path {
			break
		}
		path = next
	}
	if path == "" {
		return authority
	}
	return authority + "/" + path
}

const asciiSpace = " \t\r\n"

// removeDotSegments resolves the "." and ".." segments of a path as RFC 3986 §5.2.4 does. A segment written with
// "%2e" for a dot is a dot segment too, as it is for a browser. A ".." at the top stays at the top.
func removeDotSegments(path string) string {
	if !strings.Contains(path, ".") && !strings.Contains(path, "%2") {
		return path
	}
	segments := strings.Split(path, "/")
	out := segments[:0]
	for _, segment := range segments {
		switch dots(segment) {
		case 1:
		case 2:
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
		default:
			out = append(out, segment)
		}
	}
	return strings.Join(out, "/")
}

// dots returns 1 for the segment "." and 2 for "..", with each dot written as "." or "%2e", and 0 for any other
// segment.
func dots(segment string) int {
	n := 0
	for len(segment) > 0 {
		switch {
		case segment[0] == '.':
			segment = segment[1:]
		case len(segment) >= 3 && segment[0] == '%' && segment[1] == '2' && (segment[2] == 'e' || segment[2] == 'E'):
			segment = segment[3:]
		default:
			return 0
		}
		if n++; n > 2 {
			return 0
		}
	}
	return n
}

// hostPort checks the host and the optional port of a URL and returns them with the host in lower case. A host
// name holds letters, digits, "-", "." and "_", and bytes outside ASCII; an IPv6 address is written in brackets.
func hostPort(authority string) (string, bool) {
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
		for i := 1; i < len(host)-1; i++ {
			if c := host[i]; !(isHostByte(c) || c == ':') {
				return "", false
			}
		}
	} else {
		if i := strings.Index(authority, ":"); i >= 0 {
			host, port = authority[:i], authority[i+1:]
		}
		// A trailing dot names the same host in the DNS.
		host = strings.TrimRight(host, ".")
		for i := 0; i < len(host); i++ {
			if !isHostByte(host[i]) {
				return "", false
			}
		}
	}
	if host == "" || host == "[]" || strings.Trim(port, "0123456789") != "" {
		return "", false
	}
	if port == "" {
		return asciiLower(host), true
	}
	return asciiLower(host) + ":" + port, true
}

func isHostByte(c byte) bool {
	return c >= 0x80 || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		c == '-' || c == '.' || c == '_'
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
