# Findings from the core read path (milestone 1)

Source: the `diag`, `document`, `manifest` and `validate` packages and the conformance runner, written against
`SPEC.md` at tag v0.34.0 and the vendored fixtures. Line numbers are `SPEC.md:line` at that tag. Fixture names are
relative to `conformance/upstream/fixtures/`.

The upstream validation suite passes: **67 passed, 0 failed, 62 skipped**, and no fixture passes through the
`cross-impl` waiver. The reason behind each verdict is pinned in `conformance/testdata/fixture-verdicts.golden`,
and the verdicts for upstream's own 26 manifests in `conformance/testdata/corpus-verdicts.golden`.

Each entry says what the evidence is, what the code does and why, and how it relates to the register in
`docs/spec-findings.md`: **confirms** a numbered finding, **corrects** it, or **adds** to it. Entries marked
**new** have no number there yet.

## 1. The numbered findings, one by one

### P1. Scalar typing: confirmed, with three additions

- **Confirmed.** The type of a value comes from the KCP field, never from the YAML loader. `document` keeps the
  source text of every scalar and whether it was quoted; `manifest` converts by field type. `version: 1.10` stays
  `"1.10"`, `kcp_version: 0.10` stays `"0.10"`, `validated: 2026-01-02` stays text, `token_estimate: "12"` and
  `deprecated: yes` are the wrong type. Tests: `manifest.TestScalarTyping`, `manifest.TestWrongTypeIsUndeclared`,
  `document.TestBoolIsYAML12Only`. Fixture `value-semantics/boolean-coercion.yaml` passes on all its `values`
  paths, with seven `wrong_type` warnings.
- **Confirmed.** A value of the wrong type leaves the field undeclared and gives the warning `wrong_type`; in a
  required field it counts as missing (`audience: agent` gives `unit_audience_missing`).
- **Adds: null.** The spec says nothing about YAML null (`scope: ~`, `kind:` with no value). The code reads null
  as "not written", with no diagnostic: `scope: ~` takes the default, `project: ~` is missing. This is the only
  reading under which a commented-out value behaves like a removed line. Test: `manifest.TestNullIsAbsent`.
- **Adds: what YAML itself leaves open.** The spec names no YAML version and no schema. Loaders differ on all of
  the following, so two conformant parsers can read one file two ways. The code refuses each with its own code:
  a duplicate mapping key (`duplicate_key`; most loaders keep the last, some the first), the YAML 1.1 merge key
  `<<` (`merge_key`), a mapping or sequence as a key (`non_scalar_key`), more than one document
  (`multiple_documents`), a byte order mark (`bom_present`), a tag outside the YAML 1.2 core schema
  (`unsupported_tag`, which is how `!!python/object` is refused), and the three characters that break a line
  in YAML 1.1 only (`unsupported_line_break`, see N11). Aliases are accepted and bounded (see P7).
  No fixture and no corpus file uses a merge key, an anchor or a duplicate key, so nothing upstream decides this.
  Proposed rule: "a manifest is one YAML 1.2 document read with the core schema; duplicate keys and merge keys
  are errors." Pinned by the proposed pairs `yaml/rejected-*` and `yaml/null-is-not-written`.
- **Corrects: a limiting field that cannot be read (rule R3).** Read literally, P1 makes `access: [restricted]`
  undeclared, so the unit becomes `public`: a slip of the author's hand opens the unit. The same holds one level
  up: a unit that writes `sensitivity: [restricted]`, `indexing: [none]`, `authority: denied` or
  `delegation: {max_depth: unlimited}` falls back to the root value, which may be the permissive one. The rule
  implemented: **a field that limits what a consumer may do, and that is written with a value of the wrong type
  or outside its vocabulary, is read as its most restrictive value. Only a field that is not written takes the
  root value or the default.** The fields and their restrictive values are one table, `manifest.LimitingFields()`
  (`manifest/limiting.go`), tested entry by entry (`manifest.TestLimitingFieldsReadAsMostRestrictive`):

  | Field | Read as |
  |---|---|
  | `access` | `restricted` |
  | `sensitivity`, `compliance.sensitivity` | `restricted` |
  | `authority` (the block), `authority.<action>` | every action, or that action, `denied` |
  | `indexing`, `indexing.allow`, `indexing.deny` | `none`; nothing allowed; every permission denied |
  | `delegation` (the block) | `max_depth` 0 and every flag required |
  | `delegation.max_depth` | 0 |
  | `delegation.require_capability_attenuation`, `.require_delegation_proof`, `.audit_chain` | true |
  | `delegation.human_in_the_loop`, `.human_in_the_loop.required` | required |
  | `temporal.valid_from`, `temporal.valid_until` | the window is never active (the bound stays invalid) |

  The rule is applied by the `Effective…` methods and by `Manifest.Map`, so a consumer of either reads the same.
  The validator still reports the value (`wrong_type`, `unknown_access`, `unknown_sensitivity`, …).
  Proposed pairs: `limiting-fields/*`.
