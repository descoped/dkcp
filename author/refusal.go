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
	// CodeMalformedOutput: the answer is not the JSON the schema describes,
	// or the provider itself says that the output broke the schema or the
	// form of a tool call.
	CodeMalformedOutput Code = "malformed_output"
	// CodeUnexpectedOutput: the response holds something that is not the
	// answer that was asked for: a block in the provider's own form, a tool
	// call that no tool was given for, media, or an ending that is not the
	// end of an answer. Nothing of such a response is used.
	CodeUnexpectedOutput Code = "unexpected_output"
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
	// CodeDuplicate: not_for or a list of eval questions has the same entry
	// twice, or a question is in both lists.
	CodeDuplicate Code = "duplicate"
	// CodeImperative: the imperative lint flagged a text.
	CodeImperative Code = "imperative"
	// CodeInconsistent: the parts of the answer contradict each other.
	CodeInconsistent Code = "inconsistent"
	// CodeQuestionCopied: a trigger or a not_for entry of a tuning is one of
	// the questions it was asked to fix, and no term of the document.
	CodeQuestionCopied Code = "question_copied"
	// CodeRoundTrip: the drafted unit, written as YAML and read back, is not
	// the unit that was written. Nothing is repaired.
	CodeRoundTrip Code = "round_trip"
)

// A drafted unit is also read as a manifest is read, and a diagnostic it
// adds refuses the draft with the diagnostic's own code (package diag):
// unit_intent_missing, unit_scope_invalid, unit_audience_empty,
// unknown_audience, trigger_too_long, too_many_triggers, trigger_empty,
// trigger_duplicate, list_entry_duplicate, dangling_depends_on, depends_on_cycle and any other
// the validator gives.
// Such a Violation has Validator set.

// Violation is one check that a model output failed.
type Violation struct {
	// Code says which check.
	Code Code
	// Field is the place in the answer, such as "intent" or "triggers[3]".
	Field string
	// Rule is the name of the lint rule when Code is CodeImperative.
	Rule string
	// Validator says that Code is a diagnostic code of the manifest
	// validator (package diag), given when the drafted unit was read as a
	// manifest is read. The codes of this package have Validator false.
	Validator bool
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
	// Operation is the operation that asked: draft, review, summarize,
	// eval_generate or tune.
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
	// CodeNotConfigured: a setting of the provider is missing or cannot be
	// used: the provider, the model, the API key or the reasoning effort is
	// not set or not known, or the provider has no chat or no embeddings.
	CodeNotConfigured Code = "not_configured"
	// CodeHeldBack: the unit's own policy does not let its content be sent.
	CodeHeldBack Code = "held_back"
	// CodeManifestUnreadable: the manifest around the unit cannot be read, or
	// the unit has no id or no path, so a draft could not be checked.
	CodeManifestUnreadable Code = "manifest_unreadable"
	// CodeSurroundTooLarge is a reason of CodeManifestUnreadable: there are
	// more other units, or more depends_on entries in them, than this
	// package writes into the manifest a draft is checked in. Nothing of
	// that manifest was written.
	CodeSurroundTooLarge Code = "surround_too_large"
)

// NotSentError reports that the client did not make a call, with the reason.
type NotSentError struct {
	// Code is CodeDryRun, CodeMaxCalls, CodeNotConfigured, CodeHeldBack or
	// CodeManifestUnreadable.
	Code Code
	// Reasons are the policy codes of MaySend when Code is CodeHeldBack.
	// When Code is CodeManifestUnreadable they are the diagnostic codes of
	// the manifest (package diag), or CodeRoundTrip or CodeSurroundTooLarge.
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

// Codes of a call that failed at the provider or on the way to it.
const (
	// CodeRateLimited: the provider's rate limit refused the call, also
	// after the retries of llm-client. A later call can succeed.
	CodeRateLimited Code = "rate_limited"
	// CodeQuotaExhausted: the account's credit, spend or billing limit is
	// reached. It is never retried, and a later call cannot succeed until
	// the account changes. A caller that makes many calls should stop at
	// this code; this package has no batch and stops nothing itself.
	CodeQuotaExhausted Code = "quota_exhausted"
	// CodeRequestFiltered: the provider's content policy refused the
	// request. (CodeOutputFiltered is an answer that was withheld.)
	CodeRequestFiltered Code = "request_filtered"
	// CodeContextExceeded: the request is larger than the model's context
	// window.
	CodeContextExceeded Code = "context_exceeded"
	// CodeProviderTimeout: the provider did not answer in time.
	CodeProviderTimeout Code = "provider_timeout"
	// CodeProviderTransient: the provider or the connection failed in a way
	// that a later call can get past.
	CodeProviderTransient Code = "provider_transient"
	// CodeProviderStatus: the provider refused the call, as for a wrong key
	// or a model it does not have.
	CodeProviderStatus Code = "provider_status"
	// CodeProviderConfiguration: the request cannot be sent to this provider
	// or model as it is configured. No call was made.
	CodeProviderConfiguration Code = "provider_configuration"
	// CodeProviderParse: the provider's response could not be read.
	CodeProviderParse Code = "provider_parse"
	// CodeCallCancelled: the caller's context ended the call.
	CodeCallCancelled Code = "call_cancelled"
	// CodeProviderError: any other failure of the call.
	CodeProviderError Code = "provider_error"
)

// CallError reports a model call that failed at the provider or on the way
// to it. No answer was read.
type CallError struct {
	// Operation is the operation that asked.
	Operation string
	// Code says what failed, as one of the codes above.
	Code Code
	// Status is the HTTP status the provider gave, and 0 when it gave none:
	// an error inside an answer that was delivered has no status.
	Status int
	// RetryAfterSeconds is the wait the provider asked for with a rate
	// limit, nil when it named none.
	RetryAfterSeconds *uint64

	err error
}

func (e *CallError) Error() string {
	return fmt.Sprintf("author: %s call failed (%s): %v", e.Operation, e.Code, e.err)
}

// Unwrap returns the error of the model client.
func (e *CallError) Unwrap() error { return e.err }
