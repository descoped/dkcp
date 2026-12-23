package yamledit

import (
	"strings"
	"unicode/utf8"

	yaml "go.yaml.in/yaml/v4"
)

// renderer writes new values in the style of the file. Text it returns never
// starts with indentation and never ends with a line break: the caller places
// it. Lines after the first carry their own indentation.
type renderer struct {
	f *File
	// mapOffset and seqOffset are the columns a nested block mapping and a
	// nested block sequence are indented under their key.
	mapOffset, seqOffset int
	// itemOffset is the distance from a sequence dash to the item's content.
	itemOffset int
	// noFinalBreak is set when the text ends the file and the file has no
	// final line break. A block scalar that needs one is then written quoted.
	noFinalBreak bool
}

func (f *File) newRenderer() *renderer {
	return &renderer{f: f, mapOffset: max(1, f.style.mapOffset), seqOffset: max(0, f.style.seqOffset), itemOffset: 2}
}

func spaces(n int) string { return strings.Repeat(" ", max(0, n)) }

// scalar writes v on one line. prefer is the style to keep when v replaces an
// existing scalar; zero means plain when possible. peers are existing strings
// in the same role, whose quoting a new string follows.
func (r *renderer) scalar(v Value, peers []*yaml.Node, flow bool, prefer yaml.Style) (string, *Error) {
	switch v.kind {
	case kindPlain:
		// A colon is allowed in flow context here: a time such as 12:30:00
		// is the caller's exact text, and the re-parse check has the last word.
		if !plainSyntax(v.text, false) || (flow && strings.ContainsAny(v.text, ",[]{}")) {
			return "", refuse(CodeInvalidValue, "not a valid plain scalar")
		}
		return v.text, nil
	case kindString:
		if !utf8.ValidString(v.text) {
			return "", refuse(CodeInvalidValue, "the string is not valid UTF-8")
		}
		switch {
		case prefer&yaml.DoubleQuotedStyle != 0:
			return doubleQuote(v.text), nil
		case prefer&yaml.SingleQuotedStyle != 0:
			if singleQuotable(v.text) {
				return singleQuote(v.text), nil
			}
			return doubleQuote(v.text), nil
		}
		force, quote := r.f.stringStyle(peers, false)
		if !force && plainString(v.text, flow) {
			return v.text, nil
		}
		if quote == '\'' && singleQuotable(v.text) {
			return singleQuote(v.text), nil
		}
		return doubleQuote(v.text), nil
	}
	return "", refuse(CodeInvalidValue, "a scalar was expected")
}

// key writes a mapping key. siblings are the keys already in the mapping, or
// in mappings in the same role: when those are all quoted, as in a file
// written like JSON, the new key is quoted the same way.
func (r *renderer) key(k string, flow bool, siblings []*yaml.Node) (string, *Error) {
	if !utf8.ValidString(k) {
		return "", refuse(CodeInvalidValue, "the key is not valid UTF-8")
	}
	force, quote := r.f.stringStyle(siblings, true)
	if !force && plainString(k, flow) {
		return k, nil
	}
	if force && quote == '\'' && singleQuotable(k) {
		return singleQuote(k), nil
	}
	return doubleQuote(k), nil
}

// keysOf returns key nodes of the mappings among peers, the last keys of
// each, at most maxPeers in all.
func (f *File) keysOf(peers []*yaml.Node) []*yaml.Node {
	var out []*yaml.Node
	for _, p := range peers {
		if p.Kind != yaml.MappingNode {
			continue
		}
		for i := len(p.Content) - 2; i >= 0 && len(out) < maxPeers; i -= 2 {
			out = append(out, p.Content[i])
		}
	}
	f.tick(len(peers) + len(out))
	return out
}

// literal writes s as a literal block scalar whose content is indented by
// indent columns, starting with the indicator. ok is false when s is written
// better, or only, as a quoted scalar.
func (r *renderer) literal(s string, indent int) (string, bool) {
	if !strings.Contains(s, "\n") {
		return "", false
	}
	lines, trailing, indicator, ok := literalBody(s)
	if !ok || indicator || trailing > 1 || (trailing == 1 && r.noFinalBreak) {
		return "", false
	}
	header := "|"
	if trailing == 0 {
		header = "|-"
	}
	return header + r.blockLines(lines, indent), true
}

// blockLines writes content lines, each on a new line at the indentation.
// An empty line gets no indentation, so no trailing white space appears.
func (r *renderer) blockLines(lines []string, indent int) string {
	var b strings.Builder
	for _, line := range lines {
		b.WriteString(r.f.eol)
		if line != "" {
			b.WriteString(spaces(indent))
			b.WriteString(line)
		}
	}
	return b.String()
}

