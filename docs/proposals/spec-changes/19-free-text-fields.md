# 19. Free-text fields: limits, characters and the imperative lint

| | |
|---|---|
| Register ids | A1, A2, A3, A9, P8 |
| Priority | P8 is priority 3; the A ids have no priority in the register |
| Sections of SPEC.md | §4.4, §4.9, §4.20, §7, §16.3; RFC-0018 §6.2 |
| Breaks a valid manifest | None becomes invalid. New warnings; a trigger past 60 code points stops matching past the limit |
| Breaks an implementation | Yes: the reference tools neither truncate nor count the same unit |
| Adoption | Minor version |

## 1. Summary

`intent`, `triggers` and `not_for` are the fields a query matches and an agent reads. Their limits are missing or
cannot be tested: `intent` "MUST be a single sentence" and has no length; a trigger has 60 "characters" in no
stated unit, with a MUST NOT beside a "truncate"; `not_for` has no limit and no stated form. The imperative lint
of §16.3 is normative in its effect and has no rule set and no cases in the suite. This proposal gives the three
fields limits in Unicode code points, one stated recovery, a rule on characters, and a home in the suite for lint
cases.

## 2. Problem

**`intent`.**

`SPEC.md:2305-2306`

```text
The `intent` MUST be a single sentence describing the question this unit answers or the task it
enables. It SHOULD be written in the form of a question or task description rather than a title.
```

"A single sentence" is not defined and no tool can check it. There is no length limit, and nothing says the value
is one line.

**`triggers`.**

`SPEC.md:2549-2554`

```text
**Constraints:**
- Each trigger MUST NOT exceed 60 characters.
- A unit MUST NOT declare more than 20 triggers.
- Trigger values are case-insensitive for matching purposes.
- Parsers SHOULD truncate triggers exceeding 60 characters rather than rejecting the manifest.
- Parsers SHOULD silently ignore triggers beyond the 20th.
```

- "MUST NOT exceed" and "SHOULD truncate ... rather than rejecting" describe the same input. §7 lists both cases
  as warnings (`SPEC.md:3670-3671`).
- "Characters" has no unit. Run at the tag (`docs/findings-inbox/interop.md`, P8;
  `testdata/interop/queries/probe-trigger-limits`): for a trigger of 31 emoji (31 code points, 62 UTF-16 code
  units) the Java validator warns and the Python validator does not. The TypeScript CLI warns about neither
  limit.
- No reference tool truncates: a word that starts after character 60 of a trigger still matches a query, and so
  does the 21st trigger (same record).
- Not stated: whether an empty trigger is valid, and whether two triggers that differ only in letter case are two
  triggers. Matching is case-insensitive (`SPEC.md:2552`).

**`not_for`.**

`SPEC.md:3432`

```text
| `not_for` | OPTIONAL | list of strings | Natural-language descriptions of contexts or questions this unit does NOT address. |
```

No limit on the number of entries or on their length, and no stated form. The form matters because §15.11
matches each entry against the query terms: a long entry contains more words and matches more queries. In the
drafting experiment of this implementation, three models given the same prompt wrote two forms: short noun
phrases, and whole questions copied from other units (`docs/findings-inbox/author.md`, A3).

**Characters.** No rule keeps control characters, bidirectional formatting characters or invisible characters
out of free text. §16 calls free-text fields "an indirect prompt-injection channel" (`SPEC.md:4499`).

**The imperative lint.**

`SPEC.md:4705-4709`

```text
- **Imperative-mood lint.** Free-text fields are descriptive by definition. Imperative
  constructions directed at the reader, and embedded tool-invocation syntax, are
  **quarantined**: withheld from output, recorded with content hash and reason. Describing a
  command ("the build uses `mvn package`") is not flagged. Lint rule sets are versioned and
  recorded in the output (`render.lint_rules`). [...]
```

The behaviour is normative. The rules are left to each renderer (`RFC-0018:767-770`), and consistency is to come
from a corpus:

`RFC-0018:557-560`

