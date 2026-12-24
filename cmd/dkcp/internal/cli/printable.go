package cli

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// printable returns s as it is safe to write to a terminal on one line.
//
// A value that came from outside (a stored query, a unit id, a name from a
// manifest) is data, and a terminal treats some of its bytes as commands.
// Three kinds are written as visible escapes:
//
//   - every byte that is not part of valid UTF-8, as \xNN. A terminal may
//     read such a byte in an 8-bit character set, where 0x9b starts a control
//     sequence;
//   - the C0 controls, DEL and the C1 controls (U+0000 to U+001F, U+007F,
//     U+0080 to U+009F), as \xNN with the code point's value. ESC and the C1
//     control U+009B start control sequences; a line feed would forge a line;
//   - the characters that reorder or hide text, as \u{NNNN}: the
//     bidirectional controls, which are the directional marks (U+061C,
//     U+200E, U+200F) and the embeddings, overrides and isolates (U+202A to
//     U+202E, U+2066 to U+2069), and the line and paragraph separators
//     (U+2028, U+2029).
//
// All other text is returned unchanged, so a backslash in the value is not
// escaped: the result is for reading, not for parsing back.
func printable(s string) string {
	clean := true
	for i := 0; i < len(s) && clean; {
		r, size := utf8.DecodeRuneInString(s[i:])
		clean = !(r == utf8.RuneError && size == 1) && !isControl(r) && !isReordering(r)
		i += size
	}
	if clean {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case isControl(r):
			fmt.Fprintf(&b, `\x%02x`, r)
		case isReordering(r):
			fmt.Fprintf(&b, `\u{%04x}`, r)
		default:
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

// isControl reports whether r is a C0 control, DEL or a C1 control.
func isControl(r rune) bool {
	return r < 0x20 || (r >= 0x7f && r <= 0x9f)
}

// isReordering reports whether r changes the direction of the text around
// it, or breaks the line without being a control character: the Unicode
// property Bidi_Control, and the line and paragraph separators. A
// directional mark is invisible and moves the punctuation and digits next
// to it, so it is in the set with the overrides.
func isReordering(r rune) bool {
	return r == 0x061c || r == 0x200e || r == 0x200f ||
		(r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) || r == 0x2028 || r == 0x2029
}

// terminalSafeJSON returns JSON text with the characters of [printable]
// written as \uNNNN escapes. encoding/json escapes the C0 controls and
// U+2028 and U+2029 itself and replaces invalid UTF-8 with U+FFFD; DEL, the
// C1 controls and the directional characters it writes as they are, and
// they would reach the terminal of whoever prints the JSON. Outside a
// string JSON has only ASCII, so every such character is inside one, and
// the escape denotes the same string.
func terminalSafeJSON(text []byte) []byte {
	var out []byte // nil until the first character that needs an escape
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRune(text[i:])
		if r == 0x7f || (r >= 0x80 && r <= 0x9f) || isReordering(r) {
			if out == nil {
				out = append(make([]byte, 0, len(text)+16), text[:i]...)
			}
			out = fmt.Appendf(out, `\u%04x`, r)
		} else if out != nil {
			out = append(out, text[i:i+size]...)
		}
		i += size
	}
	if out == nil {
		return text
	}
	return out
}
