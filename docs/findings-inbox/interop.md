# Findings inbox: what the reference implementations do

**From:** the interoperability harness (`internal/interop`, [docs/interop.md](../interop.md)).
**Against:** upstream tag `v0.34.0` (`b5d39ab`), built by `just interop-setup`: the TypeScript CLI
`@cantara.no/kcp` 0.34.0 (`kcp-cli`), the TypeScript MCP bridge `kcp-mcp` 0.34.0 (`kcp-mcp`), the Python parser
`kcp` 0.34.0 with PyYAML 6.0.5 (`kcp-python`) and the Java parser `kcp-parser` 0.34.0 with SnakeYAML 2.7
(`kcp-java`). Node 26.15.0, Python 3.13.17, Java 27.0.1.1.

This file checks every claim about reference behaviour in [spec-findings.md](../spec-findings.md) (Q1 to Q11, P1
to P8, S2, X6 to X11) by running the tools. Each entry is one of:

- **confirmed**: the tool does what the finding says.
- **wrong**: it does something else, stated here.
- **not testable from the CLI**: no command of the reference tools shows it.

Everything below was observed by running a tool, unless it is marked **read, not run**. The Python and Java
bridges were not built, so nothing here was run on them.

**How to check an entry.** Each entry names its input and a case or file. The commands, with `kcp` standing for
`node .interop/ref/cli/dist/cli.js`:

```sh
kcp validate <manifest>                                # kcp-cli
.interop/py/bin/python -m kcp validate <manifest>      # kcp-python
java -cp <jars> no.cantara.kcp.KcpCli validate <manifest>   # kcp-java
kcp query "<question>" --file <manifest> --as-of <date>     # kcp-cli
# kcp-mcp: tools/call search_knowledge {"query": "<question>", "as_of": "<date>", ...} over stdio
```

- A query case `probe-x/name` has its manifest and request in `testdata/interop/queries/probe-x/`, its records in
  `testdata/interop/records/<subject>/query.json` and the tool's verbatim output in
  `testdata/interop/raw/<subject>/query/probe-x/name.*`.
- A validation input has its record in `testdata/interop/records/<subject>/validate.json` and the tool's output in
  `testdata/interop/raw/<subject>/validate.json`.
- Results are written `id=score[reasons]`, with `!` after a result that carries a caution, as in
  `testdata/interop/diffs/`.
- All tools ran with an empty home directory and `TZ=UTC`. Probe queries use `--as-of 2026-06-15` unless the case
  says otherwise; the corpus questions use `2026-12-01`.

---

## 1. The three most important results

1. **Upstream's own manifest fails its signature at the release tag** (new, section 3, N1). `knowledge.yaml.sig`
   at `v0.34.0` signs the manifest of the commit before the release commit. `kcp render` refuses the manifest and
   the bridge refuses to serve it.
2. **The CLI and the bridge are two different query engines** (new, N2). They split the question differently,
   so they disagree on 11 of the 14 natural questions the bridge can answer at all, and the bridge's handling of
   one-letter words makes `not_for_strict` remove units for any question that contains the word "I".
3. **The three worked examples of SPEC §15.10 match neither the scoring table nor the reference code** (Q1,
   confirmed, with the exact numbers).

---

## 2. Verdict on each claim

### S2. Version text

| Claim | Verdict | Evidence |
|---|---|---|
| `kcp_version` "MUST be `"0.20"`" is not what tools enforce | **confirmed** | `testdata/interop/validation/kcp-version-0-20.yaml` and every manifest with `"0.34"`: valid, no warning about the version, in all three validators. |
| An unknown version is accepted with a warning | **confirmed** | `conformance/upstream/fixtures/edge-cases/invalid-kcp-version-unknown.yaml` (`kcp_version: "99.0"`): valid in all three. |
| "The closest known version" is not defined | **confirmed, and the tools disagree** | Same fixture. `kcp-cli`: `manifest: unknown kcp_version '99.0'; processing as 0.8`. `kcp-python` and `kcp-java`: `... processing as 0.9`. |
| The schema's enum rejects a version it does not list | **not testable from the CLI** | `kcp validate` does not use the JSON Schema. |
| The repository's manifest has `version: "0.21"`, `kcp_version: "0.34"`, `spec_version: 0.21.0` | **confirmed** | `testdata/corpus/upstream/knowledge.yaml` lines 3, 35, 47. `kcp-cli` prints `(53 units, kcp_version: 0.34)`; `kcp-python` prints `project 'knowledge-context-protocol' v0.21`. No tool mentions `spec_version`. |

Also observed: a manifest with no `kcp_version` (`validation/kcp-version-absent.yaml`) is valid in all three with
`manifest: 'kcp_version' not declared; assuming 0.8`.

### P1. Scalar typing

The finding makes no claim about the reference code; it predicts that implicit YAML typing will differ by
implementation. It does, on every probe that can be seen from a command line:

