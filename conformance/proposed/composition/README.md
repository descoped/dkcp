# Composition cases

Cases for manifest composition, SPEC §3.11: the resolution order, the `as` prefix, overrides, excludes, include
integrity, cycles and limits. Upstream's suite has none
([finding K1](../../../docs/spec-findings.md)). Each case pins one rule: either the text of the specification, or
the resolution of a finding K1 to K25 in [`docs/spec-findings.md`](../../../docs/spec-findings.md) where the text
is silent or says two things.

Every expected value was derived by hand from the rule the case names. No KCP implementation produced any of them.
A hash pin is the SHA-256 of the included file as it is in this directory; the files never go through end-of-line
conversion (`.gitattributes`).

## A case

One directory per case, `composition/<name>/`.

- **`knowledge.yaml`**: the composing manifest. A case that starts at another file names it in `entry`.
- **The manifests it includes**, at the paths the `source` values name.
- **`expected.json`**.

The directory of the case is the root: a source that leaves it is refused. No file that a unit's `path` names
exists; composition never opens one.

### `expected.json`

The first group of keys are those of upstream's validation pairs, judged on the composed manifest, so that an
upstream runner that composes before it validates can run a case unchanged.

| Key | Meaning |
|---|---|
| `valid` | `true` when the composition and the validation of the composed manifest give no error. |
| `unit_count`, `relationship_count` | Exact counts in the composed manifest. |
| `values` | A dotted path into the composed manifest, compared by value and type. `null` means the field is undeclared. |
| `warnings` | `["non-empty"]`: at least one warning. |
| `_note` | What the case pins and why. |

The second group are the additions of the proposed validation pairs
([`../fixtures/README.md`](../fixtures/README.md)).

| Key | Meaning |
|---|---|
| `warning_count` | The exact number of warnings. |
| `effective` | Like `values`, on the values that apply to each unit once the root defaults are merged in. |
| `_open` | `true` when the expected outcome is a proposal: the text of the specification does not settle it. A runner runs the case, reports whether it agrees, and does not fail on it. |

The third group is for composition.

| Key | Meaning |
|---|---|
| `entry` | The manifest the composition starts at, relative to the case directory. Default `knowledge.yaml`. |
| `error` | The code the composition must fail with. Then only `includes`, `codes` and `cycle` are compared besides. |
| `units` | The units of the composed manifest in order. Each has `id` and `from`, the manifest that declares the unit, relative to the case directory. Optional: `integrity`, the state of the unit (`verified`, `unverified`); `path`, the path in the composed manifest; `location`, the file the path names, relative to the case directory. |
| `options` | What the consumer is asked to do beyond the default. `keep_failed_includes_as_pointers: true`: go on past a failed include when that is safe (finding K15). A runner that cannot do so skips the case. |
| `includes` | Every include entry in the order of the resolution: `source` as written, and `integrity` (`verified`, `unverified`, `failed`). `pointer: true` on a failed entry: the composition went on, and no unit of the include is in the result. |
| `codes` | The code of every error and every warning, of the composition and of the validation of the composed manifest, one entry per diagnostic, in any order. Info notices are not listed. |
| `ceiling` | By unit id, the sensitivity that a sensitivity ceiling is compared with for the unit (`SPEC.md:3102-3116`), or `null` when it is unknown and no ceiling admits the unit. |
| `_departs` | `true` when the text of the specification settles the outcome and the case proposes another one on purpose; `_note` has the reason. Such a case is no open question and is counted apart. |
| `cycle` | The members of the include cycle, in the order the error names them. |
| `_finding` | The findings the case pins. Every case names at least one. |
| `_spec` | The lines the case rests on, as `SPEC.md:n` or `RFC-nnnn:n`, at tag `v0.34.0`. |

Keys that start with `_` are for readers. A runner ignores them, except `_open` and `_departs`.

## What a runner does

1. Resolve the composition of `entry` with the case directory as the root, with default limits, without fetching
   remote sources and without checking signatures. Apply `options` when the case has them.
2. If `error` is present: the composition fails, and that code is among its errors.
3. Otherwise the composition succeeds. Validate the composed manifest, with a unit id of the form
   `<prefix>:<id>` accepted.
4. Compare every key that is present. A key that is absent is not compared.

