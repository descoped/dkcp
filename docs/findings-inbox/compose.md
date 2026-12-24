# Findings inbox: the compose package

What implementing `compose/` (manifest composition, SPEC §3.11, RFC-0014) and writing the cases in
`conformance/proposed/composition/` showed. `SPEC.md:n` is a line at tag `v0.34.0`; `RFC-0014:n`, `RFC-0020:n` and
`RFC-0022:n` are lines of the RFC files at the same tag.

The package resolves a manifest and the manifests it includes into one plain manifest, with the origin and the
integrity state of every unit beside it. It is deterministic: it reads no clock, opens no network connection, calls
no model, and reads files only through a loader (`RootLoader`, over `os.Root`).

Each entry below is a place where the text contradicts itself, an RFC and the text differ, or the text is silent
and a choice had to be made. Each gives the evidence, what dkcp does, the rule it rests on, the proposed spec
change and the case that pins it. They are K1 to K25 in section 16 of
[`docs/spec-findings.md`](../spec-findings.md).

The rule behind most choices is R3: a field that limits or grants must never become more permissive through
composition. An included unit gains no access and no authority from the composing file, and what cannot be read or
checked is treated as the restrictive case.

## 1. Summary

| # | Finding | Chosen | Relation |
|---|---|---|---|
| K1 | The suite has no fixture for composition | A case format and 74 cases | adds to C1, C2 |
| K2 | The prefix separator is `:` in the spec and `/` in RFC-0014; `as` has no grammar; a prefixed id is outside the id pattern | `:`; the id pattern for `as`; prefixes stack | adds to P5 |
| K3 | References inside an included manifest under a prefix | Every reference to a unit id takes the prefix; aliases do not, and a collision of aliases is reported | new |
| K4 | A collision between two includes: silent or not, and where the winner stands | Later wins, a warning, the later position; a diamond is silent | answers RFC-0014 open question 3 |
| K5 | A local unit "wins" (spec) or is "an implicit override" (RFC) | It replaces the included unit as a whole | new |
| K6 | Which root defaults apply to an included unit | Those of the file the unit is written in, and no others | answers RFC-0014 open question 1 |
| K7 | Root statements of an included manifest that bind an agent | Lost attestation is an error; the rest is named in a warning | new |
| K8 | What a "field" of an override is, and whether an override may widen | A top-level field, replaced whole; widening is applied and reported | new |
| K9 | References to an excluded unit | Left dangling, with a warning | new |
| K10 | No limit on depth, count or size | Depth 5, 50 include entries, 100,000 units, 1,000,000 references, 16 MiB | adds to T6, P7 |
| K11 | A cycle is an error in the rule and a warning in C15 | An error, with the members in a stable order | new |
| K12 | The base of a `source` and of an included unit's `path` | The declaring manifest; inside the root the consumer opened | settles P6 |
| K13 | Remote sources, and three grammars for `source` | Not fetched by this package; refused with a code | adds to T6, T7 |
| K14 | "Verified iff the hash or the signer matches" against "failed when a declared pin does not match" | Every declared pin must hold | new |
| K15 | A failed include keeps its units as pointers | The composition fails; the bytes are not parsed. On request the include entry is carried as the pointer, with no units | corrects `SPEC.md:1273-1279` |
| K16 | The state of a unit that passed through two includes | The weakest state on its chain | new |
| K17 | An include, override or exclude that cannot be read | An error | adds to V13 |
| K18 | A manifest that only composes | Needs no units of its own | settles P4 |
| K19 | The computed root hints after composition | Carried only when they hold for the composed units | new |
| K20 | Whether the namespace of a prefix is closed | A prefix belongs to one manifest; anything else is an error | adds to K2, K3 |
| K21 | A ceiling reads a value by who stated it, and a composed unit has one place for a default and a statement | Every accessor gives the answer of the unit's own manifest; unreadable stays unreadable | adds to K6 |
| K22 | For which units a root statement speaks, and which of two statements about attestation holds | For every unit a manifest declares or passes on; the statements must be the same | adds to K7 |
| K23 | An override can widen through a field it is not obviously about | Reported like the others | adds to K8 |
| K24 | An override with a limit that cannot be read | An error | adds to K8, K17 |
| K25 | A unit that cannot be read | An error | adds to V13, K17 |

## 2. The entries

### K1. The suite has no fixture for composition

- **Evidence.** No YAML file under `conformance/upstream/fixtures/` has a root `composition` block. The one file
  with the word in its name, `eligibility/composition.yaml`, is about how the eligibility rules of a playbook
  compose (RFC-0028). `SPEC.md:1286-1287` puts `includes`, `overrides` and `excludes` at Level 1 and `as`,
  `integrity` and recursion at Level 2, and C15 and C17 (`SPEC.md:4755-4760`, `:4767-4772`) are conformance
  requirements. None has a test in the suite.
- **What dkcp does.** `TestConformanceUpstreamComposition` finds every upstream fixture with a root composition
  block and asserts the totals: 0 passed, 0 failed, 0 skipped. `conformance/proposed/composition/` holds 74 cases
  in a directory-per-case format that keeps the keys of the validation pairs (`valid`, `unit_count`, `values`,
  `warnings`), so a runner that composes before it validates can run them.
- **Rule.** R4: every MUST a test.
- **Proposed spec change.** Adopt the format and the nine cases that pin the text as it is; decide the 63 open
  ones and the two that depart from the text (K15).
- **Cases.** `order-includes-overrides-excludes-local`, `override-replaces-field-and-inherits`,
  `override-and-exclude-of-unknown-id-warn`.

### K2. The prefix: separator, grammar, and the id pattern

- **Evidence.** `SPEC.md:1244`: "Applied as `<prefix>:<id>`". `RFC-0014:85-86`: "rewritten to
  `<namespace>/<original-id>`". The pattern of a unit id (§4.2, finding P5) has no colon and no slash, so every
  prefixed id is outside it. Nothing says what `as` may contain, or how the prefixes of an include inside an
  include combine (recursion is Level 2, `SPEC.md:1286-1287`).
