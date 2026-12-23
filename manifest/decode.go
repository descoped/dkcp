package manifest

import (
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/descoped/descoped-kcp/diag"
	"github.com/descoped/descoped-kcp/document"
)

// Block is embedded in every struct that models a YAML mapping. It records
// where the mapping is and keeps the fields the model does not know.
type Block struct {
	// Line and Column are the 1-based source position of the mapping.
	Line, Column int
	// Extra holds the fields of the mapping that are not part of the model:
	// extension fields and fields of a later spec version. They are kept
	// untouched and never reported (SPEC §2.1, §13).
	Extra map[string]*document.Node
}

// nodeDecoder is implemented by model types that accept more than one YAML
// shape, such as a license written as a string or as a mapping.
type nodeDecoder interface {
	decodeNode(d *decoder, n *document.Node, path string) bool
}

// The model is declared as structs whose fields carry a `kcp:"name"` tag and
// have the type Opt[T]. One decoder walks any such struct by reflection, so
// the set of known fields, the type of each and the plain-map projection all
// come from the one declaration and cannot drift apart.

type fieldInfo struct {
	index   int
	relPath bool // the value is subject to the lexical path rule
}

type structInfo struct {
	fields map[string]fieldInfo
	names  []string // in declaration order
	block  int      // index of the embedded Block, or -1
}

var (
	structInfos sync.Map // reflect.Type -> *structInfo
	blockType   = reflect.TypeFor[Block]()
	unitType    = reflect.TypeFor[Unit]()
)

func infoFor(t reflect.Type) *structInfo {
	if cached, ok := structInfos.Load(t); ok {
		return cached.(*structInfo)
	}
	info := &structInfo{fields: map[string]fieldInfo{}, block: -1}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Anonymous && f.Type == blockType {
			info.block = i
			continue
		}
		tag, ok := f.Tag.Lookup("kcp")
		if !ok {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		info.fields[name] = fieldInfo{index: i, relPath: opts == "relpath"}
		info.names = append(info.names, name)
	}
	structInfos.Store(t, info)
	return info
}

// MaxUnits is the most units a manifest may declare. A file with more is
// refused with the code too_many_units. The specification suggests 10,000
// as the limit for a manifest fetched from elsewhere (SPEC §3.6); the
// ceiling here is ten times that, and applies to every manifest.
const MaxUnits = 100_000

// MaxDiagnostics is the most diagnostics Parse and FromDocument return.
// When there are more, the rest are counted and not listed, and a final
// diagnostic with the code diagnostics_truncated says how many. If any
// diagnostic is an error, an error is among those listed.
const MaxDiagnostics = 1000

type decoder struct {
	diags []diag.Diagnostic
	// unit is the id of the unit being decoded, for diagnostics.
	unit string
	// dropped counts the diagnostics over the limit.
	dropped  int
	hasError bool
}

func (d *decoder) report(sev diag.Severity, code diag.Code, n *document.Node, path, format string, args ...any) {
	if len(d.diags) >= MaxDiagnostics {
		d.dropped++
		// One error is kept past the limit, so that the verdict never
		// depends on how many warnings came first.
		if sev != diag.SeverityError || d.hasError {
			return
		}
	}
	d.hasError = d.hasError || sev == diag.SeverityError
	for i, arg := range args {
		if text, ok := arg.(string); ok {
			args[i] = diag.Clip(text, diag.MaxValueLength)
		}
	}
	d.diags = append(d.diags, diag.Diagnostic{
		Code:     code,
		Severity: sev,
		Message:  fmt.Sprintf(format, args...),
		Path:     diag.Clip(path, 2*diag.MaxValueLength),
		Unit:     diag.Clip(d.unit, diag.MaxValueLength),
		Line:     n.Line,
		Column:   n.Column,
	})
}

// finish returns the diagnostics, with the notice for those left out.
func (d *decoder) finish() []diag.Diagnostic {
	if d.dropped > 0 {
		d.diags = append(d.diags, diag.Diagnostic{
			Code: diag.DiagnosticsTruncated, Severity: diag.SeverityInfo,
			Message: fmt.Sprintf("%d more diagnostics are not listed", d.dropped),
		})
	}
	return d.diags
}

func (d *decoder) wrongType(n *document.Node, path, want string) {
	d.report(diag.SeverityWarning, diag.WrongType, n, path,
		"expected %s, got %s; the field is treated as not declared", want, describe(n))
}

