# Specification change proposals

Twenty proposals for changes to the text of the Knowledge Context Protocol specification. Each one turns findings
of [`docs/spec-findings.md`](../../spec-findings.md) (the register) into the exact text to change, so that a
maintainer of the specification can accept or reject it on its own.

- **Against:** `SPEC.md`, the `RFC-*.md` files and `conformance/README.md` of
  `Cantara/knowledge-context-protocol` at tag `v0.34.0` (commit `b5d39ab`).
- **From:** dkcp, an independent implementation written from the specification and its conformance suite. The
  findings come from writing that implementation, from fixtures derived by hand, and from running the reference
  tools at the same tag (`docs/interop.md`, `testdata/interop/`).
- **Status:** proposals. Nothing here has been raised upstream.

## How a proposal is structured

Every file has the same parts in the same order.

1. **Summary.** Two or three sentences.
2. **Problem.** What the text says today, quoted with its line, and where the text, a fixture, an RFC or the
   recorded behaviour of the reference tools disagree.
3. **Proposed text.** Before and after blocks. "Before" is the current text; "After" is the replacement, ready to
   paste. New subsections and tables are given in full.
4. **Conformance.** Upstream fixtures that already agree, upstream fixtures that would change verdict (by name),
   and the proposed fixtures and vectors in `conformance/proposed/` that pin the new text. Where none exist, the
   cases that are needed.
5. **Compatibility.** Valid manifests that change meaning or validity, what a parser, validator or bridge would
   have to change, and a migration note.
6. **Alternatives considered.** Other readings and why they were not chosen.
7. **Open questions.** Only questions the maintainer has to answer.

Some files end with **Corrections to the register**: places where the register's evidence or recommendation is
wrong or incomplete. A proposal does not build on such a point.

### Conventions

- `SPEC.md:n` is line `n` of `SPEC.md` at the tag. `RFC-0032:n` is line `n` of the file whose name starts with
  `RFC-0032` at the tag. `conformance/README.md:n`, `README.md:n` and `CHANGELOG.md:n` are lines of those upstream
  files at the tag.
- A citation on a line of its own, or in a "Before" label, followed by a `text` block: the block is the cited
  lines, verbatim. `[...]` marks text left out of a quoted line or range.
- An "After" block is proposed text. It follows the specification's style and its RFC 2119 keywords.
- Fixture names without a path are upstream fixtures (`conformance/upstream/fixtures/<family>/<name>`) or, in a
  table that names the directory, proposed ones.
- "(my analysis)" and "mine" mark reasoning that goes beyond the register.
- "The register" is `docs/spec-findings.md`; its rules R1 to R6 are in its section 1. The files in
  `docs/findings-inbox/` hold the detailed evidence.
- Every quoted block and every cited line was checked against the files of the tag when these documents were
  written.

## The proposals

