package scaffold

// Code is the stable identifier of a failure of this package.
type Code string

const (
	// CodePatternInvalid: an include or exclude pattern is empty, absolute,
	// has a ".." segment or a backslash, or a "[" that is not closed.
	CodePatternInvalid Code = "scan_pattern_invalid"
	// CodeScanLimit: the scan stopped at a limit (directory entries, files,
	// depth, bytes read) or its context ended, so not every file was seen.
	// With a context that ended, errors.Is finds the error of the context.
	CodeScanLimit Code = "scan_limit_reached"
	// CodeScanUnreadable: a directory that had to be scanned could not be
	// listed.
	CodeScanUnreadable Code = "scan_directory_unreadable"
	// CodeNoFiles: no file matches the patterns, so there is nothing to
	// write a manifest about.
	CodeNoFiles Code = "scaffold_no_files"
	// CodeManifestTooLarge: the manifest for all the files found would be
	// over the size limit of a manifest, so no reader would accept it.
	CodeManifestTooLarge Code = "scaffold_manifest_too_large"
	// CodeNotWritten: the manifest could not be put together from the files
	// found. The error behind it says why.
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
