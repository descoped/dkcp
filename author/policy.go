package author

import "slices"

// Policy is what a unit declares about who may read its content, as plain
// strings from the manifest. The caller gives the effective values: a unit's
// own, or the manifest's root default when the unit has none. "" means the
// field is not declared.
type Policy struct {
	// Indexing is the shorthand form of indexing (SPEC.md §4.6c): open,
	// read-only, no-train or none.
	Indexing string
	// IndexingDeny is the deny list of the structured form of indexing.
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
	// CodeIndexingUnknown: indexing has a value the spec does not define.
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
// command calls it itself to report in advance which units a run skips. A field that limits and has a value the spec does not
// define is read as its most restrictive value: a typing error in a limit
// must not open what the author meant to close. A field that is not declared
// does not limit. includeSensitive is the explicit override.
func MaySend(p Policy, includeSensitive bool) Decision {
	var reasons []Code
	switch p.Indexing {
	case "", "open":
	case "none":
		reasons = append(reasons, CodeIndexingNone)
	case "no-train":
		reasons = append(reasons, CodeIndexingNoTrain)
	case "read-only":
		reasons = append(reasons, CodeIndexingReadOnly)
	default:
		reasons = append(reasons, CodeIndexingUnknown)
	}
	for _, permission := range []string{"read", "train", "share-externally"} {
		if slices.Contains(p.IndexingDeny, permission) {
			reasons = append(reasons, CodeIndexingDenied)
			break
		}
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