| # | Proposal | Register ids | Priority | Sections of SPEC.md | Breaks a valid manifest | Breaks an implementation |
|---|---|---|---|---|---|---|
| 01 | [Stability levels](01-stability-levels.md) | S1, G2 | 1 | Status of This Document; status lines in §4.3a, §4.3b, §4.3d | No | No |
| 02 | [Conformance classes by role](02-conformance-classes.md) | S3, S4 | 1, 2 | Conformance Language; §8; §1.3; §4.20 | No | No; the wording of a conformance claim changes |
| 03 | [Governing fields: decision and enforcement](03-governing-fields-decision-and-enforcement.md) | G1, G3 | 1, 2 | §14.1; §4.3c; §4.17 | No | No |
| 04 | [`kcp_version`](04-kcp-version.md) | S2 | 1 | Header; §3; §3.1; §6.1; the JSON Schema | No | No; one warning text |
| 05 | [Field types come from KCP, not from YAML](05-scalar-typing.md) | P1, P2 | 1, 2 | §2.1; §4.1.1; §4.3c (note) | A few: a quoted number in an integer field, a scalar in a list field | Yes: every parser |
| 06 | [Unknown and undeclared values in fields that limit or grant](06-limiting-fields-unknown-and-undeclared.md) | P3, Q8, A7 (part) | 2 | §2; §3.5; §4.3a; §4.6c; §4.11; §4.12; §7; §15.2 | None invalid; some get the stricter meaning | Yes: the bridge's sensitivity filter; CLI warnings |
| 07 | [Required unit fields and an empty `units`](07-required-fields.md) | P4 | 1 | §3; §3.1; §4.1; §4.6; §7; §8; §15.2; the JSON Schema | No (loosens) | The CLI and bridge accept more; Python and Java accept a hub without units |
| 08 | [Unit paths](08-unit-paths.md) | P6 | 1 | §4.3; §7; §14; §3.6 (`local_mirror`) | Yes: URL, drive letter, backslash, percent-encoded dot segment | Yes: each parser accepts some of these |
| 09 | [Dates and validity windows](09-dates-and-validity-windows.md) | Q7, T9 (part) | 2 | §4.1.1; §4.22; §15.2; §15.7; §15.12; §15.13; §3.6 | A bound outside RFC 3339 makes its unit inactive | Yes: bounds are compared as strings today |
| 10 | [The baseline scorer](10-baseline-scorer.md) | Q1, Q2, Q3, C1, Q11 | 1, 2, 3 | §15.2 to §15.4; §15.6; §15.10 | No | Yes: the CLI and bridge score differently |
| 11 | [From a question to terms](11-question-to-terms.md) | Q12 | 1 | §15.2a (new) | No | Yes: the CLI and bridge split differently |
| 12 | [Budget selection](12-token-budget.md) | Q4, Q5 | 1, 2 | §15.2 to §15.5 | No | No reference tool implements a budget |
| 13 | [Processing order, supersession and `not_for`](13-processing-order-and-not-for.md) | Q6, Q9 | 2 | §4.20; §4.22; §15.3; §15.4; §15.11 to §15.13 | No | Small: one tie rule; supersession |
| 14 | [Signed and hashed bytes, and line endings](14-raw-bytes-and-line-endings.md) | T1, T2, SG1 | 2, 1, 1 | §3.2; §4.1; §4.21; §16.2a | No | No |
| 15 | [Signature envelope: undecided cases](15-signature-envelope-edges.md) | SG3 to SG9; two review points | 2, 3 | §16.2a; RFC-0032 §3.3, §6.2; RFC-0033 §4.6 | No | Depends on the JSON reader and the Ed25519 library |
| 16 | [`content_hash`: undecided cases](16-content-hash.md) | T4 | 2 | §4.21.1; §4.21.2 | No | Small: the reason for a malformed value |
| 17 | [Recency: expiry, rollback, revocation](17-rollback-and-expiry.md) | T3 | 1 | §3.12; §16.2c (new) | No | No (additive) |
| 18 | [Federation traversal and remote fetches](18-federation-and-remote-fetch.md) | T6, T7, P7 (part) | 1 | §3.6; §14.3; §15.8; §16.4 | No | Yes: implicit transitive resolution; where the address is checked |
| 19 | [Free-text fields and the imperative lint](19-free-text-fields.md) | A1, A2, A3, A9, P8 | 3 (P8) | §2 (new §2.3); §4.4; §4.9; §4.20; §7; §16.3 | None invalid; new warnings | Yes: counting unit and truncation |
| 20 | [Five definitions for tools that write manifests](20-authoring-definitions.md) | A4, A5, A6, A10, A7 (part) | none given | §4.18; §4.3a; §4.6; §4.7; §4.6c | No; one new warning | Small |

Priority is the register's: 1 (blocks interoperability or safety), 2, 3. The A ids have no priority there.

Every priority-1 finding of the register is covered: S1, S2, S3, P1, P4, P6, Q1, Q3, Q4, Q12, T2, T3, T6, T7, G1,
G2, C1 and SG1.

## Suggested order of adoption

### In a patch release, as clarifications

These change no behaviour that a conforming implementation has today.

