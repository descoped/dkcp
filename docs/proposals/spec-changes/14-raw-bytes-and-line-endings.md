# 14. Signed and hashed bytes: no canonical form, and line endings

| | |
|---|---|
| Register ids | T1, T2, SG1 |
| Priority | 2 (T1), 1 (T2, SG1) |
| Sections of SPEC.md | §3.2; §4.1; §4.21; §16.2a; RFC-0019 §4.3 |
| Breaks a valid manifest | No |
| Breaks an implementation | No |
| Adoption | Patch release (clarification) |

## 1. Summary

§16.2a says a signature covers the exact bytes of the manifest file and that there is no canonicalization step.
Three other places still say "canonical" or "JWS". Nothing in the specification mentions line endings, so a
checkout that converts them fails verification with no stated cause; the release tag of the specification's own
repository fails for a related reason. This proposal removes the old words, adds the one missing rule (parse the
bytes you verified), and adds a note on line endings and on publishing a manifest with its envelope.

## 2. Problem

**The rule.**

`SPEC.md:4591-4592`

```text
The signed message is the exact byte content of the manifest file as retrieved; there is no
canonicalization step. [...]
```

**Three places that say something else.**

`SPEC.md:298`

```text
| `manifest_hash.value` | REQUIRED if `manifest_hash` present | string | Hex-encoded hash of the canonical manifest YAML. |
```

There is no canonical form of YAML, and §3.12 says the same hash is "computed over the included source's raw file
bytes" (`SPEC.md:1266`).

`SPEC.md:3471-3472`

```text
Because the block lives inside `knowledge.yaml`, the existing detached JWS covers it with no
envelope change — signing the manifest now signs the expected content digest.
```

The unit field table says the same: "the existing JWS covers the hash" (`SPEC.md:1659`). §3.2 says the envelope
"is not an RFC 7515 serialization" (`SPEC.md:306-307`).

`RFC-0019:276-278`

```text
2. **Corroboration (convenience).** `kcp render --corroborate` fetches
   `knowledge.yaml` from the derived origin over the consumer's own
   channel and compares canonical bytes against the local manifest. On a
```

**A missing rule.** The text says which bytes are verified. It does not say that the manifest a verifier then
parses must be those bytes. An implementation that verifies one read of the file and parses another has verified
nothing about what it uses.

**Line endings.** Neither `SPEC.md`, RFC-0019 nor RFC-0032 mentions them. Git for Windows by default checks text
files out with CRLF (`core.autocrlf=true`). On such a checkout the bytes of `knowledge.yaml` differ from the
signed bytes, and the bytes of every text file differ from its `content_hash`. The tier is `failed` for an
untouched repository. The signature tests of this implementation confirm that CRLF line endings, a trailing
newline, a byte order mark or one changed bit each make a signature fail (`docs/findings-inbox/signature.md`,
"Confirmed: raw bytes").

**A manifest and its envelope published apart (SG1).** At tag `v0.34.0` of the specification's repository,
`knowledge.yaml.sig` is a well-formed envelope whose signature is not valid over `knowledge.yaml`: it is the
signature of the manifest of the previous commit. The envelope that matches is committed 29 seconds later, in a
commit no tag contains (`docs/findings-inbox/signature.md`, SG1). The reference tools show the result: at the tag
`kcp render` reports `tier=failed` for the upstream manifest and the reference bridge does not serve it
(`docs/findings-inbox/interop.md`, N1).

## 3. Proposed text

### Change A. `manifest_hash`

**Before** (`SPEC.md:298`):

```text
| `manifest_hash.value` | REQUIRED if `manifest_hash` present | string | Hex-encoded hash of the canonical manifest YAML. |
```

**After:**

```text
| `manifest_hash.value` | REQUIRED if `manifest_hash` present | string | Hex-encoded hash of the raw bytes of the manifest file. There is no canonical form. |
```

### Change B. "JWS" in §4.21 and §4.1

**Before** (`SPEC.md:3471-3472`):

```text
Because the block lives inside `knowledge.yaml`, the existing detached JWS covers it with no
envelope change — signing the manifest now signs the expected content digest.
```

**After:**

```text
Because the block lives inside `knowledge.yaml`, the signature envelope (§16.2a) covers it with
no envelope change — signing the manifest now signs the expected content digest.
```

In `SPEC.md:1659`, "the existing JWS covers the hash" becomes "the signature envelope (§16.2a) covers the hash".

### Change C. Bytes, in §16.2a

**Before** (`SPEC.md:4591-4592`):