| Input (`testdata/interop/validation/`) | `kcp-cli` | `kcp-python` | `kcp-java` |
|---|---|---|---|
| `scalar-version-number.yaml` (`version: 1.10`) | valid | valid; prints `project 'probe' v1.1` | **parse error**: `class java.lang.Double cannot be cast to class java.lang.String` |
| `scalar-kcp-version-number.yaml` (`kcp_version: 0.30`) | valid; header prints `kcp_version: 0.3`, no warning | valid; `unknown kcp_version '0.3'; processing as 0.9` | **parse error**, same cast |
| `scalar-audience-not-a-list.yaml` (`audience: agent`) | valid, no warning | valid; `unknown audience value(s): ['a', 'e', 'g', 'n', 't']` (it iterates the characters) | **parse error**: `class java.lang.String cannot be cast to class java.util.List` |
| `triggers-nested-list.yaml` (`triggers: [[deploy, release], rollout]`) | valid, no warning | valid, no warning | **uncaught exception**, exit 1: `java.lang.ClassCastException ... at no.cantara.kcp.KcpValidator.validate(KcpValidator.java:228)` |
| `scalar-token-estimate-string.yaml` (`token_estimate: "1200"`) | valid, no warning | valid, no warning | valid, no warning |
| `scalar-language-no.yaml` (`language: no`) | valid, no warning | valid, no warning | valid, no warning |
| `scalar-dates-unquoted.yaml` (`valid_from: 2020-01-01`, `valid_until: 2099-12-31`, unquoted) | valid, with a false warning: `temporal.valid_until 'Thu Dec 31 2099 00:00:00 GMT+0000 (Coordinated Universal Time)' precedes valid_from 'Wed Jan 01 2020 00:00:00 GMT+0000 ...' (empty validity window — the unit can never be active)` | valid, no warning | valid, no warning |

- **confirmed**: `1.10` is the number 1.1 to Python, and a different failure in each language.
- The values `language: no` and `token_estimate: "1200"` parse to are **not testable from the CLI**: no command
  prints parsed values, so the `values` assertions of the fixtures `value-semantics/boolean-coercion`,
  `diagnostics/near-miss-and-malformed` and `eligibility/composition` are not checked by this harness.
- The unquoted-date result has a consequence at query time; see N4.

### P2. Diagnostics from the parse layer

| Claim | Verdict | Evidence |
|---|---|---|
| The fixture family `diagnostics/` expects warnings for a misspelled field and a malformed boolean | **confirmed, and all three tools give them** | `conformance/upstream/fixtures/diagnostics/near-miss-and-malformed.yaml`: all three valid with two warnings, for example `kcp-cli`: `unit 'malformed-value': 'load_eligible' is "ture", which is not a boolean — YAML 1.2 requires true/false (§2.1); the field reads as undeclared` and `unit 'misspelled-field': unknown field 'laod_eligible' — did you mean 'load_eligible'? (ignored per §2)`. So the sentence at `SPEC.md:159-161` (no diagnostics channel) is contradicted by all three reference tools. |

### P3. Unknown values and fields

| Claim | Verdict | Evidence |
|---|---|---|
| Unknown values "SHOULD produce warnings" (§7) against "MUST be silently ignored" | **confirmed that the tools warn, and they disagree on which fields** | `validation/unknown-values.yaml` (unknown `kind`, `format`, `access`, `sensitivity`, `update_frequency`): valid in all three. `kcp-cli` warns on 3: `unknown kind 'hologram'`, `unknown 'access' value 'whispered'; treating as 'restricted'`, `unknown 'sensitivity' value 'top-secret'`. `kcp-python` and `kcp-java` warn on all 5 (also `format` and `update_frequency`). |
| | | Unknown `audience`: `conformance/upstream/fixtures/level1/invalid-bad-audience-value.yaml`. `kcp-python`: `unit 'bad-audience': unknown audience value(s): ['alien']`; `kcp-java` the same; `kcp-cli`: **no warning**. |
| An unknown field far from any known name is not reported | **confirmed** | `validation/unknown-field.yaml` (`zebra_crossing` at the root, `quokka_count` in a unit): valid, no warning, in all three. |

What an ignored `kind` or `sensitivity` does to processing is **not testable from the CLI** for `kind`; for
`sensitivity` see Q8.

### P4. Required and defaulted fields, empty `units`

| Claim | Verdict | Evidence |
|---|---|---|
| The reference parser defaults `scope` | **confirmed** | `validation/unit-without-scope.yaml` (no `scope` field): valid, no warning about scope, in all three. |
| §7 rejects a unit without `scope` or `audience` | **wrong for two of three tools** | `validation/unit-without-audience.yaml`: `kcp-cli` invalid, `Unit 'guide': missing required field 'audience'`; `kcp-python` and `kcp-java` **valid, no warning**. No tool rejects a missing `scope`. |
| `scope: ""` is the fixture's way to test a missing scope | **confirmed** | `conformance/upstream/fixtures/level1/invalid-missing-scope.yaml`: invalid in all three. |
| Empty `units` must be rejected; the TypeScript validator warns | **confirmed** | `conformance/upstream/fixtures/edge-cases/valid-empty-units.yaml`: `kcp-cli` **valid**, warning `Manifest has no units`; `kcp-python` and `kcp-java` invalid, `manifest: 'units' must not be empty`. The same split for a manifest with no `units` field at all (`validation/units-absent.yaml`). |

### P5. Identifiers

