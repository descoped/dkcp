# Federation vectors

Vectors for federation resolution (SPEC §3.6, §14.3, §16.2a, §16.4): the version pin, the identity of a manifest
URL, the state of a `manifests` entry before anything is read, and whole resolution sessions. Upstream's suite
judges its federation fixtures as documents only and has no case that resolves one
([findings FD16 and C2](../../../../docs/spec-findings.md)).

Every expected value was written by hand from the spec text at tag `v0.34.0`; each vector's `note` quotes the line
it rests on. No KCP implementation produced any of them. A vector with `_open: true` decides a case the spec leaves
open; its `note` names the entry (`FD-n`) in
[`docs/findings-inbox/federation.md`](../../../../docs/findings-inbox/federation.md).

Each file starts with `_note` (what the file pins), `finding` and `spec`. The tests in `federation/` use the files
as their tables and assert the number of cases and the number of open ones.

| File | Cases | Open | Function |
|---|---|---|---|
| `version-pin.json` | 62 | 24 | Whether a version satisfies a pin under a policy |
| `url-identity.json` | 42 | 30 | The identity of a manifest URL, and the URL of its signature envelope |
| `declared-entries.json` | 56 | 25 | The state of each entry of a `manifests` block at an instant |
| `resolution.json` | 47 | 25 | The state of every source of a session, and the requests it made |

## `version-pin.json`

| Key | Meaning |
|---|---|
| `pin`, `policy` | `version_pin` and `version_policy` of the entry; `policy` is `null` when absent |
| `version` | The `version` field of the manifest that was read; `null` when absent |
| `enforced` | `true`: the consumer enforces pins, and reads a `version_policy` outside the vocabulary as `exact`. Absent: a pin is a warning, and such a policy is `compatible` |
| `result` | `satisfied`, `not_satisfied`, `pin_invalid` (the pin is not a Semantic Versioning 2.0.0 version) or `unverifiable` (the version is absent or not one) |

## `url-identity.json`

| Key | Meaning |
|---|---|
| `url` | The `url` of an entry, as written |
| `identity` | The text the visited set compares, which is also the URL requested; `null` when the URL is refused |
| `state` | Empty, or the state of the refusal: `url_not_https` or `url_invalid` |
| `signature_url` | Where the signature envelope is looked for; `null` when the URL is refused |

## `declared-entries.json`

| Key | Meaning |
|---|---|
| `manifests` | The `manifests` block, as JSON |
| `as_of` | The effective date: a date is the whole UTC day, a datetime one instant |
| `include_all_temporal`, `environment`, `skip_archive` | Options of the caller; absent means off or none |
| `primary_url` | Where the declaring manifest is served, when known |
| `error` | The code of a refused call (`instant_invalid`); then `expected` is empty |
| `expected` | One `{id, state}` per entry that can be read, in declaration order, with `cause` for `entry_malformed` and optionally `relation` |
| `unreadable` | The number of declarations that have no entry: an entry that is not a mapping, or 1 for a `manifests` that is not a list. Absent means 0 |

States: `active`, `inactive_window`, `inactive_superseded`, `skipped_context`, `skipped_archive`, `duplicate_id`,
`id_invalid`, `url_invalid`, `url_not_https`, `entry_malformed` (a version pin, a version policy or a successor was
written and is empty or not text; `cause` names the field), `cycle` (the entry names the declaring manifest).

## `resolution.json`

| Key | Meaning |
|---|---|
| `primary` | The primary manifest, as JSON (which is YAML) |
| `primary_url` | Where it is served, when known |
| `as_of` | The effective date; `2026-01-01` when absent |
| `follow` | `none`: one hop. `all`: the entries of every resolved source are followed |
| `limits` | `max_depth`, `max_manifests`, `max_requests` (every request, signature envelopes included), `max_units`; absent means the default |
| `enforce_pins`, `environment` | Options of the caller |
| `may_not_fetch` | The declaring manifests, by their `project`, whose entries must not be requested over the network: what a consumer decides for a manifest below `trusted` (finding FD27). Absent means none |
| `files` | Local files by path relative to the primary manifest's directory, each `{manifest}` or `{body}` |
| `remote` | What a `GET` returns, by URL: `{status, manifest}` or `{status, body}`, `{redirect}` (the URL the request ends at), `{status, body_is_primary}` (the bytes of the primary manifest). `late: true` on an answer: the response is complete only after the fetch timeout has passed. A URL that is not listed answers 404 |
| `expected` | One object per source, in the order of the result |
| `requests` | Every URL requested in the session, sorted. Signature envelopes are requests too |
| `primary_unit_ids` | The unit ids of the primary manifest after the session |

An expected source has `id`, `depth` (1 for an entry of the primary manifest), `parent` (the index of the source
that declared it; `null` for the primary manifest) and `state`. It may have `same_as` (the index of the source
that holds the same manifest; `null` for the primary manifest), `cause`, `pin` (the pin code), `signature`
(`signature_found`, `signature_absent`, `signature_unavailable`), `signature_from`, `mirror_path`,
`mirror_ignored`, `retrieved_from` and `unit_ids`. A key that is absent is not compared.
