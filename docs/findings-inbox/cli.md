# Findings from the commands `validate`, `hash`, `keygen`, `sign`, `verify`, `query`, `check` and `init`

Found while building the first commands of `dkcp` on the packages `manifest`, `validate`, `integrity` and
`signature`. Summarised in section 19 of [`../spec-findings.md`](../spec-findings.md); CL1 to CL5, CL9 and CL10
belong with "5. Integrity and trust" there, CL6 to CL8 and CL11 with "2. Stability and process", CL12 to CL14
with "4. Query", and CL15 to CL18, from `check`, `init` and the gate in `sign`, with "2. Stability and process".

Line numbers are those of `SPEC.md` at tag `v0.34.0`. `RFC-0019` is
`RFC-0019-Unit-Content-Integrity-and-Origin-Evidence.md`. "The reference CLI" is upstream's `cli/src/cli.ts`; it was
read for the names of its commands and flags only.

**What held.** The envelope of §16.2a is enough to build a signer and a verifier from: `dkcp sign` writes it and
`dkcp verify` reads it with no question left open about the file itself. The findings are about what stands around
the envelope: what a signer must check, where a key id comes from, what a key file is, and what a tool that is not a
renderer may answer.

| # | Finding | Kind | Relation |
|---|---|---|---|
| CL1 | The duty to keep hashes fresh is given to a product, not to a role | MUST names the wrong actor | instance of S4, R4 |
| CL2 | A validator "recomputes and compares" and §7 has no such condition | spec contradicts itself | adds to V1, T4 |
| CL3 | Verification has no result of its own, only a tier | silent | new |
| CL4 | The format of a public key file is not defined | silent | adds to SG2, T5 |
| CL5 | Two key ids, one inside the signed bytes and one outside | silent | new |
| CL6 | Nothing says whether a signer validates what it signs | silent | instance of R1 |
| CL7 | Strict validation is in the tools and not in the spec | silent | instance of R1, C3 |
| CL8 | A manifest that says it is signed, with no envelope beside it | silent | relates to T3 |
| CL9 | `manifest_hash` is a hash of the file that contains it | spec cannot be implemented | adds to T1 |
| CL10 | A key id may hold any character and has no longest length | silent | adds to CL5 |
| CL11 | A validator that did not check everything has no verdict to give | silent | adds to F10, CL7 |
| CL12 | Nothing says that a query is over the composed manifest | silent | relates to E3 |
| CL13 | A filter or a term that is written and empty | silent | adds to Q10, Q12 |
| CL14 | A query result does not say that a unit has restricted access | silent | adds to Q10 |
| CL15 | Nothing says when a manifest has drifted from its files | silent | adds to CL2, CL7 |
| CL16 | A signature covers units that no person has confirmed, and nothing says so | silent | instance of S4, adds to SY1 |
| CL17 | `intent` is required, and a generator without a useful one is told to omit it | spec contradicts itself | new |
| CL18 | A generated unit counts as verified, and no `source` value fits it | silent | relates to SY1 |

Section 2 lists where the API of a core package made a command awkward.

---

## 1. Findings about the specification

### CL1. The duty to keep hashes fresh is given to a product, not to a role (priority 2)

- **Evidence.** "The `kcp sign` command computes or refreshes `content_hash` for declared units before signing;
  `kcp validate` recomputes and compares" (`SPEC.md:3507-3508`). The sentence is in a normative section and names a
  command of one implementation. It has no MUST or SHOULD, so a second signer cannot tell whether it is bound.
  "Declared units" is not defined: RFC-0019 says "for every unit that declares one" (`RFC-0019:159-161`), which is
  narrower. The same RFC calls the refresh "one flag" (`RFC-0019:166-167`), and the reference CLI has it as
  `--update-hashes`: something a producer asks for, where the spec text reads as something signing always does.
- **Why it matters.** The reason for the sentence is sound: "signing the manifest now signs the expected content
  digest" (`SPEC.md:3471-3472`), so a signature over a stale digest is a signed statement that is false. But the
  requirement that follows from it, that a signer does not sign a digest that does not match, is nowhere stated.
- **What dkcp does.** `dkcp sign` never changes the manifest: the bytes it signs are the bytes the author wrote and
  reviewed. Before it signs, it verifies every declared `content_hash` against the content beside the manifest and
  refuses when one does not verify (exit 1, `content_hash_not_fresh`, and the code of `integrity` for each unit).
  `--allow-invalid` does not lift this. It also refuses to write the envelope into the content of a hashed unit
  (`output_in_hashed_unit`): the hash would verify, be signed, and be wrong once the envelope is there. Writing
  new digests into a manifest is a separate, later command.
