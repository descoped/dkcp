package yamledit

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

// docGen writes random YAML documents as text, in styles the upstream files
// do not use: comments in every legal place, block scalars with chomping and
// indentation indicators, scalars over several lines, flow collections over
// several lines, absent values, other indentation widths, CRLF. The same
// seed always gives the same document.
type docGen struct {
	r      *rand.Rand
	b      strings.Builder
	eol    string
	step   int // indentation of a nested mapping
	seqOff int // indentation of a sequence under its key
	keys   int
}

var genWords = []string{
	"alpha", "beta", "gamma", "delta", "docs/guide.md", "How do I deploy?", "bl\u00e5b\u00e6r", "\u65e5\u672c\u8a9e",
	"a:b", "c#d", "x-y_z", "1.0.0", "it's", "say \"hi\"", "tool:kubectl", "\U0001F600 smile", "two words", "-dash", "100%",
}

func (g *docGen) pick(n int) int    { return g.r.IntN(n) }
func (g *docGen) chance(p int) bool { return g.r.IntN(100) < p }
func (g *docGen) word() string      { return genWords[g.pick(len(genWords))] }
func (g *docGen) line(s string)     { g.b.WriteString(s + g.eol) }

func (g *docGen) key() string {
	g.keys++
	k := fmt.Sprintf("k%d", g.keys)
	switch g.pick(8) {
	case 0:
		return `"` + k + ` q"`
	case 1:
		return "'" + k + "'"
	case 2:
		return k + "-\u00e6"
	}
	return k
}

// inline returns a scalar that fits on the rest of a line. cont is the
// indentation for continuation lines of a scalar that runs over lines; -1
// keeps the scalar on one line.
func (g *docGen) inline(cont int, flow bool) string {
	w := g.word()
	if flow {
		w = strings.NewReplacer(",", "", "[", "", "]", "", "{", "", "}", "").Replace(w)
	}
	multi := cont >= 0 && g.chance(25)
	switch g.pick(9) {
	case 0:
		return fmt.Sprint(g.pick(5000))
	case 1:
		return []string{"true", "false", "null", "~", "2026-02-28", "1.5"}[g.pick(6)]
	case 2, 3:
		q := `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(w)
		if multi {
			q += g.eol + spaces(cont) + "more \\" + g.eol + spaces(cont+1) + "text" + g.eol + g.eol + spaces(cont) + "end"
		}
		if g.chance(20) {
			q += `\t\u00e9\x41`
		}
		return q + `"`
	case 4:
		q := "'" + strings.ReplaceAll(w, "'", "''")
		if multi {
			q += g.eol + spaces(cont) + "more ''text''"
		}
		return q + "'"
	}
	if strings.ContainsAny(w, "\"'") || strings.HasPrefix(w, "-") || w == "" {
		w = "plain"
	}
	if multi {
		w += g.eol + spaces(cont) + "continued here" + g.eol + g.eol + spaces(cont+2) + "and here"
	}
	return w
}

func (g *docGen) trailingComment() string {
	if g.chance(20) {
		return "  # note " + g.word()
	}
	return ""
}

func (g *docGen) flow(depth int, multiLineIndent int) string {
	sep := ", "
	open, shut := "", ""
	if multiLineIndent >= 0 && g.chance(30) {
		sep = "," + g.eol + spaces(multiLineIndent)
		open, shut = g.eol+spaces(multiLineIndent), g.eol+spaces(max(0, multiLineIndent-2))
	}
	n := g.pick(4)
	parts := make([]string, n)
	isMap := g.chance(40)
	for i := range parts {
		var v string
		if depth < 2 && g.chance(20) {
			v = g.flow(depth+1, -1)
		} else {
			v = g.inline(-1, true)
		}
		if isMap {
			parts[i] = g.key() + ": " + v
		} else {
			parts[i] = v
		}
	}
	body := strings.Join(parts, sep)
	if n == 0 {
		open, shut = "", ""
		if g.chance(30) {
			body = " "
		}
	}
	if isMap {
		return "{" + open + body + shut + "}"
	}
	return "[" + open + body + shut + "]"
}

func (g *docGen) blockScalar(indent int) {
	header := []string{"|", ">"}[g.pick(2)]
	chomp := []string{"", "-", "+"}[g.pick(3)]
	lead := ""
	if g.chance(25) {
		// An indentation indicator, and a first line that needs it.
		ind := fmt.Sprint(1 + g.pick(3))
		if g.chance(50) {
			header += ind + chomp
		} else {
			header += chomp + ind
		}
		indent = indent - g.step + int(ind[0]-'0')
		lead = "  "
	} else {
		header += chomp
	}
	g.line(header + g.trailingComment())
	n := 1 + g.pick(3)
	for i := range n {
		if i > 0 && g.chance(25) {
			g.line("")
		}
		text := g.word() + " # not a comment"
		if i == 0 {
			text = lead + text
		} else if g.chance(25) {
			text = "   " + text
		}
		g.line(spaces(indent) + text)
	}
	for range g.pick(3) {
		g.line("")
	}
}

