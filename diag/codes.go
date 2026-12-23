package diag

// Codes of the document package: reasons a file is refused before any KCP
// rule is applied. All are errors.
const (
	// TooLarge: the file is larger than the size limit.
	TooLarge Code = "too_large"
	// NotUTF8: the file is not valid UTF-8 (SPEC §2).
	NotUTF8 Code = "not_utf8"
	// BOMPresent: the file starts with a byte order mark (SPEC §2).
	BOMPresent Code = "bom_present"
	// InvalidYAML: the file is not well-formed YAML (SPEC §7).
	InvalidYAML Code = "invalid_yaml"
	// EmptyDocument: the file holds no YAML document.
	EmptyDocument Code = "empty_document"
	// MultipleDocuments: the file holds more than one YAML document.
	MultipleDocuments Code = "multiple_documents"
	// UnsupportedTag: a node carries a tag outside the YAML 1.2 core schema,
	// such as !!python/object (SPEC §14.2).
	UnsupportedTag Code = "unsupported_tag"
	// DuplicateKey: a mapping has the same key twice.
	DuplicateKey Code = "duplicate_key"
	// NonScalarKey: a mapping key is a mapping or a sequence.
	NonScalarKey Code = "non_scalar_key"
	// MergeKey: a mapping uses the YAML 1.1 merge key "<<".
	MergeKey Code = "merge_key"
	// AliasCycle: an alias refers to a node that contains it.
	AliasCycle Code = "alias_cycle"
	// TooManyNodes: the document exceeds the node limit once its aliases are
	// expanded.
	TooManyNodes Code = "too_many_nodes"
	// TooDeep: the document nests deeper than the depth limit.
	TooDeep Code = "too_deep"
)
