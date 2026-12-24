---
title: "Conformance"
description: "How dkcp is tested against the KCP specification, and how a gap in the specification is recorded."
order: 20
---

# Conformance

dkcp is written from the Knowledge Context Protocol (KCP) specification at tag `v0.34.0` and tested with its conformance
suite.

```sh
just conformance
```

## Sources, in order

1. the fixtures of the upstream conformance suite
2. the text of the specification
3. the findings register, for points that the first two leave open

The reference implementations are not a source. They are run for [comparison](../interop.md), and their code is never
ported.

## The suites

| Directory | Contains |
|---|---|
| `conformance/upstream/` | the upstream suite, copied unchanged; a test verifies its checksums |
| `conformance/proposed/` | fixtures by dkcp for points that upstream does not test |
| `testdata/corpus/upstream/` | manifests from the KCP repository, copied unchanged |

Never edit the two `upstream` directories. The formats of the proposed fixtures are in
[`conformance/proposed/README.md`](../../conformance/proposed/README.md).

## Record a finding

A finding is a point where the specification, a fixture and an implementation disagree, or where the specification says
nothing.

1. Add it to [KCP specification findings](../spec-findings.md): the evidence with line numbers in `SPEC.md`, the
   resolution, the reason, and the change that the specification needs.
2. Add a fixture to `conformance/proposed/` that tests the resolution.
3. Implement it, and refer to the finding in the test.

Do not add a workaround without a finding.

## Interoperability

The [interoperability report](../interop-report.md) compares the answers of dkcp and the reference implementations.
Every difference has a classification, and most refer to a finding. [Interoperability tests](../interop.md) explains how
to run the comparison.