| Claim | Verdict | Evidence |
|---|---|---|
| An id outside the pattern is a warning, not an error | **confirmed for Python and Java; the CLI says nothing** | `validation/id-outside-pattern.yaml` (`id: "My_Guide!"`): valid in all three. `kcp-python` and `kcp-java`: `unit 'My_Guide!': 'id' should contain only lowercase a-z, digits, hyphens, and dots`. `kcp-cli`: no warning. |
| Duplicate unit ids warn | **confirmed** | `validation/id-duplicate.yaml`: valid in all three; `kcp-cli`: `Duplicate unit id: 'guide'`; the parsers: `unit 'guide': duplicate 'id' (first occurrence takes precedence)`. |
| ... and the first wins | **wrong in both query tools** | Case `probe-duplicate-id/*`: two units with id `guide`; the first has trigger `alpha`, the second `beta`. `kcp-cli`, question `alpha beta`: `guide=5[trigger] guide=5[trigger]`, both units returned under one id. `kcp-mcp`, question `alpha`: `No units matched query "alpha". Available units: guide`; question `beta`: `guide=5[trigger]`. In the bridge **the last occurrence wins**. |
| Duplicate `task_types` or `agents` ids reject | **confirmed** | `conformance/upstream/fixtures/edge-cases/duplicate-task-type-and-agent-ids.yaml`: invalid with 2 errors in all three. |

### P6. Paths

| Claim | Verdict | Evidence |
|---|---|---|
| Traversal is a parse error, as the fixtures expect | **confirmed** | `conformance/upstream/fixtures/edge-cases/invalid-path-traversal.yaml`: parse error in all three; `kcp-cli`: `Unit path escapes manifest root: "../../etc/passwd"`. `edge-cases/invalid-absolute-path.yaml`: parse error in all three. |
| Backslashes, URLs and encoded segments are not covered | **confirmed** | `validation/path-backslash.yaml` (`docs\..\..\secret.md`): `kcp-cli` **parse error** (`Unit path escapes manifest root`), `kcp-python` and `kcp-java` **valid**, with only the missing-file warning. `path-url.yaml` (`https://example.com/guide.md`), `path-file-url.yaml` (`file:///etc/passwd`), `path-windows-drive.yaml` (`C:\Users\guide.md`), `path-percent-encoded.yaml` (`docs/%2e%2e/%2e%2e/secret.md`): valid in all three, with only the missing-file warning. `path-dot-dot-inside.yaml` (`docs/../guide.md`): valid in all three. |
| The reference bridge follows symbolic links | **not tested** | It needs a symbolic link in the repository, which this harness does not commit. Read, not run. |

### P7 and X6. Limits

| Claim | Verdict | Evidence |
|---|---|---|
| No limit on manifest size or unit count | **confirmed** | Generated input `.interop/gen/limits-10001-units.yaml` (10,001 units, 1,569,202 bytes, SHA-256 `27b5129a…`, written by `internal/interop/generated.go`): valid, no warning, in all three. |
| Nothing bounds YAML alias expansion; the reference code has no limit at all | **confirmed for TypeScript and Python, wrong for Java** | `validation/alias-expansion-7-levels.yaml` (54 references to collections, standing for 4,782,969 strings): `kcp-cli` and `kcp-python` valid, no warning. `kcp-java`: parse error, `Number of aliases for non-scalar nodes exceeds the specified max=50`. That limit is SnakeYAML's default, not a rule of KCP: the same structure with 36 references (`alias-expansion-5-levels.yaml`) is valid in all three. |

### P8. Trigger limits

Input: `testdata/interop/queries/probe-trigger-limits/knowledge.yaml`. One trigger of 69 ASCII characters, one unit
with 21 triggers, one trigger of 31 emoji (31 code points, 62 UTF-16 code units, 124 bytes).

| Claim | Verdict | Evidence |
|---|---|---|
| "MUST NOT exceed" against "truncate and warn" | **confirmed: nothing rejects, and the CLI does not even warn** | Valid in all three. `kcp-cli`: no warning about triggers. `kcp-python`: `trigger 'a trigger that runs on well be...' exceeds 60 characters` and `more than 20 triggers (21); excess will be ignored`. |
| Java counts UTF-16 units, Python counts differently | **confirmed** | The 31-emoji trigger: `kcp-java` warns `trigger '🧭🧭🧭...' exceeds 60 characters`; `kcp-python` does not. |
| Triggers are truncated, and those after the twentieth ignored | **wrong: neither happens at query time** | Case `probe-trigger-limits/past-sixty`, question `zanzibar` (a word that starts after character 60 of the trigger): `long-trigger=5[trigger]` in `kcp-cli` and `kcp-mcp`. Case `twenty-first`, question `quokka` (the 21st trigger): `many-triggers=5[trigger]` in both. |

### Q1 and X7. Scoring

