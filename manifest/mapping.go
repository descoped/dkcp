package manifest

import (
	"reflect"
)

// plainer is implemented by model types whose plain form is not the default
// one for their Go kind.
type plainer interface {
	plain(compact bool) any
}

// Map returns the manifest as a consumer reads it, in plain values: maps,
// lists, strings, booleans, int64 and float64, keyed by the field names of
// the spec.
//
// Every field of the model is present in each mapping that was written. A
// field that is absent or invalid is nil, so "the field reads as not
// declared" and "there is no such field" can be told apart; that is what the
// conformance suite's `values` assertions check by dotted path. A block that
// was not written is nil as a whole.
//
// The recoveries the specification defines for malformed input are applied:
// units is EffectiveUnits, so a later unit that repeats an id is left out,
// and the triggers of a unit are EffectiveTriggers. Nothing else is changed:
// no default and no root value is filled in. The fields of the model hold
// what was written.
//
// Fields the model does not know are included under their own name,
// converted by the YAML 1.2 core schema.
func (m *Manifest) Map() map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return structToMap(reflect.ValueOf(m).Elem(), false)
}

// MapCompact is Map without the nil entries: only what was written and
// valid. It is the form for JSON output.
func (m *Manifest) MapCompact() map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return structToMap(reflect.ValueOf(m).Elem(), true)
}

func structToMap(v reflect.Value, compact bool) map[string]any {
	if !v.CanAddr() {
		// The fields are reached through pointer methods, so the struct
		// must be addressable; copy one that is not.
		addressable := reflect.New(v.Type()).Elem()
		addressable.Set(v)
		v = addressable
	}
	info := infoFor(v.Type())
	out := make(map[string]any, len(info.names))
	if info.block >= 0 {
		// Unknown fields first, so a known field always wins its own name.
		for key, node := range v.Field(info.block).Interface().(Block).Extra {
			out[key] = node.Value()
		}
	}
	for _, name := range info.names {
		var value any
		if opt, ok := v.Field(info.fields[name].index).Addr().Interface().(optional); ok {
			if inner, set := opt.get(); set {
				value = plainValue(recovered(v, name, inner), compact)
			}
		}
		if value == nil && compact {
			delete(out, name)
			continue
		}
		out[name] = value
	}
	return out
}

// recovered returns the value of a field after the recovery a consumer
// applies to it, for the two fields that have one.
func recovered(parent reflect.Value, name string, value reflect.Value) reflect.Value {
	switch owner := parent.Addr().Interface().(type) {
	case *Manifest:
		if name == "units" {
			return reflect.ValueOf(owner.EffectiveUnits())
		}
	case *Unit:
		if name == "triggers" {
			return reflect.ValueOf(owner.EffectiveTriggers())
		}
	}
	return value
}

func plainValue(v reflect.Value, compact bool) any {
	if p, ok := v.Interface().(plainer); ok {
		return p.plain(compact)
	}
	switch v.Kind() {
	case reflect.String:
		return v.String()
	case reflect.Bool:
		return v.Bool()
	case reflect.Int64:
		return v.Int()
	case reflect.Float64:
		return v.Float()
	case reflect.Slice:
		out := make([]any, v.Len())
		for i := range out {
			out[i] = plainValue(v.Index(i), compact)
		}
		return out
	case reflect.Struct:
		return structToMap(v, compact)
	}
	return nil
}
