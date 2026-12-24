# Findings inbox: review of federation and netguard

An independent review of `federation` and `federation/netguard` at commit `4156e9a`. The review itself changed no
production code. **R1 to R18 are fixed**: each finding says where ("Fixed in") and which test holds the fix. The
inputs, results and line numbers below describe the code as it was reviewed. `SPEC.md:n` is a line at tag `v0.34.0`;
FD, R3 and R6 without "finding" are entries and rules of [`docs/spec-findings.md`](../spec-findings.md). R1 to R18
below are the findings of this review; "rule R3" and "rule R6" are the register's rules.

R1 to R15 and R18 have a test that failed before the fix, in `federation/review_test.go` and
`federation/netguard/review_cancel_test.go`. No command calls `federation.Resolve`, at this commit or at `fc55e36` on
`main`, where both packages are unchanged, so none of this reached a user of `dkcp`.

Severity: **critical** means a connection to a refused address, or bytes handed over that are not the bytes that
were hashed. **Major** means a wrong decision or a broken guarantee for an ordinary input. **Minor** is everything
else. Nothing critical was found.

| # | Severity | Class | Finding | Test |
|---|---|---|---|---|
| R1 | major | code | An answer with no `project` or no `units` resolves as a source with no units | `TestReviewAnAnswerThatIsNotAManifestIsMalformed` |
| R2 | major | code | A `version_pin` that cannot be read, or is empty, is no pin, also under `EnforcePins` | `TestReviewUnreadablePinFailsTheEntry` |
| R3 | minor | code | An empty `version_policy` is the default under `EnforcePins` | `TestReviewUnreadablePinFailsTheEntry` |
| R4 | major | code | The pin of an entry that shares its URL with an earlier entry is never compared | `TestReviewPinsOfASharedManifest` |
| R5 | major | code | A redirect to a manifest the session already holds gives its units a second time | `TestReviewRedirectToAHeldManifest` |
| R6 | major | code | A superseded entry is fetched when its successor is past the entry limit | `TestReviewSuccessorPastTheEntryLimit` |
| R7 | major | code | Entries that are not mappings, and a `manifests` that is not a list, leave no trace in the result | `TestReviewUnreadableEntriesAreCounted` |
| R8 | minor | code, spec gap | A `superseded_by` that is not text is read as none | `TestReviewUnreadableSuccessorFailsTheEntry` |
| R9 | major | code | A redirect sends the previous URL, query included, as `Referer` | `TestReviewRedirectSendsNoReferrer` |
| R10 | minor | code | A redirect to a URL with user information sends it as `Authorization` | `TestReviewRedirectWithUserInformationIsRefused` |
| R11 | minor | code | A content coding in a second header line is accepted | `TestReviewContentCodingInASecondLineIsRefused` |
| R12 | minor | code | With `MaxBytes` at its largest value, every body and mirror is read as empty | `TestReviewLargestLimitReadsTheBody` |
| R13 | minor | code | A nil `*FetchError` in an error, and a zero `HTTPFetcher`, panic | `TestReviewNilFetchErrorAndZeroFetcher` |
| R14 | minor | code, spec gap | An empty `local_mirror` is read as none and the `url` is fetched | `TestReviewEmptyMirrorIsRefused` |
| R15 | minor | code | A cancelled or timed-out fetch leaves its connection attempt running | `TestReviewCancelledFetchClosesItsConnection` |
| R16 | minor | documentation, wrong citation | Five statements that do not hold | none (documentation) |
| R17 | minor | test gap | Ten pin vectors decide an open case and are not marked open | `wantPinOpen` in `helpers_test.go` |
| R18 | minor | spec gap, documentation | Nothing says that a fetched manifest that composes has units that were not read | `TestReviewCompositionIsReported` |

## 1. Defects

### R1. An answer with no `project` or no `units` resolves as a source with no units (major)

- **Input.** A server that answers 200 with `{"error": "not found"}`, `{}`, `status: ok`, `project: a`, or
  `project: a` with `units: []` or `units: later`. The same bytes in a mirror file.
- **Result.** `resolved_url` (or `resolved_mirror`), no cause, a manifest and zero units; for most of these inputs
  there is no diagnostic either. A caller cannot tell the failure from a source that has nothing to say.