| Claim | Verdict | Evidence |
|---|---|---|
| The reference code gives +5 per (term, trigger) pair | **confirmed** | Case `probe-trigger-pairs/one-term`, question `deploy`; unit `alpha` has triggers `deploy, deployment, redeploy`, unit `beta` has `deploy`. Both tools: `alpha=15[trigger] beta=5[trigger]`. By the table both score 5. |
| +1 for `id` and +1 for `path`, separately | **confirmed** | Case `probe-id-and-path/one-term`, question `billing`. Both tools: `billing-guide=2[id,path] billing-faq=1[id] payments=1[path]`. |
| Example 15.10.2: the spec says `deploy-overview` scores 6; the table gives 9 | **confirmed; the reference gives 10 and returns two units** | Case `spec-15-10-2/as-printed` (the units as printed), `kcp-cli`: `deploy-to-prod=10[trigger,intent,id,path] deploy-overview=10[trigger,intent,id,path]`. 10 = trigger 5 + intent 3 (`deployment`) + id 1 + path 1. `deploy-to-prod` is returned although the request lacks `permission:deploy-prod`; see X8. The same from both tools on `spec-15-10-2-completed`. |
| Example 15.10.3 scores `path("api-key")` on `docs/getting-started.md` | **confirmed** | Case `spec-15-10-3/as-printed`: the local unit is not returned by either tool (`No units matched "api-key authentication".`). Case `spec-15-10-3-flat/as-printed` (the three units in one manifest): `api-key-rotation=7[trigger,id,path] oauth2-token-exchange=5[trigger]`; the spec prints 6 for the first (`docs/api-keys.md` contains `api-key` too) and 1 for `portal-getting-started`, which scores 0. |
| Example 15.10.1 implies that terms are split into words | **confirmed: both tools split on white space** | Case `spec-15-10-1/as-printed`, question `expense report reimbursement`. Both tools: `submit-expense-report=18[trigger,id,path] expense-policy-eu=12[trigger,id,path] expense-approval-workflow=4[intent,id] expense-approval-workflow-tldr=1[id]`. The spec prints 10, 5 and 3, and the summary unit in place of the workflow. 18 = three (term, trigger) pairs (15) + `expense` and `report` in the id (2) + `expense` in the path (1). |
| A unit with score 0 is not returned | **confirmed** | Case `probe-zero-score/one-of-two`: `match=8[trigger,intent]` only. Case `none`: `kcp-cli` prints `No units matched "zebra".`; `kcp-mcp` prints `No units matched query "zebra". Available units: match, no-match`. |
| An alias match scores 1 with reason `alias` | **confirmed in the bridge; the CLI has no alias scoring** | Case `probe-alias/alias-term`: `kcp-mcp`: `sign-in-guide=1[alias]` with `"matched_alias": "login-howto"`; `kcp-cli`: `No units matched "login-howto".` |

How a question is split, which the finding asks about, differs between the two tools; see N2.

### Q2. Case-insensitive matching

The finding makes no claim about the reference code. Observed, case `probe-case-folding/*`, the same in both tools
(JavaScript `toLowerCase` on both sides, then substring):

| Question | Trigger | Result |
|---|---|---|
| `DEPLOY` | `Deploy` | match |
| `istanbul` | `İstanbul` (U+0130) | **no match** |
| `STRASSE` | `Straße` | **no match** |
| `straße` | `Straße` | match |
| `οδος` (final sigma) | `ΟΔΟΣ` | match |
| `οδοσ` (medial sigma) | `ΟΔΟΣ` | **no match** |

### Q3. Alternative scorers

No claim about reference behaviour. Not applicable.

### Q4, Q5 and X8. Budget, capabilities, staleness

| Claim | Verdict | Evidence |
|---|---|---|
| `max_token_budget` is not implemented | **confirmed for the CLI and the TypeScript bridge** | Case `probe-budget/budget-1000` (`max_token_budget: 1000`, `include_summaries: true`; units of 9000 and 3000 tokens and one without an estimate): both tools return `large=10[trigger] medium=5[trigger] no-estimate=3[intent]`, the same as `no-budget` and `budget-0`. The summary unit is never substituted. |
| `has_capabilities` is not implemented | **confirmed for both** | Case `spec-15-10-2-completed/as-printed` against `no-filter`: identical results; `deploy-to-prod`, which requires `permission:deploy-prod`, is returned. |
| `exclude_stale` is not implemented | **confirmed for both** | Case `probe-staleness/exclude-stale` against `default`: `stale=5[trigger] fresh=5[trigger] undated=5[trigger]` in both tools, with a unit validated in 2020 under `max_age_days: 90`. |
| ... in any language, in all bridges | **read, not run** for the Python and Java bridges | They were not built. |

The bridge does not declare these fields: `tools/list` gives `search_knowledge` the input fields `as_of`,
`attestation`, `audience`, `exclude_deprecated`, `include_all_temporal`, `query`, `scope`, `sensitivity_max`
(`testdata/interop/transcripts/mcp-handshake.txt`). It accepts the undeclared ones without an error and ignores
them. The CLI's usage text lists none of them (`transcripts/cli-usage.txt`).

Q4's rule (a unit with no estimate costs nothing) and Q5's open points (budget before or after the cut, a budget
of 0, a dangling summary) are therefore **not testable**: there is no budget to observe. What can be observed for
Q5: the cut is five in both tools and no request field changes it, and ties keep declaration order (case
`probe-tie-order/six-equal`: `unit-a` to `unit-e` returned, `unit-f` dropped).

### Q6. Filter order

| Claim | Verdict | Evidence |
|---|---|---|
| The CLI and the bridge order `not_for` and temporal differently | **confirmed by reading; no observable effect** | Read, not run: `cli/src/query.ts` applies `not_for` and then the temporal filter; `bridge/typescript/src/server.ts` applies temporal and then `not_for`, against `SPEC.md:4414-4417`. Run: case `probe-order-not-for-temporal/dated`, five units covering every combination: both tools return `plain=5[trigger] soft-and-active=2[trigger]!`. Both steps decide on one unit at a time, so their order cannot change a result. This supports rule R5. |
| The positions of the audience, scope, deprecated and sensitivity filters are not stated | **confirmed; and the CLI has none of them** | Case `probe-request-filters/*`. `kcp-mcp`: `default` excludes the deprecated unit; `audience-agent` returns `for-agents, module-scope`; `scope-module` returns `module-scope`; `include-deprecated` returns all four. Read, not run: the bridge applies them before scoring. `kcp-cli` returns all four units in every case, **including the deprecated one**; see N6. |

