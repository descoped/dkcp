# Findings from `render`, the trusted render of a manifest

From writing `render` and `dkcp render` from SPEC §16 and RFC-0018. To be merged into
[`docs/spec-findings.md`](../spec-findings.md), where they are section 22. `SPEC.md:n` is a line in the spec at tag
`v0.34.0`. R1 to R6 are the rules of section 1 of the register; the findings here are numbered RD, because RFC-0018
has an R1 to R5 of its own too.

The vectors are in [`conformance/proposed/vectors/render/render.json`](../../conformance/proposed/vectors/render/render.json)
(46 vectors, 28 of them open, run by `TestConformanceProposedRender`). The tests are in `render/*_test.go`.

---

## RD1. A pointer has no reason

- **Evidence.** A unit that may not be loaded stays in the output with `load_eligible: false` (`SPEC.md:4712-4719` for
  the kind, `:1273-1279` and C17 for an include, `:4745` for a hash). The output has no place for the reason, except
  for a hash. A reader cannot tell a service from an expired policy.
- **What dkcp does.** Such units are rendered, not left out. `sanitization.pointers` counts them by reason, each unit
  under its first reason, and `dkcp render --json` lists every reason of every unit. The tier is the last reason,
  because below `trusted` every unit has it.
- **Proposed change.** A member of the unit, `reason`, with a closed list of codes.
- **Pinned by** `plain-unit`, `below-trusted-*`, `service-is-a-pointer`, `unknown-kind`; `TestPointerReasons`.

## RD2. The render hides that a unit is expired, superseded or deprecated

- **Evidence.** The render schema has no `temporal` and no `deprecated`, so they are dropped. An agent that reads the
  render in place of the manifest sees an expired policy as any other unit, with `load_eligible: true`. §16 does not
  mention validity. §4.22 has every bridge filter by date (`:3557`) and a superseded unit SHOULD NOT be selected
  (`:3563-3566`), but a render has no clock: "No wall-clock timestamp appears in default output" (`:4510`), and the
  inputs of C1 are the manifest, the keys and the renderer.
- **What dkcp does.** The instant is an option, `--as-of`, and is recorded as `render.as_of`. An expired, superseded or
  deprecated unit is a pointer. Without an instant, a unit whose window would have to be judged is a pointer
  (`unit_validity_not_judged`): R3, and the output stays free of the clock.
- **Proposed change.** "The evaluation date is an input of the render and is recorded in it. A unit that is not active
  at that date, is superseded, or is deprecated renders `load_eligible: false`."
- **Pinned by** `deprecated`, `window-*`, `superseded` (open); `TestSupersession`.

## RD3. The render hides the sensitivity, and `access` has half a rule

- **Evidence.** `sensitivity` and `access` are not in the render schema. C19 (`:4783`) says that `access: restricted`
  under `require_attestation` gets a marker and no more. Nothing is said of a `confidential` unit, which is then
  loaded into every session of a trusted repository.
- **What dkcp does.** A unit marked confidential or restricted is a pointer unless the consumer states a ceiling. With
  `--sensitivity-max`, units above it, and units with no level, are left out as a whole, with every relationship
  that names them. `access` follows C19. A unit superseded by one above the ceiling is still a pointer for
  `unit_superseded`, so a reader can tell that a newer unit exists. The other choice would offer a replaced text as
  the current one, which is worse.
- **Proposed change.** State both rules in §16.3; put `sensitivity` in the render schema.
- **Pinned by** `confidential`, `ceiling-leaves-units-out` (open), `access-restricted`.

## RD4. How a composition is rendered

- **Evidence.** C15 (`:4755`) resolves the composition before tiering and takes the tier from the composing file; C17
  (`:4767`) lets a unit of a verified include be load eligible. Not said: whether a grant in an included manifest
  counts; what `fields_in` counts; which file an entry of `dropped` is about; how a unit of a failed include can be
  rendered, whose id is known only by reading bytes that failed their pin (K15).
- **What dkcp does.** The units of the composed manifest are rendered. An included unit is load eligible only in a
  trusted manifest and when every include on its way is verified; it goes through the same rules as an own unit, with
  its files at the place of the included manifest. A skill or a playbook of an include is a pointer. A failed include
  refuses the render. A manifest with a composition block that was not resolved from exactly the judged bytes is
  refused. The root fields are those of the composing file. `fields_in` counts the composing file without its units,
  and the units and relationships of the composed manifest; paths are positions in the composed manifest.
- **Why not own units only.** It would be safe, but C15 asks for the resolved result, and a render that leaves the
  included units out in silence says that they do not exist.
