# Proposed cases and vectors: trust tier and serving

Cases for the trust tier (SPEC.md §16.2, §16.2a, §16.2b, RFC-0018 §4.1 and §9) and for what a server may serve
(§16.3, §4.21.2). The upstream suite has 28 serving cases; they cover the signature envelope well and the rest
thinly: one case for the quantum-safe pin, none for an ordinary pin, origin evidence, the policy, the serving
binding, a granted skill or the allowlist file itself. These 44 cases fill that in, and pin the answers this
project proposes where the specification is silent. The findings are described in
[`docs/findings-inbox/trust.md`](../../../../docs/findings-inbox/trust.md).

`TestConformanceProposedTrust` in `conformance/serving_test.go` runs every case with the code that runs upstream's
serving cases, and asserts the number of cases and of open cases. `just conformance` runs it.

The directory also holds vector files for the pure functions these rules rest on, in the format of the other
files of `conformance/proposed/vectors/`. The tests in `trust/vectors_test.go` read them and assert their counts.

| File | Function | Finding | Vectors |
|---|---|---|---|
| `origin-normalisation.json` | the origin of a git remote or fetch URL (`trust.NormalizeOrigin`) | TR6, TR21 | 121 |
| `included-units.json` | what a unit of an included manifest may do (`trust.Decision.ForIncluded`) | MC9, RD4 | 14 |
| `scope-matching.json` | whether a scope domain covers an origin (`trust.ScopeCovers`) | TR17 | 15 |
| `serving-url-matching.json` | whether a retrieval URL is in `serving.manifest` (`trust.MatchServingURL`) | TR14 | 32 |
| `rollback.json` | whether a manifest is older than the last one seen, and what to remember (`trust.Seen`) | T3, TR24 to TR29 | 38 |

Each vector has a `basis`: `spec` when the expected value follows from the specification text, `proposed` when it
decides a case the text does not cover.

A vector of `rollback.json` has the memory of one history (`seen`), the `version` and `updated` of the manifest as they
are written (`presented`), the answer (`recency`), the `tier` and `reasons` of a manifest that is trusted without the
check, and the memory afterwards (`remembered`). An empty string is a field that is not written; null is no memory.
`TestConformanceProposedRollbackVectors` in `trust/rollback_test.go` signs each manifest and runs `trust.Decide`.

## Format

A case is a directory in the layout of `conformance/upstream/fixtures/serving/`: `knowledge.yaml`, an optional
`knowledge.yaml.sig`, an optional `trusted-keys.yaml`, the content files, and `expected.json`. Upstream's members
of `expected.json` mean what they mean upstream: `server_startup`, `signature_tier`, `reads`, `requires`,
`origin`, `trust_quantum_safe_pinned`, `trust_signature_algorithm`. The cases add these members, so that a case
can state the input the upstream format has no place for and can say why a result is what it is:

| Member | Meaning |
|---|---|
| `_note` | The finding the case pins, the specification text the expected values come from, and whether they are what the specification says today or a proposed answer |
| `_open` | `true` when the specification does not decide the result: the case pins this implementation's proposed answer. 18 cases have it. `two-signatures-scoped-key-first` does not: the text gives `known` there, and the case proposes to change the text (TR3) |
| `origin_evidence` | The evidence class of `origin`: `asserted` (the default), `fetched` or `derived` |
| `origin_corroborated` | `true` when fetched evidence comes from corroborating a derived origin (C14) |
| `retrieved_from` | The final URL the manifest was retrieved from over HTTP(S) (C22). Absent for a local file |
| `options` | Consumer settings: `allow_derived_origin`, `refuse_unknown_origin`, `require_declared_signature`, `require_unit_hashes`, `cap_expired` with `now` (RFC 3339), `revoked_key_ids` |
| `source` | `dir` and `manifest`: the manifest and its envelope are read from that directory of the repository, in place, and the case directory holds only `expected.json` |
| `reasons` | The reason codes of the decision, in order. Empty for `trusted` and for a plain `unsigned` |
| `warnings` | The codes of the warnings of the decision, as a set |
| `signature_status` | `valid`, `unknown-key`, `absent`, `invalid` or `unchecked` |
| `allowlist_codes` | The codes of the errors and warnings from reading `trusted-keys.yaml`, as a set |
| `trust_pinned` | Whether an allowlist scope covers the origin |
| `trust_quantum_safe_pinned_by` | The `key_id` of the entry that created the quantum-safe pin |
| `trust_signature_key_id` | The `key_id` of the determining candidate |
| `unsupported_key_ids` | The key ids of the candidates that were not checked |
| `read_codes` | For a refused read, the code of the refusal |
| `standing_context` | For a served read, whether the content may enter an agent's standing context |