- **The rule goes against three sentences of the spec**, and the register should say so:
  `SPEC.md:2769` ("Unknown `access` values MUST be silently ignored by parsers"), `SPEC.md:2816` (the same for
  `sensitivity`) and `SPEC.md:2511` ("Unknown permission values MUST be silently ignored", for `indexing`).
  Ignored, `access: secret` is `public` and `sensitivity: top-secret` is the root's `public`. No fixture pins the
  effective value of an unknown `access` or `sensitivity`, so the fixtures do not decide it. An unknown
  permission in `indexing.allow` is ignored as the spec says (it allows nothing); one in `indexing.deny` makes
  the block read as `none` and gives `unknown_indexing_mode`.
- **Not changed: booleans that the fixture pins.** `SPEC.md:150` has the same hole for `not_for_strict: yes`,
  which becomes false; `value-semantics/boolean-coercion.yaml` requires that reading, so it is kept.
  `load_eligible` was already read the restrictive way (false).
- **Open: limiting fields with no most restrictive value.** `requires_capabilities`, `visibility.conditions`,
  `compliance.data_residency`, `compliance.restrictions` and `auth_scope` limit, and there is no value that
  means "the strictest" for a list of names. When one of them cannot be read, the code leaves it undeclared and
  reports `wrong_type`. A consumer that enforces them should refuse the unit; the spec should say so.
  `rate_limits` is advisory (`SPEC.md` §4.15) and is not treated as limiting.

### P2. Diagnostics channel: confirmed

- Every stage returns `[]diag.Diagnostic` with a stable code, a severity, a path, the unit id and a position.
  The parse stage reports warnings (`wrong_type`, `near_miss_field`) without failing, which is exactly what the
  note at `SPEC.md:161` says a parser has no way to do.
- The third severity is needed. `level2/invalid-circular-dependency.yaml` expects `valid: true` with
  `warnings: []`, and `SPEC.md:2525` requires the cycle to be detected. The code drops the closing edge and
  reports `depends_on_cycle` as **info**. Without an info level the recovery is either silent or a warning the
  fixture does not list.
- **Adds: the walk order decides which edge is dropped**, and the spec gives none. The code fixes it: units in
  declaration order, entries in list order, depth first; the edge that leads back to a unit on the current path
  is dropped (`manifest.Dependencies`, `manifest.TestDependencies`). Two implementations with different orders
  load different dependency sets from the same manifest. The spec should state the order.

### P3. Unknown values and unknown fields: confirmed, with corrections from the fixtures

- **Confirmed.** Unknown fields are kept (`Block.Extra`) and not reported. A name one or two edits from a known
  field gives `near_miss_field`; fixture `diagnostics/near-miss-and-malformed.yaml` passes.
- **Adds: the threshold needs a floor.** "Within two edits" matches unrelated short names (`pots` is two edits
  from `path`). The code never matches names under 4 letters, matches names under 8 letters at one edit only,
  and never matches an `x-` name. Test: `manifest.TestNearMissField`.
- **Confirmed.** Unknown values in describing vocabularies are warnings and the manifest stays valid: `kind`,
  `audience`, `format`, `update_frequency`, relationship `type`, `content_structure`, `indexing`, hints.
  Fixtures `level1/invalid-bad-audience-value`, `edge-cases/invalid-bad-relationship-type`,
  `level2/invalid-content-structure-bad-primary`.
- **Corrects: three unknown values are errors in the fixtures, against the spec text.**
  1. `compliance.sensitivity: top-secret` is invalid in `level3/invalid-compliance-sensitivity-bad-value.yaml`.
     `SPEC.md:2816` says "Unknown `sensitivity` values MUST be silently ignored by parsers" and `SPEC.md:728`
     says parsers "MUST silently ignore ... unknown list values" in `compliance`. The code follows the fixture
     for `compliance.sensitivity` (`compliance_sensitivity_invalid`, error) and the spec for the unit's own
     `sensitivity` (`unknown_sensitivity`, warning). The same value is an error in one field and a warning in
     the other. The spec must pick one.
  2. `delegation.human_in_the_loop.approval_mechanism: sometimes` is invalid in
     `level3/invalid-hitl-bad-value.yaml`. `SPEC.md:540` lists three values and says nothing about others.
     Code: `approval_mechanism_invalid`, error.
  3. `discovery.verification_status: rumored` with `confidence >= 0.5` is invalid in
     `level2/invalid-rumored-high-confidence.yaml`, while `SPEC.md:3681` lists it under "SHOULD produce
     warnings but MUST NOT cause the parser to reject". Code: `rumored-confidence-ceiling`, error (the design
     already had this row).
