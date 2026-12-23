// Package document turns the bytes of a manifest into YAML nodes with source
// positions. It is the only package that touches the YAML library.
//
// Reading is strict and bounded. A file is refused, each time with its own
// diagnostic code, when it is too large, is not UTF-8, starts with a byte
// order mark, contains a line break character that YAML 1.2 does not have,
// declares a YAML version other than 1.2 or a tag handle, is not exactly one
// YAML document, carries a tag outside the YAML 1.2 core schema, repeats a
// mapping key, uses a merge key, or grows past the node, text or depth limit
// once its aliases are expanded.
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
	"math"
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
		// A MaxBytes of the largest int means no limit, and four times it
		// would overflow to a negative limit that refuses every file.
		l.MaxExpandedBytes = math.MaxInt
		if l.MaxBytes <= math.MaxInt/4 {
			l.MaxExpandedBytes = 4 * l.MaxBytes
		}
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

// Directive11 returns the bytes of the document with every "%YAML 1.2"
// directive at its start reading "%YAML 1.1", and the document's own bytes
// when it has none. Nothing else differs, and every byte keeps its place.
//
// The YAML library implements YAML 1.1 and refuses the directive a manifest
// is allowed to have; Parse gives it these bytes. Package yamledit reads
// with the library directly, so a caller that edits a document hands it
// these bytes too, and puts the directive back in the result. The caller
// must not modify them.
func (d *Document) Directive11() []byte {
	// Parse accepted the directives, so they are read again without a
	// refusal.
	minors, _ := scanDirectives(d.data)
	return version11(d.data, minors)
}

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

	// The directives at the start of the file are judged here, before the
	// library sees them: it implements YAML 1.1 and refuses "%YAML 1.2".
	// This comes after the checks above on purpose. scanDirectives reads
	// lines as YAML 1.2 does, and the library would end a line at NEL, LS
	// or PS as well.
	minors, ds := scanDirectives(data)
	if ds != nil {
		return nil, ds
	}
	docs, head, ds := load(version11(data, minors), lim)
	if ds != nil {
		return nil, ds
	}
	if ds := checkDirectives(head, len(minors) > 0); ds != nil {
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

// The directives of a file.
//
// YAML 1.2.2 §6.8: "Each directive is specified on a separate non-indented
// line starting with the '%' indicator", and there are two, YAML and TAG
// (productions 82 to 88). §9.1.5: "A directives document begins with some
// directives followed by an explicit directives end marker line", so a
// directive stands before a "---". Comment lines may stand before and
// between directives (productions 82 and 202).
//
// A manifest is YAML 1.2 (SPEC §2), so the rule here is narrower than the
// one §6.8.1 gives a YAML processor, which "must also accept documents with
// an explicit '%YAML 1.1' directive" and should process a higher minor
// version with a warning:
//
//   - "%YAML 1.2" is read;
//   - any other version is refused (YAMLVersionUnsupported): a file that
//     declares 1.1 asks for the 1.1 reading of yes, no, << and NEL, and
//     nothing says how to read 1.3;
//   - "%TAG" is refused (TagDirectiveUnsupported): a handle is of use only
//     for tags outside the core schema, which are refused themselves.
//
// The library implements YAML 1.1 and refuses "%YAML 1.2" as incompatible.
// It cannot be told otherwise, so it is given a copy of the file in which
// the directive says 1.1: one byte changed, the digit after the point. The
// length of every line is the same, so every position the library reports
// is a position in the file as written. The copy is made in Parse, handed
// to the library as a reader, and dropped; Document.Bytes returns the bytes
// the caller gave.
//
// Two checks keep the changed byte honest. scanDirectives reads only the
// start of the stream, where nothing but blank lines, comment lines and
// directives has been seen: a block scalar or a quoted scalar cannot have
// begun there, so a line that starts with "%" there is a directive and
// never content. And checkDirectives compares what the library then says it
// read with what was found: a directive the library honoured and
// scanDirectives did not see is refused.

// scanDirectives reads the directives at the start of the stream. It
// returns the offset of the minor version digit of every "%YAML 1.2"
// directive, or the refusal of the first directive that is not allowed.
//
// It stops at the first line that is not blank, a comment or a directive.
// A directive it cannot read, and a directive with a name other than YAML
// or TAG, is left to the library, which refuses it.
func scanDirectives(data []byte) (minors []int, ds []diag.Diagnostic) {
	for pos, line := 0, 1; pos < len(data); line++ {
		end := pos + lineLength(data[pos:])
		text := data[pos:end]
		if len(text) > 0 && text[0] == '%' {
			name, rest := directiveWord(text[1:])
			switch string(name) {
			case "TAG":
				return nil, refuse(diag.TagDirectiveUnsupported, line, 1,
					"the file has a %%TAG directive; a manifest has no use for a tag handle, because tags outside the YAML 1.2 core schema are refused")
			case "YAML":
				blanks := len(rest) - len(bytes.TrimLeft(rest, " \t"))
				version, _ := directiveWord(rest[blanks:])
				switch {
				case blanks == 0 || !isVersion(version):
					// Not a version directive the grammar allows.
				case string(version) == "1.2":
					minors = append(minors, pos+1+len(name)+blanks+len("1."))
				default:
					return nil, refuse(diag.YAMLVersionUnsupported, line, 1+len(name)+blanks+1,
						"the file declares YAML %s; a manifest is YAML 1.2, and %%YAML 1.2 is the only version directive that is read",
						diag.Clip(string(version), diag.MaxValueLength))
				}
			}
		} else if rest := bytes.TrimLeft(text, " \t"); len(rest) > 0 && rest[0] != '#' {
			break
		}
		pos = end + breakLength(data[end:])
	}
	return minors, nil
}

// lineLength returns the number of bytes before the first line break of
// data, or all of it. YAML 1.2 breaks a line at LF, CR and CR LF.
func lineLength(data []byte) int {
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		return i
	}
	return len(data)
}

