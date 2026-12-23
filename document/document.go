// Package document turns the bytes of a manifest into YAML nodes with source
// positions. It is the only package that touches the YAML library.
//
// Reading is strict and bounded. A file is refused, each time with its own
// diagnostic code, when it is too large, is not UTF-8, starts with a byte
// order mark, contains a line break character that YAML 1.2 does not have,
// is not exactly one YAML document, carries a tag outside the YAML 1.2 core
// schema, repeats a mapping key, uses a merge key, or grows past the node,
// text or depth limit once its aliases are expanded.
//
// Scalars are kept as their source text. The package never decides that a
// value is a number, a date or a boolean; the reader of a field does, from
// the type that field has in KCP. A version written 1.10 is therefore the
// text "1.10" and never the number 1.1.
package document

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"
	"go.yaml.in/yaml/v4/plugin/loaderlimits"

	"github.com/descoped/dkcp/diag"
)

// Limits bound what Parse accepts. A zero field takes its default.
type Limits struct {
	// MaxBytes is the largest input in bytes. Default 1 MiB, the size the
	// spec names for a remote manifest.
	MaxBytes int
	// MaxNodes is the largest number of nodes after every alias is expanded.
	// Default 1,000,000.
	MaxNodes int
	// MaxDepth is the deepest nesting of mappings and sequences after every
	// alias is expanded. Default 64.
	MaxDepth int
	// MaxExpandedBytes is the largest total length of all scalar text, in
	// bytes, after every alias is expanded. Default four times MaxBytes.
	//
	// MaxNodes alone does not bound the work of a reader: one long scalar
	// behind an anchor counts as one node at every alias that refers to it,
	// and each reference is read again by whoever walks the tree. A file
	// without aliases can never exceed MaxBytes here, so the default only
	// ever refuses a file that repeats text through aliases.
	MaxExpandedBytes int
}

// The default limits.
const (
	DefaultMaxBytes = 1 << 20
	DefaultMaxNodes = 1_000_000
	DefaultMaxDepth = 64
	// DefaultMaxExpandedBytes is the default of Limits.MaxExpandedBytes when
	// MaxBytes has its default too.
	DefaultMaxExpandedBytes = 4 * DefaultMaxBytes
)

// DefaultLimits returns the limits Parse applies when given the zero Limits.
func DefaultLimits() Limits {
	return Limits{
		MaxBytes: DefaultMaxBytes, MaxNodes: DefaultMaxNodes, MaxDepth: DefaultMaxDepth,
		MaxExpandedBytes: DefaultMaxExpandedBytes,
	}
}

func (l Limits) withDefaults() Limits {
	if l.MaxBytes <= 0 {
		l.MaxBytes = DefaultMaxBytes
	}
	if l.MaxNodes <= 0 {
		l.MaxNodes = DefaultMaxNodes
	}
	if l.MaxDepth <= 0 {
		l.MaxDepth = DefaultMaxDepth
	}
	if l.MaxExpandedBytes <= 0 {
		l.MaxExpandedBytes = 4 * l.MaxBytes
	}
	return l
}

// Document is a parsed manifest file: its node tree and the bytes it was
// read from.
type Document struct {
	root *Node
	data []byte
}

// Root returns the top node of the document. It is never nil.
func (d *Document) Root() *Node { return d.root }

// Bytes returns the bytes the document was parsed from. A signature covers
// exactly these bytes, so they are kept unchanged. The caller must not
// modify them.
func (d *Document) Bytes() []byte { return d.data }

