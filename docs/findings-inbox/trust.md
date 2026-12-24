# Findings from the `trust` package

Found while implementing the allowlist, the trust tier and the serving decision from `SPEC.md` §16.2, §16.2a,
§16.2b, §16.3, §3.12 and §4.21.2, RFC-0018 §4.1 and §9, RFC-0019, RFC-0032 §5 and RFC-0033 §5 to §8, at tag
`v0.34.0`. The findings are in the register, [`../spec-findings.md`](../spec-findings.md), section 5, as the table
"Trust tier and serving: TR1 to TR29". This file keeps the full evidence for each.

Line numbers are those of the tag. `RFC-0018`, `RFC-0032` and `RFC-0033` are the files
`RFC-0018-Trusted-Render-Pipeline.md`, `RFC-0032-Signature-Envelope-and-Algorithm-Registry.md` and
`RFC-0033-Hybrid-Post-Quantum-Signature-Registration.md`. "Reference" is upstream's `cli/src/render.ts`, read only
to learn the allowlist file format and to explain a difference that was already found. "C13", "C22" and so on are
the conformance clauses of SPEC.md §16.5; "C3 of the findings" is the finding of that name in `spec-findings.md`.

**What held.** All 28 upstream serving cases pass with no exception list (`TestConformanceServing`). The tier
rules of §16.2a and §16.2b could be written from the text: allowlist binding on three strings, the determining
candidate, the quantum-safe pin and its pseudo-code in RFC-0033 §6.3, the three caps. No fixture and the spec text
disagreed in a way that made a case impossible to pass. The findings are of three kinds: the allowlist file has no
schema, so a reader that is lenient turns a restriction into a grant; several statements exist in two versions;
and most of the MUSTs of these sections have no fixture.

| # | Finding | Kind | Relation to T1 to T9, SG1 to SG11 |
|---|---|---|---|
| TR1 | The allowlist has no schema: unknown members, value types, `version`, limits | silent | the content of T5 |
| TR2 | `scope` is written two ways, and a lenient reader turns the wrong one into a key for every origin | RFC example and RFC format disagree | adds to T5 |
| TR3 | A key with no scope and the origin evidence cap; the order of signatures decides the tier | text and reference disagree; the fixtures are read two ways; the determining rule follows the envelope's order | confirms T5, decides it |
| TR4 | The pin asks for "a key scoped to that origin"; the binding rule and RFC-0033 ask for standing | spec states two things | new |
| TR5 | Unknown origin: three statements, and `unknown` is a value an origin can also have | spec and RFC disagree | new |
| TR6 | Origin normalisation is one parenthesis | silent | new |
| TR7 | "Only a verified candidate" is stated; nothing tests the entry that was not checked | fixture missing | new |
| TR8 | A shared component key seen by a verifier | open in RFC-0033 §13, fixture missing | new |
| TR9 | One key id twice on the allowlist | silent | adds to T5 |
| TR10 | Two reason codes for some twenty outcomes | silent | instance of C3 of the findings and of SG10 |
| TR11 | The kind gate: the spec has a grant, the reference and the fixture have none | spec, reference and fixture note disagree | adds to T9 (`load_eligible` has two meanings) |
| TR12 | Whether an eligibility grant counts below `trusted` | silent | new |
| TR13 | What a manifest says about its own signature: `signing.enabled`, `signing.key_id` | spec states two things | adds to T1 (`:3471`) and SG2 |
| TR14 | The serving binding: details the matching rule leaves open | silent | new |
| TR15 | The serving fixtures: one field read two ways, and a `reads` under a refused startup | defect in the suite | instance of C4 and C5 of the findings |
| TR16 | "Served" and "load-eligible" are two things with one name in the suite | editorial | adds to T9 |
| TR17 | MUSTs of these sections that no fixture tests | fixtures missing | instance of C1 to C3 of the findings |
| TR18 | An IPv4-mapped IPv6 address is a second name for a pinned address | silent | adds to TR6 |
| TR19 | A message that names a URL can show the credentials in it | silent; C22 requires the name | new |
| TR20 | Whether C22 asks for its warning below `trusted` | spec states two things | adds to TR14 |
| TR21 | A home directory in an ssh remote is a second name for a repository | silent | adds to TR6 |
| TR22 | A unit whose `path` is the manifest or its envelope | silent | new |
| TR23 | A pin made by an entry that has no `key_id` to name | silent | adds to TR1 |
| TR24 | A rollback history named by `key_id`, which is not signed | silent | adds to T3 |
| TR25 | The record of two maxima is a manifest that never existed | correction | corrects T3 |
| TR26 | Several valid signatures, and a history for one of them | silent | adds to T3, TR3 |
| TR27 | Several manifests from one origin with one key | silent | adds to T3 |
| TR28 | A `version` or `updated` that cannot be compared | silent | adds to T3 |
| TR29 | What a comparison of versions and dates does not see | limit | adds to T3 |
| — | Raw bytes; a hint for the two usual causes of a failed signature | confirmed by tests | confirms T1, T2, R6 and SG1 |
| — | Expiry, revocation and the rollback check as opt-in policy | implemented | implements the three parts of T3 |

Proposed cases for the findings are in `conformance/proposed/vectors/trust/`: 44 cases in the layout of the
serving fixtures, run by `TestConformanceProposedTrust`, and vector files for pure functions,
run by the tests in `trust/vectors_test.go`. T4 (content hash), T6 and T7 (federation) and T8 (attestation) are outside this
package, except that the serving decision uses the `integrity` package and adds one point to T4 (below).

---

## The allowlist format as implemented

The file is `~/.kcp/trusted-keys.yaml`. The format below is what RFC-0018 §9 (`RFC-0018:666-688`), RFC-0032 §7,
RFC-0033 §8 and the 24 allowlist files of the serving fixtures show, with every open point decided. It is the
schema proposed for the spec section T5 asks for.

```yaml
version: 1                       # optional; only 1 is accepted
policy:                          # optional mapping
  require_quantum_safe: false    # optional YAML 1.2 boolean, default false
keys:                            # optional list, at most 1024 entries
  - key_id: "acme-2026"          # text, not empty
    algorithm: EdDSA             # optional registered name; absent or null means EdDSA
    public_key: "MCowBQ..."      # canonical base64 of the DER SubjectPublicKeyInfo
    scope:                       # optional mapping with the one member domains
      domains: ["github.com/Acme"]   # list of non-empty strings
    source_url: "https://..."    # optional note, never read
    added: "2026-06-11"          # optional note, never read
    method: jws                  # ignored (RFC-0018 §9: no implementation ever read it)
```

The file is read with a limit of 1 MiB, as one YAML document, with the reader of the `document` package (no
duplicate keys, no byte order mark, bounded aliases).

| Case | Result | Code | Grounding |
|---|---|---|---|
| No file | no allowlist: nothing has standing, nothing is pinned | — | the tier table works with an empty allowlist |
| File exists and cannot be read (also a symbolic link whose target is missing), is too large, is not YAML, is not a mapping | refused | `allowlist_unreadable`, `too_large`, `invalid_yaml`, `allowlist_not_mapping` | a trust root that cannot be read is not an empty one (reference: an empty one, `render.ts:341`) |
| Unknown member at the top level, in an entry, in `scope` | refused | `allowlist_unknown_member` | TR1 |
| Unknown member of `policy` | warning, ignored | `allowlist_policy_unknown_member` | `SPEC.md:4694`: MUST ignore, SHOULD warn |
| `version` other than 1 | refused | `allowlist_version_unsupported` | TR1 |
| `keys` not a list; an entry not a mapping; more than 1024 entries | refused | `allowlist_keys_not_list`, `allowlist_entry_not_mapping`, `allowlist_too_many_keys` | TR1, rule 5 (bounded input) |
| `key_id` twice | refused | `allowlist_duplicate_key_id` | TR9 |
| `scope` null, a list or text; `domains` not a list; a domain empty or not text | refused | `allowlist_scope_invalid` | TR2 |
| `scope` with no domains (`scope: {}`, `domains: []`) | warning; the entry has standing nowhere and pins nothing | `allowlist_scope_empty` | TR2 |
| A domain in a form no origin has (scheme, credentials, upper-case host, trailing dot or slash, `.git`, dot segments, a default port, a host outside ASCII, an unnormalised percent-encoding) | refused: no origin has that form, so the domain would cover nothing, and the pin its author meant would be missing without a word | `allowlist_scope_not_normalized` | TR6 |
| `require_quantum_safe` not a boolean (also null, `yes`, `"true"`, `1`) | refused | `allowlist_require_quantum_safe_not_boolean` | `SPEC.md:4693`: MUST assign `failed`, MUST NOT guess |
| No `key_id` or no `public_key`, or one that is not a scalar | warning; the entry matches nothing, its scope still pins | `allowlist_entry_incomplete` | `SPEC.md:4637`: matches nothing |
| `algorithm` not a registered name | warning; matches nothing, its scope still pins | `allowlist_algorithm_unregistered` | `SPEC.md:4638`: matches nothing, SHOULD warn |
| `public_key` not in the encoding of the entry's algorithm | warning; matches nothing, its scope still pins | `allowlist_public_key_encoding` | `RFC-0033:726-731`: matches nothing, SHOULD warn |
| Two entries share a component key | warning; both stay usable | `allowlist_shared_component_key` | `RFC-0033:496`: SHOULD warn (TR8) |
| An entry with no scope | note | `allowlist_entry_unscoped` | T5: a grant for every origin |
| `source_url` or `added` not a scalar | warning, left out | `wrong_type` | notes are never checked |

