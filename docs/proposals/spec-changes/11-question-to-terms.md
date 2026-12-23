# 11. From a question to terms

| | |
|---|---|
| Register ids | Q12 |
| Priority | 1 |
| Sections of SPEC.md | §15.2 (a new §15.2a) |
| Breaks a valid manifest | No |
| Breaks an implementation | Yes: the reference CLI and bridge each split a question their own way |
| Adoption | Minor version |

## 1. Summary

§15 defines a query over `terms`, a list of strings. Every tool that a person or an agent uses takes one string: a
question. The specification does not say how a question becomes terms, and the two reference tools do it
differently, so the same question gives different results. This proposal adds one short subsection that defines
the step.

## 2. Problem

**The request has a list.**

`SPEC.md:4074`

```text
| `terms` | `list[string]` | `[]` | Free-text search terms. Matched against `triggers`, `intent`, `id`, and `path`. |
```

Nothing in §15 mentions a question in free text. The worked examples write lists (`SPEC.md:4242`,
`SPEC.md:4304`, `SPEC.md:4336`, `SPEC.md:4386`).

**Both reference tools take one string, and split it differently.** Run at the tag
(`docs/findings-inbox/interop.md`, N2 and N3):

| Step | TypeScript CLI | TypeScript bridge |
|---|---|---|
| Split | on white space | on white space |
| Short words | drops words of fewer than three characters | keeps every word |
| Punctuation | kept on the word | kept on the word |

Results:

- `how do I rotate an API key` (`testdata/interop/queries/probe-multi-word`): the CLI returns one unit with score
  14; the bridge returns two, with 28 and 11, because `do`, `I` and `an` are terms and match as substrings.
- `how do I deploy?` (`testdata/interop/queries/probe-punctuation`), against a unit with the trigger `deploy`: the
  CLI returns nothing, because the term is `deploy?`. Without the question mark it returns the unit. This question
  is the example in the CLI's own usage text.
- On the 14 questions of `testdata/interop/questions.json` that the bridge can answer at the tag, the two tools
  return different results for 11 (`testdata/interop/diffs/kcp-cli--kcp-mcp.txt`).

**The step interacts with `not_for`.** §15.11 compares each `not_for` entry with the terms by substring
(`SPEC.md:4372-4373`). With one-word terms, one shared word fires the rule; with the term `I`, any entry that
contains the letter i fires it (`testdata/interop/queries/probe-not-for-strict`). Under `not_for_strict: true` the
unit is then excluded.

## 3. Proposed text

### Change A. A new subsection after §15.2

Insert before `SPEC.md:4089` ("### 15.3 Query Response Shape"):

```text
### 15.2a From a Question to Terms

A query request carries `terms`. An interface that accepts a question as one string (a
command line, an MCP tool, a search box) MUST derive `terms` from it as follows, and in no
other way:

1. Split the string at every run of characters with the Unicode property `White_Space`.
2. From each word, remove leading and trailing characters of the Unicode general category
   Punctuation (`P`). Characters inside the word stay: `api-key` and `v0.34` are unchanged.
3. Drop a word that is now empty.
4. Drop a word that equals an earlier word under the normalisation of §15.4.

The remaining words, in their order, are the `terms`. The words are not changed otherwise: no
stemming, no stop-word list, no minimum length.

An interface that accepts terms directly passes them on unchanged; this section does not
apply to it. An interface MAY offer both.

    Question: How do I deploy?
    Terms:    ["How", "do", "I", "deploy"]

    Question: rotate the "api-key", then verify
    Terms:    ["rotate", "the", "api-key", "then", "verify"]
```

Without proposal 10, "the normalisation of §15.4" is replaced by "case-insensitive comparison".

## 4. Conformance

- **Upstream fixtures.** None. None changes verdict.
- **Proposed fixtures.** None exist. The register says: "Pending: vectors of a question in text with the expected
  terms". The cases needed, as vectors of a string and the expected list:
  - a plain question; a question that ends in `?`; a comma after a word; quotation marks around a word;
  - a word with inner punctuation (`api-key`, `v0.34`, `user@example.com`);
  - a word that is only punctuation (`-`, `...`);
  - tabs, line breaks, a no-break space (U+00A0) and an ideographic space (U+3000) as separators;
  - a repeated word, and a word repeated with different case (`Deploy deploy`);
  - an empty string and a string of white space (no terms);
  - non-ASCII punctuation (`¿`, `«`, `»`, `。`);
  - a string in a script without spaces (one term).
- **Recorded behaviour of the reference tools today.** `testdata/interop/queries/probe-punctuation`,
  `testdata/interop/queries/probe-multi-word`, and the questions in `testdata/interop/questions.json`.

## 5. Compatibility

- **Manifests.** None changes meaning or validity.
- **CLI.** Trims punctuation, and stops dropping words of fewer than three characters.
- **Bridge.** Trims punctuation and drops repeated words. Its MCP tool keeps the one-string field.
- **Results.** Both tools then send the same terms for the same question. With proposal 10, a short word such as
  `I` still matches as a substring; see open question 1.
- **Migration.** None for manifests. A caller that wants exact control sends `terms`.

## 6. Alternatives considered

- **Leave it to each interface.** Not chosen. The register's evidence (Q12): the two reference tools disagree on
  11 of 14 questions, and no test can show which is right.
- **Drop short words (the CLI's rule).** Not chosen (my analysis). A length rule drops real terms (`CI`, `go`,
  `S3`) and its effect differs by language.
- **A stop-word list.** Not chosen. It needs a list per language, and the manifest's language is a per-unit
  field.
- **Tokenise by Unicode word boundaries (UAX #29)** (my analysis). Not chosen. It splits `api-key` into `api` and
  `key`, and the examples of §15.10 use such terms whole (`SPEC.md:4336`). It also needs a table that standard
  libraries do not all ship.
- **Also trim symbols (general category `S`)** (my analysis). Not chosen: `c++` would become `c`.

## 7. Open questions

1. A guard for very short terms. With substring matching, the term `I` matches almost every field and fires
   almost every `not_for` entry. The register leaves the choice open, to be measured together with Q9: a minimum
   term length for `not_for` only, or matching whole words. Proposal 13 states the `not_for` rule without a guard.
2. Should a quoted phrase in the question become one term (`"expense report"`)? §15.10.1 uses a two-word term
   (`SPEC.md:4242`), and step 1 can never produce one.
3. Category `P` trims the `#` of `c#` and the leading dot of `.net`. Is a narrower set (sentence punctuation and
   quotation marks) better? (My question.)