- **Adds: a rumoured unit with no confidence.** `SPEC.md:3285` says such a unit "MUST declare `confidence <
  0.5`", and the default confidence is 1.0. A unit that is rumoured and declares no confidence therefore breaks
  the rule. The code reports the same error. No fixture covers it.

### P4. `scope` and empty `units`: confirmed

- `level1/invalid-missing-scope.yaml` does not omit `scope`; it sets `scope: ""`, and its comment says parsers
  default an absent scope to `global`. So the fixture pair agrees with `SPEC.md:3737` (default) against
  `SPEC.md:3701` (reject). Code: absent scope gives `unit_scope_defaulted` (info); empty, unknown or non-text
  scope gives `unit_scope_invalid` (error). `level1/invalid-bad-scope-value.yaml` confirms the unknown case.
- `edge-cases/valid-empty-units.yaml` is named valid and expects `valid: false`. Code: `units_empty`, error.
  Its `_note` says runners should accept either behaviour, but it does not contain the string `cross-impl`,
  so upstream's own waiver does not apply to it and a parser that only warns fails the fixture.
- **Adds: `audience`.** `SPEC.md:3737` also defaults an absent `audience` to an empty list, while
  `SPEC.md:3701` rejects a unit without it. No fixture omits `audience`. The code follows §7: absent is an
  error (`unit_audience_missing`), an empty list is a warning (`unit_audience_empty`).
- **Adds: a manifest that only composes.** With `composition.includes`, is `units` still required and
  non-empty? `SPEC.md:228` says required; the example at `SPEC.md:1206-1232` always has local units. The code
  keeps the requirement. An umbrella manifest with no local units is a plausible use the spec should rule on.

### P5. Identifier grammar and duplicates: confirmed

- Unit id outside `^[a-z0-9.\-]+$`: warning `unit_id_pattern`. Duplicate unit id: warning `duplicate_unit_id`,
  first wins (`Manifest.UnitByID`). Both become errors with `Options.Strict`.
- **Adds: a later duplicate is not a unit of the parsed manifest.** No upstream fixture has two units with the
  same id (the only duplicate-id fixtures are `edge-cases/duplicate-task-type-and-agent-ids` and
  `edge-cases/invalid-federation-duplicate-manifest-id`), so nothing upstream pins `unit_count` for this case.
  The consumer view leaves the later unit out: `Manifest.EffectiveUnits`, `Manifest.Map` (and so `unit_count`),
  `UnitByID` and `Dependencies`. The list as written stays in `Manifest.Units`, for a tool that edits the file,
  and the validator judges the list as written. Proposed pair: `identifiers/duplicate-unit-id` (open).
- **Adds: an empty id is not an id.** An entry with no `id`, or with `id: ""`, is never a reference target:
  `task_type_ref: ""` does not resolve to a task type that has no id, and `UnitByID("")` is nil.
- Duplicate id in `task_types` or `agents`: errors; fixture `edge-cases/duplicate-task-type-and-agent-ids.yaml`.
  The two lists are separate id spaces: the same id in both is not a duplicate.
- **Adds: the same grammar has two severities.** `manifests[].id` has the same pattern (`SPEC.md:755`), and
  breaking it is an error in `edge-cases/invalid-federation-bad-manifest-id.yaml`, as is a duplicate
  (`invalid-federation-duplicate-manifest-id.yaml`). For unit ids both are warnings (`SPEC.md:3678`, and the
  comment in `edge-cases/valid-unicode-ids.yaml`). The code follows each fixture.
- **Adds: aliases.** An alias is never a reference target (`SPEC.md:1727`): `depends_on: [old-name]` is
  dangling even when a unit declares that alias. Collisions follow `SPEC.md:1717` (an id beats an alias, the
  first alias wins) and are warnings.

### P6. Lexical path rule: confirmed, with additions

- The rule lives in `manifest.CheckPath` and is applied when the model is built, so a refused path is never
  readable as a value. Fixtures `edge-cases/invalid-absolute-path` (`path_absolute`) and
  `edge-cases/invalid-path-traversal` (`path_escapes_root`) pass as parse errors.
- `a/../b` is accepted: the rule counts depth and refuses only a path that leaves the directory, which is what
  `SPEC.md:3943` says ("`..` that escape the root").
- **Adds.** Not in the spec, chosen here: a backslash is refused (`path_backslash`), because it is a separator
  on one platform and a name character on another; a scheme or a drive letter is refused (`path_has_scheme`);
  a control character is refused (`path_control_character`). The same rule is applied to
  `manifests[].local_mirror` (`SPEC.md:761`).
- **Adds: percent-encoded structure is refused, not decoded.** A path with an encoded separator (`%2f`, `%5c`)
  or a segment that percent-decodes to `.` or `..` (`%2e`), in any letter case, is refused with
  `path_percent_encoded`. `a/%2e%2e/b.md` is refused although it stays inside the directory. Decoding first and
  then counting depth was wrong: in `a%2f..%2f..%2fb` the encoded separators hid directory levels from the
  count, and whether the path left the directory depended on whether the consumer decodes. A path has one
  reading only if such a form is not a path at all. Plain `a/../b` stays accepted. Proposed pair:
  `paths/rejected-percent-encoded-dot-segment`.
- **Open.** `composition.includes[].source` is "a relative path or URL" (`SPEC.md:1243`) and is not checked by
  this rule: a shared base in a parent directory (`../base/knowledge.yaml`) is a likely real use. The spec
  should say whether an include may leave the directory. A query or fragment in a `path` is not refused.

### P7. Limits: confirmed, and one more dimension is needed

- Implemented: 1 MiB of input (`too_large`), 1,000,000 nodes after alias expansion (`too_many_nodes`), depth 64
  (`too_deep`), an alias that contains itself (`alias_cycle`). Expansion is counted arithmetically, so a
  "billion laughs" file is refused without being expanded (`document.TestAliasExpansionIsBounded`).
- **Adds: a limit on the file does not bound the model.** Measured here: a 1 MiB file of `- {}` units took
  3.6 GB to read while a unit held its optional fields inline (about 9 KB per empty unit). Three bounds came
  out of that and belong in the proposed spec text: a unit ceiling (`too_many_units` above 100,000; the spec's
  10,000 at `SPEC.md:949` is the floor), a cap on the number of diagnostics (1,000, then a
  `diagnostics_truncated` notice; an error is always kept, so the verdict does not depend on the cap), and a
  cut of 120 bytes on any manifest value repeated in a message (one long value referred to through 300,000
  aliases would otherwise be copied 300,000 times).
- **Adds: a limit on the nodes does not bound the text.** A long scalar behind an anchor is one node however
  long it is, so 100,000 references to a 690 KB scalar passed the node limit and every rule that read the text
  then worked on 69 GB. The reader now counts the bytes of scalar text after alias expansion and refuses above
  `Limits.MaxExpandedBytes` (default four times `MaxBytes`, 4 MiB) with `expanded_too_large`. A file without
  aliases can never reach the limit. Proposed spec text for P7: "the limits apply to the document after alias
  expansion, in nodes and in bytes of text."
- **Adds: what the diagnostics limit counts.** `MaxDiagnostics` is the number of entries returned, the
  `diagnostics_truncated` notice included; the smallest limit is 2 (one error and the notice). The first
  entries in the fixed order of the rules are kept, and an error is always kept. No rule walks a hash map, so
  the same manifest gives the same list every time (`validate.TestSameManifestSameDiagnostics`).
- **Adds: rules that compare two lists must be linear.** A deny list against an allow list, or a playbook's
  steps against the scope of the unit they use, are quadratic if written the obvious way, and both lists are
  written by the author. `validate.TestLargeListsStayFast`.

### P8. Trigger length: confirmed

- 60 and 20 are counted as written; length is in Unicode code points. Sixty `ø` (120 bytes) and sixty `𝒳`
  (240 bytes, 120 UTF-16 units) are within the limit, sixty-one `ø` are not
  (`validate.TestTriggerLengthCountsCodePoints`). Over the limit is a warning (`trigger_too_long`,
  `too_many_triggers`), an error with `Options.Strict`. No fixture has a non-ASCII trigger, so the three
  reference implementations can disagree here unseen.
- **Adds: the recovery is part of the parsed manifest.** `SPEC.md` §4.9 says a longer trigger is truncated and
  entries past the twentieth are ignored. `Unit.EffectiveTriggers` and `Manifest.Map` return the triggers after
  that recovery, cut by code points and never inside one; `Unit.Triggers` keeps what was written. The
  validator reports the same diagnostics as before. Proposed pairs: `triggers/trigger-61-*`, `triggers/triggers-21`.
- **Adds: an empty trigger and a repeated trigger (A2).** The recovery also leaves out a trigger that holds
  nothing but white space, and a trigger that equals an earlier one of the same unit without regard to letter
  case; the first spelling stays as written. The order is: cut to 60 code points, leave out the empty, leave
  out the repeated, then the first 20 that remain. The limit comes last so that an entry no consumer reads
  cannot push a real trigger out: with `[t0, "", T0, t1, …, t19]` counted as written, `t18` and `t19` are
  entries 21 and 22 and would be lost (`manifest.TestEffectiveTriggersOrder`). The cut comes first because two
  entries that differ only after character 60 are one trigger to a consumer, and sixty characters of white
  space are none. The comparison is `manifest.TriggerKey`: Unicode simple case folding from the standard
  library, one code point for one, so `ſ` equals `s` and the three sigmas are one, while `ß` and `ss`, `İ` and
  `i`, and a composed and a decomposed `é` stay different (Q2). The normal form of the query engine (NFC, case
  fold, NFC) is the reference and replaces it when it is in the core. The validator reports the entries as
  written: `trigger_empty` and `trigger_duplicate`, warnings also with `Options.Strict`, because the spec does
  not rule on either. `too_many_triggers` still counts the list as written (`SPEC.md:3670`). This reading of
  "the 20th" differs from the letter of §4.9, which counts written entries; the spec should say that the
  limit counts triggers, not list entries. Proposed pairs: `triggers/trigger-empty`,
  `triggers/triggers-differ-only-in-case` (open, now agreeing).

### S2. `kcp_version`: confirmed

- `SPEC.md:205` says "MUST be `"0.20"`", `SPEC.md:3645` says the current valid value is `"0.20"`, and the
  document is version 0.34. Fixture `edge-cases/invalid-kcp-version-unknown.yaml` expects `valid: true` with a
  warning. Code: any value is processed with the rules implemented here; `kcp_version_unknown` (warning) for a
  value outside 0.1 to 0.34 or for 0.15, which `SPEC.md:3648` says was never a spec version;
  `kcp_version_missing` (warning) when absent. Never an error (`validate.TestKCPVersionNeverRejects`).
- **Adds.** Upstream's own root manifest declares `kcp_version: "0.34"`, so the "0.20" text is contradicted by
  the repository that carries it.

## 2. New findings

### N1. §7 is not the list of errors (adds to S4 and P4)

`SPEC.md:3695-3704` gives eight conditions that "MUST cause the parser to reject the manifest". Other sections
declare at least twenty more as "a validator MUST error" or "a manifest error": playbook structure
(`SPEC.md:2078-2083`), a malformed playbook `deny` (`:2143`), eligibility (`:2193-2207`), the charter
(`:2282-2288`), an `http://` entry in `serving` (`:1322`), a `superseded_by` cycle among `manifests[]` (`:839`)
and among units (§4.22), circular includes (`:1263`). The fixtures add more that no text states: a federation id
or URL that breaks its rule, a unit `max_depth` above the root's, the three unknown values under P3. An
implementer who reads §7 as the definition of "invalid" fails `eligibility/composition.yaml` and eleven other
fixtures (five of level 3, three of level 2 and three federation edge cases). §7 should either be the complete list or say that it is not. The code implements all of them; the
codes are in `diag/codes.go` and `diag/codes_lists.go`.

