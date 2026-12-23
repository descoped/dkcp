package yamledit

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	yaml "go.yaml.in/yaml/v4"
)

// corpusRoots are read, never written: every test works on the bytes in memory.
var corpusRoots = []string{"../conformance/upstream/fixtures", "../testdata/corpus/upstream"}

// The corpus tests parse a whole file for every edit they check, so they run
// in one of three sizes:
//
//   - by default: every node of every upstream file, one marker value a
//     node; of the restyled files, every scalar in a style the upstream files
//     lack and one in sixteen of the rest;
//   - with YAMLEDIT_FULL=1: every node of every file, upstream and restyled,
//     with every marker value;
//   - under the race detector (just check): every upstream file, one scalar
//     in sixteen and one collection in four, and no restyled files. The code
//     under test starts no goroutines.
var fullCorpus = os.Getenv("YAMLEDIT_FULL") != ""

// sampling says which nodes of a file a corpus test exercises.
type sampling struct {
	every int  // one node in every; 1 means all
	rare  bool // and every scalar in a style the upstream files lack
	all   bool // every marker or probe value for a node, not one in turn
}

func (s sampling) picks(order int, rare bool) bool {
	return order%s.every == 0 || (s.rare && rare)
}

func upstreamSampling() sampling {
	switch {
	case fullCorpus:
		return sampling{every: 1, all: true}
	case raceBuild:
		return sampling{every: 16, rare: true}
	}
	return sampling{every: 1}
}

func restyledSampling(t *testing.T) sampling {
	switch {
	case fullCorpus:
		return sampling{every: 1, all: true}
	case raceBuild || testing.Short():
		t.Skip("the restyled corpus is skipped under the race detector and with -short")
	}
	return sampling{every: 16, rare: true}
}

type corpusFile struct {
	name string
	src  []byte
}

func loadCorpus(t testing.TB) []corpusFile {
	t.Helper()
	var files []corpusFile
	for _, root := range corpusRoots {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".yaml") {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			files = append(files, corpusFile{name: filepath.ToSlash(path), src: src})
			return nil
		})
		if err != nil {
			t.Fatalf("reading the corpus: %v", err)
		}
	}
	return files
}

// restyled returns the corpus files written again by the YAML encoder in
// other styles. The upstream files are uniform (two spaces, double quotes,
// LF, almost no block scalars), so these variants are what exercises CRLF,
// four-space indentation, single quotes, block scalars, multi-line plain
// scalars and flow collections on realistic content.
func restyled(t testing.TB, files []corpusFile) []corpusFile {
	t.Helper()
	var out []corpusFile
	for _, cf := range files {
		out = append(out, corpusFile{cf.name + "#crlf", bytes.ReplaceAll(cf.src, []byte("\n"), []byte("\r\n"))})
		variants := []struct {
			name    string
			restyle func(n *yaml.Node, i *int)
			opts    []yaml.Option
		}{
			{"#indent4-single", func(n *yaml.Node, _ *int) {
				if n.Kind == yaml.ScalarNode && n.Style&yaml.DoubleQuotedStyle != 0 {
					n.Style = yaml.SingleQuotedStyle
				}
			}, []yaml.Option{yaml.WithIndent(4), yaml.WithCompactSeqIndent(false)}},
			{"#blocks", func(n *yaml.Node, i *int) {
				if n.Kind == yaml.ScalarNode && n.Tag == "!!str" && len(n.Value) > 12 {
					*i++
					n.Style = []yaml.Style{yaml.LiteralStyle, yaml.FoldedStyle, 0}[*i%3]
				}
			}, []yaml.Option{yaml.WithLineWidth(40)}},
			{"#flow", func(n *yaml.Node, _ *int) {
				if (n.Kind == yaml.SequenceNode || n.Kind == yaml.MappingNode) && allScalars(n) {
					n.Style |= yaml.FlowStyle
				}
			}, []yaml.Option{yaml.WithLineWidth(60)}},
		}
		for _, v := range variants {
			var doc yaml.Node
			if err := yaml.Unmarshal(cf.src, &doc); err != nil || doc.Kind != yaml.DocumentNode {
				continue
			}
			i := 0
			var walk func(n *yaml.Node, key bool)
			walk = func(n *yaml.Node, key bool) {
				if !key {
					v.restyle(n, &i)
				}
				for k, c := range n.Content {
					walk(c, n.Kind == yaml.MappingNode && k%2 == 0)
				}
			}
			walk(&doc, false)
			b, err := yaml.Dump(&doc, v.opts...)
			if err != nil {
				continue
			}
			out = append(out, corpusFile{cf.name + v.name, b})
		}
	}
	return out
}

