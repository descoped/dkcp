package sync_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/sync"
	"github.com/descoped/dkcp/validate"
)

const draftDiscovery = "    discovery:\n      verification_status: declared\n      source: llm_inference\n      confidence: 0.6\n"

func marker(value string) string { return "    x-dkcp-review: " + value + "\n" }

func acceptance(root *os.Root, src string, opts sync.AcceptOptions) (*sync.Plan, error) {
	opts.Root = root
	if opts.Now.IsZero() {
		opts.Now = now
	}
	return sync.NewAcceptance(context.Background(), []byte(src), opts)
}

func accepted(t *testing.T, root *os.Root, src string, opts sync.AcceptOptions) (string, *sync.Plan) {
	t.Helper()
	p, err := acceptance(root, src, opts)
	if err != nil {
		t.Fatalf("not accepted: %v", err)
	}
	return apply(t, p), p
}

// refusals renders why an acceptance was refused, as codes does.
func refusals(t *testing.T, err error) string {
	t.Helper()
	var e *sync.Error
	if !errors.As(err, &e) || e.Code != diag.AcceptRefused {
		t.Fatalf("want accept_refused, got %v", err)
	}
	for _, d := range e.Diagnostics {
		if d.Severity != diag.SeverityError {
			t.Errorf("a refusal that is no error: %s", d)
		}
	}
	return codes(e.Diagnostics)
}

// Rule: accepting a unit removes its marker, and the discovery block of a
// draft with it, and gives validated and the root updated the date of the
// clock. No other line changes.
func TestAcceptUnit(t *testing.T) {
	root, _ := tree{"a.md": "a\n", "b.md": "b\n"}.build(t)
	const date = `"2026-12-24"`
	for _, tc := range []struct{ name, extra, want string }{
		{"scaffold", hash("a\n") + marker("scaffold"), hash("a\n")},
		{"changed", marker("changed"), ""},
		{"draft", draftDiscovery + marker("draft"), ""},
		{"draft, the marker first", marker("draft") + draftDiscovery, ""},
		{"a marker of another tool", marker("someday"), ""},
		{"no marker: confirmed again", hash("a\n"), hash("a\n")},
		{"discovery that is not of a draft", draftDiscovery + marker("scaffold"), draftDiscovery},
	} {
		t.Run(tc.name, func(t *testing.T) {
			other := unit("b", "b.md", marker("scaffold")+draftDiscovery)
			src := head + unit("a", "a.md", tc.extra) + other
			out, _ := accepted(t, root, src, sync.AcceptOptions{Units: []string{"a"}})
			want := strings.Replace(head+unit("a", "a.md", tc.want), `"2026-01-01"`, date, 2) + other
			if out != want {
				t.Errorf("got\n%s\nwant\n%s", out, want)
			}
		})
	}
}

// Rule: a unit without validated gets it, also when the marker is the last
// field of the file.
func TestAcceptAddsValidated(t *testing.T) {
	root, _ := tree{"a.md": "a\n"}.build(t)
	src := strings.Replace(head+unit("a", "a.md", marker("scaffold")), "    validated: \"2026-01-01\"\n", "", 1)
	for name, src := range map[string]string{
		"block": src, "no final line break": strings.TrimSuffix(src, "\n"), "crlf": strings.ReplaceAll(src, "\n", "\r\n"),
		"flow":            "project: p\nunits:\n  - {id: a, path: a.md, intent: i, scope: global, audience: [agent], x-dkcp-review: scaffold}\n",
		"comment between": strings.Replace(src, "    x-dkcp", "    # look at this one\n    x-dkcp", 1),
	} {
		t.Run(name, func(t *testing.T) {
			out, _ := accepted(t, root, src, sync.AcceptOptions{Units: []string{"a"}})
			u := parse(t, out).Units.Value()[0]
			if _, marked := sync.Marker(&u); marked || u.Validated.Value() != "2026-12-24" {
				t.Errorf("not accepted:\n%s", out)
			}
		})
	}
}

