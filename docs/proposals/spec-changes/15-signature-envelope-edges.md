# 15. Signature envelope: the cases the strict rules do not decide

| | |
|---|---|
| Register ids | SG3, SG4, SG5, SG6, SG7, SG8, SG9, and the two review points "only what verified is matched against the allowlist" and "a reused component key" |
| Priority | 2 (SG3, SG4, SG7, SG8), 3 (SG5, SG6, SG9) |
| Sections of SPEC.md | §16.2a; RFC-0032 §3.3 and §6.2; RFC-0033 §4.6 |
| Breaks a valid manifest | No manifest. Envelopes: only ones built to hit an edge |
| Breaks an implementation | Depends on the JSON reader each verifier uses; see section 5 |
| Adoption | Changes A, C, E, F, H: patch release. B, D, G: minor version. I: needs a decision first |

## 1. Summary

§16.2a is the most precise part of the specification: all 59 upstream vectors pass in this implementation with no
exception. The purpose of its strict rules is, in the words of RFC-0032, "that all verifiers agree on which files
are well formed". Nine cases at the edges are not decided by the text, and verifiers built on different JSON
readers or cryptographic libraries decide them differently. This proposal has one small change per case. Each
change can be accepted or rejected alone.

| Change | Case | Register |
|---|---|---|
| A | Where the duplicate-name rule applies; names compared after decoding | SG3 |
| B | An unpaired surrogate in a compared member | SG4 |
| C | An empty `additional_signatures` | SG5 |
| D | A limit on nesting depth | SG6 |
| E | One numbering of the strict rules | SG9 |
| F | Only a verified candidate is matched against the allowlist | review point |
| G | A hybrid key that reuses the top-level Ed25519 key | review point |
| H | The private key format of the hybrid algorithm | SG8 |
| I | Ed25519 inputs on which libraries differ | SG7 |

## 2. Problem

The rules as they stand:

`SPEC.md:4604-4612`

```text
4. The JSON value is not an object, or the object has two members with the same name.
5. `key_id`, `algorithm`, `public_key` or `signature` is absent or is not a string, or `key_id` is
   the empty string.
6. `public_key` or `signature` is not canonical base64 (RFC 4648 §4, standard alphabet, padded, no
   whitespace): decoding and re-encoding the string must yield the identical string.
7. `additional_signatures` is present and violates a shape rule under "Additional signatures" below.

Member values are compared as sequences of Unicode code points, with no normalization and no case
folding.
```

**A. Duplicate names (SG3).** Rule 4 refuses an object that "has two members with the same name". A verifier
"MUST ignore any other top-level member and MUST NOT let its presence change the result" (`SPEC.md:4590`). The
text does not say whether a repeated name inside the value of an ignored member makes the envelope malformed. It
does not say that names are compared after JSON string decoding (`"key_id"` and `"key_\u0069d"` are then one
name). JSON readers differ: a reader that refuses duplicate names at every depth refuses an envelope that another
reader accepts (`docs/findings-inbox/signature.md`, SG3).

**B. Unpaired surrogate (SG4).** "Member values are compared as sequences of Unicode code points"
(`SPEC.md:4611`). The JSON string `"\ud800"` is valid by the grammar of RFC 8259 and is not a Unicode scalar
value. Some readers keep it and some replace it with U+FFFD (same file, SG4). With replacement, two different
`key_id` values become equal.

**C. Empty `additional_signatures` (SG5).** RFC-0032 has two sentences:

`RFC-0032:539-542`

```text
An envelope is malformed (§3.3, rule 8) if `additional_signatures` is
present and any of these holds:

1. The top-level `algorithm` is not `EdDSA`.
```

`RFC-0032:553`

```text
An empty array is permitted and is the same as an absent member.
```

The specification kept the first and not the second (`SPEC.md:4650-4653`). For a top-level algorithm other than
`EdDSA` and `"additional_signatures": []`, the specification's text says malformed and the RFC's second sentence
says well formed. No upstream vector has the case.

**D. Nesting depth (SG6).** Rule 1 limits the file to 65 536 bytes (`SPEC.md:4599`), which allows about 32 000
levels of nesting inside an ignored member. JSON readers stop at different depths (same file, SG6). One file is
then well formed under one verifier and `failed` under another.

