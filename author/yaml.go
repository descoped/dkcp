package author

import (
	"strconv"
	"strings"

	"github.com/descoped/dkcp/document"
)

// This file writes YAML. The core reads YAML and has no writer, and this
// module may not import the YAML library, so the writer here is small and
// closed: it writes mappings with fixed keys, lists, numbers it formats
// itself and text. Every text is a double-quoted scalar on one line with
// everything outside printable Unicode escaped, so no text can end its
// scalar, start a key or open a second document. The writer is never
// trusted for that: what it wrote is read back by the document package and
// compared with what was meant (sameTree), and a difference refuses the
// draft.

// yamlNode is a value to write: yamlText, yamlNumber, yamlList or yamlMap.
type yamlNode interface {
	// inline returns the value when it is written after "key:" or "-" on
	// the same line, and false when it takes lines of its own.
	inline() (string, bool)
	// block writes the value on lines of its own at the indent.
	block(b *strings.Builder, indent int)
}

// yamlText is a text value.
type yamlText string

// yamlNumber is a number, already formatted as a YAML 1.2 core schema
// number.
type yamlNumber string

// yamlList is a sequence.
type yamlList []yamlNode

// yamlMap is a mapping with its entries in order.
type yamlMap []yamlEntry

// yamlEntry is one entry of a mapping. The key is a fixed name from this
// package, never text from a manifest or a model.
type yamlEntry struct {
	key   string
	value yamlNode
}

func (t yamlText) inline() (string, bool)   { return quoteYAML(string(t)), true }
func (n yamlNumber) inline() (string, bool) { return string(n), true }
func (l yamlList) inline() (string, bool)   { return "[]", len(l) == 0 }
func (m yamlMap) inline() (string, bool)    { return "{}", len(m) == 0 }

func (t yamlText) block(*strings.Builder, int)   {}
func (n yamlNumber) block(*strings.Builder, int) {}

func (l yamlList) block(b *strings.Builder, indent int) {
	for _, item := range l {
		pad(b, indent)
		b.WriteString("-")
		if text, ok := item.inline(); ok {
			b.WriteString(" " + text + "\n")
			continue
		}
		if m, isMap := item.(yamlMap); isMap {
			// The first entry of a mapping shares the line of the dash.
			b.WriteString(" ")
			m.entries(b, indent+2, true)
			continue
		}
		b.WriteString("\n")
		item.block(b, indent+2)
	}
}

func (m yamlMap) block(b *strings.Builder, indent int) { m.entries(b, indent, false) }

// entries writes the entries at the indent. With first, the indent of the
// first entry is already written.
func (m yamlMap) entries(b *strings.Builder, indent int, first bool) {
	for i, e := range m {
		if i > 0 || !first {
			pad(b, indent)
		}
		b.WriteString(e.key + ":")
		if text, ok := e.value.inline(); ok {
			b.WriteString(" " + text + "\n")
			continue
		}
		b.WriteString("\n")
		e.value.block(b, indent+2)
	}
}

func pad(b *strings.Builder, n int) {
	for range n {
		b.WriteByte(' ')
	}
}

// writeYAML returns the mapping as one YAML document.
func writeYAML(root yamlMap) []byte {
	var b strings.Builder
	root.block(&b, 0)
	return []byte(b.String())
}

// textOf makes a text value. Bytes that are not UTF-8 become U+FFFD, as a
// JSON decoder does with them, so that what is written is always text.
func textOf(s string) yamlText { return yamlText(strings.ToValidUTF8(s, "\uFFFD")) }

func textsOf(items []string) yamlList {
	out := make(yamlList, len(items))
	for i, item := range items {
		out[i] = textOf(item)
	}
	return out
}

// quoteYAML returns s as a YAML double-quoted scalar on one line. Printable
// characters are written as they are. A quote, a backslash and every
// character that YAML does not allow in a stream, that breaks a line in any
// YAML version or that is not shown are written as escapes.
func quoteYAML(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\r':
			b.WriteString(`\r`)
		case plainInYAML(r):
			b.WriteRune(r)
		case r <= 0xFFFF:
			b.WriteString(`\u` + hexDigits(r, 4))
		default:
			b.WriteString(`\U` + hexDigits(r, 8))
		}
	}
	b.WriteByte('"')
	return b.String()
}

// plainInYAML reports whether r is written as it is inside double quotes.
// The set is narrower than the printable characters of YAML 1.2: the C1
// controls, the line and paragraph separators, the byte order mark and the
// noncharacters are escaped too, because a reader of YAML 1.1 breaks a line
// at three of them and the others are not shown.
func plainInYAML(r rune) bool {
	switch {
	case r < 0x20, r >= 0x7F && r <= 0x9F:
		return false
	case r == 0x2028, r == 0x2029, r == 0xFEFF:
		return false
	case r >= 0xD800 && r <= 0xDFFF:
		return false
	case r&0xFFFE == 0xFFFE, r >= 0xFDD0 && r <= 0xFDEF:
		return false
	}
	return true
}

func hexDigits(r rune, width int) string {
	digits := strconv.FormatInt(int64(r), 16)
	return strings.Repeat("0", width-len(digits)) + strings.ToUpper(digits)
}

// sameTree reports whether the node that was read is the value that was
// written: the same keys in the same order, the same lists, and every
// scalar with the same text and the same way of writing it (quoted for a
// text, plain for a number). It is the check that the writer above wrote
// what it was given and nothing else.
func sameTree(got *document.Node, want yamlNode) bool {
	if got == nil {
		return false
	}
	switch w := want.(type) {
	case yamlText:
		return got.Kind == document.ScalarKind && got.Style == document.DoubleQuoted && got.Tag == "" && got.Text == string(w)
	case yamlNumber:
		return got.Kind == document.ScalarKind && got.Style == document.Plain && got.Tag == "" && got.Text == string(w)
	case yamlList:
		if got.Kind != document.SequenceKind || len(got.Items) != len(w) {
			return false
		}
		for i, item := range w {
			if !sameTree(got.Items[i], item) {
				return false
			}
		}
		return true
	case yamlMap:
		if got.Kind != document.MappingKind || len(got.Entries) != len(w) {
			return false
		}
		for i, e := range w {
			key := got.Entries[i].Key
			if key == nil || key.Kind != document.ScalarKind || key.Text != e.key || !sameTree(got.Entries[i].Value, e.value) {
				return false
			}
		}
		return true
	}
	return false
}
