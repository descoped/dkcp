package scaffold

// Code is the stable identifier of a failure of this package.
type Code string

const (
	// CodePatternInvalid: an include or exclude pattern is empty or absolute,
	// contains a ".." segment or a backslash, or has an unclosed "[".
	CodePatternInvalid Code = "scan_pattern_invalid"
	// CodeScanLimit: the scan stopped at a limit (directory entries, files,
	// depth, bytes read) or its context ended, so the list of files is
	// incomplete. If the context ended, errors.Is matches the context error.
	CodeScanLimit Code = "scan_limit_reached"
	// CodeScanUnreadable: a directory of the scan could not be listed.
	CodeScanUnreadable Code = "scan_directory_unreadable"
	// CodeNoFiles: no file matches the patterns, so no manifest was generated.
	CodeNoFiles Code = "scaffold_no_files"
	// CodeManifestTooLarge: the manifest for the files found would exceed the
	// size limit of a manifest, and no reader would accept it.
	CodeManifestTooLarge Code = "scaffold_manifest_too_large"
	// CodeNotWritten: the manifest could not be generated from the files found.
	// The wrapped error gives the cause.
	CodeNotWritten Code = "scaffold_failed"
)

// Error is a failure of a scan or of Build. There is no result with it.
type Error struct {
	// Code is stable.
	Code Code
	// Detail says more for a person. Tests never match it.
	Detail string
	// Err is the underlying error, when there is one.
	Err error
}

// Error implements the error interface.
func (e *Error) Error() string {
	text := string(e.Code)
	if e.Detail != "" {
		text += ": " + e.Detail
	}
	if e.Err != nil {
		text += ": " + e.Err.Error()
	}
	return text
}

// Unwrap returns the underlying error.
func (e *Error) Unwrap() error { return e.Err }