- **Proposed change.** Replace the sentence by a rule for the role: "A signer MUST NOT sign a manifest in which a
  declared `content_hash` does not match the content at `path`. A signer MAY offer to recompute declared hashes
  first." Name no command.

### CL2. A validator "recomputes and compares" and §7 has no such condition (priority 2, adds to V1 and T4)

- **Evidence.** `SPEC.md:3508` says `kcp validate` recomputes and compares each `content_hash`. §7 lists what a
  validator reports (`SPEC.md:3664-3704`) and has no entry for a hash that does not match. The nearest one, "A
  `path` value that does not resolve to an existing file" (`SPEC.md:3668`), is a warning. §4.21.2 gives the effect
  of a mismatch at render time and at load time only (`SPEC.md:3497-3502`): the unit loses eligibility; nothing is
  said for validation.
- **Why it matters.** Two validators can both follow the text and disagree on whether a manifest with a wrong
  digest is valid. The conformance suite cannot decide it: no fixture has unit files.
- **What dkcp does.** `dkcp validate` applies the static rules and reads nothing but the manifest.
  `dkcp validate --check-files` compares it with its directory: a declared hash that does not match is the error
  `content_hash_mismatch`, one that could not be verified is the error `content_hash_not_verified`, and a missing
  path is a warning (findings F1 to F11). `dkcp hash --check` is the comparison of the hashes alone.
- **Proposed change.** Add to §7, for a validator that is given the manifest's directory: a declared
  `content_hash` that does not match is an **error** with the reason `content_hash_mismatch` (the word of
  `SPEC.md:3500`), because the manifest states a digest that is false; a `path` that does not exist stays a
  warning. A validator without the directory says that the rule did not run.

### CL3. Verification has no result of its own, only a tier (priority 2)

- **Evidence.** §16.2a defines a "valid signature" for the purpose of §16.2 (`SPEC.md:4571-4573`), and §16.2
  defines four tiers that need more than the signature: the consumer's allowlist and the origin of the manifest
  (`SPEC.md:4528-4531`). The text uses "verified candidate" (`SPEC.md:4634`) without defining it as an output. The
  reference CLI has `validate`, `keygen`, `sign` and `render` and no `verify`; yet "verify the signature" is what a
  producer does after signing and what release CI does on a tag (finding SG1 asks for exactly that check).
- **Why it matters.** A tool that is asked "is this manifest signed by this key?" has no specified answer. If it
  borrows a tier name, it claims more than it checked: `trusted` needs an origin, and `known` is true of every
  manifest whose signer included their own public key.
- **What dkcp does.** `dkcp verify --key <public key file>` answers `verified`, `not_verified` or `no_verdict`,
  never a tier. A signature is `verified` only when it is among the verified candidates of the envelope and its
  algorithm and public key equal those of a key given on the command line. The manifest is verified when the
  envelope is well formed, no signature in an implemented algorithm fails, and at least one signature is by a
  given key. Without `--key` the command lists the envelope's signatures and gives no verdict, with exit code 1: a
  signature checked against the key in its own envelope says nothing about who signed.
- **Proposed change.** Define the verification result apart from the tier, in §16.2a: the list of candidates,
  each `verified`, `failed` or `unsupported`, and "the envelope verifies" as it is already described in "Additional
  signatures" (`SPEC.md:4655-4659`). Then define the tier as a function of that result, the allowlist and the
  origin. A verifier that has no allowlist reports the first and MUST NOT report a tier.

### CL4. The format of a public key file is not defined (priority 2, adds to SG2 and T5)

- **Evidence.** `signing.verification_url` is the "URL where the signing key or JWKS can be retrieved"
  (`SPEC.md:301`). Nothing says what a client finds there: PEM, the base64 string of an envelope, or a JWK Set. No
  part of the spec reads a JWK: an envelope and an allowlist carry the key as "canonical base64 of the DER
  SubjectPublicKeyInfo" (`SPEC.md:4586`). For `ML-DSA-65-Ed25519` no JWK form is registered in the spec at all.
- **Why it matters.** A producer has to hand a public key to consumers by some channel other than the envelope
  (SG2). Without a format, each tool invents one, and a key published for one tool cannot be read by another.
- **What dkcp does.** `dkcp keygen` prints the three fields of an allowlist entry (`key_id`, `algorithm`,
  `public_key`). `--public-out` writes the same DER as one PEM block of type `PUBLIC KEY`, which is what
  `openssl pkey -pubout` writes for Ed25519. `dkcp verify --key` reads that PEM block or the bare base64 string,
  and refuses a file with anything else in it.
- **Proposed change.** Define the published key as one of two forms of the same bytes: the base64 string of
  `public_key`, or a PEM block of type `PUBLIC KEY` holding that DER. Remove "or JWKS", or define the mapping from
  a JWK to each registry row.

