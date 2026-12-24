# Findings inbox: yamledit, the minimal-edit engine

What building package `yamledit` showed: which YAML library can carry it, what can be edited exactly, what is
refused, and whether the approach is sound enough for `dkcp sync`.

The approach under test: an edit replaces a span of the original bytes and nothing else, and the result is
parsed again and compared with the intended structure before any bytes are returned.

**Verdict in one paragraph.** It works. On the 158 upstream YAML files, 43,432 scalar edits, 4,502 insert or
append round trips and 7,703 deletes were all done exactly, none refused. On 4,000 generated documents in
styles the upstream files do not use, 317,880 scalar edits and 65,998 round trips were done exactly, none
refused, and 65,206 of 66,904 deletes; the other 1,698 were refused with a code. The re-parse check is what makes
this safe: it turned every planning mistake found during development into a refusal instead of written bytes.
Section 7 says what the check does not cover and what would make the approach fail.

## 1. Library decision: `go.yaml.in/yaml/v4` v4.0.0

The root `go.mod` has one requirement, `go.yaml.in/yaml/v4 v4.0.0`. `github.com/goccy/go-yaml` was tried in a
scratch module (v1.19.2) and rejected. Both parse all 158 upstream files.

| Question | `go.yaml.in/yaml/v4` | `goccy/go-yaml` |
|---|---|---|
| Where does a node start? | `Node.Line`, `Node.Column`, 1-based, column in characters. Exact on every node of the corpus once the scanner checks them. | `Token.Position.Offset`, a 1-based character offset. It drifts: one short after a comment line, one long after a tab. |
| How often is the start right? | Every scalar of the corpus was edited at the reported start and the result verified (section 5). | 2,919 of 19,912 tokens over the corpus have an `Offset` that points at the token's first character. In upstream's own `knowledge.yaml`, 3,227 of 3,318 do not. |
| Where does a node end? | Not reported. | Not reported either. A block scalar is two tokens. |
| Can the source be rebuilt from the tokens? | Not offered. | Concatenating every token's `Origin` gives back the source for 4 of 158 files. White space is attributed irregularly and the final line break is dropped. |
| Column after a tab | A tab is one column: correct. | Column 3 where the token is at column 4. |

goccy's token stream looked like the natural base for byte-exact edits, but its offsets cannot be trusted, and
it gives no end positions either. So both libraries need the same work: find the end of every node by scanning
the source. With that work done, yaml/v4 wins on three counts: its start positions are right, it is the parser
the rest of dkcp uses (the bytes an edit is verified against are read the way the validator reads them), and
it keeps the core at one dependency.

`TestParserAssumptions` pins the yaml/v4 behaviour the scanner is built on, so an upgrade that changes one of
them fails with a clear message.

## 2. How it works

1. `Parse` refuses what cannot be placed (section 4), loads the one document into `yaml.Node`s, and measures
   every node: its start from the parser, its end by scanning. Each scan is checked against the decoded value.
   A plain scalar is matched character by character against its value, with line folding; a quoted scalar is
   scanned to its closing quote; a block scalar by its header and indentation; a flow collection to its closing
   bracket. A node that does not check out is marked, and an edit that needs it is refused with
   `position_mismatch`. Nothing is guessed.
2. An edit becomes a plan: one or more splices (`start`, `end`, new text) against the original bytes, and the
   same change applied to a model of the document's structure.
3. `Apply` sorts the splices, refuses overlaps, writes the result, parses it again and compares it with the
   model: node kinds, resolved tags, values, anchors, the name each alias refers to, and order. An alias is
   compared by its name only; the node it refers to is compared where it is anchored. It also checks that the
   final line break is as it was, that no line gained trailing white space and that no new kind of line ending
   appeared. Any difference is `edit_verification_failed` and no bytes are returned.
4. **Whatever `Apply` returns, `Parse` accepts.** The re-parse check applies every reason `Parse` has to
   refuse. The two that an edit can run into, size and depth, are refused earlier, when the edit is planned,
   with `too_large` and `too_deep`: the size of the result is computed from the splices before it is built, and
   the depth of the place, of the missing parents and of the value are added up.

