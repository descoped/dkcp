---
title: "Interoperability tests"
description: "Test harness that compares dkcp with the KCP reference implementations and classifies each difference."
order: 60
---

# Interoperability tests

The harness runs dkcp and the KCP reference implementations at upstream tag `v0.34.0` over a fixed set of inputs and
records each result. The [interoperability report](interop-report.md) lists every difference between dkcp and a
reference tool with the finding that explains it.

The records are committed. Reading, comparing and testing them requires only Go. Running the reference tools requires
Node; the two parsers also require Python and Java.

## Subjects

| Subject | Tool | Operations | Invocation |
|---|---|---|---|
| `dkcp` | this repository | all | direct package calls, no build |
| `kcp-cli` | TypeScript command-line tool, npm package `@cantara.no/kcp`, binary `kcp` | validate, query; values, signature, digest, composition through a probe | `node .interop/ref/cli/dist/cli.js validate <manifest>` and `... query <question> --file <manifest> --as-of <date>` |
| `kcp-mcp` | TypeScript MCP bridge, npm package `kcp-mcp` | query | one stdio server per query; the query is a `search_knowledge` tool call |
| `kcp-python` | Python parser, package `kcp` | validate; values through a probe | `.interop/py/bin/python -m kcp validate <manifest>` |
| `kcp-java` | Java parser, `no.cantara.kcp:kcp-parser` | validate; values through a probe | `java -cp <parser jar>:<snakeyaml jar> no.cantara.kcp.KcpCli validate <manifest>` |

The Python and Java bridges are not built. They require the MCP SDKs of their languages and contain no validator or
parser of their own. Statements about them in this repository are based on their source code and marked accordingly.

**Probes.** The command-line tools do not print parsed values, and no command prints a single digest. For these
operations a probe, a short program in `internal/interop/probes/` in the language of the tool, imports the built
package, calls the function and prints the return value as JSON. A probe implements no KCP rule. Its output is the
record, so no separate raw output is stored.

**dkcp.** The `subject_version` of its records is `source`: the records contain the results of the packages in the
working tree, and a test regenerates them. Validation runs with file checks (`dkcp validate --check-files`), because
the reference tools always check the unit files. Queries use the scorer `baseline`, which implements the scoring in the
specification. The evaluation time is fixed at 2026-12-01T12:00:00Z.

**Environment.** Every tool runs in the repository root with `TZ=UTC`, a UTF-8 locale and an empty temporary directory
as `HOME`. The empty `HOME` keeps the records independent of `~/.kcp/trusted-keys.yaml` and `~/.kcp/usage.db`, which
the tools read.

## Setup

```sh
just interop-setup
```

The script exports `cli`, `shared`, `parsers` and `bridge/typescript` from the upstream checkout at the tag with
`git archive` to `.interop/ref` and builds them there. It writes nothing to the upstream checkout. It runs on macOS and
Linux only: it is a Bash script and uses the POSIX layout of a virtual environment (`.interop/py/bin/python`).

- **Upstream checkout.** `KCP_UPSTREAM` sets the path. Default: `~/Code/cantara/knowledge-context-protocol`. The script
  exits if tag `v0.34.0` is not commit `b5d39abdcf7719c9145634c085b9ed5f3dfba514`.
- **TypeScript.** `npm ci --ignore-scripts` and `npm run build` in `cli` and in `bridge/typescript`, each with its lock
  file. Package install scripts do not run. The only relevant one is the native build of `better-sqlite3`, which only
  `kcp stats` loads, and only if a usage database exists.
- **Python.** A virtual environment in `.interop/py` with `pyyaml==6.0.5` and the exported parser. The harness pins
  PyYAML; upstream requires `pyyaml>=6.0`. `INTEROP_SKIP_PYTHON=1` skips this step.
- **Java.** `mvn package` with an empty settings file and a local repository in `.interop/m2`. All artifacts come from
  Maven Central; user repositories and credentials are not used. `INTEROP_SKIP_JAVA=1` skips this step.