A refused allowlist is an error of the consumer's configuration. Every decision made with it is `failed`, with the
reasons `allowlist_invalid` and the code of the error. This generalises the one configuration error the spec
defines (`SPEC.md:4693`).

A text member takes the source text of any scalar (rule R2): `key_id: 2026` is the key id `"2026"`.

---

## TR1. The allowlist has no schema (priority 1, the content of T5)

- **Evidence.** The only trust root is shown as two examples (`RFC-0018:666-688`, and the fixtures). The spec
  cites the format as "§9" (`SPEC.md:4689`), a section of the RFC. Nothing says what a reader does with an unknown
  member, a value of the wrong type, a `version` it does not know, or a file it cannot parse. The reference reads
  the file with a YAML library and a type cast (`render.ts:341-346`): a file that is a list is an empty allowlist,
  and every member is whatever type YAML gave it.
- **Why it matters.** Every lenient reading of this file fails open. Three were probed:
  1. `scopes:` for `scope:` (one letter) is ignored, so the entry has no scope and the key is valid for every
     origin. The consumer wrote a restriction and got the widest grant the format has.
  2. `key_id: 2026` without quotes is a number under the YAML core schema; the envelope's `key_id` is the JSON
     string `"2026"`. The binding compares strings (`SPEC.md:4636`), so the entry silently matches nothing and a
     validly signed manifest is `known`. This one fails closed, and nobody can see why.
  3. A file that does not parse, or that is a list, is an empty allowlist: every pin is gone and every manifest
     from a pinned origin is `unsigned` instead of `failed`.
- **Resolution in dkcp.** The strict reader in the table above. An unknown member anywhere but `policy` refuses the
  file; types come from the schema (R2); a file that exists and cannot be read refuses.
- **Proposed spec change.** The allowlist section T5 asks for, with this schema, the rule "an allowlist that
  cannot be read as this schema is a configuration error: every tier is `failed`", and the two fixtures.
- **Fixtures.** `allowlist-unknown-member`, `allowlist-key-id-yaml-number`, `allowlist-key-encoding-mismatch`.

## TR2. `scope` is written two ways (priority 1, adds to T5)

- **Evidence.** RFC-0018 §4.1 writes `scope: ["github.com/Cantara"]` (`RFC-0018:292`). RFC-0018 §9 and every
  fixture write `scope: {domains: [...]}` (`RFC-0018:679-680`). The reference reads `entry.scope?.domains`
  (`render.ts:351`, `:404`): a list has no `domains`, so the entry pins nothing, and `entryInScope` returns true
  for it, so the key has standing at every origin. `scope: {}` and `scope: {domain: [...]}` behave the same.
- **Why it matters.** A consumer who copies the example from §4.1 believes the organisation is pinned. It is not,
  and the key they meant to confine is accepted everywhere. A field that limits is read as absent because it was
  unreadable: the opposite of rule R3.
- **Resolution in dkcp.** A `scope` that is written and is not a mapping with a `domains` list refuses the
  allowlist (`allowlist_scope_invalid`). A scope that is a mapping with no domains covers nothing: the entry has
  standing nowhere, and the reader warns (`allowlist_scope_empty`).
- **Proposed spec change.** Correct the example at `RFC-0018:292`. State that a written scope never widens: a
  scope that covers no origin gives the key standing nowhere.
- **Fixture.** `allowlist-scope-as-list`.

## TR3. A key with no scope, the origin evidence cap, and the order of signatures (priority 1, confirms and decides T5)

- **Evidence.** The text ties the cap to the scope condition: "the `trusted` tier's 'origin within key scope'
  condition is satisfiable only by `asserted` or `fetched` evidence" (`SPEC.md:4558`), and C13 speaks of "the
  `trusted` tier's scope condition" (`SPEC.md:4750`). An entry with no scope has no such condition
  (`SPEC.md:4636`). The reference caps every result with standing when the evidence is not asserted or fetched
  (`render.ts:565`), so with no `--origin` argument and no git remote it never gives `trusted` at all.
- **What the fixtures say.** Every serving case but two has an allowlist entry with no scope and no origin, and
  expects `signature_tier: trusted`. The bridge runner compares that with the tier. The CLI runner cannot, because
  its renderer says `known`, so it compares it with the signature status instead: `valid` is `trusted`,
  `unknown-key` is `known` (`runners/cli/serving_conformance_runner.ts`). The same field is asserted against two
  different things so that one suite can pass two behaviours (TR15).
- **Resolution in dkcp.** The text: the cap applies only when the standing rests on an entry with a scope. A key
  with no scope gives `trusted` at any origin, the unknown origin included. Fixtures come before reference code,
  and the bridge reading is the one that matches the field's name. `Decision.Tier` equals `signature_tier` in all
  28 cases, and the runner also checks the CLI runner's reading against `Decision.SignatureStatus`, so both hold.
- **The order of signatures (decided).** The determining candidate is "the first verified candidate with
  allowlist standing" (`SPEC.md:4639-4643`). Take an envelope with two valid signatures, one from a key
  allowlisted with a scope that covers the origin and one from a key allowlisted with no scope, and derived
  origin evidence. With the scoped key first the determining candidate rests on the origin and C13 caps the tier
  at `known`. With the other key first the tier is `trusted`. The same two signatures over the same bytes give
  two tiers.
  - The rule is in four places: the text of §16.2a, C28 (`SPEC.md:4843`), C1, which makes the choice a part of the
    render's determinism, and RFC-0033 §5.4 (`RFC-0033:506`), where it comes from.
  - The envelope is not itself signed. Whoever delivers the files can reorder its signatures and remove any of
    them. A rule that depends on the order is decided by the party being judged, and a rule that gives a lower
    tier because a second valid signature is present only invites dropping it.
  - **Rule in dkcp.** Every verified candidate is judged by itself: against the allowlist, the pins, the caps and
    the consumer's settings. The tier of the manifest is the highest tier that any one of them gives. Adding a
    valid signature never lowers the tier; removing one never raises it; every order gives the same tier, the
    same reasons and the same determining candidate.
  - **This departs from the text.** In `two-signatures-scoped-key-first` the text gives `known` and dkcp gives
    `trusted`. dkcp never gives a tier that the text does not give for one of the signatures alone, which whoever
    delivers the envelope can arrange (`TestReviewModelTier`). The doc comment of `Decide` says so.
  - **The determining candidate** is the one that gave the tier. Among several that give the same tier it is
    chosen by a preference that does not look at the position: standing before an allowlisted key out of scope
    before a key that is not allowlisted before a revoked key; then a quantum-safe algorithm (the preference of
    `SPEC.md:4640`); then fewer reasons; then standing that does not rest on the origin, so a signature more
    never adds the unit hash rule of C14; then the reasons, the `key_id`, the algorithm and the public key in
    byte order. "The lowest position among equals" was not used: it would make the reported `key_id` follow the
    order again.
  - **A revoked key** (T3) follows the same rule. Its signature gives no standing; alone it gives `failed`;
    beside another signature the other one decides and the revoked one is reported (`revoked_key_signature`). A
    publisher that signs with the old key and the new one during a rotation stays `trusted` for a consumer that
    has revoked the old key.
  - **What still follows an order,** each stated in the doc comment of `Decide` and none of it a tier: the list
    of candidates mirrors the envelope; a failing envelope is reported by its first failing signature
    (`signature.Result`); a pin is named by the first pinning entry of the consumer's own allowlist; of two units
    with one id the first is the unit (`SPEC.md` §7).
  - **Tests.** `TestDecideTierIsTheBestOfTheCandidates`, `TestDecideDeterminingCandidate`,
    `TestDecideRevokedKeyBesideAnotherSignature`, and the property test
    `TestDecideDoesNotDependOnSignatureOrder`: 600 random allowlists, origins, settings and sets of one to five
    signatures, 23,977 orders. The sets include the same signature twice, two keys under one key id, a
    signature with no key id, a manifest past its `valid_until`, and a key revoked by its id, by the key or by
    both. Every order gives the same decision, the tier is the best single signature, no removal raises it, no
    added signature adds the duty to check unit hashes, and the reversed allowlist changes only the name of the
    pinning entry. A build with the rule "first with standing" failed it on 3,410 of 17,820 orders, before the
    generator was widened.
