package yamledit

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

// benchManifest writes a manifest with n units in the shape of the upstream
// ones: block mappings in a block sequence, a nested sequence, a flow
// sequence, and a comment on every tenth unit.
func benchManifest(n int) []byte {
	var b strings.Builder
	b.WriteString("kcp_version: \"0.34\"\nproject: bench\nversion: 1.0.0\nunits:\n")
	for i := range n {
		if i%10 == 0 {
			fmt.Fprintf(&b, "  # section %d\n", i/10)
		}
		fmt.Fprintf(&b, "  - id: %s\n", benchID(i))
		fmt.Fprintf(&b, "    path: docs/unit-%04d.md\n", i)
		fmt.Fprintf(&b, "    intent: \"What does unit %d do?\"\n", i)
		b.WriteString("    scope: module\n    audience: [human, agent]\n    triggers:\n      - alpha\n      - beta\n")
	}
	return []byte(b.String())
}

func benchID(i int) string { return fmt.Sprintf("unit-%04d", i) }

// benchEdits are the edits dkcp sync makes, one per unit of a manifest.
var benchEdits = []struct {
	name string
	edit func(i int) (Edit, bool)
}{
	{"set a scalar", func(i int) (Edit, bool) {
		return Set(Path{Key("units"), ID(benchID(i)), Key("intent")}, String("What is new?")), true
	}},
	{"insert a key", func(i int) (Edit, bool) {
		return Set(Path{Key("units"), ID(benchID(i)), Key("content_hash")}, String("sha256:0123456789abcdef")), true
	}},
	{"insert a nested mapping", func(i int) (Edit, bool) {
		return Set(Path{Key("units"), ID(benchID(i)), Key("hints")}, Map(F("size_bytes", Int(int64(i))), F("load", String("lazy")))), true
	}},
	{"replace a sequence", func(i int) (Edit, bool) {
		return Set(Path{Key("units"), ID(benchID(i)), Key("triggers")}, Strings("gamma", "delta")), true
	}},
	{"delete every other unit", func(i int) (Edit, bool) {
		return Delete(Path{Key("units"), ID(benchID(i))}), i%2 == 1
	}},
	{"append a unit", func(i int) (Edit, bool) {
		unit := Map(F("id", String(fmt.Sprintf("new-%04d", i))), F("path", String("docs/new.md")), F("triggers", Strings("alpha")))
		return Append(Path{Key("units")}, unit), true
	}},
}

func benchPlan(n int, edit func(i int) (Edit, bool)) []Edit {
	edits := make([]Edit, 0, n)
	for i := range n {
		if e, ok := edit(i); ok {
			edits = append(edits, e)
		}
	}
	return edits
}