| Proposal | What |
|---|---|
| 04 | The header date, the `kcp_version` row, §6.1 and the example values |
| 14 | "Canonical" and "JWS" removed; parse the bytes you verified; the note on line endings |
| 10, Changes C to G | The corrected examples of §15.3 and §15.10 and the section references. They follow the table that is already in §15.4 |
| 13, Change E | The corrected example of §15.11 |
| 15, Changes A, C, E, F, H | Rule 4's scope, the empty array, one numbering, allowlist matching, the private key format |
| 16, Changes B to E | File or directory, names, the declared value, symbolic links |
| 20, Changes B and C | `kind: policy` and `audience` |
| 08, the rejection only | "SHOULD be rejected" becomes "MUST": the upstream fixtures already expect a parse error for traversal and absolute paths |

### In a minor version

These change what a parser, validator, query processor or verifier does. Suggested order, because later ones use
earlier ones:

1. 05 (typing) and 06 (unknown values): the two general rules of §2.
2. 07 (required fields) and 08 (paths, the new forms).
3. 09 (dates), then 10 (scorer), 11 (terms), 12 (budget) and 13 (order and `not_for`): §15 as a whole, with the
   query fixtures.
4. 15 Changes B, D and G; 16 Change A; 18; 19; 20 Changes A, D and E.

### Needs a decision first

| Proposal | The decision |
|---|---|
| 01 | Whether the specification gets stability levels, and what counts as an independent implementation |
| 02 | Whether implementations claim classes in place of levels |
| 03 | Whether governing fields bind a runtime, and where "advisory" ends |
| 17 | Whether recency is in scope, and whether the root `temporal.valid_until` may serve as expiry |
| 15, Change I | Which Ed25519 inputs a verifier refuses |
| 10, open question 1 | Substring matching or token-prefix matching, to be measured |
| 11 and 13, short terms | The guard that keeps a one-letter term from firing `not_for` |
| 13, open question 1 | Supersession when the successor does not match the query |

Proposals 01 to 03 are worth deciding first: stability levels, conformance classes and the split of governing
rules make most other changes small and local (register, section 10).

## Not covered here

| Id | Why |
|---|---|
| S5 | The JSON Schema against the prose. The register proposes a CI test and a statement that the schema is an authoring aid; that is a process change. Proposals 04 and 07 change the two schema points they touch. |
| P5 | The identifier grammar (local and qualified ids). It needs a decision on duplicate ids first: the register says "the first wins", and the interop record shows that the reference CLI returns both units and the bridge keeps the last. |
| P7 | Limits for local files and alias expansion. Proposal 18 covers the limits for remote fetches only. A floor and a ceiling per dimension is one more proposal. |
| Q10 | The response envelope and a registry of error codes. It depends on C3. Proposal 10 adds the `alias` reason and proposal 12 adds `substituted_for` and `budget_exact`. |
| T5, SG2 | The allowlist format and the publication of keys. This is a new section of the specification (the format is in RFC-0018 §9 today), not a change to existing text. |
| T8 | Attestation gating (C20). The register asks for a statement of what C20 is not; no text change was drafted. |
| T9, first two points | The RFC-0018 example with `confidence: 0.6`, and the two meanings of `load_eligible`. Editorial. The third point is in proposal 09. |
| O1 | The usage database schema. The register proposes publishing a DDL file; that is a new artifact. |
| C2 to C5, SG10, SG11 | The conformance suite's process and format (vectors for pure functions, diagnostic codes, one black-box runner, housekeeping, reason codes in vectors, the suite's README). They are changes to the suite, not to `SPEC.md`. C1 is covered through proposals 10 to 13. |
| A8 | `sensitivity: internal` and a hosted model. The register proposes no change to the specification. |
| X6 to X11 | Defects in the reference code. They are not specification changes. |

One claim of the register is left out on purpose: the statement in P6 about how the reference bridge handles
symbolic links. The register keeps security defects of the reference code out, and so do these proposals.
Proposal 08 states the rule for symbolic links without it.

## Corrections to the register

Found while checking every citation against the tag. Each is also in the proposal it concerns. The register
itself is not changed here.

