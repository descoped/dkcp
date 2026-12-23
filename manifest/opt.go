package manifest

import (
	"reflect"

	"github.com/descoped/descoped-kcp/document"
)

// Opt is a field of a manifest in one of three states:
//
//   - absent: the field was not written, or was written as null;
//   - set: the field was written with a value of the right type;
//   - invalid: the field was written with a value of the wrong type.
//
// An invalid field is treated as absent everywhere a value is needed, and its
// source text is kept so a tool can show what was written. This is the rule
// the spec gives for booleans (SPEC §2.1) applied to every type.
type Opt[T any] struct {
	// An absent field is a nil pointer, so a struct of many optional fields
	// costs one word per field that was not written. A manifest is mostly
	// absent fields, and a hostile one can declare very many units.
	box *optBox[T]
}

// optBox holds a field that was written. It is never changed once an Opt
// points at it, so copies of the Opt can share it.
type optBox[T any] struct {
	value   T
	invalid bool
	raw     string
	line    int
	column  int
}

// Some returns a set field with the given value. It is for building a
// manifest in code, such as in tests.
func Some[T any](v T) Opt[T] { return Opt[T]{box: &optBox[T]{value: v}} }

// Get returns the value and true when the field is set.
func (o Opt[T]) Get() (T, bool) {
	if o.IsSet() {
		return o.box.value, true
	}
	var zero T
	return zero, false
}

// Value returns the value, or the zero value of T when the field is not set.
func (o Opt[T]) Value() T {
	v, _ := o.Get()
	return v
}

// Or returns the value, or def when the field is not set.
func (o Opt[T]) Or(def T) T {
	if o.IsSet() {
		return o.box.value
	}
	return def
}

// IsSet reports whether the field was written with a valid value.
func (o Opt[T]) IsSet() bool { return o.box != nil && !o.box.invalid }

// IsAbsent reports whether the field was not written, or written as null.
func (o Opt[T]) IsAbsent() bool { return o.box == nil }

// IsInvalid reports whether the field was written with a value of the wrong
// type.
func (o Opt[T]) IsInvalid() bool { return o.box != nil && o.box.invalid }

// Raw returns what was written in an invalid field: the source text of a
// scalar, or "mapping" or "sequence". It is empty for other states.
func (o Opt[T]) Raw() string {
	if o.box == nil {
		return ""
	}
	return o.box.raw
}

// Pos returns the 1-based source position of the value. Both are zero when
// the field is absent or was built in code.
func (o Opt[T]) Pos() (line, column int) {
	if o.box == nil {
		return 0, 0
	}
	return o.box.line, o.box.column
}

// optional is how the decoder and Map reach an Opt of any type.
type optional interface {
	elemType() reflect.Type
	set(v reflect.Value, n *document.Node)
	setInvalid(n *document.Node)
	// get returns the value as a reflect.Value and whether the field is set.
	get() (reflect.Value, bool)
}

func (o *Opt[T]) elemType() reflect.Type { return reflect.TypeFor[T]() }

func (o *Opt[T]) set(v reflect.Value, n *document.Node) {
	value, _ := v.Interface().(T)
	o.box = &optBox[T]{value: value, line: n.Line, column: n.Column}
}

func (o *Opt[T]) setInvalid(n *document.Node) {
	raw := n.Kind.String()
	if n.Kind == document.ScalarKind {
		raw = n.Text
	}
	o.box = &optBox[T]{invalid: true, raw: raw, line: n.Line, column: n.Column}
}

func (o *Opt[T]) get() (reflect.Value, bool) {
	if !o.IsSet() {
		return reflect.Value{}, false
	}
	// A copy, so that a caller can never reach into the shared box.
	return reflect.ValueOf(o.box.value), true
}

// firstSet returns a when it is set and b otherwise. It is the rule for a
// unit field that falls back to a root default.
func firstSet[T any](a, b Opt[T]) Opt[T] {
	if a.IsSet() {
		return a
	}
	return b
}
