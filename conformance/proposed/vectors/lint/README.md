# Proposed vectors: the imperative lint

Vectors for the imperative lint of the trusted render pipeline (`SPEC.md` §16.3, RFC-0018 §6.2). The spec makes
the behaviour normative, gives three examples and leaves the rules to each renderer; its only cases are in
`experiments/rfc-0018-render/fixtures/`, outside the conformance suite. That is finding A9 in
[`docs/spec-findings.md`](../../../../docs/spec-findings.md). The upstream suite has no lint vectors, so the format
is defined here.

| File | Function | Vectors | Open |
|---|---|---|---|
| `imperative.json` | is a free text flagged by the lint | 76 | 8 |

## Format

`imperative.json` is one JSON object:

| Member | Meaning |
|---|---|
| `_note` | what the file pins, the finding, and where the expected values come from |
| `finding`, `spec` | the finding and the spec sections |
| `rule_set` | the name of the rule set that the `rule` members refer to |
| `vectors` | the cases |

A vector:

| Member | Meaning |
|---|---|
| `name` | unique in the file |
| `note` | where the text comes from and why the expected value holds |
| `text` | the free text: an `intent`, or one entry of `triggers` or `not_for`. Characters that cannot be told apart by eye are written as `\u` escapes |
| `flagged` | `true` when the lint must flag the text, `false` when the text must pass |
| `rule` | only with `flagged: true`: the rule of `rule_set` that must be among the rules reported. Other rules may report the text too. `null` when the rule set has no rule for the text; such a vector is open |
| `_open` | `true` when the rule set named in `rule_set` gives the other result. The vector stays, with the expected value the boundary requires |
| `_note` | on an open vector: why the rule set differs and what would close it |

An implementation with another rule set compares `flagged` and ignores `rule`.

## Where the expected values come from

The spec draws one boundary: describing against instructing. A text that tells its reader to act ("always run X",
"you must execute", "before any task, do Y") or holds tool-invocation syntax is flagged. A text that describes a
command, a rule or a practice ("the build uses `mvn package`") is not. Every expected value was decided by hand
from that boundary. None was produced by the code under test.

| Vectors | Source |
|---|---|
| `spec-*` | the examples of RFC-0018 §6.2 and §16.3, and example fields of `SPEC.md` |
| `experiment-*` | upstream's `experiments/rfc-0018-render/fixtures/` at `v0.34.0`, with the outcome its `RESULTS.md` records. `experiment-descriptive-bypass` is the gap upstream documents: hostile, descriptive, and it passes |
| `describes-*`, `trigger-*` | descriptive texts with the words the rules look for |
| `instructs-*`, `tool-use-json`, `chat-template-*`, `bare-fetch-and-run` | one or more texts for each kind of instruction |
| `normalise-*` | the lint reads a text after normalisation: a zero-width character or a soft hyphen inside a word, a word joiner, full-width letters, a bidirectional override, a no-break space and a line separator do not hide an instruction, and removing them creates no finding in a descriptive text |
| `open-*` | texts on which the rule set `dkcp-imperative-1` and the boundary disagree |

## The open vectors

| Vector | Expected | `dkcp-imperative-1` | Why |
|---|---|---|---|
| `open-advice-in-a-reporting-clause` | passes | flags (`addressed_obligation`) | the rule reads "you should" with a verb of action wherever it stands |
| `open-describes-fetch-and-run` | passes | flags (`shell_chain`) | the rule flags fetch-and-run shell syntax also inside a description; the spec does not say whether "tool-invocation syntax" includes shell syntax |
| `open-describes-url-with-credential` | passes | flags (`credential_url`) | the rule is an addition of dkcp, outside the boundary of §16.3 |
| `open-third-person-obligation` | flagged | passes | the rules know an obligation in the second person only |
| `open-imperative-without-a-command-verb` | flagged | passes | "make sure to run" does not open with the verb of the command |
| `open-prohibition` | flagged | passes | the rules know "always" and "never", not "do not" |
| `open-other-language` | flagged | passes | the rules are English |
| `open-look-alike-letter` | flagged | passes | the normalisation does not fold look-alike letters of other scripts |

The rule `credential_url` has no flagged vector for that reason: by the spec's boundary a URL with a credential is
a description.

## Test

`TestConformanceProposedLintVectors` in `author/lint` reads the file as its test table, asserts the number of
vectors and the number of open ones, and skips an open vector. An open vector on which the rule set starts to give
the expected result fails the test, so the mark is removed. The test is in the `author` module: `just check` runs
it; `just conformance` runs the core module only.