- **What dkcp does.** The colon, as the spec says. `as` must match the id pattern, lowercase letters, digits, dots
  and hyphens, and be at most 64 characters, because it is written onto every id and reference of the include;
  anything else is the error `composition_prefix_invalid`. Prefixes stack, the outermost first:
  `b:c:xray`. `validate.Options.QualifiedIDs` accepts such an id in a composed manifest; in a manifest as written
  a colon in a unit id stays outside the pattern.
- **Rule.** Without a grammar a prefix may hold a colon, and then prefixing is not injective: `a:b` on unit `c`
  and `a` on unit `b:c` are both `a:b:c`. With the id pattern for `as`, two different prefixes can never produce
  one id from two different ids that follow the pattern.
- **Proposed spec change.** One separator in the spec and the RFC. "`as` MUST match `^[a-z0-9.\-]{1,64}$`." "The id of
  a unit in a composed manifest is one or more prefixes and an id, joined by colons, the outermost prefix first."
- **Cases.** `prefix-applied-to-ids`, `prefix-with-colon-refused`, `prefix-nested`.

### K3. References inside an included manifest under a prefix

- **Evidence.** The text prefixes "all unit ids from this source" (`SPEC.md:1244`) and says that
  `superseded_by` in the composing manifest may use `namespace:id` (`SPEC.md:1265`). It says nothing of
  `depends_on`, `supersedes`, `temporal.superseded_by`, `discovery.contradicted_by`, the `hints` references,
  `steps[].uses` and the relationships inside the included manifest. Left as written, each of them names no unit after prefixing, or
  names a unit of another file.
- **What dkcp does.** Every reference to a unit id in the included manifest takes the prefix with the id:
  `depends_on`, `supersedes`, `temporal.superseded_by`, `discovery.contradicted_by`, `hints.summary_unit`,
  `hints.summary_of`, `hints.chunk_of`, `steps[].uses`, and `from` and `to` of a relationship. A reference that names no unit takes it
  too.
- **Aliases.** They take no prefix: they are not unit ids, are not valid targets of a reference, an override or an
  exclude (`SPEC.md:1724`), and may hold no colon (`SPEC.md:1709`). An alias must be unique "after composition
  resolution" (`SPEC.md:1714-1715`), so two files that are right on their own can collide, and so can one file under
  two prefixes. `composition_alias_collision`, a warning, names both units and the file of the first. The alias
  stays on both. `RFC-0023:372-373` says the opposite: "Namespace prefixes (`as`) apply to aliases: if a source is
  included with `as: upstream`, alias `foo` becomes `upstream/foo` in the composed result". The text of the spec wins
  over an RFC, and its pattern for an alias allows neither a slash nor a colon.
  A consumer that looks the alias up in the composed manifest finds, by the tie-break of `SPEC.md:1716-1719`, the
  unit with that id if there is one, else the unit that declares the alias first. Included units stand in the order
  of the includes and local units last, so for an alias the earlier include wins and the composing manifest loses,
  where for an id it is the other way round. Two units of one file that share an alias are the validator's finding
  (`alias_collision`), which also sees every collision of the composed manifest.
- **Relationships** of an included manifest are carried. Two are one relationship when `from`, `to` and `type` are
  equal and neither has a field outside the model, or when one declaration arrives by two paths. Two declarations
  that write other fields are both kept, so that no field is dropped in silence.
- **Rule.** No capture. A dangling `missing` in an included manifest must not come to name the unit `missing` of
  the composing manifest: the author of the included file never referred to it. **Correction.** An earlier version
  of this entry said that the prefix on every reference is enough for that. It is not: another file could supply a
  unit under the same prefix. K20 closes the prefix. Without a prefix the ids are merged flat and a dangling
  reference may come to name a unit of another file; RFC-0014:86-87 leaves that to the author.
- **Proposed spec change.** List the fields that are rewritten with the id, and say that aliases are not, and correct
  `RFC-0023:372-373`. Say that
  the tie-break between colliding aliases follows the order of the units in the composed manifest. Say that the
  relationships of an included manifest are carried.
- **Cases.** `prefix-references-rewritten`, `alias-of-two-includes-warns`, `relationships-that-differ-are-kept`.

### K4. A collision between two includes

- **Evidence.** `SPEC.md:1235`: "later wins on id collision". RFC-0014:303-305 asks whether a collision is a
  warning or an error and proposes a warning. Nothing says where the winning unit stands in the result, or what
  the same manifest reached by two paths is.
- **What dkcp does.** The later include wins. The collision is the warning `composition_id_collision`, which names
  both sources. The winning unit stands where the later include puts it, so the order of the result is the order
  of the includes that supplied it. The same unit of the same manifest arriving twice, unchanged, is one unit and
  no collision. The units of the result are the included units that remain, in include order, followed by the
  units of the composing manifest.
- **Rule.** R3 and R5. The winner can be the more permissive unit (in the case, a `public` unit replaces a
  `restricted` one), so the collision must be seen. The position matters to anything that walks units in order.
- **Proposed spec change.** "A collision between two includes is a §7 warning naming both sources." State the
  order of units in a composed manifest.
- **Cases.** `collision-later-include-wins`, `diamond-is-not-a-cycle`.

### K5. A local unit and an included unit with one id

- **Evidence.** `SPEC.md:1237`: local units are "merged last, wins on all collisions". RFC-0014:130-132: such a
  unit "MUST be treated as an implicit override (local wins)". An override inherits the fields it does not write
  (`SPEC.md:1253`), so the two sentences differ: by the first the included unit is gone, by the second the local
  unit inherits from it.
- **What dkcp does.** The local unit replaces the included unit as a whole. The info `composition_local_replaces`
  names the source of the unit that was replaced. A local unit may be declared under a prefixed id (`core:x`) for
  this purpose and no other (K20). Overrides and excludes are applied before the local units are
  merged, so they never reach a local unit.
- **Rule.** R3. With inheritance, a local unit that writes `id`, `path` and `intent` would silently take
  `kind: skill`, `load_eligible: true` and an `execute` permission from another file, for a path its author chose.
  An author who wants inheritance writes an override.
- **Proposed spec change.** "A local unit replaces an included unit with the same id as a whole. No field is
  inherited."
- **Case.** `local-unit-replaces-whole`.

### K6. Root defaults across an include

