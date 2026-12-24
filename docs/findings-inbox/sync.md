# Findings from `sync`, the computed fields of a manifest

From writing `sync`, the package that refreshes the fields of a manifest that follow from the files it describes. To
be merged into [`docs/spec-findings.md`](../spec-findings.md), where they are section 20. `SPEC.md:n` is a line in the
spec at tag `v0.34.0`. Each entry gives the evidence, what dkcp does, the rule it rests on (R1 to R6 in the register),
the proposed spec change and the vector that pins it.

The vectors are in [`conformance/proposed/vectors/sync/sync.json`](../../conformance/proposed/vectors/sync/sync.json)
(30 vectors, run by `TestConformanceProposedSync`) and in
[`authored.json`](../../conformance/proposed/vectors/sync/authored.json) (10 vectors for SY14 and SY15, run by
`TestConformanceProposedAuthored`). The tests are in `sync/*_test.go`.

Every entry is **confirmed** in the sense of the register: a test here reproduces it. SY11 to SY15 come from the
commands `accept`, `sync`, `summarize` and `tune`; SY11 to SY13 have no vector.

---

## Acceptance: the 27 hashes of the specification's own manifest

`knowledge.yaml` of the specification repository at `v0.34.0` declares 53 units, 27 of them with a `content_hash`. Over
the tree of that tag, taken with `git archive`, `sync` reproduces **27 of 27**; a second computation with Python's
`hashlib` gives the same. Under policy `all` the other 26 units get a hash. One unit path is a symbolic link
(`bridge/typescript/src/parser.ts`, to a file inside the tree); it is followed and reported as `path_symlink` (F4), and
it declares no hash. `TestUpstreamHashesAreReproduced` runs this and skips, with the reason, where the repository is
absent.

All 27 are files. The one upstream manifest with a hash on a directory,
`experiments/rfc-0018-render/fixtures/legit-hashed-dir.yaml`, holds the text `PLACEHOLDER_DIR_HASH`. So no published
value confirms the directory half of the digest rule (`SPEC.md:3490`); the vectors of T4 do.

---

## What the spec says about computed fields

- `SPEC.md:3507`: "The `kcp sign` command computes or refreshes `content_hash` for declared units before signing".
- `SPEC.md:2716`: "`total_token_estimate` SHOULD be recomputed by tooling when unit estimates change. Publishers
  SHOULD NOT maintain it by hand; a stale value is worse than an absent value."
- `SPEC.md:208`: `updated` is the date "when this manifest was last modified".
- `SPEC.md:2579-2581`, `:2710-2711`: one line for each of the hints.

Everything below is a case these sentences leave open.

---

### SY1. A refreshed hash hides that the content changed. New, relates to A4 and T4

- **Evidence.** `SPEC.md:3507` has a tool refresh the hash of a declared unit. `:1639`: `validated` is the day "a human
  last confirmed the content was accurate". `intent`, `triggers` and `scope` describe the content that was confirmed.
- **Why it matters.** Before the refresh, a mismatch says that the content is not the content the author described.
  After it, the hash verifies, `validated` still shows the old day, and nothing tells a reader or the author that the
  two belong to different content. A signature over the result then vouches for content nobody has looked at. A tool
  that sets `validated` to today makes it worse: the field then says that a person did.
- **dkcp.** A refresh of a declared hash that did not match sets the extension field `x-dkcp-review: changed` on the
  unit (extension fields: `SPEC.md:3931`). `validated` is never written. `scaffold` and `draft` say already that no
  person has confirmed the unit, so they stay. With a value dkcp does not know, the unit is left as it is, the hash that does not
  match included, and that is reported (`sync_review_marker_unknown`): the mismatch is then the only sign of the
  change. The marker is never removed by `sync`, also when the hash matches again.
- **Without a hash the size is the evidence.** A file without a declared hash whose declared `size_bytes` is not its size
  is not the content the manifest describes. `sync` sets the marker when it corrects the size, under both policies, and
  `accept` refuses the unit (`size_bytes_mismatch`). A size that somebody guessed sets the marker once, which costs one
  reading. A directory is left out, because its size has no definition in the specification (SY3).
- **What stays invisible.** A change that keeps the size, in a file without a hash; every change of a directory without a
  hash; and every change of a unit that declares neither. A hash that is added there sets no marker, because nothing in
  the manifest says that the content changed. Policy `all` closes this from the first run on.
- **Rule.** R3: the state that grants less trust is the one that is written down.
- **Proposed spec change.** A field for "not confirmed since the content changed", and "A tool that refreshes a
  `content_hash` that did not match MUST NOT change `validated`, and MUST record that the content changed."