- **Proposed spec change.** One sentence in §16.2: "An entry with no scope makes no claim about the origin, so
  origin evidence does not limit it." Then fix the reference, and let the CLI runner compare the tier. And in
  §16.2a, in place of "the first verified candidate with allowlist standing" (`SPEC.md:4639-4643`): "Each
  verified candidate is evaluated by itself. The tier of the manifest is the highest tier that any one verified
  candidate gives. A verifier MUST NOT give a lower tier because another valid signature is present, and MUST
  NOT let the position of a signature in the envelope change the tier: the envelope is not signed, so its
  signatures can be reordered and removed by whoever delivers it. The determining candidate is a candidate that
  gives that tier: a quantum-safe one when there is one, and among equals the one with the smallest `key_id` in
  byte order." The same change is needed in the three other places. C28: "Judges every verified candidate by itself
  (§16.2a); when `policy.require_quantum_safe` is `true`, a candidate that is not quantum-safe gives `known` at
  most." C1: the determining candidate is chosen without its position. RFC-0033 §5.4: a note that §16.2a replaces it.
- **Fixtures.** `scoped-key-derived-origin`, `scoped-key-derived-origin-allowed`, upstream's own cases, and for
  the order `two-signatures-scoped-key-first`, `two-signatures-unscoped-key-first`,
  `revoked-key-before-current-key`, `revoked-key-after-current-key`.

## TR4. "A key scoped to that origin" against "standing" (priority 2)

- **Evidence.** The pin requires "a valid signature from a key scoped to that origin" (`SPEC.md:4531`, `:4536`;
  `RFC-0018:285`). The binding rule gives standing to an entry that has "no `scope` or a scope covering the
  manifest's origin" (`SPEC.md:4636-4637`), and the pseudo-code of RFC-0033 §6.3 fails a pinned origin only when
  the determining candidate has no standing (`RFC-0033:573-588`).
- **The case.** The origin is pinned by entry A. The manifest is validly signed by key B, which is on the
  allowlist with no scope. By the first text B is not "scoped to that origin", so the tier is `failed`. By the
  second B has standing, so it is `trusted`.
- **Resolution in dkcp.** Standing satisfies the pin. The pseudo-code is the most precise statement, it is the
  newest, and the other reading would make a key with no scope weaker than a key with a scope.
- **Proposed spec change.** `SPEC.md:4531` and `:4536`: "a valid signature from a key with allowlist standing for
  that origin (§16.2a)".
- **Fixture.** `unscoped-key-at-pinned-origin`.

## TR5. Unknown origin (priority 2)

- **Evidence.** Three statements. `SPEC.md:4542-4544`: consumers with a non-empty allowlist "SHOULD warn (or
  refuse, in strict mode)". `RFC-0018:310-312`: consumers with a non-empty allowlist *scope* SHOULD treat the
  manifest "as at most `unsigned` with a warning" and MAY set `unknown_origin: failed`. The fixtures: a signed
  manifest with no origin and a key with no scope is `trusted`.
- **The disagreements.** "At most `unsigned`" would lower a validly signed manifest below `known`; no
  implementation does that and the fixtures forbid it. "Non-empty allowlist" against "non-empty allowlist scope":
  with no scope on the list there is nothing an unknown origin could evade. The strict mode has a name in the RFC
  and none in the spec.
- **A second point.** The renderer "records `origin: unknown`" (`SPEC.md:4543`), and the reference compares the
  origin with that word (`render.ts:349`). `unknown` is then both a state and a possible value: an `--origin
  unknown` argument is asserted evidence for an origin no scope may match, and a scope domain `unknown` can never
  be satisfied.
- **Resolution in dkcp.** An origin with no value, with evidence `none`, or with the value `unknown` is the
  unknown origin. It is never pinned, and an entry with a scope never has standing for it. When the allowlist has
  at least one scope the decision carries the warning `origin_unknown_pins_not_applied`; with
  `Options.RefuseUnknownOrigin` the tier is `failed` (`origin_unknown`). The ordinary tier rules apply otherwise.
- **Proposed spec change.** One paragraph, with the RFC's setting name, the condition "an allowlist with at least
  one scope", and "the tier is computed as usual" in place of "at most `unsigned`". Record the state apart from
  the value (`origin_evidence: none` already does it).
- **Fixture.** `unknown-origin-scoped-allowlist`.

## TR6. Origin normalisation is one parenthesis (priority 2)

- **Evidence.** "The normalized URL of the git remote named `origin`" (`SPEC.md:4541`); the RFC adds "scheme and
  credentials stripped, lowercased host, `.git` suffix removed" (`RFC-0018:303-304`). A pin is a string
  comparison against the result, so two implementations that normalise differently pin differently.
- **Not specified.**
  1. The scp-like form `git@github.com:Acme/lib.git`, which is what `git clone` over SSH writes. It has no scheme.
  2. A port. `ssh://git@github.com:22/Acme/lib` and `https://github.com:443/Acme/lib` name the place that
     `github.com/Acme/lib` names. Kept as written they are outside the scope `github.com/Acme`: not pinned.
  3. The path's case. GitHub serves `github.com/acme/lib` and `github.com/Acme/lib` as one repository, and the
     scope match is exact (`SPEC.md:4538`). A legitimate clone made with the other spelling is outside the scope:
     not pinned, and its valid signature is `known` (out of scope). The failure is on the safe side for standing
     and on the unsafe side for the pin: an attacker who strips the signature gets `unsigned`, not `failed`.
  4. Which letters "lowercased" covers. Unicode lower-casing turns U+212A (Kelvin sign) into `k`; the reference
     uses it.
  5. Whether an explicit origin is normalised. The reference takes it as written (`render.ts:318`), so
     `--origin GitHub.com/Acme` is outside the scope `github.com/Acme`: not pinned, with nothing to say why.
  6. Trailing slashes, a repeated `.git`, and whether normalising twice changes the result.
  7. Where the host ends, and what happens to a query and a fragment. An implementation that takes "the text
     after the last `@`" as the host reads `https://evil.example?@github.com/Acme/lib` as the origin
     `github.com/Acme/lib`. A manifest that Acme signed and that was fetched from `evil.example` is then inside
     Acme's scope, with tier `trusted`, and its unit files come from the other host. The first version of dkcp's
     function did exactly this; a review found it before any caller existed.
  8. Dot segments. `https://github.com/Acme/../Evil/lib` kept as written starts with `github.com/Acme/`, so the
     scope `github.com/Acme` covers it. An HTTP client resolves the segments before the request and fetches
     `/Evil/lib`. The same holds for `%2e%2e`, and in a browser for a backslash.
  9. Percent-encoding. `https://github.com/%41cme/lib` is `https://github.com/Acme/lib` (RFC 3986 §6.2.2.2).
     Kept as written it is outside the scope `github.com/Acme`, so an unsigned manifest fetched through that
     spelling is `unsigned` at a pinned place. A second review found this in dkcp.
  10. A host outside ASCII. A client maps `ｇithub.com` (U+FF47) and `github。com` (U+3002) to `github.com`
      before it connects (IDNA, UTS 46); Go's `net/http` does. Kept as written the origin is outside every scope
      of `github.com`. The same review found this.
  11. A remote that is there and cannot be read. If it becomes the unknown origin, it is never pinned (TR5), so
      every URL an implementation does not read is a way out of every pin.
  12. A URL that two clients read as two places. git takes a bracketed text as the host wherever it stands
      (`ssh://[evil.example]:@github.com/Acme/lib.git`), decodes an ssh URL before it looks for the host
      (`ssh://evil.example%2Fx@github.com/...`), and does not end the path at `#` or `?`. `host:8443/path` with
      no scheme is a port to curl and the path `8443/path` over ssh to git. `https:/github.com/Acme` is a URL to
      curl and to a browser and the scp-like form to git. A reader that follows one client gives an origin
      inside a scope to a manifest that the other client fetched from elsewhere. A third review found these in
      dkcp.
  13. Whether a reader repairs. Resolving dot segments, removing `.git` until none is left and decoding every
      escape each look harmless and each made a hole: `Acme/...git` became `Acme/..` and then left the scope;
      `Acme//../Evil` resolves one way by RFC 3986 and another on a server that merges slashes; `%40acme` and
      `@acme` were two origins for one place.
