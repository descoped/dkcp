package diag

// Codes of the validate package for lists of names: depends_on and audience.
const (
	// ListEntryDuplicate (warning): a list of names holds the same name
	// twice. The path is that of the later entry. The specification does
	// not say that such a list is a set (finding A11), so Options.Strict
	// does not raise it.
	ListEntryDuplicate Code = "list_entry_duplicate"
)
