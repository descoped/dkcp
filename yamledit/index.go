package yamledit

import (
	"bytes"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"

	yaml "go.yaml.in/yaml/v4"
)

// An edit may look at the node it changes and at a bounded number of nodes
// near it, never at the whole file: dkcp sync applies one edit per unit, so
// a walk over all units for each edit is quadratic. This file holds what
// makes that possible: the span index for comments, the lookup indexes for
// paths, and the bound on how many siblings are read for style.

// maxPeers bounds how many existing nodes are read to find the style for a
// new one. Style follows the nearest siblings; reading every sibling would
// make each edit cost as much as the collection is long.
const maxPeers = 64

// indexedPairs is the size from which a mapping gets a lookup index. Below
// it, a scan of the keys is as fast.
const indexedPairs = 8

// indexes are built on first use and guarded by mu, so that a File stays
// safe for concurrent use.
type indexes struct {
	mu    sync.Mutex
	keys  map[*yaml.Node]map[string]keyHit
	where map[whereKey]*whereIndex

	// steps counts the nodes and spans that edits looked at. Tests read it
	// to assert that the work of one edit does not grow with the file.
	steps atomic.Int64
}

// keyHit is what a mapping holds under one key.
type keyHit struct {
	value *yaml.Node
	twice bool // the key is written more than once
}

type whereKey struct {
	seq *yaml.Node
	key string
}

// whereIndex answers "the item whose key equals a value" for one sequence
// and one key.
type whereIndex struct {
	items map[string]whereHit
	twice bool // some item writes the key more than once
}

type whereHit struct {
	item *yaml.Node
	many bool // more than one item has this value
}

// span is the bytes of one scalar that the scanner placed.
type span struct {
	start, end int
	comment    bool // a block scalar whose header line carries a comment
}

func (f *File) tick(n int) { f.idx.steps.Add(int64(n)) }

// indexSpans records the span of every placed scalar, in source order, and
// the reported position of every scalar that could not be placed.
func (f *File) indexSpans() {
	for _, n := range f.order {
		if n.Kind != yaml.ScalarNode {
			continue
		}
		in := f.info[n]
		switch {
		case in.err != nil:
			if in.pos >= 0 {
				f.unplaced = append(f.unplaced, in.pos)
			}
		case in.start < in.end:
			f.spans = append(f.spans, span{start: in.start, end: in.end, comment: in.block != nil && in.block.comment})
		}
	}
	// Document order is source order for placed scalars; the sort is for
	// the ones the scanner could not follow.
	sort.Slice(f.spans, func(i, j int) bool { return f.spans[i].start < f.spans[j].start })
	sort.Ints(f.unplaced)
}

// commentIn reports whether a comment stands in src[s:e]. Outside the bytes
// of scalars a '#' can only start a comment, or be part of an anchor or tag,
// which is counted as a comment here: the edit is then refused, not guessed.
//
// The cost is the number of scalars inside the range, not in the file.
func (f *File) commentIn(s, e int) bool {
	if k := sort.SearchInts(f.unplaced, s); k < len(f.unplaced) && f.unplaced[k] < e {
		return true // a scalar the scanner could not place: its bytes are unknown
	}
	i := s
	for k := sort.Search(len(f.spans), func(k int) bool { return f.spans[k].end > s }); k < len(f.spans); k++ {
		sp := f.spans[k]
		if sp.start >= e {
			break
		}
		f.tick(1)
		if sp.start > i && bytes.IndexByte(f.src[i:sp.start], '#') >= 0 {
			return true
		}
		if sp.comment {
			return true
		}
		i = max(i, sp.end)
	}
	return i < e && bytes.IndexByte(f.src[i:e], '#') >= 0
}

// lookup returns the value of key in mapping m, or nil. A key that appears
// twice is refused: the path would name two nodes.
func (f *File) lookup(m *yaml.Node, key string) (*yaml.Node, *Error) {
	pairs := len(m.Content) / 2
	if pairs < indexedPairs {
		f.tick(pairs)
		return lookup(m, key)
	}
	f.idx.mu.Lock()
	index, ok := f.idx.keys[m]
	if !ok {
		f.tick(pairs)
		index = make(map[string]keyHit, pairs)
		for i := 0; i+1 < len(m.Content); i += 2 {
			k := m.Content[i]
			if k.Kind != yaml.ScalarNode || k.Tag == "!!merge" {
				continue
			}
			hit, seen := index[k.Value]
			if seen {
				hit.twice = true
			} else {
				hit.value = m.Content[i+1]
			}
			index[k.Value] = hit
		}
		if f.idx.keys == nil {
			f.idx.keys = map[*yaml.Node]map[string]keyHit{}
		}
		f.idx.keys[m] = index
	}
	f.idx.mu.Unlock()
	f.tick(1)
	hit := index[key]
	if hit.twice {
		return nil, duplicateKey(key)
	}
	return hit.value, nil
}

// lookup is the scan that File.lookup uses for a small mapping.
func lookup(m *yaml.Node, key string) (*yaml.Node, *Error) {
	var found *yaml.Node
	for i := 0; i+1 < len(m.Content); i += 2 {
		k := m.Content[i]
		if k.Kind != yaml.ScalarNode || k.Value != key || k.Tag == "!!merge" {
			continue
		}
		if found != nil {
			return nil, duplicateKey(key)
		}
		found = m.Content[i+1]
	}
	return found, nil
}

func duplicateKey(key string) *Error {
	return refuse(CodeDuplicateKey, "the key "+strconv.Quote(clip(key))+" appears twice")
}

// itemWhere returns the item of sequence s that is a mapping whose scalar
// value at key equals value, or nil. More than one such item is refused, and
// so is a sequence in which any item writes the key twice.
func (f *File) itemWhere(s *yaml.Node, key, value string) (*yaml.Node, *Error) {
	wk := whereKey{seq: s, key: key}
	f.idx.mu.Lock()
	index, ok := f.idx.where[wk]
	if !ok {
		f.tick(len(s.Content))
		index = &whereIndex{items: make(map[string]whereHit, len(s.Content))}
		for _, item := range s.Content {
			if item.Kind != yaml.MappingNode {
				continue
			}
			v, err := lookup(item, key)
			if err != nil {
				index.twice = true
				break
			}
			if v == nil || v.Kind != yaml.ScalarNode {
				continue
			}
			hit, seen := index.items[v.Value]
			if seen {
				hit.many = true
			} else {
				hit.item = item
			}
			index.items[v.Value] = hit
		}
		if f.idx.where == nil {
			f.idx.where = map[whereKey]*whereIndex{}
		}
		f.idx.where[wk] = index
	}
	f.idx.mu.Unlock()
	f.tick(1)
	if index.twice {
		return nil, duplicateKey(key)
	}
	hit := index.items[value]
	if hit.many {
		return nil, refuse(CodeAmbiguousPath, "more than one item matches")
	}
	return hit.item, nil
}

// near returns up to maxPeers of nodes, the ones nearest to index at.
func near(nodes []*yaml.Node, at int) []*yaml.Node {
	if len(nodes) <= maxPeers {
		return nodes
	}
	lo := min(max(0, at-maxPeers/2), len(nodes)-maxPeers)
	return nodes[lo : lo+maxPeers]
}

// last returns up to maxPeers of nodes, from the end.
func last(nodes []*yaml.Node) []*yaml.Node { return near(nodes, len(nodes)) }
