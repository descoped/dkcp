# Findings from federation

From building the `federation` package: the declared graph of a `manifests` block and its resolution from local
mirrors and over HTTPS. To be merged into [`docs/spec-findings.md`](../spec-findings.md) (section 17, FD1 to FD26).
`SPEC.md:n` is a line in the spec at tag `v0.34.0`; `RFC-0003:n` is a line in `RFC-0003-Federation.md` at the same
tag. Each entry gives the evidence, what dkcp does, the rule it rests on, the proposed spec change and the vector
that pins it.

The vectors are in [`conformance/proposed/vectors/federation/`](../../conformance/proposed/vectors/federation/):
`version-pin.json`, `url-identity.json`, `declared-entries.json` and `resolution.json`. A vector marked
`_open: true` is a proposal: the spec does not decide the case today. The tests are in `federation/` and
`conformance/federation_test.go`.

The register's rules used below: **R1** (a recovery is defined, the first declaration wins), **R3** (a field that
grants or limits, with a value that cannot be read, takes its most restrictive reading) and **R6** (bytes are
bytes: what is hashed and signed is what was received).

---

## The walk

### FD1. How far a resolver follows the graph has three answers. Confirms T6

- **Evidence.** `SPEC.md:935`: "Parsers MUST resolve the full transitive graph of `manifests` declarations."
  `SPEC.md:4730`: "Renderers MUST NOT auto-traverse federation edges from manifests below `trusted` tier."
  `SPEC.md:4196` defines the query scope `declared` as "one hop", and `:4198` defers `recursive`. `SPEC.md:1022`
  says a tool that does not support federation "MUST silently ignore" the block. `SPEC.md:4532` has a pseudo-tier
  `unrendered`: "Pointer only; no content, no traversal".
- **dkcp.** The tier of a fetched manifest is decided by another package, after the fetch. So `Resolve` reads the
  entries of the primary manifest (one hop) and stops. The entries of a fetched manifest are listed with the state
  `not_followed` and are not requested: they are the pointers of `:4532`. A caller that has tiered a source says so
  through `Options.Follow`, one source at a time, and is given the digest, the signature bytes and the URL to
  decide with. `FollowAll` is the reading of `:935`.
- **Rule.** `:4730`, read as the limit on `:935`; no trust decision is taken in a package that cannot verify one.
- **Proposed spec change.** One sentence in §3.6: "A resolver MUST NOT fetch the `manifests` entries of a manifest
  it has not rendered at `trusted` tier. Such entries are reported as pointers." Then `:935` reads "the full
  transitive graph of trusted manifests".
- **Vectors.** `resolution.json`: `one-hop-without-a-trust-decision`.

### FD2. Two numbers for the depth limit, and no rule for counting. Adds to T6

- **Evidence.** `SPEC.md:4018`: "Parsers SHOULD enforce a maximum remote fetch depth. The RECOMMENDED default is 5."
  `RFC-0003:220`: "parsers MUST enforce a maximum federation depth. The RECOMMENDED default is **3**", with the
  hub at depth 0 and "depth 3: STOP" (`RFC-0003:222-226`), which is two fetches below the hub. §3.6 itself gives no
  depth. Neither text says whether the primary manifest is counted or whether the limit is the last depth read or
  the first one refused.
- **dkcp.** Depth is the number of edges from the primary manifest. The primary is depth 0 and is not counted. The
  default is 5 (`SPEC.md` is above an RFC): entries at depth 1 to 5 are read, an entry at depth 6 ends in
  `limit_depth`.
- **Proposed spec change.** State the number once, in §3.6, with the counting rule: "The primary manifest is depth
  0. A manifest at depth greater than the limit MUST NOT be fetched."
- **Vectors.** `resolution.json`: `depth-limit`.

### FD3. "A visited set of resolved manifest URLs" does not say when two URLs are one manifest

- **Evidence.** `SPEC.md:940-943` and `:4015-4017` require the set. No text says how two URLs are compared, what
  "resolved" means after a redirect, or how the primary manifest enters the set when it was read from a file.
  `SPEC.md:1324-1327` defines a comparison for `serving.manifest` only: lower-case scheme and host, no `:443`, no
  query and no fragment, the path compared exactly.
- **dkcp.** One identity for an entry's `url`, which is also the URL requested: scheme and host in lower case; no
  `:443`, an empty port removed, a port written as a number; no fragment; an empty path is `/`. A path in URL form
  is kept as written: an escape is not decoded and its letter case is not changed, so `/a%2fb` and `/a%2Fb` are
  two identities, and so are `/%41cme` and `/Acme`. RFC 3986 §6.2.2 calls each pair equivalent, and `:1326-1327`
  says "no percent-decoding"; kept apart, one manifest may be fetched twice within the limits, where joined, two
  manifests a server answers differently would be read as one. A byte that cannot stand in a path as written (a
  space, a byte outside ASCII) is percent-encoded, which is the request a client sends for it, so `/a b` and
  `/a%20b` are one identity. The query is kept exactly as written, against `:1326`, because two queries can name
  two manifests; a query that cannot be sent as written (a space, a byte outside ASCII, a `%` that starts no
  escape) is refused. A host is compared as text: a name in Unicode and the same name in `xn--` labels are two
  identities. A URL with user information, with a zone, with a port outside 1 to 65535, without a host or with a
  scheme other than `https` is refused when the entry is read (`url_invalid`, `url_not_https`). The URL a redirect
  ends at is added to the set when its level has been read, so an entry of a later level that names the target is
  not fetched again. Two entries of one level that redirect to one target are both fetched: which entries are read
  is decided for the whole level first, so that the result does not depend on timing. The primary manifest enters
  the set through `Primary.URL`; when that is not known, a source whose bytes have the primary's SHA-256 digest is
  a `cycle`. A URL on the entry's own fetch chain is a `cycle`; a URL read elsewhere in the session is
  `already_resolved` and points at the entry that was given the one read of it. That read may have failed, so the
  state means "not read here" and nothing more; `Result.Holder` follows the pointer and says whether a manifest is
  there.
