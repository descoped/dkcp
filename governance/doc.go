// Package governance evaluates what a KCP manifest declares an agent may do:
// the authority scale and the effective authority level of SPEC §3.13 and
// §4.23, the permission cap of §4.17, action_scope matching and prohibitions
// of §4.3a and §4.3b, the step graph of a playbook and the state of a run
// (§4.3b), the eligibility grant of §4.3c and the static part of escalation
// in §3.14.
//
// Everything here is a pure function of its arguments. The package reads no
// file, no clock and no network, keeps no state and enacts nothing: it
// reports a level, a verdict or a diagnostic, and a runtime decides what to
// do with it. It depends on the standard library only; the inputs are plain
// structs that a caller fills from its own model of the manifest.
//
// Every refusal carries a [Code]. Codes are stable; messages are not part of
// the API.
//
// The package fails closed. An unknown, invalid or unresolvable value in a
// field that grants or limits is read as the most restrictive value, never
// as absent. Where SPEC.md says otherwise or says nothing, the choice and its
// evidence are in docs/findings-inbox/governance.md.
//
// A path is matched as text. The package accepts one spelling of a path and
// refuses the others (see [DecideStep]), but it cannot see a file system.
// The caller passes the path of the file that is really opened, relative to
// the manifest's directory, after links are resolved. On a file system that
// folds case, compares by Unicode normal form or has other equivalent names,
// the caller folds the path and every paths entry by that file system's rule
// before the call, or refuses the attempt.
//
// Every input is bounded by the Max constants. Input over a limit is refused
// with a code, never truncated.
package governance

// Limits on input. A value over a limit is refused with a code.
const (
	// MaxScaleLevels is the largest authority_level_scale that is read.
	MaxScaleLevels = 32
	// MaxSources is the largest number of sources in one grant_ceiling
	// block, and the largest number of subjects and inline levels in one
	// request.
	MaxSources = 256
	// MaxRefDepth is the longest chain of unit_ref, task_type_ref and
	// agent_ref references that is followed from one source.
	MaxRefDepth = 8
	// MaxPatterns is the largest number of entries in one list of an
	// action_scope.
	MaxPatterns = 128
	// MaxPatternLength is the longest action_scope entry, in bytes.
	MaxPatternLength = 256
	// MaxTokenLength is the longest attempted tool, path or capability, in
	// bytes.
	MaxTokenLength = 4096
	// MaxSteps is the largest number of steps in one playbook. The depth of
	// a depends_on chain is bounded by it; the graph functions keep their
	// own stacks, so no separate depth limit is needed.
	MaxSteps = 512
	// MaxStepDependencies is the largest number of entries in one
	// depends_on.
	MaxStepDependencies = 64
	// MaxStepIDLength is the longest step id, in bytes.
	MaxStepIDLength = 256
	// MaxStepTriggers is the largest number of escalation triggers on one
	// step.
	MaxStepTriggers = 16
	// MaxAttempts is the largest number of attempts adjudicated in one
	// decision about a step.
	MaxAttempts = 256
	// MaxPlaybooks is the largest number of playbooks read by one nesting
	// check.
	MaxPlaybooks = 4096
)