## 3. What is supported

Exported API:

```go
func Parse(src []byte) (*File, error)
func (f *File) Apply(edits ...Edit) ([]byte, error)   // all edits against the original, checked by re-parsing
func (f *File) Has(p Path) bool
func (f *File) Bytes() []byte

func Set(p Path, v Value) Edit      // replace a node; insert the key, with missing parents, when it is absent
func Delete(p Path) Edit            // a mapping key with its value, or a sequence item
func Append(p Path, v Value) Edit   // add an item to a sequence

type Path []Step                    // Key("units"), Index(2), Where("id", "x"), ID("x"); empty = the root
func String(s string) Value         // also Plain, Int, Bool, Seq, Strings, Map, F
type Code string; func CodeOf(err error) Code; type Error struct{ Code; Path; Detail }
```

Operations, each with named tests in `edit_test.go` that show the exact bytes:

| Operation | Block style | Flow style |
|---|---|---|
| Set a scalar | plain, single-quoted, double-quoted, literal, folded, absent value; over several lines; with a comment after it | the same, inside `[...]` and `{...}`, also over several lines |
| Insert a missing key | after the last entry, in the indentation of its siblings; nested parents are created | before the closing brace, with the separator the mapping uses |
| Delete a key | whole lines; the only key leaves `{}` | with one separator; the only key leaves `{}` or `{ }` |
| Delete a sequence item | whole lines; the only item leaves `[]` | with one separator |
| Append an item | after the last item, with an empty line when the items are set apart by empty lines | before the closing bracket |
| Replace a sequence or mapping | from the `:` or `-` to the end of the node | from bracket to bracket |
| Fill `{}` or `[]` | becomes a block collection when it ends its line, else stays flow | stays flow |

Style is detected, never imposed:

- **Indentation.** The width of nested mappings and whether sequences are indented under their key are read
  per file, and per mapping where it has children.
- **Nearest siblings.** Where style is read from siblings, it is read from the nearest ones, at most 64. Reading
  every sibling would make each edit cost as much as the collection is long.
- **Quoting.** A new string is quoted when the same key in the sibling items, or the other items of the
  sequence, are quoted by choice. A file that quotes every key or every string (JSON written as YAML) gets new
  keys and strings quoted. The quote character follows the file.
- **Type safety.** A string that any YAML reader could take for another type is always quoted: the union of the
  YAML 1.1 and 1.2 forms of null, boolean, integer, float, sexagesimal number and timestamp, plus `<<` and `=`
  (`yes`, `No`, `y`, `1.10`, `0o14`, `1_000`, `12:30:00`, `2026-02-28`, `~`). So is a string that starts with an
  indicator, contains `: ` or ` #`, or has leading or trailing white space. `TestQuoting` lists 58 such strings.
- **Line endings.** Each line keeps its own. New lines use the file's more common one. A file without a final
  line break stays without one.
- **Block scalars.** The header is kept when the new value can be written under it (`|-2` stays `|-2`). The
  chomping indicator follows the new value. A folded scalar stays folded for a one-line value and becomes
  literal for more. A value that cannot be a block scalar is written quoted on the key's line.

Comments:

- A comment at the end of an edited line stays, with the white space before it.
- **Delete rule.** Comment lines directly above the key, at the key's indentation and with no empty line
  between, go with the key. So do the comment on the key's line and comment lines directly below that are
  indented deeper. A comment above an empty line, or at another indentation, stays.
- A comment inside a node that would be replaced as a whole is never dropped silently: the edit is refused with
  `comment_in_span`.
- An insert goes after deeper-indented comment lines that follow the last entry, so they stay with that entry.

## 4. What is refused, and why

Every refusal is an `*Error` with a stable `Code`. Messages may change; codes may not.

**The file as a whole (`Parse`)**