- **Rule.** R6 for the digest; RFC 3986 §6.2.2 and §6.2.3 for the normal form; `:1324-1327` for the path.
- **Proposed spec change.** Define "resolved manifest URL" in §3.6 with the rule above, and say whether the
  equivalences of RFC 3986 §6.2.2 (the case of an escape, an escaped unreserved character) and of IDNA apply; say
  that the URL after redirects is added; say that userinfo is not allowed in a `url`; say how a locally loaded
  primary manifest is identified.
- **Vectors.** `url-identity.json` (all); `declared-entries.json`: `names-the-declaring-manifest`,
  `names-the-declaring-manifest-other-spelling`; `resolution.json`: `two-ids-one-url`, `two-spellings-one-url`,
  `redirect-target-is-visited`, `redirects-to-one-target-in-one-level`, `cycle-when-the-primary-url-is-not-known`, `cycle-through-an-ancestor`,
  `manifest-declares-itself`.

### FD4. What the limit of 50 counts, and what bounds the requests. Adds to P7

- **Evidence.** `SPEC.md:946`: "a maximum of unique manifests per session. RECOMMENDED default: 50." `:948-949`
  bound "remote manifests" at 1 MB and 10,000 units. Not said: whether the primary manifest is one of the 50,
  whether a fetch that fails counts, whether a mirror counts, and whether the size and unit limits apply to a
  mirror file. `:948` says "1 MB" without saying 10^6 or 2^20 bytes. The limit counts manifests; the signature
  envelope of each (`SPEC.md:4579-4580`) is a second request that no limit names, and redirects are further
  requests.
- **dkcp.** The primary manifest is not counted. Every attempt counts, a failed one and a mirror included:
  otherwise a manifest with 1,000 entries that all fail costs 1,000 requests. An entry past the limit ends in
  `limit_count`. A mirror is held to the same size and unit limits as a fetched manifest, so a result does not
  depend on where the bytes came from. 1 MB is 1,048,576 bytes; a body of exactly the limit is read.

  One number bounds the requests of a session, envelopes included: `Limits.MaxRequests`, by default twice the
  manifest limit, so 50 manifests and 50 envelopes are 100 requests. A manifest is read only when two requests
  are left, one for it and one for its envelope; otherwise the entry ends in `limit_count` with the cause
  `limit_requests`. What a source did not use (a mirror, a failed fetch) goes back to the session.
  `Result.Requests` is the number made. A request follows at most five redirects, so the bound on the wire is 600
  HTTP requests. The number of entries listed in one session is bounded too (1,000), and so is the number of
  concurrent fetches (4). These numbers are dkcp's.
- **Proposed spec change.** "The limit counts every manifest the resolver attempts to load other than the primary
  manifest, whether the attempt succeeds or not." State the limits for mirrors. Write the size as bytes. State a
  limit on requests that includes signature envelopes and redirects.
- **Vectors.** `resolution.json`: `count-limit-counts-attempts`, `request-limit-includes-envelopes`,
  `too-many-units`, `too-many-units-in-a-mirror`.

### FD23. A redirect to a manifest the session already holds. Extends FD3

- **Evidence.** `SPEC.md:940-942`: "a visited set of resolved manifest URLs"; "A manifest URL already in the visited
  set MUST NOT be fetched again." `SPEC.md:4016-4017`: "A manifest URL that appears in its own transitive fetch chain
  MUST be silently ignored." The `url` of an entry can be new and redirect to a URL that is in the set. That is known
  only when the answer is there.
- **dkcp.** When the final URL was read at an earlier level, the source is `already_resolved`, or `cycle` when the
  holder is on the path to the entry or is the primary manifest. It has no manifest and no units, and its entries
  are not followed; its bytes and digest are kept, because they were read. A read that failed holds nothing: then
  the redirect gives the only copy and the source resolves. Two redirects of one level to one URL both resolve, as
  FD3 decides.
- **Proposed spec change.** "The final URL of a fetch, after redirects, is looked up in the visited set too. If it is
  there, the manifest is not used a second time."
- **Vectors.** `resolution.json`: `redirect-to-a-manifest-that-is-held`, `redirect-to-an-ancestor`.

### FD17. The order of resolution is not stated

