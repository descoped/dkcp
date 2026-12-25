package scaffold

import (
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/yamledit"
)

// ScanField is the extension field at the root of a manifest that holds the
// patterns of its scan, as a mapping with the lists include and exclude. A
// check then looks for new files with the patterns the manifest was made
// with.
const ScanField = "x-dkcp-scan"

// Patterns returns the patterns that a manifest has in ScanField. A field
// that cannot be read is an *Error with CodePatternInvalid: with a part of
// the patterns the scan would answer another question.
func Patterns(m *manifest.Manifest) (include, exclude []string, err error) {
	if m == nil {
		return nil, nil, nil
	}
	node := m.Extra[ScanField]
	if node == nil || node.IsNull() {
		return nil, nil, nil
	}
	invalid := &Error{Code: CodePatternInvalid, Detail: ScanField + " must be a mapping with the lists include and exclude"}
	if node.Kind != document.MappingKind {
		return nil, nil, invalid
	}
	for _, e := range node.Entries {
		if e.Value == nil || e.Value.Kind != document.SequenceKind {
			return nil, nil, invalid
		}
		var list []string
		for _, item := range e.Value.Items {
			if item == nil || item.Kind != document.ScalarKind || item.IsNull() {
				return nil, nil, invalid
			}
			list = append(list, item.Text)
		}
		switch e.Key.Text {
		case "include":
			include = list
		case "exclude":
			exclude = list
		default:
			return nil, nil, invalid
		}
	}
	return include, exclude, nil
}

// scanValue is the value of ScanField for the patterns of a scan, and false
// when it uses the defaults.
func scanValue(opts ScanOptions) (yamledit.Value, bool) {
	var fields []yamledit.Field
	if len(opts.Include) > 0 {
		fields = append(fields, yamledit.F("include", yamledit.Strings(opts.Include...)))
	}
	if len(opts.Exclude) > 0 {
		fields = append(fields, yamledit.F("exclude", yamledit.Strings(opts.Exclude...)))
	}
	return yamledit.Map(fields...), len(fields) > 0
}