| Code | When | Why |
|---|---|---|
| `too_large` | over 8 MiB. Also from `Apply`: a value with more than 8 MiB of text, or a result over 8 MiB | Bounded input, and what `Apply` returns must parse. |
| `not_utf8` | invalid UTF-8 | Columns are counted in characters. |
| `bom_present` | byte order mark | The parser accepts it silently. A manifest with one is not what its author thinks it is; the validator should say so, not the editor hide it. |
| `unsupported_line_break` | a CR without LF, U+0085, U+2028, U+2029 | The parser counts each as a line break. A text editor does not. Positions would differ between the two. |
| `parse_error` | the parser refuses it | This covers tab indentation and a `%YAML 1.2` directive (section 6). |
| `multiple_documents`, `empty_document` | not exactly one document | A manifest is one document. |
| `too_deep` | nesting over 512. Also from `Apply`: the place, the missing parents and the value together reach deeper | Bounded walks, and what `Apply` returns must parse. |

**The path**

| Code | When |
|---|---|
| `path_not_found`, `not_a_mapping`, `not_a_sequence`, `invalid_path` | The path does not lead anywhere, or the node is the wrong kind for the step. |
| `ambiguous_path` | `Where`/`ID` matches more than one item. |
| `duplicate_key` | The key on the path is written twice in its mapping. Other keys of that mapping can still be edited. |

**The node**

| Code | When | Why |
|---|---|---|
| `alias_node` | the node is an alias, or the path goes through one | An edit there would change every place the anchor is used, or none of them. |
| `anchored_node` | the node carries an anchor or holds one | Replacing it removes the anchor its aliases need. A key beside an anchored node can be edited. |
| `merge_key` | `<<` is addressed or written | A key that only the merge provides can be set: it is inserted as an override. |
| `tagged_node` | the node to replace has an explicit tag | The new value would lose or wrongly keep the tag. |
| `position_mismatch` | the scanner's reading of a node does not match the parser's | Nothing is guessed. |
| `unsupported_layout` | explicit keys (`? key`), a flow mapping without braces (`[a: 1]`), a key or item that does not start its line where the edit needs whole lines, a delete of the file's last lines below a clipped or kept block scalar when the file has no final line break | Each would need bytes outside the node's own lines to change. |
| `comment_in_span` | a comment inside a replaced collection, between flow entries on the deleted side, or between a `- ` first key and the next key | The comment would be lost or moved. |
| `invalid_value` | the zero `Value`, text that is not UTF-8, `Plain` text that is not a valid plain scalar, a repeated key in `Map` | |
| `too_large`, `too_deep` | the value, or the result with it, is over a limit of `Parse` (see above) | |
| `unsupported_operation` | replace or delete the root | |

**The edits together (`Apply`)**

| Code | When |
|---|---|
| `overlapping_edits` | Two edits change the same bytes: the same node twice, or a node and a block that holds it. |
| `conflicting_edits` | The same key inserted twice (also two keys under one missing parent as two edits: use one `Set` with a `Map`); every entry of a collection deleted one by one (use `Set` with an empty `Seq()` or `Map()`; some layouts give `overlapping_edits` or `unsupported_layout`); the only entry deleted while another edit adds one. |
| `edit_verification_failed` | The re-parse check found a difference. This means a plan was wrong. A review found two inputs that reached it, and both are written correctly now: the only entry of a flow collection with a comma after it, and the value of a last `key:` together with a new line below it. No other input is known; section 5 says how hard that was tested. |

One known case of `overlapping_edits` that a caller could meet: changing the header of a block scalar that ends a file
without a final line break while adding a line after it. Do it in two calls. Deletes of neighbours at an end, the last
entries of a flow collection or the last lines of such a file, are joined into one.

## 5. Numbers

All numbers are from this branch at its last commit, on the upstream material at tag `v0.34.0`.

