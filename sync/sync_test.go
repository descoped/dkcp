package sync_test

import (
	"context"
	"errors"
	"flag"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/sync"
	"github.com/descoped/dkcp/validate"
	"github.com/descoped/dkcp/yamledit"
)

var update = flag.Bool("update", false, "rewrite the golden files")

const allFields = "content_hash hints.size_bytes hints.token_estimate hints.token_estimate_method"

// Rule: the exact bytes of a sync, for a manifest with comments, both
// quoting styles, block and flow units, and every outcome a unit can have.
// Each directory under testdata/golden is a tree; want.yaml is the result
// and want.txt the plan.
func TestGolden(t *testing.T) {
	dirs, err := filepath.Glob("testdata/golden/*")
	if err != nil || len(dirs) < 3 {
		t.Fatalf("golden cases: %v, %v", dirs, err)
	}
	for _, dir := range dirs {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			root, err := os.OpenRoot(filepath.Join(dir, "tree"))
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			src, err := root.ReadFile("knowledge.yaml")
			if err != nil {
				t.Fatal(err)
			}
			opts := sync.Options{}
			if strings.HasSuffix(dir, "-existing") {
				opts.Hashes = sync.HashExisting
			}
			p := plan(t, root, string(src), opts)
			var text strings.Builder
			text.WriteString(lines(p.Changes()))
			for _, d := range p.Diagnostics() {
				text.WriteString(d.String() + "\n")
			}
			golden(t, filepath.Join(dir, "want.yaml"), apply(t, p))
			golden(t, filepath.Join(dir, "want.txt"), text.String())
		})
	}
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	if *update {
		if err := os.WriteFile(name, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("%v (run the test with -update to create it)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs:\n%s", name, got)
	}
}

// Rule: policy "all" gives every local unit a hash; policy "existing" only
// refreshes those declared. Both compute the hints.
func TestHashPolicy(t *testing.T) {
	src := head + unit("a", "a.md", "") + unit("b", "b.md", hash("old\n")) + unit("c", "c.md", hash("c\n"))
	root, _ := tree{"a.md": "a\n", "b.md": "b\n", "c.md": "c\n"}.build(t)
	hints := "hints.size_bytes hints.token_estimate hints.token_estimate_method"
	for _, tt := range []struct {
		policy sync.HashPolicy
		a      string
	}{{sync.HashAll, allFields}, {sync.HashExisting, hints}} {
		p := plan(t, root, src, sync.Options{Hashes: tt.policy})
		if got := fieldsOf(p.Changes(), "a"); got != tt.a {
			t.Errorf("policy %d, undeclared: %s", tt.policy, got)
		}
		if got := fieldsOf(p.Changes(), "b"); got != allFields+" x-dkcp-review" {
			t.Errorf("policy %d, mismatch: %s", tt.policy, got)
		}
		if got := fieldsOf(p.Changes(), "c"); got != hints {
			t.Errorf("policy %d, verified: %s", tt.policy, got)
		}
	}
}

// Rule: a refresh keeps the declared algorithm, a new hash is SHA-256, and
// the digest is the one package integrity computes.
func TestHashAlgorithm(t *testing.T) {
	old := "    content_hash: {algorithm: sha512, value: \"" + strings.Repeat("ab", 64) + "\"}\n"
	src := head + unit("a", "a.md", old) + unit("b", "a.md", "")
	root, _ := tree{"a.md": "a\n"}.build(t)
	m := parse(t, apply(t, plan(t, root, src, sync.Options{})))
	for i, algorithm := range []integrity.Algorithm{integrity.SHA512, integrity.SHA256} {
		want, err := integrity.Sum(algorithm, []byte("a\n"))
		if err != nil {
			t.Fatal(err)
		}
		got := m.Units.Value()[i].ContentHash.Value()
		if got.Algorithm.Value() != string(algorithm) || got.Value.Value() != want.Value {
			t.Errorf("unit %d has %s:%s, want %s", i, got.Algorithm.Value(), got.Value.Value(), want)
		}
	}
}

// Rule: a declared hash in upper-case hex that matches is not rewritten.
func TestUpperCaseHashIsLeft(t *testing.T) {
	src := head + unit("a", "a.md", strings.Replace(hash("a\n"), sum("a\n"), strings.ToUpper(sum("a\n")), 1))
	root, _ := tree{"a.md": "a\n"}.build(t)
	if got := fieldsOf(plan(t, root, src, sync.Options{}).Changes(), "a"); strings.Contains(got, "hash") || strings.Contains(got, "review") {
		t.Errorf("changes: %s", got)
	}
}