The script downloads packages only from the public npm registry, PyPI and Maven Central. It writes
`.interop/build.json` with the built subjects, the versions of PyYAML and SnakeYAML, and the installed versions of Node,
npm, Python, Java and Maven. A full setup takes about ten seconds with warm package caches.

## Execution

```sh
just interop                           # all built subjects
just interop -subjects kcp-cli,kcp-mcp # selected subjects
```

A run replaces the records and raw output of each selected subject and regenerates the transcripts, the comparisons and
the interoperability report. A subject that is not built is skipped, and its committed records are unchanged.
`-subjects dkcp` selects only dkcp; it also requires `.interop/build.json` from the setup.

The run fails if:

- a difference between dkcp and the reference is unclassified, or a classified difference no longer occurs
- the built `dkcp` command returns a different result than the packages (`interop smoke`: three validations, a query, a
  hash and a signature)
- `testdata/interop` or `docs/interop-report.md` differs from the committed version

On an unchanged tree the run prints `interop: the committed records and the report are reproduced`. After you add an
input, the run fails and lists the changed files. Review and commit them.

| Option | Description | Default |
|---|---|---|
| `-subjects` | comma-separated subjects | all built subjects |
| `-timeout` | time limit for one tool run and for one session with the bridge | 60 s |
| `-record-host` | write the platform and toolchain of this host to `host.json` | off |

A tool timeout does not fail the run. The record contains `no result within 1m0s`, as a validation with the verdict
`error` or as the `error` of a query.

`INTEROP_DIR` sets the build directory relative to the repository root. Default: `.interop`. The committed records use
the default, because the path of a generated input is part of its record.

Other commands:

```sh
go run ./internal/interop/cmd/interop compare kcp-cli kcp-python   # differences between two subjects, from the records
go run ./internal/interop/cmd/interop reports                      # regenerate all reports from the records
go run ./internal/interop/cmd/interop smoke bin/dkcp               # compare the built command with the records
go test ./internal/interop/...                                     # requires no reference tool
```

### Execution on other hosts

The run compares the records and `reference.json`, which identifies the reference versions and does not depend on the
host. It does not compare the host. The committed records were created on macOS arm64 (`darwin/arm64`) with Node
26.15.0, npm 11.21.3, Python 3.13.17, Java 27.0.1.1 and Maven 3.10.3, as recorded in `testdata/interop/host.json`.

On another host the run leaves `host.json` unchanged and prints the differences:

```
interop: this machine is not the one the committed records were made on:
  node      24.1.0 here, 26.15.0 for the committed records
  If the records differ, that may be why. Pass -record-host when you commit records made here.
```

Identical records are expected on other hosts but not guaranteed, because some output comes from the runtime. Node
versions can differ in JavaScript error messages and date formats, and JDKs in the `ClassCastException` messages of
several Java records. If the run fails on another host, compare the runtime versions first. Before you commit records
from another host, run `just interop -record-host` to update `host.json`.

## Inputs

**Validation** (145 manifests):

| Source | Contents | Count |
|---|---|--:|
| `conformance/upstream/fixtures/**/*.yaml` | all fixtures with an `.expected.json` | 67 |
| `testdata/corpus/upstream/**/knowledge.yaml` | manifest and examples of the upstream repository | 26 |
| `testdata/interop/validation/*.yaml` | harness inputs, one test point each; the comment at the top of the file names the finding | 25 |
| `testdata/interop/queries/*/knowledge.yaml` | manifests of the query cases | 26 |
| `.interop/gen/*.yaml` | inputs too large to commit, generated by `internal/interop/generated.go` on every run: a manifest with 10,001 units, 1.5 MiB | 1 |

**Query** (88 cases):

