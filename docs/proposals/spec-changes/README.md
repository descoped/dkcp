# Specification change proposals

Thirty proposals for changes to the text of the Knowledge Context Protocol specification. Each one turns findings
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
wrong or incomplete and has not been changed yet. A proposal does not build on such a point.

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
| 03 | [Governing fields: decision and enforcement](03-governing-fields-decision-and-enforcement.md) | G1, G3; GA-9 to GA-14, GA-17, GA-20, GA-21 through the vectors | 1, 2 | §14.1; §4.3c; §4.17 | No | No |
| 04 | [`kcp_version`](04-kcp-version.md) | S2 | 1 | Header; §3; §3.1; §6.1; the JSON Schema | No | No; one warning text |
| 05 | [Field types come from KCP, not from YAML](05-scalar-typing.md) | P1, P2 | 1, 2 | §2; §2.1; §4.1.1; §4.3c (note); §7 | A few: a quoted number in an integer field, a scalar in a list field; a duplicate key, a merge key, a second document, a byte order mark, a tag outside the core schema | Yes: every parser |
| 06 | [Unknown, wrong-typed and undeclared values in fields that limit or grant](06-limiting-fields-unknown-and-undeclared.md) | P3, Q8, A7 (part); GA-2, GA-18, M4 to M6 | 2 | §2; §3.5; §4.3a; §4.6c; §4.11; §4.12; §7; §15.2 | None invalid; some get the stricter meaning | Yes: the bridge's sensitivity filter; CLI warnings |
| 07 | [Required unit fields and an empty `units`](07-required-fields.md) | P4 | 1 | §3; §3.1; §4.1; §4.6; §7; §8; §15.2; the JSON Schema | No (loosens) | The CLI and bridge accept more; Python and Java accept a hub without units |
| 08 | [Unit paths](08-unit-paths.md) | P6 | 1 | §4.3; §7; §14; §3.6 (`local_mirror`) | Yes: URL, drive letter, backslash, control character, percent-encoded separator or dot segment | Yes: each parser accepts some of these |
| 09 | [Dates and validity windows](09-dates-and-validity-windows.md) | Q7, T9 (part), M9, M10, V12 | 2 | §4.1.1; §4.22; §15.2; §15.7; §15.12; §15.13; §3.6 | A bound outside RFC 3339 makes its unit inactive | Yes: bounds are compared as strings today |
| 10 | [The baseline scorer](10-baseline-scorer.md) | Q1, Q2, Q3, C1, Q11 | 1, 2, 3 | §15.2 to §15.4; §15.6; §15.10 | No | Yes: the CLI and bridge score differently |
| 11 | [From a question to terms](11-question-to-terms.md) | Q12 | 1 | §15.2a (new) | No | Yes: the CLI and bridge split differently |
| 12 | [Budget selection](12-token-budget.md) | Q4, Q5 | 1, 2 | §15.2 to §15.5 | No | No reference tool implements a budget |
| 13 | [Processing order, supersession and `not_for`](13-processing-order-and-not-for.md) | Q6, Q9 | 2 | §4.20; §4.22; §15.3; §15.4; §15.11 to §15.13 | No | Small: one tie rule; supersession |
| 14 | [Signed and hashed bytes, and line endings](14-raw-bytes-and-line-endings.md) | T1, T2, SG1 | 2, 1, 1 | §3.2; §4.1; §4.21; §16.2a | No | No |
| 15 | [Signature envelope: undecided cases](15-signature-envelope-edges.md) | SG3 to SG9; two review points | 2, 3 | §16.2a; RFC-0032 §3.3, §6.2; RFC-0033 §4.6 | No | Depends on the JSON reader and the Ed25519 library |
| 16 | [`content_hash`: undecided cases](16-content-hash.md) | T4, V5 | 2 | §4.21; §4.21.1; §4.21.2 | No | Small: an error of its own for a unit that contains its manifest, and for a malformed value |
| 17 | [Recency: expiry, rollback, revocation](17-rollback-and-expiry.md) | T3, TR24 to TR29 | 1 | §3.12; §16.2c (new) | No | No (additive) |
| 18 | [Federation traversal and remote fetches](18-federation-and-remote-fetch.md) | T6, T7, P7 (part), V6 and V10 (part) | 1 | §3.2; §3.6; §14.3; §15.8; §16.4; §16.5 (C21) | No | Yes: implicit transitive resolution; where the address is checked |
| 19 | [Free-text fields and the imperative lint](19-free-text-fields.md) | A1, A2, A3, A9, P8 | 3 (P8) | §2 (new §2.3); §4.4; §4.9; §4.20; §7; §16.3 | None invalid; new warnings | Yes: counting unit and truncation |
| 20 | [Five definitions for tools that write manifests](20-authoring-definitions.md) | A4, A5, A6, A10, A7 (part) | none given | §4.18; §4.3a; §4.6; §4.7; §4.6c | No; one new warning, one info | Small |
| 21 | [Three characters that break a line in YAML 1.1 only](21-yaml-1-1-line-breaks.md) | V11 | none given | §2; §7 | Yes: a manifest that contains U+0085, U+2028 or U+2029 | Small: one scan before the loader |
| 22 | [A list entry of the wrong type](22-list-entry-of-the-wrong-type.md) | V13 | none given | §2.1; §4.3b; §3.13; §3.12; §7 | Yes: such an entry in a list of mappings or a list that denies or limits | Small |
| 23 | [§7 as the complete list of errors](23-validation-errors-one-list.md) | V1, V2, V8, V9 | none given | §7; §3.3; §4.3b; §4.3c | No | Only one that reads §7 as complete today |
| 24 | [Limits on a document, after alias expansion](24-limits-on-a-local-document.md) | P7, V14 | 2 | §2 (new §2.4); §14; §3.6 | Only above a ceiling | Yes: alias expansion must be bounded |
| 25 | [Duplicate unit ids, and an id outside the pattern](25-duplicate-unit-ids.md) | P5 | 2 | §4.2; §7 | No | Yes: the unit list, and which unit a duplicated id names |
| 26 | [`action_scope` paths: form and pattern language](26-action-scope-paths.md) | GA-5, GA-7, GA-8 | none given | §4.3a | None invalid; an entry in another form matches nothing | Yes: a checker built on a glob library |
| 27 | [Authority: the scale, the capping table, `grant_ceiling` blocks](27-authority-scale-and-grant-ceiling.md) | GA-1, GA-3, GA-4, GA-15, GA-18, V3 | none given | §3.13; §4.17; §4.3b; §7; RFC-0026 | Yes: another scale than the five levels; a `grant_ceiling` that binds nothing | Yes: a checker that reads the table by name on any scale |
| 28 | [Serving: every retrieval path, and no answer names a hidden unit](28-serving-rules.md) | M1, M2, M7 | none given | §16.5 (C12 and three new rules); §15.2 | No | Yes: a bridge that filters on search only |
| 29 | [A normative annex for the MCP surface](29-mcp-surface-annex.md) | M0 | 1 | §10; Annex A (new) | No | No, where it states what the reference bridges do |
| 30 | [The usage database: one schema file](30-usage-database-schema.md) | O1, U1 to U6, U15 | 1 | §17; RFC-0017 | No | Yes: a writer of `usage.db` |

