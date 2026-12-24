package render

import (
	"iter"
	"reflect"
	"strings"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

// This file walks the typed model of a manifest by reflection, so that a field added to the model is counted and
// recorded as dropped without a change here. It is never rendered until the whitelist names it.

// fields yields the fields of a struct of the model by their names in the specification, in the order of the model.
func fields(v reflect.Value) iter.Seq2[string, field] {
	return func(yield func(string, field) bool) {
		t := v.Type()
		for i := range t.NumField() {
			name, _, _ := strings.Cut(t.Field(i).Tag.Get("kcp"), ",")
			if name == "" {
				continue
			}
			if f, ok := v.Field(i).Interface().(field); ok && !yield(name, f) {
				return
			}
		}
	}
}

// valueOf returns the value inside a field.
func valueOf(f field) reflect.Value { return reflect.ValueOf(f).MethodByName("Value").Call(nil)[0] }

// extraOf returns the keys of a mapping that the model does not know.
func extraOf(v reflect.Value) map[string]*document.Node {
	if b := v.FieldByName("Block"); b.IsValid() {
		if block, ok := b.Interface().(manifest.Block); ok {
			return block.Extra
		}
	}
	return nil
}

// shortForm returns the one field a block was written as, when it was written in its short form: a license as an
// SPDX identifier, the indexing permissions as a keyword.
func shortForm(v reflect.Value) (field, bool) {
	switch b := v.Interface().(type) {
	case manifest.License:
		if b.Short {
			return b.SPDX, true
		}
	case manifest.Indexing:
		if !b.Mode.IsAbsent() {
			return b.Mode, true
		}
	}
	return nil, false
}

// leaves counts the leaves of a written field; see Stats.
func leaves(f field) int {
	if f.IsAbsent() {
		return 0
	}
	if f.IsInvalid() {
		return 1
	}
	return max(1, leavesOf(valueOf(f))+f.Dropped())
}

func leavesOf(v reflect.Value) int {
	count := 0
	switch v.Kind() {
	case reflect.Struct:
		if short, is := shortForm(v); is {
			return leaves(short)
		}
		for _, f := range fields(v) {
			count += leaves(f)
		}
		for _, n := range extraOf(v) {
			count += nodeLeaves(n)
		}
	case reflect.Slice:
		if v.Type().Elem().Kind() != reflect.Struct {
			return 1
		}
		for i := range v.Len() {
			count += max(1, leavesOf(v.Index(i)))
		}
	default:
		return 1
	}
	return count
}
