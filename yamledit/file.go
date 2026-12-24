package yamledit

import (
	"bytes"
	"errors"
	"io"
	"unicode/utf8"

	yaml "go.yaml.in/yaml/v4"
)

// MaxBytes is the largest input [Parse] accepts.
const MaxBytes = 8 << 20

// maxDepth bounds every recursive walk over the node tree.
const maxDepth = 512

// File is a parsed YAML document together with its original bytes and the
// byte span of every node. A File is immutable after [Parse] and safe for
// concurrent use.
type File struct {
	src   []byte
	root  *yaml.Node
	lines []int // byte offset of the start of each line
	eol   string
	info  map[*yaml.Node]*nodeInfo
	order []*yaml.Node // every node in document order
	style fileStyle

	spans    []span // the bytes of every placed scalar, in source order
	unplaced []int  // the reported position of every scalar not placed, sorted
	idx      indexes

	last    struct{ line, col, offset int } // the position offsetOf found last
	decoded int                             // the characters offsetOf went over, which a test counts
}

// nodeInfo is what the scanner worked out about one node.
type nodeInfo struct {
	parent *yaml.Node
	index  int // index in parent.Content
	order  int // index in File.order
	depth  int // number of ancestors
	// anchored is set when the node or anything below it carries an anchor.
	anchored bool
	// inFlow is set when the node stands inside a flow collection.
	inFlow bool
	pos    int // byte offset of the position the parser reported; -1 if unknown

	// start and end are the node's own bytes: after any anchor and tag, up to
	// the last byte of its content. An absent value has start == end.
	start, end int
	// intro is the offset just after the ':' or '-' that introduces the
	// node; -1 when it has none (the root, a key, a flow sequence item).
	intro int
	// absent marks a value with no bytes of its own, as in "key:".
	absent bool
	// closing is the offset of a flow collection's closing bracket.
	closing int
	// implicit marks a flow mapping written without braces, as in [a: 1].
	implicit bool
	// dashes holds the offset of each item's '-' in a block sequence.
	dashes []int
	block  *blockInfo
	// err is set when the node could not be placed exactly. An edit that
	// needs this node's span is refused with it.
	err *Error
}

// blockInfo describes a block scalar (| or >).
type blockInfo struct {
	headerEnd  int  // end of the indicator, as in "|2-"
	headerLine int  // end of the header line, before its line break
	indent     int  // columns the content is indented; -1 when it has no content
	explicit   byte // the indentation indicator digit, or 0
	chomp      byte // '-', '+' or 0 for clip
	folded     bool
	comment    bool // the header line carries a comment
}

// Parse reads one YAML document and works out the byte span of every node.
// It refuses input the engine could not edit exactly: a byte order mark,
// invalid UTF-8, a line break other than LF or CRLF, more than one document,
// or no document. The returned File keeps a private copy of src.
func Parse(src []byte) (*File, error) {
	f, err := parse(src)
	if err != nil {
		return nil, err
	}
	return f, nil
}

func parse(src []byte) (*File, *Error) {
	if err := admit(src); err != nil {
		return nil, err
	}
	f := &File{src: bytes.Clone(src), info: map[*yaml.Node]*nodeInfo{}}
	var err *Error
	if f.lines, f.eol, err = scanLines(f.src); err != nil {
		return nil, err
	}
	root, err := load(f.src)
	if err != nil {
		return nil, err
	}
	f.root = root
	if err := f.indexNode(root, nil, 0, 0); err != nil {
		return nil, err
	}
	f.measure(root)
	f.indexSpans()
	f.style = f.detectStyle()
	return f, nil
}

// admit is the first gate of Parse: the size, the encoding and the byte
// order mark.
func admit(src []byte) *Error {
	if len(src) > MaxBytes {
		return refuse(CodeTooLarge, "the input is larger than 8 MiB")
	}
	if !utf8.Valid(src) {
		return refuse(CodeNotUTF8, "")
	}
	if bytes.HasPrefix(src, []byte("\xef\xbb\xbf")) {
		return refuse(CodeBOM, "")
	}
	return nil
}