Priority is the register's: 1 (blocks interoperability or safety), 2, 3. The A, GA, V and M ids have no priority
there, except M0.

Every priority-1 finding of the register is covered: S1, S2, S3, P1, P4, P6, Q1, Q3, Q4, Q12, T2, T3, T6, T7, G1,
G2, C1, SG1, M0, and O1 as raised on the branch `usage/log`.

Proposal 30 points to `docs/proposals/usage-schema/`, which is on the branch `usage/log` and not yet on `main`.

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
| 23, Changes A and C | §7 lists the errors that other sections and the upstream fixtures already require; REQUIRED inside an optional block |
| 27, Change E | The erratum to RFC-0026's worked example |

### In a minor version

These change what a parser, validator, query processor or verifier does. Suggested order, because later ones use
earlier ones:

1. 05 (typing, the YAML rules, the third severity), 21 (line breaks), 06 (unknown and wrong-typed values) and 22
   (list entries): the general rules of §2. 24 (limits) belongs with them.
2. 07 (required fields), 08 (paths, the new forms), 25 (duplicate ids) and 23 Changes B and D.
3. 09 (dates), then 10 (scorer), 11 (terms), 12 (budget) and 13 (order and `not_for`): §15 as a whole, with the
   query fixtures.
4. 15 Changes B, D and G; 16 Change A; 18; 19; 20 Changes A, D and E.
5. 26 and 27 (governance), after 03 is decided: they define what the decisions of 03 compute.
6. 28 (serving rules), then 29 (the MCP annex): 28's fixtures need the paths that 29 names. 30 (the usage
   database) stands alone.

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
| 13, open question 1 | Whether a bridge may return the successor in place of a superseded unit that was the only match |
| 20, Change D and 05, Change F | Info or warning for a `depends_on` cycle; a warning needs the upstream fixture `level2/invalid-circular-dependency` changed |
| 26, open question 1 | The literal pattern language of the text, or gitignore semantics |
| 27, Change A | Whether the scale is fixed (the text) or per manifest |
| 29 | Whether the MCP surface belongs in the specification |