- **Resolution in dkcp.** `trust.NormalizeOrigin` reads a small set of forms exactly and gives no origin for
  everything else. It does not repair. The rule behind it: one place has one origin, and a URL that two clients
  read as two places has none.
  1. The forms: `https` and `http` URLs (credentials, port, query and fragment allowed; query and fragment
     removed); `ssh`, `git`, `git+ssh` and `ssh+git` URLs (a `?` or `#` gives no origin); the scp-like form
     `user@host:path` or `host:path`. No other scheme. With no scheme, `host:digits/path` without a user gives
     no origin, and neither does a text with no colon, which is a local path to git: an origin is not a remote.
  2. The host: ASCII, lower case, no trailing dot; an internationalised name in its `xn--` form (the mapping
     needs the IDNA tables, and the core has one dependency); an IPv6 address in the form of RFC 5952; a host
     whose last label is a number must be an IPv4 address in four decimal numbers, because `127.1`,
     `0x7f.0.0.1` and `2130706433` are `127.0.0.1` to a client.
  3. The port: a number from 1 to 65535 without leading zeros. The default port of the URL's own scheme is
     removed (443, 80, 22, 9418), as RFC 3986 §6.2.3 has it: the scheme is known here and at no later point.
     Another port is kept and makes another origin.
  4. Credentials: letters, digits, `-`, `.`, `_` and `~` only, and one `@`. Anything else gives no origin.
  5. The path: unreserved characters never encoded; a space or a byte outside ASCII always encoded, with
     upper-case digits; trailing slashes and one `.git` removed; case kept; an empty segment inside kept.
  6. No origin for: a backslash or a control character, raw or encoded; a `.` or `..` segment, also as `%2e`; a
     bracket in the path; an encoded `/`; the encoded form of a character that also stands for itself (`%40`,
     `%3A`, `%2B`); a malformed `%`; any `%` in the scp-like form, where git sends it as written; a path that
     still ends in `.git`, or in a dot segment, after one `.git` was removed; a scheme name before a single
     colon; a password in a text with no scheme.
  7. "No origin" is not "unknown origin". `trust.OriginOf` makes the origin of a URL: only an empty remote gives
     the unknown origin. A remote that is there and gives no origin is marked, and `Decide` refuses the
     manifest (`origin_not_normalized`). A manifest behind a URL this package does not read is `failed`, not
     unpinned.

  The cost is that some real URLs give no origin, such as one with a password that holds a `%`, or with a `..`
  in its path. The manifest is then `failed` with a text that says what is wrong and names the host at most (TR19),
  and the operator writes the URL in the plain form. The other choice fails without a word.

  What `NormalizeOrigin` gives is in normal form, the normal form is stable, and the result never holds a dot
  segment, a query, a backslash, a bracket in the path, an upper-case letter in the host or a byte outside
  printable ASCII. Where Go's `net/url` reads the URL it reads the same host and the same path (all fuzzed). A
  scope domain that is not in normal form refuses the allowlist. Tests:
  `TestOriginIsTheHostThatWasContacted` (25 URLs that reach another place than the scope names: never
  `trusted`) and `TestPinSurvivesSpelling` (33 spellings of a pinned place: an unsigned manifest is `failed` at
  each).
- **Still open, by decision.** The path's case and an empty segment are kept, so `github.com/acme/lib` and
  `github.com//Acme/lib` are other origins than `github.com/Acme/lib`, and on a host that folds them an
  unsigned manifest fetched through that spelling is `unsigned`, not `failed`. Folding is the server's rule and
  cannot be read from the URL. The same holds for `;param` on servlet servers.
- **Two places with one origin on a plain ssh host (decided).** `git@host:Acme/lib` is relative to the home
  directory of the login user, and `ssh://git@host/Acme/lib` starts at the root of the file system: git sends
  `Acme/lib` for the first and `/Acme/lib` for the second. dkcp gives both the origin `host/Acme/lib`. Every hosting
  service serves one repository for both, and people use both, so two origins would leave a pinned repository
  unpinned for one of them. On a host that is only an ssh account they can be two directories, and a scope written
  for one covers the other. Whoever can write in one of them has an account on that host. A consumer who needs the
  difference has no way to state it. `ssh://git@host//Acme/lib` keeps its empty segment and is another origin, also
  where the path is a file path.
- **An origin given by the caller (decided).** `Decide` compares nothing with an origin that is not in the form
  above. It refuses the manifest with `origin_not_normalized` and a text that says what is wrong. This covers
  an upper-case host and a trailing dot (both are normalised when an origin is derived from a URL, and refused
  when an origin is given with them), a scheme, credentials, a `.git` suffix, a trailing slash and dot segments.
  Compared as written, each of them is silently outside every scope and every pin.
- **Ports and empty segments (decided).** A port is a part of the origin. `git.acme.example:8443/team` and
  `git.acme.example/team` are two origins, and a scope written without a port does not cover an origin with one:
  fail closed, since another port is another service. An empty path segment is kept too (`github.com//Acme`),
  because whether `//Acme` is `/Acme` is the server's decision. The default ports 443, 80, 22 and 9418 are the
  exception to "kept and compared". In a URL the scheme says which port is the default, and `NormalizeOrigin`
  removes it. An origin has no scheme, so the value `github.com:443/Acme` may be `https://github.com:443/Acme`,
  which names the place `github.com/Acme` names, or `ssh://git@github.com:443/Acme`, which need not. Such a
  value is neither rewritten nor compared: `Decide` refuses it as not normalised, with a text that says to give
  the origin without the port, so an operator sees why the manifest is not pinned instead of a silent "outside
  scope". `NormalizeOrigin` gives such an origin only for the default port of another scheme
  (`https://host:22/x`). A scope domain with a default port refuses the allowlist
  (`allowlist_scope_not_normalized`).
- **Proposed spec change.** Move the rule into §16.2 as a numbered procedure with vectors (finding C2 of the
  findings: pure functions have no vectors), with these sentences: "A port is part of the origin. A scope
  written without a port does not cover an origin with one. The default port of the URL's scheme is removed when
  an origin is derived. An origin MUST NOT name port 443, 80, 22 or 9418; a consumer given one MUST refuse it
  and say why, and MUST NOT rewrite it. An empty path segment is kept. The path is percent-encoded as RFC 3986
  §6.2.2 normalises it. A host is ASCII; an internationalised name is its A-label. An origin is derived only
  from the URL forms the procedure lists; a consumer MUST NOT derive one from a URL with a dot segment, with
  credentials outside the unreserved characters, or with a `?` or `#` in an ssh or git URL. A URL from which no
  origin can be read is not the unknown origin: a consumer MUST refuse the manifest. An origin that a
  caller gives MUST be in this form; a consumer MUST refuse one that is not, and MUST NOT compare it with a
  scope." Decide the path's case for hosts that fold it, or say that a pin should be written in the spelling
  the host reports.
- **Vectors and fixtures.** `conformance/proposed/vectors/trust/origin-normalisation.json`, 121 vectors: 10 follow
  from the parenthesis, 111 decide a case it does not cover. The cases `origin-default-https-port` and
  `origin-not-normalized-host`. Tests: `TestDecideOriginNotNormalized`, `TestOriginProblem`.

