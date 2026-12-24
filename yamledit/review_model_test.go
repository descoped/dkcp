package yamledit_test

// An independent model of an edit, written from the promise of the package
// and not from its code: an edited file is the file that was there with one
// field changed. The model keeps a document as an ordered tree, makes the
// edit on the tree, and compares that with what the YAML library reads from
// the edited bytes. It also compares the bytes: what is not the field stays,
// comments, line endings, a missing final line break and the layout included.

import (
	"bytes"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	yaml "go.yaml.in/yaml/v4"

	"github.com/descoped/dkcp/yamledit"
)

// rvNode is a node of the model: a scalar with its type and text, a list, or
// a mapping with its keys in order.
type rvNode struct {
	kind  string // "scalar", "list", "map", "alias"
	tag   string
	text  string
	name  string // the anchor
	keys  []string
	items []*rvNode
}

func rvTree(n *yaml.Node) *rvNode {
	out := &rvNode{name: n.Anchor}
	switch n.Kind {
	case yaml.ScalarNode:
		out.kind, out.tag, out.text = "scalar", n.Tag, n.Value
	case yaml.AliasNode:
		out.kind, out.text = "alias", n.Value
	case yaml.SequenceNode:
		out.kind = "list"
		for _, c := range n.Content {
			out.items = append(out.items, rvTree(c))
		}
	case yaml.MappingNode:
		out.kind = "map"
		for i := 0; i < len(n.Content); i += 2 {
			out.keys = append(out.keys, n.Content[i].Value)
			out.items = append(out.items, rvTree(n.Content[i+1]))
		}
	}
	return out
}

// rvRead reads exactly one document, or returns nil.
func rvRead(src []byte) *yaml.Node {
	l, err := yaml.NewLoader(bytes.NewReader(src))
	if err != nil {
		return nil
	}
	var doc, more yaml.Node
	if l.Load(&doc) != nil || l.Load(&more) != io.EOF || len(doc.Content) != 1 {
		return nil
	}
	return doc.Content[0]
}

func rvString(s string) *rvNode { return &rvNode{kind: "scalar", tag: "!!str", text: s} }
func rvInt(n int) *rvNode       { return &rvNode{kind: "scalar", tag: "!!int", text: strconv.Itoa(n)} }

// rvPair is a value for the package and the same value for the model.
type rvPair struct {
	value yamledit.Value
	node  *rvNode
}

var rvTexts = []string{
	"changed", "2026-12-24", "", " ", "null", "~", "yes", "NO", "0x1F", "1e5", "0123e456", ".5", "1_000", "12:30:45", "a: b", "a #b", "#a", "- a", "-",
	"---", "...", "[a]", "{a", "a, b", "'q'", "\"q\"", "it's", "trailing ", " leading", "tab\there", "two\nlines", "two\nlines\n", "\nfirst empty", "ends\n\n",
	"é 界 \U0001f600", "\u00a0", "\u0085", "\u2028x", "\ufeff", "\ufffe", "\x01", "\x7f", "back\\slash", "%x", "@a", "`a`", "&a", "*a", "!a", "|", ">", "?", "? a", ":", ":a", "a:",
	"<<", "=", "a\r\nb", "+1", "-0", "0o17", "0b1", "1.", "-.inf", ".nan", "2026-1-2", "2026-12-24T10:00:00Z", "true", "False", "on", "a]b", "x}", "a,b",
}

func rvValue(r *rand.Rand, depth int) rvPair {
	switch k := r.IntN(8); {
	case k == 0:
		n := r.IntN(100000)
		return rvPair{yamledit.Int(int64(n)), rvInt(n)}
	case k == 1 && depth < 3:
		node := &rvNode{kind: "map"}
		var fields []yamledit.Field
		for i := range r.IntN(4) {
			key := fmt.Sprintf("n%d", i)
			if r.IntN(6) == 0 {
				key = rvTexts[r.IntN(len(rvTexts))] + strconv.Itoa(i)
			}
			p := rvValue(r, depth+1)
			node.keys, node.items = append(node.keys, key), append(node.items, p.node)
			fields = append(fields, yamledit.F(key, p.value))
		}
		return rvPair{yamledit.Map(fields...), node}
	case k == 2 && depth < 3:
		node := &rvNode{kind: "list"}
		var items []yamledit.Value
		for range r.IntN(4) {
			p := rvValue(r, depth+1)
			node.items = append(node.items, p.node)
			items = append(items, p.value)
		}
		return rvPair{yamledit.Seq(items...), node}
	}
	text := rvTexts[r.IntN(len(rvTexts))]
	return rvPair{yamledit.String(text), rvString(text)}
}

