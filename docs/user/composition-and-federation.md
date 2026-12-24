---
title: "Composition and federation"
description: "Include units from other Knowledge Context Protocol (KCP) manifests, or reference independent manifests."
order: 120
---

# Composition and federation

Composition includes the units of other Knowledge Context Protocol (KCP) manifests in the same file tree. Federation
references independent manifests, each with its own signature and [trust tier](signing.md#trust-tiers).

| | Composition | Federation |
|---|---|---|
| Field | `composition` | `manifests` |
| Use case | manifests in the same project | manifests of other projects |
| Result | one composed manifest | separate manifests, each with its own trust tier |
| Default | enabled | disabled; enable with `--federation-scope declared` |

## Composition

This manifest includes `platform/knowledge.yaml`:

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

| Field | Effect |
|---|---|
| `source` | path of the included manifest; must be inside the directory of the main manifest, or inside `--root <directory>` |
| `as` | namespace prefix for the IDs of the included units |
| `overrides` | replaces fields of an included unit |
| `excludes` | removes an included unit |

## Include integrity

Set `manifest_hash` for every include. The [signature](signing.md) of the main manifest covers only that manifest. The
hash extends the integrity check to the included manifest:

| `manifest_hash` | Effect |
|---|---|
| matches | the included units have the trust tier of the main manifest |
| missing | If the main manifest is `trusted`, the included units are not served and not load-eligible. In every other tier, they have the tier `unsigned`. |
| does not match | the command fails with `composition_integrity_failed` |

Compute the hash with `dkcp hash platform/knowledge.yaml`, and update it after every change to that file. The hash
covers the included manifest, not its documents. Run `dkcp sync --write` in the directory of the included manifest
first.

Run `dkcp check` in [CI](ci.md). It exits with code 1 on a `manifest_hash` mismatch. `dkcp validate` and `dkcp sign` do
not read included manifests, so they do not detect a mismatch.

## Federation

The `manifests` block declares the federated manifests:

```yaml
manifests:
  - id: platform
    url: "https://platform.acme.example/knowledge.yaml"
    label: "Platform team"
    relationship: foundation
    local_mirror: mirrors/platform/knowledge.yaml
    version_pin: "1.4.0"
```

`local_mirror` is a copy of the manifest inside the project. If the file exists, dkcp reads it and never requests `url`.
`dkcp federation` reports the state of each manifest:

```console
$ dkcp federation
knowledge.yaml: 1 manifest declared, 1 read; trust tier of this manifest: unsigned

1. platform (foundation): resolved_mirror
   label:         Platform team
   url:           https://platform.acme.example/knowledge.yaml
   version pin:   1.4.0 (compatible), version_pin_satisfied
   mirror:        mirrors/platform/knowledge.yaml
   version:       1.4.0
   units:         1
   tier:          unsigned
```

`version_policy` sets the comparison with `version_pin`: `exact`, `minimum` or `compatible` (same major version).
Default: `compatible`.

## Federated queries

`--federation-scope declared` adds the units of federated manifests to `dkcp query` and `dkcp mcp`:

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

The trust tier of a federated manifest is evaluated from its own signature. The signature of the declaring manifest does
not cover it. If a federated manifest cannot be used, the result has the warning `federation_scope_partial`, or
`federation_scope_local` if none can be used.

The [MCP server](mcp-server.md) reads only local mirrors. It returns the content of a unit only if the unit has a
content hash and the file next to the mirror matches it. Copy the documents together with the manifest, and use a
separate directory for each mirror.

## Remote fetch

`dkcp federation --fetch` and `dkcp query --federation-scope declared --fetch` request the `url` of each manifest
without a local mirror. They fetch the manifest and its signature file, not the documents.

The declaring manifest determines which hosts are contacted. Requirements:

- The declaring manifest is valid and has the trust tier `trusted`. Otherwise dkcp sends no request and reports
  `fetch_not_allowed`.
- The URL uses HTTPS and resolves to a public address, not to a private network.

## Errors

| Code | Cause | Fix |
|---|---|---|
| `composition_integrity_failed` | the included manifest changed | review the change and update `manifest_hash` |
| `path_escapes_root` | `source` is outside the root directory | set `--root` |
| `composition_remote_unsupported` | `source` is a URL | copy the manifest into the project |
| `unit_include_unverified` | the include has no `manifest_hash`, and the main manifest is trusted | set `manifest_hash` |
| `version_pin_not_satisfied` | the version of the federated manifest does not satisfy `version_pin`; queries still use the manifest, and `dkcp federation` exits with code 1 | update the mirror or `version_pin` |
| `unit_hash_required` | the unit in the mirror has no content hash | run `dkcp sync --write` in the source project |

The warning `composition_root_not_carried` for `hints.unit_count` or `hints.total_token_estimate` requires no action.
The totals of the main manifest do not count the included units.

## Limitations

- `dkcp federation` reads one level by default; `--depth` sets up to 5. `--federation-scope declared` reads one level.
- Maximum: 50 manifests, with 1 MiB and 10 seconds per manifest.
- [Rollback protection](signing.md#rollback-protection) does not apply to federated manifests.
- Skills and playbooks from included manifests are never served or load-eligible.
- Not supported: remote includes, and verification of `expected_signer`. Use `manifest_hash`.