// Rule: size_bytes is the size of a file, and for a directory the sum of
// the sizes of the files its digest covers: every regular file, no link.
func TestSizeBytes(t *testing.T) {
	src := head + unit("f", "f.md", "") + unit("d", "d/", "") + unit("e", "e/", "") + unit("z", "z.md", "")
	root, _ := tree{"f.md": "12345", "d/a.md": "123", "d/x/b.md": "4567", "d/link.md": "-> ../f.md", "e/": "", "z.md": ""}.build(t)
	p := plan(t, root, src, sync.Options{})
	want := map[string][2]string{"f": {"5", "2"}, "d": {"7", "2"}, "e": {"0", "0"}, "z": {"0", "0"}}
	for _, c := range p.Changes() {
		switch c.Field {
		case "hints.size_bytes":
			if c.New != want[c.Unit][0] {
				t.Errorf("%s: size %s", c.Unit, c.New)
			}
		case "hints.token_estimate":
			if c.New != want[c.Unit][1] {
				t.Errorf("%s: estimate %s", c.Unit, c.New)
			}
		}
	}
	if n := len(p.Changes()); n != 4*4+3 {
		t.Errorf("%d changes", n)
	}
}

// Rule: the estimate is the bytes divided by four, rounded up, and an
// estimate with another method is reported and never overwritten.
func TestTokenEstimate(t *testing.T) {
	estimate, method := "hints.token_estimate", "hints.token_estimate_method"
	for _, tt := range []struct {
		name, content, hints string
		fields               string
		new                  string
		codes                string
	}{
		{"absent", "12345678", "", "hints.size_bytes " + estimate + " " + method, "2", ""},
		{"round up", "123456789", "size_bytes: 9", estimate + " " + method, "3", ""},
		{"one byte", "1", "size_bytes: 1", estimate + " " + method, "1", ""},
		{"estimated and right", "1234", "size_bytes: 4, token_estimate: 1, token_estimate_method: estimated", "", "", ""},
		{"estimated and stale", "1234", "size_bytes: 4, token_estimate: 9, token_estimate_method: estimated", estimate, "1", ""},
		{"default method", "1234", "size_bytes: 4, token_estimate: 9", estimate + " " + method, "1", ""},
		{"not a number", "1234", "size_bytes: 4, token_estimate: about 9, token_estimate_method: estimated", estimate, "1", ""},
		{"measured", "1234", "size_bytes: 4, token_estimate: 9, token_estimate_method: measured", "", "", "sync_estimate_kept:a"},
		{"measured, content changed", "1234", "size_bytes: 5, token_estimate: 9, token_estimate_method: measured", "hints.size_bytes", "", "sync_estimate_stale:a"},
		{"another method", "1234", "size_bytes: 4, token_estimate: 9, token_estimate_method: cl100k", "", "", "sync_estimate_kept:a"},
		{"method of the wrong type", "1234", "size_bytes: 4, token_estimate: 9, token_estimate_method: [x]", "", "", "sync_estimate_kept:a"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			extra := hash(tt.content)
			if tt.hints != "" {
				extra += "    hints: {" + tt.hints + "}\n"
			}
			root, _ := tree{"a.md": tt.content}.build(t)
			p := plan(t, root, head+unit("a", "a.md", extra), sync.Options{})
			if got := fieldsOf(p.Changes(), "a"); got != tt.fields {
				t.Errorf("fields %q, want %q", got, tt.fields)
			}
			for _, c := range p.Changes() {
				if c.Index == 0 && c.Field == estimate && c.New != tt.new {
					t.Errorf("estimate %s, want %s", c.New, tt.new)
				}
			}
			if got := codes(p.Diagnostics()); got != tt.codes {
				t.Errorf("diagnostics %q, want %q", got, tt.codes)
			}
			apply(t, p)
		})
	}
}

// Rule: a measured estimate of changed content stays reported as stale after
// the run that refreshed the hash, for as long as the marker is there.
func TestStaleEstimateStaysReported(t *testing.T) {
	root, _ := tree{"a.md": "1234"}.build(t)
	src := head + unit("a", "a.md", hash("old")+"    hints: {token_estimate: 9, token_estimate_method: measured}\n")
	for range 2 {
		p := plan(t, root, src, sync.Options{})
		if got := codes(p.Diagnostics()); got != "sync_estimate_stale:a" {
			t.Errorf("diagnostics: %s", got)
		}
		src = apply(t, p)
	}
}

// Rule: validated is never written, whatever changed.
func TestValidatedIsNeverWritten(t *testing.T) {
	old := parse(t, head+unit("a", "a.md", hash("old\n"))+unit("b", "b.md", ""))
	root, _ := tree{"a.md": "a\n", "b.md": "b\n"}.build(t)
	p := plan(t, root, string(old.Document().Bytes()), sync.Options{})
	for _, c := range p.Changes() {
		if strings.Contains(c.Field, "validated") {
			t.Errorf("%+v", c)
		}
	}
	for i, u := range parse(t, apply(t, p)).Units.Value() {
		if got := u.Validated.Value(); got != old.Units.Value()[i].Validated.Value() {
			t.Errorf("unit %d: validated is %s", i, got)
		}
	}
	bare := strings.ReplaceAll(head+unit("a", "a.md", ""), "    validated: \"2026-01-01\"\n", "")
	if out := apply(t, plan(t, root, bare, sync.Options{})); strings.Contains(out, "validated") {
		t.Errorf("validated was added:\n%s", out)
	}
}