// tally counts outcomes by a label, for the report at the end of a property test.
type tally struct {
	mu sync.Mutex
	m  map[string]int
}

func (c *tally) add(label string, n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]int{}
	}
	c.m[label] += n
}

func (c *tally) get(label string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.m[label]
}

func (c *tally) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	keys := make([]string, 0, len(c.m))
	for k := range c.m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "\n    %7d  %s", c.m[k], k)
	}
	if len(keys) == 0 {
		b.WriteString(" none")
	}
	return b.String()
}

func styleName(n *yaml.Node) string {
	switch s := n.Style &^ yaml.TaggedStyle; {
	case n.Kind == yaml.AliasNode:
		return "alias"
	case s&yaml.DoubleQuotedStyle != 0:
		return "double-quoted"
	case s&yaml.SingleQuotedStyle != 0:
		return "single-quoted"
	case s&yaml.LiteralStyle != 0:
		return "literal block"
	case s&yaml.FoldedStyle != 0:
		return "folded block"
	case n.Value == "":
		return "absent"
	}
	return "plain"
}

// flat lists the structure of a document in document order, one line a node.
func flat(n *yaml.Node, out *[]string) {
	*out = append(*out, fmt.Sprintf("%d|%s|%s|%s", n.Kind, n.Tag, n.Anchor, n.Value))
	if n.Kind == yaml.AliasNode {
		return
	}
	for _, c := range n.Content {
		flat(c, out)
	}
}

// scalarStats collects what TestCorpusScalarReplace counts.
type scalarStats struct {
	files, skipped, seen, nodes, edits  tally
	refused, selfSame, selfDiff, styles tally
	headerComments                      tally
}

