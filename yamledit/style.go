package yamledit

import (
	yaml "go.yaml.in/yaml/v4"
)

// fileStyle is the formatting the file itself uses. New text follows it.
type fileStyle struct {
	mapOffset int  // columns a nested block mapping is indented under its key
	seqOffset int  // columns a block sequence's dashes are indented under their key; may be 0
	quote     byte // the quote most quoted strings use
	flowSeq   bool // sequences of scalars are mostly written in flow style
	// quoteKeys and quoteValues are set when the file quotes every string
	// key, or every string value, that could have been plain: a file written
	// like JSON.
	quoteKeys, quoteValues bool
}

func (f *File) detectStyle() fileStyle {
	mapVotes, seqVotes := map[int]int{}, map[int]int{}
	var single, double, flowSeqs, blockSeqs int
	var plain, quoted [2]int // string scalars that could be plain: values, keys
	for _, n := range f.order {
		in := f.info[n]
		if in.err != nil {
			continue
		}
		switch n.Kind {
		case yaml.ScalarNode:
			switch {
			case n.Style&yaml.DoubleQuotedStyle != 0:
				double++
			case n.Style&yaml.SingleQuotedStyle != 0:
				single++
			}
			role := 0
			if in.parent != nil && in.parent.Kind == yaml.MappingNode && in.index%2 == 0 {
				role = 1
			}
			switch {
			case n.Tag != "!!str" || n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 || !plainString(n.Value, false):
			case n.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0:
				quoted[role]++
			default:
				plain[role]++
			}
		case yaml.SequenceNode:
			if len(n.Content) == 0 || !allScalars(n) {
				continue
			}
			if isFlow(n) {
				flowSeqs++
			} else {
				blockSeqs++
			}
		case yaml.MappingNode:
			if isFlow(n) {
				continue
			}
			if off, ok := f.nestedOffset(n, yaml.MappingNode); ok {
				mapVotes[off]++
			}
			if off, ok := f.nestedOffset(n, yaml.SequenceNode); ok {
				seqVotes[off]++
			}
		}
	}
	s := fileStyle{quote: '"', flowSeq: flowSeqs > blockSeqs}
	s.quoteValues = quoted[0] > 0 && plain[0] == 0
	s.quoteKeys = quoted[1] > 0 && plain[1] == 0
	if single > double {
		s.quote = '\''
	}
	s.mapOffset = mostVoted(mapVotes, 1, 0)
	s.seqOffset = mostVoted(seqVotes, 0, -1)
	if s.mapOffset == 0 {
		// No nested mapping to learn from: an indented sequence shows the width.
		s.mapOffset = 2
		if s.seqOffset > 0 {
			s.mapOffset = s.seqOffset
		}
	}
	if s.seqOffset < 0 {
		s.seqOffset = s.mapOffset
	}
	return s
}

// mostVoted returns the key with the most votes that is at least floor, the
// smaller key on a tie, or none when there is no such key.
func mostVoted(votes map[int]int, floor, none int) int {
	best, bestVotes := none, 0
	for k, v := range votes {
		if k < floor {
			continue
		}
		if v > bestVotes || (v == bestVotes && k < best) {
			best, bestVotes = k, v
		}
	}
	return best
}

func allScalars(n *yaml.Node) bool {
	for _, c := range n.Content {
		if c.Kind != yaml.ScalarNode {
			return false
		}
	}
	return true
}

// nestedOffset looks in block mapping m for the first value of the given
// kind that is itself a block collection on its own lines, and returns how
// many columns it is indented relative to its key. Only the first maxPeers
// entries are read.
func (f *File) nestedOffset(m *yaml.Node, kind yaml.Kind) (int, bool) {
	for i := 0; i+1 < len(m.Content) && i < 2*maxPeers; i += 2 {
		f.tick(1)
		k, v := m.Content[i], m.Content[i+1]
		ki, vi := f.info[k], f.info[v]
		if v.Kind != kind || isFlow(v) || len(v.Content) == 0 || hasProperties(v) || ki.err != nil || vi.err != nil {
			continue
		}
		if f.lineStart(vi.start) == f.lineStart(ki.pos) {
			continue
		}
		if !f.indentOnly(ki.pos) || !f.indentOnly(vi.start) {
			continue
		}
		return f.column(vi.start) - f.column(ki.pos), true
	}
	return 0, false
}

