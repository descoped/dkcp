# Language

dkcp.descoped.io is a technical site for developers. Write reference documentation: direct, concrete, exact. The reader
knows Git, YAML, CI, HTTP, JSON, hashes, signatures and LLM agents. Do not explain those. The reader may not know KCP.
Define each KCP term once, in technical terms.

**The owner rejected the first version of this site because of circumlocution:** a roundabout phrase where a precise
term exists. "What a manifest contains" is wrong. "Manifest format" is right.

## The test

Ask of every heading and every sentence: is this how the documentation of Go, Kubernetes, Terraform or Sigstore would
say it? If a shorter technical phrase carries the same facts, use it.

## Headings and titles

A heading is a noun phrase that names the subject. A task page can use an imperative with a concrete object: "Install
dkcp", "Verify a signature".

Never start a heading or a title with What, How, Why, Where, When, Which, Keep, Keeping, Decide, Read, Get or Give. No
clauses, no pronouns, no questions, no full sentences.

| Wrong | Right |
|---|---|
| What a manifest contains; Write a manifest | Manifest format |
| Select documents by question; How an agent uses it | Document retrieval; Retrieval flow |
| Keep the manifest up to date; Keeping it correct | Drift detection |
| After you change a document | Updating the manifest |
| What `dkcp check` finds | Detected drift |
| Where dkcp uses an AI model | LLM usage |
| dkcp and other KCP tools; Built from the specification | Conformance; Interoperability |
| What is sent | Data sent to the provider |
| What is served | Content access rules |
| What is recorded | Recorded fields; Schema |
| Read the result | Metrics; Output |
| Decide whether to use it | Benchmarking |
| Use the result in a script | JSON output |
| Fail a build | CI thresholds |
| Fields that dkcp writes | Generated fields |
| Choose which keys to trust | Allowlist |
| Turn the log on | Configuration |
| Detect a render that is out of date | Stale renders |
| Limits (for things that are missing) | Limitations |
| Next | Next steps |

Use the same heading for the same kind of section on every page, in this order when present: Usage, Configuration,
Options, Output, (topic sections), JSON output, Errors, Limitations.

## Sentences

- **Lead with the fact.** First sentence of a page: `<command or feature>` + verb + object. "`dkcp query` ranks the
  units of a manifest against a query and returns the best matches."
- **Use the technical verb:** parses, validates, resolves, computes, hashes, signs, verifies, ranks, filters, excludes,
  serves, returns, rejects, exits, caches, logs.
- **Use the technical noun** instead of a relative clause that describes it:

| Circumlocution | Technical |
|---|---|
| the question that the document answers | the intent of the unit |
| the most tokens that the selected units may use together | the maximum total tokens of the selected units |
| units that nobody has reviewed | unreviewed units |
| the documents you already have | existing documents |
| shows who signed the manifest and that it has not changed since | authenticates the signer and the manifest bytes |
| the name of the variable that holds the API key | environment variable with the API key |
| the address of the server | base URL |
| the name of the model | model ID |
| a list of numbers that represents the meaning of a text | a vector representation of a text |
| leaves out, is left out | excludes, is excluded |
| turn on, turn off | enable, disable |
| give `--model`, name a provider | set `--model`, set a provider |
| when a document has changed, is missing or has no entry | on content hash mismatch, a missing file or an unlisted file |
| fails a build | exits with code 1 |
| gets half its score | the score is halved |
| the same input gives the same result | deterministic |
| makes no changes, only reports | read-only |
| search terms | keywords |
| AI model, model (for text generation) | LLM |
| AI assistant (as a client of `dkcp mcp`) | MCP client |
| a person who knows the document | reviewer |
| an entry for each document | one unit per document |

- **State numbers, types, defaults and codes.** "Default: 20." "Maximum: 60 characters." "Exit code 2."
- **Prefer a table or a list** for options, fields, defaults, limits and codes. Prefer an example to a description of one.
- **Delete** a sentence that motivates, reassures, repeats the example or announces what follows. Delete "This page",
  "Note that", "you can", "in order to", "it is possible to".
- **Use the imperative for instructions:** "Set `DKCP_PROVIDER`." Use "you" only when the reader must decide something.
- **Short sentences.** One fact each. No telegram style: keep the articles and the verb.
- **Do not lose a fact.** Direct does not mean vague. Every limit, default, exception and security statement stays.

Banned: marketing words (seamless, powerful, robust, simply, just, effortless), rhetorical questions, "not X but Y",
metaphors, asides between dashes, programs that judge, want, know or speak.

British spelling: behaviour, licence (noun), normalise. Commands, fields and codes keep their spelling
(`dkcp summarize`).

## Terms

Use these terms, and only these, for these things.

