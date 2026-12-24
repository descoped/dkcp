package sync_test

// An independent model of a sync and of an acceptance, written from the
// specification (§3.1, §4.1, §4.10, §4.21) and the decisions SY1 to SY12 in
// docs/spec-findings.md, and not from the code of the package. A case is a
// description of a small tree and of what each unit declares. The model says
// which value every computed field must have afterwards; the test reads the
// result with the YAML library and compares.

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/sync"
)

// rvContent is what is at a unit path.
type rvContent struct {
	path     string
	bytes    string // the content of the file, or the text the directory digest is over
	size     int
	readable bool // a digest of it can be made and may be added
	exists   bool
}

func rvHex(algorithm, content string) string {
	switch algorithm {
	case "sha384":
		h := sha512.Sum384([]byte(content))
		return hex.EncodeToString(h[:])
	case "sha512":
		h := sha512.Sum512([]byte(content))
		return hex.EncodeToString(h[:])
	}
	h := sha256.Sum256([]byte(content))
	return hex.EncodeToString(h[:])
}

// rvListing is the text a directory digest is over (SPEC §4.21.1).
func rvListing(algorithm string, files map[string]string) string {
	var lines []string
	for name, content := range files {
		lines = append(lines, name+"\x00"+rvHex(algorithm, content)+"\n")
	}
	slices.Sort(lines)
	return strings.Join(lines, "")
}

var rvDir = map[string]string{"x.md": "xx\n", "s/y.md": "yyyyy", "s.md": ""}

var rvFiles = tree{
	"a.md": "alpha\n", "empty.md": "", "b.bin": "\x00\x01\x02", "d/x.md": rvDir["x.md"], "d/s/y.md": rvDir["s/y.md"], "d/s.md": rvDir["s.md"],
	"é.md": "accent", "knowledge.yaml": "x",
}

var rvPlaces = []rvContent{
	{"a.md", "alpha\n", 6, true, true}, {"./a.md", "alpha\n", 6, true, true}, {"empty.md", "", 0, true, true}, {"b.bin", "\x00\x01\x02", 3, true, true},
	{"é.md", "accent", 6, true, true}, {"d/", "", 8, true, true}, {"gone.md", "", 0, false, false}, {"a.md/x", "", 0, false, false},
	{"A.md", "", 0, false, false}, {".", "", 0, false, true}, {"d", "", 0, false, true},
}

func (c rvContent) digest(algorithm string) string {
	if c.path == "d/" {
		return rvHex(algorithm, rvListing(algorithm, rvDir))
	}
	return rvHex(algorithm, c.bytes)
}

// rvSizeCounts says whether a declared size that differs from the file shows
// that the content changed, for a unit without a hash. The register says no
// (SY1), and finding R5 of the review says that it should. Set it to true
// with the fix of R5.
const rvSizeCounts = false

// rvOtherSize reports a unit without a hash that declares another size than
// its file has.
func (u rvUnit) rvOtherSize() bool {
	return rvSizeCounts && u.hash == "" && u.at.readable && u.at.path != "d/" && u.size == "999"
}

// rvUnit is what one unit declares. An empty text is a field that is absent.
type rvUnit struct {
	id        string
	at        rvContent
	algorithm string // of the declared hash
	hash      string
	size      string
	estimate  string
	method    string
	marker    string // as YAML
	discovery string // as YAML
	validated string
}

type rvCase struct {
	units     []rvUnit
	total     string
	count     string
	updated   string
	existing  bool
	flow      bool
	crlf      bool
	noNewline bool
}

func rvPick[T any](r *rand.Rand, from ...T) T { return from[r.IntN(len(from))] }

