---
title: "Conformance"
description: "Conformance tests against the KCP specification, and the process for recording specification findings."
order: 20
---

# Conformance

dkcp implements the Knowledge Context Protocol (KCP) specification at tag `v0.34.0` and runs the conformance suite of
the same tag.

```sh
just conformance
```

## Precedence of sources

1. fixtures of the upstream conformance suite
2. text of the specification
3. findings register, for points that the fixtures and the text leave open

The reference implementations are not a source. They are used for [interoperability tests](../interop.md); their code
is never ported.

## Test suites

| Directory | Contents |
|---|---|
| `conformance/upstream/` | unmodified copy of the upstream suite |
| `conformance/proposed/` | dkcp fixtures for points without upstream tests |
| `testdata/corpus/upstream/` | unmodified manifests from the KCP repository |

Never edit the two `upstream` directories. A test verifies their checksums.
[`conformance/proposed/README.md`](../../conformance/proposed/README.md) defines the formats of the proposed fixtures.

## Recording findings

A finding is a disagreement between the specification, a fixture and an implementation, or a point that the
specification does not define.

1. Add the finding to [KCP specification findings](../spec-findings.md): evidence with `SPEC.md` line numbers,
   resolution, rationale and proposed specification change.
2. Add a fixture for the resolution to `conformance/proposed/`. If no fixture format applies, add a named Go test.
3. Implement the resolution and reference the finding in the test.

Do not add a workaround without a finding.

## Interoperability

The [interoperability report](../interop-report.md) lists every difference between dkcp and the reference
implementations. Each difference has a class; class `expected` refers to a finding.
[Interoperability tests](../interop.md) documents the test harness.