### Q7. Dates and time

Input: `testdata/interop/queries/probe-temporal-date-datetime/knowledge.yaml`. Units: `starts-at-noon`
(`valid_from: "2026-06-01T12:00:00Z"`), `ends-at-noon` (`valid_until` the same instant), `one-day` (both bounds
`"2026-06-01"`), `unquoted-dates` (both bounds `2026-06-01` without quotes), `no-window`. Identical in both tools:

| Case | `as_of` | Returned |
|---|---|---|
| `day-before` | `2026-05-31` | `ends-at-noon`, `no-window` |
| `date-same-day` | `2026-06-01` | `ends-at-noon`, `one-day`, `no-window` |
| `datetime-morning` | `2026-06-01T09:00:00Z` | `ends-at-noon`, `no-window` |
| `datetime-afternoon` | `2026-06-01T13:00:00Z` | `starts-at-noon`, `no-window` |
| `day-after` | `2026-06-02` | `starts-at-noon`, `no-window` |

| Claim | Verdict | Evidence |
|---|---|---|
| Bounds are compared as strings, so `as_of: 2026-06-01` is before `valid_from: 2026-06-01T12:00:00Z` and the unit is excluded on its first day | **confirmed** | `date-same-day`: `starts-at-noon` is not returned. |
| (new) A unit valid on one day is excluded for any datetime on that day | observed | `datetime-morning` and `datetime-afternoon`: `one-day` is not returned (`"2026-06-01" < "2026-06-01T09:00:00Z"`). |
| (new) A unit whose bounds are unquoted YAML dates is never active | observed | `unquoted-dates` is returned in no dated case, and in `all-temporal` only. See N4. |
| Staleness uses "semver date comparison" | **not testable** | No reference tool implements `exclude_stale`. |

### Q8. Undeclared sensitivity under a ceiling

Input: `testdata/interop/queries/probe-sensitivity/knowledge.yaml`, five units with the same trigger. `kcp-cli` has
no `sensitivity_max` and returns all five in every case. `kcp-mcp`:

| Case | `sensitivity_max` | Returned |
|---|---|---|
| `no-ceiling` | (none) | all five |
| `ceiling-public` | `public` | `undeclared-doc`, `public-doc` |
| `ceiling-internal` | `internal` | `undeclared-doc`, `public-doc`, `internal-doc` |
| `ceiling-unknown` | `secret` | **all five, including `restricted-doc`** |

| Claim | Verdict | Evidence |
|---|---|---|
| The bridge treats undeclared sensitivity as `public` | **confirmed** | `ceiling-public` returns `undeclared-doc`. |
| (new) The root `compliance.sensitivity` does not apply to a unit that declares none | observed | Case `probe-sensitivity-root/ceiling-public`: the root declares `restricted`; `undeclared-doc` is returned under `sensitivity_max: public`. |
| (new) A ceiling outside the vocabulary removes the ceiling | observed | `ceiling-unknown`. The filter fails open. |

### Q9. `not_for`

| Claim | Verdict | Evidence |
|---|---|---|
| The direction is "the entry contains the term" | **confirmed** | Case `probe-not-for-direction/one-term`, question `login`. Both tools: `term-contains-entry=5[trigger] no-not-for=5[trigger] entry-contains-term=2[trigger]!`. The entry `login page styling` fires; the entry `log` does not. |
| The demotion is: halve, minimum 1 | **confirmed** | Case `probe-not-for-soft/demotion`, pre-demotion scores 10, 5, 3, 1 and a control with 1. Both tools: `score-ten=5! score-five=2! score-three=1! ledger=1! control=1`. So floor(score / 2), not below 1. The caution text is `not_for match: 'ledger archive requests'`. |
| (new) A demoted unit does not rank below an equal unit with no match | observed | Same case: the demoted `score-three` and `ledger` (now 1) rank above `control` (1, no `not_for`), against the SHOULD at `SPEC.md:4379-4380`. The sort is stable and keeps declaration order. |
| With one-word terms a single shared word fires the rule, and `not_for_strict` then removes a unit for a question it should answer | **confirmed** | Case `probe-not-for-strict/shared-word`, question `how do I configure api login tokens`, `kcp-cli`: `api-authentication-soft=10[intent,trigger,id,path]! user-login=10[...]`; the strict unit `api-authentication` is gone. Case `without-the-word` (`how do I configure api tokens`): `api-authentication=21 api-authentication-soft=21 user-login=3`. |
| (new) In the bridge the word "I" fires it | observed | Same case `without-the-word`, `kcp-mcp`: `user-login=22[intent,path,trigger,id] api-authentication-soft=20[...]!`. The strict unit is gone and the soft one carries a caution, although the question has no word in common with the entry: the term `I` is a substring of `End-user login and session management`. See N2. |

### Q10. Response shape and errors

