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
//   - the path and the query are kept exactly as written: no
//     percent-decoding, no dot-segment or trailing-slash normalisation.
//     A query is kept because two queries can name two manifests.
//
// The state is "" for a URL that can be fetched. Otherwise it is
// StateURLNotHTTPS for a URL with any other scheme or with none, and
// StateURLInvalid for an empty URL, one that cannot be parsed, one with no
// host, and one that carries user information: this package sends no
// credentials, and a name before "@" is a common way to disguise a host.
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
		return "", StateURLInvalid, "the url carries user information"
	}
	if strings.Contains(u.Hostname(), "%") {
		// A zone selects an interface of this machine; no public host has one.
		return "", StateURLInvalid, "the host is an address with a zone"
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
		b.WriteByte('?')
		b.WriteString(u.RawQuery)
	}
	return b.String(), "", ""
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
