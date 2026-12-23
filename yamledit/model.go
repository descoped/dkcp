package yamledit

import (
	"strconv"

	yaml "go.yaml.in/yaml/v4"
)

// mnode is the structure of a document as the re-parse check compares it:
// kinds, resolved tags, scalar values, anchors, alias names and the order of
// children. Style and comments are not part of it.
type mnode struct {
	kind   yaml.Kind
	tag    string
	value  string
	anchor string
	kids   []*mnode
}

// model is the expected structure. It starts as the original document; every
// planned edit then applies its intended change to it.
type model struct {
	root *mnode
	of   map[*yaml.Node]*mnode
}

func buildModel(n *yaml.Node, of map[*yaml.Node]*mnode) *mnode {
	m := &mnode{kind: n.Kind, tag: n.Tag, value: n.Value, anchor: n.Anchor}
	if of != nil {
		of[n] = m
	}
	if n.Kind == yaml.AliasNode {
		m.tag = ""
		return m // the alias name is the value; the target is compared where it is anchored
	}
	for _, c := range n.Content {
		m.kids = append(m.kids, buildModel(c, of))
	}
	return m
}

// valueModel returns the structure a value must parse to.
func valueModel(v Value) (*mnode, *Error) {
	switch v.kind {
	case kindString:
		return &mnode{kind: yaml.ScalarNode, tag: "!!str", value: v.text}, nil
	case kindPlain:
		// The tag of a plain scalar is whatever the parser resolves it to.
		n, err := load([]byte(v.text))
		if err != nil || n.Kind != yaml.ScalarNode || n.Value != v.text || n.Style != 0 {
			return nil, refuse(CodeInvalidValue, "not a valid plain scalar")
		}
		return &mnode{kind: yaml.ScalarNode, tag: n.Tag, value: v.text}, nil
	case kindSequence:
		m := &mnode{kind: yaml.SequenceNode, tag: "!!seq"}
		for _, item := range v.items {
			k, err := valueModel(item)
			if err != nil {
				return nil, err
			}
			m.kids = append(m.kids, k)
		}
		return m, nil
	case kindMapping:
		m := &mnode{kind: yaml.MappingNode, tag: "!!map"}
		for _, field := range v.fields {
			k, err := valueModel(field.Value)
			if err != nil {
				return nil, err
			}
			m.kids = append(m.kids, keyModel(field.Key), k)
		}
		return m, nil
	}
	return nil, refuse(CodeInvalidValue, "the zero Value")
}

func keyModel(key string) *mnode {
	return &mnode{kind: yaml.ScalarNode, tag: "!!str", value: key}
}

// diff returns a description of the first difference between two structures,
// or "" when they are equal.
func diff(want, got *mnode, path string) string {
	switch {
	case want.kind != got.kind:
		return path + ": node kind differs"
	case want.tag != got.tag:
		return path + ": tag " + got.tag + ", expected " + want.tag
	case want.value != got.value:
		return path + ": value " + strconv.Quote(clip(got.value)) + ", expected " + strconv.Quote(clip(want.value))
	case want.anchor != got.anchor:
		return path + ": anchor differs"
	case len(want.kids) != len(got.kids):
		return path + ": " + strconv.Itoa(len(got.kids)) + " children, expected " + strconv.Itoa(len(want.kids))
	}
	for i := range want.kids {
		step := "[" + strconv.Itoa(i) + "]"
		if want.kind == yaml.MappingNode {
			step = "." + clip(want.kids[i-i%2].value)
			if i%2 == 0 {
				step += "(key)"
			}
		}
		if d := diff(want.kids[i], got.kids[i], path+step); d != "" {
			return d
		}
	}
	return ""
}

func clip(s string) string {
	if len(s) > 40 {
		return s[:40] + "..."
	}
	return s
}