- **Evidence.** RFC-0014:81: includes are files "whose `units[]` are merged". Many unit fields fall back to a root
  default (`language`, `license`, `indexing`, `freshness_policy`, `visibility`, `authority`, `discovery`,
  `temporal`, `delegation`, `compliance`, and `auth`, `payment`, `rate_limits`). Neither the spec nor the RFC says
  which root applies to an included unit. RFC-0014:296-298 asks the question for `freshness_policy` and proposes
  "last include wins; local declaration wins over all includes".
- **What dkcp does.** A root default applies to the units of the file it is written in. Every unit of an included
  manifest gets the defaults of its own root written onto it. When the composing manifest has includes, its ten
  content defaults are written onto its own units and are absent from the root of the composed manifest, so no
  consumer can apply them to an included unit. The blocks that describe the serving source (`trust`, `auth`,
  `payment`, `rate_limits`, `serving` and the rest of the root) are the composing manifest's. For every value the
  manifest model can compute for a unit, the composed manifest gives the value the declaring manifest gives
  (`TestDefaultsAreResolvedWhereAUnitIsDeclared`, 16 root pairs). **Correction.** That was not so for the sensitivity
  under a ceiling and for values that cannot be read; K21 is the rule and its test.
- **Rule.** R3. By the RFC's proposal a composing root with `authority: {modify: initiative}`, `indexing: open` or
  `compliance: {sensitivity: public}` grants that to every unit of every include that left the field out, and a
  unit that declared no sensitivity (unknown, `SPEC.md:2813-2814`) becomes `public`. Writing the values onto the units
  is the only form in which the result is still a plain KCP manifest that an unaware consumer reads correctly.
- **Proposed spec change.** "A root default applies to the units declared in the same file. Composition carries
  the resolved value with the unit; the root defaults of the composing manifest apply to its own units only."
- **Cases.** `defaults-stay-with-their-file`, `defaults-of-the-included-root-apply`.

### K7. Root statements of an included manifest that bind an agent

- **Evidence.** Only `units[]` are merged (RFC-0014:81). Some root statements bind an agent and have no place on a
  unit: `trust.agent_requirements.require_attestation` ("agents MUST present attestation before accessing
  `access: restricted` units", `SPEC.md:351`), `trust.audit.agent_must_log` and `require_trace_context`,
  `grant_ceiling`, `task_types` and `agents` with their authority levels and the `authority_level_scale` a unit's
  `authority_level` is read on (§3.13), and the `manifests` block that `external_depends_on` and
  `external_relationships` refer to. The text says nothing of them.
- **What dkcp does.** If an included manifest requires attestation, a restricted unit of it is in the result, and
  the composing manifest does not keep the requirement, the composition fails: `composition_attestation_lost`.
  What it takes to keep it, and for which units a manifest speaks, is K22. The author states the requirement in the composing manifest,
  or excludes the unit. The other statements are named in
  one warning for each manifest that still has a unit in the result (`composition_root_not_carried`); an audit
  flag that the composing manifest also sets, and a scale equal to the composing manifest's, are not lost and are
  not named. `external_depends_on` of an included
  unit, or written by an override of an included manifest, is dropped with the warning
  `composition_external_dropped`: the id it uses could name another manifest in
  the composing file. The `manifests` block is named when an entry has the relationship `governs`, or one that is
  misspelt or cannot be read, or when the block cannot be read: a governing manifest can put a floor on the units
  (C21, FD13), and the other relationships bind nothing.
- **Rule.** R3: attestation is a gate on restricted units, and dropping it opens them. The audit flags and the
  authority ceilings are not gates this package can transfer, so they are reported and not guessed.
- **Proposed spec change.** Say what composition does with each root block. At the least: "A composing manifest
  MUST state every `agent_requirements` and `audit` requirement of the manifests it includes; a validator MUST
  reject a composition that drops one."
- **Cases.** `attestation-requirement-lost`, `attestation-requirement-kept`, `root-statements-not-carried`,
  `external-dependency-of-an-override-dropped`, `governing-manifest-not-carried`.

### K8. Overrides: what a field is, and widening

- **Evidence.** `SPEC.md:1253`: "Any unit field declared here replaces the corresponding field on the referenced
  unit. Fields not declared are inherited from the original." A unit has blocks (`temporal`, `delegation`,
  `compliance`, `authority`, `hints`). The text does not say whether a block is a field or its keys are. It sets no
  limit on what an override may change: `access: public` on a restricted unit of another team's manifest is "any
  unit field".
- **What dkcp does.** A field is a top-level field of the unit, and a block is replaced as a whole. Overrides are
  applied in order, so a later one wins; the `id` never changes. A describing field that is written with a value of
  the wrong type keeps the unit's own value; a limiting field is an error (K24). A `path` written on an override is relative to the file
  the override is in. When an override makes a unit more permissive than its manifest declares it, the override is
  applied and the warning `composition_override_widens` names the unit, the fields and the declaring manifest. The
  fields compared are `access`, `sensitivity`, each `authority` action, `load_eligible`, `indexing`, the
  `delegation` constraints, the `compliance` lists (a regulation or restriction removed, any change to
  `data_residency`), `not_for_strict` and the entries of a strict `not_for`, the age limit of `freshness_policy`,
  the validity window, and those of K23. An override of `payment` or `rate_limits` is not reported, on purpose: what a
  unit costs says nothing about who may read it. A sensitivity or an indexing permission declared where the
  unit had none counts as wider: a unit without them is of unknown sensitivity and declares no permission
  (`SPEC.md:2813-2814`, `:2508-2509`). A bound that the unit declared and the override replaces
  (`action_scope`, `authority_level`, `charter`, `steps`, `visibility`, `auth`, `auth_scope`,
  `requires_capabilities`, `content_hash`, `validated`) is named in the same warning without a verdict: a scope, a
  level, a list of conditions, a list of methods and a digest have no order that composition can compare.
  `action_scope` and `steps` are named also where the unit had none, because a unit without them may do nothing. An
  entry of a strict `not_for` or of a `compliance` list that could not be read counts as removed when the list is
  replaced.
  `TestEveryUnitFieldIsClassified` fails for a unit field that is neither compared, nor named this way, nor listed
  as describing with a reason.
