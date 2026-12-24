---
title: "Composition and federation"
description: "Use several Knowledge Context Protocol (KCP) manifests together: include local ones, or refer to other projects."
order: 120
---

# Composition and federation

A Knowledge Context Protocol (KCP) manifest can use the units, its entries for documents, of other manifests in two
ways:

| | Composition | Federation |
|---|---|---|
| Field | `composition` | `manifests` |
| Use it for | manifests in the same project | manifests of other projects |
| Result | one manifest with all units | separate manifests, each with its own trust tier |
| Used by default | yes | no, only with `--federation-scope declared` |

## Include a manifest

This manifest includes the manifest of the directory `platform`:

```yaml
composition:
  includes:
    - source: platform/knowledge.yaml
      as: platform
      integrity:
        manifest_hash:
          algorithm: sha256
          value: a357f424db4bd73491916b7a6de815f8e9ce23e40f451dfdfadd2dd48ce4739c
  overrides:
    - id: platform:oncall
      triggers: [on-call, incident, outage]
  excludes:
    - id: platform:old-login
```

```console
$ dkcp query --limit 1 "who do I call in an outage"
knowledge.yaml: 1 result from 4 units, scorer guarded
terms: "who", "do", "i", "call", "in", "an", "outage"

1. platform:oncall (score 20)
   path:          platform/docs/oncall.md
   included from: platform/knowledge.yaml
   matched:       id, intent, path, trigger
   tokens:        13
...
```

- `as` adds a prefix to the ids of the included units.
- `overrides` replaces fields of an included unit, and `excludes` removes a unit.
- `source` must be inside the directory of the main manifest. `--root <directory>` allows a larger directory.

### Pin the included manifest

Always set `manifest_hash`. Your [signature](signing.md) covers only your own manifest. The hash protects the
included one:

| `manifest_hash` | Effect |
|---|---|
| matches | the included units have the same trust tier as your manifest |
| missing | if your manifest is `trusted`, the included units are not served and not loadable; otherwise they are `unsigned` |
| does not match | the command fails with `composition_integrity_failed` |

Compute it with `dkcp hash platform/knowledge.yaml`, and update it after every change to that file. The hash covers the
included manifest and not its documents, so run `dkcp sync --write` in its directory first.

`dkcp validate`, `dkcp check` and `dkcp sign` do not read included manifests, so they do not find a wrong hash. Run
`dkcp authority` in [CI](ci.md) as well. It exits with code 1 when `manifest_hash` does not match.

## Refer to other projects

```yaml
manifests:
  - id: platform
    url: "https://platform.acme.example/knowledge.yaml"
    label: "Platform team"
    relationship: foundation
    local_mirror: mirrors/platform/knowledge.yaml
    version_pin: "1.4.0"
```

`local_mirror` is a copy of the manifest inside your project. When the file exists, dkcp reads it and never requests
`url`. `dkcp federation` shows the state of each manifest:

```console
$ dkcp federation
knowledge.yaml: 1 manifest declared, 1 read; the tier of the manifest is unsigned

1. platform (foundation): resolved_mirror
   label:         Platform team
   url:           https://platform.acme.example/knowledge.yaml
   version pin:   1.4.0 (compatible), version_pin_satisfied
   mirror:        mirrors/platform/knowledge.yaml
   version:       1.4.0
   units:         1
   tier:          unsigned
```

`version_policy` sets how `version_pin` is compared: `exact`, `minimum`, or `compatible` (the same major version), which
is the default.

### Search and serve them

`--federation-scope declared` adds the units of these manifests to `dkcp query` and `dkcp mcp`:

```console
$ dkcp query --federation-scope declared --limit 1 "how do I reach the platform team"
knowledge.yaml: 1 result from 4 units of 2 manifests, scorer guarded
terms: "how", "do", "i", "reach", "the", "platform", "team"

1. oncall (score 21)
   path:          docs/oncall.md
   manifest:      platform, tier unsigned
   read from:     mirrors/platform/knowledge.yaml
   matched:       intent
   tokens:        13
...
```

Each manifest has the trust tier of its own signature. Your signature does not cover it. When a manifest cannot be used,
the result has the warning `federation_scope_partial`, or `federation_scope_local` when none could be used.

The [MCP server](mcp-server.md) reads only local mirrors. It returns the content of a unit only when the unit has a
content hash and the file next to the mirror matches it. So copy the documents too, and give each mirror its own
directory.

### Fetch over HTTPS

`dkcp federation --fetch` and `dkcp query --federation-scope declared --fetch` request the `url` of each manifest that
has no local mirror. Only the manifest and its signature file are fetched, not the documents.

A manifest decides which hosts are contacted, so your manifest must have the trust tier `trusted`. Otherwise nothing is
requested, and the cause is `fetch_not_allowed`. The address must use HTTPS and must not be in a private network.

## Errors

| Code | Cause and fix |
|---|---|
| `composition_integrity_failed` | The included manifest changed. Review the change and update `manifest_hash`. |
| `path_escapes_root` | `source` is outside the directory. Use `--root`. |
| `composition_remote_unsupported` | `source` is a URL. Copy the manifest into the project. |
| `unit_include_unverified` | The include has no `manifest_hash`, and your manifest is trusted. Add the hash. |
| `version_pin_not_satisfied` | The mirror has another version than `version_pin` allows. |
| `unit_hash_required` | The unit in the mirror has no content hash. Its project must run `dkcp sync --write`. |

The warning `composition_root_not_carried` for `hints.unit_count` or `hints.total_token_estimate` needs no action. The
totals of your manifest do not include the included units.

## Limits

- `dkcp federation` reads one level by default, and up to 5 with `--depth`. `--federation-scope declared` reads one.
- At most 50 manifests are read, with at most 1 MiB and 10 seconds for each.
- [Rollback protection](signing.md) does not apply to federated manifests.
- Skills and playbooks of an included manifest are never served or loadable.

Not supported: including a manifest from a URL, and checking `expected_signer` of an include. Use `manifest_hash`.
