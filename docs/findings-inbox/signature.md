# Findings from the `signature` package

Found while implementing the signature envelope, the algorithm registry, verification and signing from `SPEC.md`
§16.2a and §16.2b, RFC-0032 and RFC-0033 at tag `v0.34.0`. To be merged into [`../spec-findings.md`](../spec-findings.md)
under "5. Integrity and trust".

Line numbers are those of the tag. `RFC-0032` and `RFC-0033` are the files
`RFC-0032-Signature-Envelope-and-Algorithm-Registry.md` and `RFC-0033-Hybrid-Post-Quantum-Signature-Registration.md`.
"Reference" is upstream's `shared/src/signature.ts`. Every probe named here was run on 2026-12-23 with Go 1.27.5,
OpenSSL 4.1.1, Node 26.15.0 and Python 3.13.17.

**What held.** The signature design is as precise as `spec-findings.md` says. All 59 upstream vectors pass with no
exception: 25 envelope, 5 EdDSA, 3 dispatch, 26 hybrid. The message representative, the two contexts and the key
encoding could be written from the RFC text alone, and the RFC 10073 Appendix E vectors and a check with
`node:crypto` agree with the result. The findings below are at the edges: cases the rules do not decide, one
claim in the reference code that is wrong, and two defects in upstream's own release.

| # | Finding | Kind | Relation to T1 to T5 |
|---|---|---|---|
| SG1 | The envelope of upstream's own manifest does not verify at the tag | defect in the release | new; same family as T2 |
| SG2 | The public key of that signature is published nowhere | defect in the release | adds to T5 |
| SG3 | Where the duplicate-name rule applies | silent, vectors missing | new |
| SG4 | An escaped unpaired surrogate in a compared member | silent | new |
| SG5 | An empty `additional_signatures` under a top level that is not `EdDSA` | RFC and spec disagree | new |
| SG6 | Nesting depth has no limit | silent | adds to P7 |
| SG7 | Ed25519 inputs on which libraries differ | open in RFC-0032 §13, now with evidence | new |
| SG8 | The private key format of the hybrid algorithm | reference code contradicts RFC 10073 | new |
| SG9 | Two numberings of the strict rules | editorial | new |
| SG10 | No reason codes for a refusal | silent | instance of C3 |
| SG11 | The suite's README describes the vectors as unused | editorial | instance of C5 |
| — | Raw bytes, no canonical form | confirmed by tests | confirms T1, T2 and R6 |

T3 (freshness, rollback, revocation) and T4 (`content_hash`) are outside this package and were not examined.

---

## SG1. The envelope of upstream's own manifest does not verify at the tag (priority 1)

