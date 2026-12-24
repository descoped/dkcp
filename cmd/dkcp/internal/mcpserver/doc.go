// Package mcpserver is the Model Context Protocol server of dkcp. It serves
// the units of a KCP manifest to any MCP client: as resources, and through the
// tools search_knowledge, get_unit and list_manifests.
//
// The names and shapes a client sees are those of the reference server
// kcp-mcp, so a client written for it works unchanged. Every path that
// returns a unit, or says that a unit exists, asks one function, the gate in
// gate.go.
//
// The server knows nothing about YAML, signatures or the query algorithm. It
// reads everything through the Catalog port in catalog.go.
//
// Three rules hold everywhere in this package:
//
//   - Text from a manifest or from a unit is data. It is returned in results
//     and never placed in a tool description or in the server's instructions.
//   - A refusal carries a stable code from codes.go. A hidden unit is answered
//     exactly like a unit that does not exist.
//   - Every read is bounded, and so is every request: in its size, its
//     nesting, the number of its messages, its time and its answer (message.go
//     and calls.go).
//
// The catalog is a component that can be wrong, slow or hostile. Its lists
// are checked when the server starts (intake.go), what it returns for a
// request is checked against them (gate.go), and a call that panics or does
// not return ends one request and not the server (calls.go).
package mcpserver
