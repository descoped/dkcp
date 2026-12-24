# Proposed vectors

Vector files for pure functions the upstream suite has no vectors for (finding C2 in
[`docs/spec-findings.md`](../../../docs/spec-findings.md)). Each file is JSON with:

- `_note`: what the file pins, the finding it belongs to, and where the expected values came from;
- `finding` and `spec`: the finding and the spec sections;
- `vectors`: the cases. Every case has a `name` and a `note`.

A case with `open: true` pins the answer this implementation gives today to a question the spec does not decide.
It is evidence for a finding, not a proposed rule, and its expected value may change when the spec decides. The test
of each file asserts the number of open cases too: one in `content-hash.json`, five in `temporal-staleness.json`.

The Go tests of the package named below read each file as their test table and assert the number of cases they ran;
`just conformance` runs them. No expected value was produced by the code under test.

| File | Package | Cases |
|---|---|---|
| `content-hash/content-hash.json` | `integrity` | 59 |
| `temporal-window.json` | `temporal` | 45 |
| `temporal-staleness.json` | `temporal` | 20 |
| `address-classification.json` | `federation/netguard` | 105 |
| `signature/envelope-strict-parsing.json` | `signature` | 7 |
| `signature/eddsa-edge-cases.json` | `signature` | 2 |
| `lint/imperative.json` | `lint` | 76 |
| `governance/` (nine files, see its `README.md`) | `governance`; `unreadable.json` in `authority` | 546 |
| `usage/traceparent.json` | `cmd/dkcp/internal/usage` (run by `just check`) | 27 |
| `usage/timestamp-format.json` | `cmd/dkcp/internal/usage` (run by `just check`) | 15 |
| `usage/timestamp-compare.json` | `cmd/dkcp/internal/usage` (run by `just check`) | 18 |
| `usage/tie-order.json` | `cmd/dkcp/internal/usage` (run by `just check`) | 13 |
| `file-system/file-system.json` | `validate` (the test is in `conformance/`) | 52 |
| `question-terms.json` | `query` | 29 |
| `normal-form.json` | `internal/textform` | 39 |
| `trust/origin-normalisation.json` | `trust` | 121 |
| `federation/` (four files, see its `README.md`) | `federation` | 207 |
| `trust/included-units.json` | `trust` | 14 |
| `trust/scope-matching.json` | `trust` | 15 |
| `trust/serving-url-matching.json` | `trust` | 32 |
| `trust/rollback.json` | `trust` | 38 |
| `trust/` (44 case directories in the layout of upstream's serving fixtures, see its `README.md`) | `trust`, run by `TestConformanceProposedTrust` in `conformance/serving_test.go` | 44 |
| `render/render.json` | `render` (the test is in `conformance/`) | 34 |
| `sync/sync.json` | `sync` (the test is in `conformance/`) | 30 |
| `sync/authored.json` | `sync` (the test is in `conformance/`) | 5 |

## `content-hash/` (findings T4 and T2)

The digest of a unit path as SPEC §4.21.1 defines it, and the outcome of verifying a declared `content_hash`.

- `tree/` is a committed directory: an empty file, nested directories, a file with a non-ASCII name (UTF-8, NFC),
  a file with CRLF line endings, a binary file, and names whose bytewise order differs from a locale's order. Its
  bytes must not change; `.gitattributes` marks `conformance/**` as `-text`. A vector without `files` uses it.
- A vector with `files` describes a small tree to create first. Each node has a `path` and one of `content` (UTF-8
  text, written as is), `symlink` (the link target) or `directory: true` (an empty directory). These vectors cover
  what cannot be committed safely: symbolic links, and a manifest inside the unit.
- The root of either tree is the manifest's directory. `manifest` names the manifest relative to it; the default is
  `knowledge.yaml`.

Fields of a vector:

| Field | Meaning |
|---|---|
| `path`, `algorithm` | the unit's `path` and `content_hash.algorithm` |
| `declared` | `content_hash.value`; when present the vector is a verification |
| `expect` | `digest` (compute), `verified`, `mismatch` or `error` |
| `digest` | the digest of the content, lower-case hex; with `hash_covers_manifest` the digest with no exclusion |
| `code` | `content_hash_mismatch`, or the code of the error |
| `hints` | codes that name a likely cause of a mismatch (`crlf_suspected`) |
| `open` | `true` for a case that pins today's answer to an open question (see above) |
| `skip_on` | operating systems (Go's `GOOS` names) on which the case does not run |

`tree_paths` lists the files of `tree/` in bytewise order.

Three cases belong to the review of the leaf packages (`docs/findings-inbox/leaf-review.md`):

- `unit-path-above-symlink` and `file-unit-above-symlink-is-not-the-manifest` (L1): a `path` with a `..` segment
  after a symbolic link names what the file system resolves it to, the parent of the link's target. They are skipped
  on Windows, which resolves `..` in the text of a path before it follows a link.
- `open-file-with-the-bytes-of-a-directory-entry-list` (L2, open): a file whose bytes are the entry list of a
  directory has the digest of that directory, so a declared directory digest verifies against it.

Every `digest` was computed with `find`, `sort` and `shasum`. `expected.sh` is that computation:

```sh
./expected.sh tree          # a directory, SHA-256
./expected.sh tree 512      # SHA-512
./expected.sh tree/crlf.txt # a file
```

## `temporal-window.json` (finding Q7)

A validity window (`valid_from`, `valid_until`), an `as_of` value, and `active`. `null` is an absent bound, which
leaves that end open; `""` is a bound that was written and cannot be read, and such a window is never active. A value
is a date (`YYYY-MM-DD`, the whole UTC day) or an RFC 3339 datetime (one instant). Both bounds are inclusive, and
the unit is active when the window and the `as_of` share at least one instant. `error` is the code of a value that
cannot be parsed; such a vector is never active.

## `temporal-staleness.json` (finding Q7)

`validated`, the evaluation date `on`, `max_age_days`, the expected `age_days` (UTC calendar days from `validated`
to `on`; `null` when it cannot be computed) and `stale` (`age_days > max_age_days`). The ages were computed with
Python's `datetime.date`.

The five open cases pin what the formula of SPEC §15.7 gives for a `validated` in the future (never stale until
`max_age_days` after that date) and for a `max_age_days` of zero or less (L7 and L8 in
`docs/findings-inbox/leaf-review.md`).

## `address-classification.json` (finding T7)

An IP `address`, whether a fetcher may connect to it (`allowed`), the `reason` code of a refusal and the `range`
that decides it (`null` when the reason is the rule that IPv6 global unicast is `2000::/3` only). There is at least
one vector for every refused range and every reason code, and vectors at the edges of the main IPv4 ranges. The
expected values were written from the RFCs the notes cite.

## `usage/` (findings U3, U5 and U9)

Four pure rules of the usage log (SPEC §17). The package that runs them is in the command's module, which
`just conformance` does not reach; `just check` runs them.

- `traceparent.json` (U3): a `value` and whether a writer stores it as `correlation_id` (`valid`). Version 00 of
  the W3C `traceparent` in its exact form, with ids that are not all zeros. Written from the W3C recommendation.
- `timestamp-format.json` (U5): an `instant` (RFC 3339, any offset, up to nine fractional digits) and the text a
  writer stores for it (`stored`): UTC with exactly three fractional digits, cut and not rounded. The vectors are
  in ascending order of their instants, and the test also asserts that the stored texts are in ascending byte
  order.
- `timestamp-compare.json` (U5): a `stored` timestamp, the start of a period (`since`), whether a reader that
  compares the texts counts the event (`counted`) and whether the event's instant is in the period (`in_period`).
  The two agree for every stored value in the fixed form. They disagree, in both directions, for the other forms
  that upstream's writers produce; those vectors have `though` in their names. Worked out byte by byte; each note
  names the bytes that decide.
- `tie-order.json` (U9): `counts` (keys and how often each occurs, in the order the rows are written), a `limit`
  and the full expected order (`ranking`): count descending, then the key's UTF-8 bytes ascending. A list with a
  limit is the first `limit` entries. The test runs each vector as units, as queries and as grant triggers.

## `file-system/` (findings F1 to F11)

What a validator reports when it compares a manifest with the directory it sits in: a path that names no file, a
declared hash that does not match, a signature file the manifest does not declare. The upstream suite has no such
family, because its validation pairs are a manifest alone.

A vector is a small tree with the manifest in it. `files` uses the node format of `content-hash/`, with one more
kind: each node has a `path` and one of `content` (UTF-8 text, written as is), `symlink` (the link target),
`directory: true` (an empty directory) or `hardlink` (the path of an existing file that this is a second name of).
The nodes are created in order. A runner that cannot create a link on its platform skips the vector.

| Field | Meaning |
|---|---|
| `files` | the tree; the manifest is one of its nodes |
| `manifest` | the manifest's path in the tree; the default is `knowledge.yaml`. Its directory is the root, and unit paths are relative to it |
| `valid` | `false` when a diagnostic is an error |
| `diagnostics` | the complete list for the manifest, static rules included, in order: by line, then column, then code. Each entry has `code`, `severity` and, when the diagnostic is about a unit, `unit` |
| `basis` | `spec` when the specification states the outcome, `proposal` when it is silent and the vector pins the resolution of the finding |
| `finding` | the finding in [`docs/spec-findings.md`](../../../docs/spec-findings.md) |
| `open`, `skip_on` | as in `content-hash/`. The runner reads both; no vector uses either, because every vector gives the same result on every platform |

The vectors hold only trees that every platform can create and that give the same result on every platform. Named
pipes, file permissions and a name in another Unicode normal form are tested in `validate/` and skipped where the
platform cannot make them. Every digest was computed with Python's `hashlib`; the expected diagnostics were written
by hand from the rules.

`TestConformanceProposedFileSystem` in `conformance/proposed_file_system_test.go` runs them.
## `question-terms.json` (finding Q12)

A question in free `text` and the `terms` it becomes, in order: the step before a query that SPEC §15.2 does not
define and the two reference tools do differently. The rule: put the text in the normal form of matching (NFC,
Unicode simple case folding, NFC again; finding Q2); split on Unicode white space; trim every character of general
category P or S from both ends of each word; drop a word with nothing left and a word that repeats an earlier one.
No word is dropped for being short or common. The expected terms were derived by hand from the rule.

The function is bounded and refuses what is over a bound: a text of more than 8192 bytes (`question_too_long`),
text that is not UTF-8 (`question_invalid`), more than 64 different terms (`too_many_terms`) and a term of more
than 256 code points (`term_too_long`). The vectors have no case for the bounds; the tests of the `query` package
do.

## `normal-form.json` (finding Q2)

A `text` and its `normal` form: the form in which the core compares text without regard to letter case. It is
Unicode Normalization Form C, then simple case folding (status C and S of `CaseFolding.txt`, one code point for
one), then Form C again. A query term is matched in it (SPEC §15.4), and two triggers of a unit are the same trigger
when they are equal in it (finding A2), so the two rules cannot disagree.

Both fields are sequences of code points written as `U+XXXX` and separated by one space, so that no editor or JSON
library changes the encoding under test. The empty sequence is the empty string. The expected values were derived
by hand from `UnicodeData.txt` and `CaseFolding.txt` of Unicode 17.0.0.

The cases cover what a lower-casing function gets wrong (the final sigma, the Kelvin sign, the long s, Cherokee),
what full case folding would change and simple folding does not (the sharp s, the dotted capital I, the ligature
`fi`), composition after folding (a capital J with a combining caron), the order of two combining marks, and
compatibility forms, which are kept (Form C, not Form KC).
## `trust/` (findings TR1 to TR29, T2, T3, T4 and SG1)

Two kinds of files, described in [`trust/README.md`](trust/README.md).

- `included-units.json` (MC9, RD4), in the format above: what a consumer may do with a unit of an included manifest,
  by the tier of the composing manifest and by whether the include is verified. Each vector has a `basis`, as below.
- Three vector files in the format above, for the pure functions the trust tier rests on: the origin of a git
  remote or a fetch URL (`origin-normalisation.json`, TR6), whether a scope domain covers an origin
  (`scope-matching.json`, TR17) and whether a retrieval URL is in `serving.manifest` (`serving-url-matching.json`,
  TR14). Each vector has a `basis`: `spec` when the expected value follows from the specification text, `proposed`
  when it decides a case the text does not cover.
- `rollback.json` (T3, TR24 to TR29): what a consumer remembers of a manifest, the one it is given now, the answer of
  the rollback check, the tier and what it remembers afterwards.
- 42 case directories in the layout of `conformance/upstream/fixtures/serving/`: a manifest, an optional signature
  envelope, an optional allowlist, the content files and `expected.json`. They are not vectors of a pure function:
  the expected tier depends on an allowlist and an origin, which a vector of the signature format cannot state.
  They cover what the 28 upstream serving cases do not: a pin for an ordinary key, origin evidence, the policy,
  the serving binding, the granted kinds, the allowlist file itself, an entry that was not checked and copies an
  allowlisted key (TR7), two signatures in both orders (TR3) and a key rotation with a revoked key (T3). 16 have
  `"_open": true`: the specification does not decide their result.

## `sync/` (findings SY1 to SY10)

What a tool changes when it makes the computed fields of a manifest agree with the files: `content_hash`,
`hints.size_bytes`, `hints.token_estimate` with its method, the two sums in the root `hints`, and `updated`. The
upstream suite has no such family.

A vector is a small tree with the manifest in it, in the node format of `file-system/`.

| Field | Meaning |
|---|---|
| `files` | the tree; the manifest is `knowledge.yaml` |
| `now` | the clock, RFC 3339 with an offset |
| `hashes` | `all`: every local unit gets a `content_hash`; `existing`: only declared ones are refreshed |
| `changes` | the complete list: the units in declaration order, then the root. Each has `field`, `old` (empty when the field is not declared), `new`, and `unit` when it is a field of a unit. A `content_hash` is written `algorithm:value` |
| `diagnostics` | the complete list, as in `file-system/` |
| `error` | in place of the two: the code of a manifest that is not synced at all |
| `basis`, `finding` | as in `file-system/` |

The runner also makes the changes and runs again a day later: the second run must have none. How a change is written
in YAML is not part of a vector; `sync/testdata/golden/` holds the exact bytes this implementation writes.
`x-dkcp-review` is an extension field of this implementation; SY1 proposes a field of the specification for it.

`TestConformanceProposedSync` in `conformance/proposed_sync_test.go` runs them.
`fi`), composition after folding (a capital J with a combining caron), the order of two combining marks,
compatibility forms, which are kept (Form C, not Form KC), and more than thirty combining marks in a row. Form C has
no limit there; a library that writes stream-safe text (UAX #15) inserts U+034F and is not in Form C.

### `sync/authored.json` (findings SY14 and SY15)

What a tool declares when it adds the summary of a unit, or changes the search terms of one.

- `manifest` is the text of the manifest, and `now` the clock.
- `summary` says that a tool made a summary with this `content` for `unit`; `tuning` says that a tool proposes these
  `triggers` and `not_for` for `unit`. A vector has one of them.
- `units` is the complete list of units afterwards, with every field and value. The order of fields does not count.
- `diagnostics` is the complete list of what the tool reports: `code`, `severity` and `unit`.

## `render/` (findings RD1 to RD26)

What a trusted render says about a manifest: which units are load eligible, what is dropped and quarantined, and the
leaf counts. The upstream suite has no such family; upstream's own cases are an experiment, not fixtures. A vector pins
decisions and records, not the bytes of an output, because the output format is not specified that far (RD11).

| Field | Meaning |
|---|---|
| `files` | the tree, in the node format of `file-system/`; the manifest is `knowledge.yaml` |
| `tier` | the trust tier the consumer decided. The runner signs the manifest so that it gets it |
| `as_of`, `sensitivity_max`, `require_unit_hashes` | the options; absent is not set |
| `units` | the complete list of the units in the output, with the first `reason` of a pointer |
| `dropped`, `quarantined` | the complete lists, in any order |
| `stats` | the leaf counts, where the vector pins them |
| `error` | in place of these: the code of a refusal |

Twenty-eight vectors are `open`: they pin today's answer where the spec has none.
