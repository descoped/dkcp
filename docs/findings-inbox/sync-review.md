# Review of the packages sync, yamledit, scaffold and drift

Reviewed: branch `cli/authoring` at `0fc2407`, against `SPEC.md` at tag `v0.34.0` and the decisions SY1 to SY12 and
CL15 to CL18 of the register. No reference implementation was run or read. `SPEC.md:n` is a line at the tag.

**All findings are fixed.** Section 6 says how, and by which test. Sections 1 to 5 describe the code as it was reviewed;
the line numbers are those of that commit.

- `<package>/review_test.go`: the tests, at least one for each of R1 to R14. They failed on the reviewed code.
- `<package>/review_model_test.go`: an independent model of each package, the comparison with it (`TestReviewModel`), a
  fuzz target (`FuzzReviewModel`), and the inputs for the planted defects that no test found (`TestReviewModelGaps`;
  not in `yamledit`). All pass.

During the review a minimal fix was tried for each of R1 to R14 through `go test -overlay`. Each made the tests of its finding pass. Two
did more: the fix of R4 also fixes R7, and the fix of R5 makes the model of `sync` fail until its constant
`rvSizeCounts` is set, because the model follows SY1 as it is written. With all fixes together every test of the four
packages and of `conformance` passes, except two existing expectations that pin the behaviour reported here:
`TestGolden/flow` (R5) and one row of `TestLineEndings` (R6).

## 1. Findings

| Id | Severity | Class | Package | Finding | Test |
|---|---|---|---|---|---|
| R1 | major | code | drift | With more than 1,000 diagnostics `dkcp check` says "clean", exit 0, over content that is not that of its hash | `TestReviewTruncatedPlanHidesAChange`, `TestReviewTruncatedPlanHidesAMissingFile`, `TestReviewTruncatedValidatorHidesAReference` |
| R2 | major | code | drift | With `--strict` the verdict depends on the limit of the list | `TestReviewStrictDependsOnTheLimit` |
| R3 | major | code | drift | A path that names no file by its letter case or spelling is only a warning | `TestReviewPathThatNamesNoFile` |
| R4 | major | code | drift | A file over the size limit is not read, and the check is clean and complete | `TestReviewFileOverTheLimit` |
| R5 | major | code, spec gap | sync | A declared size that is not that of the file shows a change, and sync and accept hide it | `TestReviewSizeShowsTheChange`, `TestReviewAcceptOfAnotherSize` |
| R6 | minor | code | yamledit, sync | A draft in flow style, or at the end of a file without a final line break, cannot be accepted | `TestReviewAcceptOfADraft`, `TestReviewDeleteTheLastTwoEntries` |
| R7 | minor | code | sync | A file over the limit is refused with "there is no content to confirm" | `TestReviewAcceptOfALargeFile` |
| R8 | minor | code | yamledit | The only entry of a flow collection with a trailing comma cannot be deleted | `TestReviewDeleteBeforeATrailingComma` |
| R9 | minor | code | yamledit | A value for a last `key:` and a new entry after it cannot be written in one call | `TestReviewValueAndEntryAtTheEnd` |
| R10 | minor | code | scaffold | A byte order mark hides the first heading | `TestReviewByteOrderMark` |
| R11 | minor | code | scaffold | A file over 1 MiB loses its heading when the cut falls inside a character | `TestReviewLargeFileCutInACharacter` |
| R12 | minor | code | scaffold | A heading without a letter or digit gives an intent such as "?" | `TestReviewHeadingWithoutAWord` |
| R13 | minor | code | scaffold | A directory called `knowledge.yaml` hides the documents beside it | `TestReviewDirectoryNamedAsTheManifest` |
| R14 | minor | code | scaffold | A nil context panics | `TestReviewNilContext` |
| R15 | minor | test gap | all | 13 of 65 planted defects pass every existing test | section 2 |
| R16 | minor | documentation | yamledit, sync | Three statements are not true, and two vectors have the wrong `basis` | below |

### R1. A full list of diagnostics hides drift (major, code)

- **Input.** 1,010 units with a measured estimate, then a unit whose content is not that of its `content_hash` and whose
  `x-dkcp-review` is `odd`. After `dkcp sync --write`, `dkcp check` prints
  `clean (0 errors, 0 warnings, 1000 infos)` and exits with 0. `dkcp validate --check-files --max-diagnostics 5000`
  reports `content_hash_mismatch` for the same file. This was run with the command, not only with the package.