Proposals 01 to 03 are worth deciding first: stability levels, conformance classes and the split of governing
rules make most other changes small and local (register, section 10).

## Not covered here

| Id | Why |
|---|---|
| S5 | The JSON Schema against the prose. The register proposes a CI test and a statement that the schema is an authoring aid; that is a process change. Proposals 04 and 07 change the two schema points they touch. |
| Q10 | The response envelope and a registry of error codes. It depends on C3. Proposal 10 adds the `alias` reason, proposal 12 adds `substituted_for` and `budget_exact`, and proposal 29 uses the envelope for tool results. |
| T5, SG2 | The allowlist format and the publication of keys. This is a new section of the specification (the format is in RFC-0018 §9 today), not a change to existing text. |
| T8, M3 | Attestation gating (C20), and whether the gate may depend on the manifest that is served. The register asks for a statement of what C20 is not; no text change was drafted. Proposal 28 lists it as an open question. |
| T9, first two points | The RFC-0018 example with `confidence: 0.6`, and the two meanings of `load_eligible`. Editorial. The third point is in proposal 09. |
| C2 to C5, SG10, SG11, V6, V7 | The conformance suite's process and format (vectors for pure functions, diagnostic codes, one black-box runner, housekeeping, reason codes in vectors, the suite's README, fixtures without an expected file, upstream's own manifests against upstream's warnings). They are changes to the suite, not to `SPEC.md`. C1 is covered through proposals 10 to 13; proposals 16 and 18 name the two fixtures of V5 and V6 that their text touches. |
| A8 | `sensitivity: internal` and a hosted model. The register proposes no change to the specification. |
| GA-6 | Wildcards in `tools` and `capabilities`. An open question in proposal 26. |
| GA-9 to GA-14, GA-17, GA-20, GA-21 | What a decision reports, which sources apply, what a grant can raise, `spend` with absent sub-fields, a level check with no ceiling. Proposal 03 names the vectors that pin them; a text change for each is not drafted. GA-12 and GA-14 are open questions in proposal 27. |
| GA-16 | Gaps in the §3.14 vocabulary (three triggers called four, no trigger for a held purchase, forced expiry). Not drafted. |
| GA-19 | The same gap as V9. Covered by proposal 23, Change D. |
| V4 | The defaults of `discovery` trip its own warnings. One sentence ("the rules apply to declared values only"); not drafted. |
| V10 | Whether a unit's `delegation`, `compliance` or `rate_limits` block merges with the root block. Pinned by the proposed pairs in `conformance/proposed/fixtures/delegation/`; a text change is not drafted. The `serving` point is in proposal 22 and the federation point in 18. |
| M8, M11 to M17 | A code for a refused read, the content of a unit outside its window, the transport, manifest text in the server's own words, the reserved id, the empty slug, caching, a repeated argument key. M8, M14 and M15 are in the annex of proposal 29; M11 and M12 are open questions in 28 and 29; M13 is one sentence of the annex. M16 is about MCP, not KCP. M17 is not drafted. |
| M18 to M32 | Rules of dkcp's MCP server from its review: limits on a batch, a call and an answer, a repeated key anywhere in a message, the tier of a result, duplicate and undeclared manifests, invisible characters, the MIME type, the fields of a search result, the size of a search answer and the reason of an empty one. Not drafted. |
| U7 to U14, U16 to U18 | Smaller points of the usage log (the row key of `grant_request_events`, `kcp stats` on an empty file, the order among equal counts, file mode and retention, the two definitions of `token_estimate`). They are in `docs/proposals/usage-schema/README.md`; proposal 30 carries O1, U1 to U6 and U15. |
| X6 to X11 | Defects in the reference code. They are not specification changes. |

