package manifest

import (
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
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
	decodeNode(d *decoder, n *document.Node) bool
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
	// longest is the length of the longest field name. A key longer than
	// this is unknown without a lookup, so the cost of telling does not
	// grow with the length of the key.
	longest int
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
		info.longest = max(info.longest, len(name))
	}
	structInfos.Store(t, info)
	return info
}

// MaxUnits is the most units a manifest may declare. A file with more is
// refused with the code too_many_units. The specification suggests 10,000
// as the limit for a manifest fetched from elsewhere (SPEC §3.6); the
// ceiling here is ten times that, and applies to every manifest.
const MaxUnits = 100_000

// MaxDiagnostics is the most diagnostics Parse and FromDocument return, the
// notice of truncation included. ParseWith and FromDocumentWith take another
// limit in their Options. When there are more, the first
// MaxDiagnostics-1 are listed and the last entry, with the code
// diagnostics_truncated, says how many are not. If any diagnostic is an
// error, an error is among those listed.
const MaxDiagnostics = 1000

// step is one step of the path from the root to the value being decoded: a
// field name, or the index of a list entry when key is empty.
type step struct {
	key   string
	index int
}

type decoder struct {
	diags *diag.Collector
	// unit is the id of the unit being decoded, for diagnostics.
	unit string
	// path is where the decoder is. It is a stack that is pushed and popped
	// as the walk goes down and up, and it becomes text only when a
	// diagnostic is reported: most values are never reported, and a path
	// built for each of them would cost more than reading the value.
	path []step
	// dropped counts the entries the list being decoded left out because
	// they had the wrong type. decodeStruct saves and restores it around
	// each field, so it always belongs to one list.
	dropped int
}

// newDecoder returns a decoder that keeps at most limit diagnostics; zero or
// less means MaxDiagnostics.
func newDecoder(limit int) *decoder {
	if limit <= 0 {
		limit = MaxDiagnostics
	}
	return &decoder{diags: diag.NewCollector(limit)}
}

func (d *decoder) push(key string, index int) { d.path = append(d.path, step{key, index}) }
func (d *decoder) pop()                       { d.path = d.path[:len(d.path)-1] }