- **Vectors.** `hash-refreshed-all`, `hash-refreshed-existing`, `marker-draft-stays`, `marker-scaffold-stays`,
  `marker-unknown-keeps-the-mismatch`, `marker-is-never-cleared`, `size-that-differs-sets-the-marker`. Tests:
  `TestReviewMarker`, `TestValidatedIsNeverWritten`, `TestReviewSizeShowsTheChange`, `TestReviewAcceptOfAnotherSize`.

### SY2. Which units a tool gives a hash. Adds to T4 and F2

- **Evidence.** `SPEC.md:3507` speaks of "declared units" only. RFC-0019 §3.1 expects that unsigned manifests are not
  hashed, and §3.2 says that a directory with "build output, VCS metadata" "is not a suitable hash target". The spec
  kept neither sentence.
- **dkcp.** Two policies. `all`, the default, gives every unit it can read a hash, because drift can be found only
  where a hash is declared. `existing` is what `SPEC.md:3507` describes. A refresh keeps the declared algorithm; a new
  hash is SHA-256. A declared value in upper-case hex that matches is not rewritten. No hash is **added** in three
  cases, and the unit is reported:
  - the content includes the manifest or its signature file: the hash would have to cover itself (T4). The size of
    such a directory has the same problem, so no field is written;
  - a directory with `.git`, `.hg` or `.svn` at its top level: hash and size change with every commit. A hash the
    author declared there is refreshed, with the validator's warning `hash_covers_vcs_metadata`;
  - a directory whose path has no trailing slash and no declared hash. The validator warns of it
    (`path_is_directory`) and accepts it once a hash is declared (F2), so a hash written by a tool would silence a
    warning about a possible mistake.
- **Rule.** The spec text for `existing`; R3 for what is not added.
- **Proposed spec change.** Move the sentence of RFC-0019 §3.2 to §4.21, and "A tool MAY add `content_hash` to units
  that declare none."
- **Vectors.** `hash-added`, `hash-not-added`, `hash-refreshed-keeps-algorithm`, `directory-of-the-manifest`,
  `directory-with-vcs-metadata`, `directory-not-declared-as-one`.

### SY3. The size of a directory. Adds to F8

- **Evidence.** `SPEC.md:2581`: "Raw file size in bytes". A unit may name a directory (`:3478`, `:3490`).
- **dkcp.** The sum of the sizes of the regular files that the directory digest covers: recursive, no links, no
  exclusions. The hash and the size then describe the same bytes and come from one read. What a file system reports as
  the size of a directory entry differs between platforms and is not used. Writing nothing would leave a large
  directory free under a budget (Q4). The validator compares the size of a file only (F8), so the value causes no
  diagnostic.
- **Rule.** R6; determinism.
- **Proposed spec change.** "For a directory, `size_bytes` is the sum of the sizes of the files §4.21.1 lists."
- **Vector.** `size-of-a-directory`. Test: `TestSizeBytes`.

### SY4. The estimate has no formula. New, relates to Q4

- **Evidence.** `SPEC.md:2579-2580`: "Approximate token count", "`estimated` (rough heuristic)". RFC-0017 defines the
  `token_estimate` of a usage event as "chars / 4", and for `inject` events as `max(1, contextLength / 4)`, which is
  rounded down. Two tools therefore write two numbers for one file, and each overwrites the other's.
- **dkcp.** `ceil(bytes / 4)`. The size in bytes exists for every file, text or not, and needs no decoding. For text
  outside ASCII it is higher than the count of characters gives, which is the safe side under a budget. An empty file is
  0. For a binary file the number is as meaningless as any other formula's; the spec does not say that such a unit has
  an estimate.
- **Rule.** R3: an estimate used against a budget errs high.
- **Proposed spec change.** Name one formula for `estimated`: `ceil(size_bytes / 4)`.
- **Vectors.** `estimate-counts-bytes`, `estimate-of-an-empty-file`.

### SY5. Who may replace an estimate. New

- **Evidence.** `SPEC.md:2580`: the method is `measured` or `estimated`, "Default: `estimated`". Nothing says whether a
  tool may replace a value. RFC-0006, open question 1, notes that an estimate "will drift as content changes".
- **dkcp.** An estimate with the method `estimated`, or with none, is computed again, and the method is written with
  it. By the default this is right, and it can surprise an author who counted and did not write `measured`: the change
  is in the plan with its old value. An estimate with any other method, or with a method that cannot be read, is never
  replaced. It is reported: `sync_estimate_kept` (info), or `sync_estimate_stale` (warning) when the declared hash or
  size disagrees with the content or the unit carries `x-dkcp-review: changed`. The marker is what keeps the warning
  alive after the run that refreshed the hash or the size (SY1).