The register and the findings inbox keep security defects of the reference code out, and so do these proposals.
Where a rule is needed (symbolic links in proposal 08, every retrieval path in proposal 28, one read in
proposal 28), the proposal states the rule from the text and from what this implementation does.

## Corrections to the register

Found while checking every citation against the tag.

### Applied

These were corrected in `docs/spec-findings.md` and the findings inbox in the same change that added proposals 21
to 30.

| Id | What was wrong or missing | Now |
|---|---|---|
| S1 | The interim core includes §15.1 to §15.7 | A sentence says they cannot become Stable until upstream has query fixtures (C1) |
| S2 | Two "current" values were cited | The JSON Schema's `Current value: "0.31"` is named as a third |
| P1 | "takes the source text of every scalar" | "and whether it was quoted" |
| P5 | `id` "MUST" match the pattern, cited as `:1681` | `SPEC.md:1681-1682` states the rule in prose; the pattern is written for `manifests[].id` at `SPEC.md:755` and in the schema |
| P6 | A statement about how the reference bridge handles symbolic links | Removed, here and in `docs/findings-inbox/interop.md` |
| P6 | "A violation rejects the manifest", also for a symbolic link | A lexical violation rejects the manifest; a link that leaves the directory fails the unit when its content is read |
| R3 | "an unknown `authority` action is `denied`" as an example of what the specification already does | An unknown action name SHOULD be treated as `denied` (`SPEC.md:3216-3217`); an unknown action value is ignored (`SPEC.md:3687`) and is listed with the opposite cases |
| T1 | "no canonicalization step" cited as `:4591` | `SPEC.md:4591-4592` |
| T3 | | `SPEC.md:4494` still refers to "T1–T12" |
| T4 | "No exclusions" cited as `:3490` | `SPEC.md:3491` |
| T5 | Standing for every origin and no evidence requirement, cited as `:4559` | Standing is `SPEC.md:4636-4637`; `SPEC.md:4559` ties evidence to the "origin within key scope" condition |
| T9 | | §15.12 (`SPEC.md:4422`) has the same omission; §15.13 and §3.6 handle a null `valid_from` |
| A10 | Stated as "reports a cycle" in the register and as "an error" in the inbox | Both say: not invalid (`SPEC.md:2526-2527`), reported at the third severity, info; a warning is the alternative and needs an upstream fixture changed |
| SG1 | Two commits named for the manifest that the tag's envelope signs | Both are right: the manifest did not change between them. `docs/findings-inbox/signature.md` says so |
| Review point (shared component key) | "§16.2a and §16.2b (`SPEC.md:4622-4672`)" | `SPEC.md:4569-4700` |
| Review point (allowlist matching) | "Neither says the converse case" | The text implies it (`SPEC.md:4634-4640`) and does not state it |

### Open

Not changed in the register. The Q entries are being rewritten on the query engine's branch. O1 is rewritten on
the branch `usage/log`, where the point below no longer appears.