### CL5. Two key ids, one inside the signed bytes and one outside (priority 2)

- **Evidence.** The manifest may declare `trust.content_integrity.signing.key_id`, "Identifier for the specific
  key used. Consumers join this against their local allowlist" (`SPEC.md:302`). The envelope has its own `key_id`,
  the "Allowlist join key. A lookup hint only — not covered by the signature" (`SPEC.md:4584`). The allowlist
  binding uses the candidate's, which is the envelope's (`SPEC.md:4634-4636`). Nothing says the two must be equal,
  which one a consumer reads when they differ, or where a signer takes the envelope's from. With
  `additional_signatures` an envelope has up to five key ids and the manifest has room for one.
- **Why it matters.** The manifest's value is covered by the signature and the envelope's is not, and the join
  uses the one that is not covered. A consumer that follows `SPEC.md:302` to the letter joins on another string
  than a consumer that follows `SPEC.md:4634`. The harm is bounded, because the public key must match too.
- **What dkcp does.** `dkcp sign` writes the envelope's `key_id` from `--key-id`, or else from the manifest's
  `signing.key_id`, or else derives it from the public key (`key-` and 16 hex digits of its SHA-256, the id
  `dkcp keygen` prints). It warns when `--key-id` and the manifest's value differ
  (`key_id_differs_from_manifest`). `dkcp verify` shows a key id as the envelope claims it and matches on algorithm
  and public key, the two parts of the binding that a key file carries.
- **Proposed change.** State that the envelope's `key_id` is the join key; that `signing.key_id`, when declared,
  SHOULD equal the top-level `key_id` of the envelope; and that a validator given both SHOULD warn when they
  differ.

### CL6. Nothing says whether a signer validates what it signs (priority 3, instance of R1)

- **Evidence.** §16.2a specifies the verifier. The signer appears only in `SPEC.md:3507`. A manifest that §7
  requires every parser to reject (`SPEC.md:3695-3704`) can carry a valid signature.
- **Why it matters.** A signature on a manifest that no consumer accepts is a release defect that is found by
  consumers, after publication.
- **What dkcp does.** `dkcp sign` validates first and refuses a manifest with an error (exit 1,
  `manifest_invalid`), unless `--allow-invalid` is given, which signs it and says so on standard error. A manifest
  above the size limit of the reader is refused always: only its first megabyte was read.
- **Proposed change.** "A signer SHOULD refuse to sign a manifest that its own validator rejects."

### CL7. Strict validation is in the tools and not in the spec (priority 2, instance of R1 and C3)

- **Evidence.** The reference CLI has `validate --strict` ("warnings fail too"). §7 has two lists, warnings and
  rejections (`SPEC.md:3664`, `SPEC.md:3695`), and no strict mode. It also defines no form for a validator's
  output: no codes, no positions, no exit codes. The conformance suite compares `valid` and whether warnings are
  present.
- **Why it matters.** "Strict" then means what each tool decides, and a CI script written against one validator
  cannot be moved to another. Rule R1 of the register asks for exactly this split: a consumer recovers, a
  validator may be strict.
- **What dkcp does.** `dkcp validate` exits 0 for a valid manifest, 1 for an invalid one and 2 when it could not
  run. `--strict` raises to an error the six warnings for input that breaks a MUST and has a recovery (a duplicate
  unit id, an id or alias outside its pattern, an alias collision, a trigger list over either limit), and also
  fails on any other warning. Each diagnostic is `file:line:column: severity code: message`, or with `--json` an
  object with `code`, `severity`, `message`, `path`, `unit`, `line` and `column`.
  [`../diagnostics.md`](../diagnostics.md) lists every code.
- **Proposed change.** In §7: define strict validation as "every warning of this section is an error", or name
  the subset; and give each condition of §7 a reason code, as §16.2 already does for a capped tier
  (`origin_evidence_derived`).

### CL8. A manifest that says it is signed, with no envelope beside it (priority 3, relates to T3)

- **Evidence.** A manifest can declare `signing.enabled: true` (`SPEC.md:299`). The tier of a manifest with no
  envelope is `unsigned` unless its origin is pinned by the consumer's allowlist (`SPEC.md:4530`,
  `SPEC.md:4534-4537`). The manifest's own statement that it is signed plays no part.
- **Why it matters.** Whoever can remove the `.sig` file turns a signed manifest into an unsigned one for every
  consumer that has not pinned the origin, and the manifest still says "signed". The declaration cannot be trusted
  before the signature is checked, so it cannot decide the tier; but a tool can report the contradiction.
- **What dkcp does.** `dkcp verify` answers `not_verified` with `envelope_missing` (exit 1) whenever there is no
  envelope. It does not read the manifest's declaration.
