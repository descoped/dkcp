# 20. Five definitions a tool that writes manifests needs

| | |
|---|---|
| Register ids | A4, A5, A6, A10, and the parts of A7 that proposal 06 does not cover |
| Priority | The A ids have no priority in the register |
| Sections of SPEC.md | §4.18; §4.3a (`kind` table); §4.6; §4.7; §4.6c |
| Breaks a valid manifest | No. Change D reports a cycle as an info; Change E makes two shorthand values stricter for two permissions |
| Breaks an implementation | Small; see section 5 |
| Adoption | Changes B and C: patch release (clarification). A, D, E: minor version |

## 1. Summary

A reader of a manifest can live with a loose definition; a tool that writes one has to choose a value. Drafting
unit fields with three language models showed five places where the specification leaves the choice open and the
models chose differently. This proposal has one small change per place. Each can be accepted or rejected alone.

| Change | Place | Register |
|---|---|---|
| A | `discovery`: a description written by a model for a file that exists | A4 |
| B | `kind: policy`: whose rules | A5 |
| C | `audience`: two kinds of value, and `devops` | A6 |
| D | `depends_on`: which edge of a cycle is ignored | A10 |
| E | `indexing`: the shorthand as permission sets, and sending content to another party | A7 |

The evidence from the models is in `docs/findings-inbox/author.md`; the recordings are in
`author/testdata/cassettes/`.

## 2. Problem

**A. `discovery`.** The block answers "How do we know this unit is real, and how sure are we?"
(`SPEC.md:3227`). A drafted unit is another case: the file exists, and only its description was inferred.

`SPEC.md:3275-3276`

```text
| `rumored` | Capability mentioned in an indirect source (marketing copy, third-party description, LLM inference). Not yet observed directly. |
| `declared` | First-party self-description by the artifact's own publisher; not externally observed or confirmed. Added in v0.16 (RFC-0018 §5.1); used by the trusted render pipeline (§16) to frame manifest self-description as a claim. |
```

`rumored` names "LLM inference" and requires `confidence < 0.5` (`SPEC.md:3285`); `declared` is first-party
self-description. A description that the publisher's own tool drafted with a model is both. `source:
llm_inference` (`SPEC.md:3300`) says how the value was made and no rule ties it to a status. Nothing records
whether a person has read the description. With no `discovery` block the unit reads as `verified`
(`SPEC.md:3290-3291`).

**B. `kind: policy`.**

`SPEC.md:1774`

```text
| `policy` | Rules, constraints, compliance documents | Evaluate as authoritative gate |
```

A page that describes how a service retries failed calls states rules the software follows, not rules for the
reader. With a prompt close to the specification's words, one of three models drafted that page as `policy` and
two as `knowledge` (`docs/findings-inbox/author.md`, A5). An agent that evaluates the retry page "as
authoritative gate" is misled.

**C. `audience`.**

`SPEC.md:2393-2398`

```text
| `human` | Human readers (documentation, guides) |
| `agent` | AI agents (machine-navigable context) |
| `developer` | Software developers |
| `architect` | System architects |
| `operator` | Operations / DevOps / SRE |
| `devops` | Equivalent to `operator` |
```

`human` and `agent` say what kind of reader; `developer`, `architect` and `operator` say which role. The text
does not say whether a page for developers also declares `human`. One model drafted `[human, agent, developer,
operator]` for a page the other two gave `[developer, operator]` (same file, A6). `devops` is "Equivalent to
`operator`", and the query filter is defined on the literal value: "only return units whose `audience` list
includes this value" (`SPEC.md:4075`). A filter on `operator` then misses a unit that says `devops`.

**D. `depends_on` cycles.**

`SPEC.md:2525-2528`

```text
**Circular dependencies:** Parsers MUST detect cycles in `depends_on` relationships and MUST
silently ignore the edge that would close the cycle. A graph with cycles does not indicate
invalid knowledge — the cycle may be semantically meaningful — but parsers cannot traverse it
without cycle detection. No error or warning is required.
```

"The edge that would close the cycle" depends on where the traversal starts. For `a -> b -> a`, a parser that
starts at `a` ignores `b -> a`; one that starts at `b` ignores `a -> b`. Two consumers then load the two units in
opposite orders. "No error or warning is required" also means an author is never told. The upstream fixture
`level2/invalid-circular-dependency` pins that sentence: it expects `valid: true` with `warnings: []`.

**E. `indexing`.**

`SPEC.md:2475-2480`

```text
| Value | Meaning |
|-------|---------|
| `open` | All operations permitted: read, index, reproduce, train |
| `read-only` | Read permitted; no indexing, training, or reproduction |
| `no-train` | All operations except model training are permitted |
| `none` | No AI access whatsoever |
```

The structured form has seven permissions (`SPEC.md:2497-2503`). The shorthand descriptions name four operations
(read, index, reproduce, train) and say nothing about `cache-permanently`, `share-externally` and `summarise`. The
text does not say whether a permission that is in neither `allow` nor `deny` is denied, nor which permission is
needed to send a unit's content to a model run by another party. For an omitted field, "Agents SHOULD apply
conservative defaults" (`SPEC.md:2508-2509`) does not say what the defaults are.

## 3. Proposed text

### Change A. `discovery`

Add to the normative rules of §4.18 (after `SPEC.md:3291`):

```text
- A unit whose content exists and whose description (`intent`, `triggers`, `not_for`,
  `kind`, `audience`) was written by a model for the publisher is first-party
  self-description: `verification_status: declared` with `source: llm_inference`. `rumored`
  is for a capability that has not been observed, whoever described it.