The codes are dkcp's. They are part of the proposal: the specification names no codes, and a case that expects an
invalid result passes on any error unless a code is compared (finding C3).

Two cases depend on what the runner can do, and say so in their `_note`: `remote-source-not-fetched` is for a
consumer that does not fetch, and `integrity-signer-not-checked` is for a consumer that cannot verify the
signature of an included manifest.

## The cases

| Case | Finding | Open | What it pins |
|---|---|---|---|
| `order-includes-overrides-excludes-local` | K1 | | The resolution order of `SPEC.md:1235-1237` |
| `override-replaces-field-and-inherits` | K1, K8 | | A written field replaces, an unwritten field is inherited, an override may add `temporal` |
| `override-and-exclude-of-unknown-id-warn` | K1 | | The two warnings of `SPEC.md:1252` and `:1259` |
| `prefix-applied-to-ids` | K2 | | `<prefix>:<id>` with a colon; overrides, excludes and `superseded_by` name the prefixed id |
| `prefix-with-colon-refused` | K2 | yes | The grammar of `as` |
| `prefix-nested` | K2 | yes | Prefixes stack, the outermost first |
| `prefix-references-rewritten` | K3 | yes | References inside an included manifest take the prefix; a dangling one is not captured; aliases are unchanged |
| `alias-of-two-includes-warns` | K3 | yes | One alias in two includes: a warning, the alias stays on both units |
| `relationships-that-differ-are-kept` | K3 | yes | Relationships are carried; two that say the same are one, two that differ in another field are both kept |
| `namespace-declared-id-refused` | K20 | yes | An included file may not declare an id under the prefix of another include |
| `namespace-nested-include-refused` | K20 | yes | An include without a prefix may not bring another manifest under a prefix in use |
| `namespace-two-nested-includes-refused` | K20 | yes | The same between two includes without a prefix |
| `namespace-two-includes-one-prefix-refused` | K20 | yes | Two manifests may not have the same `as` |
| `namespace-one-manifest-by-two-paths` | K20, K4 | yes | One manifest under one prefix by two paths is no conflict |
| `namespace-same-string-from-two-parents-refused` | K20 | yes | Nested prefixes that spell one string |
| `namespace-local-unit-added-refused` | K20, K5 | yes | The composing manifest may not add a unit under a prefix |
| `namespace-local-unit-replaces` | K20, K5 | yes | It may replace a unit there: the include supplies the id |
| `namespace-prefix-equal-to-an-id` | K20 | yes | A prefix and a unit id that are the same word never meet |
| `namespace-flat-include-shares-ids` | K20, K3 | yes | Without a prefix a dangling reference may name a unit of another include |
| `collision-later-include-wins` | K4 | yes | The later include wins, with a warning, at the later position |
| `diamond-is-not-a-cycle` | K4, K11 | yes | Two paths to one manifest: no cycle, no collision, one copy |
| `local-unit-replaces-whole` | K5 | yes | A local unit replaces an included unit as a whole and inherits nothing |
| `defaults-stay-with-their-file` | K6 | yes | A default of the composing root does not reach an included unit |
| `defaults-of-the-included-root-apply` | K6 | yes | The defaults of the included root stay on its units |
| `attestation-requirement-lost` | K7 | yes | A lost `require_attestation` refuses the composition |
| `attestation-requirement-kept` | K7 | yes | The same composition with the requirement stated by the composing manifest |
| `root-statements-not-carried` | K7 | yes | A root block that is not carried is named; `external_depends_on` is dropped |
| `governing-manifest-not-carried` | K7, FD13 | yes | A `manifests` block with an entry that may govern is named, also when `governs` is misspelt |
| `override-gives-a-scope-and-steps` | K8 | yes | An override that makes a unit without a scope or steps usable is reported |
| `override-replaces-an-unreadable-exclusion` | K8, Q9 | yes | An entry of a strict `not_for` that could not be read counts as removed |
| `override-replaces-block-whole` | K8 | yes | A block on an override replaces the block |
| `override-widens-access` | K8 | yes | An override that makes a unit more permissive is applied and reported |
| `exclude-leaves-references` | K9 | yes | A reference to an excluded unit is left dangling, with a warning |
| `depth-five-allowed`, `depth-six-refused` | K10 | yes | The depth limit |
| `cycle-is-an-error` | K11 | | A circular include is an error (`SPEC.md:1263`) |
| `cycle-members-in-stable-order` | K11 | yes | The order in which the members are named |
| `source-relative-to-declaring-manifest` | K12 | yes | The base of a source and of an included unit's path |
| `source-leaves-the-root` | K12 | yes | A source outside the root is refused |
| `remote-source-not-fetched` | K13 | yes | A remote source that is not fetched is an error, not a skip |
| `integrity-hash-verified` | K14 | | A matching hash: verified |
| `integrity-hash-covers-raw-bytes` | K14 | | The hash covers the file as written, before its own includes |
| `integrity-signer-not-checked` | K14 | yes | Every declared pin must hold; a pin that was not checked leaves the include unverified |
| `integrity-one-pin-fails` | K14, K15 | yes | One pin that does not hold is enough to fail |
| `integrity-unreadable-pin-fails` | K14 | yes | A pin that is written and cannot be read is failed, not absent |
| `integrity-hash-mismatch-fails` | K15 | departs | A failed include fails the composition |
| `integrity-failed-include-kept-as-pointer` | K15 | departs | With the option to go on: the include entry is the pointer, the bytes are not parsed, no unit is in the result |
| `integrity-failed-include-not-kept-without-prefix` | K15 | yes | With the same option: a failed include that could have replaced an earlier unit still fails the composition |
| `integrity-no-pin-unverified` | K16 | | No pin: unverified, and the units are in the result |
| `integrity-weakest-along-the-chain` | K16 | yes | A unit has the weakest state of the includes it passed through |
| `include-without-source-refused`, `exclude-without-id-refused` | K17 | yes | An entry that cannot be read is an error |
| `includes-only-no-local-units` | K18 | yes | A manifest that only composes needs no units of its own |
| `included-file-without-units-refused`, `included-file-without-project-refused` | K18, FD19 | yes | An included file that §7 rejects is refused, not read as a manifest with no units |
| `root-hints-recomputed` | K19 | yes | A computed root hint that does not hold for the composed units is not carried, and is named |
| `root-hints-that-hold-are-kept` | K19 | yes | A computed root hint that holds is carried |
| `ceiling-stated-sensitivity-before-root-visibility` | K21 | yes | A root `visibility` default does not lower a sensitivity the unit states |
| `ceiling-stated-sensitivity-before-root-compliance` | K21 | yes | A root `compliance.sensitivity` does not raise one |
| `ceiling-unreadable-sensitivity-stays-unknown` | K21 | yes | A sensitivity that cannot be read is above every ceiling after composition too |
| `attestation-required-by-a-manifest-in-the-middle` | K22 | yes | A requirement speaks for the units a manifest passes on |
| `root-statements-of-a-manifest-in-the-middle` | K22 | yes | The same for the statements that are only reported |
| `attestation-other-providers-refused` | K22 | yes | Two lists of trusted providers that differ |
| `attestation-other-key-set-refused` | K22 | yes | Two trust anchors for one attestation URL |
| `attestation-same-statement-kept` | K22 | yes | The same providers in another order are the same statement |
| `override-visibility-lowers-the-ceiling` | K23 | yes | A `visibility` block on an override that lowers the ceiling is reported |
| `override-removes-a-successor` | K23, K8 | yes | An override that makes a superseded unit selectable again is reported |
| `override-removes-a-withdrawal` | K23, K8, RD27 | yes | An override that removes the status `deprecated` from `discovery` is reported |
| `override-with-an-unreadable-limit-refused` | K24 | yes | A limit on an override that cannot be read is an error |
| `override-with-an-unreadable-description-ignored` | K24 | yes | A describing field that cannot be read counts as not written |
| `unit-that-is-no-mapping-refused` | K25 | yes | A unit that cannot be read fails the composition |
| `external-dependency-of-an-override-dropped` | K7 | yes | `external_depends_on` written by an override of an included manifest |
| `path-with-a-colon-stays-a-file` | K12 | yes | The rewritten path of `./a:b.md` keeps its `./` |
| `included-manifest-with-yaml-directive` | V15 | | An included manifest may begin with `%YAML 1.2`; the pin covers the directive |

`TestConformanceProposedComposition` in `conformance/composition_test.go` runs every case: 9 pass, 63 are open and
agree with the code, 2 depart from the text and agree with the code, none differs and none fails.