// checkScalars runs the scalar properties over one file. For every scalar
// node the sampling picks, keys included:
//   - replacing it with a marker changes only the bytes of that scalar's span;
//   - the result parses, and its structure differs from the original at that
//     node and nowhere else (compared here node by node, independently of
//     the check inside Apply);
//   - a comment on a block scalar's header line is still there;
//   - doing the same edit again on the result changes nothing;
//   - writing the scalar's own value back in its own style gives the original
//     bytes, for the styles where the engine promises that.
func checkScalars(t *testing.T, cf corpusFile, markers []Value, pick sampling, st *scalarStats) {
	f, err := Parse(cf.src)
	if err != nil {
		st.skipped.add(string(CodeOf(err)), 1)
		return
	}
	st.files.add("files", 1)
	var before []string
	flat(f.root, &before)
	for _, n := range f.order {
		if n.Kind != yaml.ScalarNode {
			continue
		}
		st.seen.add("scalars", 1)
		in := f.info[n]
		where := fmt.Sprintf("%s:%d:%d (%s)", cf.name, n.Line, n.Column, styleName(n))
		if in.err != nil {
			st.refused.add(string(in.err.Code)+": "+styleName(n), 1)
			t.Logf("%s: %v", where, in.err)
			continue
		}
		spanEnd := in.end
		if in.block != nil {
			spanEnd = max(in.end, in.block.headerLine)
		}
		oneLine := !bytes.Contains(cf.src[in.start:spanEnd], []byte("\n"))
		rare := !oneLine || n.Style&yaml.SingleQuotedStyle != 0
		if !pick.picks(in.order, rare) {
			continue
		}
		st.nodes.add("nodes", 1)
		st.styles.add(styleName(n), 1)
		if f.hasAnchor(n) || n.Style&yaml.TaggedStyle != 0 {
			st.refused.add("anchored or tagged scalar", 1)
			continue
		}
		use := markers
		if !pick.all {
			use = markers[in.order%len(markers):][:1]
		}
		for _, marker := range use {
			p, perr := f.planScalar(n, marker, false)
			var out []byte
			var root *yaml.Node
			if perr == nil {
				out, root, perr = f.runParsed([]*plan{p})
			}
			if perr != nil {
				st.refused.add(string(perr.Code)+": "+styleName(n), 1)
				t.Logf("%s: %v", where, perr)
				continue
			}
			st.edits.add("edits", 1)
			if !bytes.HasPrefix(out, cf.src[:in.start]) || !bytes.HasSuffix(out, cf.src[spanEnd:]) {
				t.Fatalf("%s: bytes outside the scalar's span changed", where)
			}
			var after []string
			flat(root, &after)
			if len(after) != len(before) {
				t.Fatalf("%s: %d nodes became %d", where, len(before), len(after))
			}
			for i := range before {
				if i == in.order {
					want := fmt.Sprintf("%d|%s|%s|%s", n.Kind, markerTag(marker), n.Anchor, marker.text)
					if after[i] != want {
						t.Fatalf("%s: the node reads %s, expected %s", where, after[i], want)
					}
					continue
				}
				if before[i] != after[i] {
					t.Fatalf("%s: node %d changed: %s became %s", where, i, before[i], after[i])
				}
			}
			// The bytes outside the span are unchanged, so every comment
			// there is too. The one comment inside a scalar's span is the
			// one on a block scalar's header line. (The parser's own
			// comment fields are no use here: it attaches a comment to
			// another node after an edit, and drops some.)
			if in.block != nil && in.block.comment {
				comment := bytes.TrimSpace(cf.src[in.block.headerEnd:f.lineEnd(in.block.headerEnd)])
				replaced := out[in.start : len(out)-(len(cf.src)-spanEnd)]
				if !bytes.Contains(replaced, comment) {
					t.Fatalf("%s: the comment %q on the block scalar's header line was lost", where, comment)
				}
				st.headerComments.add("comments", 1)
			}
			// The same edit on the result is a no-op.
			g, err := Parse(out)
			if err != nil {
				t.Fatalf("%s: the result does not parse: %v", where, err)
			}
			p2, perr := g.planScalar(g.order[in.order], marker, false)
			if perr != nil {
				t.Fatalf("%s: second edit refused: %v", where, perr)
			}
			again, perr := g.run([]*plan{p2})
			if perr != nil || !bytes.Equal(again, out) {
				t.Fatalf("%s: the same edit twice is not idempotent (%v)", where, perr)
			}
		}
		// The value written back in its own style.
		if in.absent {
			continue
		}
		self := String(n.Value)
		if n.Tag != "!!str" {
			self = Plain(n.Value)
		}
		label := styleName(n)
		if !oneLine {
			label += ", on several lines"
		}
		p, perr := f.planScalar(n, self, true)
		var out []byte
		if perr == nil {
			out, perr = f.run([]*plan{p})
		}
		switch {
		case perr != nil:
			t.Errorf("%s: writing the value back failed: %v", where, perr)
		case bytes.Equal(out, cf.src):
			st.selfSame.add(label, 1)
		case label == "plain" && otherTypes.MatchString(n.Value):
			// A string such as "no" or "1.0" that the parser read as a
			// string is written back quoted: that is the rule, not a defect.
			st.selfDiff.add("plain, quoted because another reader would take it for another type", 1)
		case label == "plain" || label == "single-quoted" || label == "literal block, on several lines":
			t.Errorf("%s: written back, the bytes differ:\n%s", where, out[in.start:min(len(out), in.start+80)])
		default:
			st.selfDiff.add(label, 1)
		}
	}
}

