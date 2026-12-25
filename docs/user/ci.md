---
title: "Drift detection and CI"
description: "Detect drift between a Knowledge Context Protocol (KCP) manifest and its files with dkcp check."
order: 50
---

# Drift detection and CI

`dkcp check` compares a Knowledge Context Protocol (KCP) manifest with the file system and exits with code 1 on drift.
`dkcp sync` recomputes the content hashes, file sizes and token estimates.

```console
$ dkcp check
knowledge.yaml: error computed_field_stale: the field is "139", but the value computed from the files is 147 (hints.total_token_estimate)
...
knowledge.yaml: drift (4 errors, 0 warnings, 0 infos)
```

## Update the manifest

After a change to a document:

1. Update the generated fields. Without `--write`, `dkcp sync` only prints the changes.

   ```sh
   dkcp sync --write
   ```

2. Review each [unit](../glossary.md) that has the marker `x-dkcp-review: changed`. Update `intent` if it no longer
   matches the document.
3. Remove the review marker:

   ```console
   $ dkcp accept docs-rollback
   knowledge.yaml: unit docs-rollback (docs/rollback.md, changed): How do I return to the previous version after a bad deployment?
   knowledge.yaml: 1 unit accepted
   ```

4. If the manifest is signed, [sign it again](signing.md).

## Detected drift

| Condition | Severity |
|---|---|
| content hash, file size or token estimate missing or different from the file | error |
| unit with a missing file | error |
| document without a unit | error |
| unit that is stale by its `freshness_policy` | error |
| reference to a unit that does not exist, in a manifest without composition | error |
| declared signature file missing, or signature that does not match the manifest | error |
| validation error | error |
| included manifest missing, or different from its `manifest_hash` | error |
| unreviewed unit | warning |
| entry in `overrides` or `excludes` that matches no included unit | warning |

| Exit code | Meaning |
|---|---|
| 0 | no drift; warnings are possible |
| 1 | drift or an invalid manifest; with `--strict`, also any warning |
| 2 | the check failed to run, or a file or signature could not be compared |

With [`x-dkcp-computed: omit`](manifest.md#omit-the-computed-fields), a missing computed field is not drift.

`dkcp check` reads the patterns of `dkcp init` from [`x-dkcp-scan`](manifest.md#scan-patterns). `--include` and
`--exclude` replace them.

`dkcp check` does not compare the documents of an [included manifest](composition-and-federation.md). Run it separately
on that manifest.

## GitHub Actions

The workflow downloads a release and verifies its checksum. `SHA256SUMS` in each
[release](https://github.com/descoped/dkcp/releases) contains the checksums.

```yaml
name: knowledge
on: [push, pull_request]
permissions:
  contents: read
jobs:
  check:
    runs-on: ubuntu-latest
    env:
      DKCP_VERSION: 0.1.0
      DKCP_SHA256: 04bfec4d55ae1f922f757bf9818ab4d655a7e57ba7839c4b57047463adcea280
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1  # v7.0.1
      - name: Install dkcp
        working-directory: ${{ runner.temp }}
        run: |
          file=dkcp_${DKCP_VERSION}_linux_amd64.tar.gz
          curl -fsSLO "https://github.com/descoped/dkcp/releases/download/v$DKCP_VERSION/$file"
          echo "$DKCP_SHA256  $file" | sha256sum --check
          tar -xzf "$file" dkcp
      - run: $RUNNER_TEMP/dkcp check --strict
```

`dkcp check` does not scan directories whose name starts with a dot.

## Line endings

Content hashes and signatures cover exact bytes. Line ending conversion by Git on Windows changes the hashes. Disable it
in `.gitattributes`, and set `-text` or `eol=lf` for the documents:

```text
knowledge.yaml -text
*.sig -text
```

## Retrieval evaluation in CI

`dkcp eval` exits with code 1 if the results miss a threshold, such as `--min-hit-at-1`. See
[Retrieval evaluation](evaluation.md).
