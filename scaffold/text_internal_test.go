package scaffold

import (
	"strings"
	"testing"
)

// Rule: the heading of a file is its first heading, as plain text.
func TestHeading(t *testing.T) {
	for _, tc := range []struct{ name, file, content, want string }{
		{"atx", "a.md", "text\n\n## Getting *started* ##\n# Later\n", "Getting started"},
		{"setext", "a.md", "Deploy the `api`\n====\n", "Deploy the api"},
		{"setext with hyphens", "a.md", "Deploy\n---\n", "Deploy"},
		{"front matter", "a.md", "---\ntitle: no\n# no\n---\n# Yes\n", "Yes"},
		{"crlf", "a.md", "---\r\nx: 1\r\n---\r\n# Yes\r\n", "Yes"},
		{"fenced code", "a.md", "```sh\n# no\n~~~\n```\n~~~~\n# no\n~~~\n~~~~\n# Yes\n", "Yes"},
		{"comment", "a.md", "<!--\n# no\n-->\n# Yes\n", "Yes"},
		{"indented code", "a.md", "    # no\n# Yes\n", "Yes"},
		{"no space", "a.md", "#no\n# Yes\n", "Yes"},
		{"an empty heading", "a.md", "#\n# ![logo](x.png)\n# Yes\n", "Yes"},
		{"a list and a rule", "a.md", "- item\n---\n# Yes\n", "Yes"},
		{"a table", "a.md", "| a |\n---\n# Yes\n", "Yes"},
		{"html heading", "a.md", "<h1 align=\"center\">\n  <img src=x>The <b>Tool</b>\n</h1>\n\n# Later\n", "The Tool"},
		{"links and images", "a.md", "# [![b](u)](v) The [guide](g.md) for [x][y]\n", "The guide for x"},
		{"escapes and entities", "a.md", "# A \\*b\\* &amp; snake_case\n", "A *b* & snake_case"},
		{"hidden characters", "a.md", "# a\u202eb\u200bc\x1b[2J\n", "abc[2J"},
		{"none", "a.md", "text only\n", ""},
		{"not text", "a.md", "# a\xff\n", ""},
		{"readme without extension", "README", "# not Markdown\n", ""},
		{"llms.txt", "llms.txt", "# Project\n> summary\n", "Project"},
		{"another txt", "a.txt", "# Project\n", ""},
		{"html", "a.html", "<title>T</title><h2 class=x>The <i>API</i></h2>", "The API"},
		{"html title", "a.htm", "<TITLE>T &lt;x&gt;</TITLE><p>", "T <x>"},
		{"asciidoc", "a.adoc", ":toc:\n= The Guide\n== Later\n", "The Guide"},
		{"rst", "a.rst", ".. comment\n\n=====\nGuide\n=====\n\nLater\n-----\n", "Guide"},
		{"openapi", "a.yaml", "openapi: 3.1.0\ninfo:\n  title: Orders API\n", "Orders API"},
		{"swagger", "a.json", `{"swagger": "2.0", "info": {"title": "Old API"}}`, "Old API"},
		{"json schema", "a.json", `{"$schema": "https://json-schema.org/draft/2020-12/schema", "title": "Order"}`, "Order"},
		{"yaml that is data", "a.yaml", "title: no\ninfo: {title: no}\n", ""},
		{"yaml that is broken", "a.yaml", "openapi: [\n", ""},
	} {
		if got := describe(tc.file, []byte(tc.content)).heading; got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	long := describe("a.md", []byte("# "+strings.Repeat("wörd ", 100))).heading
	if n := len([]rune(long)); n > maxHeading || !strings.HasSuffix(long, "wörd") {
		t.Errorf("%d characters: %q", n, long)
	}
}

func TestFormatAndKind(t *testing.T) {
	for _, tc := range []struct {
		file, content, format string
		schema                bool
	}{
		{"a.MD", "", "markdown", false}, {"README", "", "text", false}, {"llms.txt", "", "markdown", false}, {"a.txt", "", "text", false},
		{"a.pdf", "%PDF", "pdf", false}, {"a.ipynb", "{}", "jupyter", false}, {"a.yml", "a: 1", "yaml", false}, {"a.json", "[]", "json", false},
		{"openapi.yaml", "openapi: 3.0.0", "openapi", true}, {"a.json", `{"$schema":"http://json-schema.org/draft-07/schema#"}`, "json-schema", true},
		{"a.proto", "", "", true}, {"a.graphql", "", "", true}, {"a.png", "", "", false}, {"Makefile", "", "", false},
	} {
		f := describe(tc.file, []byte(tc.content))
		if f.format != tc.format || f.schema != tc.schema {
			t.Errorf("%s: %+v", tc.file, f)
		}
		if known := tc.format != "" || tc.schema; knownType(tc.file) != known {
			t.Errorf("%s: known type %v", tc.file, !known)
		}
	}
}

// Rule: a link counts when it is relative and stays inside the root.
func TestLinks(t *testing.T) {
	content := "[a](b.md) [a](./b.md#part) [c](<../with space.md>) [d](sub/x.md?q=1 \"title\") ![i](i.png)\n" +
		"[no](https://example.com/a.md) [no](//host/a.md) [no](/root.md) [no](#here) [no](mailto:x@example.com) [self](a.md)\n" +
		"[enc](a%20b.md) `[no](code.md)` [bad](%zz.md)\n```\n[no](fenced.md)\n```\n[ref]: ref.md\n  [ref2]: <ref 2.md> \"t\"\n[out](../../out.md)\n"
	want := "docs/b.md|with space.md|docs/sub/x.md|docs/i.png|docs/a b.md|../out.md|docs/ref.md|docs/ref 2.md"
	if got := strings.Join(describe("docs/a.md", []byte(content)).links, "|"); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Rule: the summary of a file is the first sentence of its description, or
// else of its first paragraph.
func TestSummary(t *testing.T) {
	for _, tc := range []struct{ name, file, content, want string }{
		{"description", "a.md", "---\ntitle: T\ndescription: \"Runs the checks. And more.\"\n---\n# H\n\nThe first paragraph of the text.\n", "Runs the checks."},
		{"folded description", "a.md", "---\ndescription: >-\n  Runs the\n  `checks`\n---\n# H\n", "Runs the checks"},
		{"description that is not text", "a.md", "---\ndescription: [a]\n---\n# H\n\nThe first paragraph of the text.\n", "The first paragraph of the text."},
		{"broken front matter", "a.md", "---\ndescription: [a\n---\n# H\n\nThe first paragraph of the text.\n", "The first paragraph of the text."},
		{"crlf", "a.md", "---\r\ndescription: Runs the checks\r\n---\r\n# H\r\n", "Runs the checks"},
		{"paragraph over two lines", "a.md", "# H\n\nThe [guide](g.md) for *all*\nof the users. Later.\n", "The guide for all of the users."},
		{"after badges, a quote, a list and code", "a.md", "# H\n[![b](u)](v)\n\n> no, this one is quoted text\n\n- no, this is a list\n\n```\nno, this is code in here\n```\n\nYes, this is the first paragraph.\n", "Yes, this is the first paragraph."},
		{"after an html heading", "a.md", "<h1>\n  <img src=x>H\n</h1>\n\n<p>no, this is html text</p>\n\nYes, this is the first paragraph.\n", "Yes, this is the first paragraph."},
		{"after an html heading of many words", "a.md", "<h1>\n  A title that has seven whole words\n</h1>\n\nYes, this is the first paragraph.\n", "Yes, this is the first paragraph."},
		{"too short", "a.md", "# H\n\nUpdated 2026-12-25.\n", ""},
		{"an introduction of a list", "a.md", "# H\n\nThis page has the following parts:\n\n- a\n", ""},
		{"the text of a later section", "a.md", "# H\n\n## Part\n\nThis is about a part only.\n", ""},
		{"the text of a later section, underlined", "a.md", "# H\n\nThis is a heading of a part\n---\n\nThis is about a part only.\n", ""},
		{"no heading", "a.md", "The first paragraph of the text.\n", "The first paragraph of the text."},
		{"openapi summary", "a.yaml", "openapi: 3.1.0\ninfo: {title: T, summary: Orders and returns, description: no}\n", "Orders and returns"},
		{"openapi description", "a.yaml", "openapi: 3.1.0\ninfo:\n  title: T\n  description: |\n    Orders and returns.\n\n    More.\n", "Orders and returns."},
		{"json schema", "a.json", `{"$schema": "https://json-schema.org/draft/2020-12/schema", "description": "One order"}`, "One order"},
		{"another format", "a.txt", "The first paragraph of the text.\n", ""},
	} {
		if got := describe(tc.file, []byte(tc.content)).summary; got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	if h := describe("a.md", []byte("---\ntitle: T\n---\ntext\n")).heading; h != "T" {
		t.Errorf("a title in the front matter: %q", h)
	}
}

func TestSentence(t *testing.T) {
	for text, want := range map[string]string{
		"":                               "",
		"One. Two.":                      "One.",
		"Is it? Yes.":                    "Is it?",
		"Tools, e.g. Maven. Two.":        "Tools, e.g. Maven.",
		"Tools, e.g. a script, i.e. one": "Tools, e.g. a script, i.e. one",
		"Needs Go 1.27. Two.":            "Needs Go 1.27.",
		"Since v1.2.3 it is on. Two.":    "Since v1.2.3 it is on.",
		"By J. Doe. Two.":                "By J. Doe.",
		"Reads knowledge.yaml and so on": "Reads knowledge.yaml and so on",
		"It ends (here.) Two.":           "It ends (here.)",
		"A pause ... Then more. Two.":    "A pause ... Then more.",
		"One.\n\nTwo":                    "One.",
		"a\u202eb \x1b[2J":               "ab [2J",
		"...":                            "",
	} {
		if got := sentence(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	if n := len([]rune(sentence(strings.Repeat("wörd ", 100)))); n > maxSummary {
		t.Errorf("%d characters", n)
	}
}

func TestIntent(t *testing.T) {
	for _, tc := range []struct{ heading, summary, want string }{
		{"", "", "What does docs/a.csv contain?"},
		{"How do I deploy?", "The steps of a deployment.", "How do I deploy?"},
		{"How to deploy.", "The steps of a deployment.", "How do I deploy?"},
		{"HOW TO roll back", "", "How do I roll back?"},
		{"Getting started", "", "What does Getting started cover?"},
		{"Release notes 1.2:", "", "What does Release notes 1.2 cover?"},
		{"How to", "", "What does How to cover?"},
		{"Safety", "The checks before a download.", "Safety: The checks before a download"},
		{"", "The checks before a download.", "The checks before a download"},
		{"dkcp", "Dkcp is a library.", "Dkcp is a library"},
		{"Go", "Google has a tool.", "Go: Google has a tool"},
	} {
		u := unit{path: "docs/a.csv", facts: facts{heading: tc.heading, summary: tc.summary}}
		if got := u.intent(); got != tc.want {
			t.Errorf("%q, %q: %q, want %q", tc.heading, tc.summary, got, tc.want)
		}
	}
}

// Rule: an id has the characters of SPEC §4.2, is unique, and does not
// depend on the order of the files or on files that do not share it.
func TestIDs(t *testing.T) {
	ids := func(names ...string) string {
		units := make([]unit, len(names))
		for i, name := range names {
			units[i].path = name
		}
		assignIDs(units)
		seen := map[string]bool{}
		var out []string
		for _, u := range units {
			if u.id == "" || seen[u.id] || strings.Trim(u.id, "abcdefghijklmnopqrstuvwxyz0123456789.-") != "" {
				t.Errorf("%s: the id %q", u.path, u.id)
			}
			seen[u.id] = true
			out = append(out, u.id)
		}
		return strings.Join(out, " ")
	}
	for _, tc := range []struct{ names, want string }{
		{"README.md docs/Getting_Started.md docs/api/v1.2.md", "readme docs-getting-started docs-api-v1.2"},
		{"README.md README.txt README", "readme.md readme.txt readme"},
		{"docs/__x__.md .github/a.md", "docs-x github-a"},
	} {
		if got := ids(strings.Fields(tc.names)...); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.names, got, tc.want)
		}
	}
	// The path without its extension and with it are the same here, so the
	// digest of the path tells the two apart.
	got, swapped := strings.Fields(ids("docs/a-b.md", "docs/a/b.md", "docs/c.md")), strings.Fields(ids("docs/a/b.md", "docs/a-b.md"))
	if !strings.HasPrefix(got[0], "docs-a-b.md-") || got[2] != "docs-c" || got[0] != swapped[1] || got[1] != swapped[0] {
		t.Errorf("%v, and in another order %v", got, swapped)
	}
	ids("知識.md", "識知.md", "日本.txt", "..md", "a.md", "a-md.md", "a.md.md")
}

// Rule: the links make dependencies without a cycle.
func TestLinkLeavesOutTheEdgeThatClosesACycle(t *testing.T) {
	units := []unit{
		{id: "a", path: "a", facts: facts{links: []string{"b", "gone", "c"}}},
		{id: "b", path: "b", facts: facts{links: []string{"c", "a"}}},
		{id: "c", path: "c", facts: facts{links: []string{"b", "a", "d"}}},
		{id: "d", path: "d"},
	}
	link(units)
	var got []string
	for _, u := range units {
		got = append(got, u.id+":"+strings.Join(u.dependsOn, ","))
	}
	if want := "a:b,c b:c c:d d:"; strings.Join(got, " ") != want {
		t.Errorf("%v, want %s", got, want)
	}
}

// FuzzDescribe: no content makes the reader fail, and a heading and a summary
// are one line of visible text.
func FuzzDescribe(f *testing.F) {
	for _, name := range []string{"a.md", "a.html", "a.rst", "a.adoc", "a.yaml", "a.json"} {
		f.Add(name, []byte("---\ndescription: d\n---\n# a\n\nOne two three four five. Six.\n<h1>b</h1>\nc\n---\n[x](y.md)\n"))
	}
	f.Fuzz(func(t *testing.T, name string, content []byte) {
		if !usable(name) {
			return
		}
		got := describe(name, content)
		for _, of := range []struct {
			text  string
			limit int
		}{{got.heading, maxHeading}, {got.summary, maxSummary}} {
			if strings.ContainsFunc(of.text, hidden) || len([]rune(of.text)) > of.limit || of.text != strings.TrimSpace(of.text) {
				t.Errorf("%q", of.text)
			}
		}
	})
}
