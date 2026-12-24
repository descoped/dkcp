package yamledit

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v4"
)

type opKind int

const (
	opInvalid opKind = iota
	opSet
	opDelete
	opAppend
)

// Edit is one change to a file. Build it with [Set], [Delete] or [Append]
// and pass it to [File.Apply].
type Edit struct {
	op    opKind
	path  Path
	value Value
}

// Set gives the node at p the value v.
//
// When the node exists it is replaced: a scalar by a scalar keeps its place
// and its quoting style; any other replacement rewrites the node in the style
// it had. When the last key of p does not exist, the key is inserted after
// the last entry of its mapping, written like its siblings. Missing keys
// before the last one are created as nested mappings.
func Set(p Path, v Value) Edit { return Edit{op: opSet, path: slices.Clone(p), value: v} }

// Delete removes the node at p: a mapping key together with its value, or a
// sequence item. The comment lines directly above it (no blank line between,
// same indentation) go with it, as do the comment at the end of its last line
// and comment lines directly below that are indented deeper. Deleting the
// only entry of a block collection leaves {} or [].
func Delete(p Path) Edit { return Edit{op: opDelete, path: slices.Clone(p)} }

// Append adds v as the last item of the sequence at p.
func Append(p Path, v Value) Edit { return Edit{op: opAppend, path: slices.Clone(p), value: v} }

// splice replaces src[start:end] with text.
type splice struct {
	start, end int
	text       string
	// depth orders insertions at the same offset: the deeper container's
	// text comes first, because its lines belong to the earlier block.
	depth int
	seq   int
	// shared marks a splice that several edits of one Apply may each ask
	// for, with the same bytes: it is applied once.
	shared bool
	// fills marks the value of a key or a dash that had none. It ends the
	// line of its key, so it comes before every line inserted at the same
	// offset.
	fills bool
	// gone says what the splice deletes, when that is an entry that has
	// neighbours. joinDeletes needs it.
	gone deleted
}

// deleted is an entry that one splice deletes: entry index of the flow
// collection flow, or the lines from first on, below the node above.
type deleted struct {
	flow  *yaml.Node
	index int

	lines bool
	first int
	above *yaml.Node
}

// plan is one edit worked out against the original file: the bytes to change
// and the change to the expected structure.
type plan struct {
	splices []splice
	mutate  func(m *model) *Error
}

func (e Edit) plan(f *File) (*plan, *Error) {
	path := e.path.String()
	switch e.op {
	case opSet:
		height, err := e.value.check()
		if err != nil {
			return nil, err.at(path)
		}
		r, err := f.resolve(e.path)
		if err != nil {
			return nil, err
		}
		if r.node != nil {
			if err := tooDeep(f.depthOf(r.node), height); err != nil {
				return nil, err.at(path)
			}
			p, err := f.planReplace(r.node, e.value)
			return p, err.at(path)
		}
		rest := e.path[r.missing:]
		for _, s := range rest {
			if s.kind != stepKey {
				return nil, refuse(CodePathNotFound, "").at(e.path[:r.missing+1].String())
			}
		}
		// Each missing key is one more level; the mappings for them are
		// built only when the whole chain fits.
		if err := tooDeep(f.depthOf(r.last)+len(rest), height); err != nil {
			return nil, err.at(path)
		}
		v := e.value
		for i := len(rest) - 1; i >= 1; i-- {
			v = Map(F(rest[i].key, v))
		}
		p, err := f.planInsert(r.last, rest[0].key, v)
		return p, err.at(path)
	case opDelete:
		r, err := f.resolve(e.path)
		if err != nil {
			return nil, err
		}
		if r.node == nil {
			return nil, refuse(CodePathNotFound, "").at(e.path[:r.missing+1].String())
		}
		if len(e.path) == 0 {
			return nil, refuse(CodeUnsupportedOperation, "the root cannot be deleted").at(path)
		}
		if e.path[len(e.path)-1].kind != stepKey {
			p, err := f.planDeleteItem(r.node)
			return p, err.at(path)
		}
		p, err := f.planDelete(r.node)
		return p, err.at(path)
	case opAppend:
		height, err := e.value.check()
		if err != nil {
			return nil, err.at(path)
		}
		r, err := f.resolve(e.path)
		if err != nil {
			return nil, err
		}
		if r.node == nil {
			return nil, refuse(CodePathNotFound, "").at(e.path[:r.missing+1].String())
		}
		if err := tooDeep(f.depthOf(r.node)+1, height); err != nil {
			return nil, err.at(path)
		}
		p, err := f.planAppend(r.node, e.value)
		return p, err.at(path)
	}
	return nil, refuse(CodeUnsupportedOperation, "the zero Edit")
}

// tooDeep refuses a value of the given height that would stand depth levels
// below the root when its lowest node would be deeper than Parse accepts.
func tooDeep(depth, height int) *Error {
	if depth+height > maxDepth {
		return refuse(CodeTooDeep, "the value would reach "+strconv.Itoa(depth+height)+" levels below the root; the limit is "+strconv.Itoa(maxDepth))
	}
	return nil
}

// depthOf returns how many ancestors n has.
func (f *File) depthOf(n *yaml.Node) int { return f.info[n].depth }

// inFlow reports whether n stands inside a flow collection.
func (f *File) inFlow(n *yaml.Node) bool { return f.info[n].inFlow }

// hasAnchor reports whether n or anything below it carries an anchor.
func (f *File) hasAnchor(n *yaml.Node) bool { return f.info[n].anchored }

