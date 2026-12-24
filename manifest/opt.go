package manifest

import (
	"reflect"

	"github.com/descoped/dkcp/document"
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

// optBox holds a field that was written. This package never changes one
// once an Opt points at it, so copies of the Opt can share it.
//
// A value that is a list is a Go slice, and Get hands out that slice, not a
// copy: copying the units of a large manifest at every call would cost more
// than reading them. A caller must treat it as read-only, like any slice it
// does not own. Its capacity equals its length, so an append by a caller
// copies and never writes into the shared array.
type optBox[T any] struct {
	value   T
	invalid bool
	// dropped is the number of entries a list left out for their type.
	dropped int
	raw     string
	line    int
	column  int
}

// Some returns a set field with the given value. It is for building a
// manifest in code, such as in tests.
func Some[T any](v T) Opt[T] { return Opt[T]{box: &optBox[T]{value: v}} }

// With returns a set field that holds v and keeps what o records about the
// source: its position and the number of list entries that were left out.
// It is for a package that rewrites a value, such as composition, which
// puts a prefix on the ids in a list: built with Some, the new field would
// claim that the list is complete when the author's list was not.
func (o Opt[T]) With(v T) Opt[T] { return o.with(v) }

// with returns a set field that holds v at the source position of o.
func (o Opt[T]) with(v T) Opt[T] {
	b := &optBox[T]{value: v}
	if o.box != nil {
		b.line, b.column, b.dropped = o.box.line, o.box.column, o.box.dropped
	}
	return Opt[T]{box: b}
}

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

// Dropped returns the number of entries of a list field that were left out
// because they had the wrong type. The value holds the entries that were
// readable. A list that grants or limits must not be trusted to be complete
// when Dropped is not zero: what the author wrote there is unknown, so a
// deny list may be narrower and a list of sources shorter than intended.
// It is zero for a field that is not a list.
func (o Opt[T]) Dropped() int {
	if o.box == nil {
		return 0
	}
	return o.box.dropped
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
	set(v reflect.Value, n *document.Node, dropped int)
	setInvalid(n *document.Node)
	// get returns the value as a reflect.Value and whether the field is set.
	get() (reflect.Value, bool)
	// replace makes the field hold v at the position it already has.
	replace(v reflect.Value)
	absent() bool
	// lost is the number of list entries that were left out.
	lost() int
}

func (o *Opt[T]) elemType() reflect.Type { return reflect.TypeFor[T]() }

func (o *Opt[T]) set(v reflect.Value, n *document.Node, dropped int) {
	value, _ := v.Interface().(T)
	o.box = &optBox[T]{value: value, dropped: dropped, line: n.Line, column: n.Column}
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
	// The value is copied out of the box, so a caller can never change the
	// box itself. For a list the copy is the slice header: see optBox.
	return reflect.ValueOf(o.box.value), true
}

func (o *Opt[T]) replace(v reflect.Value) {
	value, _ := v.Interface().(T)
	*o = o.with(value)
}

func (o *Opt[T]) absent() bool { return o.box == nil }

func (o *Opt[T]) lost() int { return o.Dropped() }

// firstSet returns a when it is set and b otherwise. It is the rule for a
// unit field that falls back to a root default.
func firstSet[T any](a, b Opt[T]) Opt[T] {
	if a.IsSet() {
		return a
	}
	return b
}