- **Evidence.** At `v0.34.0` (commit `b5d39ab`), `knowledge.yaml.sig` is a well-formed `EdDSA` envelope from key
  `cantara-repos-2026` whose signature is not valid over `knowledge.yaml`. It is the valid signature of the
  manifest of the parent commit `6d3d5a7` (the same bytes as at `89150c9`, the commit
  `docs/findings-inbox/interop.md` names: the manifest did not change between the two). The next commit, `8cf71c8` ("chore(kcp): update knowledge.yaml.sig
  [skip-sign]", by `github-actions[bot]`, 29 seconds after the tagged commit), carries the right signature, and no
  tag contains it. `.github/workflows/sign-kcp.yml:3-6` signs on a push to `main` that changes `knowledge.yaml`,
  so the signature always arrives one commit after the manifest. OpenSSL gives the same three answers
  (`openssl pkeyutl -verify -rawin`): tag manifest with tag envelope fails; tag manifest with the envelope of
  `8cf71c8` verifies; the manifest of `6d3d5a7` with the tag envelope verifies.
- **Why it matters.** Anyone who checks out the release tag of the protocol's own repository and verifies gets
  tier `failed`, for an untouched tree. Every release tagged on a commit that changes the manifest has this
  defect. It is the same failure as T2 from another cause: bytes and signature that do not belong together, with
  no hint why.
- **What dkcp does.** The corpus is unchanged. `TestCorpusUpstreamSignatureAtTagIsStale` pins the defect
  (reason `signature_invalid`), and `TestCorpusUpstreamManifestVerifies` verifies the same manifest with the
  envelope of `8cf71c8`, copied to `signature/testdata/upstream-resigned/` with its provenance.
- **Proposed change.** Process: sign in the pull request or tag the signing commit, and run `kcp verify` on the
  tag in release CI. Spec: a note in §16.2a that a manifest and its envelope are published together, and that a
  verifier which finds a well-formed envelope from an allowlisted key with an invalid signature SHOULD name the
  two usual causes, a stale envelope and rewritten line endings (T2).

## SG2. The public key of that signature is published nowhere (priority 2, adds to T5)

- **Evidence.** `knowledge.yaml:31`, `llms.txt:19` and `docs/llms.txt:19` give the key's address as
  `https://cantara.github.io/knowledge-context-protocol/.well-known/kcp-signing-key.pub`. That URL returns 404,
  and the tree at the tag has no `.well-known` file. Inside the repository the key
  (`MCowBQYDK2VwAyEAuipgusnqU9vjf3p2yPVLD/DmERT6tBbLOqEETdxAhMU=`) appears in two places only: the envelope itself
  (`knowledge.yaml.sig:4`) and the example envelope of `RFC-0032:65`.
- **Why it matters.** A key read from the envelope it verifies proves nothing. A consumer has no source outside
  the signed channel to build an allowlist entry from, so `trusted` cannot be reached honestly for the protocol's
  own manifest. T5 says the allowlist format is not in the spec; this adds that the format of a published key file
  (`.pub`: PEM, or the base64 string of the envelope?) is not defined either.
- **Proposed change.** With the allowlist section T5 asks for: define the published key as the same string an
  envelope and an allowlist entry carry, define where a producer publishes it, and publish upstream's.

## SG3. Where the duplicate-name rule applies (priority 2)

- **Evidence.** Rule 4 refuses an envelope when "the object has two members with the same name" (`SPEC.md:4604`),
  and the shape rules repeat it for an element (`SPEC.md:4650-4653`). "A verifier MUST ignore any other top-level
  member and MUST NOT let its presence change the result" (`SPEC.md:4590`). The text does not say what happens to
  a repeated name inside the value of an ignored member, and does not say that names are compared after JSON
  string decoding, as it does for values (`RFC-0032:235`). The vector file has one duplicate case, at the top
  level, with literally equal names.
- **Chosen.** The rule applies to the envelope object and to each element of `additional_signatures`, and nowhere
  else: `{"x":{"a":1,"a":2}}` beside the four members is well formed. Names are compared after decoding, so
  `"key_id"` and `"key_\u0069d"` are one name and the envelope is malformed. Names that differ in case or in
  Unicode normalisation are different names. The reference scopes the rule the same way (its comment at
  `shared/src/signature.ts:653-661`).
- **Why it needs saying.** A verifier built on a JSON reader that refuses duplicate names everywhere (RFC 7493
  readers do, Go's `jsontext` by default) refuses an envelope that others accept. This package had to switch that
  default off to follow `SPEC.md:4590`.
- **Proposed change.** One sentence in rule 4 ("in the envelope object; names are compared after JSON string
  decoding") and three vectors: a repeated name inside an ignored member (valid), a name repeated through an
  escape (malformed), an element member repeated through an escape (malformed).
- **Proposed vectors.** The three, in `conformance/proposed/vectors/signature/envelope-strict-parsing.json`.

## SG4. An escaped unpaired surrogate in a compared member (priority 2)

- **Evidence.** "Member values are compared as sequences of Unicode code points, with no normalization and no case
  folding" (`SPEC.md:4611`). The JSON string `"\ud800"` is valid by the grammar of RFC 8259 and denotes a code
  point that is not a Unicode scalar value (RFC 8259 §8.2 calls the behaviour unpredictable). `JSON.parse` and
  Python's `json` keep it as a lone surrogate; Go's `encoding/json` replaces it with U+FFFD; a YAML allowlist
  cannot write it at all.
- **Why it matters.** With replacement, the two different key ids `"\ud800"` and `"\ud801"` become equal, and
  both equal an allowlist entry `"\uFFFD"`: a comparison "with no normalization" that normalises. The harm is
  small, because `public_key` must match too, but two verifiers can disagree on whether a join succeeds.
- **Chosen.** An envelope whose `key_id`, `algorithm`, `public_key` or `signature`, at the top level or in an
  element, has an escaped surrogate that is not half of a pair is malformed, with the reason
  `envelope_lone_surrogate`. In an ignored member it changes nothing. Member names keep such a surrogate exactly,
  so two different ones are two names.
- **Proposed change.** Say "Unicode scalar values" in `SPEC.md:4611`, and add to rule 5: a required member whose
  string has an unpaired surrogate is malformed. One vector.
- **Proposed vectors.** `malformed-lone-surrogate-key-id` in
  `conformance/proposed/vectors/signature/envelope-strict-parsing.json`.

## SG5. An empty `additional_signatures` under a top level that is not `EdDSA` (priority 3)

- **Evidence.** The envelope is malformed "if `additional_signatures` is present and ... the top-level `algorithm`
  is not `EdDSA`" (`RFC-0032:539-542`). Twelve lines later: "An empty array is permitted and is the same as an
  absent member" (`RFC-0032:553`). For `{"algorithm":"ML-DSA-65-Ed25519", ..., "additional_signatures":[]}` the
  first sentence says malformed and the second says well formed. `SPEC.md` kept only the first (`:4650`, and rule 7
  at `:4609`): read alone, the normative text refuses the envelope. No vector has the case.
- **Chosen.** Well formed: an empty array is taken as an absent member before any shape rule, under every
  top-level algorithm. "The same as an absent member" can mean nothing less, the reference reads it so and says so
  in a comment (`shared/src/signature.ts:923-931`), and nothing is gained by refusing: an empty array adds no
  candidate. `Sign` never writes the member for one signature.
- **Proposed change.** Carry the sentence into `SPEC.md` §16.2a, worded so that the order is plain ("an empty
  array is the same as an absent member; the rules below apply to a non-empty value"), and add the vector.
- **Proposed vectors.** `valid-additional-signatures-empty-under-non-eddsa-top` in
  `conformance/proposed/vectors/signature/envelope-strict-parsing.json`.

## SG6. Nesting depth has no limit (priority 3, adds to P7)

- **Evidence.** Rule 1 bounds the file at 65,536 bytes (`SPEC.md:4599`), which allows about 32,000 levels of
  nesting inside an ignored member. RFC 8259 §9 lets a parser limit depth, and parsers do, each differently:
  Go's JSON reader stops at 10,000 levels, Python 3.13's `json` raises `RecursionError` between 5,000 and 20,000,
  Node 26's `JSON.parse` reads 32,000.
- **Why it matters.** One file is a well-formed envelope under one verifier and `failed` under another. Nobody is
  harmed by it; it is a determinism gap in rules whose purpose is "that all verifiers agree on which files are
  well formed" (`RFC-0032:31-32`).
- **Chosen.** Depth beyond the reader's 10,000 levels is `envelope_not_json` (rule 3). A test pins that 1,000
  levels parse and 20,000 do not.
- **Proposed change.** A depth limit among the strict rules, small enough for every parser (32 would do: the
  envelope itself needs 3), with a vector on each side.
- **Proposed vectors.** `valid-nesting-depth-32` and `malformed-nesting-depth-20000` in
  `conformance/proposed/vectors/signature/envelope-strict-parsing.json`. They are far apart because this package has the
  reader's limit and not the proposed one; a vector at 33 levels belongs there once the number is decided.

## SG7. Ed25519 inputs on which libraries differ (priority 2)

- **Evidence.** RFC-0032 lists it as a limit and ran no probe: "Libraries differ on signatures with a
  non-canonical `S` or small-order points" (`RFC-0032:928-930`); RFC-0033 inherits it (`RFC-0033:1226`). The probe:
  an envelope whose public key is the identity point (`302a300506032b6570032100` followed by `01` and 31 zero
  bytes) and whose signature is that same point followed by 32 zero bytes. RFC 8032 §5.1.7 does not refuse a
  small-order key, and its verification equation then holds for every message. Go 1.27.5 `crypto/ed25519` and the
  OpenSSL 4.1.1 command line accept it for any message; Node 26.15.0, on the same OpenSSL, refuses it. A signature
  with `S` at or above the group order is refused by Go, as RFC 8032 requires. A non-canonical encoding of the
  identity as the key (`y = p + 1`, or `x = 0` with the sign bit set) is decoded by Go and by the OpenSSL command
  line, where RFC 8032 §5.1.3 says that decoding fails.
- **Why it matters.** The same envelope is a valid signature, tier `known`, in one verifier and `failed` in
  another, which breaks the determinism the section is written for. It cannot reach `trusted`: nobody allowlists
  that key. In a hybrid key, a small-order Ed25519 component makes the Ed25519 half of the AND hold for every
  message; only the key's owner can choose that, and the ML-DSA half still has to verify.
- **Chosen.** RFC 8032 §5.1.7 as the standard library implements it, with no extra key checks, because that is what
  the registry row says (`SPEC.md:4621`). `TestEd25519EdgeCasesArePinned` pins these behaviours, so a change in
  the library is seen. The library's reading of a non-canonical key encoding is kept too. It was shown for
  the identity only; other points with a second encoding exist (a `y` below 19 that is on the curve), and no
  signature can be made for them without their discrete logarithm, so the reading cannot be told apart from
  outside.
- **Proposed change.** Decide it in the `ed25519-pure` construction: either "a verifier MUST refuse a public key
  that is a small-order point" with the list of encodings, canonical and not, or "exactly RFC 8032 §5.1.7, no
  further checks", with a sentence on non-canonical point encodings. Add the two vectors to `eddsa.json` either
  way.
- **Proposed vectors.** `conformance/proposed/vectors/signature/eddsa-edge-cases.json`, with the second answer as
  the expected result of the small-order vector.

## SG8. The private key format of the hybrid algorithm (priority 2)

- **Evidence.** Signing is "out of scope for conformance" (`RFC-0033:417`) and the PKCS#8 encoding of the private
  key is listed as not checked (`RFC-0033:1497-1498`). The reference then states, in `cli/src/keygen.ts:12-13`,
  that "Neither RFC-0033 nor RFC 10073 define a composite PKCS#8 *private*-key encoding", and writes a JSON file
  that holds two separate PKCS#8 keys. RFC 10073 does define it: §4.2 serialises the key as the 32-byte ML-DSA
  seed followed by the traditional private key, §5.3 puts exactly those bytes in the `privateKey` field of a
  `OneAsymmetricKey` under the composite's algorithm identifier, and Appendix E gives `sk_pkcs8` for
  `id-MLDSA65-Ed25519-SHA512` (83 bytes). RFC-0033 itself measured that key as 64 bytes (`RFC-0033:1327`).
- **Chosen.** A hybrid private key file is one PKCS#8 PEM block in the RFC 10073 §5.3 encoding.
  `TestCompositeKeyFromRFC10073` reads the RFC's own `sk_pkcs8`, derives the RFC's public key from it and writes
  the same bytes back. An `EdDSA` key file is the RFC 8410 encoding; a test reads a key made by OpenSSL and
  reproduces OpenSSL's signature.
- **Consequence.** Envelopes and public keys are interchangeable between `kcp` and dkcp, in both
  directions and for both algorithms. A hybrid private key file is not: `kcp keygen` writes its JSON container,
  which this package refuses with `key_malformed`.
- **Proposed change.** Name RFC 10073 §5.3 in RFC-0033 §4.6 as the private key format, and correct the comment in
  `keygen.ts`.

## SG9. Two numberings of the strict rules (priority 3)

- **Evidence.** `SPEC.md:4599-4609` has seven rules. `RFC-0032:215-229` has eight: the spec's rule 4 is the RFC's
  rules 4 and 5, and every later number is one higher. The `rule` member of each envelope vector cites the RFC's
  numbers ("RFC-0032 §3.3 rule 7" for canonical base64, which is the spec's rule 6), and the spec's
  "strict-parsing rule 7" (`SPEC.md:4650`) is the RFC's rule 8.
- **Chosen.** The spec's numbers, 1 to 7, in `Error.Rule` and in the test names.
- **Proposed change.** One numbering. The spec is normative, so renumber the RFC and the vector file.

## SG10. No reason codes for a refusal (priority 2, instance of C3)

- **Evidence.** An envelope vector says `malformed` and a signature vector says `invalid`. Nothing says which
  rule a verifier must name, so an implementation that refuses every vector for one wrong reason passes all of
  them. The spec has reason codes where a tier is capped (`origin_evidence_derived`, `signature_not_quantum_safe`)
  and none where it is `failed`.
- **Chosen.** This package defines the codes (`signature/reason.go`): sixteen for a malformed envelope, five for
  a candidate that did not verify. The vector test asserts the expected code for each of the 25 envelope vectors,
  not only the verdict.
- **Proposed change.** A `reason` member in each vector and a short normative list of codes in §16.2a.

## SG11. The suite's README describes the vectors as unused (priority 3, instance of C5)

- **Evidence.** `conformance/README.md:550` says every first-party table "is still EdDSA-only", and `:701` says of
  the hybrid vectors "No test reads this file yet, and no implementation verifies this algorithm yet". The status
  line of RFC-0033 says the algorithm is "implemented and verified across all four runners". The vector file's own
  `status` and `$schema_note` have the same stale sentence.
- **Proposed change.** Bring the README and the two members up to date.

---

## Confirmed: raw bytes, no canonical form (T1, T2, R6)

The implementation has no canonicalisation step and needed none. `TestVerifyTakesTheManifestBytesAsTheyAre` and the
corpus test show that a trailing newline, CRLF line endings, a byte order mark or one changed bit each make the
signature fail, for both algorithms. That is the behaviour T1 recommends, and it makes T2 real: a checkout with
converted line endings fails with `signature_invalid` and nothing in the result names the cause. The hint T2 asks
for belongs to the caller, which has the bytes.

## Decisions that are not findings

- **Every candidate is checked.** RFC-0032 §5.1 returns at the first failure. `Verify` checks all of them and
  reports each, and the verdict is the same: one failed implemented candidate, or an unsupported top level, fails
  the envelope.
- **`EdDSA` has a self-test too.** RFC-0032 §4.5 says `EdDSA` is always implemented. Here it also runs a
  known-answer check (RFC 8032 §7.1, TEST 2) so that a broken build fails closed for both rows.
- **Three hybrid vectors run at the construction only.** `rfc10073-empty-context`, `rfc10073-with-context` and
  `rfc10073-with-context-under-empty-context` take a context other than the row's. The public API cannot be given
  one, as the vector file's note requires, so they run against an internal copy of the row.