```text
Lint rule sets are versioned (`lint_rules` in the output) and live in the
renderer, not the schema — YAML schema languages are too weak for
linguistic rules, and centralizing them keeps Python/Java/TypeScript
implementations consistent via the shared conformance corpus.
```

The suite in `conformance/` has no lint cases. The cases that exist are in the upstream repository's
`experiments/` directory, and the only rule set is in the reference code. Two renderers with different rule sets
quarantine different fields of the same manifest, and `render.lint_rules` records a name that only one of them
knows. The text does not say whether the rules read a text as written or after normalisation.

## 3. Proposed text

### Change A. A common rule for free text

Add to §2, after §2.1:

```text
### 2.3 Free-text fields

`intent`, each entry of `triggers` and each entry of `not_for` are **free-text fields**.

- Lengths are counted in Unicode code points, after normalisation to Normalization Form C.
- A free-text value is one line. It MUST NOT contain a control character (general category
  `Cc`), a line or paragraph separator (`Zl`, `Zp`), a bidirectional formatting character
  (U+061C, U+200E, U+200F, U+202A to U+202E, U+2066 to U+2069), or a character of general
  category `Cf` other than U+200C and U+200D between letters.
- A validator MUST report a value that breaks these rules as a warning. A renderer MUST
  quarantine it (§16.3), as it does a value the imperative lint flags.
```

### Change B. `intent`

**Before** (`SPEC.md:2305-2306`):

```text
The `intent` MUST be a single sentence describing the question this unit answers or the task it
enables. It SHOULD be written in the form of a question or task description rather than a title.
```

**After:**

```text
The `intent` describes the question this unit answers or the task it enables. It MUST NOT be
empty and MUST NOT exceed 200 code points (§2.3). It SHOULD be a single sentence, written in
the form of a question or task description rather than a title.
```

### Change C. `triggers`

**Before** (`SPEC.md:2549-2554`):

```text
**Constraints:**
- Each trigger MUST NOT exceed 60 characters.
- A unit MUST NOT declare more than 20 triggers.
- Trigger values are case-insensitive for matching purposes.
- Parsers SHOULD truncate triggers exceeding 60 characters rather than rejecting the manifest.
- Parsers SHOULD silently ignore triggers beyond the 20th.
```

**After:**

```text
**Constraints** (lengths in code points, §2.3):
- A trigger is not empty and has at most 60 code points.
- A unit has at most 20 triggers.
- Triggers are unique under the matching of §15.4 (`Deploy` and `deploy` are one trigger).

**Recovery.** A manifest that breaks a constraint is still valid. A validator MUST warn. A
parser MUST apply exactly this recovery, so that every implementation matches the same
triggers: an empty trigger is dropped; of two equal triggers the first is kept; a trigger
longer than 60 code points is cut to its first 60 code points; triggers after the twentieth
that remain are dropped.
```

### Change D. `not_for`

**Before** (`SPEC.md:3432`):

```text
| `not_for` | OPTIONAL | list of strings | Natural-language descriptions of contexts or questions this unit does NOT address. |
```

**After:**

```text
| `not_for` | OPTIONAL | list of strings | Topics this unit does NOT address. Each entry is a short noun phrase that names one topic ("Frontend authentication flows"), not a sentence or a question. At most 10 entries, each not empty and at most 200 code points (§2.3). A validator MUST warn about an entry that breaks a limit; a parser drops an empty entry and keeps the others as written. |
```

### Change E. §7 warnings

**Before** (`SPEC.md:3670-3671`):

```text
- A `triggers` entry exceeding 60 characters (truncate and warn)
- More than 20 `triggers` entries on a single unit (ignore excess and warn)
```

**After:**

```text
- A `triggers` entry that is empty, exceeds 60 code points, or equals an earlier entry (§4.9 recovery)
- More than 20 `triggers` entries on a single unit (§4.9 recovery)
- An `intent` that exceeds 200 code points
- A `not_for` list with more than 10 entries, or an entry that is empty or exceeds 200 code points
- A free-text value with a character that §2.3 forbids
```

### Change F. The imperative lint

**Before** (`SPEC.md:4708-4709`):

```text
[...] Lint rule sets are versioned and
  recorded in the output (`render.lint_rules`). [...]
```

