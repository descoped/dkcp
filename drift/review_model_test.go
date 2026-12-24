package drift_test

// An independent model of a check, written from the description of drift in
// docs/spec-findings.md (CL15) and SPEC §3.7, and not from the code of the
// package. A case is a tree and a manifest over it. The model says whether
// there is drift; the test also asks package sync, because "clean" has to
// mean that a sync has nothing to change.

import (
	"context"
	"fmt"
	"math/rand/v2"
	"path"
	"regexp"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/drift"
	"github.com/descoped/dkcp/scaffold"
	"github.com/descoped/dkcp/sync"
)

var rvTree = tree{
	"top.md": "top\n", "docs/a.md": "a\n", "docs/sub/b.md": "bb\n", "docs/pic.png": "p", "src/x.go": "x", "nested/knowledge.yaml": "x", "nested/README.md": "n",
	"vendor/openapi.yaml": "openapi: 3.0.0", "api/openapi.yaml": "openapi: 3.0.0",
}

// rvDocuments are the files of rvTree that the default patterns of a scan
// are documented to find.
var rvDocuments = []string{"top.md", "docs/a.md", "docs/sub/b.md", "api/openapi.yaml"}

// The fields that a sync wrote, in block or in flow style.
var (
	rvHashValue  = regexp.MustCompile(`[0-9a-f]{64}`)
	rvHashBlock  = regexp.MustCompile(`(?s)    content_hash:.*?value: "?[0-9a-f]{64}"?\}?\n`)
	rvHintsBlock = regexp.MustCompile(`(?s)    hints:.*?token_estimate_method: estimated\}?\n`)
)

type rvUnit struct {
	path      string
	broken    string // what makes a synced unit wrong again
	validated string
	policy    string
	depends   string
	marker    string
}

func rvPick[T any](r *rand.Rand, from ...T) T { return from[r.IntN(len(from))] }

func rvAge(day string) int { // days before 2026-12-24, for the days used here
	return map[string]int{"2026-12-24": 0, "2026-12-14": 10, "2026-12-13": 11, "2025-12-24": 365}[day]
}

func rvRun(t *testing.T, seed uint64, tally map[string]int) {
	r := rand.New(rand.NewPCG(seed, 13))
	root := rvTree.build(t)
	rootPolicy := rvPick(r, "", "", "{max_age_days: 10}", "{on_stale: warn}", "{max_age_days: ten}")
	composed := r.IntN(6) == 0
	n := 1 + r.IntN(5)
	var units []rvUnit
	covered := map[string]bool{}
	perfect := r.IntN(3) > 0 // most cases start from a manifest that names everything
	if perfect {
		n = len(rvDocuments)
	}
	for i := range n {
		u := rvUnit{validated: rvPick(r, "", "2026-12-24", "2026-12-14", "2026-12-13", "2025-12-24")}
		switch {
		case perfect:
			u.path = rvDocuments[i]
		default:
			u.path = rvPick(r, "top.md", "./top.md", "docs/", "docs/a.md", "docs/sub/", "src/x.go", "api/openapi.yaml", "gone.md", "docs/gone/", "docs/pic.png")
		}
		if r.IntN(6) == 0 {
			u.broken = rvPick(r, "hash", "no hash", "size", "no hints")
		}
		if r.IntN(8) == 0 {
			u.policy = rvPick(r, "{max_age_days: 400}", "{max_age_days: 0}", "{}", "{on_stale: block}")
		}
		if r.IntN(10) == 0 {
			u.depends = rvPick(r, "u0", "gone")
		}
		if r.IntN(10) == 0 {
			u.marker = rvPick(r, "scaffold", "changed")
		}
		units = append(units, u)
	}
	src := head
	if rootPolicy != "" {
		src += "freshness_policy: " + rootPolicy + "\n"
	}
	if composed {
		src += "composition: {includes: [{source: part/knowledge.yaml}]}\n"
	}
	src += "units:\n"
	for i, u := range units {
		src += fmt.Sprintf("  - id: u%d\n    path: %s\n    intent: \"What?\"\n    scope: global\n    audience: [agent]\n", i, u.path)
		for _, f := range [][2]string{{"validated", u.validated}, {"freshness_policy", u.policy}, {sync.ReviewField, u.marker}} {
			if f[1] != "" {
				src += "    " + f[0] + ": " + f[1] + "\n"
			}
		}
		if u.depends != "" {
			src += "    depends_on: [" + u.depends + "]\n"
		}
	}
	src = synced(t, root, src)
	sections := strings.Split(src, "  - id: ")
	drifted, marked := false, false
	for i, u := range units {
		text := sections[i+1]
		missing := strings.Contains(u.path, "gone")
		if u.broken != "" && !missing {
			switch u.broken {
			case "hash":
				text = rvHashValue.ReplaceAllString(text, strings.Repeat("f", 64))
			case "no hash":
				text = rvHashBlock.ReplaceAllString(text, "")
			case "size":
				text = strings.Replace(text, "size_bytes: ", "size_bytes: 9", 1)
			case "no hints":
				text = rvHintsBlock.ReplaceAllString(text, "")
			}
			sections[i+1] = text
			drifted = true
		}
		drifted = drifted || missing || u.depends == "gone" && !composed
		marked = marked || u.marker != "" || u.depends == "gone" && !composed // an include may supply it
		marked = marked || covered[path.Clean(u.path)]                        // two units for one file (F7)
		covered[path.Clean(u.path)] = true

		policy := rootPolicy
		if u.policy != "" {
			policy = u.policy
		}
		most := -1
		switch {
		case strings.Contains(policy, "ten"):
			most = 0 // a limit that cannot be read is the strictest one
		case strings.Contains(policy, "max_age_days"):
			fmt.Sscanf(policy[strings.Index(policy, ": ")+2:], "%d", &most)
		}
		if most >= 0 && u.validated != "" && rvAge(u.validated) > most {
			drifted = true
		}
	}
	for _, file := range rvDocuments {
		at := file
		for at != "." && !covered[at] {
			at = path.Dir(at)
		}
		drifted = drifted || at == "."
	}
	src = strings.Join(sections, "  - id: ")

	report, err := drift.Check(context.Background(), []byte(src), drift.Options{Root: root, Now: now})
	if err != nil {
		t.Fatalf("seed %d: %v\n%s", seed, err, src)
	}
	if !report.Complete || report.Drifted(false) != drifted || report.Drifted(true) != (drifted || marked) {
		t.Fatalf("seed %d: drifted %v, strict %v, complete %v; by the model %v and %v\n%s\n%s", seed, report.Drifted(false), report.Drifted(true), report.Complete, drifted, drifted || marked, found(report), src)
	}
	plan, err := sync.NewPlan(context.Background(), []byte(src), sync.Options{Root: root, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Changes()) > 0 && !report.Drifted(false) {
		t.Fatalf("seed %d: a sync has %d changes, and the check is clean\n%s", seed, len(plan.Changes()), src)
	}
	for _, d := range report.Diagnostics {
		if d.Code == diag.UnlistedFile && (strings.HasPrefix(d.Source, "nested/") || strings.HasPrefix(d.Source, "vendor/") || covered[d.Source]) {
			t.Fatalf("seed %d: %s is reported as not listed", seed, d.Source)
		}
	}
	if drifted {
		tally["drift"]++
	} else {
		tally["clean"]++
	}
}

// TestReviewModel compares a check with the model.
func TestReviewModel(t *testing.T) {
	tally := map[string]int{}
	for seed := range uint64(800) {
		rvRun(t, seed, tally)
	}
	t.Log(tally)
	if tally["clean"] < 100 || tally["drift"] < 100 {
		t.Error("the cases are one-sided")
	}
}

// FuzzReviewModel does the same for seeds that the fuzzer chooses.
func FuzzReviewModel(f *testing.F) {
	for seed := range uint64(20) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed uint64) { rvRun(t, seed, map[string]int{}) })
}