// accepts reports whether Parse would accept src: every reason Parse has to
// refuse, without the work of placing the nodes. The re-parse check uses it,
// so that whatever Apply returns can be parsed again. It returns the root
// node for the comparison of structure.
func accepts(src []byte) (*yaml.Node, *Error) {
	if err := admit(src); err != nil {
		return nil, err
	}
	if _, _, err := scanLines(src); err != nil {
		return nil, err
	}
	root, err := load(src)
	if err != nil {
		return nil, err
	}
	if deeper(root, maxDepth) {
		return nil, refuse(CodeTooDeep, "")
	}
	return root, nil
}

// deeper reports whether n has a node more than limit levels below it.
func deeper(n *yaml.Node, limit int) bool {
	if limit < 0 {
		return true
	}
	if n.Kind == yaml.AliasNode {
		return false
	}
	for _, c := range n.Content {
		if deeper(c, limit-1) {
			return true
		}
	}
	return false
}

// load decodes exactly one document and returns its root node.
func load(src []byte) (*yaml.Node, *Error) {
	loader, err := yaml.NewLoader(bytes.NewReader(src))
	if err != nil {
		return nil, refuse(CodeParse, err.Error())
	}
	var doc yaml.Node
	if err := loader.Load(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, refuse(CodeEmptyDocument, "")
		}
		return nil, refuse(CodeParse, err.Error())
	}
	var next yaml.Node
	switch err := loader.Load(&next); {
	case err == nil:
		return nil, refuse(CodeMultipleDocuments, "")
	case !errors.Is(err, io.EOF):
		return nil, refuse(CodeParse, err.Error())
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return nil, refuse(CodeEmptyDocument, "")
	}
	return doc.Content[0], nil
}

// Bytes returns a copy of the original bytes.
func (f *File) Bytes() []byte { return bytes.Clone(f.src) }

// scanLines returns where each line starts and the file's line ending. The
// parser also counts a lone CR, NEL, LS and PS as line breaks; a file with
// one of those is refused so that a line number always maps to one offset.
func scanLines(src []byte) (lines []int, eol string, err *Error) {
	lines = []int{0}
	var lf, crlf int
	for i := 0; i < len(src); i++ {
		switch src[i] {
		case '\n':
			lf++
			lines = append(lines, i+1)
		case '\r':
			if i+1 >= len(src) || src[i+1] != '\n' {
				return nil, "", refuse(CodeLineBreak, "a carriage return without a line feed")
			}
			crlf++
			lf--
		case 0xc2:
			if i+1 < len(src) && src[i+1] == 0x85 {
				return nil, "", refuse(CodeLineBreak, "U+0085 (NEL)")
			}
		case 0xe2:
			if i+2 < len(src) && src[i+1] == 0x80 && (src[i+2] == 0xa8 || src[i+2] == 0xa9) {
				return nil, "", refuse(CodeLineBreak, "U+2028 or U+2029")
			}
		}
	}
	eol = "\n"
	if crlf > lf {
		eol = "\r\n"
	}
	return lines, eol, nil
}

// offsetOf converts the parser's one-based line and column to a byte offset.
// The column counts characters (code points), not bytes.
func (f *File) offsetOf(line, col int) (int, bool) {
	if line < 1 || line > len(f.lines) || col < 1 {
		return 0, false
	}
	// The nodes come in the order of the source, so the search goes on from
	// the position before. From the start of the line, the work for a file
	// written on one line would be quadratic.
	i, c := f.lines[line-1], 1
	if line == f.last.line && col >= f.last.col {
		i, c = f.last.offset, f.last.col
	}
	for ; c < col; c++ {
		if i >= len(f.src) || f.src[i] == '\n' || f.src[i] == '\r' {
			return 0, false
		}
		_, size := utf8.DecodeRune(f.src[i:])
		i += size
		f.decoded++
	}
	f.last.line, f.last.col, f.last.offset = line, col, i
	return i, true
}