- **Rule.** The text allows it, and refusing it would protect nothing: the composing author can write a local unit
  with the same id, path and any access (K5). What R3 requires is that it never happens in silence. Replacing a
  block whole can also drop a constraint (`delegation: {max_depth: 1}` over a block that had `audit_chain: true`);
  that is reported as widening too.
- **Proposed spec change.** Define "field" for a block. Either "an override MUST NOT make `access`, `sensitivity`,
  `authority`, `indexing`, `delegation` or `load_eligible` more permissive", or "a tool MUST warn when it does".
- **Cases.** `override-replaces-field-and-inherits`, `override-replaces-block-whole`, `override-widens-access`.

### K9. References to an excluded unit

- **Evidence.** `SPEC.md:1259` defines the exclude and the warning for an unknown id. Nothing says what becomes of
  a `depends_on`, a `steps[].uses`, a `superseded_by` or a relationship that names the excluded unit.
- **What dkcp does.** The reference is left as written. It names no unit, and the rule for a dangling reference
  applies to it in the validator (`dangling_depends_on` and the like). The exclude gives the warning
  `composition_exclude_referenced`, which lists up to four of the units and relationships that still name the
  excluded unit. An exclude names a unit once; a second exclude of the same id is not a second warning.
- **Rule.** R1: a recovery is defined, not improvised. Removing the reference would change a unit its author did
  not touch; refusing the exclude would make the suppression of an obsolete unit impossible.
- **Proposed spec change.** "A reference to an excluded unit is a dangling reference, with the consequence §4.7
  gives it. An exclude that leaves one is a §7 warning."
- **Case.** `exclude-leaves-references`.

### K10. No limit on depth, count or size

- **Evidence.** Recursive composition is Level 2 (`SPEC.md:1286-1287`). Cycle detection is required
  (`SPEC.md:1263`, `:1476`). No depth, no count of includes and no total size is given. T6 found the same for
  federation and proposed depth 5.
- **What dkcp does.** Five limits, each an error with its own code: a chain of at most 5 includes
  (`composition_too_deep`), at most 50 include entries over all manifests (`composition_too_many_includes`), at
  most 100,000 units handled (`composition_too_many_units`), at most 1,000,000 relationships, references
  between units and aliases handled (`composition_too_many_references`), at most 16 MiB read in total
  (`composition_too_large`), besides the document limits on each file. A unit, a relationship, a reference and an alias
  count every time they are merged into a manifest: ten includes per level over five levels multiply a leaf by
  100,000, so a count of files or of bytes read does not bound the result. A manifest reached by two paths is read and
  composed once. No limit counts an override: the work of all of them is linear in the bytes read, and the context is
  checked for each, so a deadline ends a run in the middle of a file. Ten thousand includes of one file are refused at the fifty-first entry; a diamond twenty wide reads
  the shared file once.
- **Rule.** Bounded input (P7). A limit that is passed in silence would give a manifest without the
  deeper files, and with them their excludes and overrides, so each limit is an error.
- **Proposed spec change.** "A consumer MUST support a depth of 5 and MAY refuse more; it MUST report a refusal as
  an error." State a minimum for the number of includes.
- **Cases.** `depth-five-allowed`, `depth-six-refused`.

### K11. Cycles: error or warning

- **Evidence.** `SPEC.md:1263`: "Circular includes MUST be detected and reported as a manifest error (not a §7
  warning)." C15, `SPEC.md:4755-4760`: a consumer "emits §7 warnings for `integrity` mismatches, circular includes,
  and override/exclude references to nonexistent unit ids".
- **What dkcp does.** An error, `composition_cycle`. The message and `Result.Cycle` name the members in the order
  they include each other, starting with the name that sorts first, so the report is the same whichever manifest
  the resolution starts at. A manifest that includes itself is a cycle of one. Two paths to one manifest are not a
  cycle.
- **Rule.** The normative rule over the summary in the conformance list.
- **Proposed spec change.** Remove "circular includes" from the warnings of C15.
- **Cases.** `cycle-is-an-error`, `cycle-members-in-stable-order`, `diamond-is-not-a-cycle`.

### K12. The base of a source and of an included unit's path

- **Evidence.** `SPEC.md:1243`: `source` is a "Relative path or URL". Relative to what is not said; nor whether it
  may leave the directory of the manifest (P6 left this open). RFC-0014:232-243 composes
  `../platform/knowledge.yaml` from `eu/knowledge.yaml`. Nothing says what the `path` of an included unit is
  relative to once it is in another manifest.
- **What dkcp does.** A source is relative to the manifest that declares it. It goes through the lexical path rule
  of unit paths (no absolute path, backslash, drive letter, encoded separator or control character) and must stay
  under the root the caller opened; inside that root it may leave the manifest's directory, as the RFC's example
  does. `RootLoader` reads through `os.Root`, which also refuses a symbolic link that leaves the root, and reads
  regular files only. The `path` of an included unit is relative to its own manifest. In the composed manifest it
  is rewritten to be relative to the composing manifest, which gives `../platform/docs/deploy.md` for a sibling
  include and an absolute URL for a remote one: neither can be opened as a file under the composing manifest's
  directory by a consumer that does not know about composition. A file name such as `./a:b.md` keeps its `./`, without
  which it would begin with a scheme, and the path of a remote unit that is no URL reference (`docs/100%.md`) is
  encoded into the URL. `Provenance` keeps the path as written and the
  manifest it is relative to, and `Result.Location` gives the file. A remote manifest cannot include a local file,
  whatever the loader would resolve the reference to.
- **Rule.** P6 and R3: the boundary is the root the consumer was given, and a consumer that does not know about
  composition must fail to open a file rather than open another one.
- **Proposed spec change.** "A relative `source` is resolved against the manifest that declares it. A consumer
  MUST refuse a source outside the root it was given. The `path` of an included unit is relative to the manifest
  that declares the unit."
- **Cases.** `source-relative-to-declaring-manifest`, `source-leaves-the-root`, `path-with-a-colon-stays-a-file`.

### K13. Remote sources

