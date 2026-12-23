package manifest

import (
	"reflect"

	"github.com/descoped/descoped-kcp/document"
)

// License is the license of a unit's content (SPEC §4.6a). It is written as
// an SPDX identifier or as a mapping; the short form sets SPDX and Short.
type License struct {
	Block
	SPDX                Opt[string] `kcp:"spdx"`
	URL                 Opt[string] `kcp:"url"`
	AttributionRequired Opt[bool]   `kcp:"attribution_required"`
	// Short is true when the license was written as a single string.
	Short bool
}

func (l *License) decodeNode(d *decoder, n *document.Node, path string) bool {
	switch n.Kind {
	case document.ScalarKind:
		l.Short = true
		l.Line, l.Column = n.Line, n.Column
		l.SPDX.set(reflect.ValueOf(n.Text), n)
		return true
	case document.MappingKind:
		d.decodeStruct(reflect.ValueOf(l).Elem(), n, path)
		return true
	}
	d.wrongType(n, path, "an SPDX identifier or a mapping")
	return false
}

func (l License) plain(compact bool) any {
	if l.Short {
		return l.SPDX.Value()
	}
	return structToMap(reflect.ValueOf(l), compact)
}

// Indexing states what AI crawlers and indexers may do with a unit
// (SPEC §4.6c). It is written as one keyword or as a mapping; the short form
// sets Mode.
type Indexing struct {
	Block
	// Mode is the keyword of the short form: open, read-only, no-train or
	// none. It is not set when the mapping form was written.
	Mode                Opt[string]
	Allow               Opt[[]string] `kcp:"allow"`
	Deny                Opt[[]string] `kcp:"deny"`
	AttributionRequired Opt[bool]     `kcp:"attribution_required"`
}

func (x *Indexing) decodeNode(d *decoder, n *document.Node, path string) bool {
	switch n.Kind {
	case document.ScalarKind:
		x.Line, x.Column = n.Line, n.Column
		x.Mode.set(reflect.ValueOf(n.Text), n)
		return true
	case document.MappingKind:
		d.decodeStruct(reflect.ValueOf(x).Elem(), n, path)
		return true
	}
	d.wrongType(n, path, "a keyword or a mapping")
	return false
}

func (x Indexing) plain(compact bool) any {
	if mode, ok := x.Mode.Get(); ok {
		return mode
	}
	return structToMap(reflect.ValueOf(x), compact)
}

// Count is a rate limit: a number, or no limit when Unlimited is true
// (SPEC §4.15).
type Count struct {
	N         int64
	Unlimited bool
}

func (c *Count) decodeNode(d *decoder, n *document.Node, path string) bool {
	if n.Kind == document.ScalarKind {
		if n.Text == "unlimited" {
			c.Unlimited = true
			return true
		}
		if i, ok := n.Int(); ok {
			c.N = i
			return true
		}
	}
	d.wrongType(n, path, `an integer or "unlimited"`)
	return false
}

func (c Count) plain(bool) any {
	if c.Unlimited {
		return "unlimited"
	}
	return c.N
}

// StringList is a field that takes one string or a list of strings; one
// string is a list of one.
type StringList []string

func (s *StringList) decodeNode(d *decoder, n *document.Node, path string) bool {
	switch n.Kind {
	case document.ScalarKind:
		*s = StringList{n.Text}
		return true
	case document.SequenceKind:
		var items []string
		if !d.decodeList(reflect.ValueOf(&items).Elem(), n, path) {
			return false
		}
		*s = items
		return true
	}
	d.wrongType(n, path, "text or a list of text")
	return false
}

func (s StringList) plain(bool) any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}
