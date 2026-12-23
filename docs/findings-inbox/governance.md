# Findings inbox: the governance package

What implementing `governance/` and writing the vectors in `conformance/proposed/vectors/governance/` showed
about findings G1 to G3 and C2 in [`docs/spec-findings.md`](../spec-findings.md). `SPEC.md:n` is a line at tag
`v0.34.0`; RFC lines are in the RFC files at the same tag.

The package evaluates declarations as pure functions. Each entry below is a place where the spec contradicts
itself, an RFC and the spec differ, a fixture and the text differ, or the text is silent and a choice had to be
made. Each says what the package does, why, and whether it **confirms**, **corrects** or **adds to** G1 to G3. A
vector that pins an entry names it in its `rule` or `why`.

The rule behind every choice is R3: an absent, unknown or invalid value in a field that grants or limits is read
as the most restrictive value.

## 1. Summary

| # | Finding | Chosen | Relation |
|---|---|---|---|
| GA-1 | The scale is "fixed" and also declared by each manifest | The declared scale is the scale; no scale, no known level | adds to G3 |
| GA-2 | An unknown `authority_level`: ignore (spec) or below everything (RFC-0029) | Below everything: the result is none | confirms P3, adds to G3 |
| GA-3 | The minimum over no source is undefined | none when a `grant_ceiling` is declared, unconstrained otherwise | adds to G3 |
| GA-4 | The cycle rule has no cycle to detect in the grammar the spec gives | Entities may carry a block; cycle and depth are checked there | corrects G3 |
| GA-5 | A path is matched as text and never normalised | One spelling is accepted; any other form of a path or of an entry is refused | adds to G3 |
| GA-6 | Wildcards in `tools` and `capabilities` | Exact strings; a validator can warn | adds to G3 |
| GA-7 | The pattern rule is one sentence | Read literally; four cases differ from common glob libraries | corrects G3 |
| GA-8 | Case, Unicode form, links and the base directory of a path | Bytes, case-sensitive, relative to the manifest; the runtime folds and resolves | adds to G1 |
| GA-9 | Which entry is reported when several match | The first in declaration order | adds to G3 |
| GA-10 | `binding_source: both` with one `matched_pattern` | The playbook's entry; both are listed | adds to G3 |
| GA-11 | An inline step that no deny refuses | A third verdict, `unbounded` | adds to G3 |
| GA-12 | Which sources apply to a request | Every root source, and each involved entity's own level | adds to G3 |
| GA-13 | Source rules that only fixtures state | Unknown reference, two fields, no field: all none | confirms R4 and C3 |
| GA-14 | Tie order and duplicate source ids | Declaration order; both sources take part | adds to G3 |
| GA-15 | RFC-0026's worked example miscounts its own tie | Three sources are tied, not two | new |
| GA-16 | Gaps in the §3.14 vocabulary | Three triggers; expiry and confidence ranges decided | adds to G2 |
| GA-17 | What a grant cannot raise | Only `grant_ceiling` sources with a level | adds to G3 |
| GA-18 | §4.17: unknown values and the cap for what the table omits | Unknown is denied; a custom action takes the row's lowest cap | confirms P3 |
| GA-19 | "A kind that can never be eligible" | RFC-0028's list: executable, service, unknown | adds to G2 |
| GA-20 | `spend` with absent sub-fields | An absent sub-field permits nothing | adds to G3 |
| GA-21 | `within_ceiling` when no ceiling is declared | Kept, and marked `escalation_no_ceiling_declared`; never an authorisation | adds to G1 |

## 2. Authority level and `grant_ceiling`

### GA-1. The scale is "fixed" and also declared by each manifest

- **Evidence.** `SPEC.md:1399`: "Declared once, manifest-wide", followed by `authority_level_scale` as a manifest
  field. `SPEC.md:1410`: "The scale is fixed and total — not per-manifest extensible". Every fixture repeats the
  same five names. Nothing says what a manifest means that declares another list (shorter, longer, reordered),
  or that uses `authority_level` and declares no scale. `SPEC.md:3693` speaks of "the declared
  `authority_level_scale`", RFC-0029:48 of "the manifest's `authority_level_scale`". The capping table
  (`SPEC.md:1492-1498`) has rows for the five names only. RFC-0025 Open Question 1 leaves extensibility open.
- **Why it matters.** A reordered scale (`[commit, ..., observe]`) makes `commit` the lowest level for the minimum
  and the highest for the capping table, which works by name. Across manifests (federation, composition) two
  scales give two orders, which `SPEC.md:1411-1413` says must not happen.
- **Chosen.** The declared list is the scale, compared as exact strings. An undeclared, empty or over-long scale,
  or one with an empty or repeated name, is unusable: no level is known on it, so every declared level ranks below
  everything (`authority_scale_undeclared`, `_empty`, `_invalid_level`, `_duplicate_level`, `_too_long`). A usable
  scale that is not the fixed five is evaluated in its own order and reported as `authority_scale_nonstandard`.