// rvWriter writes a manifest by hand, in many layouts. Every comment holds a
// number of its own, so that it can be looked for afterwards.
type rvWriter struct {
	r        *rand.Rand
	b        strings.Builder
	comments int
	seqAt    int // columns the dashes of units stand at
	gap      int // columns between a dash and its item
	width    int
}

func (w *rvWriter) maybe(p int) bool { return w.r.IntN(100) < p }

func (w *rvWriter) comment() string {
	w.comments++
	return fmt.Sprintf("#c%d;", w.comments)
}

func (w *rvWriter) end() string {
	if w.maybe(15) {
		return strings.Repeat(" ", 1+w.r.IntN(3)) + w.comment()
	}
	return ""
}

func (w *rvWriter) quote(s string) string {
	switch w.r.IntN(3) {
	case 0:
		return `"` + s + `"`
	case 1:
		return `'` + s + `'`
	}
	return s
}

func (w *rvWriter) key(s string) string {
	if w.maybe(8) {
		return `"` + s + `"`
	}
	return s
}

// lines writes the fields of one unit at the column, the first without it.
func (w *rvWriter) unit(id int, col int) {
	pad := strings.Repeat(" ", col)
	in := pad + strings.Repeat(" ", w.width)
	fields := []string{
		w.key("path") + ": " + w.quote(fmt.Sprintf("docs/f%d.md", id)) + w.end(),
		w.key("scope") + ": global" + w.end(),
		w.key("validated") + ": " + w.quote("2026-01-01") + w.end(),
	}
	add := func(p int, forms ...string) {
		if w.maybe(p) {
			fields = append(fields, forms[w.r.IntN(len(forms))])
		}
	}
	fields = append(fields, []string{
		"intent: What is it?" + w.end(), "intent: \"What: is it?\"" + w.end(), "intent: What is\n" + in + "it, on two lines?" + w.end(),
		"intent: >-\n" + in + "What is\n" + in + "it?", "intent: |" + w.end() + "\n" + in + "What is it?\n" + in + "# not a comment",
		"intent: 'It''s\n\n" + in + "what?'" + w.end(), "intent: |+\n" + in + "Kept?\n",
	}[w.r.IntN(7)])
	fields = append(fields, []string{
		"audience: [agent]" + w.end(), "audience: [ agent, human ]" + w.end(), "audience: [agent, human, ]" + w.end(),
		"audience:" + w.end() + "\n" + in + "- agent" + w.end() + "\n" + in + "- human", "audience:\n" + pad + "- agent\n" + pad + "- human" + w.end(),
		"audience: [\n" + in + "agent, " + w.comment() + "\n" + in + "human\n" + pad + "]",
	}[w.r.IntN(6)])
	add(50, "hints: {size_bytes: 1, token_estimate: 2}"+w.end(), "hints:"+w.end()+"\n"+in+"size_bytes: 1"+w.end()+"\n"+in+"load_strategy: lazy", "hints: {}", "hints:", "hints: ~"+w.end(),
		"hints: {\n"+in+"size_bytes: 1, "+w.comment()+"\n"+in+"token_estimate: 2\n"+pad+"}", "hints:\n"+in+"size_bytes: 1\n"+in+w.comment(), "hints: { }", "hints: {size_bytes: 1,}")
	add(40, "content_hash: {algorithm: sha256, value: \"00\"}"+w.end(), "content_hash:\n"+in+"algorithm: sha256"+w.end()+"\n"+in+"value: '00'"+w.end())
	add(50, "x-dkcp-review: draft"+w.end(), "x-dkcp-review: \"changed\"", "\"x-dkcp-review\": scaffold", "x-dkcp-review: >-\n"+in+"draft", "x-dkcp-review:"+w.end())
	add(40, "discovery: {verification_status: declared, source: llm_inference, confidence: 0.6}"+w.end(), "discovery:\n"+in+"verification_status: declared\n"+in+"source: llm_inference"+w.end()+"\n"+in+"confidence: 0.6")
	w.r.Shuffle(len(fields), func(i, j int) { fields[i], fields[j] = fields[j], fields[i] })
	fields = slices.Insert(fields, w.r.IntN(2)*w.r.IntN(len(fields)), "id: u"+strconv.Itoa(id)+w.end())
	for i, field := range fields {
		if i > 0 {
			if w.maybe(8) {
				w.b.WriteString(pad + w.comment() + "\n")
			}
			if w.maybe(4) {
				w.b.WriteString("\n")
			}
			// Below a block scalar this line would be part of the text.
			if above := fields[i-1]; w.maybe(3) && !strings.Contains(above, ": |") && !strings.Contains(above, ": >") {
				w.b.WriteString(in + w.comment() + "\n")
			}
			w.b.WriteString(pad)
		}
		w.b.WriteString(field + "\n")
	}
}

