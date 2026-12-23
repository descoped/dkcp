# Proposed fixtures

Fixtures written by this project, in the formats of the upstream conformance suite, so that they can be offered
upstream unchanged. Each one pins the resolution of a finding in [`docs/spec-findings.md`](../../docs/spec-findings.md)
and names that finding.

- Validation pairs: `fixtures/<family>/<name>.yaml` with `<name>.expected.json`, as in `conformance/upstream/fixtures/`.
- Vector files: one JSON file per pure function, as in `conformance/upstream/vectors/`.
- Query cases: `query/<name>/` with `knowledge.yaml`, `request.json` and `expected.json`. Upstream has no query
  fixtures; the format is defined in `query/README.md`.

A proposed fixture states what the spec should say, which is not always what the spec says today. Where the two
differ, the fixture's `_note` says so and names the finding.
