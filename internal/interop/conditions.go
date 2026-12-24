package interop

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/descoped/dkcp/diag"
)

// Every implementation words its own messages, and only dkcp has codes. To compare what a validator reports, a
// message of a reference tool is mapped to the condition it states, under the code dkcp has for that condition.
// The table is about words only: it says what a message means, not whether the tool is right to print it.
//
// A message that no row matches is an error of the harness, never a silent omission. A row for a condition dkcp
// has no code for would name a new condition here; there is none so far.

// conditionPattern maps the messages that match to one condition.
type conditionPattern struct {
	condition diag.Code
	message   *regexp.Regexp
}

func pattern(condition diag.Code, expr string) conditionPattern {
	return conditionPattern{condition, regexp.MustCompile(`(?s)^(?:` + expr + `)$`)}
}

// anyUnit is how the tools begin a message about one unit.
const anyUnit = `[Uu]nit '.*?':? `

var conditionPatterns = []conditionPattern{
	// Reading the file.
	pattern(diag.PathEscapesRoot, `Unit path escapes manifest root: .*`),
	pattern(diag.PathAbsolute, `Unit path must be relative: .*`),
	pattern(diag.TooManyNodes, `Number of aliases for non-scalar nodes exceeds .*`),
	pattern(diag.WrongType, `(?:Exception in thread "main" java\.lang\.ClassCastException: )?class \S+ cannot be cast to class .*`),
	pattern(diag.WrongType, anyUnit+`'\w+' is .*, which is not a boolean .*`),
	pattern(diag.NearMissField, anyUnit+`unknown field '.*' — did you mean .*`),
	// Python names the key that is missing and nothing else.
	pattern(diag.UnitIDMissing, `'id'|A unit is missing required field 'id'|unit: 'id' is required`),
	pattern(diag.UnitIntentMissing, `'intent'`),

	// Required fields.
	pattern(diag.UnitsEmpty, `Manifest has no units|manifest: 'units' must not be empty`),
	pattern(diag.UnitIntentMissing, anyUnit+`(?:missing required field 'intent'|'intent' is required)`),
	pattern(diag.UnitAudienceMissing, anyUnit+`missing required field 'audience'`),
	pattern(diag.UnitScopeInvalid, anyUnit+`(?:missing required field 'scope'|'scope' is required|'scope' must be one of .*)`),
	pattern(diag.KCPVersionMissing, `manifest: 'kcp_version' not declared; .*`),
	pattern(diag.KCPVersionUnknown, `manifest: unknown kcp_version .*`),

	// Units.
	pattern(diag.UnitIDPattern, anyUnit+`'id' should contain only .*`),
	pattern(diag.DuplicateUnitID, `Duplicate unit id: .*|`+anyUnit+`duplicate 'id' .*`),
	pattern(diag.PathNotFound, anyUnit+`(?:file not found on disk: .*|path '.*' does not exist)`),
	pattern(diag.TooManyTriggers, anyUnit+`more than 20 triggers .*`),
	pattern(diag.TriggerTooLong, anyUnit+`trigger '.*' exceeds 60 characters`),
	pattern(diag.NotForStrictWithoutNotFor, anyUnit+`'not_for_strict' is set but .*`),
	pattern(diag.ContentHashAlgorithm, anyUnit+`content_hash\.algorithm must be one of .*`),
	pattern(diag.DanglingDependsOn, anyUnit+`'?depends_on'? references unknown unit .*`),
	pattern(diag.DanglingReference, anyUnit+`(?:summary_unit references non-existent unit|discovery\.contradicted_by references unknown unit) .*`),
	pattern(diag.UnknownManifestRef, `[Uu]nit '.*'\.external_depends_on\[.*\]: references unknown manifest id .*`),

	// Closed vocabularies.
	pattern(diag.UnknownKind, anyUnit+`unknown (?:kind .*|'kind' value .*)`),
	pattern(diag.UnknownFormat, anyUnit+`unknown 'format' value .*`),
	pattern(diag.UnknownUpdateFrequency, anyUnit+`unknown 'update_frequency' value .*`),
	pattern(diag.UnknownAudience, anyUnit+`unknown audience value\(s\): .*`),
	pattern(diag.UnknownAccess, anyUnit+`unknown 'access' value .*`),
	pattern(diag.UnknownSensitivity, anyUnit+`unknown 'sensitivity' value .*`),
	pattern(diag.UnknownContentStructureValue, anyUnit+`content_structure\.primary has unknown value .*`),
	pattern(diag.UnknownRelationshipType, `Relationship type .* is not in the known set|relationship '.*' -> '.*': 'type' must be one of .*`),
	pattern(diag.UnknownValue, `manifests\[.*\]: unknown 'relationship' value .*`),

	// Time, discovery and access.
	pattern(diag.TemporalExpired, anyUnit+`temporal\.valid_until '.*' is in the past .*`),
	pattern(diag.TemporalWindowEmpty, anyUnit+`temporal\.valid_until '.*' precedes valid_from .*`),
	pattern(diag.TemporalSupersededCycle, `temporal\.superseded_by cycle detected .*`),
	pattern(diag.RumoredConfidenceCeiling, anyUnit+`discovery\.verification_status.*rumored-confidence-ceiling\)`),
	pattern(diag.ConfidenceOutsideBand, anyUnit+`discovery\.verification_status.*SHOULD be in .*`),
	pattern(diag.VerifiedWithoutVerifiedBy, anyUnit+`discovery\.verification_status .* but discovery\.verified_by is absent`),
	pattern(diag.AuthScopeWithoutRestricted, anyUnit+`'auth_scope' is only meaningful when access is .*`),
	pattern(diag.AuthBlockMissing, `manifest: units with access .* exist but no 'auth' block is declared`),
	pattern(diag.ComplianceSensitivityInvalid, anyUnit+`compliance\.sensitivity must be one of .*`),

	// Delegation, grants and federation.
	pattern(diag.ApprovalMechanismInvalid, `manifest: delegation\.human_in_the_loop\.approval_mechanism must be one of .*`),
	pattern(diag.DelegationDepthExceedsRoot, anyUnit+`unit delegation\.max_depth .*`),
	pattern(diag.AuthorityCeilingUndeclared, `task_types\[.*\]: authority_ceiling_undeclared .*`),
	pattern(diag.GrantCeilingMandatorySourceMissing, `grant_ceiling\.sources: missing mandatory source .*`),
	pattern(diag.GrantSourceNotExactlyOne, `grant_ceiling\.sources\[.*\]: .* is mutually exclusive with .*`),
	pattern(diag.GrantSourceUnknownRef, `grant_ceiling\.sources\[.*\]: '.*' references unknown .*`),
	pattern(diag.EligiblePlaybookIneligibleStep, anyUnit+`step '.*' names .*, which is not invoke-eligible .*`),
	pattern(diag.DuplicateTaskTypeID, `Duplicate task_types\[\]\.id: .*`),
	pattern(diag.DuplicateAgentID, `Duplicate agents\[\]\.id: .*`),
	pattern(diag.ManifestRefIDInvalid, `manifests\[.*\]: 'id' must match .*`),
	pattern(diag.ManifestRefIDDuplicate, `manifests\[.*\]: duplicate manifest id`),
	pattern(diag.ManifestRefURLInvalid, `manifests\[.*\]: 'url' must use HTTPS, .*`),
}