// markerTag is the tag the parser gives a marker value.
func markerTag(v Value) string {
	if v.kind == kindPlain {
		return "!!int"
	}
	return "!!str"
}

func runScalars(t *testing.T, files []corpusFile, markers []Value, pick sampling) *scalarStats {
	st := &scalarStats{}
	t.Run("files", func(t *testing.T) {
		for _, cf := range files {
			t.Run(cf.name, func(t *testing.T) {
				t.Parallel()
				checkScalars(t, cf, markers, pick, st)
			})
		}
	})
	t.Logf("sampling: one node in %d, rare styles always: %v, every marker: %v", pick.every, pick.rare, pick.all)
	t.Logf("files exercised: %d; skipped because they do not parse:%s", st.files.get("files"), &st.skipped)
	t.Logf("scalar nodes in those files: %d; exercised: %d; edits applied and verified: %d",
		st.seen.get("scalars"), st.nodes.get("nodes"), st.edits.get("edits"))
	t.Logf("exercised scalar nodes by style:%s", &st.styles)
	t.Logf("edits that kept the comment on a block scalar's header line: %d", st.headerComments.get("comments"))
	t.Logf("edits refused:%s", &st.refused)
	t.Logf("value written back in its own style, bytes identical:%s", &st.selfSame)
	t.Logf("value written back in its own style, bytes differ:%s", &st.selfDiff)
	return st
}

var scalarMarkers = []Value{
	String("yamledit-marker"),
	String(`needs: "quotes" # it's`),
	String("first line\nsecond line\n"),
	Int(424242),
}

// TestCorpusScalarReplace is the property test for scalars over every
// upstream file, unchanged.
func TestCorpusScalarReplace(t *testing.T) {
	pick := upstreamSampling()
	st := runScalars(t, loadCorpus(t), scalarMarkers, pick)
	// Floors: the corpus at tag v0.34.0 has 158 files and 10,858 scalars.
	floor := func(name string, got, want int) {
		if got < want {
			t.Errorf("only %d %s, expected at least %d", got, name, want)
		}
	}
	floor("files exercised", st.files.get("files"), 150)
	floor("scalar nodes in the corpus", st.seen.get("scalars"), 10000)
	switch {
	case pick.all:
		floor("scalar nodes exercised", st.nodes.get("nodes"), 10000)
		floor("edits verified", st.edits.get("edits"), 40000)
	case pick.every == 1:
		floor("scalar nodes exercised", st.nodes.get("nodes"), 10000)
		floor("edits verified", st.edits.get("edits"), 10000)
	default:
		floor("scalar nodes exercised", st.nodes.get("nodes"), 600)
		floor("edits verified", st.edits.get("edits"), 600)
	}
	if n := len(st.refused.m); n != 0 {
		t.Errorf("edits were refused on the upstream corpus:%s", &st.refused)
	}
}

// TestCorpusScalarReplaceRestyled runs the same properties over the corpus
// written in other styles (see restyled).
func TestCorpusScalarReplaceRestyled(t *testing.T) {
	pick := restyledSampling(t)
	st := runScalars(t, restyled(t, loadCorpus(t)), scalarMarkers, pick)
	if got := st.seen.get("scalars"); got < 40000 {
		t.Errorf("only %d scalar nodes in the restyled corpus, expected at least 40000", got)
	}
	for style, want := range map[string]int{"single-quoted": 1000, "literal block": 400, "folded block": 400} {
		if st.styles.get(style) < want {
			t.Errorf("only %d %s scalars exercised, expected at least %d", st.styles.get(style), style, want)
		}
	}
	if n := len(st.refused.m); n != 0 {
		t.Errorf("edits were refused on the restyled corpus:%s", &st.refused)
	}
}