// peersOf returns existing nodes in the same role as n, n included: the same
// key in sibling sequence items, or else the other values of its mapping;
// for a sequence item, the other items. It returns the nearest ones, at most
// maxPeers.
func (f *File) peersOf(n *yaml.Node) []*yaml.Node {
	in := f.info[n]
	p := in.parent
	switch {
	case p == nil:
	case p.Kind == yaml.SequenceNode:
		return near(p.Content, in.index)
	case p.Kind == yaml.MappingNode && in.index%2 == 1 && p.Content[in.index-1].Kind == yaml.ScalarNode:
		return f.keyPeers(p, p.Content[in.index-1].Value, in.index/2)
	}
	return []*yaml.Node{n}
}

// keyPeers returns nodes in the role of key in mapping m: the values of the
// same key in the sequence items around m, or else the values of m around
// pair at. For a key that m does not have yet, at is the number of pairs.
func (f *File) keyPeers(m *yaml.Node, key string, at int) []*yaml.Node {
	mi := f.info[m]
	if s := mi.parent; s != nil && s.Kind == yaml.SequenceNode {
		if out := f.childPeers(near(s.Content, mi.index), key); len(out) > 1 || (len(out) == 1 && f.info[out[0]].parent != m) {
			return out
		}
	}
	pairs := len(m.Content) / 2
	lo := 0
	if pairs > maxPeers {
		lo = min(max(0, at-maxPeers/2), pairs-maxPeers)
	}
	out := make([]*yaml.Node, 0, min(pairs, maxPeers))
	for i := lo; i < min(pairs, lo+maxPeers); i++ {
		out = append(out, m.Content[2*i+1])
	}
	f.tick(len(out))
	return out
}

// localRenderer returns a renderer that indents nested blocks the way
// mapping m already does, and like the rest of the file where m shows nothing.
func (f *File) localRenderer(m *yaml.Node) *renderer {
	r := f.newRenderer()
	if m != nil && m.Kind == yaml.MappingNode && !isFlow(m) {
		if off, ok := f.nestedOffset(m, yaml.MappingNode); ok && off > 0 {
			r.mapOffset = off
		}
		if off, ok := f.nestedOffset(m, yaml.SequenceNode); ok && off >= 0 {
			r.seqOffset = off
		}
	}
	return r
}

// planReplace replaces the existing node n with v.
func (f *File) planReplace(n *yaml.Node, v Value) (*plan, *Error) {
	in := f.info[n]
	switch {
	case n.Kind == yaml.AliasNode:
		return nil, refuse(CodeAlias, "the node is an alias")
	case f.hasAnchor(n):
		return nil, refuse(CodeAnchored, "the node is anchored, or contains an anchored node")
	case in.err != nil:
		return nil, in.err
	case n.Style&yaml.TaggedStyle != 0:
		return nil, refuse(CodeTagged, "")
	}
	if n.Kind == yaml.ScalarNode && v.isScalar() {
		return f.planScalar(n, v, false)
	}
	return f.planReplaceNode(n, v)
}

// replaceInModel returns the mutation that puts vm where n was.
func replaceInModel(n *yaml.Node, vm *mnode) func(*model) *Error {
	return func(m *model) *Error {
		*m.of[n] = *vm
		return nil
	}
}

// planScalar replaces scalar n with scalar v. Only the bytes of the scalar
// change. With render set, an equal value is written out again instead of
// being left alone; the tests use that to measure the renderer.
func (f *File) planScalar(n *yaml.Node, v Value, render bool) (*plan, *Error) {
	in := f.info[n]
	vm, err := valueModel(v)
	if err != nil {
		return nil, err
	}
	p := &plan{mutate: replaceInModel(n, vm)}
	style := n.Style &^ yaml.TaggedStyle
	if !render {
		same := n.Value == v.text && !in.absent
		if same && ((v.kind == kindString && n.Tag == "!!str") || (v.kind == kindPlain && style == 0)) {
			return p, nil // already this value: no byte changes
		}
	}
	flow := f.inFlow(n)
	r := f.newRenderer()
	peers := f.peersOf(n)
	switch {
	case in.absent:
		if in.intro < 0 {
			return nil, refuse(CodeUnsupportedLayout, "an absent value with no ':' or '-' before it")
		}
		text, err := r.scalar(v, peers, flow, 0)
		if err != nil {
			return nil, err
		}
		p.splices = []splice{{start: in.start, end: f.absentEnd(in), text: " " + text, fills: true}}
	case in.block != nil:
		return f.planBlockScalar(n, v, p, r, peers)
	default:
		text, err := r.scalar(v, peers, flow, style)
		if err != nil {
			return nil, err
		}
		p.splices = []splice{{start: in.start, end: in.end, text: text}}
	}
	return p, nil
}

