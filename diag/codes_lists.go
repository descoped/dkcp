package diag

// Codes of the validate package for lists of names: depends_on and audience.
const (
	// ListEntryDuplicate (warning): a depends_on or audience list contains the
	// same name twice. The path is that of the later entry. The specification
	// does not define such a list as a set (finding A11), so Options.Strict does
	// not raise the severity.
	ListEntryDuplicate Code = "list_entry_duplicate"
)
