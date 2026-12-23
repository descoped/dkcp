package document

import (
	"math"
	"strconv"
	"strings"
)

// Kind is the kind of a YAML node.
type Kind uint8

const (
	// ScalarKind is a single value: text, a number, a boolean or null.
	ScalarKind Kind = iota + 1
	// MappingKind is a mapping from keys to values.
	MappingKind
	// SequenceKind is a list.
	SequenceKind
)

// String returns "scalar", "mapping" or "sequence".
func (k Kind) String() string {
	switch k {
	case ScalarKind:
		return "scalar"
	case MappingKind:
		return "mapping"
	case SequenceKind:
		return "sequence"
	}
	return "unknown"
}

// Style is how a scalar was written in the source.
type Style uint8

const (
	// Plain is an unquoted scalar. Only a plain scalar can be a boolean, a
	// number or null.
	Plain Style = iota
	// SingleQuoted is a scalar in single quotes.
	SingleQuoted
	// DoubleQuoted is a scalar in double quotes.
	DoubleQuoted
	// Literal is a block scalar introduced by "|".
	Literal
	// Folded is a block scalar introduced by ">".
	Folded
)

// The explicit tags a document may carry: the tags of the YAML 1.2 core
// schema. Every other tag is refused when the document is read.
const (
	TagString   = "!!str"
	TagBool     = "!!bool"
	TagInt      = "!!int"
	TagFloat    = "!!float"
	TagNull     = "!!null"
	TagMapping  = "!!map"
	TagSequence = "!!seq"
)

// Node is one node of a parsed document. A node is read-only: an alias in the
// source makes two parents share one node.
//
// A scalar keeps the text that was written, after YAML unquoting and
// unescaping, and nothing else. The YAML loader's guess at its type is
// dropped; Bool, Int, Float and IsNull apply the YAML 1.2 core schema to the
// text on request, so the caller decides the type from the field it is
// reading.
type Node struct {
	// Kind says which of the other fields are in use.
	Kind Kind
	// Line and Column are the 1-based position of the node in the source.
	Line, Column int

	// Text is the source text of a scalar.
	Text string
	// Style is how a scalar was written.
	Style Style
	// Tag is the explicit tag written on the node, in short form ("!!str"),
	// or empty when none was written.
	Tag string

	// Entries are the entries of a mapping, in source order.
	Entries []Entry
	// Items are the items of a sequence.
	Items []*Node
}

// Entry is one key and value of a mapping. The key is always a scalar.
type Entry struct {
	Key, Value *Node
}

// Quoted reports whether a scalar was written in quotes or as a block scalar,
// which makes it text whatever it looks like.
func (n *Node) Quoted() bool { return n != nil && n.Kind == ScalarKind && n.Style != Plain }

// Get returns the value of a mapping entry, or nil when the node is not a
// mapping or has no such key.
func (n *Node) Get(key string) *Node {
	if n == nil || n.Kind != MappingKind {
		return nil
	}
	for _, e := range n.Entries {
		if e.Key.Text == key {
			return e.Value
		}
	}
	return nil
}

// resolvable reports whether the scalar may be read as the type the tag
// names: it is plain and untagged, or it carries that tag explicitly.
func (n *Node) resolvable(tag string) bool {
	if n == nil || n.Kind != ScalarKind {
		return false
	}
	if n.Tag != "" {
		return n.Tag == tag
	}
	return n.Style == Plain
}

// IsNull reports whether the node is a YAML 1.2 null: an empty plain scalar,
// "~", "null", "Null" or "NULL".
func (n *Node) IsNull() bool {
	if n == nil {
		return false
	}
	if n.Kind == ScalarKind && n.Tag == TagNull {
		return true
	}
	if !n.resolvable(TagNull) {
		return false
	}
	switch n.Text {
	case "", "~", "null", "Null", "NULL":
		return true
	}
	return false
}

// Bool reads the node as a YAML 1.2 boolean. Only the plain scalars true,
// True, TRUE, false, False and FALSE are booleans; the YAML 1.1 words yes,
// no, on and off are text.
func (n *Node) Bool() (value, ok bool) {
	if !n.resolvable(TagBool) {
		return false, false
	}
	switch n.Text {
	case "true", "True", "TRUE":
		return true, true
	case "false", "False", "FALSE":
		return false, true
	}
	return false, false
}