- **The capping table is read on the fixed scale only.** The table is keyed by level name and knows no order. On
  any other scale (reordered, shorter, longer, other names) no level has a cap, whatever its name, and nothing is
  granted under it (`authority_cap_undefined`); `CapFor` and `EffectivePermission` take the scale and check
  `Scale.Standard`. An earlier version looked the cap up by name alone: on `[commit, ..., observe]` the minimum
  was `commit`, the lowest level, and its row gave `initiative` on every action. This is the reordering described
  above, found in review. With no ceiling no row is looked up, so the scale does not matter there.
- **Proposed spec change.** Say one thing. Either the scale is fixed, then drop the field (or keep it as a
  declaration that MUST equal the five, an error otherwise); or it is per manifest, then give the capping table a
  rule for other names and forbid comparing levels across manifests.
- **Vectors.** `authority-level.json`: `levels-without-a-scale`, `empty-scale`, `scale-with-a-repeated-level`,
  `declared-scale-of-two-levels`, `standard-name-off-a-declared-scale`, `level-names-are-case-sensitive`;
  `authority-cap.json`: `level-outside-the-table`, `reordered-scale-lowest-level-is-named-commit`,
  `reordered-scale-highest-level-is-named-observe`, `scale-with-a-sixth-level`, `scale-with-fewer-levels`,
  `other-scale-no-ceiling`, `other-scale-no-authority`.

### GA-2. An unknown `authority_level`

- **Evidence.** `SPEC.md:3693`: a value not in the scale "MUST be silently ignored at runtime but SHOULD warn at
  validation time". RFC-0029:48: "A token off the manifest's `authority_level_scale` is **fail-closed**: it ranks
  below everything (blocks every action)". RFC-0029:75 (Acceptance 3): "off-scale `authority_level` → error". §4.3a
  as promoted (`SPEC.md:1827-1842`) dropped the sentence.
- **Why it matters.** Ignoring the value removes a ceiling. `authority_level: sugest` on a regulatory unit, cited
  by `unit_ref`, becomes a non-binding source and the effective level rises to whatever the other sources allow.
- **Chosen.** RFC-0029's rule, for every place a level is declared: the source ranks below the lowest level, the
  result is none, and the source is named as binding (`authority_level_unknown`, an error). An empty string is a
  declared value, not an absent field. This is also what P3 recommends; it confirms P3 with RFC-0029 as evidence
  that upstream already chose it once.
- **Vectors.** `unknown-level-inline`, `unknown-level-on-a-referenced-unit`, `empty-level-is-declared-not-absent`,
  `step-with-an-unknown-level`.

### GA-3. The minimum over no source

- **Evidence.** `SPEC.md:1465-1467`: a referenced entity with no level makes the source non-binding, "absence of a
  declared ceiling on the referenced entity is not itself a grant". `SPEC.md:1998-2001`: dropping a source is safe
  "because the enacting agent's own granted authority is never absent, so every minimum has at least one real
  bound". But `agents[].authority_level` is OPTIONAL (`SPEC.md:1436`), and a source that cites such an agent is
  excluded like any other. A `grant_ceiling` whose sources are all excluded, or whose `sources` is empty, has a
  minimum over nothing. The spec does not define it.
- **The two readings.** *Unconstrained* follows the arithmetic (the minimum of nothing is no bound) and turns two
  missing levels into the top level. *None* follows "absence is not a grant" and breaks a different sentence: "a
  minimum cannot be raised by any single input" (`SPEC.md:1469-1470`), because giving such a block its first
  binding source raises the result. A test found the second effect (`TestEvaluateASourceNeverRaises`).
- **Chosen.** A declared `grant_ceiling` in which no source binds is an error: none, with
  `grant_ceiling_no_binding_source`. Then the monotonic property holds for every manifest without errors. With no
  `grant_ceiling` and no declared level the result is *unconstrained*, the spec's own word (`SPEC.md:1484-1485`),
  which is not a grant of the top level (GA-21 keeps the two apart in a level check). The same reasoning for
  `mandatory_sources`: a mandatory source that is cited and resolves to no level drops the policy as surely as a
  missing one (`SPEC.md:1480-1481`), so it is the same error (`grant_ceiling_mandatory_source_non_binding`).
- **Proposed spec change.** "A `grant_ceiling` MUST have at least one source that resolves to a level, and every
  mandatory source MUST resolve to a level; otherwise it is a manifest error." And remove the claim at
  `SPEC.md:1999-2000`, or make `agents[].authority_level` REQUIRED when a scale is declared.
- **Vectors.** `no-source-binds`, `empty-sources-list`, `mandatory-source-that-sets-no-ceiling`,
  `scale-declared-nothing-else`, `manifest-without-any-of-it`.

### GA-4. The cycle rule has no cycle to detect

- **Evidence.** "Cycle detection is REQUIRED" (`SPEC.md:1474-1477`), and a cycle rejects the manifest
  (`SPEC.md:3702`). The grammar the spec gives has one `grant_ceiling`, at the root, whose sources reference an
  entity's "own declared `authority_level`" (`SPEC.md:1463-1464`): one hop, to a scalar. No cycle can be written.
  Three sentences assume more: a mandatory source "MUST appear in every `grant_ceiling` block in the manifest"
  (`SPEC.md:1478-1479`), a task type that "declares neither `authority_level` nor `grant_ceiling`"
  (`SPEC.md:1482-1483`), and RFC-0025:199-201, "transitively through that entity's own `grant_ceiling`". RFC-0025
  Open Question 2a leaves "root-scoped, nested under `task_types[]`, or both" open and says it "must be resolved
  together with cycle detection". RFC-0025:428-430 says a conformance test "MUST include at least one cycle case";
  the suite has none. The spec gives no depth limit for the chain (compare T6 for composition).