- **Evidence.** §3.6 gives no order in which the entries of a `manifests` block are resolved. The example
  `examples/scenario6-federation-resolution/README.md` orders them by relationship ("foundation before child,
  archive last"). With a limit of 50 the order decides which manifests are read.
- **dkcp.** Declaration order, level by level: every entry of the primary manifest, then the entries of the first
  source that is followed, and so on. Results are returned in that order whatever order the fetches finish in.
- **Proposed spec change.** "Entries are resolved in declaration order, breadth first." Or state the order by
  relationship as normative.
- **Vectors.** `resolution.json`: `count-limit-counts-attempts`, `diamond-is-fetched-once` (the first declarer in
  declaration order holds the manifest).

---

## Version pins

### FD5. The comparison is underspecified for all three policies

- **Evidence.** `SPEC.md:762`: "Semver version". `:1035-1037`: `exact` "MUST equal", `minimum` ">= (semver
  comparison)", `compatible` "Remote major version must match `version_pin`'s major version". Not said: whether
  `exact` is text equality or Semantic Versioning precedence (`1.0.0+a` and `1.0.0+b`); whether `compatible`
  accepts a version lower than the pin (`2.0.0` for a pin of `2.1.0`); what `compatible` means for major version 0;
  what happens when the pin or the remote `version` is not a Semantic Versioning version, or `version` is absent.
- **dkcp.** Semantic Versioning 2.0.0 exactly, for the grammar and for precedence; numbers are compared as
  numbers of any length. `exact` is equal precedence, so build metadata is ignored. `minimum` is precedence `>=`.
  `compatible` is the text of `:1037` and no more: the same major version, a lower minor included. A pin that is
  not a version is `version_pin_invalid`; a remote `version` that is absent or not a version is
  `version_pin_unverifiable`. Neither counts as satisfied.
- **Proposed spec change.** "Versions are compared by Semantic Versioning 2.0.0 precedence." `compatible`: "same
  major version and not lower than the pin; for major version 0, the same minor version" (the caret rule). State
  the outcome for a value that is not a version.
- **Vectors.** `version-pin.json` (all); open: `compatible-lower-minor`, `compatible-major-zero`,
  `compatible-prerelease-same-major`, `compatible-prerelease-of-the-pin`, `exact-build-metadata-differs`,
  `exact-build-metadata-on-one-side`, `pin-not-semver-same-text`, `version-build-leading-zero-allowed`, and the
  values that are not versions: `pin-two-parts`, `pin-v-prefix`, `pin-leading-zero`, `pin-range-syntax`,
  `pin-empty-prerelease`, `version-absent`, `version-two-parts`, `version-v-prefix`,
  `version-leading-zero-in-prerelease`, `version-surrounding-space`.

### FD6. A pin is advisory, and an unknown policy widens it

- **Evidence.** `SPEC.md:1041-1042`: "Version pin mismatch produces a WARNING, never an error. KCP is advisory".
  `SPEC.md:763`: "Unknown values MUST be treated as `compatible`." So `version_policy: exakt` with a pin of
  `2.1.0` accepts `2.3.0`, which the author meant to refuse.
- **dkcp.** Two readings, chosen by the consumer.
  1. *A pin is a warning* (the default). The source resolves and carries the outcome (`Source.Pin`). An unknown
     policy is `compatible`, as `:763` says.
  2. *A pin is enforced* (`Options.EnforcePins`). A source whose pin is not satisfied ends in
     `version_pin_not_satisfied` and its manifest is withheld. A `version_policy` that was written and is not one
     of the three values is read as `exact` (`Pin.Enforced`). An absent policy was not written and stays
     `compatible`. `PinResult.Policy` names the policy that was used, and `Pin.Declared` keeps the written text.
- **Rule.** `:1041-1042` and `:763` for the first reading. R3 for the second: under enforcement a pin limits what
  is loaded, and a limiting field that is written and cannot be read takes its most restrictive value. This goes
  against `:763` for a consumer that enforces.
- **Proposed spec change.** "A consumer MAY enforce a pin. A consumer that enforces pins MUST treat an unknown
  `version_policy` as `exact`." A validator already warns about the unknown value.
- **Vectors.** `version-pin.json`: `unknown-policy-is-compatible`, `unknown-policy-misspelt-exact` and its pair
  `unknown-policy-misspelt-exact-enforced`, `unknown-policy-enforced-same-version`,
  `unknown-policy-wrong-case-enforced`, `absent-policy-enforced-is-the-default`, `known-policy-enforced-unchanged`;
  `resolution.json`: `version-pin-mismatch-is-a-warning`, `version-pin-enforced-by-the-consumer`,
  `version-pin-unknown-policy-is-compatible`, `version-pin-unknown-policy-enforced`,
  `version-pin-is-checked-against-the-mirror`.

### FD20. A field of an entry that is written and says nothing. Extends FD6 and FD9

- **Evidence.** `SPEC.md:762-763`: `version_pin` and `version_policy` are strings. `SPEC.md:763`: "Unknown values
  MUST be treated as `compatible`." `SPEC.md:814`: "a sub-manifest whose `temporal.superseded_by` references another
  `manifests[]` entry". No text says what `version_pin: ["2.1.0"]`, `version_pin: ""`, `version_policy: [exact]`,
  `version_policy: ""` or `superseded_by: [new]` means. Read as "not set", each removes a limit its author wrote:
  any version satisfies the entry, or the older source is served beside its successor.