// Int reads the node as a YAML 1.2 core schema integer: decimal with an
// optional sign, octal as 0o17 or hexadecimal as 0x1F. A leading zero is
// decimal, so 010 is ten.
func (n *Node) Int() (int64, bool) {
	if !n.resolvable(TagInt) {
		return 0, false
	}
	t := n.Text
	switch {
	case strings.HasPrefix(t, "0o"):
		if !all(t[2:], isOctal) {
			return 0, false
		}
		return parseInt(t[2:], 8)
	case strings.HasPrefix(t, "0x"):
		if !all(t[2:], isHex) {
			return 0, false
		}
		return parseInt(t[2:], 16)
	}
	digits := t
	if len(digits) > 0 && (digits[0] == '+' || digits[0] == '-') {
		digits = digits[1:]
	}
	if !all(digits, isDigit) {
		return 0, false
	}
	return parseInt(t, 10)
}

// parseInt returns 0 and false for a number outside the int64 range.
func parseInt(digits string, base int) (int64, bool) {
	v, err := strconv.ParseInt(digits, base, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// Float reads the node as a finite YAML 1.2 core schema number: an integer
// or a decimal with an optional exponent. Infinity and not-a-number are not
// values of any manifest field and give false.
func (n *Node) Float() (float64, bool) {
	if !n.resolvable(TagFloat) && !n.resolvable(TagInt) {
		return 0, false
	}
	if v, ok := n.asInt(); ok {
		return float64(v), true
	}
	if !isCoreFloat(n.Text) {
		return 0, false
	}
	v, err := strconv.ParseFloat(n.Text, 64)
	if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, false
	}
	return v, true
}

// asInt is Int without the tag check, for a node already known to be
// readable as a number.
func (n *Node) asInt() (int64, bool) {
	c := *n
	c.Tag, c.Style = "", Plain
	return c.Int()
}

// Value converts the node to plain Go values by the YAML 1.2 core schema:
// map[string]any, []any, string, bool, int64, float64 or nil. It is meant for
// fields the caller has no declared type for.
func (n *Node) Value() any {
	if n == nil {
		return nil
	}
	switch n.Kind {
	case MappingKind:
		m := make(map[string]any, len(n.Entries))
		for _, e := range n.Entries {
			m[e.Key.Text] = e.Value.Value()
		}
		return m
	case SequenceKind:
		s := make([]any, len(n.Items))
		for i, it := range n.Items {
			s[i] = it.Value()
		}
		return s
	}
	if n.IsNull() {
		return nil
	}
	if b, ok := n.Bool(); ok {
		return b
	}
	if n.resolvable(TagInt) {
		if i, ok := n.Int(); ok {
			return i
		}
	}
	if n.resolvable(TagFloat) {
		if f, ok := n.Float(); ok {
			return f
		}
	}
	return n.Text
}

// isCoreFloat matches the finite part of the core schema's float pattern:
// [-+]? ( \. [0-9]+ | [0-9]+ ( \. [0-9]* )? ) ( [eE] [-+]? [0-9]+ )?
func isCoreFloat(t string) bool {
	i := 0
	if i < len(t) && (t[i] == '+' || t[i] == '-') {
		i++
	}
	intDigits := 0
	for i < len(t) && isDigit(t[i]) {
		i++
		intDigits++
	}
	fracDigits := 0
	if i < len(t) && t[i] == '.' {
		i++
		for i < len(t) && isDigit(t[i]) {
			i++
			fracDigits++
		}
	}
	if intDigits == 0 && fracDigits == 0 {
		return false
	}
	if i < len(t) && (t[i] == 'e' || t[i] == 'E') {
		i++
		if i < len(t) && (t[i] == '+' || t[i] == '-') {
			i++
		}
		expDigits := 0
		for i < len(t) && isDigit(t[i]) {
			i++
			expDigits++
		}
		if expDigits == 0 {
			return false
		}
	}
	return i == len(t)
}

func all(s string, f func(byte) bool) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !f(s[i]) {
			return false
		}
	}
	return true
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
func isOctal(c byte) bool { return c >= '0' && c <= '7' }
func isHex(c byte) bool {
	return isDigit(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