// planBlockScalar replaces a block scalar. The new value stays a block
// scalar at the same indentation when it has that form; the indicator is
// rewritten only if the chomping changes. Otherwise the value is written
// quoted on the header line and the content lines are removed. A comment on
// the header line is kept either way.
func (f *File) planBlockScalar(n *yaml.Node, v Value, p *plan, r *renderer, peers []*yaml.Node) (*plan, *Error) {
	in := f.info[n]
	b := in.block
	contentEnd := max(in.end, b.headerLine)
	old := string(f.src[in.start:b.headerEnd])
	if v.kind == kindString {
		lines, trailing, indicator, ok := literalBody(v.text)
		noBreak := f.lineEnd(in.end) == len(f.src)
		ok = ok && b.indent >= 0 && (!indicator || b.explicit != 0) && (trailing <= 1 || b.chomp == '+') && !(trailing >= 1 && noBreak)
		if ok {
			header := "|"
			if b.folded && len(lines) == 1 {
				header = ">" // one line folds to itself
			}
			if b.explicit != 0 {
				header += string(b.explicit)
			}
			var chomp byte
			switch {
			case trailing == 0 && noBreak:
				// The file ends in the block's last line, with no line
				// break: every chomping indicator reads the same there.
				chomp = b.chomp
			case trailing == 0:
				chomp = '-'
			case trailing > 1 || b.chomp == '+':
				chomp = '+' // a kept block stays kept: its span holds all its lines
			}
			if chomp != 0 {
				header += string(chomp)
			}
			if header[0] == old[0] && chomp == b.chomp {
				header = old // same meaning: keep the bytes, such as "|-2"
			}
			if err := r.spend(blockSize(lines, b.indent, f.eol) + trailing*len(f.eol)); err != nil {
				return nil, err
			}
			content := r.blockLines(lines, b.indent) + strings.Repeat(f.eol, max(0, trailing-1))
			if header != old {
				p.splices = append(p.splices, splice{start: in.start, end: b.headerEnd, text: header})
			}
			if content != string(f.src[b.headerLine:contentEnd]) {
				p.splices = append(p.splices, splice{start: b.headerLine, end: contentEnd, text: content})
			}
			return p, nil
		}
	}
	text, err := r.scalar(v, peers, false, 0)
	if err != nil {
		return nil, err
	}
	p.splices = append(p.splices, splice{start: in.start, end: b.headerEnd, text: text})
	if contentEnd > b.headerLine {
		p.splices = append(p.splices, splice{start: b.headerLine, end: contentEnd})
	}
	return p, nil
}

// planReplaceNode replaces n when the old or the new value is a collection.
// The span runs from the node's introducer (':' or '-') to its end, so the
// new value may move between the key's line and lines of its own.
func (f *File) planReplaceNode(n *yaml.Node, v Value) (*plan, *Error) {
	in := f.info[n]
	parent := in.parent
	if parent == nil {
		return nil, refuse(CodeUnsupportedOperation, "the root cannot be replaced")
	}
	vm, err := valueModel(v)
	if err != nil {
		return nil, err
	}
	p := &plan{mutate: replaceInModel(n, vm)}
	peers := f.peersOf(n)
	if in.implicit {
		return nil, refuse(CodeUnsupportedLayout, "a flow mapping without braces")
	}
	if f.inFlow(n) {
		r := f.newRenderer()
		text, err := r.flow(v, peers)
		if err != nil {
			return nil, err
		}
		if in.absent {
			if in.intro < 0 {
				return nil, refuse(CodeUnsupportedLayout, "an absent value with no ':' before it")
			}
			text = " " + text
		}
		if f.commentIn(in.start, in.end) {
			return nil, refuse(CodeCommentInSpan, "a comment inside the replaced node")
		}
		p.splices = []splice{{start: in.start, end: in.end, text: text}}
		return p, nil
	}
	if in.intro < 0 {
		return nil, refuse(CodeUnsupportedLayout, "the node has no ':' or '-' before it")
	}
	if f.commentIn(in.intro, in.end) {
		return nil, refuse(CodeCommentInSpan, "a comment inside the replaced node")
	}
	var text string
	switch parent.Kind {
	case yaml.MappingNode:
		kpos := f.info[parent.Content[in.index-1]].pos
		if !f.indentOnly(kpos) {
			return nil, refuse(CodeUnsupportedLayout, "an explicit key")
		}
		r := f.localRenderer(parent)
		r.noFinalBreak = f.lineEnd(in.end) == len(f.src)
		text, err = r.afterColon(v, peers, f.column(kpos))
	case yaml.SequenceNode:
		dash := f.info[parent].dashes[in.index]
		if !f.indentOnly(dash) {
			return nil, refuse(CodeUnsupportedLayout, "a sequence item that does not start its line")
		}
		r := f.newRenderer()
		r.itemOffset = f.itemOffset(parent)
		r.noFinalBreak = f.lineEnd(in.end) == len(f.src)
		text, err = r.afterDash(v, peers, f.column(dash))
	default:
		return nil, refuse(CodeUnsupportedLayout, "")
	}
	if err != nil {
		return nil, err
	}
	// A value that leaves the introducer's line would drag the comment at
	// the end of that line down to its own last line.
	if strings.Contains(text, f.eol) && f.lineStart(in.end) == f.lineStart(in.intro) && !f.restIsBlank(in.end) {
		return nil, refuse(CodeCommentInSpan, "a comment after the value would move to another line")
	}
	end := in.end
	if in.absent {
		end = f.absentEnd(in)
	}
	p.splices = []splice{{start: in.intro, end: end, text: text, fills: in.absent}}
	return p, nil
}

// absentEnd returns where the span of an absent value ends: at the value's
// place, or at the end of its line when only white space follows, so that a
// value written there leaves no trailing white space behind it.
func (f *File) absentEnd(in *nodeInfo) int {
	if f.restIsBlank(in.start) {
		return f.lineEnd(in.start)
	}
	return in.start
}

// itemOffset returns the distance from a dash to its item's content in block
// sequence s, read from the first item that has content on its dash's line.
// Only the first maxPeers items are read.
func (f *File) itemOffset(s *yaml.Node) int {
	si := f.info[s]
	for i, item := range s.Content[:min(len(s.Content), maxPeers)] {
		f.tick(1)
		ii := f.info[item]
		if i >= len(si.dashes) || ii.err != nil || ii.absent || item.Kind == yaml.AliasNode {
			continue
		}
		if dash := si.dashes[i]; f.lineStart(dash) == f.lineStart(ii.start) && ii.start > dash+1 {
			return ii.start - dash
		}
	}
	return 2
}

