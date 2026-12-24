# Federated query cases

Cases for `federation_scope: declared` (SPEC §15.8): one question asked of a manifest and of the manifests it
declares. Upstream has no such family. Each case pins one rule of findings FD29 to FD32 and FD36 in
[`docs/spec-findings.md`](../../../docs/spec-findings.md). Every expected value was derived by hand, and the derivation
is in the file.

One directory per case:

| File | Holds |
|---|---|
| `knowledge.yaml` | the local manifest, with its `manifests` block |
| `mirrors/` | the local mirrors that its entries name, and the signature envelope of one where the case is about it |
| `request.json` | the request, in the format of [`query/README.md`](../query/README.md) |
| `expected.json` | the response |

A runner reads the entries from their local mirrors and opens no connection: an entry without a mirror is one that was
not fetched. No key is trusted.

`expected.json` has the keys of the query cases, with these differences:

- Each result and each excluded unit has `source_manifest`: the `manifests[].id` of its origin, `null` for a local unit.
- `excluded` lists every unit of every manifest that took part and is not a result.
- An id in `load_order` is `<manifests id>#<unit id>` for a unit of a declared manifest.
- `warnings` is always present: which manifests took part is what most cases are about.
- `trust_warnings`, where a case has it, lists the codes of the warnings about trust between the manifests. They are not
  part of the response of a query: a consumer that makes trust decisions gives them beside it, and a query library alone
  skips the key.