// Parse reads one YAML document. It returns either a document or at least one
// diagnostic of error severity, never both and never neither. It does not
// panic on any input.
func Parse(data []byte, lim Limits) (*Document, []diag.Diagnostic) {
	lim = lim.withDefaults()
	if len(data) > lim.MaxBytes {
		return nil, refuse(diag.TooLarge, 0, 0, "the file is %d bytes; the limit is %d", len(data), lim.MaxBytes)
	}
	// A byte order mark is itself valid UTF-8, so it is checked first to give
	// the more useful message. The UTF-16 and UTF-32 marks are named too: the
	// YAML library would otherwise transcode such a file without a word.
	if hasBOM(data) {
		return nil, refuse(diag.BOMPresent, 1, 1, "the file starts with a byte order mark; a manifest is UTF-8 without one")
	}
	if !utf8.Valid(data) {
		line, col := invalidUTF8Position(data)
		return nil, refuse(diag.NotUTF8, line, col, "the file is not valid UTF-8")
	}
	// YAML 1.1 treats NEL, LS and PS as line breaks; YAML 1.2 does not, and
	// the library follows 1.1. A file that contains one would be read as
	// different mappings by loaders of the two versions, so it is refused.
	if line, col, name := unsupportedLineBreak(data); name != "" {
		return nil, refuse(diag.UnsupportedLineBreak, line, col,
			"the file contains the character %s, which YAML 1.1 reads as a line break and YAML 1.2 does not", name)
	}

	docs, ds := load(data, lim)
	if ds != nil {
		return nil, ds
	}
	switch len(docs) {
	case 0:
		return nil, refuse(diag.EmptyDocument, 0, 0, "the file contains no YAML document")
	case 1:
	default:
		return nil, refuse(diag.MultipleDocuments, docs[1].Line, docs[1].Column,
			"the file contains more than one YAML document; a manifest is exactly one")
	}

	c := converter{lim: lim, done: map[*yaml.Node]*converted{}}
	top := docs[0]
	if top.Kind == yaml.DocumentNode {
		if len(top.Content) != 1 {
			return nil, refuse(diag.EmptyDocument, 0, 0, "the file contains no YAML document")
		}
		top = top.Content[0]
	}
	root, d := c.convert(top)
	if d != nil {
		return nil, []diag.Diagnostic{*d}
	}
	if root.depth > lim.MaxDepth {
		return nil, refuse(diag.TooDeep, 0, 0, "the document nests deeper than %d levels", lim.MaxDepth)
	}
	return &Document{root: root.node, data: data}, nil
}

func refuse(code diag.Code, line, col int, format string, args ...any) []diag.Diagnostic {
	return []diag.Diagnostic{{
		Code:     code,
		Severity: diag.SeverityError,
		Message:  fmt.Sprintf(format, args...),
		Line:     line,
		Column:   col,
	}}
}

func hasBOM(data []byte) bool {
	for _, bom := range [][]byte{
		{0xEF, 0xBB, 0xBF},       // UTF-8
		{0xFF, 0xFE},             // UTF-16 LE, and the start of UTF-32 LE
		{0xFE, 0xFF},             // UTF-16 BE
		{0x00, 0x00, 0xFE, 0xFF}, // UTF-32 BE
	} {
		if bytes.HasPrefix(data, bom) {
			return true
		}
	}
	return false
}

// unsupportedLineBreak finds the first NEL (U+0085), LS (U+2028) or PS
// (U+2029) in valid UTF-8 and returns its position and name.
func unsupportedLineBreak(data []byte) (line, col int, name string) {
	// All three start with 0xC2 or 0xE2; most files have neither byte.
	if bytes.IndexByte(data, 0xC2) < 0 && bytes.IndexByte(data, 0xE2) < 0 {
		return 0, 0, ""
	}
	line, col = 1, 1
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		switch r {
		case '\u0085':
			return line, col, "U+0085 (next line)"
		case '\u2028':
			return line, col, "U+2028 (line separator)"
		case '\u2029':
			return line, col, "U+2029 (paragraph separator)"
		case '\n':
			line++
			col = 0
		}
		col++
		data = data[size:]
	}
	return 0, 0, ""
}

func invalidUTF8Position(data []byte) (line, col int) {
	line, col = 1, 1
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		if r == utf8.RuneError && size == 1 {
			return line, col
		}
		if r == '\n' {
			line++
			col = 1
		} else {
			col++
		}
		data = data[size:]
	}
	return 0, 0
}