- **Proposed change.** "A grant counts only in the composing file." Define `fields_in` and `path` for a composition.
- **Pinned by** the four `include-*` and `grant-in-an-include` vectors; `TestIncludedUnits`,
  `TestNestedIncludeIsAsWeakAsItsWeakestPin`.

## RD5. Three fields are free text, and the others are text too

- **Evidence.** The schema marks `intent`, `triggers` and `not_for` as `free_text`, and only those are linted
  (`:4705`). RFC-0018 §6.2 speaks of "labels, descriptions". `project`, `publisher`, `contact`, `content_type`, a path,
  a wallet and others are written by the same author and read by the same agent.
- **What dkcp does.** Every string is linted. A field that holds an identifier, a word of a vocabulary or a URL must
  also have that form, or it is dropped as `invalid_value`. The vocabulary itself is not applied, because a consumer
  ignores a word it does not know (§4.4a, §4.6). Over the 29 manifests of the vendored corpus nothing is withheld by
  this.
- **Proposed change.** "The lint applies to every string of the output"; a form for each identifier field.
- **Pinned by** `imperative-publisher` (open); `TestTextRules`, `TestForms`, `TestCorpus`.

## RD6. No rule on characters and lengths

- **Evidence.** §16.3 has no word on control characters, bidirectional controls and invisible characters (A9), and no
  length limit. The output format is not said to be escaped.
- **What dkcp does.** A text with such a character is quarantined as `unsafe_characters`; the line feed, the tab, the
  two joiners and the two presentation selectors pass. A text over 2,000 code points is dropped, never cut. Every
  string of the output is a double-quoted scalar with escapes. The output has a size limit.
- **Proposed change.** The character classes and a limit, in §16.3.
- **Pinned by** `bidirectional-control` (open); `TestNoUnsafeCharacterReachesTheOutput`, `TestTextCannotWriteYAML`.

## RD7. What is withheld when one entry of a list is flagged

- **Evidence.** A list of scalars is one leaf (RFC-0018 §5.2), and the quarantine record has one digest. Which bytes
  the digest covers is not said.
- **What dkcp does.** The whole list is withheld. The digest is the SHA-256 of the UTF-8 text of a string, and of the
  JSON array of a list, with no white space.
- **Proposed change.** The same two sentences.
- **Pinned by** `imperative-entry-of-a-list` (open).

## RD8. A unit with a quarantined field can still be loaded

- **Evidence.** The action is `held_for_review` (RFC-0018 §5.2), but nothing says that the unit waits for the review.
- **What dkcp does.** A unit with a quarantined field, or whose id cannot be rendered, is a pointer.
- **Proposed change.** Say so in §16.3.
- **Pinned by** `imperative-intent` (open).

## RD9. Leaves

- **Evidence.** "Scalars; an array of scalars counts as one" (RFC-0018 §5.2). Open: null, an empty list or mapping, a
  list of mappings, a value of the wrong type.
- **What dkcp does.** Null is a field that was not written, so no leaf; below a field dropped as a whole it is one.
  Empty is one leaf. A list of mappings counts the leaves in it. A value of the wrong type is one leaf.
- **Pinned by** `unknown-subtree`, `empty-list-and-null` (open); `TestLeafCounts`.

## RD10. The reasons for a drop are three examples

- **Evidence.** `not_in_schema`, `unknown_kind` and `content_hash_mismatch` occur in examples. No list is closed.
- **What dkcp does.** Adds `invalid_value`, `value_too_long`, `over_limit`, `unit_duplicate_id`,
  `sensitivity_above_max` and `composition_resolved`, and the quarantine reason `unsafe_characters`.
- **Proposed change.** A closed list in the render schema.

## RD11. The render schema is not named by the specification

- **Evidence.** "The render schema" (`:4703`) has no file name in SPEC.md. RFC-0018 shows `kcp-render-schema-0.1`; the
  file `schema/render-schema.json` has the `$id` `kcp-render-schema-0.3`. It lists input fields only, so the
  members a renderer adds are nowhere defined. `kcp_version` is not on its list and is in every output; whether it is
  the version of the manifest or of the renderer is not said.
- **What dkcp does.** Follows the file at the tag. `render.kcp_version` is the manifest's and counts as rendered.
- **Proposed change.** Name the file in §16.3 and publish a schema of the output.
- **Pinned by** `TestWhitelistIsTheRenderSchema`.

## RD12. The output names places on the consumer's machine

- **Evidence.** `key_source: "allowlist:~/.kcp/trusted-keys.yaml"` and `source.path` (RFC-0018 §5.2). Written with
  the path in use, two consumers with equal inputs get different bytes, which C1 rules out, and an agent reads the name
  of a home directory.
