# Proposed validation pairs

Pairs in the format of `conformance/upstream/fixtures/`: `<family>/<name>.yaml` and `<name>.expected.json` with
`valid`, `errors`, `warnings`, `unit_count`, `relationship_count`, `parse_error`, `values` and `_note`. Each `_note`
names the finding in [`docs/spec-findings.md`](../../../docs/spec-findings.md) that the pair pins, and the
`SPEC.md` lines it rests on.

| Family | Finding | What it pins |
|---|---|---|
| `scalar-typing/` | P1 | A field's type comes from KCP, not from YAML: `version: 1.10` is the string `1.10`, an unquoted date is a string, a quoted number in an integer field is undeclared |
| `identifiers/` | P5 | An id outside the pattern, a duplicate unit id (the first wins), a `namespace:id` in `superseded_by` |
| `paths/` | P6 | Which `path` values are refused at parse, and that `..` inside the directory is allowed |
| `triggers/` | P8, A2 | The limit of 60 is counted in Unicode code points; the limit of 20 entries; an empty trigger; two triggers that differ only in letter case |
| `depends-on/` | A10 | A cycle in `depends_on` is a validator error: a cycle of two units, and a unit that depends on itself |
| `versions/` | S2 | `kcp_version` unknown, absent and current |

## Two additions to upstream's format

Both are keys that upstream's runners ignore, so the pairs run there unchanged.

- **`warning_count`**: an exact count, like `unit_count`. It is used only as `"warning_count": 0`, where the point of
  the pair is that the manifest produces no warning. Upstream's format can require a warning (`"warnings"` not
  empty) and cannot forbid one.
- **`_open`**: `true` when the finding does not settle the expected outcome. The `_note` says what was chosen and
  what would change it.

`"warnings": ["non-empty"]` follows upstream's `diagnostics/near-miss-and-malformed`: at least one warning, with no
text compared.

## `values`

As upstream: a dotted path into the parsed manifest, compared by value and type. `null` means the field is
undeclared. Paths used here: `version`, `kcp_version`, `updated`, `language`, and under `units.<n>`: `id`, `path`,
`intent`, `scope`, `language`, `validated`, `deprecated`, `triggers`, `triggers.<n>`, `hints.token_estimate`,
`temporal.valid_from`, `temporal.valid_until`, `temporal.recorded_at`, `temporal.superseded_by`.