- **Evidence.** `SPEC.md:1243`: "Relative path or URL". RFC-0014:82-83: "the same grammar as CATALOG-SPEC.md §5
  (local paths, raw HTTPS, git references)". `SPEC.md:1283-1284`: "Remote-include verification is a pre-render
  evidence-resolution step". The scheme is not restricted in §3.11, and the address rules for federation
  (finding T7) are not referred to.
- **What dkcp does.** This package fetches nothing. A caller supplies a `Loader`; `RootLoader` reads files and
  refuses every reference with a scheme (`composition_remote_unsupported`). A remote source that no loader accepts
  is an error and never a skip. A loader that fetches must go through `federation/netguard`; the composition then
  treats the remote manifest like a local one, and the path of its units becomes an absolute URL.
- **Rule.** The core is deterministic and opens no network connection outside `federation`. A skipped include
  would drop the units of the include and nothing else, and the manifest would look complete.
- **Proposed spec change.** One grammar for `source`. "`https` only; the address rules of §3.6 apply. A consumer
  that does not fetch MUST report a remote include as an error."
- **Case.** `remote-source-not-fetched`.

### K14. The integrity states

- **Evidence.** `SPEC.md:1269-1272`: "An include is integrity-verified iff a present `manifest_hash` matches the
  fetched source bytes, or a present `expected_signer` matches a valid signature on the fetched source. An include
  with no `integrity` block is unverified; one whose declared pin is present but does not match is failed."
  RFC-0022:105-121 says the same with "at least one of". With both pins declared and one matching, the include is
  verified by the first sentence and failed by the second. The states for an empty `integrity` block, for a pin
  that cannot be read (a hash written as one string, an unknown algorithm, a digest of the wrong length) and for
  a signer pin on a consumer that cannot check signatures are not given.
- **What dkcp does.** Every declared pin must hold. `verified`: at least one pin is declared and each one matched.
  `failed`: a declared pin does not match or cannot be read. `unverified`: no pin, an empty block, or a signer pin
  that was not checked because the caller gave no signer check (`composition_signer_not_checked`, a warning). The
  hash is computed on the exact bytes that are then parsed, read once; `sha256`, `sha384` and `sha512`, hex in
  either case. The signer check is a function the caller supplies (`Options.Signer`), so this package does not
  import `signature` and decides no tier.
- **Rule.** R3 and R6. An author who wrote two pins asked for two checks. A pin that is written and cannot be read
  is not "no pin": the author asked for a check that cannot be made. A pin that was not checked is not a pin that
  matched.
- **Proposed spec change.** "An include is verified iff it declares at least one pin and every declared pin
  matches; failed iff a declared pin does not match or is malformed; unverified otherwise." Name the state of a
  signer pin that a consumer cannot check.
- **Cases.** `integrity-hash-verified`, `integrity-hash-covers-raw-bytes`, `integrity-signer-not-checked`,
  `integrity-one-pin-fails`, `integrity-unreadable-pin-fails`.

### K15. A failed include

- **Evidence.** `SPEC.md:1273-1279` and C17 (`:4767-4772`): "A `failed` include MUST render its units
  `load_eligible: false` at every tier and MUST emit a §7 warning recording the field, expected value, and
  observed value." So the units of a failed include stay in the result, as pointers. Two things follow that the
  text does not address. The ids of those units are known only by parsing the bytes that failed the pin. And
  `load_eligible` is a field of `skill` and `playbook` units; on a `knowledge` unit it is a validator error
  (`SPEC.md:2193`), so a composed manifest cannot mark a unit as a pointer. The mark exists only in the output of
  the step that renders.
- **What dkcp does.** A failed include fails the composition: the error `composition_integrity_failed` records the
  field, the expected value and the observed value, the bytes are not parsed, and there is no composed manifest.
  `Result.Includes` and `Result.Sources` still say which include failed and with which digest. This is stricter
  than the text and never more permissive: no unit of a failed include is ever load-eligible, because none is
  rendered.
- **Rule.** R6 and R3. A failed pin says that the bytes are not the bytes the author reviewed. Kept as pointers,
  the units of those bytes still decide ids, win collisions against earlier includes, and bring their own
  `access`, `sensitivity`, triggers and paths into queries; `load_eligible` covers none of that. Subresource
  Integrity and lock files take the same position: a mismatch stops the load.
- **The option to go on.** `compose.Options.KeepFailedIncludesAsPointers`, off by default, is for a caller that
  wants the outcome of the text to compare: the composition goes on and the failure is a warning
  (`composition_include_failed`, with field, expected and observed value). Two readings of "pointer" were
  weighed.
  - *The units are parsed and marked failed, every granting field read as most restrictive.* Not chosen; it
    cannot be made safe in a result that is a plain manifest. The mark would live beside the manifest
    (`Result.Units[i].Integrity`), and a consumer that takes the manifest alone would serve the units as written.
    Writing the restriction onto the unit needs a list of every field that grants, which fails open for a field
    added later, and the field that says "do not load" is not valid on a `knowledge` unit. The `path` of the unit
    is itself the grant. The ids, intents and triggers would still come from the bytes that failed.
  - *The include is carried as one entry with no units.* Chosen. No byte of the failed file is parsed. The
    pointer is the include entry: `Result.Includes[i]` with `Integrity: Failed`, `Pointer: true` and the pin, the
    declared value and the value found; `Result.Sources` has the digest of the bytes and no manifest. No unit of
    the include is in the composed manifest, so no field of one can grant anything.
  Leaving units out can still change what another unit is: within one list a later include replaces an earlier
  unit with the same id, so without the failed include the earlier unit would come back. The option therefore
  goes on only when that cannot happen: the include has an `as` prefix, and the bytes are not part of the
  composition through another entry. The prefix belongs to the include alone, at this level and at every level above
  (K20), so no other unit has an id that a unit of the include could have had; an include that is kept as a pointer
  holds its prefix. In every other case the composition fails, option or not. An override or exclude that names a
  unit of the include finds none and reports `composition_target_unknown`.
  What the option does not give: the list of the units that failed. A caller that compares unit lists with an
  implementation of the text will find the units of the failed include absent here and present, not
  load-eligible, there.
