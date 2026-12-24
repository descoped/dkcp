package yamledit

import (
	"strings"
	"testing"
)

// editCase is one row of a table: the source, the edits, and either the
// exact bytes expected or the refusal code expected.
type editCase struct {
	name  string
	src   string
	edits []Edit
	want  string
	code  Code
}

func runCases(t *testing.T, cases []editCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, err := Parse([]byte(c.src))
			if err != nil {
				if c.code == "" || CodeOf(err) != c.code {
					t.Fatalf("Parse: %v, expected code %q", err, c.code)
				}
				return
			}
			out, err := f.Apply(c.edits...)
			if c.code != "" {
				if CodeOf(err) != c.code {
					t.Fatalf("got error %v and output %q, expected code %q", err, out, c.code)
				}
				if out != nil {
					t.Fatalf("a refusal returned bytes: %q", out)
				}
				return
			}
			if err != nil {
				t.Fatalf("Apply: %v", err)
			}
			if string(out) != c.want {
				t.Fatalf("output differs\n--- got ---\n%s\n--- want ---\n%s\n--- got, quoted ---\n%q", out, c.want, out)
			}
			if string(f.Bytes()) != c.src {
				t.Fatal("Apply changed the File")
			}
		})
	}
}

func path(steps ...Step) Path { return Path(steps) }

func TestSetScalar(t *testing.T) {
	runCases(t, []editCase{
		{
			name:  "plain value",
			src:   "name: old\nother: 1\n",
			edits: []Edit{Set(path(Key("name")), String("new"))},
			want:  "name: new\nother: 1\n",
		},
		{
			name:  "double-quoted stays double-quoted",
			src:   "name: \"old\"\n",
			edits: []Edit{Set(path(Key("name")), String("new"))},
			want:  "name: \"new\"\n",
		},
		{
			name:  "single-quoted stays single-quoted and doubles the quote",
			src:   "name: 'old'\n",
			edits: []Edit{Set(path(Key("name")), String("it's"))},
			want:  "name: 'it''s'\n",
		},
		{
			name:  "single-quoted becomes double-quoted for a line break",
			src:   "name: 'old'\n",
			edits: []Edit{Set(path(Key("name")), String("a\nb"))},
			want:  "name: \"a\\nb\"\n",
		},
		{
			name:  "double-quoted escapes",
			src:   "name: \"old\"\n",
			edits: []Edit{Set(path(Key("name")), String("say \"hi\"\t\\ \u00e9 \x01"))},
			want:  "name: \"say \\\"hi\\\"\\t\\\\ \u00e9 \\x01\"\n",
		},
		{
			name:  "unit addressed by id",
			src:   "units:\n  - id: a\n    intent: first\n  - id: b\n    intent: second\n",
			edits: []Edit{Set(path(Key("units"), ID("b"), Key("intent")), String("changed"))},
			want:  "units:\n  - id: a\n    intent: first\n  - id: b\n    intent: changed\n",
		},
		{
			name:  "sequence item by index",
			src:   "triggers:\n  - one\n  - two\n",
			edits: []Edit{Set(path(Key("triggers"), Index(1)), String("zwei"))},
			want:  "triggers:\n  - one\n  - zwei\n",
		},
		{
			name:  "number by number",
			src:   "hints:\n  size_bytes: 120\n  token_estimate: 30\n",
			edits: []Edit{Set(path(Key("hints"), Key("size_bytes")), Int(4096))},
			want:  "hints:\n  size_bytes: 4096\n  token_estimate: 30\n",
		},
		{
			name:  "date stays plain when set as a plain scalar",
			src:   "updated: 2026-02-28\n",
			edits: []Edit{Set(path(Key("updated")), Plain("2026-12-23"))},
			want:  "updated: 2026-12-23\n",
		},
		{
			name:  "absent value gets a value",
			src:   "name:\nother: 1\n",
			edits: []Edit{Set(path(Key("name")), String("new"))},
			want:  "name: new\nother: 1\n",
		},
		{
			name:  "the same value changes nothing",
			src:   "name:   \"same\"   # odd spacing\n",
			edits: []Edit{Set(path(Key("name")), String("same"))},
			want:  "name:   \"same\"   # odd spacing\n",
		},
	})
}

// TestSetScalarKeepsLineComment: a comment at the end of the edited line is
// outside the scalar's span and stays where it is.
func TestSetScalarKeepsLineComment(t *testing.T) {
	runCases(t, []editCase{
		{
			name:  "plain",
			src:   "content_hash: abc   # computed by sync\nnext: 1\n",
			edits: []Edit{Set(path(Key("content_hash")), String("sha256:def"))},
			want:  "content_hash: sha256:def   # computed by sync\nnext: 1\n",
		},
		{
			name:  "quoted",
			src:   "intent: \"old # not a comment\" # a comment\n",
			edits: []Edit{Set(path(Key("intent")), String("new"))},
			want:  "intent: \"new\" # a comment\n",
		},
		{
			name:  "absent value before a comment",
			src:   "name: # to be filled in\n",
			edits: []Edit{Set(path(Key("name")), String("x"))},
			want:  "name: x # to be filled in\n",
		},
		{
			name:  "comment on a block scalar header",
			src:   "text: | # keep me\n  old\nnext: 1\n",
			edits: []Edit{Set(path(Key("text")), String("new\n"))},
			want:  "text: | # keep me\n  new\nnext: 1\n",
		},
	})
}

// TestDeleteCommentRules: the comment block directly above a deleted key (no
// blank line between, same indentation) goes with the key. So do the comment
// at the end of its last line and deeper-indented comment lines directly
// below. A comment set apart by a blank line stays.
func TestDeleteCommentRules(t *testing.T) {
	runCases(t, []editCase{
		{
			name:  "comment block directly above goes with the key",
			src:   "a: 1\n# about b\n# more about b\nb: 2\nc: 3\n",
			edits: []Edit{Delete(path(Key("b")))},
			want:  "a: 1\nc: 3\n",
		},
		{
			name:  "comment above a blank line stays",
			src:   "a: 1\n# a section heading\n\nb: 2\nc: 3\n",
			edits: []Edit{Delete(path(Key("b")))},
			want:  "a: 1\n# a section heading\n\nc: 3\n",
		},
		{
			name:  "line comment and deeper comment below go with the key",
			src:   "a: 1\nb: # about b\n  x: 1\n  # still inside b\nc: 3\n",
			edits: []Edit{Delete(path(Key("b")))},
			want:  "a: 1\nc: 3\n",
		},
		{
			name:  "comment above at another indentation stays",
			src:   "a:\n  x: 1\n  # the end of a\nb: 2\nc: 3\n",
			edits: []Edit{Delete(path(Key("b")))},
			want:  "a:\n  x: 1\n  # the end of a\nc: 3\n",
		},
		{
			name:  "comment below at the same indentation stays",
			src:   "a: 1\nb: 2\n# about c\nc: 3\n",
			edits: []Edit{Delete(path(Key("b")))},
			want:  "a: 1\n# about c\nc: 3\n",
		},
		{
			name:  "a line that looks like a comment inside the previous scalar is not taken",
			src:   "a: \"one\n# two\"\nb: 2\nc: 3\n",
			edits: []Edit{Delete(path(Key("b")))},
			want:  "a: \"one\n# two\"\nc: 3\n",
		},
		{
			name:  "nested key with its comment",
			src:   "units:\n  - id: a\n    # reviewed by hand\n    x-dkcp-review: draft\n    path: a.md\n",
			edits: []Edit{Delete(path(Key("units"), ID("a"), Key("x-dkcp-review")))},
			want:  "units:\n  - id: a\n    path: a.md\n",
		},
	})
}