// indentOnly reports whether only spaces and sequence dashes stand before i
// on its line, so that the column of i is its indentation.
func (f *File) indentOnly(i int) bool {
	for j := f.lineStart(i); j < i; j++ {
		if c := f.src[j]; c != ' ' && c != '-' {
			return false
		}
	}
	return true
}

// spacesOnly reports whether only spaces stand before i on its line.
func (f *File) spacesOnly(i int) bool {
	for j := f.lineStart(i); j < i; j++ {
		if f.src[j] != ' ' {
			return false
		}
	}
	return true
}

// stringStyle looks at existing string scalars that stand where a new string
// will stand (the same key in sibling items, or the other items of the
// sequence) and reports how the new one is written. force is true when every
// peer that could have been plain is quoted anyway: then the new string is
// quoted too. Without any such peer, the habit of the whole file decides.
// quote is the quote character to use when quoting.
func (f *File) stringStyle(peers []*yaml.Node, key bool) (force bool, quote byte) {
	var plain, byChoice, single, double int
	f.tick(len(peers))
	for _, p := range peers {
		if p.Kind != yaml.ScalarNode || p.Tag != "!!str" {
			continue
		}
		switch {
		case p.Style&yaml.DoubleQuotedStyle != 0:
			double++
		case p.Style&yaml.SingleQuotedStyle != 0:
			single++
		case p.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0:
			continue
		default:
			plain++
			continue
		}
		if plainString(p.Value, false) {
			byChoice++
		}
	}
	quote = f.style.quote
	switch {
	case single > double:
		quote = '\''
	case double > single:
		quote = '"'
	}
	if plain+byChoice == 0 {
		if key {
			return f.style.quoteKeys, quote
		}
		return f.style.quoteValues, quote
	}
	return plain == 0, quote
}

// collectionStyle reports whether a new collection is written in flow style.
// Peers that are collections decide; without any, a sequence of scalars
// follows the file and everything else is written in block style.
func (f *File) collectionStyle(v Value, peers []*yaml.Node) (flow bool) {
	if v.isEmptyCollection() {
		return true
	}
	var flows, blocks int
	f.tick(len(peers))
	for _, p := range peers {
		if (p.Kind != yaml.SequenceNode && p.Kind != yaml.MappingNode) || len(p.Content) == 0 {
			continue
		}
		if isFlow(p) {
			flows++
		} else {
			blocks++
		}
	}
	if flows+blocks > 0 {
		return flows > blocks
	}
	return v.isScalarSequence() && f.style.flowSeq
}

// childPeers returns the values the peers hold at key.
func (f *File) childPeers(peers []*yaml.Node, key string) []*yaml.Node {
	var out []*yaml.Node
	for _, p := range peers {
		if p.Kind != yaml.MappingNode {
			continue
		}
		if v, err := f.lookup(p, key); err == nil && v != nil {
			out = append(out, v)
		}
	}
	return out
}

// itemPeers returns items of the peers that are sequences, the last items of
// each, at most maxPeers in all.
func (f *File) itemPeers(peers []*yaml.Node) []*yaml.Node {
	var out []*yaml.Node
	for _, p := range peers {
		if p.Kind != yaml.SequenceNode {
			continue
		}
		items := last(p.Content)
		out = append(out, items[max(0, len(items)-(maxPeers-len(out))):]...)
		if len(out) >= maxPeers {
			break
		}
	}
	f.tick(len(peers) + len(out))
	return out
}
