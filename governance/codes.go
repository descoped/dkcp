package governance

// Code is the stable identifier of a diagnostic, a refusal or the reason for
// a decision. Tests and other programs match on codes.
type Code string

// Codes for the authority scale (SPEC §3.13).
const (
	// CodeScaleUndeclared: a level is declared but the manifest has no
	// authority_level_scale, so no level can be ranked.
	CodeScaleUndeclared Code = "authority_scale_undeclared"
	// CodeScaleEmpty: authority_level_scale is declared with no levels.
	CodeScaleEmpty Code = "authority_scale_empty"
	// CodeScaleInvalidLevel: authority_level_scale holds an empty name.
	CodeScaleInvalidLevel Code = "authority_scale_invalid_level"
	// CodeScaleDuplicateLevel: authority_level_scale names a level twice, so
	// it is not a total order.
	CodeScaleDuplicateLevel Code = "authority_scale_duplicate_level"
	// CodeScaleTooLong: authority_level_scale has more than MaxScaleLevels
	// levels.
	CodeScaleTooLong Code = "authority_scale_too_long"
	// CodeScaleNonStandard: the scale is usable but is not the fixed scale
	// of §3.13 (observe, explain, suggest, prepare, commit).
	CodeScaleNonStandard Code = "authority_scale_nonstandard"
)

// Codes for the effective authority level and grant_ceiling (SPEC §3.13).
const (
	// CodeLevelUnknown: an authority_level is not on the scale.
	CodeLevelUnknown Code = "authority_level_unknown"
	// CodeSourceEmpty: a source declares neither authority_level nor a
	// reference.
	CodeSourceEmpty Code = "grant_ceiling_source_empty"
	// CodeSourceAmbiguous: a source declares more than one of
	// authority_level, unit_ref, task_type_ref and agent_ref.
	CodeSourceAmbiguous Code = "grant_ceiling_source_ambiguous"
	// CodeReferenceUnknown: a reference names an entity that is not
	// declared.
	CodeReferenceUnknown Code = "grant_ceiling_reference_unknown"
	// CodeReferenceAmbiguous: a reference names an id that is declared more
	// than once.
	CodeReferenceAmbiguous Code = "grant_ceiling_reference_ambiguous"
	// CodeReferenceCycle: a reference chain revisits an entity.
	CodeReferenceCycle Code = "grant_ceiling_reference_cycle"
	// CodeReferenceDepth: a reference chain is longer than MaxRefDepth.
	CodeReferenceDepth Code = "grant_ceiling_reference_depth_exceeded"
	// CodeSourceDuplicate: two sources of one block have the same id.
	CodeSourceDuplicate Code = "grant_ceiling_source_duplicate_id"
	// CodeMandatoryMissing: a block omits a source listed in
	// mandatory_sources.
	CodeMandatoryMissing Code = "grant_ceiling_mandatory_source_missing"
	// CodeMandatoryNonBinding: a mandatory source is present but resolves to
	// no level.
	CodeMandatoryNonBinding Code = "grant_ceiling_mandatory_source_non_binding"
	// CodeNoBindingSource: a grant_ceiling is declared and no source
	// resolves to a level.
	CodeNoBindingSource Code = "grant_ceiling_no_binding_source"
	// CodeTooManySources: a block or a request has more than MaxSources
	// sources.
	CodeTooManySources Code = "grant_ceiling_too_many_sources"
	// CodeCeilingUndeclared: the manifest declares a scale and a task type
	// declares neither authority_level nor grant_ceiling. The word is the
	// spec's (SPEC.md:1484).
	CodeCeilingUndeclared Code = "authority_ceiling_undeclared"
)

// Codes for the §4.17 permission and its cap.
const (
	// CodePermissionUnknown: an authority value is not initiative,
	// requires_approval or denied.
	CodePermissionUnknown Code = "authority_permission_unknown"
	// CodeActionUndeclared: a custom action has no declared value.
	CodeActionUndeclared Code = "authority_action_undeclared"
	// CodeCapUndefined: the capping table of §3.13 has no value for the
	// level: the level is not one of its five rows, or the scale is not the
	// fixed scale the table is written for.
	CodeCapUndefined Code = "authority_cap_undefined"
	// CodeNoAuthority: the effective authority level is none.
	CodeNoAuthority Code = "authority_none"
)

// Codes for action_scope decisions (SPEC §4.3a, §4.3b).
const (
	// CodeScopeAllow: an allowlist entry matched and no deny entry did.
	CodeScopeAllow Code = "action_scope_allow_match"
	// CodeScopeDeny: a deny entry matched. The refusal is final.
	CodeScopeDeny Code = "action_scope_deny_match"
	// CodeScopeNoMatch: no entry matched.
	CodeScopeNoMatch Code = "action_scope_no_match"
	// CodeScopeAbsent: the unit declares no action_scope.
	CodeScopeAbsent Code = "action_scope_absent"
	// CodeScopeUnbounded: an inline playbook step has no allowlist and no
	// deny entry matched.
	CodeScopeUnbounded Code = "action_scope_unbounded"
	// CodeScopeDimensionUnknown: the attempt names no known dimension.
	CodeScopeDimensionUnknown Code = "action_scope_dimension_unknown"
	// CodeScopeTokenInvalid: the attempted token is empty or over
	// MaxTokenLength.
	CodeScopeTokenInvalid Code = "action_scope_token_invalid"
	// CodeScopePathNotCanonical: the attempted path, or a paths entry that
	// applies to it, is not in canonical form, so the two cannot be matched
	// safely.
	CodeScopePathNotCanonical Code = "action_scope_path_not_canonical"
	// CodeScopeLimit: a list has more than MaxPatterns entries or an entry
	// is over MaxPatternLength.
	CodeScopeLimit Code = "action_scope_limit_exceeded"
)