- **Cause.** `accept` (`resolve.go:864-872`) refuses what `manifest.Parse` reports as an error. `Parse` judges the
  form of the document only; its package comment leaves missing required fields to `validate`.
- **Why.** `SPEC.md:3695-3700`: a file whose `project` is absent or empty, or whose `units` is absent or empty, MUST
  be rejected.
- **Fix tried.** In `accept`, end in `malformed` when `project` is blank, or when there are no units and no
  `composition.includes` (finding K18). `TestHTTPOtherContentType` then fails, because its case `json-as-json`
  serves `{"project": "as-json", "units": []}` and expects `resolved_url`. That case pins the defect and needs a
  unit. A fuller fix is to run the reject rules of `validate`, which also cover a unit with no `id`
  (`SPEC.md:3701`); `validate` does not import `federation`, so there is no cycle. If `accept` keeps its own
  check, `Source.Cause` should carry the codes `validate` uses.
- **Fixed in.** `lacking`, called by `accept` (`resolve.go`). `malformed`, with the code of `validate` as the cause
  and an error in `Source.Diagnostics`. The test compares the code with what `validate` reports for the same bytes. An
  empty `units` list fails too: `validate` reports it as an error, and upstream's fixture
  `edge-cases/valid-empty-units` expects `valid: false`. `TestHTTPOtherContentType` serves a manifest with a unit now.
  Finding FD19.
- **Test.** `TestReviewAnAnswerThatIsNotAManifestIsMalformed`.

### R2. A `version_pin` that cannot be read is no pin (major)

- **Input.** `version_pin: ["2.1.0"]`, `version_pin: {exact: "2.1.0"}` or `version_pin: ""`, with
  `version_policy: exact`, against a manifest of version 1.0.0.
- **Result.** `resolved_url` with the pin code `""` (`PinNone`), and `PinResult.Satisfied()` is true. Under
  `EnforcePins` too: the manifest is handed over.
- **Cause.** `declare.go:236` builds a `Pin` only when `VersionPin.Get()` succeeds, and `Pin.IsZero`
  (`version.go:37`) takes an empty text for an absent pin. The line below handles an unreadable `version_policy`;
  the pin itself has no such case.
- **Why.** FD6: under enforcement "a limiting field that is written and cannot be read takes its most restrictive
  value". FD5: a pin that is not a version is `version_pin_invalid`.
- **Fix tried.** A field `Pin.Unreadable`, set when `version_pin` was written and holds no text; `IsZero` is false
  for it, and `CheckPin` then gives `PinInvalid`.
- **Fixed in.** `Declare` (`declare.go`), rule 4. The entry ends in the new state `entry_malformed` with the cause
  `version_pin_unreadable` and is not fetched, whether pins are enforced or not. This is stricter than the fix tried.
  Finding FD20.
- **Test.** `TestReviewUnreadablePinFailsTheEntry`.

### R3. An empty `version_policy` is the default under `EnforcePins` (minor)

- **Input.** `version_pin: "1.2.0"`, `version_policy: ""`, version 1.0.0, `EnforcePins`.
- **Result.** `resolved_url`, `version_pin_satisfied` under `compatible`.
- **Cause.** `Pin.PolicyKnown` (`version.go:42-48`) counts the empty text as known, because `Declared` is "" both for
  an absent field and for an empty one.
- **Why.** `Pin.Enforced` documents: "A version_policy that was written and is not one of the three values is
  PolicyExact". The empty text was written.
- **Fix tried.** `Declare` keeps an empty text apart from an absent one in `Pin.Declared`.
- **Fixed in.** `Declare` (`declare.go`), rule 4. `entry_malformed` with the cause `version_policy_unreadable`, for an
  empty text and for a value that is not text. Finding FD20.
- **Test.** `TestReviewUnreadablePinFailsTheEntry`.

### R4. The pin of an entry that shares its URL is never compared (major)

- **Input.** Two entries with the URL of one manifest of version 1.0.0: `a` with no pin, then `pinned` with
  `version_pin: "9.0.0"`. Also an entry further down (`deep`) with the same URL and pin.
- **Result.** `pinned` and `deep` are `already_resolved` with the pin code `""`. There is no warning, and under
  `EnforcePins` no refusal: `Result.Holder` leads from `pinned` to a manifest its pin excludes.
