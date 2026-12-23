# Proposed vectors

Vector files for pure functions the upstream suite has no vectors for (finding C2 in
[`docs/spec-findings.md`](../../../docs/spec-findings.md)). Each file is JSON with:

- `_note`: what the file pins, the finding it belongs to, and where the expected values came from;
- `finding` and `spec`: the finding and the spec sections;
- `vectors`: the cases. Every case has a `name` and a `note`.

The Go tests of the package named below read each file as their test table and assert the number of cases they ran;
`just conformance` runs them. No expected value was produced by the code under test.

| File | Package | Cases |
|---|---|---|
| `content-hash/content-hash.json` | `integrity` | 56 |
| `temporal-window.json` | `temporal` | 43 |
| `temporal-staleness.json` | `temporal` | 16 |
| `address-classification.json` | `federation/netguard` | 105 |
| `signature/envelope-strict-parsing.json` | `signature` | 7 |
| `signature/eddsa-edge-cases.json` | `signature` | 2 |
| `lint/imperative.json` | `author/lint` (run by `just check`) | 76 |
| `governance/` (six files, see its `README.md`) | `governance` | 254 |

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

`tree_paths` lists the files of `tree/` in bytewise order.

Every `digest` was computed with `find`, `sort` and `shasum`. `expected.sh` is that computation:

```sh
./expected.sh tree          # a directory, SHA-256
./expected.sh tree 512      # SHA-512
./expected.sh tree/crlf.txt # a file
```

## `temporal-window.json` (finding Q7)

A validity window (`valid_from`, `valid_until`; `null` is an absent bound), an `as_of` value, and `active`. A value
is a date (`YYYY-MM-DD`, the whole UTC day) or an RFC 3339 datetime (one instant). Both bounds are inclusive, and
the unit is active when the window and the `as_of` share at least one instant. `error` is the code of a value that
cannot be parsed; such a vector is never active.

## `temporal-staleness.json` (finding Q7)

`validated`, the evaluation date `on`, `max_age_days`, the expected `age_days` (UTC calendar days from `validated`
to `on`; `null` when it cannot be computed) and `stale` (`age_days > max_age_days`). The ages were computed with
Python's `datetime.date`.

## `address-classification.json` (finding T7)

An IP `address`, whether a fetcher may connect to it (`allowed`), the `reason` code of a refusal and the `range`
that decides it (`null` when the reason is the rule that IPv6 global unicast is `2000::/3` only). There is at least
one vector for every refused range and every reason code, and vectors at the edges of the main IPv4 ranges. The
expected values were written from the RFCs the notes cite.