**The corpus is 158 files, not over 200:** every `*.yaml` under `conformance/upstream/fixtures/` and
`testdata/corpus/upstream/`. All 158 parse; none is skipped. It is uniform in style: 9,521 plain scalars, 1,336
double-quoted, one folded block scalar, no literal block, no single quote, LF only, no anchors, no tags. A
property test over it alone would say little about block scalars or CRLF. So the tests also run over two
synthetic sets, both built in memory:

- **Restyled:** each upstream file written again by the YAML library in four styles (CRLF; four-space indent
  with single quotes; long strings as block scalars; flow collections), 632 files.
- **Generated:** documents written as text by a seeded generator (`generated_test.go`): comments in every legal
  place, block scalars with chomping and indentation indicators, scalars and flow collections over several
  lines, absent values, two indentation widths, CRLF, files without a final line break.

The properties:

- **Scalar replace.** For every scalar node, keys included: replacing it changes only the bytes of its span; the
  result parses; its structure differs at that node and nowhere else (compared in the test, independently of
  `Apply`); the same edit again changes nothing; a comment on a block scalar's header line is kept. Four
  marker values: a plain word, a string that needs quotes, two lines, a number.
- **Self-replacement.** Writing a scalar's own value back gives the original bytes.
- **Insert then delete, append then delete.** For every mapping (three probe values: scalar, nested mapping,
  sequence) and every sequence, adding and then deleting gives back the original bytes.
- **Delete.** For every mapping entry and sequence item, the structure after the delete is the original
  without it.

Full run (`YAMLEDIT_FULL=1 go test ./yamledit/ -run 'TestCorpus|TestGenerated'`, about four minutes):

| Set | Files | Scalars | Scalar edits verified | Refused | Insert/delete round trips | Append/delete round trips | Deletes verified | Deletes refused |
|---|---|---|---|---|---|---|---|---|
| Upstream | 158 | 10,858 | 43,432 | 0 | 3,474 (1,158 mappings) | 1,028 | 7,703 of 7,703 | 0 |
| Restyled | 632 | 43,432 | 173,728 | 0 | 13,896 (4,632 mappings) | 4,112 | not run | |
| Generated | 4,000 | 79,470 | 317,880 | 0 | 52,485 (17,495 mappings) | 13,513 | 65,206 of 66,904 | 1,698 |

The 1,698 refused deletes on generated documents: 1,646 `comment_in_span` (a comment between a `- ` first key
and the next key, or between a parent key and its only entry) and 52 `unsupported_layout` (the last lines of a
file without a final line break, below a clipped or kept block scalar). None is `edit_verification_failed`; the
test fails if one is.

89 of the generated round trips end one byte from the original, by rule: when a file ends in a clipped or kept
block scalar with no line break, a line added after it changes the block's chomping indicator to strip so that
its value stays, and deleting the line does not change it back.