### N2. A fixture expects a warning the spec does not list (new)

`level3/valid-with-payment.yaml` has a unit with `access: restricted` and no `auth` block, and expects the
warning "units with access 'authenticated' or 'restricted' exist but no 'auth' block is declared".
`SPEC.md:498-499` only says a parser must not reject such a manifest; §7 has no such warning. Code:
`auth_block_missing` (warning), and `auth_only_none` when the only method is `none`. The warning is right and
should be added to §7.

### N3. `grant_ceiling` on a task type is used by three rules and defined by none (new; relates to G3)

The spec shows `grant_ceiling` once, at the root (`SPEC.md:1444`), with no field table. But: mandatory sources
"MUST appear in every `grant_ceiling` block in the manifest" and the gap they close is "a leaf task-type simply
not citing it" (`:1479-1481`); the undeclared-ceiling warning is for a task type that "declares neither
`authority_level` nor `grant_ceiling`" (`:1483`); and a reference cycle (`:3702`) cannot form with a single
root block, because a source refers to an entity's own `authority_level` and stops. The code therefore models
`task_types[].grant_ceiling` with the same shape, checks every block, applies the mandatory sources of any
block to all blocks, and looks for cycles along `task_type_ref` from block to block. Only the root form has
fixtures. The spec needs the field table and a sentence on where `mandatory_sources` may be declared.
Proposed pair: `grant-ceiling/task-type-missing-mandatory-source` (open).