// Rule: a declared hash that did not match sets the marker; a marker that is
// there stays, and nothing else sets one. With a marker that dkcp does not
// know, the unit is left as it is: the mismatch is what shows the change.
func TestReviewMarker(t *testing.T) {
	for _, tt := range []struct {
		name, extra string
		want        string // the marker after the run
		codes       string
	}{
		{"no hash declared", "", "", ""},
		{"hash matches", hash("a\n"), "", ""},
		{"hash does not match", hash("old\n"), "changed", ""},
		{"hash of the wrong length", "    content_hash: {algorithm: sha256, value: \"abcd\"}\n", "changed", ""},
		{"null marker", hash("old\n") + "    x-dkcp-review:\n", "changed", ""},
		{"scaffold", hash("old\n") + "    x-dkcp-review: scaffold\n", "scaffold", ""},
		{"draft", hash("old\n") + "    x-dkcp-review: draft\n", "draft", ""},
		{"changed", hash("old\n") + "    x-dkcp-review: changed\n", "changed", ""},
		{"never cleared", hash("a\n") + "    x-dkcp-review: changed\n", "changed", ""},
		{"never cleared when a hash is added", "    x-dkcp-review: draft\n", "draft", ""},
		{"unknown value", hash("old\n") + "    x-dkcp-review: later\n", "later", "sync_total_not_computed: sync_review_marker_unknown:a sync_unit_skipped:a"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root, _ := tree{"a.md": "a\n"}.build(t)
			p := plan(t, root, head+unit("a", "a.md", tt.extra), sync.Options{})
			u := parse(t, apply(t, p)).Units.Value()[0]
			got := ""
			if n := u.Extra[sync.ReviewField]; n != nil {
				got = n.Text
			}
			if got != tt.want {
				t.Errorf("marker %q, want %q", got, tt.want)
			}
			wantHash := sum("a\n")
			if tt.want == "later" {
				wantHash = sum("old\n")
			}
			if got := u.ContentHash.Value().Value.Value(); got != wantHash {
				t.Errorf("hash %s, want %s", got, wantHash)
			}
			if got := codes(p.Diagnostics()); got != tt.codes {
				t.Errorf("diagnostics %q, want %q", got, tt.codes)
			}
		})
	}
}

// Rule: the root sums follow the units as they are after the run.
func TestRootSums(t *testing.T) {
	measured := "    hints: {size_bytes: 4, token_estimate: 100, token_estimate_method: measured}\n"
	huge := "    hints: {size_bytes: 4, token_estimate: " + strconv.Itoa(math.MaxInt64) + ", token_estimate_method: measured}\n"
	for _, tt := range []struct {
		name, units string
		total       int64 // -1: absent
		count       int64
		code        diag.Code
	}{
		{"computed and measured", unit("a", "a.md", "") + unit("b", "b.md", measured), 101, 2, ""},
		{"a unit without an estimate", unit("a", "a.md", "") + unit("b", "gone.md", ""), 1, 2, diag.SyncTotalIncomplete},
		{"a missing file keeps its estimate", unit("a", "a.md", "") + unit("b", "gone.md", "    hints: {token_estimate: 7}\n"), 8, 2, ""},
		{"no estimate at all", unit("a", "gone.md", ""), -1, 1, diag.SyncTotalNotComputed},
		{"a negative estimate counts as none", unit("a", "a.md", "") + unit("b", "gone.md", "    hints: {token_estimate: -7}\n"), 1, 2, diag.SyncTotalIncomplete},
		{"out of range", unit("a", "a.md", huge) + unit("b", "b.md", huge), -1, 2, diag.SyncTotalNotComputed},
		{"a repeated id is not a unit", unit("a", "a.md", "") + unit("a", "b.md", ""), 1, 1, ""},
		{"two units with one file", unit("a", "a.md", "") + unit("b", "a.md", ""), 2, 2, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root, _ := tree{"a.md": "1234", "b.md": "5678"}.build(t)
			p := plan(t, root, head+tt.units, sync.Options{})
			hints := parse(t, apply(t, p)).Hints.Value()
			if got := hints.TotalTokenEstimate.Or(-1); got != tt.total {
				t.Errorf("total %d, want %d", got, tt.total)
			}
			if got := hints.UnitCount.Value(); got != tt.count {
				t.Errorf("count %d, want %d", got, tt.count)
			}
			if tt.code != "" && !diag.Has(p.Diagnostics(), tt.code) {
				t.Errorf("no %s: %s", tt.code, codes(p.Diagnostics()))
			}
		})
	}
}

