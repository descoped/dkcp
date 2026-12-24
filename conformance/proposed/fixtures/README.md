# Proposed validation pairs

Pairs in the format of `conformance/upstream/fixtures/`: `<family>/<name>.yaml` and `<name>.expected.json` with
`valid`, `errors`, `warnings`, `unit_count`, `relationship_count`, `parse_error`, `values` and `_note`. Each `_note`
names the finding in [`docs/spec-findings.md`](../../../docs/spec-findings.md) that the pair pins, and the
`SPEC.md` lines it rests on. It also says whether the expected result is the spec's own text or a proposal.

`TestConformanceProposedFixtures` in `conformance/proposed_fixtures_test.go` runs every pair through the code that
judges the upstream suite.

| Family | Finding | What it pins |
|---|---|---|
| `scalar-typing/` | P1 | A field's type comes from KCP, not from YAML: `version: 1.10` is the string `1.10`, an unquoted date is a string, a quoted number in an integer field is undeclared |
| `identifiers/` | P5 | An id outside the pattern, a duplicate unit id (the first wins), a `namespace:id` in `superseded_by` |
| `paths/` | P6 | Which `path` values are refused at parse, and that `..` inside the directory is allowed |
| `triggers/` | P8, A2 | The limit of 60 is counted in Unicode code points; the limit of 20 entries; an empty trigger is not a trigger; two triggers that differ only in letter case, or only in Unicode normalization form (Q2), are one, in the first spelling |
| `depends-on/` | A10, A11 | A cycle in `depends_on` is not invalid and produces no warning: a cycle of two units, and a unit that depends on itself. The note names the edge a consumer ignores, by a fixed order. A name twice in one `depends_on` list is a warning (`duplicate-entry`, open) |
| `audience/` | A11 | A value twice in one `audience` list is a warning (open) |
| `required-text/` | A12 | A required text that holds only white space is missing: an `intent` of three spaces, a `project` of one (both open) |
| `references/` | IR2, V16 | A `summary_unit` and a `contradicted_by` that name a unit declared later in the file: no warning; a step or a `grant_ceiling` source that names a unit an include may supply: valid |
| `deprecated/` | IR4 | A deprecated unit that no unit supersedes is a warning |
| `versions/` | S2 | `kcp_version` unknown, absent and current |
| `yaml/` | P1 | What is refused when the file is read: a duplicate key, the merge key `<<`, a key that is not a scalar, two documents, a byte order mark, a tag outside the YAML 1.2 core schema, and the three characters that break a line in YAML 1.1 only (U+0085, U+2028, U+2029). A YAML null is a field that is not written |
| `yaml/` | V15 | The directives: a manifest that begins with `%YAML 1.2` is read (`yaml-1.2-directive`); any other `%YAML` version (`rejected-yaml-1.1-directive`, `rejected-yaml-1.3-directive`) and a `%TAG` directive (`rejected-tag-directive`) are parse errors |
| `limiting-fields/` | P1 | A field that limits (`access`, `sensitivity`, `authority` and one of its actions, `indexing`, a `delegation` constraint) and is written with a value that cannot be read takes its most restrictive value. It is never read as undeclared, and never takes the root value |
| `list-entries/` | P1, V13 | An entry of the wrong type in `units`, `grant_ceiling.sources`, `steps`, `manifests`, `serving.manifest` and a playbook's `deny` list is an error, as an empty entry in its place is. So is a whole value of the wrong type: a `grant_ceiling`, its `mandatory_sources`, a `serving.manifest`, `composition.excludes`, `task_types` and the `manifest_hash` of an include. An include without `source`, an override without `id`, a prefix that is not usable and a pin of the wrong length are errors, because the composition refuses them (K17) |
| `grant-ceiling/` | V3 | A `grant_ceiling` block on a task type that leaves out a mandatory source is an error |
| `content-type/` | M26 | A `content_type` that is not a MIME type leaves the manifest valid and the unit in place, and is read as written |
| `delegation/` | V10, P1 | A unit `delegation` block is merged with the root block field by field, also inside `human_in_the_loop`; a unit may not go past a root limit that cannot be read, which counts as the strictest value |

## Three additions to upstream's format

All three are keys that upstream's runners ignore, so the pairs run there unchanged.

- **`warning_count`**: an exact count, like `unit_count`. It is used only as `"warning_count": 0`, where the point of
  the pair is that the manifest produces no warning. Upstream's format can require a warning (`"warnings"` not
  empty) and cannot forbid one.
- **`effective`**: like `values`, but resolved against the values that apply to each unit once the root defaults
  are merged in. `values` cannot show a merge, because the parsed manifest holds what each unit wrote. See below.
- **`_open`**: `true` when the finding does not settle the expected outcome. The `_note` says what was chosen and
  what would change it. The runner runs an open pair, reports whether this implementation agrees with it, and
  never fails on it.

`"warnings": ["non-empty"]` follows upstream's `diagnostics/near-miss-and-malformed`: at least one warning, with no
text compared.

## `values`

As upstream: a dotted path into the parsed manifest, compared by value and type. `null` means the field is
undeclared. Paths used here: `version`, `kcp_version`, `updated`, `language`, and under `units.<n>`: `id`, `path`,
`intent`, `scope`, `language`, `validated`, `deprecated`, `triggers`, `triggers.<n>`, `hints.token_estimate`,
`temporal.valid_from`, `temporal.valid_until`, `temporal.recorded_at`, `temporal.superseded_by`, `kind`,
`content_type`, `access`, `sensitivity`, `indexing`, `authority`, `authority.<action>`, `delegation`, `delegation.max_depth`,
`delegation.require_capability_attenuation`, `delegation.audit_chain`, `delegation.human_in_the_loop.required`,
`delegation.human_in_the_loop.approval_mechanism`.

The parsed manifest is the one a consumer reads. A later unit that repeats an id is not in `units`; `triggers` holds
the triggers after the recovery of SPEC section 4.9 and of finding A2 (an empty or a repeated trigger is left out);
and a limiting field that is written and cannot be read holds its most restrictive value (the `limiting-fields/`
family).

## `effective`

A dotted path under `units.<n>`, where `<n>` counts the units of the parsed manifest. The value is what applies to
the unit: its own value, else the root default, else the default of the specification. `null` means that nothing
applies. Paths:

| Path | Value |
|---|---|
| `id`, `language`, `triggers` | As in `values`, with the root `language` as the default |
| `access` | Always a string; `public` when nothing is written |
| `sensitivity` | The unit's, else the root `compliance.sensitivity`, else `null` |
| `indexing` | The shorthand as a string, or `{allow, deny}`; `null` when neither the unit nor the root declares it |
| `authority.<action>` | For `read`, `summarize`, `modify`, `share_externally` and `execute`: always a string, with the defaults of SPEC section 4.17 |
| `delegation.max_depth`, `.require_capability_attenuation`, `.require_delegation_proof`, `.audit_chain` | The merged value, or `null` |
| `delegation.human_in_the_loop.required`, `.approval_mechanism`, `.docs_url` | The merged value, or `null` |
| `compliance.sensitivity`, `compliance.regulations` | The merged value, or `null` |
| `temporal.valid_from`, `.valid_until`, `.superseded_by` | The merged value, or `null` |