- **Cause.** `drift.Check` calls `sync.NewPlan` (`drift/drift.go:115`) and `validate.Validate` (`drift/drift.go:228`)
  with the default limit of 1,000. `raise` makes a warning an error only afterwards, and the collector has then dropped
  it: over its limit it keeps an error, not a warning. `Complete` stays true.
- **Also hidden this way:** a missing file behind 1,000 warnings about paths, and a dangling reference behind 1,000
  warnings of the validator.
- **Fix.** Call both without a practical limit (`MaxDiagnostics: 1 << 30`; the size limit on the manifest bounds the
  number), and limit only the report. Treating `diagnostics_truncated` as incomplete would be the weaker choice.

### R2. The strict verdict depends on the limit (major, code)

- **Input.** Five units with a measured estimate and one with `x-dkcp-review: scaffold`. `Drifted(true)` is true with the
  default limit and false with `MaxDiagnostics: 4`. The same happens with the default limit and 1,000 notices.
- **Cause.** `Drifted` (`drift/drift.go:88`) reads the list that is left after truncation.
- **Fix.** Record in the checker that a warning was added, and let `Drifted` read that.

### R3. A path that names no file can be a warning (major, code)

- **Input.** `path: src/X.go` where the file is `src/x.go`, on a volume that ignores letter case; and
  `path: src/gone/../x.go`. The unit is not compared, and the check is clean.
- **Grounding.** CL15 and the help of `dkcp check` (`cmd/dkcp/internal/cli/check.go:21`): "a unit whose path names no
  file" is drift.
- **Correction.** The first version of this text said that the first input is `path_not_found` on a volume that tells
  letter case apart. That is wrong: `validate` compares the name with the directory listing and reports
  `path_case_mismatch` on every volume. Only a name in another Unicode form or a short name depends on the file system:
  `path_name_mismatch` where it is found, `path_not_found` where it is not.
- **Fix.** Add the codes for such paths to `raised` (`drift/drift.go:182`).

### R4. A file over the limit is reported as compared (major, code)

- **Input.** A unit without a hash whose file is larger than `MaxFileSize` (64 MiB by default). The result has the
  warning `sync_unit_skipped`, no drift, and `Complete` true.
- **Grounding.** The comment on `Complete` says it is false "when a limit or the context ended the check". Policy `all`
  would have added a hash, so the check would report `computed_field_absent` if it had read the file.
- **Fix.** Let `validate.Contents` say that content exists and is over a limit, and make the skipped unit an error, or
  the check incomplete. The deliberate exceptions of SY2 must stay warnings. The trial fix gives the error in
  `sync.NewPlan`; its effect on the exit code of `dkcp sync` was not examined.

### R5. A size that differs is evidence of a change (major, code and spec gap)

- **Input.** A unit without a hash, with `validated` and `hints.size_bytes: 999`, over a file of 2 bytes.
- **Result.** `dkcp sync --write` writes the true size and a hash and sets no marker. `dkcp check` is then clean, and
  `validated` keeps its date. `accept` also confirms such a unit when it has a marker.
- **Grounding.** SY1 sets no marker for a hash that is added because "nothing shows that the content changed". Here the
  size shows it. SY5 uses exactly this evidence for `sync_estimate_stale`.
- **Fix.** For a file without a declared hash, treat a valid declared size that differs as a change: sync sets the
  marker, and accept refuses with `size_bytes_mismatch`. A directory is left out, because the size of one has no
  definition in the specification (SY3).
- **The other side.** A size written by hand and never right would now set a marker once. `TestGolden/flow` has such a
  unit. This changes SY1, so the register has to say it.

### R6. Two deletes at the end of a collection overlap (minor, code)

- **Input.** `{..., discovery: {...}, x-dkcp-review: draft}`, or the same two fields as the last lines of a file without
  a final line break, with LF or CRLF. `accept` fails with `sync_not_editable`, caused by `overlapping_edits`. In
  `yamledit`: `a: 1\nb: 2\nc: 3` with `b` and `c` deleted.
- **Cause.** Each delete at the end also takes the separator before it, which the delete of the neighbour takes too
  (`yamledit/apply.go:129`).
- **Effect.** Nothing wrong is written, but the person cannot accept the draft without editing the file.
- **Fix.** Merge overlapping splices that only delete, and take the separator before the merged span.