// Rule: updated is the UTC date of the clock, and changes only when
// something else does.
func TestUpdated(t *testing.T) {
	src := head + unit("a", "a.md", "")
	root, _ := tree{"a.md": "a\n"}.build(t)
	// Eleven in the evening in New York is the next day in UTC.
	late := time.Date(2026, 12, 23, 23, 0, 0, 0, time.FixedZone("EST", -5*3600))
	first := apply(t, plan(t, root, src, sync.Options{Now: late}))
	if got := parse(t, first).Updated.Value(); got != "2026-12-24" {
		t.Errorf("updated is %s", got)
	}
	if p := plan(t, root, first, sync.Options{Now: now.AddDate(1, 0, 0)}); len(p.Changes()) != 0 {
		t.Errorf("a later clock alone changes the manifest:\n%s", lines(p.Changes()))
	}
	without := strings.Replace(src, "updated: \"2026-01-01\"\n", "", 1)
	if got := parse(t, apply(t, plan(t, root, without, sync.Options{}))).Updated.Value(); got != "2026-12-24" {
		t.Errorf("updated was not added: %q", got)
	}
}

// Rule: the clock is a parameter, and one that was not set is refused.
func TestClock(t *testing.T) {
	root, _ := tree{"a.md": "a\n"}.build(t)
	for _, clock := range []time.Time{{}, time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)} {
		_, err := sync.NewPlan(context.Background(), []byte(head+unit("a", "a.md", "")), sync.Options{Root: root, Now: clock})
		if codeOf(err) != diag.SyncClockInvalid {
			t.Errorf("clock %v: %v", clock, err)
		}
	}
}

