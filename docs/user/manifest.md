---
title: "Manifest format"
description: "Fields of a Knowledge Context Protocol (KCP) manifest (knowledge.yaml): types, required fields, defaults, limits."
order: 20
---

# Manifest format

`knowledge.yaml` is a Knowledge Context Protocol (KCP) manifest. It declares project metadata and one
[unit](../glossary.md) per document.

```yaml
kcp_version: "0.34"
project: acme
version: 0.1.0
units:
  - id: docs-deploy
    path: docs/deploy.md
    intent: How do I deploy a new version of the service?
    triggers: [deploy, release, region]
    not_for: [undo, rollback]
    scope: project
    audience: [human, agent]
```

Maximum file size: 1 MiB. dkcp rejects a larger file with `too_large`.

## Root fields

| Field | Type | Required | Value |
|---|---|---|---|
| `kcp_version` | string | recommended | version of the KCP specification; default: `"0.34"` |
| `project` | string | yes | project name |
| `version` | string | recommended | manifest version in Semantic Versioning 2.0.0 format |
| `units` | list | yes | at least one unit; optional if `composition` includes other manifests |

## Unit fields

| Field | Type | Required | Default | Value and limits |
|---|---|---|---|---|
| `id` | string | yes | | unique; lowercase letters, digits, `.` and `-` |
| `path` | string | yes | | relative to the manifest, `/` as separator, inside the manifest directory |
| `intent` | string | yes | | the question the unit answers, in one sentence |
| `audience` | list | yes | | see [`scope` and `audience`](#scope-and-audience) |
| `scope` | string | yes, see [below](#scope-and-audience) | `global` | `global`, `project` or `module` |
| `triggers` | list | no | | maximum: 20 entries of 60 characters |
| `not_for` | list | no | | keywords of out-of-scope queries |
| `not_for_strict` | boolean | no | `false` | `true` excludes the unit on a `not_for` match |
| `depends_on` | list | no | | IDs of the units to load first |
| `supersedes` | string | no | | ID of the replaced unit |
| `deprecated` | boolean | no | `false` | `true` excludes the unit from queries by default |
| `temporal` | mapping | no | always valid | see [Validity period](#validity-period) |
| `kind` | string | no | `knowledge` | `knowledge`, `schema`, `policy`, `service`, `executable`, `skill` or `playbook` |
| `aliases` | list | no | | additional IDs of the unit; unique across all IDs and aliases |
| `freshness_policy` | mapping | no | | `max_age_days`: the unit is stale this many days after `validated` |

[Access control](access-control.md) specifies `sensitivity`, `access`, `compliance`, `authority`, `indexing`,
`delegation` and the fields of skills and playbooks. [Composition and federation](composition-and-federation.md)
specifies `composition` and `manifests`. The [KCP specification](https://github.com/Cantara/knowledge-context-protocol)
defines all other fields.

## `intent`

Write one specific question in the vocabulary of the reader. A matching query term scores 3 points.

| Too generic | Specific |
|---|---|
| Deployment documentation | How do I deploy a new version of the service? |
| API | How do I call the Acme API, and what are its rate limits? |

Split a document that needs two unrelated questions.

## `triggers`

List keywords that are missing from `intent`: synonyms, abbreviations and tool names. A matching query term scores 5
points, the highest weight in a [query](query.md). Matching is case-insensitive.

Omit words that apply to every unit, such as the project name. dkcp truncates triggers after 60 characters and ignores
triggers after the 20th.

## `not_for`

List keywords of topics that another unit covers. If a query term matches a `not_for` entry, the score is halved
(minimum: 1) and the result contains a `caution`. With `not_for_strict: true`, the unit is excluded.

Use specific keywords, not sentences. With the default scorer, a query term matches any whole word of an entry:
`not_for: ["How do I undo a release?"]` matches every query that contains "how".

## `scope` and `audience`

| Field | Value | Applies to |
|---|---|---|
| `scope` | `global` | the entire project or system |
| | `project` | one project, service or repository in a larger system |
| | `module` | one module or component |
| `audience` | `human` | human readers |
| | `agent` | AI agents |
| | `developer`, `architect` | software developers, system architects |
| | `operator`, `devops` | operations; the two values are equivalent |

KCP requires both fields. If `scope` is missing, dkcp applies `global` and reports `unit_scope_defaulted` (info). A
missing `audience` is an error.

`dkcp query --scope` and `--audience` filter by these fields. `dkcp mcp --agent-only` hides units without `agent` in
`audience`.

## Dependencies and deprecation

| Field | Effect in `dkcp query` |
|---|---|
| `depends_on` | sets the load order; a unit follows its dependencies |
| `supersedes` | none; `dkcp validate` uses it to find the replacement of a deprecated unit |
| `deprecated: true` | excluded, unless `--include-deprecated` is set |
| `temporal.superseded_by` | excluded while the replacement is valid and matches the `--audience` filter |

dkcp ignores a `depends_on` entry with an unknown ID or one that closes a cycle.

## Validity period

`temporal` limits the validity of a unit. Queries exclude units outside the period.

```yaml
    temporal:
      valid_from: "2026-04-01"
      valid_until: "2026-06-30"
```

| Field | Type | Default |
|---|---|---|
| `valid_from` | date or RFC 3339 timestamp, inclusive | no lower bound |
| `valid_until` | date or RFC 3339 timestamp, inclusive | no upper bound |
| `superseded_by` | ID of the replacement unit | |

- `temporal` at the root of the manifest sets defaults for all units, per field.
- Dates are evaluated in UTC.
- Quote dates. Some YAML parsers convert unquoted dates to a native date type.
- A unit with an unreadable `valid_from` or `valid_until` is excluded, unless `--include-all-temporal` is set.

## Generated fields

Do not edit these fields manually.

| Field | Written by | Value |
|---|---|---|
| `content_hash` | `dkcp init`, `dkcp sync --write` | digest of the content; default algorithm: `sha256` |
| `hints.size_bytes` | `dkcp init`, `dkcp sync --write` | file size |
| `hints.token_estimate` | `dkcp init`, `dkcp sync --write` | file size divided by four, rounded up |
| `x-dkcp-review` | `dkcp init` | `scaffold`: generated fields, unreviewed |
| | LLM-assisted commands, such as `dkcp draft --write` | `draft`: LLM output, unreviewed |
| | `dkcp sync --write` | `changed`: the content changed since the last sync |
| `validated` | `dkcp accept` | date of the review (UTC) |

`dkcp accept` removes `x-dkcp-review`. `dkcp init` and `dkcp sync --write` also update `hints.unit_count`,
`hints.total_token_estimate` and `updated` at the root of the manifest.

### Omit the computed fields

With the computed fields, every change to a document also changes the manifest, and parallel pull requests conflict in
the totals. Set `x-dkcp-computed: omit` at the root of the manifest, or run `dkcp init --omit-computed`, to omit
`content_hash`, `hints` and `updated`:

```yaml
kcp_version: "0.34"
project: acme
version: 1.0.0
x-dkcp-computed: omit
```

- `dkcp sync` adds no computed field. It updates those that are present.
- `dkcp check` does not report a missing computed field.
- `dkcp query` and `dkcp mcp` estimate the tokens of a unit from the file size.

Do not omit them in a manifest that is signed, or that another manifest [federates](composition-and-federation.md):
without a content hash, a signature does not cover the documents, and a federated unit is not served. `dkcp check` also
cannot detect that a document changed after its review.

## Scan patterns

`dkcp init` writes the patterns of `--include` and `--exclude` to `x-dkcp-scan`. `dkcp check` uses them to find documents
without a unit:

```yaml
x-dkcp-scan:
  exclude:
    - docs/archive
```

## Validation

`dkcp validate` prints the position, severity, code and message of each diagnostic. It exits with code 1 on an error,
and with `--strict` also on a warning.

```console
$ dkcp validate
knowledge.yaml:8:12: error unit_scope_invalid: the scope "team" must be one of global, project, module (units[0].scope, unit docs-deploy)
knowledge.yaml: invalid (1 error, 0 warnings, 0 infos)
```

| Code | Severity | Cause |
|---|---|---|
| `unit_intent_missing` | error | `intent` is missing or empty |
| `unit_audience_missing` | error | `audience` is missing or not a list |
| `unit_scope_invalid` | error | `scope` is not `global`, `project` or `module` |
| `path_escapes_root` | error | `path` leaves the manifest directory |
| `duplicate_unit_id` | warning, error with `--strict` | two units have the same `id`; dkcp uses the first |
| `too_many_triggers`, `trigger_too_long` | warning, error with `--strict` | `triggers` exceeds a limit |
| `dangling_depends_on` | warning | `depends_on` contains an unknown ID |
| `deprecated_without_successor` | warning | no unit declares `supersedes` for a deprecated unit |

`dkcp explain <code>` describes a code. [Diagnostic codes](../diagnostics.md) lists all codes.
