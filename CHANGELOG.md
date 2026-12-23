# Changelog

All notable changes to this project are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project follows
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Repository layout: the core, `author` and `cmd/dkcp` modules.
- The upstream conformance suite and example manifests at spec tag `v0.34.0`, vendored unchanged with checksums.
- The spec findings register (`docs/spec-findings.md`) and the folder for proposed fixtures.
- Proposed conformance fixtures in upstream's formats: 112 query cases (`conformance/proposed/query/`, a family the
  upstream suite does not have) and 31 validation pairs (`conformance/proposed/fixtures/`).
- `signature`: the signature envelope with its seven strict parsing rules, the algorithm registry (`EdDSA` and
  the hybrid `ML-DSA-65-Ed25519`), verification with a result per candidate, key generation and signing. All 59
  upstream vectors pass; every refusal has a reason code.
- Proposed vectors for the signature envelope and Ed25519 edge cases (9 cases).
- `integrity`: `content_hash` of files and directories as SPEC §4.21 defines it, read through `os.Root`, with
  limits and stable codes; a self-covering hash is reported as `hash_covers_manifest`. A run takes a context and
  can be cancelled (`content_hash_cancelled`).
- `temporal`: validity windows and staleness, evaluated in UTC with a date as a whole day.
- `federation/netguard`: the address guard for remote fetches, applied at connect time on every redirect hop, and
  an HTTP client with `https` only, a redirect cap, a size cap, a timeout and idle connections that are closed.
- Proposed vectors for content hashes, validity windows, staleness and address classification (220 cases).
- The interoperability harness (`internal/interop`, `just interop-setup`, `just interop`): builds the reference
  implementations at the pinned upstream tag and records what they do, for comparison (`docs/interop.md`).
- `author` module: drafts, reviews and summarises the fields of a unit with a model through `llm-client`, with
  the document framed as untrusted data, a fixed output schema, checks on every answer, a policy gate that holds
  back units marked `no-train`, confidential or restricted, a cache, and tests that replay recorded answers
  without a key or a network. `author/lint` is the imperative lint as a named rule table.
- `signature`: a private key never prints its seeds (`fmt`, wrapped errors, logs); a key file must hold exactly
  one PEM block; `Result.VerifiedCandidates` and `Result.SharedComponentKey`.
- `governance`: the authority scale, the effective authority level with its binding sources, `action_scope`
  matching (deny wins, bounded matcher), eligibility, escalation checks and spend adjudication, as pure functions
  with stable codes. A path has one accepted spelling, and the capping table is read on the fixed scale only. dkcp
  reports these decisions and enacts nothing.
- Proposed vectors for governance (282 cases in six files).
- Read and validate a `knowledge.yaml`: `document` (bytes to YAML nodes with positions), `manifest` (the typed
  model, with field types taken from KCP and not from YAML) and `validate` (115 rules), with a stable code on
  every diagnostic (`diag`).
- The upstream validation suite at `v0.34.0` passes: 67 passed, 0 failed, 62 skipped (families not built yet).
- Input limits: 1 MiB, 1,000,000 nodes after alias expansion, depth 64, 100,000 units, 1,000 diagnostics.
- Refused with a code: YAML tags outside the core schema, duplicate keys, merge keys, a byte order mark, more
  than one document, and any path that leaves the manifest's directory.