- **Proposed spec change.** "A failed include MUST fail the resolution. A consumer MUST NOT parse its bytes."
  Or, to let a consumer go on: "A failed include is reported with the field, the expected value and the observed
  value. Its units are not part of the result." If the units are to stay: say which of their fields a consumer
  may still use, and what a later-wins collision between a failed unit and a verified one gives.
- **Cases.** `integrity-hash-mismatch-fails`, `integrity-one-pin-fails`; with the option,
  `integrity-failed-include-kept-as-pointer` and `integrity-failed-include-not-kept-without-prefix`. The text settles
  the outcome of the first and the third, and both depart from it on purpose. They have `_departs` and not `_open`, and
  are counted apart.

### K16. Unverified includes, recursion and trust

- **Evidence.** `SPEC.md:1273-1282`: units from an unverified include are not load-eligible at the `trusted` tier;
  "a signature over the composing file authenticates the `source:` directive, not the bytes the source resolves
  to"; the tier comes "from the composing file's signature only" and "the trust tier of included sources does not
  propagate". RFC-0022:157-162: a local include is not authenticated by proximity. The states are defined for an
  include. A unit that reached the result through two includes has no defined state; RFC-0022:294-298 leaves
  recursion as future work.
- **What dkcp does.** The units of an unverified include are in the result, and the info
  `composition_include_unverified` names the include. Each unit carries its origin and its state in
  `Result.Units`: the weakest state of the includes it passed through. A pin on `middle.yaml` covers the directive
  in it that names `leaf.yaml`, not the bytes of `leaf.yaml`, so a unit of `leaf.yaml` is verified only when
  `middle.yaml` pins it too. One manifest named by two include entries is judged per entry. Composition raises no
  trust and decides no tier: the step that tiers reads the state per unit and demotes.
- **Rule.** R3, and the spec's own sentence about what a signature covers, applied one level down.
- **Proposed spec change.** "A unit that reached the composed manifest through several includes is verified iff
  every include on the way is verified."
- **Cases.** `integrity-no-pin-unverified`, `integrity-weakest-along-the-chain`.

### K17. Entries of the composition block that cannot be read

- **Evidence.** `source` and `id` are REQUIRED (`SPEC.md:1243`, `:1252`, `:1259`). No consequence is given for an
  include without a source, an override or an exclude without an id, an entry that is text and not a mapping, or
  a `composition` block that is a list. V13 found the same gap for other lists.
- **What dkcp does.** Each is the error `composition_entry_malformed`, and the composition fails. `dkcp validate`,
  which reads the composing file only, gives an error too for an entry, a list or a block of the wrong type
  (`list_entry_malformed`, V13) and for a pin that cannot be read.
- **Rule.** R3, as in V13: what the entry would have done is unknown. An exclude written as `- alpha` and dropped
  in silence leaves in the result the unit the author meant to suppress; a dropped override may have been the one
  that narrowed `access`.
- **Proposed spec change.** "An entry of `includes`, `overrides` or `excludes` that is not a mapping, or lacks its
  required field, is a manifest error."
- **Cases.** `include-without-source-refused`, `exclude-without-id-refused`.

### K18. A manifest that only composes

- **Evidence.** `units` is required and must not be empty (`edge-cases/valid-empty-units` expects an invalid
  manifest). P4 left open whether a manifest that only composes needs units of its own. RFC-0014:128-130: a
  manifest "MAY declare its own `units[]` in addition to a `composition` block". RFC-0014:312-313 also says that a
  parser without composition "MUST silently ignore the `composition` block and serve only the `units[]` declared
  directly in the file", while `SPEC.md:1286` puts includes at Level 1.
- **What dkcp does.** A manifest with at least one include may leave out `units` or write an empty list: the
  validator does not report `units_missing` or `units_empty` for it. The rule is judged on the composed manifest,
  which is invalid when it has no units. An included file without `project`, or with neither units nor includes, is
  refused (`composition_source_invalid`), as `SPEC.md:3695-3700` has a parser reject it and as federation does (FD19).
- **Rule.** The purpose stated in `SPEC.md:1201-1204`: sharing a base without copying. A regional manifest that
  only includes, overrides and excludes is the plainest use of it.
- **Proposed spec change.** "`units` MAY be absent when `composition.includes` is not empty. The composed manifest
  MUST have at least one unit." Drop the "silently ignore" sentence of the RFC, or keep it and take composition
  out of Level 1.
- **Cases.** `includes-only-no-local-units`, `included-file-without-units-refused`,
  `included-file-without-project-refused`.

### K19. The computed root hints after composition

- **Evidence.** `SPEC.md:2710-2714`: `total_token_estimate` is the "advisory sum of all unit `token_estimate`
  values", `unit_count` the "total number of units declared in this manifest", `has_summaries` and `has_chunks`
  say that at least one unit "in this manifest" has the property. `:2716`: the sum "SHOULD be recomputed by
  tooling when unit estimates change". §3.11 does not mention the root hints. For a manifest with includes the
  values of the file as written and of the composed manifest differ, and the text does not say which one the
  author writes.
- **What dkcp does.** The composed manifest carries a computed root hint of the composing manifest only when it
  equals the value of the composed units: the number of units, the sum of their `token_estimate` values (it
  saturates), whether one has `summary_available: true`, whether one is `chunked: true`. A value that does not
  hold is left out, and one `composition_root_not_carried` warning names the hints that were left out. Nothing is
  written that the author did not write. `recommended_entry_point` is carried as written; the validator judges
  whether it names a unit. The root hints of an included manifest are not carried, like its other root blocks.
  A manifest without a composition block is returned as written.
- **Rule.** A composed manifest must not carry a number that is wrong. An agent plans its context budget on
  `total_token_estimate`.
- **Proposed spec change.** "In a manifest with a `composition` block the computed root hints describe the
  composed manifest. A tool that writes a composed manifest MUST recompute them or leave them out."
- **Cases.** `root-hints-recomputed`, `root-hints-that-hold-are-kept`.

### K20. The namespace of a prefix

