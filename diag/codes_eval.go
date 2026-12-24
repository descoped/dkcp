package diag

// Codes of the eval package, which measures how well a manifest routes
// questions. They are about the file of cases and not about the manifest. Each
// one refuses the whole file: a case that was left out would change the
// numbers without a word. The codes of reading a YAML file (too_large,
// invalid_yaml, duplicate_key and the others) apply to the file too, and a
// question that a query would refuse has the code of that refusal.
const (
	// EvalFieldUnknown (error): the file of cases, or a case in it, has a
	// field that this version does not know.
	EvalFieldUnknown Code = "eval_field_unknown"
	// EvalCasesMissing (error): the field cases is absent, is not a list or
	// is empty, so there is nothing to measure.
	EvalCasesMissing Code = "eval_cases_missing"
	// EvalTooManyCases (error): the file has more cases than the limit.
	EvalTooManyCases Code = "eval_too_many_cases"
	// EvalCaseInvalid (error): a case is not a mapping, has no id or no
	// question, names no unit, names one unit twice (in one list, or in
	// expect and in not_expect), or has a field with a value that cannot be
	// read.
	EvalCaseInvalid Code = "eval_case_invalid"
	// EvalCaseDuplicate (error): two cases have the same id.
	EvalCaseDuplicate Code = "eval_case_duplicate"
	// EvalUnitUnknown (error): a case names a unit that the manifest does not
	// have. An alias is not an id.
	EvalUnitUnknown Code = "eval_unit_unknown"
	// EvalNotEditable (error): the file of cases is right, and it is written in
	// a form that a case cannot be added to without changing another line, such
	// as a list behind an anchor.
	EvalNotEditable Code = "eval_not_editable"
)