- **dkcp.** Such an entry is not fetched. It ends in `entry_malformed`, with the cause `version_pin_unreadable`,
  `version_policy_unreadable` or `superseded_by_unreadable`, whether pins are enforced or not. A text of white space
  is empty. `null` is the absence of a value, as everywhere in a manifest. A text that can be read keeps its
  reading: a pin that is not a version is `version_pin_invalid` (FD5), a policy outside the vocabulary is `compatible`
  and `exact` under enforcement (FD6), a successor no entry has supersedes nothing (FD9). `superseded_by` is part of
  the temporal filter, so with `include_all_temporal` it is not asked for, like the bounds. The entry can still be
  the successor of another: that rests on its window only.
- **Rule.** R3: a limiting field that is written and cannot be read takes its most restrictive reading, and for an
  entry that is "do not fetch". An empty `version_policy` can be called an unknown value of `:763`; dkcp does not,
  because it names no policy, and the default would widen the pin without a trace.
- **Proposed spec change.** In §3.6: "A field of an entry that is present and is empty, or not of the type this table
  gives, makes the entry invalid. A resolver MUST NOT fetch an invalid entry."
- **Vectors.** `declared-entries.json`: `version-pin-not-text`, `version-pin-empty`, `version-pin-null-is-absent`,
  `version-policy-empty`, `version-policy-not-text`, `version-policy-unknown-is-read`, `superseded-by-not-text`,
  `superseded-by-empty`, `superseded-by-unreadable-with-the-filter-off`.

### FD22. The pins of several entries that name one manifest

- **Evidence.** `SPEC.md:1027`: "A `manifests` entry MAY declare a `version_pin`"; `:1028`: when it is present it is
  compared. `SPEC.md:940-942`: a manifest is fetched once for the whole session. Two entries can name one manifest
  with different pins, in one block or in the blocks of two manifests. Nothing says which pin counts.
- **dkcp.** All of them, in any order. The pin of an entry that was not read itself (`already_resolved`, `cycle`) is
  compared with the version its holder read, and reported at that entry. Without enforcement nothing else changes.
  Under `Options.EnforcePins` one pin that does not hold withholds the manifest from every entry that names it: the
  entry with the pin ends in `version_pin_not_satisfied` with its own pin code as the cause, and the others in the
  same state with the cause `version_pin_of_another_entry`. An entry names a manifest by its `url`, or by the URL its
  redirect ends at.
  1. *Order.* The entries of a level are compared before the next level is built, so the entries of a manifest
     withheld there are not read. Which state an entry gets does not depend on where it stands in the block.
  2. *A pin further down.* The manifest has been read, and its own entries too, when a pin one or more levels below
     it is found. It is withheld then. The sources it declared keep their state: they are manifests of their own,
     and undoing them could remove the entry whose pin is the reason. `Source.Parent` leads to the withheld one.
  3. *A cycle.* An entry that names an ancestor stays a `cycle` and its pin counts for the ancestor. An entry that
     names the primary manifest has its pin compared and reported; the primary manifest is the caller's and is not
     withheld.
  4. *An entry that is not acted on* (outside its window, not followed, past a limit) has no say: a pin in a manifest
     the caller does not follow cannot take a source from the primary manifest.
- **Rule.** R3: a pin that is enforced limits, and two limits on one manifest both hold.
- **Proposed spec change.** "The pin of every entry that names a manifest is compared with the version that was read.
  A consumer that enforces pins uses the manifest only when all of them are satisfied."
- **Vectors.** `resolution.json`: `pin-of-a-second-entry-for-one-manifest`, `pin-of-a-second-entry-enforced`,
  `pin-of-a-first-entry-enforced`, `pin-further-down-enforced`. Test `TestReviewPinsDoNotDependOnOrder`: every order
  of five entries, with each of them, and one a level down, as the one whose pin does not hold.

---

## Local mirrors and signatures

### FD7. `local_mirror`: four cases the resolution order does not cover

- **Evidence.** `SPEC.md:955-957`: when the file exists it MUST be loaded and "`url` is NOT fetched"; otherwise
  the parser SHOULD fetch `url`. `SPEC.md:761`: the path is "relative to this manifest".
- **dkcp.**
  1. *The file exists and cannot be used* (not a manifest, too large, a directory, a path that leaves the root).
     The file exists, so the `url` is not fetched: the source ends in `malformed`, `too_large`,
     `mirror_unreadable` or `mirror_refused`. Falling back would let a broken mirror change where the manifest
     comes from without anyone asking for it.
  2. *The entry is in a fetched manifest.* There is no local directory the path is relative to, and a remote file
     must not choose which local file is opened. The mirror is not consulted (`Source.MirrorIgnored`).
  3. *The entry is in a mirror.* A mirror is a local manifest: its own `local_mirror` is relative to the mirror
     file. An air-gapped tree resolves with no request.
  4. *No root directory is given.* No file is opened; the `url` is fetched.

  A mirror path is checked with the unit path rule and opened through `os.Root`, so a symbolic link that leaves
  the directory is refused by the operating system. The rule is on the text: a backslash, a drive letter and a
  leading `/` are refused on every system, with the same code. A `local_mirror` that breaks the rule, or that is
  not text, ends its entry in `mirror_refused`; it is never read as "no mirror", which would fetch the `url` where
  the author asked for a local file. A mirror that holds the primary manifest's own bytes is a `cycle`.