// planInsert adds the entry key: v to mapping m, after its last entry.
func (f *File) planInsert(m *yaml.Node, key string, v Value) (*plan, *Error) {
	mi := f.info[m]
	switch {
	case m.Kind != yaml.MappingNode:
		return nil, refuse(CodeNotMapping, "")
	case key == "<<":
		return nil, refuse(CodeMergeKey, "a merge key cannot be written")
	case mi.err != nil:
		return nil, mi.err
	case mi.implicit:
		return nil, refuse(CodeUnsupportedLayout, "a flow mapping without braces")
	}
	vm, err := valueModel(v)
	if err != nil {
		return nil, err
	}
	p := &plan{mutate: func(md *model) *Error {
		mm := md.of[m]
		if !md.insert(mm, key) {
			return refuse(CodeConflict, "the key is inserted twice")
		}
		mm.kids = append(mm.kids, keyModel(key), vm)
		return nil
	}}
	peers := f.keyPeers(m, key, len(m.Content)/2)
	depth := f.depthOf(m)
	if isFlow(m) {
		r := f.newRenderer()
		if len(m.Content) == 0 {
			whole := Map(F(key, v))
			if !f.collectionStyle(whole, f.peersOf(m)) {
				if s, ok, err := f.fillEmpty(m, whole, f.peersOf(m)); err != nil {
					return nil, err
				} else if ok {
					p.splices = []splice{s}
					return p, nil
				}
			}
		}
		entry, err := r.flowEntry(key, v, peers, f.keysOf([]*yaml.Node{m}))
		if err != nil {
			return nil, err
		}
		at, sep := f.flowInsertion(m)
		p.splices = []splice{{start: at, end: at, text: sep + entry, depth: depth}}
		return p, nil
	}
	kpos := f.info[m.Content[0]].pos
	if !f.indentOnly(kpos) || !f.restIsComment(mi.end) {
		return nil, refuse(CodeUnsupportedLayout, "the mapping's keys do not start their lines")
	}
	col := f.column(kpos)
	r := f.localRenderer(m)
	// Comment lines directly below that are indented deeper than the keys
	// belong to the last entry: the new entry goes after them.
	next, ok := f.nextLine(f.attachedBelow(f.lineEnd(mi.end), col))
	r.noFinalBreak = !ok
	entry, err := r.entry(key, v, peers, col, f.keysOf([]*yaml.Node{m}))
	if err != nil {
		return nil, err
	}
	p.splices = f.lineInsertion(next, ok, spaces(col)+entry, depth)
	return p, nil
}

// lineInsertion inserts whole lines at the start of the line at next. When
// the file ends without a line break (ok is false), the text goes at the end
// with the line break before it, so the file still ends without one.
func (f *File) lineInsertion(next int, ok bool, text string, depth int) []splice {
	if ok {
		return []splice{{start: next, end: next, text: text + f.eol, depth: depth}}
	}
	out := []splice{{start: len(f.src), end: len(f.src), text: f.eol + text, depth: depth}}
	if fix, ok := f.stripLastBlock(); ok {
		out = append(out, fix)
	}
	return out
}

// stripLastBlock covers a file that ends in the last line of a block scalar,
// with no line break. A line added after it brings a line break, which a
// clipped or kept block scalar would take into its value. The splice changes
// the block's chomping indicator to strip, so the value stays as it was.
func (f *File) stripLastBlock() (splice, bool) {
	if len(f.order) == 0 {
		return splice{}, false
	}
	n := f.order[len(f.order)-1]
	in := f.info[n]
	b := in.block
	if n.Kind != yaml.ScalarNode || b == nil || in.err != nil || b.chomp == '-' || n.Value == "" || strings.HasSuffix(n.Value, "\n") {
		return splice{}, false
	}
	header := string(f.src[in.start])
	if b.explicit != 0 {
		header += string(b.explicit)
	}
	return splice{start: in.start, end: b.headerEnd, text: header + "-", shared: true}, true
}

// flowInsertion returns where a new item goes in flow collection c and the
// separator to write before it. The separator is the one between the last
// two items when there are two, so a flow collection with one item per line
// gets its new item on a line of its own.
func (f *File) flowInsertion(c *yaml.Node) (at int, sep string) {
	ci := f.info[c]
	step := 1
	if c.Kind == yaml.MappingNode {
		step = 2
	}
	n := len(c.Content)
	if n == 0 {
		return ci.start + 1, ""
	}
	at = f.info[c.Content[n-1]].end
	sep = ", "
	if n >= 2*step {
		gap := f.src[f.info[c.Content[n-step-1]].end:f.info[c.Content[n-step]].pos]
		if isSeparator(gap) {
			sep = string(gap)
		}
	}
	return at, sep
}

// isSeparator reports whether gap is exactly one comma with optional white
// space and line breaks around it.
func isSeparator(gap []byte) bool {
	commas := 0
	for _, c := range gap {
		switch {
		case c == ',':
			commas++
		case !isBlank(c) && !isBreak(c):
			return false
		}
	}
	return commas == 1
}