### N4. The defaults of `discovery` trip its own rules (new)

`verification_status` defaults to `verified` and `confidence` to 1.0 (`SPEC.md:3262`). §7 warns for `verified`
without `verified_by` (`:3268`, `:3574`). Read literally, every unit with a `discovery` block that does not
state a status gets that warning. The code applies the discovery rules to declared values only, including
values inherited from the root block; a default is not a claim. Even so, upstream's own
`level2/valid-with-discovery.yaml` and two corpus examples declare `verified` without `verified_by` and get the
warning.

### N5. `content_hash`: a valid fixture carries a 65-digit SHA-256 (adds to T4)

`level2/valid-content-hash.yaml` declares `algorithm: sha256` with a value of 65 hexadecimal digits and expects
`valid: true`. The spec gives no length or case for the digest. Code: an unknown algorithm or a value that is
not hexadecimal is an error (`content_hash_algorithm`, fixture `level2/invalid-content-hash-algorithm`;
`content_hash_malformed`); a wrong length is only a warning (`content_hash_length`), because the fixture
requires the manifest to be valid. Such a hash can never match. Upstream should fix the fixture, and the spec
should state lowercase hexadecimal of the exact length, after which the length becomes an error here. The same
shape rules are applied to `trust.content_integrity.manifest_hash` and to an include's pin.

### N6. Fixtures without an expected file hide two defects (adds to C5)

Ten YAML files in the validation families have no `.expected.json` and are skipped by every runner:
`edge-cases/valid-federation-version-pin-mismatch`, `level2/valid-with-freshness-policy`,
`level2/valid-with-requires-capabilities`, `level3/invalid-discovery-rumored-high-confidence`,
`level3/valid-federation-version-pin`, `level3/valid-with-authority`, `level3/valid-with-discovery`,
`level3/valid-with-freshness-and-capabilities`, `level3/valid-with-freshness-policy-root-default`,
`level3/valid-with-visibility`. This implementation's verdict for each is in the golden file. Two disagree with
their names:

- `level3/valid-with-freshness-and-capabilities.yaml` has `manifests[].url: /security/knowledge.yaml`, which is
  not HTTPS. By the rule that `edge-cases/invalid-federation-http-url` tests it is **invalid**
  (`manifest_ref_url_invalid`).
- `level3/valid-with-freshness-policy-root-default.yaml` has `update_frequency: quarterly`, which is outside
  the vocabulary (warning).