- **Proposed change.** A sentence in §16.2: a verifier that finds no envelope for a manifest that declares
  `signing.enabled: true` SHOULD warn. The tier rule stays as it is.

### CL9. `manifest_hash` is a hash of the file that contains it (priority 3, adds to T1)

- **Evidence.** `trust.content_integrity.manifest_hash.value` is the "Hex-encoded hash of the canonical manifest
  YAML" (`SPEC.md:298`), and it is written inside that manifest (`SPEC.md:283-285`). T1 records that no canonical
  form exists. Beyond that, the value is part of the bytes it would have to cover.
- **Why it matters.** No tool can compute the field, and none can verify it. A producer who fills it in publishes
  a number that means nothing, next to a signature that does cover the bytes.
- **What dkcp does.** No command computes or checks `manifest_hash`. `dkcp hash knowledge.yaml` prints the digest
  of the file's bytes, which is a different thing.
- **Proposed change.** Remove the field, or define it as carried outside the manifest (an index, a release note)
  and as the hash of the raw bytes.

---

### CL10. A key id may hold any character and has no longest length (priority 3, adds to CL5)

- **Evidence.** The envelope's `key_id` is a "string, non-empty" (`SPEC.md:4584`), and strict parsing rule 5
  refuses only an empty one (`SPEC.md:4605-4606`). `signing.key_id` is a "string" (`SPEC.md:302`). Nothing limits
  the length or the characters, so a line feed, an escape character, a right-to-left override and white space at
  either end are all allowed. The key id is "not covered by the signature" (`SPEC.md:4584`), so whoever can
  change the envelope file can change it without breaking the signature.
- **Why it matters.** A key id is the join key of the allowlist (`SPEC.md:4634-4636`) and the name a pin's failure
  reason must show (`SPEC.md:4681`). It is typed into allowlists by people and printed by every verifier. Two key
  ids that look the same and differ in a character that is not shown do not join; one with a control character
  acts on the terminal of a tool that prints it as it is.
- **What dkcp does.** One rule, `signature.CheckKeyID`, for a key id that dkcp writes (`signature.Sign`,
  `dkcp keygen --key-id`, `dkcp sign --key-id` and the manifest's `signing.key_id` when `sign` takes the id from
  it): 1 to 256 bytes of valid UTF-8, no control character, no line or paragraph separator, no character that
  is not shown (Unicode format characters, the bidirectional controls among them, variation selectors and the
  other default-ignorable code points), no white space at either end; refused with `key_id_invalid`. Reading
  follows the specification:
  `signature.ParseEnvelope` accepts every non-empty key id, because refusing one would turn a valid signature into
  a failed one that every other verifier accepts. Every command escapes a key id it prints.
- **Proposed change.** Give `key_id` a form in §16.2a and in §4 alike, for example 1 to 256 characters with no
  control character, no character that is not shown and no white space at either end, as a MUST for a signer and a SHOULD-warn for a verifier, so
  that existing envelopes stay valid. Add a strict parsing fixture for each side of the limit.
- **Pinned by.** `TestCheckKeyID` and `TestSignAppliesTheKeyIDRuleAndTheParserDoesNot` in `signature`. A vector
  in `conformance/proposed/vectors/signature/envelope-strict-parsing.json` (an envelope whose key id holds a
  control character parses) belongs with that file's owner.

### CL11. A validator that did not check everything has no verdict to give (priority 2, adds to F10 and CL7)

- **Evidence.** §7 knows two outcomes: a manifest is accepted, with or without warnings (`SPEC.md:3664`), or
  rejected (`SPEC.md:3695`). A validator that "recomputes and compares" hashes (`SPEC.md:3508`) reads files of any
  number and size. Finding F10 records that no limit is given for that, and that there is no word for a run that a
  limit ended.
- **Why it matters.** A CI job reads the exit code. A run that stopped after half of the files and exits 0 says that
  a manifest with a false hash in the other half is valid. Exit 1 is wrong too: nothing was found.
- **What dkcp does.** `dkcp validate --check-files` has a third verdict, `incomplete`, with the code
  `file_checks_skipped` and exit code 2. What was found decides first: a manifest with an error is `invalid`,
  exit 1, however much was left out. The JSON output says in `file_checks` whether the comparison was `complete`,
  `partial` or `not_run`. A directory that cannot be used is a refusal (`root_unusable`, exit 2), not an invalid
  manifest: the library reports it as an error, and it says nothing about the manifest.
- **Proposed change.** In §7: "A validator that did not evaluate every condition it was asked to evaluate MUST NOT
  report the manifest as valid; it reports that the validation is incomplete, and why."