// TestBlockScalars: | and > values, with chomping and indentation
// indicators, as the value being replaced.
func TestBlockScalars(t *testing.T) {
	runCases(t, []editCase{
		{
			name:  "literal replaced by literal",
			src:   "description: |\n  old line one\n  old line two\nnext: 1\n",
			edits: []Edit{Set(path(Key("description")), String("new one\nnew two\nnew three\n"))},
			want:  "description: |\n  new one\n  new two\n  new three\nnext: 1\n",
		},
		{
			name:  "chomping indicator follows the new value",
			src:   "description: |\n  old\nnext: 1\n",
			edits: []Edit{Set(path(Key("description")), String("no final line break"))},
			want:  "description: |-\n  no final line break\nnext: 1\n",
		},
		{
			name:  "strip indicator removed when the new value ends with a line break",
			src:   "description: |-\n  old\nnext: 1\n",
			edits: []Edit{Set(path(Key("description")), String("a\nb\n"))},
			want:  "description: |\n  a\n  b\nnext: 1\n",
		},
		{
			name:  "a block that ends the file with no line break keeps its header when written back",
			src:   "a: 1\ndescription: |\n  text",
			edits: []Edit{Set(path(Key("description")), String("other")), Set(path(Key("a")), Int(2))},
			want:  "a: 2\ndescription: |\n  other",
		},
		{
			name:  "a key added after a block that ends the file with no line break: the block becomes strip",
			src:   "description: |\n  text",
			edits: []Edit{Set(path(Key("next")), Int(1)), Set(path(Key("last")), Int(2))},
			want:  "description: |-\n  text\nnext: 1\nlast: 2",
		},
		{
			name:  "an item appended after a kept block with an indentation indicator and no line break",
			src:   "- a\n- >+2\n   text",
			edits: []Edit{Append(nil, String("b"))},
			want:  "- a\n- >2-\n   text\n- b",
		},
		{
			name:  "indentation indicator kept, with its content indentation",
			src:   "description: |2-\n    indented first line\n  second\nnext: 1\n",
			edits: []Edit{Set(path(Key("description")), String("  also indented\nplain"))},
			want:  "description: |2-\n    also indented\n  plain\nnext: 1\n",
		},
		{
			name:  "indicators in the other order are kept as written",
			src:   "description: |-2\n    indented\nnext: 1\n",
			edits: []Edit{Set(path(Key("description")), String("x"))},
			want:  "description: |-2\n  x\nnext: 1\n",
		},
		{
			name:  "folded stays folded for one paragraph",
			src:   "description: >\n  old text that was\n  folded over lines\nnext: 1\n",
			edits: []Edit{Set(path(Key("description")), String("one new paragraph\n"))},
			want:  "description: >\n  one new paragraph\nnext: 1\n",
		},
		{
			name:  "folded becomes literal when the new value has line breaks",
			src:   "description: >-\n  old text\nnext: 1\n",
			edits: []Edit{Set(path(Key("description")), String("line one\nline two"))},
			want:  "description: |-\n  line one\n  line two\nnext: 1\n",
		},
		{
			name:  "keep chomping takes its trailing empty lines along",
			src:   "description: |+\n  old\n\n\nnext: 1\n",
			edits: []Edit{Set(path(Key("description")), String("new\n"))},
			want:  "description: |+\n  new\nnext: 1\n",
		},
		{
			name:  "keep chomping written back is unchanged",
			src:   "description: |+\n  old\n\n\nnext: 1\n",
			edits: []Edit{Set(path(Key("description")), String("old\n\n\n")), Set(path(Key("next")), Int(2))},
			want:  "description: |+\n  old\n\n\nnext: 2\n",
		},
		{
			name:  "empty lines after a clipped block stay",
			src:   "description: |\n  old\n\nnext: 1\n",
			edits: []Edit{Set(path(Key("description")), String("new\n"))},
			want:  "description: |\n  new\n\nnext: 1\n",
		},
		{
			name:  "empty line inside the new value has no indentation",
			src:   "description: |\n  old\nnext: 1\n",
			edits: []Edit{Set(path(Key("description")), String("one\n\ntwo\n"))},
			want:  "description: |\n  one\n\n  two\nnext: 1\n",
		},
		{
			name:  "a value with no block form is written quoted on the key's line",
			src:   "description: |\n  old\n  lines\nnext: 1\n",
			edits: []Edit{Set(path(Key("description")), String("trailing space \nhere\n"))},
			want:  "description: \"trailing space \\nhere\\n\"\nnext: 1\n",
		},
		{
			name:  "block scalar in a sequence item",
			src:   "notes:\n  - |\n    old\n  - last\n",
			edits: []Edit{Set(path(Key("notes"), Index(0)), String("new\ntext\n"))},
			want:  "notes:\n  - |\n    new\n    text\n  - last\n",
		},
		{
			name:  "block scalar at the end of a file without a final line break",
			src:   "description: |-\n  old",
			edits: []Edit{Set(path(Key("description")), String("new"))},
			want:  "description: |-\n  new",
		},
		{
			name:  "a line less indented than the content ends the block",
			src:   "a: |\n    text\n  # a comment, not content\nb: 1\n",
			edits: []Edit{Set(path(Key("a")), String("new\n"))},
			want:  "a: |\n    new\n  # a comment, not content\nb: 1\n",
		},
		{
			name:  "inserting a string with line breaks writes a literal block",
			src:   "id: a\n",
			edits: []Edit{Set(path(Key("description")), String("one\ntwo\n"))},
			want:  "id: a\ndescription: |\n  one\n  two\n",
		},
	})
}

// TestMultiLineScalars: plain and quoted scalars that run over several lines.
func TestMultiLineScalars(t *testing.T) {
	runCases(t, []editCase{
		{
			name:  "multi-line plain scalar",
			src:   "intent: how do I\n  deploy this\n\n  thing\nnext: 1\n",
			edits: []Edit{Set(path(Key("intent")), String("short"))},
			want:  "intent: short\nnext: 1\n",
		},
		{
			name:  "multi-line plain scalar with trailing spaces and a comment after it",
			src:   "intent: one  \n  two # why\nnext: 1\n",
			edits: []Edit{Set(path(Key("intent")), String("short"))},
			want:  "intent: short # why\nnext: 1\n",
		},
		{
			name:  "multi-line double-quoted scalar",
			src:   "intent: \"how do I\n  deploy \\\n  this\"   # c\nnext: 1\n",
			edits: []Edit{Set(path(Key("intent")), String("short"))},
			want:  "intent: \"short\"   # c\nnext: 1\n",
		},
		{
			name:  "multi-line single-quoted scalar",
			src:   "intent: 'it''s\n  long'\nnext: 1\n",
			edits: []Edit{Set(path(Key("intent")), String("short"))},
			want:  "intent: 'short'\nnext: 1\n",
		},
		{
			name:  "the key after a multi-line scalar",
			src:   "intent: one\n  two\nnext: 1\n",
			edits: []Edit{Set(path(Key("next")), Int(2))},
			want:  "intent: one\n  two\nnext: 2\n",
		},
		{
			name:  "delete a key with a multi-line value",
			src:   "a: 1\nintent: one\n  two\nnext: 1\n",
			edits: []Edit{Delete(path(Key("intent")))},
			want:  "a: 1\nnext: 1\n",
		},
	})
}

// TestFlowCollections: flow sequences and mappings, including an element
// inside one.
func TestFlowCollections(t *testing.T) {
	runCases(t, []editCase{
		{
			name:  "set an element of a flow sequence",
			src:   "audience: [human, agent]\n",
			edits: []Edit{Set(path(Key("audience"), Index(0)), String("developer"))},
			want:  "audience: [developer, agent]\n",
		},
		{
			name:  "a string with a comma is quoted inside a flow sequence",
			src:   "audience: [human, agent]\n",
			edits: []Edit{Set(path(Key("audience"), Index(1)), String("agent, bot"))},
			want:  "audience: [human, \"agent, bot\"]\n",
		},
		{
			name:  "set a value of a flow mapping",
			src:   "hints: {size_bytes: 10, load: lazy}\n",
			edits: []Edit{Set(path(Key("hints"), Key("size_bytes")), Int(99))},
			want:  "hints: {size_bytes: 99, load: lazy}\n",
		},
		{
			name:  "append to a flow sequence",
			src:   "audience: [human, agent]  # who reads it\n",
			edits: []Edit{Append(path(Key("audience")), String("operator"))},
			want:  "audience: [human, agent, operator]  # who reads it\n",
		},
		{
			name:  "append keeps the separator the sequence uses",
			src:   "audience: [human,agent]\n",
			edits: []Edit{Append(path(Key("audience")), String("operator"))},
			want:  "audience: [human,agent,operator]\n",
		},
		{
			name:  "append to a flow sequence with one item to a line",
			src:   "audience: [\n  human,\n  agent\n]\n",
			edits: []Edit{Append(path(Key("audience")), String("operator"))},
			want:  "audience: [\n  human,\n  agent,\n  operator\n]\n",
		},
		{
			name:  "insert a key into a flow mapping",
			src:   "hints: {size_bytes: 10}\n",
			edits: []Edit{Set(path(Key("hints"), Key("token_estimate")), Int(3))},
			want:  "hints: {size_bytes: 10, token_estimate: 3}\n",
		},
		{
			name:  "delete the first key of a flow mapping",
			src:   "hints: {a: 1, b: 2, c: 3}\n",
			edits: []Edit{Delete(path(Key("hints"), Key("a")))},
			want:  "hints: {b: 2, c: 3}\n",
		},
		{
			name:  "delete the last key of a flow mapping",
			src:   "hints: {a: 1, b: 2, c: 3}\n",
			edits: []Edit{Delete(path(Key("hints"), Key("c")))},
			want:  "hints: {a: 1, b: 2}\n",
		},
		{
			name:  "delete the only key of a flow mapping",
			src:   "hints: { a: 1 }\n",
			edits: []Edit{Delete(path(Key("hints"), Key("a")))},
			want:  "hints: { }\n",
		},
		{
			name:  "replace a whole flow sequence",
			src:   "triggers: [deploy, release]  # search terms\nnext: 1\n",
			edits: []Edit{Set(path(Key("triggers")), Strings("ship", "roll out", "a, b"))},
			want:  "triggers: [ship, roll out, \"a, b\"]  # search terms\nnext: 1\n",
		},
		{
			name:  "replace a flow sequence that runs over lines",
			src:   "triggers: [deploy,\n  release]\nnext: 1\n",
			edits: []Edit{Set(path(Key("triggers")), Strings("ship"))},
			want:  "triggers: [ship]\nnext: 1\n",
		},
		{
			name:  "a comment inside a replaced flow sequence is not dropped silently",
			src:   "triggers: [deploy, # the main one\n  release]\n",
			edits: []Edit{Set(path(Key("triggers")), Strings("ship"))},
			code:  CodeCommentInSpan,
		},
		{
			name:  "a flow mapping without braces is refused",
			src:   "pairs: [a: 1, b: 2]\n",
			edits: []Edit{Set(path(Key("pairs"), Index(0), Key("c")), Int(3))},
			code:  CodeUnsupportedLayout,
		},
		{
			name:  "a value inside a flow mapping without braces can be set",
			src:   "pairs: [a: 1, b: 2]\n",
			edits: []Edit{Set(path(Key("pairs"), Index(0), Key("a")), Int(3))},
			want:  "pairs: [a: 3, b: 2]\n",
		},
	})
}