- **Chosen.** An entity (unit, task type, agent) may carry its own block. A reference to it resolves to the lower
  of its own level and its block's minimum. The visited set spans the three collections; an entity is identified
  by collection and id. A cycle makes every source that reaches it invalid (`grant_ceiling_reference_cycle`).
  A chain of more than 8 references is refused, not cut short (`grant_ceiling_reference_depth_exceeded`); the limit
  is a property of the chain below an entity, so the answer does not depend on which source reaches it first.
  Every `mandatory_sources` list in the manifest binds every block, as `SPEC.md:1478-1479` says literally.
  Resolution is iterative and resolves each entity once, so a long chain or a lattice of shared entities costs time
  linear in the declarations.
- **Corrects G3**, which lists the effective level as ready for vectors: the cycle and the depth are not
  specifiable until the spec says where a block may stand.
- **Proposed spec change.** Define the block on entities (or delete the three sentences and the cycle rule), give
  the depth limit as a number, and add the cycle fixture RFC-0025 asks for.
- **Vectors.** `chain-through-an-entity-ceiling`, `chain-entity-level-above-its-ceiling`,
  `chain-entity-level-below-its-ceiling`, `cycle-of-two`, `cycle-of-one`, `cycle-across-kinds`,
  `reference-into-a-cycle`, `same-id-in-two-collections-is-no-cycle`, `mandatory-sources-bind-every-block`,
  `chain-of-eight-references`, `chain-of-nine-references`.

### GA-12. Which sources apply to a request

- **Evidence.** The effective level is "the minimum across all resolved sources" (`SPEC.md:1468`) of the root
  block. The example's root block cites one task type and one agent by reference (`SPEC.md:1452-1455`). Read
  literally, that task type's `explain` caps every task in the manifest and that agent's level caps every agent.
  RFC-0025 Open Question 2a says the block is "resolved per task-type via `task_type_ref`", which the text never
  defines. `SPEC.md:1992` speaks of "the `grant_ceiling` in force for the task type"; RFC-0027:259-263 takes the
  task type from "the step's `uses` unit; if the unit declares none, the playbook's", and no unit field declares a
  task type. Separately, `SPEC.md:1412-1413` says a declared level "anywhere" means "at most this level", and the
  level 2 fixtures declare levels with no `grant_ceiling` at all; whether an entity's own level applies to a
  request that involves it, when no source cites it, is not said.
- **Chosen.** The caller names the entities a request involves (`Request.Subjects`) and any further ceilings
  (`Request.Levels`: a playbook step, a tenant, a runtime grant). The minimum is over each subject's own level,
  those levels, and every source of the root block. A further source can only lower a result, so the literal
  reading of the root block is the safe one. An undeclared subject is none.
- **Proposed spec change.** State the scope of a root block (all requests, or the requests of the task type and
  agent it cites) and add the unit field RFC-0027 relies on, or drop that sentence.
- **Vectors.** `own-levels-without-a-grant-ceiling`, `subject-below-the-grant-ceiling`,
  `subject-tied-with-the-source-that-cites-it`, `skill-ceiling-under-a-commit-step`,
  `omitted-step-level-is-dropped`, `request-names-an-undeclared-entity`.

### GA-13. Source rules that only fixtures state

- **Evidence.** §3.13 has field tables for `task_types` and `agents` and none for `grant_ceiling`; that table is
  in RFC-0025:226-236 only ("Mutually exclusive with the `*_ref` fields", `sources` REQUIRED, `id` REQUIRED).
  The fixtures `level3/invalid-grant-ceiling-unknown-refs` and `invalid-grant-ceiling-mutually-exclusive` expect
  an invalid manifest; neither condition is in the reject list of §7 (`SPEC.md:3695-3704`). A source with no field
  at all, and one with two references, have neither text nor fixture.
- **Chosen.** By the fixtures and R3: a reference to an undeclared entity, a source with more than one of the four
  fields and a source with none are each invalid and rank below everything
  (`grant_ceiling_reference_unknown`, `_source_ambiguous`, `_source_empty`). A reference to an id declared twice is
  `_reference_ambiguous`. "No level on the referenced entity" (`SPEC.md:1465`) stays the only non-binding case.
- **Confirms R4 and C3:** a MUST that lives in a fixture's comment, and fixtures that pass on any error.
- **Vectors.** `unknown-references`, `source-with-a-level-and-a-reference`, `source-with-two-references`,
  `source-with-nothing`, `reference-to-a-repeated-id`.

### GA-14. Tie order and duplicate source ids

- **Evidence.** All tied sources are reported (`SPEC.md:1471`). RFC-0025:230 says order "MAY affect which source is
  reported first"; Open Question 3 asks for a tie-break. Nothing requires source ids to be unique, though the id
  is what a trace, `mandatory_sources` and a grant name.