- `discovery.reviewed_by` (string, OPTIONAL) names the person who read and accepted the
  unit's description. A unit with `source: llm_inference` and no `reviewed_by` has a
  description no person has confirmed; a validator SHOULD warn about it.
```

and one row in the field table (after `SPEC.md:3269`):

```text
| `discovery.reviewed_by` | OPTIONAL | string | null | The person who read and accepted this unit's description. Used with `source: llm_inference`. |
```

### Change B. `kind: policy`

**Before** (`SPEC.md:1774`):

```text
| `policy` | Rules, constraints, compliance documents | Evaluate as authoritative gate |
```

**After:**

```text
| `policy` | Rules, constraints and compliance documents that bind the reader: people and agents working in this project. A document that describes the rules a system follows (how a service retries, what a validator rejects) is `knowledge`. | Evaluate as authoritative gate |
```

### Change C. `audience`

**Before** (`SPEC.md:2398`):

```text
| `devops` | Equivalent to `operator` |
```

**After:**

```text
| `devops` | Deprecated alias of `operator`. A parser MUST read `devops` as `operator`. |
```

and after `SPEC.md:2401`:

```text
The values are of two kinds. `human` and `agent` say what kind of reader the unit is written
for. `developer`, `architect` and `operator` say which role. The two kinds are independent: a
unit lists every value that applies, and a unit that lists only roles makes no statement
about the kind of reader. A query filter (§15.2) matches one value and does not infer one
kind from the other.
```

### Change D. `depends_on` cycles

**Before** (`SPEC.md:2525-2528`):

```text
**Circular dependencies:** Parsers MUST detect cycles in `depends_on` relationships and MUST
silently ignore the edge that would close the cycle. A graph with cycles does not indicate
invalid knowledge — the cycle may be semantically meaningful — but parsers cannot traverse it
without cycle detection. No error or warning is required.
```

**After:**

```text
**Circular dependencies:** A parser MUST detect cycles in `depends_on` and MUST ignore one
edge of each cycle, chosen by this fixed order: visit the units in manifest order; from each
unit not yet visited, follow its `depends_on` entries depth-first in list order; an edge to a
unit that is on the current path closes a cycle and is ignored. A unit that names itself is a
cycle of one edge. A graph with cycles does not make a manifest invalid. A validator MUST
report each ignored edge, with the cycle it closes, as an info (§7). It is not a warning.
```

"Info" is the third severity that proposal 05 (Change F) adds to §7; this is the register's P2. Without that
change the last two sentences are left out, the fixed order stays, and the author is still not told.

The alternative is a warning: "A validator SHOULD warn about each ignored edge and name the cycle." It tells the
author more loudly and it costs one upstream fixture: `level2/invalid-circular-dependency` expects no warnings
and would have to list one. See section 6.

### Change E. `indexing`

**Before** (`SPEC.md:2475-2480`):

```text
| Value | Meaning |
|-------|---------|
| `open` | All operations permitted: read, index, reproduce, train |
| `read-only` | Read permitted; no indexing, training, or reproduction |
| `no-train` | All operations except model training are permitted |
| `none` | No AI access whatsoever |
```

**After:**

```text
| Value | Meaning | Allows | Denies |
|-------|---------|--------|--------|
| `open` | All operations permitted | all seven permissions | none |
| `read-only` | Read permitted; nothing else | `read` | `index`, `reproduce-in-response`, `train`, `cache-permanently`, `share-externally`, `summarise` |
| `no-train` | All operations except model training are permitted | all except `train` | `train` |
| `none` | No AI access whatsoever | none | all seven permissions |
```

and after the permission table (`SPEC.md:2503`):

```text
In the structured form, a permission in `deny` is denied, a permission in `allow` and not in
`deny` is allowed, and a permission in neither list is denied.