- **Cause.** `plan` (`resolve.go:537-539`) ends such an entry before anything is read, and nothing looks at its pin
  afterwards.
- **Why.** `SPEC.md:1028-1029`: "When `version_pin` is present, validators SHOULD compare the pinned version against
  the remote manifest's `version` field". A pin belongs to an entry (`SPEC.md:1027`), not to a URL.
- **Fix tried.** After a level is read, compare the pin of each `already_resolved` entry with the version its holder
  read (`Pin.Version`), and under `EnforcePins` end it in `version_pin_not_satisfied`.
- **Left to decide at the review.** The order still matters the other way round. With `EnforcePins` and `pinned`
  first, the manifest is withheld and `a`, which has no pin, is `already_resolved` with a holder that is not resolved.
  That fails closed and is visible through `Holder`, but an entry loses its source to the pin of another. Resolving it
  means keeping the parsed manifest and giving it to the first entry whose pin holds.
- **Fixed in.** `plan`, `accept`, `judgePins` and `withhold` (`resolve.go`). Each pin is compared and reported at its
  own entry, and under `EnforcePins` one that does not hold withholds the manifest from every entry that names it, in
  any order (`TestReviewPinsDoNotDependOnOrder`), also through a redirect, from further down and for a cycle
  (`TestReviewPinOfACycle`). That settles what was left to decide. Finding FD22.
- **Test.** `TestReviewPinsOfASharedManifest`.

### R5. A redirect to a manifest the session already holds gives its units a second time (major)

- **Input.** hub → `a` → `again`, where the URL of `again` redirects to the URL of `a`, to the primary manifest's
  URL (whose bytes on the server are newer than the local copy), or to a sibling `x` read one level earlier.
- **Result.** `resolved_url` with one unit in all three cases, and `Follow` is asked about it. `RetrievedFrom` is a
  URL that was already in the visited set.
- **Cause.** `next` (`resolve.go:613-621`) adds the final URL to the visited set, but does nothing when it is there.
- **Why.** `SPEC.md:940-942` speaks of "a visited set of resolved manifest URLs", and `SPEC.md:4016-4017`: "A manifest
  URL that appears in its own transitive fetch chain MUST be silently ignored." FD3 covers an entry that *names* a
  redirect target, and two redirects inside one level. It does not cover this case.
- **Fix tried.** In `next`, when the final URL was visited before this level, the source becomes `cycle` or
  `already_resolved`, points at the holder and has no manifest. The decision is taken in declaration order after
  the level, so it does not depend on timing. The vector `redirects-to-one-target-in-one-level` still passes.
- **Fixed in.** `redirected` (`resolve.go`). As proposed, with one addition: when the earlier read of the final URL
  failed, the redirect gives the only copy and the source resolves. Finding FD23.
- **Test.** `TestReviewRedirectToAHeldManifest`.

### R6. A superseded entry is fetched when its successor is past the entry limit (major)

- **Input.** `old` with `temporal: {superseded_by: new}`, then `new`, with room for one entry. The room is
  `MaxEntries` for the primary manifest and what is left of it further down, so an ordinary manifest low in a large
  graph meets it.
- **Result.** `old` is requested and ends in `resolved_url`; `new` is only counted in `Omitted`. The older source is
  served in place of the newer one.
- **Cause.** `Declare` cuts the list before it evaluates it (`declare.go:210-213`). The comment on
  `Declared.Omitted` states the effect ("cannot be named as a successor"); the register does not.
- **Why.** C18 b (`SPEC.md:4775-4776`): "skip — never fetch" "a source superseded by a temporally-included
  successor". The limit is dkcp's own.
- **Fix tried.** Evaluate every entry, then cut the list. The block is bounded by the size of the manifest, and the
  work is linear.
- **Fixed in.** `Declare` (`declare.go`), last step. As proposed.
- **Test.** `TestReviewSuccessorPastTheEntryLimit`.

### R7. Entries that are not mappings leave no trace in the result (major)

- **Input.** `manifests: ["https://b.example/knowledge.yaml", {id: a, …}]`; and `manifests: {id: b, …}`, a mapping
  in place of a list.
