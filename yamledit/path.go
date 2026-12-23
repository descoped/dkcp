package yamledit

import (
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v4"
)

type stepKind int

const (
	stepInvalid stepKind = iota
	stepKey
	stepIndex
	stepWhere
)

// Step is one step of a [Path]: a mapping key, a sequence index, or the item
// of a sequence that has a given key with a given value.
type Step struct {
	kind  stepKind
	key   string
	value string
	index int
}

// Path addresses a node from the root of the document. The empty Path is
// the root itself.
type Path []Step

// Key steps into a mapping by key.
func Key(name string) Step { return Step{kind: stepKey, key: name} }

// Index steps into a sequence by position, counted from zero.
func Index(i int) Step { return Step{kind: stepIndex, index: i} }

// Where steps into a sequence of mappings, to the one item whose scalar at
// key equals value.
func Where(key, value string) Step { return Step{kind: stepWhere, key: key, value: value} }

// ID steps to the sequence item whose "id" equals id. KCP units are addressed
// this way: Path{Key("units"), ID("readme"), Key("intent")}.
func ID(id string) Step { return Where("id", id) }

// String renders the path for messages, as in units[id="readme"].intent.
// The empty Path renders as "(root)".
func (p Path) String() string {
	if len(p) == 0 {
		return "(root)"
	}
	var b strings.Builder
	for i, s := range p {
		switch s.kind {
		case stepKey:
			if i > 0 {
				b.WriteByte('.')
			}
			b.WriteString(s.key)
		case stepIndex:
			b.WriteString("[" + strconv.Itoa(s.index) + "]")
		case stepWhere:
			b.WriteString("[" + s.key + "=" + strconv.Quote(s.value) + "]")
		default:
			b.WriteString("[?]")
		}
	}
	return b.String()
}

// resolved is the outcome of walking a path.
type resolved struct {
	node *yaml.Node // the node at the path; nil when it does not exist
	// When node is nil: last is the deepest existing node and missing is the
	// index of the first step that found nothing.
	last    *yaml.Node
	missing int
}

// resolve walks p from the root. It refuses a path that crosses an alias, an
// anchored node, a repeated key or a merge key, because an edit below any of
// those would not mean what the path says.
func (f *File) resolve(p Path) (resolved, *Error) {
	cur := f.root
	for i, step := range p {
		here := p[:i].String()
		if cur.Kind == yaml.AliasNode {
			return resolved{}, refuse(CodeAlias, "the path goes through an alias").at(here)
		}
		if cur.Anchor != "" {
			return resolved{}, refuse(CodeAnchored, "the path goes through an anchored node").at(here)
		}
		var next *yaml.Node
		switch step.kind {
		case stepKey:
			if cur.Kind != yaml.MappingNode {
				return resolved{}, refuse(CodeNotMapping, "").at(here)
			}
			if step.key == "<<" {
				return resolved{}, refuse(CodeMergeKey, "a merge key cannot be addressed").at(p[:i+1].String())
			}
			value, err := lookup(cur, step.key)
			if err != nil {
				return resolved{}, err.at(p[:i+1].String())
			}
			next = value
		case stepIndex:
			if cur.Kind != yaml.SequenceNode {
				return resolved{}, refuse(CodeNotSequence, "").at(here)
			}
			if step.index >= 0 && step.index < len(cur.Content) {
				next = cur.Content[step.index]
			}
		case stepWhere:
			if cur.Kind != yaml.SequenceNode {
				return resolved{}, refuse(CodeNotSequence, "").at(here)
			}
			for _, item := range cur.Content {
				if item.Kind != yaml.MappingNode {
					continue
				}
				value, err := lookup(item, step.key)
				if err != nil {
					return resolved{}, err.at(p[:i+1].String())
				}
				if value == nil || value.Kind != yaml.ScalarNode || value.Value != step.value {
					continue
				}
				if next != nil {
					return resolved{}, refuse(CodeAmbiguousPath, "more than one item matches").at(p[:i+1].String())
				}
				next = item
			}
		default:
			return resolved{}, refuse(CodeInvalidPath, "the zero Step").at(here)
		}
		if next == nil {
			return resolved{last: cur, missing: i}, nil
		}
		cur = next
	}
	return resolved{node: cur}, nil
}

// lookup returns the value of key in mapping m, or nil. A key that appears
// twice is refused: the path would name two nodes.
func lookup(m *yaml.Node, key string) (*yaml.Node, *Error) {
	var found *yaml.Node
	for i := 0; i+1 < len(m.Content); i += 2 {
		k := m.Content[i]
		if k.Kind != yaml.ScalarNode || k.Value != key || k.Tag == "!!merge" {
			continue
		}
		if found != nil {
			return nil, refuse(CodeDuplicateKey, "the key "+strconv.Quote(key)+" appears twice")
		}
		found = m.Content[i+1]
	}
	return found, nil
}

// Has reports whether a node exists at p. A path the engine refuses to walk
// (through an alias, an anchored node or a repeated key) reports false.
func (f *File) Has(p Path) bool {
	r, err := f.resolve(p)
	return err == nil && r.node != nil
}

// hasAnchor reports whether n or anything below it carries an anchor.
func hasAnchor(n *yaml.Node) bool {
	if n.Anchor != "" {
		return true
	}
	if n.Kind == yaml.AliasNode {
		return false
	}
	for _, c := range n.Content {
		if hasAnchor(c) {
			return true
		}
	}
	return false
}