// collectionStats collects what TestCorpusInsertDelete counts.
type collectionStats struct {
	files, mappings, sequences, roundTrips, appends tally
	refused, stripped                               tally
}

var probeValues = []Value{
	String("probe value"),
	Map(F("size_bytes", Int(1234)), F("note", String("two\nlines\n")), F("tags", Strings("a", "b: c"))),
	Strings("one", "two"),
}

// checkCollections runs the collection properties over one file:
//   - for every mapping, inserting a new key and then deleting it gives back
//     the original bytes, for a scalar, a nested mapping and a sequence value;
//   - for every sequence, appending an item and then deleting it gives back
//     the original bytes.
func checkCollections(t *testing.T, cf corpusFile, pick sampling, st *collectionStats) {
	f, err := Parse(cf.src)
	if err != nil {
		return
	}
	st.files.add("files", 1)
	const probe = "x-yamledit-probe"
	for _, n := range f.order {
		where := fmt.Sprintf("%s:%d:%d", cf.name, n.Line, n.Column)
		if !pick.picks(f.info[n].order, false) {
			continue
		}
		switch n.Kind {
		case yaml.MappingNode:
			st.mappings.add("mappings", 1)
			use := probeValues
			if !pick.all {
				use = probeValues[f.info[n].order%len(probeValues):][:1]
			}
			for _, v := range use {
				layout := "block mapping"
				if isFlow(n) {
					layout = "flow mapping"
				}
				p, perr := f.planInsert(n, probe, v)
				var out []byte
				if perr == nil {
					out, perr = f.run([]*plan{p})
				}
				if perr != nil {
					st.refused.add("insert into "+layout+": "+string(perr.Code), 1)
					t.Logf("%s: insert refused: %v", where, perr)
					continue
				}
				g, err := Parse(out)
				if err != nil {
					t.Fatalf("%s: the result of the insert does not parse: %v", where, err)
				}
				m := g.order[f.info[n].order]
				added, lerr := lookup(m, probe)
				if lerr != nil || added == nil {
					t.Fatalf("%s: the inserted key is not in the mapping", where)
				}
				p2, perr := g.planDelete(added)
				var back []byte
				if perr == nil {
					back, perr = g.run([]*plan{p2})
				}
				if perr != nil {
					t.Fatalf("%s: deleting the inserted key failed: %v\n%s", where, perr, out)
				}
				if !bytes.Equal(back, roundTripTarget(f, p, st)) {
					t.Fatalf("%s: insert then delete does not give back the original bytes\nafter insert:\n%s", where, out)
				}
				st.roundTrips.add("round trips", 1)
			}
		case yaml.SequenceNode:
			st.sequences.add("sequences", 1)
			item := Value(String("probe item"))
			if len(n.Content) > 0 && n.Content[0].Kind == yaml.MappingNode {
				item = Map(F("id", String("probe")), F("path", String("docs/probe.md")), F("triggers", Strings("a", "b")))
			}
			layout := "block sequence"
			if isFlow(n) {
				layout = "flow sequence"
			}
			p, perr := f.planAppend(n, item)
			var out []byte
			if perr == nil {
				out, perr = f.run([]*plan{p})
			}
			if perr != nil {
				st.refused.add("append to "+layout+": "+string(perr.Code), 1)
				t.Logf("%s: append refused: %v", where, perr)
				continue
			}
			g, err := Parse(out)
			if err != nil {
				t.Fatalf("%s: the result of the append does not parse: %v", where, err)
			}
			seq := g.order[f.info[n].order]
			if len(seq.Content) != len(n.Content)+1 {
				t.Fatalf("%s: the appended item is not in the sequence", where)
			}
			p2, perr := g.planDeleteItem(seq.Content[len(seq.Content)-1])
			var back []byte
			if perr == nil {
				back, perr = g.run([]*plan{p2})
			}
			if perr != nil {
				t.Fatalf("%s: deleting the appended item failed: %v\n%s", where, perr, out)
			}
			if !bytes.Equal(back, roundTripTarget(f, p, st)) {
				t.Fatalf("%s: append then delete does not give back the original bytes\nafter append:\n%s\nafter delete:\n%s", where, out, back)
			}
			st.appends.add("appends", 1)
		}
	}
}

