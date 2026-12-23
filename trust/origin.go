package trust

import (
	"fmt"
	"net/netip"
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
	// not in that form, and one that names a default port (443, 80, 22, 9418), because a scope is compared with
	// it as text: an origin written another way would be outside every scope, and so outside every pin, without
	// anyone seeing why.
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

// schemePorts are the default ports of the schemes a manifest is fetched or cloned with, and defaultPorts is
// the same table by port.
var (
	schemePorts  = map[string]string{"https": "443", "http": "80", "ssh": "22", "git": "9418"}
	defaultPorts = map[string]string{"443": "https", "80": "http", "22": "ssh", "9418": "git"}
)

// originProblem says why an origin value cannot be compared with a scope, or returns "" for a value that can. A
// value must be what [NormalizeOrigin] gives, and must not name the default port of https, http, ssh or git.
//
// An origin has no scheme, so "github.com:443/Acme" may be the https default port written out, which names the
// place that "github.com/Acme" names, or another service on that port (ssh on 443), which does not. The two
// cannot be told apart from the text, so the value is neither rewritten nor compared: the consumer names the
// origin without the port. The same holds for ports 80, 22 and 9418. NormalizeOrigin removes the default port
// of the URL's own scheme, so it gives such an origin only for a URL whose port is the default of another
// scheme, such as "https://host:22/x". Every other port is a part of the origin and makes it a different one.
func originProblem(value string) string {
	normal := NormalizeOrigin(value)
	if normal == "" {
		return fmt.Sprintf("no origin can be read from %q", clip(value))
	}
	// The form to use is named without a default port, so that following the text does not lead to a second
	// refusal.
	authority, rest, _ := strings.Cut(normal, "/")
	usable, scheme := normal, ""
	if i := strings.LastIndex(authority, ":"); i >= 0 && !strings.HasSuffix(authority, "]") {
		if scheme = defaultPorts[authority[i+1:]]; scheme != "" {
			usable = authority[:i]
			if rest != "" {
				usable += "/" + rest
			}
		}
	}
	switch {
	case scheme != "":
		return fmt.Sprintf("the origin %q names port %s, the default port of %s; a scope for the same place is "+
			"written without it, so this origin would be outside every such scope and its pin: give the origin "+
			"as %q", clip(value), authority[strings.LastIndex(authority, ":")+1:], scheme, clip(usable))
	case normal != value:
		return fmt.Sprintf("the origin %q is not in normal form; a scope is compared with it as text, and its "+
			"normal form is %q", clip(value), clip(normal))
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

// OriginOf returns the origin of the URL of a git remote or of a fetch, with its evidence class. It is how a
// caller makes an [Origin] from a URL.
//
// A URL that is there and from which [NormalizeOrigin] reads no origin is not the unknown origin. The unknown
// origin is never pinned, so a URL written in a way this package does not read, such as a host outside ASCII,
// would take a manifest out of every pin. OriginOf keeps such a URL as the value, and [Decide] refuses it with
// origin_not_normalized. Only a remote that is empty, or that is the word "unknown", gives the unknown origin.
func OriginOf(remote string, evidence Evidence) Origin {
	trimmed := strings.Trim(remote, asciiSpace)
	if trimmed == "" {
		return Origin{Value: UnknownOrigin, Evidence: EvidenceNone}
	}
	value := NormalizeOrigin(trimmed)
	if value == "" || value == UnknownOrigin {
		// "https://unknown" names a host, and the bare word is the unknown origin (finding TR5).
		value = trimmed
	}
	return Origin{Value: value, Evidence: evidence}
}

// NormalizeOrigin turns the URL of a git remote, or of a fetched manifest, into an origin string: the host and
// the path, as the place a client of that URL contacts (SPEC.md §16.2, RFC-0018 §4.1). One place has one origin,
// because a scope is compared with an origin as text: a second spelling of a pinned place would be outside the
// pin.
//
//   - The scheme and the credentials are removed. The scp-like remote form "git@github.com:Acme/lib.git" has no
//     scheme; its host and path are joined with a slash, so it gives the origin of the https form.
//   - The host ends at the first "/", "?" or "#" (RFC 3986). Its letters are put in lower case and a trailing
//     dot is removed. An IP address is given in its canonical text.
//   - A port is kept, without leading zeros, and an empty port is removed. A port makes another origin:
//     "git.example:8443/a" is not "git.example/a". The default port of the URL's own scheme is removed: 443 for
//     https, 80 for http, 22 for ssh, 9418 for git. Where one of these four stays, as in "https://host:22/a",
//     [Decide] refuses the origin with a text that says why (see [Origin]).
//   - The query and the fragment are removed: an origin is a host and a path.
//   - The percent-encoding of the path is given one form: an unreserved character is decoded, every other
//     encoded byte gets upper-case digits, and a space or a byte outside ASCII is encoded.
//   - Dot segments of the path, also written as "%2e", are resolved as a client resolves them before it sends
//     the request, so "github.com/Acme/../Evil/lib" is the origin "github.com/Evil/lib" and no scope of Acme
//     covers it.
//   - Trailing slashes and a ".git" suffix are removed from the path. The path keeps its case.
//
// The result is empty, which means no origin, for an input that names no host or that clients read in more than
// one way:
//
//   - a host with a character that no host name has, or with a byte outside ASCII: an internationalised name
//     is given in its "xn--" form, because the mapping clients apply to other spellings needs tables this
//     package does not have;
//   - a host whose last label is a number and that is not an IPv4 address in four decimal numbers, and an IPv6
//     address with a zone;
//   - a port that is not a number from 1 to 65535;
//   - a backslash or an ASCII control character anywhere;
//   - "?" or "#" in an input without a scheme, and "%" in the path of the scp-like form;
//   - a "%" in the path that two hexadecimal digits do not follow, and an encoded "/", backslash or control
//     character ("%2F", "%5C", "%00").
//
// Normalising an origin again gives the same origin.
func NormalizeOrigin(remote string) string {
	s := strings.Trim(remote, asciiSpace)
	for i := 0; i < len(s); i++ {
		if s[i] < ' ' || s[i] == 0x7f || s[i] == '\\' {
			return ""
		}
	}
	schemePort := ""
	if i := schemeEnd(s); i >= 0 {
		// The query and the fragment end the authority and are no part of the origin.
		schemePort = schemePorts[asciiLower(s[:i-len("://")])]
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
			// git sends the path of "git@host:%41cme/lib" as it is written, so there "%41" is three characters,
			// and in "https://host/%41cme/lib" it is an "A". An origin has one reading of "%", the URL's, so
			// no origin is derived from the form that has the other.
			if strings.Contains(path, "%") {
				return ""
			}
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
	// The default port of the scheme names the place the URL names without it (RFC 3986 §6.2.3). Only the
	// scheme says which port that is, so this is the one moment it can be removed.
	if schemePort != "" {
		authority = strings.TrimSuffix(authority, ":"+schemePort)
	}
	if path, ok = percentNormal(path); !ok {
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

// removeDotSegments resolves the "." and ".." segments of a path as RFC 3986 §5.2.4 does. A ".." at the top stays
// at the top. A dot written as "%2e" has been decoded by percentNormal before, so it is a dot here too, as it is
// for a browser.
func removeDotSegments(path string) string {
	if !strings.Contains(path, ".") {
		return path
	}
	segments := strings.Split(path, "/")
	out := segments[:0]
	for _, segment := range segments {
		switch segment {
		case ".":
		case "..":
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
		default:
			out = append(out, segment)
		}
	}
	return strings.Join(out, "/")
}

// percentNormal gives a path the one percent-encoding it has in an origin (RFC 3986 §6.2.2): an unreserved
// character is never encoded, every other encoded byte is written with upper-case hexadecimal digits, and a byte
// that a URL cannot hold as it is, such as a space or a byte outside ASCII, is encoded. So "%41cme" and "Acme"
// are one path, and so are "é" and "%C3%A9" and "%c3%a9". ok is false for a "%" that two hexadecimal digits do
// not follow, and for an encoded "/", backslash or control character.
func percentNormal(path string) (normal string, ok bool) {
	const hex = "0123456789ABCDEF"
	clean := true
	for i := 0; i < len(path) && clean; i++ {
		clean = path[i] != '%' && pathByte(path[i])
	}
	if clean {
		return path, true
	}
	var b strings.Builder
	for i := 0; i < len(path); i++ {
		c := path[i]
		if c == '%' {
			if i+2 >= len(path) || !isHex(path[i+1]) || !isHex(path[i+2]) {
				return "", false
			}
			c = unhex(path[i+1])<<4 | unhex(path[i+2])
			i += 2
			if c == '/' || c == '\\' || c < ' ' || c == 0x7f {
				// An encoded separator is one segment to RFC 3986 and two to a server that decodes it first, so
				// "Acme%2F../Evil" is inside a scope of Acme for one and outside for the other.
				return "", false
			}
			if !unreserved(c) {
				b.WriteByte('%')
				b.WriteByte(hex[c>>4])
				b.WriteByte(hex[c&15])
				continue
			}
		}
		if pathByte(c) {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String(), true
}

// unreserved reports whether c is an unreserved character of RFC 3986: a letter, a digit, "-", ".", "_" or "~".
func unreserved(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~'
}

// pathByte reports whether c may stand as it is in the path of an origin: an unreserved character, a
// sub-delimiter, ":", "@" or the "/" between segments.
func pathByte(c byte) bool {
	return unreserved(c) || strings.IndexByte("!$&'()*+,;=:@/", c) >= 0
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c >= 'a':
		return c - 'a' + 10
	case c >= 'A':
		return c - 'A' + 10
	}
	return c - '0'
}

// hostPort checks the host and the optional port of a URL and returns them in the one spelling an origin has:
// the host in lower case, an IP address in its canonical text, the port without leading zeros.
//
// A host name holds ASCII letters, digits, "-", "." and "_". A name with a byte outside ASCII is refused: clients
// map such a name to an ASCII one before they connect (IDNA; the full-width "ｇithub.com" is github.com), and that
// mapping needs tables this package does not have, so an internationalised name is given in its "xn--" form. An
// IPv6 address is written in
// brackets and is given in the form of RFC 5952, so "[2001:DB8:0:0::1]" and "[2001:db8::1]" are one origin; an
// address with a zone is refused. A host whose last label is a number is an IPv4 address to every client, also
// in forms such as "127.1" and "0x7f.0.0.1", so it must be the usual four decimal numbers or it is refused. A
// port is a number from 1 to 65535.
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
		addr, err := netip.ParseAddr(host[1:end])
		if err != nil || !addr.Is6() || addr.Zone() != "" {
			return "", false
		}
		host = "[" + addr.String() + "]"
	} else {
		if i := strings.Index(authority, ":"); i >= 0 {
			host, port = authority[:i], authority[i+1:]
		}
		// A trailing dot names the same host in the DNS.
		host = asciiLower(strings.TrimRight(host, "."))
		for i := 0; i < len(host); i++ {
			if !isHostByte(host[i]) {
				return "", false
			}
		}
		if numericLabel(host[strings.LastIndex(host, ".")+1:]) {
			addr, err := netip.ParseAddr(host)
			if err != nil || !addr.Is4() || addr.String() != host {
				return "", false
			}
		}
	}
	if host == "" || strings.Trim(port, "0123456789") != "" {
		return "", false
	}
	if port == "" {
		return host, true
	}
	// "0443" is port 443 to every client, so a port has one spelling. Port 0 and a number above 65535 are no
	// port.
	port = strings.TrimLeft(port, "0")
	if port == "" || len(port) > 5 || len(port) == 5 && port > "65535" {
		return "", false
	}
	return host + ":" + port, true
}

// numericLabel reports whether the last label of a host makes the host an IPv4 address for a client: digits
// only, or a hexadecimal number written with 0x (the "ends in a number" rule of the WHATWG URL standard).
func numericLabel(label string) bool {
	if len(label) >= 2 && label[0] == '0' && (label[1] == 'x' || label[1] == 'X') {
		return strings.Trim(label[2:], "0123456789abcdefABCDEF") == ""
	}
	return label != "" && strings.Trim(label, "0123456789") == ""
}

func isHostByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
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
