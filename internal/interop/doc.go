// Package interop is the interoperability harness of descoped-kcp.
//
// It runs implementations of the Knowledge Context Protocol over a fixed set of inputs and records what each one
// does, in a normalised form that two implementations can be compared in. The reference implementations (the
// TypeScript command-line tool and MCP bridge, the Python parser and the Java parser, at the pinned upstream tag)
// are the first subjects; their records are committed under testdata/interop, so the comparison needs no Node,
// Python or Java once they exist.
//
// The package only observes. It contains no rule of the protocol: a normaliser turns the text a tool printed into
// a record and adds nothing to it. See docs/interop.md for how to build the reference tools and run the harness.
package interop