- **Evidence.** `SPEC.md:1244`: `as` is the "namespace prefix for all unit ids from this source". Nothing says that
  no other source may supply an id under it. Three routes were found, each reproduced with a composition that gave
  no warning. In all of them `a.yaml` is included `as: core` and its unit `x` depends on a `y` that `a.yaml` does
  not have, so the composed reference is `core:y`:
  1. another included file declares `id: "core:y"`. An id with a colon is against `SPEC.md:1681-1682`; the
     validator warns (`unit_id_pattern`), and the text gives no consequence for a composition;
  2. a file included without a prefix itself includes a third file `as: core`, which has a unit `y`. No file writes
     a colon. The same happens one level up, between two files included without a prefix;
  3. a second include has the same `as: core`. The text does not say whether that is allowed. RFC-0014:136-137
     assumes it is not: "Later includes win on collision (flat merge). Namespaced includes do not collide."
  `depends_on`, `superseded_by`, `steps[].uses` and the `hints` references decide what an agent loads next, so a
  captured one leads it into a file that the author of `a.yaml` never named.
- **What dkcp does.** A prefix belongs to one manifest.
  - A declared unit id that contains a colon is the error `composition_id_invalid`, one for each such id, in every
    manifest that takes part in a composition of files. One use is allowed, at every level: the unit replaces a unit
    that an include of the same manifest supplies under that id, also when an exclude of that manifest removed it.
    A local unit "wins on all collisions" (`SPEC.md:1236-1237`), and under a prefix an id with a colon is the only
    way to collide. This is how a deliberate replacement is told from a capture: a replacement takes the place of a
    name that exists, and a capture adds one. To change a unit and keep its other fields, an author writes an
    override.
  - Two manifests under one prefix are the error `composition_prefix_conflict`, whether the prefix is written on
    both includes or comes from below through an include without a prefix, and in either order. The prefix counts
    and not the units: an include whose units are all excluded, or which is kept as a pointer (K15), holds it. One
    manifest reached twice under one prefix, by two entries or two paths, is no conflict: its units and its
    references are the same.
  - Under a prefix the prefixes of the included manifest stand behind it and belong to that manifest, so
    `one:core` and `two:core` are two namespaces.
- **Other routes that were checked.** Nested prefixes that concatenate to one string: `a:b` as a single prefix is
  refused (K2), and `a` then `b` from two parents is a conflict on `a`. A prefix equal to a unit id: no id begins
  with `core:` except those under the prefix, so `core` and `core:x` never meet. Overrides and excludes: they are
  applied in the manifest that writes them, on ids that its includes supply, and one that names nothing there is
  reported and never applied higher up. Aliases: never the target of a reference (`SPEC.md:1725-1729`).
- **What remains, by design.** An include without a prefix shares the ids of the manifest that includes it
  (RFC-0014:86-87). A reference that names no unit in its own file may then name a unit of a sibling file or of the
  including manifest. Splitting one knowledge base over files needs that. An author who does not want it writes a
  prefix.
- **Rule.** R3: a reference that names nothing must keep naming nothing. The composition fails instead of warning,
  because the composed manifest does not show which references were captured.
- **Proposed spec change.** "In a composed manifest a prefix belongs to one source. A consumer MUST report an error
  when a second source would have units under it, by the same `as` value or through an include without a prefix. A
  unit id that contains the separator is an error, unless the unit replaces a unit with that id that an include of
  the same manifest supplies."
- **Test.** `TestNoReferenceIsCaptured` composes random worlds and names, for every reference that names a unit, the
  rule by which it does: the closure of the manifest that wrote it, an include without a prefix, or a local
  replacement. `FuzzCompose` checks the same.
- **Cases.** `namespace-declared-id-refused`, `namespace-nested-include-refused`,
  `namespace-two-nested-includes-refused`, `namespace-two-includes-one-prefix-refused`,
  `namespace-one-manifest-by-two-paths`, `namespace-same-string-from-two-parents-refused`,
  `namespace-local-unit-added-refused`, `namespace-local-unit-replaces`, `namespace-prefix-equal-to-an-id`,
  `namespace-flat-include-shares-ids`.

### K21. The sensitivity under a ceiling, and values that cannot be read

- **Evidence.** The precedence of `SPEC.md:3102-3116` is the unit's `visibility.default`, the unit's `sensitivity`, the
  root `compliance.sensitivity`. For a `visibility` block at the root the text says two things (Q8), and
  `manifest.SensitivityForCeiling` takes the higher of the root default and what the unit states. So the answer depends
  on who stated a value. K6 writes the defaults of the root onto the unit, and there the two are one field: a unit with
  `sensitivity: restricted` under a root `visibility: {default: public}` became `public` under a ceiling. The other way
  round, a root `compliance: {sensitivity: restricted}` raised a unit that states `public`. And a level that cannot be
  read, which is above every ceiling, was written as its label `restricted`, which a ceiling of `restricted` admits.
- **What dkcp does.** For every accessor of package `manifest` that takes a unit, the composed manifest gives the answer
  that the unit's own manifest gives, unless an override that is reported changed it. `Manifest.WithRootDefaults` writes
  the defaults. A value is written as it was written, readable or not. The unit remembers, in memory, which visibility
  block and which compliance sensitivity came from the root. The mark is the value itself: an override that replaces the
  block replaces the mark with it.
- **What it does not give.** The manifest format has no field for the mark. A composed manifest that is written to a file
  and parsed again has the defaults as statements of the unit.
- **The exception.** `auth`, `payment` and `rate_limits` describe the source that serves the manifest (K6). A unit whose
  own manifest has none takes those of the composing manifest.
- **Rule.** R3 and R5: composition does not change what is said about a unit.
- **Proposed spec change.** "The root defaults of an included manifest keep their place in the precedence of §4.16."
  And a form for a tool that writes a composed manifest to a file.
- **Tests.** `TestEveryAccessorAnswersAsInTheOwnManifest` finds the accessors by reflection and compares 9,000 random
  compositions, with unreadable values in every field.
- **Cases.** `ceiling-stated-sensitivity-before-root-visibility`, `ceiling-stated-sensitivity-before-root-compliance`,
  `ceiling-unreadable-sensitivity-stays-unknown`.

### K22. Whose units a root statement is about, and two different statements about attestation