```text
The signed message is the exact byte content of the manifest file as retrieved; there is no
canonicalization step. [...]
```

**After:**

```text
The signed message is the exact byte content of the manifest file as retrieved; there is no
canonicalization step. A verifier MUST parse the same bytes it verified: it reads the
manifest once, verifies those bytes, and parses those bytes.

A manifest and its envelope are one release. A producer MUST publish them together, so that
no published state has a manifest with the envelope of another version.

**Line endings.** A signature and a `content_hash` (§4.21) are over bytes, so a tool that
rewrites line endings breaks both. A producer that keeps the manifest in version control
SHOULD exclude the manifest, its envelope and every file under a `content_hash` from
end-of-line conversion; in Git, with `.gitattributes` entries such as `knowledge.yaml -text`.

When an envelope is well formed and its signature is not valid, a verifier SHOULD say so in
terms a person can act on, and name the two usual causes: the envelope belongs to another
version of the manifest, or the line endings of the manifest were rewritten. When a file
whose `content_hash` mismatches contains CRLF line endings, a verifier SHOULD name that as
the likely cause. Neither hint changes the tier.
```

### Change D. RFC-0019 §4.3

**Before** (`RFC-0019:278`):

```text
   channel and compares canonical bytes against the local manifest. On a
```

**After:**

```text
   channel and compares its bytes against the local manifest. On a
```

## 4. Conformance

- **Upstream vectors that already agree.** Every case of `conformance/upstream/vectors/signature/` signs and
  verifies raw bytes. None changes verdict.
- **Proposed vectors that pin the new text.** In `conformance/proposed/vectors/content-hash/content-hash.json`,
  the cases `mismatch-crlf-file`, `mismatch-directory-with-crlf-file`, `mismatch-directory-without-crlf` and
  `mismatch-binary-with-crlf-bytes`: a file with CRLF line endings mismatches the digest of its LF form and the
  result carries the hint `crlf_suspected`; a binary file that contains the bytes `0d 0a` does not get the hint.
- **Needed.**
  - A signature vector: a manifest with CRLF line endings against the envelope of its LF form (`failed`).
  - A check in the upstream repository's release process that the tag verifies. This is a process change, not a
    fixture.

## 5. Compatibility

- **Manifests.** None changes meaning or validity.
- **Verifier.** No verdict changes. The hints are new output. An implementation that reads the manifest twice
  changes to one read.
- **Producers.** A repository adds `.gitattributes` lines. A signing step that commits the envelope after the
  manifest is changed to commit both together, or the release is tagged on the commit that has both.
- **Migration.** None.

## 6. Alternatives considered

- **Define a canonical form and sign that.** Not chosen. The register's grounding (T1, rule R6): YAML has no
  standard canonical form, and canonicalising before verification is a known source of signature bypasses. Signing
  the payload bytes as they are is the design the specification already chose in §16.2a.
- **Normalise line endings before hashing** (hash the LF form). Not chosen. It is a canonical form by another
  name, it needs a rule for what a text file is, and it changes every digest that exists.
- **Make the `.gitattributes` advice a MUST.** Not chosen. The specification cannot require a version control
  system; a SHOULD on producers and a hint from verifiers covers the case.
- **Let a verifier try the other line ending and accept on a match** (my analysis). Not chosen. The verifier
  would accept bytes that were not signed.

## 7. Open questions

1. Is a byte order mark in the manifest an error? §2 says "UTF-8 encoded without a BOM" (`SPEC.md:135`), and the strict
   rules refuse one in the envelope (`SPEC.md:4600`). A manifest with a BOM and a matching signature is not
   covered.
2. Where is "together" for a manifest served over HTTPS? The envelope is fetched from the manifest URL with
   `.sig` appended (`SPEC.md:4579-4580`), in a second request, so a deployment between the two requests gives a
   mismatch. A verifier could retry once; the text does not say.

## Corrections to the register

- **T1 cites "no canonicalization step" as `:4591`.** The sentence starts on `SPEC.md:4591` and ends on
  `SPEC.md:4592`.
- **SG1, the commit of the signed manifest.** `docs/findings-inbox/signature.md` says the tag's envelope is the
  valid signature of the manifest of the parent commit `6d3d5a7`. `docs/findings-inbox/interop.md` (N1) says it
  verifies the manifest at `89150c9`, "the previous commit that changed it". Both are true: `knowledge.yaml` did
  not change between `89150c9` and `6d3d5a7`. The register's summary line ("one commit after the manifest") is
  right for the envelope that matches the tag's manifest (`8cf71c8`).
