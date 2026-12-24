# Findings from an independent review of `trust`

A review of the package as it was on `main` at `65c992d`, with the parts of `signature` and `integrity` it relies on,
by a reviewer who did not write it. `SPEC.md:n` is a line in the spec at tag `v0.34.0`; `TRn` is an entry in
[`trust.md`](trust.md). No reference implementation was read or run.

R1 to R8 were **confirmed in code**: a test in
[`trust/review_test.go`](../../trust/review_test.go) failed because of each. The findings below are the review as
written; [Status](#status) says what was done. The independent model is in
[`trust/review_model_test.go`](../../trust/review_model_test.go).

**Severity.** *Critical*: a decision more permissive than the spec. *Major*: a wrong decision, or a crash or a
resource exhaustion. *Minor*: the rest.

| | Finding | Severity | Class | Test |
|---|---|---|---|---|
| R1 | An IPv4-mapped IPv6 host is a second origin for a pinned address | major | code | `TestReviewMappedAddressLeavesThePin` |
| R2 | A URL with a password is copied into the decision | major | code | `TestReviewCredentialsStayOutOfTheDecision` |
| R3 | A revoked key that cannot match any key is ignored without a warning | major | code | `TestReviewRevocationThatNamesNoKey` |
| R4 | `CapExpired` and `RequireDeclaredSignature` do nothing without a parsed manifest | major | code | `TestReviewSettingsNeedTheModel` |
| R5 | A fetched manifest with no retrieval URL skips C22 without a warning | major | code | `TestReviewFetchedWithoutARetrievalURL` |
| R6 | The C22 warning is missing when the key has no standing | minor | code | `TestReviewServingWarningBelowTrusted` |
| R7 | A pin failure names an entry with no key id when another entry has one | minor | code | `TestReviewQuantumSafePinNamesAKeyID` |
| R8 | An ssh path in a home directory is a second origin for one repository | minor | code | `TestReviewHomeDirectoryLeavesThePin` |
| R9 | The TR3 rule gives a higher tier than the text; not all the clauses it changes are named | minor | documentation | `TestReviewModelTier` counts it |
| R10 | No trust case has `_open`, and 17 of 42 need a mark or a note | minor | documentation | none |
| R11 | Wrong citations and one wrong sentence | minor | wrong citation | none |
| R12 | The comment of `Load` leads a caller past C12 for a directory | minor | documentation | none |
| R13 | A unit can name `knowledge.yaml` or its envelope | minor | spec gap | none |
| R14 | Five planted defects were missed by the existing tests | minor | test gap | `TestReviewGap...` (four, passing) |

**No critical finding by accident.** The package gives a higher tier than the literal text only through the recorded
decision TR3 (R9). R1 to R5 are places where the spec is silent, or where the caller leaves a field out or fills it
wrongly.

Two commands call `trust.Decide`: `dkcp render` and `dkcp mcp`. Both give the parsed manifest and evidence `asserted`
or `derived`, and neither has a flag for a revoked key, for expiry, for a declared signature or for a retrieval URL.
So a user could meet R1, R2, R7 and R8, and not R3, R4, R5 and R6. For R2 the password was written to standard error:

| Command | Input | What the user saw |
|---|---|---|
| `dkcp mcp` | a checkout with the remote `https://bot:s3cr%40t@github.com/Acme/lib.git` | the whole URL in a warning |
| `dkcp mcp` | `--origin` with any URL that has a password | the whole URL in a warning |
| `dkcp render` | `--origin` with a URL that is refused | the whole URL in the error |

## Status

Every finding is settled. "Fixed in" names the function.

| | Done | Fixed in | Test | Register |
|---|---|---|---|---|
| R1 | A mapped address is the IPv4 address it maps; the vector is corrected | `hostPort` | `TestReviewMappedAddressLeavesThePin` | TR18 |
| R2 | A refused text is not repeated; the host at most | `originProblem`, `OriginOf`, `shownURL` | `TestReviewCredentialsStayOutOfTheDecision`, `TestOriginIsNotRepeated` | TR19 |
| R3 | `failed`, `revoked_key_invalid` | `Decide` | `TestReviewRevocationThatNamesNoKey` | own defect |
| R4 | `failed`, `manifest_model_missing` | `Decide` | `TestReviewSettingsNeedTheModel` | own defect |
| R5 | `failed`, `retrieval_url_missing`; without a parsed manifest `known`, `serving_binding_unchecked` | `Decide` | `TestReviewFetchedWithoutARetrievalURL` | own defect; TR14 |
| R6 | The warning at every tier | `Decide` | `TestReviewServingWarningBelowTrusted` | TR20 |
| R7 | An entry with a key id is named first, else the line | `Allowlist.pins` | `TestReviewQuantumSafePinNamesAKeyID` | TR23 |
| R8 | No origin for the home directory of the login user | `readRemote` | `TestReviewHomeDirectoryLeavesThePin` | TR21; TR6 for the plain ssh host |
| R9 | The departure is stated, and the four places of the rule are named | comment of `Decide` | `TestReviewModelTier` | TR3 |
| R10 | 16 cases have `_open`; the runner counts them | the cases | `TestConformanceProposedTrust` | |
| R11 | Corrected | the documents | | |
| R12 | Corrected | comment of `Load` | | |
| R13 | Recorded with a proposed resolution; what is served is unchanged | | | TR22 |
| R14 | Four tests | | `TestReviewGap...` | |

R8 is narrower than the fix proposed below. A path that starts with `~name` for another user than the one who logs in
keeps its origin, because hosting services use such names (`git@git.sr.ht:~name/lib`). The first version of the test
missed `%7E` for `~`; the fix covers it.

---

## R1. An IPv4-mapped IPv6 host leaves the pin

- **Evidence.** `trust/origin.go:429` accepts every IPv6 address without a zone and writes it in RFC 5952 form.
- **Input.** An allowlist entry with the scope `192.0.2.1/Acme`; an unsigned manifest from
  `https://[::ffff:192.0.2.1]/Acme/k.yaml`.
- **Result.** `unsigned`, not pinned. From `https://192.0.2.1/Acme/k.yaml` it is `failed`. Go connects to the same
  address for both, and `federation/netguard` classifies them as one.
- **The vector is wrong too.** `ipv6-mapped-ipv4` in `origin-normalisation.json` (line 385, basis "proposed") expects
  this value and gives no reason beyond the form.
- **Fix.** Refuse the form: add `addr.Is4In6()` to the condition. Change the vector to `""`.

## R2. A password in a URL is copied into the decision

- **Evidence.** `OriginOf` keeps an unreadable remote as the value (`trust/origin.go:161`), `originProblem` quotes it
  (`:104`), and the C22 detail quotes the retrieval URL (`trust/serving.go:50`).
- **Input.** `https://bot:s3cr%40t@github.com/Acme/lib.git` as the remote or as the origin;
  `https://bot:s3cr%40t@docs.acme.example/k.yaml` as `RetrievedFrom`.
- **Result.** The password is in `Decision.Detail` and `Decision.Origin.Value`, or in `Decision.Warnings`. A remote
  with a simple password is read, and its origin has no credentials; a password with an escape is refused, and shown.
- **Fix.** Remove everything between `://` and the last `@` before a URL is stored or quoted.

## R3. A revoked key that cannot match is ignored

- **Evidence.** `revoked` (`trust/tier.go:802`) skips an empty entry and compares the public key as text.
- **Input.** An allowlisted key's valid signature, and `RevokedKeys` with `{}`, with the key's own text and a trailing
  newline, with its padding removed, or with `not a key`.
- **Result.** `trusted`, no warning. The package says that an input that cannot be read is read as the most
  restrictive value (`trust/doc.go:21`); the allowlist reports the same mistake as `allowlist_public_key_encoding`.
- **Fix.** Refuse the decision with a new reason when an entry names nothing or its public key is in no registered
  encoding. `TestDecideRevokedKey` has the case "an empty entry revokes nothing", which must change with it.

## R4. Two settings do nothing without the parsed manifest

- **Evidence.** `expired(nil)` and `declaresSigning(nil)` return false (`trust/tier.go:858`, `:819`).
- **Input.** `Model: nil`, `CapExpired: true`, a manifest that expired in 2020: `trusted`, no reason, no warning. With
  `RequireDeclaredSignature: true` and no envelope: `unsigned`, although the manifest declares a signature.
- **Why it is a defect.** `expired` treats a missing time as expired, and the serving binding caps when the model is
  missing (`serving_binding_unchecked`). The comment of `Input.Model` says the declarations count as absent, but not
  that this turns off a setting the caller chose. `ForUnit` and `Load` refuse every unit without a model, so the
  effect is on the tier only.
- **Fix.** Without a model, `expired` returns true and `RequireDeclaredSignature` fails the manifest.

## R5. A fetched manifest without a retrieval URL

- **Evidence.** `servingBinding` returns nothing when `RetrievedFrom` is empty (`trust/tier.go:592`).
- **Input.** Origin evidence `fetched`, not corroborated; a manifest with a `serving.manifest` list; `RetrievedFrom`
  empty.
- **Result.** `trusted`, no warning. The evidence says that the manifest was fetched, so C22 (`SPEC.md:4803`) could
  apply and was not checked.
- **Fix.** Cap with `serving_binding_unchecked` in this case.

## R6. The C22 warning below `trusted`

- **Evidence.** `trust/tier.go:620` warns only when the determining candidate has standing.
- **Input.** A valid signature from a key that is not on the allowlist, and a retrieval URL outside the list: `known`,
  no warning.
- **The text.** C22 (`SPEC.md:4803-4806`) asks for the warning whenever the URL is not in the list. §3.12
  (`SPEC.md:1333-1336`) speaks of a render "that would tier `trusted`". TR14 does not mention the difference.
- **Fix.** Warn on `serving_url_not_declared` at every tier the rules reach. Add the difference to TR14.

## R7. The name of a pin

- **Evidence.** `pins` returns the first entry that covers the origin (`trust/allowlist.go:224`). An entry whose
  `key_id` cannot be read still pins, which is right, and has no name.
- **Input.** Two hybrid entries with the scope `github.com/Acme`: `key_id: [x]`, then `key_id: acme-pq`; no envelope.
- **Result.** `failed`, as it must be, "pinned by the allowlist entry `""`". `SPEC.md:4680-4682` says the reason MUST
  name the `key_id`.
- **Fix.** Prefer an entry with a key id. When none has one, name the line of the entry.

## R8. A home directory in an ssh path

- **Evidence.** `git` sends `~/Acme/lib.git` for `ssh://git@host/~/Acme/lib.git` and for `git@host:~/Acme/lib.git`
  (checked with a local program in place of ssh). That is the directory `git@host:Acme/lib.git` names.
- **Result.** With the scope `git.acme.example/Acme`, the last form is pinned and the first two give the origin
  `git.acme.example/~/Acme/lib`: `unsigned`, not pinned.
- **The opposite case.** On a plain ssh host `git@host:Acme` (home directory) and `ssh://git@host/Acme` (file system
  root) are two places with one origin. Hosting services treat them as one, so this is the right choice; TR6 should say
  that it was made. `ssh://git@host//Acme/lib` keeps its empty segment, also where the path is a file path.
- **Fix.** No origin when the path of an ssh, git or scp-like remote starts with `~`.

## R9. TR3 gives a higher tier than the text

- **The text.** One candidate decides: the first quantum-safe one with standing, or else the first with standing
  (`SPEC.md:4638-4643`). dkcp judges each and takes the highest tier.
- **Input.** `two-signatures-scoped-key-first`: a scoped key, then a key without a scope, on a derived origin. The
  text gives `known` (`origin_evidence_derived`); dkcp gives `trusted`.
- **Assessment.** The reasoning of TR3 holds: whoever delivers the envelope can reorder it or remove a signature. The
  model confirms that dkcp never gives a tier that the text does not give for one of the signatures alone.
- **What is missing.** The proposed change names only the determining rule. C28 (`SPEC.md:4843`), C1 and RFC-0033 §5.4
  repeat it and must change with it. The comment of `Decide` cites §16.2a and does not say that it departs from it.

## R10. The trust cases and `_open`

No trust case has `_open`. The other proposed suites use it for a result the spec does not settle. Each of the 42
cases was derived from the text by hand; every expected value agrees with the text or with its TR entry.

- **Settled (25).** The two `additional-unchecked-copies-...`, `envelope-shared-component-key`, `kind-gates-trusted`,
  `manifest-crlf-converted`, the three `pinned-origin-...`, the two `policy-...`, the two `quantum-safe-pin-...`,
  `scope-segment-boundary`, the three `scoped-key-...`, the four `serving-url-...`, `signing-declared-envelope-absent`,
  `stale-envelope-upstream-corpus`, `standing-context-corroborated-origin`, `two-signatures-unscoped-key-first`,
  `unknown-origin-scoped-allowlist`. In four of them the tier is settled and a warning is proposed.
- **Open (16).** The five `allowlist-...`, `content-hash-declarations`, `declared-key-id-mismatch`,
  `kind-grant-below-trusted`, `manifest-expired`, the two `origin-...`, the three `revoked-key...`,
  `signing-declared-envelope-absent-refused`, `unscoped-key-at-pinned-origin`.
- **Against the text (1).** `two-signatures-scoped-key-first`. Its note says so.
- **Fix.** Set `_open` on the 16, and mark the last one as a proposed change.

## R11. Citations

Every `SPEC.md:n` in the package, in `trust.md`, in section 5 of the register and in the notes of the cases was
compared with the text. All match, within one line, except:

| Where | Says | Correct |
|---|---|---|
| `trust.md:9` | `RFC-0018-Agent-Safe-Manifest-Rendering.md` | `RFC-0018-Trusted-Render-Pipeline.md` |
| `trust.md:345` | a scope domain with a default port gives a warning | it refuses the allowlist, as the table at `trust.md:85` says |
| `trust.md:558`, the note of `kind-gates-trusted` | `SPEC.md:4711` | `SPEC.md:4712` |
| the note of `allowlist-unknown-member` | `SPEC.md:4649` | `SPEC.md:4651` |

## R12. The comment of `Load` for a directory

`trust/serve.go:176` says that a caller lists a directory unit "and serves its files one by one". For a directory
with a `content_hash` that breaks C12 (`SPEC.md:4748`): the hash covers the whole directory, and no function returns
the files it checked. **Fix.** Say that such a unit cannot be served file by file, or add a function that does it.

## R13. A unit that names the manifest

A unit with `path: knowledge.yaml`, or `./knowledge.yaml.sig`, and no hash is served by `Load` as the raw file, at
`trusted` with a standing context. `SPEC.md:3950-3953` says agents should read the rendered artifact, "never the raw
manifest", and does not speak of units. **Proposal.** Refuse both names in `gate`, and record the gap.

## R14. Planted defects

71 defects were planted one at a time, in `trust` (69) and `signature` (2), and run against the existing tests of
`trust` and `conformance` (and `signature` for its two). 62 were caught and 9 were missed.

| Missed defect | Now |
|---|---|
| A relative link to nothing is a missing envelope | caught by `TestReviewGapRelativeDanglingLink` |
| A relative link to nothing is a missing allowlist | caught by the same test |
| Credentials are accepted in a serving URL | caught by `TestReviewGapServingURLCredentials` |
| A copied unit is found by its line only | caught by `TestReviewGapUnitsOnOneLine` |
| An unverified result gives its verified candidates | caught by `TestReviewGapUnverifiedResultHasNoCandidates` |
| `Load` does not check the size before reading | no change in the result: the check after reading refuses it |
| `Load` does not check the size after reading | seen only when a file grows during the read; without both checks `TestLoadSizeLimit` fails |
| An empty scope domain is passed on by the reader | no change in the result: the next step refuses it |
| `Covers` ignores `HasScope` | no change in an `Allowlist`: a key with domains always has a scope |

`TestDanglingLinkIsNotAMissingFile` uses an absolute link. That is refused for leaving the root, before the rule it is
named after.

---

## The fixes were tried

Each fix was applied alone through `go test -overlay` and made its own test pass and no other of R1 to R8. Outside
the review tests, two things fail and must change with the fix: the vector `ipv6-mapped-ipv4` (R1) and the case "an
empty entry revokes nothing" in `TestDecideRevokedKey` (R3). With all eight applied nothing else in `trust` or
`conformance` fails.

## Checked and found sound

- **Order.** Tier, reasons, pins and the determining candidate do not depend on the order of signatures, entries or
  domains (the existing property test, and the model, which has no notion of order).
- **No higher tier from a bad allowlist.** A scope that cannot be read, an unknown member, a repeated key id and a
  policy that is not a boolean refuse the file. An entry with an unregistered algorithm or an unreadable key matches
  nothing and still pins. An expired or revoked entry cannot be written: the member is unknown and refuses the file.
- **Pins.** A readable pinned origin is never served below the pin. The ways around it that were found are the second
  spellings of R1 and R8.
- **Unchecked signatures** never contribute, also when they copy an allowlisted key id and public key.
- **Bytes.** `Load` is the only path that returns bytes of a unit. It hashes the bytes it returns, and returns no
  bytes on any refusal. `ForUnit` returns none.
- **Origins.** Apart from R1 and R8, every generated spelling of a place gave one origin and no two places shared one.
- **Limits.** An allowlist that expands 1,024 entries by 9,000 aliased domains is refused in 8 ms.
- **Empty values.** The zero `Decision` and the zero envelope serve nothing; nil roots and contexts do not panic.

## What ran

| Run | Result |
|---|---|
| `TestReviewModelTier`, 12,000 cases with real signatures (5,000 in the committed test) | no difference |
| `TestReviewModelOrigin`, 200,000 remotes and 60,000 spellings (50,000 and 20,000 committed) | no difference |
| `TestReviewModelServe`, 53,900 combinations | no difference |
| `TestReviewModelServingURL`, 200,000 pairs (50,000 committed) | no difference |
| `FuzzReviewTier`, 60 s, 160,000 inputs | no failure |
| `FuzzReviewOrigin`, 60 s, 3.7 million inputs | no failure |
| `FuzzNormalizeOrigin`, 20 s | no failure |
| `just check`, before the fixes | format, vet and staticcheck pass; the tests stopped at the eight tests of R1 to R8 |
| `just conformance` | passes |

The model left out the inputs of R5 and R8. After the fixes it covers them, and the new refusals of R3 and R4. It does
not read an IPv6 host.

## Not checked

- The cryptography: `crypto/ed25519` and `crypto/mldsa` are taken as correct.
- IPv6 hosts against a second reader; only by reading the code and the vectors.
- Windows, and `open_other.go`, which only compiles on other systems.
- The hash of a directory in `integrity` beyond what `ForUnit` uses.
- RFC-0034 does not exist at the tag. RFC-0016 is about content structure and has no rule for this package; it was
  not read in detail.
