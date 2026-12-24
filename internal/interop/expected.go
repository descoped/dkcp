package interop

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
)

// expectedFile is the part of a fixture's <name>.expected.json that the suite's comparison rules use
// (conformance/upstream/README.md, "Comparison rules").
type expectedFile struct {
	Valid                    *bool            `json:"valid"`
	ParseError               bool             `json:"parse_error"`
	ParseErrorAlsoAcceptable bool             `json:"parse_error_also_acceptable"`
	UnitCount                *int             `json:"unit_count"`
	RelationshipCount        *int             `json:"relationship_count"`
	Warnings                 *[]string        `json:"warnings"`
	Values                   *json.RawMessage `json:"values"`
}

// readExpectation reads a fixture's expected file. Fields the rules do not use are ignored.
func readExpectation(root, rel string) (Expectation, error) {
	data, err := readBounded(filepath.Join(root, filepath.FromSlash(rel)), maxInputFile)
	if err != nil {
		return Expectation{}, err
	}
	var f expectedFile
	if err := json.Unmarshal(data, &f); err != nil {
		return Expectation{}, fmt.Errorf("%s: %w", rel, err)
	}
	exp := Expectation{
		File:                     rel,
		Valid:                    f.Valid,
		ParseError:               f.ParseError,
		ParseErrorAlsoAcceptable: f.ParseErrorAlsoAcceptable,
		UnitCount:                f.UnitCount,
		RelationshipCount:        f.RelationshipCount,
		HasValues:                f.Values != nil,
	}
	if f.Warnings != nil {
		n := len(*f.Warnings)
		exp.Warnings = &n
	}
	return exp, nil
}

// missingFileWarning matches the warning each reference tool gives for a unit whose path is not a file beside
// the manifest: the TypeScript wording first, then the wording the Python and Java parsers share, then the code of
// dkcp.
var missingFileWarning = regexp.MustCompile(
	`(?s)^(?:[Uu]nit '.*': (?:file not found on disk: '.*'|path '.*' does not exist)|path_not_found: .*)$`)

// judge applies the suite's comparison rules to what a subject did and fills in the agreement fields.
//
// The rules are those of the suite's README, applied as written. The upstream TypeScript runner adds exceptions
// by file name ("empty-units", "missing-id") and by a "cross-impl" remark in a fixture's note; they are not
// applied here, because the point is to see where a tool and the suite differ. A rule is skipped only when the
// tool's output cannot show its subject: a command-line tool prints no parsed values, and the Python and Java
// tools print no counts for a manifest they reject.
//
// One rule is read more strictly than written. "Warnings expected" asks for at least one warning. The suite's
// own runners validate without a directory, so they never check that a unit's file exists; the command-line
// tools always check, and no fixture ships its files, so every fixture gets such a warning and the rule would
// hold for all of them. Warnings about a missing file are therefore not counted for this rule.
func (exp Expectation) judge(v Validation) Expectation {
	exp.Disagreements = []string{}
	fail := func(format string, args ...any) {
		exp.Disagreements = append(exp.Disagreements, fmt.Sprintf(format, args...))
	}
	accepted := v.Verdict == VerdictValid
	for _, w := range v.Warnings {
		if !missingFileWarning.MatchString(w) {
			exp.WarningsBesidesMissingFiles++
		}
	}

	switch {
	case exp.ParseError:
		exp.VerdictAgrees = !accepted
	case exp.Valid != nil:
		exp.VerdictAgrees = *exp.Valid == accepted
	default:
		exp.VerdictAgrees = true
	}

	switch {
	case v.Verdict == VerdictError:
		exp.VerdictAgrees = false
		fail("the tool failed without a verdict")
	case exp.ParseError:
		if !v.ParseError {
			fail("parse_error: expected the parse to fail, the tool parsed the manifest (verdict %s)", v.Verdict)
		}
	case v.ParseError:
		if !exp.ParseErrorAlsoAcceptable {
			fail("parse_error: the tool failed to parse a manifest the fixture expects to parse")
		}
	default:
		if exp.Valid != nil && *exp.Valid != accepted {
			fail("valid: expected %t, got verdict %s", *exp.Valid, v.Verdict)
		}
		if exp.UnitCount != nil && v.UnitCount != nil && *exp.UnitCount != *v.UnitCount {
			fail("unit_count: expected %d, got %d", *exp.UnitCount, *v.UnitCount)
		}
		if exp.RelationshipCount != nil && v.RelationshipCount != nil && *exp.RelationshipCount != *v.RelationshipCount {
			fail("relationship_count: expected %d, got %d", *exp.RelationshipCount, *v.RelationshipCount)
		}
		if exp.Warnings != nil && *exp.Warnings > 0 && exp.WarningsBesidesMissingFiles == 0 {
			fail("warnings: expected at least one, got none besides %d about a file that does not exist",
				v.WarningCount)
		}
	}
	exp.Agrees = len(exp.Disagreements) == 0
	return exp
}