func rvNewCase(r *rand.Rand) rvCase {
	c := rvCase{
		total: rvPick(r, "", "", "0", "7", "null", "many"), count: rvPick(r, "", "1", "2", "-1"),
		updated:  rvPick(r, "", "\"2026-01-01\"", "\"2026-12-24\"", "2026-12-24", "\"2030-01-01\"", "[x]"),
		existing: r.IntN(3) == 0, flow: r.IntN(4) == 0, crlf: r.IntN(5) == 0, noNewline: r.IntN(4) == 0,
	}
	for i := range 1 + r.IntN(4) {
		at := rvPlaces[r.IntN(len(rvPlaces))]
		if r.IntN(2) == 0 {
			at = rvPlaces[r.IntN(6)]
		}
		u := rvUnit{id: fmt.Sprintf("u%d", i), at: at, validated: rvPick(r, "", "\"2026-01-01\"", "2026-01-01", "\"2026-12-24\"")}
		if r.IntN(8) == 0 {
			u.id = "u0"
		}
		switch r.IntN(4) {
		case 0:
			u.algorithm, u.hash = rvPick(r, "sha256", "sha384", "sha512"), "right"
		case 1:
			u.algorithm, u.hash = rvPick(r, "sha256", "sha512"), "wrong"
		}
		u.size = rvPick(r, "", "right", "999", "\"6\"", "null")
		u.estimate = rvPick(r, "", "right", "999", "-5", "1.5")
		u.method = rvPick(r, "", "", "estimated", "measured", "guessed", "{a: b}", "null")
		u.marker = rvPick(r, "", "", "null", "scaffold", "draft", "\"draft\"", "changed", "odd", "\"\"", "[draft]", "true")
		if r.IntN(3) == 0 {
			u.discovery = rvPick(r, "{verification_status: declared, source: llm_inference, confidence: 0.6}", "{source: llm_inference, confidence: 0.60, verification_status: declared}",
				"{verification_status: declared, source: llm_inference, confidence: 0.7}", "{verification_status: declared, source: llm_inference}",
				"{verification_status: declared, source: llm_inference, confidence: 0.6, evidence: x}", "{verification_status: observed, source: llm_inference, confidence: 0.6}",
				"{verification_status: declared, source: llm_inference, evidence: x}")
		}
		c.units = append(c.units, u)
	}
	return c
}

// declared returns the hash as it is written.
func (u rvUnit) declared() string {
	value := strings.Repeat("0", len(rvHex(u.algorithm, "")))
	if u.hash == "right" && (u.at.readable || u.at.path == "d") {
		value = u.at.digest(u.algorithm)
		if u.at.path == "d" {
			value = rvHex(u.algorithm, rvListing(u.algorithm, rvDir))
		}
		if len(u.id)%2 == 0 && u.algorithm == "sha384" {
			value = strings.ToUpper(value)
		}
	}
	return value
}

func (u rvUnit) sizeText() string {
	if u.size == "right" {
		return fmt.Sprint(u.at.size)
	}
	return u.size
}

func (u rvUnit) estimateText() string {
	if u.estimate == "right" {
		return fmt.Sprint((u.at.size + 3) / 4)
	}
	return u.estimate
}

