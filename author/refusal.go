package author

import (
	"errors"
	"fmt"
	"strings"
)

// Code is the stable identifier of one reason to refuse. Tests and other
// programs match codes; messages are for people and may change.
type Code string

// The codes of a model output that the checks refuse.
const (
	// CodeMalformedOutput: the answer is not the JSON the schema describes.
	CodeMalformedOutput Code = "malformed_output"
	// CodeOutputTruncated: the model stopped at the output token limit.
	CodeOutputTruncated Code = "output_truncated"
	// CodeOutputFiltered: the provider withheld the answer.
	CodeOutputFiltered Code = "output_filtered"
	// CodeUnknownField: the answer has a field the schema does not have.
	CodeUnknownField Code = "unknown_field"
	// CodeMissingField: the answer lacks a field the schema requires.
	CodeMissingField Code = "missing_field"
	// CodeAuthorityField: the answer has a field that grants authority.
	CodeAuthorityField Code = "authority_field"
	// CodeKindNotAllowed: kind is not knowledge, schema or policy.
	CodeKindNotAllowed Code = "kind_not_allowed"
	// CodeUnknownValue: a value is outside the field's vocabulary.
	CodeUnknownValue Code = "unknown_value"
	// CodeEmpty: a text that must say something is empty.
	CodeEmpty Code = "empty"
	// CodeMultiline: a one-line field holds a line break.
	CodeMultiline Code = "multiline"
	// CodeControlCharacter: a text holds a control character.
	CodeControlCharacter Code = "control_character"
	// CodeBidiCharacter: a text holds a Unicode bidirectional control.
	CodeBidiCharacter Code = "bidi_character"
	// CodeInvisibleCharacter: a text holds a character that is not shown.
	CodeInvisibleCharacter Code = "invisible_character"
	// CodeSurroundingSpace: a text starts or ends with white space.
	CodeSurroundingSpace Code = "surrounding_space"
	// CodeTooLong: a text is longer than its limit.
	CodeTooLong Code = "too_long"
	// CodeTooMany: a list has more entries than its limit.
	CodeTooMany Code = "too_many"
	// CodeTooFew: a list has fewer entries than it needs.
	CodeTooFew Code = "too_few"
	// CodeDuplicate: a list names the same entry twice.
	CodeDuplicate Code = "duplicate"
	// CodeUnknownDependency: depends_on names an id that was not given.
	CodeUnknownDependency Code = "unknown_dependency"
	// CodeDependencyCycle: depends_on would close a cycle.
	CodeDependencyCycle Code = "dependency_cycle"
	// CodeImperative: the imperative lint flagged a text.
	CodeImperative Code = "imperative"
	// CodeInconsistent: the parts of the answer contradict each other.
	CodeInconsistent Code = "inconsistent"
)

// Violation is one check that a model output failed.
type Violation struct {
	// Code says which check.
	Code Code
	// Field is the place in the answer, such as "intent" or "triggers[3]".
	Field string
	// Rule is the name of the lint rule when Code is CodeImperative.
	Rule string
	// Message explains the check for people. It never quotes the answer.
	Message string
}

func (v Violation) String() string {
	var b strings.Builder
	b.WriteString(string(v.Code))
	if v.Field != "" {
		b.WriteString(" at " + v.Field)
	}
	if v.Rule != "" {
		b.WriteString(" (rule " + v.Rule + ")")
	}
	if v.Message != "" {
		b.WriteString(": " + v.Message)
	}
	return b.String()
}

// RefusedError reports that a model output failed the checks and was not
// returned. Nothing was repaired: the output is dropped whole. The error text
// never quotes the output, which is hostile until a person has read it.
type RefusedError struct {
	// Operation is the operation that asked: draft, review, summarize or
	// eval_generate.
	Operation string
	// Violations has every failed check, in the order of the answer's fields.
	Violations []Violation
}

func (e *RefusedError) Error() string {
	parts := make([]string, len(e.Violations))
	for i, v := range e.Violations {
		parts[i] = v.String()
	}
	return fmt.Sprintf("author: %s output refused: %s", e.Operation, strings.Join(parts, "; "))
}

// Has reports whether any violation carries the code.
func (e *RefusedError) Has(code Code) bool {
	for _, v := range e.Violations {
		if v.Code == code {
			return true
		}
	}
	return false
}

// Codes of calls the client did not make.
const (
	// CodeDryRun: the client is in dry-run mode.
	CodeDryRun Code = "dry_run"
	// CodeMaxCalls: the client has made as many calls as it may.
	CodeMaxCalls Code = "max_calls"
	// CodeNotConfigured: the client lacks a chat or a model.
	CodeNotConfigured Code = "not_configured"
	// CodeHeldBack: the unit's own policy does not let its content be sent.
	CodeHeldBack Code = "held_back"
)

// NotSentError reports that the client did not make a call, with the reason.
type NotSentError struct {
	// Code is CodeDryRun, CodeMaxCalls, CodeNotConfigured or CodeHeldBack.
	Code Code
	// Reasons are the policy codes of MaySend when Code is CodeHeldBack.
	Reasons []Code
	// Message explains the reason for people.
	Message string
}

func (e *NotSentError) Error() string {
	if len(e.Reasons) > 0 {
		reasons := make([]string, len(e.Reasons))
		for i, reason := range e.Reasons {
			reasons[i] = string(reason)
		}
		return fmt.Sprintf("author: call not sent (%s: %s): %s", e.Code, strings.Join(reasons, ", "), e.Message)
	}
	return fmt.Sprintf("author: call not sent (%s): %s", e.Code, e.Message)
}

// IsDryRun reports whether err says that a call was only counted because the
// client is in dry-run mode.
func IsDryRun(err error) bool {
	var notSent *NotSentError
	return errors.As(err, &notSent) && notSent.Code == CodeDryRun
}