**After:**

```text
Lint rule sets are versioned and recorded in the output (`render.lint_rules`) under a
registered name. A rule set reads each text after this normalisation: Normalization Form
KC, removal of the characters §2.3 forbids, and runs of white space folded to one space. A
rule set is conformant when it gives the expected result for every lint vector of the
conformance suite.
```

and RFC-0018 §6.2 (`RFC-0018:557-560`) gets: "The shared conformance corpus is the suite's `vectors/lint/` directory:
each vector is a text and whether the lint flags it."

## 4. Conformance

- **Upstream fixtures that already agree.** None tests a trigger limit, an `intent` length or the lint. None
  changes verdict.
- **Proposed fixtures that pin the new text.**
  - `conformance/proposed/fixtures/triggers/`: `trigger-60-code-points` (no warning), `trigger-61-code-points`,
    `trigger-61-code-points-astral` (code points, not UTF-16 code units), `trigger-61-code-points-combining` (code
    points, not grapheme clusters), `triggers-20`, `triggers-21`, `trigger-empty`,
    `triggers-differ-only-in-case`. Each expects `valid: true` with a warning and the recovered value in
    `values`. The last two are marked open: the register does not say whether they are warnings or errors.
  - `conformance/proposed/vectors/lint/imperative.json`: 76 texts, each with whether the lint flags it, decided by
    hand from the specification's examples and the upstream experiment fixtures. Eight are marked open, where the
    rule set of this implementation gives the other result
    (`conformance/proposed/vectors/lint/README.md`).
- **Needed.** Pairs for an `intent` of 200 and 201 code points and an `intent` of two lines; a `not_for` list of 11
  entries; a free-text value with a bidirectional override and one with a zero-width space; a lint vector for the
  normalisation of Change F.

## 5. Compatibility

- **Manifests.** None becomes invalid. New warnings: an `intent` over 200 code points, a `not_for` over the
  limits, a forbidden character. A trigger longer than 60 code points matches only on its first 60 code points,
  and a 21st trigger no longer matches; in the reference tools both match today.
- **Parser.** Applies the recovery of Change C. Counts code points: the Java parser's count of UTF-16 units and
  any count of bytes change.
- **Validator.** The CLI adds the trigger warnings; all three add the new ones.
- **Renderer.** Quarantines a value with a forbidden character; names its rule set by a registered name;
  normalises before linting.
- **Migration.** `kcp validate` lists the values to shorten or clean.

## 6. Alternatives considered

- **Keep "MUST be a single sentence".** Not chosen. No validator can decide it, and the upstream experiment
  fixtures themselves use an intent of two sentences (`docs/findings-inbox/author.md`, A1).
- **Reject a manifest with a trigger over the limit.** Not chosen. `SPEC.md:2553` and `SPEC.md:3670` choose
  recovery over rejection, and a manifest that is valid today would become invalid. The proposal keeps recovery
  and makes it exact (rule R1).
- **Count grapheme clusters, bytes or UTF-16 code units.** Not chosen. Code points are the one unit every
  language counts the same way without a table (the register's P8). The pair
  `trigger-61-code-points-combining` shows the difference from clusters.
- **Define the lint rule set in the specification.** Not chosen. RFC-0018 decides that rules are versioned
  renderer policy (`RFC-0018:767-770`). Vectors give the consistency the RFC asks for without fixing the rules.
- **Forbid every `Cf` character.** Not chosen (my analysis): U+200C and U+200D are needed inside words of several
  scripts.

## 7. Open questions

1. The numbers. 200 code points for `intent` and for a `not_for` entry, and 10 `not_for` entries, are the limits
   this implementation uses when it drafts (register A1, A3). Are they the right limits for the specification?
2. Is a duplicate or empty trigger a warning (as proposed) or an error?
3. In which language are the lint rules written? The rules that exist are English, and `language` (§4.4c)
   declares the language of the content, not of the manifest's own text (register A9).
4. The form of a `not_for` entry follows from how it is matched. If proposal 13's open question on short terms
   leads to whole-word matching, the advice "a short noun phrase" should be revisited.