| Id | What is wrong or missing | The right line or fact |
|---|---|---|
| Q1 | An addition: example §15.10.3 uses `relationship: component` (`SPEC.md:4330`) | The value is not in the vocabulary at `SPEC.md:770-776`. See 10 |
| Q6 | Supersession is "order-sensitive" and placed after `not_for` | `SPEC.md:3563-3566` defines a selectable successor by time, audience and access only, so the step does not depend on scoring. See 13 |
| Q7 | An invalid `validated` "counts as stale" | Consistent with `SPEC.md:1081` only because that line is about an absent value; stated in 09 |
| Q8 | The example is cited as `:703-709`; two more places are not cited | The override is at `SPEC.md:709`; `SPEC.md:729` and §4.16 Precedence (`SPEC.md:3104-3112`) also put the unit above the root. See 06 |
| Q8 | Effective sensitivity is "the unit's, else the root `compliance.sensitivity`, else unknown" | `visibility` comes before both (`SPEC.md:3104-3115`). See 06 |
| Q10 | The `temporal_query_conflict` MUST is cited as `:4464-4466` | `SPEC.md:4463-4465` |
| T4 | The recommendation still says to exclude the manifest and its `.sig` from a directory digest | This implementation refuses such a unit (`hash_covers_manifest`), and proposal 16 proposes the refusal |
| O1 (on `main`) | That "five lifecycle events" appear in a list of eight (`:4874`), listed as a defect | The text is consistent: `SPEC.md:4869-4870` lists eight event types, and `SPEC.md:4874` names the five lifecycle events among them |

### In the findings merged since the first twenty proposals

Wrong or imprecise citations found when sections 6, 13 and 14 of the register and their inbox files were checked
against the tag. None changes a finding.

| Where | Says | The tag has |
|---|---|---|
| V1, and N1 in `docs/findings-inbox/core-read.md` | the reject list is `:3694-3704` | `SPEC.md:3695-3704`; line 3694 is blank. The eight conditions are `SPEC.md:3697-3704` |
| V1 | an implementer who reads §7 as complete "fails twelve fixtures" | Thirteen, when `level1/invalid-bad-scope-value` is counted: an unknown `scope` is not in the list of §7 either. See 23 |
| `core-read.md`, P4 | "`SPEC.md:3699` (reject)" for a unit that lacks `scope` or `audience` | Line 3699 is the `project` condition; the unit fields are `SPEC.md:3701` |
| `core-read.md`, N12 (V12) | "§3.5" for the root `temporal` defaults | §3.5 is `compliance`; the rule is `SPEC.md:3567`, in §4.22 |
| `core-read.md`, N10 | "`SPEC.md:813` says inclusive" for a unit's `valid_until` | Line 813 is the rule for sub-manifests in §3.6; for a unit it is `SPEC.md:3559-3561` |
| M1, and `docs/findings-inbox/mcp.md` | the three filters are query fields at `SPEC.md:4074-4079` | `audience` is `SPEC.md:4075`, `sensitivity_max` `SPEC.md:4077`, `exclude_deprecated` `SPEC.md:4080`; line 4074 is `terms` |
| M5, and `mcp.md` | "Units above the ceiling are excluded" at `:4076` | `SPEC.md:4077`; line 4076 is `scope` |
| `mcp.md` | `terms` at `SPEC.md:4073` | `SPEC.md:4074`; line 4073 is the table's separator |

Two points where this repository disagrees with itself, found on the way:

- **An unreadable `sensitivity` under a ceiling.** The table of `manifest/limiting.go` and the pair
  `limiting-fields/sensitivity-wrong-type` read it as `restricted`. The query fixture
  `filter-sensitivity-unknown-value` and M5 put it above every ceiling. The two differ for
  `sensitivity_max: restricted`. Proposal 06 proposes both: read as `restricted`, and above every ceiling.
- **A datetime without an offset.** `docs/findings-inbox/mcp.md` (M10) says an `as_of` of that form is read as
  UTC, and the MCP server does so (`parseAsOf` in `cmd/dkcp/internal/mcpserver/args.go`).
  `docs/findings-inbox/core-read.md` (N10) says a bound of that form is refused, and the register's M10 row says
  anything but a date or an RFC 3339 date-time is `invalid_as_of`. Proposal 09 proposes the refusal for both.
