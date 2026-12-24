---
title: "Access control"
description: "Sensitivity, processing restrictions and approvals in Knowledge Context Protocol (KCP) manifests."
order: 110
---

# Access control

`dkcp mcp` and `dkcp render` enforce the sensitivity, read permission and processing restrictions that a Knowledge
Context Protocol (KCP) manifest declares for each [unit](../glossary.md). See [MCP server](mcp-server.md) and
[Trusted render](trusted-render.md).

**These rules are not a security boundary.** Any user or process with file access can read every document. Protect files
with file permissions, network rules and authentication.

This example shows only the access fields of three units:

```yaml
units:
  - id: docs-api
    sensitivity: public
  - id: docs-deploy
    sensitivity: internal
    compliance:
      restrictions: [no-external-llm]
  - id: docs-rollback
    sensitivity: confidential
    authority:
      read: requires_approval
```

`dkcp render --json` reports the load eligibility of each unit and the reasons:

```console
$ dkcp render --origin github.com/acme/handbook --json | jq -c '.units[] | {id, load_eligible, reasons}'
{"id":"docs-api","load_eligible":true,"reasons":null}
{"id":"docs-deploy","load_eligible":false,"reasons":["unit_restriction_not_cleared"]}
{"id":"docs-rollback","load_eligible":false,"reasons":["unit_approval_required","unit_sensitivity_not_cleared"]}
```

The manifest in this example is signed and has the trust tier `trusted`. In every other tier no unit is load-eligible.

## Access rules

| Declaration | `dkcp mcp` | `dkcp render` |
|---|---|---|
| `authority.read: denied`, `indexing: none`, `read` in `indexing.deny` or `delegation.max_depth: 0` | content refused | not load-eligible |
| `authority.read: requires_approval`, `delegation.human_in_the_loop.required: true` or the restriction `human-approval-required` | content served only with `--approved-unit <id>` | load-eligible only with `--approved-unit <id>` |
| restriction `no-ai-training` | content served with the warning `restrictions_apply` | load-eligible |
| any other restriction | content served only with `--respects-restriction <name>` | not load-eligible |
| `access: restricted` | see [Attestation](#attestation) | load-eligible, with `requires_attestation: true` if the manifest requires attestation |
| `access: authenticated` | content served | load-eligible |

`authority.read` is `initiative` (default), `requires_approval` or `denied`. `access` is `public` (default),
`authenticated` or `restricted`; any other value is evaluated as `restricted`.

`compliance`, `authority`, `indexing` and `delegation` at the root of the manifest set defaults for all units. An
invalid value is evaluated as the most restrictive value. A restriction name that KCP does not define, for example a
misspelled name, has the same effect as any other restriction.

`dkcp query` does not apply these rules, because it returns metadata and no document content. Its results can include
units that an agent may not read.

## Sensitivity

`sensitivity` is `public`, `internal`, `confidential` or `restricted`. `compliance.sensitivity` or `visibility.default`
at the root of the manifest sets a default for all units.

`--sensitivity-max <level>` of `dkcp query`, `dkcp mcp` and `dkcp render` excludes units above the level and units
without a sensitivity. Without the flag:

- `dkcp mcp` serves units of every level. Set the flag if clients must not read confidential documents.
- `dkcp render` includes every unit, but `confidential` and `restricted` units are not load-eligible.

## Processing restrictions

`compliance.restrictions` limits the processing of the content. KCP defines `no-external-llm`, `no-logging`,
`no-cross-border`, `no-ai-training`, `audit-required` and `human-approval-required`.

dkcp cannot detect which LLM a client uses or where it stores logs. If every client of a server complies with a
restriction, declare that at startup:

```sh
dkcp mcp --respects-restriction no-external-llm --approved-unit docs-rollback knowledge.yaml
```

Both flags are repeatable. An approval applies to all clients until the server stops.

## Attestation

Attestation is an agent's statement about its identity or environment. A manifest can require it for units with `access:
restricted`:

```yaml
trust:
  agent_requirements:
    require_attestation: true
    trusted_providers: [agents.acme.example]
```

By default, `dkcp mcp` refuses the content of these units with `restricted_not_served`.

With `--accept-attestation`, the server returns the content to any client that sends a non-empty `attestation` argument
to `get_unit`. **dkcp does not verify the value.** The result has the warning `attestation_not_verified`. Set the flag
only if every client of the server may read these documents. A request without the argument fails with
`attestation_required` and returns the requirements from the manifest.

## Skill and playbook permissions

A skill or playbook is a unit that an agent executes. The manifest can limit the actions, tools and paths:

```yaml
units:
  - id: rollback-skill
    kind: skill
    path: docs/rollback.md
    intent: "Roll back the last deployment."
    scope: project
    audience: [agent]
    load_eligible: true
    authority_level: commit
    authority:
      read: initiative
      execute: requires_approval
    action_scope:
      tools: [make]
      paths: ["deploy/**"]
      deny:
        paths: ["deploy/secrets/**"]
authority_level_scale: [observe, explain, suggest, prepare, commit]
grant_ceiling:
  sources:
    - id: org-policy
      authority_level: prepare
```

`dkcp authority` computes the effective permissions of skills, playbooks and every other unit that declares
`authority_level`, `authority`, `action_scope`, `load_eligible` or `steps`:

```console
$ dkcp authority
...
rollback-skill (skill)
  level:          prepare
  declared level: commit
  bound by:       the root grant_ceiling
  permissions:
    read              initiative         (declared initiative, cap initiative)
    summarize         initiative         (default initiative, cap initiative)
    modify            denied             (default denied, cap requires_approval)
    share_externally  denied             (default denied, cap requires_approval)
    execute           requires_approval  (declared requires_approval, cap requires_approval)
  load_eligible:  granted by the declarations
  allowed:        tools "make"; paths "deploy/**"
  prohibited:     paths "deploy/secrets/**"
```

The effective level is the lower of the declared level, `commit`, and the `grant_ceiling`, `prepare`. `initiative` means
that the agent may act without approval.

`dkcp authority` is read-only. The agent runtime must enforce the permissions. The exit code is 1 if a declaration is
invalid, for example a misspelled level. The unit then has no permissions. The command does not verify the
[signature](signing.md) of the manifest.

## Limitations

- Not supported: users and roles. dkcp does not evaluate `auth_scope` or the `auth` block for read access.