- **Proposed spec change.** Add to the resolution order: "A `local_mirror` that exists and cannot be loaded is an
  error for that entry; `url` is not fetched." "`local_mirror` in a manifest that was itself fetched over the
  network MUST be ignored." "The path MUST stay inside the directory of the primary manifest."
- **Vectors.** `resolution.json`: `mirror-is-read-and-the-url-is-not`, `mirror-absent-so-the-url-is-fetched`,
  `mirror-that-is-not-a-manifest`, `mirror-declared-by-a-fetched-manifest`, `mirror-declared-by-a-mirror`.

### FD21. An empty `local_mirror`. Extends FD7

- **Evidence.** `SPEC.md:955-957` has two cases: "`local_mirror` is present and the referenced file exists", and
  "`local_mirror` is absent or the file does not exist". `local_mirror: ""` is present and references no file.
- **dkcp.** The entry ends in `mirror_refused` with the cause `local_mirror_empty`, as a value that is not text does
  (`local_mirror_not_text`), and the `url` is not fetched: the author asked for a local file. A text of white space is
  empty. Where a mirror is not consulted, in a fetched manifest or without a root directory (FD7), the value is not
  looked at and `Source.MirrorIgnored` is set, as for any mirror.
- **Rule.** FD7, and finding L10: an empty text was written.
- **Proposed spec change.** "An empty `local_mirror` is invalid. The entry is not fetched."
- **Vectors.** `resolution.json`: `mirror-path-empty`.

### FD8. Where the signature envelope of a fetched manifest is

- **Evidence.** `SPEC.md:4579-4580`: "for an HTTP(S) manifest, at the manifest URL with `.sig` appended". Appended
  to the URL text, `https://example.com/k.yaml?ref=v2` gives `…?ref=v2.sig`, a query value, and
  `https://example.com` gives `https://example.com.sig`, another host. The text does not say which URL is meant
  after a redirect, or what a failed request for the envelope means. `SPEC.md:4530` has the tier `unsigned` for
  "No signature".
- **dkcp.** `.sig` is appended to the path of the URL the manifest bytes came from (the URL after redirects, which
  is also the origin of `:4541`); the query is kept as a query. For a mirror it is the file beside the mirror. The
  package verifies nothing: it returns the bytes of the envelope, its place and one of three states.
  `signature_found`; `signature_absent` for 404 or 410, or no file; `signature_unavailable` for every other failure
  (a timeout, a 500, an envelope over 64 KiB). "Unavailable" is not "unsigned": the tier would rest on a guess.
- **Proposed spec change.** "The envelope URL is the manifest's final URL with `.sig` appended to its path." "A
  response other than 200, 404 or 410 for the envelope means the signature state is unknown; the manifest MUST NOT
  be rendered as `unsigned` on that basis."
- **Vectors.** `url-identity.json`: `query-kept`, `empty-path-is-root`; `resolution.json`:
  `signature-is-looked-for-at-the-final-url`, `signature-absent`, `signature-unavailable-is-not-absent`,
  `mirror-signature-is-the-file-beside-it`.

---

## The declared entries

### FD9. Supersession between entries: chains, a cycle and an unreadable bound

- **Evidence.** `SPEC.md:814-818`: an entry is excluded when its `superseded_by` names an entry "that is *itself
  temporally included*". `:839` and C18 (`:4781-4782`): a cycle is a manifest error. RFC-0021:151-152: an unknown
  successor does not supersede. Not said: whether "temporally included" for the successor means its window only or
  also that it is not superseded in turn (a chain a → b → c); what a consumer does with a cycle it is handed; what
  an unreadable bound means.
- **dkcp.** Only the successor's own window is asked, as the text says: in a chain where b is superseded by c, a
  is still excluded by b. No recursion is needed, so a cycle cannot loop: in a cycle of two, both are excluded, and
  an entry that names itself is excluded. That is the restrictive reading of an invalid block. A bound that cannot
  be read as a date makes the entry inactive (`inactive_window`). A successor named by a duplicated id is the first
  entry with that id. The effective date is a parameter; with none, `Declare` refuses (`instant_invalid`) and never
  reads the clock.
- **Rule.** R3 for the unreadable bound and the cycle; R1 for the duplicated id; C18 (a) and (f) for the date.
- **Proposed spec change.** Say that the successor's own window decides; say what a consumer does with a cycle
  (every entry on it is excluded).
- **Vectors.** `declared-entries.json`: `chain-of-three`, `chain-with-an-expired-middle`, `superseded-by-itself`,
  `cycle-of-two`, `bound-not-a-date`, `temporal-not-a-mapping`, `superseded-by-a-duplicated-id`,
  `as-of-not-a-date`.

### FD10. What a consumer does with an invalid entry

- **Evidence.** `SPEC.md:755-756`: the id MUST match the pattern and be unique; the url MUST use HTTPS. These are
  validator rules. No text says what a resolver does with a manifest that breaks them, and a resolver is often run
  on a manifest nobody validated.
