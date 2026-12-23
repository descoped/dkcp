# 16. `content_hash`: the cases the digest rule does not decide

| | |
|---|---|
| Register ids | T4, V5 |
| Priority | 2 |
| Sections of SPEC.md | §4.21; §4.21.1; §4.21.2 |
| Breaks a valid manifest | No. One kind of unit that can never verify is reported as an error. One upstream fixture carries a digest of the wrong length |
| Breaks an implementation | Small: the reason reported for a malformed declared value |
| Adoption | Minor version. Changes B to E are clarifications and can go into a patch release |

## 1. Summary

§4.21.1 defines the digest of a file and of a directory in five lines and requires that two implementations
produce identical digests. Five cases are not decided: a directory unit that contains its own manifest, what
makes a path a directory path, file names, the form of the declared value, and symbolic links. This proposal adds
one sentence or one short rule for each.

## 2. Problem

`SPEC.md:3487-3493`

```text
Two conforming implementations MUST produce identical digests:

- **File path:** the digest is the hash of the file's raw bytes.
- **Directory path:** for every regular file under the path (recursive, symlinks not followed,
  no exclusions), compute `entry = relative_path + "\0" + lowercase_hex(hash(file_bytes)) + "\n"`
  with `relative_path` POSIX-separated and relative to the unit path. Sort entries bytewise.
  The digest is the hash of the concatenated, sorted entries.
```

**A. A unit that contains its manifest.** The manifest holds the declared digest. A directory unit that contains
the manifest would need a digest that covers itself, so no value can be written that verifies. The same holds
for the envelope `<manifest>.sig`: the signature covers the manifest and the manifest would cover the signature.
§1.2 shows a manifest at `/docs/knowledge.yaml` (`SPEC.md:52`), where a unit `path: .` is natural. RFC-0019 rules out
exclusions:

`RFC-0019:182-184`

```text
No exclusion list: exclusions are where determinism dies. A directory
containing volatile files (build output, VCS metadata) is not a suitable
hash target; point the unit at a stable subtree instead, or hash a file.
```

So the text has no exclusions, and a unit of this kind has no digest that can ever match. The text does not
say what a signer, a validator or a verifier does with such a unit.

**B. "Directory path".** The example has a trailing slash (`SPEC.md:3478`: `path:
src/main/java/no/exo/pcb/gerber/`). Nothing says whether the slash or the file system decides which rule applies.

**C. File names.** `relative_path` is "POSIX-separated"; its encoding is not stated. The entry is hashed as bytes,
so the bytes of each name are part of the digest. A file system that stores names in another Unicode
normalisation form returns other bytes for the same tree.

**D. The declared value.** The example shows `algorithm: sha256` and a hex value (`SPEC.md:3481-3482`). Not
stated: whether the hex may be upper case, whether a value of the wrong length is a mismatch or a malformed
declaration, and whether `SHA256` names an algorithm.

**E. Symbolic links.** "Symlinks not followed" covers links inside a directory unit. It does not say that a link
to a regular file contributes no entry, and it does not cover a unit `path` that is itself a link.

**Also not stated:** a directory with no regular files (its digest is that of zero bytes, the same as an empty
file), and that empty subdirectories leave no trace in a digest. Both follow from the definition.

## 3. Proposed text

### Change A. The manifest and its envelope

Add to §4.21.1, after `SPEC.md:3493`:

```text
- **A digest cannot cover its own manifest.** A unit that declares a `content_hash` MUST NOT
  have a `path` that is the manifest file that declares it or its signature envelope
  (`<manifest>.sig`), or a directory that contains either. Such a digest would have to cover
  the value that holds it, so no value can match. A signer MUST refuse to compute it, and a
  validator or verifier with access to the files MUST report it as an error on the unit
  (`hash_covers_manifest`); the unit is not verified.
- The two files are identified as files, not by the spelling of a path: a unit `path` that
  reaches the manifest's directory through a link is refused too. A file named
  `knowledge.yaml` elsewhere in the tree is ordinary content unless it is the declaring
  manifest.
```

No digest that any implementation computes today changes. "No exclusion list" in RFC-0019 §3.2 stays as it is.

### Change B. File or directory

Add to §4.21.1:

```text
- **Which rule applies** is decided by the type of the file system entry at `path`, not by a
  trailing slash: `docs` and `docs/` name the same unit and have the same digest. A `path`
  that is neither a regular file nor a directory fails the unit.
- A directory with no regular file under it has the digest of zero bytes. A subdirectory
  with no regular file under it contributes nothing.
```

### Change C. File names

Add to §4.21.1:

```text
- **Names.** `relative_path` is the sequence of name bytes as the file system returns them,
  joined with `/`. Each name MUST be valid UTF-8; a name that is not fails the unit. Names
  are not normalised. A producer SHOULD use names in Unicode Normalization Form C, and
  SHOULD NOT hash a directory on a file system that changes the form of a name.
```

### Change D. The declared value

Add to §4.21, after the example (`SPEC.md:3483`):

```text
`algorithm` is one of `sha256`, `sha384`, `sha512`, matched exactly. `value` is the digest in
hexadecimal with exactly the length of the algorithm's digest (64, 96 or 128 digits) and no
prefix. Hexadecimal digits are compared without regard to case; a producer writes lower
case. A declaration with another algorithm name, or a value of another length or with
another character, is malformed: it fails the unit with a reason that is distinct from
`content_hash_mismatch`.
```

### Change E. Symbolic links