- **Pinned by.** `TestValidateCheckFilesNeverSaysValidWhenALimitCutItShort`. No fixture: a limit is a setting of the
  validator, as in F10.

### CL12. Nothing says that a query is over the composed manifest (priority 2)

- **Evidence.** §3.11 gives the resolution order and one deadline: "Resolution MUST complete before trust tiering
  (§16)" (`SPEC.md:1237`). §15 does not mention composition: "an empty query matches all units" (`SPEC.md:4054`)
  does not say of which manifest. For federation the spec does say what a processor without it does: it treats
  `federation_scope: declared` as `local` and does not return an error (`SPEC.md:4212-4213`).
- **Why it matters.** A processor that reads the file alone answers "nothing matches" when the unit is in a base
  manifest the file includes, and the answer looks complete. It can be wrong in the other direction too: a local
  unit superseded by a unit of an include (`SPEC.md:1265`) is returned as current, because its successor is not
  known.
- **What dkcp does.** `dkcp query` resolves the composition from the bytes it read and queries the composed
  manifest. A result of an included unit names the manifest that declares it, in `included_from` (MC10). A
  composition that fails gives no answer, with the code of the composition error. The exit code is 2 for every
  such error, also for one that the manifests cause themselves (a cycle, a hash that does not match): 1 is the
  answer that no unit fits the question, and a script that reads it must not take a broken include for that.
  `dkcp mcp` and `dkcp render` are asked about the manifest itself, and exit with 1 for those. An include
  without a `manifest_hash` is not reported: the command makes no trust decision.
- **Proposed change.** In §15.1: "A query is evaluated over the composed manifest (§3.11). When the composition
  fails, the query is refused. A processor that does not resolve composition MUST say so in its response when the
  manifest has includes." The response needs a place for warnings (Q10).
- **Pinned by.** `TestQueryCompositionCases`, which runs the cases of `conformance/proposed/composition/` through the
  command, `TestQueryAnswersFromTheComposedManifest` and `TestCompositionThatFailsGivesNoAnswer`.

### CL13. A filter or a term that is written and empty (priority 2, adds to Q10 and Q12)

- **Evidence.** A filter applies "if set" (`SPEC.md:4075-4076`), and the default of `sensitivity_max` is "absent"
  (`SPEC.md:4077`). Whether `sensitivity_max: ""` is set is not said. `terms` defaults to an empty list
  (`SPEC.md:4074`) and an empty query matches all units (`SPEC.md:4054`). A list that holds only an empty string,
  and a question of which no term is left (`?`), are not mentioned; by the letter of the scoring table every field
  contains the empty string.
- **Why it matters.** An empty value is what a caller sends when a variable was not set. Read as "no filter",
  `--sensitivity-max "$CEILING"` returns units above the ceiling the caller believes is there. Read as "no terms",
  a question that was lost is answered with the first five units of the manifest.
- **What dkcp does.** The command refuses both: a filter flag with an empty value is `usage_error`, and a question
  or `--term` that leaves no search term is `no_search_term`, each with exit code 2. A query with neither a
  question nor `--term` is the empty query of the spec. The package reads `""` in a request as absent and drops an
  empty term (`score-empty-term-ignored`, `score-empty-terms`); see A13 below.
- **Proposed change.** In §15.2: "A string field that is present and empty is an error, and so is a `terms` list
  whose entries are all empty. Leaving a field out is the only way not to set it."
- **Pinned by.** `TestQueryRefusesAnEmptyFilter` and the rows of `TestExitCodeRule`. No query case: the package
  does not behave as proposed.

### CL14. A query result does not say that a unit has restricted access (priority 3, adds to Q10)

- **Evidence.** The fields of a result (`SPEC.md:4113-4120`) hold the path of the unit and not its `access`
  (`SPEC.md:1646`). `path` is there as a convenience that "avoids a second lookup" (`SPEC.md:4115`).
- **Why it matters.** A consumer that loads the path of a result skips the lookup in which it would have seen
  `access: restricted`, the "lightweight advisory signal" of §4.11 (`SPEC.md:2721`).
- **What dkcp does.** The response is that of the package, without the field. The help of `dkcp query` says that a
  result is not a statement that the unit may be loaded.
- **Proposed change.** Add `access` to the result of §15.3, REQUIRED when it is not `public`.

### CL15. Nothing says when a manifest has drifted from its files (priority 2, adds to CL2, CL7)

- **Evidence.** "Parsers SHOULD warn if a declared `path` does not exist, but MUST NOT treat a missing file as a parse
  error" (`SPEC.md:1758-1759`), because the knowledge may not have been written yet. `max_age_days` makes a unit
  stale (`SPEC.md:1076`), with an advisory action for an agent (`SPEC.md:1077`). A document that no unit names is not
  mentioned.