Every case states `signature_tier`, `reasons` and `warnings` in full. The reason and warning codes other than
`origin_evidence_derived` and `signature_not_quantum_safe` are this implementation's: the specification names no
others (finding TR10). A case offered upstream would keep the codes only if the specification adopts them.

## How the cases were made

The expected values were written by hand from the specification text before the code was run against them; each
`_note` cites the text. No expected value was produced by the code under test.

The envelopes were written with this implementation's signer, from keys generated for the purpose and not kept
(six for the first 36 cases, four for the cases about the order of signatures), so the signed cases cannot be
made again byte for byte. Two envelopes cannot be written by a conforming
signer and were assembled from separately signed entries: the unchecked additional entry (its signature is 64
random bytes) and the pair that shares a component key (the EdDSA key was built from the Ed25519 seed of the
hybrid key). Every `EdDSA` signature in the cases was also checked with OpenSSL 4.1.1
(`openssl pkeyutl -verify -rawin`): each is valid over its `knowledge.yaml`, except in `manifest-crlf-converted`,
where it is valid over the file with LF line endings and not over the file as it is. The hybrid signatures were
checked only by this implementation.

`manifest-crlf-converted/knowledge.yaml` has CRLF line endings on purpose. `.gitattributes` marks
`conformance/**` as `-text`, so Git does not change them.

`stale-envelope-upstream-corpus` has no files of its own. It reads `testdata/corpus/upstream/knowledge.yaml` and
its `.sig`, which are upstream's files at the tag and are never copied or changed.

## Cases

Signature candidates and the allowlist:

| Case | Finding | Expected |
|---|---|---|
| `additional-unchecked-copies-allowlist-entry` | TR7: an entry that was not checked copies an allowlist entry in all three fields | `known`, the entry is reported and has no standing |
| `additional-unchecked-copies-allowlist-entry-pinned` | TR7: the same at an origin the copied entry pins | `failed` |
| `envelope-shared-component-key` | TR8: two verified candidates share an Ed25519 key | `trusted`, with a warning from the envelope and one from the allowlist |
| `allowlist-duplicate-key-id` | TR9: one key id twice | `failed`, `allowlist_duplicate_key_id` |
| `allowlist-key-encoding-mismatch` | TR1: an Ed25519 key in an entry that names the hybrid algorithm | the entry matches nothing and still pins: `failed` |
| `allowlist-key-id-yaml-number` | TR1: `key_id: 2026` without quotes | the key id is the text `2026`: `trusted` |
| `allowlist-scope-as-list` | TR2: `scope` written as a list, as in RFC-0018 §4.1 | `failed`, `allowlist_scope_invalid` |
| `allowlist-unknown-member` | TR1: `scopes` for `scope` | `failed`, `allowlist_unknown_member` |
| `declared-key-id-mismatch` | TR13: the manifest's `signing.key_id` is not the envelope's | `trusted`, with a warning |
| `signing-declared-envelope-absent` | TR13: the manifest says it is signed and has no envelope | `unsigned`, with a warning |
| `signing-declared-envelope-absent-refused` | TR13: the same for a consumer that refuses it | `failed` |
| `two-signatures-scoped-key-first` | TR3: two valid signatures, the one through a scoped entry first, derived origin | `trusted`, determined by the key with no scope |
| `two-signatures-unscoped-key-first` | TR3: the same two signatures in the other order | the same decision |