**Before** (`SPEC.md:3490-3491`):

```text
- **Directory path:** for every regular file under the path (recursive, symlinks not followed,
  no exclusions), compute [...]
```

**After:**

```text
- **Directory path:** for every regular file under the path (recursive; a symbolic link under
  the path contributes no entry, whatever it points at; no exclusions), compute [...]
```

and add:

```text
- A unit `path` that is itself a symbolic link is followed when its target is inside the
  manifest's directory (§4.3). A target outside it fails the unit.
```

## 4. Conformance

- **Upstream fixtures.** No upstream fixture or vector computes a `content_hash`. None changes verdict.
- **Proposed vectors that pin the new text**, in `conformance/proposed/vectors/content-hash/content-hash.json`
  (56 vectors over the committed tree `conformance/proposed/vectors/content-hash/tree/`; every digest was computed
  with a shell pipeline, not with the code under test):

  | Change | Vectors |
  |---|---|
  | B | `directory-trailing-slash`, `empty-directory`, `empty-subdirectories-leave-no-trace`, `only-a`, `error-file-used-as-directory` |
  | C | `file-non-ascii-name`, `directory-root-sha256`, `entry-order-is-bytewise` |
  | D | `verify-upper-case-hex`, `verify-mixed-case-hex`, `error-value-too-short`, `error-value-wrong-length-for-algorithm`, `error-value-not-hex`, `error-value-with-prefix`, `error-value-empty`, `error-algorithm-upper-case`, `error-algorithm-md5` |
  | E | `symlinks-not-followed`, `unit-path-is-symlink-to-file`, `unit-path-is-symlink-to-directory`, `unit-path-symlink-leaves-root`, `unit-path-symlink-absolute` |
  | A, a directory that contains the manifest | `manifest-in-directory-unit`, `manifest-only-signature-missing`, `manifest-in-subdirectory`, `manifest-reached-through-symlink` (each expects the error `hash_covers_manifest`) |
  | A, a file unit | `file-unit-is-the-manifest`, `file-unit-is-the-signature` (the same error) |
  | A, what is not refused | `manifest-outside-directory-unit`, `other-manifest-is-content` (each expects a digest) |

- **An upstream fixture that Change D touches.** `level2/valid-content-hash` declares `algorithm: sha256` with a
  value of 65 hexadecimal digits and expects a valid manifest with no warnings (register V5). Such a value can
  never match. Under Change D it is a malformed declaration, so the fixture needs one digit removed; until then
  this implementation reports the length as a warning only.
- **Needed.** A vector with a name that is not valid UTF-8 (a JSON vector file cannot carry one as text; it needs
  the name as bytes). A vector with the same name in NFC and in NFD, to show two digests.

## 5. Compatibility

- **Manifests.** A directory unit that contains its manifest cannot have a matching `content_hash` today, so no
  declared value that verifies changes. Every digest is unchanged. An author with such a unit points it at a
  subdirectory that does not hold the manifest, or drops the hash.
- **Verifier and renderer.** Change A: report the unit with its own error, where today the result is a mismatch.
  Change D: the reference code accepts
  hex of any length and reports a mismatch (`docs/findings-inbox/leaf-packages.md`, I5); it would report a
  malformed declaration. Both fail closed; only the reason differs. Changes B and E describe what the reference
  code already does (same file, I2 and I4).
- **Signer.** `kcp sign` computes `content_hash` (`SPEC.md:3507-3508`); it refuses a unit of Change A with the
  same error and tells the author why.
- **Migration.** None for a manifest that verifies today.

## 6. Alternatives considered

- **Exclude the two files from a directory digest** (the register's first recommendation for T4, and the first
  draft of this proposal). Not chosen. It changes what a digest covers: for the same tree an implementation that
  excludes and one that does not compute two digests, and during the transition they disagree silently, each
  reporting a mismatch for a value the other wrote. The refusal changes no digest, so nothing can disagree; a
  unit that could never verify gets an error with a name. `path: .` with the manifest inside stays impossible,
  which is the cost.
- **An exclusion list in the manifest** (for build output, `.git`, `.DS_Store`). Not chosen: RFC-0019 §3.2 rejects
  it for good reason, and the two files of Change A are the only ones that are impossible rather than
  inconvenient. A validator warning for version control metadata inside a hashed directory covers the rest
  (register T4).
- **Require names in NFC** (the register's first recommendation). Not chosen; the register corrects itself:
  refusing NFD names makes a tree unhashable on a file system that stores them that way, and normalising them
  changes digests that other implementations compute.
- **Identify the manifest by path.** Not chosen: a unit path that is a link to
  the manifest's directory reaches the manifest under another spelling
  (`docs/findings-inbox/leaf-packages.md`, I1).

## 7. Open questions

1. Limits. RFC-0019 asks in its open question 1 whether a file-count or byte budget should exist
   (`RFC-0019:419-422`). Without a stated floor and ceiling, a unit that one verifier hashes is an error in
   another. Not proposed here; see P7 in the README's list.
2. A unit with remote content (a `path` resolved against a manifest URL): is a directory digest defined for it?
3. Should a validator warn when a hashed directory contains version control metadata or a file manager's
   metadata file? The register recommends it.

## Corrections to the register

- **T4's recommendation still says to exclude the manifest and its `.sig` from a directory digest**, while the
  same entry records that this implementation refuses such a unit (`hash_covers_manifest`). Change A proposes the
  refusal; the recommendation in the register should say the same.