// afterColon writes what follows "key:" for a key at column col, including
// the separator: a space and an inline value, or a line break and a block.
func (r *renderer) afterColon(v Value, peers []*yaml.Node, col int) (string, *Error) {
	switch {
	case v.isScalar():
		if v.kind == kindString {
			if text, ok := r.literal(v.text, col+r.mapOffset); ok {
				return " " + text, nil
			}
		}
		text, err := r.scalar(v, peers, false, 0)
		return " " + text, err
	case v.kind != kindSequence && v.kind != kindMapping:
		return "", refuse(CodeInvalidValue, "the zero Value")
	case r.f.collectionStyle(v, peers):
		text, err := r.flow(v, peers)
		return " " + text, err
	case v.kind == kindMapping:
		text, err := r.blockMapping(v, peers, col+r.mapOffset)
		return r.f.eol + spaces(col+r.mapOffset) + text, err
	default:
		text, err := r.blockSequence(v, peers, col+r.seqOffset)
		return r.f.eol + spaces(col+r.seqOffset) + text, err
	}
}

// afterDash writes what follows the "-" of a sequence item at column col.
func (r *renderer) afterDash(v Value, peers []*yaml.Node, col int) (string, *Error) {
	inner := col + r.itemOffset
	switch {
	case v.isScalar():
		if v.kind == kindString {
			if text, ok := r.literal(v.text, inner); ok {
				return " " + text, nil
			}
		}
		text, err := r.scalar(v, peers, false, 0)
		return " " + text, err
	case v.kind != kindSequence && v.kind != kindMapping:
		return "", refuse(CodeInvalidValue, "the zero Value")
	case r.f.collectionStyle(v, peers):
		text, err := r.flow(v, peers)
		return " " + text, err
	case v.kind == kindMapping:
		text, err := r.blockMapping(v, peers, inner)
		return spaces(r.itemOffset-1) + text, err
	default:
		text, err := r.blockSequence(v, peers, inner)
		return spaces(r.itemOffset-1) + text, err
	}
}

// blockMapping writes the entries of v with keys at column col. The first
// line has no indentation.
func (r *renderer) blockMapping(v Value, peers []*yaml.Node, col int) (string, *Error) {
	siblings := r.f.keysOf(peers)
	var b strings.Builder
	for i, field := range v.fields {
		if i > 0 {
			b.WriteString(r.f.eol)
			b.WriteString(spaces(col))
		}
		entry, err := r.entry(field.Key, field.Value, r.f.childPeers(peers, field.Key), col, siblings)
		if err != nil {
			return "", err
		}
		b.WriteString(entry)
	}
	return b.String(), nil
}

// entry writes "key: value" for a key at column col.
func (r *renderer) entry(key string, v Value, peers []*yaml.Node, col int, siblings []*yaml.Node) (string, *Error) {
	k, err := r.key(key, false, siblings)
	if err != nil {
		return "", err
	}
	value, err := r.afterColon(v, peers, col)
	if err != nil {
		return "", err
	}
	return k + ":" + value, nil
}

// blockSequence writes the items of v with dashes at column col. The first
// line has no indentation.
func (r *renderer) blockSequence(v Value, peers []*yaml.Node, col int) (string, *Error) {
	items := r.f.itemPeers(peers)
	var b strings.Builder
	for i, item := range v.items {
		if i > 0 {
			b.WriteString(r.f.eol)
			b.WriteString(spaces(col))
		}
		text, err := r.afterDash(item, items, col)
		if err != nil {
			return "", err
		}
		b.WriteString("-" + text)
	}
	return b.String(), nil
}

// flow writes v on one line in flow style.
func (r *renderer) flow(v Value, peers []*yaml.Node) (string, *Error) {
	switch v.kind {
	case kindString, kindPlain:
		return r.scalar(v, peers, true, 0)
	case kindSequence:
		items := r.f.itemPeers(peers)
		parts := make([]string, len(v.items))
		for i, item := range v.items {
			text, err := r.flow(item, items)
			if err != nil {
				return "", err
			}
			parts[i] = text
		}
		return "[" + strings.Join(parts, ", ") + "]", nil
	case kindMapping:
		siblings := r.f.keysOf(peers)
		parts := make([]string, len(v.fields))
		for i, field := range v.fields {
			text, err := r.flowEntry(field.Key, field.Value, r.f.childPeers(peers, field.Key), siblings)
			if err != nil {
				return "", err
			}
			parts[i] = text
		}
		return "{" + strings.Join(parts, ", ") + "}", nil
	}
	return "", refuse(CodeInvalidValue, "the zero Value")
}

// flowEntry writes "key: value" for a flow mapping.
func (r *renderer) flowEntry(key string, v Value, peers []*yaml.Node, siblings []*yaml.Node) (string, *Error) {
	k, err := r.key(key, true, siblings)
	if err != nil {
		return "", err
	}
	value, err := r.flow(v, peers)
	if err != nil {
		return "", err
	}
	return k + ": " + value, nil
}