- **Why it matters.** The author of a manifest asks another question than its reader: does it still describe this
  directory? A build has to fail on the answer. With the severities of a parser it never does for a missing file.
- **What dkcp does.** `dkcp check` answers that question, and `dkcp validate` keeps the severities of the spec. Drift
  is every field `dkcp sync` would change, a path that names nothing, a file the scan finds and no unit covers, a
  stale unit, a dangling reference in a manifest without composition, and a signature file that is missing where it is
  declared, malformed, or not over these bytes. A path in another letter case or Unicode form, one that is ambiguous and
  one that is no file name on every platform name nothing somewhere, so they are drift too; the names are compared with
  the directory listing, and the answer is the same on every file system. A review marker is a warning, which `--strict`
  makes drift; without it the verdict is `warnings` and not `clean`.
- **What was not compared.** Content that was not read (a limit of the run or of one file, or an error of the file system)
  and a signature in an algorithm this build does not have are neither drift nor the absence of it. The verdict is then
  `incomplete`, exit code 2, unless drift was found. `dkcp sync` follows the same rule. The commands that ask whether a
  declared hash holds (`validate --check-files`, `hash --check`, `sign`) answer "no" for a file over the limit, exit code
  1: they are asked about that hash. `--max-file-bytes` raises the limit in all of them.
- **What stays a warning.** A unit that `sync` leaves without a hash on purpose (SY2) was looked at: `sync_unit_skipped`
  is a warning, and the check is complete.
- **Proposed change.** A section on tools for authors that lists the conditions, apart from those of a parser.
- **Pinned by.** The tests of `drift` and the golden files of `check`.

### CL16. A signature covers units that no person has confirmed (priority 2, instance of S4, adds to SY1)

- **Evidence.** "Signing the manifest now signs the expected content digest" (`SPEC.md:3470-3472`). No field says that
  a unit is a proposal.
- **Why it matters.** A tool or a model can write a unit. Once the file is signed, the reader has the word of the
  signer for it, and the signer may not have known.
- **What dkcp does.** `dkcp sign` refuses a manifest with a unit that has a review marker, whatever its value
  (`units_not_reviewed`, exit 1). `--allow-unreviewed` signs it with a warning. `--allow-invalid` does not lift it.
- **Proposed change.** With the field SY1 asks for: "A signer SHOULD NOT sign a manifest with a unit that is not
  confirmed."
- **Pinned by.** `TestSignRefusesUnreviewedUnits`.

### CL17. `intent` is required, and a generator is told to omit it (priority 2)

- **Evidence.** `intent` is REQUIRED (`SPEC.md:1632`). "Implementations that do not generate useful intents SHOULD omit
  the field rather than populate it with the file name or path" (`SPEC.md:2312-2313`).
- **Why it matters.** A generator that follows the second sentence writes a manifest that is invalid by the first.
- **What dkcp does.** The first rule wins, because a manifest that breaks it is refused. `dkcp init` writes the first
  heading as a question; a file without a heading gets a question that names the path, which is what the second
  sentence advises against. The review marker keeps it from being signed or passed by `dkcp check --strict` before a
  person has seen it.
- **Proposed change.** "A tool that has no useful intent for a file MUST NOT add a unit for it, or MUST mark the unit
  as not confirmed."
- **Pinned by.** `TestIntent` and `TestBuildGolden` in `scaffold`.

### CL18. A generated unit counts as verified, and no `source` value fits it (priority 3, relates to SY1)

- **Evidence.** "If `verification_status` is absent, agents MUST treat the unit as `verified`" (`SPEC.md:3290`). The
  values of `source` are a human author, web traversal, an API description, an LLM and the render pipeline
  (`SPEC.md:3295-3301`). None is a tool that read the names and headings of the project's own files.
- **Why it matters.** The unit that nobody has read claims the highest status. A block with `declared` lowers it, and
  its `source` is then absent and means `manual` (`SPEC.md:3263`): "declared by a human author".
- **What dkcp does.** `dkcp init` writes no `discovery` block and marks the unit `x-dkcp-review: scaffold`. A reader
  that does not know the marker takes the unit as verified; that is the cost.
- **Proposed change.** A `source` value for "generated from the files of the project", used with
  `verification_status: declared`.
- **Pinned by.** `TestBuildGolden` in `scaffold`.

---

## 2. Where a core package made a command awkward

None of these blocked a command. Each was a place where the command had to do work that belongs in the package, or
could not offer what its flag promises. Most are closed now; the last column says how.