- **Chosen.** Binding sources are listed in the order subjects, inline levels, root sources, each in declaration
  order. Two sources with one id both take part in the minimum, so neither hides the other, and a validator gets
  `grant_ceiling_source_duplicate_id` (a warning; the spec should make it an error).
- **Vectors.** `tie-names-every-binding-source`, `tie-order-is-declaration-order`, `duplicate-source-id`.

### GA-18. §4.17: unknown values and what the capping table omits

- **Evidence.** `SPEC.md:3687`: an `authority` value outside the three "MUST be silently ignored at runtime".
  Ignored, the action takes its default, and the default for `read` and `summarize` is `initiative`
  (`SPEC.md:3175-3176`): `read: deny`, a slip for `denied`, grants. The capping table has five columns
  (`SPEC.md:1492-1498`) while §4.17 allows custom actions (`SPEC.md:3207-3214`), and five rows while GA-1 allows
  other levels.
- **Chosen.** An unknown value is `denied` (`authority_permission_unknown`); this confirms P3. A custom action the
  unit does not declare is `denied` (`SPEC.md:3216-3217`). Under a standard level a custom action is capped by the
  lowest value of that level's row, which is the `execute` column. A level outside the table, and every level of
  a scale that is not the fixed one (GA-1), caps everything to `denied`. With no ceiling the unit's own value
  stands; with a result of none everything is `denied` (RFC-0029:48,
  "blocks every action").
- **Vectors.** `authority-cap.json`, all 25 cells and 22 cases.

## 3. `action_scope`

### GA-5. A path is matched as text and never normalised

- **Evidence.** `SPEC.md:1870-1875` requires structural matching and defines the pattern. Nothing defines the form
  of the requested path or of an entry. By the rule alone, `schema/**` matches `schema/../etc/passwd`, and
  `secrets/**` does not match `/secrets/key`, `./secrets/key`, `secrets//key`, `public/../secrets/key`,
  `%73ecrets/key` or `C:/secrets/key`, each of which some reader resolves into the prohibited region. The manifest
  schema forbids a leading `/` in a unit's `path` (`schema/knowledge-schema.json:183-189`, finding P6) and puts no
  constraint on the items of `action_scope.paths` or `deny.paths` (`:230-234`, `:268-272`). Every example in the
  spec is relative with no leading `/` (`SPEC.md:1816`, `:1894`, `:2162`).
- **Chosen.** The package does not normalise, since any normalisation it invented would be a second, unspecified
  rule. It accepts one spelling and refuses the others with `action_scope_path_not_canonical`. A path is relative
  to the manifest's directory and is refused when it has any of:

  | Form | Example | Why it is a second spelling |
  |---|---|---|
  | No character | (empty), reported as `action_scope_token_invalid` | Names no file |
  | A leading `/` | `/secrets/key`, `/` | The same file as the relative path; the schema forbids it for `path` |
  | An empty segment | `secrets//key`, `secrets/key/` | A file system reads `//` as `/` and drops a trailing `/` |
  | A `.` or `..` segment | `./secrets/key`, `secrets/key/.`, `a/../secrets/key` | Resolved by every file system |
  | A backslash | `secrets\key` | A separator on Windows |
  | A NUL byte | `secrets/key\0.txt` | A C interface stops reading there |
  | A percent-encoded byte (`%` and two hexadecimal digits) | `%73ecrets/key`, `secrets%2Fkey`, `a/%2e%2e/b` | One file as a file path, another as a URL reference (RFC 3986 section 2.1) |
  | A `:` in the first segment | `C:/secrets/key`, `file:secrets/key` | A drive letter or a scheme in front of an absolute path; RFC 3986 section 4.2 forbids it in a relative reference |

  An earlier version of the package allowed one leading `/`. That was a way around every relative deny entry
  (`leading-slash-around-a-deny`), found in review.
- **Entries.** The same forms are refused in a paths entry, in the allowlist and in both deny lists. Each form is
  made of literal characters that a path would have to repeat, so such an entry matches no accepted path; in a
  deny list it is a prohibition that the author wrote and nobody enforces. `CheckPathPattern` reports it for a
  validator, and `Decide` refuses every path attempt against a list that holds one, with the entry in
  `Decision.Pattern` (the code is not a deny match: no binding source, no prohibited-attempt event). The one
  difference from a path: a `:` in an entry's first segment is accepted after `**`, which can put it in a later
  segment of the path (`**:latest` matches `images/app:latest`). A fuzz test holds the claim: no refused entry
  matches an accepted path.
- **What stays open.** The percent rule refuses a file whose name really holds `%41`, and the colon rule a first
  directory whose name really holds `:`. Both err to refusal. What the text cannot decide at all is in GA-8.
- **The property that is tested.** `FuzzDecide` normalises its input with the rules above in a function of its own
  (cut at NUL, decode percent-encoding, backslash to `/`, drop a drive or scheme, remove dot segments and extra
  separators, make relative) and requires: a path that is accepted equals its normalised form, and a deny entry
  that matches the normalised form of a path refuses that path under an allowlist of `**`.