**E. Two numberings (SG9).** The specification has rules 1 to 7 (`SPEC.md:4599-4609`). RFC-0032 has rules 1 to 8
(`RFC-0032:215-229`): the specification's rule 4 is the RFC's rules 4 and 5. The upstream vectors cite the RFC's
numbers, and the specification's own cross-reference "strict-parsing rule 7 above" (`SPEC.md:4650`) is the RFC's
rule 8.

**F. Allowlist matching.**

`SPEC.md:4657-4659`

```text
same way, and the tier is `failed` if any of them fails. An entry whose algorithm the verifier does
not implement is recorded as unsupported and surfaced — in render output or as a bridge warning —
never silently dropped, and it never contributes to the tier.
```

`SPEC.md:4634-4636` gives allowlist standing to a "verified candidate". The text does not say outright that an
entry which was not verified (because its algorithm is not implemented) is never looked up in the allowlist. An
implementation that looks up every recorded entry would give standing to an unverified entry that copies the
`key_id` and `public_key` of a listed key. The upstream fixture
`conformance/upstream/fixtures/serving/additional-signature-unsupported-algorithm-recorded` tests that an
unsupported entry is neither fatal nor needed; it does not test this.

**G. Key reuse.** RFC-0033 forbids using one Ed25519 key both alone and inside a hybrid key:

`RFC-0033:489-498`

```text
The Ed25519 key inside a hybrid key MUST NOT be used as an `EdDSA` key,
and neither component key may be used in any other key or on its own.
RFC 10073 §9.3 states it as a MUST and gives the reason: reuse
"fundamentally undermines the security of the hybrid scheme".

- A signer MUST refuse to produce a dual envelope in which the hybrid
  key's Ed25519 component equals the top-level `EdDSA` key.
- A verifier SHOULD warn when it sees that equality in one envelope, or
  between a hybrid allowlist entry and an `EdDSA` allowlist entry.
  Whether it should refuse is open question 4.
```

Nothing of §5.3 is in §16.2a or §16.2b, and C26 (`SPEC.md:4828-4835`) does not mention it.

**H. Private key format (SG8).** RFC-0033 §4.6 says of signing: "Out of scope for conformance" (`RFC-0033:417`) and
names no private key encoding. RFC 10073 §5.3 defines one. The reference CLI writes a JSON container of its own,
so a hybrid private key file cannot be moved between implementations; envelopes and public keys can
(`docs/findings-inbox/signature.md`, SG8).

**I. Ed25519 edge inputs (SG7).** The registry row says "Ed25519 per RFC 8032 §5.1.7" (`SPEC.md:4621`). RFC-0032
records the gap itself:

`RFC-0032:928-930`

```text
- **Ed25519 edge cases.** Libraries differ on signatures with a
  non-canonical `S` or small-order points. This RFC does not harmonise
  that, and no probe was run for it.
```

The probe was run for this implementation: an envelope whose public key is a small-order point is a valid
signature in two libraries and refused by a third (`docs/findings-inbox/signature.md`, SG7). The same envelope is
then `known` in one verifier and `failed` in another. It cannot reach `trusted`: nobody lists such a key.

## 3. Proposed text

### Change A. Rule 4

**Before** (`SPEC.md:4604`):

```text
4. The JSON value is not an object, or the object has two members with the same name.
```

**After:**

```text
4. The JSON value is not an object, or the envelope object has two members with the same name.
   Names are compared after JSON string decoding, so `"key_id"` and `"key_\u0069d"` are the
   same name. The rule applies to the envelope object and, under rule 7, to each element of
   `additional_signatures`. A repeated name inside the value of an ignored member does not
   make the envelope malformed.
```

### Change B. Scalar values

**Before** (`SPEC.md:4611-4612`):

```text
Member values are compared as sequences of Unicode code points, with no normalization and no case
folding.
```

**After:**

```text
Member values are compared after JSON string decoding, as sequences of Unicode scalar values,
with no normalization and no case folding. An envelope is malformed if the string value of
`key_id`, `algorithm`, `public_key` or `signature`, at the top level or in an element of
`additional_signatures`, contains an escaped surrogate that is not half of a surrogate pair.
```

