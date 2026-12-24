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

// RefusedOrigin is the value recorded for an origin that was refused because it is not in normal form or because
// no origin can be read from the remote. The text itself is not recorded: it can hold a password or a token. The
// value is never an origin in normal form, so a decision made with it is refused again.
const RefusedOrigin = "(refused)"

// Origin is where a manifest was loaded from, with the evidence for it. The zero Origin is the unknown origin.
//
// Pinning accepts any evidence class, because a pin only ever moves a result toward failed. Reaching trusted
// through a scope does not: only asserted and fetched evidence satisfy a scope for that (C13).
type Origin struct {
	// Value is the origin, such as "github.com/Acme/lib": a host and a path, with no scheme. Use
	// [OriginOf] to make one from the URL of a git remote or of a fetch. [Decide] refuses a value that is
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
	// unreadable says why [OriginOf] could read no origin from a remote. It never holds the remote. Such an
	// origin is known, so that it is not the unknown origin, and [Decide] refuses it.
	unreadable string
}

// Known reports whether the origin names a place a scope can match. An origin that [OriginOf] made from a remote
// it could not read is known too: there is a place, and [Decide] refuses to judge a manifest from it.
func (o Origin) Known() bool {
	return o.unreadable != "" || o.Value != "" && o.Value != UnknownOrigin && o.Evidence != EvidenceNone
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

// schemePorts are the schemes a manifest is fetched or cloned with and their default ports, and defaultPorts is
// the same table by port. A URL with another scheme gives no origin.
var (
	schemePorts  = map[string]string{"https": "443", "http": "80", "ssh": "22", "git+ssh": "22", "ssh+git": "22", "git": "9418"}
	defaultPorts = map[string]string{"443": "https", "80": "http", "22": "ssh", "9418": "git"}
)

// otherSchemes are scheme names that are not in schemePorts and that a client may read before a single colon.
var otherSchemes = map[string]bool{"file": true, "ftp": true, "ftps": true, "ws": true, "wss": true}

// originProblem says why an origin value cannot be compared with a scope, or returns "" for a value that can. A
// value must be an origin in normal form, as [NormalizeOrigin] gives it, and must not name the default port of
// https, http, ssh or git.
//
// An origin has no scheme, so "github.com:443/Acme" may be the https default port written out, which names the
// place that "github.com/Acme" names, or another service on that port (ssh on 443), which does not. The two
// cannot be told apart from the text, so the value is neither rewritten nor compared: the consumer names the
// origin without the port. The same holds for ports 80, 22 and 9418. NormalizeOrigin removes the default port
// of the URL's own scheme, so it gives such an origin only for a URL whose port is the default of another
// scheme, such as "https://host:22/x". Every other port is a part of the origin and makes it a different one.
//
// The text never holds the value, which can be a URL with a password. It names the host at most.
func originProblem(value string) string {
	normal, why := canonicalForm(strings.Trim(value, asciiSpace))
	if normal == "" {
		// A URL given where an origin belongs.
		var urlWhy string
		if normal, urlWhy = readRemote(value); strings.Contains(value, "://") || strings.Contains(value, "@") {
			why = urlWhy
		}
	}
	if normal == "" {
		return "no origin can be read from the value" + onHost(value) + ": " + why
	}
	authority, _, _ := strings.Cut(normal, "/")
	port, scheme := "", ""
	if i := strings.LastIndex(authority, ":"); i >= 0 && !strings.HasSuffix(authority, "]") {
		port = authority[i+1:]
		scheme = defaultPorts[port]
	}
	switch {
	case scheme != "":
		return fmt.Sprintf("the origin%s names port %s, the default port of %s; a scope for the same place is "+
			"written without it, so this origin would be outside every such scope and its pin: give the origin "+
			"without the port", onHost(value), port, scheme)
	case normal != value:
		return "the origin" + onHost(value) + " is not in normal form, and a scope is compared with it as text: give " +
			"the host in lower case or an address in its canonical text, and the path, with no scheme, no credentials, " +
			"no .git suffix, no slash at the end and no escape that is not needed"
	}
	return ""
}

// onHost names the host of a refused remote or origin for a message, or returns "" when the host cannot be told
// from the credentials with certainty. Nothing else of such a text is ever shown. A password that holds a "/", a
// "?", a "#" or an "@" makes the text ambiguous, so an "@" anywhere but once before the host shows nothing.
func onHost(s string) string {
	s = strings.Trim(s, asciiSpace)
	if i := schemeEnd(s); i >= 0 {
		s = s[i:]
	}
	authority := s
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		authority = s[:i]
	}
	if strings.Count(s, "@") != strings.Count(authority, "@") || strings.Count(s, "@") > 1 {
		return ""
	}
	host := authority[strings.Index(authority, "@")+1:]
	if end := strings.Index(host, "]"); strings.HasPrefix(host, "[") && end >= 0 {
		host = host[:end+1]
	} else {
		host, _, _ = strings.Cut(host, ":")
	}
	host, ok := hostPort(host)
	if !ok {
		return ""
	}
	return fmt.Sprintf(" on the host %q", clip(host))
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
// origin is never pinned, so a URL written in a way this package does not read would take a manifest out of
// every pin. OriginOf marks such an origin, gives it the value [RefusedOrigin] in place of the remote, which can
// hold a password, and [Decide] refuses it with origin_not_normalized. Only an empty
// remote gives the unknown origin. A remote is itself evidence, so the class none with a remote is read as
// derived, the weakest class that names an origin.
func OriginOf(remote string, evidence Evidence) Origin {
	trimmed := strings.Trim(remote, asciiSpace)
	if trimmed == "" {
		return Origin{Value: UnknownOrigin, Evidence: EvidenceNone}
	}
	if evidence == EvidenceNone || evidence == "" {
		evidence = EvidenceDerived
	}
	value, why := readRemote(trimmed)
	if value == UnknownOrigin {
		// "https://unknown" names a host, and its origin would read as the unknown origin (finding TR5).
		value, why = "", "its origin would be the word for an origin that is not known"
	}
	if value == "" {
		return Origin{Value: RefusedOrigin, Evidence: evidence,
			unreadable: "no origin can be read from the remote" + onHost(trimmed) + ": " + why}
	}
	return Origin{Value: value, Evidence: evidence}
}

// NormalizeOrigin turns the URL of a git remote, or of a fetched manifest, into an origin string: the host and
// the path of the place a client of that URL contacts (SPEC.md §16.2, RFC-0018 §4.1).
//
// A scope is compared with an origin as text. So one place must have one origin, or a second spelling of a
// pinned place is outside its pin; and a URL that two clients read as two places must have none, or a manifest
// fetched from one of them is inside a scope written for the other. The function therefore reads a small set
// of forms exactly and gives no origin, the empty string, for everything else. It does not repair.
//
// The forms:
//
//   - "https://host/path" and "http://host/path", with optional credentials, port, query and fragment. The
//     query and the fragment are removed.
//   - "ssh://host/path", "git://host/path", "git+ssh://host/path" and "ssh+git://host/path", with an optional
//     user and port. git does not read "?" or "#" as the end of the path, so a URL with one gives no origin.
//   - The scp-like form "user@host:path" or "host:path", which git reads as ssh. It gives the origin of the ssh
//     URL. "host:8443/path" gives no origin: git reads the path "8443/path" and other clients a port.
//
// What the origin is:
//
//   - The host in lower case, without a trailing dot. A host name is ASCII: an internationalised name is given in
//     its "xn--" form, because the mapping that clients apply to other spellings needs tables this package does
//     not have. An IP address is in its canonical text, and an IPv4-mapped IPv6 address is the IPv4 address: a
//     client connects to the same place for both.
//   - The port, without leading zeros, unless it is the default port of the scheme (443 for https, 80 for http,
//     22 for ssh, 9418 for git), which is removed. Another port makes another origin.
//   - The path, with one percent-encoding: a letter, a digit, "-", ".", "_" and "~" are never encoded, and a
//     space or a byte outside ASCII always is, with upper-case digits. Trailing slashes and one ".git" suffix are
//     removed. The path keeps its case, and an empty segment inside it stays.
//
// What gives no origin, besides a form that is not in the list:
//
//   - a backslash or an ASCII control character anywhere, raw or percent-encoded;
//   - credentials with a character other than letters, digits, "-", ".", "_" and "~", and more than one "@";
//   - a host with a character no host name has, a host whose last label is a number and that is not an IPv4
//     address in four decimal numbers, an IPv6 address with a zone, a port that is not a number from 1 to 65535;
//   - a path with a "." or ".." segment, also written as "%2e": some clients resolve it before the request and
//     some send it, and servers that merge slashes resolve it differently;
//   - a path with "[" or "]", with a percent-encoded "/", or with a percent-encoded form of a character that
//     also stands for itself ("%40" for "@", "%3A" for ":", "%2B" for "+"): two spellings, and no rule that
//     every server reads them as one;
//   - a "%" that two hexadecimal digits do not follow, and any "%" in the scp-like form, where git sends it as
//     written;
//   - a path that still ends in ".git" after one was removed, or that ends in a dot segment then;
//   - a path over ssh that starts in the home directory of the login user, "~/" or "~user/" for the user of the
//     URL, or "~name/" when the URL has no user: "git@host:Acme/lib" names the same directory without it;
//   - a scheme name before a single colon ("https:/github.com/Acme"), which is a URL to curl and to a browser
//     and the scp-like form to git; and credentials with a password in a text without a scheme.
//
// "git@host:Acme/lib" is relative to a home directory and "ssh://git@host/Acme/lib" starts at the root of the file
// system. They have one origin, because every hosting service serves one repository for both. On a plain ssh host
// they can be two directories.
//
// An origin is not a remote: NormalizeOrigin("github.com/Acme/lib") is empty, because git reads that text as a
// local directory.
func NormalizeOrigin(remote string) string {
	origin, _ := readRemote(remote)
	return origin
}

// The reasons why a text gives no origin. They hold no part of the text.
const (
	whyCharacter   = "it has a backslash or a control character"
	whyScheme      = "its scheme is not https, http, ssh, git, git+ssh or ssh+git"
	whyGitQuery    = `it has a "?" or a "#", which git does not read as the end of the path`
	whyCredentials = `its credentials have a character other than letters, digits, "-", ".", "_" and "~", which clients read in different ways`
	whyNoRemote    = "it is neither a URL nor a remote of the form user@host:path"
	whyAmbiguous   = "clients read it in different ways; write it as a URL with a scheme"
	whyHost        = "its host or its port has a form that clients read in different ways or that no host has"
	whyPath        = `its path has a dot segment, a bracket, a second ".git" or a percent-encoding that servers read in different ways`
	whyHome        = "its path starts in a home directory; write the path relative to it"
)

// readRemote is NormalizeOrigin with the reason why there is no origin.
func readRemote(remote string) (origin, why string) {
	s := strings.Trim(remote, asciiSpace)
	for i := 0; i < len(s); i++ {
		if s[i] < ' ' || s[i] == 0x7f || s[i] == '\\' {
			return "", whyCharacter
		}
	}
	var authority, path, login string
	schemePort, overSSH := "", true
	if i := schemeEnd(s); i >= 0 {
		scheme := asciiLower(s[:i-len("://")])
		port, known := schemePorts[scheme]
		if !known {
			return "", whyScheme
		}
		schemePort, s, overSSH = port, s[i:], port == schemePorts["ssh"]
		switch cut := strings.IndexAny(s, "?#"); {
		case cut < 0:
		case scheme == "https" || scheme == "http":
			s = s[:cut]
		default:
			return "", whyGitQuery
		}
		authority, path, _ = strings.Cut(s, "/")
		if at := strings.LastIndex(authority, "@"); at >= 0 {
			user, password, _ := strings.Cut(authority[:at], ":")
			if !credential(user) || !credential(password) {
				return "", whyCredentials
			}
			authority, login = authority[at+1:], user
		}
	} else {
		host, after, found := strings.Cut(s, ":")
		if !found || strings.ContainsAny(host, "/[") {
			// No colon, or a colon after a slash: a local path to git.
			return "", whyNoRemote
		}
		if strings.ContainsAny(s, "?#%") {
			return "", whyAmbiguous
		}
		user, host, hasUser := strings.Cut(host, "@")
		if !hasUser {
			user, host = "", user
		}
		first, _, _ := strings.Cut(after, "/")
		lower := asciiLower(host)
		_, isScheme := schemePorts[lower]
		switch {
		case !credential(user), strings.Contains(first, "@"):
			return "", whyCredentials
		case !hasUser && (isScheme || otherSchemes[lower]):
			return "", whyAmbiguous
		case !hasUser && first != "" && strings.Trim(first, "0123456789") == "":
			return "", whyAmbiguous
		}
		authority, path, login = host, strings.TrimLeft(after, "/"), user
	}
	authority, ok := hostPort(authority)
	if !ok {
		return "", whyHost
	}
	// The default port of the scheme names the place the URL names without it (RFC 3986 §6.2.3). Only the
	// scheme says which port that is, so this is the one moment it can be removed.
	if schemePort != "" {
		authority = strings.TrimSuffix(authority, ":"+schemePort)
	}
	path, ok = originPath(path)
	switch {
	case !ok:
		return "", whyPath
	case overSSH && inHome(path, login):
		return "", whyHome
	}
	return joinOrigin(authority, path), ""
}

// inHome reports whether an ssh path names the home directory of the login user, the directory that a path in
// the scp-like form is relative to. "~name" is the home directory of another user when the URL names a user, and
// a hosting service can use such names (git@git.sr.ht:~name/lib), so it is a place of its own. Without a user the
// login name is not known. An empty segment before it does not change the directory.
func inHome(path, login string) bool {
	first, _, _ := strings.Cut(strings.TrimLeft(path, "/"), "/")
	name, tilde := strings.CutPrefix(first, "~")
	return tilde && (name == "" || login == "" || name == login)
}

// canonicalOrigin returns the normal form of an origin value: a host, an optional port and a path, with no
// scheme and no credentials. It returns "" for a text that is no origin. A value is in normal form when
// canonicalOrigin returns it unchanged, and what [NormalizeOrigin] gives is in normal form.
func canonicalOrigin(value string) string {
	origin, _ := canonicalForm(value)
	return origin
}

// canonicalForm is canonicalOrigin with the reason why there is no origin.
func canonicalForm(value string) (origin, why string) {
	for i := 0; i < len(value); i++ {
		switch c := value[i]; {
		case c < ' ', c == 0x7f, c == '\\':
			return "", whyCharacter
		case c == '?', c == '#':
			return "", `it has a "?" or a "#"; an origin has no query and no fragment`
		}
	}
	authority, path, _ := strings.Cut(value, "/")
	if strings.HasSuffix(authority, ":") {
		// "https://github.com/Acme" is a URL, and not the host "https" with an empty port.
		return "", whyNoRemote
	}
	authority, ok := hostPort(authority)
	if !ok {
		return "", whyHost
	}
	if path, ok = originPath(path); !ok {
		return "", whyPath
	}
	return joinOrigin(authority, path), ""
}

// joinOrigin joins a checked authority with a path in normal form.
func joinOrigin(authority, path string) string {
	if path == "" {
		return authority
	}
	return authority + "/" + path
}

const asciiSpace = " \t\r\n"

// originPath gives the path of an origin its normal form. ok is false for a path that has none; the doc comment
// of [NormalizeOrigin] lists them.
func originPath(path string) (normal string, ok bool) {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(path); i++ {
		c := path[i]
		encoded := c == '%'
		if encoded {
			if i+2 >= len(path) || !isHex(path[i+1]) || !isHex(path[i+2]) {
				return "", false
			}
			c = unhex(path[i+1])<<4 | unhex(path[i+2])
			i += 2
		}
		switch {
		case c < ' ', c == 0x7f, c == '\\', c == '[', c == ']':
			return "", false
		case unreserved(c), c == '/' && !encoded:
			b.WriteByte(c)
		case pathByte(c) && !encoded:
			b.WriteByte(c)
		case pathByte(c):
			// "%2F", and "%40" for a character that also stands for itself.
			return "", false
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	path = b.String()
	for _, segment := range strings.Split(path, "/") {
		if segment == "." || segment == ".." {
			return "", false
		}
	}
	path = strings.TrimRight(path, "/")
	if hasDotGit(path) {
		path = strings.TrimRight(path[:len(path)-len(".git")], "/")
		last := path[strings.LastIndex(path, "/")+1:]
		if hasDotGit(path) || last == "." || last == ".." {
			// "lib.git.git" would lose a suffix on every pass, and "...git" would become a dot segment.
			return "", false
		}
	}
	return path, true
}

// hasDotGit reports whether the path ends in ".git", in any case.
func hasDotGit(path string) bool {
	return len(path) >= 4 && asciiLower(path[len(path)-4:]) == ".git"
}

// credential reports whether a user name or a password of a URL is one every client reads the same way: empty,
// or letters, digits, "-", ".", "_" and "~". git decodes the credentials of an ssh URL before it looks for the
// host, and takes a bracket in them as the host, so anything else gives no origin.
func credential(s string) bool {
	for i := 0; i < len(s); i++ {
		if !unreserved(s[i]) {
			return false
		}
	}
	return true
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
// IPv4-mapped address is the IPv4 address it maps, so "[::ffff:192.0.2.1]" is "192.0.2.1"; an address with a zone
// is refused. A host whose last label is a number is an IPv4 address to every client, also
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
		if host = "[" + addr.String() + "]"; addr.Is4In6() {
			host = addr.Unmap().String()
		}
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
