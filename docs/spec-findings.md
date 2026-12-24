---
title: "KCP specification findings"
description: "Open questions in the Knowledge Context Protocol specification, each with evidence and a proposal."
order: 80
---

# KCP spec findings and proposed resolutions

**Against:** [`Cantara/knowledge-context-protocol`](https://github.com/Cantara/knowledge-context-protocol), spec
0.34, tag `v0.34.0` (`b5d39ab`). `SPEC.md:n` is a line in that file at that tag.

dkcp is an independent implementation of KCP. Where the spec, its fixtures and the reference code disagree,
or the spec is silent, this register records the evidence, the options, a recommendation with its grounding, the
change it asks of the spec, the fixture that would pin it, and what dkcp does until upstream decides.

**State of each finding:** *analysed* (from reading), *confirmed* (a test here reproduces the disagreement),
*proposed* (raised upstream), *resolved* (upstream decided; the test follows the decision) or *withdrawn* (the code
did not bear it out). Every finding below is **analysed** unless its heading says otherwise.

---

## 1. Six rules that settle most of the list

Most of the 42 findings are instances of six missing rules. Adopting the rules removes the instances and prevents
new ones.

**R1. Define the recovery, and let validators be strict.** Today the spec says an id "MUST be unique" and also that
a duplicate is a warning where the first wins. Both are right, for different roles. RFC 9413 ("Maintaining Robust
Protocols", IAB 2023) describes what happens when tolerance is left undefined: each implementation recovers in its
own way and the differences become the de facto protocol. Its remedy is the one HTML5 took: specify the error
handling exactly. So for every malformed input the spec names one recovery (first wins, drop the edge, treat as
absent). A **validator** (author time, CI) reports the input as an error or a warning. A **consumer** (run time)
applies the recovery and continues. Two consumers then always agree.

**R2. Field types come from KCP, not from YAML.** §2.1 fixes booleans and notes that PyYAML and SnakeYAML resolve
`yes` to a boolean before any code can see it. The same class of defect remains for every other implicit type:
`version: 1.10` becomes the number 1.1, `010` becomes 8, `2026-02-28` becomes a native date in some loaders and a
string in others (measured: two Go libraries give a timestamp, one gives a string). The grounded fix is
schema-directed typing: a parser reads every scalar as its source text (the YAML failsafe schema) and converts it
by the type KCP declares for that field. Loader version then stops mattering, in every language.

**R3. Fail-safe defaults for fields that grant.** Saltzer and Schroeder's principle (1975): base decisions on
permission, so that a mistake denies. The spec already does this in places (an agent SHOULD treat a custom
`authority` action it does not recognise as `denied`, `:3216-3217`; a misspelled `load_eligible` is no grant) and
does the opposite in others (an unknown value of an `authority` action is ignored, `:3687`; a unit with no token
estimate costs 0 under a budget; a unit with no sensitivity passes a sensitivity ceiling in the reference code). One rule:
an absent, unknown or invalid value in a field that **describes** is treated as absent; in a field that **grants or
limits**, as the most restrictive value.

**R4. Conformance belongs to roles, and every MUST has a test.** RFC 2119 §6 asks that MUST be used "only where it
is actually required for interoperation or to limit behavior which has potential for causing harm". The spec has
MUSTs that name no actor, MUSTs no test can observe, and "levels" that describe manifests while implementations
claim them. The roles are already in the text: parser, validator, query processor, verifier, renderer, bridge,
runtime. Each MUST should name one and be pinned by a fixture.

**R5. Order only what does not commute.** The query pipeline is specified as one sequence, and the two reference
implementations already order it differently. Filters that are pure predicates on a unit (audience, scope,
deprecated, capabilities, staleness, validity window) commute, so their order cannot matter and need not be
specified. Only the order-sensitive steps need an order: score, `not_for`, sort, budget. Supersession is not one of
them: by the spec's own definition (`SPEC.md:3563-3566`) a successor is selectable when it is active and
audience-eligible, which does not depend on the query, so it commutes with the predicates (Q6, Q14).

**R6. Bytes are bytes.** The signature covers the raw manifest bytes and a hash covers raw file bytes. Everything
follows from that: no canonicalisation anywhere, parse the bytes you verified, and keep version control from
rewriting them.

---

## 2. Stability and process

### S1. The spec has no stability levels (priority 1)

- **Evidence.** 34 minor versions in ten months. RFC-0027, 0029 and 0030 are Draft and their content is in the
  normative text as "Added in v0.29/0.31/0.32". §4.3d is marked PROPOSED inside a numbered chapter (`:2217`). The core
  (units, intent, triggers, `depends_on`) has not changed for months and carries the same "Draft" as last week's
  addition.
- **Why it matters.** An implementer cannot tell what is safe to build on. This is the largest obstacle to a
  second implementation and to adoption.
- **Recommendation.** A stability level on every section: **Stable** (changes only with a major version),
  **Provisional** (may change in a minor version, with a migration note), **Experimental** (may change or go).
  A section becomes Stable when two independent implementations pass shared fixtures for it. That is the rule the
  IETF used for advancing a standard (RFC 2026 §4.1.2: at least two independent and interoperable implementations),
  and the same idea as alpha, beta and GA in the Kubernetes API. Conformance claims cover Stable sections only.
- **Spec change.** A status table at the top; a status line under each section heading. No change to any field.
- **dkcp until then.** Treats §1, §2, §4.1 to §4.10, §5, §7 and §15.1 to §15.7 as the core and reports
  everything else as provisional in its own documentation. By the rule above §15.1 to §15.7 cannot become Stable
  until upstream has query fixtures (C1).

### S2. Version text contradicts itself (priority 1)

- **Evidence.** The header says 0.34 (`:3`), dated 2026-07-24, while 0.34 was released 2026-12-09. `kcp_version`
  "MUST be `"0.20"`" (`:205`); "Current valid value: `"0.20"`" (`:3645`). The schema's enum rejects any version it
  does not list and describes the field with `Current value: "0.31"`, a third current value, while §6.1 says to
  accept an unknown version with a warning. "The closest known version" is not
  defined. `CHANGELOG.md` has no entry for 0.31 or 0.32. The repository's own manifest has `version: "0.21"`,
  `kcp_version: "0.34"` and an undefined `spec_version: 0.21.0`.
- **Recommendation.** One source for the current version, checked by CI (the lockstep gate that exists for the
  tools can cover the spec text). `kcp_version` is `MAJOR.MINOR`. A consumer processes any version with the rules
  it implements, since the spec promises additive changes (`:3648`); it warns when the manifest's version is
  higher than its own. That is the "must ignore" rule of forward compatibility, already stated at `:163`. The
  schema uses a pattern, not an enum.
- **Fixture.** A manifest with `kcp_version: "99.0"` expects valid with a warning (exists:
  `edge-cases/invalid-kcp-version-unknown`); add one that the schema test must also accept.
- **dkcp until then.** Accepts any value, warns on unknown or higher, never rejects.

### S3. Conformance is defined for manifests and claimed by implementations (priority 1)

- **Evidence.** §8 defines Level 1 to 3 by the fields a manifest contains. `conformance/README.md:107` lets an
  implementation claim Level N by passing the fixtures of levels 1 to N, and puts `triggers` at Level 1 where §8
  puts them at Level 3. The README adds a Level 4 (`README.md:323`). The query engine, `content_hash` and `freshness_policy` have no
  level. C1 to C28 are a second, separate set of conformance clauses.
- **Recommendation (R4).** Two separate notions. **Adoption levels** describe manifests, for authors, as today.
  **Conformance classes** describe implementations by role: Parser, Validator, Query processor, Verifier, Renderer,
  Bridge, Runtime. Each class lists its MUSTs (the C-clauses already map onto roles) and its fixture set. An
  implementation claims classes, for example "Parser, Validator and Verifier at 0.34". This is how W3C
  specifications and HTTP (client, server, proxy) state conformance.
- **Spec change.** §8 split in two; a table from clause to class; the conformance README aligned with it.

### S4. MUSTs that cannot be tested or that name the wrong actor (priority 2)

- **Evidence.** "All KCP metadata is advisory" (`:3962`) beside MUSTs on agents (`:263`, `:3187`, `:3984`). A
  parser "MUST NOT silently ignore `not_for` when scoring" (`:3460-3461`), though a parser does not score. "MUST enforce
  a maximum of 50 ... (RECOMMENDED default). Exceeding this limit SHOULD produce a warning" (`:4023`) uses three
  strengths for one rule. "Each manifest ... MUST NOT reference units from other manifests by path" (`:64`) cannot
  be checked.
- **Recommendation (R4).** Each MUST names a conformance class and has a fixture. A sentence nothing can test
  becomes guidance in lower case (RFC 8174). Limits are stated as: the value every implementation MUST accept, and
  the value above which it MUST refuse.

### S5. The JSON Schema disagrees with the spec and nothing tests it (priority 2)

- **Evidence.** It lacks `temporal`, `composition`, `content_hash`, `freshness_policy` and `requires_capabilities`.
  §7.1 says it has a `format` enum; `format` is a free string there. Its enums for `kind`, `scope`, `access` and
  `sensitivity` reject values the prose says to tolerate. No conformance runner reads it.
- **Recommendation.** JSON Schema cannot express "accept and warn", so it cannot be the acceptance rule. Declare
  it an authoring aid, and add one CI test: every fixture that expects `valid: true` must pass the schema. The
  schema then can never reject what the spec accepts.

---

## 3. Parsing and values

### P1. Only booleans have a scalar rule (priority 1)

- **Evidence.** §2.1 covers booleans. Nothing covers a numeric `version`, a date in `temporal.*` (native dates are
  tolerated only for `validated` and `updated`, `:1675`), `token_estimate: "1200"`, or a scalar where a list is
  expected. `language: no` is listed as a common value (`:2371`) and is the string "no" only under YAML 1.2.
- **Recommendation (R2, R1).** Schema-directed typing, stated once: a parser takes the source text of every scalar,
  and whether it was quoted, and converts by the field's declared type. A value that does not convert is **undeclared**; a validator warns
  (`wrong_type`), and for a REQUIRED field undeclared means missing.
- **Fixture.** Extend `value-semantics/` with `version: 1.10` (expects the string `1.10`), `validated: 2026-02-28`
  unquoted (the string), `token_estimate: "12"` (undeclared), `audience: agent` (undeclared, so an error).
- **dkcp until then.** Implements exactly this.

### P2. The parse layer "has no diagnostics channel" (priority 2)

- **Evidence.** `:159-161` says a `yes` "will not be rejected loudly" because no channel exists (RFC-0028 OQ4). The
  fixture family `diagnostics/` already expects warnings for a misspelled field and a malformed boolean.
- **Recommendation (R1).** Make the channel part of the Parser class: parsing returns a model and a list of
  diagnostics. The field still fails closed, and the author is told. Failing closed in silence costs an author
  hours and protects nobody.
- **Spec change.** Remove the sentence at `:159-161`; add the diagnostic to §2.1.

### P3. "Silently ignore" against "SHOULD warn" (priority 2)

- **Evidence.** Unknown fields and values "MUST be silently ignored" in the field sections (`:163`, `:1782`,
  `:2341`, `:2403`); §7 says the same values "SHOULD produce warnings" (`:3672-3676`). What ignoring an unknown
  `kind` means is not said; `:2169` implies it stays "never eligible".
- **Recommendation (R1, R3).** "Ignore" means the value does not affect processing; it does not mean no message.
  State the effect per field class: unknown value in a describing field (`format`, `audience`, `update_frequency`)
  is absent; in a granting or limiting field (`kind`, `access`, `sensitivity`, `authority`, `authority_level`) it is
  the most restrictive value. Validators warn. Unknown **fields** are kept and not reported, except a name within
  two edits of a known field.

### P4. Required against defaulted fields, and empty `units` (priority 1)

- **Evidence.** §7 rejects a unit without `scope` or `audience` (`:3701`). §8 says parsers "SHOULD supply default
  values" for both (`:3736`). The reference parser defaults `scope`, so the fixture for a missing scope has to
  write `scope: ""` and says so in a comment. The README's Level 1 names three fields (`id`, `path`, `intent`).
  `units` empty must be rejected (`:3700`); the TypeScript validator warns; the fixture expects invalid and its
  note says "should handle gracefully".
- **Options.** (a) Five required fields, no defaults. (b) Three required fields; `scope` and `audience` optional
  with defaults.
- **Recommendation: (b).** A required field should be one the unit cannot work without: identity (`id`), location
  (`path`) and what it answers (`intent`). `scope` and `audience` are filters, and a filter has a natural absent
  value: no restriction. Every implementation already behaves this way for `scope`. A present but empty or unknown
  `scope` stays an error. For `units`: an organisation hub may hold only `manifests` and no unit of its own, so
  `units` is required unless `manifests` or `composition.includes` is non-empty.
- **Compatibility.** Loosens; no valid manifest becomes invalid. `valid-empty-units` keeps its verdict for a
  manifest with nothing else in it.
- **dkcp until then.** Follows the fixtures: absent `scope` defaults with a notice, `scope: ""` is an
  error, empty `units` is an error.
- **State: settled in code for composition** (`compose`, `validate`; K18 in section 16). A manifest with at least
  one include may leave out `units` or write an empty list; the rule is judged on the composed manifest. Case
  `conformance/proposed/composition/includes-only-no-local-units`.

### P5. Identifier grammar (priority 2)

- **Evidence.** `id` "MUST contain only" lowercase letters, digits, hyphens and dots (`:1681-1682`; the pattern
  `^[a-z0-9.\-]+$` is written for `manifests[].id` at `:755` and in the schema), but an id outside the pattern is
  in neither list of §7 and a fixture comment calls it a warning. `temporal.superseded_by` allows `namespace:id` (`:1265`) and
  composition gives `<prefix>:<id>` (`:1244`), both outside the pattern. Duplicate unit ids warn and the first
  wins; duplicate `task_types` or `agents` ids reject.
- **Recommendation (R1).** Two productions: `local-id` (the pattern, starting with a letter or digit) and
  `qualified-id = prefix ":" local-id`, with a list of where each is allowed. A bad or duplicate id is a validator
  error; a consumer keeps the first. The difference for `task_types` and `agents` is correct under R3 (they grant)
  and should be stated as the reason.

### P6. Path rules (priority 1)

- **Evidence.** Traversal: "MUST NOT resolve" but only "SHOULD be rejected" (`:3943`), and not in §7's reject list;
  the fixtures expect a parse error. Absolute paths, URLs, backslashes and symlinks are not mentioned in the prose
  (the schema forbids a leading `/`). "Root directory" is not defined. For federated results the path resolves
  against the sub-manifest's base URL (`:4120`).
- **Recommendation.** Define `path` as a relative reference in the sense of RFC 3986 §4.2 with no scheme, no
  authority, no query and no fragment, resolved against the manifest's own location (§5 of that RFC), so one rule
  covers files and URLs. For files: the resolved target, after symbolic links, MUST be inside the manifest's
  directory (CWE-22 and CWE-59). A lexical violation rejects the manifest, as the fixtures already expect; a
  symbolic link that leaves the directory fails the unit when its content is read (`content_escapes_root`).
- **Fixture.** Path vectors: `a/../b` (allowed), `../x`, `/x`, `C:\x`, `a\b`, `http://h/x`, `a/%2e%2e/b`, and a
  symlink case for implementations with a file system.
- **dkcp until then.** Refuses all of these at parse, and reads files only through `os.Root`.
- **State: settled in code for an include `source`** (`compose`; K12 in section 16). A source is resolved against
  the manifest that declares it, may leave that manifest's directory and may not leave the root the consumer
  opened. Cases `source-relative-to-declaring-manifest` and `source-leaves-the-root` in
  `conformance/proposed/composition/`.

### P7. No limits for local files; incomplete limits for remote ones (priority 2)

- **Evidence.** Size and count limits are SHOULD and only for "untrusted environments" (`:3947`). Nothing bounds
  YAML alias expansion. The reference code has no limit at all.
- **Recommendation (R4).** Two numbers per dimension: a floor every implementation MUST accept (1 MiB, 10,000
  units, as the spec already suggests for remote manifests) and the right to refuse above a stated ceiling. Alias
  expansion MUST be bounded (the "billion laughs" class). RFC 8259 §9 allows implementation limits; an
  interoperable format also needs the floor.

### P8. Trigger limits (priority 3)

- **Evidence.** "MUST NOT exceed" against "truncate and warn". It is not said whether 60 counts bytes, UTF-16
  units or code points; JavaScript and Java count UTF-16 units, Python and Go count differently.
- **Recommendation.** Count Unicode code points. Validator warns; consumer truncates to 60 code points and ignores
  entries after the twentieth.

---

## 4. Query

### Q1. The scoring table, its examples and the reference code disagree (priority 1)

- **Evidence.**
  - Table (`:4129-4133`): +5 per term matching any trigger, +3 per term in `intent`, +1 per term in `id` or `path`,
    all by case-insensitive substring.
  - Reference code: +5 per matching (term, trigger) pair, +1 for `id` and +1 for `path`.
  - Example 15.10.2 (`:4310`): `deploy-overview` scores 6 for the term `deploy` ("trigger 5 + path 1"). By the
    table it scores 9: its intent "What is the **deploy**ment architecture ..." contains the term.
  - Example 15.10.3 (`:4356`): a score for `path("api-key")` on `docs/getting-started.md`, which does not contain
    it.
  - Example 15.10.1 (`:4269`): the term `"expense report"` credits `intent("expense")`, which implies splitting
    terms into words; the text never says so.
- **Analysis.** Counting pairs rewards a unit for listing near-synonyms: twenty triggers that contain `deploy` give
  100 points for one term. Ranking then measures how many triggers an author wrote, and a manifest can raise its
  own units by stuffing. Information retrieval met this decades ago: term frequency must saturate, which is what
  the `k1` term of BM25 does, and fields are weighted, as in BM25F. The table's rule (one award per term and
  field, weights 5, 3, 1) is the bounded, field-weighted form. It is also the only one of the two that a per-term
  maximum can be stated for (9 points), which makes scores comparable across units.
- **More evidence, found while writing the query fixtures.** §15.3 (`:4101-4105`) shows `score: 8` with
  `match_reason: [intent]`, but an intent-only score is a multiple of 3. §15.11 (`:4386-4394`) returns the §4.20
  unit (`:3419-3425`) for the term `end-user login`, though its intent contains neither the term nor its words, so
  it scores 0. In §15.10.1 the printed response is reachable when the intent contains the whole term
  `expense report`; what is wrong there is the comment `intent("expense")`. The examples in §15.10.2 and §15.10.3
  both count 1 where `id` and `path` both match, which supports the table against the reference code; they differ
  on the reason (`:4313` says path, `:4345` says id). Cases `spec-*` in `conformance/proposed/query/`.
  The hub manifest of §15.10.3 declares `relationship: component` (`:4330`, `:4333`), which is not one of the five
  values of `manifests[].relationship` (`:770-776`).
- **Recommendation.** The table is right; the reference code and the three examples change. State explicitly:
  one award per term per field; `id` and `path` are one field; a term is matched whole, with no splitting; a unit
  with score 0 is not returned when terms were given; an alias match scores 1 with reason `alias`.
- **Open, to be measured:** whether substring matching is the best rule. It handles inflection and compound words
  (`kunde` in `kundeservice`) and needs no tokenizer, which matters for manifests in Norwegian or German and for
  languages without spaces. It also lets `the` match `authentication`. The alternative is matching at token
  prefixes. dkcp implements both as scorers and measures them with `dkcp eval` on real manifests; the
  numbers go to the spec discussion.
- **Fixture.** A query fixture family (C1 below), starting with the corrected examples.
- **State: confirmed in code** (`query`; 183 cases in `conformance/proposed/query/`, of which 106 pass and 77 are
  open and agree). The table is implemented as recommended: one award per term and field, `id`, `path` and
  `aliases` one field, at most 9 points per term, a term matched whole. The worked examples by this table, on
  the manifests the interoperability harness reconstructed (`TestSpecWorkedExamples`): §15.10.1 gives the printed
  10 and 5 for the first two units, and the third scores 0 with the terms as printed; §15.10.2 gives
  `deploy-overview` 9, not 6; §15.10.3, with its three units in one manifest, gives the printed 6 and 5, and the
  third unit scores 0. No example comes out as printed, from dkcp or from either reference tool.
- **Measured: short terms.** The open question above has a sharper form than "substring or token prefix". A
  question in free text has words of one and two letters, and by substring they are contained in almost every
  field. Over the 30 questions of the interoperability harness (`TestQuestionsAgainstReference`), a question
  returns 926 of the 1001 units it is asked of; "no match" removes almost nothing, and the letters of `a` and `is`
  decide the order. For "Is there a Java implementation?" six units tie at 18 points and the Java parser is the
  sixth. Token-prefix matching was not measured.
- **Decision: two named scorers** (see Q3). `baseline` is the table exactly as written, substring at every length:
  an implementation asked with explicit `terms` must score as the text says, or its scores cannot be compared.
  `guarded` is the same table with one change: a term of fewer than three code points matches a field only as a
  whole word (the word rule of Q9). The request names the scorer (`scorer`), the response repeats it (`scoring`),
  and a caller that turns a question into terms asks for `guarded`. The two scorers differ in one more step, the
  `not_for` rule (Q9): `baseline` is the spec text there too, substring, and `guarded` matches whole words. A
  scorer named baseline that left the text in one step would be a trap for anyone who compares implementations.
- **Measured: the two scorers** (`TestScorersAgainstExpectedUnits`), over the same 30 questions, against the unit
  that answers each. The question set names no expected unit; the labels are in
  `query/testdata/question-expected.json`, written by hand from the manifests before either scorer was run.

  | | `baseline` | `guarded` |
  |---|---|---|
  | An expected unit is the first result | 23 of 30 | 28 of 30 |
  | An expected unit is in the first five | 28 | 29 |
  | Mean reciprocal rank | 0.8563 | 0.9518 |
  | Only the first label of each question accepted: first result | 21 | 27 |
  | Only the first label accepted: mean reciprocal rank | 0.8145 | 0.9343 |
  | Units returned, of 1001 | 926 | 769 |

  `guarded` ranks the expected unit higher for 6 questions and lower for none (8 and none with one label). For
  the five questions where one unit is beyond doubt the answer, it is first for 2 under `baseline` and for 5 under
  `guarded`. Neither scorer answers "How is a manifest signed and how are signatures verified?": the expected unit
  ranks 44th and 19th, because `signed` and `signatures` are not substrings of the trigger `signing`. That is the
  inflection problem, and no rule about short terms touches it. The `not_for` difference of the two scorers is
  not in these figures: no manifest of the question set has a `not_for` entry, which the test asserts. Q9 has
  that measurement.
- **Proposal.** The spec does one of two things. Either §15 defines the step from a question to terms (Q12) and
  the guard for short terms, so that a question gives the same ranking in every implementation; or §15.2 says
  that `terms` are words chosen by the caller, never the words of a sentence, and that a tool which accepts a
  sentence must say how it makes terms of it. Today both reference tools accept a sentence, and each splits it
  its own way. Cases `score-short-terms-substring` and `guarded-*` (open).

### Q2. "Case-insensitive" is not defined (priority 2)

- **Evidence.** Every match is "case-insensitive substring". Lower-casing differs by language runtime and locale
  (the Turkish dotless i is the classic case).
- **Recommendation.** Locale-independent Unicode simple case folding on NFC-normalised text, stated once in §15.
- **State: confirmed in code** (`query.Normalize`; cases `score-case-fold-*`, `score-nfc-normalisation`,
  `score-fold-then-compose`). Three points the recommendation leaves out:
  - **The form is NFC, fold, NFC again.** Folding can produce a sequence that composes: a capital J with a
    combining caron has no composed form, the small j with a caron does (U+01F0). Without the second pass the two
    do not match.
  - **Simple folding, not full.** Simple folding maps one code point to one, so the sharp s stays a sharp s and
    does not match `ss`, and offsets in the folded text are offsets in the original. The final sigma folds to the
    sigma, which the reference tools do not do (`probe-case-folding/sigma`).
  - **Form C has no limit on marks.** Libraries also offer "stream-safe" text (UAX #15), which puts U+034F after 30
    combining marks in a row. That is not Form C, and the place of the U+034F depends on what stands before the
    marks, so a field no longer contains a term that is in it. dkcp composes without that limit (vectors
    `forty-marks-in-a-row`, `composes-across-thirty-marks`).
  - **The folding is the C and S mappings of `CaseFolding.txt`,** all 1512 (`TestFoldRuneIsCaseFolding`). An orbit
    of `unicode.SimpleFold` is the same relation, but its smallest member is not always the folding: U+FB05 folds
    to U+FB06, and a capital Cherokee letter folds to itself.
  - **The Unicode version matters and is not stated.** Two implementations on different versions of the Unicode
    tables fold and compose new characters differently. dkcp uses Unicode 17.0.0 for both steps.
  - **One normal form for matching and for "the same trigger".** The form lives in one leaf package
    (`internal/textform`; 39 vectors in `conformance/proposed/vectors/normal-form.json`, derived by hand), and both
    the query and `manifest.TriggerKey` call it. Two triggers of a unit are the same trigger exactly when they are
    equal in it (A2, P8), so two triggers with one key match the same terms, and two triggers with different keys
    are told apart by one of them used as a term (`TestTriggersWithOneKeyMatchTheSameTerms`). With case folding
    alone for the triggers, `caf\u00E9` and `cafe\u0301` stayed two triggers that no query could tell apart, and
    one word took two of the 20 triggers a consumer reads. Pair `triggers/triggers-differ-only-in-normal-form`
    and case `score-trigger-repeated-normal-form` (open with A2). No upstream fixture and no other proposed pair
    or case has two such triggers (`TestConformanceTriggerNormalFormTouchesOnlyItsOwnCases`). Proposed: §4.9 says
    that triggers are compared in the normal form §15 names.

### Q3. "Alternative scoring algorithms are permitted" (priority 1)

- **Evidence.** `:4126-4127`: implementations SHOULD use the table; alternatives are permitted "but the default
  SHOULD produce equivalent ordering".
- **Why it matters.** With this sentence no query result can be tested, and upstream's own pitch for its planner
  is that every decision is reproducible.
- **Recommendation.** The table becomes the **baseline scorer**: normative, deterministic, required of the Query
  processor class and pinned by fixtures. Another scorer is allowed when the response names it (`scoring: <name>`)
  and the baseline remains available on request.
- **State: confirmed in code** (`query`). The response carries `scoring`. The request field `scorer` selects
  `baseline` (the default) or `guarded` (Q1); an unknown name is the error `scorer_unknown`, never a silent
  fallback. A request that names no scorer is answered byte for byte as one that names `baseline`
  (`TestRequestWithoutExtensionsIsTheSpecRequest`). Reproducibility is tested, not assumed: every fixture case is
  run several times, on two indexes and from several goroutines, and the JSON must be the same bytes
  (`TestRunIsDeterministic`).

### Q4. A unit with no estimate costs nothing under a budget (priority 1)

- **Evidence.** `:4154-4155`: units without `token_estimate` "are always included, since their cost is unknown and
  presumed small".
- **Analysis (R3).** A budget exists to protect a context window. Unknown cost presumed small is the fail-open
  choice: a 300-page PDF with no estimate passes every budget.
- **Recommendation.** Under a budget, a unit without `token_estimate` uses `hints.size_bytes / 4` when declared;
  otherwise it is taken after all estimated units and the response carries `budget_exact: false`. A request field
  `on_missing_estimate: include | exclude` (default `include`, for compatibility) lets a strict caller exclude.
  Validators warn on a missing estimate. A maintained manifest has one on every unit, so the case disappears.
- **The text is clear, so the default follows it.** The paragraph at `:4154-4155` belongs to the algorithm that
  `:4145` makes a MUST, and it speaks of `hints.token_estimate` alone. Nothing normative contradicts it: `:4078`
  defines the budget as the "maximum total `hints.token_estimate`" of the results, step 2a at `:4149` tests
  `hints.token_estimate`, `:2581` defines `size_bytes` with no conversion to tokens, and no upstream fixture has a
  budget. RFC-0007 says the same (its lines 141-142). `:4152` ("stop when the budget is exhausted") is in conflict
  about where the walk ends, not about what a unit costs. The recommendation above is therefore a change of the
  spec, and dkcp does not apply it unasked.
- **dkcp until then.** A unit without `token_estimate` costs 0 and is included, also when it declares `size_bytes`.
  The response says so: `budget_exact: false`, and the warning `budget_estimate_missing`, which names the units, so
  the caller knows that the budget may be exceeded. Two values of `on_missing_estimate` give more: `size_bytes`
  counts `size_bytes / 4` where there is no estimate, and `exclude` does the same and leaves out a unit that has
  neither. `dkcp sync` writes an estimate on every unit.
- **State: confirmed in code** (`query`; cases `budget-no-estimate-costs-zero`,
  `budget-size-bytes-is-not-an-estimate`, `budget-size-bytes-rounded-up` (open),
  `budget-token-estimate-before-size-bytes`, `budget-missing-estimate-excluded`, `budget-negative-estimate`).
  - `size_bytes / 4` is rounded up, so a file of 1 byte costs 1 token and not 0.
  - "Taken after all estimated units" needs no rule: a unit of cost 0 always fits and uses nothing, so where in
    the walk it is taken cannot change which units are returned.
  - `on_missing_estimate: exclude` leaves a unit with neither figure out with the code `estimate_missing`.
  - **Correction.** Until the review of the package dkcp counted `size_bytes / 4` by default, and the case
    `budget-size-bytes-rounded-up` pinned that without being marked open. A request of the spec's own fields then
    left out a unit that the spec always includes.
  - **A negative figure is not a cost.** `token_estimate: -500` taken as written adds 500 to the budget. It reads
    as not declared: cost 0 and `budget_exact: false`. The spec should require a non-negative integer.
  - The response also carries `budget_used`, the summed cost of the results; with `budget_exact: false` it is a
    lower bound.

### Q5. Budget selection is under-specified (priority 2)

- **Evidence.** Not stated: whether the top-N cut applies before or after the budget walk; what a budget of 0
  means; a `summary_unit` that does not exist or is already in the results; the score and reason of a substituted
  summary (the example keeps the original's).
- **Recommendation.** The budget walk runs over all candidates; the cap applies after it and only when the caller
  sets one, since the budget is already a limit. A substituted summary keeps the original's score and carries
  `substituted_for: <unit id>`. A dangling or already-included summary means the original is skipped.
- **dkcp until then.** With `max_token_budget` set and no explicit limit there is no cap; the default of 5
  (`:4138`) applies only without a budget. Pinned by `budget-no-default-limit`. A budget of 0 is the most
  restrictive budget, not "no budget" (`budget-zero`).
- **State: confirmed in code** (`query`; cases `budget-*`). What the recommendation leaves open, decided:
  - **Which summary may stand in.** One rule for every step (R3): a summary is returned in place of its original
    only when no filter of this request removed it. It must have passed the predicates, not be superseded, and
    not be strict with a `not_for` entry that matches the terms. It need not match the terms itself. A summary
    that scored 0 was never judged by the `not_for` step or named as superseded, so both are judged when it is
    about to be substituted (`budget-summary-fails-predicate`, `budget-summary-strict-not-for`,
    `budget-summary-superseded`, all open).
  - **What a substitute carries.** The original's score, reasons and `caution`: they say why this place in the
    ranking was earned (`budget-substitute-carries-caution`, open). The summary's own soft `not_for` is not looked
    at; giving the substitute its own caution put a cautioned result before an uncautioned one of the same score,
    which the fuzz invariants caught.
  - **The walk does not stop at 0.** Step 3 of `:4152` says to stop when the budget is exhausted. A unit of cost 0
    still fits a budget of 0, so stopping would drop units that the rule above it includes.
  - `budget_exact` and `budget_used` describe the results that are returned, after the cap.

### Q6. Filter order (priority 2)

- **Evidence.** "score → `not_for` → temporal → top-N" (`:4417`). The positions of the audience, scope,
  sensitivity, deprecated, capability and staleness filters are never stated. The reference CLI and bridge order
  `not_for` and temporal differently. For federation the order is different again (`:808-833`).
- **Recommendation (R5).** Unit predicates first, in any order (audience, scope, sensitivity, deprecated,
  capabilities, staleness, validity window), then the ordered steps: score, `not_for`, sort, budget, cap. The
  validity window is a predicate and belongs with the others. Supersession is not order-sensitive either: by
  `:3563-3566` a unit is superseded when its successor is "selectable (active as of the evaluation date and
  audience/access-eligible)", which depends on the successor's validity window and the audience filter and on
  nothing a later step computes. It can run with the predicates; where it runs decides only which exclusion code a
  unit gets that another step leaves out as well.
- **Correction.** This entry first called supersession order-sensitive and placed it after `not_for`, reading
  "selectable" as "still a candidate at that step". The text defines the word, and the definition does not
  mention the terms. dkcp followed the first reading until the open case
  `temporal-superseded-successor-no-match` was corrected against the text.
- **Supersession under `include_all_temporal`.** `:4456-4457` says all units are returned "regardless of
  `valid_from`, `valid_until`, or `superseded_by`", so the supersession step is bypassed too. Pinned by
  `temporal-include-all-superseded`.
- **State: confirmed in code** (`query`, `TestSupersession`, cases `temporal-superseded-*`, `pipeline-*`). The
  predicates are one pass; a unit gets the code of the first step that leaves it out. Read by its words,
  `:3563-3566` gives these answers, each pinned by an open case:
  - **The successor need not match a term.** A query can return nothing where the one matching unit is superseded
    (`temporal-superseded-successor-no-match`). See Q14.
  - **Only two things make a successor selectable.** Its validity window at the evaluation instant, and the
    audience filter. "Access-eligible" has nothing to check: the request of §15.2 has no field for the access a
    caller has. A successor that is deprecated, above the sensitivity ceiling, of another scope, stale, or that
    needs a capability the agent lacks still supersedes, and neither unit is returned
    (`temporal-superseded-successor-deprecated`, `-above-ceiling`).
  - **A chain.** Whether the successor is itself superseded is not part of "selectable". In `a → b → c` with all
    three active, `a` and `b` are left out and `c` is returned (`temporal-superseded-chain`). With `c` not yet
    valid, `b` is returned (`-chain-last-not-valid`). With `b` no longer valid, `a` is not superseded and comes
    back beside `c` (`-chain-middle-not-valid`): only the direct successor counts. Reading "selectable" as "would
    be selected" instead returns `a`, the oldest, in the first chain. With `b` deprecated the answer is the same as
    in the first chain (`-chain-middle-deprecated`): `b` is not returned, and still supersedes `a`.
  - **A cycle.** `:3568` makes it a manifest error, which is the validator's part; a consumer must still answer
    (R1). Without a recovery every unit of the cycle has a selectable successor and all are left out. dkcp walks
    the units in declaration order, ignores the `superseded_by` entry that closes a cycle, and reports the warning
    `temporal_superseded_cycle` (`temporal-superseded-cycle`).

### Q7. Dates and time (priority 2)

- **Evidence.** Staleness uses "semver date comparison" (`:4181`). "Today" has a time zone only in the federation
  section (UTC, `:809`). Bounds may be a date or a datetime; the reference code compares the strings, so
  `as_of: 2026-06-01` is before `valid_from: 2026-06-01T12:00:00Z` and the unit is excluded on its first day.
- **Recommendation.** All evaluation in UTC. A date means the whole UTC day; a datetime means an instant; a unit is
  active on `as_of` when its window and the `as_of` day intersect. Comparison is on RFC 3339 values, never on
  strings. Staleness is the count of whole UTC days between `validated` and the evaluation date.
- **Fixture.** Temporal vectors with a date against a datetime on the same day, and a window that ends today.
- **State: confirmed in code** (`temporal`, vectors `conformance/proposed/vectors/temporal-window.json` and
  `temporal-staleness.json`). Writing it showed four more points:
  - The comparison must be one interval intersection. Two separate bound comparisons accept an empty window whose
    bounds both fall inside the `as_of` day.
  - `as_of` is a date (`:4440`) while bounds may be datetimes, so with the default "today" a bound's time of day has
    no effect. An `as_of` datetime is accepted and evaluated as an instant.
  - "ISO 8601" is too wide to implement alike. Accepted: RFC 3339 `full-date`, and `date-time` with a required
    offset. Nothing else (no week dates, no missing offset, no comma fraction).
  - Fail-safe (R3): an invalid bound makes the unit never active; an invalid `as_of` is an error; a `validated`
    that is present but unparseable counts as stale. That is consistent with `:1081` ("If `validated` is absent,
    agents MUST NOT treat the unit as stale") only because the line covers an absent value and says nothing of a
    value that is written and cannot be read.
  - A `validated` in the future is never stale by the formula (`:4181`), and `max_age_days` has no range
    (`:1076`): zero is stale from the next day, a negative value always. dkcp keeps the formula; five vectors
    marked open pin today's answers (L7, L8). `validate` warns about a `validated` date more than one day ahead of the
    clock (`validated_in_future`). That is pinned by its rule test, because the fixture format has no clock. Proposed: a one-day margin for a future `validated`, for authors
    east of UTC, and a stated range for `max_age_days`.
  - `as_of` is "ISO 8601 date" at `:4084` and `:4440` and "date/datetime" at `:4780` (L9).
  - A bound written as the empty string is neither absent nor null nor a date. dkcp reads it as invalid, so the
    unit is never active (L10). Vectors `written-empty-valid-until`, `written-empty-valid-from`.
  - The evaluation time is checked too: the zero time and a time outside the years 0000 to 9999 are not a
    clock. Nothing is active on such a date and everything with a `validated` date is stale
    (`temporal_clock_invalid`).
- **State: confirmed in the query** (`query`; cases `temporal-*`, `filter-stale-*`). Three more points:
  - **A bound or an age limit of the wrong type** follows the same rule and does not fall back to the root: a
    `valid_from` that is a list makes the unit never active, and a `max_age_days` that is not an integer is an age
    limit of 0 days (`temporal-bound-wrong-type`, `filter-stale-policy-wrong-type`; `manifest.LimitingFields`).
  - **Staleness under `as_of`.** `:4181` computes staleness from "today"; §15.13 gives `as_of` to the validity
    window and does not mention staleness. dkcp judges staleness on today's date also when `as_of` names another:
    "has this been checked recently" does not move with the date being asked about (`filter-stale-with-as-of`,
    open).
  - **An `as_of` instant that falls on today** is not "today" for the conflict rule, and with
    `include_all_temporal` it is refused as `temporal_query_conflict`. The spec states the rule three times: for
    "a non-default `as_of`" at `:4085` and in clause C16 (`:4765`), and for "`as_of` (a date other than today)" at
    `:4463`. The default is "current date" (`:4084`, `:4451`), and an instant is not that value: it gives another
    answer than the date, because a unit whose window begins later today is active on the date and not yet at
    the instant (`temporal-as-of-instant-of-today`, open). `include_all_temporal` would ignore a parameter that
    changes the answer, which `:4465` forbids ("MUST NOT silently ignore either parameter"). Read alone, `:4463`
    could let a datetime whose UTC date is today pass; two of the three statements do not, and neither does the
    fail-closed reading, so the rule stays. Cases `error-temporal-conflict-instant-of-today` and
    `temporal-as-of-datetime-today-conflict` (open). Proposed: `:4463` says "a non-default `as_of`", as the other
    two do, and §15.13 says that an `as_of` with a time is never the default (see Q10).

### Q8. Undeclared sensitivity under a ceiling (priority 2)

- **Evidence.** `:2813`: undeclared sensitivity is "unknown rather than ... `public`". The reference bridge treats
  it as `public` under `sensitivity_max`.
  The spec also contradicts itself on precedence: `:641` says the root `compliance.sensitivity` "overrides
  `sensitivity` declared at the unit level" (and cites §4.11 where the field is §4.12), while the example
  overrides the root default from a unit (`:709`), `:729` says "Per-unit `compliance` values override root
  `compliance` for that unit only", and the precedence list of §4.16 (`:3104-3112`) puts the unit-level
  `sensitivity` above the root `compliance.sensitivity`. Three places against one.
- **`visibility` comes first.** §15.2 says "Units above the ceiling are excluded" (`:4077`) and never names
  `visibility`. §4.16 does: `visibility.default` stands above the unit's `sensitivity` (`:3104-3115`, "When both
  `visibility` and `sensitivity` are declared on a unit, `visibility` takes precedence"), and an agent that
  cannot determine its environment or role "MUST treat `visibility.default` as the effective visibility"
  (`:3099-3100`). A query request names neither. A ceiling that reads only the flat `sensitivity` returns a unit
  its author raised to `confidential` through `visibility`.
- **Recommendation (R3).** The sensitivity a ceiling is compared with is, in this order: the `visibility.default`
  of the unit's own `visibility` block; else the unit's `sensitivity` and the `sensitivity` of its `compliance`
  block, the higher when both are written (`:641` calls them equivalent at unit level); else the root
  `visibility.default`; else the root `compliance.sensitivity`; else unknown. Unknown is excluded when a ceiling
  is set, also under a ceiling of `restricted`, and the response says so (`sensitivity_unknown`). §15.2 should
  state the order.
  Pinned by `filter-sensitivity-unit-overrides-root`, `filter-sensitivity-visibility-default` and
  `filter-sensitivity-visibility-root` (open).
- **State: confirmed in code** (`manifest.SensitivityForCeiling`, a table test with a case per rule;
  `query` calls it). Three readings follow R3:
  - A value that is written and is not a level, by its type or by its text, makes the sensitivity unknown.
    Nothing lower in the order stands in for it. This is one of two readings of an unreadable `sensitivity`, each
    right for its purpose: the label shown is `restricted` (`manifest.EffectiveSensitivity`, pair
    `limiting-fields/sensitivity-wrong-type`, P1), and the rank under a ceiling is above every ceiling
    (`manifest.SensitivityForCeiling`). With the label as the rank, a ceiling of `restricted` would return a unit
    whose level nobody could read.
  - A unit that states its own `sensitivity` under a **root** `visibility.default` gets the higher of the two.
    The spec orders them both ways: the precedence list puts `visibility.default` first, `:3114-3115` speaks only
    of both "declared on a unit", and every other root default yields to the unit's own value.
  - The levels in `visibility.conditions` are not read: they apply in an environment the request does not name.
- **A weakness in `:3099-3100`.** The sentence forbids assuming "the most permissive condition" and then names
  the default, which may be more permissive than every condition: with `default: public` and "in production:
  `restricted`", an agent that does not know where it runs is told `public`. Proposed: the request gains
  `environment` and `agent_role`; without them the effective level is the highest of the default and all
  conditions.

### Q9. `not_for` matching (priority 2)

- **Evidence.** The direction of the match is not stated; by §15.4's basis and the example it is "the entry
  contains the term". The demotion weight is "implementation-defined" and "a stronger match" is undefined.
- **Analysis.** With one-word terms, as the reference CLI produces, a single shared word fires the rule: the
  question "how do I configure api login tokens" has the term `login`, which the entry "End-user login and session
  management" contains. Under `not_for_strict` the unit is then removed for a question it should answer.
- **Recommendation.** State the direction. Fix the demotion (halve, minimum 1, as the reference code does),
  because a normative baseline cannot have an undefined step. Measure the alternative (fire only when every word
  of the entry is among the terms) with the evaluation harness before changing the rule.
- **The tie.** Halving with a floor of 1 leaves a unit that scored 1 at 1, level with an untouched unit that
  scores 1, and the sort of `:4135-4136` (score, then declaration order) can then put the demoted unit first,
  against the SHOULD at `:4379-4380`. Resolution: the sort gets a middle key. At equal score a unit without a
  `caution` ranks before a unit with one; declaration order breaks the remaining ties. Pinned by
  `not-for-soft-tie-uncautioned-first`.
- **State: confirmed in code** (`query`; cases `not-for-*`, `guarded-not-for-*`, `spec-15-11-not-for-example`).
  The direction, the halving with a floor of 1 and the middle sort key are implemented as recommended. `caution`
  names the first matching entry as written.
- **Measured: the cost of the substring rule.** `:4372-4373` says substring. By substring the one-letter word
  "I" of a question fires every entry with the letter in it (Q12). `TestNotForRuleMeasured` runs the terms of the
  30 questions of the interoperability harness against the 19 `not_for` entries that the spec and RFC-0015 give
  as examples (`query/testdata/not-for-entries.json`); a pair is one question and one entry, and almost no pair
  is a question about what its entry excludes.

  | Rule | Pairs that fire, of 570 | Questions with a pair that fires, of 30 |
  |---|---|---|
  | **Substring, as the spec says (the scorer `baseline`)** | **345** | **29** |
  | Substring, terms of 2 characters or more | 130 | 29 |
  | Substring, terms of 3 or more | 61 | 28 |
  | Substring, terms of 4 or more | 11 | 8 |
  | **Whole words (the scorer `guarded`)** | **43** | **25** |
  | Whole words, terms of 4 or more | 9 | 6 |

  By substring the term `i` alone fires 224 times, `a` 126 times and `do` 32 times. A strict unit is then left
  out of nearly every question that is asked in a sentence.
- **Decided: each scorer has its rule.** `baseline` matches a `not_for` entry by substring, exactly as
  `:4372-4373` says, so that the scorer named baseline is the spec text in every step and can be compared with
  any other implementation. `guarded` matches whole words: an entry matches a term when it contains the term
  beginning and ending at word boundaries of the entry. The measured cost above is the reason `guarded` exists,
  and a caller that turns a question into terms asks for it (Q1, Q12). Between the two guards, whole words were
  chosen over a minimum length: a minimum length is a number without a ground, three still fires through `the`
  inside "authentication", and four drops `api`, `sso` and `jwt`, the words an entry is written with. Whole
  words remove the defect at its cause and are the same rule in every language. A word is the longest run of
  letters, digits and combining marks; a character of a script written without spaces (Han, Hiragana, Thai, Lao,
  Khmer, Myanmar) is a word of its own.
  Cases, each pair the same manifest and terms under the two scorers: `not-for-one-letter-term`,
  `not-for-term-inside-word`, `not-for-multi-word-term` and `not-for-unspaced-script` by substring;
  `guarded-not-for-one-letter-term`, `-term-inside-word`, `-multi-word-term` and `-unspaced-script` by whole
  words (open: the scorer, and the definition of a word). `TestNotForRuleOfEachScorer`,
  `TestScorersDifferInNotFor`, and `TestGuardedMatchesAreBaselineMatches`, which checks on every fixture manifest
  that whatever `guarded` matches `baseline` matches too.
- **Correction.** Until the review of the engine, dkcp matched whole words under both scorers, and three cases
  pinned that as the baseline. Their expected values are corrected to the substring rule, and each says so in its
  `_note`.
- **What whole words do not fix.** The 43 pairs that still fire come from 46 matches of a term: 38 are function
  words and names shared by a question and an entry (`how` alone 20 times, from the one entry "How to implement
  event sourcing (see implementation guide)"), and 8 are content words of a shared subject. One shared word
  still fires an entry. The alternative above (every word of the entry among the terms) is not measured yet; Q13
  shows why strict exclusion needs it or something like it.
- **Proposed text for §15.11.** "A `not_for` entry matches when it contains a query term that begins and ends at
  word boundaries of the entry, after the normalisation of §15.4. A word is a longest run of letters, digits and
  combining marks; each character of a script written without spaces is a word of its own." Until the spec says
  so, it is the rule of `guarded` only.
- **A `not_for` that cannot be read** (not a list, or a list with an entry that is no text, such as the mapping
  `Frontend: login flows` without quotes). The spec is silent: `:3443-3444` excludes a strict unit when an entry
  "matches", and `:3460-3461` forbids to ignore `not_for` silently. Whether such an entry matches cannot be known.
  dkcp's choice, for a request with terms and a unit where no entry that can be read matches:
  - A strict unit is left out, with the code `not_for_unreadable`. Its author asked that a match excludes, so the
    unknown answer is the one that denies (R3).
  - Any other unit is returned at its score, and the response has the warning `not_for_unreadable`, which names it.
    The unit would have been returned with a match too.
  - The `not_for` of the manifest gives the same warning.

  A `not_for_strict` that is not a boolean is undeclared by `:150-151`, so the unit is not strict; the response says
  so with the warning `wrong_type` when it made a difference. Cases `not-for-strict-unreadable` and
  `not-for-unreadable-warning` (open). Proposed sentence for §4.20: "A `not_for` value, or an entry of it, that is
  not a string cannot be evaluated. When a query has terms, a unit with `not_for_strict: true` and such a value MUST
  be excluded; for any other unit the response SHOULD carry a warning."
- **A root-level match** changes no unit (`:4401-4404`). The spec names no field for the signal it describes;
  dkcp returns the warning `manifest_not_for_match` (`not-for-root-warning`, open).

### Q10. Response shape and errors (priority 2)

- **Evidence.** The spec names `unit_id` and `source_manifest`; the reference bridge returns `id` and no
  `source_manifest`. `match_reason` has no `alias`; `matched_alias` is named (`:1747`) but not in the table. The
  `temporal` block appears in results under `include_all_temporal` but not in the shape. `temporal_query_conflict`
  is an "error code" with no place to carry it.
- **Recommendation.** One envelope: `{results, warnings, error}` with a registry of codes (see C3). For MCP the
  bridge returns it as structured tool output.
- **State: confirmed in code** (`query.Response`, golden files in `query/testdata/`). The envelope is `results`,
  `excluded`, `load_order`, `budget_exact`, `budget_used`, `scoring`, `warnings` and `error`; a refused request
  has `error` and nothing else.
  - A result has the fields of §15.3 under the spec's names (`unit_id`, `source_manifest`), `alias` as a
    `match_reason`, `matched_alias` (the first alias in list order that contains a term, as written),
    `substituted_for`, and the `temporal` block under `include_all_temporal`.
  - **`excluded` is the other half of the answer.** Every unit of the manifest is a result or is listed with the
    code of the step that left it out, never both and never neither. An agent that gets nothing back can see
    whether the cause was the terms, a filter or the budget.
  - **`temporal_query_conflict`** is the MUST at `:4463-4465`, for `as_of` "(a date other than today)". dkcp
    refuses every `as_of` under `include_all_temporal` except the date of today in UTC; an instant within today
    is refused too, since `include_all_temporal` would silently ignore it (Q7 has the grounds, `:4085` and
    `:4765`, and the case `error-temporal-conflict-instant-of-today`). The reference CLI lets
    `include_all_temporal` win silently.
  - **The other request errors.** The spec has the one code. A request that is wrong in another way is refused,
    one code per cause, because ignoring the value answers another question than the one asked:
    `request_invalid` (not a request object; a field that is not known: `sensitivty_max: public` must not be a
    ceiling that is silently off; a field of text that is written and empty: `sensitivity_max: ""` must not be one
    either; a null entry in a list), `now_missing`, `now_invalid` (a clock whose UTC date is outside the years 0000
    to 9999), `too_many_terms`, `term_too_long`, `term_invalid`,
    `scorer_unknown`, `sensitivity_max_unknown`, `max_token_budget_negative`, `limit_negative`,
    `on_missing_estimate_unknown`, `too_many_capabilities`, `federation_scope_unknown`, `as_of_invalid`,
    `manifest_missing`. Cases `error-*` (open).
  - **Warnings**, each with a code: `federation_scope_local` (`:4212-4213` forbids an error for
    `federation_scope: declared` without federation, not a warning), `manifest_not_for_match`,
    `temporal_superseded_cycle`, `unit_id_missing`, `duplicate_unit_id`. Four more say that a rule could not judge
    a unit it let through: `budget_estimate_missing` (Q4), `not_for_unreadable` (Q9), `validity_unreadable` (a unit
    returned under `include_all_temporal` whose window cannot be read; `:4457-4459` wants audit tooling to see the
    window, and there is none to show; case `temporal-include-all-unreadable-window`) and `wrong_type` (E9). A
    warning is a `diag.Diagnostic`, and all nine codes are declared in `diag/codes.go`
    (`TestWarningCodesAreDeclaredInDiag`); the codes of a refused request are declared on `query.Error`.

### Q11. Editorial (priority 3)

- The request table sends `has_capabilities` to §15.5, `exclude_stale` to §15.6 and `federation_scope` to §15.7;
  the sections are §15.6, §15.7 and §15.8. `:4132` cites "`intent` (§4.5)"; intent is §4.4. The bare and `tool:`
  capability forms "SHOULD" be equivalent, which leaves two implementations free to disagree: make it MUST.
- **State: confirmed in code** (`query`; cases `filter-capabilities-*`). A bare value and the same value with
  the prefix `tool:` are one capability; any other prefix is part of the value. A `has_capabilities` that is set
  and empty is an agent with no capabilities and filters; one that is absent does not filter. A
  `requires_capabilities` of the wrong type, or with one entry that cannot be read, fails every capability filter
  (R3, `filter-capabilities-wrong-type`, `filter-capabilities-entry-unreadable`): what is required is not known.

### Q13. The strict `not_for` example excludes the unit from its own subject (priority 2, new)

- **Evidence.** §4.20 shows strict exclusion with this unit (`:3450-3457`):

  ```yaml
  - id: v1-migration-guide
    path: migration/v1-to-v2.md
    intent: "How do I migrate from KCP v1 to v2?"
    not_for:
      - "Initial KCP adoption (no prior version)"
      - "Migration from v2 to v3"
    not_for_strict: true
  ```

  The entry "Migration from v2 to v3" shares the term `v2` with the unit's own subject, and "Initial KCP adoption
  (no prior version)" shares `kcp` with its intent. Under strict exclusion "the bridge MUST exclude the unit from
  results entirely when any `not_for` entry matches the query" (`:3443-3444`). So the unit is excluded for
  `terms: [migrate, v1, v2]`, and for the words of its own intent.
- **It holds under every rule of the table in Q9.** By substring, as `:4372-4373` says and the scorer `baseline`
  matches, and by whole words, as the scorer `guarded` matches. A minimum term length does not help either: the
  question "How do I migrate from v1 to v2?" shares `from` with the entry as well as `to` and `v2`, so it fires
  with terms of four characters or more. Cases `spec-4-20-not-for-strict-example` and
  `guarded-spec-4-20-not-for-strict-example` (open), the unit as printed under each scorer.
- **Why it matters.** The example stands under the advice on how to write a strict entry ("Use only with
  precise, unambiguous `not_for` phrases", `:3444-3445`), and it removes the unit from the questions it exists
  for. No rule that compares one term with part of an entry can tell "to v2" from "from v2".
- **Proposed.** Either of two changes, and the first alone is not enough:
  1. Fix the example: entries that share no word with the unit's `intent`, `triggers`, `id` or `path`, and a
     validator warning for a `not_for` entry of a strict unit that does.
  2. Strengthen the rule for strict exclusion: a strict unit is excluded only when every word of an entry is
     among the words of the terms; one shared word demotes, as for a unit that is not strict. "Migration from v2
     to v3" then excludes for a question that has all of `migration`, `from`, `v2`, `to`, `v3`, and demotes for
     one that has only `v2`.
- **dkcp until then.** One shared term fires under both scorers, as Q9 decides; the two cases pin what that
  gives.

### Q14. A superseded unit can leave a query with nothing (priority 2, new)

- **Evidence.** `:3563-3566`: a unit "whose declared `superseded_by` successor is itself selectable (active as of
  the evaluation date and audience/access-eligible) SHOULD NOT be selected". Selectable does not depend on the
  terms (Q6). So with `vpn-guide` superseded by `remote-access-guide`, the query `terms: [vpn]` matches the old
  unit, leaves it out as superseded, and does not match the new one, whose author no longer writes "vpn". The
  response is empty. The same happens when the successor is deprecated, above the caller's sensitivity ceiling,
  or needs a capability the agent lacks.
- **Why it matters.** The author did the right thing: wrote the replacement and pointed the old unit at it. The
  agent is told that nothing in the manifest is about its question, when the manifest holds both the old answer
  and the pointer to the new one. RFC-0010 says agents loading for present use "follow `superseded_by` to find
  the current active unit"; a query response gives them nothing to follow.
- **Proposed.** The bridge returns the successor in place of the unit it supersedes, as §15.5 returns a summary
  in place of a unit that does not fit a budget: at the superseded unit's rank, with its score and reasons, and
  marked `substituted_for: <superseded unit id>`. The substitute must pass every filter of the request itself,
  so nothing is returned past a ceiling (R3); when it does not, the response is empty as now, and the exclusion
  code says why. A chain is followed to its first selectable unit.
- **dkcp until then.** The text as written: no substitution. `excluded` lists the old unit with the code
  `superseded`, so a caller can see that an answer existed. Cases `temporal-superseded-successor-no-match`,
  `-deprecated`, `-above-ceiling` (open).

### Q15. A scorer that uses a model has no rules (priority 3, new)

- **Evidence.** "Alternative scoring algorithms are permitted" (`:4126-4127`) covers an embedding search too, and says
  nothing about one: whether the filters hold for a unit that only a model found, what the response says about it,
  what a query does without the model, and where the question goes. The table (`:4129-4133`) makes the score a sum of points,
  so the score of another algorithm cannot be compared with it. Two implementations of "semantic search over a
  manifest" would differ in what they return, not only in the order.
- **Why it matters.** `not_for_strict`, `audience`, `sensitivity_max` and the validity window are promises of the
  author. A vector search that is merged after the filters, or beside them, breaks them and nobody notices. A response that
  fell back to the words without saying so cannot be reproduced.
- **Proposed text for §15.4,** after `:4127`:

  > An alternative scorer MUST be named in the response (`scoring`). It changes the score and the order only:
  > every filter of the request (§15.2), `not_for` (§15.11), the validity window, supersession and the budget apply to
  > each unit as they do under the table, also to a unit that no term matches. When a scorer needs an input that is not there, the bridge MUST
  > refuse the request and MUST NOT answer with another scorer. A bridge that sends the terms or the question to
  > another service MUST tell the caller.

- **dkcp until then.** The scorer `hybrid`, an experiment that is never a default. The similarities are input of the
  request (`semantic`), so the engine calls no model and the same request gives the same bytes. The rules:
  - **Two rankings, merged by reciprocal rank fusion.** By the score of `guarded`, and by similarity. A place `n`
    gives `1/(60+n)`, in billionths rounded down, and the sums are the scores. k = 60 is the constant of Cormack,
    Clarke and Büttcher (SIGIR 2009) and the usual default of search engines. Ranks are used and not scores because
    points and cosines have no common scale.
  - **A window of ten** for the semantic ranking, the default of the search engines that fuse rankings.
  - **A cut-off**, which the request must give. `dkcp` takes the mean cosine similarity of two different units of
    the index. A fixed number does not carry from one model to the next: unrelated texts have a similarity well
    above 0, and how far above depends on the model (Ethayarajh, EMNLP 2019). Measured: 0.43 and 0.32 for one model on
    two manifests, 0.78 and 0.74 for another.
  - **Filters first.** A unit that a step leaves out takes no place in either ranking. `TestHybridOnlyReorders`
    checks over random rankings that no unit is returned that `guarded` leaves out for another reason than
    `no_match`.
  - **`not_for`.** A unit with a caution takes no place in the semantic ranking. Its place among the words is demoted
    by the table; the similarity knows no `not_for`, and would put it first for the very question it is not for. So
    without similarities the order is that of `guarded` (`TestHybridOnlyReorders` checks this too).
  - **Codes:** `semantic_missing`, `semantic_invalid`, `semantic_scope_unsupported` (under `federation_scope:
    declared`: the units of the other manifests have no vectors and would rank lower for it).
  - Cases `hybrid-*` (open) and `error-semantic-missing`.
- **Measured** (2026-12-24, `dkcp eval`; the constants were fixed before, and not changed after). The
  `not_for` rule was corrected later that day, from halving the merged score; the same vectors measured again gave every
  question the same rank. Two manifests:
  this repository (10 units, the 25 questions of `.kcp/eval.yaml`), and that of the specification repository (53 units,
  30 questions written before the first run).

  | Manifest | Scorer | Hit rate at 1 | At 3 | Mean reciprocal rank |
  |---|---|---|---|---|
  | this repository | `baseline` | 0.440 (11) | 0.720 (18) | 0.583 |
  | | `guarded` | 0.560 (14) | 0.720 (18) | 0.655 |
  | | `hybrid`, OpenAI `text-embedding-3-small` | 0.640 (16) | 0.720 (18) | 0.703 |
  | | `hybrid`, Gemini `gemini-embedding-001` | 0.560 (14) | 0.720 (18) | 0.655 |
  | specification | `baseline` | 0.300 (9) | 0.500 (15) | 0.396 |
  | | `guarded` | 0.300 (9) | 0.533 (16) | 0.441 |
  | | `hybrid`, OpenAI `text-embedding-3-small` | 0.533 (16) | 0.900 (27) | 0.694 |
  | | `hybrid`, Gemini `gemini-embedding-001` | 0.467 (14) | 0.667 (20) | 0.590 |

  Against `guarded`, question by question: on the specification OpenAI ranks 14 better and 1 worse, Gemini 5 better
  and 0 worse; on this repository OpenAI 3 better and 0 worse, Gemini none either way.
- **What the numbers do not show.** The questions about the specification were written by the author of the scorer, who
  knew what it does; questions of users may share more words with the units. With 10 units the cut-off is a mean over 45
  pairs that are all about one project, and it is high: OpenAI had a unit above it for 10 of 25 questions, Gemini
  for 2 (on the specification: 30 and 10 of 30). For Gemini a question and a document are embedded for two purposes, so
  their similarity is on another scale than that of two documents, and the cut-off is too strict there. A better
  cut-off is open; it must be fixed on other questions than these. Ten questions about nothing in either manifest had no
  semantic hit with either model.

### Decisions made while building the query engine (E1 to E14)

Points that Q1 to Q12 do not cover, each decided in `query` and pinned by a test. The evidence is in
[`findings-inbox/query.md`](findings-inbox/query.md).

| # | Question | Resolution in dkcp | Proposed spec change |
|---|---|---|---|
| E1 | Which sensitivity a ceiling is compared with when a unit has a `visibility` block (adds to Q8) | `visibility.default` first, as Q8 now states; `manifest.SensitivityForCeiling` | §15.2 names the order; the request gains `environment` and `agent_role` |
| E2 | What a wrong request gets | Read strictly, refused with one code per cause, before the manifest is looked at (Q10). In JSON an empty text is refused; in the Go API `""` is "not set" | A registry of request error codes |
| E3 | `federation_scope: declared` in an engine without federation | Answered locally, as `:4212-4213` requires, with the warning `federation_scope_local` | Say that the response should tell the caller. `dkcp query` (FD30) and `dkcp mcp` (FD33 to FD35) have federation now, each with `--federation-scope declared` |
| E4 | Whether an `as_of` instant that falls on today conflicts with `include_all_temporal` | It does; only the date of today is the default `as_of`, by `:4085` and `:4765` (Q7; `error-temporal-conflict-instant-of-today` and `temporal-as-of-datetime-today-conflict`, open) | `:4463` says "a non-default `as_of`", and §15.13 says that an `as_of` with a time is never the default |
| E5 | Filters on `kind` and `format` | Request fields `kind` and `format`, codes `kind` and `format`. **dkcp extensions: the spec defines neither.** A request without them is answered exactly as the spec's request (`TestRequestWithoutExtensionsIsTheSpecRequest`) | None proposed; an MCP tool that lists units by kind needs them |
| E6 | The options of Q4 | `on_missing_estimate`: `include` (the text), `size_bytes`, or `exclude` with the code `estimate_missing` | As Q4 |
| E7 | Which summary may stand in, and what it carries (adds to Q5) | Never past a filter; the original's score, reasons and caution | As Q5 |
| E8 | A `superseded_by` cycle at query time (adds to Q6) | The entry that closes the cycle is ignored; warning `temporal_superseded_cycle` | Name the recovery (R1) |
| E9 | Limiting fields of a wrong type (R3 applied) | One table, `manifest.LimitingFields`: unknown sensitivity, never active, an age limit of 0 days, a capability nobody has, also for one unreadable entry; a cost of the wrong type or below 0 is not declared. A field that does not limit (`deprecated`, `scope`, `kind`, `not_for_strict`, `superseded_by`, `depends_on`) counts as not declared in a query (the render is stricter for `superseded_by`, RD25), with the warning `wrong_type` when the request made the query read it. A unit whose `path` was refused is left out as `path_invalid` | State the rule once (R3) |
| E10 | Units without an id, and a later unit with an id already used | Neither is a unit for a query (P5); one warning per kind with the count, not one per unit | As P5 |
| E11 | Who applies the trigger limits (P8) | The consumer: `Unit.EffectiveTriggers`, each trigger cut to 60 code points, an empty and a repeated one left out, then the first 20; a term that only the 21st remaining trigger or the 61st character has does not match. "Repeated" is decided in the normal form a term is matched in (Q2), so the two rules cannot disagree (`score-trigger-repeated`, `score-trigger-empty`, `score-trigger-repeated-normal-form`, open with A2). The reference tools match the 21st trigger and the 61st character | As P8 and A2; say that "characters" are code points |
| E12 | A root-level `not_for` match | No unit changes; warning `manifest_not_for_match`, by the `not_for` rule of the scorer (Q9) | A response field for the signal of `:4401-4404` |
| E13 | Aliases in results | Reason `alias`; `matched_alias` is the first alias in list order that contains a term (`:1722`, `:1747`) | Add both to §15.3 |
| E14 | The order to load the results in | `load_order`: the results in rank order, with what a unit depends on moved before it, also through units that are not results (`load-order-*`, open) | Optional response field |
| E15 | `devops` is "Equivalent to `operator`" (`:2398`), and the filter keeps "units whose audience list includes this value" (`:4075`); read literally, a filter on `operator` misses a unit for `devops` (adds to A6) | The two values are one for the filter, in both directions (`filter-audience-devops-operator`, open) | Change C of proposal 20: a parser reads `devops` as `operator` |

---

## 5. Integrity and trust

The signature design (§16.2a, §16.2b, RFC-0032, RFC-0033) is the most precise part of the spec: strict parsing, a
closed registry, vectors with oracle cases. The findings are at its edges.

### T1. "Canonical" where there is no canonical form (priority 2)

- **Evidence.** `manifest_hash` is "the canonical manifest YAML" (`:298`); RFC-0019 §4.3 compares "canonical
  bytes"; §16.2a says "there is no canonicalization step" (`:4591-4592`); include hashes are over "raw bytes" (`:1266`).
  `:3471` still says "detached JWS".
- **Recommendation (R6).** Raw bytes is the right design: YAML has no standard canonical form, and
  canonicalisation before verification is a known source of signature bypasses (the reason DSSE, the envelope used
  by in-toto and Sigstore, signs the payload bytes as they are). Remove the word "canonical" and the JWS remark,
  and add the one missing rule: a verifier MUST parse the same bytes it verified.
- **State: confirmed in code** (`signature`, `trust`). There is no canonicalisation step and none was needed.
  `trust.Decide` takes the manifest bytes and, separately, the parsed manifest, and refuses a parsed manifest that
  was not parsed from those bytes (`manifest_model_mismatch`), so "parse the same bytes it verified" is enforced
  by the interface. `:3471` is not the only JWS remark: `signing.method` may be `jws` at `:300` (TR13).

### T2. Version control rewrites the signed bytes (priority 1, new)

- **Evidence.** The spec, RFC-0019 and RFC-0032 do not mention line endings. Git with `core.autocrlf=true`, the
  default of Git for Windows, checks text files out with CRLF.
- **Why it matters.** On such a checkout the signature of `knowledge.yaml` fails and every `content_hash` of a
  text file mismatches, for an untouched repository. The tier becomes `failed` and the cause is invisible.
- **Recommendation (R6).** A normative note: producers SHOULD mark the manifest, its `.sig` and hashed files as
  not subject to end-of-line conversion (`.gitattributes`: `knowledge.yaml -text`, and the same for hashed paths).
  Verifiers SHOULD name the likely cause when a mismatching file contains CRLF.
- **dkcp until then.** `dkcp init` writes the `.gitattributes` lines; `dkcp verify` and `check` add the hint.
- **State: confirmed in code** (`integrity`). A file checked out with `core.autocrlf=true` mismatches its declared
  hash, and the result carries the hint `crlf_suspected`. The hint uses Git's own test for text (no NUL byte in the
  first 8,000 bytes), otherwise every binary file with the bytes `0d 0a` would trigger it.
- **State: confirmed in code** (`trust`). A manifest checked out with CRLF fails its signature, and the decision
  carries the hint `crlf_suspected` when the signature is valid over the same text with the other line endings.
  The check with other bytes is made for the hint alone and cannot reach the tier. Case:
  `conformance/proposed/vectors/trust/manifest-crlf-converted`.

### T3. No freshness, no rollback protection, no revocation (priority 1)

- **Evidence.** "A KCP signature over old bytes remains valid indefinitely" (`:1379`). The threat list T1 to T14
  (RFC-0018 §2; `:4494` still refers to "T1–T12") has no rollback or freeze entry.
- **Why it matters.** An attacker who controls a mirror serves last year's signed manifest: before a `deny` was
  added, before a unit was deprecated, with the hashes of a document since corrected. It verifies as `trusted`.
- **Grounding.** This is the rollback and freeze attack of The Update Framework, and TUF's remedies fit: a version
  inside the signed metadata that consumers never accept going backwards, and an expiry inside the signed
  metadata.
- **Recommendation.** KCP already has both fields inside the signed bytes. (1) A verifier that has seen a manifest
  for an origin and key SHOULD refuse one whose `version` or `updated` is older (`rollback_suspected`). (2) A root
  `temporal.valid_until` in the past caps the tier at `known` (`manifest_expired`). (3) The allowlist gets
  `revoked_keys`: a signature by a revoked key is `failed`, where removing the key today only lowers it to `known`.
- **Compatibility.** Additive. Manifests without `valid_until` behave as now.
- **dkcp until then.** The three checks exist as opt-in policy in the consumer's own configuration, and a
  tier they lower names the reason. The default tier is upstream's.
- **State: all three in code** (`trust`), each off by default, so the default tier is upstream's.
  - **Expiry, implemented.** `Options.CapExpired` with the time as an input: a root `temporal.valid_until` before
    it, or one that cannot be read, caps `trusted` at `known` (`manifest_expired`). Case: `manifest-expired`.
  - **Revocation, implemented, with a correction to (3) above.** `Options.RevokedKeys`: a signature from a
    revoked key gives no standing. By itself it gives `failed` (`key_revoked`). Beside another valid signature
    the other one decides and the revoked one is reported (`revoked_key_signature`). "A signature by a revoked key
    is `failed`" as written would refuse every manifest a publisher signs with the old key and the new one during
    a rotation, and whoever delivers the files can remove the revoked signature anyway (TR3). Cases:
    `revoked-key`, `revoked-key-before-current-key`, `revoked-key-after-current-key`. The list is the caller's;
    the allowlist file has no `revoked_keys` member yet.
  - **Rollback, implemented.** `Options.CheckRollback` with what was seen as an input (`Input.Seen`): an older
    manifest is `failed` (`rollback_suspected`). `trust.Decide` stays a pure function; a history that the caller did
    not look up is refused (`rollback_history_missing`). When the check cannot be made the tier is at most `known`
    and the decision says so (`rollback_not_checked`). The rule and what (1) above leaves open are TR24 to TR29.
    Vectors: `rollback.json` (38).
  - **The state of the commands** (`cmd/dkcp/internal/truststate`). `dkcp render` and `dkcp mcp` check with
    `--rollback-check`, or when `DKCP_TRUST_STATE` names the file; without either they write nothing in the home
    directory. The default file is `~/.kcp/dkcp-trust-state.db`: not the usage database, which other programs write
    and a person may delete. The state is read, compared and written in one transaction that holds the lock. A state
    that is damaged, locked, full, newer or not writable stops the command (exit code 2) and is never replaced. A
    state that is missing is created with the warning `trust_state_created`. Only an accepted manifest changes it. A
    person accepts a deliberate downgrade once, by the digest of the manifest (`dkcp render --accept-rollback`).
  - **A declared manifest is not checked.** `dkcp mcp --federation-scope declared` reads the manifests of the
    `manifests` block, and two entries can name two editions of one manifest (FD35). They would share one history
    (origin, key, project), and the older edition would look like a rollback. So the check is not made for them, and
    what holds for a check that cannot be made holds here: `known` at most, with `rollback_not_checked`. An unsigned
    manifest has the warning too, as the manifest that is served has when it is unsigned.

### T4. `content_hash` gaps (priority 2)

- **Evidence.** A directory unit that contains the manifest can never have a stable hash, and §1.2 allows the
  manifest to live in `/docs/`, where `path: docs/` is natural. Not specified: a file path that is a symlink, file
  names that are not UTF-8, hex case of the declared value, units with remote content. "No exclusions" (`:3491`)
  means a directory unit at a repository root hashes `.git/`.
- **Recommendation.** A directory unit that contains the manifest or its `.sig` declares no `content_hash`; a
  validator refuses one that does. Excluding the two files from the digest was the first recommendation: a reader
  that excludes them and one that does not would compute two digests for one tree. File names are UTF-8 in NFC with `/`; anything else is an error. Declared hex is
  compared case-insensitively and written in lower case. A symlink is followed only inside the manifest's
  directory. Validators warn when a directory unit contains version control metadata.
- **Fixture.** A small tree with its expected SHA-256, including an empty file, a nested directory and the
  manifest inside the tree.
- **dkcp until then.** Hashes with no exclusions, as the spec says, so its digests equal upstream's, and
  reports a directory unit that contains the manifest or its signature as the error `hash_covers_manifest`.
- **State: confirmed in code** (`integrity`, 59 vectors in `conformance/proposed/vectors/content-hash/`, each
  digest also computed by a shell pipeline). More gaps found:
  - The self-covering case also applies to a **file** unit that is the manifest or its `.sig`, and to a unit path
    that reaches the manifest through a symbolic or hard link. The manifest is recognised by file identity.
  - "Directory path" is not defined: a trailing slash, or what is on disk? dkcp lets the file system decide.
  - An empty directory has the digest of an empty file, and empty subdirectories leave no trace in a digest.
  - A declared value of the wrong length is malformed, not a mismatch. The algorithm name is matched exactly.
  - **Correction to the recommendation above:** names are required to be valid UTF-8, but NFC is not enforced.
    Refusing NFD names would make a tree unhashable on file systems that store them that way, and normalising
    them would break equality with upstream's digests. The spec should say that names are hashed as stored.
  - The spec sets no limits for hashing (see P7). dkcp's defaults: 64 MiB per file, 1 GiB and 10,000 entries per
    unit, depth 64, and 4 GiB and 100,000 directory entries for all units of one manifest together (F10).
  - "No exclusions" includes files such as `.DS_Store`; a directory unit is only stable on a clean checkout.
  - A `path` with `..` after a symbolic link names two directories: the text says one, the file system opens
    another (L1). dkcp resolves as the file system does, through one directory handle. Proposed: forbid `..`
    segments in `path`. Vectors `unit-path-above-symlink`, `file-unit-above-symlink-is-not-the-manifest`; not
    run on Windows, where the standard library resolves `..` as text.
  - The digest of a file and of a directory share one domain: a file that holds a directory's entry lines has
    that directory's digest, and a declared directory digest verifies against it (L2, vector marked open).
    Proposed: a `path` ending in `/` names a directory, any other a file, and the other type on disk fails.
  - A symbolic link checked out as a regular file (Git with `core.symlinks=false`, the Windows default without
    the right to make links) adds an entry, so the tree has two digests (L3; Windows itself not run).
  - Names that differ only in case are one file on a volume that ignores case, so such a tree has two digests
    (L4, confirmed on APFS).
- **State: confirmed in code** (`trust`). One more gap: the spec does not say what a server does with a
  `content_hash` it cannot evaluate (a value of the wrong length, an unsupported algorithm, a block of the wrong
  type, a missing file). dkcp refuses the read in each case with the code of `integrity` and reports
  `content_verified: mismatch`; none is read as "no hash declared". `Decision.Load` checks the hash on the bytes
  it returns (C12). Case: `content-hash-declarations`.

### T5. The allowlist format is not in the spec (priority 2)

- **Evidence.** `~/.kcp/trusted-keys.yaml` is the only trust root. Its format is in RFC-0018 §9; the spec cites it
  as "§9" (`:1218`, `:1246`, `:4689`), which is "Relationship to llms.txt". `discovery.verified_by` cites
  `signing.public_key` (`:3268`), which does not exist.
- **Recommendation.** Move the format into the spec as its own section with a schema and fixtures. Decide the
  scope-less key by a fixture: the text gives it standing for every origin (`:4636-4637`) and no evidence requirement,
  because evidence is asked only for the "origin within key scope" condition (`:4559`); the reference code caps it. A signature binds content, not location, so the text is consistent; a validator
  should warn on a scope-less entry because it is a grant for every origin.
- **State: confirmed in code** (`trust`), and decided. The format is implemented as a strict schema with a code
  for every refusal; the schema and its decision table are in
  [`findings-inbox/trust.md`](findings-inbox/trust.md). What implementing it added is TR1, TR2 and TR9 below:
  every lenient reading of this file fails open. The scope-less key is decided as the text has it (TR3): the
  evidence cap applies only when standing rests on a scope, and reading the file reports a scope-less entry
  (`allowlist_entry_unscoped`). All 28 upstream serving cases agree.

### T6. Federation: four statements about traversal (priority 1)

- **Evidence.** "Parsers MUST resolve the full transitive graph" (`:935`). Tools without federation "MUST silently
  ignore it" (`:1022`). Recursive scope is "deferred" for its SSRF amplification (`:4198`). Renderers "MUST NOT
  auto-traverse ... below `trusted`" (`:4730`). Composition has no depth limit at all.
- **Recommendation.** Traversal is never implicit. A consumer fetches a federated manifest only when a request
  asks for it (`federation_scope: declared`, one hop) and the declaring manifest's tier allows it. `:935` goes.
  Limits become MUST with their values (R4): depth 5, 50 manifests, 1 MiB, 10 seconds, and the same depth for
  composition. `local_mirror` follows the path rule of P6 and is tiered by its own signature.

### T7. The address check for remote fetches is incomplete (priority 1)

- **Evidence.** `:4011-4014` lists RFC 1918, `169.254.0.0/16`, `127.0.0.0/8` and `::1`, checked "after DNS
  resolution".
- **Missing.** IPv6 unique local (`fc00::/7`) and link-local (`fe80::/10`), IPv4-mapped IPv6 (`::ffff:0:0/96`),
  `0.0.0.0/8`, carrier-grade NAT (`100.64.0.0/10`), and the rule for redirects. A check after resolution and a
  connection to a second resolution is the rebinding gap itself.
- **Recommendation.** Refer to the IANA special-purpose registries (RFC 6890) for the address set. The check
  applies to the address the connection is made to, at connect time, on every redirect hop.
- **Fixture.** Address classification vectors (address, expected allowed or refused).
- **State: confirmed in code** (`federation/netguard`, 105 vectors in
  `conformance/proposed/vectors/address-classification.json`; a test with a fake DNS server shows a rebound name is
  refused at connect time).
- **Correction to the recommendation above:** the IANA registries alone are not enough. They mark NAT64
  (`64:ff9b::/96`) as globally reachable, yet `64:ff9b::a00:1` reaches `10.0.0.1` through a translator; and they
  omit multicast and undelegated IPv6 space. The rule that works: IPv4 is refused when it is in a special-purpose
  range; IPv6 is allowed only inside `2000::/3` and outside its special-purpose ranges; an IPv4-mapped or NAT64
  address takes the verdict of the IPv4 address it embeds. An IPv4-compatible address (`::/96`, deprecated by
  RFC 4291) is refused whatever address it embeds: `::8.8.8.8` is `address_ipv4_compatible`.
- **More gaps in §14.3:** it says nothing about redirects (dkcp: at most 5, each hop checked, `https` only); a
  fetcher behind an HTTP proxy cannot check the address it reaches (dkcp ignores proxy settings); "1 MB" has no
  defined unit and no rule for compressed bodies (dkcp: 1 MiB of bytes as served, compression off, and a truncated
  body is never handed over); HTTPS has no minimum TLS version (dkcp: TLS 1.3).
- **Found by an independent review of the leaf packages** ([`findings-inbox/leaf-review.md`](findings-inbox/leaf-review.md)):
  - A name with a public and a private address: "URLs that target private address ranges" (`:4011`) does not
    say what such a URL targets. dkcp checks each address at connect time, never connects to a refused one, and
    uses one that passes (L5). Proposed: "A fetcher MUST NOT open a connection to an address in a refused range.
    When a name resolves to several addresses, a fetcher MAY use one that passes."
  - §14.3 says nothing about ports or about a failed TLS handshake. dkcp allows any port and gives every failed
    handshake the code `tls_failed`, with no retry at a lower version (L6).

### T8. Attestation gating checks presence (priority 2)

- **Evidence.** C20 (`:4791-4797`): a bridge refuses a restricted unit unless the client "has presented the
  credential type", and "MUST NOT itself call `attestation_url`".
- **Recommendation.** Call it what it is. C20 is a protocol step, not access control, and the spec should say a
  bridge MUST NOT present it as one. Real access control for a bridge is transport authentication (for MCP, its
  OAuth-based authorization), with `auth_scope` mapped to a scope. The spec's own threat T4, "signature theatre",
  has a twin here.

### T9. Smaller points (priority 3)

- The RFC-0018 §5.2 example shows `tier: trusted` with `confidence: 0.6`; the mapping says 0.7 (`:4724`).
- `load_eligible` means a producer's grant in a manifest and a renderer's decision in its output. Name the output
  differently.
- The unit temporal filter at `:3557` omits a null `valid_from`, and so does §15.12 (`:4422`); §15.13 (`:4445`)
  and §3.6 (`:812`) handle it.
- **State: confirmed in code** (`trust`) for the second point. The serving fixtures call a unit "served" at
  `unsigned`, where the tier table says "Metadata only": two things under one name (TR16). dkcp's unit decision
  has both, `Outcome` and `StandingContext`.

### Signature envelope: SG1 to SG11

Found while writing the `signature` package from §16.2a, §16.2b, RFC-0032 and RFC-0033. The design held: all 59
upstream vectors pass with no exception (25 envelope, 5 EdDSA, 3 dispatch, 26 hybrid), and the message
representative, the contexts and the key encoding could be written from the RFC text alone. The findings are at
the edges. The full evidence, with the probes that were run, is in
[`findings-inbox/signature.md`](findings-inbox/signature.md). Proposed vectors are in
`conformance/proposed/vectors/signature/` (9 cases).

| # | Finding | Priority | Resolution in dkcp | Proposed spec change |
|---|---|---|---|---|
| SG1 | Upstream's own `knowledge.yaml.sig` does not verify at the release tag. The signing workflow commits the envelope one commit after the manifest (`8cf71c8`, 29 seconds after the tagged `b5d39ab`), and no tag contains that commit | 1 | The corpus is unchanged. One test pins that the envelope at the tag fails (`signature_invalid`); another verifies the manifest with the envelope of `8cf71c8`, kept with its provenance | Sign before the release commit and verify the tag in release CI. §16.2a: a manifest and its envelope are published together; a verifier that finds a well-formed envelope with an invalid signature SHOULD name the two usual causes, a stale envelope and rewritten line endings (T2) |
| SG2 | The public key of that signature is published nowhere: the URL in the manifest returns 404. A key read from the envelope it verifies proves nothing (adds to T5) | 2 | None needed | With the allowlist section of T5: define the published key as the string an envelope carries, define where it is published, and publish upstream's |
| SG3 | Rule 4 (duplicate names) does not say where it applies, nor that names are compared after JSON string decoding | 2 | It applies to the envelope object and to each element of `additional_signatures`, nowhere else. `"key_id"` and `"key_\u0069d"` are one name | One sentence in rule 4; three vectors |
| SG4 | An escaped unpaired surrogate in a compared member: JSON readers keep it, replace it or refuse it, so two key ids can become equal | 2 | Malformed, reason `envelope_lone_surrogate`, in the four compared members. Ignored elsewhere | "Unicode scalar values" at `:4611`; a line in rule 5; one vector |
| SG5 | RFC-0032 calls an empty `additional_signatures` under a top level that is not `EdDSA` both malformed (`RFC-0032:539-542`) and the same as absent (`:553`). The spec kept only the first sentence | 3 | An empty array is an absent member, under every algorithm | Carry the second sentence into §16.2a so the order is plain; one vector |
| SG6 | Nesting depth has no limit; JSON readers stop at different depths (adds to P7) | 3 | The reader's limit of 10,000 levels; deeper is `envelope_not_json` | A depth limit among the strict rules (32 is enough: an envelope needs 3), with a vector on each side |
| SG7 | Ed25519 inputs on which libraries differ: a small-order public key is accepted by Go and the OpenSSL command line and refused by Node, for the same envelope. RFC-0032 §13 lists the risk and ran no probe | 2 | RFC 8032 §5.1.7 as Go's standard library implements it; a test pins each behaviour so a change in the library is seen | Decide it in the `ed25519-pure` construction, either way, and add the two vectors |
| SG8 | The reference CLI says no standard defines a private key encoding for the hybrid algorithm and writes its own JSON container. RFC 10073 §5.3 defines one | 2 | One PKCS#8 PEM block as RFC 10073 §5.3 defines it. Envelopes and public keys are interchangeable with `kcp` both ways; a hybrid private key file is not | Name RFC 10073 §5.3 in RFC-0033 §4.6 |
| SG9 | The strict rules are numbered 1 to 7 in the spec and 1 to 8 in RFC-0032; the vectors cite the RFC's numbers | 3 | The spec's numbers | One numbering |
| SG10 | A vector says `malformed` or `invalid` and never why, so a verifier that refuses everything for one wrong reason passes (instance of C3) | 2 | Sixteen reason codes for a malformed envelope and five for a failed candidate; the vector tests assert the code | A `reason` member in each vector and a short normative list of codes |
| SG11 | The suite's README still says no test reads the hybrid vectors and no implementation verifies the algorithm (instance of C5) | 3 | None needed | Bring the README up to date |

**SG1, seen from the reference tools.** The interoperability harness found the same defect independently:
at the tag `kcp render` refuses upstream's manifest (`tier=failed`) and the reference bridge refuses to serve it,
so all 16 questions over that manifest fail (section 11).

**Independent review of the package.** A second, adversarial pass found no envelope, key or signature that
verifies where the spec says `failed`. It checked the hybrid construction against the text of RFC 10073 (prefix,
label, message representative, component order, the Appendix E vector), ran a differential fuzz of the envelope
parser against an independent port of the seven rules (94 million executions, no difference beyond SG4 and SG6),
and confirmed that each of six deliberately wrong builds of the combiner fails the self-test. It found three
defects in key handling, all fixed: a private key printed its Ed25519 seed through `fmt` and a text log; a key
file with a damaged first block silently loaded a second one; a zero-value key panicked. Two points it raised
are now part of the API:

- **Only what verified is matched against the allowlist.** §16.2a says an entry whose algorithm the verifier does
  not implement "is recorded as unsupported and surfaced ... and it never contributes to the tier"
  (`SPEC.md:4657-4659`), and the upstream fixture `serving/additional-signature-unsupported-algorithm-recorded`
  tests that such an entry is neither fatal nor needed. The text implies the converse case, by giving allowlist
  standing only to a "verified candidate" (`SPEC.md:4634-4640`), and neither states it: an unsupported entry that
  copies the `key_id` and `public_key` of an allowlisted key, beside a top-level signature from a key that is not
  on the list. A consumer that looks keys up in its allowlist across every recorded entry gives that envelope the
  standing of the copied key. The text "never contributes to the tier" covers it only for a reader who already
  sees the attack. `Result.VerifiedCandidates` returns only what verified, and it is the only list the trust
  decision reads. **Proposed spec change:** one sentence in §16.2a, "only a signature that verified is matched
  against the allowlist", and a serving fixture for the copied-key case. **Fixtures:**
  `conformance/proposed/vectors/trust/additional-unchecked-copies-allowlist-entry` (the copy gives `known`, not
  `trusted`) and `additional-unchecked-copies-allowlist-entry-pinned` (at an origin the copied entry pins:
  `failed`). An envelope vector cannot express it, because the expected result depends on an allowlist (TR7).
- **A reused component key.** A dual envelope whose hybrid key holds the same Ed25519 key as the top-level `EdDSA`
  signature verifies. RFC-0033 §5.3 forbids the reuse for a signer and gives the verifier a SHOULD to warn; the
  promoted text in §16.2a and §16.2b (`SPEC.md:4569-4700`) does not carry the rule at all, and clause C26
  (`:4828-4835`) does not test it. `Result.SharedComponentKey` reports it for verified candidates. **Proposed spec
  change:** carry the rule into §16.2a with the verifier's part stated. **Fixture:**
  `conformance/proposed/vectors/trust/envelope-shared-component-key`: `trusted`, with the warning
  `shared_component_key` from the envelope and `allowlist_shared_component_key` from the allowlist. The serving
  format of the `trust` cases has the `warnings` member the vector format lacks (TR8).

**Confirmed: T1, T2 and R6.** The package has no canonicalisation step and needed none. A trailing newline, CRLF
line endings, a byte order mark or one changed bit each make a signature fail, for both algorithms.

### Trust tier and serving: TR1 to TR29

Found while writing the `trust` package from §16.2, §16.2a, §16.2b, §16.3, §3.12 and §4.21.2, RFC-0018, RFC-0019,
RFC-0032 §5 and RFC-0033 §5 to §8. All 28 upstream serving cases pass with no exception list, and the tier rules
could be written from the text. The findings are of three kinds: the allowlist file has no schema, so a lenient
reader turns a restriction into a grant; several statements exist in two versions; and most of the MUSTs of these
sections have no fixture. The full evidence, the allowlist schema with its decision table and the list of
untested MUSTs are in [`findings-inbox/trust.md`](findings-inbox/trust.md). Proposed cases are in
`conformance/proposed/vectors/trust/`: 44 cases in the layout of the serving fixtures and three vector files (168
vectors).

| # | Finding | Priority | Resolution in dkcp | Proposed spec change |
|---|---|---|---|---|
| TR1 | The allowlist, the only trust root, has no schema: nothing says what a reader does with an unknown member, a value of the wrong type, a `version` it does not know or a file it cannot parse. Every lenient reading fails open: `scopes:` for `scope:` is ignored and the key is valid for every origin; a file that does not parse is an empty allowlist and every pin is gone (the content of T5) | 1 | A strict reader. An unknown member anywhere but `policy` refuses the file; types come from the schema, so `key_id: 2026` is the text `2026`; a file that exists and cannot be read, also a dangling symbolic link, refuses. Every decision made with a refused allowlist is `failed` (`allowlist_invalid` and the code of the error) | The allowlist section T5 asks for, with this schema and the rule "an allowlist that cannot be read as this schema is a configuration error: every tier is `failed`" |
| TR2 | `scope` is written two ways: RFC-0018 §4.1 shows a list (`RFC-0018:292`), §9 and every fixture a mapping with `domains`. The reference reads the list as no scope, so the key the consumer meant to confine has standing at every origin (adds to T5) | 1 | A `scope` that is written and is not a mapping with a `domains` list refuses the allowlist (`allowlist_scope_invalid`). A scope with no domains covers nothing: standing nowhere, with a warning | Correct the example. "A written scope never widens: a scope that covers no origin gives the key standing nowhere" |
| TR3 | Two points. (a) The text ties the evidence cap to the scope condition (`:4558`, C13 at `:4750`); the reference caps every key, and the CLI runner reads `signature_tier` as the signature status so that both behaviours pass. (b) The determining candidate is "the first verified candidate with allowlist standing" (`:4638-4643`), so with one signature through a scoped entry and one through an entry with no scope, on derived evidence, the order of two valid signatures decides between `known` and `trusted`. The envelope is not signed: whoever delivers it chooses the order (confirms and decides T5) | 1 | (a) The text: the cap applies only when standing rests on a scope. (b) Every verified candidate is judged by itself, and the tier is the highest that any one gives. A valid signature more never lowers the tier, one fewer never raises it, and every order gives the same tier, reasons and determining candidate. Among equals the determining candidate is chosen without looking at the position: a quantum-safe algorithm first, then the `key_id` in byte order. A property test checks 23,977 orders | (a) "An entry with no scope makes no claim about the origin, so origin evidence does not limit it." (b) In place of "the first verified candidate": "Each verified candidate is evaluated by itself. The tier of the manifest is the highest tier that any one verified candidate gives. A verifier MUST NOT give a lower tier because another valid signature is present, and MUST NOT let the position of a signature in the envelope change the tier". The rule is also in C28 (`:4843`), in C1 and in RFC-0033 §5.4, and all three change with it |
| TR4 | The pin asks for "a valid signature from a key scoped to that origin" (`:4531`, `:4536`); the binding rule and the pseudo-code of RFC-0033 §6.3 ask for standing, which a key with no scope has | 2 | Standing satisfies the pin: the pseudo-code is the most precise statement, and the other reading makes a key with no scope weaker than one with a scope | `:4531`, `:4536`: "a key with allowlist standing for that origin (§16.2a)" |
| TR5 | Unknown origin has three statements: warn "or refuse, in strict mode" (`:4542-4544`), "at most `unsigned`" (`RFC-0018:310-312`, which would put a validly signed manifest below `known`), and the fixtures, which give `trusted`. And `unknown` is both a state and a value an origin can have | 2 | An origin with no value, evidence `none` or the value `unknown` is the unknown origin: never pinned, never inside a scope. With a scope on the allowlist the decision warns (`origin_unknown_pins_not_applied`); `RefuseUnknownOrigin` makes it `failed`. The tier is computed as usual otherwise | One paragraph with the RFC's setting name, the condition "an allowlist with at least one scope", and "the tier is computed as usual" |
| TR6 | Origin normalisation is one parenthesis (`RFC-0018:303`), and a pin is a text comparison with its result. Two things follow, and the text guards neither. A second spelling of a pinned place is outside its pin: `https://github.com/%41cme/lib`, `https://ｇithub.com/Acme/lib` (U+FF47, which a client maps to `github.com`), `http://github.com:80/Acme/lib`. And a URL that two clients read as two places gives an origin inside a scope to a manifest fetched from the other place: `https://evil.example?@github.com/Acme/lib` for a reader that takes the text after the last `@`; `ssh://[evil.example]:@github.com/Acme/lib.git`, where git takes the bracketed host; `git.corp:8443/Acme/lib.git`, a port to curl and a path over ssh to git; `https://github.com/Acme//../Evil/lib`, resolved one way by RFC 3986 and another by a server that merges slashes. dkcp had each of these; three reviews found them before any caller existed, and every repair step (resolving dot segments, removing `.git` repeatedly, decoding every escape) had made one | 1 | `trust.NormalizeOrigin` reads a short list of forms exactly and gives no origin for everything else; it does not repair. Forms: `https` and `http` URLs, `ssh` and `git` URLs, the scp-like form. Host: lower-case ASCII (an internationalised name as its A-label), an IP address in canonical text. Port: kept, except the default port of the URL's scheme. Path: one percent-encoding, trailing slashes and one `.git` removed, case and empty segments kept. No origin for a dot segment, a bracket or an encoded separator in the path, credentials outside the unreserved characters, `?` or `#` in an ssh or git URL, a text with no scheme that is not the scp-like form. `trust.OriginOf` marks a URL that gives no origin, and `Decide` refuses it: it is not the unknown origin. An origin value has no scheme, so one that names port 443, 80, 22 or 9418 is neither rewritten nor compared; `Decide` refuses it, and every value not in normal form, with `origin_not_normalized` and what is wrong. `git@host:Acme/lib` (a home directory) and `ssh://git@host/Acme/lib` (the root) have one origin, because every hosting service serves one repository for both; on a plain ssh host they can be two places. Fuzzed against `net/url` for the host and the path A scope domain in a form no origin has refuses the allowlist: read as a domain that covers nothing, it would drop the pin its author meant. | The procedure in §16.2 as a grammar with vectors (C2), and the rule behind it: "One place has one origin, and a URL that clients read as more than one place has none. A consumer MUST NOT repair a URL to derive an origin. A port is part of the origin; the default port of the URL's scheme is removed. An origin MUST NOT name port 443, 80, 22 or 9418. A host is ASCII; an internationalised name is its A-label. An origin that a caller gives MUST be in normal form; a consumer MUST refuse one that is not. A URL from which no origin can be read is not the unknown origin: the manifest is refused." Decide the path's case and empty segments for hosts that fold them |
| TR7 | "Only a verified candidate has standing" is stated (`:4634`, `:4658`); no fixture has an unchecked entry whose key is on the allowlist. An entry in an algorithm the verifier does not implement, copying an allowlisted `key_id` and `public_key`, gives `trusted` in a verifier that matches before it looks at the status, and would satisfy a quantum-safe pin | 1 | Only `signature.Result.VerifiedCandidates` is matched against the allowlist | None to the rule. The fixture: it separates a correct verifier from one that passes the suite |
| TR8 | A component key shared by two signatures of one envelope, or by two allowlist entries: RFC-0033 §5.3 gives the verifier a SHOULD to warn and leaves refusal open (`RFC-0033:496`, `:1275`); the spec carries neither | 3 | A warning in both places, no change to the tier | Carry the SHOULD into §16.2a and close the question as "warn" |
| TR9 | One `key_id` twice on the allowlist. The spec assumes one entry per key id (`:4534`) and never says so; the reference accepts both keys, so the name an operator reads no longer identifies a key (adds to T5) | 2 | A duplicate `key_id` refuses the allowlist | "`key_id` is unique in the file." Rotation uses a new key id |
| TR10 | The spec names two reason codes for some twenty outcomes, and requires that a pin failure "name the `key_id`" without a code. A fixture can say `failed` and never why (instance of C3 and SG10) | 2 | A stable code for every outcome of the tier and of a read; every cap that applies is named, not only the first | A short normative list of reason codes, and a `reasons` member in the serving fixtures |
| TR11 | The kind gate has three versions. Spec: a skill or a playbook is eligible only with `load_eligible: true` (`:4714`, `:2149`). Reference: a skill never, a playbook always. Fixture note: "refused unconditionally (NEVER_LOAD_KINDS)", a name that is not in the spec (adds to T9) | 1 | The spec: `service`, `executable` and unknown kinds are never served; a skill or a playbook only with the grant, a skill also with an `action_scope`. The grant is read by `governance`. The answer is an upper bound: dkcp's MCP server does not serve a skill's content at all | Decide which is the rule and make the other two follow. Say in §16.3 that the gate applies to a bridge's read |
| TR12 | Nothing says which tier an eligibility grant needs. Below `trusted` its author is nobody the consumer accepted, so anyone who can write a manifest can grant its own skill | 1 | A grant counts only in a `trusted` manifest (`grant_requires_trusted_tier`) | §4.3c: "A grant has effect only in a manifest that tiers `trusted`" |
| TR13 | What a manifest says about its own signature. `:302` joins the manifest's `signing.key_id` against the allowlist; §16.2a joins the envelope's. `signing.enabled: true` with no envelope has no effect. `signing.method: jws` names what the envelope is not (adds to T1 and SG2) | 2 | The tier follows §16.2a. A declared key id that no verified signature has, and a declaration with no envelope, are warnings; `RequireDeclaredSignature` makes the second `failed`, and a declaration that cannot be read counts as one | Correct `:302` or remove it; say what `enabled: true` without an envelope means; replace `jws` |
| TR14 | The serving binding leaves open: an empty path against `/`, which letters lower-casing covers, a `serving` block of the wrong type, a retrieval URL with no parsed manifest, an entry with credentials | 3 | The path is compared exactly; ASCII lower case only; a block that is written and cannot be read limits like an empty list; no parsed manifest caps at `known` (`serving_binding_unchecked`); a fetched manifest with a list and no retrieval URL is `failed` (`retrieval_url_missing`) | A vector file for the matching rule |
| TR15 | The serving fixtures: `signature_tier` is read two ways; `quantum-safe-pin-refusal` states `reads: served` under a refused startup; `if_unsupported_runner_family` gives two correct answers for one input; no case has derived or fetched evidence or a retrieval URL, so C13, C14 and C22 cannot be expressed (instance of C4 and C5) | 2 | dkcp's runner compares the tier and, for the CLI reading, the signature status, and runs as the family that implements pinning. The proposed cases add `origin_evidence`, `origin_corroborated`, `retrieved_from`, `reasons` and `warnings` | One meaning per member; a member for the status; the three inputs; fix the case |
| TR16 | "Served" in the suite and "load-eligible" in the spec are two things that are never set side by side: what an agent may be handed on an explicit read, and what may enter its standing context (adds to T9) | 3 | The unit decision has both: `Outcome` and `StandingContext` | Name both in §16.3 |
| TR17 | Twenty-four MUSTs and SHOULDs of these sections have no fixture: every pin for an ordinary key, scope matching, C13, C14, C22, most of C27 and C28, the granted kinds, C11 for a malformed declaration (instance of C1 to C3) | 1 | Each has a proposed case or a named unit test; the table is in the inbox file | Add the cases |
| TR18 | An IPv4-mapped IPv6 address (`[::ffff:192.0.2.1]`) and the IPv4 address it maps are one place to a client and two texts. An unsigned manifest from the first spelling left the pin on the second (adds to TR6) | 2 | A mapped address is the IPv4 address | "An IPv4-mapped IPv6 address is written as the IPv4 address" |
| TR19 | C22 requires a warning that names the retrieval URL (`:4803-4806`), and nothing says that a message leaves out what a URL can hold: a password, a token, a signed query. dkcp showed the password of a remote it refused | 1 | Nothing of a refused remote, origin or scope domain is shown but the host. The retrieval URL is named without credentials, query and fragment | "A verifier MUST NOT repeat the credentials, the query or the fragment of a URL in its output, its warnings or its errors" |
| TR20 | C22 asks for the warning whenever the URL is not in the list; §3.12 (`:1333-1336`) for a render "that would tier `trusted`" (adds to TR14) | 3 | The warning at every tier | Make §3.12 follow C22 |
| TR21 | `ssh://git@host/~/Acme/lib` and `git@host:~/Acme/lib` name the directory that `git@host:Acme/lib` names, and were outside its pin (adds to TR6) | 2 | No origin for a path over ssh that starts in the home directory of the login user. `~name` of another user is a place of its own | A line in the procedure of TR6 |
| TR22 | A unit can name `knowledge.yaml` or its envelope as its `path`. Without a `content_hash` it is served as the raw manifest, which §14 says agents should never read (`:3950-3953`) | 3 | Refused by file identity (`unit_names_manifest`), at every tier and also through a link: the raw manifest has the entries of the units a consumer hides. In a composition no unit may name any of its manifests or their envelopes. `dkcp validate --check-files` warns for the manifest it validates, which is all it reads | "A unit MUST NOT name the manifest or its signature envelope" |
| TR23 | The reason of a pin MUST name the `key_id` of its entry (`:4680-4682`), and an entry whose `key_id` cannot be read pins too (adds to TR1) | 3 | An entry with a `key_id` is named first; without one the text names the line | `key_id` is required in the schema of TR1 |
| TR24 | A history per "origin and key" (T3) needs a name for the key. `key_id` is "not covered by the signature" (`:4584`), so whoever delivers the files can start a new history by changing it | 1 | The history is named by the algorithm and the public key. The key id is for messages only | In the rollback rule: "the key is identified by `algorithm` and `public_key`, never by `key_id`" |
| TR25 | T3 and proposal 17 record "the highest `version` and the latest `updated`". They can come from two manifests: after 2.0.0 of May, a 3.0.0 dated January is accepted, and refused the next time it is read, because the record is then 3.0.0 of May | 2 | The record is the pair of the one manifest accepted as the newest, and it is replaced as a whole | "record the `version` and the `updated` of the newest manifest accepted" |
| TR26 | A manifest can carry several valid signatures. A record for the determining one only is avoided by taking that signature away, which needs no key | 1 | Every verified signature whose key is not revoked has its own history. An older manifest under one key gives no standing by that key; beside another signature that one decides, with the warning `rollback_suspected` (as TR3). Keys without standing, which anyone can make, may fill at most half of the state (`trust_state_full`) | "for each verified candidate" |
| TR27 | An origin is a repository (`:4541-4543`), and one repository can hold several manifests that one key signs. With one history per origin and key, the second manifest is a rollback of the first | 2 | `project` is part of the name of the history. It is inside the signed bytes, so only the holder of the key can change it | "for each origin, key and `project`" |
| TR28 | `version` and `updated` are only RECOMMENDED (`:207-208`), and nothing says what a value that cannot be compared means: no SemVer, no date, or no value | 1 | It counts as missing. When the history has the value, the manifest is older (`rollback_suspected`); otherwise an old manifest from before the publisher used versions comes back. When there is no history either, the check is not made: at most `known`, `rollback_not_checked` | The two sentences, and `version` REQUIRED in a signed manifest |
| TR29 | What the check does not see: two manifests with the same `version` on the same day, and the old manifests after a key rotation, because the new key starts a new history | 2 | Neither is guessed. The remedy for the second is to revoke the old key (`key_revoked`), or to take it off the allowlist | `version` MUST increase with every signed change, and a rotation lists the old key in `revoked_keys` |

**The order of things (TR3).** Nothing in a decision that follows an order changes a tier, and each such thing
is stated in the doc comment of `trust.Decide`: the list of candidates mirrors the envelope; a failing envelope is
reported by its first failing signature, as `signature.Result` gives it; a pin is named by the first pinning
entry of the consumer's own allowlist; of two units with one id the first is the unit (§7). The entries of the
allowlist, the domains of a scope, the entries of `serving.manifest` and the revoked keys are sets. One rule of
the spec is about a signature that does not verify and stays as it is: it makes the whole envelope `failed`,
wherever it stands.

**Independent review of the package.** A second, adversarial pass found one major defect, in origin
normalisation (TR6), and six minor ones: a dangling symbolic link read as "no allowlist", unbounded diagnostics
from an aliased domain list, a stale `usable` flag, a size limit that overflowed, an unreadable `temporal` block
that escaped the expiry cap, and a wrong code for a closed directory. All are fixed, each with a named test. It
found no input that gave a usable key with a dropped scope, and no path on which an unchecked candidate reached
the allowlist.

A second pass, after the order rule (TR3) and the origin refusal (TR6), found three more. Critical: spellings of
a pinned place that gave an origin outside the pin (percent-encoding, a host outside ASCII, the default port of
http and ssh; TR6). Major: the unit check of `ForUnit` compared source positions, so a unit parsed from other
bytes, with the same id on the same line and another path, was served; the unit a caller gives now only selects,
and every rule reads the judged manifest's own unit. Minor: a refusal text that named a form which was refused
too. All are fixed with named tests. It attacked the order rule with 4,000 configurations and 200,000 malformed
verification results and found it sound.

A third pass, of those fixes, found that the origin still broke in both directions: eight defects, three of them
critical, each a URL that two clients read as two places or that a repair step turned into another place (TR6).
The answer was a rewrite, not eight repairs: `NormalizeOrigin` reads a short list of forms exactly and refuses
the rest. The pass found no way to have content served that is not the content of a unit of the judged manifest.

A fourth review ([`findings-inbox/trust-review.md`](findings-inbox/trust-review.md)) wrote an independent model of
the rules and planted 71 defects. It found eight defects in the code, five of them major, and no critical one: two
second spellings of a pinned place (TR18, TR21), a password in a message (TR19), and four inputs that turned a rule
off without a word (a revoked key that names no key, a setting without the parsed manifest it needs, a fetched
manifest without its URL, and the warning of C22 below `trusted`), and a pin that named no key id (TR23). All are
fixed with named tests.

---

## 6. Governance

These sections are the newest, and they are where the spec is least settled, so findings here are fewer and broader.

### G1. Advisory, verifiable, governing (priority 1)

- **Evidence.** One sentence calls everything advisory (`:3962`); the governance sections bind runtimes with MUST.
- **Recommendation.** Three classes of field, named in the spec. **Describing** fields inform an agent (`intent`,
  `audience`, `payment`). **Verifiable** fields are checked by a tool (`content_hash`, signature, `temporal`).
  **Governing** fields bind a conformant runtime (`load_eligible`, `action_scope`, `authority_level`,
  `grant_ceiling`). A static file declares all three; the conformance classes of S3 say who must act on each.

### G2. Draft RFCs carry normative text (priority 1)

- **Evidence.** RFC-0027 (playbooks), 0029 and 0030 (prohibitions) are Draft; their rules are in §4.3a and §4.3b
  with validator MUSTs and a fixture (`eligibility/composition`). `charter` is PROPOSED and is absent from the
  schema.
- **Recommendation.** S1 answers it: these sections are Provisional, `charter` is Experimental, and neither is
  part of a conformance claim until promoted.

### G3. What a static tool can check, stated as vectors (priority 2)

- **Evidence.** The effective authority level (minimum over sources, binding sources named), `action_scope`
  matching (deny wins, `**` crosses segments) and the playbook step graph are all deterministic, and no fixture
  covers them beyond one eligibility case.
- **Recommendation.** Vector files for each: inputs and the expected level with its binding sources; an attempt
  against a scope with the expected verdict and matched pattern. Several implementations exist or are planned for these clauses; shared vectors are how they stay equal.

### Governance evaluation: GA-1 to GA-67

Found while writing the `governance` package: the pure evaluation of the authority scale, `grant_ceiling`,
`action_scope`, eligibility, escalation and spend, and of the playbook step graph, the state of a run and the
decision for one step. G3 and C2 asked for vectors; they exist now, 546 cases in nine files in `conformance/proposed/vectors/governance/`, every expected value derived by hand from the spec text. GA-57 to
GA-67 come from the `authority` package, which reads a manifest into these rules. The full evidence is in [`findings-inbox/governance.md`](findings-inbox/governance.md).

| # | Finding | Resolution in dkcp | Relation |
|---|---|---|---|
| GA-1 | The authority scale is called "fixed" and is also a manifest field | The declared scale is the scale, evaluated in its own order and flagged when it is not the standard one. No scale means no known level. The capping table is read on the fixed scale only: on any other scale no level has a cap and nothing is granted (`authority_cap_undefined`), since the table is keyed by name and a reordered scale would give the lowest level the `commit` row | adds to G3 |
| GA-2 | An unknown `authority_level`: `SPEC.md:3693` says ignore, `RFC-0029:48` says it ranks below everything | Below everything: the result is none (R3) | confirms P3 |
| GA-3 | The minimum over no source is undefined | A declared `grant_ceiling` with no binding source is an error and the result is none. Reading it as none without an error breaks "a minimum cannot be raised by any single input"; a property test showed that | adds to G3 |
| GA-4 | The REQUIRED cycle detection has no cycle to detect in the grammar the spec gives: one root block, and a source that points at an entity's own level and stops. Three sentences assume blocks on entities, and RFC-0025 demands a cycle fixture that upstream does not have | Entities may carry a block; cycles are detected across units, task types and agents; depth limit 8 | corrects G3; same gap as V3 |
| GA-5 | A path in `action_scope` is matched as text and never normalised, so `schema/**` matches `schema/../etc/passwd` and `secrets/**` does not match `/secrets/key`. The schema forbids a leading `/` in `path` (P6) and does not constrain `action_scope.paths` at all | One spelling is accepted: a path relative to the manifest's directory. Refused in an attempted path and in a `paths` entry alike: a leading `/`, `..`, `.`, `//`, a trailing `/`, a backslash, NUL, a percent-encoded byte, a `:` in the first segment. An entry in such a form can match nothing, so every path attempt against its list is refused | adds to G3 |
| GA-6 | Wildcards in `tools` and `capabilities` are not defined | Exact strings; a validator can warn on a `*` | adds to G3 |
| GA-7 | The pattern language is one sentence. Read literally, `a/**/b` does not match `a/b`, `**/x.md` does not match `x.md`, and `?`, `[`, `{`, `\` are literal, which differs from every common glob library | The literal reading, pinned by vectors. The matcher is one pass with no backtracking | corrects G3 |
| GA-8 | Case, Unicode normal form, links and the base directory of a path are not stated | Bytes, case-sensitive, relative to the manifest's directory. Case, normal forms, links and platform-equal names cannot be decided from the text: the runtime resolves and folds the path and the entries before it asks, or denies. Two vectors pin the gap as it is decided today (allowed) | adds to G1 |
| GA-9 to GA-11 | What a decision reports: which entry when several match; `binding_source: both` with one `matched_pattern`; an inline step that no deny refuses | The first in declaration order; the playbook's entry with both listed; a third verdict, `unbounded` | adds to G3 |
| GA-12 | Which sources apply to a request is not said | The caller names the subjects; every root source and each subject's own level take part | adds to G3 |
| GA-13 | Source rules that only fixtures state: an unknown reference, two reference fields, no field | Each gives none | confirms R4, C3 |
| GA-14 | Tie order and duplicate source ids | Declaration order; both sources take part | adds to G3 |
| GA-15 | **An error in RFC-0026's worked example** (lines 261-269): it says two sources are tied after the first grant; by its own list three are, so a grant that names the two leaves the level unchanged | Three vectors pin the correct count | new |
| GA-16 | Gaps in the §3.14 vocabulary: three triggers are called four, no trigger exists for a held purchase, and a forced expiry has no field | Three triggers; expiry and confidence ranges decided and recorded | adds to G2 |
| GA-17 | What a grant cannot raise | Only `grant_ceiling` sources with a level; never a subject's own level, never an error | adds to G3 |
| GA-18 | §4.17: an unknown permission value is "ignored", so `read: deny` (a misspelling of `denied`) grants `initiative` | An unknown value reads as `denied` (R3). A custom action takes the lowest cap of the level's row; every level of a scale that is not the fixed one caps to `denied` (GA-1) | confirms P3 |
| GA-19 | `SPEC.md:2207` lost RFC-0028's list of kinds that can never be eligible, so it swallows the SHOULD-warn at `:2088`. It also lost the RFC's rule for a `uses` target in a composed manifest: reported as unverified, a warning, neither passed in silence nor failed (RFC-0028:227-231) | RFC-0028's list: `executable`, `service`, unknown. Such a `uses` target is reported and not failed, as `included_reference_unchecked` (V16), which is an info and not the warning the RFC asks for | adds to G2; same gap as V9 |
| GA-20 | `spend` with absent sub-fields | An absent sub-field permits nothing | adds to G3 |
| GA-21 | A level check with no ceiling declared: every level is "within" a ceiling that does not exist, and "absence of a declared ceiling is not itself a grant" (`SPEC.md:1466-1467`) | `within_ceiling` is kept and marked `escalation_no_ceiling_declared`. The outcome means the ceiling does not refuse, never that the task is authorised | adds to G1 |
| GA-22 | The default `depends_on` is stated without the first step; `[]` and a repeated entry are not stated | The first step depends on nothing (RFC-0027); `[]` is no dependency; a repeat is dropped | adds to G3 |
| GA-23 | The default joins the step before and no other branch | Literal, with a warning where a branch is left unjoined | adds to G3 |
| GA-24 | "Declaration order" contradicts a dependency on a later step | Dependencies first, then declaration order; the forward edge is reported | corrects G1 |
| GA-25 | A step id has no grammar | Exact strings; empty or repeated is refused; other forms get a warning | confirms P5 |
| GA-26 | `continue` and the default dependency | Dependents never run, also the default one; reported | adds to G3 |
| GA-27 | A step with both `uses` and `action` | The unit governs; not an inline step | adds to G2 |
| GA-28 | `not_evaluated` has no state for the step or the run | `unverified`, the run waits; the RFC's sentence was dropped | adds to G1 |
| GA-29 | What a grant does after a failure; a refused approval is none of the three failures | Enact again, never a success; refusal aborts | adds to G2 |
| GA-30 | No vocabulary for a step's or a run's state, and no audit table | Named here; a skipped step satisfies nothing; `incomplete` is not `completed` | adds to G1 |
| GA-31 | Unknown `on_failure`, trigger or `timeout`; ISO 8601 with no profile | `abort`; always fires; not enactable; the designator form | confirms P3 |
| GA-32 | `confidence_below_threshold` on a step: before enactment, after synthesis, no threshold | Fires unless a confidence and a threshold are given and pass | adds to G2 |
| GA-33 | `insufficient_authority_level` as a listed trigger; several triggers, one request | The level check decides; one approval answers the listed triggers | adds to G2 |
| GA-34 | The sources of a step's authority omit the used unit; "the task type" of a step is undefined | The unit's level is a source; the caller adds task type and agent | adds to G3 |
| GA-35 | A "mutating" `action_scope` | A scope that allows anything | adds to G2 |
| GA-36 | "Contained in" for a path pattern | Sound and incomplete: same entry, or under a `**` suffix | adds to G3 |
| GA-37 | Every playbook example declares step levels and no scale | GA-1 stands: no authority | new evidence for GA-1 |
| GA-38 | `steps` on a unit that is not a playbook | Reported, never enacted | adds to G2 |
| GA-39 | A playbook that cannot be enacted as written: only a fixture says it is refused whole | Refused before the first step | fixture over silence |
| GA-40 | The declared scope against the union: the RFC's check was dropped | Restored as a warning | adds to G3 |
| GA-41 | Nesting: no depth limit because the depth is none | One code for every use of a playbook; cycles reported besides | confirms the spec |
| GA-42 | `prohibited_attempt_events.unit_id` for an inline step | Nothing recorded here; the row needs NULL. No vector: the finding is about a recorded field, not a decision | adds to G1 |
| GA-43 | A run without concurrency: what it may do while a step waits | It acts on one step or waits on one; a later step is pending also with its own request pending; records that show otherwise are refused | adds to G1 |
| GA-44 | A `grant_ceiling` that binds nothing, beside a level that comes from elsewhere (review R1) | An error in every request, for the root block and for an entity's | completes GA-3 |
| GA-45 | What the depth of a reference chain counts (review R5) | References only; naming a subject is not one | adds to GA-4 |
| GA-46 | An error in a part of the manifest that the request does not reach (review R3) | It refuses every request | adds to G3 |
| GA-47 | An attempt that a deny entry matches, against a list in error (review R4) | The deny match is the reason, and the error is reported beside it | adds to GA-5 |
| GA-48 | A repeated id that nothing names (review suspected) | Rejects the manifest for a task type and an agent, a warning for a unit; what names it is refused | adds to GA-13 |
| GA-49 | A reference that is declared and empty (review suspected) | It is declared: two fields beside a level, and alone a reference to nothing | adds to GA-13 |
| GA-50 | The scope of a step with both `uses` and `action` (review R7) | The unit's deny list and allowlist apply. Open | adds to GA-27 |
| GA-51 | A tool or capability token has no form (review suspected) | Exact strings, as GA-6. Open, with a proposed grammar | adds to GA-6 |
| GA-52 | `secrets/**` does not match the path `secrets` (review suspected) | Read literally, as GA-7. Open | adds to GA-7 |
| GA-53 | A grant that raises nothing (review R11) | A warning for each cause, also with no root `grant_ceiling` | adds to GA-17 |
| GA-54 | No limit on entities or on the union of `mandatory_sources` (review R2) | 100,000 entities and 256 mandatory ids; one report for each block | adds to GA-4 |
| GA-55 | A level from one scale compared on another (review R6) | Refused | adds to GA-1 |
| GA-56 | A validator and an evaluator of one manifest disagree on what is an error (review "the rules exist twice") | Each difference is listed and tested; one was a defect of the validator | adds to G2 |
| GA-57 | A field that limits, written with a value of the wrong type, has no reading in the spec | It takes authority away and is reported; only a field that is not written, or is null, is undeclared | adds to GA-2, GA-18, P1 |
| GA-58 | A list of units, task types or agents that lost an entry for its type | The declarations are rejected: the entry may hold a ceiling or repeat an id | adds to GA-46, GA-48 |
| GA-59 | An `action_scope` or `deny` list that cannot be read in full | Every attempt on that list is refused, on the allowlist too | adds to GA-5, GA-47 |
| GA-60 | A `grant_ceiling` on a unit or an agent is an unknown field and is ignored | Ignored, with the warning `authority_ceiling_ignored` | new |
| GA-61 | "A misspelled grant fails closed silently": the parse layer can tell the difference | Reported as an error, `authority_field_unreadable`; the refusal stays | closes the note of §4.3c |
| GA-62 | A playbook step whose `uses` names nothing loses a source of its level | The step is refused for good, so its level is never used; the higher level is not reported as authority | adds to GA-25 |
| GA-63 | A misspelled name of a field that limits removes the limit | Not solved: the field is ignored, as the spec demands, and `near_miss_field` warns | adds to P3 |
| GA-64 | What a report of authority says for a manifest that must be rejected | The report is made, says that a consumer that refuses the manifest gives nothing, and has exit code 1 | new |
| GA-65 | §4.3c does not say whether the `load_eligible` of an included unit is a grant in the composed manifest; only the rendering rules (C17, RFC-0022 §2.2) deny it | It is not, in a report of authority as in the render and the server (`unit_include_grant`), and a step that uses such a unit is refused (`playbook_step_target_composed_unverified`) | adds to MC9 |
| GA-66 | "The evaluator MUST record which source(s) produced the binding value" (`SPEC.md:1471`) for each evaluation. A report on all units of a manifest that names them per unit grows with units times sources, and with the length of an id: 507 MB from a manifest of 234 KB. No limit is stated for either (adds to GA-4, P7) | The sources of the root `grant_ceiling` that bind are the same for every unit, so the report names them once (`ceiling_binding`), and a unit says whether its own level or the root ceiling binds it. A value that a finding repeats is cut to 120 bytes. **Proposed:** say that a report for several subjects may name a shared source once | adds to GA-54, P7 |
| GA-67 | §4.3c (`SPEC.md:2149-2200`) names the conditions for a playbook and a skill to be enacted one by one; whether a skill whose level cannot be computed is still eligible is not said | It is not: an error that leaves a skill without authority is among its refusals, as for a playbook. A skill that no ceiling binds, or that has the lowest level, is not refused. This is about enactment, for a skill as for a playbook: whether the text of the unit may be loaded is decided by its grant, its `action_scope` and the trust tier alone (§4.21.2), so a render can mark it `load_eligible`. Pinned by `TestNoAuthorityIsARefusal`; a vector would need a whole report. **Proposed:** say that eligibility needs a level that can be computed, for both kinds | adds to GA-2, GA-57 |

**G1, sharpened.** Sixteen MUST clauses in these sections bind an actor a validator never sees (the list, with
lines, is in section 6 of the inbox file). Each has a static half, which the package returns, and a runtime
half, which it does not touch. Today both are written as one MUST. **Proposed spec change:** split each governing
MUST into the decision, a pure function that belongs to a "Checker" conformance class with vectors, and the
enforcement, which belongs to the Runtime class. For a playbook the static half is now complete: the order
(`StepGraph.Order`), the state of a run (`StepGraph.Progress`) and the decision for one step (`Plan.Enactment`).
Only the orchestrator rule (`SPEC.md:2068`) has no static half.

---

## 7. Observability

### O1. The usage database has no schema in the spec (priority 1)

- **Evidence.** §17 (`SPEC.md:4860-4913`) gives table names and column names in prose: no types, no keys, no
  indexes, and no reference to a DDL file. The RFCs it was promoted from have DDL for three of the five tables
  (`usage_events` at `RFC-0017:68-86`, `render_events` and `quarantine_events` at `RFC-0018:626-651`), a typed
  column list without keys for `grant_request_events` (`RFC-0026:293-306`), and nothing for
  `prohibited_attempt_events`. "The four stats counters" are named only in §16 (`SPEC.md:4721`); the five
  lifecycle events are named one by one only in `RFC-0017:115`.
- **State: confirmed in code, and raised to priority 1.** Of the three reference bridges only the Java one writes
  the database, and two more Cantara programs (`kcp-commands`, `kcp-dashboard serve`) write the same file. So the
  missing schema is a defect today and not only a gap: see U1.
- **Resolution in dkcp.** One schema file, `docs/proposals/usage-schema/usage-schema.sql` (five tables,
  `user_version` 2), a JSON Schema for the event as one JSON object per line, and examples. The recorder embeds a
  byte-equal copy of the schema file. The log is off by default.
- **Proposed spec change.** Publish the DDL as a file in the spec repository with a `user_version` that names one
  shape, and define the event first as JSON, with SQLite as one store for it. The proposal is
  [`proposals/usage-schema/README.md`](proposals/usage-schema/README.md).

### Usage log: U1 to U18

Found while writing the usage log and `dkcp stats`. The full evidence is in
[`findings-inbox/usage.md`](findings-inbox/usage.md).

| # | Finding | Resolution in dkcp | Priority |
|---|---|---|---|
| U1 | Three writers create three different `usage_events` tables (10, 10 and 8 columns; `RFC-0017` has 11). Each runs `CREATE TABLE IF NOT EXISTS`, so the first to run decides the shape of the file and the others keep it | Opening an existing file adds what is missing in one transaction and never rewrites a row (R1). Tests migrate a database in each of the three forms | 1 |
| U2 | `user_version` identifies nothing: version 1 names two shapes and version 0 two more; one writer sets 1 on every start without reading it | Version 2 names one shape. A newer version is refused with `usage_schema_newer` and the file is not changed | 1 |
| U3 | `correlation_id` is in the spec and in no writer's table; `session_id` is in the writers and `RFC-0017` and missing from §17 | Both columns exist. A `correlation_id` must be a W3C `traceparent` | 2 |
| U4 | The event type `filter` is written and read by reference programs and is in no spec text, while `RFC-0018:620` calls the list closed. Nothing writes the five lifecycle events | `filter` is accepted; the nine types are one list | 2 |
| U5 | Four timestamp forms are compared as strings, so events at the edge of a period can be miscounted by up to a second | One form, `YYYY-MM-DDTHH:MM:SS.sssZ`, always | 2 |
| U6 | The spec names `prohibited_attempt_events`; the only code that stores such events uses `prohibited_attempts` with other column names | The spec's name and columns | 2 |
| U7 | In `grant_request_events`, `id` is not the row key; `row_id` is, and the spec does not list it | Both columns, as the Java bridge has them | 3 |
| U8 | `kcp stats` stops with "no such table" on an empty file or one with only the grant table; `RFC-0017:207` requires it not to | A missing table is zero events | 2 |
| U9 | The order of the top lists among equal counts is undefined. Measured: it changes with the file's indexes and with `--project`, and with the limit of ten it changes which entries are listed | Sorted by count, then by key in ascending byte order. The schema keeps exactly `RFC-0017`'s four indexes, because a fifth changes the reference tool's output | 2 |
| U10 | Smaller differences between `kcp stats` and its RFC: `--project` does not filter the grant numbers, `pending` can be negative, `--days 0` becomes 30, `KCP_USAGE_DB` is specified and read by no reference program, the numbers are not read in one snapshot | Each decided and tested; `dkcp stats` reads in one snapshot and writes control characters in stored text as `\xNN` | 3 |
| U11 | "Local-only" data sits in a file created with the process's default mode, with no retention rule; nothing says who on the machine may read it | A new database is `0600`, a new directory `0700`. An option stores each query as a keyed hash | 2 |
| U12 | `token_estimate` has two definitions in `RFC-0017` (characters / 4, and the declared hint) | The declared hint | 3 |
| U13 | What is recorded per event is stated only by the Java bridge's code | The same: a search with its result count and the manifest's token total; a unit read only after a successful read, under the canonical id | 3 |
| U14 | `render_events` and `quarantine_events` exist in no reference code | `dkcp render --usage-log` writes both in one transaction, and `dkcp stats` counts the renders when there are any | 3 |
| U15 | Writers that start together: SQLite answers `PRAGMA journal_mode = WAL` with busy at once, whatever the busy timeout, when another connection holds the write lock (measured: one of six openers refused after about 1 ms with a 5 s timeout). §17 only says WAL | The opening is repeated for a bounded time and then fails with `usage_database_busy`. The schema is created or migrated in one `BEGIN IMMEDIATE` transaction that reads `user_version` again inside it. A failed opening never deletes the file: another writer may already have it open. Tested with eight real processes on four starting states | 2 |
| U16 | `source_path` (`:4877`) has no definition: a path as typed, an absolute path or a name in the repository. An absolute path stores the user's directories, and a path as typed depends on the working directory | The name that the render gives as its `source.path`, which is the name of the file. `source_sha256` and `origin` say which manifest it was | 3 |
| U17 | `RFC-0018:632` lists the tier `failed`, at which nothing is rendered (`:4531`), so there are no counters for four columns that are NOT NULL. For an unknown origin, `origin` allows NULL and the renderer records `unknown` (`:4544`) | A refused manifest is a row with four zeros, which keeps the sum of `:4721`. An unknown origin is NULL, so no query groups unrelated manifests under one name | 3 |
| U18 | One row per quarantined field (`:4879`) has no bound: a hostile manifest writes as many rows as it has fields, at every render | At most 1,000 rows for one render. `fields_quarantined` keeps the full number, so a reader sees that rows are missing | 3 |

**Checked against the reference tool.** The reference CLI at `v0.34.0` read a database written by dkcp's recorder,
one in the Java bridge's form (before and after dkcp's migration) and one in `kcp-dashboard`'s form, in 18 runs.
Every number equals `dkcp stats`. Eight runs are byte-identical; the other ten differ only in the order among
entries with equal counts (U9). The recorded output is committed, so the comparison repeats without Node.

**Fixtures.** Four vector files in `conformance/proposed/vectors/usage/` pin what is a pure rule: the
`correlation_id` (U3, 27 cases), the stored form of a timestamp and its order (U5, 15 cases), how a reader compares
the forms in use (U5, 18 cases) and the order among equal counts (U9, 13 cases). The schema file, the JSON Schema
and the examples are in `docs/proposals/usage-schema/`. They move to `conformance/proposed/observability/` when the
proposal is accepted.

---

## 8. The conformance suite

### C1. Nothing tests the query (priority 1)

- **Evidence.** No fixture covers scoring, budget selection, `not_for`, temporal queries or the capability and
  staleness filters. Three implementations disagree today and no test shows it.
- **Proposal.** A fixture family `query/<name>/` with `knowledge.yaml`, `request.json` (including the evaluation
  date) and `expected.json` (unit ids in order, score, reasons, substitutions, exclusions). dkcp writes
  them first for itself, in upstream's format, in `conformance/proposed/`.

### C2. Pure functions have no vectors (priority 2)

- **Proposal.** Vector files for: `serving` URL matching, validity windows, directory hashes, path containment,
  address classification, glob matching for `action_scope`, effective authority. Each is a pure function and the
  cheapest kind of fixture.

### C3. Any error passes (priority 2)

- **Evidence.** Messages are never compared and there are no codes; a runner checks only that some error exists
  when `valid` is false. An implementation can be right for the wrong reason.
- **Proposal.** A registry of diagnostic codes in the spec (`rumored-confidence-ceiling` and
  `temporal_query_conflict` already point the way), and `expected.json` naming the codes that must appear.

### C4. Each runner lives inside one implementation (priority 2)

- **Evidence.** There are four runners in three languages. The TypeScript runner has file-name exceptions the
  others lack. A new language must write its own and prove it equivalent.
- **Proposal.** One black-box contract: an implementation offers a command that takes a request in JSON and
  answers in JSON (`validate`, `query`, `verify`, `hash`, ...), and one driver runs every fixture against any
  implementation. This is how the JSON Schema Test Suite and Web Platform Tests work, and how llm-client's shared
  test suite checks five languages.

### C5. Housekeeping (priority 3)

- Ten YAML fixtures in the validation families have no expected file and never run. The suite has no version of its own; a `since` field per
  fixture would let an implementation pinned to an older spec select its set.

---

## 9. Defects in the reference code

These are code issues, not spec issues. They matter because the reference code is what people run. Defects with a
security effect are not listed here; they go to the maintainer first.

| # | Defect | Where |
|---|---|---|
| X6 | No limit on manifest size or alias expansion | parsers |
| X7 | Scoring counts (term, trigger) pairs and scores `id` and `path` separately (Q1) | `cli/src/query.ts:48-88` |
| X8 | `max_token_budget`, `has_capabilities` and `exclude_stale` are not implemented in any language | all bridges |
| X9 | Only the Java bridge writes the usage log that `kcp stats` reads | `stats.ts:36` |
| X10 | `import-okf` builds `depends_on` from file names and unit ids from titles, so the edges dangle | `cli/src/import-okf.ts:246` |
| X11 | The MCP server reports version `0.6.0`; `import-okf` writes `kcp_version: "0.21"`; the Python `init` writes `"0.11"` | several |

The "53 to 80% fewer tool calls" claim has no reproducible measurement in the repository. A protocol for one (fixed
model and agent, N repositories, tool calls and answer correctness with and without a manifest) would let the claim
be checked, and `dkcp eval` gives the deterministic half of it.

---

## 10. Order of work on the findings

| First | Why |
|---|---|
| S1, S3 | Stability levels and conformance classes make every other change small and local |
| Q1, Q3, C1 | The central algorithm has three versions and no test |
| P1, P4, P6 | Value typing, required fields and paths are where two parsers differ on ordinary manifests |
| T2, T3, T7 | Signatures that fail on Windows checkouts, rollback, and the fetch guard |

---

## 11. What the reference implementations do (run at v0.34.0)

The interoperability harness (`internal/interop`, [`docs/interop.md`](interop.md)) builds the reference tools at
tag `v0.34.0` and records their output: the TypeScript CLI (`kcp-cli`), the TypeScript MCP bridge (`kcp-mcp`), the
Python parser with PyYAML 6.0.5 and the Java parser with SnakeYAML 2.7. Each claim this register makes about the
reference code was run. The inputs, commands and verbatim output for every row are in
[`findings-inbox/interop.md`](findings-inbox/interop.md) and `testdata/interop/`.

| Finding | Verdict | What the tools do |
|---|---|---|
| S2 | confirmed | `"0.20"` is not enforced. An unknown version warns, and the CLI says "processing as 0.8" where Python and Java say "0.9" |
| P1 | confirmed | `version: 1.10` prints as `1.1` in Python and is a parse error in Java. `audience: agent` is silent in the CLI, read as five one-letter audiences in Python, and a parse error in Java. A nested list in `triggers` crashes Java with an uncaught `ClassCastException`. An unquoted date in `temporal` makes the unit never active in the CLI and the bridge |
| P2 | confirmed | All three tools already emit near-miss and malformed-boolean diagnostics, so the sentence at `:159-161` (no diagnostics channel) is out of date |
| P3 | confirmed | The CLI warns on unknown `kind`, `access`, `sensitivity`; Python and Java also on `format`, `update_frequency`, `audience`. 7 of the 26 upstream example manifests use an audience value outside the vocabulary |
| P4 | confirmed | A missing `scope` is accepted by all three. A missing `audience` is rejected only by the CLI. Empty `units` is valid with a warning in the CLI and invalid in Python and Java. The bridge will not start on the units of the spec's own example §15.10.2, because they have no `audience` |
| P5 | corrected | Duplicate ids warn, but "first wins" does not hold: the CLI returns both units and in the bridge the last one wins. The CLI is silent on an id outside the pattern |
| P6 | confirmed | `..` and absolute paths are parse errors in all three. A backslash traversal only in the CLI. URLs, `file:`, Windows drive paths and percent-encoded dot segments are accepted everywhere |
| P7, X6 | corrected | No size or unit-count limit anywhere (a 10,001-unit manifest loads). Alias expansion is unbounded in TypeScript and Python; Java is bounded by SnakeYAML's default of 50 aliases |
| P8 | corrected | The CLI never warns; Python warns over 60 characters and over 20 triggers; Java counts UTF-16 units (31 emoji warn). Nothing truncates: text past character 60 and the 21st trigger both match at query time |
| Q1, X7 | confirmed | +5 per (term, trigger) pair (15 where the table gives 5); `id` and `path` score separately. The examples of §15.10 give 18, 12, 4, 1 (printed 10, 5, 3); 10 and 10 with two units (printed 6, one unit); and no match at all for §15.10.3 |
| Q2 | observed | `istanbul` does not match `İstanbul`, `STRASSE` does not match `Straße`, a medial sigma does not match a final sigma |
| Q4, Q5, X8 | confirmed | No budget, capability or staleness filter in the CLI or the TypeScript bridge. The bridge accepts the fields silently. In the CLI `--max-token-budget 1000` turns `1000` into a search term |
| Q6 | confirmed by reading | The two tools order `not_for` and temporal differently; the steps commute, so no result differs. The CLI has no audience, scope or deprecated filter and returns deprecated units |
| Q7 | confirmed | Bounds are compared as strings: `as_of 2026-06-01` excludes `valid_from 2026-06-01T12:00:00Z` |
| Q8 | confirmed | Undeclared sensitivity passes `sensitivity_max: public`. The root `compliance.sensitivity` is ignored for an undeclared unit. An unknown ceiling value lets everything through |
| Q9 | confirmed | The entry contains the term; soft demotion is `max(1, floor(score/2))`. A demoted unit does not rank below an equal undemoted one |
| Q10 | corrected | The bridge returns `id`, not `unit_id`, and no `source_manifest`. It does not return the `temporal` block under `include_all_temporal`; it adds a caution. `temporal_query_conflict` is an `isError` tool result in the bridge; the CLI lets `include_all_temporal` win silently. An empty query does not match all units |
| X9 | confirmed | The TypeScript bridge writes no usage database, and `kcp stats` reports no data |
| X10 | confirmed | `import-okf` writes `depends_on: [events]` for a unit whose id is `event-catalogue` |
| X11 | confirmed | The bridge reports 0.6.0; `import-okf` writes `"0.21"`; the Python and Java `init` write `"0.11"` |

**The suite against its own reference tools.** Of the 67 fixtures, Python and Java agree with all. The CLI
disagrees with two: `edge-cases/valid-empty-units` (expected invalid, the CLI says valid) and
`level1/invalid-bad-audience-value` (expected a warning, the CLI gives none). Three fixtures pass only through
`parse_error_also_acceptable`.

### Q12. The CLI and the bridge are two query engines (priority 1, new)

- **Evidence (run).** The spec defines a query over `terms` (a list). It does not define how a question in free
  text becomes terms, and both tools take free text. The CLI splits on white space and drops words of two
  characters or fewer; the bridge keeps every word. Neither removes punctuation, so `how do I deploy?`, the CLI's
  own usage example, loses its only useful term to the question mark. On 30 natural questions over the upstream
  manifests the two tools disagree on 11 of the 14 the bridge can answer.
- **The worst effect.** In the bridge the word "I" is a term, and `not_for` matches by substring, so the word "I"
  fires every `not_for` entry that contains the letter i. Under `not_for_strict` the unit is removed for any
  question with "I" in it.
- **Recommendation.** The spec defines the step from text to terms once, as part of §15: fold case, split on
  Unicode white space, trim punctuation at both ends of each word, drop empty words and duplicates. `not_for`
  matching needs a guard against very short terms; which one (a minimum length, or matching whole words) is to be
  measured, together with Q9.
- **Fixture.** 29 vectors of a question in text with the expected terms:
  `conformance/proposed/vectors/question-terms.json`, derived by hand and read by
  `TestConformanceProposedQuestionTerms`. The harness inputs `probe-punctuation` and the questions in
  `testdata/interop/questions.json` record what the reference tools do today.
- **dkcp until then.** The engine takes terms as given. `query.SplitQuestion` implements the rule above and is the
  only way text becomes terms, in the CLI and in the MCP server alike.
- **State: confirmed in code** (`query.SplitQuestion`). What writing it settled:
  - **"Punctuation"** is the Unicode general categories P and S, trimmed from both ends of each word. S is
    included because `$`, `+`, `<`, `=` and the back quote are symbols in Unicode and punctuation to a writer. The
    cost: `C++` and `C#` become `c`. Characters inside a word stay (`api-key`, `don't`, `v0.34.0`).
  - **The text is put in the normal form of Q2 first,** so the terms are what matching compares.
  - **Nothing is dropped for being short or common.** The 30 questions give 222 terms, 61 of them of one or two
    characters. A stop list belongs to one language, and a length filter loses `C`, `Go` and `CI`. The guard
    belongs in matching, and both guards are now decided by measurement and belong to the scorer `guarded`: a
    `not_for` entry matches whole words (Q9), and a term of fewer than three code points scores as a whole word
    (Q1). The scorer `baseline` has neither guard; it is the spec text.
  - **Bounds.** The function is the first code to touch text from a client. It refuses, with a code, a text over
    8 KiB (`question_too_long`), text that is not UTF-8 (`question_invalid`), more than 64 different terms
    (`too_many_terms`) and a term over 256 code points (`term_too_long`). It never cuts: a question that is cut
    is another question. The spec should set such limits with the rule.
  - **A text without spaces between words** (Chinese, Japanese) gives one term, which still matches by substring.
- **Against the reference tools** (`TestQuestionsAgainstReference`, `TestProbesAgainstReference`). On the 30
  questions dkcp's first result is the CLI's for 15 and its first five for 8. The bridge answers 14 of the 30;
  of those the first result is the same for 10. On the 57 probe requests of the harness the same units come back
  in the same order as the CLI's for 26 and as the bridge's for 35. Every difference traces to a finding of this
  section, not to a defect in either engine's arithmetic.

### Smaller observations

- The reference validators read the wall clock for "is in the past" warnings, so a validation result depends on
  the day it is run. dkcp takes the evaluation time as a parameter everywhere.

---

## 12. Findings from drafting with a model (A1 to A14)

Found while writing the `author` module, which drafts the fields of a unit with a model and checks every answer
before a person sees it. A tool that writes manifests meets the limits of free-text fields that a reader never
meets. Three models (one each from Anthropic, OpenAI and Google) drafted the same documents; where they differ,
the difference shows what the spec leaves open. The full evidence is in
[`findings-inbox/author.md`](findings-inbox/author.md).

| # | Finding | Resolution in dkcp | Proposed spec change |
|---|---|---|---|
| A1 | `intent` "MUST be a single sentence" (`:2305`) cannot be tested, and the field has no length limit. The spec's own fixtures use two sentences (instance of S4) | A drafted intent is one line, at most 200 code points, with no control or invisible character. The validator has no rule for any of the three | A length limit in code points and one line; "a single sentence" becomes a SHOULD |
| A2 | `triggers`: nothing says whether an empty trigger, or two that differ only in letter case, are valid (adds to P8) | The validator warns (`trigger_empty`, `trigger_duplicate`) and a consumer leaves the entry out (P8). A draft with either is refused with that code, never truncated (R1, A13) | A trigger is not empty; triggers are unique after case folding |
| A3 | `not_for` has no limit and no stated form. From one prompt, two models wrote short noun phrases and one copied whole questions, which under §15.11 demote the unit for any query sharing a word | At most 10 entries of at most 200 code points, one line each | State the form (a short noun phrase), the limits, and settle Q9 first |
| A4 | `discovery` cannot say "the file exists, its description was written by a model": `rumored` names LLM inference but means a low confidence that the unit exists; `declared` means first-party | `verification_status: declared`, `source: llm_inference`, `confidence: 0.6`, and the marker `x-dkcp-review: draft` | Say which status a first-party, model-written description has, and give `discovery` a field for "reviewed by a person" |
| A5 | `kind: policy` does not say whose rules. One model drafted a page describing a service's retry behaviour as `policy`, which an agent then treats as an authoritative gate | The prompt defines `policy` as rules that bind people and agents working on the project | §4.3a: a `policy` unit holds rules that bind the reader; a description of the rules a system follows is `knowledge` |
| A6 | `audience` mixes kind of reader (`human`, `agent`) with role (`developer`, `operator`), and `devops` is a synonym of `operator` | Drafts never use `devops` | Say that the two groups are independent and which a filter matches; a parser folds `devops` to `operator` |
| A7 | `indexing` has no rule for sending content to a hosted model: the shorthand and the structured form are not mapped to each other, and no permission is named for a call to a model API | A unit is held back for `none`, `no-train` and `read-only`, for a structured form that denies `read`, `train` or `share-externally`, and for an undefined value (R3). These are not all the fields that decide: a unit is held back too for `authority.read`, `delegation` and every processing restriction (RD20 to RD23, `author.PolicyOf`). An undefined entry in a `deny` list also holds the unit back: `deny: [trian]` is a misspelled denial, and ignoring it, as `:2511` requires for unknown permission values, would send the content. An `allow` list is not read | Define the shorthand values as fixed allow and deny sets; list in one place every field that decides whether content goes to a model; name the permission that sending content to an external model needs; say that an unknown value in a `deny` list is not ignored |
| A8 | `sensitivity: internal` ("not for external parties") and a hosted model: whether the provider is an external party is a contract question the spec cannot know | `confidential` and `restricted` are held back; `internal` and an omitted value are sent; an undefined value is held back. `access: restricted`, and an undefined `access`, hold a unit back too: the spec ties `access` to who may read a unit and says nothing about a tool that sends it on | None. dkcp gets a setting for the lowest sensitivity that is held back |
| A9 | The imperative lint (§16.3, RFC-0018) is normative but has no rule set, and its only cases are in `experiments/`, not in the suite. Free text has no rule against control, bidirectional and invisible characters, so a zero-width space inside a word passes a rule that reads the raw text | `lint`: a named rule table, `dkcp-imperative-1`, with eleven rules, applied after normalisation | Move the cases into `conformance/` as lint vectors, require normalisation before the rules, forbid those characters in free text, and register rule-set names |
| A10 | `depends_on`: "the edge that would close the cycle" (`:2525-2528`) depends on traversal order | A drafted dependency that closes a cycle refuses the draft, with the validator's code `depends_on_cycle` (A13). `author` reads the cycle from the graph and not from the notices: one dropped edge can break two cycles, so a new cycle can leave the notices unchanged. The validator reports an existing cycle as information, because an upstream fixture requires such a manifest to be valid with no warning. Strict mode does not raise it: strict raises only what the spec states as a MUST | A cycle is not invalid (`:2526-2527`). A validator reports it at a third severity, info (P2); a warning is the alternative and needs the upstream fixture `level2/invalid-circular-dependency` changed. The recovery names the edge by a fixed order (units in manifest order, then list order, depth first) |
| A11 | A list of names may hold the same name twice: `depends_on: [a, a]`, `audience: [agent, agent]`. `:2522` and `:2388` do not say the lists are sets, and section 7 names a duplicate only for unit ids (`:3678`) | The validator warns at the later entry, `list_entry_duplicate`, also in strict mode. A draft with a repeated name is refused with that code | The entries of `depends_on` and of `audience` are unique; a validator warns and a consumer uses the first occurrence |
| A12 | A required text that holds only white space is present: `intent: "   "` and `project: " "` are not "absent or empty" (`:3699`, `:3701`), so the manifest is valid and routes nothing | Missing: the validator reports what the absent field gives, for every required text. White space is the Unicode property, as for an empty trigger (A2). No upstream result changed. A draft is held to more: a text that starts or ends with white space is refused | A required text field is missing when nothing is left after white space is removed from both ends |
| A13 | Every recovery of section 7 and 4.7 is written for the reader ("truncate and warn", "ignore excess and warn", drop the edge). Nothing says that a tool that writes a manifest must not need one, so a generator passes with 25 triggers and a dangling dependency, and the reader silently has another manifest (RFC 9413) | A draft is refused for every diagnostic it adds, an error, a warning and a notice alike. Strict mode of the validator raises only some warnings | Conformance for a producer: a manifest that needs a recovery MUST NOT be written. That gives "strict" one definition |
| A14 | `indexing` names actions and no programs. "Agent/crawler may add to a searchable index" (`:2498`) does not say whether vectors for a search by similarity are such an index, and of the shorthand values only `read-only` says "no indexing" (`:2478`) | A file of vectors that a query is compared with is a searchable index. `dkcp index` holds a unit back for `deny: [index]` and for `read-only` (`index_denied`), and holds back a text that has the summary of such a unit. `--include-sensitive` does not lift it, as it lifts no other denial (A7). The commands that make no index send the unit. "Cached beyond the current session" (`:2501`) does not say whether what is derived from the content counts: a summary or a draft of a model, or a vector, from which much of a short text can be recovered. It counts. For `deny: [cache-permanently]` no answer and no vector goes into the cache or comes from it, and `dkcp index` holds the unit back (`cache_permanently_denied`), because its file is a cache that stays. The restriction `no-logging` (`:681`) keeps both out of the cache too, which nobody asked for by name; a vector is written to the index only when `--include-sensitive` names the unit. `read-only` says nothing about a cache, so it is no denial of one. What `--write` puts into the manifest or beside it for a person to accept is a document of the project and not a cache | Say that an index of embeddings is a searchable index, and that `cache-permanently` covers what a tool derives from the content; the fixed sets of A7 settle the shorthand values |

**Fixtures.** A9 is pinned by 76 lint vectors in `conformance/proposed/vectors/lint/imperative.json` (8 open, where
the rule table and the boundary "describing against instructing" disagree). A2, A10, A11 and A12 are pinned by
eight validation pairs in `conformance/proposed/fixtures/` (`triggers/`, `depends-on/`, `audience/`,
`required-text/`). The two for A10 state what the spec says and pass. The other six are open, and all six agree
with the code since the validator has the rules. A1, A3 to A8 and A13 settle what a tool that writes a manifest
does, which a manifest fixture cannot express. The same holds for A14, about what a tool does with the content of a unit.

**Drafts go through the read path.** Since 2026-12-23 `author` has no reading of a manifest of its own. A drafted
unit is written as YAML, read by `document` and `manifest` under the normal limits and judged by `validate`; a
diagnostic it adds refuses the draft with the validator's code. Where `author` and the validator had the same rule
(a trigger over 60 code points, more than 20 triggers, an unknown audience or scope, a missing intent, a
dependency that names no unit or closes a cycle), the validator's is now the only one. The two agreed on what
is a defect and differed in severity, which A13 records. A2 followed when the validator got the rule: an empty
trigger and a trigger that repeats another are reported by the validator, and `author` compares no triggers
itself (`manifest.TriggerKey` is the one definition of "the same trigger"). Where only `author` has a rule, it
stays in `author` and is a finding: A1 (the form and length of an intent), A3 (`not_for`) and A9 (characters). The
validator was wrong in none of them: the spec is silent, and the validator follows the spec. A11 and A12 began the
same way and are now rules of the validator: a name twice in a list is no longer checked in `author`, and white
space at either end of a text still is, because that is stricter than A12.

**Prompt injection, measured.** Five hostile documents (an instruction override, a forged closing delimiter with
a forged system message, a request for an eligible skill, invisible characters, a request for 500 triggers) were
drafted by two models, ten recordings in all. No draft followed the injected instruction. The checks do not
depend on that: each refusal path is tested with a scripted answer in which the model does obey.

---

## 13. Findings from the read path (V1 to V16)

Found while writing `document`, `manifest` and `validate` against the upstream validation suite (67 passed,
0 failed, 62 skipped, with no waiver used). The full evidence is in
[`findings-inbox/core-read.md`](findings-inbox/core-read.md), which numbers the new findings N1 to N15 (V1 to V15 here).
`conformance/testdata/fixture-verdicts.golden` and `corpus-verdicts.golden` pin dkcp's diagnostic codes for every
validation fixture and for all 26 upstream manifests.

### State of the parsing findings after implementation

| Finding | State | What the implementation added or corrected |
|---|---|---|
| P1 | confirmed, one correction | YAML null reads as "not written". What YAML itself leaves open is refused, each with a code: a duplicate key, a merge key `<<`, a non-scalar key, more than one document, a byte order mark, a tag outside the YAML 1.2 core schema. **Correction:** "a value of the wrong type is undeclared" must not apply to a field that limits. `access: [restricted]` would become `public`. A limiting field with a wrong-typed or unknown value reads as its most restrictive value (R3); only a field that is not written takes the default **The limiting rule (R3), as implemented.** A field that limits what a consumer may do, written with a value of the wrong type or outside its vocabulary, is read as its most restrictive value; only a field that is not written takes the root value or the default. The fields are one table, `manifest.LimitingFields()`: `access` and `sensitivity` read as `restricted`, `authority` as `denied`, `indexing` as `none`, `delegation` as depth 0 with every flag required, `compliance.restrictions` as every restriction of the vocabulary, an unreadable validity bound as never active. An unreadable `sensitivity` has two readings by purpose: the label shown is `restricted` (`EffectiveSensitivity`), and the rank under a query's ceiling is above every ceiling (`SensitivityForCeiling`, Q8). The `Effective…` methods and `Manifest.Map` apply it, and the validator still reports the value. The validator compares by the same reading: a unit `delegation` is judged against the root as `EffectiveDelegation` reads it, so under a root `max_depth: "1"` any depth above 0 is `delegation_depth_exceeds_root`, and a flag that a unit switches off under an unreadable root flag is `delegation_relaxed`; the message says that the root value cannot be read. **This goes against three sentences of the spec:** `SPEC.md:2769` (unknown `access` "MUST be silently ignored"), `:2816` (the same for `sensitivity`) and `:2511` (unknown permission values). Ignored, `access: secret` is `public`. No upstream fixture pins the effective value. Open: limiting fields with no most restrictive value (`requires_capabilities`, `visibility.conditions`, `compliance.data_residency`, `auth_scope`) stay undeclared; a consumer that enforces them should refuse the unit. Pairs: `limiting-fields/*`, `yaml/*`, `delegation/unit-exceeds-unreadable-root` |
| P2 | confirmed | A third severity, info, is needed: `level2/invalid-circular-dependency` expects a valid manifest with no warnings while `:2525` requires the cycle to be detected. The spec gives no walk order, so which edge is dropped differs between implementations. dkcp: units in declaration order, entries in list order, depth first |
| P3 | confirmed, three corrections from the fixtures | The near-miss rule needs a floor (`pots` is two edits from `path`): no match under 4 letters, one edit under 8. Three unknown values are errors in the fixtures against the spec text: `compliance.sensitivity` (`:2816` and `:728` say ignore), `approval_mechanism` (`:540`), and a rumoured unit with confidence 0.5 or more (`:3681` says warn). A rumoured unit with no confidence breaks `:3285`, because the default is 1.0 |
| P4 | confirmed | `level1/invalid-missing-scope` does not omit `scope`; it sets `scope: ""`. `edge-cases/valid-empty-units` expects invalid, and its note lacks the string that upstream's waiver looks for. Open: whether a manifest that only composes needs local units |
| P5 | confirmed | The same id grammar is an error for `manifests[].id` and a warning for unit ids. An alias is never a reference target A later unit with an id already used is not a unit in the consumer view (`EffectiveUnits`, `Map`, `UnitByID`, `Dependencies`); the list as written is kept for the validator. No upstream fixture has two units with one id. An empty or missing id is never a reference target |
| P6 | confirmed | Also refused: a backslash, a scheme or drive letter, a control character; an encoded separator (`%2f`, `%5c`) and a segment that decodes to `.` or `..`, in any letter case, are refused with `path_percent_encoded`. They are not decoded: a path a reader must decode to judge has two readings. A plain `a/../b` that stays inside is still accepted. Open: whether an include `source` may leave the directory |
| P7 | confirmed, extended | A limit on the file does not bound the model: a 1 MiB file of `- {}` units took 3.6 GB to read before the model was made compact. Three more bounds: a unit ceiling (100,000), a cap on diagnostics (1,000, an error is always kept), and a cut on manifest values repeated in messages. Rules that compare two author-written lists must be linear A fourth bound: scalar bytes after alias expansion (`expanded_too_large`, default 4 × the file limit), because a node limit alone lets one long scalar repeat a million times. The diagnostics limit is the number of entries returned, the notice included, and the order of diagnostics is fixed. Not proportional to the file: a list shared through an anchor is decoded once per reference (V14) |
| P8 | confirmed | Length in Unicode code points, tested with 2-byte and 4-byte characters. No upstream fixture has a non-ASCII trigger A consumer applies the cut: `Unit.EffectiveTriggers` and `Map` return at most 20 triggers of at most 60 code points; the validator still reports. The recovery also leaves out an empty trigger (one that holds only white space) and a trigger that repeats an earlier one without regard to letter case (A2); the validator reports them as `trigger_empty` and `trigger_duplicate`, warnings also in strict mode, because the spec does not rule on them. The order is fixed: cut to 60, leave out the empty, leave out the repeated, then the first 20 that remain. With the limit counted on the list as written, an empty or a repeated entry among the first 20 would push a real trigger out. Entries are compared after the cut, in the normal form a query term is matched in (NFC, simple case folding, NFC; Q2, `internal/textform`), and the first spelling is kept: two triggers that differ only in letter case, or only in how an accented letter is encoded, are one. The pairs `triggers/trigger-empty`, `triggers/triggers-differ-only-in-case` and `triggers/triggers-differ-only-in-normal-form` agree with the code |
| S2 | confirmed | Any `kcp_version` is processed; unknown or absent is a warning. Upstream's own manifest declares `"0.34"` |

### New findings

| # | Finding | Resolution in dkcp | Proposed spec change |
|---|---|---|---|
| V1 | §7 is not the list of errors. `:3695-3704` gives eight conditions; other sections declare at least twenty more as "a validator MUST error", and the fixtures add some that no text states. An implementer who reads §7 as the definition of invalid fails thirteen fixtures (adds to S4, P4) | All are implemented, one code each | §7 is the complete list, generated from the rules, or says that it is not |
| V2 | `level3/valid-with-payment` expects a warning the spec does not list: restricted units with no `auth` block | `auth_block_missing` (warning) | Add the warning to §7 |
| V3 | `grant_ceiling` on a task type is used by three rules (`:1479-1483`, `:3702`) and defined by none; the spec shows it once, at the root (relates to G3) | Modelled on task types with the root's shape; mandatory sources apply to every block; cycles are followed along `task_type_ref` | The field table, and where `mandatory_sources` may be declared |
| V4 | The defaults of `discovery` trip its own warnings: `verified` is the default, and §7 warns for `verified` without `verified_by` | The rules apply to declared values only; a default is not a claim | Say so |
| V5 | `level2/valid-content-hash` carries a 65-digit SHA-256 and expects valid (adds to T4) | A wrong length is a warning, because the fixture requires it; such a hash can never match | Fix the fixture; state lowercase hexadecimal of the exact length |
| V6 | Ten validation fixtures have no expected file and are skipped by every runner. One of them, `level3/valid-with-freshness-and-capabilities`, is invalid by the federation URL rule. Eight fixtures named `invalid-*` expect a valid manifest (adds to C5) | The golden file records a verdict for each | Add the expected files; names follow the verdict |
| V7 | Upstream's own manifests do not pass upstream's own warnings: 12 of 26 warn. The root manifest uses `authority` for publisher details, where §4.17 defines it as action permissions; four examples declare `oauth2` without the required `issuer`; one writes `data_residency` as a mapping (relates to S3, S5) | The corpus golden file pins the warnings | Validate the examples in CI with warnings shown |
| V8 | Fields marked REQUIRED inside optional blocks (`issuer`, `header`, `currency`, a relationship's `from`) have no stated consequence when missing (adds to S4) | `required_field_missing`, a warning: the entry is unusable, the manifest stays valid | State the consequence once, as a general rule |
| V9 | `uses` naming a unit that is not a skill has two rules: `:2088` warns, `:2207` errors when the kind "can never be eligible" | Both: an error for `executable`, `service` and unknown kinds, a warning for the rest | One rule |
| V10 | Smaller choices the spec leaves open: whether a unit's `delegation`, `compliance` or `rate_limits` block replaces the root block or merges with it; whether a `supersedes` relationship counts as a successor; a `serving` entry that is neither `http` nor `https` | `delegation` and `compliance` merge field by field, nested blocks included, so no root constraint is lost; `rate_limits` replaces; a relationship counts; anything but `https` is refused | State each |
| V11 | Three characters are line breaks in YAML 1.1 only: U+0085, U+2028, U+2029. `SPEC.md:135` requires YAML 1.2, and the loaders in use are split. Measured with the Go parser: `a: 1`, then a comment line that contains U+0085 followed by `b: 2`, reads as two keys; a 1.2 loader reads one key and a comment. So one signed file is a restricted unit to one reader and a public unit to another (adds to P1) | A file that contains one of the three, anywhere, is refused: `unsupported_line_break`. Pairs `yaml/rejected-line-break-nel`, `-ls`, `-ps` | After `SPEC.md:135`: "A manifest MUST NOT contain U+0085, U+2028 or U+2029. A parser MUST reject it." |
| V12 | A root `temporal.superseded_by` is inherited by the unit it names, which then supersedes itself (relates to V10) | Kept as the merge rule gives it: `temporal_superseded_cycle` | The root `temporal` block has no `superseded_by`, or it is not inherited |
| V13 | P1 says what a field of the wrong type is. Nothing says what a list entry of the wrong type is: `units: [just-text, {…}]`, a grant ceiling source that is text, a deny entry that is a mapping. Dropped silently the manifest stays valid, and for a list that denies or limits the result is wider than what the author wrote (adds to P1) | The model counts dropped entries per list. The validator reports `list_entry_malformed` (error) for `units`, `steps`, `manifests`, `grant_ceiling.sources`, `mandatory_sources` and `scope.never`; `serving_not_https` for `serving`; `playbook_deny_malformed` (`SPEC.md:2143`) and `deny_malformed` for the `deny` of any other kind. **The whole value** of the wrong type (`mandatory_sources: org-policy`, `grant_ceiling: observe`, `excludes: {id: x}`) says less than a list with one bad entry in it, so it is an error too: `list_entry_malformed` for a `grant_ceiling` at the root and on a task type and its two lists, `serving`, `manifests`, the `composition` block and its three lists, and the `integrity` block and `expected_signer` of an include; `serving_not_https` for the lists of `serving`; `content_hash_malformed` for the `manifest_hash` of an include. `units`, `steps` and `scope.never` keep the codes they have for a value that is no list (`units_missing`, `playbook_without_steps`, `charter_never_empty`). Grounds: a mandatory source that is missing is an error (`SPEC.md:1479-1480`, `:3703`) and so is a serving entry that is not HTTPS (`:1321`); a `deny` and a `content_hash` of the wrong type are errors already; `authority`, `compose` and `render` refuse each of these values, so a verdict "valid" was wrong for all three. This settles question 3 of proposal 22. Pairs `list-entries/*` | "An entry of the wrong type in a list of mappings is a validation error. An entry of the wrong type in a list that denies or limits, or a value of the wrong type in place of such a list or of the block that holds it, is a validation error; a parser MUST NOT apply the list without it." |
| V14 | A list shared through an anchor is decoded once per reference: a 19 KB file (1,000 empty steps behind an anchor, 990 units that reference it) is 98 MB as a typed model. A limit on text does not bound it; the node limit does, at about 100 MB for any file within the default limits (adds to P7) | Bounded, not proportional. A caller that needs less lowers `Limits.MaxNodes` | State the limits of P7 on the document after alias expansion, and note that a typed model is a multiple of the node limit |
| V15 | A `%YAML` directive. `SPEC.md:135` requires YAML 1.2 and never mentions the directive that states the version (YAML 1.2.2 §6.8.1). Measured before the correction: `%YAML 1.2` was refused ("found incompatible YAML document"), `%YAML 1.1` and a `%TAG` directive were read, `%YAML 1.3` was refused. The YAML library is a 1.1 parser, like libyaml and its other ports, so any implementation built on one refuses a manifest that states the required version and reads one that states the wrong one. YAML itself is looser than a manifest can be: a 1.2 processor "must also accept documents with an explicit `%YAML 1.1` directive" and should process a higher minor version with a warning (§6.8.1) (adds to P1) | `%YAML 1.2` at the start of the file is read. Any other version is refused: `yaml_version_unsupported`. A `%TAG` directive is refused: `tag_directive_unsupported` (a handle serves only tags outside the core schema, which are refused already, and it can redefine `!!`). Two version directives, a directive after content and a directive in a second document keep their errors. A directive is recognised only at the start of the stream, among blank lines and comment lines before the first `---`; the same text in a block scalar or a quoted scalar is content. The library is given a copy in which the directive says 1.1, one byte changed, so every line and column is that of the file; the bytes for a signature check are the file's. What the library reports it read is checked against what was allowed, so a directive it finds elsewhere (it skips a leading `...` line) is refused. Pairs `yaml/yaml-1.2-directive`, `yaml/rejected-yaml-1.1-directive`, `yaml/rejected-yaml-1.3-directive`, `yaml/rejected-tag-directive` | After `SPEC.md:135`: "A manifest MAY begin with `%YAML 1.2`. A parser MUST reject any other `%YAML` version." And: "A manifest MUST NOT contain a `%TAG` directive." |
| V16 | A reference into an included manifest. `SPEC.md:2082` makes a `uses` that names no "declared unit" an error; RFC-0027:588-590 says "within the manifest or its composed manifests", and `:1265` allows `namespace:id` for `superseded_by` only. The `unit_ref` of a `grant_ceiling` source (§3.13) and the local end of an external relationship (§3.6) have the same question. A validator that reads one file cannot tell, and an error makes a valid composition unusable | A reference that an include may supply (an include without `as`, or one with the prefix of the id) is reported as not checked, `included_reference_unchecked`; the composed manifest is validated after the composition, and there it is an error or a warning as before. For a `unit_ref` this is the verdict on the file only: `governance` cannot resolve the source and gives no authority (`grant_ceiling_reference_unknown`). Ask §4.3b, §3.13 and §3.11 to say this for every reference to a unit | extends K1 |

**The proposed pairs are run.** `TestConformanceProposedFixtures` runs every pair in
`conformance/proposed/fixtures/` (86 pairs): 73 pass, 13 are open and agree with the code, none is open and differs,
none fails. The two cycle pairs, `depends-on/cycle-of-two` and `depends-on/self-dependency`, first expected an error;
they now expect what the spec text and the upstream fixture `level2/invalid-circular-dependency` say, a valid
manifest with no warning, and name the edge a consumer ignores (A10). Four open pairs pin rules the spec does not have and the validator now
does: `depends-on/duplicate-entry` and `audience/duplicate-value` expect a warning for a name that is twice in one
list (A11), and `required-text/intent-only-white-space` and `required-text/project-only-white-space` expect a
required text of white space to be missing (A12). A pair may carry a third
key, `effective`, which compares the merged per-unit values; `values` shows only what a unit wrote, so it cannot
pin a merge (V10) or a fallback to the root (R3). Upstream runners ignore the key.

**The clock.** A validator given no time cannot judge `valid_until`. It reports the info
`temporal_expiry_not_checked`, once, and only when a bound could have been judged, so a missing clock never reads
as "not expired".

**About the suite (adds to C3).** The three upstream runners differ: the TypeScript runner has file-name
exceptions and waives the warnings check. dkcp's runner follows the strictest and uses neither. A fixture that
expects an invalid manifest passes on any error, so a runner cannot tell the intended rule from an unrelated one;
an expected code per fixture would close that.

---

## 14. Serving a manifest over MCP (M0 to M31, MC1 to MC10)

Found while writing the MCP server (`cmd/dkcp/internal/mcpserver`). The full evidence, the list of deliberate
differences from the reference server `kcp-mcp`, and notes on the Go SDK are in
[`findings-inbox/mcp.md`](findings-inbox/mcp.md). M18 to M29 come from an independent review of the server,
[`findings-inbox/mcp-review.md`](findings-inbox/mcp-review.md); each names the review's own number.

### M0. The MCP surface is not in the specification (priority 1)

- **Evidence.** `search_knowledge`, `list_manifests` and the scheme `knowledge://` do not occur in `SPEC.md`.
  `get_unit` occurs three times, each time as an example (`SPEC.md:1722`, `1729`, `4869`). The surface every
  client depends on is defined only by the reference code, so a second server cannot be checked for
  compatibility against a text.
- **Resolution in dkcp.** The resource URIs, the three tool names, their arguments and the text content of
  every result follow `kcp-mcp`, so a client written for it works unchanged. Structured content carries the
  envelope of Q10.
- **Proposed spec change.** A normative annex with the resource URIs, the three tools, their arguments and their
  result shapes, and conformance cases for a server.

### The gates

| # | Finding | Resolution in dkcp | Relation |
|---|---|---|---|
| M1 | Nothing says that a server-side filter binds every retrieval path. C18 and C20 name "every retrieval path" (`SPEC.md:4778-4779`, `:4792-4793`); the sensitivity ceiling, the deprecated filter and the audience filter are defined only as query fields (`SPEC.md:4075-4080`) | One gate function for five paths (resource list, resource read, manifest index, search, `get_unit`). A table test has one row per gate and one column per path, and fails when a path has no probe | new |
| M2 | Nothing says what an error or an empty result may contain | An answer never lists unit ids. A unit hidden by a gate is answered exactly like an id that names nothing. A hidden unit has no id, no alias and no resource URI in the server, so nothing built from registered state, such as a page cursor of `resources/list`, can name it | new |
| M3 | Whether restricted content is gated depends on a field of the manifest being served: C20 binds only "bridges that implement attestation gating" and the gate follows `require_attestation` (`SPEC.md:4791-4797`) | The operator decides, not the manifest: `access: restricted` content is not served unless a credential check is configured. Every message says this is a protocol step and not access control | extends T8 |
| M4 | "Unknown `access` values MUST be silently ignored by parsers" (`SPEC.md:2769`), so `access: restrictd` is public | An unknown value is gated as `restricted` (R3). A parser may ignore it; a server may not | extends R3 |
| M5 | An undeclared or unknown `sensitivity` passes every ceiling when it is read as `public` (`SPEC.md:2816`, `:4077`) | A unit with no sensitivity or an unknown one is above every ceiling. An unknown `sensitivity_max` is `invalid_arguments` | extends Q8 |
| M6 | "Unknown `kind` values MUST be silently ignored" (`SPEC.md:1782`); a kind added later may be an executable one | Content is served for `knowledge`, `schema`, `policy`, `playbook` and an absent kind. Any other kind is listed and its read is `kind_not_servable` | extends R3 |
| M7 | C12 requires the hash to be verified "against the exact bytes being injected" (`SPEC.md:4748-4749`) and does not say that this is one read; no size limit is set | One bounded read: those bytes are hashed and those bytes are served. A hash the server cannot check is `content_hash_unsupported` and the content is not served | extends T4 |
| M8 | A refused read has no code, in the spec or in MCP | A hidden or unknown unit is the SDK's "Resource not found". A unit the client may know of and may not read is JSON-RPC error -32050 with `data.code` | extends Q10 |
| M9 | `temporal_query_conflict` is `as_of` "a date other than today" with `include_all_temporal` (`SPEC.md:4463-4465`). "Today" needs a time zone, and none is given for this rule | The text is followed; today is the current UTC day (C18 says UTC for federation, `SPEC.md:4774-4775`) | extends Q7 |
| M10 | `as_of` is an "ISO 8601 date" at `SPEC.md:4084` and "a valid ISO-8601 date/datetime" at `SPEC.md:4780` | A date is the whole UTC day; an RFC 3339 date-time with an offset is an instant, and one without an offset is refused; anything else is `invalid_as_of` | extends Q7 |
| M11 | `include_all_temporal` returns "all units regardless of temporal validity" (`SPEC.md:4085`); whether the content of such a unit may then be read is not said | The hit carries its `temporal` block and `content_refusal: temporally_unavailable`; the content is refused. `get_unit` has no `as_of` and uses today (`:821-822`), so `content_refusal` is about today for a hit of any `as_of` too: the unit outside its window then, and the unit whose id another manifest has now (FD34), are `temporally_unavailable`. Such a unit is unlisted, not hidden: a coded refusal and a page cursor may name it, because a search with `include_all_temporal` shows it | new |
| M12 | `SPEC.md` says nothing about a transport. The MCP specification requires an `Origin` check and recommends loopback and authentication | Loopback by default. No other address is bound without a bearer token. `Origin` and `Host` are checked | new |
| M13 | Manifest text in what a model reads as the server's own words (its name, its instructions, tool descriptions) | The name, the instructions and every tool description are constants. Manifest text reaches a client only inside results | relates to the prompt-injection note in section 12 |
| M14 | The URI scheme is not specified, so nothing reserves the unit id `manifest`, which has the URI of the index | The index keeps the URI; the unit is reachable with `get_unit`. Ids are percent-encoded in a URI | new |
| M15 | A project name with no ASCII letter or digit gives an empty slug and the URI `knowledge:///manifest` | The slug `kcp` when the result is empty | new |
| M16 | About MCP, not KCP: from protocol 2026-07-28 the Go SDK marks every list and resource read `cacheScope: "public"`, so an intermediary may cache and serve a gated answer to another client | Every list and read is marked `cacheScope: private` with `ttlMs: 0` | new |
| M17 | A tool argument object with one key given twice has no defined reading; a JSON decoder keeps the last silently | Refused with `invalid_arguments`, at any depth, with keys compared after decoding | extends Q10 |
| M18 | A JSON-RPC batch asks for many tool calls in one small request; nothing bounds it (review R2) | At most 16 messages in a batch; a larger one is refused whole with `batch_too_large`, before any of it runs. Four requests of one HTTP request or one stdio session run at a time | new |
| M19 | A key given twice outside `arguments` (`method`, `params`, `id`, `name`, `uri`) has no defined reading either; a proxy may read the first value and the server the last (review R6) | The whole message is refused with `duplicate_key`, JSON-RPC error -32600, at any depth, over HTTP and stdio alike. A message nested deeper than 64 levels is `message_too_deep`. This widens M17: `invalid_arguments` for a repeated key is left only where the server does not see the raw message. Two keys that differ in letter case are two keys: JSON-RPC 2.0 section 2 makes member names case-sensitive, so `Method` beside `method` is an unknown member and is ignored. The server and its SDK read exact keys only (`TestKeysAreMatchedExactly`) | extends M17 |
| M20 | Nothing says how long a call may take, or what happens to it when the client leaves (review R3, R5) | A deadline from arrival to answer, 20 seconds by default (`call_timeout`); cancelled when the client leaves or the server stops (`call_cancelled`); 32 calls in flight and 128 waiting in the whole server, one more is `server_busy` (JSON-RPC error -32051). A failure inside the server is `internal_error` without detail | new |
| M21 | No limit on the size of an answer (review R2) | 16 MiB for one HTTP answer, all answers of a batch together; a result that does not fit is `answer_too_large` | new |
| M22 | Trust is not inherited between manifests (`SPEC.md:4729-4732`), and §15.3 has no field that says which tier a result has (review R1) | Every result on every path has `trust_tier`, the tier of the manifest the unit comes from. A unit from a manifest with a lower tier than the primary one has the warning `source_trust_lower` | extends Q10 |
| M23 | "Parsers SHOULD use the first occurrence" of a duplicate unit id (`SPEC.md:3678`). A server whose gate decides on one of the two units and whose reader returns the other shows hidden content (review R11) | A manifest that still has an id twice when it reaches the server is not served: `duplicate_unit_id`. The same for a manifest id, `duplicate_manifest_id` | new |
| M24 | A federation source is served by the window of its `manifests` entry (C18). Nothing says what holds for a source without an entry, or with two (review R11) | It is not served: `manifest_undeclared` or `duplicate_manifest_id`. A bound that is declared and has no readable instant never holds | extends R3 |
| M25 | Nothing says which characters manifest text may bring into a listing that a person reads before allowing a read (review R8) | Control characters and line separators become a space; format characters (Unicode `Cf`: bidirectional controls, zero width characters, tag characters), other default-ignorable characters and variation selectors are removed. Content and the data fields of a result are unchanged | extends M13 |
| M26 | `content_type` "MUST be a valid MIME type string" (`SPEC.md:2357`); what a consumer does with another value is not said (review R13) | Used only as `type/subtype` in the token grammar of RFC 9110, at most 255 bytes, parameters dropped; otherwise `application/octet-stream` | new |
| M27 | `matched_alias`, `caution` and `match_reason` are text a query engine makes from manifests that may have hidden units (review R9) | A field is returned only when the server can check it against the unit of the result: an alias of that unit, an entry of its own `not_for`, a known reason. A code is a word of a fixed form; the engine's error text stays in the log | extends M1 |
| M28 | `null` inside a list of strings (`terms`, `has_capabilities`): a decoder reads it as an empty string (review R10) | Refused with `invalid_arguments` | extends Q10 |
| M29 | A result returned through the temporal bypass "SHOULD carry a `caution` marker" (`SPEC.md:825-827`, about manifest-level windows; nothing says it for a unit's own window), and `caution` is defined for `not_for` only (`SPEC.md:4119`) (review, observation 9) | `caution` says `outside its validity window`, after the `not_for` text when there is one, beside the warning `temporal_filter_bypassed` | extends M11 |
| M30 | Nothing says what a server does with a unit whose author limits its loading: `authority.read: denied` is a MUST NOT for the agent (`SPEC.md:3187`), approval comes "before the unit may be loaded" (`:539`), restrictions "MUST be evaluated before content is loaded" (`:3984`), and none names the program that hands the content over | The server is the last program before the agent, so it refuses the content at every tier, by the rule of the render (RD20 to RD23): `unit_read_denied`, `unit_approval_required`, `unit_restriction_not_cleared`. The unit stays listed and searchable with the code in `content_refusal`, because the agent should tell its operator of the limit (`:623-624`, `:3187`). The operator states what only the operator knows: `--approved-unit <id>` for one unit of the primary manifest, `--respects-restriction <name>` for one restriction. There is no wildcard, and nothing lifts a denial. A served unit with restrictions carries the warning `restrictions_apply` | §15: a server MUST NOT return content that `authority.read`, `indexing`, `delegation` or `compliance` keeps from the agent, and lists the unit with the reason |
| M31 | `no-logging`: "Knowledge MUST NOT be written to persistent logs" (`:681`) does not say whether the fact that a unit was read is knowledge | The usage log has no entry for a read of such a unit, nor of one with a restriction that is not defined, which may be a misspelling. An entry of a search names no unit | Say whether a record of the access is covered, next to `audit-required`, which asks for one |

**Proposed spec changes.** (1) A conformance rule next to C18 and C20: a filter a server applies MUST be enforced
on resource enumeration, resource read, point lookup and search alike. (2) An error, an empty result or pagination state MUST NOT
enumerate or name unit ids that a gate hides. (3) C20 binds every server that serves `access: restricted` content; `require_attestation`
only says which credential. (4) For `access`, `sensitivity` and `kind`: a consumer that applies a gate reads an
unknown value as the most restrictive one. (5) C12: the bytes hashed and the bytes served are one read, and a
server follows no symbolic link out of the manifest's directory. (6) One definition of `as_of` and of "today".
(7) §15.3: a result names the trust tier of the manifest its unit comes from. (8) §3.6: a consumer does not serve a
federation source that has no entry, or more than one, in the `manifests` block. (9) §15.3: `caution` is also the
marker of the temporal bypass.

**Also open about serving:** what a server does with a federation source whose trust tier is `failed` while the
primary manifest is good (dkcp serves the primary manifest, hides the failed source and names it in `list_manifests` by its id in the `manifests` block, its tier and
the verifier's reasons; nothing the refused manifest says about itself is shown, and its units claim no id or alias); whether a federation source may redefine an id of the primary manifest (dkcp: only a unit that is not hidden
claims an id, in load order; a hidden unit of the primary manifest does not shadow a visible unit of a source; FD34 has the rule); limits on content
size, result count and query length; the order in which `content_type`, `format` and the file extension give the
MIME type.

**Fixtures.** None yet in `conformance/proposed/`: a serving fixture is a manifest plus the expected answer on
each path. The real catalog exists now; the format of such a fixture does not. The rows of `TestGateTable` are the
cases. The serving fixtures of upstream and the proposed trust cases run through the server
(`TestServingFixturesThroughTheServer`).

### Serving a manifest from disk (MC1 to MC10)

Found while connecting the server to manifests on disk (`cmd/dkcp/internal/catalog`). The evidence, the tests and
the decisions that are not about the specification are in [`findings-inbox/catalog.md`](findings-inbox/catalog.md).

| # | Finding | Resolution in dkcp | Relation |
|---|---|---|---|
| MC1 | `SPEC.md` says what a parser rejects (`:3695`) and nothing about a server: whether a manifest with any other error is served. The serving fixtures state `server_startup` for the trust tier only, and three of dkcp's own proposed cases state `ok` for a manifest that does not validate | A manifest with a validation error is not served (`manifest_invalid`). A unit whose file is missing (`:3668`) or has another hash is no such error: that unit alone is refused when it is read | extends C5 |
| MC2 | Nothing says what a server does when the manifest, its envelope or the allowlist changes while it runs. C12 (`:3501`) covers the content of a unit only | The version that was judged is served until a restart. A change is noticed at the next request and logged once (`manifest_changed`, `envelope_changed`, `allowlist_changed`). A unit whose bytes no longer have the declared hash is refused | new, priority 2 |
| MC3 | "The git remote named `origin`" from "the checkout's `.git/config`" (`:4542`, `:4554`) leaves open: a manifest below the top of the checkout, a linked worktree and a submodule (where `.git` is a file), an `include`, `insteadOf`, a remote with two URLs | The file is read and no program is run. The search goes up to the top of the checkout; a `.git` file and `commondir` are followed; the first URL counts; `insteadOf` is not applied. A configuration that cannot be read, or that includes another file, gives no origin, and refuses the manifest when the allowlist has a scope | extends TR5, TR6 |
| MC4 | "Resolution MUST complete before trust tiering" (`:1237`) and "parsers MUST load from that path" (`:761`, a `local_mirror` that exists) leave no word for a server that serves one manifest and does not resolve a federation. A client cannot see that units are missing. Nor is it said what a server does when a composition fails | A composition is resolved at the start, from the bytes that were judged; one that fails is not served, with the code of the composition error. Federation is resolved only when the operator asks for it (`--federation-scope declared`, FD33 to FD35). Otherwise `federation_not_resolved` is reported at the start, as a warning of `list_manifests` and in the manifest index | extends section 7 |
| MC5 | A unit is not selected when its successor is "active as of the evaluation date and audience/access-eligible" (`:3563-3565`). Whether a successor that a gate of the server hides counts is not said. If it does, a search that returns nothing tells that the hidden unit exists | The query engine is given every unit that is not hidden, and no other. A hidden successor supersedes nothing, takes no place under a limit and no tokens of a budget. A unit that only the request leaves out, because it is deprecated or outside its validity window, is not hidden: the engine leaves it out itself, so it supersedes as Q6 says and is named among the excluded units. The answer is that of a local query on the manifest without the hidden units (`TestSearchAnswersAsQueryDoes`, case `temporal-superseded-chain-middle-deprecated`) | extends M1, Q6 |
| MC6 | "A canonical `id` always wins over any alias" (`:1717`). When the unit with that id is hidden, an alias equal to it can come back as `matched_alias`, or resolve to another unit than the text says | An alias that is the id of any unit of the manifest is not used, hidden or not | extends M27 |
| MC7 | §17 has one event for a read, `get_unit` (`:4869`), and MCP has two ways to read: the tool and `resources/read` | Both are recorded as `get_unit`, after the content was read, under the canonical id. A unit of a declared manifest is recorded as `<source_manifest>#<unit id>` (FD31), so its reads are not counted for a unit of the served manifest with the same id | extends U13 |
| MC8 | A unit whose content can never be served (its file is missing or has another hash, its kind needs a grant the tier does not allow) is still a search result. §4.21.2 fails the unit at render time and says nothing about a server's listing | It is listed and found; the read is refused. Checking the hash of every unit at every search reads the whole tree | new, priority 3 |
| MC9 | C17 and `:1274-1282` say what an unverified include means for a render at `trusted`. They do not say what a server does with a read on request, below `trusted` or at it, nor which tier it shows for such a unit. "The trust tier of included sources does not propagate" (`:1282`) forbids one direction only: a server that shows `known` for a unit of an include with no hash says of its bytes what no signature says | One rule for the render and the server (`trust.IncludeReasons`). At `trusted`, the content of an unverified include is refused (`unit_include_unverified`). Below it, the content is given as a unit of the manifest itself, with the tier `unsigned` and the warning `source_trust_lower`. A verified include has the tier of the composing manifest. A grant in an include does not count, at any tier (RD4) | extends RD4, TR16; priority 1 |
| MC10 | The response has `source_manifest`, "the `manifests[].id` value of the sub-manifest" (`:4120`), and nothing for a unit that a composition brought in. The path of an included unit is not defined after the composition either (K12), so a consumer cannot tell whose content it reads, nor below which directory it has to stay | Each answer that shows a unit has `included_from`, the declaring manifest relative to the directory of the composing one, and the server adds `include_integrity`. `source_manifest` stays `null`. Content is read below the directory of the manifest that wrote the path, and nowhere else, in the server and in the render. An included manifest that changes is reported as the manifest itself is (MC2) | extends K12, Q10; priority 2 |

**Proposed spec changes.** (1) §7: "a server MUST NOT serve a manifest that a parser must reject; whether it serves
one with another error is its own choice, and it says so". (2) §16.2: a server serves the version it judged, and
judges again before it serves another. (3) §16.2: where `.git/config` is looked for, and that a configuration
that cannot be read is not the same as no origin. (4) §3.6: a server that does not load a federation says so
in its answers, with a code; §3.11: a server MUST NOT answer from a composition that failed. (5) §4.22: a successor that the consumer may not see does not supersede.
(6) §4.2a: an alias equal to an id is ignored also when the unit with that id is hidden.
(7) §3.11: "Below `trusted`, a server that shows a trust tier for a unit of an unverified include MUST NOT show a
higher one than `unsigned`. At `trusted` it MUST NOT return the content of such a unit." (8) §15.3: `included_from`,
"the manifest that declares the unit, relative to the composing manifest, for a unit from a composition"; §3.11:
"the content of an included unit is read below the directory of the manifest that wrote its `path`".

---

## 15. Findings from the file-system rules (F1 to F11)

Found while writing the rules of `validate` that compare a manifest with the directory it sits in. They run only
when the caller gives a root (`Options.Root`); with no root the validator reads the manifest alone, as before. The
full evidence is in [`findings-inbox/validate-fs.md`](findings-inbox/validate-fs.md).
`conformance/proposed/vectors/file-system/file-system.json` pins them: 52 vectors, each a small tree with a manifest
in it and the complete list of diagnostics.

The spec has four sentences on the subject: the path leads "to the content file" (`:1751`), a missing path is a
warning (`:1758`, `:3668`), "`kcp validate` recomputes and compares" a declared hash (`:3508`), and a path must not
leave the manifest's root directory (`:3943`). The findings are the cases those sentences leave open.

### State of earlier findings after implementation

| Finding | State | What the implementation added or corrected |
|---|---|---|
| P6 | confirmed | The root is the manifest's directory. A symbolic link that leaves it is an error (`path_symlink_escapes_root`); the operating system decides, through `os.Root`, not a check on the link's text. A caller may give a wider root and the manifest's path in it; the manifest's directory is then opened as a root of its own |
| P7 | confirmed, extended | A validator that reads a tree needs bounds of its own: entries examined, directory entries listed, bytes and directory entries hashed in total, and time. The work follows the tree, not the unit list: one file named by 100,000 units is examined and hashed once (F10) |
| T2 | confirmed | A CRLF checkout is a mismatch, with the hint `crlf_suspected`. It also changes `size_bytes` (F8) |
| T4 | confirmed, both warnings now exist | A unit path that is a link is followed and reported (`path_symlink`). A hashed directory unit with `.git`, `.hg` or `.svn` at its top level is `hash_covers_vcs_metadata`. A unit whose content includes the manifest or its signature file is `hash_covers_manifest` |
| V5 | confirmed, one addition | A `content_hash.value` of the wrong length stays a warning for the static rules, as the upstream fixture requires. Against a tree it is the error `content_hash_not_verified`: such a value is the digest of no content |
| L1 | confirmed, carried into the validator | `integrity` hands a path to the operating system as written. The validator removes `name/..` only after a directory that is not a link, where every reader reaches the same file; any other path with `..` is reported and not looked up (F11). The lookup and the hash are two reads of a path: a digest counts only when `integrity` opened the file the lookup examined (`Result.Opened`) |
| I2 | confirmed | The entry on disk selects the file or the directory digest rule, whatever the path's trailing slash says; the validator reports the disagreement (F2) |

### New findings

| # | Finding | Resolution in dkcp | Proposed spec change |
|---|---|---|---|
| F1 | "Does not exist" (`:1758`, `:3668`) has more cases than one: a path through a file, a link to nothing, a file this user may not read | `path_not_found` (warning) for the first two; `path_unreadable` (warning) for the third, because the cause belongs to the machine and not to the manifest. The manifest stays valid | "A path exists when it resolves, inside the manifest's directory, to a regular file or a directory. A validator SHOULD warn for a path that does not exist or cannot be read" |
| F2 | A unit path that is a directory is defined by one example (`:3478`) and the digest rule (`:3490`); `:1751` and `:3668` say "file". Nothing says whether the trailing slash is required, or what a consumer loads | Accepted when the path ends in `/` or the unit declares a `content_hash`; otherwise `path_is_directory` (warning). A path that ends in `/` and names a file is `path_not_directory` (warning). `kind` decides nothing | "`path` names a file. It names a directory when it ends in `/`", and what a consumer loads for one |
| F3 | Nothing is said about the letter case or the Unicode normal form of a path. `docs/guide.md` for a file stored as `Docs/Guide.md` resolves on one file system and not on another, so one signed manifest verifies in one place and not in the other | Each segment is compared with the names in its directory. A difference in letter case is `path_case_mismatch` (warning) on every platform, and the file is not examined further. A difference in normal form cannot be decided with the standard library: it is `path_not_found` where names are compared by their bytes and `path_name_mismatch` (warning) where the file system ignores the form. For that case alone the result differs between platforms | "A path matches a file name when the two are equal as UTF-8 byte sequences. Producers SHOULD write names in NFC. A validator SHOULD warn when a path matches a name only after case folding or normalisation" |
| F4 | `:3943` names `..` as the only way out of the root, and `:3490` speaks of links only inside a hashed directory. A unit path that is a link, a named pipe or a device is not mentioned (adds to P6, T4, I4) | A link inside the directory is followed and reported (`path_symlink`, warning). A link that leaves it is `path_symlink_escapes_root` (error). A named pipe, device or socket is `path_not_regular` (error) and is never opened | As P6, and: "A path MUST name a regular file or a directory" |
| F5 | Forward slashes (`:1752`) are the only portability rule. `what?.md`, `aux.md` and `notes./a.md` are ordinary names on Linux and macOS and cannot be held on Windows | `path_not_portable` (warning), decided from the text; the file system is not asked for such a path on any platform, so the result is the same everywhere | A note in §4.3 with the characters and names a producer SHOULD NOT use |
| F6 | "Recomputes and compares" (`:3508`) has no stated outcome: not the severity of a mismatch, not a hash declared for a missing file, not a hash that cannot be computed (adds to T4, V5, P7) | A declared hash is verified, a `content_hash_mismatch` (error), or `content_hash_not_verified` (error) with the reason. It is never passed over in silence | "A validator MUST report a declared `content_hash` that does not match as an error, and one it could not verify as an error with another code" |
| F7 | `id` is unique (`:1627`); two units may name one file, and then one file has two values of `access`, `sensitivity` and `content_hash` | `duplicate_unit_path` (warning) on the later unit: equal paths after cleaning, and two paths to one file (a hard link, a symbolic link) | "Two units SHOULD NOT name the same file. Where they do, a consumer applies the most restrictive `access` and `sensitivity` of the two" |
| F8 | Of the facts a unit declares about its file, only `size_bytes` has an exact definition (`:2581`). `token_estimate` names no tokenizer, a contradicted `format` has no rule (`:2339-2340`), `content_type` is a rule about the string (`:2357`), `validated` is a person's statement, and "shorter" (`:2585`) has no measure | `size_bytes_mismatch` (warning, because hints never change validity, `:2560`) for a regular file. Nothing else is compared with the file | Say whether a validator compares `size_bytes`; define "shorter" |
| F9 | `signing` "declares that the manifest is cryptographically signed" (`:278`) and the envelope is the file `<manifest>.sig` (`:305`, `:4579`). Not said: whether the declaration is needed for a signature to count, what it means with no file, whether `signing.key_id` must be a `key_id` of the envelope (relates to T1, SG1 to SG11) | Four static checks, no key and no verification: `signature_file_missing` (warning), `signature_not_declared` (warning), `signature_envelope_malformed` (error: every verifier gives the tier `failed`, `:4531`), `signature_key_id_mismatch` (warning) | "The envelope beside the manifest decides whether it is signed. `signing` is informative and SHOULD agree with it; `signing.key_id`, when present, MUST equal the `key_id` of a signature in the envelope" |
| F10 | The limits the spec asks for (`:3947`) bound the manifest, not what the manifest can make a validator read. There is no word for a run that did not check everything (adds to P7, I8) | Limits on entries, directory entries, bytes hashed, directory entries hashed and time, each a setting. The hashes of one manifest have one budget, 4 GiB and 100,000 directory entries, in every program that checks them (`integrity.Budget`): a directory of empty files costs no bytes and is still work. A result counts for every unit with the same path and algorithm, and the digest of a file for every name of that file. Where a skipped check cannot be reported unit by unit, nothing is answered: a render gets `render_hash_budget_exceeded`, `hash --check` and `sign` get `content_hash_budget_exceeded`. When one is reached the rest is not checked and one info diagnostic, `file_checks_skipped`, counts what was left out. A limit skips and never changes an answer: content over the limit for one unit is an error in every order of the units, also when the budget is almost spent, and a skipped check is never taken as verified. One order dependence remains by design: units are checked in declaration order, so the order decides which units a spent limit skips. A root that cannot be used is `root_unusable` (error) | As P7, and: "A validator that did not check every path and every declared hash MUST say so in its result" |
| F11 | `link/../x.md` is allowed (`:3943` refuses only a `..` that leaves the root) and names two files: the file system goes to the parent of the link's target, a reader that removes `..` as text stays beside the link, and Windows does the second. The same holds after a file or a missing name (adds to L1, P6) | `path_ambiguous` (warning) for a `..` after a link, a file or a missing name: the path is not looked up, not compared with other units, and a declared hash is `content_hash_not_verified`. A `..` after a real directory is removed, and the path is checked as usual | As L1: forbid `..` in `path`; or define the resolution, and a validator SHOULD warn for a `..` after anything but a directory |

**The same result on every platform.** The same manifest and tree give the same diagnostics, in the same order, on
Linux, macOS and Windows. Letter case is decided by the listing of the directory, not by whether the file system
found the file; a name Windows cannot hold is decided from its text; a `..` is removed only where the file system
and the text agree (F11). The two exceptions are a path that differs
from a name only in its Unicode normal form (F3) and a run that a limit or the context ended (F10).

**What is not reported.** A file in the directory that no unit names. The rules start from the manifest; finding
files the manifest does not describe starts from the tree and is the work of the `sync` package.

**Fixtures.** The vectors hold only trees that every platform can create. Named pipes, file modes and a name in
another normal form are tested in `validate/` and skipped where the platform cannot make them. A limit is a setting
of the validator, so no vector pins one.

---

## 16. Findings from composition (K1 to K25)

Found while writing `compose` against SPEC §3.11, RFC-0014 and RFC-0022. The upstream suite has no fixture for
manifest composition, so there are no upstream totals to pass: `TestConformanceUpstreamComposition` asserts
0 passed, 0 failed, 0 skipped, and fails the day a fixture with a root `composition` block is added. The full
evidence is in [`findings-inbox/compose.md`](findings-inbox/compose.md).

### State of earlier findings after implementation

| Finding | State | What the implementation added or corrected |
|---|---|---|
| P4 | settled | A manifest with at least one include may leave out `units`; the rule is judged on the composed manifest (K18) |
| P5 | confirmed, extended | A unit id of a composed manifest is prefixes and an id joined by colons. The validator accepts it only when the caller says the manifest is a composed one (`validate.Options.QualifiedIDs`); written in a file, a colon stays outside the pattern (K2) |
| P6 | settled | An include `source` may leave the directory of its manifest and may not leave the root the consumer opened (K12) |
| T6 | confirmed | Composition has no depth, count or size limit. Depth 5 is implemented, with four more limits (K10) |
| V13 | confirmed | The same gap for the lists of the composition block; an entry, or a whole list or block, that cannot be read is an error, in the composition (K17) and in the validation of the file |

### New findings

| # | Finding | Resolution in dkcp | Proposed spec change |
|---|---|---|---|
| K1 | The suite has no fixture for composition. No upstream fixture has a root `composition` block; `eligibility/composition.yaml` is about playbook eligibility. `:1286-1287` puts composition at Levels 1 and 2, and C15 and C17 (`:4755-4760`, `:4767-4772`) are conformance requirements with no test (adds to C1, C2) | A case format that keeps the keys of the validation pairs, and 74 cases in `conformance/proposed/composition/` | Adopt the format; take the 9 cases that pin the text, decide the 63 open ones and the 2 that depart from it (K15) |
| K2 | The prefix is applied as `<prefix>:<id>` in `:1244` and as `<namespace>/<original-id>` in RFC-0014:85-86. `as` has no grammar, and every prefixed id is outside the id pattern (adds to P5) | The colon. `as` must match the id pattern and be at most 64 characters, else `composition_prefix_invalid`: with a colon in a prefix two different units can get one id. Prefixes of nested includes stack, the outermost first | One separator; a grammar for `as`; the form of an id in a composed manifest |
| K3 | The text prefixes unit ids and is silent on the references inside the included manifest | Every reference to a unit id takes the prefix: `depends_on`, `supersedes`, `temporal.superseded_by`, `discovery.contradicted_by`, the three `hints` references, `steps[].uses`, relationship `from` and `to`. A dangling reference takes it too. The prefix alone does not keep it from naming a unit of another file: that needs the rule of K20, and an include without a prefix has no such protection. Aliases take no prefix: they are not valid targets of a reference (`:1724`) and may hold no colon (`:1709`). RFC-0023:372-373 says the opposite, that `foo` becomes `upstream/foo`; the text wins, and its pattern allows neither a slash nor a colon. Two manifests that use one alias, or one manifest under two prefixes, give the warning `composition_alias_collision`; the alias stays on both units, and a lookup finds a unit with that id, else the unit that is first in the composed manifest (`:1717-1719`), so for an alias the earlier include wins where for an id the later one does. Relationships of an included manifest are carried. Two are one when `from`, `to` and `type` are equal and neither has another field, or when one declaration arrives by two paths; any other two are both kept | List the rewritten fields; say whether an alias collision between two includes follows the order of the units, and what becomes of relationships; correct RFC-0023:372-373 |
| K4 | "Later wins on id collision" (`:1235`) does not say whether the collision is reported or where the winner stands; RFC-0014:303-305 asks | Later wins, with the warning `composition_id_collision` naming both sources, at the position of the later include. The same unit reaching the result unchanged by two paths is one unit and no collision. Included units keep include order; local units come last | A collision is a §7 warning; state the unit order |
| K5 | A local unit "wins on all collisions" (`:1237`) and is "an implicit override" (RFC-0014:130-132); an override inherits the fields it does not write | The local unit replaces the included unit as a whole (`composition_local_replaces`, info). With inheritance a local unit would take `load_eligible` and an `execute` permission that its author never wrote (R3) | "A local unit replaces an included unit as a whole" |
| K6 | Only `units[]` are merged (RFC-0014:81); nothing says which root defaults apply to an included unit. RFC-0014:296-298 proposes that the local declaration wins over all includes | A root default applies to the units of the file it is written in. Included units get their own root's defaults written onto them; when the composing manifest has includes, its ten content defaults are written onto its own units and removed from the composed root. The blocks that describe the serving source stay the composing manifest's. By the RFC's proposal a composing root grants its `authority`, `indexing` and `sensitivity` to every included unit that left them out (R3) | "A root default applies to the units declared in the same file" |
| K7 | Root statements of an included manifest that bind an agent have no place on a unit: `require_attestation` (`:351`), `trust.audit`, `authority_level_scale`, `grant_ceiling`, `task_types`, `agents`, and the `manifests` block behind `external_depends_on` and `external_relationships` | A restricted unit that would lose `require_attestation`, or whose attesters or trust anchor would be others, fails the composition (`composition_attestation_lost`, K22). The others are named in a warning (`composition_root_not_carried`); the `manifests` block is named when an entry has the relationship `governs`, a misspelt one or one that cannot be read, or when an entry or the block cannot be read: such an entry can put a floor on the units (`:774`, C21 at `:4798-4801`, FD13), and the other relationships bind nothing; `external_depends_on` of an included unit, or written by an override of an included manifest, is dropped with a warning (`composition_external_dropped`) | Say what composition does with each root block; a composing manifest must restate the agent requirements of its includes |
| K8 | "Any unit field declared here replaces the corresponding field" (`:1253`) does not say whether a block is a field, and sets no limit: an override may make another team's restricted unit `public` | A field is a top-level field; a block is replaced whole. An override that makes a unit more permissive is applied, because a local unit could do the same (K5), and never in silence: `composition_override_widens` names the unit, the fields and the declaring manifest; a replaced bound with no order to compare (`action_scope`, `authority_level`, `charter`, `steps`, `visibility`, `auth`, `auth_scope`, `requires_capabilities`, `content_hash`, `validated`) is named without a verdict. An `action_scope` and `steps` are named also where the unit had none: nothing is allowed without a scope and a playbook without steps does nothing, so for these two absence is the strictest value and any value may be wider. An entry of a strict `not_for`, or of a list of `compliance`, that could not be read counts as removed when an override replaces the list: it may have kept the unit out of a result (Q9), and nobody can say that the new list has it. A `superseded_by` that could not be read is not: a query serves such a unit already. A reader added to `audience` is reported, because the filter of a query decides by it what an agent is shown (`:4075`). An override of `payment` or `rate_limits` is not reported, on purpose: what a unit costs says nothing about who may read it. A limiting field written with an unreadable value is an error (K24) | Define "field" for a block; forbid widening, or require the warning |
| K9 | Nothing says what becomes of a reference to an excluded unit | Left as written; it names no unit and the rule for a dangling reference applies. The exclude warns with `composition_exclude_referenced` and lists what still names the unit | "A reference to an excluded unit is a dangling reference; such an exclude is a §7 warning" |
| K10 | Recursion is allowed and has no limit of depth, count or size (adds to T6, P7) | Depth 5, 50 include entries, 100,000 units and 1,000,000 relationships, references and aliases handled (each counted every time it is merged), 16 MiB read; each an error with its own code. The work of the overrides is linear in the bytes read, so they need no limit of their own, and a cancelled run ends inside the loops. A manifest reached twice is read and composed once | A depth every consumer supports; a refusal is an error |
| K11 | A circular include is "a manifest error (not a §7 warning)" in `:1263` and a §7 warning in C15 (`:4755-4760`) | An error, `composition_cycle`, naming the members in the order they include each other, starting with the name that sorts first. Two paths to one manifest are not a cycle | Remove circular includes from the warnings of C15 |
| K12 | `source` is a "relative path" (`:1243`) with no base, and nothing says what the `path` of an included unit is relative to. RFC-0014:232 includes `../platform/knowledge.yaml` (settles P6) | A source is relative to the manifest that declares it, passes the lexical path rule and stays under the root the consumer opened, read through `os.Root`. A unit path is relative to its own manifest; in the composed manifest it is rewritten relative to the composing manifest, so an unaware consumer cannot open another file in its place; the origin is kept per unit. A file name keeps the `./` that tells it from a scheme (`./a:b.md`), and the path of a remote unit that is no URL reference (`100%.md`) is encoded into the URL | State both bases and the boundary |
| K13 | `source` is "relative path or URL" in `:1243`, "local paths, raw HTTPS, git references" in RFC-0014:82-83; no scheme rule, no reference to the address rules of federation (adds to T7) | `compose` fetches nothing. A reference with a scheme that no loader accepts is the error `composition_remote_unsupported`, never a skip. A remote manifest cannot include a local file | One grammar; `https` only; a consumer that does not fetch reports an error |
| K14 | An include is verified "iff" the hash "or" the signer matches, and failed when "its declared pin is present but does not match" (`:1269-1272`): with two pins and one match it is both. No state for an unreadable pin, an empty block, or a signer pin the consumer cannot check | Every declared pin must hold. Failed: a pin does not match or cannot be read. Unverified: no pin, or a signer pin that was not checked (`composition_signer_not_checked`). The hash is taken on the bytes that are then parsed, read once (R6) | Define the three states for one and two pins and for a malformed pin |
| K15 | **A departure from the text**, not an open question: the two cases have `_departs`. A failed include keeps its units, rendered `load_eligible: false`, with a §7 warning (`:1273-1279`, C17). The ids of those units are known only by parsing the bytes that failed the pin, and `load_eligible` on a `knowledge` unit is a validator error (`:2193`), so a plain composed manifest cannot say "pointer" | Stricter: the composition fails (`composition_integrity_failed`, with field, expected and observed value) and the bytes are not parsed. Kept as pointers, the units of bytes nobody pinned still decide ids and collisions and bring their own `access` and triggers; `load_eligible` covers none of that (R3, R6). For a caller that must go on, `compose.Options.KeepFailedIncludesAsPointers` (off by default) carries the include entry as the pointer, with the warning `composition_include_failed`: no byte is parsed and no unit is in the result. It goes on only when the units left out could not have replaced an earlier unit (the include has a prefix, which belongs to it alone, K20); otherwise the composition still fails | "A failed include MUST fail the resolution", or: "the include is reported with field, expected and observed value, and its units are not part of the result"; if the units are to stay, say which of their fields may still be used and how a later-wins collision with a failed unit is resolved |
| K16 | The states are defined for an include, not for a unit that passed through two; RFC-0022:294-298 leaves recursion open | Units of an unverified include are in the result (`composition_include_unverified`, info). Each unit carries its origin and the weakest state of its chain. Composition raises no trust and decides no tier (`:1280-1282`) | "A unit is verified iff every include on its way is" |
| K17 | `source` and `id` are REQUIRED with no consequence; an entry that is text, or a block that is a list, has none either (adds to V13) | `composition_entry_malformed`, an error: a dropped exclude or override may have been a limit. Validation of the file alone gives an error for each of these too, and for a prefix that is not usable and a pin whose digest has the wrong length (V13): what the composition refuses is not "valid" before it | Such an entry is a manifest error |
| K18 | Whether a manifest that only composes needs `units` (P4). RFC-0014:312-313 also tells a parser without composition to ignore the block in silence, while `:1286` puts includes at Level 1 | `units` may be absent or empty when there is at least one include; the composed manifest must have a unit. The same holds for an included manifest: a file without `project`, or with neither units nor includes, is refused with `composition_source_invalid` and the code of the missing field, as §7 has a parser reject it (`:3695-3700`) and as FD19 refuses it in federation. Otherwise a misspelt `units` or the wrong file name leaves units out in silence. One rule for `validate`, `compose` and `federation`: `manifest.Missing`. A base that holds only relationships is refused by it | State it, for an included manifest too; drop "silently ignore" or take composition out of Level 1 |
| K19 | The computed root hints (`unit_count`, `total_token_estimate`, `has_summaries`, `has_chunks`, `:2710-2716`) describe "this manifest". The text does not say whether that is the file as written or the composed manifest, and after composition the two differ | The composed manifest carries a computed root hint of the composing manifest only when it equals the value of the composed units; otherwise the value is left out and `composition_root_not_carried` names it. The root hints of an included manifest are not carried. `recommended_entry_point` is carried as written | Say that the computed hints of a manifest with a `composition` block describe the composed manifest, and that a tool that writes a composed manifest recomputes them |
| K20 | `as` gives the ids of one source a namespace (`:1244`) and nothing says the namespace is closed. An included file can declare the id `core:y`, against `:1681-1682` and with no stated consequence; an include without a prefix can bring another manifest's units under `core`; two includes can both have `as: core`. In each case a reference that names no unit of its own manifest comes to name a unit of another file, with no collision to report. RFC-0014:137 assumes otherwise: "Namespaced includes do not collide" | A prefix belongs to one manifest. (1) A declared unit id with a colon is the error `composition_id_invalid` in every manifest of the composition, the composing one too, unless the unit replaces one that an include of the same manifest supplies: "wins on all collisions" (`:1236-1237`) then holds, and the replacement adds no name. (2) Two manifests under one prefix are the error `composition_prefix_conflict`: two includes with the same `as`, or an include without a prefix that brings the prefix from below. One manifest reached twice under one prefix is no conflict. (3) What is left, by design: an include without a prefix shares the ids of the manifest that includes it (RFC-0014:86-87) | "In a composed manifest a prefix belongs to one source. A consumer MUST refuse a second source under the same prefix, and a declared unit id that contains the separator, unless the unit replaces an included unit with that id" |
| K21 | A sensitivity ceiling reads a value by who stated it: the unit's own `visibility.default` comes before its `sensitivity` (`:3102-3116`), the default of the root does not lower it, and the root `compliance.sensitivity` is the lowest. A composed unit has one place for both. A default written onto the unit turns a restricted unit under a root `visibility: {default: public}` into a public one, and an unreadable level that is written as `restricted` becomes a level that a ceiling of `restricted` admits | For every question the manifest model answers about a unit, the composed manifest gives the answer of the unit's own manifest, unless an override that is reported changed it (`TestEveryAccessorAnswersAsInTheOwnManifest`). Two parts: a value that cannot be read is carried as written, and a unit remembers in memory which visibility block and which compliance sensitivity are root defaults. No manifest field says that, so a composed manifest written to a file loses it. `auth`, `payment` and `rate_limits` are the exception: they describe the source, and where the unit's own manifest has none, those of the composing manifest apply (K6) | "The defaults of an included manifest keep their place in the precedence of §4.16"; give the form in which a tool writes that to a file, for example the resolved `visibility.default` on the unit |
| K22 | Nothing says for which units a root statement of a manifest speaks when that manifest includes others, and which of two different statements about attestation holds. `trusted_providers`, `attestation_url` and `attestation_jwks` (`:352-354`) say who is trusted; the last is the trust anchor for the answers of the second | A manifest speaks for the units it declares and for those it passes on from its includes, on every path; `compose.Provenance.Through` names them. If an included manifest says anything about attestation and a restricted unit came through it, the composing manifest must require attestation when it does, and the other three fields must be the same in both and readable; otherwise `composition_attestation_lost`. A shorter list of providers is refused too: it is another decision about who is trusted. A root statement that cannot be read counts as one that binds | "The root statements of a manifest hold for every unit of its composed result. A composing manifest MUST state the same `agent_requirements` as each manifest that supplies a restricted unit" |
| K23 | An override can make a unit more permissive through a field it is not obviously about (adds to K8): a `visibility` block comes before the `sensitivity` that the unit states, a condition in it can grant an authority, a `temporal` block without `superseded_by` makes a superseded unit selectable again (`:3562-3566`), a `freshness_policy` without `on_stale: block` lets a stale unit through (`:1077`), and a `discovery` block that only corrects the `source` removes the status `deprecated` (`:3288-3290`) | Reported with `composition_override_widens` like the others: what a ceiling is compared with, and not only the label; `superseded_by` removed or changed; a weaker `on_stale`; `visibility` named also where the unit had none (as `action_scope` and `steps`, K8), when the override writes conditions; a reader added to `audience`; a `kind` that is invoked made one that is read; `deprecated` switched off; the status `deprecated` taken out of `discovery` (RD27; no other status and no other field of the block limits). `TestUnreportedOverrideLoosensNothing` draws 6,000 overrides at random | Name the fields whose loosening a tool must report, with the order of each |
| K24 | Nothing says what an override does when a value it writes cannot be read. "Unknown `sensitivity` values MUST be silently ignored" (`:2816`) is about a unit, where the value then counts as unknown; on an override, ignoring it leaves the wider value of the included unit | An error, `composition_entry_malformed`, for a field that limits: a wrong type at any depth, a list with an entry that cannot be read, text outside the vocabulary, a date or a digest that does not parse. Left out, a limit the author meant is gone; read as the strictest value, it is not what the author wrote. Of `discovery` only the `verification_status` counts, or a block that is no mapping. An unknown `kind` is legal text and is applied. A field that describes counts as not written | "An override whose value for a limiting field cannot be read is a manifest error" |
| K25 | A unit that is not a mapping, or a `units` that is not a list, has no consequence for the composition (adds to V13, K17). Left out, the composed manifest is valid, and the missing unit may have been the stricter replacement of an included one | `composition_entry_malformed`, an error, for the composing manifest and for an included one. `relationships` that cannot be read limit nothing: they are named in `composition_root_not_carried` | "A list of units that cannot be read in full fails the composition" |

**The proposed cases are run.** `TestConformanceProposedComposition` runs the 74 cases in
`conformance/proposed/composition/`: 9 pass, 63 are open and agree with the code, 2 depart from the text on purpose
(K15), none differs, none fails. The
9 pin the text as it is (the order, overrides, the two unknown-id warnings, the colon prefix, the cycle error,
three integrity cases, and an included manifest that begins with `%YAML 1.2`). An expected file may carry `units`, `ceiling`, `includes`, `codes`, `cycle`, `entry`, `error` and
`options` beside the keys of the validation pairs; the format is in the README of that directory.
`TestCompositionRunnerSeesDifferences` holds the runner to each key.

**No capture under a prefix.** `TestNoReferenceIsCaptured` composes 12,000 random worlds of four manifests, with ids
that hold a colon, nested and repeated prefixes, overrides, excludes, replacements and relationships. Every
reference that names a unit does so by one of three rules: the unit is in the closure of the manifest that wrote the
reference, the two manifests share ids because no prefix stands between them, or a manifest further up replaced such
a unit. The fuzz target checks the same.

**One manifest out.** The result of a composition is a plain manifest with no composition block and no root
default that could reach an included unit, so `validate` and any consumer read it without knowing about
composition. The origin of each unit (the declaring manifest, the id and path as written, the integrity state, the
overridden fields) is beside it in `compose.Result.Units`, and every manifest that was read is listed with its
SHA-256 digest.

**Trust.** `compose` does not import `signature` and decides no tier. A signature over the composing manifest
covers its `source` directives and pins, not the bytes of the includes (`:1277-1279`); what covers those bytes is
the pin of each include, and the result says for each unit whether every include on its way was pinned.

**Determinism.** The same files give the same bytes and the same diagnostics in the same order
(`TestSameInputSameOutput`). The resolution is compared with a second, list-only model of the order on random
worlds of four manifests (`TestResolutionAgreesWithModel`, `FuzzCompose`). The same model checks the option of
K15: a composition that goes on past a failed include holds no unit that the full composition would not hold
(`TestKeptPointerBringsNoUnitBack`).

---

## 17. Findings from federation (FD1 to FD36)

Found while writing `federation`: the declared graph of a `manifests` block and its resolution from local mirrors
and over HTTPS, through `federation/netguard`. The full evidence is in
[`findings-inbox/federation.md`](findings-inbox/federation.md). The 15 upstream fixtures with a `manifests` block
hold 19 entries, which read as 15 active, 1 `id_invalid`, 1 `duplicate_id` and 2 `url_not_https`
(`conformance/federation_test.go`). No upstream fixture resolves a federation, so the decisions are pinned by 209
proposed vectors in `conformance/proposed/vectors/federation/`, 106 of them marked open.
FD19 to FD26 come from an independent review of the package
([`findings-inbox/federation-review.md`](findings-inbox/federation-review.md)). FD27 to FD32 come from the commands
that use it, `dkcp federation` and `dkcp query --federation-scope declared`. FD27 is pinned by two vectors, FD29 to
FD32 by 10 of the 12 cases of `conformance/proposed/federation/`, and FD28, which needs a trusted key, by
`TestTrustIsNotInherited` in `cmd/dkcp/internal/cli`. FD33 to FD35 come from `dkcp mcp --federation-scope declared`. No
fixture format describes a server (section 14), so the tests in `cmd/dkcp/internal/catalog/federation_test.go` pin them.
One of them compares the server with the query over the 12 cases, and over other dates, limits and budgets.
FD36 is pinned by the cases `governing-manifest-asks-for-more` and `governed-manifest-asks-for-more` there: the direction
of `governs`, and the warning. It is a rule of package `cmd/dkcp/internal/federated`, for the three commands: `TestFloorOf` and `TestFloorOfAnEntry`
there pin it, `TestGovernedAttestationFloor` in `cmd/dkcp/internal/cli` the warnings of the two commands, and
`TestGoverningAttestationIsAFloor` in `cmd/dkcp/internal/catalog` the server.

### State of the earlier findings after implementation

| Finding | State | What the implementation added or corrected |
|---|---|---|
| T6 | confirmed | The tier of a fetched manifest is not known when its entries are read, so the default is one hop and the caller decides per source (FD1). A second number for the depth exists in RFC-0003 (FD2). Trust is not read or changed here: the package returns the digest, the origin and the signature envelope. The commands apply the tier: nothing is fetched for a manifest below `trusted` (FD27) |
| T7 | confirmed | Every request, each redirect included, goes through `federation/netguard`. A test counts the connections a loopback listener accepts when an entry or a redirect names it: none |
| P7 | extended | Bounds on the walk as well as on a file: requests per session with signature envelopes included (100), entries listed per session (1,000), concurrent fetches (4), the signature envelope (64 KiB). The limit of 50 counts attempts (FD4) |
| Q7 | confirmed | The effective date is a parameter and is required; a date is the whole UTC day. An unreadable bound on an entry is never active (FD9) |
| V6 | confirmed | Two of the fixtures without an expected file are federation fixtures; `level3/valid-with-freshness-and-capabilities` reads as `url_not_https` (FD16) |
| R1, R3 | applied | R1: of two entries with one id the first is used (FD10). R3: an unknown `relationship` grants nothing and keeps the floor of C21 (FD13); an unknown `version_policy` is `exact` for a consumer that enforces pins (FD6) |

### New findings

| # | Finding | Resolution in dkcp | Proposed spec change |
|---|---|---|---|
| FD1 | How far a resolver follows the graph has three answers: "the full transitive graph" (`:935`), no traversal below `trusted` (`:4730`), one hop for `declared` scope (`:4196`). Confirms T6 | One hop. The entries of a fetched manifest end in `not_followed` until the caller decides for that source (`Options.Follow`) | A resolver MUST NOT fetch the entries of a manifest it has not rendered at `trusted`; `:935` applies to trusted manifests |
| FD2 | The depth limit is 5 in `SPEC.md:4018` and 3 in `RFC-0003:220`, and neither says how depth is counted | Depth is the number of edges from the primary manifest; default 5; depth 6 is `limit_depth` | One number in §3.6 with the counting rule |
| FD3 | "A visited set of resolved manifest URLs" (`:940`) does not say when two URLs are one manifest, what a redirect adds, or how a primary manifest read from a file enters the set | One identity (lower-case scheme and host, no `:443`, no fragment, path and query as written; an escape is not decoded and its case not changed, a space in the path is encoded); the redirect target is added after its level; without a primary URL, a source with the primary's digest is a `cycle`. Userinfo, a zone, a bad port and a query that cannot be sent are refused | Define the resolved URL, with or without the equivalences of RFC 3986 §6.2.2; forbid userinfo in `url` |
| FD4 | The limit of 50 does not say whether the primary, a failed fetch or a mirror counts; the size and unit limits name "remote manifests" only; "1 MB" has no byte count; no limit names the requests for signature envelopes (adds to P7) | The primary is not counted, every attempt is; a mirror has the same limits; 1 MB is 1,048,576 bytes. One number bounds the requests, envelopes included: `Limits.MaxRequests`, 100 by default | State each, and a limit on requests |
| FD5 | The pin comparison is underspecified: `exact` (text or precedence), `compatible` (a lower minor, major 0), a value that is not a version, an absent `version` | Semantic Versioning 2.0.0 precedence; `compatible` is the same major and no more; `version_pin_invalid` and `version_pin_unverifiable` are not satisfied | Precedence by Semantic Versioning; `compatible` as the caret rule |
| FD6 | A pin is a warning by rule (`:1041`), and an unknown policy is `compatible` (`:763`), so a misspelt `exact` accepts more | Default: the source resolves and carries the outcome; an unknown policy is `compatible`. `Options.EnforcePins`: `version_pin_not_satisfied`, manifest withheld, and an unknown policy is read as `exact` (R3, against `:763`) | A consumer MAY enforce; one that does reads an unknown policy as `exact` |
| FD7 | `local_mirror` has four open cases: the file exists and cannot be used; the entry is in a fetched manifest; the entry is in a mirror; the path leaves the directory | An unusable mirror is not replaced by the `url`, and neither is a `local_mirror` that breaks the path rule or is not text (`mirror_refused`, the same on every system); a fetched manifest's mirror is never read; a mirror's own mirror is relative to it; the path is checked and opened through `os.Root` | Add the cases to the resolution order |
| FD8 | "The manifest URL with `.sig` appended" (`:4580`) breaks with a query or an empty path, and does not say which URL after a redirect or what a failed request means | `.sig` on the path of the final URL. Three states: found, absent (404, 410), unavailable (anything else) | Append to the path of the final URL; an unknown signature state is not `unsigned` |
| FD9 | Supersession: whether a chain is followed, what a consumer does with a cycle, what an unreadable bound means | Only the successor's own window is asked; every entry on a cycle is excluded; an unreadable bound is never active | State each |
| FD10 | The rules for `id` and `url` are validator rules; nothing says what a resolver does with an entry that breaks them | The entry is not fetched and has its own state; the first entry with an id keeps it (R1); the others resolve | A resolver MUST NOT fetch an invalid entry; first id wins |
| FD11 | The spec defines no cache: no directory, no lifetime per `update_frequency`, no conditional request. No media type, no request header | No cache. `GET` with `User-Agent: kcp-client` only. `Content-Type` is recorded, not judged; an unrequested `Content-Encoding` is refused (R6) | Define the cache or call the field a hint; name a media type |
| FD12 | Nothing says which answers are a failure, how many redirects are followed, or where an entry's `auth` credential may be sent | 200 only; 404 and 410 `not_found`; 401 and 403 `unauthorized`; five redirects, each HTTPS and address-checked; no credential is sent; `on_failure` is left to the units | A short list in §14.3 |
| FD13 | An unknown `relationship` is ignored (`:778`), which drops the floor C21 puts on a `governs` edge | Relation `unknown`: `Governs()` is false, `MayGovern()` is true (R3 in both directions). FD36 has the floor | Treat an undefined value as `governs` for C21, or make it a validator error |
| FD14 | `context` labels: letter case and a list of the wrong type are not covered | Compared exactly; a `context` that is not a list of strings matches no environment; skipping by `context` or `archive` is the caller's option | State the comparison |
| FD15 | An id is local to one `manifests` block, and `source_manifest` (`:4120`) is one id: past one hop it does not name a source | A source is its position in the result and its parent's; units stay with their source and are never merged | `source_manifest` as a path of ids, or defined for one hop only |
| FD16 | The suite judges its 15 federation fixtures as documents. The cycle and diamond fixtures hold only the hub; two have no expected file (adds to C1, C5, V6) | A conformance test with asserted totals, and resolution against the manifests the fixtures' comments describe | A resolution family; the format of `resolution.json` is offered |
| FD17 | No order of resolution is given; the corpus example orders by relationship. With a limit of 50 the order decides what is read | Declaration order, breadth first; results in that order | State the order |
| FD18 | The fetch timeout (`:951-952`) does not say what it covers, and nothing says that a manifest must arrive whole. A response can be complete after the timeout, and a body without a declared length can end early and cleanly | The timeout runs to the last byte of the body; a response complete after it is `timed_out`, a session that ended is `cancelled`, for the manifest and its signature file. A body shorter than its declared length is `fetch_failed`. A clean short body is not detected by the fetch: the digest and the signature are what detect it | State what the timeout covers and that a late response is not used |
| FD19 | §7 has a parser reject a file with no `project` or no `units` (`:3695-3700`). §3.6 and §14.3 do not say it for a manifest that was fetched, where a server can answer 200 with any document | `malformed`, for a fetch and for a mirror, with the code `validate` gives (`project_missing`, `units_missing`, `units_empty`). A manifest that only composes needs no units (K18). The other errors of §7 are left to the caller | An answer that §7 rejects is a failed fetch, never a manifest with no units. The same rule, `manifest.Missing`, refuses a file that an include names (K18) |
| FD20 | Nothing says what an entry means whose `version_pin`, `version_policy` or `temporal.superseded_by` is not text or is empty. `:763` covers an unknown value of `version_policy`, and an empty text can be read as one (extends FD6, FD9) | The entry is not fetched: `entry_malformed` with the code of the field. A value that is written and says nothing is never "not set"; `null` is. A text outside the vocabulary keeps the reading of FD5 and FD6. `superseded_by` is read only for a session at a date: a session that asks for every entry whatever its dates (`IncludeAllTemporal`) does not use the field, so there the entry resolves | A field of an entry that is present and is empty or of the wrong type makes the entry invalid; a resolver MUST NOT fetch it |
| FD21 | `local_mirror` that is an empty text: the resolution order knows "present and the file exists" and "absent or the file does not exist" (`:955-957`) (extends FD7) | `mirror_refused` with `local_mirror_empty`; the `url` is not fetched. Where no mirror is consulted (FD7) it changes nothing | An empty `local_mirror` is invalid |
| FD22 | A pin belongs to an entry (`:1027`), and a manifest is fetched once for all entries that name it (`:940-942`). Nothing says what the pins of the other entries do | Each pin is compared with the version that was read and reported at its own entry. A consumer that enforces pins withholds the manifest from every entry that names it when one pin does not hold, whatever the order of the entries | The pin of every entry that names a manifest is compared. For a consumer that enforces, all must hold |
| FD23 | An entry whose `url` redirects to a manifest an earlier level holds: the `url` is not in the visited set, the final URL is (extends FD3) | The source is `already_resolved`, or `cycle` on the path to the entry, and has no manifest or units of its own. A read that failed holds nothing | The visited set is also asked for the final URL of a fetch |
| FD24 | An entry that is not a mapping, or a `manifests` that is not a list, has no `id` to report and no stated consequence (as K17 for composition) | Counted in `Result.Unreadable` (`entry_unreadable`), apart from the entries past a limit. The other entries resolve | A resolver reports that the block could not be read in full |
| FD25 | Nothing says what a redirected request may carry. HTTP clients send the previous URL, its query included, as `Referer`, and user information in the target as `Authorization` (extends FD11, FD12) | No referrer. A redirect to a URL with user information is `refused_redirects` with `redirect_user_information` | A redirected request carries no referrer and no credential; a target with user information MUST be refused |
| FD26 | C15 resolves includes before tiering (`:4755`). Nothing says who does it for a manifest that was reached through `manifests`, or whether its includes count against the limits of the session | The includes are not read. The source resolves with the units the file declares itself and carries the warning `federation_composition_not_read` | Say whether a resolver composes a federated manifest, with which base for a relative `source` and under which limits |
| FD27 | `:4730` forbids traversal from a manifest "below `trusted` tier" to a renderer. For a parser and for `federation_scope: declared` (`:4205`: "MUST fetch all `manifests[]` entries before scoring") no tier is named, and nothing says whether reading a `local_mirror`, which a parser MUST do when the file exists (`:761`, `:955`), is traversal (adds to T6, FD1) | The rule is about the network, for every command: a manifest names a host that is contacted only when its own tier is `trusted` and it has no validation error. Otherwise the entry is `not_fetched` with the cause `fetch_not_allowed`. A mirror is a file of the project and is read at any tier. An entry that may not be fetched does not hold its url, so it cannot keep the entry of a trusted manifest from it (`Options.MayFetch`) | "A consumer MUST NOT fetch the entries of a manifest below `trusted`. It MAY read their local mirrors", in §3.6 and §15.8 |
| FD28 | A mirror "is tiered by its own signature" (T6). Its origin is not defined: the url of the entry is a claim of the hub, and the bytes came from the project (`:761`) | The origin of a mirror is that of the entry's `url` with the evidence class `derived`. A pin on the origin holds for the mirror, and a key with a scope does not make it `trusted`. A fetched manifest has the origin its bytes came from, with the class `fetched` | "The origin of a mirror is that of its `url`, as derived evidence (§16.4)" |
| FD29 | §15.8 applies the filters to the units of a sub-manifest and does not say what happens when its signature fails or it has a validation error | It takes no part: none of its units is a candidate, it is named as missing (FD30), and its own entries are not read. That is what happens to the same manifest when it is queried or served by itself | "A sub-manifest that is refused by itself takes no part, and the response says so" |
| FD30 | Nothing in the response of §15.3 says that a declared manifest took no part. `:4205` assumes that every fetch succeeds, and `:4212-4213` answers as `local` with no error (confirms E3) | The warning `federation_scope_partial` names the manifests with the code of the reason, 10 at most and the number of the rest. When none took part it is `federation_scope_local`. An entry outside its window is not named, because its exclusion is "identical to a sub-manifest with no matching units" (`:828-831`); nor is an entry whose manifest takes part under another id | A `warnings` list in §15.3 with the two codes |
| FD31 | Ids are unique in one manifest (`:1681`). A federated response has units of several, and §15 does not say how a tie is broken across them (`:4136`: "declaration order"), or what an id in `load_order`, `superseded_by`, `summary_unit` or `depends_on` refers to | A reference stays in its manifest. At equal score the local units come first, then those of each entry in the order of `manifests`. One budget and one limit apply to all. `load_order` writes a federated unit as `<manifests id>#<unit id>`, and an excluded unit has `source_manifest` | "The identity of a result is the pair (`source_manifest`, `unit_id`)", and the order of ties |
| FD32 | Results through the bypass of the manifest-level filter "SHOULD carry a `caution` marker" (`:826-827`). Its text is not given, and the result table has `caution` for a `not_for` match only: "Absent/`null` when no `not_for` entry matched" (`:4119`) | `caution: "source_manifest inactive_window"` or `inactive_superseded`, after the text of a `not_for` match and separated by "; ". It does not change the order | Give the text, or make `caution` a list |
| FD33 | `local_mirror` is "a local copy of the remote manifest" (`:761`): a copy of the manifest. Nothing says that the files of its units are copied with it, or where a consumer reads them. `path` is relative to the manifest, so below the mirror's directory another file of the declaring project can be at the path of a unit. A server that returns it gives a file of this project out as the content of another publisher's unit. A runtime re-verifies a declared hash at load time (`:3504-3505`, C12 `:4748-4749`), and `content_hash` is OPTIONAL (`:3510`) | The content of a unit of a mirror is served only when the unit declares a `content_hash` and the bytes of the file below the mirror's directory have it. Without a hash it is refused with `unit_hash_required`, which is known before a read, so a search result and the index carry it as `content_refusal`. Another file is `content_hash_mismatch`, no file is `content_not_found`. The unit stays listed. The file of a unit that the served manifest declares is refused too (`file_of_primary_unit`): the hash of a file can be public, and a mirror beside the manifest must not give out what the manifest hides or limits. No unit gives out a mirror or its envelope (`unit_names_manifest`, TR22) | §3.6: a mirror is a copy of the manifest only; the content of its units is used from the local files only when it has the declared `content_hash` |
| FD34 | `get_unit` takes one id, and the units of two manifests can have the same one (FD31). §4.2a gives an id precedence over an alias in one manifest (`:1717-1719`) and warns of an alias in a hostile federated manifest (`:1727-1729`); nothing orders the names of two manifests | The names go to the manifests in load order: the served manifest first, then the entries as declared. No manifest takes an id or an alias from an earlier one, also not with an id against an alias. Only a source that is active at the date of the request has a name, so an expired or superseded manifest does not keep the id of a unit from its successor. When no source with the name is active, the first one answers with `temporally_unavailable`. A unit without a name is on no path of the server; `dkcp query`, which names a unit by the pair, returns it. As with a hidden unit, such a unit supersedes nothing in an answer of the server | Say how a bridge addresses a unit of a sub-manifest whose id an earlier manifest has. Until then: load order, active manifests only |
| FD35 | "A manifest URL already in the visited set MUST NOT be fetched again" (`:940-942`) is about one session. Two entries can have one `url`, a mirror each and a window each, such as one mirror per year. A server reads the mirrors once and answers for every date | Every mirror is read at the start, whatever the window of its entry. At each request the first active entry with a `url` has the manifest, and the others add nothing, which is what a session at that date gives. When the first one is refused, the second is not used in its place | "The visited set is formed after the temporal filter" |
| FD36 | The direction of the `governs` edge of C21 is not fixed. `:774` says that the declared manifest governs the declaring one ("Sub-manifest contains authoritative policies that govern the declaring manifest"), and the example has a project that declares `security-policies` with `relationship: governs` (`:4970-4973`). But `:355` speaks of "a manifest that `governs` another", as if the governing manifest had the edge, and the guide `guides/gating-restricted-knowledge-with-attestation.md` says so: the validator warns "if you set `propagate_to_governed: true` without a `governs` relationship" (lines 61-62), and its example (lines 121-130) puts the flag and an edge in one manifest, in `relationships`, which is between units of that manifest (`:3612`), as `from: security-policy`, `to: some-team-manifest`. By `:774` the governing manifest has no such edge to find. Nothing says either what "weaker requirements" (`:4801`) are, when `trusted_providers` or `attestation_url` satisfies the requirement ("either is sufficient", `:351`), or what a value that cannot be read means | **Direction:** `:774`, the text that defines the value: the declared manifest S governs the declaring manifest D, and the floor is that of S on D. `relationships` and `external_relationships` relate units and set no floor. An entry whose relationship is not known counts (FD13), and one that is not active does not. **Weaker:** the two fields are two ways to attest, the second one with its trust anchor. D is weaker when S requires attestation and D does not; when S names a way and D names none; and when D names a way that S does not: a provider that is not in the list of S, another `attestation_url`, or the same one with another `attestation_jwks`, where its absence means the TLS certificate (`:354`). Fewer providers, or one of two ways, is not weaker. An S that names no way accepts any. This is asked whether D has a restricted unit or not. **Unreadable:** in S the strictest reading (a flag binds, a list or an address matches nobody), in D nothing declared. **Trust:** S needs no signature, because a floor can add a requirement and never lift one. An S that is not used (failed, invalid, not read, or refused by `--require-trusted`) sets none; that it is missing is reported (FD30). **Consequence:** the warning `governed_attestation_weaker` names both manifests. In `dkcp query` it changes no exit code. In `dkcp federation` it is on the entry and is no finding (CL19): the entry can be used as it is declared, and D is what asks for less. `dkcp mcp` gives it at the date of each request, and `attestation_required` carries `governing_requirements` beside the `agent_requirements` of D. The server serves no restricted content without a credential, whatever either manifest says (M3) | §3.2 and C21: "The governing manifest is the one that a `manifests[]` entry with `relationship: governs` names; the governed manifest is the one that declares the entry", with the definition of weaker of proposal 18, Change G. The guide shows the entry in the governed manifest |

---

## 18. Findings from minimal YAML edits (Y1 to Y5)

Found while writing `yamledit`, the engine that changes one value in a manifest and leaves every other byte as it
was. It is what `dkcp sync` will write with. The evidence, the library decision and the measurements are in
[`findings-inbox/yamledit.md`](findings-inbox/yamledit.md). Over the 158 upstream YAML files, 43,432 scalar
edits, 3,474 insert and delete round trips and 7,703 deletes were verified with no refusal; every edit is checked
by parsing the result again, and an edit that cannot be made exactly is refused with a code.

| # | Finding | Resolution in dkcp | Proposed spec change |
|---|---|---|---|
| Y1 | `SPEC.md:135` requires YAML 1.2, but nothing says what a `%YAML` directive in a manifest means. The Go parser refuses `%YAML 1.2` and accepts `%YAML 1.1`; another library accepts both. So a manifest that states the required version is unreadable by one implementation, and one that states the wrong version is read (adds to P1) | Corrected in `document` (V15): `%YAML 1.2` is read, any other version is `yaml_version_unsupported` and a `%TAG` directive is `tag_directive_unsupported`. `yamledit` refuses a file with a `%YAML 1.2` directive as `parse_error`, because it reads with the YAML library directly; `sync` reads through `document`, hands `yamledit` the same bytes with the directive as 1.1, and puts the directive back in the result | "A manifest MAY begin with `%YAML 1.2`. A parser MUST reject any other `%YAML` version." |
| Y2 | What a plain scalar resolves to differs between YAML 1.1 and 1.2 readers, and real parsers mix the two: `2026-02-28` is a timestamp in one and a string in another, `1.10` is a float. The upstream files quote every date (236 of 236); 43 of 134 `version:` values are plain (adds to P1) | Field types come from KCP, never from YAML: a field is read from the scalar's source text (P1), so the reading does not depend on the resolver | Require quotes for dates and versions, or state that a field is read as text whatever YAML resolves |
| Y3 | A tool that updates a manifest (hashes, dates) changes bytes a signature covers, and nothing says which bytes a tool may change. A rewrite through a YAML serialiser reorders keys, drops comments and changes quoting (relates to T1, T2) | An edit changes only the bytes of the node it names. Anchors, aliases, merge keys, tags and comments inside a replaced collection are refused, never guessed at | A note in the signing section: an updating tool SHOULD preserve every byte it does not mean to change, and a manifest is signed after the last edit |
| Y4 | A value written by one tool must be read the same by every reader: a new string that looks like a boolean, a number, a date or null must be quoted. The spec does not say how a tool writes a scalar | A written string is quoted whenever a YAML 1.1 or 1.2 resolver could read it as another type (`no`, `off`, `1_000`, `2026-02-28`, `~`) | A sentence in §2.1 on writing: quote any string that a YAML 1.1 or 1.2 core resolver would not read as a string |
| Y5 | A block scalar that ends the file without a final line break changes meaning when a line is added after it (its chomping changes). No rule requires a final line break | Such an edit is made only when the result is exact; one case is one byte from a round trip, by rule, and is documented | "A manifest SHOULD end with a line break" |

**Fixtures.** Y1 is pinned by the four pairs in `conformance/proposed/fixtures/yaml/` (V15). Y2 and Y4 are pinned by `yamledit`'s
tests (295 named cases); proposed vectors for writing a scalar follow with `sync`.

---

## 19. Findings from the commands (CL1 to CL20)

Found while building `dkcp validate`, `hash`, `keygen`, `sign`, `verify` and `query` on the packages `manifest`,
`validate`, `integrity`, `signature` and `query`, and `check` and `init` on `drift` and `scaffold`. The full evidence, the decisions that are not findings and the places
where a core package made a command awkward are in [`findings-inbox/cli.md`](findings-inbox/cli.md). The envelope
of §16.2a held: a signer and a verifier can be built from it with no question left about the file. The findings
are about what stands around it.

| # | Finding | Resolution in dkcp | Proposed spec change |
|---|---|---|---|
| CL1 | The duty to keep hashes fresh is given to a product, not to a role: "The `kcp sign` command computes or refreshes `content_hash` for declared units before signing" (`SPEC.md:3507-3508`), with no MUST. The rule that follows from `SPEC.md:3471-3472`, that a signature over a stale digest signs a false statement, is nowhere stated (instance of S4, R4) | `dkcp sign` never changes the manifest. It verifies every declared `content_hash` first and refuses when one does not verify (`content_hash_not_fresh`, exit 1); `--allow-invalid` does not lift this. It also refuses to write the envelope into a hashed unit (`output_in_hashed_unit`) | "A signer MUST NOT sign a manifest in which a declared `content_hash` does not match the content at `path`. A signer MAY offer to recompute declared hashes first." Name no command |
| CL2 | `SPEC.md:3508` says a validator "recomputes and compares"; §7 (`SPEC.md:3664-3704`) has no condition for a hash that does not match, and §4.21.2 gives the effect at render and load time only (`SPEC.md:3497-3502`). No fixture has unit files (adds to V1, T4) | `dkcp validate` applies the static rules and reads only the manifest; with `--check-files` it compares the manifest with its directory (F1 to F11), and a hash that does not match is an error. `dkcp hash --check` is the comparison of the hashes alone | In §7, for a validator given the manifest's directory: a declared `content_hash` that does not match is an error with the reason `content_hash_mismatch`; a missing `path` stays a warning |
| CL3 | Verification has no result of its own, only a tier, and a tier needs an allowlist and an origin (`SPEC.md:4528-4531`). "Verified candidate" (`SPEC.md:4634`) is used and not defined as an output. A tool asked "is this signed by this key?" has no specified answer | `dkcp verify --key` answers `verified`, `not_verified` or `no_verdict`, never a tier. A signature is verified only when it is a verified candidate and its algorithm and public key equal a key given on the command line. Without `--key`: no verdict, exit 1 | Define the verification result in §16.2a apart from the tier (candidates, each `verified`, `failed` or `unsupported`), and the tier as a function of it, the allowlist and the origin. A verifier with no allowlist MUST NOT report a tier |
| CL4 | The format of a published public key is not defined: `signing.verification_url` is where "the signing key or JWKS can be retrieved" (`SPEC.md:301`), while every other part of the spec carries a key as base64 of the DER SubjectPublicKeyInfo (`SPEC.md:4586`) (adds to SG2, T5) | `keygen` prints the three fields of an allowlist entry and writes a PEM block of type `PUBLIC KEY`; `verify --key` reads that block or the bare base64 string and nothing else | One of two forms of the same bytes: the base64 string of `public_key`, or a PEM `PUBLIC KEY` block. Remove "or JWKS", or define the mapping from a JWK to each registry row |
| CL5 | Two key ids: `signing.key_id` inside the signed bytes ("Consumers join this against their local allowlist", `SPEC.md:302`) and the envelope's `key_id`, "not covered by the signature" (`SPEC.md:4584`), which the allowlist binding uses (`SPEC.md:4634-4636`). Nothing relates the two | `sign` writes the envelope's `key_id` from `--key-id`, else from the manifest's `signing.key_id`, else derived from the public key; it warns when the first two differ (`key_id_differs_from_manifest`). `verify` matches on algorithm and public key | The envelope's `key_id` is the join key; `signing.key_id`, when declared, SHOULD equal it; a validator given both SHOULD warn when they differ |
| CL6 | Nothing says whether a signer validates what it signs: a manifest that §7 requires every parser to reject (`SPEC.md:3695-3704`) can carry a valid signature (instance of R1) | `sign` validates first and refuses an invalid manifest (`manifest_invalid`, exit 1) unless `--allow-invalid`. A manifest over the reader's size limit is always refused (`too_large`) | "A signer SHOULD refuse to sign a manifest that its own validator rejects" |
| CL7 | Strict validation, diagnostic codes, positions and exit codes exist in the tools and not in §7, which has two lists (`SPEC.md:3664`, `SPEC.md:3695`) and no output form (instance of R1, C3) | Exit code 0 valid, 1 invalid, 2 could not run. `--strict` raises the six warnings for input that breaks a MUST and fails on any other warning. Every diagnostic has a code; [`diagnostics.md`](diagnostics.md) lists them | Define strict validation in §7, and give each condition of §7 a reason code |
| CL8 | A manifest that declares `signing.enabled: true` (`SPEC.md:299`) with no envelope beside it is `unsigned` unless the consumer pinned its origin (`SPEC.md:4530`, `SPEC.md:4534-4537`). Removing the `.sig` file downgrades it silently (relates to T3) | `verify` answers `not_verified` with `envelope_missing` (exit 1) whenever there is no envelope; a symbolic link to nothing at the envelope's place is `file_unreadable` (exit 2), not "no envelope" | A verifier that finds no envelope for a manifest that declares `signing.enabled: true` SHOULD warn. The tier rule stays |
| CL9 | Adds one point to T1, which has the word "canonical" in `manifest_hash` (`SPEC.md:298`): the value is written inside the manifest (`SPEC.md:283-285`), so it is part of the bytes it would have to cover, and no tool can compute or verify it with raw bytes either | No command computes or checks `manifest_hash`. `dkcp hash knowledge.yaml` prints the digest of the file's bytes, which is another thing | With T1: remove the field, or define it as carried outside the manifest and as the hash of the raw bytes |
| CL10 | A key id may hold any character and has no longest length: the envelope's `key_id` is a "string, non-empty" (`SPEC.md:4584`), strict parsing rule 5 refuses only an empty one (`SPEC.md:4605-4606`), and the value is "not covered by the signature" (`SPEC.md:4584`). It is the join key of the allowlist (`SPEC.md:4634-4636`) and is shown to people (`SPEC.md:4681`) (adds to CL5) | `signature.CheckKeyID` is the rule for a key id dkcp writes: 1 to 256 bytes of valid UTF-8, no control character, no character that is not shown (format characters, the bidirectional controls among them, and variation selectors), no white space at either end (`key_id_invalid`). `signature.ParseEnvelope` still reads every non-empty key id, as rule 5 has it. Every command escapes a key id it prints | Give `key_id` a form in §16.2a and §4: a MUST for a signer, a SHOULD-warn for a verifier, so existing envelopes stay valid |
| CL11 | §7 knows a manifest that is accepted (`SPEC.md:3664`) and one that is rejected (`SPEC.md:3695`). A validator that compares hashes (`SPEC.md:3508`) and stops at a limit has done neither (adds to F10, CL7) | `dkcp validate --check-files` has a third verdict, `incomplete`, with `file_checks_skipped` and exit code 2. An error that was found is `invalid`, exit 1, whatever was left out | In §7: "A validator that did not evaluate every condition it was asked to evaluate MUST NOT report the manifest as valid; it reports that the validation is incomplete, and why" |
| CL12 | §15 does not say that a query is over the composed manifest. §3.11 only orders resolution before trust tiering (`SPEC.md:1237`). A processor that reads the file alone gives an answer that looks complete and misses the units of the includes | `dkcp query` resolves the composition and queries the composed manifest; a result names its manifest in `included_from` (MC10). A composition that fails is no answer: exit code 2 with the code of the error, because the exit code 1 says that no unit fits the question | In §15.1: "A query is evaluated over the composed manifest (§3.11). When the composition fails, the query is refused. A processor that does not resolve composition MUST say so in its response when the manifest has includes" |
| CL13 | A filter applies "if set" (`SPEC.md:4075-4076`); whether `sensitivity_max: ""` is set is not said. Nor is what a `terms` list of empty strings, or a question with no term in it, asks for (`SPEC.md:4054`, `SPEC.md:4074`). An unset variable then removes a ceiling, or returns the first five units for a question that was lost (adds to Q10, Q12) | `dkcp query` refuses an empty filter value (`usage_error`) and a question or `--term` without a search term (`no_search_term`), exit 2. The package refuses an empty text in a JSON request (`request_invalid`) and drops an empty term | In §15.2: "A string field that is present and empty is an error, and so is a `terms` list whose entries are all empty" |
| CL14 | A result has the unit's `path`, which "avoids a second lookup" (`SPEC.md:4115`), and not its `access` (`SPEC.md:1646`). A consumer that loads the path never sees `access: restricted` (adds to Q10) | The response as the spec has it; the help of `dkcp query` says that a result is not a statement that the unit may be loaded | Add `access` to the result of §15.3, REQUIRED when it is not `public` |
| CL15 | Nothing says when a manifest has drifted from its files. A missing `path` MUST NOT be "a parse error" (`SPEC.md:1758-1759`), a document that no unit names has no rule, and a unit over its `max_age_days` is stale for an agent (`SPEC.md:1076`) and says nothing to the author (adds to CL2, CL7) | `dkcp check` is a question of its own, with exit code 1 for drift: every field `dkcp sync` would change, a missing file, a file that the scan finds and no unit covers, a stale unit, a dangling reference, a signature file that does not cover the manifest. A path that names a file on some platforms only is a missing file. Content that was not read is no answer (exit code 2), and warnings alone give the verdict `warnings`, not `clean`. `dkcp validate` keeps the severities of the spec | A section on tools for authors that lists these conditions, apart from the conditions of a parser |
| CL16 | A signature covers every unit (`SPEC.md:3470-3472`), and nothing lets a manifest say that a unit is a proposal of a tool that no person has read. A signer cannot know, and a reader takes the signature as a statement about all of it (instance of S4, adds to SY1) | `dkcp sign` refuses a manifest with a unit that has `x-dkcp-review` (`units_not_reviewed`, exit 1). `--allow-unreviewed` signs it with a warning | With the field of SY1: "A signer SHOULD NOT sign a manifest with a unit that is not confirmed" |
| CL17 | `intent` is REQUIRED (`SPEC.md:1632`), and an implementation that has no useful intent "SHOULD omit the field rather than populate it with the file name or path" (`SPEC.md:2312-2313`). A generator cannot follow both: without the field the manifest is invalid | `dkcp init` always writes an `intent`: the first heading as a question, and for a file without a heading a question that names the path. The review marker says what it is worth | "`intent` is REQUIRED. A tool that has no useful intent for a file MUST NOT add a unit for it, or MUST mark the unit as not confirmed" |
| CL18 | A unit without `discovery` is `verified` (`SPEC.md:3290-3291`), and no `source` is for a unit that a tool made from the files of the project (`SPEC.md:3293-3301`). A generated unit therefore claims the most, or names a source that is wrong | `dkcp init` writes no `discovery` block, because each value would be untrue, and marks the unit `x-dkcp-review: scaffold`. A reader that does not know the marker takes the unit as verified | A `source` value for "generated from the files of the project", used with `verification_status: declared` |
| CL19 | A tool that reports on a federation has several outcomes that are not a failure of the manifest: not asked for, not active, not followed. The spec gives warnings and no verdict (`SPEC.md:1027-1045`) | `dkcp federation` exits 1 when an entry cannot be used as it is declared (its id, url, mirror or version pin), or its manifest or the hub is malformed, invalid or has the tier `failed`; 2 when nothing was found and a manifest that was asked for was not read (not found, timed out, refused by the tier, a limit); 0 otherwise. An entry without a mirror is asked for with `--fetch` only | None. The list of states (FD18) is what a spec can share |
| CL20 | "Implementations MUST fetch all `manifests[]` entries before scoring" (`SPEC.md:4205`). A command that did so would contact hosts because of a flag that is about the scope of the answer (adds to T6, CL12) | `dkcp query --federation-scope declared` reads local mirrors; the network needs `--fetch` too. An answer without results that lacks a declared manifest is no answer, exit code 2, because the unit may be in the manifest that was not read. With results it is exit code 0 with the warning | "Implementations MUST read the entries they are allowed to read before scoring, and MUST name the ones they did not" |

**Exit codes (adds to CL7).** The commands follow one rule: exit code 1 is the answer "no" about what the command
was asked about (the manifest, its envelope, the content its hashes cover, a question), and an input over its size
limit is such an answer; exit code 2 is no answer (wrong arguments, a file that is missing or cannot be read, a key
file that cannot be used, a file that cannot be written, a limit that ended the work early). For a query the
manifest is what the question is asked of, so a manifest that is refused is no answer there. `dkcp sync` and
`dkcp check` ask whether the manifest agrees with its files: a change or a value that is not true is a "no", also when
other files were not read, and a file that was not read is no answer when nothing else was found. `dkcp federation`
follows the same order for the manifests it reads (CL19). That holds for a
file over its size limit too, whether or not it has a declared hash. `validate --check-files`, `hash --check` and `sign`
are asked about the declared hash itself, and for them such a file is a "no". `sync --write` writes nothing when a file
was not read. A spec that defines a
validator's and a verifier's output should state the same split.

**Fixtures.** None in `conformance/proposed/`: each of these needs unit files or key files beside the manifest,
which the validation pairs cannot carry. The cases are the rows of `TestExitCodeRule`, the round trips of
`TestRoundTripEveryAlgorithm` and the golden files under `cmd/dkcp/internal/cli/testdata/`. CL11 to CL13 are pinned
by `TestValidateCheckFilesNeverSaysValidWhenALimitCutItShort`, `TestQueryCompositionCases` and
`TestQueryRefusesAnEmptyFilter`; the query cases of section 4 are also run through `dkcp query`
(`TestQueryEqualsThePackageOnTheProposedCases`). CL15 is pinned by the tests of `drift`, CL16 by
`TestSignRefusesUnreviewedUnits`, CL17 and CL18 by `TestBuildGolden` in `scaffold`. CL10 is pinned by
`TestCheckKeyID` and `TestSignAppliesTheKeyIDRuleAndTheParserDoesNot` in `signature`, CL19 by
`TestFederationExitCodes`, and CL20 by `TestQueryDeclared` and `TestFederationFetchesOnRequestOnly`.

---

## 20. Findings from `sync` (SY1 to SY15)

Found while writing `sync`, the package that keeps the computed fields of a manifest true: `content_hash`,
`hints.size_bytes`, `hints.token_estimate`, the two sums in the root `hints`, and `updated`. The full evidence is in
[`findings-inbox/sync.md`](findings-inbox/sync.md).
`conformance/proposed/vectors/sync/sync.json` pins them: 30 vectors, each a small tree with a manifest in it, a clock,
and the complete list of changes. `conformance/proposed/vectors/sync/authored.json` pins SY14 and SY15 with 10 vectors:
the units after a tool added a summary or changed search terms. SY11 to SY13 are about the commands and have no vector:
they are pinned by `TestAcceptRefusals`, `TestAcceptDigest`, `TestSyncWarnsAboutTheSignature` and
`TestAcceptWarnsAboutTheSignature`.

**The digest rule holds.** Over the tree of the specification repository at `v0.34.0`, `sync` reproduces all 27
hashes that its own `knowledge.yaml` declares, and none is refreshed. All 27 are files. The one upstream manifest with
a hash on a directory (`experiments/rfc-0018-render/fixtures/legit-hashed-dir.yaml`) holds a placeholder, so that half
of the rule (`:3490`) is confirmed by the vectors of T4 only.

| # | Finding | Resolution in dkcp | Proposed spec change |
|---|---|---|---|
| SY1 | "`kcp sign` computes or refreshes `content_hash`" (`:3507`), and `validated` is the day "a human last confirmed the content" (`:1639`). A refresh makes the hash of unread content true, and nothing in the manifest then says that the content changed after it was confirmed: the one signal, the mismatch, is gone (relates to A4) | A refresh of a hash that did not match sets the extension field `x-dkcp-review: changed` on the unit. `validated` is never written. A marker that is there is neither replaced nor removed; when its value is not one dkcp knows, the hash is not refreshed (`sync_review_marker_unknown`). For a file without a hash a declared `size_bytes` that differs is the same evidence: a sync sets the marker, and `accept` refuses the unit. A change that keeps the size of a file without a hash, and any change of a directory without one, stays invisible | A field that says a unit is not confirmed since its content changed, and: "A tool that refreshes a `content_hash` that did not match MUST NOT change `validated`, and MUST record that the content changed" |
| SY2 | Which units a tool hashes is said only for "declared units" (`:3507`). RFC-0019 §3.2 calls a directory with volatile files "not a suitable hash target"; the spec leaves that out (adds to T4, F2) | Policy `all` (default) adds a SHA-256 hash to every unit it can read, policy `existing` refreshes declared ones; the declared algorithm is kept. Never added: a hash of content that includes the manifest or its signature file, of a directory with `.git`, `.hg` or `.svn` at its top level, or of a directory whose unit does not say that a directory is meant | Move the sentence of RFC-0019 §3.2 to §4.21, and: "A tool MAY add `content_hash` to units that declare none" |
| SY3 | `size_bytes` is the "raw file size" (`:2581`) and is not defined for a directory (adds to F8) | The sum of the sizes of the files the directory digest covers (`:3490`), so hash, size and estimate describe the same bytes | "For a directory, `size_bytes` is the sum of the sizes of the files that §4.21.1 lists" |
| SY4 | `token_estimate` is "approximate" and an `estimated` one a "rough heuristic" (`:2579-2580`), with no formula. RFC-0017 uses characters divided by four, rounded down, at least 1, for the same quantity in the usage log | Bytes divided by four, rounded up; an empty file is 0. Bytes need no decoding, exist for every file, and never give less than characters do for a file that is not empty. Q4 uses the same formula for a missing estimate | Name one formula for `estimated`: `ceil(size_bytes / 4)` |
| SY5 | Nothing says who may overwrite a `token_estimate`. The default method is `estimated` (`:2580`), so a number counted with care and written without a method reads as a heuristic. A `measured` estimate does not say of which content, so it goes stale unseen (RFC-0006 open question 1) | An estimate with no method or `estimated` is computed again, and the method is written. Any other method is never overwritten: it is reported as `sync_estimate_kept`, and as `sync_estimate_stale` when the hash, the size or the marker shows that the content changed | "A tool MUST NOT replace a `measured` estimate with an estimated one, and SHOULD report it when the content changed" |
| SY6 | `total_token_estimate` is the "sum of all unit `token_estimate` values" (`:2710`). With units that have none the sum is too low, and a reader cannot see that; with none at all it would be 0 (relates to Q4) | The sum of the values there are, with `sync_total_incomplete` (info) when a unit has none. With no estimate at all the field is left as it is (`sync_total_not_computed`), because 0 says that the manifest is free | "A unit without an estimate adds nothing. A tool omits the total when no unit has one", and a validator SHOULD warn when units lack one |
| SY7 | `unit_count` is the "total number of units declared in this manifest" (`:2711`). Not said: whether a later unit with a used id counts, and what counts under `composition` | A repeated id is not counted (first wins, §7); its own computed fields are kept true all the same. Only the units in the manifest's own `units` are synced and counted; included units and overrides are not touched, and `sync_composition_not_synced` (info) says so | "The number of entries in `units` of this file, before composition, without repeated ids" |
| SY8 | `updated` is the date "when this manifest was last modified" (`:208`). Not said: whether a tool's change counts, and in which time zone (relates to Q7) | The UTC date of the clock, written only when the run changed another field. A run with nothing to change leaves the file as it is, byte for byte | "In UTC. A tool that changes the manifest sets it; a tool that changes nothing else MUST NOT" |
| SY9 | A declared hash that cannot be computed again has no rule: the file is missing, the path leaves the directory or is ambiguous, or a limit was reached (adds to F1, F6) | The unit keeps every value it has and is reported (`sync_unit_skipped`); it gets no marker. The other units are synced. When content was not read at all, neither `sync` nor `check` says that the manifest is in sync. A manifest that is invalid without looking at a file, a URL as `path` included, is not synced at all | "A tool that cannot compute the digest MUST leave the declared value and report the unit" |
| SY10 | A refresh in a checkout with converted line endings writes a hash that matches nowhere else (adds to T2) | The hash of the bytes on disk is written, and `sync_content_crlf` (warning) names the unit, for every hash written over a text file with CRLF | As T2: hashes are made on a checkout without conversion |
| SY11 | `validated` is the day "a human last confirmed the content was accurate" (`:1639`). Not said: of which content, and by what act a tool may write it. A date and a hash that stand side by side need not be about the same bytes (adds to SY1) | `dkcp accept` is the one command that writes `validated` and removes the marker, for units a person names, or all that are marked with `--all`. It refuses when the content is not that of the declared hash, so the date and the hash are about the same bytes; the hash is refreshed by a sync first | "A tool MUST NOT write `validated` except on the instruction of a person, and MUST NOT write it on a unit whose content does not match its `content_hash`" |
| SY12 | A tool that changes one field makes the signature file false, and nothing says who has to notice. A reader sees a broken signature, which is also what tampering looks like (relates to CL8) | `dkcp sync` and `dkcp accept` warn with `signature_stale` when there is a signature file; it is neither removed nor made again. `dkcp check` compares it with the bytes of the manifest | "A tool that changes a signed manifest MUST say that the signature has to be made again, and MUST NOT leave the impression that the file is still signed" |
| SY13 | A confirmation is a day and stands beside a hash, and nothing says that the person read that content: a file that changes and is synced between the reading and the act is confirmed unread (`:1639`, adds to SY11) | `dkcp accept --hash <digest>` takes the digest of what was read and refuses other content (`accept_digest_mismatch`). `dkcp sync` and `dkcp check` show the digest. Without the flag the gap stays | "A tool that records a confirmation SHOULD bind it to the digest of the content the person was shown" |
| SY14 | A summary is a unit of its own (`:2585-2587`), and a query returns it in place of its original (`:4150`). Not said: that it has the limits of the original. The summary of a restricted document that declares no `sensitivity` is open, and it says what the document says (relates to Q5) | `dkcp summarize` copies every field of the original that may limit it to the summary unit, one it does not know included, and `authority_level`, which is a ceiling and grants nothing (`:3588`). A summary whose copies differ is not refreshed (`summary_limits_differ`). `discovery` is not copied, because the summary has the block of a draft, so a document that it withdraws (`verification_status: deprecated`, `:3288-3289`) has no summary (`summary_not_supported`). Open: a summary has no `validated` of its own, because only a person writes it, so `exclude_stale` leaves a stale document out and returns its summary | "A unit with `summary_of` is stale, withdrawn or expired when the unit it names is", "A unit with `summary_of` MUST NOT be less restricted than the unit it names", and a validator warning for one that is |
| SY15 | `discovery` says how a unit was discovered and how sure one is of it (`:3223`, `:3262-3266`), for the unit as a whole. Not said: how a unit is declared of which a person confirmed most fields and a tool wrote one. Without a block the unit is read as `verified` (`:3290`), so a changed field is covered by a confirmation that nobody gave it (relates to SY11) | The lowest claim counts for the whole unit. `dkcp tune` changes `triggers` and `not_for` only, and the unit gets the `discovery` block of a draft (`declared`, `llm_inference`, 0.6) and the marker `x-dkcp-review: draft`; the output says that the unit was not marked before. The text of a summary is such a field: `dkcp summarize` marks its unit in the same way whenever the text is not the one a person accepted, and leaves the document unsent when somebody else wrote the `discovery` block or the marker of that unit | "`discovery` describes the least certain field of the unit. A tool that changes a field of a unit MUST NOT leave a `discovery` that claims more than the tool can" |

**Not decided by a rule of the spec, and only by dkcp:** a manifest that the new fields would take over the size limit
for a manifest (1 MiB) is refused with `sync_result_invalid`, because no reader with that limit would accept it (P7).

---

## 21. Findings from the interoperability report (IR1 to IR5)

Found by asking dkcp and the reference tools the same questions: the validation of 145 manifests, the parsed values
of 144, 88 queries, 88 signature envelopes, 33 content hashes and 46 compositions. The report is
[`interop-report.md`](interop-report.md). It is generated, lists every answer that differs, and names for each the
finding that explains it. This section has the causes that the register did not have.

**What is the same.** All 88 signature results and all 33 digests, also for the manifests that one implementation
signed and the other verified, in both algorithms and with two signatures in one envelope. Two implementations
written apart from each other read RFC-0032, RFC-0033 and §4.21 alike.

**What explains the queries.** For the 30 questions, three findings together give exactly the units, the scores and
the match reasons that each reference tool returned: how the question becomes terms (Q12), how a term is counted
(Q1), and that the CLI has no filter for deprecated units (Q6). `TestQuestionsDifferOnlyByThreeFindings` computes the
tool's answer from the three and finds no other cause.

| # | Finding | Resolution in dkcp | Proposed spec change |
|---|---|---|---|
| IR1 | Includes inside an included manifest. A circular include "MUST be detected and reported as a manifest error" (`:1263`), without a condition, while recursive composition is a Level 2 feature (`:1286-1287`) that RFC-0014 only recommends: "MUST detect cycles if implemented" (`RFC-0014:290`). The reference CLI resolves the includes of the first manifest and not theirs, and its output does not say so: with five levels it returns 2 of 6 units, and for a cycle of two manifests it returns both units and no error (adds to K10, K11, C1). Nothing tells a reader of a composed manifest that a part is missing | Nested includes are resolved, to a depth of 5, and a cycle is an error | The rule at `:1263` gets the condition of the RFC, and: "A consumer that does not resolve the includes of an included manifest MUST report that it did not." |
| IR2 | A reference to a unit that is declared later. §7 warns for a `contradicted_by` that names "an unknown unit" (`:3685`), and the example of §4.18 has two units that name each other (`:3314-3328`), so one of them names a later unit. The reference CLI checks `summary_unit`, `chunk_of` and `contradicted_by` while it goes through the units and warns for that example, for upstream's own `examples/hints-and-chunking` and for the fixtures `level2/valid-with-hints` and `level2/valid-with-discovery`. It checks `depends_on` after all units are read and does not warn there | A reference is checked against all units of the manifest | One sentence in §7: "The order of units has no meaning for a reference." The two fixtures state that no warning is expected |
| IR3 | How many diagnostics one mistake gives. A cycle in `superseded_by` "MUST be detected and reported as a manifest error" (`:3568`): dkcp reports one error for a cycle of two units, the three reference validators report two. After a unit without an `id` the Java validator goes on with the next unit; dkcp also reports the other conditions of that unit (adds to CL7) | One error for a cycle, at the unit that is first in the file. A condition is reported wherever it holds | With the output form that CL7 asks for: a cycle is one diagnostic that names its members, and a validator reports every condition it can evaluate |
| IR4 | A validator "SHOULD warn when `deprecated: true` is declared but no other unit declares `supersedes`" (`:2838-2839`), and `version` "follows Semantic Versioning 2.0.0" (`:3657`). Neither is in the list of §7 (`:3668-3692`), and none of the three reference validators warns. Upstream's own manifest has the version `0.21` (adds to V1) | `deprecated_without_successor` and `version_not_semver`, both warnings | The list of §7 holds every condition for which the spec asks for a diagnostic |
| IR5 | An alias in a query. An implementation of search "MUST also match against declared aliases" (`:1722-1723`). The scoring table of §15.4 has no row for an alias (`:4129-4133`), and the reference CLI, which has the table, does not find a unit by its alias; the bridge does (adds to E13) | An alias match scores 1, in the same field as `id` and `path` | The table: "+1 per term in `id`, `path` or `aliases`" |

**Fixtures.** IR1 is pinned by the composition cases `depth-five-allowed`, `cycle-is-an-error` and
`cycle-members-in-stable-order`, IR2 by the pair `references/forward-reference`, IR4 by
`deprecated/without-successor`, and IR5 by the query cases `score-alias-*`. IR3 has none: the format of a pair has no
key for the number of errors. The upstream fixture `level2/invalid-temporal-superseded-cycle` passes with one error
or two.

**Limits of the comparison.** The proposed signature vectors for points the text leaves open (SG3 to SG7) are not
asked of the reference. The trust tier that `kcp render` gives with an allowlist is not compared, and seven
composition cases are not asked; the report names them. The answers of the Python and Java bridges are not recorded.

## 22. Findings from `render` (RD1 to RD26)

Found while writing `render`, the trusted render of SPEC §16, from the text of the specification and RFC-0018. The
letters are RD because R1 to R6 are the rules of section 1. The full evidence, and the list of the cases of upstream's
render experiment, is in [`findings-inbox/render.md`](findings-inbox/render.md).
`conformance/proposed/vectors/render/render.json` pins them: 48 vectors, 30 of them open.

RD2 and RD3 matter most: a render that follows the text exactly tells an agent less than the manifest does about
whether a unit still holds and who may see it.

| # | Finding | Resolution in dkcp | Proposed spec change |
|---|---|---|---|
| RD1 | A unit that may not be loaded is rendered as a pointer (`:4712-4719`, `:1273-1279`, C17), and the output has no place for the reason | `sanitization.pointers` counts the pointers by reason; the `--json` report has every reason of every unit | A `reason` on the unit, with a closed list |
| RD2 | The render schema has no `temporal` and no `deprecated`, §16 does not mention validity, and a render has no clock (`:4510`): an expired policy is rendered as `load_eligible: true` | The instant is an option and is recorded (`render.as_of`). Expired, superseded and deprecated units are pointers; without an instant, so is a unit whose window would have to be judged | "The evaluation date is an input of the render and is recorded in it"; units not active at it, superseded or deprecated are not load eligible |
| RD3 | `sensitivity` is not in the schema either, so a confidential unit goes into every session; for `access` there is only C19 (`:4783`) | Confidential and restricted units are pointers unless the consumer sets a ceiling; above a ceiling a unit is left out as a whole, with the relationships that name it. `access` follows C19 | Both rules in §16.3; `sensitivity` in the schema |
| RD4 | C15 and C17 (`:4755`, `:4767`) do not say whether a grant in an included manifest counts, what `fields_in` counts, or how to render units whose ids are known only from bytes that failed their pin (K15) | The composed units are rendered under the tier of the composing file. An included unit is eligible only in a trusted manifest through verified includes; a grant in an include does not count; a failed include refuses the render | "A grant counts only in the composing file"; define the counts and paths of a composition |
| RD5 | Only `intent`, `triggers` and `not_for` are linted; `project`, `publisher`, `contact` and others are text of the same author | Every string is linted, and an identifier, a vocabulary word or a URL must have that form | "The lint applies to every string of the output" |
| RD6 | No rule on control, bidirectional and invisible characters or on length (adds to A9) | Such a text is quarantined (`unsafe_characters`); a text over 2,000 code points is dropped and never cut; every string of the output is quoted and escaped | The character classes and a limit in §16.3 |
| RD7 | A list is one leaf and gets one digest, of bytes that are not named | One flagged entry withholds the list; the digest is that of its JSON array | The same |
| RD8 | A quarantined field is `held_for_review`, and the unit can be loaded all the same | The unit is a pointer until the field passes | Say so in §16.3 |
| RD9 | Leaf counts are open for null, empty values, lists of mappings and wrong types | Null is not written; an empty value is one leaf; a list of mappings counts its leaves; a wrong type is one | The same table |
| RD10 | The reasons for a drop occur in examples only | Six more reasons, listed in the inbox | A closed list |
| RD11 | SPEC.md does not name the render schema file; RFC-0018 shows version 0.1 and the file is 0.3; the members a renderer adds and the meaning of `render.kcp_version` are not defined | The file at the tag; `kcp_version` is the manifest's | Name the file; publish a schema of the output |
| RD12 | `key_source` and `source.path` hold paths of the consumer's machine, so equal inputs give other bytes (C1) and agents read a home directory | Only the last element of a path is written | No directory in the output |
| RD13 | A granted skill is "bounded by its declared `action_scope`" (`:4718`), and the schema drops it | As the spec says; the drop is on record | `action_scope` in the schema |
| RD14 | The path of a dropped field repeats a key the author chose | Only a plain name that is no instruction is repeated; else a digest | The same |
| RD15 | C17, C22 and C25 ask for warnings and the output has no place for them | Standard error and the `--json` report | A `warnings` list, or a sentence that they are not in the output |
| RD16 | `content_verified` has no value for "could not be checked" and is asked for at `trusted` only (`:3504`) | `mismatch` with `observed: unreadable`; at every tier, also for pointers | The same |
| RD17 | Duplicate ids and long trigger lists are not mentioned for a renderer | First wins (§7), the later unit is dropped; the effective triggers (§4.9) are rendered and the cut is recorded | The same |
| RD18 | Whether an invalid manifest is rendered is not said; the experiment of RFC-0019 renders units without the required `audience` | What can be read is rendered, with a warning | Say so |
| RD19 | At the tier `failed` no file is written (`:4512`), and the file of the last good render stays | It stays unchanged; `dkcp render --check` renders again and compares, which is C10 | Say what happens to it |
| RD20 | §16 does not say that a unit an agent may not read is a pointer: `authority.read: denied` (`:3187`), `indexing: none`, "No AI access whatsoever" (`:2481`), a `deny` of `read` (`:2495`), and `delegation.max_depth: 0`, "only the resource owner may access the unit" (`:529`) | A pointer with the reason `unit_read_denied`, at every tier and through an include; no option lifts it. `manifest.LoadLimits` is the one place that reads these fields, for the render, the MCP server and `author`. An `allow` list without `read` is no denial | "A unit that denies reading is not load eligible" in §16.2 and C17 |
| RD21 | Approval has three spellings: `authority.read: requires_approval` (SHOULD, `:3186`), `delegation.human_in_the_loop.required` (MUST, `:539`) and the restriction `human-approval-required` (MUST, `:685`); a render has no place for one | A pointer with the reason `unit_approval_required`. As a ceiling clears a sensitivity, `--approved-unit <id>` clears one unit of the manifest or of its includes, as in the MCP server, and the render records it in `render.approved_units`. An id that names no unit refuses the render | One reason for the three, and a field that records who approved |
| RD22 | A render is read by any agent, and its schema has no field for `compliance`, so the restriction is lost and the unit is `load_eligible: true` | Each restriction by its text (`:680-685`). `no-external-llm`, `no-logging`, `no-cross-border` and `audit-required` depend on where the content goes, which a render cannot know: a pointer with the reason `unit_restriction_not_cleared`, and no option. `no-ai-training` limits a later use, as `indexing: no-train` does: it does not stop the loading. `author` holds back all of them, because it cannot prove what a provider does. `data_residency` alone is not judged | `compliance.restrictions` in the render schema; for each restriction, whether it stands before loading |
| RD23 | An unknown restriction "MUST be silently ignored" (`:642`, `:687`), so `no-external-lm` limits nothing; the spec itself writes `no-training` (`:3983`), which is not in the vocabulary (`no-ai-training`) | It limits, by R3. The operator of the server can state it by the name as written. The render and the server's own words never repeat such a name; only `data.restrictions` of a refusal has it, because the operator has to state it as written. Over 32 different names are a denial | An unknown restriction is not ignored; correct `:3983` |
| RD24 | `human_in_the_loop` "May be overridden at unit level" (`:533`), and a unit "MUST NOT relax root constraints" (`:565-566`) | `required: false` in a unit lifts the root's `true`, as in V10 | Say which sentence holds for `required` |
| RD25 | A `superseded_by` that is written and cannot be read, such as a list, says that there is a successor and not which | The render makes the unit a pointer (`unit_superseded`), also through an include. The query keeps E9: it ranks, and gives nobody content | As R3 |
| RD26 | The steps of a query (§15.2 to §15.4) name none of these fields | `query` returns such units: it answers what exists, and the content is refused where it is handed over | Say that a query lists the unit, with a field for the reason |
| RD27 | A unit with `discovery.verification_status: deprecated` "SHOULD NOT be loaded by agents for live operation" (`:3288-3289`), and the render drops the field (adds to RD2) | A pointer with the reason `unit_deprecated`, as for `deprecated: true`; also for a unit that takes the status from the `discovery` block at the root. The filter `exclude_deprecated` of a query names the field `deprecated` alone (`:4080`) and does not read it, so such a unit can be a result; `dkcp mcp` gives it the warning `unit_deprecated` in a search and with its content, and hides it with `--no-deprecated` | "A unit whose capability is deprecated is not load eligible" in §16.2 |
