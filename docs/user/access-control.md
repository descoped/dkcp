---
title: "Access control"
description: "Declare who may read the documents in a Knowledge Context Protocol (KCP) manifest, and see how dkcp applies it."
order: 110
---

# Access control

A Knowledge Context Protocol (KCP) manifest can state how sensitive each document is and whether an AI agent may read
it. [`dkcp mcp`](mcp-server.md) and [`dkcp render`](trusted-render.md) apply these rules.

The rules are not a security boundary. A person or program that can read the files can still read every document. Use
file permissions, network rules and authentication to protect them.

This example has three units, the manifest's entries for documents. Only the fields for access are shown:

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

`dkcp render` shows which documents an agent may load, and why not:

```console
$ dkcp render --origin github.com/acme/handbook --json | jq -c '.units[] | {id, load_eligible, reasons}'
{"id":"docs-api","load_eligible":true,"reasons":null}
{"id":"docs-deploy","load_eligible":false,"reasons":["unit_restriction_not_cleared"]}
{"id":"docs-rollback","load_eligible":false,"reasons":["unit_approval_required","unit_sensitivity_not_cleared"]}
```

The manifest in this example is signed and trusted. Otherwise no document is loadable.

## Rules for reading

| In the manifest | `dkcp mcp` | `dkcp render` |
|---|---|---|
| `authority.read: denied`, `indexing: none`, `read` in `indexing.deny` or `delegation.max_depth: 0` | never returns the content | never loadable |
| `authority.read: requires_approval`, `delegation.human_in_the_loop.required: true` or the restriction `human-approval-required` | returns the content only with `--approved-unit <id>` | loadable only with `--approved-unit <id>` |
| another restriction, except `no-ai-training` | returns the content only with `--respects-restriction <name>` | never loadable |
| the restriction `no-ai-training` | returns the content with the warning `restrictions_apply` | loadable |
| `access: restricted` | see [Attestation](#attestation) | loadable, with `requires_attestation: true` |
| `access: authenticated` | returns the content | loadable |

`compliance`, `authority` and `indexing` can also be at the root of the manifest, as the default for all units. A value
that dkcp cannot read, such as a misspelled restriction, counts as the strictest one.

`dkcp query` does not apply these rules, because it returns no document content. Its results include units that an agent
may not read.

## Sensitivity

`sensitivity` is `public`, `internal`, `confidential` or `restricted`. `--sensitivity-max <level>` of `dkcp query`,
`dkcp mcp` and `dkcp render` leaves out units above that level. It also leaves out units without a sensitivity.
`compliance.sensitivity` or `visibility.default` at the root of the manifest sets a default for all units.

Without the flag:

- `dkcp mcp` serves units of every level. Set the flag when a client must not see confidential documents.
- `dkcp render` includes every unit, but `confidential` and `restricted` ones are not loadable.

## Restrictions

`compliance.restrictions` limits how the content may be processed. KCP defines `no-external-llm`, `no-logging`,
`no-cross-border`, `no-ai-training`, `audit-required` and `human-approval-required`.

dkcp cannot see which AI model a client uses or where it stores its logs. If you know that every client of a server
respects a restriction, state that when you start the server:

```sh
dkcp mcp --respects-restriction no-external-llm --approved-unit docs-rollback knowledge.yaml
```

Both flags can be repeated. An approval is valid for all clients and until the server stops.

## Attestation

Attestation is a statement by an agent about its identity. A manifest can require it for units with
`access: restricted`:

```yaml
trust:
  agent_requirements:
    require_attestation: true
    trusted_providers: [agents.acme.example]
```

By default, `dkcp mcp` does not return the content of these units (`restricted_not_served`).

With `--accept-attestation`, it returns the content to a client that sends any text in the `attestation` argument of
`get_unit`. **dkcp does not verify the value.** The result has the warning `attestation_not_verified`. Use the flag only
when every client of the server may read these documents. Without the argument the client gets `attestation_required`,
with the requirements in the manifest.

## Permissions of skills and playbooks

A skill or playbook is a unit that an agent carries out, not only reads. The manifest can limit what the agent may do:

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

`dkcp authority` calculates the resulting permissions:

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

The skill declares the level `commit`, but `grant_ceiling` sets the maximum to `prepare`. The lower one applies.
`initiative` means that the agent may act without asking.

`dkcp authority` only reports. The program that runs the agent must enforce the permissions. The exit code is 1 when a
declaration has an error, for example a misspelled level. The unit then has no permissions. The command does not check
the [signature](signing.md) of the manifest.

Not supported: users and roles. `auth_scope` and the `auth` block are not used to decide who may read a document.
