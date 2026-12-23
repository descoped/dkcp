# Findings from the file-system rules of the validator

From adding the rules that compare a manifest with the directory it sits in (`validate`, switched on by
`Options.Root`). To be merged into [`docs/spec-findings.md`](../spec-findings.md), where they are section 15.
`SPEC.md:n` is a line in the spec at tag `v0.34.0`. Each entry gives the evidence, what dkcp does, the rule it rests
on (R1 to R6 in the register), the proposed spec change and the fixture that pins it. Each says whether it
**confirms**, **corrects** or **adds to** a finding there, or is **new**.

The vectors are in
[`conformance/proposed/vectors/file-system/file-system.json`](../../conformance/proposed/vectors/file-system/file-system.json)
(52 vectors, run by `TestConformanceProposedFileSystem`). The tests are in `validate/files_*_test.go`; a rule that
needs a named pipe, a file mode or a file system that ignores the Unicode normal form is tested there and skipped
where the platform cannot make the tree.

Every entry is **confirmed** in the sense of the register: a test here reproduces it.

---

## What the spec says about a manifest and its tree

Four sentences:

- `SPEC.md:1751`: "The `path` MUST be a relative path from the manifest file's location to the content file."
- `SPEC.md:1758`: "Parsers SHOULD warn if a declared `path` does not exist, but MUST NOT treat a missing file as a
  parse error." `SPEC.md:3668` repeats it in the list of warnings: "A `path` value that does not resolve to an
  existing file".
- `SPEC.md:3508`: "`kcp validate` recomputes and compares" a declared `content_hash`.
- `SPEC.md:3943`: "Parsers MUST NOT resolve `path` values that traverse outside the manifest's root directory".

Everything else below is a case these sentences leave open.

---

### F1. "Does not exist" has more cases than one. Confirms §4.3 and §7, adds three cases

- **Evidence.** `SPEC.md:1758`, `:3668`. Not said: a path through a file (`a.md/b.md`), a symbolic link to nothing,
  a file that is there and that this user may not read.
- **dkcp.** `path_not_found` (warning) when nothing is at the path, when a component of it is a file, and when it
  is a link whose target is missing. `path_unreadable` (warning) when the entry exists and the operating system
  refuses to examine or open it, or to list its directory: for this reader the file is as absent as a missing one,
  and the cause belongs to the machine, not to the manifest. The manifest stays valid in both cases, as the spec requires. A path with a
  `..` segment is covered by F11.
- **Rule.** The spec text; R1 for the cases it does not name.
- **Proposed spec change.** "A path exists when it resolves, inside the manifest's directory, to a regular file,
  or to a directory (see F2). A validator SHOULD warn for a path that does not exist or cannot be read."
- **Vectors.** `path-missing`, `path-missing-parent-is-a-file`.

### F2. A unit path that is a directory is defined by one example. Adds to T4 and I2

- **Evidence.** `SPEC.md:1629` and `:1751` call the target "the content file", and `:3668` speaks of "an existing
  file". The only directory is the unit of the `content_hash` example, `path: src/main/java/no/exo/pcb/gerber/`
  (`:3478`), and the digest rule for a "Directory path" (`:3490`). Nothing says that a path may name a directory
  without a hash, what a consumer loads for one, or whether the trailing slash is required. No `kind` is defined
  as a directory; the example unit is `kind: knowledge`.