// Rule: a discovery block of a draft that somebody changed stays, and the
// plan says so.
func TestAcceptKeepsAChangedDiscovery(t *testing.T) {
	root, _ := tree{"a.md": "a\n"}.build(t)
	for name, block := range map[string]string{
		"another confidence": strings.Replace(draftDiscovery, "0.6", "0.7", 1),
		"another source":     strings.Replace(draftDiscovery, "llm_inference", "manual", 1),
		"one field more":     draftDiscovery + "      evidence: review\n",
		"one field less":     strings.Replace(draftDiscovery, "      source: llm_inference\n", "", 1),
	} {
		t.Run(name, func(t *testing.T) {
			out, p := accepted(t, root, head+unit("a", "a.md", block+marker("draft")), sync.AcceptOptions{All: true})
			if !strings.Contains(out, block) || strings.Contains(out, sync.ReviewField) || codes(p.Diagnostics()) != "accept_discovery_kept:a" {
				t.Errorf("%v\n%s", p.Diagnostics(), out)
			}
		})
	}
}

// Rule: a run accepts every unit it was asked to accept or none. Each
// refusal has its own code.
func TestAcceptRefusals(t *testing.T) {
	root, _ := tree{"a.md": "a\n", "d/x.md": "x", "link.md": "-> ../outside"}.build(t)
	good := unit("good", "a.md", marker("scaffold"))
	for _, tc := range []struct {
		name, units string
		opts        sync.AcceptOptions
		want        string
	}{
		{"an unknown id", good, sync.AcceptOptions{Units: []string{"good", "gone", "gone"}}, "accept_unit_unknown:gone"},
		{"an empty id", good, sync.AcceptOptions{Units: []string{""}}, "accept_unit_unknown:"},
		{"a repeated id", good + unit("a", "a.md", "") + unit("a", "d/", ""), sync.AcceptOptions{Units: []string{"a", "good"}}, "accept_unit_repeated:a accept_unit_repeated:a"},
		{"a repeated id, all", good + unit("a", "a.md", marker("draft")) + unit("a", "d/", ""), sync.AcceptOptions{All: true}, "accept_unit_repeated:a"},
		{"content that changed", good + unit("a", "a.md", hash("old\n")), sync.AcceptOptions{Units: []string{"a"}}, "content_hash_mismatch:a"},
		{"content that changed, all", good + unit("a", "a.md", hash("old\n")+marker("someday")), sync.AcceptOptions{All: true}, "content_hash_mismatch:a"},
		{"a hash and no file", good + unit("a", "gone.md", hash("a\n")), sync.AcceptOptions{Units: []string{"a"}}, "content_hash_not_verified:a"},
		{"no hash and no file", good + unit("a", "gone.md", ""), sync.AcceptOptions{Units: []string{"a"}}, "accept_content_missing:a"},
		{"a link out of the directory", good + unit("a", "link.md", ""), sync.AcceptOptions{Units: []string{"a"}}, "accept_content_missing:a"},
		{"a unit behind an anchor", good + unit("a", "a.md", "    x-dkcp-review: &m draft\n"), sync.AcceptOptions{Units: []string{"a"}}, "sync_not_editable:a"},
		{"a limit", good, sync.AcceptOptions{All: true, Files: validate.FileLimits{MaxHashBytes: 1}}, "file_checks_skipped:good"},
		{"two problems", good + unit("a", "gone.md", ""), sync.AcceptOptions{Units: []string{"gone", "a"}}, "accept_unit_unknown:gone accept_content_missing:a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := acceptance(root, head+tc.units, tc.opts)
			if p != nil {
				t.Fatalf("accepted:\n%s", lines(p.Changes()))
			}
			if got := refusals(t, err); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// Rule: content that is there and has no stable digest can be confirmed: a
// directory that holds the manifest, or one with version control metadata.
func TestAcceptContentWithoutADigest(t *testing.T) {
	root, _ := tree{"knowledge.yaml": "x", "r/.git/HEAD": "x", "r/a.md": "a"}.build(t)
	src := head + unit("self", ".", marker("scaffold")) + unit("repo", "r/", marker("scaffold"))
	out, _ := accepted(t, root, src, sync.AcceptOptions{All: true})
	if strings.Contains(out, sync.ReviewField) {
		t.Error(out)
	}
}

// Rule: nothing is accepted without a name or All, and All takes the units
// with a marker only. A run with nothing to accept returns the bytes as
// they were, and accepting twice on one day changes nothing.
func TestAcceptNothing(t *testing.T) {
	root, _ := tree{"a.md": "a\n", "b.md": "b\n"}.build(t)
	src := head + unit("a", "a.md", marker("scaffold")) + unit("b", "b.md", "")
	if out, _ := accepted(t, root, src, sync.AcceptOptions{}); out != src {
		t.Errorf("accepted without being asked:\n%s", out)
	}
	once, p := accepted(t, root, src, sync.AcceptOptions{All: true})
	if fieldsOf(p.Changes(), "b") != "" || fieldsOf(p.Changes(), "a") != "x-dkcp-review validated" {
		t.Error(lines(p.Changes()))
	}
	if twice, _ := accepted(t, root, once, sync.AcceptOptions{All: true, Units: []string{"a"}}); twice != once {
		t.Errorf("the second run changes:\n%s", twice)
	}
}

// Rule: only the content of the accepted units is read.
func TestAcceptReadsOnlyTheNamedUnits(t *testing.T) {
	root, _ := tree{"a.md": "a\n", "b.md": strings.Repeat("b", 1000)}.build(t)
	src := head + unit("b", "b.md", "") + unit("a", "a.md", marker("scaffold"))
	accepted(t, root, src, sync.AcceptOptions{Units: []string{"a"}, Files: validate.FileLimits{MaxHashBytes: 10}})
}

// Rule: the errors of a manifest and of the clock are those of NewPlan.
func TestAcceptManifestErrors(t *testing.T) {
	root, _ := tree{}.build(t)
	if _, err := acceptance(root, "units: [", sync.AcceptOptions{All: true}); codeOf(err) != diag.SyncManifestInvalid {
		t.Error(err)
	}
	if _, err := sync.NewAcceptance(context.Background(), []byte(head), sync.AcceptOptions{Root: root, All: true}); codeOf(err) != diag.SyncClockInvalid {
		t.Error(err)
	}
	src := head + unit("a", "a.md", "")
	if _, err := acceptance(nil, src, sync.AcceptOptions{Units: []string{"a"}}); codeOf(err) != diag.RootUnusable {
		t.Error(err)
	}
}

// Rule: every marker is reported, with its own code when the content
// changed; null is no marker.
func TestUnreviewed(t *testing.T) {
	src := head + unit("a", "a.md", marker("scaffold")) + unit("b", "a.md", marker("changed")) + unit("c", "a.md", marker("~")) +
		unit("d", "a.md", "") + unit("e", "a.md", marker("[x]")) + unit("f", "a.md", marker("draft"))
	want := "unit_not_reviewed:a unit_content_changed:b unit_not_reviewed:e unit_not_reviewed:f"
	if got := codes(sync.Unreviewed(parse(t, src))); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if sync.Unreviewed(nil) != nil {
		t.Error("a nil manifest has units")
	}
}

// Property: over the corpus, content changes, a sync marks the units, and
// accepting one of them changes the lines of that unit and the date of the
// manifest and no other line.
func TestCorpusAcceptChangesOnlyTheNamedUnit(t *testing.T) {
	compared := 0
	eachCorpusManifest(t, func(t *testing.T, src string, root *os.Root, dir string) {
		synced := apply(t, plan(t, root, src, sync.Options{}))
		for _, u := range parse(t, synced).Units.Value() {
			file := filepath.Join(dir, filepath.FromSlash(u.Path.Value()))
			if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() {
				f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				f.WriteString("more\n")
				f.Close()
			}
		}
		marked := apply(t, plan(t, root, synced, sync.Options{}))
		units := parse(t, marked).Units.Value()
		count := map[string]int{}
		for _, u := range units {
			count[u.ID.Value()]++
		}
		if len(units) == 0 || units[len(units)-1].Line-units[0].Line < len(units)-1 {
			return // not one unit on each line
		}
		later := now.Add(48 * time.Hour)
		for i := 0; i < len(units); i += 1 + len(units)/maxUnitsChanged {
			id := units[i].ID.Value()
			if _, is := sync.Marker(&units[i]); !is || count[id] > 1 {
				continue
			}
			out, _ := accepted(t, root, marked, sync.AcceptOptions{Units: []string{id}, Now: later})
			before, after := sections(t, marked), sections(t, out)
			for j := range before {
				if (before[j] == after[j]) == (j == i) {
					t.Fatalf("accepting unit %d: section %d\n%s\n---\n%s", i, j, before[j], after[j])
				}
			}
			compared++
		}
	})
	t.Logf("%d units were accepted", compared)
	if compared < 300 {
		t.Errorf("%d units were accepted, want at least 300", compared)
	}
}
