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
	value  T
	state  optState
	raw    string
	line   int
	column int
}

type optState uint8

const (
	optAbsent optState = iota
	optSet
	optInvalid
)

// Some returns a set field with the given value. It is for building a
// manifest in code, such as in tests.
func Some[T any](v T) Opt[T] { return Opt[T]{value: v, state: optSet} }

// Get returns the value and true when the field is set.
func (o Opt[T]) Get() (T, bool) { return o.value, o.state == optSet }

// Value returns the value, or the zero value of T when the field is not set.
func (o Opt[T]) Value() T { return o.value }

// Or returns the value, or def when the field is not set.
func (o Opt[T]) Or(def T) T {
	if o.state == optSet {
		return o.value
	}
	return def
}

// IsSet reports whether the field was written with a valid value.
func (o Opt[T]) IsSet() bool { return o.state == optSet }

// IsAbsent reports whether the field was not written, or written as null.
func (o Opt[T]) IsAbsent() bool { return o.state == optAbsent }

// IsInvalid reports whether the field was written with a value of the wrong
// type.
func (o Opt[T]) IsInvalid() bool { return o.state == optInvalid }

// Raw returns what was written in an invalid field: the source text of a
// scalar, or "mapping" or "sequence". It is empty for other states.
func (o Opt[T]) Raw() string { return o.raw }

// Pos returns the 1-based source position of the value. Both are zero when
// the field is absent or was built in code.
func (o Opt[T]) Pos() (line, column int) { return o.line, o.column }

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
	o.value, _ = v.Interface().(T)
	o.state = optSet
	o.raw = ""
	o.line, o.column = n.Line, n.Column
}

func (o *Opt[T]) setInvalid(n *document.Node) {
	var zero T
	o.value = zero
	o.state = optInvalid
	o.line, o.column = n.Line, n.Column
	if n.Kind == document.ScalarKind {
		o.raw = n.Text
	} else {
		o.raw = n.Kind.String()
	}
}

func (o *Opt[T]) get() (reflect.Value, bool) {
	return reflect.ValueOf(&o.value).Elem(), o.state == optSet
}

// firstSet returns a when it is set and b otherwise. It is the rule for a
// unit field that falls back to a root default.
func firstSet[T any](a, b Opt[T]) Opt[T] {
	if a.IsSet() {
		return a
	}
	return b
}