- **Result.** One source and `Omitted` 0 for the first; no source and `Omitted` 0 for the second.
- **Cause.** `declare.go:208` and `resolve.go:630` read `Manifests.Value()` and ask neither `Dropped()` nor
  `IsInvalid()`.
- **Why.** `doc.go:56`: "Every declared entry ends in exactly one State." `Opt.Dropped`
  says that a list that lost entries "must not be trusted to be complete".
- **Fix tried.** Add the dropped entries, and one for a value that is not a list, to `Omitted`. A count of its own
  would say more, since `Omitted` is documented as an effect of `MaxEntries`.
- **Beside it.** `Entry.Index` is documented as "the position of the entry in the manifests list". After a dropped
  entry it is one too low; `Line` is right.
- **Fixed in.** `unreadableEntries` (`resolve.go`), `Declared.Unreadable`, `Result.Unreadable`. A count of its own
  with the code `entry_unreadable`. The comment on `Entry.Index` says what it counts. Finding FD24.
- **Test.** `TestReviewUnreadableEntriesAreCounted`.

### R8. A `superseded_by` that is not text is read as none (minor)

- **Input.** `temporal: {superseded_by: [new]}`.
- **Result.** `active`, and the entry is fetched.
- **Cause.** `declare.go:252` takes `SupersededBy.Value()`.
- **Why.** The field can only exclude an entry, and FD9 reads an unreadable bound of the same block as never active
  (rule R3). An unknown id is different: `RFC-0021:151-152` says that it supersedes nothing. The specification does
  not cover a value of the wrong type, so this extends FD9.
- **Fix tried.** Treat it like an unreadable bound: `inactive_window`.
- **Fixed in.** `Declare` (`declare.go`), rule 6. `entry_malformed` with the cause `superseded_by_unreadable`, for an
  empty text too. It is part of the temporal filter and is not asked for with `IncludeAllTemporal`. Finding FD20.
- **Test.** `TestReviewUnreadableSuccessorFailsTheEntry`.

### R9. A redirect sends the previous URL as `Referer` (major)

- **Input.** `https://host/from?key=secret`, which redirects to `https://host/k.yaml`.
- **Result.** The second request carries `Referer: https://host/from?key=secret`. The query of a manifest URL, where
  an access token may stand, goes to whatever host the redirect names.
- **Cause.** `net/http` sets the header before it calls `CheckRedirect`. `newHTTPFetcher` (`fetch.go:186-197`) leaves
  it.
- **Why.** FD11: "No cookie is kept or sent, no credential, no referrer." `HTTPFetcher`: "no other header of its
  own". `TestHTTPFetch` checks the headers, but only of requests that were not redirected.
- **Fix tried.** `req.Header.Del("Referer")` in `CheckRedirect`. The client `netguard.NewClient` returns does the
  same and is exported, so the line belongs there as well.
- **Fixed in.** `newHTTPFetcher` (`fetch.go`) and `newClient` (`netguard/client.go`). In both clients;
  `TestReviewRedirectCarriesNothingOver` is the test of `netguard`. Finding FD25.
- **Test.** `TestReviewRedirectSendsNoReferrer`.

### R10. A redirect to a URL with user information sends it (minor)

- **Input.** `Location: https://name:word@host/k.yaml`.
- **Result.** The next request carries `Authorization: Basic …`, and `Fetch` returns the body with the user
  information in `Response.URL`. `Resolve` then refuses the source (`final_url_invalid`), after the request was made.
- **Why.** FD3 refuses user information in a `url`, FD11 and FD12 say that no credential is sent. The text is chosen
  by the server that redirects, so nothing of the caller leaks.
- **Fix tried.** `CheckRedirect` refuses a URL with user information. It should have a code of its own.
- **Fixed in.** `newHTTPFetcher` (`fetch.go`) and `newClient` (`netguard/client.go`). `refused_redirects` with the
  code `redirect_user_information`. Finding FD25.
- **Test.** `TestReviewRedirectWithUserInformationIsRefused`.

### R11. A content coding in a second header line is accepted (minor)

