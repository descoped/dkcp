---
title: "Go library"
description: "Parse, validate and query Knowledge Context Protocol (KCP) manifests in Go with the dkcp packages."
order: 140
---

# Go library

The Go module `github.com/descoped/dkcp` parses, validates, queries and verifies Knowledge Context Protocol (KCP)
manifests. It requires Go 1.27 or later. There is no release yet. Install the current version of the main branch:

```sh
go get github.com/descoped/dkcp@main
```

## Example

This program parses and validates `knowledge.yaml` in the current directory, queries it, and prints the matching
[units](../glossary.md).

```go
// Command ask queries a KCP manifest and prints the matching units.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/validate"
)

func main() {
	if err := run(".", strings.Join(os.Args[1:], " "), time.Now()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(dir, question string, now time.Time) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	file, err := root.Open("knowledge.yaml")
	if err != nil {
		return err
	}
	defer file.Close()
	// Read one byte past the limit, so that Parse rejects an oversized file.
	data, err := io.ReadAll(io.LimitReader(file, document.DefaultMaxBytes+1))
	if err != nil {
		return err
	}

	m, found := manifest.Parse(data, document.DefaultLimits())
	if m != nil {
		// Root enables the file system checks.
		found = append(found, validate.Validate(m, validate.Options{Now: now, Root: root})...)
	}
	for _, d := range found {
		fmt.Fprintln(os.Stderr, d)
	}
	if m == nil || diag.HasErrors(found) {
		return errors.New("invalid manifest")
	}

	terms, refused := query.SplitQuestion(question)
	if refused != nil {
		return refused
	}
	budget := int64(1000)
	resp := query.Run(m, query.Request{
		Terms:          terms,
		Scorer:         query.ScorerGuarded,
		Audience:       "agent",
		MaxTokenBudget: &budget,
		Now:            now,
	})
	if err := resp.Err(); err != nil {
		return err
	}
	for _, r := range resp.Results {
		fmt.Printf("%s (score %d): %s\n", r.UnitID, r.Score, r.Path)
	}
	fmt.Println("load order:", resp.LoadOrder)
	return nil
}
```

Run `go mod tidy`, build the program and run it in the project directory:

```console
$ ask "How do I return to the previous version?"
docs-rollback (score 17): docs/rollback.md
docs-api (score 7): docs/api.md
docs-deploy (score 7): docs/deploy.md
load order: [docs-deploy docs-rollback docs-api]
```

[Query](query.md) describes the scores and the filters.

- `LoadOrder` lists each unit after its dependencies.
- A request without `Terms` returns every unit that passes the filters. Check `len(terms)` before the query.
- Without `Root`, `validate.Validate` does not access the file system and checks only the manifest.
- The library never reads the system clock. `Now` is a parameter, so results are deterministic.

## Error handling

Every diagnostic and every rejected request has a stable code. Messages can change, so compare codes:

```go
if diag.Has(found, diag.ContentHashMismatch) {
	// The document changed after its content hash was computed.
}
```

`resp.Error.Code` is the code of a rejected query. [Diagnostic codes](../diagnostics.md) lists all codes.

## Packages

| Package | Purpose |
|---|---|
| `document`, `manifest` | parse a manifest, with size limits |
| `validate` | validate a manifest against the specification and the file system |
| `query` | rank and select units |
| `eval` | run [retrieval evaluation](evaluation.md) cases |
| `temporal` | evaluate validity periods and freshness |
| `integrity` | compute and verify content hashes |
| `signature` | [sign](signing.md) a manifest and verify signatures |
| `trust` | parse the allowlist, compute the trust tier and load unit content |
| `governance`, `authority` | evaluate the [permissions](access-control.md) declared in a manifest |
| `compose`, `federation` | resolve [included and federated manifests](composition-and-federation.md) |
| `render` | generate the [trusted render](trusted-render.md) |
| `scaffold`, `sync`, `drift` | generate a manifest, update its generated fields and detect [drift](ci.md) |
| `yamledit` | edit YAML and preserve comments and formatting |
| `lint` | detect text written as instructions to an agent |
| `diag` | diagnostic type and codes |

Package documentation: `go doc github.com/descoped/dkcp/query`.

## Loading documents

The example prints paths only. It does not verify signatures, resolve included manifests or apply the
[access rules](access-control.md) of a unit. [`examples/agentcontext`](../../examples/agentcontext/README.md) implements
these steps in one Go file that you can copy. It returns document content as untrusted data: a signature does not make
content safe to follow as instructions.

## Limitations

- The API can change before the first release.
- Only the `federation` package can send network requests, and only if the program passes it a `Fetcher`.
- The library calls no LLM. [LLM-assisted authoring](ai-authoring.md) is in a separate module,
  `github.com/descoped/dkcp/author`.
- Not supported: importing the `author` module from another project before the first release.