// breakLength returns the length of the line break data starts with.
func breakLength(data []byte) int {
	switch {
	case bytes.HasPrefix(data, []byte("\r\n")):
		return 2
	case len(data) > 0:
		return 1
	}
	return 0
}

// directiveWord splits text at its first space or tab.
func directiveWord(text []byte) (word, rest []byte) {
	if i := bytes.IndexAny(text, " \t"); i >= 0 {
		return text[:i], text[i:]
	}
	return text, nil
}

// isVersion reports whether text is a version as a %YAML directive writes
// it: digits, a point, digits (YAML 1.2.2 production 87).
func isVersion(text []byte) bool {
	major, minor, found := bytes.Cut(text, []byte("."))
	return found && isDigits(major) && isDigits(minor)
}

func isDigits(text []byte) bool {
	for _, c := range text {
		if c < '0' || c > '9' {
			return false
		}
	}
	return len(text) > 0
}

// version11 returns the input for the library: data itself when it has no
// "%YAML 1.2" directive, else a copy in which each one says 1.1. The copy
// has the length and the line breaks of data, and data is not changed.
func version11(data []byte, minors []int) []byte {
	if len(minors) == 0 {
		return data
	}
	copied := bytes.Clone(data)
	for _, at := range minors {
		copied[at] = '1'
	}
	return copied
}

// checkDirectives refuses a document whose directives, as the library read
// them, are not the ones scanDirectives allowed. head is the stream node
// the library returns before the first document; declared says that
// scanDirectives found a "%YAML 1.2" directive.
//
// The library skips more before a directive than scanDirectives does, a
// leading "..." line among it, and such a directive reaches this check
// unjudged. The version it then holds can only be 1.1, which the library
// took as written.
func checkDirectives(head *yaml.Node, declared bool) []diag.Diagnostic {
	if head == nil || head.Stream == nil {
		return nil
	}
	if len(head.Stream.TagDirectives) > 0 {
		return refuse(diag.TagDirectiveUnsupported, head.Line, head.Column,
			"the file has a %%TAG directive; a manifest has no use for a tag handle, because tags outside the YAML 1.2 core schema are refused")
	}
	switch version := head.Stream.Version; {
	case version != nil && !declared:
		return refuse(diag.YAMLVersionUnsupported, head.Line, head.Column,
			"the file declares YAML %d.%d; a manifest is YAML 1.2, and %%YAML 1.2 at the start of the file is the only version directive that is read",
			version.Major, version.Minor)
	case version == nil && declared:
		// The byte that was changed must be the directive the library
		// honoured. If it read no directive, it read the byte as something
		// else, and the document is not the file as written.
		return refuse(diag.InvalidYAML, head.Line, head.Column, "not valid YAML: the %%YAML directive is not at the start of a document")
	}
	return nil
}

// load runs the YAML library over the input and returns the document nodes
// of the stream, and the stream node that precedes the first of them, which
// holds its directives. It stops after the second document: one more than
// allowed is enough to refuse the file.
func load(data []byte, lim Limits) (docs []*yaml.Node, head *yaml.Node, ds []diag.Diagnostic) {
	// The library is the one part of the read path this package does not
	// control. A panic in it must become a refusal, never a crash.
	defer func() {
		if r := recover(); r != nil {
			docs, head, ds = nil, nil, refuse(diag.InvalidYAML, 0, 0, "the YAML parser failed: %v", r)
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
	// With stream nodes the library returns a stream node before each
	// document and one at the end. The one before a document holds the
	// directives it read for that document.
	loader, err := yaml.NewLoader(bytes.NewReader(data), yaml.WithPlugin(limits), yaml.WithStreamNodes())
	if err != nil {
		return nil, nil, refuse(diag.InvalidYAML, 0, 0, "the YAML parser could not start: %v", err)
	}
	var stream *yaml.Node
	for len(docs) < 2 {
		var n yaml.Node
		err := loader.Load(&n)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if tooDeep {
				return nil, nil, refuse(diag.TooDeep, 0, 0, "the document nests deeper than %d levels", lim.MaxDepth)
			}
			line, col, msg := 0, 0, err.Error()
			var le *yaml.LoadError
			if errors.As(err, &le) {
				line, col, msg = le.Mark.Line, le.Mark.Column, le.Message
				if le.ContextMsg != "" {
					msg = le.ContextMsg + ": " + msg
				}
			}
			return nil, nil, refuse(diag.InvalidYAML, line, col, "not valid YAML: %s", msg)
		}
		if n.Kind == yaml.StreamNode {
			stream = &n
			continue
		}
		if len(docs) == 0 {
			head = stream
		}
		docs = append(docs, &n)
	}
	return docs, head, nil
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
	// Each side is at most its limit, but a limit may be larger than half
	// the largest int, so the sums stop at that value instead of wrapping
	// to a negative count that would pass the limit.
	parent.size = addCapped(parent.size, child.size)
	if parent.size > c.lim.MaxNodes {
		return fail(diag.TooManyNodes, at, "the document has more than %d nodes once its aliases are expanded", c.lim.MaxNodes)
	}
	parent.bytes = addCapped(parent.bytes, child.bytes)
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

// addCapped returns a+b for two counts that are not negative, and the
// largest int when the sum would be larger.
func addCapped(a, b int) int {
	if a > math.MaxInt-b {
		return math.MaxInt
	}
	return a + b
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