Also: eight fixtures named `invalid-*` expect `valid: true` (they test warnings), and `valid-empty-units`
expects `valid: false`. The names should follow the verdict.

### N7. Upstream's own manifests do not pass upstream's own warnings (new; relates to S3 and S5)

All 26 `knowledge.yaml` files of the corpus are valid here, but 12 produce warnings:

- The root `knowledge.yaml` uses `authority:` for publisher details (`owner`, `repo`, `license`, `website`,
  `org_manifest`). §4.17 defines `authority` as the action permissions, where any other key is a custom action
  whose value must be `initiative`, `requires_approval` or `denied`. Five warnings. It also has
  `discovery.confidence: high` (not a number) and `version: "0.21"` (not Semantic Versioning, `SPEC.md:3656`),
  and the unknown root fields `entity`, `signing` and `spec_version`.
- Four examples declare `auth.methods[].type: oauth2` with no `issuer`, which `SPEC.md:439` makes required
  (`examples/a2a-agent-card` writes `flow` and `token_endpoint` instead, which the spec does not define).
- `examples/scenario3-financial-aml` writes `compliance.data_residency` as a mapping (`regions: [EU]`); the
  spec says a list (`SPEC.md:639`).
- Seven examples use audience values outside the vocabulary, such as `researcher`, `analyst`, `partner` and
  `consumer`.
- Five examples set `auth_scope` on units whose `access` is not `restricted`, which §7 lists as a warning
  (`SPEC.md:3679`).
- Two examples use `approval_mechanism: custom` without the `docs_url` that `SPEC.md:541` requires.

None of this is caught upstream because nothing validates the examples in CI with warnings shown. The corpus
golden file now does it here.

### N8. Required fields inside optional blocks have no stated consequence (adds to S4)

The tables mark fields REQUIRED inside blocks that are themselves optional (`issuer` for `oauth2`, `header` for
`api_key`, `currency` and `price_per_request` for `x402`, `from`/`to`/`type` of a relationship, `source` of an
include, a step `id`) without saying what a parser does when one is missing. The code reports
`required_field_missing` as a warning: the entry cannot be used and the manifest stays valid. The exceptions
are the ones a fixture or a "MUST error" sentence makes errors (a federation `id` or `url`, playbook steps).

### N9. `uses` naming a unit that is not a skill has two rules (new)

`SPEC.md:2088` says a validator should warn; `SPEC.md:2207` says a validator must error when the kind "can
never be eligible". The code applies both: `executable`, `service` and any unknown kind are errors
(`step_uses_never_eligible`), `knowledge`, `schema` and `policy` are warnings (`step_uses_not_skill`). The
error is applied to every playbook, eligible or not, as the sentence is written.

### N10. Smaller choices (new)

- **Deprecated without a successor** (`SPEC.md:2838`): a `relationships` entry of type `supersedes` pointing at
  the unit counts as a successor, as well as another unit's `supersedes` field. The spec names only the field.
- **Dates.** One rule for every field that holds a time, `temporal.ParseBound`: a date `YYYY-MM-DD`, or an
  RFC 3339 datetime with an offset (`Z` or `+02:00`). A datetime without an offset is **not** read as UTC; it is
  refused with `invalid_date`, because the instant it names depends on where the reader is. A date-only
  `valid_until` covers the whole UTC day (`SPEC.md:3559-3561` says inclusive). A `valid_from` or `valid_until` that
  cannot be read is reported and the window counts as never active; the rules that compare the two ends do not
  guess. No upstream fixture and no corpus manifest holds a value this rule refuses: every value is a date or a
  datetime ending in `Z`. `Validate` takes the time as `Options.Now`; when it is zero and a unit has a
  `valid_until` that could be judged, the info `temporal_expiry_not_checked` says that the expiry rule did not
  run. Relates to Q7.
- **`serving`.** `SPEC.md:1321` names `http://` as the error; any entry that is not `https://` is refused the
  same way (`serving_not_https`), because a verifier could never match it.
- **Federation URLs.** A `manifests[].url` (and an include `source` that is a URL) whose host is an address
  that `federation/netguard` refuses, or `localhost`, gives the warning `private_address`. An IPv4 address in a
  spelling that hides it (`127.1`, `2130706433`, `0x7f.0.0.1`, `0177.0.0.1`, `0`) counts as not public: no
  honest manifest writes an address that way, and resolvers disagree on what it means. A URL that does not
  parse is `manifest_ref_url_invalid`, an error. This is a lexical warning for the author and the static part
  of T7; the control is the check of the dialed address in `federation/netguard`.
- **Versions.** `version` is checked against the grammar of Semantic Versioning 2.0.0 exactly
  (`validate.TestSemverGrammar`, with the examples semver.org links to). `SPEC.md` says "semver" and gives no
  grammar; the reference implementations use a loose pattern that accepts `1.2.3-01` and `1.2.3+a+b`.
- **Unit `delegation`.** A unit that sets a boolean constraint to false where the root sets it to true gives
  the warning `delegation_relaxed`; `SPEC.md:566` forbids relaxing and spells it out only for `max_depth`
  (`delegation_depth_exceeds_root`, error, fixture `level3/invalid-delegation-depth-unit-exceeds-root`).