// TestReviewModelGaps holds the inputs that tell the package from the
// planted defects no other test found. It passes.
func TestReviewModelGaps(t *testing.T) {
	root := tree{"a.md": "a\n", "sub/m.yaml": "", "sub/b.md": "b\n"}.build(t)
	base := synced(t, root, head+units+unit("a", "a.md", "")+unit("b", "sub/b.md", ""))
	with := func(old, new string) string {
		t.Helper()
		if !strings.Contains(base, old) {
			t.Fatalf("no %q in\n%s", old, base)
		}
		return strings.Replace(base, old, new, 1)
	}
	stale := func(days int) string {
		return head + "freshness_policy: {max_age_days: " + fmt.Sprint(days) + "}\n" + strings.TrimPrefix(base, head)
	}
	for _, c := range []struct {
		name, src string
		code      diag.Code
		drift     bool
	}{
		{"nothing", base, "", false},
		{"a unit that cannot be edited", with("size_bytes: 2", "size_bytes: &n 3"), diag.SyncNotEditable, true},
		{"an unknown marker over other content", head + units + unit("a", "a.md", hash("x\n")+"    x-dkcp-review: odd\n"), diag.SyncReviewMarkerUnknown, true},
		{"a relationship to no unit", base + "relationships:\n  - {from: a, to: nobody, type: context}\n", diag.DanglingRelationship, true},
		{"a summary that is no unit", with("size_bytes: 2", "summary_unit: nobody, size_bytes: 2"), diag.DanglingReference, true},
		{"validated on the last day", stale(23), "", false},
		{"validated a day too long ago", stale(22), diag.UnitStale, true},
		{"validated is no date", strings.Replace(stale(23), `"2026-12-01"`, `"soon"`, 1), diag.UnitStale, true},
	} {
		r := check(t, root, c.src, drift.Options{})
		if c.code != "" && !diag.Has(errorsOf(r), c.code) || r.Drifted(false) != c.drift {
			t.Errorf("%s: drift %v\n%s", c.name, r.Drifted(false), found(r))
		}
	}

	// The manifest itself is no unlisted file, by any name and in any directory.
	scan := scaffold.ScanOptions{Include: []string{"*.yaml", "*.md"}}
	r, err := drift.Check(context.Background(), []byte(head+units+unit("b", "b.md", "")),
		drift.Options{Root: root, ManifestPath: "sub/m.yaml", Now: now, Scan: scan})
	if err != nil {
		t.Fatal(err)
	}
	if rvHas(r.Diagnostics, diag.UnlistedFile) {
		t.Errorf("the manifest is reported as unlisted\n%s", found(r))
	}
}

func errorsOf(r *drift.Report) []diag.Diagnostic {
	var out []diag.Diagnostic
	for _, d := range r.Diagnostics {
		if d.Severity == diag.SeverityError {
			out = append(out, d)
		}
	}
	return out
}
