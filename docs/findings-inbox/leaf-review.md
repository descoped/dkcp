# Findings from the review of the leaf packages

From the review of `integrity`, `temporal` and `federation/netguard`, and from fixing what it found. To be merged
into [`docs/spec-findings.md`](../spec-findings.md). `SPEC.md:n` is a line in the spec at tag `v0.34.0`. Each entry
says whether it **confirms**, **corrects** or **adds to** a finding there or in
[`leaf-packages.md`](leaf-packages.md), and names the test and the vector that pin it. Vectors are in
[`conformance/proposed/vectors/`](../../conformance/proposed/vectors/); a vector marked `open` pins the answer dkcp
gives today to a question the spec does not decide.

"Confirmed" means a committed test reproduces it on the machine the review ran on (macOS, APFS). Where an entry says
"not confirmed", the reasoning is from the documentation and the source of the standard library, and no run was made.

---

## Content hashes (T4)

### L1. A `path` that goes up from a symbolic link names two directories. Adds to P6 and T4

- **Evidence.** `SPEC.md:3943-3945` refuses a `path` "containing `..` that escape the root" and nothing else, so
  `link/..` is allowed when it stays inside. `SPEC.md:3489-3493` defines the digest of "the path" and does not say
  how the path is resolved. When `link` is a symbolic link to `a/b`, the text `link/..` is the manifest's directory,
  and the file system opens `a`.
- **What dkcp does.** The lexical rule (`manifest.CheckPath`) accepts `a/../b` because it stays inside. `integrity`
  never cleans a path as text. It hands the path to the operating system through `os.Root`, opens the unit
  directory once, and walks by directory handle: the names that are listed and the bytes that are read come from
  the same directory. On Unix `link/..` is the parent of the link's target, and the digest is that directory's. A
  path that leaves the manifest's directory this way is the error `content_escapes_root`.
- **The defect this was.** Before the fix the first lookup resolved `link/..` as the file system does and the walk
  built each child path with `filepath.Join`, which reads `link/../x.md` as `x.md`. Names came from one directory
  and bytes from another; `Verify` answered `verified` for files that are not the unit's, and a file unit above a
  link was taken for the manifest.
- **The rule it rests on.** One text must not name two targets (the rule `CheckPath` already applies to
  percent-encoding).
- **Tests and vectors.** `integrity`: `TestDirectoryUnitAboveALinkIsOneDirectory`,
  `TestFileUnitAboveALinkIsNotTheManifest`. Vectors `unit-path-above-symlink` and
  `file-unit-above-symlink-is-not-the-manifest`, both with `skip_on: ["windows"]`.
- **Not confirmed: Windows.** `os.Root` on Windows cleans `..` out of the path as text before it opens anything, so
  there `link/..` is the manifest's directory. A publisher on Linux and a verifier on Windows would then compute
  different digests for the same manifest. No run on Windows was made.
- **Proposed spec change.** Forbid `..` segments in `path`: a path that stays inside the manifest's directory can
  always be written without one, and the question disappears. If `..` stays allowed, say that a path is resolved as
  the file system resolves it, one segment at a time, and that `..` after a symbolic link is the parent of the
  link's target.

### L2. The digest of a file and the digest of a directory share one domain. Adds to T4, corrects I2

- **Evidence.** `SPEC.md:3489-3493`: the digest of a file is the hash of its bytes, and the digest of a directory
  is the hash of its sorted entry lines. Nothing in either says which of the two it is. A file whose bytes are the
  entry lines of a directory has that directory's digest.
- **What dkcp does.** `Hash` and `Verify` choose the rule by what is on disk (I2). A declared directory digest
  therefore verifies against a regular file at the unit path that holds the entry lines of the directory. The
  content a consumer then loads is that list, not the files. `HashFile` and `HashDir` let a caller that knows the
  type say so, and fail with `content_not_directory` or `content_not_regular` on the other type.
- **The rule it rests on.** dkcp cannot change the digest: a different digest would not verify against manifests
  that other implementations wrote. The digest is kept and the case is recorded.
- **Test and vector.** `integrity`: `TestFileAndDirectoryDigestsShareOneDomain` (confirmed). Vector
  `open-file-with-the-bytes-of-a-directory-entry-list`, marked `open`, expects `verified`.
- **Proposed spec change.** One of two. (1) A rule on the path, which changes no digest: a `path` that ends in `/`
  names a directory, any other `path` names a file, and verification fails when the entry on disk is of the other
  type. This replaces the proposal of I2, where the file system alone decides. (2) A type prefix in the hashed
  bytes of a directory digest, which changes every directory digest and needs a new algorithm name. The first is
  the smaller change.

### L3. A symbolic link checked out as a file changes the digest. Adds to I4 and T2

