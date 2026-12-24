# Findings inbox: the catalog of the MCP server

What connecting `dkcp mcp` to a manifest on disk (`cmd/dkcp/internal/catalog`) showed. The rows MC1 to MC8 of
section 14 in [`docs/spec-findings.md`](../spec-findings.md) are the findings about the specification. This file has
the evidence for them, the decisions, and what the packages around the catalog lack.

`SPEC.md:n` is `Cantara/knowledge-context-protocol` at tag `v0.34.0`. No reference implementation was run or read.

## 1. The findings

**MC1, a manifest with an error.** `SPEC.md:3695` lists what a parser must reject, and `:3665` what it must not.
dkcp's validator has more errors than the first list, such as a playbook with no steps. No text says whether a
server serves a manifest with one. dkcp refuses it: a unit that is read wrongly is worse than a server that does not
start, and the operator sees the first ten errors with their positions. The validator runs without the file system
rules, so a file that is missing (`:3668`, a warning) or has another hash does not stop the server.
All 28 serving fixtures of upstream start as they state. Three of dkcp's proposed cases do not validate on purpose
(`content-hash-declarations`, `kind-gates-trusted`, `kind-grant-below-trusted`): they pin how one bad declaration is
read by package `trust`. The server's test checks the refusal and then compares the reads without the validator.

**MC2, a file that changes.** The three files behind the verdict are compared with what was judged when a request
comes in: size, modification time and file identity first, and the bytes when one differs. Serving the new version
at once would need the whole verdict again in the middle of a session, a new list of units, and an answer to what
holds for a client that has read the old list. Refusing everything after a change would let whoever can write the
file stop the server. Test: `TestChangedManifestIsReportedOnce`.
The bytes of a unit without a declared hash are those the file has at the time of the read. Only a declared hash
ties a unit to the version that was judged.

**MC3, the origin.** The priority is `SPEC.md:4541-4544`: the explicit argument (`--origin`, evidence `asserted`),
then the remote of the checkout (`derived`), then unknown. Nothing is fetched, so the evidence is never `fetched`.
There is no class `local` in the specification or in package `trust`. The configuration is read as a file: running
git in a directory that the publisher controls reads a configuration that can name programs.
A `.git` file and `commondir` can name a directory anywhere, so a checkout can make the server read another regular
file of at most 1 MiB as a configuration. Its text is never shown, and the most it gives is a derived origin.
`insteadOf` rewrites a URL when git contacts it, and is also set outside the checkout, so the URL as written is
used. Reaching `trusted` through a scope on derived evidence needs `--allow-derived-origin` (C13).
An origin that exists and cannot be read is not "unknown" in silence: `origin_unreadable` is reported, and with a
scope on the allowlist the manifest is refused, because a pin could apply. Tests: `TestOriginURL`,
`TestCheckoutOrigin`, `TestOriginDecidesTheTier`.

**MC4, composition and federation.** `SPEC.md:1235-1237`: local units are merged last and win, so no override and no
exclude changes a unit the manifest declares itself. Serving those units is a part of the right answer and never a
wrong one. `SPEC.md:761` says a parser MUST load a `local_mirror` that exists; this server does not yet, and says so.
Test: `TestCompositionAndFederationAreNamed`.

**MC5 and MC6, what a hidden unit changes.** The test `TestHiddenUnitIsAUnitThatDoesNotExist` sends the same requests
to a server whose manifest has a hidden unit and to one whose manifest lacks it, for every method, in both protocol
versions. The answers are equal byte for byte. That holds only because the query engine never sees the hidden unit.

**MC7, one event for two ways to read.** The catalog is called by both and is not told which. The numbers of
`dkcp stats` count content that was handed out.

**MC8, a unit that cannot be read.** Compare `content_refusal`, which names the refusals the server can tell without
reading a file.

No fixture in `conformance/proposed/` pins these rows. A serving fixture states the verdict on one tree; these are
about a server over time, about two trees compared, or about the answer to a method, and M0 is open: no format for
that exists. The named tests are the pins. MC1 to MC8 become fixtures when M0 has a format for them.

## 2. Decisions that are not about the specification

- **The scorer** (`--scorer`, default `auto`): `guarded` for a question and `baseline` for explicit terms, by the rule
  `dkcp query` uses (`cmd/dkcp/internal/terms`). A question without a term is refused with `no_search_term`. The
  measurements are those of Q1 and Q9: over 30 questions `guarded` puts the right unit first for 28 and `baseline`
  for 23 (mean reciprocal rank 0.95 and 0.86), and `baseline` fires 345 of 570 pairs of question and `not_for`
  where `guarded` fires 43. Explicit terms follow the text of the specification, so a result can be compared with
  another implementation's.
- **The allowlist** is `~/.kcp/trusted-keys.yaml` and may be absent. One named with `--allowlist` must exist. One
  that is there and cannot be read refuses every manifest. No home directory and no `--allowlist` is a refusal to
  start: the pins of the operator would be missing without a word.
- **An unsigned manifest is served** at the tier `unsigned`, which every answer names. Being served on a request is
  not eligibility for standing context (TR16). `--require-trusted` refuses it.
- **The usage log** is off unless `--usage-log` or `KCP_USAGE_DB` is given. Queries are stored as a keyed hash unless
  `--usage-log-text` is given. A log that does not open is a warning; one that fails later is logged once for each
  code. Opening waits at most about two seconds for a lock.
- **Cancellation.** A read of a file cannot be cancelled, so it runs in its own goroutine and a cancelled call
  returns at once. The number of such reads is bounded, those without a caller included.

## 3. What the packages around it lack

`cmd/dkcp/internal/mcpserver`: nothing is open. `Catalog.Read` returns a refusal with its code, and `Manifest` and
`SearchResponse` have warnings. The client gets a code and a text of the server; the text of the catalog goes to the
log. The codes the server knows are the generated list (package `codes`), so a new warning of `query` reaches the
client after `just generate`, and `TestGeneratedFilesAreCurrent` fails until that is run. Tests:
`TestEveryCodeIsShownUnchanged`, `TestQueryWarningsReachTheClient`, `TestReadRefusalReachesTheClient`. `servableKind` lets a playbook through that package `trust` then refuses with
`kind_requires_grant`; a search shows no `content_refusal` for it (MC8).

`query`:

- `Index.Run` takes no candidates and no context. The catalog builds an index for each set of candidates and keeps
  eight. `Request.Candidates []string` ("the only units the query may select, substitute, let supersede or name")
  and `func (ix *Index) RunContext(ctx context.Context, req Request) Response` would remove that.
- A warning about several units names them in its message only; `Diagnostic.Unit` is the first. The server shows no text
  of the engine, so a client gets the first unit and not the others. `Diagnostic.Units []string`, with the ids of the
  message, would close that.

`trust`:

- `ReadAllowlist` does not tell an absent file from an empty one, which a caller needs when the operator named the
  file.
- The bounded read of a regular file through an `os.Root` exists in `trust` and here; both open the file without
  waiting. A `ReadFile(root *os.Root, name string, limit int64) ([]byte, fs.FileInfo, error)` in `internal/rootfs`,
  beside `OpenRead`, would be one.