func (c rvCase) yaml() string {
	var b strings.Builder
	b.WriteString("kcp_version: \"0.34\"\nproject: p\nversion: 1.0.0\n")
	if c.updated != "" {
		b.WriteString("updated: " + c.updated + "\n")
	}
	if c.total != "" || c.count != "" {
		var in []string
		if c.total != "" {
			in = append(in, "total_token_estimate: "+c.total)
		}
		if c.count != "" {
			in = append(in, "unit_count: "+c.count)
		}
		b.WriteString("hints: {" + strings.Join(in, ", ") + "}\n")
	}
	b.WriteString("units:\n")
	for _, u := range c.units {
		fields := []string{"id: " + u.id, "path: \"" + u.at.path + "\"", "intent: \"What?\"", "scope: global", "audience: [agent]"}
		if u.validated != "" {
			fields = append(fields, "validated: "+u.validated)
		}
		if u.hash != "" {
			fields = append(fields, fmt.Sprintf("content_hash: {algorithm: %s, value: \"%s\"}", u.algorithm, u.declared()))
		}
		var hints []string
		for _, h := range [][2]string{{"size_bytes", u.sizeText()}, {"token_estimate", u.estimateText()}, {"token_estimate_method", u.method}} {
			if h[1] != "" {
				hints = append(hints, h[0]+": "+h[1])
			}
		}
		if len(hints) > 0 && !c.flow {
			fields = append(fields, "hints:\n      "+strings.Join(hints, "\n      "))
		} else if len(hints) > 0 {
			fields = append(fields, "hints: {"+strings.Join(hints, ", ")+"}")
		}
		if u.discovery != "" {
			fields = append(fields, "discovery: "+u.discovery)
		}
		if u.marker != "" {
			fields = append(fields, sync.ReviewField+": "+u.marker)
		}
		if c.flow {
			b.WriteString("  - {" + strings.Join(fields, ", ") + "}\n")
		} else {
			b.WriteString("  - " + strings.Join(fields, "\n    ") + "\n")
		}
	}
	out := b.String()
	if c.noNewline {
		out = strings.TrimSuffix(out, "\n")
	}
	if c.crlf {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	return out
}

// rvValues is the plain value of every computed field of a unit, "" for one
// that is absent.
type rvValues struct{ algorithm, hash, size, estimate, method, marker, validated, discovery string }

func rvPlainOf(v any) string {
	switch v {
	case nil:
		return ""
	case "":
		return "(empty text)"
	}
	return fmt.Sprint(v)
}

func rvRead(t *testing.T, src string) (units []rvValues, total, count, updated string) {
	t.Helper()
	doc, ds := document.Parse([]byte(src), document.Limits{})
	if doc == nil || diag.HasErrors(ds) {
		t.Fatalf("%v\n%s", ds, src)
	}
	root := doc.Root().Value().(map[string]any)
	in := func(m any, key string) string {
		if m, ok := m.(map[string]any); ok {
			return rvPlainOf(m[key])
		}
		return ""
	}
	// A number written as text is not that number.
	number := func(m any, key string) string {
		if m, ok := m.(map[string]any); ok {
			if text, ok := m[key].(string); ok {
				return "text " + text
			}
		}
		return in(m, key)
	}
	for _, u := range root["units"].([]any) {
		m := u.(map[string]any)
		units = append(units, rvValues{
			in(m["content_hash"], "algorithm"), in(m["content_hash"], "value"), number(m["hints"], "size_bytes"), number(m["hints"], "token_estimate"),
			in(m["hints"], "token_estimate_method"), rvPlainOf(m[sync.ReviewField]), rvPlainOf(m["validated"]), rvPlainOf(m["discovery"]),
		})
	}
	return units, number(root["hints"], "total_token_estimate"), number(root["hints"], "unit_count"), rvPlainOf(root["updated"])
}

// rvSynced is the model of a sync: what the fields of each unit and of the
// root are afterwards.
func (c rvCase) rvSynced(before []rvValues, total, count, updated string) ([]rvValues, string, string, string) {
	after := slices.Clone(before)
	for i, u := range c.units {
		v := &after[i]
		if !u.at.readable && !(u.at.path == "d" && u.hash != "") {
			continue // SY9, SY2: every value stays
		}
		size, right := u.at.size, u.at.digest(cmpOr(u.algorithm, "sha256"))
		if u.at.path == "d" { // a declared hash says that a directory is meant (F2)
			size, right = 8, rvHex(u.algorithm, rvListing(u.algorithm, rvDir))
		}
		marker := strings.Trim(u.marker, "\"")
		if u.hash == "wrong" || u.rvOtherSize() {
			switch {
			case u.marker == "" || u.marker == "null":
				v.marker = "changed"
			case marker == "scaffold" || marker == "draft" || marker == "changed":
			default:
				continue // SY1: an unknown marker keeps the mismatch
			}
			if u.hash == "wrong" {
				v.hash = right
			}
		}
		if u.hash == "" && !c.existing {
			v.algorithm, v.hash = "sha256", right
		}
		v.size = fmt.Sprint(size)
		if u.method == "" || u.method == "null" || u.method == "estimated" { // SY5
			v.estimate, v.method = fmt.Sprint((size+3)/4), "estimated"
		}
	}
	seen := map[string]bool{}
	sum, known := 0, 0
	for i, u := range c.units {
		if seen[u.id] {
			continue
		}
		seen[u.id] = true
		var n int
		if _, err := fmt.Sscanf(after[i].estimate+"|", "%d|", &n); err == nil && n >= 0 {
			sum += n
			known++
		}
	}
	newTotal, newCount := total, fmt.Sprint(len(seen))
	if known > 0 {
		newTotal = fmt.Sprint(sum)
	}
	if !slices.Equal(before, after) || newTotal != total || newCount != count {
		updated = "2026-12-24"
	}
	return after, newTotal, newCount, updated
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// rvAccepted is the model of an acceptance of the units with the ids, or of
// every marked unit. ok is false when it has to be refused.
func (c rvCase) rvAccepted(ids []string, before []rvValues, updated string) (after []rvValues, _ string, ok bool) {
	after = slices.Clone(before)
	count := map[string]int{}
	for _, u := range c.units {
		count[u.id]++
	}
	for _, id := range ids {
		if count[id] == 0 {
			return nil, "", false
		}
	}
	for i, u := range c.units {
		marked := u.marker != "" && u.marker != "null"
		if !slices.Contains(ids, u.id) && !(ids == nil && marked) {
			continue
		}
		readable := u.at.readable || u.at.path == "d" && u.hash != ""
		if count[u.id] > 1 || u.hash == "wrong" || u.hash != "" && !readable || !u.at.exists || u.rvOtherSize() {
			return nil, "", false
		}
		after[i].validated = "2026-12-24"
		if marked {
			after[i].marker = ""
		}
		if strings.Trim(u.marker, "\"") == "draft" && strings.Contains(u.discovery, "declared") && strings.Contains(u.discovery, "0.6") && !strings.Contains(u.discovery, "evidence") {
			after[i].discovery = ""
		}
	}
	if !slices.Equal(before, after) {
		updated = "2026-12-24"
	}
	return after, updated, true
}

// rvRoot is the tree the cases are about.
func rvRoot(t testing.TB) *os.Root {
	root, _ := rvFiles.build(t)
	return root
}

// rvKnown reports a refusal that a finding of the review is about.
func rvKnown(err error) bool {
	return codeOf(err) == diag.SyncNotEditable && strings.Contains(err.Error(), "overlapping_edits")
}

func rvRun(t *testing.T, root *os.Root, seed uint64, tally map[string]int) {
	r := rand.New(rand.NewPCG(seed, 11))
	c := rvNewCase(r)
	src := c.yaml()
	units, total, count, updated := rvRead(t, src)
	opts := sync.Options{Root: root, Now: now}
	if c.existing {
		opts.Hashes = sync.HashExisting
	}
	p, err := sync.NewPlan(context.Background(), []byte(src), opts)
	if err != nil {
		t.Fatalf("seed %d: %v\n%s", seed, err, src)
	}
	out, err := p.Apply()
	if err != nil {
		t.Fatalf("seed %d: %v\n%s", seed, err, src)
	}
	wantUnits, wantTotal, wantCount, wantUpdated := c.rvSynced(units, total, count, updated)
	gotUnits, gotTotal, gotCount, gotUpdated := rvRead(t, string(out))
	if !slices.Equal(wantUnits, gotUnits) || wantTotal != gotTotal || wantCount != gotCount || wantUpdated != gotUpdated {
		t.Fatalf("seed %d: after the sync\n%v %q %q %q\nand by the model\n%v %q %q %q\n%s\n%s", seed, gotUnits, gotTotal, gotCount, gotUpdated, wantUnits, wantTotal, wantCount, wantUpdated, src, out)
	}
	if (len(p.Changes()) == 0) != (string(out) == src) {
		t.Fatalf("seed %d: %d changes, and the bytes say otherwise", seed, len(p.Changes()))
	}
	again, err := sync.NewPlan(context.Background(), out, opts)
	if err != nil || len(again.Changes()) != 0 {
		t.Fatalf("seed %d: the second run: %v\n%s", seed, err, out)
	}
	// A unit left out is reported, and so is every unit whose hash was
	// declared, did not match, and still does not.
	for i, u := range c.units {
		skipped := !u.at.readable && !(u.at.path == "d" && u.hash != "") || u.hash == "wrong" && gotUnits[i].hash == units[i].hash || u.rvOtherSize() && gotUnits[i].size == units[i].size
		reported := false
		for _, d := range p.Diagnostics() {
			reported = reported || d.Code == diag.SyncUnitSkipped && strings.HasPrefix(d.Path, fmt.Sprintf("units[%d]", i))
		}
		if skipped != reported {
			t.Fatalf("seed %d: unit %d skipped %v, reported %v\n%s", seed, i, skipped, reported, src)
		}
	}
	tally["sync"]++

	ids := []string(nil)
	if r.IntN(2) == 0 {
		ids = []string{c.units[r.IntN(len(c.units))].id}
		if r.IntN(10) == 0 {
			ids = append(ids, "nobody")
		}
	}
	want, wantUpdated, ok := c.rvAccepted(ids, units, updated)
	ap, err := sync.NewAcceptance(context.Background(), []byte(src), sync.AcceptOptions{Root: root, Now: now, Units: ids, All: ids == nil})
	if err != nil {
		var e *sync.Error
		if ok || !errors.As(err, &e) || e.Code != diag.AcceptRefused || len(e.Diagnostics) == 0 {
			t.Fatalf("seed %d: accept %v: %v, and by the model %v\n%s", seed, ids, err, ok, src)
		}
		tally["refused"]++
		return
	}
	out, err = ap.Apply()
	if err != nil {
		if rvKnown(err) {
			tally["known"]++
			return
		}
		t.Fatalf("seed %d: accept %v: %v\n%s", seed, ids, err, src)
	}
	got, sameTotal, sameCount, gotUpdated := rvRead(t, string(out))
	if !ok || !slices.Equal(want, got) || wantUpdated != gotUpdated || total != sameTotal || count != sameCount {
		t.Fatalf("seed %d: after accept %v (model: %v)\n%v %q\nand by the model\n%v %q\n%s\n%s", seed, ids, ok, got, gotUpdated, want, wantUpdated, src, out)
	}
	tally["accepted"]++
}

// TestReviewModel compares sync and accept with the model.
func TestReviewModel(t *testing.T) {
	root := rvRoot(t)
	tally := map[string]int{}
	for seed := range uint64(2500) {
		rvRun(t, root, seed, tally)
	}
	t.Log(tally)
	for _, what := range []string{"sync", "accepted", "refused"} {
		if tally[what] < 300 {
			t.Errorf("%s: %d cases", what, tally[what])
		}
	}
}

// FuzzReviewModel does the same for seeds that the fuzzer chooses.
func FuzzReviewModel(f *testing.F) {
	root := rvRoot(f)
	for seed := range uint64(20) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed uint64) { rvRun(t, root, seed, map[string]int{}) })
}

// TestReviewModelGaps holds the inputs that tell the package from the
// planted defects no other test found. It passes.
func TestReviewModelGaps(t *testing.T) {
	root, _ := tree{"a.md": "a\n"}.build(t)
	// A marker with the value null is no marker, so a change sets one.
	out := apply(t, plan(t, root, head+unit("a", "a.md", hash("x\n")+"    x-dkcp-review: null\n"), sync.Options{}))
	if marker, _ := sync.Marker(&parse(t, out).Units.Value()[0]); marker != sync.ReviewChanged {
		t.Errorf("the marker is %q", marker)
	}
	// A plan is about the bytes it was made from, also one with no change.
	src := []byte(apply(t, plan(t, root, head+unit("a", "a.md", ""), sync.Options{})))
	p, err := sync.NewPlan(context.Background(), src, sync.Options{Root: root, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	want := string(src)
	clear(src)
	if got, err := p.Apply(); err != nil || string(got) != want {
		t.Errorf("the plan changed with the bytes of the caller: %v", err)
	}
}
