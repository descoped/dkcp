# Language

Write for a developer who knows Git, YAML, CI, HTTP and signatures, and who has never heard of KCP.

## How to write

- **One idea in a sentence**, 25 words at most. Three sentences in a paragraph at most.
- **Name the actor.** "`dkcp check` exits with code 1", not "the check says no".
- **Use verbs for what programs do:** reads, validates, rejects, returns, writes, sends, stores. Programs do not judge,
  speak, promise, want or know.
- **Use the term that developers already use.** Do not describe a known concept in everyday words, and do not invent a
  name for it.
- **Use one term for one thing** on every page.
- **Headings are short noun phrases or tasks:** "Semantic search", "Sign a manifest". Use sentence case.
- **Say what happens before you say why.** Give a reason only when it helps the reader to decide.
- **British spelling:** behaviour, licence (noun), summarise. Commands, fields and codes keep their spelling
  (`dkcp summarize`).
- **No sales language:** seamless, powerful, robust, simply, just, effortless, next-generation.
- **No effects:** no rhetorical questions, no "not X but Y", no colon that reveals a point, no asides between dashes.

## KCP and dkcp terms

These are the names in the specification or in the commands. Explain each in one sentence where it first appears.

| Term | Explanation |
|---|---|
| manifest | `knowledge.yaml`, the file that lists the documents of a project and the question each one answers |
| unit | one entry in the manifest, usually one document |
| `intent` | the question that the unit answers |
| `triggers` | search terms for the unit |
| `not_for` | questions that the unit does not answer |
| token budget | the most tokens that the selected units may use together |
| content hash | the SHA-256, SHA-384 or SHA-512 hash of a unit's file |
| signature envelope | the signature file of a manifest, `knowledge.yaml.sig` |
| allowlist | your list of signing keys that you trust |
| trust tier | how far the signature of a manifest is trusted: `trusted`, `known`, `unsigned` or `failed` |
| trusted render | a YAML file that `dkcp render` writes from the manifest: checked text for an agent, with each unit marked as loadable or not |
| composition | a manifest that includes units from other manifests in the same project |
| federation | a manifest that refers to manifests of other projects |

Check a definition against the code before you use it. When one changes, change it here and in the glossary.

## Awkward phrases

The phrases in the left column are or were in this repository. `scripts/check-language.py` reads them from this table
and reports each one. Separate several phrases in a cell with a semicolon.

| Do not write | Write |
|---|---|
| searching by meaning; search by meaning | semantic search |
| matches words; by words alone; by its words alone | keyword search |
| a vector for each unit; a vector of each unit; one vector for each unit | an embedding for each unit |
| measuring the routing; routes questions; leads questions | retrieval evaluation, retrieval quality |
| misroute; misrouted | wrong result, or the rank that the unit had |
| the fields that take judgement; take judgement | `intent`, `triggers` and `not_for` |
| drafting with a model; lets a model; let a model | AI-assisted authoring; "generates a draft with an AI model" |
| a model confirms nothing | generated text needs a review |
| no person has confirmed; a person confirmed; somebody accepts | not reviewed, reviewed |
| a manifest that stays true; stays true | a manifest that matches its files |
| the files disagree; no longer agree | the manifest is out of date |
| refusing an older manifest; seen before; older than one | rollback protection |
| held back; holds back; hold back | excluded, not sent, or not served |
| speaks against; keeps to what the author | the policy in the manifest denies it |
| it judges; the version it judged; judges the manifest | validates and verifies the manifest |
| what an agent reads in its place; in its place | the trusted render |
| opens the network; opens a connection; opens no connection | makes network requests |
| goes to a provider; is asked; asks the provider | is sent to the provider |
| the answers come from the cache | cached responses are used |
| it enacts nothing; enacts | only reports, makes no changes |
| a server too; a local server too | also works with a local server |
| lifts a denial; never lifted; does not lift | cannot be overridden |
| says no; says yes | exits with code 1; exits with code 0 |
| the work of others | third-party software |
| that takes the place of; takes the place of | replaces |

"Refuse" is correct for access and trust: "the server refuses the request". For input that breaks a rule, write "reject"
or "fails with `<code>`".

Error messages and command help are not documentation. Quote them exactly, even when they use a phrase from the list. If
such a message is hard to understand, fix it in the code in its own pull request. Codes never change.

## Before and after

| Before | After |
|---|---|
| dkcp query matches words. The scorer hybrid also compares the meaning: an embedding model gives a vector for each unit. | `dkcp query` uses keyword search. The experimental `hybrid` scorer adds semantic search, with one embedding for each unit. |
| It judges the manifest at the start. A manifest with a validation error, or with a signature that is not valid, is not served. | The server validates the manifest and verifies its signature at startup. It does not start if either fails. |
| A model confirms nothing. A unit that a command wrote has the marker, and only `dkcp accept` removes it. | Generated units are marked as drafts. Review each one, then run `dkcp accept <unit>`. |
| Every field a machine can compute is computed, and one command fails the build when the manifest and the files disagree. | `dkcp sync` updates hashes and sizes. `dkcp check` fails the build when the manifest is out of date. |

The second text is shorter each time, and a reader can act on it. That is the test.