### R7. The refusal of a large file is wrong (minor, code)

- **Input.** `accept` of a unit without a hash whose file is over `MaxFileSize`: `accept_content_missing`, "there is no
  content to confirm". The file is there.
- **Fix.** As R4: content that exists and was not read is refused as not read.

### R8. A trailing comma after the only entry (minor, code)

- **Input.** `a: {b: 1,}` with `a.b` deleted, and `a: [b, ]` with `a[0]` deleted: `edit_verification_failed`. The plan
  leaves `{,}`, and the check after the edit catches it.
- **Fix.** In `deleteFlowEntry` (`yamledit/edit.go:962`), take the comma too when the only entry goes.

### R9. An absent value at the end of a file (minor, code)

- **Input.** `a: 1\nb:` with `Set(c, "z")` and `Set(b, "x")`, in that order; `m:\n  b:` in either order.
  `edit_verification_failed`.
- **Cause.** Both are written at the same offset, and the new line comes before the value.
- **Fix.** Sort the value of an absent node before every insertion at the same offset.

### R10 to R14. Scaffold (minor, code)

- **R10.** `\ufeff# Billing\n\n## Install\n` gives "What does Install cover?". Fix: drop a leading byte order mark before
  the text is read.
- **R11.** `scaffold/text.go:56` refuses text that is not UTF-8, and the read stops at 1 MiB (`scaffold/build.go:22`),
  possibly inside a character. The intent then names the path. Fix: drop at most three bytes from a text that was cut.
- **R12.** `# ...`, `# ?`, `# :` and `# How to ...` give "What does  cover?", "?" and "How do I ?". CL17 has a rule for a
  file without a usable heading. Fix: a heading needs a letter or a digit.
- **R13.** `docs/knowledge.yaml/b.md` makes the scan leave out `docs/a.md` as described by another manifest
  (`scaffold/scan.go:176`). `SPEC.md` 1.3 is about files. Fix: `!e.IsDir()`.
- **R14.** `Scan` and `Build` panic on a nil context. `sync`, `drift` and `validate` take one as `context.Background()`.

### R16. Statements that are not true (minor, documentation)

- `docs/findings-inbox/yamledit.md`, section 4, says that `edit_verification_failed` "has no known trigger in the current
  code". R8 and R9 are two.
- The same section names two cases of `overlapping_edits` that a caller could meet. The last two entries of a flow
  collection are a third, and `accept` meets it (R6).
- SY1 in `sync.md`: "nothing shows that the content changed" (R5).
- `conformance/proposed/vectors/sync/sync.json` uses `basis: spec` when "the specification states the outcome":
  - `hash-not-added`: `SPEC.md:3507` says that `kcp sign` "computes or refreshes" the hash "for declared units". That
    can also mean that it adds one. SY2 itself calls the point open, and the expected estimate is the formula of SY4.
  - `estimate-with-no-method-is-refreshed`: `SPEC.md:2580` gives the default method. SY5 begins with "Nothing says who
    may overwrite a `token_estimate`".
  - Both should be `proposal`.

## 2. Planted defects

65 defects were planted one at a time: 20 in the plan of `sync`, 9 in `accept`, 12 in `drift`, 12 in `scaffold` and 12
in `yamledit`. Each ran against the tests that existed before this review, in its package and in the packages that use
it. **52 were caught and 13 were missed.**

| Missed defect | Now caught by |
|---|---|
| sync: a marker with the value `null` counts as an unknown marker | `TestReviewModel` |
| sync: the plan shares the bytes of the caller | `TestReviewModelGaps` |
| sync: the length of the list of units is not compared with the model | nothing; see below |
| drift: `sync_not_editable` is not raised to an error | `TestReviewModelGaps` |
| drift: `sync_review_marker_unknown` is not raised | `TestReviewModelGaps` |
| drift: `dangling_relationship` is not raised | `TestReviewModelGaps` |
| drift: `dangling_reference` is not raised | `TestReviewModelGaps` |
| drift: a unit is stale one day too late | `TestReviewModel` |
| drift: a `validated` that is no date is not stale | `TestReviewModelGaps` |
| drift: the name of a manifest in a subdirectory is not passed to the scan | `TestReviewModelGaps` |
| scaffold: a unit can get an empty id | `TestReviewModel` |
| scaffold: the files that were left out are not sorted | `TestReviewModelGaps` |
| yamledit: the check after the edit does not compare anchors | nothing; see below |