func codeOf(err error) diag.Code {
	var e *sync.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// Rule: comments, order, quoting and line endings stay, and a second run
// has nothing to change.
func TestMinimalChange(t *testing.T) {
	base := "# top\nkcp_version: '0.34'\nproject: p # name\nupdated: '2026-01-01'\nunits:\n\n  # -- first --\n" +
		unit("a", "a.md", hash("old\n")+"    # the end of a\n") + "\n  # -- second --\n" + unit("b", "b.md", "") + "\n# tail\nlanguage: en\n"
	for _, tt := range []struct{ name, src string }{
		{"lf", base},
		{"crlf", strings.ReplaceAll(base, "\n", "\r\n")},
		{"no final line break", strings.TrimSuffix(base, "\n")},
		{"yaml directive", "%YAML 1.2\n---\n" + base},
		{"flow units", head + "  - {id: a, path: a.md, intent: i, scope: global, audience: [agent]} # one\n" +
			"  - {id: b, path: b.md, intent: i, scope: global, audience: [agent], hints: {}}\n"},
		{"empty and null hints", head + unit("a", "a.md", "    hints:\n") + unit("b", "b.md", "    hints: {}\n") + "hints:\n"},
		{"json", `{"project": "p", "kcp_version": "0.34", "units": [{"id": "a", "path": "a.md", "intent": "i", "scope": "global", "audience": ["agent"]}]}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root, _ := tree{"a.md": "a\n", "b.md": "b\n"}.build(t)
			p := plan(t, root, tt.src, sync.Options{})
			out := apply(t, p)
			if again := plan(t, root, out, sync.Options{Now: now.AddDate(0, 0, 1)}); len(again.Changes()) != 0 {
				t.Errorf("the second run changes:\n%s", lines(again.Changes()))
			} else if got := apply(t, again); got != out {
				t.Error("the second run returns other bytes")
			}
			// Every line of the original is there, in order, except those
			// that hold a changed value.
			rest := strings.Split(out, "\n")
			for _, line := range strings.Split(tt.src, "\n") {
				if strings.Contains(line, "updated:") || strings.Contains(line, "value:") || strings.Contains(line, "hints:") || strings.Contains(line, "{") {
					continue
				}
				at := -1
				for i := range rest {
					if strings.TrimSuffix(rest[i], "\r") == strings.TrimSuffix(line, "\r") {
						at = i
						break
					}
				}
				if at < 0 {
					t.Fatalf("the line %q is gone or out of order:\n%s", line, out)
				}
				rest = rest[at+1:]
			}
			if crlf := strings.Count(tt.src, "\r\n"); crlf > 0 && strings.Count(out, "\n") != strings.Count(out, "\r\n") {
				t.Error("a line ending changed")
			}
			if strings.HasSuffix(tt.src, "\n") != strings.HasSuffix(out, "\n") {
				t.Error("the end of the file changed")
			}
		})
	}
}

// Rule: a %YAML 1.2 directive, which the YAML library refuses, is read and
// comes back as it was written.
func TestYAMLDirective(t *testing.T) {
	root, _ := tree{"a.md": "a\n"}.build(t)
	out := apply(t, plan(t, root, "# c\n%YAML 1.2\n---\n"+head+unit("a", "a.md", ""), sync.Options{}))
	if !strings.HasPrefix(out, "# c\n%YAML 1.2\n---\nkcp_version") {
		t.Errorf("the directive changed: %q", out[:40])
	}
}

// Rule: planning writes nothing and changes nothing; the plan holds its own
// copy of the manifest and returns new bytes when it is applied.
func TestPlanThenApply(t *testing.T) {
	src := head + unit("a", "a.md", "")
	root, dir := tree{"a.md": "a\n", "knowledge.yaml": src}.build(t)
	given := []byte(src)
	p, err := sync.NewPlan(context.Background(), given, sync.Options{Root: root, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if string(given) != src {
		t.Error("NewPlan changed the bytes it was given")
	}
	clear(given)
	p.Changes()[0].New = "x"
	want := "a content_hash \"\" -> \"sha256:" + sum("a\n") + "\" (absent)\n" +
		"a hints.size_bytes \"\" -> \"2\" (absent)\n" +
		"a hints.token_estimate \"\" -> \"1\" (absent)\n" +
		"a hints.token_estimate_method \"\" -> \"estimated\" (absent)\n" +
		"root hints.total_token_estimate \"\" -> \"1\" (absent)\n" +
		"root hints.unit_count \"\" -> \"1\" (absent)\n" +
		"root updated \"2026-01-01\" -> \"2026-12-24\" (manifest_changed)\n"
	if got := lines(p.Changes()); got != want {
		t.Errorf("the plan is\n%swant\n%s", got, want)
	}
	first, second := apply(t, p), apply(t, p)
	if first != second || first == src {
		t.Error("two applications differ, or nothing was applied")
	}
	if disk, err := os.ReadFile(filepath.Join(dir, "knowledge.yaml")); err != nil || string(disk) != src {
		t.Errorf("the file on disk changed: %v", err)
	}
}

// Rule: a unit whose file cannot be used gets no computed field, keeps the
// values it has and is reported; the other units are synced.
func TestRefusedUnits(t *testing.T) {
	stale := hash("old\n") + "    hints: {size_bytes: 1, token_estimate: 2}\n"
	for _, tt := range []struct {
		name, path, extra string
		files             tree
		codes             string
	}{
		{"missing", "gone.md", stale, nil, "path_not_found:x content_hash_not_verified:x"},
		{"link out of the root", "out.md", stale, tree{"out.md": "-> ../outside.md"}, "path_symlink_escapes_root:x content_hash_not_verified:x"},
		{"directory link out of the root", "out/a.md", "", tree{"out": "-> ../"}, "path_symlink_escapes_root:x"},
		{"ambiguous", "sub/link/../f.md", "", tree{"sub/link": "-> ../d", "d/x.md": "x", "sub/f.md": "f", "f.md": "g"}, "path_ambiguous:x"},
		{"another letter case", "Docs/A.md", "", tree{"docs/A.md": "a"}, "path_case_mismatch:x"},
		{"not a portable name", "aux.md", "", nil, "path_not_portable:x"},
		{"a directory that is not declared as one", "docs", "", tree{"docs/a.md": "a"}, "path_is_directory:x"},
		{"the manifest itself", "knowledge.yaml", "", nil, ""},
		{"the manifest's directory", ".", stale, nil, "hash_covers_manifest:x"},
		{"version control metadata", "repo/", "", tree{"repo/.git/HEAD": "x", "repo/a.md": "a"}, ""},
		{"hints that are not a mapping", "ok.md", "    hints: many\n", nil, "sync_not_editable:x"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := head + unit("x", tt.path, tt.extra) + unit("ok", "ok.md", "")
			files := tree{"ok.md": "ok\n", "knowledge.yaml": src}
			for name, content := range tt.files {
				files[name] = content
			}
			root, _ := files.build(t)
			p := plan(t, root, src, sync.Options{})
			if got := fieldsOf(p.Changes(), "x"); got != "" {
				t.Errorf("the refused unit gets %s", got)
			}
			if got := fieldsOf(p.Changes(), "ok"); got != allFields {
				t.Errorf("the other unit gets %q", got)
			}
			got := " " + codes(p.Diagnostics()) + " "
			for _, want := range append(strings.Fields(tt.codes), "sync_unit_skipped:x") {
				if !strings.Contains(got, " "+want+" ") {
					t.Errorf("no %s among %s", want, got)
				}
			}
			if strings.Contains(got, "sync_unit_skipped:ok") {
				t.Errorf("the other unit is reported: %s", got)
			}
			if out := apply(t, p); !strings.Contains(out, unit("x", tt.path, tt.extra)) {
				t.Errorf("the refused unit changed:\n%s", out)
			}
		})
	}
}

// Rule: a declared hash of a directory with version control metadata is the
// author's decision; it is refreshed, with the validator's warning.
func TestDeclaredHashOverVCSMetadata(t *testing.T) {
	src := head + unit("x", "repo/", hash("old\n"))
	root, _ := tree{"repo/.git/HEAD": "x", "repo/a.md": "a"}.build(t)
	p := plan(t, root, src, sync.Options{})
	if got := fieldsOf(p.Changes(), "x"); got != allFields+" x-dkcp-review" {
		t.Errorf("changes: %s", got)
	}
	if got := codes(p.Diagnostics()); got != "hash_covers_vcs_metadata:x" {
		t.Errorf("diagnostics: %s", got)
	}
}

// Rule: a link that stays inside the directory is followed, as the validator
// follows it, and reported.
func TestLinkInsideIsFollowed(t *testing.T) {
	root, _ := tree{"a.md": "a\n", "l.md": "-> a.md"}.build(t)
	p := plan(t, root, head+unit("l", "l.md", ""), sync.Options{})
	if got := fieldsOf(p.Changes(), "l"); got != allFields {
		t.Errorf("changes: %s", got)
	}
	if got := codes(p.Diagnostics()); got != "path_symlink:l" {
		t.Errorf("diagnostics: %s", got)
	}
}

// Rule: a manifest the validator refuses is not synced at all.
func TestInvalidManifestIsNotSynced(t *testing.T) {
	root, _ := tree{"a.md": "a\n"}.build(t)
	for _, tt := range []struct {
		name, src string
		code      diag.Code
	}{
		{"not YAML", "a: [", diag.InvalidYAML},
		{"no units", "kcp_version: \"0.34\"\nproject: p\n", ""},
		{"a unit that is not a mapping", head + "  - text\n" + unit("a", "a.md", ""), ""},
		{"a URL as path", head + unit("a", "a.md", "") + unit("b", "https://example.com/b.md", ""), diag.PathHasScheme},
		{"a path out of the directory", head + unit("a", "a.md", "") + unit("b", "../b.md", ""), diag.PathEscapesRoot},
		{"an absolute path", head + unit("a", "a.md", "") + unit("b", "/etc/hosts", ""), diag.PathAbsolute},
		{"a hash with another algorithm", head + unit("a", "a.md", "    content_hash: {algorithm: md5, value: \"ab\"}\n"), diag.ContentHashAlgorithm},
		{"a repeated key", head + unit("a", "a.md", "    path: b.md\n"), diag.DuplicateKey},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p, err := sync.NewPlan(context.Background(), []byte(tt.src), sync.Options{Root: root, Now: now})
			if p != nil || codeOf(err) != diag.SyncManifestInvalid {
				t.Fatalf("plan %v, error %v", p, err)
			}
			var e *sync.Error
			errors.As(err, &e)
			if !diag.HasErrors(e.Diagnostics) || tt.code != "" && !diag.Has(e.Diagnostics, tt.code) {
				t.Errorf("the error does not say why: %v", e.Diagnostics)
			}
		})
	}
}

// Rule: a root that cannot be used ends the run; it does not give an empty
// plan.
func TestUnusableRoot(t *testing.T) {
	root, _ := tree{"a.md": "a\n"}.build(t)
	for _, opts := range []sync.Options{{Now: now}, {Now: now, Root: root, ManifestPath: "../knowledge.yaml"}} {
		if _, err := sync.NewPlan(context.Background(), []byte(head+unit("a", "a.md", "")), opts); codeOf(err) != diag.RootUnusable {
			t.Errorf("%v", err)
		}
	}
}

// Rule: a manifest that only includes others is synced too. It gets no field
// it does not have, and a count it declares is made true.
func TestNoUnitsOfItsOwn(t *testing.T) {
	const only = "kcp_version: \"0.34\"\nproject: p\ncomposition:\n  includes:\n    - source: base.yaml\n"
	for _, tt := range []struct{ name, extra, codes, changes string }{
		{"no units field", "", "sync_composition_not_synced:", ""},
		{"an empty list", "units: []\n", "sync_composition_not_synced:", ""},
		{"declared sums", "hints: {total_token_estimate: 5, unit_count: 5}\n",
			"sync_composition_not_synced: sync_total_not_computed:", "hints.unit_count updated"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root, _ := tree{"base.yaml": "x"}.build(t)
			p := plan(t, root, only+tt.extra, sync.Options{})
			var fields []string
			for _, c := range p.Changes() {
				fields = append(fields, c.Field)
			}
			if got := strings.Join(fields, " "); got != tt.changes {
				t.Errorf("changes %q, want %q", got, tt.changes)
			}
			if got := codes(p.Diagnostics()); got != tt.codes {
				t.Errorf("diagnostics %q, want %q", got, tt.codes)
			}
			apply(t, p)
		})
	}
}

// Rule: with a composition block only the units the manifest declares
// itself are synced and counted, and the run says so.
func TestComposition(t *testing.T) {
	src := head + unit("own", "a.md", "") +
		"composition:\n  includes:\n    - source: ./base/knowledge.yaml\n      as: base\n  overrides:\n    - id: base:x\n      content_hash: {algorithm: sha256, value: \"" + sum("old\n") + "\"}\n"
	root, _ := tree{"a.md": "a\n", "base/knowledge.yaml": head + unit("x", "x.md", ""), "base/x.md": "x\n"}.build(t)
	p := plan(t, root, src, sync.Options{})
	for _, c := range p.Changes() {
		if c.Index > 0 || c.Index == 0 && c.Unit != "own" {
			t.Errorf("%+v", c)
		}
	}
	out := apply(t, p)
	if !strings.Contains(out, sum("old\n")) || parse(t, out).Hints.Value().UnitCount.Value() != 1 {
		t.Errorf("the override or the count is wrong:\n%s", out)
	}
	if got := codes(p.Diagnostics()); got != "sync_composition_not_synced:" {
		t.Errorf("diagnostics: %s", got)
	}
}

// Rule: a unit a limit skipped keeps its fields and is reported, and is never
// given a partial value. The limits are the validator's.
func TestLimits(t *testing.T) {
	stale := hash("old\n") + "    hints: {size_bytes: 1, token_estimate: 2}\n"
	src := head + unit("a", "a.md", stale) + unit("b", "d/", stale) + unit("c", "c.md", stale)
	files := tree{"a.md": "12345678", "d/1.md": "12345678", "d/2.md": "12345678", "c.md": "12345678"}
	for _, tt := range []struct {
		name    string
		limits  validate.FileLimits
		skipped string
	}{
		{"none", validate.FileLimits{}, ""},
		{"bytes of the run", validate.FileLimits{MaxHashBytes: 20}, "b c"},
		{"bytes of one file", validate.FileLimits{Hasher: integrity.Hasher{MaxFileSize: 4}}, "a b c"},
		{"bytes of one directory", validate.FileLimits{Hasher: integrity.Hasher{MaxTotalSize: 10}}, "b"},
		{"entries of one directory", validate.FileLimits{Hasher: integrity.Hasher{MaxEntries: 1}}, "b"},
		{"entries", validate.FileLimits{MaxEntries: 1}, "b c"},
		{"directory entries", validate.FileLimits{MaxDirEntries: 1}, "a b c"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root, _ := files.build(t)
			p := plan(t, root, src, sync.Options{Files: tt.limits})
			out := apply(t, p)
			var skipped []string
			for _, d := range p.Diagnostics() {
				if d.Code == diag.SyncUnitSkipped {
					skipped = append(skipped, d.Unit)
				}
			}
			if got := strings.Join(skipped, " "); got != tt.skipped {
				t.Errorf("skipped %q, want %q", got, tt.skipped)
			}
			for _, id := range []string{"a", "b", "c"} {
				fields := fieldsOf(p.Changes(), id)
				if strings.Contains(tt.skipped, id) != (fields == "") {
					t.Errorf("unit %s changes %q", id, fields)
				}
			}
			if n := strings.Count(out, sum("old\n")); n != len(skipped) {
				t.Errorf("%d old hashes are left, want %d", n, len(skipped))
			}
		})
	}
}

// Rule: the context bounds the time. A run whose context has ended changes
// no unit and reports each.
func TestCancelled(t *testing.T) {
	src := head + unit("a", "a.md", hash("old\n")) + unit("b", "b.md", "")
	root, _ := tree{"a.md": "a\n", "b.md": "b\n"}.build(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p, err := sync.NewPlan(ctx, []byte(src), sync.Options{Root: root, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if fieldsOf(p.Changes(), "a")+fieldsOf(p.Changes(), "b") != "" {
		t.Errorf("changes:\n%s", lines(p.Changes()))
	}
	if got := codes(p.Diagnostics()); !strings.Contains(got, "sync_unit_skipped:a sync_unit_skipped:b") {
		t.Errorf("diagnostics: %s", got)
	}
}

// Rule: a unit or a root field that cannot be edited exactly is left as it
// is and reported, and the rest is synced.
func TestNotEditable(t *testing.T) {
	src := "kcp_version: \"0.34\"\nproject: p\nversion: &v \"2026-01-01\"\nupdated: *v\nunits:\n" +
		unit("a", "a.md", "    hints: &h\n      load_strategy: lazy\n") + unit("b", "b.md", "    hints: *h\n") + unit("c", "c.md", "")
	root, _ := tree{"a.md": "a\n", "b.md": "b\n", "c.md": "c\n"}.build(t)
	p := plan(t, root, src, sync.Options{})
	if a, b, c := fieldsOf(p.Changes(), "a"), fieldsOf(p.Changes(), "b"), fieldsOf(p.Changes(), "c"); a != "" || b != "" || c != allFields {
		t.Errorf("a: %q, b: %q, c: %q", a, b, c)
	}
	if got := fieldsOf(p.Changes(), ""); got != "hints.total_token_estimate hints.unit_count" {
		t.Errorf("root: %s", got)
	}
	got := codes(p.Diagnostics())
	for _, want := range []string{"sync_not_editable:a", "sync_unit_skipped:a", "sync_not_editable:b", "sync_unit_skipped:b", "sync_not_editable: "} {
		if !strings.Contains(got+" ", want) {
			t.Errorf("no %s among %s", want, got)
		}
	}
	apply(t, p)

	// A file the editor cannot place at all has no plan.
	_, err := sync.NewPlan(context.Background(), []byte(strings.ReplaceAll(head+unit("a", "a.md", ""), "\n", "\r")), sync.Options{Root: root, Now: now})
	if code := codeOf(err); code != diag.SyncNotEditable || yamledit.CodeOf(errors.Unwrap(err)) != yamledit.CodeLineBreak {
		t.Errorf("a lone CR: %v", err)
	}
}

// Rule: a hash written over text with CRLF line endings is reported, and one
// that already matches is not.
func TestCRLFContent(t *testing.T) {
	src := head + unit("a", "a.md", hash("a\nb\n")) + unit("b", "b.md", hash("b\r\n")) + unit("c", "c.bin", "")
	root, _ := tree{"a.md": "a\r\nb\r\n", "b.md": "b\r\n", "c.bin": "\x00\r\n"}.build(t)
	if got := codes(plan(t, root, src, sync.Options{}).Diagnostics()); got != "sync_content_crlf:a" {
		t.Errorf("diagnostics: %s", got)
	}
}

// Rule: the plan is in declaration order and depends on nothing but the
// manifest and the content of the tree, not on the order the files were
// created in nor on their times.
func TestDeterminism(t *testing.T) {
	src := head + unit("z", "z.md", "") + unit("a", "d/", "") + unit("m", "gone.md", "") + unit("b", "b.md", hash("old\n"))
	files := []string{"z.md", "d/2.md", "d/1.md", "d/s/3.md", "b.md"}
	var first, firstOut string
	for round := range 3 {
		_, dir := tree{}.build(t)
		for i := range files {
			name := files[(i*2+round)%len(files)]
			write(t, dir, name, name)
			if err := os.Chtimes(filepath.Join(dir, filepath.FromSlash(name)), now, now.Add(time.Duration(round*i)*time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		p := plan(t, root, src, sync.Options{})
		last := -1
		for _, c := range p.Changes() {
			if c.Index >= 0 && c.Index < last || c.Index >= 0 && last == len(files) {
				t.Errorf("out of order: %+v", c)
			}
			if last = c.Index; c.Index < 0 {
				last = len(files)
			}
		}
		text, out := lines(p.Changes())+codes(p.Diagnostics()), apply(t, p)
		root.Close()
		if round == 0 {
			first, firstOut = text, out
		} else if text != first || out != firstOut {
			t.Errorf("round %d differs", round)
		}
	}
}

// Rule: the manifest may have another name and place; unit paths are
// relative to it.
func TestManifestInASubdirectory(t *testing.T) {
	src := head + unit("a", "a.md", "") + unit("self", "kb.yaml", "")
	root, _ := tree{"docs/a.md": "a\n", "a.md": "not this one", "docs/kb.yaml": src}.build(t)
	p := plan(t, root, src, sync.Options{ManifestPath: "docs/kb.yaml"})
	if got := parse(t, apply(t, p)).Units.Value()[0].ContentHash.Value().Value.Value(); got != sum("a\n") {
		t.Errorf("the hash is of another file: %s", got)
	}
	if got := codes(p.Diagnostics()); !strings.Contains(got, "sync_unit_skipped:self") {
		t.Errorf("the manifest was hashed: %s", got)
	}
}

// Rule: what a sync returns, the reader accepts. A manifest near the size
// limit that the new fields would take over it is an error and no bytes.
func TestSizeOfTheResult(t *testing.T) {
	for _, tt := range []struct {
		units int
		fits  bool
	}{{2000, true}, {5000, false}} {
		files := tree{}
		var src strings.Builder
		src.WriteString(head)
		for i := range tt.units {
			id := "u" + strconv.Itoa(i)
			src.WriteString(unit(id, "docs/"+id+".md", ""))
			files["docs/"+id+".md"] = id
		}
		root, _ := files.build(t)
		p := plan(t, root, src.String(), sync.Options{})
		if n := len(p.Changes()); n != 4*tt.units+3 {
			t.Errorf("%d changes", n)
		}
		out, err := p.Apply()
		if tt.fits != (err == nil) || tt.fits != (out != nil) {
			t.Fatalf("%d units: %d bytes, %v", tt.units, len(out), err)
		}
		var e *sync.Error
		if errors.As(err, &e) && (e.Code != diag.SyncResultInvalid || !diag.Has(e.Diagnostics, diag.TooLarge)) {
			t.Errorf("%v", err)
		}
	}
}
