package diag

// Codes of the eval package, which measures how well a manifest routes
// questions. They are about the file of cases and not about the manifest. Each
// one refuses the whole file: a case that was left out would change the
// numbers without a word. The codes of reading a YAML file (too_large,
// invalid_yaml, duplicate_key and the others) apply to the file too, and a
// question that a query would refuse has the code of that refusal.
const (
	// EvalFieldUnknown (error): the file of test cases, or a case in it, has an
	// unknown field.
	EvalFieldUnknown Code = "eval_field_unknown"
	// EvalCasesMissing (error): the cases field is absent, is not a list or is
	// empty.
	EvalCasesMissing Code = "eval_cases_missing"
	// EvalTooManyCases (error): the file has more than 10,000 test cases.
	EvalTooManyCases Code = "eval_too_many_cases"
	// EvalCaseInvalid (error): a test case is not a mapping, has no id or no
	// question, names no unit, names one unit twice (in one list, or in both
	// expect and not_expect), or has a field with an unreadable value.
	EvalCaseInvalid Code = "eval_case_invalid"
	// EvalCaseDuplicate (error): two test cases have the same id.
	EvalCaseDuplicate Code = "eval_case_duplicate"
	// EvalUnitUnknown (error): a test case refers to a unit id that is not in
	// the manifest. Aliases are not accepted.
	EvalUnitUnknown Code = "eval_unit_unknown"
	// EvalNotEditable (error): the file of test cases is valid, but its layout
	// does not allow a case to be added without a change to another line, for
	// example a list with an anchor.
	EvalNotEditable Code = "eval_not_editable"
)