// TestAnchorsAndAliases: an edit at, inside or through an anchored node
// would change every place its alias is used, so it is refused. An edit that
// only removes a use is allowed.
func TestAnchorsAndAliases(t *testing.T) {
	const src = "defaults: &d\n  scope: global\n  audience: [human]\nunits:\n  - id: a\n    hints: *d\n  - id: b\n    name: &n shared\n    other: *n\n"
	runCases(t, []editCase{
		{
			name:  "edit inside an anchored mapping",
			src:   src,
			edits: []Edit{Set(path(Key("defaults"), Key("scope")), String("module"))},
			code:  CodeAnchored,
		},
		{
			name:  "insert into an anchored mapping",
			src:   src,
			edits: []Edit{Set(path(Key("defaults"), Key("new")), String("x"))},
			code:  CodeAnchored,
		},
		{
			name:  "replace an anchored scalar",
			src:   src,
			edits: []Edit{Set(path(Key("units"), ID("b"), Key("name")), String("x"))},
			code:  CodeAnchored,
		},
		{
			name:  "delete a key whose value is anchored",
			src:   src,
			edits: []Edit{Delete(path(Key("defaults")))},
			code:  CodeAnchored,
		},
		{
			name:  "path through an alias",
			src:   src,
			edits: []Edit{Set(path(Key("units"), ID("a"), Key("hints"), Key("scope")), String("module"))},
			code:  CodeAlias,
		},
		{
			name:  "replace an alias",
			src:   src,
			edits: []Edit{Set(path(Key("units"), ID("a"), Key("hints")), String("x"))},
			code:  CodeAlias,
		},
		{
			name:  "append to an aliased sequence",
			src:   "a: &s [x]\nb: *s\n",
			edits: []Edit{Append(path(Key("b")), String("y"))},
			code:  CodeAlias,
		},
		{
			name:  "delete a key whose value is an alias",
			src:   src,
			edits: []Edit{Delete(path(Key("units"), ID("a"), Key("hints")))},
			want:  "defaults: &d\n  scope: global\n  audience: [human]\nunits:\n  - id: a\n  - id: b\n    name: &n shared\n    other: *n\n",
		},
		{
			name:  "edit beside anchors and aliases",
			src:   src,
			edits: []Edit{Set(path(Key("units"), ID("b"), Key("id")), String("c"))},
			want:  "defaults: &d\n  scope: global\n  audience: [human]\nunits:\n  - id: a\n    hints: *d\n  - id: c\n    name: &n shared\n    other: *n\n",
		},
	})
}

// TestMergeKey: a merge key cannot be addressed or written. The keys a
// mapping writes itself can be edited; a key that only comes in through the
// merge does not exist in the file, so setting it inserts it.
func TestMergeKey(t *testing.T) {
	const src = "base: &b\n  scope: global\nunit:\n  <<: *b\n  id: a\n"
	runCases(t, []editCase{
		{
			name:  "address the merge key",
			src:   src,
			edits: []Edit{Set(path(Key("unit"), Key("<<")), String("x"))},
			code:  CodeMergeKey,
		},
		{
			name:  "delete the merge key",
			src:   src,
			edits: []Edit{Delete(path(Key("unit"), Key("<<")))},
			code:  CodeMergeKey,
		},
		{
			name:  "write a merge key",
			src:   src,
			edits: []Edit{Set(path(Key("unit"), Key("hints")), Map(F("<<", String("x"))))},
			code:  CodeMergeKey,
		},
		{
			name:  "edit a key beside the merge key",
			src:   src,
			edits: []Edit{Set(path(Key("unit"), Key("id")), String("z"))},
			want:  "base: &b\n  scope: global\nunit:\n  <<: *b\n  id: z\n",
		},
		{
			name:  "set a key that only the merge provides",
			src:   src,
			edits: []Edit{Set(path(Key("unit"), Key("scope")), String("module"))},
			want:  "base: &b\n  scope: global\nunit:\n  <<: *b\n  id: a\n  scope: module\n",
		},
	})
}

// TestDocumentMarkersAndDirectives: a document start marker, an end marker
// and a %YAML 1.1 directive are kept. The parser refuses %YAML 1.2.
func TestDocumentMarkersAndDirectives(t *testing.T) {
	runCases(t, []editCase{
		{
			name:  "document start marker",
			src:   "---\nname: old\n",
			edits: []Edit{Set(path(Key("name")), String("new")), Set(path(Key("added")), Int(1))},
			want:  "---\nname: new\nadded: 1\n",
		},
		{
			name:  "document end marker",
			src:   "---\nname: old\n...\n",
			edits: []Edit{Set(path(Key("added")), Int(1))},
			want:  "---\nname: old\nadded: 1\n...\n",
		},
		{
			name:  "YAML 1.1 directive",
			src:   "%YAML 1.1\n---\nname: old\n",
			edits: []Edit{Set(path(Key("name")), String("new"))},
			want:  "%YAML 1.1\n---\nname: new\n",
		},
		{
			name:  "delete the only key under a marker",
			src:   "---\nname: old\n",
			edits: []Edit{Delete(path(Key("name")))},
			want:  "---\n{}\n",
		},
		{
			name: "YAML 1.2 directive is refused by the parser",
			src:  "%YAML 1.2\n---\nname: old\n",
			code: CodeParse,
		},
		{
			name: "two documents",
			src:  "a: 1\n---\nb: 2\n",
			code: CodeMultipleDocuments,
		},
		{
			name: "no document",
			src:  "# only a comment\n",
			code: CodeEmptyDocument,
		},
		{
			name:  "a flow mapping on the marker's line",
			src:   "--- {a: 1}\n",
			edits: []Edit{Set(path(Key("b")), Int(2))},
			want:  "--- {a: 1, b: 2}\n",
		},
	})
}

// TestTabs: a tab as separation is kept; a tab as indentation is not YAML.
func TestTabs(t *testing.T) {
	runCases(t, []editCase{
		{
			name:  "tab between key and value, and before a comment",
			src:   "name:\told\t# c\nnext: 1\n",
			edits: []Edit{Set(path(Key("name")), String("new"))},
			want:  "name:\tnew\t# c\nnext: 1\n",
		},
		{
			name:  "tab inside a new string forces double quotes",
			src:   "name: old\n",
			edits: []Edit{Set(path(Key("name")), String("a\tb"))},
			want:  "name: \"a\\tb\"\n",
		},
		{
			name: "tab indentation",
			src:  "a:\n\tb: 1\n",
			code: CodeParse,
		},
	})
}

// TestRefusedInput: what Parse refuses before any edit.
func TestRefusedInput(t *testing.T) {
	runCases(t, []editCase{
		{name: "byte order mark", src: "\ufeffname: old\n", code: CodeBOM},
		{name: "invalid UTF-8", src: "name: \xff\n", code: CodeNotUTF8},
		{name: "lone carriage return", src: "a: 1\rb: 2\n", code: CodeLineBreak},
		{name: "next line character", src: "a: \"x\u0085y\"\n", code: CodeLineBreak},
		{name: "line separator", src: "a: \"x\u2028y\"\n", code: CodeLineBreak},
		{name: "paragraph separator", src: "a: \"x\u2029y\"\n", code: CodeLineBreak},
		{name: "not YAML", src: "a: [1, 2\n", code: CodeParse},
		{name: "empty", src: "", code: CodeEmptyDocument},
	})
	if _, err := Parse([]byte("a: " + strings.Repeat("x", MaxBytes) + "\n")); CodeOf(err) != CodeTooLarge {
		t.Errorf("an input over MaxBytes: got %v", err)
	}
}

// TestDuplicateKey: a key that appears twice is refused wherever the path
// would have to choose between the two.
func TestDuplicateKey(t *testing.T) {
	const src = "name: one\nname: two\nother:\n  x: 1\n"
	runCases(t, []editCase{
		{name: "set", src: src, edits: []Edit{Set(path(Key("name")), String("x"))}, code: CodeDuplicateKey},
		{name: "delete", src: src, edits: []Edit{Delete(path(Key("name")))}, code: CodeDuplicateKey},
		{
			name:  "in a sequence item matched by key",
			src:   "units:\n  - id: a\n    id: b\n",
			edits: []Edit{Set(path(Key("units"), ID("a"), Key("x")), Int(1))},
			code:  CodeDuplicateKey,
		},
		{
			name:  "another key of the same mapping can be edited",
			src:   src,
			edits: []Edit{Set(path(Key("other"), Key("x")), Int(2))},
			want:  "name: one\nname: two\nother:\n  x: 2\n",
		},
	})
}