- **Evidence.** `SPEC.md:3490`: "symlinks not followed". A link contributes no entry. Git stores a link as a blob
  with the target path, and with `core.symlinks=false` checks it out as a regular file with that content. That is
  the default on Windows for a user who may not create links.
- **What dkcp does.** It hashes what is on disk: no entry for a link, an entry for the regular file.
- **Test.** `integrity`: `TestLinkCheckedOutAsAFileChangesTheDigest` pins the two digests of one tree, `a792bd06…`
  with the link and `63eb3e6a…` with the file. They come from a run on macOS: a repository cloned with and without
  `core.symlinks=false`, each hashed with `expected.sh`.
- **Not confirmed: Windows.** The mechanism is confirmed with Git's setting on macOS. That a default Windows
  checkout behaves so was not run.
- **Proposed spec change.** A sentence in §4.21 beside the one T2 proposes for line endings: a directory unit with
  symbolic links has a digest that depends on how the tree was checked out, so a publisher SHOULD NOT hash a
  directory that contains links, and a validator SHOULD warn when it finds one.

### L4. Names that differ only in case are one file on some volumes. Adds to I6

- **Evidence.** `SPEC.md:3490-3492`: one entry per regular file, sorted bytewise. `README.md` and `readme.md` are
  two entries on a volume that keeps case and one file on a volume that ignores it (APFS and NTFS by default).
- **What dkcp does.** It hashes the entries the volume lists. It cannot see that a second name was lost.
- **Test.** `integrity`: `TestNamesThatDifferOnlyInCaseAreOneEntryOnSomeVolumes`, confirmed on APFS: the second
  write went into the first file, and the digest is that of one entry.
- **Proposed spec change.** With the sentence on Unicode normalization that I6 proposes: names inside a hashed
  directory SHOULD be unique when compared without case, and a validator on a volume that keeps case SHOULD warn
  when they are not.

---

## The address guard (T7)

### L5. A name that resolves to a public and a private address. Adds to T7 and N2

- **Evidence.** `SPEC.md:4011-4014`: a parser "MUST NOT resolve URLs that target private address ranges", checked
  "after DNS resolution". A name may have several addresses, and the text does not say what a URL "targets" when
  one of them is public and another private.
- **What dkcp does.** The check is made on each address when a connection is made to it (N2). A refused address
  gets no connection and no packet, and the dialer goes on to the next address of the name. The fetch succeeds when
  an address that passes answers. It fails with the reason code of a refused address only when no address passes.
- **The rule it rests on.** The harm is a connection to a private address, and no such connection is made. Refusing
  the name as a whole would need the full answer before connecting, which is the check before the connection that
  N2 shows to be the weaker one, and a name with one stale private record would be unreachable.
- **Test.** `federation/netguard`: `TestNameWithAnAllowedAndARefusedAddress` (confirmed): a name with the addresses
  `127.0.0.1` and `::1`, a listener on each, and only one allowed. The refused address is checked, receives no
  connection, and the fetch goes through the other.
- **Proposed spec change.** Replace "MUST NOT resolve URLs that target" with: "A fetcher MUST NOT open a connection
  to an address in a refused range. The check is made on every address a connection is attempted to, for every
  redirect. When a name resolves to several addresses, a fetcher MAY use one that passes."

### L6. Ports, and what a failed TLS handshake is. Adds to T7 and N5

- **Evidence.** `SPEC.md:4010-4018` requires HTTPS and an address check. It says nothing about the port of a URL,
  and nothing about what a fetcher reports, or does next, when the TLS handshake fails.
- **What dkcp does.** Any port is allowed: the guard is about the address. Every failure of the handshake that is
  not a timeout or a cancellation has the code `tls_failed`: a certificate from an unknown authority, a certificate
  for another name, an expired certificate, a server without TLS 1.3, a server that does not speak TLS, a
  connection that ends during the handshake. A handshake that runs out of time is `fetch_timeout`. Nothing is
  retried with weaker settings.
- **The defect this was.** A server that answers with a TLS 1.2 ServerHello was reported as `fetch_failed`: the
  code recognised a failed handshake by the types of some errors, and `crypto/tls` returns a plain error for this
  one.
- **Test.** `federation/netguard`: `TestEveryHandshakeFailureHasTheTLSCode`,
  `TestHandshakeThatRunsOutOfTimeIsNotATLSFailure`.
- **Proposed spec change.** Two sentences in §14.3. (1) Whether a URL may name a port other than 443; if any port
  is allowed, say so, because a fetcher that follows manifests can otherwise be used to probe the ports of public
  hosts. (2) "A failed TLS handshake is a failed fetch. A fetcher MUST NOT retry it with a lower protocol version
  or without certificate verification."