// roundTripTarget returns the bytes that adding a line and deleting it again
// must give: the original, with one exception. When the file ends in a
// clipped or kept block scalar with no line break, the added line changes
// the block's chomping indicator to strip (see stripLastBlock), and deleting
// the line does not change it back.
func roundTripTarget(f *File, p *plan, st *collectionStats) []byte {
	for _, s := range p.splices {
		if s.shared {
			st.stripped.add("round trips", 1)
			return []byte(string(f.src[:s.start]) + s.text + string(f.src[s.end:]))
		}
	}
	return f.src
}

func runCollections(t *testing.T, files []corpusFile, pick sampling) *collectionStats {
	st := &collectionStats{}
	t.Run("files", func(t *testing.T) {
		for _, cf := range files {
			t.Run(cf.name, func(t *testing.T) {
				t.Parallel()
				checkCollections(t, cf, pick, st)
			})
		}
	})
	t.Logf("files exercised: %d; one collection in %d; every probe value for a mapping: %v", st.files.get("files"), pick.every, pick.all)
	t.Logf("mappings: %d; insert-then-delete round trips that gave back the original bytes: %d",
		st.mappings.get("mappings"), st.roundTrips.get("round trips"))
	t.Logf("sequences: %d; append-then-delete round trips that gave back the original bytes: %d",
		st.sequences.get("sequences"), st.appends.get("appends"))
	t.Logf("of these, round trips that left a chomping indicator changed to strip: %d", st.stripped.get("round trips"))
	t.Logf("refused:%s", &st.refused)
	return st
}

// TestCorpusInsertDelete is the property test for mappings and sequences
// over every upstream file, unchanged. Every mapping gets all three probe
// values, except under the race detector: then one collection in four is
// exercised, a mapping with one probe value.
func TestCorpusInsertDelete(t *testing.T) {
	pick := sampling{every: 1, all: true}
	// Floors: the corpus at tag v0.34.0 has 1,158 mappings and 1,028 sequences.
	mappings, trips, appends := 1000, 3000, 1000
	if raceBuild && !fullCorpus {
		pick = sampling{every: 4}
		mappings, trips, appends = 200, 200, 200
	}
	st := runCollections(t, loadCorpus(t), pick)
	if got := st.mappings.get("mappings"); got < mappings {
		t.Errorf("only %d mappings exercised, expected at least %d", got, mappings)
	}
	if got := st.roundTrips.get("round trips"); got < trips {
		t.Errorf("only %d insert-then-delete round trips, expected at least %d", got, trips)
	}
	if got := st.appends.get("appends"); got < appends {
		t.Errorf("only %d append-then-delete round trips, expected at least %d", got, appends)
	}
	if n := len(st.refused.m); n != 0 {
		t.Errorf("edits were refused on the upstream corpus:%s", &st.refused)
	}
}

// TestCorpusInsertDeleteRestyled runs the same properties over the corpus
// written in other styles.
func TestCorpusInsertDeleteRestyled(t *testing.T) {
	pick := restyledSampling(t)
	st := runCollections(t, restyled(t, loadCorpus(t)), sampling{every: 1, all: pick.all})
	if got := st.roundTrips.get("round trips"); got < 4000 {
		t.Errorf("only %d insert-then-delete round trips, expected at least 4000", got)
	}
	if got := st.appends.get("appends"); got < 4000 {
		t.Errorf("only %d append-then-delete round trips, expected at least 4000", got)
	}
	if n := len(st.refused.m); n != 0 {
		t.Errorf("edits were refused on the restyled corpus:%s", &st.refused)
	}
}