Self-replacement, upstream: byte-identical for 10,798 of 10,858 scalars. The 60 that differ: 53 double-quoted
scalars and one folded scalar that run over several lines (the engine writes a value on one line; it does not
reproduce the author's line breaks), and 6 plain scalars `no` and `off` that the engine quotes because a YAML
1.1 reader takes them for booleans. Over the restyled set all 482 literal blocks, 506 of 583 folded blocks and
1,310 of 1,432 single-quoted scalars come back identical; the rest are multi-line.

What the default sizes run, and their asserted floors:

| Mode | Upstream scalars | Upstream collections | Restyled | Generated | Time |
|---|---|---|---|---|---|
| `go test` | every scalar, one marker (floor 10,000) | every one, all probes (floors 1,000 mappings, 3,000 and 1,000 round trips, 5,000 deletes) | one scalar in eight, rare styles always; every collection, one probe (floors 4,000 and 4,000 round trips) | 400 documents | 28 s |
| `go test -race` (`just check`) | one in 16, rare styles always (floor 600) | collections one in four (floors 200), deletes one in eight (floor 800) | skipped | 60 documents | 50 to 80 s |
| `YAMLEDIT_FULL=1` | every scalar, four markers (floor 40,000 edits) | as default | everything | 4,000 documents | 4 min |

Named tests: 28 tests with 329 cases, every hard case of the brief among them with its exact bytes or its
code. `TestOutputSize` and `TestDepthLimit` sit on the two limits: exactly at them and one over.

**Cost.** `BenchmarkApplyPerUnit` applies one edit per unit to a manifest of 5,000 units in one `Apply`, `Parse`
included (`Parse` alone is 70 ms):

| Edit, one per unit | Before the indexes | Now |
|---|---|---|
| set a scalar | 10.7 s | 115 ms |
| insert a key | 11.7 s | 126 ms |
| insert a nested mapping | 10.5 s | 145 ms |
| replace a sequence | 56.8 s | 123 ms |
| delete every other unit | 2.5 s | 98 ms |
| append a unit | 10.6 s | 166 ms |

The first version walked the whole file for each edit (the comment search, the path step by id, the style of
the siblings). With 20,000 units the times are now four to five times those above. A test holds this without a
clock: a `File` counts the nodes and spans its edits read, and `TestEditWorkDoesNotGrowWithTheFile` requires
the same count for each edit with 250 units and with 2,000.

**Fuzzing.** `FuzzApply` parses arbitrary bytes and applies one of seven edits at an arbitrary node. It asserts
no panic, a code on every error, and that returned bytes parse and hold the edit. Run it with
`go test ./yamledit/ -run '^$' -fuzz FuzzApply -fuzztime 60s -fuzzminimizetime 1s`. Without
`-fuzzminimizetime` the Go fuzzer spends almost the whole minute minimising new corpus entries (about one
million executions against 26 million), which hid a real bug: an index out of range when deleting the first item
of a sequence whose later item the scanner could not place. It is fixed and its input is kept in
`yamledit/testdata/fuzz/FuzzApply/`, with a named test beside it. After the fix: 180 seconds, 75.2 million
executions, no finding.

## 6. Findings for the rest of dkcp and for the specification

1. **yaml/v4 refuses `%YAML 1.2`** ("found incompatible YAML document") and accepts `%YAML 1.1`. goccy accepts
   both. A manifest that declares YAML 1.2, which is what the specification means by YAML, cannot be read by
   dkcp today. The `document` package should decide this on purpose: strip a `%YAML 1.2` directive before
   parsing, or refuse with a code of its own. This is also a parser differential between implementations and
   worth a line in `docs/spec-findings.md`: the specification does not say which YAML version a manifest is.
2. **The parser is neither YAML 1.1 nor 1.2 in what it resolves.** `yes`, `on` and `12:30:00` resolve to
   strings (1.2), `2026-02-28` to a timestamp and `1_000` and `0o14` to integers (1.1 and 1.2 mixed). A manifest
   with `validated: 2026-02-28` unquoted is a timestamp here and a string in a strict 1.2 core-schema reader. The
   upstream files quote every date (236 of 236) and every `kcp_version`, but 43 of 134 `version:` values are
   plain (`1.0.0`, a string everywhere; `1.10` would be a float). The specification should require quotes for
   dates and versions, or say that the fields are read as strings whatever YAML resolves.
3. **The parser accepts a byte order mark silently**, and counts U+0085, U+2028, U+2029 and a lone CR as line
   breaks. yamledit refuses all four. The validator should have a diagnostic for each.
4. **The parser does not reject a repeated key** when it decodes to nodes. yamledit refuses a path through one
   (`duplicate_key`); the validator needs its own check.
5. **The parser's comment fields cannot carry an edit.** It attaches a comment to a different node after a
   change nearby, and drops some (a comment after `key:` with no value; one of two comment lines after a block
   scalar). yamledit never reads them: comments are bytes outside the edited span, and the span is compared.
6. **Tab indentation is a parse error**; a tab between a key and its value is fine and is kept.

## 7. Is the approach sound enough for `dkcp sync`?

Yes, for what `dkcp sync` does: set computed fields of a unit (`content_hash`, `hints.size_bytes`, `validated`),
add a unit, remove a unit, set a review marker. On manifests written the way the upstream ones are, nothing was
refused in 55,637 exact edits. Two properties make it safe to ship rather than merely likely to work:

- **It fails closed.** Every edit is verified by re-parsing against a model of the intended structure. During
  development the check caught every planning mistake the property tests and the fuzzer provoked (empty lines
  joining a kept block scalar, a line break added after a block scalar at the end of a file, `[]` beside a new
  item). Each became a refusal first and a fix or a specific code second. None wrote wrong bytes.
- **A refusal is cheap for the caller.** `dkcp sync` can report the unit and the code and leave the file alone.

What the check does not cover, and what would make the approach fail in practice:

1. **Another reader may read the result differently.** The check uses the same parser that planned the edit. A
   reader with other resolution rules could see another type in a value the engine wrote plain. The quoting
   rule (the union of the 1.1 and 1.2 forms) is the defence; it is a list, and a list can miss a form. The
   reference implementation's parser was not run against the output. That comparison belongs in the
   conformance work: apply an edit here, read the result there.
2. **Anchors and aliases.** A manifest that uses anchors for shared defaults cannot have those nodes edited.
   Nothing upstream uses them. If real manifests do, `dkcp sync` will refuse exactly the fields it wants to set.
3. **Comments inside what is replaced.** Replacing a whole sequence or mapping that has a comment inside is
   refused. `dkcp sync` should set scalars and append or delete items, not replace collections, wherever a
   person may have written comments. A unit whose first key line is followed by a comment line cannot have its
   first key deleted (1,646 such refusals on generated documents, none upstream).
4. **Formatting of multi-line scalars is not kept when the value changes.** A new value for a double-quoted or
   plain scalar that ran over three lines is written on one line. For computed fields this does not matter; for
   `intent` or `description` it gives a long line. Folding a new value at the old width is not built.
5. **Comment attachment is a rule, not knowledge.** "The comment block directly above goes with the key" is
   right for the usual case and wrong when the comment was a section heading for several keys. Deleting the
   first unit under such a heading takes the heading along (the test `first unit, with its comment and the empty
   line after it` shows this). `dkcp sync` should say in its output which comment lines a delete removed.
6. **Edits in one `Apply` are planned against the original and must not touch.** Section 4 lists the
   combinations that are refused. A caller that batches many edits needs to group what belongs together (one
   `Set` with a `Map` for a new `hints` block) and fall back to one `Apply` per unit when a batch is refused.
7. **Cost.** Every `Apply` parses the result again, and `Parse` scans every node: in the benchmark about 14
   microseconds a unit for `Parse` and 10 to 20 for `Apply`. The cost of one edit does not depend on the size
   of the file (section 5), so the edits of one run belong in one `Apply`. A loop with one `Parse` and one
   `Apply` for each unit is quadratic again, by the caller's hand. Memory was not measured; it follows the
   parser's node tree, which is many times the size of the file.
8. **The scanner is a second YAML reader.** It is 800 lines that restate parts of the YAML grammar. It is kept
   honest by checking every scan against the parser's value and by the re-parse check, so a disagreement is a
   refusal, not a wrong edit. But a new version of the parser that changes how positions are reported would
   turn into refusals across the board. `TestParserAssumptions` and the corpus floors are there to show that at
   upgrade time.

## 8. Not done

- **No insert at a chosen position.** A new key goes after the last entry of its mapping, a new item at the end
  of its sequence. The design's field order for a unit (`id`, `path`, `intent`, ...) is the caller's to arrange
  in the `Map` it passes; an insert before an existing key is not offered.
- **No comment editing.** The review marker of the design is a key (`x-dkcp-review`), which works. Writing or
  removing a comment line is not offered.
- **No folding of new multi-line values** (point 4 above).
- **No comparison with the reference implementation's parser** (point 1 above).
- **The restyled set has no delete property**, and the fuzz target applies one edit, not several.