- **Merge depth.** The spec does not say whether a unit `delegation`, `compliance` or `rate_limits` block
  replaces the root block or merges with it. The code merges `delegation` and `compliance` field by field at
  every level, so no root constraint is lost when a unit sets one field: a unit that writes only
  `human_in_the_loop: {approval_mechanism: uma}` keeps the root's `required: true`. It replaces `rate_limits`
  as a whole, like `payment` (`SPEC.md:2872`). Proposed pairs: `delegation/*` (open).
  `manifest.EffectiveSensitivity` reads the unit's own `sensitivity` first, then its effective
  `compliance.sensitivity`; `SPEC.md:641` and `SPEC.md:3105-3111` disagree on that order.

### N11. Three characters are line breaks in YAML 1.1 only (new; adds to P1)

- **Evidence.** YAML 1.1 treats U+0085 (next line), U+2028 (line separator) and U+2029 (paragraph separator)
  as line breaks. YAML 1.2 does not (YAML 1.2.2 §5.4: only LF and CR). `SPEC.md:135` requires YAML 1.2, and
  the loaders in use are split: libyaml, PyYAML and the Go parser used here are 1.1 scanners. Measured with
  the Go parser: `a: 1\n# c<U+0085>b: 2` reads as `{a: 1, b: 2}`; a 1.2 loader reads `{a: 1}` and a comment.
  So `# internal only<U+2028>    access: restricted` is a restricted unit to one reader and a public unit to
  another, and a signature covers both.
- **Resolution.** The file is refused when it contains one of the three characters anywhere, also in a comment
  or a quoted scalar: `unsupported_line_break`, a parse error (`document.TestYAML11LineBreaksAreRefused`).
  Proposed pairs: `yaml/rejected-line-break-nel`, `-ls`, `-ps`.
- **Proposed spec sentence**, after `SPEC.md:135`: "A manifest MUST NOT contain U+0085, U+2028 or U+2029.
  YAML 1.1 parsers read these characters as line breaks and YAML 1.2 parsers do not, so a file that contains
  one has two readings. A parser MUST reject it."

### N12. A root `superseded_by` is inherited by the unit it names (new; relates to V10)

- **Evidence.** `SPEC.md:3567` (§4.22) lets the root `temporal` block give defaults that units inherit, and the merge
  is field by field. With root `temporal: {superseded_by: a}`, unit `a` inherits `superseded_by: a` and
  supersedes itself: `temporal_superseded_cycle` (`validate.TestRootSupersededByIsInheritedByItsOwnTarget`).
- **Resolution.** Kept as the merge rule gives it; the diagnostic is correct for the manifest as merged.
- **Proposed spec change.** `superseded_by` names one successor of one unit and has no meaning as a default.
  Either say that the root `temporal` block has no `superseded_by`, or that it is not inherited.

### N13. A list entry of the wrong type (new; adds to P1)

- **Evidence.** P1 says what a field of the wrong type is (undeclared). It does not say what an entry of a list
  is when it has the wrong type: `units: [just-text, {…}]`, `grant_ceiling: {sources: [oops]}`,
  `steps: [oops, {id: s, uses: sk}]`, `manifests: [oops]`, `serving: {manifest: [[http://x], {a: b}]}`.
  Dropped silently, each of these manifests was valid, and the rules for the list never saw the entry. For a
  list that grants or limits, the result was wider than what the author wrote: a deny list one entry short, a
  grant ceiling computed from fewer sources, a `serving.manifest` list that is present and empty, which
  `SPEC.md:1318-1320` defines as "no URL is authoritative".
- **Resolution.** The model counts the entries it left out, per list (`Opt.Dropped`). The validator reports at
  least what an empty entry in the same place gives: `list_entry_malformed` (error) for `units`, `steps`,
  `manifests`, `grant_ceiling.sources`, `grant_ceiling.mandatory_sources` and a charter's `scope.never`;
  `serving_not_https` for `serving`; `playbook_deny_malformed` for a playbook's `deny` (`SPEC.md:2143`) and
  `deny_malformed` for the `deny` of any other unit. A whole value of the wrong type in a list or block that limits is
  an error too (V13 in the register). Proposed pairs: `list-entries/*`.
- **Proposed spec text.** "An entry of the wrong type in a list of mappings is a validation error. An entry of
  the wrong type in a list that denies or limits is a validation error; a parser MUST NOT apply the list
  without it."
- **Adds: `deny` outside playbooks.** `SPEC.md:2143` requires the error for "a malformed playbook `deny`" only.
  A skill's `deny` narrows what the skill may do in the same way, and a deny list read one entry short is
  wider. The code makes it an error on every kind, with its own code so that the playbook rule keeps its name.

### N14. A shared list is decoded once per reference (new; adds to P7)

- **Evidence.** Measured with the default limits: a 19 KB file, one list of 1000 empty steps behind an anchor
  and 990 units with `steps: *s`, is 98 MB after decoding. Each reference is decoded into its own slice of
  structs. The text limit of P7 does not bound this, because an empty mapping has no text. The node limit
  does: at most 1,000,000 nodes after expansion, and the largest entry a node can become is a unit (368 bytes,
  at most 100,000 of them) or a step (96 bytes). The worst case measured is about 100 bytes per node, so
  about 100 MB for any file within the default limits, whatever its size.
