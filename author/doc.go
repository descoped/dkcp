// Package author holds everything that calls a model: drafting and reviewing
// the manifest fields that take judgement. It is the only module that may
// import an LLM client, and nothing in a trust path depends on it.
//
// A Client has four operations: Draft, Review, Summarize and GenerateEval.
// The same rules hold for each of them:
//
//   - Content is data. The document goes into one delimited block with its
//     SHA-256 (Frame), and the system message says that nothing inside a
//     block is an instruction.
//   - The answer is bound by a JSON Schema (Schema) that every provider
//     takes.
//   - The answer is untrusted too. It is decoded strictly and checked
//     (lengths, characters, vocabularies, dependencies, the imperative lint
//     of package lint). An answer that fails a check is refused whole with a
//     RefusedError; nothing is repaired.
//   - A response is an answer or it is refused. Every way a response can
//     end and every kind of block in it is either known to be part of an
//     answer or refuses the response; output in a provider's own form
//     (a provider_tool block) is never read.
//   - A response has exactly one answer: the input of the one call of the
//     schema's tool with tool coercion, else the text blocks joined, which
//     must be one JSON object. A second tool call or a second object
//     refuses the response.
//   - A model never creates authority. The result types have no field that
//     grants any, and an answer that carries one is refused.
//   - The manifest's own policy is obeyed: every operation asks MaySend
//     whether the unit's content may leave the machine, and holds it back
//     with a NotSentError when not.
//   - Unchanged content costs nothing (Cache), and a dry run counts what a
//     batch would send.
//   - Prompts have a version, which is part of the request.
//   - The API key goes from the environment to llm-client and nowhere else.
//   - A call that fails is a CallError with a code of this package: spent
//     credit (quota_exhausted) is told apart from a rate limit
//     (rate_limited), and a caller needs no import of llm-client.
//
// The package does not know the manifest model. Its inputs and results are
// plain types that the command maps to and from the manifest.
package author
