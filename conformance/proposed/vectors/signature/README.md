# Proposed vectors: signature envelope and Ed25519

Vectors for cases on which RFC-0032 is silent or states two things. They are in the formats of the upstream files
they extend, so that they can be offered upstream unchanged. The one addition is the member `_note`, on each file and
on each vector: it names the finding and says where the expected result is a proposed answer and not what the spec
says today. The findings are described in
[`docs/findings-inbox/signature.md`](../../../../docs/findings-inbox/signature.md).

| File | Format of | Vectors |
|------|-----------|---------|
| `envelope-strict-parsing.json` | `conformance/upstream/vectors/envelope/strict-parsing.json` | 7 |
| `eddsa-edge-cases.json` | `conformance/upstream/vectors/signature/eddsa.json` | 2 |

## `envelope-strict-parsing.json`

| Vector | Finding | Expected |
|--------|---------|----------|
| `valid-duplicate-name-inside-ignored-member` | SG3, where the duplicate-name rule applies | valid |
| `malformed-duplicate-member-escaped-name` | SG3 | malformed |
| `malformed-additional-signatures-duplicate-member-escaped-name` | SG3 | malformed |
| `malformed-lone-surrogate-key-id` | SG4, an escaped unpaired surrogate in a compared member | malformed |
| `valid-additional-signatures-empty-under-non-eddsa-top` | SG5, an empty `additional_signatures` under a top level that is not `EdDSA` | valid |
| `valid-nesting-depth-32` | SG6, nesting depth has no limit | valid |
| `malformed-nesting-depth-20000` | SG6 | malformed |

The two SG6 vectors are far apart on purpose. The finding proposes a depth limit of 32, and the spec has none yet.
This implementation stops at the 10,000 levels of Go's JSON reader, so it gives the expected result for both
vectors, and would not for a vector one level above the proposed limit. That vector belongs here once the number
is decided.

## `eddsa-edge-cases.json`

| Vector | Finding | Expected |
|--------|---------|----------|
| `eddsa-small-order-public-key` | SG7, Ed25519 inputs on which libraries differ | valid |
| `eddsa-non-canonical-s` | SG7 | invalid |

The first vector decides a case that the spec leaves open: exactly RFC 8032 §5.1.7, with no further check of the
public key. Go's `crypto/ed25519` and the OpenSSL command line give that result; Node's `crypto` refuses the
signature. If the spec decides to refuse small-order keys, the vector stays and its expected result becomes
`invalid`.

## Tests

`TestConformanceProposedEnvelopeVectors` and `TestConformanceProposedEdDSAVectors` in `signature/` run the two files
and assert the number of vectors. `just conformance` runs them.