## TR7. Nothing tests the entry that was not checked (priority 1)

- **Evidence.** The text is right: standing is for "a verified candidate" (`SPEC.md:4634`), and an unsupported
  entry "never contributes to the tier" (`SPEC.md:4658-4659`). Upstream's
  `additional-signature-unsupported-algorithm-recorded` has an unsupported entry whose key is on no allowlist, so
  it passes whether or not the verifier matches unchecked entries.
- **The attack.** An entry that is not checked carries the `key_id` and `public_key` its author wrote. The
  attacker signs the manifest with their own key at the top level and adds an entry that copies an allowlist
  entry, in an algorithm the verifier does not implement. If candidates are matched against the allowlist before
  their status is looked at, the tier is `trusted`. Two forms:
  1. The allowlist entry names an unregistered algorithm, as upstream's `allowlist-algorithm-mismatch` does. The
     copy equals it in all three strings.
  2. A runtime that does not implement the hybrid algorithm reports a hybrid additional signature as unsupported
     (RFC-0033 §4.5). The copy of a valid hybrid allowlist entry would satisfy the quantum-safe pin.
- **Resolution in dkcp.** Only a candidate with status verified, of an envelope that verified as a whole, is
  matched against the allowlist. An entry that names an unregistered algorithm matches nothing. Tests:
  `TestDecideUncheckedCandidateNeverGainsStanding`, `TestDecideNoStandingBesideAFailedCandidate`.
- **Proposed spec change.** None to the rule. Add the fixture; it is the one that separates a correct verifier
  from one that passes the suite.
- **Fixtures.** `additional-unchecked-copies-allowlist-entry`, `additional-unchecked-copies-allowlist-entry-pinned`.

## TR8. A shared component key seen by a verifier (priority 3)

- **Evidence.** "A verifier SHOULD warn when it sees that equality in one envelope, or between a hybrid allowlist
  entry and an `EdDSA` allowlist entry. Whether it should refuse is open question 4" (`RFC-0033:496-498`,
  `:1275`). The spec section does not carry the sentence. No vector has a verifying envelope with a shared key.
- **Resolution in dkcp.** A warning in both places, and no change to the tier: `shared_component_key` on the
  decision, `allowlist_shared_component_key` when the allowlist is read. The check covers any shared component:
  the Ed25519 key of a hybrid key used as an `EdDSA` key, the same key under two ids, two hybrid keys with one
  component in common.
- **Proposed spec change.** Carry the SHOULD into §16.2a and close the open question as "warn": refusing would
  make a verifier fail a manifest for a property of keys it may not even use.
- **Fixture.** `envelope-shared-component-key`.

## TR9. One key id twice (priority 2, adds to T5)

- **Evidence.** The spec says the allowlist "maps `key_id` to public keys" (`SPEC.md:4534`) and RFC-0032 speaks
  of "the allowlist entry with that `key_id`" (`RFC-0032:509`). Both assume one entry per key id; neither says so.
  The reference takes the first entry that equals the candidate in three fields (`render.ts:505`), so two entries
  with one key id and two keys are both valid.
- **Why it matters.** The key id is what an operator reads in a report and in a pin failure
  (`quantum_safe_signature_required` names it). With duplicates the name no longer identifies a key, and the RFC-0022
  signer pin (`expected_signer`, a key id) is satisfied by either.
- **Resolution in dkcp.** A duplicate `key_id` refuses the allowlist (`allowlist_duplicate_key_id`).
- **Proposed spec change.** "`key_id` is unique in the file" in the allowlist section. Rotation uses a new key id,
  which is what every example already does (`cantara-org-2026`, `cantara-org-2027-pq`).
- **Fixture.** `allowlist-duplicate-key-id`.

## TR10. Two reason codes for some twenty outcomes (priority 2, instance of C3 of the findings)

- **Evidence.** The spec names `origin_evidence_derived` (`SPEC.md:4561`) and `signature_not_quantum_safe`
  (`SPEC.md:4691`). It requires that a pin failure "name the `key_id`" (`SPEC.md:4681`) and that C22 "emit a
  warning naming both" (`SPEC.md:4806`), and gives neither a code. A fixture can say `failed` and never why, so a
  verifier that refuses a pinned origin for the wrong reason passes.
- **Resolution in dkcp.** Stable codes for every outcome. Failed: `allowlist_invalid`, `origin_not_normalized`,
  `envelope_not_provided`,
  `envelope_unreadable`, `manifest_model_mismatch`, `pinned_origin_unsigned`, `pinned_origin_key_not_allowlisted`,
  `pinned_origin_key_out_of_scope`, `quantum_safe_signature_required`, `origin_unknown`,
  `declared_signature_missing`, `key_revoked`, `revoked_key_invalid`, `manifest_model_missing`,
  `retrieval_url_missing`, `no_verified_candidate`, and the 21 codes of the signature package passed through. Known:
  `key_not_allowlisted`, `key_out_of_scope`, `origin_evidence_derived`, `serving_url_not_declared`,
  `serving_binding_unchecked`, `signature_not_quantum_safe`, `manifest_expired`. Per unit: `manifest_tier_failed`,
  `unit_duplicate_id`, `unit_not_in_manifest`, `kind_never_served`, `kind_unknown`, `kind_requires_grant`, `grant_without_action_scope`,
  `grant_requires_trusted_tier`, `unit_path_missing`, and the codes of the integrity package.
- **Proposed spec change.** With SG10: a short normative list of reason codes for the tier, and a `reasons` member
  in the serving fixtures. Every cap that applies is named, not only the first (the caps are independent).

## TR11. The kind gate has three versions (priority 1)

- **Evidence.**
  - Spec: a skill "fails closed by default ... and becomes load/invoke-eligible only when the manifest carries an
    explicit eligibility grant for it, bounded by its declared `action_scope`" (`SPEC.md:4714-4718`). §4.3c
    defines the grant, `load_eligible: true`, for `skill` and `playbook` (`SPEC.md:2149-2168`).
  - Reference: `NEVER_LOAD_KINDS = ["service", "executable", "skill"]` (`render.ts:58`, `:977`). A skill is never
    eligible, with or without the grant. A playbook is not on the list, so it is eligible at `trusted` with no
    grant.
  - Fixture: `governed-kind-gate` expects a skill with no grant to be refused, and its note says "must still be
    refused unconditionally (RFC-0018 S4.3a / NEVER_LOAD_KINDS)". The suite's README describes the bridge gate by
    the name of the reference's constant, which is not in the spec.
- **What is not tested.** A skill with the grant; a playbook with or without it; a service, an executable or an
  unknown kind at the serving layer.
- **Resolution in dkcp.** The spec: `service`, `executable` and unknown kinds are never served; a `skill` or a
  `playbook` is served only with `load_eligible: true`; a skill also needs a readable `action_scope`, because
  "bounded by its declared `action_scope`" has no meaning without one. A `kind` that is not text is an unknown
  kind (R3: a field that limits is not read as its default when it is unreadable). The fixture passes either way.
  The grant itself is read by the `governance` package (`Unit.Granted`, `Unit.Eligible`), which owns §4.3c; `trust`
  adds the tier (TR12). The answer is an upper bound: dkcp's MCP server does not serve the content of a skill at
  all, and `ForUnit` says so in its doc comment.
- **Proposed spec change.** Decide which is the rule and make the other two follow. If the grant stands, the
  reference is wrong twice (skill, playbook) and the fixture note is wrong; add the cases. Say in §16.3 that the
  gate applies to a bridge's read as well as to a render.
- **Fixture.** `kind-gates-trusted`.

## TR12. Whether a grant counts below `trusted` (priority 1)

- **Evidence.** The grant "asserts that this unit is authorised to be enacted" (`SPEC.md:2165`). It is written in
  the manifest by the manifest's author. Nothing says which tier it needs. At `unsigned` or `known` the author is
  nobody the consumer has accepted, so anyone who can write a manifest can grant its own skill.
- **Resolution in dkcp.** A grant counts only in a `trusted` manifest (`grant_requires_trusted_tier`). This is
  also what the renderer's rule gives for every other kind: below `trusted` nothing is load-eligible.
- **Proposed spec change.** One sentence in §4.3c: "A grant has effect only in a manifest that tiers `trusted`."
- **Fixture.** `kind-grant-below-trusted`.