- **dkcp.** The entry is not fetched and ends in its own state; the other entries are resolved. The first entry
  with an id keeps it and a later one is `duplicate_id`. An id outside the pattern, or none, is `id_invalid`. A
  `url` that is absent or cannot be parsed is `url_invalid`; one that is not `https` is `url_not_https`. For the 15
  upstream fixtures with a `manifests` block, an entry is refused exactly in those the validator rejects.
- **Rule.** R1.
- **Proposed spec change.** "A resolver MUST NOT fetch an entry that is invalid by this table. Of two entries with
  one id, the first is used."
- **Vectors.** `declared-entries.json`: `duplicate-id-first-wins`, `id-outside-the-pattern`, `id-missing`,
  `url-not-https`, `url-missing`, `url-relative`, `invalid-id-comes-first`.

### FD13. An unknown `relationship` and the floor of C21

- **Evidence.** `SPEC.md:778`: "Unknown `relationship` values MUST be silently ignored." C21 (`SPEC.md:4798-4802`):
  on a `governs` edge with `propagate_to_governed: true`, the governing manifest's attestation requirements are a
  floor. So `relationship: Governs`, ignored, drops a floor the author declared.
- **dkcp.** The entry is still resolved. Its relation is `unknown`, and the two questions a consumer asks have two
  answers: `Relation.Governs()` is false (an unknown value grants nothing that `governs` grants) and
  `Relation.MayGovern()` is true (the floor of C21 is applied). The written text is kept.
- **Rule.** R3, in both directions.
- **Proposed spec change.** "For C21, an entry whose `relationship` is not one of the defined values MUST be
  treated as `governs`." Or: a validator error for an unknown value, since the field is not free text.
- **Vectors.** `declared-entries.json`: `relationship-outside-the-vocabulary`, `relationship-wrong-letter-case`,
  `relationship-absent`.

### FD14. `context` and `archive`: how labels are compared, and who decides to skip

- **Evidence.** `SPEC.md:872-876`: `context` is "an advisory selection hint"; an agent in a known environment
  "SHOULD select only the entries whose `context` list contains its environment", and one with no environment "MAY
  traverse every entry". `SPEC.md:878`: an empty list is "an entry valid in no environment". `SPEC.md:776`: "Agents
  MAY skip" an archive. Not said: whether labels are compared with case (`Prod` and `prod`), and what a `context`
  of the wrong type means.
- **dkcp.** Both are the caller's choice. With `Options.Environment` set, an entry whose `context` does not hold
  that exact text is `skipped_context` and is not requested; with none, `context` filters nothing. Labels are
  compared exactly, byte for byte. An empty list matches no environment, as `:878` says, and so does a
  `context` that is not a list of strings. `Options.SkipArchive` gives `skipped_archive`; the default reads an
  archive.
- **Proposed spec change.** "Labels are compared exactly." State what a `context` that is not a list of strings
  means to an agent that selects.
- **Vectors.** `declared-entries.json`: `context-selects`, `context-without-an-environment`, `context-empty-list`,
  `context-label-outside-the-vocabulary`, `context-is-case-sensitive`, `archive-read-by-default`,
  `archive-skipped-on-request`; `resolution.json`: `skipped-by-context-is-not-requested`.

### FD15. An id names an entry of one manifest, not a manifest of the session

- **Evidence.** `SPEC.md:755`: the id is unique "within this manifest's `manifests` block". `SPEC.md:4120`:
  `source_manifest` is "the `manifests[].id` value of the sub-manifest the unit came from". With more than one hop,
  two manifests may use one id for two URLs, or two ids for one URL, and unit ids repeat across manifests.
- **dkcp.** A source is identified by its position in the result, with the position of the source that declared
  it; its id is local to that declaring manifest. Units are returned per source and are never merged or compared
  across sources. Nothing in a fetched manifest changes the primary manifest: a test reads the primary before and
  after a session with a source that declares the same project, the same unit ids, other defaults and another
  `trust` block.
- **Proposed spec change.** For more than one hop, define `source_manifest` as a path of ids from the primary
  manifest, or keep it defined for `declared` scope only and say so.
- **Vectors.** `resolution.json`: `unit-ids-are-not-merged`, `two-ids-one-url`.

---

### FD24. A declaration nobody can read

- **Evidence.** `SPEC.md:755-756`: an entry has a REQUIRED `id` and `url`. `manifests: ["https://b.example/k.yaml"]`,
  or a `manifests` that is a mapping, declares something and has neither. No text says what a resolver does with it.
  The same gap exists for a composition (K17).
- **dkcp.** The entries that can be read are resolved. The others have no source, because they have no id and no url
  to report; they are counted in `Declared.Unreadable` and `Result.Unreadable` (`entry_unreadable`), one for a
  `manifests` that is not a list, for the primary manifest and for every resolved source. The number is apart from
  `Omitted`, which counts sound entries past a limit. `validate` reports each with its position
  (`list_entry_malformed`, `wrong_type`). `Entry.Index` counts the entries that could be read; `Entry.Line` is the
  position in the file.
- **Rule.** R1: the recovery is to drop the entry, and it is reported.
- **Proposed spec change.** "An entry that is not a mapping is ignored. A resolver reports that the block was not
  read in full."
- **Vectors.** `declared-entries.json`: `entry-that-is-not-a-mapping`, `manifests-that-is-not-a-list`.

## The request

### FD19. An answer that is not a manifest

