package yamledit

import "errors"

// Code is the stable identifier of a refusal. Messages may change; codes may
// not. Tests and other programs match on the code.
type Code string

// The refusal codes.
const (
	// CodeTooLarge: the input or the result of an edit exceeds 8 MiB
	// ([MaxBytes]).
	CodeTooLarge Code = "too_large"
	// CodeNotUTF8: the input is not valid UTF-8.
	CodeNotUTF8 Code = "not_utf8"
	// CodeBOM: the input starts with a byte order mark, which KCP forbids.
	CodeBOM Code = "bom_present"
	// CodeLineBreak: the input has a line break other than LF or CRLF: a lone
	// CR, NEL, LS or PS. The parser counts them as lines, so positions cannot be
	// mapped to bytes reliably.
	CodeLineBreak Code = "unsupported_line_break"
	// CodeParse: the input is not well-formed YAML.
	CodeParse Code = "parse_error"
	// CodeMultipleDocuments: the stream contains more than one document.
	CodeMultipleDocuments Code = "multiple_documents"
	// CodeEmptyDocument: the stream contains no document.
	CodeEmptyDocument Code = "empty_document"
	// CodeTooDeep: the nesting depth of the document exceeds the limit of 512
	// levels.
	CodeTooDeep Code = "too_deep"

	// CodePathNotFound: the path refers to a node that does not exist.
	CodePathNotFound Code = "path_not_found"
	// CodeNotMapping: a key step was applied to a node that is not a mapping.
	CodeNotMapping Code = "not_a_mapping"
	// CodeNotSequence: an index or match step, or an append, was applied to a
	// node that is not a sequence.
	CodeNotSequence Code = "not_a_sequence"
	// CodeDuplicateKey: a mapping on the path has the addressed key twice.
	CodeDuplicateKey Code = "duplicate_key"
	// CodeAmbiguousPath: a match step selects more than one sequence item.
	CodeAmbiguousPath Code = "ambiguous_path"
	// CodeInvalidPath: the path has a step that was not built with Key,
	// Index, Where or ID.
	CodeInvalidPath Code = "invalid_path"

	// CodeAlias: the path passes through an alias, or the edit would replace
	// one. An edit behind an alias would change the anchored node.
	CodeAlias Code = "alias_node"
	// CodeAnchored: the edit is at, inside or around an anchored node. It would
	// change every use of the anchor.
	CodeAnchored Code = "anchored_node"
	// CodeMergeKey: the path refers to a merge key (<<).
	CodeMergeKey Code = "merge_key"
	// CodeTagged: the node to replace has an explicit tag.
	CodeTagged Code = "tagged_node"

	// CodePositionMismatch: the source at the position of a node does not match
	// the parsed value, so the byte range of the node is unknown.
	CodePositionMismatch Code = "position_mismatch"
	// CodeUnsupportedLayout: the engine does not edit the layout of the node,
	// such as an explicit key (? key) or a flow mapping without braces.
	CodeUnsupportedLayout Code = "unsupported_layout"
	// CodeCommentInSpan: the edit would remove a comment, and no rule covers it.
	CodeCommentInSpan Code = "comment_in_span"
	// CodeUnsupportedOperation: the operation is not defined for this node,
	// such as replacing the root.
	CodeUnsupportedOperation Code = "unsupported_operation"

	// CodeInvalidValue: the new value cannot be written, such as a string
	// that is not valid UTF-8 or a plain scalar with a line break.
	CodeInvalidValue Code = "invalid_value"
	// CodeOverlap: two edits in one Apply touch the same bytes.
	CodeOverlap Code = "overlapping_edits"
	// CodeConflict: two edits in one Apply contradict each other, such as
	// inserting the same key twice.
	CodeConflict Code = "conflicting_edits"
	// CodeVerificationFailed: the edited bytes do not parse to the original
	// structure with the intended changes.
	CodeVerificationFailed Code = "edit_verification_failed"
)

// Error is a refusal. Code is stable; Path names the node when one is known.
type Error struct {
	Code   Code
	Path   string
	Detail string
}

// Error implements the error interface.
func (e *Error) Error() string {
	s := "yamledit: " + string(e.Code)
	if e.Path != "" {
		s += " at " + e.Path
	}
	if e.Detail != "" {
		s += ": " + e.Detail
	}
	return s
}

// CodeOf returns the code of a refusal, or the empty code when err is nil or
// not an [Error].
func CodeOf(err error) Code {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func refuse(code Code, detail string) *Error {
	return &Error{Code: code, Detail: detail}
}

// at returns a copy of the refusal that names path, unless it already names one.
func (e *Error) at(path string) *Error {
	if e == nil || e.Path != "" {
		return e
	}
	c := *e
	c.Path = path
	return &c
}
