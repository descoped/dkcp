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
	// CodeMalformedOutput: the response is not the JSON that the schema
	// describes, or exceeds 256 KiB, or the provider reports that the output
	// violates the schema or the format of a tool call.
	CodeMalformedOutput Code = "malformed_output"
	// CodeUnexpectedOutput: the response contains something other than the
	// requested output: a provider-specific block, a call to a tool that was not
	// offered, media, or an unexpected finish reason. The whole response is
	// rejected.
	CodeUnexpectedOutput Code = "unexpected_output"
	// CodeOutputTruncated: the response was truncated at the output token limit.
	CodeOutputTruncated Code = "output_truncated"
	// CodeOutputFiltered: the provider withheld the response.
	CodeOutputFiltered Code = "output_filtered"
	// CodeUnknownField: the response contains a field that is not in the schema.
	CodeUnknownField Code = "unknown_field"
	// CodeMissingField: the response lacks a field that the schema requires.
	CodeMissingField Code = "missing_field"
	// CodeAuthorityField: the response contains a field that grants authority.
	CodeAuthorityField Code = "authority_field"
	// CodeKindNotAllowed: the kind is not knowledge, schema or policy.
	CodeKindNotAllowed Code = "kind_not_allowed"
	// CodeUnknownValue: a value is outside the vocabulary of the field.
	CodeUnknownValue Code = "unknown_value"
	// CodeEmpty: a required text is empty.
	CodeEmpty Code = "empty"
	// CodeMultiline: a single-line field contains a line break.
	CodeMultiline Code = "multiline"
	// CodeControlCharacter: a text contains a control character.
	CodeControlCharacter Code = "control_character"
	// CodeBidiCharacter: a text contains a Unicode bidirectional control.
	CodeBidiCharacter Code = "bidi_character"
	// CodeInvisibleCharacter: a text contains an invisible character.
	CodeInvisibleCharacter Code = "invisible_character"
	// CodeSurroundingSpace: a text starts or ends with white space.
	CodeSurroundingSpace Code = "surrounding_space"
	// CodeTooLong: a text exceeds its length limit.
	CodeTooLong Code = "too_long"
	// CodeTooMany: a list has more entries than its maximum.
	CodeTooMany Code = "too_many"
	// CodeTooFew: a list has fewer entries than its minimum.
	CodeTooFew Code = "too_few"
	// CodeDuplicate: not_for or a list of test questions contains the same entry
	// twice, or a question is in both lists.
	CodeDuplicate Code = "duplicate"
	// CodeImperative: the imperative lint flagged a text.
	CodeImperative Code = "imperative"
	// CodeInconsistent: the parts of the response contradict each other.
	CodeInconsistent Code = "inconsistent"
	// CodeQuestionCopied: a proposed trigger or not_for entry is a copy of one
	// of the test questions, not a term of the document.
	CodeQuestionCopied Code = "question_copied"
	// CodeRoundTrip: the drafted unit changes when it is written as YAML and
	// parsed again. The draft is rejected without repair.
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
	return fmt.Sprintf("author: %s output rejected: %s", e.Operation, strings.Join(parts, "; "))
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
	// CodeDryRun: the client is in dry-run mode and sent no request.
	CodeDryRun Code = "dry_run"
	// CodeMaxCalls: the client reached its limit of LLM calls (MaxCalls).
	CodeMaxCalls Code = "max_calls"
	// CodeNotConfigured: a provider setting is missing or invalid: the provider,
	// the model, the API key or the reasoning effort. The code also applies when
	// the provider does not support chat completions or embeddings.
	CodeNotConfigured Code = "not_configured"
	// CodeHeldBack: the policy of the unit denies sending its content.
	CodeHeldBack Code = "held_back"
	// CodeManifestUnreadable: the manifest of the unit cannot be read, or the
	// unit has no id or no path, so a draft could not be validated.
	CodeManifestUnreadable Code = "manifest_unreadable"
	// CodeSurroundTooLarge: a reason of manifest_unreadable: the manifest has
	// more than 10,000 other units, or more than 50,000 depends_on entries in
	// them. A draft cannot be validated in a manifest of that size.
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
	// CodeRateLimited: the provider rejected the call because of its rate limit,
	// also after the retries of llm-client. A later call can succeed.
	CodeRateLimited Code = "rate_limited"
	// CodeQuotaExhausted: the account reached its credit, spend or billing
	// limit. The call is not retried, and later calls fail until the account
	// changes. A caller with many calls should stop at this code; the author
	// package has no batch and does not stop by itself.
	CodeQuotaExhausted Code = "quota_exhausted"
	// CodeRequestFiltered: the content policy of the provider rejected the
	// request. A withheld response has the code output_filtered.
	CodeRequestFiltered Code = "request_filtered"
	// CodeContextExceeded: the request exceeds the context window of the model.
	CodeContextExceeded Code = "context_exceeded"
	// CodeProviderTimeout: the provider did not respond before the timeout.
	CodeProviderTimeout Code = "provider_timeout"
	// CodeProviderTransient: the provider or the connection had a temporary
	// failure. A later call can succeed.
	CodeProviderTransient Code = "provider_transient"
	// CodeProviderStatus: the provider rejected the call, for example because of
	// an invalid API key or an unknown model.
	CodeProviderStatus Code = "provider_status"
	// CodeProviderConfiguration: the configured provider or model cannot accept
	// the request, or a text is empty or too long to embed. No call was made.
	CodeProviderConfiguration Code = "provider_configuration"
	// CodeProviderParse: the response of the provider could not be parsed.
	CodeProviderParse Code = "provider_parse"
	// CodeCallCancelled: the context of the caller ended the call.
	CodeCallCancelled Code = "call_cancelled"
	// CodeProviderError: the call failed for any other reason.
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