- **Input.** `Content-Encoding: identity` and `Content-Encoding: gzip` on two lines.
- **Result.** The body is returned. `fetch.go:247` reads the first line only.
- **Why.** FD11 and rule R6: a body in a coding that was not asked for is refused.
- **Fix tried.** Join all values before the comparison.
- **Fixed in.** `HTTPFetcher.Fetch` (`fetch.go`). As proposed.
- **Test.** `TestReviewContentCodingInASecondLineIsRefused`.

### R12. With `MaxBytes` at its largest value, everything is read as empty (minor)

- **Input.** `Request.MaxBytes` or `Limits.MaxBytes` of `math.MaxInt64`.
- **Result.** `HTTPFetcher.Fetch` returns an empty body and no error. A mirror file is `malformed`
  (`empty_document`).
- **Cause.** `max+1` overflows in `io.LimitReader` (`fetch.go:255`, `mirror.go:72`). `netguard` guards the same
  arithmetic (`client.go:321-327`).
- **Why.** `Fetcher`: "must return the whole body or an error and never a part of it".
- **Fix tried.** Add one only below the largest value.
- **Fixed in.** `readUpTo` (`fetch.go`), used for a body and for a mirror. As proposed.
- **Test.** `TestReviewLargestLimitReadsTheBody`.

### R13. A nil `*FetchError` and a zero `HTTPFetcher` panic (minor)

- **Input.** A `Fetcher` that returns a nil `*FetchError` as its error, the usual slip with a typed error variable;
  `Options.Fetcher` set to a nil `*HTTPFetcher` or to `&HTTPFetcher{}`.
- **Result.** A nil pointer panic, on a goroutine of `Resolve`, which ends the process.
- **Cause.** `failure` (`resolve.go:821-823`) reads `f.State` after `errors.As`; `Fetch` (`fetch.go:207`) uses its
  receiver unchecked.
- **Why.** "The walk does not rest on a Fetcher keeping its contract" (`resolve.go:735-736`). The review of the MCP
  server fixed the same slip in `usage`.
- **Fix tried.** Both end the source in `fetch_failed`.
- **Fixed in.** `failure` (`resolve.go`), `HTTPFetcher.Fetch` and `Close` (`fetch.go`). Both are `fetch_failed`; a
  fetcher without a client has the cause `fetcher_without_client`.
- **Test.** `TestReviewNilFetchErrorAndZeroFetcher`.

### R14. An empty `local_mirror` is read as none (minor)

- **Input.** `local_mirror: ""` with a root directory and a fetcher.
- **Result.** The `url` is fetched.
- **Cause.** `manifest.CheckPath` accepts the empty path, and `resolve.go:666` compares with "".
- **Why.** FD7: a `local_mirror` that names no usable file "is never read as 'no mirror', which would fetch the `url`
  where the author asked for a local file". The specification does not say what an empty path means, so FD7 should
  name the case. The register already reads an empty bound as written (finding L10).
- **Fix tried.** `mirror_refused`, as for a value that is not text.
- **Fixed in.** `Declare` (`declare.go`) and `resolve` (`resolve.go`). `mirror_refused` with the cause
  `local_mirror_empty`. Finding FD21.
- **Test.** `TestReviewEmptyMirrorIsRefused`.

### R15. A cancelled fetch leaves its connection attempt running (minor)

- **Input.** A server that accepts the connection and never answers the TLS handshake, and a request that is
  cancelled then.
- **Result.** The request returns at once. The connection and its goroutines stay until the timeout of the client: 5
  seconds in the test, 10 by default. By the code it can be 20, because connecting has a timeout of its own.
  `CloseIdleConnections` does not reach them. After a per-fetch timeout the slot is free, so more connections than
  `Concurrency` can be open.
- **Cause.** `net/http` detaches the context of a dial from that of the request, so that a later request can use the
  connection. `netguard` dials and shakes hands under that detached context (`client.go:171-193`).
- **Why.** `resolve.go:401-403`: "Resolve returns once the fetches that were running have stopped. No goroutine
  outlives the call." The time is bounded, which is why this is minor. `TestHTTPCancelLeavesNoGoroutines` stalls
  after the handshake and does not see it.
- **Fix tried.** `RoundTrip` puts the context of the request into the context's values, which the detached context
  keeps, and `dialTLS` ends the dial when that context ends (`context.AfterFunc`).
