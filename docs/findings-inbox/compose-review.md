# Findings from an independent review of `compose`

A review of the package as it was on `main` at `65c992d`, by a reviewer who did not write it. `SPEC.md:n` is a line
in the spec at tag `v0.34.0`; `RFC-0014:n` and `RFC-0023:n` are lines of the RFC files at the same tag; `K-n` is an
entry in section 16 of [`spec-findings.md`](../spec-findings.md). No reference implementation was read or run.

**Every finding is fixed.** The last line of each entry says where and which test holds it. The entries describe the
package as it was reviewed, and so do the line numbers in them.

Every entry R1 to R13 is **confirmed**: a test in [`compose/review_test.go`](../../compose/review_test.go) failed
because of it. For each one a small fix was tried through `go test -overlay`; the result is under
[The fixes that were tried](#the-fixes-that-were-tried). R14 to R17 have no test: they are about documents and
about tests. The model and the tests that pass are in
[`compose/review_model_test.go`](../../compose/review_model_test.go).

**Severity.** *Critical*: the composed manifest allows what the declaring manifest denies, and nothing says so.
*Major*: a wrong decision, a limit lost in a narrower case, a loss that is not reported, or work without a bound.
*Minor*: the rest.

**Class.** *Code*: the package does not do what the spec, the register or its own documentation says. *Test gap*,
*documentation*: as named.

| | Finding | Severity | Class | Test |
|---|---|---|---|---|
| R1 | A root `visibility.default` lowers the sensitivity that a unit states itself | critical | code | `TestReviewRootVisibilityLowersASensitivity` |
| R2 | A sensitivity that cannot be read becomes a known `restricted` | major | code | `TestReviewUnreadableSensitivityBecomesKnown` |
| R3 | A root `compliance.sensitivity` raises the sensitivity that a unit states itself | major | code | `TestReviewRootComplianceRaisesASensitivity` |
| R4 | The root statements of an included manifest that itself only composes are lost, attestation included | critical | code | `TestReviewAttestationOfAComposingIncludeIsLost`, `TestReviewRootStatementsOfAComposingIncludeAreLost` |
| R5 | The list of attesters can be dropped | major | code | `TestReviewAttesterListIsLost` |
| R6 | The key set of the attestation URL can be replaced | major | code | `TestReviewAttestationKeySetIsReplaced` |
| R7 | Five kinds of override make a unit more permissive and are not reported | major | code | `TestReviewOverrideWidensWithoutAReport` |
| R8 | A limit that an override writes with an unreadable value is left out | major | code | `TestReviewUnreadableLimitOnAnOverrideIsDropped` |
| R9 | `external_depends_on` of an override in an included manifest is carried and captured | major | code | `TestReviewExternalDependencyOfAnOverrideIsCaptured` |
| R10 | Units that cannot be read are left out, and the composed manifest is valid | major | code | `TestReviewUnreadableUnitsAreLeftOut` |
| R11 | The work of the overrides grows with their number times the size of the unit | major | code | `TestReviewOverridesCostQuadraticWork` |
| R12 | `./a:b.md` becomes `a:b.md`, which is refused as a URL | minor | code | `TestReviewPathWithAColonBecomesAScheme` |
| R13 | The path of a remote unit can come to name a local file | minor | code | `TestReviewRemotePathNamesALocalFile` |
| R14 | K3 does not record that RFC-0023 says the opposite about aliases | minor | documentation | none |
| R15 | That an override of `audience` or `payment` is not reported is decided in a test only | minor | documentation | none |
| R16 | Rules that no test holds | minor | test gap | none |
| R17 | Two cases marked open are departures from a MUST, not open questions | minor | documentation | none |

---

## The findings

### R1. A root `visibility.default` lowers the sensitivity that a unit states itself

- **Where.** `compose/units.go:33`, `u.Visibility = m.EffectiveVisibility(&w)` in `applyDefaults`.
- **Input.** `base.yaml` has the root `visibility: {default: public}` and a unit with `sensitivity: restricted`.
  `knowledge.yaml` includes it and writes nothing else.
- **Result.** In `base.yaml` `Manifest.SensitivityForCeiling` gives `restricted`, and a query with
  `sensitivity_max: public` does not return the unit. In the composed manifest it gives `public`, and the same query
  returns the unit. No error and no warning. The same happens to the units of the composing manifest itself as soon
  as it has an include.
- **Why.** A visibility block on the unit has precedence over the unit's `sensitivity` (`SPEC.md:3114-3116`). For a root
  default the text says two things (`SPEC.md:3102-3112`, `:3114`), and `manifest` has settled it:
  `SensitivityForCeiling` takes the higher of the two. Writing the root block onto the unit turns the second case into
  the first. K6 says "for every value the manifest model can compute for a unit, the composed manifest gives the value
  the declaring manifest gives". That is not so for this value.
- **How common.** `TestReviewCeilingIsKeptByComposition` draws a sensitivity, a visibility default and a compliance
  sensitivity at random at the root and on the unit: of 2000 units, 525 are below the ceiling of their own manifest
  after composition (R1 and R2 together) and 17 above it (R3).
- **Fix.** When the unit has no visibility block and states a sensitivity, write the root block with its `default`
  set to what `SensitivityForCeiling` gives for the unit in its own manifest.
- **Fixed in** `4da6ca6` and `b3fa0e1`: the root block is carried as written and the unit remembers that it is a default
  (`Manifest.WithRootDefaults`); the text of the fix above would have changed what `EffectiveVisibility` answers. Test:
  `TestReviewRootVisibilityLowersASensitivity`, `TestEveryAccessorAnswersAsInTheOwnManifest`,
  `TestWithRootDefaultsRemembersWhoStatedAValue`, and in `render` `TestComposedSensitivityDecidesTheRender`.

### R2. A sensitivity that cannot be read becomes a known `restricted`

- **Where.** `compose/units.go:33` and `:49-51`: `EffectiveVisibility` and `EffectiveCompliance` replace an unreadable
  level with `restricted`, and that text is written onto the unit.
- **Input.** A root `compliance: {sensitivity: secret}`, a root `visibility: {default: secret}`, or
  `compliance: {sensitivity: secret}` on the unit.
- **Result.** In its own manifest the sensitivity of the unit is unknown, above every ceiling, `restricted` included.
  In the composed manifest it is `restricted`, so `sensitivity_max: restricted` returns the unit.
- **Why.** `EffectiveSensitivity` is the label and `SensitivityForCeiling` is the rank under a ceiling. The comments of
  the `manifest` package say that the first must not be used for the second. Sealing the label does that.
- **Fix.** Write the root value as written, not its reading. The reading is applied again by every consumer. A
  compliance block that is not a mapping needs an unreadable `sensitivity` beside the fields taken from the root;
  `manifest` has no exported way to make one and needs it.
- **Fixed in** `4da6ca6` and `b3fa0e1`: every value is carried as written, readable or not. Test:
  `TestReviewUnreadableSensitivityBecomesKnown`, `TestEveryAccessorAnswersAsInTheOwnManifest`.

### R3. A root `compliance.sensitivity` raises the sensitivity that a unit states itself

- **Where.** `compose/units.go:49-51`.
- **Input.** Root `compliance: {sensitivity: restricted}`, unit `sensitivity: public`.
- **Result.** `public` in its own manifest, `restricted` in the composed one: a query with a ceiling no longer finds
  the unit. It denies too much and not too little.
- **Why.** By `SPEC.md:3105-3112` the unit's `sensitivity` comes before the root's `compliance.sensitivity`. Two values
  on one unit are the higher of the two.
- **Fix.** Do not write the root's `compliance.sensitivity` onto a unit that states `sensitivity`.
- **Fixed in** `4da6ca6` and `b3fa0e1`: with R1: an inherited `compliance.sensitivity` is read as the default of the
  root. Test: `TestReviewRootComplianceRaisesASensitivity`, `TestReviewCeilingIsKeptByComposition`.

### R4. The root statements of an included manifest that itself only composes are lost

- **Where.** `compose/resolve.go:981-1004`, `checkRootStatements`: `by[p.Source]` counts the units a manifest declares,
  and a manifest with none is skipped.
- **Input.** `knowledge.yaml` includes `middle.yaml`. `middle.yaml` has `require_attestation: true`, includes
  `base.yaml` and has no units of its own (K18 allows that). `base.yaml` has a unit with `access: restricted`.
- **Result.** `middle.yaml` composed on its own requires attestation for the unit. `knowledge.yaml` composes without an
  error and without a warning, and requires nothing. K7 says that this composition fails with
  `composition_attestation_lost`. The same happens to `trust.audit`, `grant_ceiling`, `task_types`, `agents`,
  `authority_level_scale` and `external_relationships`: no `composition_root_not_carried`.
- **A second form.** When `middle.yaml` has a public unit of its own, it is asked about that unit only, and the
  restricted unit it includes is still not counted. The test has both forms.
- **Fix.** Count a unit for every manifest it passed through, not only for the one that declares it. The fix that was
  tried takes the units of `composer.done[idx]`. It may count a unit that reached the result by another path, which
  refuses too much; a list of the manifests in `Provenance` is exact.
- **Fixed in** `b3fa0e1`: `Provenance.Through` lists the manifests a unit passed through, on every path, and each is
  judged. The other root statements stay warnings (K7). Test: `TestReviewAttestationOfAComposingIncludeIsLost`,
  `TestReviewRootStatementsOfAComposingIncludeAreLost`, `TestThrough`, `TestUnreadableRootStatementIsReported`, and in
  `render` `TestComposedAttestationIsNotLost`.

### R5. The list of attesters can be dropped

- **Where.** `compose/resolve.go:1149-1156`, `attestationKept`: it looks for an attester of the composing manifest that
  the included one does not have, and finds none in an empty list.
- **Input.** Both manifests have `require_attestation: true`. The included one adds
  `trusted_providers: [x.example]`, or an `attestation_url`. The composing one names neither.
- **Result.** The composition succeeds, and the composed manifest no longer says who may attest. `SPEC.md:352`: "Agents
  not matching SHOULD be refused access to restricted units." K7 says that a unit that gets a wider set of attesters
  fails the composition.
- **Fix.** Fail when the included manifest names a provider or a URL and the composing one names neither.
- **Fixed in** `b3fa0e1`: the providers must be the same set, and the URL the same text; a shorter list is an error too.
  Test: `TestReviewAttesterListIsLost`, `TestAttestationLost`.

### R6. The key set of the attestation URL can be replaced

- **Where.** `compose/resolve.go:1154-1156`: `attestation_jwks` is never read.
- **Input.** Both manifests name the same `attestation_url`; the composing one has another `attestation_jwks`.
- **Result.** The composition succeeds. `SPEC.md:354` makes the key set the trust anchor for the answers of the URL,
  so the composing manifest decides who can sign an attestation for the included units.
- **Fix.** With an `attestation_url` in the composing manifest, `attestation_jwks` must be equal too, absent included.
- **Fixed in** `b3fa0e1`: `attestation_jwks` must be the same, with or without a URL. Test:
  `TestReviewAttestationKeySetIsReplaced`, `TestAttestationLost`.

### R7. Five kinds of override make a unit more permissive and are not reported

- **Where.** `compose/widen.go:49-53` (only `EffectiveSensitivity` is compared), `:136-142` (only the two bounds),
  `:130-134` (only `max_age_days`), `:249` (`visibility` is named only when the unit had one).
- **Input and result.** Each of these composes without `composition_override_widens`:

  | Unit | Override | What it does |
  |---|---|---|
  | `sensitivity: restricted` | `visibility: {default: public}` | the sensitivity under a ceiling becomes `public` (`SPEC.md:3114-3116`) |
  | `authority: {modify: denied}` | a `visibility` condition with `then.authority.modify: initiative` | an agent with the role may modify |
  | `sensitivity: internal`, `compliance: {sensitivity: restricted}` | `compliance: {regulations: [GDPR]}` | the higher of the two levels is gone |
  | `temporal` with `superseded_by` | `temporal` without it | a superseded unit is selected again (`SPEC.md:3562-3566`) |
  | `freshness_policy` with `on_stale: block` | the same without `on_stale` | a stale unit gives a warning and no block (`SPEC.md:1077`) |

- **Why it matters.** K8 lets an override widen and gives one condition: "never in silence".
- **Fix.** Compare `SensitivityForCeiling` besides the label; compare `superseded_by` and `on_stale`; name
  `visibility` whenever an override writes it.
- **Fixed in** `b3fa0e1`: the five are reported, and so are a reader added to `audience`, a `kind` that is invoked made
  one that is read, and `deprecated` switched off. Test: `TestReviewOverrideWidensWithoutAReport`, `TestOverrideWidens`,
  `TestUnreportedOverrideLoosensNothing`.

### R8. A limit that an override writes with an unreadable value is left out

- **Where.** `compose/units.go:295-299` and `:318`: `limitingOnOverride` follows `manifest.LimitingFields`, which holds
  the fields with a most restrictive reading and not every field that limits.
- **Input.** An override with `requires_capabilities: admin` (text, not a list) or `content_hash: "sha256:00"` on a unit
  without the field.
- **Result.** The unit has no such limit in the composed manifest. On a unit the same values deny: `query` serves no
  unit whose `requires_capabilities` cannot be read (`query/index.go:239`), `trust` refuses the content of one whose
  `content_hash` cannot be read (`trust/serve.go:309`), and `validate` reports an error. The only trace is a
  `wrong_type` warning in `Result.Sources[0].Diagnostics`; `Result.Diagnostics` and the validation of the composed
  manifest say nothing.
- **Fix.** The rule of K17: an override that writes a bound which cannot be read is `composition_entry_malformed`. This
  should hold for every field of `uncompared` and for `not_for` and `not_for_strict`.
- **Fixed in** `b3fa0e1` and `82ff245`: an error for every field that limits, also for text outside a vocabulary and for
  a field inside a block. Test: `TestReviewUnreadableLimitOnAnOverrideIsDropped`, `TestUnreadableLimitOnAnOverride`,
  `TestLimitingFieldsMustBeReadableOnAnOverride`.

### R9. `external_depends_on` of an override in an included manifest is carried and captured

- **Where.** `compose/resolve.go:875-883` drops the field from the units an included manifest declares.
  `applyOverrides` (`:783-787`) writes it back.
- **Input.** `middle.yaml` has `manifests: [{id: peer, url: https://meant.example/...}]` and an override that writes
  `external_depends_on: [{manifest: peer, unit: x}]`. `knowledge.yaml` includes `middle.yaml` and has another manifest
  under the id `peer`.
- **Result.** The composed unit depends on unit `x` of the wrong `peer`, and nothing is reported. This is the capture
  that K7 drops the field for.
- **Fix.** Drop the field, with `composition_external_dropped`, when an override of any manifest but the entry one
  writes it.
- **Fixed in** `b3fa0e1`: as proposed. Test: `TestReviewExternalDependencyOfAnOverrideIsCaptured`.

### R10. Units that cannot be read are left out, and the composed manifest is valid

- **Where.** `compose/resolve.go:867`: `mergeLocal` reads `EffectiveUnits` and never asks `Units.IsInvalid()` or
  `Units.Dropped()`. `finish` (`:238`) then makes a readable list with `entry.Units.With`.
- **Input.** `units` of the composing manifest is a mapping (a missing dash) that was to replace the included unit `a`
  with a restricted one; or `units` of an included manifest is a mapping; or one entry of it is text.
- **Result.** The composition succeeds with no diagnostic of its own, and `validate` accepts the composed manifest. It
  gives an error for the same file on its own. In the first case the included, public `a` is in the result. Only a
  dropped entry of the composing manifest's own list survives into the validation.
- **Also.** `relationships` that cannot be read are lost in the same way.
- **Fix.** `checkList` for `units` in `mergeLocal`, as K17 does for the lists of the composition block.
- **Fixed in** `b3fa0e1`: as proposed; `relationships` that cannot be read are named in a warning. Test:
  `TestReviewUnreadableUnitsAreLeftOut`, `TestUnreadableRelationshipsAreReported`, and in `render`
  `TestComposedUnreadableUnitsGiveNoRender`.

### R11. The work of the overrides grows with their number times the size of the unit

- **Where.** `compose/units.go:327-333` copies every unknown field of the unit for each override that has one;
  `compose/widen.go:147-161` builds a map of a whole list for each override, whether it wrote the list or not.
- **Input and result.** Memory allocated, for 8 times the input:

  | Overrides of one unit | 500 | 4000 | Factor |
  |---|---|---|---|
  | each adds one unknown field | 8 MiB | 373 MiB | 45 |
  | each writes `intent`; the unit has a list of regulations as long | 16 MiB | 856 MiB | 54 |

  A file of 1,013,983 bytes, just under the default document limit, with 41,000 overrides takes 21 seconds on the
  machine of this review, which had other work to do. The run had a context with a deadline of 2 seconds and composed
  to the end.
- **Why.** No limit of K10 counts an override, and `applyOverrides` does not look at the context, so a deadline does
  not end it.
- **Fix.** Copy the unknown fields of a unit once for each merge, as is done for `Overridden`; compare a list only when
  it is another list; check the context in the loop.
- **Fixed in** `b3fa0e1`: as proposed. Test: `TestReviewOverridesCostQuadraticWork`, `TestManyOverridesOfOneLargeUnit`,
  `TestCancelledInTheLoops`.

### R12. `./a:b.md` becomes `a:b.md`

- **Where.** `compose/units.go:229`: `path.Join` removes the leading `./`.
- **Input.** An include in the same directory with a unit `path: "./a:b.md"`, which is a file name
  (`manifest/path.go`, `hasScheme`) and valid in its own manifest.
- **Result.** The composed path is `a:b.md`. `validate` with a root refuses it with `path_has_scheme`. The composed
  manifest is refused although both parts are sound.
- **Fix.** Put `./` in front when the joined path begins with a scheme.
- **Fixed in** `b3fa0e1`: as proposed. Test: `TestReviewPathWithAColonBecomesAScheme`.

### R13. The path of a remote unit can come to name a local file

- **Where.** `compose/units.go:222-225`: when the path is not a URL reference, the unit is returned as it is.
- **Input.** A remote include, through a loader that fetches, with a unit `path: "docs/100%.md"`.
- **Result.** The composed path is `docs/100%.md`, relative to the composing manifest: a consumer that knows nothing of
  composition opens that file beside `knowledge.yaml`. `doc.go` says that it "does not open another one in its place".
  `Result.Location` gives nothing. No diagnostic.
- **Fix.** Escape the path (`url.URL{Path: ...}`) in `rebase` and in `Location`, or refuse the include.
- **Fixed in** `b3fa0e1`: the path is encoded, in the composed path and in `Location`. Test:
  `TestReviewRemotePathNamesALocalFile`.

### R14. K3 does not record that RFC-0023 says the opposite about aliases

`RFC-0023:372-373`: "Namespace prefixes (`as`) apply to aliases: if a source is included with `as: upstream`, alias
`foo` becomes `upstream/foo` in the composed result". K3 and `compose.md` say that aliases take no prefix and rest it on
`SPEC.md:1709` and `:1724`. The choice is right: the spec text wins over an RFC, and its pattern allows neither a slash
nor a colon. The contradiction is evidence for the proposed spec change and is not recorded, against rule 2 of the
project. **Fix.** Name `RFC-0023:372-373` in K3 and in `alias-of-two-includes-warns`.

- **Fixed in** the documents: K3, [`compose.md`](compose.md) and the case name `RFC-0023:372-373`. Test: `_spec` of
  `alias-of-two-includes-warns`.

### R15. That an override of `audience` or `payment` is not reported is decided in a test only

An override may turn `audience: [human]` into `[human, agent]`, or a `payment` tier into `free`. Both are applied and
neither is reported. `SPEC.md:3565` calls a unit "audience/access-eligible", and the audience filter of a query decides
what an agent is shown (`SPEC.md:4075`). The reason for the choice, that `access` and not `audience` says who may read,
is good, and it stands only in `describingFields` in `compose/fields_test.go`. K8 lists the fields that are reported and
does not say that these two are left out on purpose. **Fix.** One sentence in K8.

- **Fixed in** `b3fa0e1` and the documents: an added reader is now reported (R7), because the invariant of the fix
  counts `audience`; K8 says that `payment` and `rate_limits` are not, on purpose. Test: `TestOverrideWidens`,
  `TestEveryUnitFieldIsClassified`.

### R16. Rules that no test holds

62 defects were planted, one at a time, and run against the tests that existed: 52 were seen, 10 were not.

| Planted defect | Now held by |
|---|---|
| The height of a manifest is that of its last include | `TestModelHeightIsTheLongestChain` |
| The list of overridden fields is shared between two uses of a manifest | `TestModelOverriddenFieldsAreNotShared` |
| An override of an unknown field drops the other unknown fields | `TestModelUnknownFieldsAreKept` |
| An override that removes `delegation.max_depth` is not reported | `TestModelAgreesOnWholeUnits` |
| `valid_until` as a date is compared by the start of the day | `TestModelBoundsThatMoveOutwards` |
| A validity bound that could not be read is made readable without a report | `TestModelBoundsThatMoveOutwards` |
| An included `trust` block that cannot be read requires no attestation | `TestModelAttestationThatCannotBeRead` |
| A list of providers in the composing manifest that cannot be read is taken as kept | `TestModelAttestationThatCannotBeRead` |
| `auth`, `payment` and `rate_limits` of the composing root are written onto its own units | `TestModelAgreesOnWholeUnits`; the values that apply do not change |
| A file that grows between `Stat` and the read is cut short | `TestFileThatGrowsWhileItIsRead`, written with the fix |

`view` in `compose/defaults_test.go` has no line for `SensitivityForCeiling`, which is why R1, R2 and R3 were not seen:
with such a line in place of the one for `visibility.default`, `TestDefaultsAreResolvedWhereAUnitIsDeclared` fails. No
proposed case covers a chain of three manifests for K7.

- **Fixed in** `b3fa0e1`: the tenth defect: `RootLoader` reads an open file through an interface, and a test gives it a
  file that grows. Test: `TestFileThatGrowsWhileItIsRead`.

### R17. Two cases marked open are departures from a MUST, not open questions

`SPEC.md:1275-1276`: "A `failed` include MUST render its units `load_eligible: false` at *every* tier and MUST emit a §7
warning". The text settles that the units stay, as pointers. `integrity-hash-mismatch-fails` expects the composition to
fail, and `integrity-failed-include-kept-as-pointer` expects no unit of the include. Both have `_open: true`. K15 and
the notes of the cases state the departure and its reason (the ids are known only by parsing the bytes that failed, and
`load_eligible` is an error on a `knowledge` unit, `SPEC.md:2193-2194`), and the reason is good. The flag alone reads as
"the spec does not say". **Fix.** Mark the two as a conflict with the text, for example with a key of their own, and
keep them out of the count of open questions.

- **Fixed in** the proposed cases: the two have `_departs`, a mark of its own with its own count. Test:
  `TestConformanceProposedComposition`.

---

## The fixes that were tried

Each fix was applied alone to a copy of the source files and run with `go test -overlay ./compose ./conformance`.

- R2, R4 to R13: the tests of the finding pass and no other test changes.
- R1 and R3: the test of the finding passes, and `TestDefaultsAreResolvedWhereAUnitIsDeclared` fails. It compares
  `visibility.default` and `compliance.sensitivity` as written, and those are the values that must change. With `view`
  comparing the ceiling in their place, no test fails because of the fix.
- All of them together, with `view` changed that way: every test of `compose` and `conformance` passes,
  `TestReviewCeilingIsKeptByComposition` included.

## The questions of the review

- **Can composition loosen a limit without a report?** Yes: R1, R2, R4, R5, R6, R7, R8 and R10. `access`, the label
  `sensitivity`, `authority`, `delegation`, `indexing`, the `compliance` lists, `max_age_days`, the two bounds of the
  validity window, a strict `not_for`, and a readable `requires_capabilities` or `content_hash` are reported when an
  override loosens them.
- **Do root defaults stay with their file?** Yes, with the right merge for each field. What fails is the reading of a
  default once it stands on the unit (R1 to R3).
- **Is every reference rewritten to the unit that was meant?** Yes for `depends_on`, `supersedes`, `superseded_by`,
  `contradicted_by`, the three `hints` references, `steps[].uses` and relationships, also in a block that comes from
  the root. No for `external_depends_on` of an override (R9).
- **Is the result the same for every order of evaluation, and is a failure visible?** Yes. Whether a composition fails
  depends on the graph alone.
- **Can a unit of an included manifest name a file outside its directory?** No. The path rule is applied to units and
  to overrides when a file is read, and the composition is refused. R13 is the one path that names another file.
- **Is the composed manifest valid exactly when its parts are sound?** Sound parts give a sound whole, but for R12 and
  for a `superseded_by` cycle over two files, which only the whole can show. The other direction does not hold: R10. By
  its documentation the caller validates each file as well.

## Checked and found sound

**The model.** `review_model_test.go` states the resolution order, the defaults, the prefixes, the paths, the origin of
each unit and the reports of K8 on plain maps, for whole units over up to five manifests in three directories.

| Run | Result |
|---|---|
| `TestModelAgreesOnWholeUnits`, 1,500 random worlds (4,000 before it was shortened) | agrees; 1,146 composed, 354 refused, 243 overrides reported |
| `FuzzModelAgreesOnWholeUnits`, 60 seconds | 106,198 executions, no difference |
| `FuzzCompose` of the package, 60 seconds | 1,126,051 executions, no difference |
| `TestModelGraphVerdict`, 6,000 random graphs | a composition fails exactly on a cycle that can be reached or a chain over the limit; reversing the entries changes neither the verdict nor the units |
| `TestModelSourcesAreNotChanged` | no manifest that was read is changed |
| `TestModelSoundPartsGiveASoundWhole` | no error in a whole of sound parts but a `superseded_by` cycle |

The model left out the sensitivity of units that R1 and R3 are about. Since the fix it has it.

- The order of the resolution, "later wins", whole replacement by a local unit, and the inheritance of an override.
- The merge of each root default, and that none is left in the composed root.
- Integrity: the pin is taken on the bytes that are parsed; an unreadable pin, block or signer id fails; without a
  signer check the include is unverified; the weakest state along a chain. A failed include is always visible.
- The closed prefix (K20), also over three levels.
- Diagnostics are bounded, and an error is never lost to the limit.
- `RootLoader`: the lexical rule, the boundary of the root, regular files only, and the size limit (by reading, and by
  planted defects).
- An excluded unit that a root `grant_ceiling` or `recommended_entry_point` names is not listed by
  `composition_exclude_referenced`; the validation of the composed manifest reports both.
- **The proposed cases.** There are 53, 9 pinned and 44 open, as `conformance/composition_test.go` counts them. Sixteen
  were derived by hand from the text and the K entries, and agree: `alias-of-two-includes-warns`,
  `exclude-leaves-references`, `attestation-requirement-kept`, `root-statements-not-carried`,
  `prefix-references-rewritten`, `override-replaces-field-and-inherits`, `integrity-weakest-along-the-chain`,
  `namespace-local-unit-replaces`, `cycle-is-an-error`, `included-manifest-with-yaml-directive`,
  `integrity-hash-covers-raw-bytes`, `integrity-hash-verified`, `integrity-no-pin-unverified`,
  `order-includes-overrides-excludes-local`, `override-and-exclude-of-unknown-id-warn`, `prefix-applied-to-ids`. The
  three pinned hashes were computed again from the files. The nine pinned cases are settled by the text. The flag was
  read against the text on all 53 cases. In 42 of the open ones the text is silent, or the part that is proposed goes
  beyond it. In two the text is not silent and the case departs from it on purpose: see R17.
- **The citations.** Every `SPEC.md:n` and `RFC-n:n` in section 16, in `compose.md` and in the `_spec` and `_note` of
  the cases was printed beside its line. None is wrong. `compose/*.go` cites sections and not lines.

## Not checked

- No loader that fetches exists, so remote sources were run through a loader in memory only.
- `expected_signer` with a real signature check; `compose` takes a function, and only its contract was read.
- Whether `trust` and a renderer use the integrity state of each unit as C17 asks.
- Symbolic links and named pipes: the tests of the loader were read and their planted defects run; no new cases.
- The expected result of the other 37 proposed cases, by hand. They pass.
- Windows, and a file system that ignores letter case.
- The limits at their default size, but for the overrides (R11).
