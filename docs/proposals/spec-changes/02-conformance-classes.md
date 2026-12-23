# 02. Conformance classes by role

| | |
|---|---|
| Register ids | S3, S4 (rule R4) |
| Priority | 1 (S3), 2 (S4) |
| Sections of SPEC.md | Conformance Language; §8; §1.3; §4.20; `conformance/README.md` |
| Breaks a valid manifest | No |
| Breaks an implementation | No. It changes how an implementation words its conformance claim |
| Adoption | Needs a decision first; then a minor version |

## 1. Summary

§8 defines three levels by the fields a manifest contains, and the conformance suite lets an implementation
claim the same levels. This proposal keeps the levels for manifests, as adoption levels, and adds conformance
classes for implementations, one per role the text already names: parser, validator, query processor, verifier,
renderer, bridge, checker, runtime. Every MUST then names the class it binds.

## 2. Problem

**§8 describes manifests.** Each level is a list of fields.

`SPEC.md:3729-3737`

```text
## 8. Conformance Levels

Implementations are encouraged to adopt KCP incrementally. Three levels are defined:

**Level 1 — Minimal**
The manifest contains `project`, `units`, and for each unit: `id`, `path`, `intent`, `scope`,
and `audience`. A Level 1 manifest answers the question: "what knowledge exists, what does
each piece answer, and who is it for?" Parsers SHOULD supply default values when `scope` or
`audience` are absent (`scope` defaults to `global`; `audience` defaults to an empty list).
```

**The suite lets implementations claim the levels**, and groups the fields differently. It puts `triggers` at
Level 1; §8 puts `triggers` at Level 3 (`SPEC.md:3757`).

`conformance/README.md:102-107`

```text
|-------|---------------|-------------|
| Level 1 | id, path, intent, scope, audience, kind, format, triggers | Core manifest structure |
| Level 2 | depends_on, validated, hints, auth_scope, sensitivity | Inter-unit references and metadata |
| Level 3 | trust, auth.methods, delegation, compliance | Security, governance, and regulatory |

An implementation may claim **Level N conformance** if it passes all fixtures in levels 1 through N.
```

**The README adds a fourth level** that §8 does not have (`README.md:323`: "**Level 4 — Multi-agent systems**").

**Parts of the specification have no level.** §8 does not mention the query vocabulary (§15), `content_hash`
(§4.21), `freshness_policy` (§3.7) or the trust tiers (§16.2). §16.5 has a second, separate set of conformance
clauses, C1 to C28, all introduced as renderer conformance:

`SPEC.md:4736`

```text
A conforming renderer satisfies C1–C10 (RFC-0018), C11–C14 (RFC-0019, v0.18), [...]
```

although several of them bind another role by their own words: "runtime" in C12 (`SPEC.md:4748`), "Bridges" in
C16, C18 and C20 (`SPEC.md:4761`, `SPEC.md:4773`, `SPEC.md:4791`), "an agent" in C21 (`SPEC.md:4799`), "a verifier"
in C22 (`SPEC.md:4803`).

**Some MUSTs name the wrong role or no role (S4).**

- A parser is told how to score. A parser does not score; §15.11 says "A query processor MUST evaluate `not_for`"
  (`SPEC.md:4369`).

  `SPEC.md:3460-3461`

  ```text
  `not_for` and `not_for_strict` are OPTIONAL. Parsers MUST read and expose both fields and
  MUST NOT silently ignore `not_for` when scoring. [...]
  ```

- A manifest is told what it must not do, in words no tool can check, because a path does not say which manifest
  a file belongs to.

  `SPEC.md:63-64`

  ```text
  A project MAY contain multiple manifests (e.g. one per subdirectory). Each manifest is
  independent and MUST NOT reference units from other manifests by path. [...]
  ```

- Agents are bound by MUST (`SPEC.md:263`, `SPEC.md:3187`, `SPEC.md:3984`) in a document that says "All KCP
  metadata is advisory" (`SPEC.md:3962`). Proposal 03 covers that case.
- One limit is stated with three strengths (`SPEC.md:4023-4024`). Proposal 18 covers it.

## 3. Proposed text

### Change A. Name the role in the conformance language

**Before** (`SPEC.md:32-34`):

```text
The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT",
"RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in
[RFC 2119](https://www.rfc-editor.org/rfc/rfc2119).
```

**After:**

```text
The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT",
"RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in
[RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) and
[RFC 8174](https://www.rfc-editor.org/rfc/rfc8174): only when they appear in capitals.

Every requirement in capitals binds one conformance class of §8.2 and names it (a parser, a
validator, a query processor, a verifier, a renderer, a bridge, a checker, a runtime). A statement about
what an author or an agent ought to do is guidance and is written in lower case.
```

### Change B. Split §8 in two

**Before** (`SPEC.md:3729-3731`):

```text
## 8. Conformance Levels

Implementations are encouraged to adopt KCP incrementally. Three levels are defined:
```

**After:**

```text
## 8. Adoption Levels and Conformance Classes

### 8.1 Adoption levels

Adoption levels describe **manifests**. They help an author adopt KCP step by step. They are
not a claim about an implementation. Three levels are defined:
```

The three level paragraphs (`SPEC.md:3733-3774`) stay as they are, under §8.1.

**Before** (`SPEC.md:3776-3777`):

```text
All three levels are valid KCP. A tool MUST NOT reject a manifest for being below the
level it was designed for — graceful degradation is required.
```

**After:**