| Source | Contents |
|---|---|
| `testdata/interop/queries/spec-15-10-*/` | reconstructions of the three worked examples in SPEC §15.10.1 to §15.10.3; the comment in each `knowledge.yaml` separates specification text from added content |
| `testdata/interop/queries/probe-*/` | one small manifest per test point of the reference behaviour |
| `testdata/interop/questions.json` | 30 natural-language questions over five corpus manifests, as cases `corpus/q01` to `corpus/q30` |

A query directory contains `knowledge.yaml` and `requests.json`:

```json
{
  "description": "manifest content and expected behaviour according to the specification",
  "source": "SPEC.md:4129-4133",
  "cases": [
    {
      "name": "one-term",
      "description": "purpose of the request",
      "findings": ["Q1", "X7"],
      "request": { "question": "deploy", "as_of": "2026-06-15" }
    }
  ]
}
```

The case name is `<directory>/<name>`. `request` uses the fields of SPEC §15.2: `question` (the terms as one string;
each tool tokenises it), `as_of`, `include_all_temporal`, `audience`, `scope`, `sensitivity_max`, `exclude_deprecated`,
`max_token_budget`, `include_summaries`, `has_capabilities`, `exclude_stale`, `federation_scope`. `raw_cli_args` are
appended unchanged to the command line of a command-line subject. Every request must set `as_of` or
`include_all_temporal`. Without a date the tools use the current date, and the record would depend on the day of the
run.

A subject passes the supported fields to its tool and lists the others in `request_fields_not_accepted`. `kcp-cli`
supports `question`, `as_of` and `include_all_temporal`. `kcp-mcp` sends every field as a tool argument and lists the
fields that the input schema of the tool (from `tools/list`) does not declare.

**Other operations**, for dkcp and every tool with a corresponding function:

| Operation | Inputs | Count |
|---|---|--:|
| `values` | all validation inputs except the generated one | 144 |
| `signature` | upstream EdDSA and hybrid vectors, upstream envelope parsing vectors, the serving cases of `conformance/upstream/fixtures`, the signature of the upstream manifest, and `testdata/interop/signed/`: five small manifests signed once with `dkcp sign` and `kcp sign`, whose private keys were not kept | 88 |
| `digest` | the vectors in `conformance/proposed/vectors/content-hash` with an expected digest and no symbolic link | 33 |
| `composition` | the cases of `conformance/proposed/composition`, except 28 excluded cases; `NotAskedCompositions` and the report list the reason for each | 46 |

## Output

```
testdata/interop/
  reference.json                      reference versions: upstream tag and commit, version of each subject,
                                      versions of PyYAML and SnakeYAML
  host.json                           host of the committed records: platform, Node, npm, Python, Java, Maven
  records/<subject>/validate.json     one record per manifest
  records/<subject>/query.json        one record per query case
  records/<subject>/values.json, signature.json, digest.json, composition.json   the other operations
  raw/<subject>/validate.json         raw output of each validation: exit code, stdout, stderr
  raw/<subject>/query/<case>.stdout   raw stdout of a query, byte for byte (.stderr if not empty)
  raw/<subject>/query/<case>.timeout  replaces the other files after a timeout: the time limit
  raw/kcp-mcp/query/<case>.response.json   the JSON-RPC response line, and <case>.text, the text in it
  diffs/<a>--<b>.txt                  comparison of each pair of reference tools with a common operation
  reports/fixture-disagreements.txt   fixtures with a different result than expected, per subject
  classification.json                 class and finding of each difference between dkcp and a tool
  signed/<name>/                      manifests signed by dkcp and by the reference CLI
  transcripts/*.txt                   sessions of other commands, see Transcripts
```

In all files the absolute path of the repository is replaced with `<root>` and the temporary home directory with
`<home>`. The raw output is otherwise unchanged. No file contains a timestamp.

## Record format

Records are JSON arrays sorted by operation, input and case, with alphabetical object keys and two-space indentation.
Equal results produce equal bytes.

### Validation records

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