// BenchmarkApplyPerUnit applies one edit per unit of a manifest with 5,000
// units in one Apply, which is what dkcp sync does. Each iteration parses the
// file again, so that nothing a File remembers carries over; BenchmarkParse
// is the share of that.
func BenchmarkApplyPerUnit(b *testing.B) {
	units := benchUnits(b)
	src := benchManifest(units)
	for _, be := range benchEdits {
		edits := benchPlan(units, be.edit)
		b.Run(be.name, func(b *testing.B) {
			for b.Loop() {
				f, err := Parse(src)
				if err != nil {
					b.Fatal(err)
				}
				if _, err := f.Apply(edits...); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkParse parses the same manifest and applies nothing.
func BenchmarkParse(b *testing.B) {
	src := benchManifest(benchUnits(b))
	for b.Loop() {
		if _, err := Parse(src); err != nil {
			b.Fatal(err)
		}
	}
}

// benchUnits is the number of units in the benchmark manifest: 5,000, or
// YAMLEDIT_BENCH_UNITS, to see how the time grows with the file.
func benchUnits(b *testing.B) int {
	if v := os.Getenv("YAMLEDIT_BENCH_UNITS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			b.Fatalf("YAMLEDIT_BENCH_UNITS=%q is not a positive number", v)
		}
		return n
	}
	return 5000
}

// TestEditWorkDoesNotGrowWithTheFile is the benchmark's claim as a test that
// does not depend on time. A File counts the nodes and spans its edits look
// at. With one edit per unit, that count per edit must be the same for a
// manifest of 250 units and one of 2,000: an edit reads the node it changes
// and a bounded number of siblings, and the indexes are built once. A walk
// over the whole file for each edit would multiply the count by eight.
func TestEditWorkDoesNotGrowWithTheFile(t *testing.T) {
	perEdit := func(units int, edit func(i int) (Edit, bool)) float64 {
		f, err := Parse(benchManifest(units))
		if err != nil {
			t.Fatal(err)
		}
		edits := benchPlan(units, edit)
		before := f.idx.steps.Load()
		if _, err := f.Apply(edits...); err != nil {
			t.Fatal(err)
		}
		return float64(f.idx.steps.Load()-before) / float64(len(edits))
	}
	for _, be := range benchEdits {
		t.Run(be.name, func(t *testing.T) {
			small, large := perEdit(250, be.edit), perEdit(2000, be.edit)
			t.Logf("steps for each edit: %.1f with 250 units, %.1f with 2,000", small, large)
			if small < 1 {
				t.Fatalf("the edits counted no steps: the counter is not wired in")
			}
			if large > 1.25*small+1 {
				t.Errorf("an edit costs %.1f steps with 2,000 units and %.1f with 250: the work grows with the file", large, small)
			}
		})
	}
}

// TestCommentSearchReadsOnlyTheRange pins the comment search on its own: the
// scalars it reads are the ones inside the range it was asked about.
func TestCommentSearchReadsOnlyTheRange(t *testing.T) {
	count := func(units int) (steps int64, found bool) {
		f, err := Parse(benchManifest(units))
		if err != nil {
			t.Fatal(err)
		}
		r, rerr := f.resolve(Path{Key("units"), ID(benchID(units / 2)), Key("triggers")})
		if rerr != nil || r.node == nil {
			t.Fatalf("the unit was not found: %v", rerr)
		}
		in := f.info[r.node]
		before := f.idx.steps.Load()
		found = f.commentIn(in.intro, in.end)
		return f.idx.steps.Load() - before, found
	}
	small, _ := count(250)
	large, found := count(2000)
	if found {
		t.Error("a comment was reported inside a sequence that has none")
	}
	if small != 2 || large != 2 {
		t.Errorf("the search read %d and %d scalars, expected the two items of the sequence both times", small, large)
	}
	// A range that holds a comment, and one that ends just before it.
	f, err := Parse([]byte("a: [x, y] # note\nb: \"# not a comment\"\nc: |  # header\n  text\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		s, e int
		want bool
	}{
		{0, 9, false},   // a: [x, y]
		{0, 16, true},   // with "# note"
		{17, 37, false}, // the quoted "#" is not a comment
		{38, 59, true},  // the block scalar's header comment
	} {
		if got := f.commentIn(c.s, c.e); got != c.want {
			t.Errorf("commentIn(%d, %d) = %v, expected %v: %q", c.s, c.e, got, c.want, f.src[c.s:c.e])
		}
	}
}

// TestParseOfOneLongLineIsLinear: a manifest on one line, as a JSON encoder
// writes it, has every node on that line. The characters Parse goes over to
// place the nodes are at most those of the file, and not nodes times length.
func TestParseOfOneLongLineIsLinear(t *testing.T) {
	src := []byte(`{"units": [` + strings.Repeat(`{"id": "å", "path": a.md}, `, 2000) + "]}\n")
	f, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if f.decoded < len(src)/2 || f.decoded > len(src) {
		t.Errorf("Parse went over %d characters to place the nodes of %d bytes", f.decoded, len(src))
	}
}