func (f *File) indexNode(n, parent *yaml.Node, index, depth int) *Error {
	if depth > maxDepth {
		return refuse(CodeTooDeep, "")
	}
	in := &nodeInfo{parent: parent, index: index, order: len(f.order), depth: depth, intro: -1, closing: -1}
	in.anchored = n.Anchor != ""
	if parent != nil {
		in.inFlow = isFlow(parent) || f.info[parent].inFlow
	}
	pos, ok := f.offsetOf(n.Line, n.Column)
	if ok {
		in.pos = pos
	} else {
		in.pos = -1
		in.err = refuse(CodePositionMismatch, "the parser reported a position outside the source")
	}
	f.info[n] = in
	f.order = append(f.order, n)
	if n.Kind == yaml.AliasNode {
		return nil // n.Alias points back into the tree; it is not a child
	}
	for i, c := range n.Content {
		if err := f.indexNode(c, n, i, depth+1); err != nil {
			return err
		}
		if f.info[c].anchored {
			in.anchored = true
		}
	}
	return nil
}

// Scanning helpers. All offsets are byte offsets into f.src.

func isBlank(b byte) bool { return b == ' ' || b == '\t' }
func isBreak(b byte) bool { return b == '\n' || b == '\r' }

// at returns the byte at i, or 0 at the end of the source.
func (f *File) at(i int) byte {
	if i < 0 || i >= len(f.src) {
		return 0
	}
	return f.src[i]
}

// skipBlanks skips spaces and tabs.
func (f *File) skipBlanks(i int) int {
	for i < len(f.src) && isBlank(f.src[i]) {
		i++
	}
	return i
}

// skipSeparation skips white space, line breaks and comments: everything that
// may stand between two tokens.
func (f *File) skipSeparation(i int) int {
	for i < len(f.src) {
		switch c := f.src[i]; {
		case isBlank(c) || isBreak(c):
			i++
		case c == '#':
			i = f.lineEnd(i)
		default:
			return i
		}
	}
	return i
}

