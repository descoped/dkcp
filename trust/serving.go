package trust

import (
	"fmt"
	"strings"

	"github.com/descoped/dkcp/manifest"
)

// servingBinding applies C22 (SPEC.md §3.12): a manifest retrieved over HTTP(S) from a URL that its own
// serving.manifest list does not hold is not tiered above known. It returns the reason of the cap and a text
// that names the retrieval URL and the declared list, or "" when no cap applies.
//
// An absent list makes no assertion. A list that is present and empty asserts that no URL is authoritative, so
// every retrieval is outside it. A serving block or a list that is written and cannot be read limits like an
// empty one: the field limits, and an unreadable limit is read as the most restrictive value.
func servingBinding(m *manifest.Manifest, retrievedFrom string) (Reason, string) {
	if retrievedFrom == "" {
		// Read from a file or a checkout: governed by origin evidence, not by this rule.
		return "", ""
	}
	if m == nil {
		return ReasonServingBindingUnchecked, fmt.Sprintf("retrieved from %s and no parsed manifest was given, so "+
			"serving.manifest could not be read", shownURL(retrievedFrom))
	}
	var declared []string
	switch {
	case m.Serving.IsAbsent():
		return "", ""
	case m.Serving.IsInvalid():
	default:
		list := m.Serving.Value().Manifest
		if list.IsAbsent() {
			return "", ""
		}
		declared = list.Value()
	}
	if MatchServingURL(retrievedFrom, declared) {
		return "", ""
	}
	shown := make([]string, 0, len(declared))
	for i, entry := range declared {
		if i == 8 {
			shown = append(shown, "...")
			break
		}
		shown = append(shown, shownURL(entry))
	}
	return ReasonServingURLNotDeclared, fmt.Sprintf("retrieved from %s, which is not in serving.manifest [%s]",
		shownURL(retrievedFrom), strings.Join(shown, ", "))
}

// assertsServing reports whether the manifest has a serving.manifest list, or one that cannot be read.
func assertsServing(m *manifest.Manifest) bool {
	return m != nil && (m.Serving.IsInvalid() || !m.Serving.Value().Manifest.IsAbsent())
}

// shownURL gives a URL for a message: the scheme, the host, the port and the path, in quotes. C22 requires the
// text to name the retrieval URL. Credentials, the query and the fragment are left out, because each can hold a
// secret and none has a part in the comparison. A text whose host cannot be told is not shown at all.
//
// The credentials end where a client ends them: at the last "@" before the first "/", "?" or "#". An "@" in the
// path is part of the path, as in "/gh/acme/kcp@1.0/knowledge.yaml". onHost is stricter, because nobody has
// connected to the refused text it reads.
func shownURL(raw string) string {
	const unreadable = "a URL that cannot be read"
	i := schemeEnd(raw)
	if i < 0 {
		return unreadable
	}
	rest := raw[i:]
	if cut := strings.IndexAny(rest, "?#"); cut >= 0 {
		rest = rest[:cut]
	}
	authority, path, slash := strings.Cut(rest, "/")
	authority = authority[strings.LastIndex(authority, "@")+1:]
	if _, ok := hostPort(authority); !ok {
		return unreadable
	}
	if slash {
		path = "/" + path
	}
	return fmt.Sprintf("%q", clip(raw[:i]+authority+path))
}

// MatchServingURL reports whether the URL a manifest was retrieved from, after redirects, is one of the URLs its
// serving.manifest list declares (SPEC.md §3.12). Two URLs match when their scheme, host and path are equal after
// the scheme and the host are put in lower case, a default port :443 is removed, and the query and the fragment
// are dropped. The path is compared exactly: no percent-decoding, no trailing-slash rule, no dot segments, no
// wildcard and no prefix.
//
// Only an https entry can match, because a serving entry must be https. A URL with credentials, with no host or
// with another scheme matches nothing.
func MatchServingURL(retrieved string, declared []string) bool {
	key, ok := servingURLKey(retrieved)
	if !ok {
		return false
	}
	for _, entry := range declared {
		if entryKey, ok := servingURLKey(entry); ok && entryKey == key {
			return true
		}
	}
	return false
}

// servingURLKey returns the part of an https URL that serving entries are compared on.
func servingURLKey(raw string) (string, bool) {
	i := strings.Index(raw, "://")
	if i <= 0 || asciiLower(raw[:i]) != "https" {
		return "", false
	}
	rest := raw[i+3:]
	end := strings.IndexAny(rest, "/?#")
	authority, tail := rest, ""
	if end >= 0 {
		authority, tail = rest[:end], rest[end:]
	}
	if authority == "" || strings.Contains(authority, "@") {
		return "", false
	}
	host := strings.TrimSuffix(asciiLower(authority), ":443")
	if host == "" {
		return "", false
	}
	path := tail
	if cut := strings.IndexAny(path, "?#"); cut >= 0 {
		path = path[:cut]
	}
	return "https://" + host + path, true
}