// TestDeleteKey: deleting keys in every position, the last key of a mapping
// included.
func TestDeleteKey(t *testing.T) {
	runCases(t, []editCase{
		{
			name:  "key below a kept block scalar: the empty lines below the key go too, or they would join the block",
			src:   "a: |+\n  text\n\nb: 1\n\nc: 2\n",
			edits: []Edit{Delete(path(Key("b")))},
			want:  "a: |+\n  text\n\nc: 2\n",
		},
		{
			name:  "the only key of a mapping under a dash that has its line to itself",
			src:   "-\n  a: 1\n- b\n",
			edits: []Edit{Delete(path(Index(0), Key("a")))},
			want:  "- {}\n- b\n",
		},
		{
			name:  "the only key of a flow mapping, on a line of its own",
			src:   "hints: {\n  size: 1\n}  # note\nnext: 1\n",
			edits: []Edit{Delete(path(Key("hints"), Key("size")))},
			want:  "hints: {\n}  # note\nnext: 1\n",
		},
		{
			name:  "first key",
			src:   "a: 1\nb: 2\nc: 3\n",
			edits: []Edit{Delete(path(Key("a")))},
			want:  "b: 2\nc: 3\n",
		},
		{
			name:  "last key",
			src:   "a: 1\nb: 2\nc: 3\n",
			edits: []Edit{Delete(path(Key("c")))},
			want:  "a: 1\nb: 2\n",
		},
		{
			name:  "last key of a file without a final line break",
			src:   "a: 1\nb: 2",
			edits: []Edit{Delete(path(Key("b")))},
			want:  "a: 1",
		},
		{
			name:  "key with a nested block value",
			src:   "a: 1\nhints:\n  size: 1\n  list:\n    - x\n    - y\nc: 3\n",
			edits: []Edit{Delete(path(Key("hints")))},
			want:  "a: 1\nc: 3\n",
		},
		{
			name:  "key with a block scalar value",
			src:   "a: 1\ntext: |+\n  kept lines\n\nc: 3\n",
			edits: []Edit{Delete(path(Key("text")))},
			want:  "a: 1\nc: 3\n",
		},
		{
			name:  "last key of a nested mapping",
			src:   "unit:\n  id: a\n  x-dkcp-review: draft\nnext: 1\n",
			edits: []Edit{Delete(path(Key("unit"), Key("x-dkcp-review")))},
			want:  "unit:\n  id: a\nnext: 1\n",
		},
		{
			name:  "only key of a nested mapping leaves an empty mapping",
			src:   "unit:\n  id: a\n  hints:\n    size: 1 # bytes\nnext: 1\n",
			edits: []Edit{Delete(path(Key("unit"), Key("hints"), Key("size")))},
			want:  "unit:\n  id: a\n  hints: {}\nnext: 1\n",
		},
		{
			name:  "only key of the root mapping",
			src:   "# the manifest\n\nname: x\n",
			edits: []Edit{Delete(path(Key("name")))},
			want:  "# the manifest\n\n{}\n",
		},
		{
			name:  "only key of a sequence item",
			src:   "units:\n  - id: a\n  - id: b\n",
			edits: []Edit{Delete(path(Key("units"), Index(0), Key("id")))},
			want:  "units:\n  - {}\n  - id: b\n",
		},
		{
			name:  "first key of a sequence item, on the dash's line",
			src:   "units:\n  - id: a   # the id\n    path: a.md\n    scope: global\n",
			edits: []Edit{Delete(path(Key("units"), Index(0), Key("id")))},
			want:  "units:\n  - path: a.md\n    scope: global\n",
		},
		{
			name:  "first key of a sequence item with a comment before the next key",
			src:   "units:\n  - id: a\n    # about the path\n    path: a.md\n",
			edits: []Edit{Delete(path(Key("units"), Index(0), Key("id")))},
			code:  CodeCommentInSpan,
		},
		{
			name:  "only key under a parent key that carries a comment",
			src:   "hints: # computed\n  size: 1\n",
			edits: []Edit{Delete(path(Key("hints"), Key("size")))},
			code:  CodeCommentInSpan,
		},
		{
			name:  "explicit key",
			src:   "? a\n: 1\n? b\n: 2\n",
			edits: []Edit{Delete(path(Key("b")))},
			code:  CodeUnsupportedLayout,
		},
		{
			name:  "a key that does not exist",
			src:   "a: 1\n",
			edits: []Edit{Delete(path(Key("b")))},
			code:  CodePathNotFound,
		},
	})
}

// TestDeleteItem: removing a sequence item, such as a unit.
func TestDeleteItem(t *testing.T) {
	const units = "units:\n  # the first\n  - id: a\n    path: a.md\n\n  - id: b\n    path: b.md\n    # inside b\n\n  - id: c\n    path: c.md\n\nnext: 1\n"
	runCases(t, []editCase{
		{
			name:  "first unit, with its comment and the empty line after it",
			src:   units,
			edits: []Edit{Delete(path(Key("units"), ID("a")))},
			want:  "units:\n  - id: b\n    path: b.md\n    # inside b\n\n  - id: c\n    path: c.md\n\nnext: 1\n",
		},
		{
			name:  "middle unit, with one of the empty lines around it",
			src:   units,
			edits: []Edit{Delete(path(Key("units"), ID("b")))},
			want:  "units:\n  # the first\n  - id: a\n    path: a.md\n\n  - id: c\n    path: c.md\n\nnext: 1\n",
		},
		{
			name:  "last unit",
			src:   units,
			edits: []Edit{Delete(path(Key("units"), Index(2)))},
			want:  "units:\n  # the first\n  - id: a\n    path: a.md\n\n  - id: b\n    path: b.md\n    # inside b\n\nnext: 1\n",
		},
		{
			// Found by the fuzzer: the scanner cannot place the item after
			// the bare tag, so the sequence's dashes are not all known.
			name:  "first item of a sequence whose next item the scanner cannot place",
			src:   "-\n- -\n   !\n  -",
			edits: []Edit{Delete(path(Index(1), Index(0)))},
			code:  CodePositionMismatch,
		},
		{
			name:  "the only item of a flow sequence, on a line of its own",
			src:   "triggers: [\n  one\n]\nnext: 1\n",
			edits: []Edit{Delete(path(Key("triggers"), Index(0)))},
			want:  "triggers: [\n]\nnext: 1\n",
		},
		{
			name:  "the only item under a dash that has its line to itself",
			src:   "-\n  - a\n- b\n",
			edits: []Edit{Delete(path(Index(0), Index(0)))},
			want:  "- []\n- b\n",
		},
		{
			name:  "last item of a file without a final line break, with the empty lines above it",
			src:   "- a\n\n\n- b",
			edits: []Edit{Delete(path(Index(1)))},
			want:  "- a",
		},
		{
			name:  "last item of a file without a final line break, below a clipped block scalar",
			src:   "- |\n  a\n- b",
			edits: []Edit{Delete(path(Index(1)))},
			code:  CodeUnsupportedLayout,
		},
		{
			name:  "last item of a file without a final line break, below a stripped block scalar",
			src:   "- |-\n  a\n- b",
			edits: []Edit{Delete(path(Index(1)))},
			want:  "- |-\n  a",
		},
		{
			name:  "last unit, with the empty line above it, when the next key follows directly",
			src:   "units:\n  - id: a\n\n  - id: b\nnext: 1\n",
			edits: []Edit{Delete(path(Key("units"), ID("b")))},
			want:  "units:\n  - id: a\nnext: 1\n",
		},
		{
			name:  "item after a kept block scalar: the empty lines are the block's value and stay",
			src:   "notes:\n  - |+\n    a\n\n  - b\nnext: 1\n",
			edits: []Edit{Delete(path(Key("notes"), Index(1)))},
			want:  "notes:\n  - |+\n    a\n\nnext: 1\n",
		},
		{
			name:  "scalar item",
			src:   "triggers:\n  - one\n  - two # second\n  - three\n",
			edits: []Edit{Delete(path(Key("triggers"), Index(1)))},
			want:  "triggers:\n  - one\n  - three\n",
		},
		{
			name:  "last item of a file without a final line break",
			src:   "triggers:\n- one\n- two",
			edits: []Edit{Delete(path(Key("triggers"), Index(1)))},
			want:  "triggers:\n- one",
		},
		{
			name:  "only item leaves an empty sequence",
			src:   "triggers:\n  - one\nnext: 1\n",
			edits: []Edit{Delete(path(Key("triggers"), Index(0)))},
			want:  "triggers: []\nnext: 1\n",
		},
		{
			name:  "item of a flow sequence",
			src:   "audience: [human, agent, operator]\n",
			edits: []Edit{Delete(path(Key("audience"), Index(1)))},
			want:  "audience: [human, operator]\n",
		},
		{
			name:  "only item of a flow sequence",
			src:   "audience: [human]\n",
			edits: []Edit{Delete(path(Key("audience"), Index(0)))},
			want:  "audience: []\n",
		},
		{
			name:  "first item of a nested sequence, on the outer dash's line",
			src:   "rows:\n  - - a\n    - b\n  - - c\n",
			edits: []Edit{Delete(path(Key("rows"), Index(0), Index(0)))},
			want:  "rows:\n  - - b\n  - - c\n",
		},
		{
			name:  "an anchored item",
			src:   "units:\n  - &u\n    id: a\n  - *u\n",
			edits: []Edit{Delete(path(Key("units"), Index(0)))},
			code:  CodeAnchored,
		},
		{
			name:  "an item that is an alias",
			src:   "units:\n  - &u\n    id: a\n  - *u\n",
			edits: []Edit{Delete(path(Key("units"), Index(1)))},
			want:  "units:\n  - &u\n    id: a\n",
		},
	})
}