// fillEmpty turns the empty flow collection c, written exactly {} or [] at
// the end of its line, into the block collection whole. ok is false when c is
// not in a place where that can be done; the caller then keeps flow style.
func (f *File) fillEmpty(c *yaml.Node, whole Value, peers []*yaml.Node) (s splice, ok bool, err *Error) {
	ci := f.info[c]
	if ci.end-ci.start != 2 || f.lineEnd(ci.end) != ci.end || hasProperties(c) || f.inFlow(c) {
		return s, false, nil
	}
	parent := ci.parent
	r := f.localRenderer(parent)
	r.noFinalBreak = ci.end == len(f.src)
	block := func(col int) (string, *Error) {
		if whole.kind == kindMapping {
			return r.blockMapping(whole, peers, col)
		}
		return r.blockSequence(whole, peers, col)
	}
	var text string
	switch {
	case parent == nil:
		if ci.start != f.lineStart(ci.start) {
			return s, false, nil
		}
		text, err = block(0)
		s = splice{start: ci.start, end: ci.end, text: text}
	case ci.intro < 0 || f.lineStart(ci.intro) != f.lineStart(ci.start) || f.skipBlanks(ci.intro) != ci.start:
		return s, false, nil
	case parent.Kind == yaml.MappingNode:
		kpos := f.info[parent.Content[ci.index-1]].pos
		if !f.indentOnly(kpos) {
			return s, false, nil
		}
		col := f.column(kpos) + r.mapOffset
		if whole.kind == kindSequence {
			col = f.column(kpos) + r.seqOffset
		}
		text, err = block(col)
		s = splice{start: ci.intro, end: ci.end, text: f.eol + spaces(col) + text}
	case parent.Kind == yaml.SequenceNode:
		dash := f.info[parent].dashes[ci.index]
		if !f.indentOnly(dash) {
			return s, false, nil
		}
		r.itemOffset = f.itemOffset(parent)
		text, err = block(f.column(dash) + r.itemOffset)
		s = splice{start: ci.intro, end: ci.end, text: spaces(r.itemOffset-1) + text}
	default:
		return s, false, nil
	}
	return s, err == nil, err
}

// planAppend adds v as the last item of sequence s.
func (f *File) planAppend(s *yaml.Node, v Value) (*plan, *Error) {
	si := f.info[s]
	switch {
	case s.Kind == yaml.AliasNode:
		return nil, refuse(CodeAlias, "the node is an alias")
	case s.Kind != yaml.SequenceNode:
		return nil, refuse(CodeNotSequence, "")
	case s.Anchor != "":
		return nil, refuse(CodeAnchored, "the sequence is anchored")
	case si.err != nil:
		return nil, si.err
	}
	vm, err := valueModel(v)
	if err != nil {
		return nil, err
	}
	p := &plan{mutate: func(md *model) *Error {
		md.of[s].kids = append(md.of[s].kids, vm)
		return nil
	}}
	depth := f.depthOf(s)
	if isFlow(s) {
		seqPeers := f.peersOf(s)
		if len(s.Content) == 0 {
			whole := Seq(v)
			if !f.collectionStyle(whole, seqPeers) {
				if sp, ok, err := f.fillEmpty(s, whole, seqPeers); err != nil {
					return nil, err
				} else if ok {
					p.splices = []splice{sp}
					return p, nil
				}
			}
		}
		text, err := f.newRenderer().flow(v, f.itemPeers(seqPeers))
		if err != nil {
			return nil, err
		}
		at, sep := f.flowInsertion(s)
		p.splices = []splice{{start: at, end: at, text: sep + text, depth: depth}}
		return p, nil
	}
	dash := si.dashes[0]
	if !f.indentOnly(dash) || !f.restIsComment(si.end) {
		return nil, refuse(CodeUnsupportedLayout, "the sequence's items do not start their lines")
	}
	col := f.column(dash)
	r := f.newRenderer()
	r.itemOffset = f.itemOffset(s)
	next, ok := f.nextLine(f.attachedBelow(f.lineEnd(si.end), col))
	r.noFinalBreak = !ok
	text, err := r.afterDash(v, last(s.Content), col)
	if err != nil {
		return nil, err
	}
	text = spaces(col) + "-" + text
	if f.blankSeparated(s) && !f.endsInKeptBlock(s) {
		text = f.eol + text // items are set apart by empty lines: so is the new one
	}
	p.splices = f.lineInsertion(next, ok, text, depth)
	return p, nil
}

// endsInKeptBlock reports whether the last scalar under n is a block scalar
// with the keep indicator. An empty line added after it would become part of
// its value.
func (f *File) endsInKeptBlock(n *yaml.Node) bool {
	b := f.lastBlock(n)
	return b != nil && b.chomp == '+'
}

// lastBlock returns the block scalar that the last line of n belongs to, or
// nil when n does not end in a block scalar.
func (f *File) lastBlock(n *yaml.Node) *blockInfo {
	for n.Kind != yaml.ScalarNode {
		if n.Kind == yaml.AliasNode || len(n.Content) == 0 {
			return nil
		}
		n = n.Content[len(n.Content)-1]
	}
	return f.info[n].block
}

// endOfFileAfterBlock refuses a delete of the file's last lines when the
// file has no final line break and the lines above end a clipped or kept
// block scalar. The block's value holds its line break, so the result would
// have to end with one, and the file did not.
func (f *File) endOfFileAfterBlock(above *yaml.Node, lineEnd int) *Error {
	if _, ok := f.nextLine(lineEnd); ok {
		return nil
	}
	if b := f.lastBlock(above); b != nil && b.chomp != '-' {
		return refuse(CodeUnsupportedLayout, "the file has no final line break and the lines above the deleted ones end a block scalar")
	}
	return nil
}

// blankBelow extends lineEnd downwards over the empty lines directly below.
// A delete uses it when a kept block scalar stands above the removed lines:
// empty lines left below would move up to the block and become part of its
// value.
func (f *File) blankBelow(lineEnd int) int {
	for {
		next, ok := f.nextLine(lineEnd)
		if !ok || next >= len(f.src) || !f.restIsBlank(next) {
			return lineEnd
		}
		lineEnd = f.lineEnd(next)
	}
}

// blankSeparated reports whether the items of block sequence s are set apart
// by empty lines: whether each of the last maxPeers items, the first item of
// the sequence aside, has an empty line directly above it.
func (f *File) blankSeparated(s *yaml.Node) bool {
	dashes := f.info[s].dashes
	if len(dashes) < 2 {
		return false
	}
	// The last items decide: a new item goes after them.
	dashes = dashes[max(1, len(dashes)-maxPeers):]
	f.tick(len(dashes))
	for _, d := range dashes {
		ls := f.lineStart(d)
		if ls == 0 || !f.restIsBlank(f.lineStart(ls-1)) {
			return false
		}
	}
	return true
}