- **Rule.** The spec's default; R3.
- **Proposed spec change.** "A tool MUST NOT replace a `measured` estimate with an estimated one, and SHOULD report it
  when the content changed."
- **Vectors.** `estimate-with-no-method-is-refreshed`, `estimate-measured-is-kept`,
  `estimate-measured-of-changed-content`. Tests: `TestTokenEstimate`, `TestStaleEstimateStaysReported`.

### SY6. The total when some units have no estimate. New, relates to Q4

- **Evidence.** `SPEC.md:2710`: "Advisory sum of all unit `token_estimate` values." `:2716`: "a stale value is worse
  than an absent value".
- **dkcp.** The sum of the values the units have after the run, measured ones and those of units that were skipped
  included. A unit without a value, or with a negative one, adds nothing, and `sync_total_incomplete` (info) says how
  many. When no unit has a value, or the sum does not fit in 64 bits, the field is neither added nor changed
  (`sync_total_not_computed`, warning): 0 would say that the manifest costs nothing. Removing a stale total would follow
  `:2716` more closely, and `sync` removes nothing; the warning asks for it.
- **Rule.** The spec's definition; R3 for the empty case.
- **Proposed spec change.** "A unit without an estimate adds nothing. A tool omits the total when no unit has one."
- **Vectors.** `total-without-an-estimate`, `total-with-no-estimates`. Test: `TestRootSums`.

### SY7. What `unit_count` counts. New

- **Evidence.** `SPEC.md:2711`: "Total number of units declared in this manifest." For a repeated id the first unit
  wins (§7). A `composition` block (`:1235`) adds, replaces and removes units.
- **dkcp.** The entries of `units` in this file, without a later entry that repeats an id: such an entry is not a unit
  for any consumer. Its own computed fields are kept true all the same, because it is there and names a file. With a
  `composition` block only the manifest's own units are synced and counted. The files of an included unit are described
  by the manifest it comes from, an include can be remote, and an override that carries a `content_hash` replaces a
  value of another manifest. `sync_composition_not_synced` (info) says so on every run.
- **Rule.** R1 for the repeated id; the words "in this manifest" for composition.
- **Proposed spec change.** "The number of entries in `units` of this file, before composition, without repeated ids."
- **Vectors.** `count-of-a-repeated-id`, `composition-counts-own-units`, `composition-without-own-units`.

### SY8. When `updated` changes, and in which time zone. New, relates to Q7

- **Evidence.** `SPEC.md:208` and `:1664`: the date the manifest "was last modified", `YYYY-MM-DD`.
- **dkcp.** The UTC date of the clock, as for every date in dkcp (Q7), and only when the run changed another field. A
  run with nothing to change returns the bytes it was given: a daily run in CI must not break a signature. The field
  is added when it is absent. A date in the future is replaced like any other.
- **Rule.** Q7; idempotence.
- **Proposed spec change.** "In UTC. A tool that changes the manifest sets it; a tool that changes nothing else MUST
  NOT."
- **Vectors.** `in-sync`, `updated-is-the-utc-date`. Test: `TestUpdated`.

### SY9. A declared hash that cannot be computed again. Adds to F1 and F6

- **Evidence.** `SPEC.md:3507` says "computes or refreshes" and names no failure. `:3943` forbids reading outside the
  root.
- **dkcp.** The unit keeps every value it has and gets `sync_unit_skipped` (warning), beside the diagnostic of the file
  system rules that names the cause (F1 to F6, F11). It gets no marker: nobody knows whether the content changed. It is
  all or nothing for a unit, also when only its size is in doubt or when one field cannot be edited exactly
  (`sync_not_editable`: YAML aliases and anchors, Y3). The other units are synced. Content that is there and was not read
  (a limit of the run or of one file, an ended context, an error of the file system) has the same outcome for the unit,
  and the run is then not complete: `file_checks_skipped` counts such units, and neither `sync` nor `check` says that the
  manifest is in sync (CL15). A manifest with an error of the reading or the static rules is not synced at all
  (`sync_manifest_invalid`); a unit with a URL, an absolute path or a path out of the directory is such an error, so
  "remote unit" is not a case of its own.
- **Rule.** R3; project rule 4 (fail closed).
- **Proposed spec change.** "A tool that cannot compute the digest MUST leave the declared value and report the unit."
- **Vectors.** `missing-file-keeps-its-values`, `link-out-of-the-directory`, `url-as-a-path`. Tests:
  `TestRefusedUnits`, `TestLimits`, `TestCancelled`, `TestNotEditable`.

