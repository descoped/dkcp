---
title: "Glossary"
description: "The terms of the Knowledge Context Protocol (KCP) and of dkcp, each defined once."
order: 30
---

# Glossary

The terms of the Knowledge Context Protocol (KCP) and of dkcp.

## Manifest

- **Manifest:** `knowledge.yaml`, the file that lists the documents of a project and the question each one answers.
- **Unit:** one entry in a manifest, usually one document.
- **`intent`:** the question that a unit answers.
- **`triggers`:** search terms for a unit.
- **`not_for`:** questions that a unit does not answer.
- **Token estimate:** the approximate number of tokens in a document, used for the token budget.
- **Content hash:** the hash of a unit's file. It shows whether the file has changed.
- **Review marker:** the field `x-dkcp-review`. It marks a unit that a person must review: `scaffold` after `dkcp init`,
  `draft` after an AI model wrote a field, `changed` after the document changed.
- **Drift:** a difference between the manifest and its files.

## Query

- **Token budget:** the most tokens that the selected units may use together.
- **Scorer:** the method that ranks units. `guarded` and `baseline` use keywords, and `hybrid` adds semantic search.
- **Load order:** the selected units in the order to read them, with each unit after the ones it depends on.
- **Embedding:** a list of numbers that represents the meaning of a text. Texts with similar meaning have similar
  embeddings.
- **Semantic search:** search by comparing embeddings instead of words.
- **Reciprocal rank fusion:** a method that merges two rankings. The `hybrid` scorer uses it.
- **Summary unit:** a unit with a short summary of a long document. A query with a token budget can return it instead.
- **Retrieval evaluation:** a test that asks known questions and checks which units are returned.
- **Hit rate:** the share of questions for which the expected unit is among the first results.
- **Mean reciprocal rank (MRR):** the average of 1 divided by the rank of the expected unit. 1.0 means that it is always
  first.

## Trust

- **Signature envelope:** the file `knowledge.yaml.sig`, with one or more signatures of the manifest.
- **Allowlist:** your list of signing keys that you trust, with the origins each key may sign for.
- **Origin:** where a manifest came from, such as `github.com/acme/handbook`.
- **Trust tier:** the result of the trust decision. `trusted`: a valid signature by a key on your allowlist. `known`: a
  valid signature that does not reach `trusted`, for example because the key is not on the allowlist. `unsigned`: no
  signature. `failed`: the manifest is not used.
- **Rollback protection:** rejecting a signed manifest when a newer version was accepted before.
- **Trusted render:** a YAML file that `dkcp render` writes from a manifest: checked text for an agent, with each unit
  marked as loadable or not.
- **Load eligible:** the field `load_eligible`. It says that an agent may add the document to its context. These pages
  also say "loadable".
- **Sensitivity:** how confidential a document is: `public`, `internal`, `confidential` or `restricted`.
- **Processing restriction:** a limit on how the content may be processed, such as `no-external-llm`.
- **Governed unit:** a unit that gives an agent instructions to act, such as a skill or a playbook.
- **Authority level:** the most that an agent may do with a governed unit.
- **Attestation:** a statement by an agent about its identity or environment, which a manifest can require.

## Several manifests

- **Composition:** a manifest that includes units from other manifests in the same project.
- **Federation:** a manifest that refers to manifests of other projects.
- **Federated manifest:** one of the manifests that it refers to.
- **Version pin:** the version of a federated manifest that yours expects.
- **Local mirror:** a copy of a federated manifest inside the project.

## Serving

- **Model Context Protocol (MCP):** the protocol that AI assistants use to call tools and read resources. It is not the
  same as KCP. `dkcp mcp` serves a KCP manifest over MCP.