---

## Validity windows and staleness (Q7)

### L7. A `validated` date in the future is never stale. Adds to M6

- **Evidence.** `SPEC.md:4181`: stale when `(today − validated_date) > max_age_days`. For a `validated` after today
  the difference is negative, so the unit is fresh, and stays fresh until `max_age_days` after that date. A
  `validated` of `9999-12-31` is fresh for ever.
- **What dkcp does.** As the formula says: the age is negative and the unit is not stale. `AgeDays` returns the
  negative number so that a caller can see it.
  `validate` warns when the date is more than one day after the clock it is given (`validated_in_future`,
  `validate/rules_test.go`: the fixture format has no clock).
- **The rule it rests on.** The spec text decides until the spec says otherwise. Staleness is not changed.
- **Vectors.** `validated-in-the-future` (age −9, not stale) and `validated-at-the-end-of-the-calendar`, both marked
  `open`.
- **Proposed spec change.** Say what a `validated` after the evaluation date means. Proposed: a validator SHOULD
  warn, and a unit whose `validated` is more than one day after the evaluation date is stale, because a claim
  about the future does not prove freshness. The margin of one day is for an author east of UTC who validates
  early in the local day, while the evaluation date is a UTC day.

### L8. `max_age_days` of zero or less. Adds to M6

- **Evidence.** `SPEC.md:1076`: `max_age_days` is an "integer", "Days since `validated` after which the unit is
  stale". No range is given. With `SPEC.md:4181`, zero means stale from the day after validation, and a negative
  number means stale on the day of validation and always after.
- **What dkcp does.** As the formula says. `validate` warns `negative_value` for a negative `max_age_days`;
  staleness is computed all the same. The number is compared as a 64-bit integer, so a value that does not fit in
  32 bits is not narrowed.
- **Vectors.** `max-age-days-zero`, `max-age-days-negative` and
  `max-age-days-negative-validated-in-the-future` (a unit validated in the future is stale when `max_age_days` is
  more negative than its age), all marked `open`.
- **Proposed spec change.** "`max_age_days` MUST be an integer of zero or more. Zero means the unit is stale from
  the day after `validated`. A negative value is invalid; a unit with an invalid `max_age_days` and a `validated`
  is stale." The last clause is rule R3 and matches today's answer.

### L9. `as_of` is typed as a date in two places and as a date or datetime in a third. Confirms M3

- **Evidence.** `SPEC.md:4084` (the parameter table) and `SPEC.md:4440` (the heading) type `as_of` as "ISO 8601
  date". `SPEC.md:4780` requires a bridge to "reject an `as_of` that is not a valid ISO-8601 date/datetime".
- **What dkcp does.** `as_of` may be a date or an RFC 3339 datetime with an offset, the same two forms as a bound
  (M3, M4). A date covers the whole UTC day.
- **Proposed spec change.** Type `as_of` as "date or datetime" in both tables, with the forms M4 proposes.

### L10. A bound written as the empty string is not an absent bound. Adds to M5

- **Evidence.** `SPEC.md:3544-3545`: "If absent", the window is open at that end. `SPEC.md:3557` and
  `SPEC.md:4445-4446` test `valid_until IS NULL`. None says what `valid_until: ""` is: it is neither absent nor
  null, and not a date. The reference bridge at the tag tests the value for truth
  (`bridge/typescript/src/server.ts:163-164`, `if (t.valid_until && t.valid_until < asOf)`), which reads the empty
  string as an open end. That file was read to explain the difference, not run.
- **What dkcp does.** A bound that was written and cannot be read as a date is invalid, the empty string included,
  and the window is never active (R3, M5). `validate` reports it once, with `invalid_date`, and does not judge the
  window further. Only a field that is missing or written as null is an open end.
- **The defect this was.** `temporal.ParseWindow` took two strings and read `""` as "not written". `validate` passed
  the text of the two fields on, so a manifest with `valid_until: ""` got the right warning and then a wrong one,
  `temporal_expired`. A consumer that did the same would have found the window open. `ParseWindow` now takes the
  fields themselves, which carry whether they were written.
- **Tests and vectors.** `temporal`: `TestWrittenEmptyBoundIsNotAnOpenEnd`. `manifest`:
  `TestFieldWrittenAsEmptyTextIsSet`. `validate`: `TestWrittenEmptyWindowEndIsNeverActive`. Vectors
  `written-empty-valid-until` and `written-empty-valid-from` in `temporal-window.json`.
- **Proposed spec change.** In §4.22: "A bound is absent when the field is missing or null. Any other value that is
  not a date or a datetime, the empty string included, is invalid, and a unit with an invalid bound is not active."