### Change C. Empty array

**Before** (`SPEC.md:4650-4651`):

```text
[...] It is malformed (strict-parsing rule 7 above) if the top-level `algorithm` is not `EdDSA`,
the value is not an array of at most 4 objects, [...]
```

**After:**

```text
An empty array is the same as an absent member, under every top-level algorithm. A value that
is not an empty array is malformed (strict-parsing rule 7 above) if the top-level `algorithm`
is not `EdDSA`, the value is not an array of at most 4 objects, [...]
```

### Change D. Depth

Add to the strict-parsing rules after `SPEC.md:4603` (rule 3):

```text
   A JSON value nested more than 32 levels deep is not accepted: the envelope is malformed.
   (The envelope itself needs 3 levels.)
```

### Change E. Numbering

RFC-0032 §3.3 is renumbered to the specification's seven rules (its rules 4 and 5 become rule 4), RFC-0032 §6.2
cites "rule 7", and the `rule` member of each vector in the suite's `vectors/envelope/strict-parsing.json` is
updated. The specification is normative and does not change.

### Change F. Allowlist matching

**Before** (`SPEC.md:4657-4659`):

```text
same way, and the tier is `failed` if any of them fails. An entry whose algorithm the verifier does
not implement is recorded as unsupported and surfaced — in render output or as a bridge warning —
never silently dropped, and it never contributes to the tier.
```

**After:**

```text
same way, and the tier is `failed` if any of them fails. An entry whose algorithm the verifier does
not implement is recorded as unsupported and surfaced — in render output or as a bridge warning —
never silently dropped, and it never contributes to the tier. Only a candidate whose signature
verified is matched against the allowlist: an unsupported entry has no allowlist standing,
whatever `key_id` and `public_key` it carries.
```

### Change G. Key reuse

Add to §16.2a, after the paragraph that ends at `SPEC.md:4659`:

```text
**Key independence** (RFC-0033 §5.3). The Ed25519 key inside an `ML-DSA-65-Ed25519` key MUST
NOT be used as an `EdDSA` key. A signer MUST refuse to produce an envelope in which the
hybrid key's Ed25519 component equals the key of an `EdDSA` signature in the same envelope. A
verifier SHOULD warn when it sees that equality among the verified candidates of one
envelope, or between an `ML-DSA-65-Ed25519` allowlist entry and an `EdDSA` allowlist entry.
The warning does not change the tier.
```

### Change H. Private key format

Add to RFC-0033 §4.6, after `RFC-0033:417`:

```text
- A private key file for `ML-DSA-65-Ed25519` is one PKCS#8 `OneAsymmetricKey` in the encoding
  of RFC 10073 §5.3, PEM-armoured. An `EdDSA` private key file is the RFC 8410 encoding.
```

### Change I. Ed25519 edge inputs (one of two)

Add to the `EdDSA` row's rules, after the registry table (`SPEC.md:4621`). Option 1:

```text
For Ed25519, a verifier applies exactly the checks of RFC 8032 §5.1.7 and no others. In
particular it does not refuse a public key because it is a small-order point. It refuses a
signature whose `S` is not below the group order, as §5.1.7 requires.
```

Option 2:

```text
For Ed25519, a verifier applies the checks of RFC 8032 §5.1.7 and in addition MUST refuse a
public key that is a small-order point, in its canonical or a non-canonical encoding.
```

## 4. Conformance

- **Upstream vectors that already agree.** The 25 cases of
  `conformance/upstream/vectors/envelope/strict-parsing.json` and the EdDSA, dispatch and hybrid vectors in
  `conformance/upstream/vectors/signature/`. No upstream vector changes verdict under any change. Change E changes
  the `rule` text of the envelope vectors, not their verdict.
- **Proposed vectors that pin the new text.**

  | Change | File | Vectors |
  |---|---|---|
  | A | `conformance/proposed/vectors/signature/envelope-strict-parsing.json` | `valid-duplicate-name-inside-ignored-member`, `malformed-duplicate-member-escaped-name`, `malformed-additional-signatures-duplicate-member-escaped-name` |
  | B | same file | `malformed-lone-surrogate-key-id` |
  | C | same file | `valid-additional-signatures-empty-under-non-eddsa-top` |
  | D | same file | `valid-nesting-depth-32`, `malformed-nesting-depth-20000` |
  | I | `conformance/proposed/vectors/signature/eddsa-edge-cases.json` | `eddsa-small-order-public-key` (expects valid, which is option 1), `eddsa-non-canonical-s` (invalid under both options) |

