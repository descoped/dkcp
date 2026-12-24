package yamledit

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// otherTypes matches every plain scalar that some YAML reader resolves to a
// type other than string. It is the union of the YAML 1.1 type set (which
// PyYAML, SnakeYAML and older parsers still use) and the YAML 1.2 core
// schema, so a string written plain is read back as a string everywhere.
var otherTypes = regexp.MustCompile(`^(?:` + strings.Join([]string{
	`~|null|Null|NULL`,
	`y|Y|yes|Yes|YES|n|N|no|No|NO|true|True|TRUE|false|False|FALSE|on|On|ON|off|Off|OFF`,
	`[-+]?[0-9][0-9_]*`, // decimal and YAML 1.1 octal
	`[-+]?0b[0-1_]+|[-+]?0x[0-9a-fA-F_]+|[-+]?0o[0-7_]+`, // binary, hexadecimal, YAML 1.2 octal
	`[-+]?[0-9][0-9_]*(?::[0-5]?[0-9])+(?:\.[0-9_]*)?`,   // sexagesimal
	`[-+]?(?:[0-9][0-9_]*)?\.[0-9_]*(?:[eE][-+]?[0-9]+)?`,
	`[-+]?[0-9][0-9_]*(?:\.[0-9_]*)?[eE][-+]?[0-9]+`,
	`[-+]?\.(?:inf|Inf|INF)|\.(?:nan|NaN|NAN)`,
	`[0-9]{4}-[0-9]{1,2}-[0-9]{1,2}`,
	`[0-9]{4}-[0-9]{1,2}-[0-9]{1,2}(?:[Tt]|[ \t]+)[0-9]{1,2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]*)?(?:[ \t]*(?:Z|[-+][0-9]{1,2}(?::?[0-9]{2})?))?`,
	`<<|=`,
}, "|") + `)$`)

// printable reports whether r may appear unescaped in a scalar the engine
// writes. Tabs, line breaks and the byte order mark are left out on purpose:
// they are written as escapes in a double-quoted scalar.
func printable(r rune) bool {
	switch {
	case r == utf8.RuneError, r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f:
		return false
	case r == 0x2028, r == 0x2029, r == 0xfeff, r == 0xfffe, r == 0xffff:
		return false
	case r >= 0xd800 && r <= 0xdfff:
		return false
	case r == 0x200c, r == 0x200d, r == 0xfe0e, r == 0xfe0f:
		return true
	case unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point):
		return false
	}
	return true
}

func allPrintable(s string) bool {
	for _, r := range s {
		if !printable(r) {
			return false
		}
	}
	return true
}

// plainSyntax reports whether s can be written as a one-line plain scalar
// that every parser reads back as the same characters. It is stricter than
// YAML requires: a doubtful string is quoted instead.
func plainSyntax(s string, flow bool) bool {
	if s == "" || !allPrintable(s) {
		return false
	}
	if s[0] == ' ' || s[len(s)-1] == ' ' || s[len(s)-1] == ':' {
		return false
	}
	switch s[0] {
	case '?', ':', ',', '[', ']', '{', '}', '#', '&', '*', '!', '|', '>', '\'', '"', '%', '@', '`':
		return false
	case '-':
		if len(s) == 1 || s[1] == ' ' || strings.HasPrefix(s, "---") {
			return false
		}
	case '.':
		if strings.HasPrefix(s, "...") {
			return false
		}
	}
	if strings.Contains(s, ": ") || strings.Contains(s, " #") {
		return false
	}
	if flow && strings.ContainsAny(s, ",[]{}") {
		return false
	}
	return true
}

// plainString reports whether the string s can be written plain: the syntax
// allows it and no reader would take it for another type.
func plainString(s string, flow bool) bool {
	return plainSyntax(s, flow) && !otherTypes.MatchString(s)
}

// singleQuotable reports whether s can be written in single quotes on one line.
func singleQuotable(s string) bool { return allPrintable(s) }

func singleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// doubleQuote writes s in double quotes on one line. Every string has this
// form: what cannot appear as itself is written as an escape.
func doubleQuote(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		case 0:
			b.WriteString(`\0`)
		case 0x07:
			b.WriteString(`\a`)
		case 0x08:
			b.WriteString(`\b`)
		case 0x0b:
			b.WriteString(`\v`)
		case 0x0c:
			b.WriteString(`\f`)
		case 0x1b:
			b.WriteString(`\e`)
		case 0x85:
			b.WriteString(`\N`)
		case 0x2028:
			b.WriteString(`\L`)
		case 0x2029:
			b.WriteString(`\P`)
		default:
			switch {
			case printable(r):
				b.WriteRune(r)
			case r < 0x100:
				b.WriteString(`\x` + hex(int(r), 2))
			case r < 0x10000:
				b.WriteString(`\u` + hex(int(r), 4))
			default:
				b.WriteString(`\U` + hex(int(r), 8))
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func hex(n, width int) string {
	s := strconv.FormatInt(int64(n), 16)
	return strings.Repeat("0", max(0, width-len(s))) + strings.ToUpper(s)
}

// literalBody splits s into the content lines of a literal block scalar and
// the number of line feeds that end it. ok is false when s has no literal
// form the engine writes: it is empty, has a character that needs an escape,
// or a line that ends in a space (which would introduce trailing white space).
// indicator is true when the first line starts with a space, so the block
// needs an indentation indicator.
func literalBody(s string) (lines []string, trailing int, indicator, ok bool) {
	body := strings.TrimRight(s, "\n")
	trailing = len(s) - len(body)
	if body == "" || body[0] == '\n' {
		return nil, 0, false, false
	}
	lines = strings.Split(body, "\n")
	for _, line := range lines {
		if !allPrintable(line) || strings.HasSuffix(line, " ") {
			return nil, 0, false, false
		}
	}
	return lines, trailing, lines[0][0] == ' ', true
}