type deleteStats struct {
	files, entries, items, done, refused tally
}

// checkDeletes deletes every mapping entry and every sequence item the
// sampling picks, one at a time. A delete either gives a result whose
// structure is the original without that entry or item (compared here node
// by node, independently of the check inside Apply), or it is refused with a
// code. Deleting takes comment lines along by rule, so the bytes are not
// compared here: the named tests show them.
func checkDeletes(t *testing.T, cf corpusFile, pick sampling, st *deleteStats) {
	f, err := Parse(cf.src)
	if err != nil {
		return
	}
	st.files.add("files", 1)
	var before []string
	flat(f.root, &before)
	size := func(n *yaml.Node) int {
		var lines []string
		flat(n, &lines)
		return len(lines)
	}
	for _, c := range f.order {
		step := 1
		if c.Kind == yaml.MappingNode {
			step = 2
		} else if c.Kind != yaml.SequenceNode {
			continue
		}
		for i := 0; i+step <= len(c.Content); i += step {
			first, last := c.Content[i], c.Content[i+step-1]
			from := f.info[first].order
			if !pick.picks(from, false) {
				continue
			}
			where := fmt.Sprintf("%s:%d:%d", cf.name, first.Line, first.Column)
			layout := "block"
			if isFlow(c) {
				layout = "flow"
			}
			var p *plan
			var perr *Error
			if step == 2 {
				st.entries.add("entries", 1)
				layout += " mapping entry"
				p, perr = f.planDelete(last)
			} else {
				st.items.add("items", 1)
				layout += " sequence item"
				p, perr = f.planDeleteItem(last)
			}
			var out []byte
			var root *yaml.Node
			if perr == nil {
				out, root, perr = f.runParsed([]*plan{p})
			}
			if perr != nil {
				st.refused.add(layout+": "+string(perr.Code), 1)
				continue
			}
			if _, err := Parse(out); err != nil {
				t.Fatalf("%s: Parse refuses the result of the delete: %v", where, err)
			}
			to := f.info[last].order + size(last)
			want := append(slices.Clone(before[:from]), before[to:]...)
			var after []string
			flat(root, &after)
			if !slices.Equal(after, want) {
				t.Fatalf("%s: after the delete the structure is not the original without the %s", where, layout)
			}
			st.done.add(layout, 1)
		}
	}
}

func runDeletes(t *testing.T, files []corpusFile, pick sampling) *deleteStats {
	st := &deleteStats{}
	t.Run("files", func(t *testing.T) {
		for _, cf := range files {
			t.Run(cf.name, func(t *testing.T) {
				t.Parallel()
				checkDeletes(t, cf, pick, st)
			})
		}
	})
	t.Logf("files exercised: %d; one entry or item in %d", st.files.get("files"), pick.every)
	t.Logf("mapping entries: %d; sequence items: %d", st.entries.get("entries"), st.items.get("items"))
	t.Logf("deleted and verified:%s", &st.done)
	t.Logf("refused:%s", &st.refused)
	return st
}

// TestCorpusDelete deletes every mapping entry and every sequence item of
// every upstream file, one at a time (one in eight under the race detector).
func TestCorpusDelete(t *testing.T) {
	pick, floor := sampling{every: 1}, 5000
	if raceBuild && !fullCorpus {
		pick, floor = sampling{every: 8}, 800
	}
	st := runDeletes(t, loadCorpus(t), pick)
	done := 0
	for _, n := range st.done.m {
		done += n
	}
	if done < floor {
		t.Errorf("only %d deletes verified, expected at least %d", done, floor)
	}
	// The upstream files have no anchors, no comments between flow entries
	// and no keys that share a line: nothing is refused there.
	if n := len(st.refused.m); n != 0 {
		t.Errorf("deletes were refused on the upstream corpus:%s", &st.refused)
	}
}