func rvManifest(r *rand.Rand) []byte {
	w := &rvWriter{r: r, seqAt: []int{0, 2, 2, 4}[r.IntN(4)], gap: []int{2, 2, 2, 4}[r.IntN(4)], width: []int{2, 2, 4}[r.IntN(3)]}
	if w.maybe(5) {
		w.b.WriteString("%YAML 1.1\n---\n")
	} else if w.maybe(8) {
		w.b.WriteString("---" + w.end() + "\n")
	}
	if w.maybe(20) {
		w.b.WriteString(w.comment() + "\n\n")
	}
	w.b.WriteString("project: p" + w.end() + "\n")
	after := []string{}
	for _, field := range []string{"updated: \"2026-01-01\"" + w.end(), "version: 1.0.0", "hints: {unit_count: 1}" + w.end(), "hints:\n  unit_count: 1\n  total_token_estimate: 5"} {
		switch w.r.IntN(3) {
		case 0:
			w.b.WriteString(field + "\n")
		case 1:
			after = append(after, field)
		}
		if strings.HasPrefix(field, "hints: ") {
			break
		}
	}
	w.b.WriteString("units:" + w.end() + "\n")
	for i := range 1 + w.r.IntN(3) {
		dash := strings.Repeat(" ", w.seqAt)
		if w.maybe(10) {
			w.b.WriteString("\n")
		}
		if w.maybe(8) {
			w.b.WriteString(dash + w.comment() + "\n")
		}
		if w.maybe(10) {
			fmt.Fprintf(&w.b, "%s- {id: u%d, path: a.md, intent: x, hints: {size_bytes: 1}, x-dkcp-review: draft}%s\n", dash, i, w.end())
			continue
		}
		w.b.WriteString(dash + "-" + strings.Repeat(" ", w.gap-1))
		w.unit(i, w.seqAt+w.gap)
	}
	for _, field := range after {
		w.b.WriteString(field + "\n")
	}
	if w.maybe(10) {
		w.b.WriteString("\n" + w.comment() + "\n")
	}
	if w.maybe(4) {
		w.b.WriteString("...\n")
	}
	out := w.b.String()
	if w.maybe(25) {
		out = strings.TrimRight(out, "\n")
	}
	if w.maybe(25) {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	return []byte(out)
}

// rvSet makes the edit "path = value" on the tree; a missing key is added
// last. It returns whether the key was there.
func rvSet(root *rvNode, path []any, value *rvNode) (existed bool) {
	at := root
	for i, step := range path {
		final := i == len(path)-1
		switch step := step.(type) {
		case int:
			if final {
				at.items[step] = value
				return true
			}
			at = at.items[step]
		case string:
			if at.kind == "scalar" { // a null block that gets its first field
				*at = rvNode{kind: "map"}
			}
			k := slices.Index(at.keys, step)
			if k < 0 {
				at.keys, at.items = append(at.keys, step), append(at.items, &rvNode{kind: "map"})
				k = len(at.keys) - 1
			} else {
				existed = final
			}
			if final {
				at.items[k] = value
				return existed
			}
			at = at.items[k]
		}
	}
	return existed
}

func rvDelete(root *rvNode, path []any) {
	at := root
	for _, step := range path[:len(path)-1] {
		if i, ok := step.(int); ok {
			at = at.items[i]
		} else {
			at = at.items[slices.Index(at.keys, step.(string))]
		}
	}
	if i, ok := path[len(path)-1].(int); ok {
		at.items = slices.Delete(at.items, i, i+1)
		return
	}
	k := slices.Index(at.keys, path[len(path)-1].(string))
	at.keys, at.items = slices.Delete(at.keys, k, k+1), slices.Delete(at.items, k, k+1)
}

func rvPath(path []any) yamledit.Path {
	var out yamledit.Path
	for _, step := range path {
		if i, ok := step.(int); ok {
			out = append(out, yamledit.Index(i))
		} else {
			out = append(out, yamledit.Key(step.(string)))
		}
	}
	return out
}

var rvComment = regexp.MustCompile(`#c\d+;`)

func rvSame(a, b *rvNode) bool {
	norm := func(n *rvNode) *rvNode { return n }
	return reflect.DeepEqual(rvPlain(norm(a)), rvPlain(norm(b)))
}

// rvPlain is the tree without the difference between a nil and an empty list.
func rvPlain(n *rvNode) string {
	var b strings.Builder
	var walk func(n *rvNode)
	walk = func(n *rvNode) {
		fmt.Fprintf(&b, "(%s %s %q %s", n.kind, n.tag, n.text, n.name)
		for i, c := range n.items {
			if n.kind == "map" {
				fmt.Fprintf(&b, " %q:", n.keys[i])
			}
			walk(c)
		}
		b.WriteString(")")
	}
	walk(n)
	return b.String()
}

// rvBytes compares the bytes: the line endings, the final line break, and
// every comment that is not in lost.
func rvBytes(src, out []byte, mayLose bool) string {
	if bytes.HasSuffix(src, []byte("\n")) != bytes.HasSuffix(out, []byte("\n")) {
		return "the final line break changed"
	}
	crlf, lf := bytes.Count(src, []byte("\r\n")), bytes.Count(src, []byte("\n"))
	outCRLF, outLF := bytes.Count(out, []byte("\r\n")), bytes.Count(out, []byte("\n"))
	if crlf == lf && lf > 0 && outCRLF != outLF || crlf == 0 && outCRLF != 0 {
		return "the line endings are mixed"
	}
	before, after := rvComment.FindAllString(string(src), -1), rvComment.FindAllString(string(out), -1)
	at := 0
	for _, c := range before {
		if at < len(after) && after[at] == c {
			at++
		} else if !mayLose {
			return "the comment " + c + " is lost or moved"
		}
	}
	if at != len(after) {
		return "the comments are in another order"
	}
	return ""
}

// rvChanged returns the span of src that differs from out.
func rvChanged(src, out []byte) (from, to int) {
	for from < len(src) && from < len(out) && src[from] == out[from] {
		from++
	}
	end := 0
	for end < len(src)-from && end < len(out)-from && src[len(src)-1-end] == out[len(out)-1-end] {
		end++
	}
	return from, len(src) - end
}

// rvSpan returns the first line of the entry at path and the first line of
// what follows it, both counted from 1. next is 0 when nothing does.
func rvSpan(root *yaml.Node, path []any) (first, next int) {
	at, key := root, root
	var lines []int
	for _, step := range path {
		if i, ok := step.(int); ok {
			at, key = at.Content[i], at.Content[i]
			continue
		}
		for i := 0; i < len(at.Content); i += 2 {
			if at.Content[i].Value == step.(string) {
				key, at = at.Content[i], at.Content[i+1]
				break
			}
		}
	}
	inside := map[*yaml.Node]bool{}
	var mark func(n *yaml.Node)
	mark = func(n *yaml.Node) {
		inside[n] = true
		for _, c := range n.Content {
			mark(c)
		}
	}
	mark(at)
	passed := false
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		if inside[n] {
			passed = true
			return
		}
		if passed && n != key {
			lines = append(lines, n.Line)
			passed = false
			next = n.Line
			panic(nil)
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	func() {
		defer func() { _ = recover() }()
		walk(root)
	}()
	return key.Line, next
}

func rvLineOf(src []byte, offset int) int { return 1 + bytes.Count(src[:offset], []byte("\n")) }

type rvTally struct{ made, refused map[string]int }

func (c *rvTally) run(t *testing.T, seed uint64) {
	t.Helper()
	r := rand.New(rand.NewPCG(seed, 7))
	src := rvManifest(r)
	node := rvRead(src)
	if node == nil {
		t.Fatalf("seed %d: the generator wrote a file that is no YAML document\n%s", seed, src)
	}
	f, err := yamledit.Parse(src)
	if err != nil {
		t.Fatalf("seed %d: %v\n%s", seed, err, src)
	}
	units := rvTree(node)
	units = units.items[slices.Index(units.keys, "units")]
	bad := func(what string, out []byte) {
		t.Helper()
		t.Errorf("seed %d: %s\n--- before\n%s\n--- after\n%s", seed, what, src, out)
	}
	for range 12 {
		want := rvTree(node)
		u := r.IntN(len(units.items))
		unit := units.items[u]
		var path []any
		var edits []yamledit.Edit
		kind := []string{"set", "set", "insert", "delete", "append", "sync", "accept"}[r.IntN(7)]
		existing := func() []any {
			if r.IntN(6) == 0 {
				return []any{want.keys[r.IntN(len(want.keys))]}
			}
			p := []any{"units", u, unit.keys[r.IntN(len(unit.keys))]}
			below := unit.items[slices.Index(unit.keys, p[2].(string))]
			if len(below.items) > 0 && r.IntN(2) == 0 {
				if i := r.IntN(len(below.items)); below.kind == "map" {
					p = append(p, below.keys[i])
				} else {
					p = append(p, i)
				}
			}
			return p
		}
		switch kind {
		case "set":
			path = existing()
			v := rvValue(r, 0)
			edits = append(edits, yamledit.Set(rvPath(path), v.value))
			rvSet(want, path, v.node)
		case "insert":
			path = []any{[]any{"new"}, []any{"units", u, "new"}, []any{"units", u, "new", "below"}}[r.IntN(3)].([]any)
			v := rvValue(r, 0)
			edits = append(edits, yamledit.Set(rvPath(path), v.value))
			rvSet(want, path, v.node)
		case "delete":
			if path = existing(); len(path) == 3 && path[2] == "id" {
				continue
			}
			edits = append(edits, yamledit.Delete(rvPath(path)))
			rvDelete(want, path)
		case "append":
			k := slices.Index(unit.keys, "audience")
			if k < 0 {
				continue
			}
			path = []any{"units", u, "audience"}
			v := rvValue(r, 0)
			edits = append(edits, yamledit.Append(rvPath(path), v.value))
			list := want.items[slices.Index(want.keys, "units")].items[u].items[k]
			list.items = append(list.items, v.node)
		case "sync": // the edits of a sync of one unit and the root
			for _, e := range []struct {
				path []any
				v    rvPair
			}{
				{[]any{"units", u, "content_hash"}, rvPair{yamledit.Map(yamledit.F("algorithm", yamledit.String("sha256")), yamledit.F("value", yamledit.String("ab12"))),
					&rvNode{kind: "map", keys: []string{"algorithm", "value"}, items: []*rvNode{rvString("sha256"), rvString("ab12")}}}},
				{[]any{"units", u, "x-dkcp-review"}, rvPair{yamledit.String("changed"), rvString("changed")}},
				{[]any{"updated"}, rvPair{yamledit.String("2026-12-24"), rvString("2026-12-24")}},
			} {
				edits = append(edits, yamledit.Set(rvPath(e.path), e.v.value))
				rvSet(want, e.path, e.v.node)
			}
		case "accept": // the edits of an acceptance of one unit
			for _, key := range []string{"x-dkcp-review", "discovery"} {
				if slices.Contains(unit.keys, key) {
					edits = append(edits, yamledit.Delete(rvPath([]any{"units", u, key})))
					rvDelete(want, []any{"units", u, key})
				}
			}
			edits = append(edits, yamledit.Set(rvPath([]any{"units", u, "validated"}), yamledit.String("2026-12-24")))
			rvSet(want, []any{"units", u, "validated"}, rvString("2026-12-24"))
		}
		out, err := f.Apply(edits...)
		if err != nil {
			code := yamledit.CodeOf(err)
			if code == "" || out != nil {
				bad("an error without a code, or bytes with it", out)
			}
			if code == yamledit.CodeVerificationFailed && kind != "delete" || code == yamledit.CodeOverlap {
				c.refused["verification "+kind]++
				if len(c.refused) < 40 && testing.Verbose() {
					t.Logf("seed %d: %s %v: %v\n%s", seed, kind, path, err, src)
				}
			}
			c.refused[kind+" "+string(code)]++
			continue
		}
		c.made[kind]++
		got := rvRead(out)
		if got == nil {
			bad("the result is no YAML document", out)
			continue
		}
		if !rvSame(want, rvTree(got)) {
			bad(fmt.Sprintf("%s %v: the result is another document\nwant %s\ngot  %s", kind, path, rvPlain(want), rvPlain(rvTree(got))), out)
		}
		if problem := rvBytes(src, out, kind == "delete" || kind == "accept"); problem != "" {
			bad(fmt.Sprintf("%s %v: %s", kind, path, problem), out)
		}
		from, to := rvChanged(src, out)
		switch kind {
		case "set", "delete":
			first, next := rvSpan(node, path)
			if from == to && from >= len(src) || bytes.Equal(src, out) {
				break
			}
			// A delete takes the comment lines directly above with it.
			lines := strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
			if kind == "delete" {
				for first > 1 && (strings.HasPrefix(strings.TrimSpace(lines[first-2]), "#") || strings.TrimSpace(lines[first-2]) == "") {
					first--
				}
				// The only entry of a collection leaves {} or [] behind the
				// key above it.
				first--
			}
			if rvLineOf(src, from) < first || next > 0 && to > 0 && rvLineOf(src, to-1) >= next && rvLineOf(src, from) != rvLineOf(src, to-1) && kind == "set" {
				bad(fmt.Sprintf("%s %v: lines %d to %d changed, and the field stands on %d to %d", kind, path, rvLineOf(src, from), rvLineOf(src, max(to-1, 0)), first, next), out)
			}
		case "insert":
			if from < to && !bytes.HasSuffix(src, []byte("\n")) == false && to-from > 0 {
				bad(fmt.Sprintf("insert %v: %q was replaced", path, src[from:to]), out)
			}
		}
	}
}

// TestReviewModel compares the package with the model on generated files.
func TestReviewModel(t *testing.T) {
	n := 3000
	if s := os.Getenv("DKCP_REVIEW_SEEDS"); s != "" {
		n, _ = strconv.Atoi(s)
	}
	c := &rvTally{made: map[string]int{}, refused: map[string]int{}}
	for seed := range n {
		c.run(t, uint64(seed))
		if t.Failed() {
			break
		}
	}
	t.Logf("made %v\nrefused %v", c.made, c.refused)
	for kind, least := range map[string]int{"set": 100, "insert": 100, "delete": 100, "append": 100, "sync": 100, "accept": 100} {
		if c.made[kind] < least {
			t.Errorf("%s: %d edits were compared, want at least %d", kind, c.made[kind], least)
		}
	}
}

// FuzzReviewModel does the same for seeds that the fuzzer chooses.
func FuzzReviewModel(f *testing.F) {
	for seed := range uint64(20) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed uint64) {
		(&rvTally{made: map[string]int{}, refused: map[string]int{}}).run(t, seed)
	})
}
