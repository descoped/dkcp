// Package dkcp is an independent Go implementation of the Knowledge Context
// Protocol (KCP), the knowledge.yaml manifest format specified at
// https://github.com/Cantara/knowledge-context-protocol.
//
// This module holds everything deterministic: reading a manifest, validating
// it, selecting units for a question, hashing content and verifying
// signatures. It never calls a model; AI authoring lives in the author module.
package dkcp