// lineStart returns the offset of the first byte of the line that holds i.
func (f *File) lineStart(i int) int {
	lo, hi := 0, len(f.lines)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if f.lines[mid] <= i {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return f.lines[lo]
}

// lineEnd returns the offset of the line break that ends the line holding i
// (the CR of a CRLF), or the length of the source.
func (f *File) lineEnd(i int) int {
	for i < len(f.src) && !isBreak(f.src[i]) {
		i++
	}
	return i
}

// nextLine returns the offset of the line after the one holding i. ok is
// false when that line has no line break, which only the last line can.
func (f *File) nextLine(i int) (next int, ok bool) {
	e := f.lineEnd(i)
	if e >= len(f.src) {
		return len(f.src), false
	}
	if f.src[e] == '\r' {
		e++
	}
	return e + 1, true
}

// column returns the column of offset i, counted in bytes from the line
// start. It equals the indentation when only spaces and dashes precede i.
func (f *File) column(i int) int { return i - f.lineStart(i) }

// restIsBlank reports whether only spaces and tabs stand between i and the
// end of its line.
func (f *File) restIsBlank(i int) bool {
	j := f.skipBlanks(i)
	return j >= len(f.src) || isBreak(f.src[j])
}

// restIsComment reports whether only white space and an optional comment
// stand between i and the end of its line.
func (f *File) restIsComment(i int) bool {
	j := f.skipBlanks(i)
	return j >= len(f.src) || isBreak(f.src[j]) || f.src[j] == '#'
}

func isFlowIndicator(b byte) bool {
	return b == ',' || b == '[' || b == ']' || b == '{' || b == '}'
}

// skipProperties skips an anchor and a tag, in either order, starting at i.
// It returns the offset just after the last of them.
func (f *File) skipProperties(i int) (int, bool) {
	end := -1
	for range 2 {
		switch f.at(i) {
		case '&':
			i++
			for i < len(f.src) && !isBlank(f.src[i]) && !isBreak(f.src[i]) && !isFlowIndicator(f.src[i]) {
				i++
			}
		case '!':
			if f.at(i+1) == '<' {
				for i < len(f.src) && f.src[i] != '>' && !isBreak(f.src[i]) {
					i++
				}
				if f.at(i) != '>' {
					return 0, false
				}
				i++
			} else {
				i++
				for i < len(f.src) && !isBlank(f.src[i]) && !isBreak(f.src[i]) && !isFlowIndicator(f.src[i]) {
					i++
				}
			}
		default:
			return end, end >= 0
		}
		end = i
		i = f.skipBlanks(i)
	}
	return end, end >= 0
}

func hasProperties(n *yaml.Node) bool {
	return n.Anchor != "" || n.Style&yaml.TaggedStyle != 0
}

func isFlow(n *yaml.Node) bool { return n.Style&yaml.FlowStyle != 0 }

func mismatch(detail string) *Error { return refuse(CodePositionMismatch, detail) }

// measure works out start and end of n and of everything below it. A node
// that cannot be placed gets an error instead; so does every node whose own
// span depends on it.
func (f *File) measure(n *yaml.Node) {
	in := f.info[n]
	if in.err != nil {
		f.poison(n, in.err)
		return
	}
	switch n.Kind {
	case yaml.ScalarNode:
		in.err = f.measureScalar(n, in)
	case yaml.AliasNode:
		in.err = f.measureAlias(in)
	case yaml.MappingNode:
		in.err = f.measureMapping(n, in)
	case yaml.SequenceNode:
		in.err = f.measureSequence(n, in)
	default:
		in.err = mismatch("unexpected node kind")
	}
}

// poison marks every node below n as unplaced.
func (f *File) poison(n *yaml.Node, err *Error) {
	if n.Kind == yaml.AliasNode {
		return
	}
	for _, c := range n.Content {
		if ci := f.info[c]; ci.err == nil {
			ci.err = err
		}
		f.poison(c, err)
	}
}

// contentStart returns where the node's own bytes start: after its anchor
// and tag. propsEnd is the end of those properties, or -1 without any.
func (f *File) contentStart(n *yaml.Node, in *nodeInfo) (start, propsEnd int, err *Error) {
	if !hasProperties(n) {
		return in.pos, -1, nil
	}
	pe, ok := f.skipProperties(in.pos)
	if !ok {
		return 0, 0, mismatch("an anchor or tag was expected")
	}
	return f.skipSeparation(pe), pe, nil
}

func (f *File) measureScalar(n *yaml.Node, in *nodeInfo) *Error {
	start, propsEnd, err := f.contentStart(n, in)
	if err != nil {
		return err
	}
	style := n.Style &^ yaml.TaggedStyle
	if style == 0 && n.Value == "" {
		// An absent value. The parser reports where the next token starts,
		// which differs between block and flow context, so the place just
		// after the introducer is used instead.
		in.absent = true
		switch {
		case propsEnd >= 0:
			in.start = propsEnd
		case in.intro >= 0:
			in.start = in.intro
		default:
			in.start = in.pos
		}
		in.end = in.start
		return nil
	}
	in.start = start
	switch {
	case style&yaml.DoubleQuotedStyle != 0:
		end, ok := f.scanDoubleQuoted(start)
		if !ok {
			return mismatch("a double-quoted scalar was expected")
		}
		in.end = end
	case style&yaml.SingleQuotedStyle != 0:
		end, ok := f.scanSingleQuoted(start)
		if !ok {
			return mismatch("a single-quoted scalar was expected")
		}
		in.end = end
	case style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0:
		return f.measureBlockScalar(n, in, start)
	default:
		end, ok := f.matchPlain(start, n.Value)
		if !ok {
			return mismatch("the plain scalar in the source is not the decoded value")
		}
		in.end = end
	}
	return nil
}

func (f *File) scanDoubleQuoted(i int) (int, bool) {
	if f.at(i) != '"' {
		return 0, false
	}
	for i++; i < len(f.src); i++ {
		switch f.src[i] {
		case '\\':
			i++
		case '"':
			return i + 1, true
		}
	}
	return 0, false
}

func (f *File) scanSingleQuoted(i int) (int, bool) {
	if f.at(i) != '\'' {
		return 0, false
	}
	for i++; i < len(f.src); i++ {
		if f.src[i] != '\'' {
			continue
		}
		if f.at(i+1) == '\'' {
			i++
			continue
		}
		return i + 1, true
	}
	return 0, false
}

// matchPlain walks the source from i and the decoded value side by side and
// returns where the plain scalar ends. Within a line the bytes must be equal.
// At a line break the value has one space (a folded line) or one line feed
// for each empty line. Any other difference means the position is wrong.
func (f *File) matchPlain(i int, value string) (int, bool) {
	src := f.src
	j := 0
	for j < len(value) {
		if i >= len(src) {
			return 0, false
		}
		if c := src[i]; isBlank(c) || isBreak(c) {
			p := i
			for p < len(src) && isBlank(src[p]) {
				p++
			}
			if p < len(src) && isBreak(src[p]) {
				breaks := 0
				for p < len(src) && isBreak(src[p]) {
					if src[p] == '\r' {
						p++
					}
					p++
					breaks++
					for p < len(src) && isBlank(src[p]) {
						p++
					}
				}
				want := 1
				if breaks > 1 {
					want = breaks - 1
				}
				for k := range want {
					if j+k >= len(value) {
						return 0, false
					}
					if folded := value[j+k]; (breaks == 1 && folded != ' ') || (breaks > 1 && folded != '\n') {
						return 0, false
					}
				}
				j += want
				i = p
				continue
			}
		}
		if src[i] != value[j] {
			return 0, false
		}
		i++
		j++
	}
	return i, true
}

func (f *File) measureAlias(in *nodeInfo) *Error {
	i := in.pos
	if f.at(i) != '*' {
		return mismatch("an alias was expected")
	}
	in.start = i
	for i++; i < len(f.src) && !isBlank(f.src[i]) && !isBreak(f.src[i]) && !isFlowIndicator(f.src[i]); i++ {
	}
	in.end = i
	return nil
}

// measureBlockScalar finds the header and the content lines of a | or >
// scalar. The content runs until the first line that is not empty and is
// indented less than the content, and never past the next node.
func (f *File) measureBlockScalar(n *yaml.Node, in *nodeInfo, start int) *Error {
	b := &blockInfo{folded: n.Style&yaml.FoldedStyle != 0, indent: -1}
	want := byte('|')
	if b.folded {
		want = '>'
	}
	if f.at(start) != want {
		return mismatch("a block scalar indicator was expected")
	}
	h := start + 1
	for range 2 {
		switch c := f.at(h); {
		case c == '+' || c == '-':
			b.chomp = c
			h++
		case c >= '1' && c <= '9':
			b.explicit = c
			h++
		}
	}
	b.headerEnd = h
	b.headerLine = f.lineEnd(h)
	b.comment = !f.restIsBlank(h)
	if b.comment && !f.restIsComment(h) {
		return mismatch("unexpected text after a block scalar indicator")
	}
	in.block = b
	in.end = h

	// The content cannot reach the line of the next node.
	bound := len(f.src)
	if in.order+1 < len(f.order) {
		if p := f.info[f.order[in.order+1]].pos; p > b.headerLine {
			bound = f.lineStart(p)
		}
	}

	// The first line of the value that is not all spaces gives the offset of
	// the content inside its first source line.
	lead, hasContent := 0, false
	for line := range splitLines(n.Value) {
		if t := trimLeftSpaces(line); t != "" {
			lead, hasContent = len(line)-len(t), true
			break
		}
	}

	ls, ok := f.nextLine(b.headerLine)
	lastContent, lastLine := -1, -1
	for ok && ls < bound && ls < len(f.src) {
		le := f.lineEnd(ls)
		spaces := 0
		for ls+spaces < le && f.src[ls+spaces] == ' ' {
			spaces++
		}
		allSpaces := ls+spaces == le
		if !allSpaces {
			if !hasContent {
				break
			}
			if b.indent < 0 {
				b.indent = spaces - lead
				if b.indent < 0 {
					return mismatch("the block scalar content is indented less than the decoded value")
				}
			}
			if spaces < b.indent {
				break
			}
			if b.indent == 0 && isDocumentMarker(f.src[ls:le]) {
				break
			}
			lastContent = le
		} else if hasContent && b.indent >= 0 && spaces > b.indent {
			lastContent = le // a line of spaces longer than the indentation is content
		}
		lastLine = le
		ls, ok = f.nextLine(ls)
	}
	switch {
	case b.chomp == '+' && lastLine >= 0:
		in.end = lastLine
	case lastContent >= 0:
		in.end = lastContent
	}
	if hasContent && b.indent < 0 {
		return mismatch("the block scalar has no content in the source")
	}
	return nil
}

func isDocumentMarker(line []byte) bool {
	if len(line) < 3 {
		return false
	}
	m := string(line[:3])
	return (m == "---" || m == "...") && (len(line) == 3 || isBlank(line[3]))
}

func trimLeftSpaces(s string) string {
	for len(s) > 0 && s[0] == ' ' {
		s = s[1:]
	}
	return s
}

// splitLines yields the lines of s without their line feeds.
func splitLines(s string) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		for len(s) > 0 {
			i := 0
			for i < len(s) && s[i] != '\n' {
				i++
			}
			if !yield(s[:i]) {
				return
			}
			if i == len(s) {
				return
			}
			s = s[i+1:]
		}
	}
}