## TR13. What a manifest says about its own signature (priority 2, adds to T1 and SG2)

- **Evidence.**
  1. `signing.key_id`: "Consumers join this against their local allowlist (§16.2), joined together with the
     envelope's `algorithm` and `public_key`" (`SPEC.md:302`). §16.2a joins the *envelope's* `key_id`
     (`SPEC.md:4634-4636`) and never mentions the manifest's. The manifest's is inside the signed bytes; the
     envelope's is not.
  2. `signing.enabled: true` with no `.sig` file: the tier table gives `unsigned` (`SPEC.md:4530`). The declaration
     has no effect anywhere.
  3. `signing.method` may be `jws` "(the detached signature envelope of §16.2a)" (`SPEC.md:300`). The envelope is
     not a JWS (T1 already notes `:3471`).
- **Why it matters.** The envelope's `key_id` is a label the signer of the envelope chooses. Two allowlist entries
  cannot share a key under two ids without a warning here (TR8), so the label cannot be moved between entries, and
  the binding is sound. But `:302` describes a different join, and an implementer who follows it compares the
  wrong string.
- **Resolution in dkcp.** The tier follows §16.2a. A declared `signing.key_id` that no verified signature has is
  the warning `declared_key_id_mismatch`. A manifest that declares signing and has no envelope is `unsigned` with
  the warning `signing_declared_envelope_absent`; `Options.RequireDeclaredSignature` makes it `failed`. A
  declaration that is written and cannot be read (`trust: [1]`, `enabled: "true"`) is read as declaring signing,
  the restrictive value (R3). The declaration cannot be relied on for more: whoever strips the envelope can
  strip the declaration.
- **Proposed spec change.** Correct `:302` to name the envelope's `key_id`, or remove the sentence. Say what
  `enabled: true` without an envelope means (proposed: a warning). Replace `jws` in `:300`.
- **Fixtures.** `declared-key-id-mismatch`, `signing-declared-envelope-absent`,
  `signing-declared-envelope-absent-refused`.

## TR14. The serving binding: open details (priority 3)

- **Evidence.** `SPEC.md:1324-1327` gives the matching rule. Not decided:
  1. `https://host` against `https://host/`: an empty path and `/` are the same resource in HTTP and differ as
     strings. "The path is compared exactly", so dkcp treats them as different.
  2. Which letters lower-casing covers (as TR6, point 4). dkcp folds ASCII only, so `httpſ://` is not `https://`.
  3. A `serving` block or a `manifest` list of the wrong type. The absent list means "no assertion"; dkcp reads a
     written, unreadable one as the empty list (it limits, R3), so every retrieval is demoted.
  4. A verifier that has the retrieval URL and has not parsed the manifest. dkcp caps at `known`
     (`serving_binding_unchecked`).
  5. An entry with credentials or a non-HTTPS scheme. Validation refuses the manifest; the matcher matches nothing.
  6. A manifest that was fetched when nobody says from where. In dkcp the evidence `fetched`, not from corroboration,
     with a `serving.manifest` list and no retrieval URL is `failed` (`retrieval_url_missing`): leaving the URL out
     would skip C22. A `serving` block without a `manifest` list asserts nothing and is not concerned. Without the
     parsed manifest the cap of point 4 applies.
  7. Whether the warning is due below `trusted` (TR20), and how the URL is named (TR19).
- **Proposed spec change.** A vector file for the matching rule, with these cases.
- **Vectors and fixtures.** `conformance/proposed/vectors/trust/serving-url-matching.json`, 32 vectors; the cases
  `serving-url-declared`, `serving-url-not-declared`, `serving-url-path-differs`, `serving-url-empty-list`.

## TR15. The serving fixtures (priority 2, instance of C4 and C5 of the findings)

1. `signature_tier` is compared with the tier by the bridge runner and with the signature status by the CLI
   runner (TR3). A field should have one meaning; the status deserves its own field.
2. `quantum-safe-pin-refusal` has `"reads": {"hashed-doc": "served"}` beside `"server_startup": "refused"`. Reads
   are not compared after a refused startup, so the value is never tested, and it says the opposite of the case.
3. `if_unsupported_runner_family` splits the expectation by the implementation that runs it, so the suite states
   two correct answers for one input. The cause is that the bridges do not implement scope pinning
   (`SPEC.md:4696`), which is a gap in the bridges, not a second behaviour of the protocol. dkcp runs as the
   family that implements pinning.
4. The only origin in the suite is asserted. No case has derived or fetched evidence, a corroborated origin or a
   retrieval URL, so C13, C14 and C22 cannot be expressed in the format. The proposed cases add `origin_evidence`,
   `origin_corroborated` and `retrieved_from`.
5. `expected.json` has no member for why a result is what it is (TR10).

## TR16. "Served" and "load-eligible" (priority 3, adds to T9)

The tier table gives `known` and `unsigned` the effect "Metadata only" (`SPEC.md:4529-4530`), and the reference
renderer sets `load_eligible` only at `trusted`. The serving fixtures expect a bridge to serve the content of an
ordinary unit of an unsigned manifest (`governed-kind-gate`, `content-hash-mismatch`). Both are right, because
they are two things: what an agent may be handed on an explicit read, framed as untrusted data (RFC-0018 §6.4),
and what may be placed in its standing context. The spec uses "load-eligible" for the second and the suite's
"served" for the first, and never sets them side by side. dkcp's unit decision has both: `Outcome` (served or
refused) and `StandingContext` (only at `trusted`, and only with a verified hash where unit hashes are required).

## TR17. MUSTs that no fixture tests (priority 1)

Checked against the 28 serving cases, the only upstream cases that compute a tier or a read. "Proposed" names the case in
`conformance/proposed/vectors/trust/` that now tests it.

| Requirement | Where | Proposed |
|---|---|---|
| A pinned origin MUST carry a valid signature with standing: unsigned | `SPEC.md:4536` | `pinned-origin-unsigned` |
| The same: a key that is not allowlisted | `SPEC.md:4531` | `pinned-origin-unknown-key` |
| The same: an allowlisted key out of its scope | `SPEC.md:4531` | `pinned-origin-key-out-of-scope` |
| Scope matching is exact per path segment | `SPEC.md:4538` | `scope-segment-boundary`; `scope-matching.json`, 15 vectors |
| `trusted` through a scope, with asserted evidence (the positive case) | `SPEC.md:4528` | `scoped-key-asserted-origin` |
| C13: derived evidence never satisfies the scope condition | `SPEC.md:4750` | `scoped-key-derived-origin` |
| C13: unless `allow_derived_origin` is set | `SPEC.md:4752` | `scoped-key-derived-origin-allowed` |
| C14: a corroborated origin limits standing context to hashed units | `SPEC.md:4753` | `standing-context-corroborated-origin` |
| C22: a retrieval URL outside `serving.manifest` caps at `known`, with a warning | `SPEC.md:4803` | `serving-url-not-declared` |
| C22: an empty list is not an absent list | `SPEC.md:1318`, `:4807` | `serving-url-empty-list` |
| §3.12 URL matching | `SPEC.md:1324` | `serving-url-declared`, `serving-url-path-differs` |
| C27: quantum-safe pin with no signature at all | `SPEC.md:4677` | `quantum-safe-pin-unsigned` |
| C27: the quantum-safe candidate itself must have standing | `SPEC.md:4675` | `quantum-safe-pin-hybrid-not-allowlisted` |
| C27: the failure names the pinning `key_id` | `SPEC.md:4681` | the two cases above (`trust_quantum_safe_pinned_by`) |
| C27: the pin holds when the runtime cannot verify the algorithm | `SPEC.md:4679` | unit test only: needs a runtime without the algorithm |
| C28: `require_quantum_safe` caps at `known` | `SPEC.md:4689` | `policy-require-quantum-safe-caps-eddsa` |
| C28: a non-boolean value MUST give `failed` | `SPEC.md:4693` | `policy-require-quantum-safe-not-boolean` |
| C28: other members of `policy` MUST be ignored | `SPEC.md:4694` | unit test `TestAllowlistPolicy` |
| C24: standing on equality of three fields: a different `key_id` for the same key | `SPEC.md:4821` | unit test `TestDecideKnown` |
| C25: an unsupported entry never contributes to the tier, when its key is allowlisted | `SPEC.md:4658` | `additional-unchecked-copies-allowlist-entry` |
| C4: a skill with the grant; a playbook; a service, an executable, an unknown kind | `SPEC.md:4712` | `kind-gates-trusted` |
| C12: the hash is re-verified on the exact bytes that are loaded | `SPEC.md:4748` | unit test `TestLoadReturnsTheBytesItChecked` (a fixture cannot change a file between two reads) |
| C11: never `content_verified: true` without a matching digest: a malformed declaration | `SPEC.md:4745` | `content-hash-declarations` |
| A consumer with a scoped allowlist SHOULD warn on an unknown origin | `SPEC.md:4543` | `unknown-origin-scoped-allowlist` |