// load runs the YAML library over the input and returns the document nodes
// of the stream. It stops after the second document: one more than allowed
// is enough to refuse the file.
func load(data []byte, lim Limits) (docs []*yaml.Node, ds []diag.Diagnostic) {
	// The library is the one part of the read path this package does not
	// control. A panic in it must become a refusal, never a crash.
	defer func() {
		if r := recover(); r != nil {
			docs, ds = nil, refuse(diag.InvalidYAML, 0, 0, "the YAML parser failed: %v", r)
		}
	}()

	tooDeep := false
	limits := loaderlimits.New(
		loaderlimits.DepthFunc(func(depth int, _ *yaml.DepthContext) error {
			if depth > lim.MaxDepth {
				tooDeep = true
				return errors.New("nesting limit exceeded")
			}
			return nil
		}),
		// Nodes are loaded without expanding aliases; the converter counts
		// the expansion itself against MaxNodes.
		loaderlimits.AliasNone(),
	)
	loader, err := yaml.NewLoader(bytes.NewReader(data), yaml.WithPlugin(limits))
	if err != nil {
		return nil, refuse(diag.InvalidYAML, 0, 0, "the YAML parser could not start: %v", err)
	}
	for len(docs) < 2 {
		var n yaml.Node
		err := loader.Load(&n)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if tooDeep {
				return nil, refuse(diag.TooDeep, 0, 0, "the document nests deeper than %d levels", lim.MaxDepth)
			}
			line, col, msg := 0, 0, err.Error()
			var le *yaml.LoadError
			if errors.As(err, &le) {
				line, col, msg = le.Mark.Line, le.Mark.Column, le.Message
				if le.ContextMsg != "" {
					msg = le.ContextMsg + ": " + msg
				}
			}
			return nil, refuse(diag.InvalidYAML, line, col, "not valid YAML: %s", msg)
		}
		docs = append(docs, &n)
	}
	return docs, nil
}

// converted is a converted node with the size and depth of its tree once
// aliases are expanded.
type converted struct {
	node  *Node
	size  int
	depth int
	// bytes is the total length of the scalar text in the expanded tree.
	bytes int
	// open is true while the node's own subtree is being converted. Meeting
	// an open node again means an alias points at one of its ancestors.
	open bool
}

type converter struct {
	lim  Limits
	done map[*yaml.Node]*converted
}

// convert builds the Node for a YAML node. Each YAML node is converted once;
// an alias reuses the converted target, and adds the target's size to the
// count, so a small file that expands to a huge tree is refused without the
// tree ever being built.
func (c *converter) convert(n *yaml.Node) (*converted, *diag.Diagnostic) {
	if n.Kind == yaml.AliasNode {
		if n.Alias == nil {
			return nil, fail(diag.InvalidYAML, n, "an alias has no target")
		}
		target, ok := c.done[n.Alias]
		if !ok || target.open {
			return nil, fail(diag.AliasCycle, n, "the alias *%s refers to a node that contains it", diag.Clip(n.Value, diag.MaxValueLength))
		}
		return target, nil
	}
	if prev, ok := c.done[n]; ok {
		// The library shares a node only through an alias, which is handled
		// above; this guards against a tree that is not one.
		if prev.open {
			return nil, fail(diag.AliasCycle, n, "a node contains itself")
		}
		return prev, nil
	}

	tag, d := explicitTag(n)
	if d != nil {
		return nil, d
	}
	out := &Node{Line: n.Line, Column: n.Column, Tag: tag}
	res := &converted{node: out, size: 1, depth: 1, open: true}
	c.done[n] = res

	switch n.Kind {
	case yaml.ScalarNode:
		out.Kind = ScalarKind
		out.Text = n.Value
		out.Style = scalarStyle(n.Style)
		res.depth = 0
		res.bytes = len(n.Value)
		if res.bytes > c.lim.MaxExpandedBytes {
			return nil, c.tooMuchText(n)
		}
	case yaml.SequenceNode:
		out.Kind = SequenceKind
		out.Items = make([]*Node, 0, len(n.Content))
		for _, item := range n.Content {
			child, d := c.convert(item)
			if d != nil {
				return nil, d
			}
			if d := c.add(res, child, item); d != nil {
				return nil, d
			}
			out.Items = append(out.Items, child.node)
		}
	case yaml.MappingNode:
		out.Kind = MappingKind
		if len(n.Content)%2 != 0 {
			return nil, fail(diag.InvalidYAML, n, "a mapping has a key without a value")
		}
		out.Entries = make([]Entry, 0, len(n.Content)/2)
		seen := make(map[string]struct{}, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if k.Kind == yaml.AliasNode && k.Alias != nil && k.Alias.Kind == yaml.ScalarNode {
				// An alias to a scalar is a legal key; the scalar's text is
				// the key.
			} else if k.Kind != yaml.ScalarNode {
				return nil, fail(diag.NonScalarKey, k, "a mapping key is not a scalar")
			}
			key, d := c.convert(k)
			if d != nil {
				return nil, d
			}
			// The YAML 1.2 core schema has no merge key. A loader that
			// implements it and one that does not give different manifests
			// for the same bytes, so the key is refused.
			if key.node.Text == "<<" && key.node.Style == Plain && key.node.Tag == "" {
				return nil, fail(diag.MergeKey, k, `the merge key "<<" is not part of YAML 1.2 and is not supported`)
			}
			if _, dup := seen[key.node.Text]; dup {
				return nil, fail(diag.DuplicateKey, k, "the key %q appears twice in one mapping", diag.Clip(key.node.Text, diag.MaxValueLength))
			}
			seen[key.node.Text] = struct{}{}
			val, d := c.convert(v)
			if d != nil {
				return nil, d
			}
			if d := c.add(res, key, k); d != nil {
				return nil, d
			}
			if d := c.add(res, val, v); d != nil {
				return nil, d
			}
			out.Entries = append(out.Entries, Entry{Key: key.node, Value: val.node})
		}
	default:
		return nil, fail(diag.InvalidYAML, n, "unexpected YAML node")
	}
	res.open = false
	return res, nil
}

