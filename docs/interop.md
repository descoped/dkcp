---
title: "Interoperability tests"
description: "How dkcp is compared with other KCP implementations, and how a difference is classified."
order: 60
---

# The interoperability harness

The harness runs implementations of KCP over a fixed set of inputs and records exactly what each one does. The
subjects are dkcp and the reference implementations at upstream tag `v0.34.0`. Every difference between dkcp and a
reference tool is listed in the [interoperability report](interop-report.md) with the finding that explains it.

The records are committed. Reading them, comparing them and testing them needs only Go. Running the reference
tools again needs Node, and Python and Java for the two parsers.

## Subjects

| Subject | Tool | Operations | How it is run |
|---|---|---|---|
| `dkcp` | this repository | all | the packages are called directly; nothing is built |
| `kcp-cli` | TypeScript command-line tool, npm package `@cantara.no/kcp`, binary `kcp` | validate, query; values, signature, digest, composition through a probe | `node .interop/ref/cli/dist/cli.js validate <manifest>` and `... query <question> --file <manifest> --as-of <date>` |
| `kcp-mcp` | TypeScript MCP bridge, npm package `kcp-mcp` | query | one server per query on standard input and output; the query is a `search_knowledge` tool call |
| `kcp-python` | Python parser, package `kcp` | validate; values through a probe | `.interop/py/bin/python -m kcp validate <manifest>` |
| `kcp-java` | Java parser, `no.cantara.kcp:kcp-parser` | validate; values through a probe | `java -cp <parser jar>:<snakeyaml jar> no.cantara.kcp.KcpCli validate <manifest>` |

The Python and Java bridges are not built. They need the MCP SDKs of their languages and add no validator or
parser of their own. What this repository says about them is read from their source and marked so.

**Probes.** A command-line tool does not print the values it parsed, and has no command that prints one digest. For
these operations a short program in the tool's own language, under `internal/interop/probes/`, imports the built
package, calls its function and prints what it returned as JSON. A probe holds no rule. What it prints is the record,
so there is no raw output beside it.

**dkcp.** Its records say `source` where another subject has a version: they are what the packages of this tree
answer, and a test makes them again. It validates with the file checks on (`dkcp validate --check-files`), because the
reference tools always look for the unit files, and queries with the scorer `baseline`, which is the text of the
specification. Its clock is fixed at 2026-12-01T12:00:00Z.

Every tool runs with the repository root as its working directory, `TZ=UTC`, a UTF-8 locale and an empty
temporary directory as `HOME`. The empty home matters: the tools read `~/.kcp/trusted-keys.yaml` and
`~/.kcp/usage.db`, and a record must not depend on what the person running the harness has there.

## Setting up

```sh
just interop-setup
```

This exports `cli`, `shared`, `parsers` and `bridge/typescript` from the upstream checkout at the tag with
`git archive` into `.interop/ref`, and builds there. Nothing is built or written inside the upstream checkout.
The setup script is for macOS and Linux: it is a Bash script and uses the layout of a POSIX virtual environment
(`.interop/py/bin/python`). The tests and `interop compare` need only Go and the committed files.

- The checkout is found through `KCP_UPSTREAM` (default `~/Code/cantara/knowledge-context-protocol`). The script
  stops if tag `v0.34.0` is not commit `b5d39abdcf7719c9145634c085b9ed5f3dfba514` there.
- TypeScript: `npm ci --ignore-scripts` and `npm run build` in `cli` and in `bridge/typescript`, each from its
  lock file. No package's install script runs; the only one that matters is the native build of `better-sqlite3`,
  which only `kcp stats` loads, and only when a usage database exists.