| Field | Description |
|---|---|
| `input`, `input_sha256` | manifest path relative to the repository root, and the SHA-256 of its bytes |
| `exit_code` | exit code of the tool; absent for `kcp-mcp`, which does not run one process per operation, and after a timeout |
| `validation.verdict` | `valid` (accepted, with or without warnings), `invalid` (rejected) or `error` (no verdict: uncaught exception or timeout) |
| `validation.parse_error` | the tool rejected the manifest during parsing, before validation |
| `validation.errors`, `warnings` | unedited messages of the tool, in original order |
| `validation.unit_count`, `relationship_count` | counts printed by the tool, `null` if not printed. `kcp-cli` never prints the relationship count; the two parsers print neither count for a rejected manifest |
| `validation.kcp_version` | `kcp_version` of the manifest as printed by `kcp-cli` |
| `expected` | conformance fixtures only: the contents of `.expected.json` and the comparison with the subject |

`expected.agrees` applies the comparison rules of `conformance/upstream/README.md`. `expected.verdict_agrees` compares
only acceptance. The upstream TypeScript runner has exceptions by file name (`empty-units`, `missing-id`) and for a
`cross-impl` remark in the note of a fixture. The harness does not apply them, so that every difference between a tool
and the suite is visible.

- **Values are not checked**, because the command-line tools do not print parsed values. `has_values` marks fixtures
  that assert values.
- **Counts are checked only if the tool prints them.**
- **Missing-file warnings do not satisfy an expected warning.** The runners of the suite validate without a directory
  and do not check unit files. The command-line tools always check them, and no fixture includes its files, so every
  fixture would satisfy the rule. The harness uses `warnings_besides_missing_files`.

### Query records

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

| Field | Description |
|---|---|
| `query.results` | returned units in the order of the tool: `rank`, `id`, `score`, `match_reason` (in the order of the tool), `path`, and `caution` if present. `kcp-mcp` also returns `token_estimate`, `summary_unit`, `matched_alias` and `requires_attestation` |
| `query.message` | message printed instead of results, for example for no match |
| `query.error` | error code or text of a rejected query or manifest |
| `query.question_echoed` | question as printed by `kcp-cli` |
| `query.request_fields_not_accepted` | request fields that the tool does not support |

`kcp query` has no JSON output. The normaliser parses its text by the colour codes, which identify the rank, path and
caution lines unambiguously. The run stops with an error on unknown output, or if a count in a header does not match the
parsed results.

## Result comparison

### Reference tools

`diffs/<a>--<b>.txt` pairs the records of two reference tools by operation, input and case and lists each different
field. Operations that only one of the two subjects supports are excluded. Message texts are not compared.

- **Validation**: verdict, parse failure, error and warning counts, and the unit and relationship counts if both tools
  print them.
- **Query**: unsupported fields, error, presence of a message instead of results, and the ordered results as
  `id=score[reasons]`, followed by `!"caution"` for a result with a caution.

### dkcp and the reference tools

`docs/interop-report.md` compares dkcp with each reference tool. The parts of a result are compared separately, because
they can differ for different reasons.

| Operation | Compared | Rules |
|---|---|---|
| Validation | verdict, unit and relationship counts, reported conditions | `internal/interop/conditions.go` maps every message of a reference tool to a dkcp diagnostic code; an unmapped message is an error. Diagnostics of dkcp with severity info are excluded, because no tool has that severity. A tool that rejects a manifest during parsing stops at the first error. For such a manifest only the verdict is compared, and whether both sides report the same error |
| Values | the fields in `internal/interop/operations.go` | an empty list equals an undeclared field; numbers are compared by value, not by the number type of a language |
| Query | ordered units; scores, match reasons and cautions of the units that both return | |
| Signature | the result, and the result of each signature in the envelope | reason codes are not compared |
| Digest | the digest | |
| Composition | refusal, state of each include, ordered unit IDs | refusal reasons are not compared, because the reference has no codes: two refusals for different reasons are equal |