// commentColumn returns the column of the '#' when the line starting at ls
// holds only a comment, or -1.
func (f *File) commentColumn(ls int) int {
	i := ls
	for i < len(f.src) && f.src[i] == ' ' {
		i++
	}
	if f.at(i) == '#' {
		return i - ls
	}
	return -1
}

// attachedAbove extends first (a line start) upwards over the comment lines
// directly above it whose '#' is at column col. Lines at or before floor are
// never taken: they may belong to the node that ends there.
func (f *File) attachedAbove(first, col, floor int) int {
	for first > 0 {
		ps := f.lineStart(first - 1)
		if ps <= floor || f.commentColumn(ps) != col {
			break
		}
		first = ps
	}
	return first
}

// attachedBelow extends lineEnd downwards over the comment lines directly
// below whose '#' is indented deeper than col.
func (f *File) attachedBelow(lineEnd, col int) int {
	for {
		next, ok := f.nextLine(lineEnd)
		if !ok || next >= len(f.src) || f.commentColumn(next) <= col {
			return lineEnd
		}
		lineEnd = f.lineEnd(next)
	}
}

// wholeLines returns the splice that removes the lines from first up to and
// including the line ending at lineEnd. When that is the file's last line and
// it has no line break, the break before first is removed instead, with the
// empty lines above it.
func (f *File) wholeLines(first, lineEnd int) (splice, *Error) {
	if next, ok := f.nextLine(lineEnd); ok {
		return splice{start: first, end: next}, nil
	}
	if first == 0 {
		return splice{}, refuse(CodeUnsupportedLayout, "the entry is the whole file")
	}
	// Empty lines above go too: the file ended without a line break and
	// still does.
	start := first
	for start > 0 && isBreak(f.src[start-1]) {
		start--
	}
	return splice{start: start, end: len(f.src)}, nil
}

func onlyWhiteSpace(b []byte) bool {
	for _, c := range b {
		if !isBlank(c) && !isBreak(c) {
			return false
		}
	}
	return true
}

// planDelete removes the mapping entry whose value is n.
func (f *File) planDelete(n *yaml.Node) (*plan, *Error) {
	in := f.info[n]
	m := in.parent
	key := m.Content[in.index-1]
	ki := f.info[key]
	switch {
	case f.hasAnchor(key) || f.hasAnchor(n):
		return nil, refuse(CodeAnchored, "the entry contains an anchored node")
	case ki.err != nil:
		return nil, ki.err
	case in.err != nil:
		return nil, in.err
	}
	p := &plan{mutate: func(md *model) *Error {
		if !md.remove(md.of[m], len(m.Content) == 2, md.of[key], md.of[n]) {
			return refuse(CodeConflict, "the key is deleted twice")
		}
		return nil
	}}
	pairs, i := len(m.Content)/2, in.index/2
	if isFlow(m) {
		s, err := f.deleteFlowEntry(m, i)
		if err != nil {
			return nil, err
		}
		p.splices = []splice{s}
		return p, nil
	}
	if !f.restIsComment(in.end) {
		return nil, refuse(CodeUnsupportedLayout, "text after the value on its line")
	}
	kstart := ki.pos
	col := f.column(kstart)
	var s splice
	var err *Error
	switch {
	case pairs == 1:
		s, err = f.deleteSoleEntry(m, kstart, in.end)
	case f.spacesOnly(kstart):
		floor := -1
		if i > 0 {
			prev := f.info[m.Content[in.index-2]]
			if prev.err != nil {
				return nil, prev.err
			}
			floor = prev.end
		}
		first := f.attachedAbove(f.lineStart(kstart), col, floor)
		last := f.attachedBelow(f.lineEnd(in.end), col)
		if i > 0 {
			above := m.Content[in.index-2]
			if f.endsInKeptBlock(above) {
				last = f.blankBelow(last)
			}
			if err := f.endOfFileAfterBlock(above, last); err != nil {
				return nil, err
			}
		}
		if s, err = f.wholeLines(first, last); err == nil {
			s.gone = deleted{lines: true, first: first}
			if i > 0 {
				s.gone.above = m.Content[in.index-2]
			}
		}
	case i == 0 && f.indentOnly(kstart):
		// The first key shares its line with a sequence dash: "- id: a".
		// Remove up to the next key, which then stands after the dash.
		next := f.info[m.Content[in.index+1]]
		if next.err != nil {
			return nil, next.err
		}
		if !f.spacesOnly(next.pos) {
			return nil, refuse(CodeUnsupportedLayout, "the next key does not start its line")
		}
		line, _ := f.nextLine(in.end)
		if !onlyWhiteSpace(f.src[line:next.pos]) {
			return nil, refuse(CodeCommentInSpan, "a comment between the deleted key and the next key")
		}
		s = splice{start: kstart, end: next.pos}
	default:
		return nil, refuse(CodeUnsupportedLayout, "the key does not start its line")
	}
	if err != nil {
		return nil, err
	}
	p.splices = []splice{s}
	return p, nil
}