// TestInsertKey: a key that does not exist yet is added after the last entry
// of its mapping, written the way its siblings are.
func TestInsertKey(t *testing.T) {
	runCases(t, []editCase{
		{
			name:  "root mapping",
			src:   "a: 1\nb: 2\n",
			edits: []Edit{Set(path(Key("c")), Int(3))},
			want:  "a: 1\nb: 2\nc: 3\n",
		},
		{
			name:  "file without a final line break stays without one",
			src:   "a: 1\nb: 2",
			edits: []Edit{Set(path(Key("c")), Int(3))},
			want:  "a: 1\nb: 2\nc: 3",
		},
		{
			name:  "unit in a sequence, before the next unit",
			src:   "units:\n  - id: a\n    path: a.md\n\n  - id: b\n    path: b.md\n",
			edits: []Edit{Set(path(Key("units"), ID("a"), Key("content_hash")), String("sha256:00"))},
			want:  "units:\n  - id: a\n    path: a.md\n    content_hash: sha256:00\n\n  - id: b\n    path: b.md\n",
		},
		{
			name:  "after a nested block, not inside it",
			src:   "unit:\n  id: a\n  hints:\n    size: 1\nnext: 1\n",
			edits: []Edit{Set(path(Key("unit"), Key("validated")), Plain("2026-12-23"))},
			want:  "unit:\n  id: a\n  hints:\n    size: 1\n  validated: 2026-12-23\nnext: 1\n",
		},
		{
			name:  "after the last line's comment",
			src:   "a: 1\nb: 2 # two\n",
			edits: []Edit{Set(path(Key("c")), Int(3))},
			want:  "a: 1\nb: 2 # two\nc: 3\n",
		},
		{
			name:  "after a block scalar that keeps its trailing lines",
			src:   "a: |+\n  text\n\nb: 1\n",
			edits: []Edit{Set(path(Key("c")), Int(3))},
			want:  "a: |+\n  text\n\nb: 1\nc: 3\n",
		},
		{
			name:  "missing parents are created as nested mappings",
			src:   "units:\n  - id: a\n    path: a.md\n",
			edits: []Edit{Set(path(Key("units"), ID("a"), Key("hints"), Key("size_bytes")), Int(10))},
			want:  "units:\n  - id: a\n    path: a.md\n    hints:\n      size_bytes: 10\n",
		},
		{
			name:  "nested mapping follows the file's four-space indentation",
			src:   "entity:\n    name: x\nunits:\n    - id: a\n      path: a.md\n",
			edits: []Edit{Set(path(Key("units"), ID("a"), Key("hints")), Map(F("size_bytes", Int(10)), F("load", String("lazy"))))},
			want:  "entity:\n    name: x\nunits:\n    - id: a\n      path: a.md\n      hints:\n          size_bytes: 10\n          load: lazy\n",
		},
		{
			name:  "sequence not indented under its key, like the file's others",
			src:   "units:\n- id: a\n  triggers:\n  - one\n- id: b\n",
			edits: []Edit{Set(path(Key("units"), ID("b"), Key("triggers")), Strings("x", "z"))},
			want:  "units:\n- id: a\n  triggers:\n  - one\n- id: b\n  triggers:\n  - x\n  - z\n",
		},
		{
			name:  "sequence indented under its key, like the file's others",
			src:   "units:\n  - id: a\n    triggers:\n      - one\n  - id: b\n",
			edits: []Edit{Set(path(Key("units"), ID("b"), Key("triggers")), Strings("x", "z"))},
			want:  "units:\n  - id: a\n    triggers:\n      - one\n  - id: b\n    triggers:\n      - x\n      - z\n",
		},
		{
			name:  "sequence in flow style where the sibling units write it so",
			src:   "units:\n  - id: a\n    audience: [human, agent]\n  - id: b\n",
			edits: []Edit{Set(path(Key("units"), ID("b"), Key("audience")), Strings("agent"))},
			want:  "units:\n  - id: a\n    audience: [human, agent]\n  - id: b\n    audience: [agent]\n",
		},
		{
			name:  "into an empty mapping written {}",
			src:   "unit:\n  id: a\n  hints: {}\nnext: 1\n",
			edits: []Edit{Set(path(Key("unit"), Key("hints"), Key("size_bytes")), Int(10))},
			want:  "unit:\n  id: a\n  hints:\n    size_bytes: 10\nnext: 1\n",
		},
		{
			name:  "into an empty mapping with a comment after it, which stays in flow style",
			src:   "hints: {} # none yet\n",
			edits: []Edit{Set(path(Key("hints"), Key("size_bytes")), Int(10))},
			want:  "hints: {size_bytes: 10} # none yet\n",
		},
		{
			name:  "two keys into one mapping keep their order",
			src:   "a: 1\n",
			edits: []Edit{Set(path(Key("b")), Int(2)), Set(path(Key("c")), Int(3))},
			want:  "a: 1\nb: 2\nc: 3\n",
		},
		{
			name:  "a key that needs quotes",
			src:   "a: 1\n",
			edits: []Edit{Set(path(Key("yes")), Int(2)), Set(path(Key("a: b")), Int(3))},
			want:  "a: 1\n\"yes\": 2\n\"a: b\": 3\n",
		},
		{
			name:  "into a mapping with explicit keys",
			src:   "? a\n: 1\n",
			edits: []Edit{Set(path(Key("b")), Int(2))},
			code:  CodeUnsupportedLayout,
		},
		{
			name:  "under a scalar",
			src:   "a: 1\n",
			edits: []Edit{Set(path(Key("a"), Key("b")), Int(2))},
			code:  CodeNotMapping,
		},
	})
}

// TestAppend: adding an item to a sequence, the empty sequence written []
// included.
func TestAppend(t *testing.T) {
	unit := Map(F("id", String("c")), F("path", String("docs/c.md")), F("triggers", Strings("x", "z")))
	runCases(t, []editCase{
		{
			name:  "scalar item",
			src:   "triggers:\n  - one\n  - two\nnext: 1\n",
			edits: []Edit{Append(path(Key("triggers")), String("three"))},
			want:  "triggers:\n  - one\n  - two\n  - three\nnext: 1\n",
		},
		{
			name:  "unit, set apart by an empty line like the others",
			src:   "units:\n  - id: a\n    path: docs/a.md\n\n  - id: b\n    path: docs/b.md\n\nnext: 1\n",
			edits: []Edit{Append(path(Key("units")), unit)},
			want:  "units:\n  - id: a\n    path: docs/a.md\n\n  - id: b\n    path: docs/b.md\n\n  - id: c\n    path: docs/c.md\n    triggers:\n      - x\n      - z\n\nnext: 1\n",
		},
		{
			name:  "no empty line after a kept block scalar: it would become part of the value",
			src:   "notes:\n  - |+\n    a\n\n  - |+\n    b\nnext: 1\n",
			edits: []Edit{Append(path(Key("notes")), String("c"))},
			want:  "notes:\n  - |+\n    a\n\n  - |+\n    b\n  - c\nnext: 1\n",
		},
		{
			name:  "unit, quoted like the same key in the other units",
			src:   "units:\n  - id: a\n    path: \"docs/a.md\"\n    triggers: [\"one\"]\n",
			edits: []Edit{Append(path(Key("units")), unit)},
			want:  "units:\n  - id: a\n    path: \"docs/a.md\"\n    triggers: [\"one\"]\n  - id: c\n    path: \"docs/c.md\"\n    triggers: [\"x\", \"z\"]\n",
		},
		{
			name:  "sequence at the end of a file without a final line break",
			src:   "triggers:\n- one",
			edits: []Edit{Append(path(Key("triggers")), String("two"))},
			want:  "triggers:\n- one\n- two",
		},
		{
			name:  "empty sequence written [] becomes a block sequence",
			src:   "units: []\nnext: 1\n",
			edits: []Edit{Append(path(Key("units")), Map(F("id", String("a")), F("path", String("a.md"))))},
			want:  "units:\n  - id: a\n    path: a.md\nnext: 1\n",
		},
		{
			name:  "empty sequence stays in flow style where the file writes scalars so",
			src:   "units:\n  - id: a\n    audience: [human, agent]\n  - id: b\n    audience: []\n",
			edits: []Edit{Append(path(Key("units"), ID("b"), Key("audience")), String("agent"))},
			want:  "units:\n  - id: a\n    audience: [human, agent]\n  - id: b\n    audience: [agent]\n",
		},
		{
			name:  "empty sequence with a comment after it stays in flow style",
			src:   "triggers: []  # none yet\n",
			edits: []Edit{Append(path(Key("triggers")), String("one"))},
			want:  "triggers: [one]  # none yet\n",
		},
		{
			name:  "empty sequence at the end of a file without a final line break",
			src:   "triggers: []",
			edits: []Edit{Append(path(Key("triggers")), String("one"))},
			want:  "triggers:\n  - one",
		},
		{
			name:  "not a sequence",
			src:   "triggers: one\n",
			edits: []Edit{Append(path(Key("triggers")), String("two"))},
			code:  CodeNotSequence,
		},
		{
			name: "append and insert at the same place land in the right order",
			src:  "units:\n  - id: a\n    hints:\n      size: 1\n",
			edits: []Edit{
				Set(path(Key("version")), String("1.0")),
				Append(path(Key("units")), Map(F("id", String("b")))),
				Set(path(Key("units"), ID("a"), Key("scope")), String("global")),
				Set(path(Key("units"), ID("a"), Key("hints"), Key("load")), String("lazy")),
			},
			want: "units:\n  - id: a\n    hints:\n      size: 1\n      load: lazy\n    scope: global\n  - id: b\nversion: \"1.0\"\n",
		},
	})
}