func (g *docGen) comments(indent int) {
	if g.chance(15) {
		g.line("")
	}
	for g.chance(20) {
		g.line(spaces(indent) + "# about " + g.word())
		if g.chance(20) {
			g.line("")
		}
	}
}

// value writes what follows "key:" or "-" and ends the line. inner is the
// indentation of a nested mapping, seqAt that of a nested sequence.
func (g *docGen) value(inner, seqAt, depth int) {
	choice := g.pick(12)
	if depth >= 4 && choice >= 8 {
		choice = 0
	}
	switch choice {
	case 0, 1, 2, 3:
		g.line(" " + g.inline(inner, false) + g.trailingComment())
	case 4:
		g.line(g.trailingComment()) // an absent value
	case 5:
		g.b.WriteString(" ")
		g.blockScalar(inner)
	case 6, 7:
		g.line(" " + g.flow(0, inner) + g.trailingComment())
	case 8, 9:
		g.line(g.trailingComment())
		g.mapping(inner, depth+1, "")
	default:
		g.line(g.trailingComment())
		g.sequence(seqAt, depth+1, "")
	}
}

// mapping writes a block mapping with keys at indent. first is what stands
// before the first key in place of its indentation: "" or a sequence dash.
func (g *docGen) mapping(indent, depth int, first string) {
	n := 1 + g.pick(4)
	for i := range n {
		prefix := spaces(indent)
		if i == 0 && first != "" {
			prefix = first
		} else {
			g.comments(indent)
		}
		g.b.WriteString(prefix + g.key() + ":")
		g.value(indent+g.step, indent+g.seqOff, depth)
	}
}

func (g *docGen) sequence(indent, depth int, first string) {
	n := 1 + g.pick(4)
	gap := g.chance(25)
	for i := range n {
		prefix := spaces(indent)
		if i == 0 && first != "" {
			prefix = first
		} else {
			if gap && i > 0 {
				g.line("")
			}
			g.comments(indent)
		}
		switch choice := g.pick(8); {
		case choice < 3 && depth < 4:
			g.mapping(indent+2, depth+1, prefix+"- ")
		case choice == 3 && depth < 4:
			g.sequence(indent+2, depth+1, prefix+"- ")
		default:
			g.b.WriteString(prefix + "-")
			g.value(indent+2, indent+2, depth+1)
		}
	}
}

func generate(seed uint64) []byte {
	r := rand.New(rand.NewPCG(seed, 0x9e3779b97f4a7c15))
	g := &docGen{r: r, eol: "\n", step: 2 + 2*r.IntN(2), seqOff: 2 * r.IntN(2)}
	if r.IntN(5) == 0 {
		g.eol = "\r\n"
	}
	if g.chance(20) {
		g.line("# generated document " + fmt.Sprint(seed))
		g.line("")
	}
	if g.chance(15) {
		g.line("---")
	}
	if g.chance(85) {
		g.mapping(0, 0, "")
	} else {
		g.sequence(0, 0, "")
	}
	if g.chance(10) {
		g.line("...")
	}
	out := g.b.String()
	if g.chance(15) {
		out = strings.TrimSuffix(out, g.eol)
	}
	return []byte(out)
}

// TestGeneratedDocuments runs the corpus properties over generated documents.
// They are small, so every node gets every marker and every probe value.
func TestGeneratedDocuments(t *testing.T) {
	count := 400
	if raceBuild || testing.Short() {
		count = 60
	}
	if fullCorpus {
		count = 4000
	}
	files := make([]corpusFile, 0, count)
	unparsed := 0
	for seed := uint64(1); len(files) < count && seed < uint64(4*count); seed++ {
		src := generate(seed)
		if _, err := Parse(src); err != nil {
			// The generator is not a YAML authority: what the parser
			// refuses is left out, and the share is bounded below.
			unparsed++
			t.Logf("seed %d does not parse: %v", seed, err)
			continue
		}
		files = append(files, corpusFile{name: fmt.Sprintf("seed-%d", seed), src: src})
	}
	if unparsed > count/10 {
		t.Errorf("%d generated documents do not parse", unparsed)
	}
	all := sampling{every: 1, all: true}
	st := runScalars(t, files, scalarMarkers, all)
	ct := runCollections(t, files, all)
	for _, style := range []string{"plain", "double-quoted", "single-quoted", "literal block", "folded block", "absent"} {
		if st.styles.get(style) < count/20 {
			t.Errorf("only %d %s scalars generated", st.styles.get(style), style)
		}
	}
	if st.headerComments.get("comments") == 0 {
		t.Error("no block scalar with a comment on its header line was generated")
	}
	if n := len(st.refused.m); n != 0 {
		t.Errorf("scalar edits were refused on generated documents:%s", &st.refused)
	}
	if n := len(ct.refused.m); n != 0 {
		t.Errorf("collection edits were refused on generated documents:%s", &ct.refused)
	}
	// A delete may be refused in a layout the engine does not take on, but
	// never by the re-parse check: that would be a plan that was wrong.
	dt := runDeletes(t, files, all)
	for label := range dt.refused.m {
		if strings.HasSuffix(label, string(CodeVerificationFailed)) {
			t.Errorf("a delete was planned and then failed the re-parse check: %s", label)
		}
	}
}
