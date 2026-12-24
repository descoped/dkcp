# 17. Recency: expiry, rollback and revocation

| | |
|---|---|
| Register ids | T3, TR24 to TR29 |
| Priority | 1 |
| Sections of SPEC.md | §3.12 (one sentence); §16.2 (a new §16.2c); RFC-0018 §2 and §9 |
| Breaks a valid manifest | No. A manifest without a root `temporal.valid_until` behaves as now |
| Breaks an implementation | No. The checks are new and additive |
| Adoption | Needs a decision first; then a minor version |

## 1. Summary

The specification says in its own words that a signature over old bytes remains valid indefinitely, and that
protection against rollback "requires consumer-side version/temporal pinning", which no section defines. This
proposal defines it with fields the signed manifest already has: an expiry (the root `temporal.valid_until`), a
rollback check (the root `version` and `updated`), and a list of revoked keys in the allowlist.

## 2. Problem

**The specification states the gap.**

`SPEC.md:1378-1383`

```text
- **Binds location, not recency.** `serving` carries no freshness, version, or revocation signal, and
  a KCP signature over old bytes remains valid indefinitely (§4.21). A URL that was *ever* a
  legitimate `serving.manifest` entry can replay an older, genuinely-signed manifest from that
  once-listed URL and still match — so the "stale mirror" branch of T11 is closed only for URLs that
  were never listed. Anti-rollback requires consumer-side version/temporal pinning (§4.22), which
  `serving` does not provide.
```

The cross-reference is to §4.22, the `temporal` block. §4.22 defines validity windows for units and a root
default (`SPEC.md:3567`). It does not define pinning, and it does not say what a verifier does with a manifest
whose own window has ended.

**The threat model has no entry for it.** The threat table of RFC-0018 §2 lists T1 to T14 (`RFC-0018:95-114`).
None is the replay of an older, validly signed manifest. T7 is the removal of a signature and T11 is a manifest
served from the wrong place. (`SPEC.md:4494` still says "T1–T12".)

**What a replayed manifest can undo.** Everything the publisher changed since: a `deny` added to an
`action_scope`, a unit marked `deprecated`, a `content_hash` updated for a corrected document. The old manifest
verifies and tiers as `trusted`, because the signature is valid and the key is on the allowlist.

**Removing a key does not revoke it.** By the tier table, a valid signature from a key that is not on the
allowlist is `known` (`SPEC.md:4529`). A consumer who removes a compromised key from the allowlist lowers its
manifests to `known`; it cannot make them `failed`.

**The fields exist.** `version` ("Semver version of this manifest", `SPEC.md:207`), `updated` (`SPEC.md:208`) and
the root `temporal` block are inside the signed bytes.

## 3. Proposed text

### Change A. The sentence in §3.12

**Before** (`SPEC.md:1382-1383`):

```text
  were never listed. Anti-rollback requires consumer-side version/temporal pinning (§4.22), which
  `serving` does not provide.
```

**After:**

```text
  were never listed. Anti-rollback is defined in §16.2c (expiry, rollback check, revoked keys),
  which `serving` does not provide.
```

### Change B. A new section after §16.2b

Insert before `SPEC.md:4701` ("### 16.3 ..."):

```text
### 16.2c Recency: expiry, rollback and revocation

A signature proves who published the bytes, not that they are the publisher's current bytes.
The three rules below use fields inside the signed manifest and state the consumer keeps.
Each is evaluated after signature verification and can only lower a tier.

**Expiry.** A producer MAY set a root `temporal.valid_until` (§4.22) as the time after which
the manifest as a whole should no longer be relied on. When the evaluation time is after the
root `temporal.valid_until`, a verifier MUST NOT assign a tier above `known`, with
`reason: manifest_expired` — a cap, in the manner of C13 and C22, not a refusal. A producer
that sets it re-signs before it passes. A manifest without a root `temporal.valid_until`
never expires.

**Rollback.** A verifier that keeps state between runs SHOULD record the `version` and the
`updated` of the newest manifest it has accepted, for each origin, signing key and `project`.
The key is identified by `algorithm` and `public_key`, never by `key_id`, which the signature
does not cover. Every verified candidate has its own record. A candidate is older than the
record when its `version` is lower by Semantic Versioning precedence, or when the versions
are equal, or none is recorded, and its `updated` is earlier. A value that the record has and
the manifest lacks, or that cannot be parsed, counts as older. The verifier SHOULD assign
`failed` with `reason: rollback_suspected` to a manifest whose candidates are all older. A
manifest that is accepted as newer replaces the record as a whole; a manifest that did not
verify, or was refused, MUST NOT change it. When the check cannot be made, because the origin
is unknown or neither field can be compared and nothing is recorded, a verifier that requires
it MUST NOT assign a tier above `known` and records `rollback_not_checked`.

**Revoked keys.** The allowlist file MAY carry a top-level `revoked_keys` list. Each entry
has `key_id`, `public_key` and optionally `algorithm`, compared as for an allowlist entry
(§16.2a). A verified candidate whose key matches an entry of `revoked_keys` makes the tier
`failed`, with `reason: key_revoked`, whatever else the envelope carries. Removing a key from
the allowlist only lowers its manifests to `known`; listing it in `revoked_keys` refuses
them.

Render output records which of the three rules were evaluated, so that their absence is
visible, as `trust.quantum_safe_pinned` does for §16.2b.
```

