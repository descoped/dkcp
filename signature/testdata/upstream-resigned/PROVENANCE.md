# Provenance

`knowledge.yaml.sig` is the signature envelope of upstream's own `knowledge.yaml`, copied unchanged from the commit
that follows the tag `v0.34.0`.

| | |
|---|---|
| Repository | https://github.com/Cantara/knowledge-context-protocol |
| Commit | `8cf71c86fdd5cc50757d414fede091e27bd03d7b` ("chore(kcp): update knowledge.yaml.sig [skip-sign]") |
| Licence | Apache-2.0 |
| SHA-256 | `6f25e594ba10670cae7c7e03b1c26951764f3b098d175998f86a2b95e907afb1` |
| Copied | 2026-12-23 |

It is here because the envelope at the tag itself (`testdata/corpus/upstream/knowledge.yaml.sig`) is stale: it is
the signature of the manifest of the commit before the tag, and does not verify over the manifest at the tag.
Upstream's signing workflow signs after the push, so the corrected envelope is one commit later, and
`knowledge.yaml` is the same file in both commits. See the finding in `docs/findings-inbox/signature.md`.