- **Fixed in.** `dialTLS` and `RoundTrip` (`netguard/client.go`). As proposed.
- **Test.** `TestReviewCancelledFetchClosesItsConnection`.

## 2. Documentation, citations and vectors

### R16. Statements that do not hold (minor)

1. `docs/spec-findings.md:892-893` (T7): "an IPv4-mapped, IPv4-compatible or NAT64 address takes the verdict of the
   IPv4 address it embeds". The code refuses every IPv4-compatible address: `::8.8.8.8` is
   `address_ipv4_compatible`. The code is right and `Classify` documents it; the register is wrong.
   `docs/findings-inbox/leaf-packages.md:213` says what is meant.
2. `netguard/client.go:39`: "The defaults SPEC §14.3 recommends." §14.3 recommends the size and the time. It gives no
   number of redirects, as T7 and FD12 say themselves. The comment on `TestDefaults` repeats it.
3. `Source.Bytes` (`resolve.go:292-295`) is documented as nil for `StateCycle`. A cycle found by the primary
   manifest's digest has its bytes and digest.
4. `Source.Units` (`resolve.go:300-302`) says "the units of one manifest are never counted twice". They are, when two
   entries of one level redirect to one URL, which FD3 decides and a vector pins.
5. `Entry.Index`, see R7.

Every other quotation of `SPEC.md` in the package, in `findings-inbox/federation.md` and in the notes of the
vectors was compared with the text, and every line number was found right.

**Fixed in.** 1: finding T7 of the register. 2: the comments in `netguard/client.go` and on `TestDefaults`. 3 and 4: the
comments on `Source.Bytes` and `Source.Units`; the second names the one exception. 5: the comment on `Entry.Index`.

### R17. Ten pin vectors are not marked open (minor)

FD5 says that the specification does not state "what happens when the pin or the remote `version` is not a Semantic
Versioning version, or `version` is absent". These vectors decide exactly that and have no `_open`: `pin-two-parts`,
`pin-v-prefix`, `pin-leading-zero`, `pin-range-syntax`, `pin-empty-prerelease`, `version-absent`,
`version-two-parts`, `version-v-prefix`, `version-leading-zero-in-prerelease`, `version-surrounding-space`. The
values follow FD5. With the marks, `version-pin.json` has 24 open cases, not 14, and the group has 86, not 76.

**Fixed in.** The ten vectors of `version-pin.json` have `_open: true`, and FD5 lists them. `wantPinOpen` is 24.

### R18. A fetched manifest that composes (minor)

`project: a` with `composition: {includes: [{source: b.yaml}]}` and no units of its own ends in `resolved_url` with
zero units. C15 (`SPEC.md:4755-4760`) resolves includes before tiering; neither the specification nor FD1 to FD18
says who does that for a federated manifest. The package should not fetch includes, but it should say that it did not.
Proposed: a sentence on `Source.Units`, a flag on `Source`, and an entry in section 17 of the register.

**Fixed in.** `accept` and `includes` (`resolve.go`): a resolved source whose includes were not read carries the warning
`federation_composition_not_read` in `Source.Diagnostics`, and the comment on `Source.Units` says so. Finding FD26.
**Test.** `TestReviewCompositionIsReported`.

## 3. Planted defects

75 defects were planted one at a time in the production files. The existing tests of `federation`, `netguard` and
`conformance` found 56. The other 19:

| Planted defect | Result |
|---|---|
| Entries queued by an earlier source not counted against the room; an empty bound left to the date parser; the size of a mirror checked only after the read; the declared length checked only by the client | No observable difference: another check gives the same answer |
| Parser errors of a fetched manifest ignored (a unit path of `../../a.md` is accepted) | Missed. Now `TestReviewModelParserErrorIsMalformed` |
| The unit limit counts unique ids; the unit limit is one lower | Missed. Now `TestReviewModelUnitLimitCountsRepeatedIDs` and the model |
| A bound that is not text is open | Missed. Now `TestReviewModelBoundThatIsNotText` |
| A 401 or 403 for the envelope means there is none | Missed. Now `TestReviewModelEnvelopeStatus` |
| `Follow` asked past the depth limit | Missed. Now `TestReviewModelFollowIsNotAskedPastTheDepth` |
| `not_followed` decided after the visited set; `_` accepted in an id | Missed. Now the model of a session |
| `Fetch` returns a body over the limit of the request | Missed. Now `TestReviewModelFetcherKeepsTheLimitOfTheRequest` |
| `NewHTTPFetcher` does not pass on the timeout, or the number of redirects | Missed. Now `TestReviewModelFetchOptionsAreUsed` |
| `netguard` asks for gzip | Missed. Now `TestReviewNoContentCodingIsAskedFor` |
| `NewHTTPFetcher` does not pass on `MaxBytes` | Missed. Now `TestReviewFetcherPassesItsSizeLimit` |
| A cookie jar is kept | Missed. Now `TestReviewFetcherKeepsNoCookies` |
| A mirror file that grows while it is read is cut | Missed. Now `TestReviewMirrorThatGrows` |