### Change C. The threat table of RFC-0018 §2

Add a row after `RFC-0018:114`:

```text
| T15 | Rollback and freeze: an older, genuinely signed manifest is served in place of the current one, or the current one is withheld | RFC to be assigned; SPEC §16.2c |
```

and `SPEC.md:4494` "T1–T12" becomes "T1–T15".

## 4. Conformance

- **Upstream fixtures.** None covers recency. None changes verdict: no upstream serving fixture has a root
  `temporal.valid_until` in the past.
- **Proposed fixtures.** `conformance/proposed/vectors/trust/rollback.json` has 38 vectors for the comparison and for
  what is recorded; `manifest-expired` and the three `revoked-key` cases beside it cover the other two rules. This
  implementation has the three checks as optional consumer policy, off by default, so its default tier equals
  upstream's (register T3).
- **Cases needed** (serving fixtures: a manifest, an envelope, an allowlist, an evaluation time and, for
  rollback, the recorded state):
  - a root `temporal.valid_until` one day in the past, key on the allowlist: `known`, `manifest_expired`;
  - the same, evaluated on the last day: `trusted` (the bound is inclusive, proposal 09);
  - no root `temporal`: `trusted`;
  - recorded `version: 2.1.0`, presented `2.0.0`: `failed`, `rollback_suspected`;
  - recorded and presented `version` equal, presented `updated` earlier: `failed`;
  - recorded `version: 2.1.0`, presented `2.1.0` with the same `updated`: `trusted`;
  - a pre-release version against its release (`2.1.0-rc.1` before `2.1.0`);
  - a key in both the allowlist and `revoked_keys`: `failed`, `key_revoked`;
  - a revoked key as an additional signature beside a valid top-level signature: `failed`.

## 5. Compatibility

- **Manifests.** A manifest without a root `temporal.valid_until` is unaffected. A manifest that has one for
  another purpose (as a default validity window for its units, `SPEC.md:3567`) now also expires as a whole; see
  open question 1.
- **Producers.** `version` becomes a field a verifier compares. A producer that publishes a lower `version` than
  before (for example after reverting a release) is refused by verifiers that saw the higher one; it publishes
  the reverted content under a higher `version`.
- **Verifier and renderer.** Three new checks and three reason codes. The rollback check needs stored state; a
  verifier without state skips it.
- **Bridge.** As for the verifier, where the bridge tiers manifests.
- **Migration.** None required. The rules take effect for a consumer when a producer sets an expiry, when the
  consumer keeps state, or when the consumer lists a revoked key.

## 6. Alternatives considered

- **Leave it to "consumer-side version/temporal pinning" without defining it.** Not chosen: `SPEC.md:1382` already
  points at a definition that does not exist.
- **A separate signed timestamp or snapshot file**, as The Update Framework has. Not chosen. The register's
  grounding: TUF's remedies are a version inside the signed metadata that consumers never accept going backwards,
  and an expiry inside the signed metadata. KCP has both fields inside the signed bytes already; a second signed
  file is a larger design than the gap needs.
- **Expiry makes the tier `failed`.** Not chosen. An expired manifest is still authentic; the specification caps
  rather than refuses in the comparable cases (`SPEC.md:4690-4691`).
- **A new field for expiry** (for example `trust.expires`) (my analysis). Not chosen in the text above, to add no
  field. It is the cleaner design if the root `temporal.valid_until` must keep its meaning as a unit default
  only; see open question 1.
- **Revocation by a list the producer publishes.** Not chosen: the allowlist is the consumer's only trust root
  (§16.2), and a list fetched from the producer's channel can be withheld by whoever controls that channel.

## 7. Open questions

1. The root `temporal.valid_until` is today a field-by-field default for units (`SPEC.md:3567`). Using it as the
   manifest's expiry gives it a second meaning. Is that acceptable, or should expiry have its own field?
2. Rollback: `failed` (the register's "refuse") or a cap at `known`? The text above and dkcp say `failed`: at
   `known` an agent still gets the metadata that the publisher has replaced.
3. Is the state keyed by origin and key, or by origin alone? With a key rotation the first choice starts a new
   history. The text above and dkcp say origin, key and `project`: one repository can hold several manifests
   (TR27), and after a rotation the old key belongs in `revoked_keys` (TR29).
4. `version` is RECOMMENDED and "Increment when units are added or removed" (`SPEC.md:207`). Does it become
   REQUIRED for a signed manifest, and must it increase on every signed change?