Not covered by this package, and still without a fixture: C20 (attestation gating), C5 and §16.4 (no traversal
below `trusted`), C17 and C21 (composition and governance tiers). They belong to `federation`, `compose` and
`governance`.

---

## TR18. An IPv4-mapped IPv6 address (priority 2, adds to TR6)

- **Evidence.** The text of §16.2 (`SPEC.md:4541`) and `RFC-0018:303-304` say nothing about an address as the host.
- **The case.** A client connects to `192.0.2.1` for `https://[::ffff:192.0.2.1]/Acme/lib` (Go does, and
  `federation/netguard` judges the two as one). With the scope `192.0.2.1/Acme`, an unsigned manifest from the first
  spelling was `unsigned` and not pinned. Found by a review of dkcp ([`trust-review.md`](trust-review.md), R1).
- **Resolution in dkcp.** A mapped address is the IPv4 address it maps. As an origin that a caller gives, and as a
  scope domain, the mapped form is not in normal form and is refused.
- **Proposed spec change.** In the procedure of TR6: "An IP address is written in its canonical text, and an
  IPv4-mapped IPv6 address as the IPv4 address."
- **Vector and test.** `ipv6-mapped-ipv4` in `origin-normalisation.json`; `TestReviewMappedAddressLeavesThePin`.

## TR19. A message that names a URL can show its credentials (priority 1)

- **Evidence.** C22 requires a warning that names the retrieval URL (`SPEC.md:4803-4806`). An origin has its
  credentials stripped (`RFC-0018:303-304`), and nothing says so for a remote or a URL that is refused or reported.
  Remotes with a token in them are common in CI, and a query can hold a signature or a token.
- **The case.** dkcp quoted a remote it refused. `dkcp mcp` in a checkout whose remote is
  `https://bot:p%40ss@github.com/Acme/lib` wrote the password to standard error, and so did `dkcp render` and
  `dkcp mcp` for `--origin` with such a value. Found by the same review (R2).
- **Resolution in dkcp.** Nothing of a refused remote, origin or scope domain leaves the package but the host, and
  that only when it can be told from the credentials with certainty. The value of such an origin is `(refused)`. The
  retrieval URL and the entries of `serving.manifest` are named by scheme, host, port and path, without credentials,
  query and fragment, which have no part in the comparison.
- **Proposed spec change.** In §16.2: "A verifier MUST NOT repeat the credentials, the query or the fragment of a
  URL in its output, its warnings or its errors." In C22: "naming the retrieval URL without its credentials, its
  query and its fragment".
- **Tests.** `TestReviewCredentialsStayOutOfTheDecision`, `TestReviewSecretsAreNotRepeated`, and `TestOriginIsNotRepeated` in the
  two commands.

## TR20. C22 and its warning below `trusted` (priority 3, adds to TR14)

- **Evidence.** C22 says that the render "MUST NOT tier above `known` and MUST emit" the warning when the URL is not
  in the list (`SPEC.md:4803-4806`). §3.12 asks for it for "a render or plan that would tier `trusted`"
  (`SPEC.md:1333-1336`). For a manifest that is `known` or `unsigned` for another reason they differ.
- **Resolution in dkcp.** C22: the warning at every tier. The mirror is worth knowing at `unsigned` too, and a
  consumer who then allowlists the key is not surprised.
- **Proposed spec change.** §3.12: "the tier is `known` at most, and the verifier MUST surface a warning whatever the
  tier is".
- **Test.** `TestReviewServingWarningBelowTrusted`.

## TR21. A home directory in an ssh remote (priority 2, adds to TR6)

- **Evidence.** `SPEC.md:4541` says nothing about the path of a remote. git sends `~/Acme/lib` for
  `ssh://git@host/~/Acme/lib` and for `git@host:~/Acme/lib`: the directory that `git@host:Acme/lib` names.
- **The case.** With the scope `host/Acme` the last spelling was pinned and the others were not (R8 of the review).
- **Resolution in dkcp.** No origin for a path over ssh that starts with `~/`, with `~user/` for the login user of
  the URL, or with `~name/` when the URL names no user; also when `~` is written `%7E`. `~name` of another user is
  another place and keeps its origin: hosting services use such names (`git@git.sr.ht:~name/lib`), and the `https`
  URL of the repository has the same path.
- **Proposed spec change.** In the procedure of TR6, in the list of what gives no origin.
- **Test.** `TestReviewHomeDirectoryLeavesThePin`.

## TR22. A unit whose path is the manifest or its envelope (priority 3)

- **Evidence.** Agents "SHOULD consume the rendered artifact, never the raw manifest" (`SPEC.md:3950-3953`). Nothing
  says that a unit cannot name `knowledge.yaml` or `knowledge.yaml.sig` as its `path`.
- **The case.** Such a unit without a `content_hash` is served as any file, in a trusted manifest with a standing
  context. The agent then reads the raw text of every unit, those of a governed kind too, past the render and its
  lint. With a `content_hash` a unit that names the manifest is refused already, because the hash would cover itself
  (`hash_covers_manifest`).
- **Case.** `unit-names-the-manifest`: the unit is refused. The case is open.
- **Resolution in dkcp.** `trust` refuses the unit with `unit_names_manifest`, by file identity, so a link to the
  manifest is the manifest. In a composition this covers every manifest that was read. The render makes a pointer of
  the unit, and `dkcp validate --check-files` warns with the same code. The code review of 2026-12-24 showed why it
  matters: `dkcp mcp --agent-only --sensitivity-max` hides a unit on every path, and such a unit gave its entry out.
- **Proposed spec change.** §4.21 or §16.3: "A unit MUST NOT name the manifest or its signature envelope. A verifier
  MUST NOT serve such a unit."

## TR23. A pin with no `key_id` to name (priority 3, adds to TR1)

- **Evidence.** The reason of a pin MUST name the `key_id` of the entry that created it (`SPEC.md:4680-4682`). An
  entry whose `key_id` cannot be read still pins (RFC-0033 §8), and has none.
- **Resolution in dkcp.** An entry with a `key_id` is named before one without. When none has one, the text names
  the line of the entry, and `PinnedBy` is empty.
- **Proposed spec change.** With the schema of TR1: `key_id` is required, and an entry without one is named by its
  place in the file.
- **Test.** `TestReviewQuantumSafePinNamesAKeyID`.

## Confirmed: T1, T2, R6 and SG1

- **T1, R6.** `Decide` takes the manifest bytes and, separately, the parsed manifest. A parsed manifest that was
  not parsed from those bytes is refused (`manifest_model_mismatch`): the rule "a verifier MUST parse the same
  bytes it verified" is enforced by the interface, not left to the caller.
- **T2.** A manifest whose line endings were converted fails, and the decision carries the hint `crlf_suspected`
  when the signature is valid over the text with the other line endings. The check with other bytes is made for
  the hint alone; its result cannot reach the tier. Fixture: `manifest-crlf-converted`.
- **SG1.** Upstream's own envelope at the tag fails, read in place from `testdata/corpus/upstream`, with the hint
  `stale_envelope_suspected`. Fixture: `stale-envelope-upstream-corpus`. A server that started on that manifest
  would serve a document its signer did not sign; dkcp refuses to start.
- **SG2.** Nothing in this package reads a key from an envelope to trust it. `Candidate.PublicKey` of an
  unverified candidate is documented as proving nothing.

## T3: what is implemented

The three checks T3 proposes exist as consumer options, off by default, so the default tier is upstream's:

- `Options.CapExpired` with `Input.Now`: a root `temporal.valid_until` before that day, or one that cannot be
  read, caps `trusted` at `known` (`manifest_expired`). The time is an input; the package reads no clock.
  Fixture: `manifest-expired`. Without the parsed manifest the setting cannot be applied, and the manifest is
  `failed` (`manifest_model_missing`); the same holds for `RequireDeclaredSignature` (TR13).