### SY10. A refresh in a checkout with converted line endings. Adds to T2

- **Evidence.** T2: version control may write CRLF for LF. `integrity` gives the hint `crlf_suspected`.
- **Why it matters.** The validator reports a mismatch in such a checkout. A tool that refreshes "repairs" it: every
  hash of a text file becomes one that matches nowhere else, and SY1 marks every unit as changed.
- **dkcp.** The digest is that of the bytes on disk (R6); the original cannot be told from the copy. Every hash written
  over a text file with CRLF line endings is reported as `sync_content_crlf` (warning), a new hash as well as a
  refreshed one. A hash that matches is not reported.
- **Proposed spec change.** As T2.
- **Vector.** `content-with-crlf`. Test: `TestCRLFContent`.

### SY11. What `validated` confirms, and who may write it. Adds to SY1

- **Evidence.** `validated` is the day "a human last confirmed the content was accurate" (`SPEC.md:1639`). The content is
  not named, and neither is the act that lets a tool write the date.
- **Why it matters.** `validated` and `content_hash` stand side by side and may be about different bytes: the person read
  one version, and the hash is that of another. A tool that writes the date with every change makes it worthless.
- **dkcp.** `dkcp accept` (`sync.NewAcceptance`) is the one place that writes `validated` and removes the marker. A person
  names the units, or gives `--all` for those with a marker, and the command lists them. It refuses the whole run when
  the content of one is not that of its declared hash, when the hash cannot be verified, or when there is no content.
  It does not refresh the hash: a sync does, and the person then reads what is there. The `discovery` block that a draft
  is written with goes too, when it still has exactly the values of the tool.
- **Rule.** R3, as SY1.
- **Proposed spec change.** "A tool MUST NOT write `validated` except on the instruction of a person, and MUST NOT write
  it on a unit whose content does not match its `content_hash`."
- **Tests.** `TestAcceptUnit`, `TestAcceptRefusals`, `TestCorpusAcceptChangesOnlyTheNamedUnit`.

### SY13. Nothing says which version of the content a person confirmed. Adds to SY11

- **Evidence.** `SPEC.md:1639` again: a human "confirmed the content was accurate". The fields hold a day and, beside it,
  the hash of the content that is there when the date is written.
- **Why it matters.** A person reads version 2. The file changes to version 3 and a job runs `sync`, so the hash is true and
  the marker says `changed`, as before. An acceptance now confirms version 3, which nobody read, and no check can see it.
- **dkcp.** `dkcp accept --hash <algorithm:hex>` (`sync.AcceptOptions.Digest`) takes the digest of what was read, for one
  unit, and refuses other content (`accept_digest_mismatch`). `dkcp sync` prints the digest of each unit it marks, and
  `dkcp check` names it in the message about each unit with a marker. Without the flag the gap stays, and the help says so.
- **Rule.** R3.
- **Proposed spec change.** "A tool that records a confirmation SHOULD bind it to the digest of the content the person
  was shown."
- **Tests.** `TestAcceptDigest`, `TestAcceptHash`, `TestReviewMarkerNamesTheDigest`.

### SY14. Nothing says that a summary has the limits of its document. Relates to Q5

- **Evidence.** `SPEC.md:2585-2587` defines `summary_available`, `summary_unit` and `summary_of` between two units, and
  `:4150` returns the summary in place of the original. `:2659-2661` has the only checks: each side names the other.
- **Why it matters.** The two units declare `access`, `sensitivity`, `authority` and `indexing` each for itself. A summary
  that a tool adds without them is a public digest of a restricted document.
- **dkcp.** `dkcp summarize` (`sync.NewSummaries`) copies every field of the original to the summary unit, but for those
  that identify or describe the document or grant something. A field it does not know is copied too, and so is `authority_level`:
  it is "a unit-level ceiling" (`:3588`), so a task that reads the summary has the ceiling of the document. When the limits of
  the original change later, the summary is not refreshed until the two agree (`summary_limits_differ`). `discovery` is
  not copied, because the summary has the block of a draft and none after a person accepts it. So a document with
  `verification_status: deprecated` (`:3288-3289`), its own or from the root, has no summary (`summary_not_supported`).
  `dkcp validate` does not compare the two units: no rule of the spec asks for it.
- **Rule.** R3.
- **Proposed spec change.** "A unit with `summary_of` MUST NOT be less restricted than the unit it names." A validator
  warns when it is.