The two that are still missed are second lines of defence. No input was found that reaches them: the reader reports an
entry it leaves out as an error first, and an edit of an anchored node is refused when it is planned.

## 3. Checked and found sound

- **A second sync changes nothing.** 2,500 generated manifests and 60 seconds of fuzzing.
- **An edit changes the intended bytes only.** 3,000 generated files, and 6,000 in one run: comments, flow and block
  style, quoted keys, CRLF and a missing final line break stay. A byte order mark, several documents, and an edit
  through an alias or an anchor are refused with a code. `yamledit` never returned bytes with another structure than
  was asked for; R6, R8 and R9 are refusals.
- **A hash that did not match is never refreshed without a trace.** The unit gets the marker, has one, or keeps the
  mismatch. `sync` never writes `validated` and never removes a marker. R5 is about units without a hash.
- **`accept`** refuses a mismatch, a hash that cannot be verified, an unknown id and a repeated id, and writes nothing
  when one unit is refused. It removes a `discovery` block only with exactly the values of a draft.
- **`check` and `sync` agree**, apart from R1 to R4, over 800 generated trees.
- **`scaffold`.** Hostile file names, titles and link targets gave a valid manifest without warnings in 1,200 of 1,200
  results. Every path stays in the directory, ids are unique, `depends_on` has no cycle, and the same tree gives the
  same bytes.
- **The vectors.** All 29 were read against SY1 to SY10. The digests of 15 changes were computed again with Python's
  `hashlib` and are right. The changes of eight vectors were derived by hand and agree. The file has no `_open` flag;
  `basis` has that role (R16).
- **Citations.** Every `SPEC.md:n` in the four packages, in `sync.md`, in section 20 and in CL15 to CL18 points to the
  line it is used for, and the quotations are exact.

| Fuzz target, 60 seconds, 4 workers | Executions | Result |
|---|---|---|
| `yamledit` | 109,387 | no difference |
| `sync` | 74,820 | no difference |
| `drift` | 18,859 | no difference |
| `scaffold` | 17,279 | no difference |

During the review the model of `sync` left out one refusal by name, the overlap of R6. It leaves out none now.

## 4. A limit of the design, not a defect

`accept` confirms the content that is on disk when it runs. If a person reads version 2, and the file then changes and is
synced again, the marker is `changed` before and after, and `accept` confirms version 3. The interface has no way to say
which digest was read. An optional digest closes this: `dkcp accept --hash` (SY13, section 6).

## 5. Not checked

- Other platforms than macOS on a volume that ignores letter case.
- Files that change while a sync, a check or an acceptance reads them, apart from reading the code.
- The commands themselves, apart from reading `check`, `accept`, `sync` and their write step, and the runs of R1 and R5.
- Signature verification inside `drift`; only that its result is passed on.
- The numbers in section 5 of `yamledit.md`: the full run and the benchmarks were not repeated.
- Memory and time at the limits of 10,000 entries and 1 GiB.

## 6. How each finding was fixed