- **Evidence.** `SPEC.md:3695-3700`: a file whose `project` or `units` is absent or empty MUST be rejected. That is a
  rule for a parser of a file. §3.6 and §14.3 speak of a fetch that fails and of size and time, and not of a fetch
  that gives another document. A server that answers 200 with `{"error": "not found"}` is common.
- **dkcp.** The source ends in `malformed`, for a fetch and for a mirror, with the code `validate` gives as the cause:
  `project_missing`, `units_missing`, `units_empty`, or `list_entry_malformed` when no entry of `units` can be read.
  Read as a manifest, such an answer would be a source that has nothing to say. For an empty `units` list upstream's
  fixture `edge-cases/valid-empty-units` expects `valid: false` and its note accepts a warning too; `validate` reports
  an error, and so does this. A manifest with includes may have no units (K18). The other errors of §7 (a unit with
  no `path`, a repeated id) do not end the source: its units are there, and the caller validates or tiers it.
- **Proposed spec change.** In §14.3: "A response that §7 requires a parser to reject is a failed fetch."
- **Vectors.** `resolution.json`: `answer-that-is-not-a-manifest`, `manifest-that-only-composes`.

### FD25. What a redirected request carries. Extends FD11 and FD12

- **Evidence.** `SPEC.md:4010-4014` gives rules for the address and the scheme. Nothing says what a request after a
  redirect may carry. A common HTTP client sends the URL it was redirected from, with its query, as `Referer`, and
  sends user information in the target URL as `Authorization`. A query can hold an access token, and it would go to
  whatever host the redirect names.
- **dkcp.** A redirected request has no `Referer`. A redirect to a URL with user information is not followed: the
  source is `refused_redirects` with the cause `redirect_user_information`, and nothing is sent to the target. The
  client of `federation/netguard` and `HTTPFetcher` each hold both rules.
- **Proposed spec change.** In §14.3: "A request that follows a redirect MUST NOT carry a referrer or a credential. A
  redirect to a URL with user information MUST be refused."
- **Vectors.** None in JSON: the behaviour is in headers. Tests `TestReviewRedirectSendsNoReferrer`,
  `TestReviewRedirectWithUserInformationIsRefused` and `TestReviewRedirectCarriesNothingOver` (`netguard`).

### FD26. A federated manifest that composes

- **Evidence.** `SPEC.md:4755`: "When a `composition` block is present, resolves all includes/overrides/excludes
  before trust tiering". That is a rule for a renderer that holds the composing file. For a manifest reached through
  `manifests` nothing says who resolves the includes, what a relative `source` is relative to when the file came from
  a URL, or whether an include counts against the limit of 50 manifests.
- **dkcp.** `federation` does not read includes. The source resolves, `Source.Units` has the units the file declares
  itself, and `Source.Diagnostics` has the warning `federation_composition_not_read` when the block has includes or
  cannot be read. A source with no units of its own is then not taken for one that has nothing to say.
- **Proposed spec change.** Say whether a resolver composes a federated manifest. If it does: the base of a relative
  `source` is the final URL of the manifest, and every include counts against the limits of the session.
- **Vectors.** `resolution.json`: `manifest-that-only-composes`. Test `TestReviewCompositionIsReported`.

### FD11. No cache, no conditional request, no media type, no `User-Agent`

- **Evidence.** `SPEC.md:760`: "Agents MAY use this for cache freshness decisions" is all the spec says about a
  cache for manifests. There is no cache directory, no lifetime per `update_frequency` value, no `ETag` or
  `If-None-Match`, no rule for a stale copy when the fetch fails. `RFC-0003:411` leaves `cache_remote_manifests` as
  an open question. No media type is registered or named for `knowledge.yaml`, and no request header is specified.
- **dkcp.** No cache: every session fetches. `update_frequency` is passed on and decides nothing. A request is a
  `GET` with one header, `User-Agent: kcp-client`, a fixed text with no version and no detail of the caller. No
  cookie is kept or sent, no credential, no referrer. The `Content-Type` of the answer is recorded and not judged:
  the bytes decide whether it is a manifest. A body with a `Content-Encoding` the request did not ask for is
  refused, because the digest and the signature cover the manifest's bytes (R6).
- **Proposed spec change.** Either define the cache (lifetime per `update_frequency` value, validators, what a
  consumer does when a refresh fails and how that interacts with `version_pin` and signatures) or say that the
  field is a hint with no defined behaviour. Name a media type. Say that a manifest is served without a content
  coding the client did not request.
- **Vectors.** None in JSON: the behaviour is in headers. Tests `TestHTTPFetch`, `TestHTTPOtherContentType` and
  `TestHTTPContentCoding` in `federation/http_test.go`.

### FD12. HTTP status, redirects, `auth` on an entry and `on_failure`

- **Evidence.** `SPEC.md:952`: "A timed-out fetch is treated as a network error." `SPEC.md:958`: "If the URL fetch
  fails, apply `on_failure` behaviour from `external_depends_on` entries that reference this manifest." No text
  says which answers are a failure, how many redirects are followed or whether a redirect may leave HTTPS.
  `SPEC.md:759`: an entry's `auth` block is "for fetching this specific manifest", with no rule for where the
  credential comes from or which host may receive it after a redirect.