// TestReplaceCollections: a whole sequence of scalars (triggers) and a
// nested mapping (hints) replaced in the style they had.
func TestReplaceCollections(t *testing.T) {
	runCases(t, []editCase{
		{
			name:  "block sequence",
			src:   "triggers:\n  - one\n  - two # second\nnext: 1\n",
			edits: []Edit{Set(path(Key("triggers")), Strings("a", "b", "c"))},
			want:  "triggers:\n  - a\n  - b\n  - c # second\nnext: 1\n",
		},
		{
			name:  "block sequence to empty",
			src:   "triggers:\n  - one\n  - two\nnext: 1\n",
			edits: []Edit{Set(path(Key("triggers")), Strings())},
			want:  "triggers: []\nnext: 1\n",
		},
		{
			name:  "block mapping",
			src:   "unit:\n  hints:\n    size_bytes: 1\n    token_estimate: 1\n  id: a\n",
			edits: []Edit{Set(path(Key("unit"), Key("hints")), Map(F("size_bytes", Int(8)), F("token_estimate", Int(2)), F("token_estimate_method", String("estimated"))))},
			want:  "unit:\n  hints:\n    size_bytes: 8\n    token_estimate: 2\n    token_estimate_method: estimated\n  id: a\n",
		},
		{
			name:  "scalar by a sequence",
			src:   "audience: human\nnext: 1\n",
			edits: []Edit{Set(path(Key("audience")), Strings("human", "agent"))},
			want:  "audience:\n  - human\n  - agent\nnext: 1\n",
		},
		{
			name:  "sequence by a scalar",
			src:   "audience:\n  - human\n  - agent\nnext: 1\n",
			edits: []Edit{Set(path(Key("audience")), String("human"))},
			want:  "audience: human\nnext: 1\n",
		},
		{
			name:  "strings quoted like the ones they replace",
			src:   "triggers:\n  - \"one\"\n  - \"two\"\n",
			edits: []Edit{Set(path(Key("triggers")), Strings("a"))},
			want:  "triggers:\n  - \"a\"\n",
		},
		{
			name:  "item of a block sequence by a mapping",
			src:   "units:\n  - old\n  - id: b\n",
			edits: []Edit{Set(path(Key("units"), Index(0)), Map(F("id", String("a")), F("path", String("a.md"))))},
			want:  "units:\n  - id: a\n    path: a.md\n  - id: b\n",
		},
		{
			name:  "a comment inside the replaced block is not dropped silently",
			src:   "triggers:\n  - one\n  # keep this in mind\n  - two\n",
			edits: []Edit{Set(path(Key("triggers")), Strings("a"))},
			code:  CodeCommentInSpan,
		},
		{
			name:  "a comment on the key's line would move",
			src:   "audience: human # who\nnext: 1\n",
			edits: []Edit{Set(path(Key("audience")), Strings("human", "agent"))},
			code:  CodeCommentInSpan,
		},
		{
			name:  "the root",
			src:   "a: 1\n",
			edits: []Edit{Set(path(Key("a")), Map())},
			want:  "a: {}\n",
		},
	})
}

// TestQuoting: a new string is quoted the way its siblings are, and a string
// that some YAML reader would take for another type is always quoted.
func TestQuoting(t *testing.T) {
	for _, s := range []string{
		"yes", "No", "on", "OFF", "y", "true", "False", "null", "~", "Null",
		"1", "-1", "+1", "1.10", ".5", "1e3", "0x1F", "0o14", "014", "1_000", "12:30:00", ".inf", "-.INF", ".NaN",
		"2026-02-28", "2026-02-28T10:00:00Z", "2026-02-28 10:00:00", "<<", "=",
		"*star", "&amp", "!bang", "#hash", "a: b", "a #b", "- item", "-", "?", "? q", ":x", "x:",
		"[a]", "{a}", "'q", "\"q", "%p", "@at", "`tick", "|", ">", " lead", "trail ", "",
		"---", "...", "a\tb", "\u00a0", "caf\u00e9: x",
		// Characters that nobody sees: format characters, and variation selectors other than those of an emoji.
		"a\u00adb", "a\u200bb", "a\ufeffb", "\u06001", "k\u180b", "\u845b\U000e0100",
	} {
		t.Run("always quoted/"+s, func(t *testing.T) {
			src := "name: old\nflow: [x]\n"
			f, err := Parse([]byte(src))
			if err != nil {
				t.Fatal(err)
			}
			out, err := f.Apply(Set(path(Key("name")), String(s)), Set(path(Key("flow"), Index(0)), String(s)), Set(path(Key("new")), String(s)))
			if err != nil {
				t.Fatalf("Apply: %v", err)
			}
			// \u00a0 (no-break space) is an ordinary character and stays plain.
			quoted := strings.Count(string(out), "\"")
			if s == "\u00a0" {
				if quoted != 0 {
					t.Fatalf("%q was quoted: %s", s, out)
				}
				return
			}
			if quoted < 6 {
				t.Fatalf("%q was written plain somewhere:\n%s", s, out)
			}
		})
	}
	runCases(t, []editCase{
		{
			name:  "plain where it is safe",
			src:   "id: a\n",
			edits: []Edit{Set(path(Key("intent")), String("How do I deploy, and where?")), Set(path(Key("path")), String("docs/a-b_c.md")), Set(path(Key("ref")), String("2fa-guide"))},
			want:  "id: a\nintent: How do I deploy, and where?\npath: docs/a-b_c.md\nref: 2fa-guide\n",
		},
		{
			name:  "quoted where the same key is quoted in the other units",
			src:   "units:\n  - id: a\n    intent: \"What is a?\"\n  - id: b\n",
			edits: []Edit{Set(path(Key("units"), ID("b"), Key("intent")), String("What is b?"))},
			want:  "units:\n  - id: a\n    intent: \"What is a?\"\n  - id: b\n    intent: \"What is b?\"\n",
		},
		{
			name:  "single quotes where the siblings use them",
			src:   "name: 'x'\nkind: 'y'\n",
			edits: []Edit{Set(path(Key("more")), String("z"))},
			want:  "name: 'x'\nkind: 'y'\nmore: 'z'\n",
		},
		{
			name:  "single quotes for a string that needs quoting, in a file that uses them",
			src:   "name: 'x'\nplain: y\n",
			edits: []Edit{Set(path(Key("more")), String("yes"))},
			want:  "name: 'x'\nplain: y\nmore: 'yes'\n",
		},
		{
			name:  "a sibling quoted only because it must be does not force quotes",
			src:   "version: \"1.0\"\nname: x\n",
			edits: []Edit{Set(path(Key("more")), String("z"))},
			want:  "version: \"1.0\"\nname: x\nmore: z\n",
		},
		{
			name:  "a plain scalar that would change type is replaced quoted",
			src:   "deprecated: no\n",
			edits: []Edit{Set(path(Key("deprecated")), String("yes"))},
			want:  "deprecated: \"yes\"\n",
		},
		{
			name:  "a file written like JSON gets its new keys and strings quoted",
			src:   "{\"id\": \"a\", \"hints\": {\"size\": 1}}\n",
			edits: []Edit{Set(path(Key("path")), String("a.md")), Set(path(Key("hints"), Key("load")), String("lazy"))},
			want:  "{\"id\": \"a\", \"hints\": {\"size\": 1, \"load\": \"lazy\"}, \"path\": \"a.md\"}\n",
		},
		{
			name:  "an invalid plain scalar",
			src:   "a: 1\n",
			edits: []Edit{Set(path(Key("a")), Plain("x: y"))},
			code:  CodeInvalidValue,
		},
		{
			name:  "the zero Value",
			src:   "a: 1\n",
			edits: []Edit{Set(path(Key("a")), Value{})},
			code:  CodeInvalidValue,
		},
		{
			name:  "a string that is not UTF-8",
			src:   "a: 1\n",
			edits: []Edit{Set(path(Key("a")), String("\xff"))},
			code:  CodeInvalidValue,
		},
	})
}

// TestNonASCII: the parser reports columns in characters, not bytes. Edits
// after multi-byte characters on the same line land on the right bytes.
func TestNonASCII(t *testing.T) {
	runCases(t, []editCase{
		{
			name:  "value after a multi-byte key",
			src:   "navn\u00e6\u00f8\u00e5: gammel\n",
			edits: []Edit{Set(path(Key("navn\u00e6\u00f8\u00e5")), String("ny"))},
			want:  "navn\u00e6\u00f8\u00e5: ny\n",
		},
		{
			name:  "flow items after multi-byte characters",
			src:   "tags: [bl\u00e5b\u00e6r, \u65e5\u672c\u8a9e, \U0001F600, last]  # \u00e6\n",
			edits: []Edit{Set(path(Key("tags"), Index(3)), String("sist")), Set(path(Key("tags"), Index(1)), String("\u4e2d\u6587"))},
			want:  "tags: [bl\u00e5b\u00e6r, \u4e2d\u6587, \U0001F600, sist]  # \u00e6\n",
		},
		{
			name:  "multi-byte characters in a quoted value and its comment",
			src:   "intent: \"Hva er d\u00f8gnrytme?\" # sp\u00f8rsm\u00e5l\nscope: global\n",
			edits: []Edit{Set(path(Key("intent")), String("Hvor er \u00e6rlighet?")), Set(path(Key("scope")), String("module"))},
			want:  "intent: \"Hvor er \u00e6rlighet?\" # sp\u00f8rsm\u00e5l\nscope: module\n",
		},
		{
			name:  "multi-byte block scalar content",
			src:   "tekst: |\n  bl\u00e5b\u00e6rsyltet\u00f8y\n  \u65e5\u672c\nnext: 1\n",
			edits: []Edit{Set(path(Key("next")), Int(2))},
			want:  "tekst: |\n  bl\u00e5b\u00e6rsyltet\u00f8y\n  \u65e5\u672c\nnext: 2\n",
		},
		{
			name:  "new non-ASCII text is written as it is, not escaped",
			src:   "a: 1\n",
			edits: []Edit{Set(path(Key("navn")), String("\u00c6r\u00f8 \U0001F600")), Set(path(Key("q")), String("\u00e6: \u00f8"))},
			want:  "a: 1\nnavn: \u00c6r\u00f8 \U0001F600\nq: \"\u00e6: \u00f8\"\n",
		},
	})
}