The HTTP tests of `federation` wrapped a client of their own, which differed from the one `netguard.NewClient` returns
in more than the comment at the top of `http_test.go` said. They use the client of `netguard` now, made by
`fetcherWith` as `NewHTTPFetcher` does. The hook is `federation/internal/testclient`: only code under `federation/` can
import it, and `TestTestClientIsForTests` fails when a file that is not a test does, apart from the one in `netguard`
that offers it. The exported functions of `netguard` are as they were.

**After the fixes** the 75 defects were planted again, with 56 new ones in the code the fixes added or changed. The
tests find 126 of the 131. The other five make no observable difference: the four in the first row, and a copy of a
list that is exactly at the entry limit.

## 4. What was checked and found sound

- **Order and timing.** An independent model of a session (`federation/review_model_test.go`) covers the states, the
  parent and `SameAs` of each source, the pins, the counts and the exact list of requests, with one and with five
  fetches at a time and random yields. At the review it agreed with `Resolve` on 2,873 of 3,000 generated sessions; the
  other 127 ran into R4, R5 or R6 and were not compared. The model has the decided rules now, skips no session and
  agrees on all; the test in the repository runs 1,500. The part of it for R4 and R5 was written after the fix by the
  same author, so it is a weaker check there than elsewhere; `TestReviewPinsDoNotDependOnOrder` states the rule by
  itself. Cycles, diamonds, two ids or two spellings for one URL, and the limits on depth, manifests, requests, units
  and entries are all in the generated sessions.
- **Failures.** Apart from R1, R4 and R7 (fixed), every failure has a state of its own, and none reads as a source
  without units. An envelope that could not be fetched is never "absent".
- **Address rules.** Each connection is checked at the moment it is made, by the address it goes to: after a
  redirect, after a second name lookup, and for each address of a name that has several. No proxy is used. The ranges
  of `classify.go` were compared with the IANA registries from memory, not online; no missing range was found.
- **Pins and digests.** The bytes that are hashed, the bytes that are parsed and the bytes `Source.Bytes` returns are
  one slice, read once. The package compares no `content_hash`; it returns the digest.
- **Limits.** The body (declared, chunked, cut), the headers (64 KiB), the time to the last byte, five redirects and
  the number of fetches at a time hold. No compression is asked for, and a compressed body is refused (but R11).
  `Resolve` starts nothing after a cancel (but R15).
- **Cache.** There is none, and no conditional request is made. A 304 is `fetch_failed`, as FD12 says. The questions
  about a stale or half-written entry do not arise.
- **Versions.** `CheckPin` agrees with a second implementation (the regular expression of semver.org and big
  integers) on every pair of 147 versions under five policies, enforced and not. That implementation gives the
  expected value of all 62 pin vectors.
- **Identity.** 2.7 million fuzzed URLs: an identity is its own identity, is the URL that is requested, and has no
  user information and no fragment.
- **Vectors.** A second reading of `SPEC.md:801-878` gives the expected states of all 45 declared-entry vectors. The
  notes of the 38 sessions and 42 URLs were read against the specification; the `_open` marks are right except for
  R17.

## 5. What was not checked

- A connection to a public server: the tests use the loopback interface only.
- The IANA registries at their source, and Windows and Linux: the review ran on macOS.
- The date arithmetic of package `temporal` and the YAML limits of `document`, which have reviews of their own.
- A `Fetcher` that ignores its context: `Resolve` then waits for it, as the interface documents.