- `Options.RevokedKeys`: a verified signature from a listed key id or public key gives no standing. By itself it
  gives `failed` (`key_revoked`); beside another signature the other one decides, by the rule of TR3, and the
  revoked one is reported with the warning `revoked_key_signature`. Fixtures: `revoked-key`,
  `revoked-key-before-current-key`, `revoked-key-after-current-key`. The list is the caller's; the allowlist file
  has no `revoked_keys` member, and adding one is the spec change T3 proposes. **Correction to T3:** "a signature
  by a revoked key is `failed`" holds for a manifest that has no other signature. With another one it would
  refuse every manifest signed during a key rotation, and whoever delivers the files can remove the revoked
  signature anyway. An entry that names no key, or whose public key is in no registered encoding, refuses every
  decision (`revoked_key_invalid`): it would match nothing, and the key it was meant for would stay accepted.
- `Options.CheckRollback` with `Input.Seen`: a manifest that is older than the last one seen is `failed`
  (`rollback_suspected`). The comparison is `Seen.Compare`, what to remember is `Seen.Next`, and
  `Decision.Histories` names what to look up. Vectors: `rollback.json`. The state itself is in the command
  (`cmd/dkcp/internal/truststate`).

### The evidence for TR24 to TR29

- **TR24.** `SPEC.md:4584` calls `key_id` "a lookup hint only — not covered by the signature". A history under the
  key id is a history that the attacker chooses. Test: `TestHistoryIdentity`.
- **TR25.** `SPEC.md:207` tells the author to increment `version` when units change, and `SPEC.md:208` dates the last
  change. Nothing ties their order together: a release that was prepared early and published late has a higher version
  and an earlier date. Vectors: `higher-version-earlier-date`, `same-manifest-after-an-earlier-date`.
- **TR26.** As TR3: whoever delivers the files can take a signature out of the envelope. Tests:
  `TestDecideRollbackPerSignature`, `TestEverySignatureIsRemembered`.
- **TR27.** The origin is the URL of a repository (`SPEC.md:4541-4543`); §1.2 allows a manifest in any directory. An
  attacker who wants a new history needs a signature over another `project`, which only the holder of the key can
  make. Test: `TestHistoryIdentity`.
- **TR28.** The comparison in full: with a version in the history, the version decides; equal versions, and a history
  without one, are decided by the date; a value that the history has and the manifest lacks counts as older. Once a
  history has a version the pair only rises, so a replay has no detour through a manifest that lacks a value
  (`TestSeenNeverGoesBack`, 5,000 random sequences). `rollback_suspected` is `failed` and not a cap at `known`
  (open question 2 of proposal 17): at `known` an agent still gets the metadata of a manifest that the publisher has
  replaced, and the case is one a person can settle with one command.
- **TR29.** Equal version and date with other bytes could be told apart by a digest in the state. It would show that
  the manifest differs and not which one is older, so an edit on the day of the release would be refused as often as a
  replay. A new key starts a new history because the consumer cannot know that two keys are one publisher; the old
  key must be revoked, which `RevokedKeys` does.

## One addition to T4

The spec does not say what a server does with a `content_hash` declaration it cannot evaluate: a value of the
wrong length, an algorithm it does not support, a block of the wrong type, a file that is missing. dkcp refuses
the read in every one of these cases, with the code of the `integrity` package, and reports `content_verified:
mismatch`; none is read as "no hash declared". Fixture: `content-hash-declarations`.

## Decisions that are not findings

- **The envelope is an explicit input.** `Input.Envelope` is `NoEnvelope()`, `EnvelopeBytes(b)` or the result of
  `ReadEnvelope`. The zero value is refused (`envelope_not_provided`), so a caller that forgets to look for the
  `.sig` file never gets `unsigned` for a signed manifest. An empty file is a malformed envelope, not an absent
  one. A file that exists and cannot be read is `envelope_unreadable`.
- **A cap does not change the signature status.** A manifest capped at `known` still has status `valid`. That is
  the difference between `Decision.Tier` and `Decision.SignatureStatus`, and the reason the two runner readings of
  `signature_tier` can both be checked.
- **A fifth signature status.** The render output has four: `valid`, `unknown-key`, `absent`, `invalid`
  (RFC-0032 §8). When the allowlist is refused the reference reports `invalid` without looking at the envelope
  (`render.ts:471`), which says something about a signature nobody checked. dkcp reports `unchecked` for a
  decision that failed before the envelope was looked at.
- **Evidence classes.** An evidence class that is not one of the four is read as `derived`: its pins apply and it
  cannot raise a tier. `Corroborated` counts only with `fetched` evidence.
- **Files.** The allowlist, the envelope and unit content are read through `os.Root`, with a size limit, and
  opened without waiting, so a named pipe is refused instead of blocking a server. `Load` returns at most 1 MiB by
  default and serves single files; a directory unit is listed, not loaded.
- **A symbolic link to nothing is a file.** An allowlist or an envelope that is a link whose target is missing
  is refused (`allowlist_unreadable`, `envelope_unreadable`). Read as "no file", an allowlist that links into a
  directory that is not mounted would drop every pin without a word.
- **Diagnostics are bounded.** An allowlist gives at most 1,000 diagnostics and a `diagnostics_truncated` note.
  An error is never dropped in favour of a warning, so a refused allowlist stays refused. Without the limit, a
  30 KB file with an aliased domain list gave a million diagnostics.
- **`CapExpired` and a `temporal` block that cannot be read.** The block is read as expired, as a `valid_until`
  that cannot be read is. The check is made in `trust`, because `manifest.EffectiveTemporal` answers for a unit:
  a root `temporal` block that is not a mapping merges into a unit as nothing, so the unit reads as always
  active. `temporal` as a whole block is not in `manifest.LimitingFields()`, where `compliance`, `authority` and
  `delegation` are. That is a gap in the model, noted here for the `manifest` package.
- **The units of the judged manifest.** A decision made with the parsed manifest serves only that manifest's
  units as a consumer reads it (`manifest.EffectiveUnits`, `UnitByID`): a later unit that repeats an id is
  refused (`unit_duplicate_id`), and so is a unit that is not in the manifest's list (`unit_not_in_manifest`): a
  unit of another manifest, or an entry of `composition.overrides`. The unit a caller gives only selects, by
  address or by source position. Every rule then reads the manifest's own
  unit, so a unit parsed from other bytes, with the same id on the same line and another path, gets the judged
  manifest's path, kind and hash. A second review found that comparing positions alone served the other path.
- **No model, no unit.** A decision made without the parsed manifest gives the tier and serves no unit, and a
  manifest built in code is refused as a model (`manifest_model_mismatch`), because it was parsed from no bytes.
  Before the review of pull request #27 both were accepted: a `trusted` decision on one text could serve units
  that the text never declared, if the caller made that mistake.
- **The third review** was of the fixes of the second, on a copy of the tree. It found that the origin still
  broke in both directions (TR6, points 12 and 13): eight defects, three of them critical, each with a URL that
  two clients read as two places or that a repair step turned into another place. The answer was not eight
  more repairs. `NormalizeOrigin` was rewritten to read a short list of forms exactly and to refuse the rest,
  and `OriginOf` marks a remote that cannot be read so that `Decide` refuses it. Its differential runs against
  Go's `net/url` (400,000 URLs) and Node's `URL` (300,000) found nothing besides those classes.
- **The second review.** After the order-free rule, the origin refusal and the unit check, a second adversarial
  pass found three defects: spellings of a pinned place that left the pin (TR6, points 2, 9 and 10; critical),
  the unit check above (major), and a refusal text that named a form which was refused too (minor). All are
  fixed with named tests (`TestPinSurvivesSpelling`, `TestOriginOf`, `TestForUnitReadsTheManifestsOwnUnit`,
  `TestOriginProblem`). It attacked the order rule with 4,000 configurations and 200,000 malformed verification
  results and found it sound; the four gaps it named in the property test are closed.
- **Review.** A second agent reviewed the package adversarially before the last commits. It found one major
  defect (TR6, points 7 and 8) and six minor ones; all are fixed, each with a named test in
  `trust/review_test.go`.
- **No panics, no error returns from `Decide`.** Whatever cannot be decided is `failed` with a reason.
