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
// The recoveries for malformed input are applied, so that the plain form
// never reads more permissive than the model:
//
//   - units is EffectiveUnits: a later unit that repeats an id is left out;
//   - the triggers of a unit are EffectiveTriggers;
//   - a limiting field that is written and cannot be read holds its most
//     restrictive value, at the root and on a unit: access, sensitivity,
//     compliance.sensitivity and compliance.restrictions, the five actions of authority, indexing,
//     the constraints of delegation, the age limit of a freshness policy
//     and the default of a visibility block (see LimitingFields). A custom
//     action of an authority block is kept as written; Authority.Permission
//     reads it. A validity bound or a validated date that cannot be read
//     has no restrictive value to show and is nil like any invalid field;
//     EffectiveTemporal and the Validated field keep the invalid state.
//
// Nothing else is changed: no default and no root value is filled in, so a
// field that was not written is nil. The fields of the model hold what was
// written.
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
	v = consumerView(v)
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
				value = plainValue(inner, compact)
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

// consumerView returns the struct as a consumer reads it: a copy of a
// manifest or of a unit with the recoveries of Map applied. Any other
// struct is returned as it is.
func consumerView(v reflect.Value) reflect.Value {
	switch written := v.Addr().Interface().(type) {
	case *Manifest:
		view := *written
		if view.Units.IsSet() {
			view.Units = view.Units.with(written.EffectiveUnits())
		}
		view.Indexing = restrictIndexing(view.Indexing)
		view.Authority = restrictAuthority(view.Authority)
		view.Delegation = restrictDelegation(view.Delegation)
		view.Compliance = restrictCompliance(view.Compliance)
		view.FreshnessPolicy = restrictFreshnessPolicy(view.FreshnessPolicy)
		view.Visibility = restrictVisibility(view.Visibility)
		return reflect.ValueOf(&view).Elem()
	case *Unit:
		view := *written
		if view.Triggers.IsSet() {
			view.Triggers = view.Triggers.with(written.EffectiveTriggers())
		}
		if !view.Access.IsAbsent() {
			view.Access = view.Access.with(written.EffectiveAccess())
		}
		view.Sensitivity = restrictText(view.Sensitivity, isSensitivity, SensitivityRestricted)
		view.Indexing = restrictIndexing(view.Indexing)
		view.Authority = restrictAuthority(view.Authority)
		view.Delegation = restrictDelegation(view.Delegation)
		view.Compliance = restrictCompliance(view.Compliance)
		view.FreshnessPolicy = restrictFreshnessPolicy(view.FreshnessPolicy)
		view.Visibility = restrictVisibility(view.Visibility)
		return reflect.ValueOf(&view).Elem()
	}
	return v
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