// where renders the current path, such as "units[3].hints.token_estimate".
// A key comes from the manifest, so it is cut like any other value.
func (d *decoder) where() string {
	var b strings.Builder
	for _, s := range d.path {
		if b.Len() > 2*diag.MaxValueLength {
			break
		}
		if s.key == "" {
			fmt.Fprintf(&b, "[%d]", s.index)
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		b.WriteString(diag.Clip(s.key, diag.MaxValueLength/2))
	}
	return diag.Clip(b.String(), 2*diag.MaxValueLength)
}

func (d *decoder) report(sev diag.Severity, code diag.Code, n *document.Node, format string, args ...any) {
	// Nothing is built for a diagnostic that would not be listed.
	if !d.diags.Accepts(sev) {
		d.diags.Omit(1)
		return
	}
	for i, arg := range args {
		if text, ok := arg.(string); ok {
			args[i] = diag.Clip(text, diag.MaxValueLength)
		}
	}
	d.diags.Add(diag.Diagnostic{
		Code:     code,
		Severity: sev,
		Message:  fmt.Sprintf(format, args...),
		Path:     d.where(),
		Unit:     diag.Clip(d.unit, diag.MaxValueLength),
		Line:     n.Line,
		Column:   n.Column,
	})
}

func (d *decoder) wrongType(n *document.Node, want string) {
	d.report(diag.SeverityWarning, diag.WrongType, n,
		"expected %s, got %s; the value is not read: a field that limits takes its most restrictive value, any other field counts as not declared",
		want, describe(n))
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
func (d *decoder) decodeStruct(v reflect.Value, n *document.Node) {
	info := infoFor(v.Type())
	var block *Block
	if info.block >= 0 {
		block = v.Field(info.block).Addr().Interface().(*Block)
		block.Line, block.Column = n.Line, n.Column
	}
	for _, e := range n.Entries {
		key := e.Key.Text
		var f fieldInfo
		known := false
		if len(key) <= info.longest {
			f, known = info.fields[key]
		}
		if !known {
			if block != nil {
				if block.Extra == nil {
					block.Extra = map[string]*document.Node{}
				}
				block.Extra[key] = e.Value
			}
			if near := nearMiss(key, info.names); near != "" {
				d.push(key, 0)
				d.report(diag.SeverityWarning, diag.NearMissField, e.Key,
					"unknown field %q; did you mean %q? The field is ignored", key, near)
				d.pop()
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
		outer := d.dropped
		d.dropped = 0
		d.push(key, 0)
		if d.decodeValue(value, e.Value, f) {
			opt.set(value, e.Value, d.dropped)
		} else {
			opt.setInvalid(e.Value)
		}
		d.pop()
		d.dropped = outer
	}
}

// decodeValue converts the node to the Go type of v. It reports false, after
// a diagnostic, when the node has the wrong type for the field.
func (d *decoder) decodeValue(v reflect.Value, n *document.Node, f fieldInfo) bool {
	if hook, ok := v.Addr().Interface().(nodeDecoder); ok {
		return hook.decodeNode(d, n)
	}
	switch v.Kind() {
	case reflect.String:
		// A text field takes the source text of any scalar: 1.10 stays
		// "1.10" and yes stays "yes" (finding P1).
		if n.Kind != document.ScalarKind {
			d.wrongType(n, "text")
			return false
		}
		if f.relPath {
			if code, problem := CheckPath(n.Text); code != "" {
				d.report(diag.SeverityError, code, n, "%s: %q", problem, n.Text)
				return false
			}
		}
		v.SetString(n.Text)
		return true
	case reflect.Bool:
		b, ok := n.Bool()
		if !ok {
			d.wrongType(n, "true or false")
			return false
		}
		v.SetBool(b)
		return true
	case reflect.Int64:
		i, ok := n.Int()
		if !ok {
			d.wrongType(n, "an integer")
			return false
		}
		v.SetInt(i)
		return true
	case reflect.Float64:
		x, ok := n.Float()
		if !ok {
			d.wrongType(n, "a number")
			return false
		}
		v.SetFloat(x)
		return true
	case reflect.Struct:
		if n.Kind != document.MappingKind {
			d.wrongType(n, "a mapping")
			return false
		}
		d.decodeStruct(v, n)
		return true
	case reflect.Slice:
		if n.Kind != document.SequenceKind {
			d.wrongType(n, "a list")
			return false
		}
		return d.decodeList(v, n)
	}
	return false
}

// decodeList fills the slice v from the sequence n. An entry of the wrong
// type is left out with a diagnostic and counted in d.dropped; the rest of
// the list is kept. The count stays with the field (Opt.Dropped), because a
// list that lost an entry is not the list the author wrote: a rule that
// reads a deny list or a list of sources must be able to tell.
func (d *decoder) decodeList(v reflect.Value, n *document.Node) bool {
	elem := v.Type().Elem()
	if elem == unitType && len(n.Items) > MaxUnits {
		d.report(diag.SeverityError, diag.TooManyUnits, n,
			"the manifest declares %d units; the limit is %d", len(n.Items), MaxUnits)
		return false
	}
	out := reflect.MakeSlice(v.Type(), 0, len(n.Items))
	dropped := 0
	for i, item := range n.Items {
		value := reflect.New(elem).Elem()
		outer := d.unit
		if elem == unitType {
			d.unit = ""
			if id := item.Get("id"); id != nil && id.Kind == document.ScalarKind {
				d.unit = id.Text
			}
		}
		d.push("", i)
		ok := false
		if item.IsNull() {
			d.wrongType(item, "a value")
		} else {
			ok = d.decodeValue(value, item, fieldInfo{})
		}
		d.pop()
		d.unit = outer
		if ok {
			out = reflect.Append(out, value)
		} else {
			dropped++
		}
	}
	// The capacity is cut to the length, so that an append by a caller of
	// Opt.Get copies and never writes into the array the model shares.
	v.Set(out.Slice3(0, out.Len(), out.Len()))
	d.dropped = dropped
	return true
}
