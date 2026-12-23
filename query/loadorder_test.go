package query

import (
	"fmt"
	"strings"
	"testing"
)

// TestLoadOrder checks step 8: the results again, with every unit after the
// units it depends on, and in rank order wherever no dependency says
// otherwise.
func TestLoadOrder(t *testing.T) {
	cases := []struct {
		name, units string
		req         Request
		wantRank    []string
		wantLoad    []string
	}{
		{
			"no dependencies: rank order",
			`
  - {id: a, path: a.md, intent: "x"}
  - {id: b, path: b.md, intent: "x"}
  - {id: c, path: c.md, intent: "x"}`,
			Request{},
			[]string{"a", "b", "c"},
			[]string{"a", "b", "c"},
		},
		{
			"a dependency is loaded first",
			`
  - {id: guide, path: a.md, intent: "x", depends_on: [concepts]}
  - {id: reference, path: b.md, intent: "x"}
  - {id: concepts, path: c.md, intent: "x"}`,
			Request{},
			[]string{"guide", "reference", "concepts"},
			[]string{"concepts", "guide", "reference"},
		},
		{
			"a chain, ranked in the opposite order",
			`
  - {id: c, path: c.md, intent: "x", depends_on: [b]}
  - {id: b, path: b.md, intent: "x", depends_on: [a]}
  - {id: a, path: a.md, intent: "x"}`,
			Request{},
			[]string{"c", "b", "a"},
			[]string{"a", "b", "c"},
		},
		{
			"a dependency through a unit that is not a result",
			`
  - {id: top, path: a.md, intent: "deploy", depends_on: [middle]}
  - {id: middle, path: b.md, intent: "x", depends_on: [base]}
  - {id: base, path: deploy.md, intent: "x"}`,
			Request{Terms: []string{"deploy"}},
			[]string{"top", "base"},
			[]string{"base", "top"},
		},
		{
			"a dependency that is not a result changes nothing",
			`
  - {id: a, path: a.md, intent: "x", depends_on: [hidden]}
  - {id: b, path: b.md, intent: "x"}
  - {id: hidden, path: c.md, intent: "x", deprecated: true}`,
			Request{},
			[]string{"a", "b"},
			[]string{"a", "b"},
		},
		{
			"a dangling entry and a cycle are recovered by the manifest package",
			`
  - {id: a, path: a.md, intent: "x", depends_on: [nowhere, b]}
  - {id: b, path: b.md, intent: "x", depends_on: [a]}`,
			Request{},
			[]string{"a", "b"},
			[]string{"b", "a"},
		},
		{
			"a diamond: each unit once",
			`
  - {id: app, path: a.md, intent: "x", depends_on: [left, right]}
  - {id: left, path: b.md, intent: "x", depends_on: [base]}
  - {id: right, path: c.md, intent: "x", depends_on: [base]}
  - {id: base, path: d.md, intent: "x"}`,
			Request{},
			[]string{"app", "left", "right", "base"},
			[]string{"base", "left", "right", "app"},
		},
		{
			"an alias is not a reference",
			`
  - {id: a, path: a.md, intent: "x", depends_on: [bee]}
  - {id: b, path: b.md, intent: "x", aliases: [bee]}`,
			Request{},
			[]string{"a", "b"},
			[]string{"a", "b"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := mustRun(t, parse(t, "units:"+tc.units+"\n"), tc.req)
			wantIDs(t, resp, tc.wantRank...)
			if !equal(resp.LoadOrder, tc.wantLoad) {
				t.Errorf("load order: got %v, want %v", resp.LoadOrder, tc.wantLoad)
			}
		})
	}
}

// TestLoadOrderOfASubstitute checks that a substituted summary is placed by
// its own dependencies: it is the unit that will be loaded.
func TestLoadOrderOfASubstitute(t *testing.T) {
	m := parse(t, `
units:
  - {id: big, path: a.md, intent: "x", depends_on: [late], hints: {token_estimate: 6000, summary_unit: tldr}}
  - {id: tldr, path: b.md, intent: "x", depends_on: [glossary], deprecated: false, hints: {token_estimate: 100}}
  - {id: late, path: c.md, intent: "x", hints: {token_estimate: 10}}
  - {id: glossary, path: d.md, intent: "x", hints: {token_estimate: 10}}
`)
	resp := mustRun(t, m, Request{MaxTokenBudget: new(int64(1000))})
	wantIDs(t, resp, "tldr", "late", "glossary")
	if want := []string{"glossary", "tldr", "late"}; !equal(resp.LoadOrder, want) {
		t.Errorf("load order: got %v, want %v", resp.LoadOrder, want)
	}
}

// TestLoadOrderLongChain checks that a dependency chain as long as the
// manifest does not exhaust the stack: the walk keeps its own.
func TestLoadOrderLongChain(t *testing.T) {
	const n = 12000
	var b strings.Builder
	b.WriteString("units:\n")
	for i := 0; i < n; i++ {
		if i+1 < n {
			fmt.Fprintf(&b, "  - {id: u%d, path: u%d.md, intent: x, depends_on: [u%d]}\n", i, i, i+1)
		} else {
			fmt.Fprintf(&b, "  - {id: u%d, path: u%d.md, intent: x}\n", i, i)
		}
	}
	resp := mustRun(t, parse(t, b.String()), Request{Limit: new(0)})
	if len(resp.LoadOrder) != n || resp.LoadOrder[0] != fmt.Sprintf("u%d", n-1) || resp.LoadOrder[n-1] != "u0" {
		t.Errorf("load order has %d entries, first %s, last %s", len(resp.LoadOrder), resp.LoadOrder[0], resp.LoadOrder[n-1])
	}
}
