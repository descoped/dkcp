package sync_test

import (
	"strings"
	"testing"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/sync"
)

const omitHead = "kcp_version: \"0.34\"\nproject: p\nversion: 1.0.0\nx-dkcp-computed: omit\nunits:\n"

// Rule: a manifest that omits the computed fields gets none, whatever the
// policy, and nothing is said about them.
func TestOmitAddsNoField(t *testing.T) {
	root, dir := tree{"a.md": "a\n", "b.md": "b\n"}.build(t)
	src := omitHead + unit("a", "a.md", "") + unit("b", "b.md", "")
	for range 2 {
		p := plan(t, root, src, sync.Options{Hashes: sync.HashAll})
		if len(p.Changes()) != 0 || len(p.Diagnostics()) != 0 || !p.Complete() || !p.Settled() || apply(t, p) != src {
			t.Errorf("changes %v, diagnostics %v", p.Changes(), p.Diagnostics())
		}
		write(t, dir, "a.md", "another text\n") // it changes nothing in the manifest
	}
	// Another value is no such statement: the fields are written.
	if p := plan(t, root, strings.Replace(src, "omit", "none", 1), sync.Options{}); len(p.Changes()) == 0 {
		t.Error("an unknown value omits the fields")
	}
}

// Rule: a computed field that is there is kept true.
func TestOmitKeepsWrittenFieldsTrue(t *testing.T) {
	root, _ := tree{"a.md": "a\n", "b.md": "12345678"}.build(t)
	src := strings.Replace(omitHead, "units:", "hints: {unit_count: 7}\nunits:", 1) +
		unit("a", "a.md", hash("old\n")) + unit("b", "b.md", "    hints: {token_estimate: 9}\n")
	p := plan(t, root, src, sync.Options{})
	for id, want := range map[string]string{
		"a": "content_hash x-dkcp-review", "b": "hints.token_estimate hints.token_estimate_method", "": "hints.unit_count",
	} {
		if got := fieldsOf(p.Changes(), id); got != want {
			t.Errorf("unit %q: %s, want %s", id, got, want)
		}
	}
	again := plan(t, root, apply(t, p), sync.Options{})
	if len(again.Changes()) != 0 {
		t.Errorf("a second run changes %v", again.Changes())
	}
}

// Rule: an acceptance writes no date at the root either.
func TestOmitAcceptance(t *testing.T) {
	root, _ := tree{"a.md": "a\n"}.build(t)
	p, err := sync.NewAcceptance(t.Context(), []byte(omitHead+unit("a", "a.md", "    x-dkcp-review: scaffold\n")), sync.AcceptOptions{Root: root, Now: now, Units: []string{"a"}})
	if err != nil {
		t.Fatal(err)
	}
	if out := apply(t, p); strings.Contains(out, "updated") || strings.Contains(out, "x-dkcp-review") || !strings.Contains(out, "2026-12-24") {
		t.Errorf("%s", out)
	}
}

// Rule: the estimate is the one a sync writes, and only a unit without a size
// and an estimate gets one.
func TestWithEstimates(t *testing.T) {
	root, _ := tree{"docs/a.md": "123456789", "docs/b.md": "1", "docs/dir/x.md": "1", "docs/out.md": "-> ../../outside"}.build(t)
	src := omitHead + unit("a", "a.md", "") + unit("b", "b.md", "    hints: {token_estimate: 70}\n") + unit("size", "b.md", "    hints: {size_bytes: 1}\n") +
		unit("dir", "dir", "") + unit("gone", "gone.md", "") + unit("out", "out.md", "") + unit("left", "a.md", "") + unit("broken", "a.md", "    hints: [x]\n")
	m, _ := manifest.Parse([]byte(src), document.Limits{})
	units := m.Units.Value()
	got := sync.WithEstimates(m, root, func(i int) string {
		if units[i].ID.Value() == "left" {
			return ""
		}
		return "docs/" + units[i].Path.Value()
	})
	want := map[string]int64{"a": 3, "b": 70}
	for i, u := range got.Units.Value() {
		n, ok := u.Hints.Value().TokenEstimate.Get()
		if declared, expected := want[u.ID.Value()]; ok != expected || n != declared {
			t.Errorf("%s: %d, %v", u.ID.Value(), n, ok)
		}
		if u.ID.Value() == "a" && units[i].Hints.IsSet() {
			t.Error("the manifest that was given changed")
		}
	}
}