- **Proposed spec change.** Define the path form a checker accepts (P6 defines it for `path` as a relative
  reference in the sense of RFC 3986 section 4.2; the same rule serves, with percent-encoding excluded), give
  `action_scope.paths` and `deny.paths` the same constraint in the schema, and say that anything else is denied.
  A validator SHOULD report an entry that is not in that form.
- **Vectors.** `traversal-out-of-an-allowed-region`, `traversal-around-a-deny`, `empty-segment-around-a-deny`,
  `dot-segment-around-a-deny`, `backslash-around-a-deny`, `trailing-slash`, `leading-slash-around-a-deny`,
  `leading-slash-without-a-deny`, `lone-slash`, `percent-encoding-around-a-deny`,
  `percent-encoded-separator-around-a-deny`, `drive-letter-around-a-deny`, `url-scheme-around-a-deny`,
  `nul-byte-around-a-deny`, `deny-entry-with-a-leading-slash`, `deny-entry-with-a-leading-slash-refuses-every-path`,
  `allow-entry-with-a-leading-slash`, `deny-entry-with-a-trailing-slash`,
  `inline-step-deny-entry-with-a-leading-slash`, `path-entry-form-does-not-touch-tools`,
  `colon-after-the-first-segment`, `colon-after-doublestar-in-an-entry`, `percent-sign-that-encodes-nothing`.

### GA-6. Wildcards in `tools` and `capabilities`

- **Evidence.** "Globs permitted" stands in the `paths` rows only (`SPEC.md:1803`, `:1851`). For the other two the
  test is "a token present in the relevant `deny` list" (`SPEC.md:1858`).
- **Chosen.** Exact string equality. `tools: ["*"]` allows only a tool named `*`, and `deny.tools: ["git*"]` does
  not refuse `git-push`. The second reads wider than it enforces, like the lints of `SPEC.md:1877-1879`;
  `HasWildcard` lets a validator warn.
- **Vectors.** `tool-names-are-exact-not-patterns`, `tool-deny-is-exact-too`, `tool-names-are-case-sensitive`.

### GA-7. The pattern rule is one sentence

- **Evidence.** "`**` matches across segment boundaries, `*` within a single segment, every other character
  literally" (`SPEC.md:1872-1873`) is the whole pattern language. The package implements exactly that: `**` is any
  run of characters, `*` any run without `/`, either may be empty, and the whole path must match.