// describe says what a node is, for a message.
func describe(n *document.Node) string {
	switch n.Kind {
	case document.MappingKind:
		return "a mapping"
	case document.SequenceKind:
		return "a list"
	}
	if n.IsNull() {
		return "null"
	}
	text := diag.Clip(n.Text, 40)
	if n.Quoted() {
		return fmt.Sprintf("the quoted text %q", text)
	}
	return fmt.Sprintf("%q", text)
}

// decodeStruct fills the struct v from the mapping n.
func (d *decoder) decodeStruct(v reflect.Value, n *document.Node, path string) {
	info := infoFor(v.Type())
	var block *Block
	if info.block >= 0 {
		block = v.Field(info.block).Addr().Interface().(*Block)
		block.Line, block.Column = n.Line, n.Column
	}
	for _, e := range n.Entries {
		key := e.Key.Text
		fieldPath := join(path, key)
		f, known := info.fields[key]
		if !known {
			if block != nil {
				if block.Extra == nil {
					block.Extra = map[string]*document.Node{}
				}
				block.Extra[key] = e.Value
			}
			if near := nearMiss(key, info.names); near != "" {
				d.report(diag.SeverityWarning, diag.NearMissField, e.Key, fieldPath,
					"unknown field %q; did you mean %q? The field is ignored", key, near)
			}
			continue
		}
		// A null is YAML's way to write "no value": the field stays absent.
		if e.Value.IsNull() {
			continue
		}
		opt, ok := v.Field(f.index).Addr().Interface().(optional)
		if !ok {
			continue
		}
		value := reflect.New(opt.elemType()).Elem()
		if d.decodeValue(value, e.Value, fieldPath, f) {
			opt.set(value, e.Value)
		} else {
			opt.setInvalid(e.Value)
		}
	}
}

// decodeValue converts the node to the Go type of v. It reports false, after
// a diagnostic, when the node has the wrong type for the field.
func (d *decoder) decodeValue(v reflect.Value, n *document.Node, path string, f fieldInfo) bool {
	if hook, ok := v.Addr().Interface().(nodeDecoder); ok {
		return hook.decodeNode(d, n, path)
	}
	switch v.Kind() {
	case reflect.String:
		// A text field takes the source text of any scalar: 1.10 stays
		// "1.10" and yes stays "yes" (finding P1).
		if n.Kind != document.ScalarKind {
			d.wrongType(n, path, "text")
			return false
		}
		if f.relPath {
			if code, problem := CheckPath(n.Text); code != "" {
				d.report(diag.SeverityError, code, n, path, "%s: %q", problem, n.Text)
				return false
			}
		}
		v.SetString(n.Text)
		return true
	case reflect.Bool:
		b, ok := n.Bool()
		if !ok {
			d.wrongType(n, path, "true or false")
			return false
		}
		v.SetBool(b)
		return true
	case reflect.Int64:
		i, ok := n.Int()
		if !ok {
			d.wrongType(n, path, "an integer")
			return false
		}
		v.SetInt(i)
		return true
	case reflect.Float64:
		x, ok := n.Float()
		if !ok {
			d.wrongType(n, path, "a number")
			return false
		}
		v.SetFloat(x)
		return true
	case reflect.Struct:
		if n.Kind != document.MappingKind {
			d.wrongType(n, path, "a mapping")
			return false
		}
		d.decodeStruct(v, n, path)
		return true
	case reflect.Slice:
		if n.Kind != document.SequenceKind {
			d.wrongType(n, path, "a list")
			return false
		}
		return d.decodeList(v, n, path)
	}
	return false
}

// decodeList fills the slice v from the sequence n. An item of the wrong
// type is left out with a diagnostic; the rest of the list is kept.
func (d *decoder) decodeList(v reflect.Value, n *document.Node, path string) bool {
	elem := v.Type().Elem()
	if elem == unitType && len(n.Items) > MaxUnits {
		d.report(diag.SeverityError, diag.TooManyUnits, n, path,
			"the manifest declares %d units; the limit is %d", len(n.Items), MaxUnits)
		return false
	}
	out := reflect.MakeSlice(v.Type(), 0, len(n.Items))
	for i, item := range n.Items {
		itemPath := fmt.Sprintf("%s[%d]", path, i)
		value := reflect.New(elem).Elem()
		outer := d.unit
		if elem == unitType {
			d.unit = ""
			if id := item.Get("id"); id != nil && id.Kind == document.ScalarKind {
				d.unit = id.Text
			}
		}
		ok := false
		if item.IsNull() {
			d.wrongType(item, itemPath, "a value")
		} else {
			ok = d.decodeValue(value, item, itemPath, fieldInfo{})
		}
		d.unit = outer
		if ok {
			out = reflect.Append(out, value)
		}
	}
	v.Set(out)
	return true
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}
