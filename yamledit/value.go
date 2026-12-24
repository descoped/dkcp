package yamledit

import "strconv"

type valueKind int

const (
	kindInvalid valueKind = iota
	kindString
	kindPlain
	kindSequence
	kindMapping
)

// Value is a value to write into a file: a scalar, a sequence or a mapping.
// The zero Value is invalid and refused with [CodeInvalidValue].
type Value struct {
	kind   valueKind
	text   string
	items  []Value
	fields []Field
}

// Field is one entry of a mapping [Value].
type Field struct {
	Key   string
	Value Value
}

// String is a string scalar. The engine chooses how to write it: plain when
// every YAML reader would read the text back as this string, quoted otherwise,
// and quoted like its sibling strings when those are quoted.
func String(s string) Value { return Value{kind: kindString, text: s} }

// Plain is a scalar written exactly as text, without quotes: a number, a
// boolean, a date, null. The text must be a valid one-line plain scalar. Use
// [String] for text that must stay a string.
func Plain(text string) Value { return Value{kind: kindPlain, text: text} }

// Int is an integer scalar.
func Int(n int64) Value { return Plain(strconv.FormatInt(n, 10)) }

// Bool is a boolean scalar, written true or false.
func Bool(b bool) Value { return Plain(strconv.FormatBool(b)) }

// Seq is a sequence of values.
func Seq(items ...Value) Value {
	return Value{kind: kindSequence, items: append([]Value(nil), items...)}
}

// Strings is a sequence of string scalars.
func Strings(items ...string) Value {
	v := Value{kind: kindSequence, items: make([]Value, len(items))}
	for i, s := range items {
		v.items[i] = String(s)
	}
	return v
}

// Map is a mapping with its entries in the given order.
func Map(fields ...Field) Value {
	return Value{kind: kindMapping, fields: append([]Field(nil), fields...)}
}

// F is one entry of a mapping, for use with [Map].
func F(key string, value Value) Field { return Field{Key: key, Value: value} }

func (v Value) isScalar() bool { return v.kind == kindString || v.kind == kindPlain }

// isScalarSequence reports whether v is a sequence that holds only scalars.
func (v Value) isScalarSequence() bool {
	if v.kind != kindSequence {
		return false
	}
	for _, item := range v.items {
		if !item.isScalar() {
			return false
		}
	}
	return true
}

func (v Value) isEmptyCollection() bool {
	return (v.kind == kindSequence && len(v.items) == 0) || (v.kind == kindMapping && len(v.fields) == 0)
}

// check refuses a value that cannot be written: the zero Value, a mapping
// with a repeated key or a merge key, text of more than MaxBytes in all, or
// nesting deeper than maxDepth. It returns the height of the value: the
// number of levels below its root, 0 for a scalar or an empty collection.
func (v Value) check() (height int, err *Error) {
	budget := MaxBytes
	return v.measure(0, &budget)
}

// measure is check for a value that stands depth levels below the root of
// the value being checked. budget is the text that value may still hold.
func (v Value) measure(depth int, budget *int) (int, *Error) {
	if depth > maxDepth {
		return 0, refuse(CodeTooDeep, "the value nests deeper than "+strconv.Itoa(maxDepth)+" levels")
	}
	spend := func(n int) *Error {
		if *budget -= n; *budget < 0 {
			return refuse(CodeTooLarge, "the value contains more than 8 MiB of text")
		}
		return nil
	}
	height := 0
	below := func(child Value) *Error {
		h, err := child.measure(depth+1, budget)
		height = max(height, h+1)
		return err
	}
	switch v.kind {
	case kindString, kindPlain:
		return 0, spend(len(v.text))
	case kindSequence:
		for _, item := range v.items {
			if err := below(item); err != nil {
				return 0, err
			}
		}
		return height, nil
	case kindMapping:
		seen := make(map[string]bool, len(v.fields))
		for _, field := range v.fields {
			if seen[field.Key] {
				return 0, refuse(CodeInvalidValue, "the mapping has the key "+strconv.Quote(clip(field.Key))+" twice")
			}
			if field.Key == "<<" {
				return 0, refuse(CodeMergeKey, "a merge key cannot be written")
			}
			seen[field.Key] = true
			if err := spend(len(field.Key)); err != nil {
				return 0, err
			}
			if err := below(field.Value); err != nil {
				return 0, err
			}
		}
		return height, nil
	}
	return 0, refuse(CodeInvalidValue, "the zero Value")
}