// deleteSoleEntry removes the only entry of block mapping m, which leaves an
// empty mapping. That has no block form, so it is written {}.
func (f *File) deleteSoleEntry(m *yaml.Node, kstart, vend int) (splice, *Error) {
	mi := f.info[m]
	parent := mi.parent
	col := f.column(kstart)
	last := f.attachedBelow(f.lineEnd(vend), col)
	if hasProperties(m) {
		return splice{}, refuse(CodeUnsupportedLayout, "a tagged mapping")
	}
	switch {
	case parent == nil && f.spacesOnly(kstart):
		first := f.attachedAbove(f.lineStart(kstart), col, -1)
		return splice{start: first, end: last, text: "{}"}, nil
	case parent != nil && !isFlow(parent) && f.spacesOnly(kstart) && mi.intro >= 0:
		// The mapping stands on the lines below its key or its dash.
		first := f.attachedAbove(f.lineStart(kstart), col, mi.intro)
		if first <= mi.intro || !onlyWhiteSpace(f.src[mi.intro:first]) {
			return splice{}, refuse(CodeCommentInSpan, "a comment between the parent key and the deleted key")
		}
		return splice{start: mi.intro, end: last, text: " {}"}, nil
	case parent != nil && parent.Kind == yaml.SequenceNode && !isFlow(parent) && f.indentOnly(kstart) && mi.intro >= 0 &&
		f.lineStart(mi.intro) == f.lineStart(kstart):
		return splice{start: kstart, end: last, text: "{}"}, nil
	}
	return splice{}, refuse(CodeUnsupportedLayout, "the mapping's only key cannot be removed in this layout")
}

// deleteFlowEntry removes entry i of flow collection c, with one separator.
// An entry is a key with its value in a mapping and an item in a sequence.
func (f *File) deleteFlowEntry(c *yaml.Node, i int) (splice, *Error) {
	if f.info[c].implicit {
		return splice{}, refuse(CodeUnsupportedLayout, "a flow mapping without braces")
	}
	step := flowStep(c)
	count := len(c.Content) / step
	start := func(k int) int { return f.flowStart(c, k) }
	end := func(k int) int { return f.flowEnd(c, k) }
	for k := max(0, i-1) * step; k < min(count, i+2)*step; k++ {
		if err := f.info[c.Content[k]].err; err != nil {
			return splice{}, err
		}
	}
	var s splice
	var gap []byte
	switch {
	case count == 1:
		s = splice{start: start(0), end: end(0)}
		// A comma may follow the only entry, and may not stand alone.
		comma := f.skipSeparation(s.end)
		trailing := f.at(comma) == ','
		if trailing {
			if !onlyWhiteSpace(f.src[s.end:comma]) {
				return splice{}, refuse(CodeCommentInSpan, "a comment between the entry and the comma after it")
			}
			s.end = comma + 1
		}
		if next, ok := f.nextLine(s.end); ok && f.spacesOnly(s.start) && f.restIsBlank(s.end) {
			// The entry has lines of its own: they go, the brackets stay.
			return splice{start: f.lineStart(s.start), end: next}, nil
		}
		// "{ a: 1 }" and "{ a: 1, }" become "{ }", not "{  }", and the space
		// in "[a, ]" belongs to the comma.
		if blank := f.skipBlanks(s.end); isBlank(f.at(s.start-1)) || trailing && blank == f.info[c].closing {
			s.end = blank
		}
		return s, nil
	case i < count-1:
		s = splice{start: start(i), end: start(i + 1)}
		gap = f.src[end(i):s.end]
	default:
		s = splice{start: end(i - 1), end: end(i)}
		gap = f.src[s.start:start(i)]
	}
	if !isSeparator(gap) {
		return splice{}, refuse(CodeCommentInSpan, "a comment between the entries")
	}
	s.gone = deleted{flow: c, index: i}
	return s, nil
}

// flowStep is the number of nodes of one entry of flow collection c.
func flowStep(c *yaml.Node) int {
	if c.Kind == yaml.MappingNode {
		return 2
	}
	return 1
}

// flowStart and flowEnd are the offsets of entry k of flow collection c.
func (f *File) flowStart(c *yaml.Node, k int) int { return f.info[c.Content[flowStep(c)*k]].pos }
func (f *File) flowEnd(c *yaml.Node, k int) int {
	return f.info[c.Content[flowStep(c)*(k+1)-1]].end
}

// joinDeletes makes one splice of the deletes of neighbours that would
// change the same bytes. That happens at an end: the last entry of a flow
// collection goes with the separator before it, and the last line of a file
// without a final line break goes with the line break before it. When the
// neighbour above goes too, it has taken those bytes already, and the bytes
// to take are the ones before that neighbour. Deletes that cannot be joined
// stay as they are, and the overlap is then refused.
func (f *File) joinDeletes(splices []splice) ([]splice, *Error) {
	drop := map[int]bool{} // by index in splices
	var joined []splice

	entries := map[*yaml.Node]map[int]int{} // entry to index in splices
	lines := []int{}
	for at, s := range splices {
		switch c := s.gone.flow; {
		case c != nil:
			if entries[c] == nil {
				entries[c] = map[int]int{}
			}
			entries[c][s.gone.index] = at
		case s.gone.lines:
			lines = append(lines, at)
		}
	}
	for c, gone := range entries {
		last := len(c.Content)/flowStep(c) - 1
		first := last + 1
		for _, ok := gone[first-1]; ok; _, ok = gone[first-1] {
			first--
		}
		if first >= last || first == 0 {
			continue // no neighbours at the end, or nothing would be left
		}
		s := splice{start: f.flowEnd(c, first-1), end: f.flowEnd(c, last), seq: splices[gone[first]].seq}
		if !isSeparator(f.src[s.start:f.flowStart(c, first)]) {
			return nil, refuse(CodeCommentInSpan, "a comment between the entries")
		}
		for k := first; k <= last; k++ {
			drop[gone[k]] = true
		}
		joined = append(joined, s)
	}

	if len(lines) > 1 && !endsWithBreak(f.src) {
		sort.Slice(lines, func(i, j int) bool { return splices[lines[i]].start < splices[lines[j]].start })
		at := len(lines) - 1
		s := splices[lines[at]]
		if s.end == len(f.src) {
			for at--; at >= 0 && splices[lines[at]].end > s.start; at-- {
				up := splices[lines[at]]
				if up.gone.first >= s.gone.first {
					break // the same lines twice
				}
				if up.gone.above != nil {
					if err := f.endOfFileAfterBlock(up.gone.above, len(f.src)); err != nil {
						return nil, err
					}
				}
				whole, err := f.wholeLines(up.gone.first, len(f.src))
				if err != nil {
					return nil, err
				}
				whole.gone, whole.seq = up.gone, up.seq
				drop[lines[at]], drop[lines[at+1]] = true, true
				s = whole
			}
			if drop[lines[len(lines)-1]] {
				joined = append(joined, s)
			}
		}
	}
	if len(joined) == 0 {
		return splices, nil
	}
	out := joined
	for at, s := range splices {
		if !drop[at] {
			out = append(out, s)
		}
	}
	return out, nil
}