func (f *File) measureMapping(n *yaml.Node, in *nodeInfo) *Error {
	start, _, err := f.contentStart(n, in)
	if err != nil {
		return err
	}
	in.start = start
	flow := isFlow(n)
	if flow && f.at(start) != '{' {
		in.implicit = true // a single pair inside a flow sequence, as in [a: 1]
	}
	var first *Error
	end := start
	if flow && !in.implicit {
		end = start + 1
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, value := n.Content[i], n.Content[i+1]
		f.measure(key)
		ki, vi := f.info[key], f.info[value]
		if ki.err != nil {
			if vi.err == nil {
				vi.err = ki.err
			}
			f.poison(value, ki.err)
			if first == nil {
				first = ki.err
			}
			continue
		}
		vi.intro = f.colonAfter(ki.end)
		if vi.intro < 0 && vi.err == nil {
			vi.pos = ki.end // a key without ':' has its absent value right after it
		}
		f.measure(value)
		if vi.err != nil {
			if first == nil {
				first = vi.err
			}
			continue
		}
		end = max(ki.end, vi.end)
	}
	if first != nil {
		return first
	}
	if flow && !in.implicit {
		closing, ok := f.findClosing(end, '}')
		if !ok {
			return mismatch("the closing brace of a flow mapping was expected")
		}
		in.closing = closing
		end = closing + 1
	}
	in.end = end
	return nil
}