- **What dkcp does.** Only the last element of each path is written.
- **Proposed change.** "A path in the output is relative to the manifest; `key_source` names no directory."

## RD13. A skill is bounded by something the reader cannot see

- **Evidence.** A skill with a grant is eligible "bounded by its declared `action_scope`" (`:4718`), and neither the
  grant nor `action_scope` is in the render schema.
- **What dkcp does.** Follows the rule: the skill is load eligible, and both fields are on record as dropped.
- **Proposed change.** Put `action_scope` in the schema for a unit with a grant.
- **Pinned by** `skill-with-a-grant` (open).

## RD14. A recorded path repeats a key that the author chose

- **Evidence.** "Unknown input fields are dropped and recorded" (`:4704`) with their path. The key is text of the
  manifest, and the record is read by the agent the field was withheld from.
- **What dkcp does.** A key is repeated only when it is a plain name of at most 64 characters that does not read as an
  instruction; otherwise the record has the start of its digest.
- **Pinned by** `unknown-key-that-is-a-sentence` (open).

## RD15. Warnings have no place in the output

- **Evidence.** C17, C22 and C25 ask a renderer for a warning. The output format has none.
- **What dkcp does.** Prints them on standard error and in the `--json` report. They are not in the artifact.
- **Proposed change.** A list `warnings` with a code, or the sentence that they are not part of the output.

## RD16. `content_verified` has no value for "could not be checked"

- **Evidence.** `true | mismatch | absent` (`:3504`), asked for at the tier `trusted` only. C11 says every declared hash
  is verified.
- **What dkcp does.** Verifies every declared hash, also of a unit that is a pointer for another reason and at every
  tier. A hash that cannot be checked is `mismatch`, with `observed: unreadable`; the reason of the pointer says why. A
  unit whose file does not exist is a pointer too.
- **Pinned by** the five `hash-*` vectors.

## RD17. Duplicates and the trigger limit

- **What dkcp does.** A later unit with a used id is dropped as a whole (first wins, §7). The triggers rendered are the
  ones a consumer reads (§4.9), and `over_limit` records a cut with no leaf of its own.
- **Pinned by** `duplicate-id` (open); `TestTriggersOverTheLimit`.

## RD18. Whether an invalid manifest is rendered

- **Evidence.** Not said. The manifests of RFC-0019's own experiment have units without `scope` and `audience`, which
  are required (`:1636-1637`), and are rendered at `trusted`.
- **What dkcp does.** Renders what can be read. The values stand on their own, and a limit that cannot be read makes a
  pointer. `dkcp render` warns. A file that the reader refuses, and a list of units with an entry that is no
  mapping, are refused.
- **Pinned by** `no-audience`.

## RD19. The file of an earlier render stays

- **Evidence.** The tier `failed` "emits no output file" (`:4512`). The file of the last good render is still there, and
  a reader that does not apply C10 goes on with it.
- **What dkcp does.** Leaves it unchanged and exits with 1. `dkcp render --check <file>` renders again and compares the
  bytes, which is the check C10 asks for and works in CI.
- **Proposed change.** Say what happens to an earlier file.

## RD20 to RD26. What an author says against loading

The evidence and the resolutions are in section 22 of [`../spec-findings.md`](../spec-findings.md). The rule is
`manifest.LoadLimits`; `render`, the MCP server and `author` ask it and read none of the fields themselves.

- **Pinned by** the vectors from `read-denied` to `restrictions-that-cannot-be-read` (open); `TestLoadLimits` in
  `manifest`; `TestLoadLimitsMakeAPointer`, `TestApprovedUnits` and `TestComposedLoadLimits` in `render`;
  `TestAuthorsLimitsOnLoading` in the catalog of the command.

---

## The cases of the render experiment

`experiments/rfc-0018-render/` has 33 cases. 29 are tests here, 25 of them with a golden file (`TestExperiment`, `TestExperimentComposition`):
A1 to A4, A6, A7, A9 to A12, B1, B3 to B7, B9, B11 to B13, B15 to B18, B17b and B20 to B23. Their inputs are copied
unchanged to `render/testdata/experiment/`, and the expected decisions follow from the text. A8 (the same input gives
the same bytes) is `TestSameInputSameBytes`.

| Case | Here |
|---|---|
| A12, B20 | The outcome of the corroboration is an input. This package fetches nothing |
| B21 to B23 | The include is a file, not a URL. B23 is refused by default; with `KeepFailedIncludesAsPointers` the include is left out (K15) |
| B8 | Not a case of its own: an unpinned, unsigned manifest is A1 |
| B10 | A forged artifact is a check of the reader. `dkcp render --check` is that check |
| B19 | A corroboration that does not match needs the network. Its result, derived evidence, is B17 |