- **dkcp.** Only a 200 is a manifest. 404 and 410 are `not_found`, 401 and 403 are `unauthorized`, every other
  status is `fetch_failed` with the status as the cause. At most five redirects, each to an `https` URL, each
  address checked when the connection is made; a refusal is `refused_scheme`, `refused_redirects` or
  `refused_address`, and a TLS failure is `refused_tls`. A body that ends before its declared length is
  `fetch_failed` and is never parsed. No credential is sent: `auth` and `agent_identity` are passed on to the
  caller. One source that fails never fails another. `on_failure` belongs to the units that depend on a source;
  the resolver reports the state and does not apply it.
- **Proposed spec change.** A short list in §14.3: 200 only; the number of redirects; every hop HTTPS and
  address-checked; a credential is never sent to a host other than the one in `url`.
- **Vectors.** `resolution.json`: `one-failure-does-not-fail-the-others`. Tests `TestHTTPStatuses`,
  `TestHTTPRedirectLimit`, `TestHTTPRedirectToPlainHTTP`, `TestHTTPRedirectToARefusedAddress`,
  `TestHTTPBodyCutMidway` and `TestHTTPTLSFailures`.

### FD18. What the fetch timeout covers, and a body that ends early

- **Evidence.** `SPEC.md:951-952`: "Parsers MUST enforce a timeout on remote manifest fetches. RECOMMENDED
  default: 10 seconds. A timed-out fetch is treated as a network error." The text does not say what the timeout
  covers: the connection, the response header or the whole body. It follows that it does not say what a response is
  that is complete after the timeout. That case is real. A server can send the start of a body, stall, and end
  the body cleanly at the moment the client gives up; the client then reads a response that is complete as far as
  HTTP can tell, with no error, after its time has passed. Nothing in §3.6 or §14.3 says that a manifest must
  arrive whole either. HTTP declares the length of a body in two ways, a `Content-Length` and the last chunk of a
  chunked body. A server, or an intermediary in front of it, that sends no `Content-Length` and ends a short body
  with its last chunk has sent a complete response, and the first lines of a YAML manifest are a manifest.
- **dkcp.** The timeout covers one fetch from the request to the last byte of the body, for the manifest and
  separately for its signature file. The deadline is checked again when the body has been read, by the fetcher and
  by the walk: a response that is complete after it is `timed_out`, is not parsed, and nothing of it is kept or
  followed. A session that was cancelled, or whose own deadline passed, at that moment ends the source in
  `cancelled`: the end of the session wins over a response. A signature file that is complete after the deadline
  is not used as the envelope and is not read as absent; the signature is `signature_unavailable`. A body shorter
  than its `Content-Length`, and a chunked body without its last chunk, are `fetch_failed` with the cause
  `body_incomplete`, and the part that arrived is never parsed. A body with no declared length that ends cleanly
  and early cannot be told from the body that was meant, by any client. The fetch does not detect it. A signature
  over the bytes or a pinned digest does, and `federation` returns the digest of the bytes and the envelope for
  that purpose; it decides no trust.
- **Proposed spec change.** In "Fetch timeout": "The timeout covers the whole fetch, from the request to the last
  byte of the body. A response that is complete only after the timeout is a timed-out fetch and MUST NOT be used."
  In "Fetch limits": "A body that ends before the length the response declares MUST NOT be parsed." A note in §16
  that an unsigned manifest fetched without a pinned hash has no protection against a body that was cut short.
- **Vectors.** `resolution.json`: `response-complete-after-the-timeout`, `envelope-complete-after-the-timeout`.
  Tests `TestHTTPCleanEndAfterTheDeadline`, `TestResolveLateResponseIsNotUsed`,
  `TestResolveCancelWinsOverALateResponse`, `TestHTTPSlowServer` and `TestHTTPBodyCutMidway`.

---

## The upstream suite

### FD16. The suite has no federation resolution. Adds to C1, C5 and V6

- **Evidence.** 15 upstream fixtures have a `manifests` block, with 19 entries. All are judged as documents:
  valid or not, counts, values. `edge-cases/federation-cycle` holds manifest A only, and its comment describes B;
  `edge-cases/federation-diamond` holds A only and describes B, C and D; `level3/valid-federation-local-mirror`
  names a mirror file the suite does not hold. Two federation fixtures have no expected file
  (`edge-cases/valid-federation-version-pin-mismatch`, `level3/valid-federation-version-pin`), and
  `level3/valid-with-freshness-and-capabilities` has a `url` that is not HTTPS under a name that says valid (V6).
  No fixture has an entry with a `temporal` block, a `context` or a redirect.
- **dkcp.** `TestConformanceFederationUpstream` reads every one of the 15 and asserts the state of each entry: 15
  `active`, 1 `id_invalid`, 1 `duplicate_id`, 2 `url_not_https`. `TestConformanceFederationUpstreamResolution`
  resolves them against the manifests their comments describe, written out in the test and served from memory, and
  resolves the corpus example `scenario6-federation-resolution` against the mirror files it ships.
- **Proposed spec change.** A resolution family in the suite: a directory per case with the primary manifest, the
  remote manifests by URL and the expected state of each entry. The format of `resolution.json` is offered for it.
- **Vectors.** `resolution.json` (47 sessions).