// conditionOf returns the condition a message states.
func conditionOf(subject, message string) (diag.Code, error) {
	if subject == DkcpName {
		code, _, ok := strings.Cut(message, ": ")
		if !ok {
			return "", fmt.Errorf("%s: a message without a code: %q", subject, message)
		}
		return diag.Code(code), nil
	}
	for _, p := range conditionPatterns {
		if p.message.MatchString(message) {
			return p.condition, nil
		}
	}
	return "", fmt.Errorf("%s: a message that no row of conditionPatterns matches: %q", subject, message)
}

// conditions counts what a validation reported, by condition and severity.
func conditions(r Record) (map[diag.Code]string, error) {
	type counts struct{ errors, warnings int }
	n := map[diag.Code]counts{}
	for _, m := range r.Validation.Errors {
		c, err := conditionOf(r.Subject, m)
		if err != nil {
			return nil, err
		}
		k := n[c]
		k.errors++
		n[c] = k
	}
	for _, m := range r.Validation.Warnings {
		c, err := conditionOf(r.Subject, m)
		if err != nil {
			return nil, err
		}
		k := n[c]
		k.warnings++
		n[c] = k
	}
	out := map[diag.Code]string{}
	for c, k := range n {
		var parts []string
		for _, s := range []struct {
			n    int
			name string
		}{{k.errors, "error"}, {k.warnings, "warning"}} {
			if s.n == 1 {
				parts = append(parts, s.name)
			} else if s.n > 1 {
				parts = append(parts, fmt.Sprintf("%d %ss", s.n, s.name))
			}
		}
		out[c] = strings.Join(parts, ", ")
	}
	return out, nil
}