| # | Package | What the command needed | Now |
|---|---|---|---|
| A1 | `manifest` | A limit on the diagnostics of `Parse`, as `validate.Options.MaxDiagnostics` | Closed: `manifest.ParseWith` and `FromDocumentWith` take `Options.MaxDiagnostics`; `--max-diagnostics` bounds both stages |
| A2 | `diag` | The default severity of a code, and whether strict validation raises it, as data | Closed: one table in `diag/severity.go` (`DefaultSeverity`, `RaisedByStrict`, `StrictSeverity`, `Codes`). The validator and the generator of `docs/diagnostics.md` read it; a doc comment that states another severity fails the generator, and a test fails for a code without a row |
| A3 | `diag` | `Severity.UnmarshalText`, the inverse of `MarshalText` | Closed: `ParseSeverity` and `UnmarshalText`; a `diag.Diagnostic` round-trips through JSON |
| A4 | `validate` | The list of codes that `Options.Strict` raises | Closed with A2: `diag.RaisedByStrict`; `strictCodes` is gone |
| A5 | `integrity` | The list of supported algorithms, as `signature.Registry` gives it for signatures | Closed: `integrity.Algorithms` |
| A6 | `integrity` | An error text without the code in front and the operating system's text behind | Open: the command builds the message from `Error.Detail`, or else from the entry of the code in the generated list, so that output is the same on every system |
| A7 | `integrity` | JSON member names on `Digest` | Closed: `Digest` has them; the command's own type is gone |
| A8 | `signature` | Reading and writing a public key file, and a fingerprint of a public key | Closed: `signature.ParsePublicKeyFile`, `MarshalPublicKeyPEM` and `Fingerprint` (`signature/keyfile.go`), with `MaxPublicKeyFileSize` and a reason for each refusal. The `trust` package can use the same |
| A9 | `signature` | `Result.Detail` without the package name and the reason in front, for a malformed envelope | Open: the command cuts the prefix off |
| A10 | `signature` | A rule for which key ids a signer accepts | Closed: `signature.CheckKeyID`, applied by `Sign` and by both commands. The envelope parser keeps the rule of the specification (finding CL10) |
| A11 | `cli` | `tokenFileIsPrivate` under a name that covers a key file | Open: used as it is for the private key file; the rename belongs with the file's owner |
| A12 | `usage` | A refusal for a database with a newer schema when it is read | Open: `usage.ReadStats` reads such a database as far as its tables allow, so `dkcp stats` exits 0 for it; `usage_schema_newer` is a refusal of the recorder only |
| A13 | `query` | A request that tells an empty text from an absent one, so that `sensitivity_max: ""` can be refused (CL13) | Closed: `query.ParseRequest` refuses an empty text in every field (`request_invalid`), and the command refuses the flag before that |
| A14 | `validate` | The notice `file_checks_skipped` in every list, whatever `MaxDiagnostics` is | Closed: `diag.Collector.AddNotice`. Before, a manifest with many warnings pushed the notice out of the list, and nothing told the caller that files were skipped |

The command module names `go.yaml.in/yaml/v4` in its `go.mod` as an indirect requirement. It is the core
module's one dependency, at the core's version, and is needed by any module that imports `manifest`.

## 3. Decisions that are not findings