| Id | What is wrong or missing | The right line or fact |
|---|---|---|
| S1 | The interim core includes §15.1 to §15.7 | Under the register's own rule they cannot be Stable: upstream has no query fixture (C1). See 01 |
| P1 | The rule "takes the source text of every scalar" cannot give the register's own result for `token_estimate: "12"` | The rule needs the scalar's style (quoted or plain); `docs/findings-inbox/fixtures.md` says so. See 05 |
| P5 | `id` "MUST" match `^[a-z0-9.\-]+$`, cited as `:1681` | `SPEC.md:1681-1682` states the rule in prose. The pattern is written only for `manifests[].id`, at `SPEC.md:755`, and in the JSON Schema |
| P6 | A statement about how the reference bridge handles symbolic links | The interop record marks it "not tested" and "Read, not run". Not used. See 08 |
| P6 | "A violation rejects the manifest", also for a symbolic link | A link can only be seen when content is read; dkcp fails the unit (`content_escapes_root`). See 08 |
| Q6 | Supersession is "order-sensitive" and placed after `not_for` | `SPEC.md:3563-3566` defines a selectable successor by time, audience and access only, so the step does not depend on scoring. See 13 |
| Q7 | An invalid `validated` "counts as stale" | Consistent with `SPEC.md:1081` only because that line is about an absent value; stated in 09 |
| Q8 | The example is cited as `:703-709`; two more places are not cited | The override is at `SPEC.md:709`; `SPEC.md:729` and §4.16 Precedence (`SPEC.md:3104-3112`) also put the unit above the root. See 06 |
| Q8 | Effective sensitivity is "the unit's, else the root `compliance.sensitivity`, else unknown" | `visibility` comes before both (`SPEC.md:3104-3115`). See 06 |
| Q10 | The `temporal_query_conflict` MUST is cited as `:4464-4466` | `SPEC.md:4463-4465` |
| R3 | "an unknown `authority` action is `denied`" as an example of what the specification already does | True for an unknown action name, as a SHOULD (`SPEC.md:3216-3217`). An unknown action value is "silently ignored at runtime" (`SPEC.md:3687`). See 06 |
| T1 | "no canonicalization step" cited as `:4591` | `SPEC.md:4591-4592` |
| T4 | "No exclusions" cited as `:3490` | The words are on `SPEC.md:3491` |
| T5 | "the text gives it standing for every origin and no evidence requirement (`:4559`)" | `SPEC.md:4559` ties the evidence requirement to the "origin within key scope" condition. The sentence that gives a scope-less entry standing is `SPEC.md:4636-4637`; the claim needs both |
| A10 | Stated as "reports a cycle" in the register and as "an error" in the inbox and the proposed pairs | 20 proposes a warning; `SPEC.md:2526-2527` says a cycle is not invalid |
| O1 | That "five lifecycle events" appear in a list of eight (`:4874`), listed as a defect | The text is consistent: `SPEC.md:4869-4870` lists eight event types, and `SPEC.md:4874` names the five lifecycle events among them (`skill_selected` to `verdict_emitted`) |
| Review point (shared component key) | "§16.2a and §16.2b (`SPEC.md:4622-4672`)" | §16.2a is `SPEC.md:4569-4662`; §16.2b starts at `SPEC.md:4663` |
| Review point (allowlist matching) | "Neither says the converse case" | `SPEC.md:4634-4640` gives standing to verified candidates only; the proposed sentence makes that explicit. See 15 |

Additions to the register's evidence, found on the way:

- **S2.** The JSON Schema at the tag describes `kcp_version` as `Current value: "0.31"`: a third "current" value
  beside `"0.20"` (`SPEC.md:205`) and 0.34 (`SPEC.md:3`). See 04.
- **Q1.** Example §15.10.3 uses `relationship: component` (`SPEC.md:4330`), which is not in the vocabulary at
  `SPEC.md:770-776`. See 10.
- **T3.** `SPEC.md:4494` refers to threats "T1–T12"; the table in RFC-0018 §2 has T1 to T14
  (`RFC-0018:95-114`). See 17.
- **T9.** §15.12 (`SPEC.md:4422`) omits a null `valid_from` just as `SPEC.md:3557` does. See 09.