// colonAfter returns the offset just after the ':' that follows a key ending
// at i, or -1 when the key has no value indicator (a flow entry such as {a}).
func (f *File) colonAfter(i int) int {
	if j := f.skipBlanks(i); f.at(j) == ':' {
		return j + 1
	}
	if j := f.skipSeparation(i); f.at(j) == ':' {
		return j + 1 // an explicit key: "? key" and the ':' on a later line
	}
	return -1
}

// findClosing finds a flow collection's closing bracket after its last item,
// allowing white space, comments and one trailing comma.
func (f *File) findClosing(i int, bracket byte) (int, bool) {
	i = f.skipSeparation(i)
	if f.at(i) == ',' {
		i = f.skipSeparation(i + 1)
	}
	return i, f.at(i) == bracket
}

func (f *File) measureSequence(n *yaml.Node, in *nodeInfo) *Error {
	start, _, err := f.contentStart(n, in)
	if err != nil {
		return err
	}
	in.start = start
	if isFlow(n) {
		if f.at(start) != '[' {
			return mismatch("the opening bracket of a flow sequence was expected")
		}
		end := start + 1
		var first *Error
		for _, item := range n.Content {
			f.measure(item)
			if ii := f.info[item]; ii.err != nil {
				if first == nil {
					first = ii.err
				}
			} else {
				end = ii.end
			}
		}
		if first != nil {
			return first
		}
		closing, ok := f.findClosing(end, ']')
		if !ok {
			return mismatch("the closing bracket of a flow sequence was expected")
		}
		in.closing = closing
		in.end = closing + 1
		return nil
	}
	next := start
	for k, item := range n.Content {
		ii := f.info[item]
		c := f.at(next + 1)
		if f.at(next) != '-' || (next+1 < len(f.src) && !isBlank(c) && !isBreak(c)) {
			err := mismatch("the '-' of a sequence item was expected")
			for _, rest := range n.Content[k:] {
				if ri := f.info[rest]; ri.err == nil {
					ri.err = err
				}
				f.poison(rest, err)
			}
			return err
		}
		in.dashes = append(in.dashes, next)
		ii.intro = next + 1
		f.measure(item)
		if ii.err != nil {
			for _, rest := range n.Content[k+1:] {
				if ri := f.info[rest]; ri.err == nil {
					ri.err = ii.err
				}
				f.poison(rest, ii.err)
			}
			return ii.err
		}
		in.end = ii.end
		next = f.skipSeparation(ii.end)
	}
	return nil
}