| Term | Definition |
|---|---|
| manifest | the `knowledge.yaml` file: project metadata and a list of units |
| unit | a manifest entry that describes one knowledge resource, usually a file |
| `intent` | required field: the question the unit answers |
| `triggers` | keywords and phrases that match the unit in a query |
| `not_for` | keywords of out-of-scope queries; a match lowers the score |
| scorer | the ranking algorithm: `guarded` (default), `baseline` or `hybrid` |
| token budget | the maximum total token estimate of the selected units |
| content hash | the SHA-256, SHA-384 or SHA-512 digest of a unit's content |
| drift | a mismatch between the manifest and the file system |
| review marker | `x-dkcp-review`: `scaffold`, `draft` or `changed`; removed by `dkcp accept` |
| signature envelope | the detached signature file `knowledge.yaml.sig` |
| allowlist | the file of trusted public keys, with a scope for each key |
| trust tier | the result of signature and allowlist evaluation: `trusted`, `known`, `unsigned` or `failed` |
| rollback protection | rejection of a validly signed manifest with a lower version than the last accepted one |
| trusted render | the YAML output of `dkcp render`: sanitised manifest text and the `load_eligible` status of each unit |
| composition | inclusion of units from other manifests in the same file tree |
| federation | references to independent manifests, each with its own trust evaluation |
| keyword search, semantic search | ranking by terms; ranking by embedding similarity |
| LLM-assisted authoring | `dkcp draft`, `review`, `summarize`, `tune`, `eval generate` |
| provider | the LLM API: `openai`, `anthropic`, `gemini`, `openrouter`, `openai_compatible` |
| retrieval evaluation | `dkcp eval`: hit rate and MRR over a set of test cases |

Check a definition against the code before you use it. Change it here and in the glossary together.

## Rejected phrases

`scripts/check-language.py` reports each phrase in the left column. Separate several with a semicolon.

| Do not write | Write |
|---|---|
| searching by meaning; search by meaning | semantic search |
| matches words; by words alone; by its words alone | keyword search |
| a vector for each unit; a vector of each unit; one vector for each unit | one embedding per unit |
| measuring the routing; routes questions; leads questions | retrieval evaluation |
| misroute; misrouted | incorrect top result |
| the fields that take judgement; take judgement | `intent`, `triggers` and `not_for` |
| drafting with a model; lets a model; let a model; AI-assisted | LLM-assisted authoring |
| AI model; AI models | LLM |
| a model confirms nothing; no person has confirmed; a person confirmed; somebody accepts | unreviewed; reviewed |
| nobody has reviewed; nobody reviewed | unreviewed |
| a manifest that stays true; stays true; keep the manifest up to date; keeping it correct | drift detection |
| the files disagree; no longer agree | drift |
| refusing an older manifest; seen before; older than one | rollback protection |
| held back; holds back; hold back; left out; leaves out; leave out | excluded, excludes |
| speaks against; keeps to what the author | denied by the policy in the manifest |
| it judges; the version it judged; judges the manifest | validates, verifies |
| what an agent reads in its place; in its place | trusted render |
| opens the network; opens a connection; opens no connection | network requests |
| goes to a provider; is asked; asks the provider | is sent to the provider |
| the answers come from the cache | cached responses |
| it enacts nothing; enacts | read-only |
| a server too; a local server too | also supports local servers |
| lifts a denial; never lifted; does not lift | cannot be overridden |
| says no; says yes | exits with code 1; exits with code 0 |
| the work of others | third-party software |
| that takes the place of; takes the place of | replaces |
| the most that; the most tokens | maximum |
| question that the document answers; question the document answers; question each one answers | intent |
| documents you already have; files you already have | existing documents |
| turn on; turn off; turned on; turned off; turn the log on | enable, disable |
| is what; this is what; that is what | name the thing |
| this page | delete it; state the fact |
| search terms | keywords |

"Refuse" is correct for access and trust: "the server refuses the request". For invalid input write "rejects" or "fails
with `<code>`".

Quote error messages and command output exactly, even when they contain a phrase from the list.

## Before and after

| Before | After |
|---|---|
| ## What a manifest contains. A manifest is one file, `knowledge.yaml`, in your repository. It has an entry for each document: the question the document answers, search terms, who it is for and what to read first. | ## Manifest format. `knowledge.yaml` declares one unit per document: intent, triggers, audience, scope and dependencies. |
| Write down questions that people ask, and the document that should answer each one. `dkcp eval` measures how often the right document comes first, and can fail a build when the result gets worse. | `dkcp eval` runs test queries against the manifest and reports hit rate and mean reciprocal rank (MRR). Thresholds set the exit code in CI. |
| A valid signature shows who signed the manifest and that it has not changed since. It does not show that the documents are correct. | A signature authenticates the signer and the manifest bytes. It does not cover the correctness of the documents. |
| An agent has limited context, so it cannot load all documentation for every task. File names and full-text search do not say which document answers a question, whether it is current, or who may read it. | Agents have a limited context window. A manifest provides the metadata for selecting documents without opening them: intent, validity period, sensitivity and dependencies. |