- **Needed.**
  - D: a vector at 33 levels, once the number is decided. The proposed malformed vector is at 20 000 levels
    because this implementation has its JSON reader's limit, not the proposed one.
  - B: the same case for `algorithm`, `public_key` and `signature`, and for an element.
  - F: a serving fixture with an allowlist: a top-level signature from a key that is not listed, and an
    unsupported additional entry that carries the `key_id` and `public_key` of a listed key. Expected: the tier of
    the top-level key. An envelope vector cannot express it, because the result depends on an allowlist.
  - G: a fixture whose expected result is "verifies, with a warning". The vector format has no member for a
    warning today.
  - I under option 2: the list of small-order encodings as vectors.

## 5. Compatibility

- **Manifests.** None changes.
- **Verifier.**
  - A: a verifier whose JSON reader refuses duplicate names at every depth must limit that check to the envelope
    object and the elements. The reference verifier already scopes the rule this way
    (`docs/findings-inbox/signature.md`, SG3).
  - B: a verifier must see unpaired surrogates before its JSON reader replaces them.
  - C: none for a verifier that follows RFC-0032 §6.2 as a whole; the reference does.
  - D: a verifier adds a depth check. An envelope with an ignored member nested deeper than 32 levels becomes
    malformed; no producer is known to write one.
  - F: none for a verifier that matches only verified candidates.
  - G: a new warning.
  - I: under option 2, a verifier on a library that accepts small-order keys adds a check; under option 1, a
    verifier on a library that refuses them cannot conform without its own verification code.
- **Signer.** G: refuses a dual envelope with a reused key. H: the reference CLI's hybrid key file changes format;
  existing key files need a one-time conversion.
- **Migration.** None for manifests or envelopes in use.

## 6. Alternatives considered

- **A: refuse a duplicate name at any depth.** Not chosen. It contradicts `SPEC.md:4590`: an ignored member would
  then change the result.
- **B: keep the surrogate and compare code units.** Not chosen. A YAML allowlist cannot write an unpaired
  surrogate, so no entry could ever match it; refusing is simpler than defining a comparison that cannot succeed.
- **C: an empty array under a non-`EdDSA` top level is malformed** (the specification's text read alone). Not
  chosen: "the same as an absent member" can mean nothing less, and an empty array adds no candidate.
- **D: no limit, or the limit of the weakest reader.** Not chosen: the limits of real readers differ and change
  between versions. 32 is far above what an envelope needs and far below every reader's limit.
- **G: refuse the envelope.** Not chosen here. RFC-0033 leaves it as its open question 4 (`RFC-0033:498`); this
  proposal only carries the existing rule into the specification.
- **I: leave it to the library.** Not chosen: the result then differs between verifiers, which the strict rules
  exist to prevent. The choice between options 1 and 2 is the maintainer's.

## 7. Open questions

1. I: option 1 or option 2? Option 1 matches the registry row as written and some libraries; option 2 matches
   others. For a hybrid key, a small-order Ed25519 component makes the Ed25519 half hold for every message; the
   ML-DSA half still has to verify.
2. I: non-canonical encodings of a public key point. RFC 8032 §5.1.3 says decoding fails; two of the three
   libraries probed decode them. Does the specification require the check?
3. D: is 32 the number?
4. G: should a verifier refuse (RFC-0033 open question 4)?

## Corrections to the register

- **The "reused component key" point cites "§16.2a and §16.2b (`SPEC.md:4622-4672`)".** §16.2a is
  `SPEC.md:4569-4662` and §16.2b starts at `SPEC.md:4663`. The claim itself holds: neither section has the rule.
- **The "only what verified" point says neither the text nor a fixture states the case.** The text does imply it:
  `SPEC.md:4634` gives allowlist standing to a "verified candidate" only, and `SPEC.md:4639-4640` chooses among
  "verified" candidates. Change F makes explicit what is implied; it does not fill a hole in the rule.
