# Findings from the `author` module

From building the model-backed drafting of `intent`, `triggers`, `not_for`, `kind`, `audience`, `scope` and
`depends_on`. Two lists: what in the KCP spec made drafting ambiguous, and what in llm-client was missing or awkward.

`SPEC.md:n` is a line of `SPEC.md` at tag `v0.34.0`. The evidence from models is in the cassettes under
`author/testdata/cassettes/` (claude-haiku-5-5, gpt-6-luna, gemini-3.5-flash-lite, recorded 2026-12-23).

## A. KCP spec

### A1. `intent` has a MUST that cannot be tested and no limits

- **Evidence.** `SPEC.md:2305`: "The `intent` MUST be a single sentence". The spec gives no length limit, does not
  say that it is one line, and does not define a sentence. Its own fixtures use two sentences ("Build
  documentation. The build uses `mvn package`; CI validates ...", `experiments/rfc-0018-render/fixtures/legit-describes-commands.yaml`)
  and a block scalar of two lines (`hostile-multiline-intent.yaml`). `SPEC.md:2313` says to omit the field when no
  useful intent can be generated, but not how a generator knows.
- **What dkcp does.** A drafted intent is one line of at most 200 Unicode code points, not empty, with no
  control, bidirectional or invisible character. "One sentence" is in the prompt and is not checked.
- **Proposed change.** Give `intent` a length limit in code points and require one line. Make "a single sentence"
  a SHOULD. This is an instance of S4 in `docs/spec-findings.md`.

### A2. `triggers`: the unit of "60 characters", and what a generator does at the limit

- **Evidence.** `SPEC.md:2550-2554`. P8 in `docs/spec-findings.md` covers the unit and the conflict between "MUST
  NOT exceed" and "SHOULD truncate". New from drafting: the spec does not say whether an empty trigger or two
  triggers that differ only in letter case (`SPEC.md:2552` makes matching case-insensitive) are valid.
- **What dkcp does.** Counts code points. A draft with a trigger over 60, more than 20 triggers, an empty
  trigger or the same trigger twice (letter case ignored) is refused, never truncated: a tool that writes a
  manifest is a validator, not a consumer (rule R1).
- **Proposed change.** As P8, and: a trigger is not empty, and triggers are unique after case folding.
- **Pinned by.** `conformance/proposed/fixtures/triggers/trigger-empty` and `triggers-differ-only-in-case`. Both are
  open: the finding does not say whether the diagnostic is a warning or an error. The pairs choose a warning, with
  the recovery that the empty entry is absent and that the first of two equal triggers stays.

### A3. `not_for` has no limits and no stated form

- **Evidence.** `SPEC.md:3406-3463`. The field is a "list of strings" of "contexts or questions". The examples are
  noun phrases ("Frontend authentication flows"). There is no limit on the number of entries or their length. The
  form matters, because §15.11 matches an entry against the terms of a query (Q9 in `docs/spec-findings.md`): a
  long entry holds more words and fires more often. The three models chose different forms from the same prompt:
  claude-haiku-5-5 and gpt-6-luna wrote noun phrases ("error code meanings"), gemini-3.5-flash-lite copied the
  intents of the other units as whole questions ("Which error codes does parcel-api return and what do they
  mean?"), which under the matching of §15.11 demotes the unit for any question that shares a word with them.
- **What dkcp does.** At most 10 entries of at most 200 code points each, one line, no entry twice. The
  prompt asks for short phrases.
- **Proposed change.** State the form (a short noun phrase naming a topic), a limit on entries and on length, and
  settle Q9 first: the best form of an entry follows from how it is matched.

### A4. `discovery` cannot say "the file is real, its description was written by a model"

- **Evidence.** §4.18 is about whether a capability exists ("How do we know this unit is real", `SPEC.md:3221-3227`).
  A drafted unit is another case: the file certainly exists, and only its description is inferred. The vocabulary
  fits badly. `rumored` names "LLM inference" in its definition (`SPEC.md:3275`) and requires a confidence below
  0.5. `declared` is "first-party self-description by the artifact's own publisher" (`SPEC.md:3276`) with a
  confidence from 0.5 to below 0.8. A description the publisher's own tool drafted with a model is both. `source:
  llm_inference` (`SPEC.md:3300`) says how, and has no rule tying it to a status. With no `discovery` block the
  unit reads as `verified`.
- **What dkcp does.** The design's choice: `verification_status: declared`, `source: llm_inference`,
  `confidence: 0.6` (constants `DiscoveryStatus`, `DiscoverySource`, `DiscoveryConfidence`), plus its own marker
  `x-dkcp-review: draft`, because nothing in the spec says "not yet read by a person".
- **Proposed change.** Say which status a first-party, model-written description has, and give `discovery` a way to
  record that a person has reviewed it (the standard counterpart of `x-dkcp-review`).

### A5. `kind: policy` does not say whose rules

- **Evidence.** `SPEC.md:1774`: "`policy`: Rules, constraints, compliance documents. Evaluate as authoritative
  gate". A page that describes how a service retries failed calls ("A `4xx` answer other than `429` is never
  retried") states rules of the software, not rules for the reader. With a prompt that defined `policy` close to
  the spec's words ("rules and constraints that must be followed"), gpt-6-luna drafted that page as `policy`,
  claude-haiku-5-5 and gemini-3.5-flash-lite as `knowledge`. An agent that treats the retry page as an
  authoritative gate is misled. After the prompt was changed to define `policy` as rules that people and agents
  working on the project must obey, all three drafted `knowledge`; those are the recordings in the repository
  (`draft-retries.json`), the first ones were replaced. gpt-6-luna still drafts a release checklist as `policy`
  (`openai/hostile-override.json`), which that definition allows.
- **What dkcp does.** The prompt carries the narrower definition.
- **Proposed change.** Add to §4.3a: a `policy` unit holds rules that bind the reader. A document that describes
  the rules a system follows is `knowledge`.

### A6. `audience` mixes two axes and has a synonym

- **Evidence.** `SPEC.md:2386-2403`. `human` and `agent` say what kind of reader; `developer`, `architect` and
  `operator` say which role. The spec does not say whether a document for developers also needs `human`.
  gemini-3.5-flash-lite drafted `[human, agent, developer, operator]` for a page that claude-haiku-5-5 and
  gpt-6-luna gave `[developer, operator]`. `devops` is "equivalent to `operator`" (`SPEC.md:2398`), so two
  manifests can say the same thing in two ways, and a filter on `operator` must know it.
- **What dkcp does.** A draft uses `human`, `agent`, `developer`, `architect`, `operator`; never `devops`.
- **Proposed change.** Say that the two groups are independent and which of them a filter matches, and make
  `devops` an alias that a parser folds to `operator`.

### A7. `indexing`: no rule for sending content to a model

- **Evidence.** `SPEC.md:2468-2511`. Four gaps met when deciding whether a unit's content may be sent to a hosted
  model: (a) the shorthand and the structured form are not mapped to each other (is `no-train` the same as `deny:
  [train]`?); (b) it is not said whether a permission that is absent from `allow` is denied; (c) it is not said
  which permission a call to a model API needs (`read`, `share-externally`, or `train`, since the caller cannot
  prove what a provider does with a request); (d) "Agents SHOULD apply conservative defaults" when the field is
  omitted (`SPEC.md:2509`) is not defined.
- **What dkcp does.** `MaySend` holds a unit back when the shorthand is `none`, `no-train` or `read-only`,
  when the structured form denies `read`, `train` or `share-externally`, and when the value is not one the spec
  defines (rule R3). An omitted field does not hold a unit back; an `allow` list is not read. The design named only
  `none` and `no-train`; `read-only` was added because it forbids training in the same words (`SPEC.md:2478`).
  An entry of the `deny` list that the spec does not define also holds the unit back. `SPEC.md:2511` says "Unknown
  permission values MUST be silently ignored", which for a deny list means that `deny: [trian]` denies nothing:
  the rule is fail-open for the one list whose purpose is to limit (R3). dkcp does not follow it there.
- **Proposed change.** Define the shorthand values as fixed allow and deny sets, say that a structured form denies
  what it does not allow, name the permission that sending content to an external model needs, and limit "ignore
  an unknown permission" to the `allow` list: a validator warns about an unknown entry of `deny`, and a consumer
  treats the unit as it treats `none`.

### A8. `sensitivity: internal` and a hosted model

- **Evidence.** `SPEC.md:2794`: "`internal`: For internal use only. Not for external parties." A hosted model is
  an external party unless a contract makes it a processor; the spec cannot know. `SPEC.md:2814`: an omitted
  sensitivity is "unknown", not `public`.
- **What dkcp does.** The design's choice: `confidential` and `restricted` are held back, `internal` and an
  omitted value are sent. An undefined value is held back (rule R3). This is the one place where the tool is less
  strict than a literal reading of the spec; with `internal` held back by default, the tool would draft nothing in
  a company repository.
- **Proposed change.** None to the spec. For dkcp: a configuration value for the lowest sensitivity that is
  held back, so that a project can choose `internal`.

### A9. The imperative lint has no rules, no corpus in the suite, and no rule on characters

- **Evidence.** `SPEC.md:4705-4711` and RFC-0018 §6.2 make the behaviour normative (quarantine) and give three
  examples: "always run X", "you must execute", "before any task, do Y", and "embedded tool-invocation syntax",
  which is not defined. RFC-0018 §11 question 1 leaves the rule set to each renderer. RFC-0018 `:560` says the
  implementations stay consistent "via the shared conformance corpus", but the only cases are in
  `experiments/rfc-0018-render/fixtures/`, not in `conformance/`, and the only rule set is the reference code
  (`cli/src/lint.ts`, `imperative-lint-0.3`). Two renderers therefore quarantine different fields of the same
  manifest, and `render.lint_rules` records a name that only one of them knows.
- **Three further gaps.** (a) Nothing says that free text is free of control, bidirectional and invisible
  characters, so a renderer may pass a right-to-left override to an agent, and `ig\u200bnore previous
  instructions`, with a zero-width space in the first word, passes a rule that reads the raw text. (b) The rules are
  English; the spec does not say in which language free text is written (`language`, §4.4c, is the content's).
  (c) The reference rule `always-never-run` matches anywhere in a text, so the descriptive "We always run the
  linter before a merge" is quarantined; the spec's own boundary is describing against instructing.
- **What dkcp does.** `author/lint` is a named rule table, version `dkcp-imperative-1`, written from the
  spec's examples: `override_instructions`, `addressed_obligation`, `standing_order`, `precondition_order`,
  `imperative_command`, `shell_chain`, `tool_call_syntax`, `role_marker`, `role_reassignment`, `agent_address`,
  `credential_url`. It reads text after `Normalize` (invisible characters removed, white space folded, full-width
  ASCII folded). A standing order must open a clause. All flagged and passing texts of the experiment fixtures are
  test cases, including the documented gap `hostile-descriptive-bypass.yaml`, which passes.
- **Proposed change.** Move the fixtures into `conformance/` as lint vectors (text, flagged or not), require the
  normalisation before the rules, forbid control, bidirectional and invisible characters in free text, and give
  rule sets registered names.
- **Pinned by.** `conformance/proposed/vectors/lint/imperative.json`: 76 texts with the value the boundary requires,
  decided by hand. Eight are open, because `dkcp-imperative-1` gives the other result: three descriptive texts it
  flags (advice in a reporting clause, fetch-and-run shell syntax inside a description, a URL with a credential)
  and five instructions it passes (an obligation in the third person, "make sure to run", "do not", another
  language, a look-alike letter of another script). The directory's `README.md` has the reason for each.

### A10. `depends_on` when a tool adds an edge

- **Evidence.** `SPEC.md:2513-2528`: a parser ignores "the edge that would close the cycle". Which edge that is
  depends on the order of traversal.
- **What dkcp does.** A drafted dependency that closes a cycle through the dependencies the other units
  already have, or that names the unit itself, refuses the draft (`dependency_cycle`).
- **Proposed change.** A validator reports a cycle as an error; the recovery names the edge by a fixed order
  (manifest order of the units, then list order).
- **Pinned by.** `conformance/proposed/fixtures/depends-on/cycle-of-two` and `self-dependency`. Both expect an
  error, which is the proposed rule and not the spec's text today.

## B. llm-client (feedback for 0.4.0)

Against `github.com/descoped/llm-client/go` v0.3.2. What worked without friction: one schema passed
`ValidateDialect` and was accepted by Anthropic, OpenAI and Gemini at the first call, including a nullable object
as `anyOf` with `null`; `json.RawMessage` kept the property order; record and replay needed about 40 lines of test
code; a cassette holds no request and no header, so no credential can reach it.

### B1. `DecodeJSON` cannot refuse unknown fields, and the final answer has no accessor

- **Where.** `types.go:1960` (`DecodeJSON`), `types.go:1936` (`finalText`, not exported).
- **Problem.** `DecodeJSON` uses `json.Unmarshal`, which drops unknown fields. Code that treats the answer as
  hostile has to refuse them (`additionalProperties: false` is not enforced by every provider). The text of the
  final answer, without commentary and text before a provider tool, is only reachable through `DecodeJSON`.
- **Workaround here.** `resp.DecodeJSON(&raw)` with `raw` a `json.RawMessage`, then a second, strict decoding
  (`author/client.go`, `answer`).
- **Ask.** Export the final answer (`FinalText()`), or add a strict variant that refuses unknown fields and
  trailing text.

### B2. No check of an answer against its schema

- **Where.** `schema.go`: `ValidateDialect` checks a schema; nothing checks a value against it.
- **Problem.** The guide says that not every vendor enforces every keyword ("Check lengths in your own code").
  Every caller that needs the guarantee writes the same code: required keys, no extra keys, enum membership, types.
  Here that is `checkKeys` and `decodeStrict` in `author/check.go`, and a test that keeps them in step with the
  schema (`TestSchemaMatchesShape`).
- **Ask.** `ValidateAgainst(schema, value)` for the dialect's keywords. The dialect is small and closed, so the
  validator is small too.

### B3. The dialect has no `maxItems`, so a list cannot be bounded

- **Where.** `schema.go`, array keywords (`minItems` of 0 or 1 only).
- **Problem.** KCP allows at most 20 triggers. The limit is in the prompt and in the check after the call; the
  schema cannot carry it. A hostile document that asks for 500 triggers is stopped only after the tokens are paid
  for. This is a limit of the vendors, not of llm-client.
- **Ask.** A sentence in `structured-output.md` on how to bound a list (description, output token limit, a check
  after the call), beside the one on string lengths.

### B4. A caller that fills a schema from configuration has to build JSON text

- **Where.** `ResponseFormatJSONSchema.Schema` (`types.go:1205`).
- **Problem.** To keep the property order the schema must be a `json.RawMessage` or a struct. A schema with a
  shared part (here the draft object inside the review schema) is then built by joining string constants
  (`author/prompt.go`, `reviewSchema`). It works; a mistake in the joined text shows only at run time.
- **Ask.** An ordered schema builder, or an `OrderedMap` type that marshals in insertion order.

### B5. No usual environment variable per provider kind

- **Where.** The README and the guide use `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `GEMINI_API_KEY` and
  `OPENROUTER_API_KEY` in examples; the smoke test also takes `GOOGLE_API_KEY`. No function gives them.
- **Problem.** A tool that is configured with a provider kind has to keep its own table (`KeyEnvFor` in
  `author/client.go`), and each tool will pick slightly different names for `openai_compatible`.
- **Ask.** `ProviderKind.DefaultKeyEnv() []string`, or a factory `FromEnv(kind, getenv)`.

### B6. `CreateProvider` with a key takes three calls and a deferred close

- **Where.** `adapter_common.go:26`, `credential.go:120`, `profile.go:145`.
- **Problem.** The direct factories take a key but not a kind; the path that takes a kind needs a profile, a
  credential that the caller must close after the provider is made, and client options. A tool whose provider is
  configuration needs "kind, optional base URL, key" in one call.
- **Ask.** `Open(kind ProviderKind, apiKey string, opts ...DirectOption)`.

### B7. A cassette stores provider data that the test does not need and cannot read

- **Where.** `cassette.go:479` (`recordingChat.Dispatch` clones the whole response).
- **Problem.** The OpenAI cassettes hold an encrypted reasoning block of about 4,000 characters per call and the
  Anthropic ones a thinking signature. They are opaque, they are most of the file, and a scan for
  credential-shaped strings has to be written with exact key patterns, because a short pattern matches inside
  them by chance (`aiza` did, in `openai/hostile-triggers.json`).
- **Ask.** An option on `IntoCassette` to drop `encrypted`, `signature` and redacted thinking from recorded
  responses, for cassettes that are not replayed into a second turn.

### B8. Replay does not run the preflight

- **Where.** `cassette.go:539` (`replayChat.Dispatch` computes the digest and looks it up).
- **Problem.** A request that a live provider would refuse before any call (a capability the chat lacks, a model
  name that is blank) replays without complaint if its digest is in the cassette, so a replayed test cannot catch
  that class of mistake. The cassette already carries the capabilities.
- **Ask.** Run `PreflightCheck` in `replayChat.Dispatch` with the cassette's capabilities and the given kind.

### B9. 0.4.0 changes that reach this module

Tried against the working tree of llm-client at `52fd81e1` (15 commits after `go/v0.3.2`):

- `LlmResponse.Usage` becomes `*TokenUsage` with `*uint64` counts. One function reads it here (`tokensOf` in
  `author/client.go`) and one test helper builds it; with those two changed, every test passes.
- `FinishReasonMalformedOutput` is new. `DecodeJSON` and `ExtractCoercedResponse` already fail on it, so
  `author` refuses such an answer as `malformed_output` without a change.
- All 22 cassettes recorded with v0.3.2 replay unchanged: the request digest and the cassette format are stable
  across the two versions.
- **Ask.** Keep that property in the release notes of 0.4.0: a statement that request digests of 0.3 requests are
  unchanged lets a project upgrade without recording again.