// TestLineEndings: CRLF is kept and new lines use it; the final line break
// stays present or absent; no trailing white space appears.
func TestLineEndings(t *testing.T) {
	runCases(t, []editCase{
		{
			name:  "CRLF scalar",
			src:   "a: 1\r\nb: 2\r\n",
			edits: []Edit{Set(path(Key("a")), Int(9))},
			want:  "a: 9\r\nb: 2\r\n",
		},
		{
			name: "CRLF insert, append and block",
			src:  "units:\r\n  - id: a\r\n    text: |\r\n      old\r\n",
			edits: []Edit{
				Set(path(Key("units"), ID("a"), Key("hints")), Map(F("size_bytes", Int(1)))),
				Set(path(Key("units"), ID("a"), Key("text")), String("new\nlines\n")),
				Append(path(Key("units")), Map(F("id", String("b")))),
			},
			want: "units:\r\n  - id: a\r\n    text: |\r\n      new\r\n      lines\r\n    hints:\r\n      size_bytes: 1\r\n  - id: b\r\n",
		},
		{
			name:  "CRLF multi-line plain scalar and the key after it",
			src:   "intent: one\r\n  two\r\n\r\n  three\r\nnext: 1\r\n",
			edits: []Edit{Set(path(Key("intent")), String("short")), Set(path(Key("next")), Int(2))},
			want:  "intent: short\r\nnext: 2\r\n",
		},
		{
			name:  "mixed line endings: each line keeps its own, new lines use the more common one",
			src:   "a: 1\r\nb: 2\nc: 3\r\n",
			edits: []Edit{Set(path(Key("b")), Int(9)), Set(path(Key("d")), Int(4))},
			want:  "a: 1\r\nb: 9\nc: 3\r\nd: 4\r\n",
		},
		{
			name:  "CRLF delete",
			src:   "a: 1\r\n# about b\r\nb: 2\r\nc: 3",
			edits: []Edit{Delete(path(Key("b")))},
			want:  "a: 1\r\nc: 3",
		},
		{
			name:  "CRLF delete of the last line, which has no line break",
			src:   "a: 1\r\n# about b\r\nb: 2\r\nc: 3",
			edits: []Edit{Delete(path(Key("c")))},
			want:  "a: 1\r\n# about b\r\nb: 2",
		},
		{
			name:  "the last two lines of a file without a final line break, in one go",
			src:   "a: 1\nb: 2\nc: 3",
			edits: []Edit{Delete(path(Key("b"))), Delete(path(Key("c")))},
			want:  "a: 1",
		},
		{
			name:  "the last three lines, CRLF",
			src:   "a: 1\r\nb: 2\r\nc: 3\r\nd: 4",
			edits: []Edit{Delete(path(Key("d"))), Delete(path(Key("b"))), Delete(path(Key("c")))},
			want:  "a: 1",
		},
		{
			name:  "the last two lines, with comments and an empty line above",
			src:   "a: 1 # one\n\n# about b\nb: 2\n# about c\nc: 3",
			edits: []Edit{Delete(path(Key("b"))), Delete(path(Key("c")))},
			want:  "a: 1 # one",
		},
		{
			name:  "the last two lines, with a line added",
			src:   "a: 1\nb: 2\nc: 3",
			edits: []Edit{Delete(path(Key("b"))), Delete(path(Key("c"))), Set(path(Key("d")), Int(4))},
			want:  "a: 1\nd: 4",
		},
		{
			name:  "the last key of an item and the item after it",
			src:   "u:\n  - a: 1\n    b: 2\n  - c: 3",
			edits: []Edit{Delete(path(Key("u"), Index(0), Key("b"))), Delete(path(Key("u"), Index(1)))},
			want:  "u:\n  - a: 1",
		},
		{
			name:  "the last two lines below a block scalar",
			src:   "a: |\n  x\nb: 2\nc: 3",
			edits: []Edit{Delete(path(Key("b"))), Delete(path(Key("c")))},
			code:  CodeUnsupportedLayout,
		},
		{
			name:  "every line, one by one",
			src:   "a: 1\nb: 2",
			edits: []Edit{Delete(path(Key("a"))), Delete(path(Key("b")))},
			code:  CodeUnsupportedLayout,
		},
		{
			name:  "the same line twice",
			src:   "a: 1\nb: 2",
			edits: []Edit{Delete(path(Key("b"))), Delete(path(Key("b")))},
			code:  CodeOverlap,
		},
		{
			name:  "white space after an absent value does not end up behind a block",
			src:   "hints: \nnext: 1\n",
			edits: []Edit{Set(path(Key("hints")), Map(F("a", Int(1))))},
			want:  "hints:\n  a: 1\nnext: 1\n",
		},
		{
			name:  "white space after an absent value does not end up behind a scalar",
			src:   "name:  \nnext: 1\n",
			edits: []Edit{Set(path(Key("name")), String("x"))},
			want:  "name: x\nnext: 1\n",
		},
		{
			name:  "a string with a line break is never plain",
			src:   "a: old\nflow: [x]\n",
			edits: []Edit{Set(path(Key("a")), String("line\nbreak")), Set(path(Key("flow"), Index(0)), String("line\nbreak")), Set(path(Key("new")), String("line\nbreak"))},
			want:  "a: \"line\\nbreak\"\nflow: [\"line\\nbreak\"]\nnew: |-\n  line\n  break\n",
		},
		{
			name:  "flow indicators inside a string are plain in a block, quoted in a flow collection",
			src:   "a: old\nflow: [x]\n",
			edits: []Edit{Set(path(Key("a")), String("a,b]")), Set(path(Key("flow"), Index(0)), String("a,b]"))},
			want:  "a: a,b]\nflow: [\"a,b]\"]\n",
		},
	})
}