| Claim | Verdict | Evidence |
|---|---|---|
| The bridge returns `id`, not `unit_id`, and no `source_manifest` | **confirmed** | Any `testdata/interop/raw/kcp-mcp/query/**/*.text`. The fields of a result are `id`, `intent`, `path`, `audience`, `uri`, `score`, `match_reason`, `token_estimate`, `summary_unit`, `caution`, and `matched_alias` or `requires_attestation` when they apply. No file under `raw/kcp-mcp` contains `unit_id` or `source_manifest`. |
| `match_reason` has no `alias` in the spec | **confirmed that the bridge emits it** | Case `probe-alias/alias-term`: `"match_reason": ["alias"]`. |
| The `temporal` block appears in results under `include_all_temporal` | **wrong: the bridge does not return it** | `SPEC.md:4458-4459` says the block is in every result. Case `probe-temporal-date-datetime/all-temporal`: no result has a `temporal` field. Instead every result carries `"caution": "temporal filtering bypassed (include_all_temporal)"`, appended to a `not_for` caution as `not_for match: 'ledger archive'; temporal filtering bypassed` (case `probe-order-not-for-temporal/all-temporal`). `kcp-cli` adds nothing. |
| `temporal_query_conflict` has no place to carry it | **confirmed: the bridge invents one** | Case `probe-temporal-date-datetime/conflict` (`as_of` and `include_all_temporal`), `kcp-mcp`: a tool result with `"isError": true` and the text `{"error":"temporal_query_conflict","message":"as_of and include_all_temporal are mutually exclusive"}`. `kcp-cli` gives no error: `--include-all-temporal` silently wins and all five units are returned, against the MUST at `SPEC.md:4464-4466`. |
| (new) An empty query does not match all units | observed | `SPEC.md:4054`: "an empty query matches all units". Case `probe-empty-query/no-terms`: `kcp-cli` exits 1 with `Error: query requires a question, e.g.: kcp query "how do I deploy?"`; `kcp-mcp` answers `Please provide a search query.` |

### Q11. Editorial

Cross-references and wording in the spec text. No reference behaviour to test, except: the bare and `tool:`
capability forms cannot be compared, because no reference tool implements `has_capabilities`.

### X6 to X11. Reference code defects

| # | Claim | Verdict | Evidence |
|---|---|---|---|
| X6 | No limit on manifest size or alias expansion | **confirmed, except SnakeYAML's default of 50 collection aliases in Java** | See P7. |
| X7 | Scoring counts (term, trigger) pairs and scores `id` and `path` separately | **confirmed** | See Q1. The same in `kcp-cli` and `kcp-mcp`. |
| X8 | `max_token_budget`, `has_capabilities` and `exclude_stale` are not implemented | **confirmed** for the CLI and the TypeScript bridge; **read, not run** for the Python and Java bridges | See Q4. |
| X9 | Only the Java bridge writes the usage log that `kcp stats` reads | **confirmed for the TypeScript side** | `testdata/interop/transcripts/cli-stats.txt`: with an empty home, `kcp stats` exits 1 with `No usage data at <home>/.kcp/usage.db` and `Start using kcp-mcp v0.15.0+ to begin collecting statistics.` After one `search_knowledge` and one `get_unit` call on `kcp-mcp` 0.34.0, neither `<home>/.kcp/usage.db` nor `<home>/.kcp` exists, and `kcp stats` prints the same message. That the Java bridge writes it: read, not run. |
| X10 | `import-okf` builds `depends_on` from file names and unit ids from titles, so the edges dangle | **confirmed** | `transcripts/cli-import-okf.txt`: a bundle of `events.md` (title "Event Catalogue") and `orders.md` (title "Order Ledger", linking to `events.md`). `kcp import-okf okf` writes unit ids `event-catalogue` and `order-ledger`, and `depends_on: [events]` on the second. `kcp validate` on the result: `Unit 'order-ledger': depends_on references unknown unit 'events'`. |
| X11 | The MCP server reports version `0.6.0` | **confirmed** | `transcripts/mcp-handshake.txt`: `serverInfo.version` is `0.6.0`; the package is 0.34.0. |
| X11 | `import-okf` writes `kcp_version: "0.21"` | **confirmed** | `transcripts/cli-import-okf.txt`. |
| X11 | The Python `init` writes `"0.11"` | **confirmed, and the Java `init` does too** | `transcripts/init-kcp-version.txt`: `python -m kcp init` and `java ... KcpCli init` both write `kcp_version: "0.11"`; `kcp init --yes` writes `"0.34"`. |

---

## 3. Behaviour no finding mentions

### N1. Upstream's own manifest fails signature verification at `v0.34.0`

- **Input.** `testdata/corpus/upstream/knowledge.yaml` and `knowledge.yaml.sig`, byte-identical to the files at the
  tag (SHA-256 of the manifest `6758d03d…`, equal to `git show v0.34.0:knowledge.yaml`).
- **Observed.** Every corpus question on this manifest (`corpus/q01` to `q16`) gets, from `kcp-mcp`:
  `Error: Manifest <root>/testdata/corpus/upstream/knowledge.yaml failed signature verification: signature
  verification failed (RFC-0018 §4.2) — refusing to serve any unit from it`. `kcp render
  testdata/corpus/upstream/knowledge.yaml` (run by hand, not a record) exits 2 with `✗ render refused: tier=failed
  (signature verification failed)`.
- **Cause, checked by hand.** An Ed25519 check of the signature in the `.sig` against the public key in the same
  file fails for the manifest at `b5d39ab` (the tag) and succeeds for the manifest at `89150c9`, the previous commit
  that changed it. The signature was last renewed in `93c8542`, after `89150c9`; the release commit `b5d39ab`
  then changed `knowledge.yaml`, and the tag was set before the signature was renewed. In the history
  (`git log v0.34.0 -- knowledge.yaml knowledge.yaml.sig`) every renewal is a separate later commit, `chore(kcp):
  update knowledge.yaml.sig [skip-sign]`, so a tag on the commit that changes the manifest always has a stale
  signature.
