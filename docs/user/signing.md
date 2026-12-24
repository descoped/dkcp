---
title: "Signing and verification"
description: "Sign and verify Knowledge Context Protocol (KCP) manifests and configure the allowlist of trusted keys."
order: 90
---

# Signing and verification

`dkcp sign` writes a signature envelope, the detached signature file `knowledge.yaml.sig`, for a Knowledge Context
Protocol (KCP) manifest. `dkcp verify` verifies it against a public key. A valid signature authenticates the signer and
the manifest bytes. It does not cover the correctness or currency of the documents.

```console
$ dkcp keygen --algorithm EdDSA --key-id acme-2026 --out ../acme-signing.key --public-out ../acme-signing.pub
key_id: "acme-2026"
algorithm: EdDSA
public_key: "MCowBQYDK2VwAyEA1rM4c4bm4uqhoNn6AtKQ8y4ZVqhgzWj/vMm7O6fpcZA="
dkcp keygen: wrote the private key to ../acme-signing.key
$ dkcp sign --key ../acme-signing.key --key-id acme-2026
knowledge.yaml.sig: signature of knowledge.yaml by key_id "acme-2026", algorithm EdDSA
$ dkcp verify --key ../acme-signing.pub
knowledge.yaml.sig: signature 0: key_id "acme-2026" algorithm EdDSA key sha256:1a84fd2c18732ea411f9e3dc894c32a59ebe6b137fb93cf87a2ca6321182c54d: verified
knowledge.yaml: verified: 1 of 1 signature verified with a key from --key
```

`dkcp keygen` writes the private key unencrypted. Store it outside the repository, for example in a secret store.
Supported algorithms: `EdDSA` and `ML-DSA-65-Ed25519`, a hybrid of Ed25519 and the post-quantum algorithm ML-DSA-65.

## Signing workflow

1. Declare the signature in `knowledge.yaml`. `dkcp check` then reports a missing signature file, and `dkcp sign` uses
   this `key_id` by default:

   ```yaml
   trust:
     content_integrity:
       signing:
         enabled: true
         method: jws
         key_id: acme-2026
   ```

2. Increment `version`. [Rollback protection](#rollback-protection) compares it.
3. Run `dkcp sync --write`, and `dkcp accept` for each changed unit.
4. Run `dkcp sign --key <file>`.
5. Commit `knowledge.yaml` and `knowledge.yaml.sig` together. Publish the public key through a separate channel.

Every change to the manifest requires a new signature. The signature covers the bytes of `knowledge.yaml`, not the
documents. The content hashes in the manifest cover the documents. `dkcp verify` does not check content hashes; run
`dkcp hash --check`.

## Allowlist

`dkcp render`, `dkcp mcp`, `dkcp federation` and `dkcp query --federation-scope declared` read trusted public keys from
`~/.kcp/trusted-keys.yaml`:

```yaml
version: "1"
keys:
  - key_id: acme-2026
    algorithm: EdDSA
    public_key: "MCowBQYDK2VwAyEA1rM4c4bm4uqhoNn6AtKQ8y4ZVqhgzWj/vMm7O6fpcZA="
    scope:
      domains:
        - github.com/acme
```

Get the key from its owner, not from the signature file. Anyone can sign a manifest with their own key and include that
key in the signature file.

`scope.domains` limits a key to manifest origins. An origin is the location a manifest was loaded from. Matching is
case-sensitive and by path segment: `github.com/acme` covers `github.com/acme/handbook`. A key without `scope` is
trusted for every origin.

A scope also makes a signature mandatory. A manifest from `github.com/acme` is rejected if it is unsigned, or signed
only with keys that are not trusted for this origin.

Set the origin with `--origin`:

```console
$ dkcp render --origin github.com/acme/handbook --out ../render.yaml
../render.yaml: rendered from knowledge.yaml, tier trusted, 3 units, 3 load-eligible, 21 fields dropped, 0 fields quarantined
```

Without `--origin`, `dkcp mcp` uses the URL of the Git remote `origin`. The author of the directory controls that value,
so a scoped key then gives the tier `known`. The other commands do not read the Git remote.

`--allowlist <file>` sets another file. Never use an allowlist from the repository of the manifest: its author could
add any key. dkcp rejects a file inside the directory of the manifest.

## Trust tiers

| Tier | Condition | Effect |
|---|---|---|
| `trusted` | valid signature by an allowlisted key for this origin | units can be load-eligible in a [trusted render](trusted-render.md) |
| `known` | valid signature that does not meet the conditions for `trusted`: the key is not allowlisted, its scope does not cover the origin, the origin is unknown or comes from the Git remote, or the rollback check could not run | served by `dkcp mcp`, except with `--require-trusted`; no unit is load-eligible |
| `unsigned` | no signature file | same as `known` |
| `failed` | invalid signature, or the allowlist requires a key for this origin that did not sign | nothing is served or rendered |

## Rollback protection

An older manifest version still has a valid signature. With `--rollback-check`, `dkcp render` and `dkcp mcp` store the
newest accepted version and reject older ones:

```console
$ dkcp render --rollback-check --origin github.com/acme/handbook --out ../render.yaml
dkcp render: knowledge.yaml is refused, no render was written: a newer manifest of this project from the same origin and key was already accepted (version 0.2.0, updated 2026-12-24); this one has version 0.1.0, updated 2026-12-24 (rollback_suspected). If the publisher intentionally reverted to this version, accept it with the same manifest file and allowlist: dkcp render --rollback-check --origin github.com/acme/handbook --accept-rollback sha256:e746ed90c400ec71a2d68b572d13bc6332bc3355f4b39e5ae5d5987925b7fcf2 [render_tier_failed]
```

The versions are stored in `~/.kcp/dkcp-trust-state.db`. The environment variable `DKCP_TRUST_STATE` sets another
absolute path and enables the check. The first run has no stored version and prints `trust_state_created`.

The check requires an origin, and a `version` or an `updated` date in the manifest. Otherwise it prints
`rollback_not_checked`, and the tier is at most `known`. It does not detect:

- a changed manifest with the same `version` and `updated` values
- an older manifest signed with another key

## Errors

| Code | Cause | Fix |
|---|---|---|
| `signature_invalid` | the manifest or the signature file changed after signing | sign again, or fetch both files again |
| `key_not_matched` | the signature is valid, but not by a key set with `--key` | get the public key of the expected signer from its owner |
| `no_key_given` | `dkcp verify` ran without `--key`, so it gives no verdict | set `--key` |
| `content_hash_not_fresh` | a document does not match its content hash | run `dkcp sync --write`, review the document and sign again |
| `units_not_reviewed` | a unit has a review marker | review the unit and run `dkcp accept <unit>` |
| `pinned_origin_unsigned` | the allowlist has a scope for this origin, and the manifest is unsigned | get the signed manifest and its signature file |

## Limitations

- Not supported: adding a second signature to a signature file.
- Not supported: key revocation lists. To revoke trust in a key, remove it from the allowlist.