// TestApplyRules: overlapping and contradicting edits, and the paths that
// name nothing.
func TestApplyRules(t *testing.T) {
	const src = "units:\n  - id: a\n    hints:\n      size: 1\n  - id: b\n"
	runCases(t, []editCase{
		{
			name:  "every item of a sequence deleted in one Apply",
			src:   "units:\n  - id: a\n  - id: b\nnext: 1\n",
			edits: []Edit{Delete(path(Key("units"), ID("a"))), Delete(path(Key("units"), ID("b")))},
			code:  CodeConflict,
		},
		{
			name:  "the same result by setting the sequence to an empty one",
			src:   "units:\n  - id: a\n  - id: b\nnext: 1\n",
			edits: []Edit{Set(path(Key("units")), Seq())},
			want:  "units: []\nnext: 1\n",
		},
		{
			name:  "every key of a mapping deleted in one Apply",
			src:   "hints:\n  a: 1\n  b: 2\nnext: 1\n",
			edits: []Edit{Delete(path(Key("hints"), Key("a"))), Delete(path(Key("hints"), Key("b")))},
			code:  CodeConflict,
		},
		{
			name:  "the only item deleted while another is appended",
			src:   "units:\n  - id: a\nnext: 1\n",
			edits: []Edit{Append(path(Key("units")), Map(F("id", String("b")))), Delete(path(Key("units"), ID("a")))},
			code:  CodeConflict,
		},
		{
			name:  "the same result by setting the sequence",
			src:   "units:\n  - id: a\nnext: 1\n",
			edits: []Edit{Set(path(Key("units")), Seq(Map(F("id", String("b")))))},
			want:  "units:\n  - id: b\nnext: 1\n",
		},
		{
			name:  "the only item of a flow sequence deleted while another is appended",
			src:   "triggers: [a]\n",
			edits: []Edit{Delete(path(Key("triggers"), Index(0))), Append(path(Key("triggers")), String("b"))},
			code:  CodeConflict,
		},
		{
			name:  "all but one item deleted, and one appended",
			src:   "units:\n  - id: a\n  - id: b\nnext: 1\n",
			edits: []Edit{Delete(path(Key("units"), ID("a"))), Delete(path(Key("units"), ID("b"))), Append(path(Key("units")), Map(F("id", String("c"))))},
			want:  "units:\n  - id: c\nnext: 1\n",
		},
		{
			name:  "two keys under the same missing parent, as two edits",
			src:   "id: a\n",
			edits: []Edit{Set(path(Key("hints"), Key("size")), Int(1)), Set(path(Key("hints"), Key("load")), Int(2))},
			code:  CodeConflict,
		},
		{
			name:  "two keys under the same missing parent, as one edit",
			src:   "id: a\n",
			edits: []Edit{Set(path(Key("hints")), Map(F("size", Int(1)), F("load", Int(2))))},
			want:  "id: a\nhints:\n  size: 1\n  load: 2\n",
		},
		{
			name:  "no edits",
			src:   src,
			edits: nil,
			want:  src,
		},
		{
			name:  "edits in any order are applied against the original positions",
			src:   src,
			edits: []Edit{Set(path(Key("units"), ID("b"), Key("id")), String("z")), Set(path(Key("units"), ID("a"), Key("hints"), Key("size")), Int(22222))},
			want:  "units:\n  - id: a\n    hints:\n      size: 22222\n  - id: z\n",
		},
		{
			name:  "the same node twice",
			src:   src,
			edits: []Edit{Set(path(Key("units"), ID("a"), Key("id")), String("x")), Set(path(Key("units"), ID("a"), Key("id")), String("y"))},
			code:  CodeOverlap,
		},
		{
			name:  "a node and the block that holds it",
			src:   src,
			edits: []Edit{Delete(path(Key("units"), ID("a"), Key("hints"))), Set(path(Key("units"), ID("a"), Key("hints"), Key("size")), Int(2))},
			code:  CodeOverlap,
		},
		{
			name:  "the same key inserted twice",
			src:   src,
			edits: []Edit{Set(path(Key("new")), Int(1)), Set(path(Key("new")), Int(2))},
			code:  CodeConflict,
		},
		{
			name:  "delete the last key and insert another in one go",
			src:   "unit:\n  id: a\n  x-dkcp-review: draft\n",
			edits: []Edit{Delete(path(Key("unit"), Key("x-dkcp-review"))), Set(path(Key("unit"), Key("validated")), Plain("2026-12-23"))},
			want:  "unit:\n  id: a\n  validated: 2026-12-23\n",
		},
		{name: "replace the root", src: src, edits: []Edit{Set(nil, Map())}, code: CodeUnsupportedOperation},
		{name: "delete the root", src: src, edits: []Edit{Delete(nil)}, code: CodeUnsupportedOperation},
		{name: "append to a root that is not a sequence", src: src, edits: []Edit{Append(nil, Int(1))}, code: CodeNotSequence},
		{
			name:  "append to the root sequence",
			src:   "- id: a\n  path: a.md\n",
			edits: []Edit{Append(nil, Map(F("id", String("b")), F("path", String("b.md"))))},
			want:  "- id: a\n  path: a.md\n- id: b\n  path: b.md\n",
		},
		{
			name:  "a root that is one scalar",
			src:   "# just a word\nhello # there\n",
			edits: []Edit{Set(nil, String("goodbye"))},
			want:  "# just a word\ngoodbye # there\n",
		},
		{name: "zero step", src: src, edits: []Edit{Set(Path{{}}, Int(1))}, code: CodeInvalidPath},
		{name: "zero edit", src: src, edits: []Edit{{}}, code: CodeUnsupportedOperation},
		{name: "index out of range", src: src, edits: []Edit{Set(path(Key("units"), Index(5), Key("id")), Int(1))}, code: CodePathNotFound},
		{name: "no item with that id", src: src, edits: []Edit{Set(path(Key("units"), ID("nope"), Key("id")), Int(1))}, code: CodePathNotFound},
		{name: "index into a mapping", src: src, edits: []Edit{Set(path(Index(0)), Int(1))}, code: CodeNotSequence},
		{name: "key into a sequence", src: src, edits: []Edit{Set(path(Key("units"), Key("id")), Int(1))}, code: CodeNotMapping},
		{
			name:  "two items with the same id",
			src:   "units:\n  - id: a\n  - id: a\n",
			edits: []Edit{Set(path(Key("units"), ID("a"), Key("x")), Int(1))},
			code:  CodeAmbiguousPath,
		},
		{
			name:  "a tagged scalar",
			src:   "a: !!str 12\n",
			edits: []Edit{Set(path(Key("a")), String("13"))},
			code:  CodeTagged,
		},
		{
			name:  "a key beside a tagged scalar",
			src:   "a: !!str 12\nb: 1\n",
			edits: []Edit{Set(path(Key("b")), Int(2)), Set(path(Key("c")), Int(3))},
			want:  "a: !!str 12\nb: 2\nc: 3\n",
		},
	})
}

// TestVerificationCatchesABadSplice: the re-parse check is what stands
// between a planner mistake and the file. A splice that changes more than
// the plan says is refused, and no bytes come back.
func TestVerificationCatchesABadSplice(t *testing.T) {
	f, err := Parse([]byte("a: 1\nb: 2\nc: 3\n"))
	if err != nil {
		t.Fatal(err)
	}
	noChange := func(*model) *Error { return nil }
	for name, s := range map[string]splice{
		"removes a key":            {start: 5, end: 10},
		"changes a value":          {start: 8, end: 9, text: "7"},
		"breaks the syntax":        {start: 1, end: 2, text: "["},
		"adds trailing space":      {start: 4, end: 4, text: " "},
		"drops the final break":    {start: 14, end: 15},
		"adds another line ending": {start: 4, end: 5, text: "\r\n"},
	} {
		out, err := f.run([]*plan{{splices: []splice{s}, mutate: noChange}})
		if CodeOf(errOrNil(err)) != CodeVerificationFailed || out != nil {
			t.Errorf("%s: got %q, %v", name, out, err)
		}
	}
}

func errOrNil(e *Error) error {
	if e == nil {
		return nil
	}
	return e
}

func TestHas(t *testing.T) {
	f, err := Parse([]byte("units:\n  - id: a\n    hints: {size: 1}\nref: &r x\nuse: *r\n"))
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]bool{
		"units":                    true,
		"units[id=a].hints.size":   true,
		"units[0].id":              true,
		"units[id=b]":              false,
		"units[id=a].hints.tokens": false,
		"units[3]":                 false,
		"nope":                     false,
	} {
		var steps Path
		switch p {
		case "units":
			steps = path(Key("units"))
		case "units[id=a].hints.size":
			steps = path(Key("units"), ID("a"), Key("hints"), Key("size"))
		case "units[0].id":
			steps = path(Key("units"), Index(0), Key("id"))
		case "units[id=b]":
			steps = path(Key("units"), ID("b"))
		case "units[id=a].hints.tokens":
			steps = path(Key("units"), ID("a"), Key("hints"), Key("tokens"))
		case "units[3]":
			steps = path(Key("units"), Index(3))
		case "nope":
			steps = path(Key("nope"))
		}
		if got := f.Has(steps); got != want {
			t.Errorf("Has(%s) = %v, expected %v", steps, got, want)
		}
	}
	if got := path(Key("units"), ID("a"), Index(2), Key("x")).String(); got != `units[id="a"][2].x` {
		t.Errorf("Path.String() = %s", got)
	}
}

// Rule: neighbours at the end of a flow collection can be deleted together,
// and the only entry goes with the comma after it. The brackets, the other
// entries and every comment stay, or the edit is refused.
func TestFlowDeletesAtTheEnd(t *testing.T) {
	key := func(k string) Edit { return Delete(path(Key("m"), Key(k))) }
	item := func(i int) Edit { return Delete(path(Key("m"), Index(i))) }
	runCases(t, []editCase{
		{name: "the last two keys", src: "m: {a: 1, b: 2, c: 3}\n", edits: []Edit{key("b"), key("c")}, want: "m: {a: 1}\n"},
		{name: "in the other order", src: "m: {a: 1, b: 2, c: 3}\n", edits: []Edit{key("c"), key("b")}, want: "m: {a: 1}\n"},
		{name: "a trailing comma stays", src: "m: {a: 1, b: 2, c: 3,}\n", edits: []Edit{key("b"), key("c")}, want: "m: {a: 1,}\n"},
		{name: "the last two and one before", src: "m: [a, b, c, d, e]\n", edits: []Edit{item(1), item(3), item(4)}, want: "m: [a, c]\n"},
		{name: "one added", src: "m: {a: 1, b: 2, c: 3}\n", edits: []Edit{key("b"), key("c"), Set(path(Key("m"), Key("d")), Int(4))}, want: "m: {a: 1, d: 4}\n"},
		{name: "on lines of their own", src: "m: {\n  a: 1,\n  b: 2,\n  c: 3\n}\n", edits: []Edit{key("b"), key("c")}, want: "m: {\n  a: 1\n}\n"},
		{name: "a comment that ends in a comma", src: "m: {\n  a: 1, # one,\n  b: 2,\n  c: 3\n}\n", edits: []Edit{key("b"), key("c")}, code: CodeCommentInSpan},
		{name: "every key, one by one", src: "m: {a: 1, b: 2}\n", edits: []Edit{key("a"), key("b")}, code: CodeOverlap},
		{name: "the only key and its comma", src: "m: {a: 1,}\n", edits: []Edit{key("a")}, want: "m: {}\n"},
		{name: "a space after the comma", src: "m: [a, ]\n", edits: []Edit{item(0)}, want: "m: []\n"},
		{name: "spaces on both sides", src: "m: { a: 1, }\n", edits: []Edit{key("a")}, want: "m: { }\n"},
		{name: "the only item and its comma, on a line of their own", src: "m: [\n  a,\n]\n", edits: []Edit{item(0)}, want: "m: [\n]\n"},
		{name: "a comment before the comma", src: "m: [\n  a # one\n  ,\n]\n", edits: []Edit{item(0)}, code: CodeCommentInSpan},
		{name: "a comment after the comma", src: "m: [\n  a, # one\n]\n", edits: []Edit{item(0)}, want: "m: [\n  # one\n]\n"},
	})
}
