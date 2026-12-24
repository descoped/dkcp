package mcpserver

import (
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

// maxMIMETypeBytes bounds a MIME type. RFC 6838 allows 127 characters for
// the type and 127 for the subtype.
const maxMIMETypeBytes = 255

// mimeOf returns the MIME type of a unit: text/plain when the unit has
// none, and application/octet-stream when it has one that is not a type.
//
// The type comes from the manifest and stands in the resource list, in
// every result and in a line the server writes itself. It is used only when
// it is "type/subtype", both tokens of RFC 9110 section 5.6.2, and at most
// maxMIMETypeBytes long; its parameters are dropped. A token has no space,
// no bracket and no control character, so the type cannot end the server's
// line or add one.
func mimeOf(u Unit) string {
	if u.MIMEType == "" {
		return "text/plain"
	}
	base, _, _ := strings.Cut(u.MIMEType, ";")
	base = strings.Trim(base, " \t")
	if len(base) > maxMIMETypeBytes {
		return unknownMIMEType
	}
	main, sub, found := strings.Cut(base, "/")
	if !found || !isToken(main) || !isToken(sub) {
		return unknownMIMEType
	}
	return strings.ToLower(base)
}

// unknownMIMEType is the type of content whose own type is not usable.
const unknownMIMEType = "application/octet-stream"

// isToken reports whether s is a token of RFC 9110 section 5.6.2.
func isToken(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0:
		default:
			return false
		}
	}
	return s != ""
}

// isText reports whether data of the given type, as mimeOf returns it, is
// returned as text.
// It must be valid UTF-8 and of a textual type; everything else is binary.
func isText(mimeType string, data []byte) bool {
	if !utf8.Valid(data) {
		return false
	}
	base := mimeType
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

// clean makes text from a manifest or a client safe to put in a listing or
// in a sentence of the server. The result is still untrusted text; clean
// only bounds it and takes out what a person who reads it cannot see.
//
// These become one space each:
//
//   - every control character (Unicode category Cc), the line breaks and ESC
//     among them;
//   - the line separator U+2028 and the paragraph separator U+2029 (Zl, Zp);
//   - U+FFFD and every byte that is not valid UTF-8.
//
// These are removed, see isInvisible: format characters, other characters
// that Unicode says to show as nothing, and variation selectors. An emoji
// that is a sequence held together by U+200D therefore falls apart into its
// parts; that is the price of a rule without exceptions.
//
// Nothing is escaped, so every other character is as it was. What is left
// is cut to max code points, with "..." after a cut, and has no space at
// either end.
func clean(s string, max int) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if isInvisible(r) {
			continue
		}
		if n == max {
			b.WriteString("...")
			break
		}
		if r == utf8.RuneError || unicode.In(r, unicode.Cc, unicode.Zl, unicode.Zp) {
			r = ' '
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

// isInvisible reports whether r is a character that is shown as nothing or
// that changes how the text around it is shown:
//
//   - category Cf: the directional marks, embeddings, overrides and isolates,
//     the zero width characters, the byte order mark, the soft hyphen
//     (U+00AD) and the assigned tag characters (U+E0001, U+E0020 to U+E007F);
//   - Other_Default_Ignorable_Code_Point: the combining grapheme joiner, the
//     Hangul fillers and the rest of the tag block and its plane;
//   - Variation_Selector.
func isInvisible(r rune) bool {
	return r > unicode.MaxASCII &&
		unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// maxLoggedRunes bounds a value from the catalog in the log: an id, or the
// text of an error.
const maxLoggedRunes = 200

// logged is clean for the log. An id or an error of the catalog can have any
// length and hold any character; the log of an operator is read in a
// terminal, and its handler is one the caller chose.
func logged(s string) string { return clean(s, maxLoggedRunes) }

// cleanList is clean for each of at most maxListItems strings. The result
// is never nil.
func cleanList(items []string, max int) []string {
	if len(items) > maxListItems {
		items = items[:maxListItems]
	}
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = clean(it, max)
	}
	return out
}

// nonNil returns an empty slice for a nil one, so that JSON shows [] and
// never null.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