// add accounts for a child in its parent's expanded size and depth.
func (c *converter) add(parent, child *converted, at *yaml.Node) *diag.Diagnostic {
	parent.size += child.size
	if parent.size > c.lim.MaxNodes {
		return fail(diag.TooManyNodes, at, "the document has more than %d nodes once its aliases are expanded", c.lim.MaxNodes)
	}
	// Each side is at most the limit, so the sum cannot overflow.
	parent.bytes += child.bytes
	if parent.bytes > c.lim.MaxExpandedBytes {
		return c.tooMuchText(at)
	}
	if d := child.depth + 1; d > parent.depth {
		parent.depth = d
	}
	if parent.depth > c.lim.MaxDepth {
		return fail(diag.TooDeep, at, "the document nests deeper than %d levels once its aliases are expanded", c.lim.MaxDepth)
	}
	return nil
}

func (c *converter) tooMuchText(at *yaml.Node) *diag.Diagnostic {
	return fail(diag.ExpandedTooLarge, at,
		"the document holds more than %d bytes of text once its aliases are expanded", c.lim.MaxExpandedBytes)
}

func fail(code diag.Code, n *yaml.Node, format string, args ...any) *diag.Diagnostic {
	return &diag.Diagnostic{
		Code:     code,
		Severity: diag.SeverityError,
		Message:  fmt.Sprintf(format, args...),
		Line:     n.Line,
		Column:   n.Column,
	}
}

// explicitTag returns the tag written on the node in short form, or "" when
// none was written. A tag outside the YAML 1.2 core schema, or one that does
// not fit the node's kind, is refused: such tags ask a loader to build a
// language-specific object.
func explicitTag(n *yaml.Node) (string, *diag.Diagnostic) {
	if n.Tag == "!" {
		// The non-specific tag "!" forces a scalar to be text and leaves a
		// collection what it is.
		if n.Kind == yaml.ScalarNode {
			return TagString, nil
		}
		return "", nil
	}
	if n.Style&yaml.TaggedStyle == 0 {
		return "", nil
	}
	tag := n.Tag
	if rest, ok := strings.CutPrefix(tag, "tag:yaml.org,2002:"); ok {
		tag = "!!" + rest
	}
	var ok bool
	switch n.Kind {
	case yaml.ScalarNode:
		switch tag {
		case TagString, TagBool, TagInt, TagFloat, TagNull:
			ok = true
		}
	case yaml.MappingNode:
		ok = tag == TagMapping
	case yaml.SequenceNode:
		ok = tag == TagSequence
	}
	if !ok {
		return "", fail(diag.UnsupportedTag, n, "the tag %q is not allowed; only the YAML 1.2 core tags are", diag.Clip(n.Tag, diag.MaxValueLength))
	}
	return tag, nil
}

func scalarStyle(s yaml.Style) Style {
	switch {
	case s&yaml.DoubleQuotedStyle != 0:
		return DoubleQuoted
	case s&yaml.SingleQuotedStyle != 0:
		return SingleQuoted
	case s&yaml.LiteralStyle != 0:
		return Literal
	case s&yaml.FoldedStyle != 0:
		return Folded
	}
	return Plain
}