| Id | Fix | Test |
|---|---|---|
| R1 | `sync.NewPlan` and `drift.Check` collect everything (up to 262,144 diagnostics, and a check that meets that number is not complete). The counts, the verdict and `Complete` come from that; only then `diag.Collector.Shortened` cuts the list, infos first and errors last, with `diagnostics_truncated` | `TestReviewTruncatedPlanHidesAChange`, `TestReviewTruncatedPlanHidesAMissingFile`, `TestReviewTruncatedValidatorHidesAReference`, `TestReviewLimitOnlyShortensTheList`, `TestCollectorShortened` |
| R2 | `Report.Counts` holds the numbers of all findings, and `Drifted` reads those. The command has the verdict `warnings` when there is no drift and a warning, so `clean` means that neither was found | `TestReviewStrictDependsOnTheLimit`, `TestReviewLimitOnlyShortensTheList`, `TestCheckOutput` |
| R3 | `path_case_mismatch`, `path_name_mismatch`, `path_ambiguous` and `path_not_portable` are drift. `path_unreadable` is not: such a file was not read (R4). The test names the code, which comes from the directory listing and so is the same on both kinds of volume | `TestReviewPathThatNamesNoFile`, `TestExitCodeRule` |
| R4 | `validate.UnitContent.Unread` marks content that is there and was not read, for a limit of the run, a limit of one unit, the end of the context or an error of the file system. `file_checks_skipped` counts it, `sync.Plan.Complete` and `drift.Report.Complete` are false, and the diagnostics about the unit are infos. A signature in an unknown algorithm also makes the check incomplete. `sync` and `check` follow one rule for exit codes (section 19 of the register) | `TestReviewFileOverTheLimit`, `TestReviewPlanComplete`, `TestContentsLimits`, `TestContentsUnreadable`, `TestSignature`, `TestExitCodeRule` |
| R5 | For a file without a hash, a declared size that differs sets the marker, and `accept` refuses the unit with `size_bytes_mismatch`. SY1 says so, and says what stays invisible | `TestReviewSizeShowsTheChange`, `TestReviewAcceptOfAnotherSize`, `TestReviewModel`, `TestGolden/flow`, the vector `size-that-differs-sets-the-marker` |
| R6 | `yamledit` joins the deletes of neighbours at the end of a flow collection, or of a file without a final line break, into one. A comment between them, and a block scalar above, are refused with a code | `TestReviewAcceptOfADraft`, `TestReviewDeleteTheLastTwoEntries`, `TestFlowDeletesAtTheEnd`, `TestLineEndings` |
| R7 | `accept` refuses content that was not read with `file_checks_skipped`, exit code 2, and with exit code 1 when another unit is refused for a reason of its own | `TestReviewAcceptOfALargeFile`, `TestExitCodeRule` |
| R8 | The only entry of a flow collection goes with the comma after it. A comment between the two is refused | `TestReviewDeleteBeforeATrailingComma`, `TestFlowDeletesAtTheEnd` |
| R9 | The value of a key that had none is placed before every insertion at the same offset | `TestReviewValueAndEntryAtTheEnd` |
| R10 | A leading byte order mark is dropped before the text is read | `TestReviewByteOrderMark` |
| R11 | A text that was cut loses the start of a character at its end | `TestReviewLargeFileCutInACharacter` |
| R12 | A heading needs a letter or a digit, and so does what follows "How to" | `TestReviewHeadingWithoutAWord` |
| R13 | Only a file is a nested manifest | `TestReviewDirectoryNamedAsTheManifest` |
| R14 | `Scan` and `Build` take a nil context as `context.Background()` | `TestReviewNilContext` |
| R15 | The tests of section 2, and one for the empty id by name. The two second lines of defence have a comment that says so | `TestReviewModelGaps`, `TestReviewModel` |
| R16 | The statements in `yamledit.md` and SY1 are corrected, and the two vectors have `basis: proposal` | `TestConformanceProposedSync` |
| Section 4 | `dkcp accept --hash`, SY13 | `TestAcceptDigest`, `TestAcceptHash`, `TestReviewMarkerNamesTheDigest` |

Two existing expectations changed. `TestGolden/flow` has a unit without a hash that declares 1 byte over a file of 3, so
it gets the marker (R5). The row of `TestLineEndings` that expected `overlapping_edits` for the last two lines of a file
expects the edit (R6).

**A file over 64 MiB needed a way out.** With R4 a project with one such file can get neither "in sync" nor a written
sync. `--max-file-bytes` raises the limit in every command that reads content, so that a hash one command writes verifies
in the next (`TestMaxFileBytes`).

**Checked again after the fixes.** The 65 defects of section 2 and 39 new ones in the changed code were planted: 102 of
104 are caught. The two that are not are the second lines of defence. Four of the new ones were missed at first; each
has a case now. Each fuzz target ran for 60 seconds with 4 workers and found no difference: `yamledit` 102,058
executions, `sync` 75,678, `drift` 24,385, `scaffold` 18,282. For 17,998 generated files, several deletes in one call gave
the same bytes as the deletes one after the other.

**Seen on the way, fixed afterwards.**

- `dkcp validate --strict` counts the warnings of the list after it was cut, so with more than `--max-diagnostics`
  findings its counts, and with `--strict` its verdict, can depend on the limit, as in R2. Its help says that the verdict
  does not. An error is never lost. Fixed: the counts and the verdict come from everything found, and then the list is
  cut.
- The limits on one directory unit, 10,000 entries and 1 GiB together, have no flag of their own. `--max-file-bytes`
  raises the second when it is higher; a directory over the first could not be synced. Fixed: `--max-unit-entries`.