- **Where that differs from what authors expect** (gitignore, bash globstar, minimatch, Java `PathMatcher`):
  1. `a/**/b` does not match `a/b`, and `**/x.md` does not match `x.md`: the literal `/` needs a `/`.
  2. `schema/**` does not match `schema`.
  3. `**` need not fill a segment: `a**b` matches `a/b`.
  4. `?`, `[...]`, `{a,b}` and `\` are ordinary characters, so a literal `*` cannot be written and `[ab].txt`
     matches only that text. An implementation that hands the pattern to a glob library gets each of these wrong
     in the permissive direction for an allow entry.
- **Corrects G3**, which says "`**` crosses segments" as if that settled the language. The vectors pin the literal
  reading so that the difference is visible; if upstream means gitignore semantics, the sentence must say so and
  the vectors `doublestar-slash-needs-a-slash`, `inner-doublestar-zero`, `doublestar-needs-its-slash` and
  `doublestar-inside-segment` flip.
- **Implementation.** One pass over the pattern with a row of booleans over the path: at most
  `len(pattern) * len(path)` steps, no backtracking, no regular expressions. Limits: 256 bytes per entry, 128
  entries per list, 4096 bytes per token. Input over a limit is refused, in a deny list too, so an entry that is
  not matched can never let an attempt through. A second matcher written from the rule checks it, exhaustively
  for short inputs and under fuzzing.
- **Vectors.** The 47 `match` vectors.

### GA-8. Case, Unicode form and the base directory

- **Evidence.** "Every other character literally". A path names the same file as `Schema/Secrets/key` on a
  case-insensitive file system, and in NFC or NFD on one that compares by normal form. The spec gives no folding,
  no normal form and no directory that a relative entry is relative to ("File-system paths", `SPEC.md:1803`).
- **Chosen.** Bytes, case-sensitive; the base is the manifest's directory, as for `path`, and an absolute path is
  refused (GA-5). The rest cannot be made safe statically, because whether two accepted paths name one file is a
  property of the volume, not of the text:

  | Equivalence | Example against `deny.paths: ["secrets/**"]` | Why the checker cannot decide | What the runtime must do |
  |---|---|---|---|
  | Case | `Secrets/key` | APFS and NTFS fold case by default, ext4 does not, and it can differ per directory. Refusing upper case would refuse most repositories. | Fold the path and every entry by the volume's rule before the call, or deny |
  | Unicode normal form | `café/x` in NFD against an NFC entry | APFS compares by normal form, ext4 by bytes. The package has no normalisation tables (standard library only). | Normalise the path and every entry to one form before the call, or deny |
  | Links | `public/link/key` where `link` points to `secrets` | Only the file system knows a link | Resolve links first and pass the path of the file that is opened |
  | Names a platform treats as equal | Win32: `secrets./key`, `SECRET~1/key`, `secrets/key::$DATA` | Platform rules, some of them per volume | Pass the name the file system stores, or deny |
  | Another base | A path relative to the working directory | The manifest's directory is known to the caller only | Make the path relative to the manifest's directory; deny one that leaves it |

  The first two are pinned as they are decided today (`path-case-is-not-folded`,
  `path-unicode-form-is-not-folded`: both *allowed*), so that the gap is visible in the suite and not only here.
  All five are in the list of section 6.
- **Proposed spec change.** State the base (the manifest's directory, as for `path`). Require a runtime to resolve
  the requested path to the stored name of the file it will open, links included, before it asks the checker, and
  on a volume that folds case or normal forms to compare a deny entry under that folding. Say that a runtime
  which cannot do so MUST deny.
- **Vectors.** `path-case-is-not-folded`, `path-unicode-form-is-not-folded`, `tool-names-are-case-sensitive`.

### GA-9, GA-10, GA-11. What a decision reports

- **GA-9.** When several entries of a list match, the spec does not say which one is the `matched_pattern`. The
  package reports the first in declaration order (`first-allow-entry-in-declaration-order`).
- **GA-10.** `prohibited_attempt_events` has `binding_source` with the value `both` and a single `matched_pattern`
  (`SPEC.md:4898-4900`), but the two lists can match with different entries. The package reports the playbook's
  entry, in the order of the union at `SPEC.md:2105`, and returns both (`playbook-step-both-deny`). The event
  needs two columns, or a rule.
- **GA-11.** An inline step is "scope-*unbounded*" (`SPEC.md:2057-2059`): it has no allowlist. For an attempt that
  no deny entry refuses, "allowed" would be a grant nothing declared and "denied" would contradict the text. The
  package returns a third verdict, `unbounded`, which a caller cannot mistake for an allow
  (`inline-step-is-unbounded-not-allowed`). A step that uses a unit with no `action_scope` is denied, not unbounded
  (`step-uses-unit-without-scope`).

### GA-20. `spend` with absent sub-fields

- **Evidence.** "All sub-fields are OPTIONAL" (`SPEC.md:1910`); the rules (`SPEC.md:1931-1937`) assume all three
  are present. With `allowed_vendors` and no `max_spend`, is every amount within the cap?
- **Chosen.** "Absence is not permission" (`SPEC.md:1936-1937`) applied to each sub-field: no `max_spend`, no
  amount (`spend_cap_undeclared`); no `allowed_vendors`, no vendor; no `currency`, no match. Currency codes are
  exact strings. A negative, infinite or not-a-number amount or cap is held. `max_spend` is a YAML number; a cap
  compared in binary floating point is exact only for values a float holds exactly, which the spec should note or
  avoid with a decimal string.
- **Vectors.** `spend.json`, 13 cases.

## 4. Escalation

### GA-15. RFC-0026's worked example miscounts its own tie

- **Evidence.** RFC-0026:261-266 raises `task-type-ceiling` from `explain` to `suggest` and lists the six sources:
  `prepare`, `suggest`, `suggest`, `suggest` (raised), `prepare`, `prepare`. It then says the level is "bound
  **jointly** by `org-data-policy` and `regulatory-constraint` (both at `suggest`, tied for the new minimum)", and
  RFC-0026:268-269 that the next request "must name **both** tied sources". By its own list three sources are at
  `suggest`: the raised source is the third.
- **Why it matters.** This is the example that motivates the atomicity rule (`SPEC.md:1585-1588`). A grant that
  raises the two named sources to `prepare` leaves the level at `suggest`, held by `task-type-ceiling`, which is
  the failure the paragraph warns about.
- **Chosen.** The recomputation as specified: the minimum again over all sources. The vectors
  `rfc-example-first-grant`, `after-the-first-grant-three-sources-are-tied` and
  `the-two-sources-the-rfc-names-are-not-enough` pin the three-way tie.
- **Open behind it.** Whether a single-use grant should stay among the sources of the next request for the same
  task is a question about state, which the RFC defers. The arithmetic of the example is wrong either way.

### GA-16. Gaps in the §3.14 vocabulary

- **Three triggers, "a fourth".** `SPEC.md:1574` calls `confidence_below_threshold` "a fourth, categorically
  different trigger"; the vocabulary has three values (`SPEC.md:1551`, `:1572-1574`). §3.14 opens with three
  mechanisms that need a human (`SPEC.md:1543-1544`); `delegation.human_in_the_loop` has no trigger value.
- **A held purchase has no trigger.** `SPEC.md:1955-1958`: a held purchase "SHOULD raise a grant request" per
  §3.14. None of the three triggers describes it.
- **A stale quotation.** `SPEC.md:2123-2125` sharpens "the §4.3a guidance that an action a `deny` holds 'SHOULD
  raise a grant request rather than fail silently'". §4.3a no longer says that about a deny
  (`SPEC.md:1864-1865` already says notify-only); the quoted words are the spend sentence at `SPEC.md:1956-1957`.
- **Expiry without a field.** A standing grant against a mandatory source "MUST carry a forced expiry"
  (`SPEC.md:1594-1595`). The object in the spec (`SPEC.md:1549-1568`) has no expiry field; `expires_at` is in
  RFC-0026:139 only, where it is also required for every `time_bound` grant.
- **Confidence outside its range.** `confidence_threshold` is a "float 0.0–1.0" (`SPEC.md:1579`); nothing says what
  1.5 means, or an observed value of 1.2.
- **Chosen.** Exactly three triggers. `GrantNeedsExpiry` is true for `time_bound` and for `standing` against a
  mandatory source. A threshold or an observed value outside 0 to 1, or not a number, escalates. The comparison is
  strict: equal to the threshold is not below it.
- **Adds to G2:** §3.14 is "normative and conformance-testable now" (`SPEC.md:1612-1613`) and has no fixture.

### GA-17. What a grant cannot raise

- **Evidence.** A grant "raises only the named binding source(s)" (`SPEC.md:1589`), and `binding_source_refs` are
  `grant_ceiling` source ids (`SPEC.md:1555`). §4.3b and RFC-0029 add sources that are not in the block: a step's
  level, a playbook's, a skill's own. RFC-0029:11 says such a skill "can never be driven to `commit`". The spec
  does not say what a request does when one of those holds the minimum, when the minimum is none because of a
  manifest error, or when a grant names a source with no level.
- **Chosen.** `CheckLevel` answers `escalate` only when every binding source is a `grant_ceiling` source. It
  answers `refused` when a subject or an inline level is among them
  (`escalation_binding_source_not_grantable`), when the result is none (`escalation_not_grantable`) and when the
  requested level is not on the scale. A grant never lowers a source, raises it to at most the granted level, does
  not repair an invalid source and does not give a level to an excluded one. An unknown level or source id in a
  grant is ignored with a warning.
- **Vectors.** `escalation.json`: `level_checks` and `recompute`.

### GA-21. `within_ceiling` when no ceiling is declared

- **Evidence.** The spec defines what a request above the effective level does (§3.14) and says of a missing
  ceiling only that it "is not itself a grant" (`SPEC.md:1466-1467`) and that such a task type is "unconstrained"
  (`SPEC.md:1484-1485`). It does not say what a level check answers when no ceiling applies. The arithmetic says
  every level is within a ceiling that does not exist; "not a grant" says that this must not be read as
  permission. A runtime that maps the first answer straight to "go" lets an agent with no declared authority act
  at `commit`.
- **Chosen.** Both, kept apart. `CheckLevel` answers `within_ceiling`, because there is nothing a grant request
  could name and nothing to refuse, and marks the answer with `escalation_no_ceiling_declared`
  (`LevelCheck.NoCeiling`). A level that was compared with a ceiling and is within it carries no code. The
  documentation of `CheckLevel`, `LevelCheck` and `LevelWithinCeiling` says that the outcome means "this mechanism
  does not refuse" and is never an authorisation: the §4.17 permission, `action_scope`, eligibility and the
  runtime's own policy each decide on their own. A requested level that is not on the scale is refused first,
  also with no ceiling.
- **Proposed spec change.** Say in §3.14 that an escalation check has three answers a runtime must tell apart:
  within a declared ceiling, above it, and no ceiling declared; and that the third authorises nothing by itself.
  Whether a runtime may act with no ceiling is a policy the spec should name (R3 suggests: not above the default
  of §4.17).
- **Vectors.** `no-ceiling-nothing-to-escalate`, `no-ceiling-at-the-lowest-level`,
  `subject-without-a-level-sets-no-ceiling`, `no-ceiling-level-not-on-the-scale`; for contrast
  `requested-equals-effective`, which has no code.

## 5. Eligibility

### GA-19. "A kind that can never be eligible"

- **Evidence.** `SPEC.md:2207`: "MUST error when a step's `uses` names a kind that can never be eligible".
  `SPEC.md:2088`: "SHOULD warn when `uses` resolves to a unit that is not `kind: skill`". `load_eligible` is
  defined for `skill` and `playbook` only (`SPEC.md:2156`, `:2169`), so `knowledge`, `schema` and `policy` can
  never be eligible either, and by the plain words `:2207` swallows `:2088`. RFC-0028:218-221 has the intended
  reading: the error is for `executable`, `service` and unknown kinds, the warning for the other three. The spec
  lost the list when it promoted the rule.
- **Also only in the RFC.** A `uses` target from a composed manifest is reported as unverified and never enacted
  (RFC-0028:227-231, 253-255). §4.3c does not carry the rule. And `SPEC.md:1631` gives `load_eligible` a "Default:
  `false` for `skill`/`playbook`" and no default for the kinds where declaring it is an error.
- **Chosen.** RFC-0028's list. A `knowledge`, `schema` or `policy` target gets the warning, and, when the playbook
  is granted, the error of `SPEC.md:2199-2200` as well, since the target is not eligible. A playbook target is the
  nesting error of `SPEC.md:2083`. An enactor's view is separate from a validator's: `Unit.Eligible` is false for
  a granted skill with no `action_scope`, as `SPEC.md:2208-2210` requires of an implementation that enacts without
  a validator, and `StepEnactable` is false for an inline step, a composed target and an ungranted playbook.
- **Vectors.** `eligibility.json`, 10 units and 14 steps.

## 6. G1: the MUSTs a static tool cannot check

G1 asks for three classes of field. In these sections every rule falls into one of two groups, and the spec does
not mark which.

**Decidable from the manifest** (the package implements them; the vectors pin them): the minimum and its binding
sources; reference resolution and cycles; mandatory sources; the capping table; whether an attempt is inside a
scope; the union of denies and its binding source; the eligibility rules of a unit and of a step; whether a
requested level needs escalation and what the request must name; the level after a grant; the grant-scope and
expiry rules; whether a purchase is held.

**Needs a runtime.** Each of these is a MUST or MUST NOT on an actor that a validator never sees. A static tool
can report the declaration and the decision; it cannot observe the act.

| Clause | Line | What only a runtime can do |
|---|---|---|
| The evaluator MUST record which sources bound | `SPEC.md:1471` | Keep the record. The package returns it. |
| An agent below `confidence_threshold` MUST raise a request before the output is surfaced | `SPEC.md:1579-1581` | The confidence exists only after synthesis and is self-reported |
| A partial grant of a tie MUST NOT be treated as changing the level; the level MUST be recomputed | `SPEC.md:1585-1591` | Hold grants and apply them. The recomputation itself is static. |
| A request whose level does not exceed the current one MUST be rejected | `SPEC.md:1592-1593` | Receive the request. The comparison is static. |
| A standing grant against a mandatory source MUST carry a forced expiry; a confidence grant MUST be `single_use` | `SPEC.md:1594-1599` | Issue and expire grants |
| `denied`: "the agent MUST NOT take this action" | `SPEC.md:3187` | Stop the agent |
| `deny` entries: the skill MUST NOT invoke, read, write or exercise | `SPEC.md:1850-1852` | Intercept the tool call or file access. Pass the path of the file that is opened: links resolved, relative to the manifest's directory, folded with the entries where the volume folds case or Unicode normal forms (GA-5, GA-8) |
| MUST NOT convert between currencies; MUST NOT treat a passing adjudication as proof of payment; MUST apply a session budget too | `SPEC.md:1933`, `:1942`, `:1945` | See the purchase, the wallet and the session |
| Without concurrency, steps MUST be enacted in declaration order | `SPEC.md:2015` | Schedule |
| MUST record which kind of failure; MUST record `confirmed`, `not_confirmed` or `not_evaluated`; MUST NOT treat `not_evaluated` as `confirmed` | `SPEC.md:2021`, `:2028-2029` | Evaluate a prose `success_condition` against the world |
| A step MUST NOT be enacted unless everything it depends on completed; no further step after an abort | `SPEC.md:2038`, `:2043` | Know what completed |
| An orchestrator MUST NOT perform step work itself | `SPEC.md:2068` | The spec says so itself: "no validator can check it" (`SPEC.md:2074`) |
| A checker MUST apply a playbook `deny` to every step, also after `continue` or a resumed escalation | `SPEC.md:2139-2141` | Be called at every step. Each decision is static. |
| A grant resolved against a prohibited attempt MUST NOT cause enactment; no outcome may enact a denied action | `SPEC.md:2128`, `:2146` | Enact or not. `Decision.Prohibited` marks the refusal as final. |
| A step MUST NOT be enacted unless the playbook and the used unit are both eligible; the rules apply when enacting without a renderer | `SPEC.md:2175-2176`, `:2208-2210` | Enact or not. `StepEnactable` gives the answer. |

**This confirms G1 and sharpens it.** `action_scope` is "advisory metadata at the parser level"
(`SPEC.md:1820`), all KCP metadata is "advisory" (`SPEC.md:3962`), and the clauses above bind runtimes. The
governing class needs two parts in the spec: the *decision*, which is a pure function and belongs to a "Checker"
conformance class with vectors, and the *enforcement*, which belongs to the Runtime class and can only be tested
with a runtime harness. Today both are written as one MUST. Splitting them is what makes G3's vectors possible:
every row above has a static half that this package returns and a runtime half that it does not touch.

## 7. G3 and C2: status

G3 and C2 proposed vectors for effective authority and for `action_scope` matching. Both exist now, with four
more files for rules that turned out to be as static: 282 cases in six files, all derived by hand. Writing them
changed G3 in three ways: the pattern language is not settled by "`**` crosses segments" (GA-7); the cycle rule
cannot be pinned until the spec says where a block may stand (GA-4); and the empty minimum has to be an error for
the "cannot be raised" property to hold (GA-3). The playbook step graph, which G3 also names, is not implemented
in this package yet.

## 8. Editorial

- RFC-0025:203 and :412 cite "§14.3" for `composition.includes` and "§21.2" for `superseded_by`. The spec has
  composition in §3.11 and no §21; `SPEC.md:1476` cites them correctly.
- RFC-0025's example has `kcp_version: "0.21"` (RFC-0025:271) for fields added in 0.27.
- §4.3a is two headings with one number: "`kind`" and "4.3a — skill authority ceiling and negative scope"
  (`SPEC.md:1761`, `:1827`); §4.3b likewise (`SPEC.md:1960`, `:2092`). A citation of "§4.3a" is ambiguous.
