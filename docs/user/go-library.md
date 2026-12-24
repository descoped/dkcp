---
title: "Go library"
description: "Read, validate and query a Knowledge Context Protocol (KCP) manifest from a Go program with the dkcp packages."
order: 140
---

# Go library

The Go module `github.com/descoped/dkcp` reads, validates, queries and verifies Knowledge Context Protocol (KCP)
manifests. It needs Go 1.27 or later. There is no release yet, so get the current version of the main branch:

```sh
go get github.com/descoped/dkcp@main
```

## Example

This program reads `knowledge.yaml` in the current directory, validates it, and prints the units that answer a question.
A unit is one entry in the manifest, usually one document.

```go
// Command ask prints the documents of a KCP manifest that answer a question.
package main

import (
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
	// One byte more than the limit, so that Parse rejects a file that is too large.
	data, err := io.ReadAll(io.LimitReader(file, document.DefaultMaxBytes+1))
	if err != nil {
		return err
	}

	// Read the manifest.
	m, found := manifest.Parse(data, document.DefaultLimits())
	if m != nil {
		// Validate it, and compare it with the files in dir.
		found = append(found, validate.Validate(m, validate.Options{Now: now, Root: root})...)
	}
	for _, d := range found {
		fmt.Fprintln(os.Stderr, d)
	}
	if m == nil || diag.HasErrors(found) {
		return fmt.Errorf("the manifest is not valid")
	}

	// Select the units for the question.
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

Run `go mod tidy`, build the program and start it in the project directory:

```console
$ ask "How do I return to the previous version?"
docs-rollback (score 17): docs/rollback.md
docs-api (score 7): docs/api.md
docs-deploy (score 7): docs/deploy.md
load order: [docs-deploy docs-rollback docs-api]
```

`LoadOrder` puts a unit after the units it depends on. [Query](query.md) explains the scores and the filters.

- **Check the length of `terms`.** A query without terms returns every unit that passes the filters.
- **`Root` turns on the file checks.** Without it, `validate.Validate` checks only the manifest.
- **The time is a parameter.** The library never reads the clock, so the same input gives the same result.

## Handle errors

Every diagnostic and every rejected request has a stable code. Compare the code, not the message:

```go
if diag.Has(found, diag.ContentHashMismatch) {
	// A document changed after its hash was written.
}
```

`resp.Error.Code` has the code of a rejected query. [Diagnostic codes](../diagnostics.md) lists the codes.

## Packages

| Package | Purpose |
|---|---|
| `document`, `manifest` | read a manifest, with size limits |
| `validate` | check a manifest against the specification and its files |
| `query` | select units for a question |
| `eval` | run [test questions](evaluation.md) |
| `temporal` | evaluate validity periods and freshness |
| `integrity` | compute and verify content hashes |
| `signature` | [sign](signing.md) a manifest and verify a signature |
| `trust` | read the allowlist, decide the trust tier, and load the content of a unit |
| `governance`, `authority` | evaluate the [permissions](access-control.md) that a manifest declares |
| `compose`, `federation` | combine [several manifests](composition-and-federation.md) |
| `render` | write the [trusted render](trusted-render.md) |
| `scaffold`, `sync`, `drift` | create a manifest, compute its hashes and sizes, and find differences from the files |
| `yamledit` | edit a YAML file and keep its comments and formatting |
| `lint` | find text that is written as an instruction to an agent |
| `diag` | the diagnostic type and the codes |

Read the documentation of a package with `go doc github.com/descoped/dkcp/query`.

## Load documents for an agent

The program above prints paths. It does not verify a signature, include other manifests or check whether an agent may
read a document. [`examples/agentcontext`](../../examples/agentcontext/README.md) does this in one Go file that you can
copy. It returns the documents as untrusted content, because a signature does not make a document safe to follow.

## Limits

- The API can change before the first release.
- Only the `federation` package can make network requests, and only when the program gives it a fetcher.
- The library calls no AI model. The commands of [AI-assisted authoring](ai-authoring.md) use a separate module,
  `github.com/descoped/dkcp/author`.

Not supported: importing the `author` module from another project before the first release.