- **Why it matters.** The reference bridge cannot serve the project's own manifest from a checkout of its release
  tag, and this repository's corpus copy of that signature is a negative test case, not a positive one. `kcp-cli
  query` and all three validators ignore the signature and work.
- **For the register.** A release check ("the tagged manifest verifies") belongs with S2, and a fixture that pins
  a signed manifest belongs to the suite.

### N2. The CLI and the bridge split a question differently

- **Observed.** Case `probe-multi-word/seven-words`, question `how do I rotate an API key`. `kcp-cli`:
  `key-rotation=14[intent,trigger,id]`. `kcp-mcp`: `key-rotation=28[intent,path,trigger,id]
  notes=11[intent,path]`. Case `short-words-only`, question `do I an`: `kcp-cli` exits 1 with `Query too short — use
  at least one word with 3+ characters.`; `kcp-mcp` returns `key-rotation=14 notes=11`.
- **What each does.** Both lower-case and split on white space. The CLI then drops every word shorter than three
  characters (read, not run: `cli/src/query.ts`, with the comment "skip stopwords"); the bridge keeps every word
  (`bridge/typescript/src/server.ts`). So in the bridge the words `do`, `I`, `an` are terms, matched as substrings:
  `I` is in almost every intent and trigger, `do` is in every path that starts with `docs/`.
- **Size of the effect.** On the 14 corpus questions the bridge can answer (N1 removes the other 16), the two tools
  return different results for 11 (`testdata/interop/diffs/kcp-cli--kcp-mcp.txt`). Case `corpus/q17`, question
  `How do I set up single sign-on?` on the open-source wiki example: `kcp-cli` ranks `iam-sso=8` first;
  `kcp-mcp` ranks `config-and-update=45 messaging=44 iam-sso=41`.
- **Consequence for `not_for`.** See Q9: the term `I` fires any `not_for` entry that contains the letter i.
- **For the register.** Q1 says "a term is matched whole, with no splitting"; the spec gives a list of terms and
  both tools take one string. How a string becomes terms needs a rule, and a minimum term length is the least of
  it.

### N3. Punctuation stays on the word

- **Observed.** Case `probe-punctuation/question-mark`, question `how do I deploy?`, one unit with the trigger
  `deploy`. `kcp-cli`: `No units matched "how do I deploy?".`; without the question mark (`no-punctuation`):
  `release-runbook=5[trigger]`. `kcp-mcp` with the question mark: `release-runbook=4[path,intent]` (from `do` and
  `I` only); without: `9[path,intent,trigger]`. Case `comma`, question `deploy, then verify`: no match in either.
- **Note.** `kcp query "how do I deploy?"` is the example in the CLI's own usage text
  (`transcripts/cli-usage.txt`, line 59). The only term of it that can match a trigger `deploy` is lost.

### N4. Unquoted YAML dates in `temporal` break the TypeScript tools

- **Input.** `validation/scalar-dates-unquoted.yaml` and unit `unquoted-dates` of
  `queries/probe-temporal-date-datetime/knowledge.yaml` (`valid_from: 2026-06-01`, `valid_until: 2026-06-01`).
- **Observed.** `kcp validate` prints the dates as JavaScript date strings and compares those:
  `temporal.valid_until 'Thu Dec 31 2099 ...' precedes valid_from 'Wed Jan 01 2020 ...' (empty validity window —
  the unit can never be active)` for a window from 2020 to 2099. In `kcp query` and in the bridge the unit is
  excluded for every `as_of` (Q7 table). `kcp-python` and `kcp-java` treat the same values as ISO dates: no
  warning for the window from 2020 to 2099, and for unit `unquoted-dates` the warning the two quoted units also
  get, `temporal.valid_until '2026-06-01' is in the past and no superseded_by is set`, which `kcp-cli` does not
  give for that unit.
- **For the register.** This is P1 with a functional effect: the same manifest is active in two implementations
  and never active in a third. `SPEC.md:1675-1676` tolerates native dates for `validated` and `updated` only.

### N5. The bridge refuses a manifest the CLI queries, and the spec's own example is such a manifest

- **Observed.** Case `spec-15-10-2/as-printed` (the two units of SPEC §15.10.2 as printed, which have no `scope`
  and no `audience`). `kcp-cli query` answers. `kcp-mcp` does not start: `Error: Invalid manifest ...: Unit
  'deploy-to-prod': missing required field 'audience'`. `kcp validate` calls the manifest invalid;
  `kcp-python` and `kcp-java` call it valid (P4).
- **Note.** The CLI's `query` does not validate at all: it parses and scores.

### N6. The CLI returns deprecated units and has no request filters

- **Observed.** Case `probe-request-filters/default`: `kcp-cli` returns `retired`, a unit with `deprecated: true`;
  `kcp-mcp` does not. `SPEC.md:4080`: `exclude_deprecated` defaults to `true`. On the corpus: `corpus/q24` (`What
  is the security policy?` on the dependency-graph example), `kcp-cli` ranks the deprecated
  `legacy-security-policy=26` first; `kcp-mcp` ranks `zero-trust-policy=18` first.
- The CLI accepts the question, `--as-of` and `--include-all-temporal` only. The last two are not in its usage
  text.

### N7. The CLI takes an unknown flag's value as part of the question

- **Observed.** Case `probe-budget/cli-flag`: `kcp query handbook --file ... --as-of 2026-06-15 --max-token-budget
  1000` prints `Search: "handbook 1000"` (`question_echoed` in the record). No error, no warning; the flag is
  dropped and its value becomes a term.

### N8. The validators read the clock, and not the same clock

- **Observed.** `validation/temporal-expired-no-successor.yaml` (`valid_until: "2020-12-31"`): all three warn
  `temporal.valid_until '2020-12-31' is in the past and no superseded_by is set (stale unit with no successor)`.
  Nothing but the day of the run can make a date "past", so the result of a validation changes with time.
- **Read, not run.** TypeScript takes the UTC date (`shared/src/validator.ts:866`); Python and Java take the local
  date (`validator.py:928`, `KcpValidator.java:716`). Around midnight the three can differ. No command sets the
  date for a validation.

### N9. A type error in Java is reported as a parse error or as a stack trace

- **Observed.** P1 table: a scalar where Java expects another type gives `Parse error: class java.lang.Double
  cannot be cast to class java.lang.String (java.lang.Double and java.lang.String are in module java.base of
  loader 'bootstrap')`, and a list inside `triggers` gives an uncaught `ClassCastException` with a stack trace and
  exit 1 (verdict `error` in the record). The manifest is rejected in both cases, with a message that names no
  field.

### N10. Upstream's own examples use audience values outside the vocabulary

- **Observed.** `kcp-python` and `kcp-java` warn `unknown audience value(s)` on 7 of the 26 corpus manifests
  (`a2a-agent-card`, `api-platform-rate-limits`, `regulated-data`, `scenario1` to `scenario3`,
  `temporal-validity`), for example `unit 'sanctions-lists': unknown audience value(s): ['analyst']` in
  `examples/scenario3-financial-aml`. `kcp-cli` never warns on audience.

---

## 4. Conformance fixtures where a reference tool disagrees with the suite

From `testdata/interop/reports/fixture-disagreements.txt`. 67 fixtures have an expected file. Rules: the suite's
README applied as written, without the file-name exceptions of the upstream TypeScript runner; warnings about a
missing unit file are not counted as "a warning" (see docs/interop.md).

| Fixture | Subject | Expected | Observed |
|---|---|---|---|
| `edge-cases/valid-empty-units` | `kcp-cli` | `valid: false` | **valid**, exit 0, warning `Manifest has no units`. The verdict differs. The upstream TypeScript runner passes this fixture only through an exception for file names containing `empty-units`. |
| `level1/invalid-bad-audience-value` | `kcp-cli` | valid, with a warning | valid, **no warning** about the unknown audience `alien`. |

`kcp-python` and `kcp-java` meet all 67.

Three more are met only through an escape in the fixture. `level1/invalid-missing-id`,
`level1/invalid-missing-intent` and `level2/invalid-skill-missing-intent` expect `valid: false` with
`parse_error_also_acceptable: true`: `kcp-cli` and `kcp-java` reject at validation (`A unit is missing required
field 'id'` and `unit: 'id' is required`), `kcp-python` fails to parse (`Parse error: 'id'`, the text of a Python
`KeyError`).

Not checked: the `values` assertions of three fixtures (P1), and the 62 YAML files under the fixture tree that
have no expected file (finding C5 counts ten in the validation families; the others are serving fixtures with a
different format).

---

## 5. How far the reference implementations agree with each other

All three validators agree on the verdict of every upstream fixture except `valid-empty-units`, and of all 26
corpus manifests. Counted over all 145 validation inputs and 88 query cases
(`testdata/interop/diffs/`):

| Pair | Inputs that differ | Of which the verdict differs |
|---|---|---|
| `kcp-cli` against `kcp-python` | 28 of 145 | 5: `valid-empty-units`, `units-absent`, `unit-without-audience`, `path-backslash`, `spec-15-10-2` |
| `kcp-cli` against `kcp-java` | 29 of 145 | 10: the five above and `scalar-version-number`, `scalar-kcp-version-number`, `scalar-audience-not-a-list`, `triggers-nested-list`, `alias-expansion-7-levels` |
| `kcp-java` against `kcp-python` | 9 of 145 | 5: the five Java-only ones above |
| `kcp-cli` against `kcp-mcp` | 51 of 88 | (query results; 16 are N1, the rest N2, N5, N6 and the filters the CLI lacks) |

The remaining differences between validators are warning counts: the CLI does not warn on unknown `audience`,
`format` or `update_frequency`, on ids outside the pattern or on trigger limits; the parsers do not warn on a
`summary_unit` or `discovery.contradicted_by` that names no unit in some manifests where the CLI does
(`level2/valid-with-hints`, `level2/valid-with-discovery`, `examples/hints-and-chunking`).

This is finding C1 measured: the suite passes for all three, and they differ on ordinary manifests.

---

## 6. Not done

- The Python and Java **bridges** were not built or run.
- `content_hash`, signatures other than N1, `kcp render`, federation with local mirrors and `get_unit` were not
  probed.
- The symbolic-link claim of P6 and the staleness arithmetic of Q7 were not run.
- Parsed values (`values` in three fixtures; what `language: no` or an unknown `kind` becomes) cannot be seen from
  any reference command line. A small script that calls each parser's library and prints the model would show
  them; the harness does not do that today, because it runs the tools only as a user would.
