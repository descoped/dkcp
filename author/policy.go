package author

// Policy is what a unit declares about who may read its content, as plain
// strings from the manifest. The caller gives the effective values: a unit's
// own, or the manifest's root default when the unit has none. "" means the
// field is not declared.
type Policy struct {
	// Indexing is the shorthand form of indexing (SPEC.md §4.6c): open,
	// read-only, no-train or none.
	Indexing string
	// IndexingDeny is the deny list of the structured form of indexing.
	// The allow list of that form has no field here: MaySend does not read
	// it.
	IndexingDeny []string
	// Access is public, authenticated or restricted (SPEC.md §4.11).
	Access string
	// Sensitivity is public, internal, confidential or restricted (SPEC.md
	// §4.12).
	Sensitivity string
}

// The codes of a unit that is not sent to a model.
const (
	// CodeIndexingNone: indexing is none, no AI access at all.
	CodeIndexingNone Code = "indexing_none"
	// CodeIndexingNoTrain: indexing is no-train. A model provider is another
	// party, and the tool cannot prove what it does with a request.
	CodeIndexingNoTrain Code = "indexing_no_train"
	// CodeIndexingReadOnly: indexing is read-only, which forbids training as
	// no-train does.
	CodeIndexingReadOnly Code = "indexing_read_only"
	// CodeIndexingDenied: the structured form denies read, train or
	// share-externally.
	CodeIndexingDenied Code = "indexing_denied"
	// CodeIndexingUnknown: indexing has a value, or its deny list an entry,
	// that the spec does not define.
	CodeIndexingUnknown Code = "indexing_unknown"
	// CodeAccessRestricted: access is restricted.
	CodeAccessRestricted Code = "access_restricted"
	// CodeAccessUnknown: access has a value the spec does not define.
	CodeAccessUnknown Code = "access_unknown"
	// CodeSensitivityConfidential: sensitivity is confidential.
	CodeSensitivityConfidential Code = "sensitivity_confidential"
	// CodeSensitivityRestricted: sensitivity is restricted.
	CodeSensitivityRestricted Code = "sensitivity_restricted"
	// CodeSensitivityUnknown: sensitivity has a value the spec does not
	// define.
	CodeSensitivityUnknown Code = "sensitivity_unknown"
)

// Decision is the answer of MaySend.
type Decision struct {
	// Send says whether the content may be sent to a model.
	Send bool
	// Reasons are the codes of everything the unit declares that speaks
	// against sending, in the order indexing, access, sensitivity. They are
	// set also when Overridden is true, so a run can say what it overrode.
	Reasons []Code
	// Overridden says that Reasons is not empty and the content may be sent
	// only because the caller asked for it (--include-sensitive).
	Overridden bool
}

// MaySend decides from a unit's declared policy whether its content may be
// sent to a model. Every operation of a Client applies it to Unit.Policy; a
// command calls it itself to report in advance which units a run skips.
//
// This is the whole rule. A unit is held back when one or more of these
// lines apply, and Reasons has the code of each:
//
//   - indexing, shorthand form: none (indexing_none), no-train
//     (indexing_no_train) or read-only (indexing_read_only). open does not
//     hold back.
//   - indexing, structured form: the deny list names read, train or
//     share-externally (indexing_denied). The other permissions of the
//     spec (index, reproduce-in-response, cache-permanently, summarise) do
//     not hold back when denied. The allow list is not read, and Policy has
//     no field for it: a unit is held back for what it denies, never for
//     what it leaves out of allow.
//   - access: restricted (access_restricted). public and authenticated do
//     not hold back.
//   - sensitivity: confidential (sensitivity_confidential) or restricted
//     (sensitivity_restricted). public and internal do not hold back.
//   - a value the spec does not define, in any of the three fields: the
//     shorthand of indexing or an entry of its deny list
//     (indexing_unknown), access (access_unknown), sensitivity
//     (sensitivity_unknown). Values are compared exactly, so a misspelling
//     and another letter case are undefined values. A typing error in a
//     limit must not open what the author meant to close.
//
// A field that is not declared ("" or an empty deny list) does not hold
// back. includeSensitive is the explicit override: the content is sent, and
// Reasons still says what was overridden.
func MaySend(p Policy, includeSensitive bool) Decision {
	var reasons []Code
	unknownIndexing := false
	switch p.Indexing {
	case "", "open":
	case "none":
		reasons = append(reasons, CodeIndexingNone)
	case "no-train":
		reasons = append(reasons, CodeIndexingNoTrain)
	case "read-only":
		reasons = append(reasons, CodeIndexingReadOnly)
	default:
		unknownIndexing = true
	}
	denied := false
	for _, permission := range p.IndexingDeny {
		switch permission {
		case "read", "train", "share-externally":
			denied = true
		case "index", "reproduce-in-response", "cache-permanently", "summarise":
		default:
			// SPEC.md §4.6c tells a reader to ignore an unknown permission.
			// In a deny list that would send what "deny: [trian]" meant to
			// keep, so here it holds the unit back.
			unknownIndexing = true
		}
	}
	if denied {
		reasons = append(reasons, CodeIndexingDenied)
	}
	if unknownIndexing {
		reasons = append(reasons, CodeIndexingUnknown)
	}
	switch p.Access {
	case "", "public", "authenticated":
	case "restricted":
		reasons = append(reasons, CodeAccessRestricted)
	default:
		reasons = append(reasons, CodeAccessUnknown)
	}
	switch p.Sensitivity {
	case "", "public", "internal":
	case "confidential":
		reasons = append(reasons, CodeSensitivityConfidential)
	case "restricted":
		reasons = append(reasons, CodeSensitivityRestricted)
	default:
		reasons = append(reasons, CodeSensitivityUnknown)
	}
	if len(reasons) == 0 {
		return Decision{Send: true}
	}
	return Decision{Send: includeSensitive, Reasons: reasons, Overridden: includeSensitive}
}