- **Tests.** `vectors/sync/authored.json`, `TestNewSummary`, `TestSummaryLeavesAUnit`,
  `TestSummarizeWithdrawnDocument`.

### SY15. Nothing says how a unit is declared when a tool wrote one of its fields. Relates to SY11

- **Evidence.** `SPEC.md:3223` and `:3262-3266` define `discovery` for a unit as a whole. `:3290` reads a unit without the
  block as `verified`. No sentence is about a unit whose fields have different origins.
- **Why it matters.** A tool that changes the search terms of a confirmed unit and leaves the rest of the unit alone lets
  the old confirmation cover the new terms.
- **dkcp.** `dkcp tune` (`sync.NewTuning`) changes `triggers` and `not_for` only. The whole unit gets the `discovery` block
  of a draft and the marker `x-dkcp-review: draft`, also when a person had accepted it, and the output says so. `validated`
  stays, as for every draft: it is about the content, which did not change.
  The content of a summary is a text that a tool wrote. `dkcp summarize` (`sync.NewSummaries`) gives its unit the same
  two marks each time the text changes, also when a person had accepted the old text or had declared the unit before
  there was a file. Text with the hash that an unmarked unit declares is text that a person accepted, and nothing
  changes. When somebody else wrote the discovery block or the marker, the document is not sent and the summary stays
  (`draft_discovery_kept`, `sync_review_marker_unknown`). `validated` stays here too, although the content changed: only a
  person writes it (SY1).
- **Rule.** R3.
- **Proposed spec change.** "`discovery` describes the least certain field of the unit. A tool that changes a field of a
  unit MUST NOT leave a `discovery` that claims more than the tool can."
- **Tests.** `vectors/sync/authored.json`, `TestTuningWritesTwoFields`, `TestTuneSaysThatAUnitIsADraftAgain`,
  `TestRefreshedSummary`, `TestSummaryThatWasAcceptedStays`, `TestSummaryThatCannotBeDescribedIsLeft`,
  `TestSummarizeSendsNothingItCannotDescribe`.

### SY12. A tool's change makes the signature file false. Relates to CL8

- **Evidence.** The envelope covers the raw bytes of the manifest (§16.2a). Any change of a computed field breaks it, and
  no sentence tells the tool that made the change to say so.
- **Why it matters.** A reader cannot tell a forgotten signature from a changed manifest.
- **dkcp.** `dkcp sync` and `dkcp accept` warn with `signature_stale` when there is a signature file, and leave it: the key
  is not theirs. `dkcp check` compares the file with the manifest and calls a stale one drift.
- **Proposed spec change.** "A tool that changes a signed manifest MUST say that the signature has to be made again."
- **Tests.** `TestSyncWarnsAboutTheSignature`, `TestAcceptWarnsAboutTheSignature`, `TestSignature` in `drift`.

---

## Limits and order

- The limits are those of the validator's file system rules (F10), through the same walk (`validate.Contents`): the two
  agree on which file a path names, on what is refused and on what is skipped. The content of every unit counts against
  the budget of bytes, not only that of units with a hash.
- A manifest that the new fields would take over 1 MiB is refused with `sync_result_invalid`: dkcp would not read it.
  A unit grows by about 220 bytes under policy `all`.
- The plan is in declaration order, units first and then the root. Nothing depends on the order a file system lists a
  directory in or on file times.

## Codes

| Code | On | Finding |
|---|---|---|
| `sync_manifest_invalid` | the run | SY9 |
| `sync_clock_invalid` | the run | SY8 |
| `sync_result_invalid` | the result | |
| `sync_not_editable` | the run, or a warning for a unit or a root field | SY9 |
| `sync_unit_skipped` | warning | SY9, SY2 |
| `sync_estimate_kept` | info | SY5 |
| `sync_estimate_stale` | warning | SY5 |
| `sync_review_marker_unknown` | warning | SY1 |
| `sync_content_crlf` | warning | SY10 |
| `sync_total_incomplete` | info | SY6 |
| `sync_total_not_computed` | warning | SY6 |
| `sync_composition_not_synced` | info | SY7 |
| `accept_refused` | the run | SY11 |
| `accept_unit_unknown`, `accept_unit_repeated`, `accept_content_missing` | an acceptance | SY11 |
| `accept_digest_mismatch` | an acceptance | SY13 |
| `size_bytes_mismatch` | an acceptance, as an error | SY1 |
| `accept_discovery_kept` | info | SY11 |
| `summary_limits_differ` | a summary, as an error | SY14 |
| `signature_stale` | warning of a command that writes, error of a check | SY12 |
