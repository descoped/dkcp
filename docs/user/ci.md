---
title: "CI"
description: "Update hashes with dkcp sync, and fail a build with dkcp check when a KCP manifest does not match its files."
order: 50
---

# CI

`dkcp check` fails a build when a Knowledge Context Protocol (KCP) manifest is out of date. `dkcp sync` updates it.

```console
$ dkcp check
knowledge.yaml: error computed_field_stale: the field is "139", and the files give 147 (hints.total_token_estimate)
...
knowledge.yaml: drift (4 errors, 0 warnings, 0 infos)
```

## After you change a document

1. Update the hashes, the sizes and the token estimates:

   ```sh
   dkcp sync --write
   ```

2. Read the units that `sync` marked with `x-dkcp-review: changed`, and correct their `intent` if the document now
   answers another question.
3. Accept them:

   ```console
   $ dkcp accept docs-rollback
   knowledge.yaml: unit docs-rollback (docs/rollback.md, changed): What does Roll back a deployment cover?
   knowledge.yaml: 1 unit accepted
   ```

4. If the manifest is signed, [sign it again](signing.md).

Without `--write`, `dkcp sync` only prints the changes.

## What `dkcp check` finds

- a hash, size or token estimate that does not match the file
- a unit whose file is missing
- a document that no unit covers
- a unit that is stale according to its `freshness_policy`
- a signature that does not match the manifest
- a validation error

A unit that nobody has reviewed is a warning. With `--strict`, warnings fail the build too.

| Exit code | Meaning |
|---|---|
| 0 | the manifest is up to date |
| 1 | the manifest is out of date or invalid; with `--strict`, there was a warning |
| 2 | the check could not run, or a file could not be compared |

If you used `--include` or `--exclude` with `dkcp init`, use the same patterns with `dkcp check`.

With [composition](composition-and-federation.md), `dkcp check` also fails when an included manifest is missing or does
not match its `manifest_hash`. An override that names no included unit is a warning. The command does not compare the
documents of the included manifest. Run `dkcp check` on that manifest too.

## GitHub Actions

There are no packages yet, so the job builds dkcp first. Replace `<commit>` with a commit of dkcp, so that a change in
dkcp does not affect your builds.

```yaml
name: knowledge
on: [push, pull_request]
permissions:
  contents: read
jobs:
  check:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1  # v7.0.1
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1  # v7.0.1
        with:
          repository: descoped/dkcp
          ref: <commit>
          path: .dkcp
      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5  # v7.1.0
        with:
          go-version-file: .dkcp/cmd/dkcp/go.mod
          cache-dependency-path: .dkcp/cmd/dkcp/go.sum
      - run: go build -o "$RUNNER_TEMP/dkcp" .
        working-directory: .dkcp/cmd/dkcp
      - run: $RUNNER_TEMP/dkcp check --strict
```

`dkcp check` ignores directories whose name starts with a dot, so it does not read `.dkcp`.

## Line endings

Hashes and signatures cover exact bytes. Git can change line endings on Windows, and the hashes then differ. Add this to
`.gitattributes`, and set `-text` or `eol=lf` for the documents too:

```text
knowledge.yaml -text
*.sig -text
```

## Test retrieval too

`dkcp eval` can fail a build when questions no longer return the right document. See
[Retrieval evaluation](evaluation.md).