- **dkcp.** A directory is accepted without a diagnostic when the unit says that a directory is meant: the path
  ends in `/` (or is the manifest's own directory, `.`), or the unit declares a `content_hash`, for which a
  directory is defined. Otherwise it is `path_is_directory` (warning). A path that ends in `/` and names a file is
  `path_not_directory` (warning). In both cases the entry on disk still selects the digest rule (I2), so a declared
  hash is verified. `kind` decides nothing here.
- **Rule.** R1: the consumer's reading stays "what is on disk"; the validator reports the unit whose text and tree
  disagree.
- **Proposed spec change.** In §4.3: "`path` names a file. It names a directory when it ends in `/`", and one
  sentence on what a consumer loads for a directory unit.
- **Vectors.** `path-directory-without-slash`, `path-directory-with-slash`, `path-directory-with-hash`,
  `path-file-with-slash`.

### F3. Letter case and Unicode normal form of a path. New

- **Evidence.** `SPEC.md:1752` requires forward slashes "regardless of operating system", so a manifest is meant
  to read the same everywhere. Nothing is said about letter case or the normal form of a name. The spec settles
  the same question for the signature envelope: members are compared "with no normalization and no case folding"
  (`:4611`).
- **Why it matters.** `path: docs/guide.md` for a file stored as `Docs/Guide.md` resolves on a file system that
  ignores case and names nothing on one that does not. The same holds for verifying a `content_hash`: one signed
  manifest, two outcomes.
- **dkcp.** Each segment of a path is compared with the names in its directory. A name with the same bytes is a
  match. A name that differs only by Unicode simple case folding (what Go's `strings.EqualFold` decides) is
  `path_case_mismatch` (warning). That is reported on every platform, whether the file system found the file or
  not, and the file is not examined further, so the result is the same everywhere. A declared hash is then
  `content_hash_not_verified` (error).
- **What cannot be decided with the standard library.** The core may not depend on `golang.org/x/text`, and the
  standard library has no Unicode normalisation.
  - *Normal form.* On a file system that compares names by their bytes (ext4, NTFS), a path in NFC for a name
    stored in NFD is `path_not_found`: the two names cannot be told from unrelated ones. On a file system that
    ignores the normal form (APFS, HFS+) the file is found although no entry has the path's bytes or its letters;
    that is reported as `path_name_mismatch` (warning), by elimination. The diagnostic cannot name the entry, and
    cannot say whether the difference is a normal form or, on Windows, a short name. **For this case alone the
    diagnostics differ between platforms.**
  - *Full case folding* (`ß` and `SS`) is not applied.
- **Rule.** R6: a path names a file by the bytes of its name.
- **Proposed spec change.** "A path matches a file name when the two are equal as UTF-8 byte sequences. Producers
  SHOULD write names in NFC. A validator SHOULD warn when a path matches a name only after case folding or
  normalisation."
- **Vectors.** `path-case-mismatch-file`, `path-case-mismatch-directory`, `path-case-mismatch-beyond-ascii`.
  Tests: `TestFoldKey`, `FuzzFoldKey`, `TestNameFoundUnderAnotherSpelling`.

### F4. Symbolic links and entries that are not files. Adds to P6, T4 and I4

- **Evidence.** `SPEC.md:3943-3945` forbids traversal and gives `..` as its only means. `:3490` says "symlinks not
  followed", for the files inside a directory digest only. A unit path that is a link, and a path to a named pipe
  or a device, are not mentioned.
- **dkcp.**
  - A link that stays inside the manifest's directory is followed, as T4 recommends and `integrity` does, and
    reported as `path_symlink` (warning), for the path itself and for a directory on the way. Two reasons: a
    checkout without link support holds a small text file in its place, and the same link inside a hashed directory
    unit contributes nothing to that digest (I4).
  - A link that leaves the directory is `path_symlink_escapes_root` (error), and nothing is read through it. The
    operating system makes the decision, through `os.Root`, not a check on the link's text.
  - A named pipe, a device or a socket is `path_not_regular` (error) and is never opened. Every open is
    non-blocking, so an entry that turns into a pipe after it was examined cannot hang the validator.
- **Rule.** P6's recommendation ("the resolved target, after symbolic links, MUST be inside the manifest's
  directory"); R3 for what is never opened.
- **Proposed spec change.** As P6, and: "A path MUST name a regular file or a directory."
- **Vectors.** `path-symlink-inside`, `path-symlink-on-the-way`, `path-symlink-to-nothing`,
  `path-symlink-leaves-root`, `path-directory-symlink-leaves-root`.

### F5. Names that are not file names on every platform. New

- **Evidence.** `SPEC.md:1752` is the spec's only statement on portability. Nothing limits the characters of a
  path segment.
- **Why it matters.** `what?.md`, `aux.md` and `notes./a.md` are ordinary names on Linux and macOS. Windows cannot
  hold the first, reads the second as a device, and removes the trailing dot of the third. A validator that asks
  the file system gets a different answer on each platform.
- **dkcp.** `path_not_portable` (warning), decided from the text: a segment with one of `< > : " | ? *`, a segment
  that ends in a dot or a space, and a Windows device name (`CON`, `PRN`, `AUX`, `NUL`, `COM1` to `COM9`, `LPT1` to
  `LPT9`, in any letter case, with any extension). The file system is not consulted for such a path on any
  platform, so the result is the same everywhere; a declared hash is `content_hash_not_verified` (error).
- **Rule.** R1.
- **Proposed spec change.** A note in §4.3: "Producers SHOULD NOT use a path segment that is not a valid file name
  on Windows, macOS and Linux", with the list.
- **Vectors.** `path-not-portable-character`, `path-not-portable-device-name`, `path-not-portable-trailing-dot`.
  Test: `TestNotPortable`.

### F6. "Recomputes and compares" has no stated outcome. Adds to T4, V5 and P7

- **Evidence.** `SPEC.md:3508` is the whole rule for a validator. The render-time rule (`:3497-3500`) fails the
  unit and names `content_hash_mismatch`; `:3504` has three states, `true | mismatch | absent`. Not said: the
  severity of a mismatch at validation, a hash declared for a file that is missing, and a hash that cannot be
  computed.
- **dkcp.** A declared hash has one of three outcomes and is never passed over in silence:
  - verified: no diagnostic;
  - `content_hash_mismatch` (error), with the observed digest, and the hint `crlf_suspected` when the content is
    text with CRLF line endings (T2);
  - `content_hash_not_verified` (error) when the comparison could not be made for a reason that belongs to the
    unit: the path is missing, differs in case, leaves the directory, is not portable or cannot be read; the value
    is not a digest of the algorithm; a name under the directory is not UTF-8; or the content is beyond the limits
    for one unit (I8).

  A value of the wrong length is a warning for the static rules, because an upstream fixture requires it (V5).
  Against a tree it is `content_hash_not_verified`: such a value is the digest of no content. A unit whose content
  includes the manifest or its signature file is `hash_covers_manifest` (error), as T4 and I1 describe.

  The validator reads a path twice: its own lookup, which decides what the diagnostics say about the path (a link,
  a directory, its name), and the hash in `integrity`, which resolves the path once and reads everything through
  the handle it opened. The tree can change between the two: a directory can be replaced by a link to another one
  with the same bytes. The digest counts only when what `integrity` opened is the file or directory the lookup
  examined (`integrity.Result.Opened`, compared with `os.SameFile`). Otherwise the hash is
  `content_hash_not_verified`, also when the value matches (`TestPathReplacedBetweenLookupAndHash`).

 A hashed
  directory unit with `.git`, `.hg` or `.svn` at its top level is `hash_covers_vcs_metadata` (warning), which is
  the warning T4 recommends; only the top level is looked at. Content is hashed once for each algorithm, however
  many units declare a hash for it.
- **Rule.** R1 (the renderer's recovery is to fail the unit; the validator reports an error) and R6.
- **Proposed spec change.** "A validator MUST report a declared `content_hash` that does not match as an error,
  and one it could not verify as an error with another code."
- **Vectors.** `hash-mismatch-file`, `hash-mismatch-directory`, `hash-mismatch-line-endings`,
  `hash-upper-case-hex`, `hash-sha512`, `hash-two-units-one-file`, `hash-of-missing-file`,
  `hash-value-of-wrong-length`, `hash-covers-manifest-directory`, `hash-covers-manifest-file`,
  `hash-covers-signature-file`, `manifest-directory-without-hash`, `hash-covers-vcs-metadata`.

### F7. Two units may name one file. New

- **Evidence.** `SPEC.md:1627` makes `id` unique. Nothing is said about two units with one `path`.
- **Why it matters.** Two units give one file two values of `access`, of `sensitivity` and of `content_hash`. A
  consumer that decides for each unit then gives two answers about the same bytes, and a token budget counts them
  twice.
- **dkcp.** `duplicate_unit_path` (warning) on the later unit, when the two paths are equal after cleaning
  (`a.md` and `./x/../a.md`, `docs` and `docs/`), and when two different paths lead to one file: a hard link, or a
  symbolic link to a file another unit names. The file is recognised by what `os.SameFile` compares, which Linux,
  macOS and Windows all give. Which unit is "the later" is the order of the manifest: the first unit that names a
  file is not reported, and every later one points at an earlier unit
  (`TestDuplicateUnitPathFollowsDeclarationOrder`). A directory unit and a unit for a file inside it are not reported.
- **Rule.** R3.
- **Proposed spec change.** "Two units SHOULD NOT name the same file. Where they do, a consumer applies the most
  restrictive `access` and `sensitivity` of the two."
- **Vectors.** `duplicate-path-same-text`, `duplicate-path-after-cleaning`, `duplicate-path-hard-link`,
  `duplicate-path-symlink`, `two-files-with-equal-content`.

### F8. Which declared facts a file can contradict. New

- **Evidence.** `SPEC.md:2581`: `size_bytes` is the "Raw file size in bytes". `:2560`: the hints block "carries no
  normative weight and does not change whether a manifest is valid". `:2580`: `token_estimate` is "Advisory —
  actual count varies by model". `:2317` and `:2339-2340`: `format` describes the file, a parser MAY infer it from
  the extension and "MUST NOT treat inference failures as errors". `:2357`: `content_type` "MUST be a valid MIME
  type string". `:1639`: `validated` is the day "a human last confirmed the content was accurate". `:2585`: a
  summary is "shorter".
- **dkcp.** One comparison: `size_bytes` against the size of a regular file, `size_bytes_mismatch` (warning). The
  definition is exact, so the check is not an interpretation; it is a warning because hints never change
  validity. The size of a directory is not defined and not compared. Nothing else is checked, each for a reason:
  - `token_estimate`: no tokenizer is named;
  - `format`: the spec gives an inference and forbids treating its failure as an error; it gives no rule for a
    declared format that the extension contradicts;
  - `content_type`: the rule is about the string, not the file;
  - `validated`: a person's statement. A file's modification time is the time of the checkout under version
    control, so it is no evidence against the date;
  - `summary_unit` and `chunk_of`: "shorter" has no measure. A summary that names the file it summarises is
    reported by F7.
- **Note.** T2 applies to `size_bytes` too: a checkout that converts line endings changes the size.
- **Proposed spec change.** Say whether a validator compares `size_bytes`; define "shorter" (by `token_estimate`
  when both units declare one).
- **Vectors.** `size-bytes-mismatch`, `size-bytes-of-a-directory`, `hints-that-have-no-rule`.

### F9. The signing declaration and the signature file can disagree. New, relates to T1 and SG1 to SG11

- **Evidence.** `SPEC.md:278`: `content_integrity` "Declares that the manifest is cryptographically signed and how
  to verify it." `:299-302`: `signing.enabled` is optional, `method` is required when enabled, `key_id` is the
  "Identifier for the specific key used". `:305-306`: the envelope is "a JSON file at `<manifest>.sig`" and
  "`method: jws` denotes this envelope". `:4579`: "in a file named `<manifest>.sig` beside the manifest". `:4531`
  and `:4596`: a malformed envelope gives the tier `failed`. `:4523`: tiering is "computed over producer-side
  metadata (§3.2 `trust.content_integrity`)".
- **Not said.** Whether `signing.enabled: true` is needed for a signature to count; what a declaration means when
  no file is beside the manifest; whether `signing.key_id` must be a `key_id` of the envelope.
- **dkcp.** The validator reads the facts that need no key. It verifies nothing; that is the work of `signature`
  and `trust`.
  - `signature_file_missing` (warning): `enabled: true` with `method: jws`, or with no method, and no
    `<manifest>.sig`. `method: http_signature` signs a transfer (`:313`) and expects no file.
  - `signature_not_declared` (warning): a `<manifest>.sig` is there and the manifest does not declare
    `enabled: true` with `method: jws`.
  - `signature_envelope_malformed` (error): the file is not a regular file of at most 65,536 bytes that passes the
    strict parsing rules. Every verifier gives such a manifest the tier `failed`, which is worse than unsigned.
  - `signature_key_id_mismatch` (warning): `signing.key_id` is declared and no signature of the envelope carries
    it.
- **Rule.** R1; the spec text for the malformed envelope.
- **Proposed spec change.** "The envelope beside the manifest decides whether it is signed. `signing` is
  informative and SHOULD agree with it; `signing.key_id`, when present, MUST equal the `key_id` of a signature in
  the envelope."
- **Vectors.** `signature-declared-without-file`, `signature-file-not-declared`,
  `signature-http-signature-leaves-no-file`, `signature-envelope-malformed`, `signature-key-id-mismatch`,
  `manifest-under-another-name`.

### F10. No limits for a validator that reads a tree, and no word for a partial run. Adds to P7 and I8

- **Evidence.** `SPEC.md:3947` asks for limits on "manifest size, unit count, and string field lengths", in
  "untrusted environments". Nothing bounds what a manifest can make a validator read: 100,000 units can name
  100,000 files, or one large file 100,000 times. "Root directory" (`:3944`) is not defined (P6).
- **dkcp.**
  - The root is the manifest's directory. A caller may give a wider root and the manifest's path in it; the
    manifest's directory is then opened as a root of its own, so a unit path cannot reach the rest.
  - Limits, each a setting: 100,000 file-system entries examined, 100,000 directory entries listed, 4 GiB hashed
    in total, a context for time, and `integrity`'s limits for the content of one unit.
  - The work follows the tree, not the unit list: an entry is examined once, a directory listed once, and content
    hashed once for each algorithm.
  - When a limit is reached or the context ends, the rest is not checked, and one info diagnostic,
    `file_checks_skipped`, counts the units whose path was not examined, the units whose path could not be compared
    with the names on disk, and the hashes not verified. So "valid" always comes with how far the validator looked.
  - A limit skips; it never changes an answer. The limit for one unit is a fact about the unit and is decided
    first, without the budget: a file over it is `content_hash_not_verified` wherever its unit stands in the list,
    because its size is known before anything is read. A directory unit is that error when a file in it is over the
    limit or more than the limit was read; when the budget ends the walk before that is known, the unit is skipped.
    Every diagnostic a run with limits gives for a unit is one the run without limits gives, with the same code
    and severity. A skipped check is counted, is never taken as verified, and makes the manifest neither valid nor
    invalid.
  - **One dependence on the order of the units remains, by design: which units a spent limit skips.** Units are
    checked in declaration order. The entries limits are used up by the paths of the earlier units, and the budget
    of bytes by their content: units are hashed up to the first whose content does not fit in what is left, and no
    later content is hashed. A unit that would be an error can be among the skipped, so two orders of the same units
    can give a valid and an invalid manifest; the one with skipped units says so in its notice. With no limit
    reached, every order gives the same diagnostics.
  - Nothing depends on the order a file system lists a directory in: `integrity` walks a directory in name order,
    so a run that fails reads the same bytes everywhere, and the validator compares names through a set. A unit
    whose path passes through a directory that was not listed (the limit on directory entries) is skipped and not
    looked up: without the names, one file system finds a name in another letter case and another does not.
  - A root that cannot be used at all is `root_unusable` (error): the rules were asked for and none ran.
- **Rule.** R4 for the floor and ceiling of P7; project rule 5 (bounded input).
- **Proposed spec change.** As P7, and: "A validator that did not check every path and every declared hash MUST
  say so in its result."
- **Tests.** `TestFileLimits`, `TestOneFileNamedManyTimesIsReadOnce`, `TestHashLimitOfOneUnitIsAnError`,
  `TestLimitsSkipAndNeverChangeAnAnswer` (every order of generated manifests, under each limit),
  `TestPerUnitLimitDoesNotDependOnTheBudget`, `TestManifestInASubdirectory`, `TestLargestFileLimits`. A limit is a
  setting of the validator, so no vector pins one.

### F11. A path that goes up from a link, a file or a missing name names two files. Adds to L1 and P6

- **Evidence.** `SPEC.md:3943-3945` refuses only a `..` that leaves the root, so `link/../x.md` is allowed. Nothing
  says how a path is resolved. L1 records the two readings for `integrity`: the file system goes to the parent of
  the link's target, and a reader that removes `..` as text (a URL reference, and `os.Root` on Windows) stays beside
  the link. The same split exists without a link: for `missing/../x.md` and `x.md/../y.md` the file system finds
  nothing, and the text reads `x.md` and `y.md`.
- **dkcp.** `integrity` hands the path to the operating system as written (L1). The validator describes the file
  that is opened, so it removes `name/..` from a path only where that is the same directory for every reader: where
  `name` is a directory and not a symbolic link. Each such `name` is looked up, by a path with no `..` in it, so
  the answer is the same on every platform. Where `name` is a link, a file or missing, the path is
  `path_ambiguous` (warning): it is not looked up, not compared with the other units, and a declared hash is
  `content_hash_not_verified` (error), whichever of the two files it is the digest of. A link that leaves the root
  keeps its own code, `path_symlink_escapes_root`. A manifest path given by the caller (`Options.ManifestPath`)
  may not have a `..` segment at all (`root_unusable`).
- **Rule.** One text must not name two targets (the rule of `manifest.CheckPath` and of L1).
- **Proposed spec change.** As L1: forbid `..` segments in `path`. If they stay, say that a path is resolved one
  segment at a time by the file system, and that a validator SHOULD warn for a `..` after anything but a directory.
- **Vectors.** `path-up-from-directory`, `path-up-from-symlink`, `path-up-from-symlink-is-not-a-duplicate`,
  `path-up-from-missing-name`, `path-up-from-file`, `path-up-from-symlink-that-leaves-root`,
  `path-up-below-a-symlink`. Tests: `TestResolve`, `FuzzUnitPath`.

---

## The same result on every platform

The same manifest and the same tree give the same diagnostics, in the same order, on Linux, macOS and Windows. Four
choices carry that:

1. Letter case is decided by the listing of the directory, not by whether the file system found the file (F3).
2. A name that Windows cannot hold is decided from its text, and the file system is not asked (F5).
3. A `..` is removed from a path only after a directory that is not a link; any other path with `..` is reported
   and not looked up (F11). Windows removes `..` as text before it opens anything, and Unix does not.
4. Diagnostics are sorted by line, column and code, and every count in a message comes from the manifest's order.

Two exceptions, both stated where they occur: a path that differs from a name only in its Unicode normal form (F3),
and a run that a limit or the context ended (F10).

## What is not reported

A file in the directory that no unit names. The rules start from the manifest; finding files the manifest does not
describe starts from the tree, and is the work of the `sync` package.

## Codes

| Code | Severity | Finding |
|---|---|---|
| `path_not_found` | warning | F1 |
| `path_unreadable` | warning | F1 |
| `path_is_directory` | warning | F2 |
| `path_not_directory` | warning | F2 |
| `path_case_mismatch` | warning | F3 |
| `path_name_mismatch` | warning | F3 |
| `path_symlink` | warning | F4 |
| `path_symlink_escapes_root` | error | F4 |
| `path_not_regular` | error | F4 |
| `path_not_portable` | warning | F5 |
| `path_ambiguous` | warning | F11 |
| `content_hash_mismatch` | error | F6 |
| `content_hash_not_verified` | error | F6 |
| `hash_covers_manifest` | error | F6, T4 |
| `hash_covers_vcs_metadata` | warning | F6, T4 |
| `duplicate_unit_path` | warning | F7 |
| `size_bytes_mismatch` | warning | F8 |
| `signature_file_missing` | warning | F9 |
| `signature_not_declared` | warning | F9 |
| `signature_envelope_malformed` | error | F9 |
| `signature_key_id_mismatch` | warning | F9 |
| `root_unusable` | error | F10 |
| `file_checks_skipped` | info | F10 |