Bytes:

| Case | Finding | Expected |
|---|---|---|
| `manifest-crlf-converted` | T2: the manifest was checked out with CRLF | `failed`, hint `crlf_suspected` |
| `stale-envelope-upstream-corpus` | SG1: upstream's own envelope at the tag | `failed`, hint `stale_envelope_suspected` |

Origins and pins:

| Case | Finding | Expected |
|---|---|---|
| `pinned-origin-unsigned` | TR17: pinned origin, no envelope | `failed` |
| `pinned-origin-unknown-key` | TR17: pinned origin, valid signature from an unlisted key | `failed` |
| `pinned-origin-key-out-of-scope` | TR17: pinned origin, valid signature from a key scoped elsewhere | `failed` |
| `scoped-key-asserted-origin` | TR17: the positive case | `trusted` |
| `scoped-key-derived-origin` | TR17: C13 | `known`, `origin_evidence_derived` |
| `scoped-key-derived-origin-allowed` | TR17: C13 with `allow_derived_origin` | `trusted` |
| `scope-segment-boundary` | TR17: `github.com/Acme` against `github.com/AcmeEvil` | `known`, not pinned |
| `unscoped-key-at-pinned-origin` | TR4: "a key scoped to that origin" against "standing" | `trusted` |
| `unknown-origin-scoped-allowlist` | TR5: no origin, allowlist with scopes | `unsigned`, with a warning |
| `quantum-safe-pin-unsigned` | TR17: quantum-safe pin, no envelope | `failed`, names the pinning key id |
| `quantum-safe-pin-hybrid-not-allowlisted` | TR17: one candidate has standing, another is quantum-safe | `failed` |
| `policy-require-quantum-safe-caps-eddsa` | TR17: C28 | `known`, `signature_not_quantum_safe` |
| `policy-require-quantum-safe-not-boolean` | TR17: the configuration error of §16.2b | `failed` |
| `origin-default-https-port` | TR6: the origin `github.com:443/Acme/handbook` | `failed`, `origin_not_normalized` |
| `origin-not-normalized-host` | TR6: the origin `GitHub.com/Acme/handbook` | `failed`, `origin_not_normalized` |

Caps from the manifest and the consumer:

| Case | Finding | Expected |
|---|---|---|
| `serving-url-not-declared` | TR17: C22 | `known`, with a warning |
| `serving-url-declared` | TR17: the matching rules of §3.12 | `trusted` |
| `serving-url-path-differs` | TR17: the path is compared exactly | `known` |
| `serving-url-empty-list` | TR17: a present, empty list | `known` |
| `serving-url-missing` | TR14: fetched, and the URL is not given | `failed`, `retrieval_url_missing` |
| `unit-names-the-manifest` | TR22: a unit with `path: knowledge.yaml` | the unit is refused, the other is served |
| `manifest-expired` | T3: `temporal.valid_until` in the past, opt-in | `known`, `manifest_expired` |
| `revoked-key` | T3: a revoked key, opt-in | `failed`, `key_revoked` |
| `revoked-key-before-current-key` | T3 and TR3: signed with a revoked key and a current one, the revoked one first | `trusted` through the current key, with a warning |
| `revoked-key-after-current-key` | T3 and TR3: the same in the other order | the same decision |

Units:

| Case | Finding | Expected |
|---|---|---|
| `kind-gates-trusted` | TR11: every kind, with and without the grant, in a trusted manifest | only the granted skill with an `action_scope` and the granted playbook are served |
| `kind-grant-below-trusted` | TR12: the same manifest unsigned | no governed unit is served |
| `content-hash-declarations` | T4: declarations that cannot be evaluated | refused, never read as "no hash" |
| `standing-context-corroborated-origin` | TR17: C14 | both units served, only the hashed one eligible for a standing context |
