// Package author holds everything that calls a model: drafting and reviewing
// the manifest fields that take judgement. It is the only module that may
// import an LLM client, and nothing in a trust path depends on it.
package author
