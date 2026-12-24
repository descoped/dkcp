---
title: "Sign and verify"
description: "Sign a Knowledge Context Protocol (KCP) manifest, verify it, and choose which signing keys to trust."
order: 90
---

# Sign and verify

`dkcp sign` signs a Knowledge Context Protocol (KCP) manifest, and `dkcp verify` checks the signature. A valid signature
shows which key signed the manifest and that the manifest has not changed since. It does not show that the content is
correct or current.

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
knowledge.yaml: verified: 1 of 1 signature is by a key given with --key
```

The private key is not encrypted. Keep it outside the repository, for example in a secret store. The other algorithm,
`ML-DSA-65-Ed25519`, combines Ed25519 with a post-quantum signature.

## Publish a signed manifest

1. Declare the signature in `knowledge.yaml`. `dkcp check` then reports a missing signature file, and `dkcp sign` uses
   this `key_id`:

   ```yaml
   trust:
     content_integrity:
       signing:
         enabled: true
         method: jws
         key_id: acme-2026
   ```

2. Increase `version`. [Rollback protection](#rollback-protection) compares it.
3. Run `dkcp sync --write`, and `dkcp accept` for each changed unit.
4. Run `dkcp sign --key <file>`.
5. Commit `knowledge.yaml` and `knowledge.yaml.sig` together. Publish the public key in another place, so that readers
   can compare it.

Every change to the manifest needs a new signature. The signature covers the bytes of `knowledge.yaml` and not the
documents. The content hashes in the manifest cover the documents, and `dkcp verify` does not check them. Run
`dkcp hash --check` for that.

## Choose which keys to trust

`dkcp render`, `dkcp mcp`, `dkcp federation` and `dkcp query --federation-scope declared` read your allowlist,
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

Get the key from its owner, not from the signature file. Anyone can create a signature file with their own key in it.

`scope` limits the key to manifests from these origins. An origin is the place that a manifest came from. The scope
`github.com/acme` includes `github.com/acme/handbook` and is case-sensitive. A key without `scope` is trusted for every
origin.

A scope also makes the key mandatory. A manifest from `github.com/acme` is rejected when it is unsigned, or signed only
with a key that you do not trust for this origin.

Give the origin with `--origin`:

```console
$ dkcp render --origin github.com/acme/handbook --out ../render.yaml
../render.yaml: rendered from knowledge.yaml, tier trusted, 3 units, 3 load eligible, 21 fields dropped, 0 fields quarantined
```

Without `--origin`, `dkcp mcp` reads the URL of the Git remote `origin`. The author of a directory controls that value,
so a key with a scope then gives the tier `known`. The other commands do not read it.

Use `--allowlist <file>` for another file. Never use one from the repository of the manifest, because its author could
then choose the trusted keys. dkcp rejects a file inside the directory of the manifest.

## Trust tiers

| Tier | Meaning | Effect |
|---|---|---|
| `trusted` | a valid signature by a key on your allowlist, for this origin | documents can be marked as loadable in a [trusted render](trusted-render.md) |
| `known` | a valid signature, but the key is not on your allowlist or not for this origin | served by `dkcp mcp`, unless you use `--require-trusted` |
| `unsigned` | no signature file | the same as `known` |
| `failed` | the signature is not valid, or your allowlist requires a key for this origin and it did not sign | nothing is served or rendered |

## Rollback protection

An old manifest still has a valid signature. With `--rollback-check`, `dkcp render` and `dkcp mcp` store the newest
version that they accepted and reject an older one:

```console
$ dkcp render --rollback-check --origin github.com/acme/handbook --out ../render.yaml
dkcp render: knowledge.yaml is refused and nothing is rendered: a newer manifest of this project was accepted before from the same origin and key (version 0.2.0, updated 2026-12-24); this one has version 0.1.0, updated 2026-12-24 (rollback_suspected). Accept it only when you know that the publisher went back to it, with the same manifest file and allowlist: dkcp render --rollback-check --origin github.com/acme/handbook --accept-rollback sha256:e746ed90c400ec71a2d68b572d13bc6332bc3355f4b39e5ae5d5987925b7fcf2 [render_tier_failed]
```

The versions are stored in `~/.kcp/dkcp-trust-state.db`. The environment variable `DKCP_TRUST_STATE` sets another
absolute path and turns the check on. The first run has nothing to compare with and prints `trust_state_created`.

The check needs an origin, and a `version` or an `updated` date in the manifest. Otherwise it prints
`rollback_not_checked`, and the tier is at most `known`. It does not detect a change when both values are equal, or an
old manifest that was signed with another key.

## Errors

| Code | Cause and fix |
|---|---|
| `signature_invalid` | The manifest or the signature file changed after signing. Sign again, or get both files again. |
| `key_not_matched` | The signature is valid, but by another key than the one in `--key`. |
| `no_key_given` | `dkcp verify` without `--key` gives no result about the signer. |
| `content_hash_not_fresh` | A document changed. Run `dkcp sync --write`, review it, and sign again. |
| `units_not_reviewed` | A unit has a review marker. Run `dkcp accept <unit>` after you have read it. |
| `pinned_origin_unsigned` | Your allowlist has a scope for this origin, and the manifest is unsigned. |

Not supported: adding a second signature to a signature file, and a list of revoked keys. To stop trusting a key,
remove it from your allowlist.