- **Resolution.** Bounded, not proportional to the file. A caller that needs a smaller bound lowers
  `Limits.MaxNodes`. Decoding a shared list once and sharing the result would make the model proportional to
  the file; it is not done, because a diagnostic names the place of each reference.
- **For the spec.** The limits of P7 should be stated as limits on the document after alias expansion, with
  the note that the memory of a typed model is a multiple of the node limit.

### N15. A `%YAML` directive (new; adds to P1; V15 in the register)

- **Evidence.** `SPEC.md:135` requires YAML 1.2. YAML 1.2.2 §6.8.1: "The YAML directive specifies the version of
  YAML the document conforms to." Measured before the correction: `%YAML 1.2` was refused as `invalid_yaml`
  ("found incompatible YAML document"), `%YAML 1.1` and `%TAG` were read, `%YAML 1.3` was refused. The library
  is a YAML 1.1 parser and compares the version with 1.1.
- **Resolution.** `%YAML 1.2` at the start of the file is read; any other version is
  `yaml_version_unsupported`; `%TAG` is `tag_directive_unsupported`. This is narrower than §6.8.1 allows a
  YAML processor, which "must also accept documents with an explicit `%YAML 1.1` directive" and should
  process a higher minor version with a warning: a manifest has one version.
- **How it is read.** The library cannot be told to accept 1.2. It gets a copy of the file in which the
  directive says 1.1: one byte, the digit after the point. Lines and columns are unchanged
  (`document.TestDirectiveKeepsEveryPosition`, `TestDirectiveKeepsThePositionOfEveryDiagnostic`, and
  `TestDirectiveOnEveryUpstreamFile`, which reads all 219 fixture, corpus and proposed files behind the
  directive and behind a comment line of the same length and requires the same tree or the same refusal).
  `Document.Bytes` is the caller's slice (`TestDirectiveNeverChangesTheBytes`).
- **Where a directive is recognised.** At the start of the stream only: among blank lines and comment lines
  before the first `---` (YAML 1.2.2 productions 82, 202 and 209). Nothing but those lines has been read
  there, so a block scalar or a quoted scalar cannot have begun, and `%YAML 1.2` at a line start inside one is
  content (`TestDirectiveOnlyAtTheStartOfTheStream`). The library itself looks further: it skips a leading
  `...` line and then honours a directive. It now returns stream nodes, which name the directives it read, and
  a directive that the scan did not allow is refused from that report
  (`TestDirectiveTheParserFindsElsewhereIsRefused`). `%YAML 1.2` after a leading `...` is valid YAML 1.2
  (production 211) and is refused here as `invalid_yaml`: the rule is "a manifest MAY begin with `%YAML 1.2`".
- **Found by the fuzzer.** In `#<U+2029>0`, then a line `%YAML 1.2`, the library ends the comment at U+2029
  and reads `0` as content. The scan for directives therefore runs after the refusal of U+0085, U+2028 and
  U+2029 (N11), never before.
- **Proposed spec sentences**, after `SPEC.md:135`: "A manifest MAY begin with `%YAML 1.2`. A parser MUST
  reject any other `%YAML` version." And: "A manifest MUST NOT contain a `%TAG` directive."

## 3. About the suite itself (adds to C3)

- The three upstream runners differ: the TypeScript runner has file-name exceptions and waives the warnings
  check. This runner follows the strictest (Java and Python) and passes without either.
- "Any error passes": a fixture that expects `valid: false` passes on any error, so a runner cannot tell the
  intended rule from an unrelated one. The golden file with codes is this repository's answer; upstream's
  answer would be an expected code per fixture.
- The `values` check needs every known field to be present in the projection with a null for "undeclared";
  a path that does not resolve is a failure. `Manifest.Map` does this; `MapCompact` leaves the nulls out for
  output.

## 4. Proposed pairs for these findings

`TestConformanceProposedFixtures` runs all 81 pairs under `conformance/proposed/fixtures/`: 68 passed, 13 open and
agreeing, 0 open and differing, 0 failed. The two pairs from the author module, `depends-on/cycle-of-two` and
`depends-on/self-dependency`, first expected a `depends_on` cycle to be an error. They now expect what upstream's
`level2/invalid-circular-dependency` expects, `valid: true` with no warning; the code reports the cycle as info
(see P2). Four of the open pairs come from the author module, for rules the spec does not have and the validator now does:
`depends-on/duplicate-entry` and `audience/duplicate-value` expect a warning for a name that is twice in one list
(A11), and `required-text/intent-only-white-space` and `required-text/project-only-white-space` expect a required
text of white space to be missing (A12).

The format has one addition beyond `warning_count` and `_open`: the key `effective`, for the values that apply
to a unit after the merge with the root. Without it no pair can pin a merge rule (V10) or the fail-safe reading
of a field that falls back to the root (rule R3), because `values` shows what each unit wrote.

