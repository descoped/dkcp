---
title: "Write a manifest"
description: "How to write intent, triggers, not_for and the other fields of a KCP unit so that agents find the right document."
order: 20
---

# Write a manifest

A Knowledge Context Protocol (KCP) manifest has one unit for each document. dkcp fills in the paths, hashes and sizes.
The fields on this page are the ones that you write.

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

Check the file with `dkcp validate`.

## `intent`

Write the question that the document answers, in one sentence. Use the words that a reader would use.

| Weak | Better |
|---|---|
| Deployment documentation | How do I deploy a new version of the service? |
| API | How do I call the Acme API, and what are its rate limits? |

If you need two questions, the document may cover two topics.

## `triggers`

Add search terms that are not in the `intent`: synonyms, abbreviations and names of tools. A match in `triggers` gives
the highest score in a [query](query.md). A unit can have 20 triggers of up to 60 characters. Avoid words that fit every
document, such as the project name.

## `not_for`

Name topics that a reader could expect here, but that another document covers. When a word of the question is in
`not_for`, the unit gets half its score and a caution in the result. With `not_for_strict: true` it is removed from the results. Use a few
specific words and no full sentences: `not_for: ["How do I undo a release?"]` matches every question with "how".

## `scope` and `audience`

Both are required.

| Field | Values |
|---|---|
| `scope` | `global`, `project` or `module` |
| `audience` | `human`, `agent`, `developer`, `architect`, `operator`, `devops` |

Include `agent` in `audience` when an AI agent may use the document.

## Related documents

| Field | Use it when |
|---|---|
| `depends_on` | another document must be read first |
| `supersedes` | this document replaces another one |
| `deprecated: true` | the document remains, but nobody should use it for new work |

`dkcp query` leaves out deprecated units by default. `supersedes` does not change the result. To leave out the old unit,
mark it as deprecated, or name its replacement in `temporal.superseded_by`.

## Limited validity

Use `temporal` when a document applies only for a period. Both dates are included:

```yaml
    temporal:
      valid_from: "2026-04-01"
      valid_until: "2026-06-30"
```

Put dates in quotes, so that every YAML parser reads them as text.

## Fields that dkcp writes

Do not edit these by hand:

| Field | Written by |
|---|---|
| `content_hash`, `hints.size_bytes`, `hints.token_estimate` | `dkcp sync --write` |
| `x-dkcp-review` | set to `scaffold`, `draft` or `changed` by the command that wrote the unit or found a change |
| `validated` | `dkcp accept`, with the date of the review |

## Common errors

`dkcp validate` prints the line, the code and the reason. `dkcp explain <code>` describes a code, and
[Diagnostic codes](../diagnostics.md) lists them all.

## More fields

Sensitivity and access fields are in [Access control](access-control.md). Including other manifests is in
[Composition and federation](composition-and-federation.md). The
[KCP specification](https://github.com/Cantara/knowledge-context-protocol) defines every field.
