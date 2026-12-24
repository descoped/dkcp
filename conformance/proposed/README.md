# Proposed fixtures

Fixtures written by this project, in the formats of the upstream conformance suite, so that they can be offered
upstream unchanged. Each one pins the resolution of a finding in [`docs/spec-findings.md`](../../docs/spec-findings.md)
and names that finding. A finding about a command of a tool has no format here: a named Go test pins it, and the
register says which findings those are.

- Validation pairs: `fixtures/<family>/<name>.yaml` with `<name>.expected.json`, as in `conformance/upstream/fixtures/`.
- Vector files: one JSON file per pure function, as in `conformance/upstream/vectors/`.
- File system vectors: `vectors/file-system/file-system.json`, small trees with a manifest in them and the
  diagnostics a validator gives for each. Upstream has no such family; the format is defined in `vectors/README.md`.
- Sync vectors: `vectors/sync/sync.json`, small trees and the changes that make the computed fields of the manifest
  true. Upstream has no such family; the format is defined in `vectors/README.md`.
- Vectors about what a tool declares: `vectors/sync/authored.json`, the units after a tool added a summary or changed
  the search terms of a unit. The format is defined in `vectors/README.md`.
- Query cases: `query/<name>/` with `knowledge.yaml`, `request.json` and `expected.json`. Upstream has no query
  fixtures; the format is defined in `query/README.md`.
- Federated query cases: `federation/<name>/` with `knowledge.yaml`, the local mirrors of the manifests it declares,
  `request.json` and `expected.json`; the format is defined in `federation/README.md`.
- Composition cases: `composition/<name>/` with `knowledge.yaml`, the manifests it includes and `expected.json`.
  Upstream has no fixtures for manifest composition (SPEC §3.11); the format, which keeps the keys of the validation
  pairs, is defined in `composition/README.md`.

The usage log (SPEC §17) has vectors in `vectors/usage/`. Its proposed schema, the JSON Schema of the event and
the examples are in [`docs/proposals/usage-schema/`](../../docs/proposals/usage-schema/README.md) until the
proposal is accepted; they move to `conformance/proposed/observability/` then.

A proposed fixture states what the spec should say, which is not always what the spec says today. Where the two
differ, the fixture's `_note` says so and names the finding.