- Python: a virtual environment in `.interop/py` with `pyyaml==6.0.5` (upstream asks for `pyyaml>=6.0`; the pin is
  the harness's) and the parser installed from the export. `INTEROP_SKIP_PYTHON=1` leaves it out.
- Java: `mvn package` with an empty settings file and a local repository in `.interop/m2`, so every artifact comes
  from Maven Central and no personal repository or credential is used. `INTEROP_SKIP_JAVA=1` leaves it out.

Packages come from the public npm registry, PyPI and Maven Central. The script fetches nothing else. It writes
`.interop/build.json` with what was built, the versions of the two libraries the build fixes (PyYAML and
SnakeYAML) and the versions of Node, npm, Python, Java and Maven on this machine. A full setup takes about ten
seconds with warm package caches.

## Running

```sh
just interop                           # every subject that is built
just interop -subjects kcp-cli,kcp-mcp # some of them
```

A run replaces the records and raw output of each subject it ran, and regenerates the comparisons and the
interoperability report. `-subjects dkcp` runs dkcp alone. The run fails when a difference
between dkcp and the reference is not classified or a classified difference is gone (see below), when the built `dkcp`
command gives another answer than the packages (`interop smoke`: three validations, a query, a hash and a signature),
and when `testdata/interop` or `docs/interop-report.md` differs from what is committed. On an unchanged tree it prints
`interop: the committed records and the report are reproduced`. After adding an input, the failure lists the files that changed;
review and commit them. A subject that is not built is skipped and its committed records stay as they are.

### On another machine

The check covers the records and `reference.json`, which identifies the reference and is the same everywhere. It
does not cover the machine. The committed records were made on macOS on arm64 (`darwin/arm64`) with Node 26.15.0,
npm 11.21.3, Python 3.13.17, Java 27.0.1.1 and Maven 3.10.3; `testdata/interop/host.json` says so.

A run on another machine leaves `host.json` as it is and prints where the machine differs:

```
interop: this machine is not the one the committed records were made on:
  node      24.1.0 here, 26.15.0 for the committed records
  If the records differ, that may be why. Pass -record-host when you commit records made here.
```

The records are expected to be the same there, but that is not guaranteed: the tools' output comes from the
runtime too. Another Node can word a JavaScript error or print a date differently, and another JDK may word the
`ClassCastException` messages that several Java records hold differently. When the check fails on a machine that differs,
compare the runtime first. When you regenerate records and commit them, run `just interop -record-host` so that
`host.json` names the machine that made them.

Other commands:

```sh
go run ./internal/interop/cmd/interop compare kcp-cli kcp-python   # differences between two subjects, from the records
go run ./internal/interop/cmd/interop reports                      # regenerate diffs/, reports/ and docs/interop-report.md from the records
go run ./internal/interop/cmd/interop smoke bin/dkcp               # ask the built command a few of the same questions
go test ./internal/interop/...                                     # needs no reference tool
```

`INTEROP_DIR` names the build directory relative to the repository root (default `.interop`). The committed
records are made with the default, because the path of a generated input is part of its record.

`-timeout` sets the time limit of one run of a tool, and of one session with the bridge (default 60 s). A tool
that gives no answer within it is not an error of the run: its record says `no result within 1m0s`, as a
validation with the verdict `error` or as the `error` of a query.

## Inputs

**Validation** (145 manifests):

| Source | What |
|---|---|
| `conformance/upstream/fixtures/**/*.yaml` | every fixture that has an `.expected.json` (67) |
| `testdata/corpus/upstream/**/knowledge.yaml` | the upstream repository's own manifest and its examples (26) |
| `testdata/interop/validation/*.yaml` | probes written for this harness, one question each; the comment at the top of a file says which finding it settles (25) |
| `testdata/interop/queries/*/knowledge.yaml` | the manifest of every query case (26) |
| `.interop/gen/*.yaml` | inputs too large to commit, written by `internal/interop/generated.go` on every run (1: a manifest of 10,001 units, 1.5 MiB) |

**Query** (88 cases):

| Source | What |
|---|---|
| `testdata/interop/queries/spec-15-10-*/` | the three worked examples of SPEC §15.10.1 to §15.10.3, reconstructed; the comment in each `knowledge.yaml` says what is copied from the spec and what had to be invented |
| `testdata/interop/queries/probe-*/` | one small manifest per question about the reference behaviour |
| `testdata/interop/questions.json` | thirty natural questions over five corpus manifests, as cases `corpus/q01` to `corpus/q30` |

A query directory holds `knowledge.yaml` and `requests.json`:

```json
{
  "description": "what the manifest contains and what the spec says should happen",
  "source": "SPEC.md:4129-4133",
  "cases": [
    {
      "name": "one-term",
      "description": "what this request settles",
      "findings": ["Q1", "X7"],
      "request": { "question": "deploy", "as_of": "2026-06-15" }
    }
  ]
}
```

The case is named `<directory>/<name>`. A request is written in the vocabulary of SPEC §15.2: `question` (the
terms as one string; each tool splits it itself), `as_of`, `include_all_temporal`, `audience`, `scope`,
`sensitivity_max`, `exclude_deprecated`, `max_token_budget`, `include_summaries`, `has_capabilities`,
`exclude_stale`, `federation_scope`. `raw_cli_args` are appended unchanged to the command line of a command-line
subject. Every request must set `as_of` or `include_all_temporal`: without a date the tools read the clock, and
the record would change from one day to the next.

A subject passes on the fields its tool can receive and lists the others in `request_fields_not_accepted`. For
`kcp-cli` those are all but `question`, `as_of` and `include_all_temporal`. `kcp-mcp` sends every field as a tool
argument, and lists the ones the tool's own input schema (from `tools/list`) does not declare.

**The other operations**, asked of dkcp and of every tool that has a function for them:

| Operation | Inputs |
|---|---|
| `values` (144) | every validation input but the generated one |
| `signature` (88) | upstream's EdDSA and hybrid vectors, its envelope parsing vectors, the serving cases of `conformance/proposed`, the signature of upstream's own manifest, and `testdata/interop/signed/`: five small manifests signed once with `dkcp sign` and `kcp sign`, whose private keys were not kept |
| `digest` (33) | the vectors of `conformance/proposed/vectors/content-hash` that expect a digest and hold no symbolic link |
| `composition` (46) | the cases of `conformance/proposed/composition`, less 27 that are not asked; `NotAskedCompositions` has the reason for each, and so has the report |

## What is recorded

```
testdata/interop/
  reference.json                      what the records describe: upstream tag and commit, version of each subject,
                                      versions of PyYAML and SnakeYAML
  host.json                           the machine the records were made on: platform, Node, npm, Python, Java, Maven
  records/<subject>/validate.json     one record per manifest
  records/<subject>/query.json        one record per query case
  records/<subject>/values.json, signature.json, digest.json, composition.json   the other operations
  raw/<subject>/validate.json         what the tool printed for each validation: exit code, stdout, stderr
  raw/<subject>/query/<case>.stdout   what the tool printed for a query, byte for byte (.stderr when not empty)
  raw/<subject>/query/<case>.timeout  in place of the others when the tool gave no answer: the time limit
  raw/kcp-mcp/query/<case>.response.json   the JSON-RPC response line, and <case>.text, the text inside it
  diffs/<a>--<b>.txt                  the comparison of every pair of reference tools that share an operation
  reports/fixture-disagreements.txt   fixtures whose expected outcome a subject does not meet
  classification.json                 the finding that explains each difference between dkcp and a tool
  signed/<name>/                      manifests signed by dkcp and by the reference CLI
  transcripts/*.txt                   sessions that are neither a validation nor a query (see below)
```

In all of these the absolute path of the repository is written `<root>` and the temporary home `<home>`. Nothing
else is changed in the raw output. No file contains a timestamp.

### A record

Records are JSON arrays sorted by operation, input and case, with object keys in alphabetical order and two-space
indentation. Equal results give equal bytes.

A validation record:

```json
{
  "exit_code": 0,
  "expected": {
    "agrees": false,
    "disagreements": ["valid: expected false, got verdict valid"],
    "file": "conformance/upstream/fixtures/edge-cases/valid-empty-units.expected.json",
    "has_values": false,
    "parse_error": false,
    "parse_error_also_acceptable": false,
    "relationship_count": 0,
    "unit_count": 0,
    "valid": false,
    "verdict_agrees": false,
    "warnings": null,
    "warnings_besides_missing_files": 1
  },
  "input": "conformance/upstream/fixtures/edge-cases/valid-empty-units.yaml",
  "input_sha256": "…",
  "operation": "validate",
  "subject": "kcp-cli",
  "subject_version": "0.34.0",
  "validation": {
    "error_count": 0,
    "errors": [],
    "kcp_version": "0.10",
    "parse_error": false,
    "relationship_count": null,
    "unit_count": 0,
    "verdict": "valid",
    "warning_count": 1,
    "warnings": ["Manifest has no units"]
  }
}
```

| Field | Meaning |
|---|---|
| `input`, `input_sha256` | the manifest, relative to the repository root, and the SHA-256 of its bytes |
| `exit_code` | the tool's exit status; absent for `kcp-mcp`, which is not one process per operation, and for a tool that gave no answer within the time limit |
| `validation.verdict` | `valid` (accepted, with or without warnings), `invalid` (rejected), or `error` (the tool failed without a verdict: an uncaught exception or no answer within the time limit) |
| `validation.parse_error` | the tool rejected the manifest while parsing, before validation |
| `validation.errors`, `warnings` | the tool's own messages, in its order, unedited |
| `validation.unit_count`, `relationship_count` | as the tool printed them; `null` when it printed none. `kcp-cli` never prints the relationship count; the two parsers print neither count for a manifest they reject |
| `validation.kcp_version` | the manifest's `kcp_version` as `kcp-cli` prints it |
| `expected` | only for a conformance fixture: what its `.expected.json` states, and how the subject compares |

`expected.agrees` applies the comparison rules of `conformance/upstream/README.md` as they are written. The
upstream TypeScript runner also has exceptions by file name (`empty-units`, `missing-id`) and for a `cross-impl`
remark in a fixture's note; they are not applied, because the point is to see where a tool and the suite differ.
`expected.verdict_agrees` compares acceptance alone. Three things to know:

- **`values` is never checked.** A command-line tool does not show parsed values. `has_values` says a fixture
  asserts some.
- **Counts are checked only when the tool prints them.**
- **"Warnings expected" does not count warnings about a missing file.** The suite's own runners validate without a
  directory and so never check that a unit's file exists. The command-line tools always check, and no fixture
  ships its files, so every fixture would satisfy the rule. `warnings_besides_missing_files` is the number used.

A query record:

```json
{
  "case": "probe-not-for-soft/demotion",
  "exit_code": 0,
  "input": "testdata/interop/queries/probe-not-for-soft/knowledge.yaml",
  "input_sha256": "…",
  "operation": "query",
  "query": {
    "question_echoed": "ledger",
    "request": { "as_of": "2026-06-15", "question": "ledger" },
    "request_fields_not_accepted": [],
    "results": [
      {
        "caution": "not_for match: 'ledger archive requests'",
        "id": "score-ten",
        "match_reason": ["trigger"],
        "path": "docs/a.md",
        "rank": 1,
        "score": 5
      }
    ]
  },
  "subject": "kcp-cli",
  "subject_version": "0.34.0"
}
```

| Field | Meaning |
|---|---|
| `query.results` | the units the tool returned, in its order: `rank`, `id`, `score`, `match_reason` (in the tool's order), `path`, and `caution` when present. `kcp-mcp` also reports `token_estimate`, `summary_unit`, `matched_alias` and `requires_attestation` |
| `query.message` | what the tool printed in place of results, for example that nothing matched |
| `query.error` | the tool's error code or text when it refused the query or the manifest |
| `query.question_echoed` | the question as `kcp-cli` prints it back |
| `query.request_fields_not_accepted` | fields of the request the tool cannot receive |

`kcp query` prints no JSON. Its text is read with the help of its colour codes, which mark the rank line, the path
line and the caution line unambiguously. A normaliser that meets output it does not understand, or a count in a
header that does not match what it read, stops the run with an error; it never guesses.

### The comparison

`diffs/<a>--<b>.txt` pairs the records of two reference tools by operation, input and case and lists each field that
differs: for a validation the verdict, whether the parse failed, the error and warning counts and, where both
tools print them, the unit and relationship counts; for a query the fields not accepted, the error, whether a
message was printed in place of results, and the ordered results as `id=score[reasons]`, with `!"caution"` after a
result that carries one. Message texts are not compared. An operation one of the two subjects does not have is
left out.

### Transcripts

`transcripts/*.txt` record what a few other commands print: the CLI's usage text, `kcp stats`, `kcp import-okf`,
each tool's `init`, and the MCP handshake of the bridge. They are edited for reading, unlike the raw output:
colour codes are removed, and the temporary directory and every date are written `<tmp>` and `<date>`, because
several of these commands print the day they run on.

## The interoperability report

`docs/interop-report.md` compares dkcp with each reference tool. It is written from the records and
`testdata/interop/classification.json` alone.

**What is compared.** The parts of an answer that can differ for different reasons are compared separately.

- *Validation*: the verdict, the counts of units and relationships, and the conditions that were reported. Each
  implementation words its messages in its own way, so `internal/interop/conditions.go` maps every message of a
  reference tool to the condition it states, under dkcp's diagnostic code. A message that no row matches is an error.
  Infos of dkcp are not compared, because no tool has that severity. A tool that refuses a manifest while reading it
  stops at the first error; then only the verdict is compared, and whether that error is among dkcp's.
- *Values*: the fields in `internal/interop/operations.go`. An empty list counts as not declared. A number is compared
  by its value, not by the number type of a language.
- *Query*: the units in their order and, for the units both return, the scores, the match reasons and the cautions.
- *Signature*: the result, and the result of each signature in the envelope. Reason codes are not compared.
- *Digest*: the digest.
- *Composition*: whether it was refused, the state of each include, and the unit ids in their order. The reason of a
  refusal is not compared, because the reference has no codes: two refusals for different reasons count as the same
  answer.

**Every difference is in one class.**

| Class | Meaning |
|---|---|
| expected | a finding of [`spec-findings.md`](spec-findings.md) explains it; the rule names the finding and says why in one sentence |
| not comparable | the two answers are not answers to one question; the reason is given and no finding is named. Whole answers of this kind are recognised by the code: a request with a field the tool cannot receive, a case about command-line arguments, a manifest that one side refuses to read |
| unclassified | not looked at yet; `just interop` and the tests fail |

A rule in `classification.json` names an operation, the part that differs, and the inputs for each tool:

```json
{
  "operation": "query",
  "field": "units",
  "class": "expected",
  "finding": "Q2",
  "why": "dkcp folds case by Unicode, so a final sigma matches a medial one; the tool changes to lower case.",
  "where": { "kcp-cli": ["probe-case-folding/sigma"], "kcp-mcp": ["probe-case-folding/sigma"] }
}
```

The inputs are written out, never a pattern, so a new difference is not taken for a known one. An input that is named
and does not differ any more is stale and fails too.

**When a difference is unclassified**, find out which side follows the text of the specification. When dkcp is wrong,
correct it. When the text can be read in two ways, or the reference differs from the text, add the finding to the
register with its evidence, then the rule. For the thirty questions a test computes the cause:
`TestQuestionsDifferOnlyByThreeFindings` derives the answer of a tool from the findings Q1, Q6 and Q12.

## The clock

All three validators compare `temporal.valid_until` with the day they run on, and the query tools default `as_of`
to today. The harness cannot set a tool's clock. Instead every query carries a date, and every validation input
has its validity bounds far from the present (before 2026-07 or in 2099). An input with a bound near the day of a
run would make the records change on that day.

## Adding a subject

`internal/interop.Subject` is the whole contract:

```go
type Subject interface {
	Name() string
	Version(ctx context.Context) (string, error)
	Validate(ctx context.Context, manifestPath string) (Validation, Raw, error)
	Query(ctx context.Context, manifestPath string, req Request) (QueryOutcome, Raw, error)
}
```

A subject returns the normalised result and the raw output it was read from; `ErrUnsupported` for an operation
its tool lacks. A subject that also implements `Prober` is asked for the other operations. Add it to the list in
`cmd/interop/main.go` and to `Renormalise` if its records should be derived from raw output again in the tests, extend
the pattern for a missing-file warning in `expected.go`, and add the wording of its messages to `conditions.go`.

## What the tests check

`go test ./internal/interop/...` runs no reference tool. It checks that every committed record file is in
canonical form; that every record follows from the committed raw output through the normaliser; that every
fixture agreement follows from the fixture's expected file; that the records cover exactly the current inputs,
each by the SHA-256 of its bytes; that the committed comparisons and reports are what the records give; and that
nothing the harness wrote contains an absolute path. It also makes the records of dkcp again and compares them, so a
change of an answer cannot pass unseen; checks that the interoperability report is what the records and the
classification give, that no difference is unclassified, no rule is stale and every finding exists; and plants a
difference and a stale rule to show that both are reported.
