// Package render writes the trusted render of a manifest: the deterministic, model-free artifact an agent reads in
// place of the manifest itself (SPEC.md §16, RFC-0018).
//
// Every string of a manifest is untrusted data. The render carries only the fields of the render schema, and a value
// only when it has the form its field allows, is within its length limit, holds no control, bidirectional or
// invisible character, and passes the imperative lint. What does not pass is withheld and recorded.
//
// # What decides
//
// The trust tier is an input, made by package trust. A manifest whose tier is failed gives no output at all. In a
// trusted manifest a unit has load_eligible true when no rule speaks against it. In every other case the unit is a
// pointer: it is still in the output, with load_eligible false, and sanitization.pointers counts the pointers by
// reason. The specification renders such units as pointers and does not remove them (SPEC.md §16.3, §3.11, C11, C17).
// A unit is left out as a whole only when it repeats the id of an earlier unit, or is above the sensitivity ceiling
// the consumer set.
//
// What the author of a unit says against loading it is judged by manifest.LoadLimits, as in the MCP server: a unit that
// no agent may read, that a person has to approve first or that has a processing restriction is a pointer.
//
// A manifest that a validator would refuse can still be rendered: the render carries only values that hold on their
// own, and a unit whose limits cannot be read is a pointer. The specification does not make validity a condition.
//
// # Determinism
//
// The package reads no clock and opens no connection. The instant that validity windows are judged at is an option
// and is recorded in the output; without one, a unit whose window would have to be judged is a pointer. The output
// is a function of the manifest bytes, the decision, the options, the unit files whose hashes are declared, the
// composition and [Renderer] (C1).
//
// # Composition
//
// A manifest with a composition block is rendered only from its resolved composition (C15). The tier is that of the
// composing file. An included unit can be load eligible only in a trusted manifest and only when every include it
// came through is pinned by a verified hash or signer (C17). A grant for a skill or a playbook counts only in the
// composing file.
//
// The findings behind these choices are in section 22 of docs/spec-findings.md.
package render