// planDeleteItem removes sequence item n.
func (f *File) planDeleteItem(n *yaml.Node) (*plan, *Error) {
	in := f.info[n]
	s := in.parent
	si := f.info[s]
	switch {
	case f.hasAnchor(n):
		return nil, refuse(CodeAnchored, "the item contains an anchored node")
	case in.err != nil:
		return nil, in.err
	case si.err != nil:
		// A later item could not be placed: its dash is not known, and
		// removing an item needs the one after it.
		return nil, si.err
	}
	p := &plan{mutate: func(md *model) *Error {
		if !md.remove(md.of[s], len(s.Content) == 1, md.of[n]) {
			return refuse(CodeConflict, "the item is deleted twice")
		}
		return nil
	}}
	i, count := in.index, len(s.Content)
	if isFlow(s) {
		sp, err := f.deleteFlowEntry(s, i)
		if err != nil {
			return nil, err
		}
		p.splices = []splice{sp}
		return p, nil
	}
	if !f.restIsComment(in.end) {
		return nil, refuse(CodeUnsupportedLayout, "text after the item on its line")
	}
	dash := si.dashes[i]
	col := f.column(dash)
	last := f.attachedBelow(f.lineEnd(in.end), col)
	var sp splice
	var err *Error
	switch {
	case count == 1:
		sp, err = f.deleteSoleItem(s, dash, last)
	case f.spacesOnly(dash):
		floor := -1
		if i > 0 {
			floor = f.info[s.Content[i-1]].end
		}
		first := f.attachedAbove(f.lineStart(dash), col, floor)
		if i > 0 {
			if f.endsInKeptBlock(s.Content[i-1]) {
				last = f.blankBelow(last)
			}
			if err := f.endOfFileAfterBlock(s.Content[i-1], last); err != nil {
				return nil, err
			}
		}
		// Items set apart by empty lines: one of the two empty lines around
		// the removed item goes with it. The empty line above the last item
		// always does: it set the item apart, not the sequence.
		if next, ok := f.nextLine(last); i == count-1 || !ok || next >= len(f.src) || f.restIsBlank(next) {
			switch {
			case first > 0 && f.restIsBlank(f.lineStart(first-1)) && f.lineStart(first-1) > floor:
				first = f.lineStart(first - 1)
			case i == 0 && ok && next < len(f.src):
				last = f.lineEnd(next)
			}
		}
		if sp, err = f.wholeLines(first, last); err == nil {
			sp.gone = deleted{lines: true, first: first}
			if i > 0 {
				sp.gone.above = s.Content[i-1]
			}
		}
	case i == 0 && f.indentOnly(dash):
		// The first item shares its line with an outer dash: "- - a".
		next := si.dashes[1]
		if !f.spacesOnly(next) {
			return nil, refuse(CodeUnsupportedLayout, "the next item does not start its line")
		}
		line, _ := f.nextLine(in.end)
		if !onlyWhiteSpace(f.src[line:next]) {
			return nil, refuse(CodeCommentInSpan, "a comment between the deleted item and the next item")
		}
		sp = splice{start: dash, end: next}
	default:
		return nil, refuse(CodeUnsupportedLayout, "the item does not start its line")
	}
	if err != nil {
		return nil, err
	}
	p.splices = []splice{sp}
	return p, nil
}

// deleteSoleItem removes the only item of block sequence s, which leaves an
// empty sequence, written [].
func (f *File) deleteSoleItem(s *yaml.Node, dash, last int) (splice, *Error) {
	si := f.info[s]
	parent := si.parent
	col := f.column(dash)
	if hasProperties(s) {
		return splice{}, refuse(CodeUnsupportedLayout, "a tagged sequence")
	}
	switch {
	case parent == nil && f.spacesOnly(dash):
		first := f.attachedAbove(f.lineStart(dash), col, -1)
		return splice{start: first, end: last, text: "[]"}, nil
	case parent != nil && !isFlow(parent) && f.spacesOnly(dash) && si.intro >= 0:
		// The sequence stands on the lines below its key or its dash.
		first := f.attachedAbove(f.lineStart(dash), col, si.intro)
		if first <= si.intro || !onlyWhiteSpace(f.src[si.intro:first]) {
			return splice{}, refuse(CodeCommentInSpan, "a comment between the key and the deleted item")
		}
		return splice{start: si.intro, end: last, text: " []"}, nil
	case parent != nil && parent.Kind == yaml.SequenceNode && !isFlow(parent) && f.indentOnly(dash) && si.intro >= 0 &&
		f.lineStart(si.intro) == f.lineStart(dash):
		return splice{start: dash, end: last, text: "[]"}, nil
	}
	return splice{}, refuse(CodeUnsupportedLayout, "the sequence's only item cannot be removed in this layout")
}
