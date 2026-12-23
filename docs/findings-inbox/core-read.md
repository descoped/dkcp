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
  (`unsupported_tag`, which is how `!!python/object` is refused). Aliases are accepted and bounded (see P7).
  No fixture and no corpus file uses a merge key, an anchor or a duplicate key, so nothing upstream decides this.
  Proposed rule: "a manifest is one YAML 1.2 document read with the core schema; duplicate keys and merge keys
  are errors."
- **Corrects: a limiting field of the wrong type.** Read literally, P1 makes `access: [restricted]` undeclared,
  so the unit becomes `public`: a typing mistake opens the unit. For a field that limits access, "undeclared"
  must not mean "the permissive default". `Unit.EffectiveAccess` reads a value that is outside the vocabulary
  (P3) or of the wrong type as `restricted`; only a unit that writes nothing is `public`. The spec's own boolean
  rule (`SPEC.md:150`) has the same hole for `not_for_strict: yes`, which becomes false; the fixture
  `value-semantics/boolean-coercion.yaml` requires that reading, so it is kept for booleans. The register should
  split the P1 rule: describing fields become undeclared, limiting fields become the most restrictive value.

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
  `SPEC.md:3699` (reject). Code: absent scope gives `unit_scope_defaulted` (info); empty, unknown or non-text
  scope gives `unit_scope_invalid` (error). `level1/invalid-bad-scope-value.yaml` confirms the unknown case.
- `edge-cases/valid-empty-units.yaml` is named valid and expects `valid: false`. Code: `units_empty`, error.
  Its `_note` says runners should accept either behaviour, but it does not contain the string `cross-impl`,
  so upstream's own waiver does not apply to it and a parser that only warns fails the fixture.
- **Adds: `audience`.** `SPEC.md:3737` also defaults an absent `audience` to an empty list, while
  `SPEC.md:3699` rejects a unit without it. No fixture omits `audience`. The code follows §7: absent is an
  error (`unit_audience_missing`), an empty list is a warning (`unit_audience_empty`).
- **Adds: a manifest that only composes.** With `composition.includes`, is `units` still required and
  non-empty? `SPEC.md:228` says required; the example at `SPEC.md:1206-1232` always has local units. The code
  keeps the requirement. An umbrella manifest with no local units is a plausible use the spec should rule on.

### P5. Identifier grammar and duplicates: confirmed

- Unit id outside `^[a-z0-9.\-]+$`: warning `unit_id_pattern`. Duplicate unit id: warning `duplicate_unit_id`,
  first wins (`Manifest.UnitByID`). Both become errors with `Options.Strict`.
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
  a control character is refused (`path_control_character`); `%2e`, `%2f` and `%5c` are decoded before the
  check, so `a/%2e%2e/%2e%2e/b` is refused. The same rule is applied to `manifests[].local_mirror`
  (`SPEC.md:761`).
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
- **Adds: rules that compare two lists must be linear.** A deny list against an allow list, or a playbook's
  steps against the scope of the unit they use, are quadratic if written the obvious way, and both lists are
  written by the author. `validate.TestLargeListsStayFast`.

### P8. Trigger length: confirmed

- 60 and 20 are counted as written; length is in Unicode code points. Sixty `ø` (120 bytes) and sixty `𝒳`
  (240 bytes, 120 UTF-16 units) are within the limit, sixty-one `ø` are not
  (`validate.TestTriggerLengthCountsCodePoints`). Over the limit is a warning (`trigger_too_long`,
  `too_many_triggers`), an error with `Options.Strict`. No fixture has a non-ASCII trigger, so the three
  reference implementations can disagree here unseen.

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

`SPEC.md:3694-3704` gives eight conditions that "MUST cause the parser to reject the manifest". Other sections
declare at least twenty more as "a validator MUST error" or "a manifest error": playbook structure
(`SPEC.md:2078-2083`), a malformed playbook `deny` (`:2143`), eligibility (`:2193-2207`), the charter
(`:2282-2288`), an `http://` entry in `serving` (`:1322`), a `superseded_by` cycle among `manifests[]` (`:839`)
and among units (§4.22), circular includes (`:1263`). The fixtures add more that no text states: a federation id
or URL that breaks its rule, a unit `max_depth` above the root's, the three unknown values under P3. An
implementer who reads §7 as the definition of "invalid" fails `eligibility/composition.yaml` and eleven other
fixtures (five of level 3, three of level 2 and three federation edge cases). §7 should either be the complete list or say that it is not. The code implements all of them; the
codes are in `diag/codes.go`.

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
- **Dates.** A date-only `valid_until` covers the whole UTC day (`SPEC.md:813` says inclusive); a datetime
  without a zone is read as UTC. `Validate` takes the time as `Options.Now` and skips the expiry warning when
  it is zero. Relates to Q7.
- **`serving`.** `SPEC.md:1321` names `http://` as the error; any entry that is not `https://` is refused the
  same way (`serving_not_https`), because a verifier could never match it.
- **Federation URLs.** A `manifests[].url` whose host is written as a loopback, private or link-local address,
  or as `localhost`, gives the warning `private_address`. This is the static part of T7; the check after DNS
  resolution belongs to the fetcher.
- **Unit `delegation`.** A unit that sets a boolean constraint to false where the root sets it to true gives
  the warning `delegation_relaxed`; `SPEC.md:566` forbids relaxing and spells it out only for `max_depth`
  (`delegation_depth_exceeds_root`, error, fixture `level3/invalid-delegation-depth-unit-exceeds-root`).
- **Merge depth.** The spec does not say whether a unit `delegation`, `compliance` or `rate_limits` block
  replaces the root block or merges with it. The code merges `delegation` and `compliance` field by field, so
  no root constraint is lost when a unit sets one field, and replaces `rate_limits` as a whole, like `payment`
  (`SPEC.md:2872`). `manifest.EffectiveSensitivity` reads the unit's own `sensitivity` first, then its
  effective `compliance.sensitivity`; `SPEC.md:641` and `SPEC.md:3105-3111` disagree on that order.

## 3. About the suite itself (adds to C3)

- The three upstream runners differ: the TypeScript runner has file-name exceptions and waives the warnings
  check. This runner follows the strictest (Java and Python) and passes without either.
- "Any error passes": a fixture that expects `valid: false` passes on any error, so a runner cannot tell the
  intended rule from an unrelated one. The golden file with codes is this repository's answer; upstream's
  answer would be an expected code per fixture.
- The `values` check needs every known field to be present in the projection with a null for "undeclared";
  a path that does not resolve is a failure. `Manifest.Map` does this; `MapCompact` leaves the nulls out for
  output.
