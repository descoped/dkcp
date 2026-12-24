package federation

import (
	"net/url"
	"strconv"
	"strings"
)

// Identity returns the form of a manifest URL that the visited set compares
// (SPEC §3.6: "a visited set of resolved manifest URLs"). Two entries with
// the same Identity are the same manifest and are fetched once. It is also
// the URL that is requested.
//
// The specification gives no rule for comparing two manifest URLs. The rule
// here is the one it gives for serving.manifest (§3.12), without the part
// that drops the query:
//
//   - the scheme and the host are lower-cased;
//   - a port of 443 is removed, and any other port is written without
//     leading zeros;
//   - the fragment is removed, because it is never sent to a server;
//   - an empty path is "/";
//   - a path in URL form is kept as written: no percent-decoding, no change
//     to the letter case of an escape, no dot-segment or trailing-slash
//     normalisation. So /a%2fb and /a%2Fb are two identities, and so are
//     /%41 and /A, although RFC 3986 calls each pair equivalent: a server
//     may answer them differently, and reading one manifest twice costs one
//     fetch within the limits, where reading two manifests as one would
//     lose one of them;
//   - a byte that cannot stand in a URL path as written (a space, a
//     quotation mark, "<", ">", a byte outside ASCII and the like) is
//     percent-encoded with upper-case hexadecimal digits. That is the
//     request an HTTP client sends for it, so "/a b" and "/a%20b" are one
//     identity;
//   - the query is kept exactly as written, because two queries can name
//     two manifests. It is sent as written, so a query that could not be is
//     refused: one with a space, a byte outside ASCII or a "%" that does
//     not start an escape.
//
// A host is compared as text. An internationalised name written in Unicode
// and the same name written with "xn--" labels are two identities.
//
// The state is "" for a URL that can be fetched. Otherwise it is
// StateURLNotHTTPS for a URL with any other scheme or with none, and
// StateURLInvalid for an empty URL, one that cannot be parsed, one with no
// host, one with a port outside 1 to 65535, one with a query that cannot be
// sent as written, and one that carries user information: this package
// sends no credentials, and a name before "@" is a common way to disguise a
// host.
func Identity(raw string) (identity string, state State, detail string) {
	if raw == "" {
		return "", StateURLInvalid, "no url"
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", StateURLInvalid, "the url cannot be parsed"
	}
	if !strings.EqualFold(u.Scheme, "https") {
		if u.Scheme == "" {
			return "", StateURLNotHTTPS, "the url has no scheme"
		}
		return "", StateURLNotHTTPS, "the scheme is " + strings.ToLower(u.Scheme)
	}
	if u.Opaque != "" || u.Hostname() == "" {
		return "", StateURLInvalid, "the url has no host"
	}
	if u.User != nil {
		return "", StateURLInvalid, "the url contains user information"
	}
	if strings.Contains(u.Hostname(), "%") {
		// A zone selects an interface of this machine; no public host has one.
		return "", StateURLInvalid, "the host is an IP address with a zone"
	}
	// A port is a number from 1 to 65535. It is compared as a number, so
	// that 0443 and 443 are one server and one manifest.
	port := 0
	if text := u.Port(); text != "" {
		n, err := strconv.ParseUint(text, 10, 16)
		if err != nil || n == 0 {
			return "", StateURLInvalid, "the port is not a number from 1 to 65535"
		}
		port = int(n)
	}
	var b strings.Builder
	b.WriteString("https://")
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		// An IPv6 literal keeps its brackets.
		host = "[" + host + "]"
	}
	b.WriteString(host)
	if port != 0 && port != 443 {
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(port))
	}
	if path := u.EscapedPath(); path == "" {
		b.WriteByte('/')
	} else {
		b.WriteString(path)
	}
	if u.RawQuery != "" || u.ForceQuery {
		if !sendable(u.RawQuery) {
			return "", StateURLInvalid, "the query cannot be sent as written"
		}
		b.WriteByte('?')
		b.WriteString(u.RawQuery)
	}
	return b.String(), "", ""
}

// sendable reports whether a query can go into a request line as written:
// printable ASCII with no space, and every "%" followed by two hexadecimal
// digits. The path needs no such check: it is encoded where it must be.
func sendable(query string) bool {
	for i := 0; i < len(query); i++ {
		switch c := query[i]; {
		case c <= ' ' || c >= 0x7f:
			return false
		case c == '%':
			if i+2 >= len(query) || !isHex(query[i+1]) || !isHex(query[i+2]) {
				return false
			}
			i += 2
		}
	}
	return true
}

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

// SignatureURL returns where the signature envelope of a manifest fetched
// from manifestURL is looked for: "at the manifest URL with .sig appended"
// (SPEC §16.2a). The suffix is added to the path, so a query stays a query:
// the envelope of https://h/k.yaml?ref=v2 is at https://h/k.yaml.sig?ref=v2.
// It returns "" when manifestURL is not an https URL.
func SignatureURL(manifestURL string) string {
	identity, state, _ := Identity(manifestURL)
	if state != "" {
		return ""
	}
	path, query, hasQuery := strings.Cut(identity, "?")
	if hasQuery {
		return path + ".sig?" + query
	}
	return path + ".sig"
}