### Classification

Every difference has one class.

| Class | Definition |
|---|---|
| expected | explained by a finding in [KCP specification findings](spec-findings.md); the rule names the finding and states the reason in one sentence |
| not comparable | the two results do not answer the same request; the rule states a reason and names no finding. The harness detects three cases itself: a request with a field that the tool does not support, a case that tests command-line arguments, and a manifest that one side rejects during parsing |
| unclassified | not yet analysed; `just interop` and the tests fail |

A rule in `classification.json` names an operation, the different field, and the inputs for each tool:

```json
{
  "operation": "query",
  "field": "units",
  "class": "expected",
  "finding": "Q2",
  "why": "dkcp applies Unicode case folding, so a final sigma matches a medial sigma; the tool converts to lower case.",
  "where": { "kcp-cli": ["probe-case-folding/sigma"], "kcp-mcp": ["probe-case-folding/sigma"] }
}
```

Rules list inputs explicitly. Patterns are not supported, so a new difference never matches an existing rule. A rule
with an input that no longer differs is stale and also fails the run.

To classify a difference, determine which side follows the text of the specification:

1. If dkcp is wrong, fix dkcp.
2. If the text is ambiguous, or the reference differs from the text, add a finding with evidence to the register, then
   add the rule.

For the 30 questions, `TestQuestionsDifferOnlyByThreeFindings` computes the cause: it derives the result of a tool from
the findings Q1, Q6 and Q12.

## Transcripts

`transcripts/*.txt` contain the output of other commands: the usage text of the CLI, `kcp stats`, `kcp import-okf`, the
`init` command of each tool, and the MCP handshake of the bridge. Unlike the raw output they are edited: colour codes
are removed, and the temporary directory and all dates are replaced with `<tmp>` and `<date>`, because several of these
commands print the current date.

## Report generation

`docs/interop-report.md` is generated from the records, `reference.json` and `classification.json` in
`testdata/interop`, and `docs/spec-findings.md` for the finding IDs. `interop reports` regenerates it without running a
reference tool. The text of the page is in `internal/interop/report.go`, the reasons for excluded inputs are in
`classify.go` and `operations.go`, and the explanation of each difference is the `why` field of its rule.

## Clock handling

All three validators compare `temporal.valid_until` with the current date, and the query tools default `as_of` to the
current date. The harness cannot set the clock of a tool. Every query therefore sets a date or `include_all_temporal`,
and the validity bounds of every validation input are before 2026-07 or in 2099. A bound near the date of a run would
change the records on that date.

## Adding a subject

A subject implements `internal/interop.Subject`:

```go
type Subject interface {
	Name() string
	Version(ctx context.Context) (string, error)
	Validate(ctx context.Context, manifestPath string) (Validation, Raw, error)
	Query(ctx context.Context, manifestPath string, req Request) (QueryOutcome, Raw, error)
}
```

A subject returns the normalised result and the raw output that it was parsed from, or `ErrUnsupported` for an
operation that its tool lacks. A subject that also implements `Prober` runs the other operations.

1. Add the subject to the list in `cmd/interop/main.go`.
2. Add it to `Renormalise` if the tests must derive its records from the raw output.
3. Extend the pattern for missing-file warnings in `expected.go`.
4. Add its message texts to `conditions.go`.

## Tests

`go test ./internal/interop/...` runs no reference tool. The tests check that:

- every committed record file is in canonical form
- every record follows from the committed raw output through the normaliser
- every fixture comparison follows from the `.expected.json` of the fixture
- the records cover exactly the current inputs, each identified by the SHA-256 of its bytes
- the committed comparisons and reports match the records
- no generated file contains an absolute path
- regenerated dkcp records match the committed records
- the interoperability report matches the records and the classification
- no difference is unclassified, no rule is stale and every named finding exists
- an injected difference and an injected stale rule are both reported
