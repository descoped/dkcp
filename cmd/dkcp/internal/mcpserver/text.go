package mcpserver

import (
	"mime"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// uriScheme is the scheme of every resource the server lists, as in the
// reference server.
const uriScheme = "knowledge"

// indexName is the last segment of the manifest index URI.
const indexName = "manifest"

// fallbackSlug is used when a project name has no letter or digit, so that
// the URI still has a host.
const fallbackSlug = "kcp"

// projectSlug turns a project name into the host part of the resource URIs.
// It gives the same result as the reference server (lower case, every run
// of characters outside a-z and 0-9 becomes one hyphen, hyphens at the ends
// are dropped) for every input that gives a non-empty slug there.
func projectSlug(project string) string {
	var b strings.Builder
	pendingHyphen := false
	write := func(c byte) {
		if pendingHyphen && b.Len() > 0 {
			b.WriteByte('-')
		}
		pendingHyphen = false
		b.WriteByte(c)
	}
	for _, r := range project {
		// U+0130 lower-cases to "i" followed by a combining dot in
		// JavaScript and to a plain "i" in Go. Follow the reference server.
		if r == '\u0130' {
			write('i')
			pendingHyphen = true
			continue
		}
		r = unicode.ToLower(r)
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			write(byte(r))
		} else {
			pendingHyphen = true
		}
	}
	if b.Len() == 0 {
		return fallbackSlug
	}
	return b.String()
}

// indexURI is the URI of the manifest index.
func indexURI(slug string) string {
	return uriScheme + "://" + slug + "/" + indexName
}

// unitURI is the URI of a unit. An id that follows SPEC.md §4.2 is written
// as it is, as the reference server does; any other character is
// percent-encoded so that the result is always a valid URI.
func unitURI(slug, id string) string {
	return uriScheme + "://" + slug + "/" + url.PathEscape(id)
}

// mimeOf returns the MIME type of a unit, text/plain when none is resolved.
func mimeOf(u Unit) string {
	if u.MIMEType == "" {
		return "text/plain"
	}
	return u.MIMEType
}

// isText reports whether data of the given MIME type is returned as text.
// It must be valid UTF-8 and of a textual type; everything else is binary.
func isText(mimeType string, data []byte) bool {
	if !utf8.Valid(data) {
		return false
	}
	base, _, err := mime.ParseMediaType(mimeType)
	if err != nil {
		return false
	}
	switch {
	case strings.HasPrefix(base, "text/"):
		return true
	case strings.HasSuffix(base, "+json"), strings.HasSuffix(base, "+yaml"), strings.HasSuffix(base, "+xml"):
		return true
	}
	switch base {
	case "application/json", "application/yaml", "application/x-yaml", "application/xml",
		"application/toml", "application/javascript", "application/graphql":
		return true
	}
	return false
}

// clean makes a manifest string safe to show in a listing: control
// characters become spaces and the text is cut to max code points. The
// result is still untrusted text; this only bounds it.
func clean(s string, max int) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n == max {
			b.WriteString("...")
			break
		}
		if r == utf8.RuneError || unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			r = ' '
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

// nonNil returns an empty slice for a nil one, so that JSON shows [] and
// never null.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
