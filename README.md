# dkcp

An independent Go implementation of the [Knowledge Context Protocol](https://github.com/Cantara/knowledge-context-protocol)
(KCP): the `knowledge.yaml` manifest that tells an AI agent which knowledge a project has, what question each piece
answers, and which pieces to load within a token budget.

**Status:** early development. Nothing is released.

## What it is

- **A Go library** that reads, validates, queries and verifies KCP manifests.
- **`dkcp`**, a command-line tool and an MCP server.
- **A second implementation.** It is written from the specification and its conformance suite, not ported from the
  reference code. Where the specification, its fixtures and the reference code disagree, the difference is recorded
  with a proposed resolution in [`docs/spec-findings.md`](docs/spec-findings.md) and pinned by a fixture in
  [`conformance/proposed/`](conformance/proposed/).

It implements the upstream format and does not fork it: a manifest written by dkcp is a valid
`knowledge.yaml` for every other KCP tool, and the reverse.

## What it adds

- **A manifest that stays true.** Every field a machine can compute is computed, and one command fails the build
  when the manifest and the files disagree.
- **AI authoring of the fields that take judgement** (`intent`, `triggers`, `not_for`, summaries), as a reviewable
  change to the file. No model is ever part of validation, selection or a trust decision.
- **One static binary and one Go library.**

## Commands

| Command | What it does |
|---|---|
| `dkcp init [directory]` | Makes a first manifest from the documents of a directory, without a model. Every unit is marked as not reviewed. `--write` writes `knowledge.yaml`. |
| `dkcp validate [file]` | Applies every static rule of the specification. `--strict` fails on a warning too. `--check-files` compares the manifest with the files in its directory: paths, content hashes, sizes. |
| `dkcp query <question>` | Finds the units that answer a question, best first, and says why each matched. Filters, a token budget and explicit terms (`--term`) are flags. |
| `dkcp eval [file]` | Measures how well the manifest leads questions to the right units: asks the questions of `.kcp/eval.yaml` and reports the hit rate, the mean reciprocal rank and each misroute. No model. Thresholds are flags. |
| `dkcp authority [file]` | Reports what the manifest lets an agent do with each skill, playbook and other governed unit: the authority level and what binds it, the permissions under it, the scope, the prohibitions and every error. It enacts nothing. `--unit <id>` names a unit. |
| `dkcp hash <path>...` | Prints the content hash of files and directories. `--check [file]` verifies every `content_hash` a manifest declares. |
| `dkcp sync [file]` | Compares the hashes, sizes and token estimates of a manifest with the files, and prints what is not up to date. `--write` writes it. |
| `dkcp check [file]` | Fails when the manifest and the files disagree: a field that is not up to date, a missing file, a file no unit covers, a stale unit, a stale signature. For CI. `--strict` fails on an unreviewed unit too. |
| `dkcp accept <unit>...` | Records that a person confirmed units: removes the review marker and sets `validated` to today. `--all` takes every unit with a marker. `--hash <digest>` confirms only the content that was read. |
| `dkcp draft [unit]...` | Lets a model draft the fields that take judgement, for the units that `dkcp init` made or those named. Every drafted unit is marked for review. `--write` writes it. |
| `dkcp review [unit]...` | Lets a model compare the fields of the units marked as changed with their content, and propose new ones where they no longer fit. |
| `dkcp summarize [unit]...` | Lets a model write summaries of long documents, to `.kcp/summaries/`, each with a unit that has the limits of its document. |
| `dkcp eval generate [unit]...` | Lets a model write questions for units that no case of `.kcp/eval.yaml` expects, each marked for review. `--write` adds them to the file. |
| `dkcp tune [unit]...` | Lets a model propose `triggers` and `not_for` for questions that reach the wrong unit, and keeps a proposal only when the questions measure better. About one question in three is held out from the model. |
| `dkcp index [unit]...` | Lets an embedding model make a vector of each unit, in `.kcp/index/`, for the experimental scorer `hybrid` of `dkcp query` and `dkcp eval`. |
| `dkcp keygen --algorithm <name> --out <file>` | Generates a signing key pair. |
| `dkcp sign [file] --key <file>` | Writes the signature envelope `<file>.sig`. Refuses an invalid manifest, a stale `content_hash` and a unit nobody has reviewed. |
| `dkcp verify [file] --key <file>` | Verifies the signature envelope against the public keys given. |
| `dkcp render [file]` | Writes the trusted render: what an agent reads in place of the manifest, with every text checked and each unit marked load eligible or not. `--check <file>` compares with an earlier render. `--rollback-check` refuses an older manifest. |
| `dkcp federation [file]` | Reports the manifests that the `manifests` block declares: the state of each, its version pin, where it was read from and its own trust tier. Reads local mirrors only; `--fetch` opens the network, for a manifest that you trust. |
| `dkcp explain <code>` | Says what a diagnostic code means. |
| `dkcp stats` | Shows usage statistics from the usage log. |
| `dkcp mcp` | Serves a manifest's units to MCP clients. |

The file defaults to `knowledge.yaml`; `dkcp query`, `accept`, `draft`, `review`,
`summarize`, `eval generate`, `tune` and `index` take another one with `--manifest`. Exit code 0
means yes, 1 means no (invalid, not verified, refused, a render that differs, no unit answers, an error that takes
authority away, a missed threshold) and 2 means the command could not do what was asked. `validate`, `query`, `eval`,
`authority`, `render`, `federation`, `hash`, `sync`, `check`, `accept`, `draft`, `review`, `summarize`, `tune`, `index`,
`verify`, `stats` and `version` print one JSON document with `--json`.
`dkcp help <command>` describes the flags and the output; [`docs/diagnostics.md`](docs/diagnostics.md) lists every
code.

A new project starts with `dkcp init --write`. Improve the fields, by hand or with `dkcp draft`, then confirm each unit with `dkcp accept`. After a
change of a document, `dkcp sync --write` brings the manifest up to date and marks the unit until somebody accepts it
again. `dkcp check` in CI finds what was forgotten. Sign last: a signature covers the bytes of the manifest.

## Drafting with a model

`dkcp draft`, `dkcp review`, `dkcp summarize`, `dkcp eval generate` and `dkcp tune` call a model that writes; `dkcp index`
and the scorer `hybrid` call [an embedding model](#searching-by-meaning-an-experiment). No other command calls one. There is no default provider: a document is sent only to the one you name.

```sh
export DKCP_PROVIDER=anthropic DKCP_MODEL=<model>   # the key is read from ANTHROPIC_API_KEY
dkcp draft --dry-run                                # how many calls and bytes; needs no key and sends nothing
dkcp draft                                          # prints the changes
dkcp draft --write                                  # writes them; the answers come from the cache
dkcp accept <unit>                                  # after you have read the unit
```

- **Providers.** `openai`, `anthropic`, `gemini`, `openrouter`, and `openai_compatible` with `--base-url`, for a local
  server too.
- **A model confirms nothing.** A unit that a command wrote has the marker `x-dkcp-review: draft`, and only `dkcp accept`
  removes it. Until then a draft does not open the unit: a new reader in `audience`, for example, is not written
  (`draft_field_kept`).
- **The manifest decides what may be sent.** Before the first call the command prints the provider, the units it sends
  and the units it holds back with the reasons, such as `sensitivity_confidential`. `--include-sensitive <unit>` sends
  one all the same. A denial (`read_denied`, `summarize_denied`, `index_denied`, `cache_permanently_denied`) is never
  lifted.
- **An answer is checked** and refused whole when a check fails. The unit then stays as it is, and the others go on.
- **Limits.** `--max-calls` (50) bounds a run. Answers are cached in your cache directory, outside the project;
  `--no-cache` turns that off. Nothing about a unit with the restriction `no-logging`, or whose `indexing` denies
  `cache-permanently`, is cached.

## Measuring the routing

`dkcp eval` asks the questions of `.kcp/eval.yaml`, beside the manifest, and reports where the right units came. Each
question is answered as `dkcp query` answers it, with the same flags for the scorer, the filters, the budget and the date.
The manifests of a `manifests` block are not asked. No model is used, so the same files and the same date give the same
numbers.

```yaml
cases:
  - id: rollback                     # unique in the file
    question: "How do I roll back?"
    expect: [deploy-runbook]         # units that should answer it
    not_expect: [ftp-deploy]         # units that must not be among the results
    x-dkcp-review: draft             # a model wrote the case, and no person has confirmed it
```

A case has `expect`, `not_expect` or both. The file is read strictly: an unknown field, an id that two cases have, or a
unit that the manifest does not have is an error with a position, and nothing is measured. Delete the line
`x-dkcp-review` to confirm a case; until then it counts in every number and the output says how many there are.

- **The place** of a unit is its position in the results, after the filters, the budget and the limit (five by default).
  Equal scores do not share a place: the order that `dkcp query` prints counts. A summary unit returned in place of a unit
  that does not fit the budget gives that unit its place.
- **The rank** of a case is the best place of any of its expected units; one of them is enough. A case has no rank when
  none of them is among the results, for one when there is no result.
- **Hit rate at 1, and at 3**: the part of the cases with `expect` whose rank is 1, and 3 or better.
- **Mean reciprocal rank**: the mean of 1/rank over the same cases. No rank counts as 0.
- **A misroute** is a case with `expect` whose rank is not 1. It is listed with what came first.
- **A case with only `not_expect`** counts in none of these. A `not_expect` unit at any place in the results is listed as
  unwanted.

`--min-hit-at-1`, `--min-hit-at-3` and `--max-unwanted` are thresholds: exit code 1 when one is missed. Without them the
command only measures.

### Writing the questions with a model

`dkcp eval generate` lets a model write questions for the units that no case has in `expect`, or for the units you name.
Questions that the unit answers have it in `expect`, questions on nearby topics have it in `not_expect`.

```sh
dkcp eval generate                  # prints the new cases
dkcp eval generate --write          # adds them at the end of .kcp/eval.yaml; the rest of the file stays as it is
```

Read each case before you trust a number: a model writes with the words of the document, and people ask with other words.
The best cases are questions that somebody really asked. A manifest that is called `generate` is measured with
`dkcp eval ./generate`.

### Tuning the search terms

`dkcp tune` takes the questions that reach the wrong unit, lets a model propose other `triggers` and another `not_for`
for one unit at a time, and measures every proposal with `dkcp eval`'s own code.

```sh
dkcp tune                           # prints the changes that measure better, and the numbers before and after
dkcp tune --write                   # writes them; each changed unit is a draft until you accept it
```

- **A part of the questions is held out**, about one in three. The model never sees them. Which ones follows from a hash
  of the words of a question, so the parts stay the same when you add cases. Without enough cases for two parts nothing
  is tuned (`tune_too_few_cases`).
- **A question follows the policy of the units that its case names.** When one of them is held back, the question is
  measured and never sent.
- **Draft and review first.** A tuned unit has the marker `draft`, so `dkcp draft` and `dkcp review` take it only when you
  name it.
- **A proposal is kept only when** a case of the tuning part gets better, and no case of either part gets a worse rank or
  a new unwanted unit. What is not kept is listed with the case that spoke against it.
- **What the numbers show.** Those of the tuning part rise by design: the terms were made for these questions. Those of
  the held-out part cannot fall, because a change that harms one of them is not kept, so a number that stays the same is
  no evidence that nothing else got worse. A rise there is evidence, and with a few cases a weak one. For a test
  that decides nothing, write new questions after the tuning and run `dkcp eval`.
- **What it does not see.** A dropped trigger that no case asks for costs nothing in the numbers. Read the changes.

## Searching by meaning, an experiment

`dkcp query` matches words. The scorer `hybrid` also compares the meaning: an embedding model gives a vector for each unit
and for the question, and the two rankings are merged by reciprocal rank fusion. It is never the default.

```sh
export DKCP_EMBED_PROVIDER=openai DKCP_EMBED_MODEL=text-embedding-3-small   # the key is read from OPENAI_API_KEY
dkcp index --write                                    # one vector for each unit, in .kcp/index/
dkcp query --scorer hybrid "how do I undo a release"  # sends the question to the provider
dkcp eval --scorer hybrid                             # measures it with your own questions
```

Measured once, with every constant fixed before (the part of the questions whose unit came first, the part where it came
in the first three, and the mean reciprocal rank):

| Manifest | Scorer | At 1 | At 3 | MRR |
|---|---|---|---|---|
| this repository, 10 units, 25 questions | `baseline` | 0.440 | 0.720 | 0.583 |
| | `guarded`, the default for a question | 0.560 | 0.720 | 0.655 |
| | `hybrid`, OpenAI `text-embedding-3-small` | 0.640 | 0.720 | 0.703 |
| | `hybrid`, Gemini `gemini-embedding-001` | 0.560 | 0.720 | 0.655 |
| the KCP specification, 53 units, 30 questions | `baseline` | 0.300 | 0.500 | 0.396 |
| | `guarded` | 0.300 | 0.533 | 0.441 |
| | `hybrid`, OpenAI `text-embedding-3-small` | 0.533 | 0.900 | 0.694 |
| | `hybrid`, Gemini `gemini-embedding-001` | 0.467 | 0.667 | 0.590 |

It helped on the larger manifest, with questions in other words than those of the units, and little or not at all on the
small one. Two manifests and 55 questions are weak evidence, and the questions about the specification were written for
this measurement (finding Q15 in [`docs/spec-findings.md`](docs/spec-findings.md)). Use it only when `dkcp eval` shows a
clear gain on your own questions.

- **Similarity never lifts a filter.** It can bring in a unit that no word matched. `audience`, `--sensitivity-max`, the
  validity window, `not_for`, the limit and the budget leave a unit out with the same code as without it.
- **What is sent.** `dkcp index` sends the intent, the triggers and the summary of each unit, by the rules of
  [drafting](#drafting-with-a-model): a unit that the manifest holds back is not sent and has no vector. That includes
  a unit whose `indexing` denies `index` or is `read-only` (`index_denied`), or denies `cache-permanently`
  (`cache_permanently_denied`), because the file is kept. A query sends the question alone, and says so on
  standard error. `dkcp eval` does not send a question that a held-back unit answers.
- **The provider comes from you.** `DKCP_EMBED_PROVIDER` and `DKCP_EMBED_MODEL`, or `--provider` and `--model`; Anthropic
  has no embeddings. The index file never decides where a question goes, and an index of another model is refused.
- **Never a silent fallback.** Without an index the answer is the error `index_missing`. A unit that changed since the
  index was made is ranked by its words alone, with the warning `index_vector_stale`, and so is one that the manifest now
  keeps out of an index (`index_vector_denied`). The output counts such units.
- **The file is a cache.** Put `.kcp/index/` in `.gitignore`. Only units whose text changed are embedded again.
- **`dkcp mcp` does not have it.** Its server opens no connection to a provider, and `--scorer hybrid` is refused there.

## Serving a manifest to an MCP client

`dkcp mcp` serves the units of one `knowledge.yaml` over the Model Context Protocol. A client searches them with
`search_knowledge`, reads one with `get_unit`, and lists them as resources.

```sh
just build                                       # writes bin/dkcp
bin/dkcp mcp path/to/knowledge.yaml              # standard input and output
bin/dkcp mcp --transport http --port 8787 path/to/knowledge.yaml
```

Most MCP clients start the server themselves and take a configuration of this form. Use absolute paths, because a
client starts the server in a directory of its own choice:

```json
{
  "mcpServers": {
    "project-knowledge": {
      "command": "/absolute/path/to/dkcp",
      "args": ["mcp", "--agent-only", "/absolute/path/to/knowledge.yaml"]
    }
  }
}
```

What the server does:

- **It judges the manifest at the start.** A manifest with a validation error, or with a signature that is not
  valid, is not served. Every answer names the trust tier: `trusted`, `known` or `unsigned`. Trust comes from your own
  allowlist of signing keys, `~/.kcp/trusted-keys.yaml` or `--allowlist`. `--require-trusted` refuses the other tiers.
- **It serves the version it judged.** A unit whose file no longer has its declared `content_hash` is refused. After a
  change to the manifest, restart the server; until then it logs `manifest_changed`.
- **It serves the composed manifest.** The manifests that `composition` includes are read once, at the start, from the
  directory of the manifest or from the one `--root` names. When the composition fails, the server does not start. A unit
  of an include names its manifest in `included_from`. When the include has no `manifest_hash`, a `trusted` manifest does
  not serve the content of its units, and any other manifest serves it with the trust tier `unsigned`.
- **It serves the manifests that `manifests` declares when you ask for it.** `--federation-scope declared` adds their
  units, from their local mirrors only: the server never opens a connection. Each manifest has its own trust tier and its
  validity window, and a search answers from all of them with one budget and one limit, as `dkcp query
  --federation-scope declared` does. The content of such a unit is served only when the unit declares a `content_hash`
  and the file beside the mirror has it; otherwise the unit is listed and `get_unit` answers `unit_hash_required` or
  `content_hash_mismatch`. Give each mirror a directory of its own: two mirrors in one directory can name each other's
  files. A name belongs to the first manifest that has it, yours first. When a declared manifest is
  not served, the answers say `federation_scope_partial` or `federation_scope_local`, and `list_manifests` gives the
  reason. One with `relationship: governs` can require attestation of yours (`propagate_to_governed`): the refusal
  `attestation_required` has those requirements in `governing_requirements`, and the warning
  `governed_attestation_weaker` says that your manifest asks for less. Without the flag the server says at the start,
  and in the warnings of `list_manifests`, that these units are not served.
- **It keeps to what the author of a unit says about loading.** The unit stays listed with the reason, and its content
  is refused: `unit_read_denied` for `authority.read: denied`, `indexing: none` or a denied `read`;
  `unit_approval_required` when a person must approve first, until `--approved-unit <id>` says that one did; and
  `unit_restriction_not_cleared` for a restriction such as `no-external-llm`, until `--respects-restriction <name>` says
  that the environment of the clients respects it.
- **It hides what you tell it to**, on every path: `--agent-only`, `--sensitivity-max` and `--no-deprecated`.
- **It can refuse an older manifest.** With `--rollback-check` it does not start on a signed manifest that is older than
  one it accepted before; see below.
- **It records nothing by default.** `--usage-log`, or the variable `KCP_USAGE_DB`, records searches and units read in
  a local database for `dkcp stats`. The text of a search is stored as a keyed hash unless you add `--usage-log-text`.
  A read of a unit with the restriction `no-logging` is not recorded.

Over HTTP the server listens on loopback, and binds another address only with a bearer token. `dkcp help mcp` lists
every flag.

## Refusing an older manifest

A valid signature says who published a manifest, not that it is the current one. With `--rollback-check`, `dkcp render`
and `dkcp mcp` remember the version and the date of the newest signed manifest they accepted, for each origin, key and
project, and refuse an older one with `rollback_suspected`.

```sh
dkcp render --rollback-check --origin github.com/acme/handbook
```

- **It is off by default**, because it writes `~/.kcp/dkcp-trust-state.db`. The variable `DKCP_TRUST_STATE` names another
  file, by an absolute path, and turns the check on for both commands.
- **It says when it could not check**: a manifest that is unsigned, has no known origin, or has neither a version nor a
  date gives the warning `rollback_not_checked` and is not trusted. A new state gives `trust_state_created`.
- **It does not check the manifests that `manifests` declares.** With `--federation-scope declared`, `dkcp mcp` gives
  each of them the warning `rollback_not_checked` and at most the tier `known`, so with `--require-trusted` too it serves
  none of them. `dkcp query` and `dkcp federation` do not have the check.
- **It never goes on without its state.** A state that is damaged, locked or not writable stops the command.
- **To accept a publisher's step back**, repeat the command with `--accept-rollback sha256:<digest>`; the refusal prints
  the digest. It accepts that one manifest, once.
- **It does not see** two manifests with the same version and date, nor an old manifest signed with an earlier key.

## Usage log of the render

`dkcp render --usage-log`, or the variable `KCP_USAGE_DB`, adds one row for each render to the usage database: the
digest, origin and tier of the manifest, the counters, and where a field was held back and why. It stores no text of the
manifest. `dkcp stats` counts the renders.

## Layout

| Module | Path | Holds |
|---|---|---|
| core | `github.com/descoped/dkcp` | everything deterministic; no model client; only `federation` opens the network, for a caller that gives it a fetcher |
| author | `github.com/descoped/dkcp/author` | everything that calls a model |
| command | `github.com/descoped/dkcp/cmd/dkcp` | the CLI and the MCP server |

[`examples/agentcontext`](examples/agentcontext/README.md), in the core module, is a small host that selects units for a
task and gives their content to an agent as untrusted context. It is a program to read and copy, not a part of the library.

`conformance/upstream/` is the upstream conformance suite at spec tag `v0.34.0`, copied unchanged.

## Development

Requires Go 1.27 and [`just`](https://just.systems).

```sh
just check        # format, vet, lint, tests with the race detector
just conformance  # the upstream suite and the proposed fixtures
```

`docs/diagnostics.md` is generated from the declarations of the codes: run `just generate` after
a code is added or its comment changes. A test fails when the file is stale. The same command and the same rule hold for
the third-party notices, after a dependency changes.

`just package` builds the archives and packages for every platform, and `just package-check` installs and runs them.
Nothing is published. [`docs/packaging.md`](docs/packaging.md) has the platforms and what is missing.

## Interoperability

[`docs/interop-report.md`](docs/interop-report.md) compares dkcp with the reference implementations: the TypeScript
command-line tool and MCP bridge, the Python parser and the Java parser, all at the pinned upstream tag. It asks them
the same questions about validation, parsed values, queries, signatures, content hashes and composition, and lists
every answer that differs with the finding that explains it.

```sh
just interop-setup  # once: build the reference tools under .interop/ (Node; Python, Java and Maven for the parsers)
just interop        # ask dkcp and the tools everything again and write the report
```

`just interop` fails when an answer differs and nobody has classified the difference, when a classified difference no
longer occurs, and when the records or the report are not the committed ones. The records are committed, so the tests
in `just check` hold dkcp and the report to them without any reference tool. How it works, and how to classify a
difference, is in [`docs/interop.md`](docs/interop.md).

## Licence

[Apache License 2.0](LICENSE).

`conformance/upstream/` and `testdata/corpus/upstream/` are unchanged copies of test material from the Knowledge Context
Protocol repository, under the Apache License 2.0 of that project. Each directory has a `PROVENANCE.md` with the source
tag and commit. The licences of the libraries in the `dkcp` program are in
[`packaging/THIRD_PARTY_NOTICES.txt`](packaging/THIRD_PARTY_NOTICES.txt).