// Codes for action_scope.spend (SPEC §4.3a.1).
const (
	// CodeSpendUndeclared: the skill declares no spend.
	CodeSpendUndeclared Code = "spend_undeclared"
	// CodeSpendVendor: the vendor is not in allowed_vendors.
	CodeSpendVendor Code = "spend_vendor_not_allowed"
	// CodeSpendOverMax: the amount exceeds max_spend.
	CodeSpendOverMax Code = "spend_over_max"
	// CodeSpendCapUndeclared: spend declares no max_spend.
	CodeSpendCapUndeclared Code = "spend_cap_undeclared"
	// CodeSpendCurrency: the currency is not the declared currency.
	CodeSpendCurrency Code = "spend_currency_mismatch"
	// CodeSpendAmountInvalid: the amount or max_spend is negative, infinite
	// or not a number.
	CodeSpendAmountInvalid Code = "spend_amount_invalid"
)

// Codes for the eligibility grant (SPEC §4.3c).
const (
	// CodeEligibleWrongKind: load_eligible is declared on a kind other than
	// skill and playbook.
	CodeEligibleWrongKind Code = "load_eligible_wrong_kind"
	// CodeEligibleSkillNoScope: a skill declares load_eligible: true and no
	// action_scope.
	CodeEligibleSkillNoScope Code = "load_eligible_skill_without_action_scope"
	// CodeEligibleInlineStep: an eligible playbook has an inline step.
	CodeEligibleInlineStep Code = "load_eligible_playbook_inline_step"
	// CodeStepTargetIneligible: a step of an eligible playbook uses a unit
	// that is not eligible.
	CodeStepTargetIneligible Code = "playbook_step_target_ineligible"
	// CodeStepTargetIneligibleUnreachable: a step of an ineligible playbook
	// uses a unit that is not eligible.
	CodeStepTargetIneligibleUnreachable Code = "playbook_step_target_ineligible_unreachable"
	// CodeStepTargetNeverEligible: a step uses a unit of a kind that can
	// never be eligible (executable, service, unknown).
	CodeStepTargetNeverEligible Code = "playbook_step_target_never_eligible"
	// CodeStepTargetPlaybook: a step uses a playbook.
	CodeStepTargetPlaybook Code = "playbook_step_target_playbook"
	// CodeStepTargetNotSkill: a step uses a unit that is not a skill.
	CodeStepTargetNotSkill Code = "playbook_step_target_not_skill"
	// CodeStepTargetUnresolved: a step's uses names no declared unit.
	CodeStepTargetUnresolved Code = "playbook_step_target_unresolved"
	// CodeStepTargetComposed: a step uses a unit from a composed manifest;
	// its eligibility is unverified.
	CodeStepTargetComposed Code = "playbook_step_target_composed_unverified"
)

// Codes for escalation (SPEC §3.14).
const (
	// CodeRequestedLevelUnknown: the requested level is not on the scale.
	CodeRequestedLevelUnknown Code = "escalation_requested_level_unknown"
	// CodeNotGrantable: the effective level is none because of an error; a
	// grant cannot repair a manifest.
	CodeNotGrantable Code = "escalation_not_grantable"
	// CodeBindingNotGrantable: a source that holds the minimum is not a
	// grant_ceiling source, so no grant request can name it.
	CodeBindingNotGrantable Code = "escalation_binding_source_not_grantable"
	// CodeNoCeilingDeclared marks a LevelCheck whose outcome is
	// within_ceiling because nothing that applies declares a ceiling. It is
	// not a refusal, and not a grant of the requested level either.
	CodeNoCeilingDeclared Code = "escalation_no_ceiling_declared"
	// CodeGrantUnknownSource: a grant names a source the grant_ceiling does
	// not have.
	CodeGrantUnknownSource Code = "grant_unknown_source"
	// CodeGrantUnknownLevel: a grant names a level that is not on the scale.
	CodeGrantUnknownLevel Code = "grant_unknown_level"
)

// Severity is how the spec classes a diagnostic.
type Severity string

const (
	// SeverityError marks what the spec calls a manifest error, and every
	// condition that makes the result none.
	SeverityError Severity = "error"
	// SeverityWarning marks what the spec asks a validator to warn about.
	SeverityWarning Severity = "warning"
)

// Diagnostic is one finding of an evaluation or a check.
type Diagnostic struct {
	// Code identifies the finding.
	Code Code
	// Severity is the spec's class for it.
	Severity Severity
	// Subject names what the finding is about: a source id, an entity id,
	// a step id. It is empty when the finding is about the whole input.
	Subject string
}