Sending a unit's content to a model or service operated by another party requires `read` and
`share-externally`.
```

## 4. Conformance

- **Upstream fixtures that already agree.** A: the discovery pairs in `conformance/upstream/fixtures/level3/`
  (for example `valid-discovery-declared`) test the confidence rules and keep their verdict. B: none. C: none uses
  `devops`. E: none evaluates a permission.
- **Upstream fixtures that change.** None. D: `conformance/upstream/fixtures/level2/invalid-circular-dependency`
  expects `valid: true` with no warning, and an info is not a warning. Under the alternative (a warning) that
  fixture would have to list one.
- **Proposed fixtures.**
  - D: `conformance/proposed/fixtures/depends-on/cycle-of-two` and
    `conformance/proposed/fixtures/depends-on/self-dependency`. Under Change D each expects a valid manifest with
    no warning, and its note names the ignored edge by the fixed order (`bravo -> alpha`, and `alpha -> alpha`).
    The pairs were written to expect an error and are being corrected. The fixture format has no key for an
    info, so a pair cannot require the report itself; this implementation pins its code (`depends_on_cycle`,
    info) in `conformance/testdata/fixture-verdicts.golden`.
  - C: `conformance/proposed/query/filter-audience-devops-operator` is marked open and expects the literal
    comparison (a filter on `operator` does not return a unit with `devops`). Under Change C the unit is returned.
    `conformance/proposed/query/filter-audience` agrees as it is.
- **Needed.**
  - A: a pair with `source: llm_inference` and `verification_status: declared` (valid), one without `reviewed_by`
    (a warning).
  - D: a cycle of three with two possible closing edges; two cycles that share a unit.
  - E: vectors of an `indexing` value and a permission with the expected allowed or denied, for each shorthand
    value and for a structured form with a permission in neither list.

## 5. Compatibility

- **Manifests.**
  - A: none changes. A new optional field.
  - B: none changes validity. A unit that describes a system's rules and is marked `policy` is, by the new text,
    better marked `knowledge`.
  - C: a unit with `devops` is found by a filter on `operator`. Seven of the 26 upstream example manifests use an
    audience value outside the vocabulary (`docs/findings-inbox/interop.md`, N10); they are not affected.
  - D: none changes validity or gains a warning.
  - E: `read-only` and `no-train` are unchanged for the four operations the text names. `read-only` now also
    denies `cache-permanently`, `share-externally` and `summarise`. A structured form denies what it does not
    list.
- **Parser.** C: folds `devops`. D: uses the fixed order.
- **Validator.** A: one new warning. D: one info per ignored edge.
- **Bridge and agents.** E: a tool that sends content to a hosted model checks `share-externally`.
- **Migration.** D: none. An author who sees the info may remove one edge of the cycle.

## 6. Alternatives considered

- **A: use `rumored` for anything a model wrote.** Not chosen. `rumored` requires a confidence below 0.5
  (`SPEC.md:3285`) and means the capability was not observed; the file is there.
- **A: a new `verification_status` value** (for example `drafted`) (my analysis). Not chosen: the status
  vocabulary is about whether a capability is real, and "who wrote the description" is a second question that a
  separate field answers.
- **C: remove `devops`.** Not chosen: it is in manifests today. An alias that a parser folds costs nothing.
- **C: a filter on a role also matches `human`** (my analysis). Not chosen: the text gives no rule for it, and
  `SPEC.md:4075` defines the filter on the listed values.
- **D: a cycle is a validation error.** Not chosen: `SPEC.md:2526-2527` says a cycle "does not indicate invalid
  knowledge", and the upstream fixture requires such a manifest to be valid.
- **D: a warning.** Not chosen as the primary change, for its cost: the upstream fixture
  `level2/invalid-circular-dependency` expects `warnings: []`, so every implementation that passes the suite
  today would fail it until the fixture lists the warning. If the maintainer wants authors told more loudly, the
  change is the sentence given under Change D plus that fixture.
- **D: say nothing, as today** ("No error or warning is required"). Not chosen: with a fixed order the ignored
  edge is a fact about the manifest, and an author who is never told cannot remove it.
- **E: a permission in neither list is allowed.** Not chosen (rule R3): the field limits, and an author who lists
  `allow: [read]` does not expect training to be permitted.
- **E: sending to a hosted model also requires `train`**, because the sender cannot prove what the receiver does
  with a request. Not chosen for the text; it is a policy a consumer may add. This implementation holds a unit
  back for `no-train` on that ground (`docs/findings-inbox/author.md`, A7).

## 7. Open questions

1. A: is `reviewed_by` the right place, or does review belong with `verified_by` (`SPEC.md:3268`)? That row cites
   a field that does not exist, `trust.content_integrity.signing.public_key` (register T5).
2. E: what are the "conservative defaults" for an omitted `indexing` (`SPEC.md:2508-2509`)? The register asks for
   a definition and proposes none.
3. E: is `sensitivity: internal` ("Not for external parties", `SPEC.md:2794`) a bar to sending content to a
   hosted model? The register (A8) concludes the specification cannot know whether a provider is an external
   party and proposes no change.
4. C: should `devops` produce a deprecation warning?
5. D: info or warning for a cycle? Change D proposes info, because of the upstream fixture.