- **One rule for exit codes.** Exit code 1 is the answer "no" about the input a command was asked about: the
  manifest, its envelope, the content its hashes cover, the usage log, a code. Exit code 2 is no answer: wrong arguments, a file
  that is missing or cannot be read at all, a key file that cannot be used, a file that cannot be written. A
  manifest over the size limit is a manifest that is refused, so it is exit 1 with `too_large` in `validate`,
  `hash --check`, `sign` and `verify` alike; an envelope over its limit is exit 1 with `envelope_too_large`. A key
  file over its limit is exit 2 (`file_too_large`): the key is a tool of the command, not what it is asked about.
  `hash` without `--check` asks no question, so a path it cannot hash is exit 2. `dkcp stats` has one "no": there
  is no usage database, so nothing has been recorded (`no_data`, exit 1, as upstream's `kcp stats` exits). That is
  an answer about the usage log, as "no envelope" is an answer about a manifest. A database that exists and
  cannot be used, a symbolic link to nothing at its place, a wrong period and wrong arguments are exit 2. A
  database without events is exit 0. `dkcp query` is asked a question, and the manifest is what it answers from, as
  a key file is for `verify`. So a question that no unit answers is exit 1 (`no_results`), and a manifest that is
  invalid (`manifest_invalid`) or over the size limit (`too_large`) is exit 2 there, and in no other command. A run
  that a limit ended before the answer was known is exit 2 (`file_checks_skipped`). `TestExitCodeRule` has one row
  for each case.
- **`dkcp validate --check-files` looks at the directory of the manifest.** `--root` names a directory above it and
  moves nothing: unit paths stay relative to the manifest, and no read leaves its directory. A manifest that is not
  inside `--root` is refused (`manifest_outside_root`), decided by the identity of the directories. The command
  reads no manifest from standard input: a stream has no directory, so its unit paths would name nothing.
- **Two of the validator's limits have a flag,** `--max-dir-entries` and `--max-hash-bytes`: a large directory and
  much hashed content are properties of a real project, and without the flag its answer would stay `incomplete`.
  The limit on paths examined (100,000) has none, because a manifest of 1 MiB does not name that many in practice.
  The limit on the size of one file has none, because `dkcp hash` has the same one and content over it is an error.
- **`dkcp query` has two default scorers.** The words of a question get `guarded` and `--term` gets `baseline`. Q1
  measured the two on 30 questions: an expected unit is first for 28 under `guarded` and 23 under `baseline`, with
  a mean reciprocal rank of 0.9518 against 0.8563; Q9 counted 43 pairs of a question and a `not_for` entry that
  fire by whole words, against 345 by substring. Explicit terms are the request of the spec, so they get the text
  of the spec and an answer that can be compared with another implementation's. The output names the scorer.
- **`dkcp query --json` prints a `query.Response`, also for a refusal:** `{"error": {"code", "message"}}`, where the
  other commands print `{"error": code, "message"}`. One type then reads every document of the command, whether the
  engine or the command refused. The errors of an invalid manifest are in one more member, `diagnostics`.
- **Filters that default to true are switches with the opposite name** (`--include-deprecated`, `--no-summaries`).
  With `--exclude-deprecated false` the flag package would leave the filter on and make "false" a word of the
  question.
- **One way to a terminal.** Every command writes text through `terminal.printf`, which escapes each argument
  (`printable`), and JSON through `App.writeJSON`. A test reads the package and fails on a write to a stream
  anywhere else; `TestNoCommandWritesAHostileValue` runs every command with a value that forges a line in each
  place it reads one. The one exception is the protocol stream of `dkcp mcp` on stdio.
- **No file is written into hashed content.** `dkcp sign` refuses an envelope file that lies in a directory unit
  with a `content_hash`, or that is a file unit with one (`output_in_hashed_unit`, exit 2). The place is compared by
  file identity, with symbolic links resolved, never by the text of the path. `--out` that names the manifest or
  the key file is refused the same way. `dkcp keygen` creates both of its files with `O_EXCL`, so neither can take
  the place of an existing file; it reads no manifest and so cannot know that a key file lands in a unit, but the
  unit's hash is then wrong and `dkcp sign` refuses.
- **A symbolic link to nothing is a file that cannot be read.** At the place of the envelope it is
  `file_unreadable` (exit 2), not `envelope_missing`: something is there.
- **`dkcp hash` takes paths relative to `--root`.** An absolute path, and a path that leaves the root, is refused
  with `content_escapes_root`. Nothing is read outside the root, also not through a symbolic link, because every
  read goes through `os.Root`.
- **A content hash that cannot be verified counts as a mismatch for the exit code.** A missing file, a malformed
  digest and a unit that contains the manifest are each exit 1 in `hash --check`, with their own code.
- **`dkcp verify` needs one matching key, not one for each signature.** Every signature of an envelope covers the
  same bytes, so one valid signature by a given key shows that the holder of that key signed them. A second
  signature by a key that was not given takes nothing away, as long as it does not fail.
- **The default key id is derived from the public key.** `dkcp keygen` and `dkcp sign` compute the same id with
  no file to record it in. A private key file is one PEM block and has no place for an id.
- **`dkcp sign` writes one signature.** `signature.Sign` can write additional signatures; the command has no flag
  for a second key yet.
- **`dkcp check` and `dkcp init` scan with the same rules,** the package `scaffold`, so a new scaffold has no drift. A
  project that gives `init` its own patterns gives them to `check` too; there is no configuration file yet.
- **`depends_on` of a scaffold comes from links.** §4.7 (`SPEC.md:2515`) means units to load before this one, and a link
  says less. It is the only relation a tool can read without a model, and the marker leaves it to a person. The link
  that would close a cycle is left out, as a reader ignores it (`SPEC.md:2525-2526`).
- **A scaffold never reads `.gitignore`.** What a manifest describes should not depend on the version control system, and
  a wanted file that is ignored would go missing without a word. Known directories of dependencies and build output are
  left out by name, and the command lists them.
- **A manifest is replaced only over the bytes that were read.** `sync --write` and `accept` read the file again before
  the rename and refuse when it changed (`file_changed`). A symbolic link is followed inside the directory of the
  manifest and refused when it leaves it (`link_leaves_directory`): a repository must not make a tool write elsewhere.