- **Evidence.** A manifest may declare no unit and only compose (K18). Composed on its own, its root applies to the units
  it includes. Nothing says that this still holds when a third manifest includes it. Nothing says either what holds when
  the included and the composing manifest both require attestation and name different `trusted_providers` (`SPEC.md:352`),
  another `attestation_url` (`:353`) or another `attestation_jwks` (`:354`, the trust anchor for the answers of the URL).
- **What dkcp does.** A manifest speaks for the units it declares and for those it passes on, on every path by which a
  unit arrives. `Provenance.Through` lists the manifests a unit passed through. An included manifest that supplies a
  restricted unit in either way and says anything about attestation must find the same in the composing manifest: a
  readable `require_attestation: true` when it requires attestation itself, the same set of providers, the same URL and
  the same key set, absent where they are absent. Otherwise, and when one of them cannot be read, the composition fails
  with `composition_attestation_lost`. An included manifest that says nothing about attestation is content with whatever
  the composing manifest requires. The other root statements (K7) are named in a warning, also for a manifest in the
  middle, and one that cannot be read counts as one that binds.
- **Rule.** R3. A shorter list of providers looks stricter and is refused as well: the author of the included manifest
  chose whom to trust, and a list is not a limit on another list when only one of them can be carried.
- **Proposed spec change.** "The root statements of a manifest hold for every unit of its composed result. A composing
  manifest MUST state the same `agent_requirements` as each manifest that supplies a restricted unit."
- **Tests.** `TestThrough`, `TestReviewAttestationOfAComposingIncludeIsLost`, `TestReviewAttesterListIsLost`,
  `TestReviewAttestationKeySetIsReplaced`.
- **Cases.** `attestation-required-by-a-manifest-in-the-middle`, `root-statements-of-a-manifest-in-the-middle`,
  `attestation-other-providers-refused`, `attestation-other-key-set-refused`, `attestation-same-statement-kept`.

### K23. Overrides that widen through another field

- **Evidence.** K8 asks for a report when an override makes a unit more permissive. Some fields do that for another one:
  a `visibility` block comes before the unit's `sensitivity` (`SPEC.md:3114-3116`) and a condition in it can grant an
  `authority`; a unit is not selected while its `superseded_by` successor is active (`:3562-3566`); `on_stale: block`
  stops a stale unit where the default only warns (`:1077`).
- **What dkcp does.** `composition_override_widens` also reports: a lower or newly known sensitivity under a ceiling,
  named `sensitivity`; `superseded_by` removed or changed; a weaker `on_stale` (block, degrade, warn); a reader added to
  `audience`; a `kind` that is invoked (or unknown) made one that is read; `deprecated` switched off; the status
  `deprecated` taken out of `discovery`, which withdraws a unit too (`:3288-3289`, RD27). `visibility` is
  named without a verdict where the unit had a block, and where it had none and the override writes conditions.
- **Rule.** R3, as for K8: applied, and never in silence.
- **Proposed spec change.** Name the fields whose loosening a tool must report, with the order of each.
- **Tests.** `TestReviewOverrideWidensWithoutAReport`, `TestOverrideWidens`, `TestUnreportedOverrideLoosensNothing`,
  `TestOverrideOfAWithdrawnUnitIsReported`.
- **Cases.** `override-visibility-lowers-the-ceiling`, `override-removes-a-successor`, `override-removes-a-withdrawal`.

### K24. An override with a limit that cannot be read

- **Evidence.** `SPEC.md:1253` replaces "any unit field declared here". Nothing says what `requires_capabilities: admin`
  (text, not a list) or `access: secret` on an override does. "Unknown `sensitivity` values MUST be silently ignored by
  parsers" (`:2816`) is about a unit, where an ignored value leaves the sensitivity unknown. On an override it would
  leave the value of the included unit, which may be `public`.
- **What dkcp does.** `composition_entry_malformed`, an error, when a field that limits is written with a value that
  cannot be read in full: the wrong type at any depth, a list with an entry that cannot be read, text outside the
  vocabulary of the field (a permission of a custom action too, but not an `x-` extension field, §13), a validity bound
  or a `validated` that is no date, a `content_hash` that is no digest. The fields are those of K8 and K23. Unknown text
  as a `kind` is legal and is applied. A describing field that cannot be read counts as not written (§2.1).
- **Rule.** R3, as in K17. The first version read such a value as the most restrictive one. That is no limit the author
  wrote, and for a field without a most restrictive value it was left out.
- **Proposed spec change.** "An override whose value for a limiting field cannot be read is a manifest error."
- **Tests.** `TestUnreadableLimitOnAnOverride`, `TestLimitingFieldsMustBeReadableOnAnOverride`.
- **Cases.** `override-with-an-unreadable-limit-refused`, `override-with-an-unreadable-description-ignored`.

### K25. A unit that cannot be read

- **Evidence.** V13 and K17 are about lists of the manifest and of the composition block. For `units` of a manifest that
  takes part in a composition nothing is said. An entry that is text, or a `units` that is a mapping, is an error of that
  file on its own; composed, the unit was gone and the composed manifest valid.
- **What dkcp does.** `composition_entry_malformed`, an error, for each manifest of the composition. A manifest without a
  composition block is returned as written, and the validator reports it. `relationships` that cannot be read are named in
  `composition_root_not_carried`: they limit nothing.
- **Rule.** R3: a local unit replaces an included one (K5), and the one that is missing may have been the stricter.
- **Proposed spec change.** "A list of units that cannot be read in full fails the composition."
- **Tests.** `TestReviewUnreadableUnitsAreLeftOut`, `TestUnreadableRelationshipsAreReported`.
- **Case.** `unit-that-is-no-mapping-refused`.

## 3. What was not decided here

- **Signature verification of an included manifest.** `expected_signer` is checked by a function the caller
  supplies. Where the signature of an included manifest is found (a `.sig` beside it, RFC-0022:111-113) and how
  the allowlist is applied belong to `signature` and `trust`.
- **Fetching.** Remote sources need a loader built on `federation/netguard`.
- **Load-eligibility and the tier.** C17 is applied by the step that renders; this package gives it the state of
  every unit.
- **Merging blocks on an override.** K8 replaces a block whole. Merging `delegation` and `compliance` key by key,
  as V10 does between a unit and its root, would lose no constraint; it is the alternative if the spec defines a
  field of an override that way.