```text
All three levels are valid KCP. An implementation MUST NOT reject a manifest for being below
or above the level it was designed for.

### 8.2 Conformance classes

Conformance classes describe **implementations**. An implementation claims one or more
classes at a version of this specification, for example "Parser, Validator and Verifier at
0.34". It conforms to a class when it meets every requirement that names the class and passes
the fixtures of the class.

| Class | Input and output | Requirements | Fixtures |
|-------|------------------|--------------|----------|
| Parser | Manifest bytes in; a model and a list of diagnostics out. | §2, §3, §4 (reading fields), §13, §14.2 | `conformance/fixtures/`: `parse_error`, `values`, `unit_count` |
| Validator | A model in; errors and warnings out. | §7, and each "A validator" requirement in §3 and §4 | `conformance/fixtures/`: `valid`, `errors`, `warnings` |
| Query processor | A model and a query request in; a query response out. | §15 | Query fixtures |
| Verifier | Manifest bytes, a signature envelope, unit content and an allowlist in; a trust tier and a result per unit out. | §3.2, §3.12, §4.21, §16.2, §16.2a, §16.2b; C11, C13, C22 to C28 | `conformance/vectors/`, `conformance/fixtures/serving/` |
| Renderer | A manifest and a verifier's result in; a rendered artifact out. | §16.1, §16.3, §16.4; C1 to C10, C14, C15, C17, C19 | The render corpus |
| Bridge | Serves units and query responses to an agent. A bridge includes a parser and a query processor. | C16, C18, C20; the "bridge" requirements of §3.6, §4.20, §4.22 and §15 | Query fixtures, `conformance/fixtures/serving/` |
| Checker | A manifest and a request in; a decision out (§14.1). It enacts nothing. | The decisions of §3.13, §3.14, §4.3a to §4.3c and §4.17 | Decision vectors |
| Runtime | Loads unit content into an agent and enacts governed procedures. A runtime includes a checker. | C12, C21; the enforcement requirements of §3.13, §3.14, §4.3a to §4.3c and §4.17 (§14.1) | A runtime harness |

An implementation MUST NOT claim a class it implements in part. It MAY state which
Provisional sections of a class it implements (see Status of This Document).
```

The last sentence refers to proposal 01. Without proposal 01 it is left out.

### Change C. Two sentences that name the wrong role

**Before** (`SPEC.md:3460-3461`):

```text
`not_for` and `not_for_strict` are OPTIONAL. Parsers MUST read and expose both fields and
MUST NOT silently ignore `not_for` when scoring. [...]
```

**After:**

```text
`not_for` and `not_for_strict` are OPTIONAL. A parser MUST read and expose both fields. A
query processor MUST apply `not_for` as §15.11 defines.
```

**Before** (`SPEC.md:63-64`):

```text
A project MAY contain multiple manifests (e.g. one per subdirectory). Each manifest is
independent and MUST NOT reference units from other manifests by path. [...]
```

**After:**

```text
A project MAY contain multiple manifests (e.g. one per subdirectory). Each manifest is
independent: a unit `path` is resolved against the location of its own manifest and stays
inside that manifest's directory (§4.3).
```

### Change D. The suite's claim sentence

**Before** (`conformance/README.md:107`):

```text
An implementation may claim **Level N conformance** if it passes all fixtures in levels 1 through N.
```

**After:**

```text
An implementation claims **conformance classes** (SPEC.md §8.2), not levels. The `level1/`,
`level2/` and `level3/` directories group fixtures by the adoption level of the manifest they
contain; passing them is part of the Parser and Validator classes.
```

## 4. Conformance

- No fixture changes verdict.
- The mapping from clause to class in Change B is my reading of the role each clause names in §16.5. The register
  says only that "the C-clauses already map onto roles".
- Fixtures by class today: Parser and Validator have the 67 validation pairs of `conformance/upstream/fixtures/`.
  Verifier has `conformance/upstream/vectors/envelope/strict-parsing.json`, the files in
  `conformance/upstream/vectors/signature/` and the `serving/` fixtures. Query processor has none upstream
  (register C1); `conformance/proposed/query/` has 112 cases in a proposed format. Checker has none upstream;
  `conformance/proposed/vectors/governance/` has 282 cases (proposal 03). Runtime has none.

## 5. Compatibility

- **Manifests.** None changes meaning or validity.
- **Implementations.** No code changes. Each reference implementation states which classes it claims. The interop
  records show why this matters: the TypeScript CLI and the TypeScript bridge answer the same query differently
  (`docs/findings-inbox/interop.md`, N2), and a claim of "Level 2" says nothing about either.
- **README.** "Level 4" is either removed or moved into §8.1 as a fourth adoption level.
- **Migration.** A project that states "Level N conformant" for a manifest keeps the statement. A tool that states
  it restates it as classes.

## 6. Alternatives considered

- **Keep levels for both manifests and implementations.** Not chosen. The register's grounding (S3): the levels
  list fields, so the query processor, the verifier and the renderer have no level, and the suite already had to
  regroup the fields to make the levels testable.
- **Keep the C-clauses as the only implementation conformance.** Not chosen: §16.5 calls all of them renderer
  conformance, and C12, C16, C18, C20 and C21 name other roles.
- **Profiles per product ("CLI", "MCP bridge")** (my analysis). Not chosen: a product is a combination of roles,
  and the roles are what the text already binds.

## 7. Open questions

1. Is "agent" a conformance class? The text binds agents in many places. This proposal treats an agent as outside
   the specification and binds the runtime that loads content for it.
2. Does a bridge have to include a verifier? §16.2b says a bridge "does not apply scope pinning or this policy at
   all today" (`SPEC.md:4696-4697`).
3. Should the README's Level 4 become an adoption level in §8.1?
