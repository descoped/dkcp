// Package interop is the interoperability harness of dkcp.
//
// It runs implementations of the Knowledge Context Protocol over a fixed set of inputs and records what each one
// does, in a normalised form that two implementations can be compared in. The subjects are dkcp, through its
// packages, and the reference implementations: the TypeScript command-line tool and MCP bridge, the Python parser
// and the Java parser, at the pinned upstream tag. The records are committed under testdata/interop, so the
// comparison needs no Node, Python or Java once they exist.
//
// The package only observes. It contains no rule of the protocol: a normaliser turns the text a tool printed into
// a record and adds nothing to it, and a probe (probes/) calls a function of a reference package and prints what it
// returned. Classify compares dkcp with the reference and gives each difference the finding that explains it, from
// testdata/interop/classification.json; InteropReport writes docs/interop-report.md.
//
// See docs/interop.md for how to build the reference tools and run the harness.
package interop
