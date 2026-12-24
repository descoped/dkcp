package governance

// Code is the stable identifier of a diagnostic, a refusal or the reason for
// a decision. Tests and other programs match on codes.
type Code string

// Codes for the authority scale (SPEC §3.13).
const (
	// CodeScaleUndeclared: a level is declared, but the manifest has no
	// authority_level_scale, so levels cannot be ranked.
	CodeScaleUndeclared Code = "authority_scale_undeclared"
	// CodeScaleEmpty: authority_level_scale is declared with no levels.
	CodeScaleEmpty Code = "authority_scale_empty"
	// CodeScaleInvalidLevel: authority_level_scale contains an empty name, or an
	// entry that is not a string, which a caller passes as an empty name.
	CodeScaleInvalidLevel Code = "authority_scale_invalid_level"
	// CodeScaleDuplicateLevel: authority_level_scale names a level twice, so
	// it is not a total order.
	CodeScaleDuplicateLevel Code = "authority_scale_duplicate_level"
	// CodeScaleTooLong: authority_level_scale has more than 32 levels
	// (MaxScaleLevels).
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
	// CodeReferenceUnknown: a reference names an undeclared entity.
	CodeReferenceUnknown Code = "grant_ceiling_reference_unknown"
	// CodeReferenceAmbiguous: an id is declared more than once in its
	// collection, so references to it are ambiguous. The code is reported even
	// if no reference uses the id: an error for a task type or an agent, a
	// warning for a unit, which SPEC.md:3678 does not reject.
	CodeReferenceAmbiguous Code = "grant_ceiling_reference_ambiguous"
	// CodeReferenceCycle: the references form a cycle.
	CodeReferenceCycle Code = "grant_ceiling_reference_cycle"
	// CodeReferenceDepth: a reference chain exceeds 8 references (MaxRefDepth).
	CodeReferenceDepth Code = "grant_ceiling_reference_depth_exceeded"
	// CodeSourceDuplicate: two sources of one grant_ceiling have the same id.
	CodeSourceDuplicate Code = "grant_ceiling_source_duplicate_id"
	// CodeMandatoryMissing: a grant_ceiling lacks a source that
	// mandatory_sources lists.
	CodeMandatoryMissing Code = "grant_ceiling_mandatory_source_missing"
	// CodeMandatoryNonBinding: a mandatory source is present but resolves to
	// no level.
	CodeMandatoryNonBinding Code = "grant_ceiling_mandatory_source_non_binding"
	// CodeNoBindingSource: a grant_ceiling is declared without source errors,
	// and none of its sources resolves to a level.
	CodeNoBindingSource Code = "grant_ceiling_no_binding_source"
	// CodeCeilingUnreadable: part of a grant_ceiling cannot be read: the block,
	// its list of sources, a source or its id, or its mandatory_sources.
	CodeCeilingUnreadable Code = "grant_ceiling_unreadable"
	// CodeEntityUnreadable: an entry or an id in the units, task types or agents
	// of the manifest cannot be read, so an entity that sets a ceiling may be
	// missing. The subject is the kind of the entity.
	CodeEntityUnreadable Code = "authority_entity_unreadable"
	// CodeTooManySources: a grant_ceiling or a request has more than 256 sources
	// (MaxSources), or the mandatory_sources lists of the manifest contain more
	// than MaxSources distinct ids, which no grant_ceiling could hold.
	CodeTooManySources Code = "grant_ceiling_too_many_sources"
	// CodeTooManyEntities: the declarations have more than 100,000 units, task
	// types and agents in total (MaxEntities).
	CodeTooManyEntities Code = "authority_entities_limit_exceeded"
	// CodeNotChecked: the declarations were not created by Check, for example a
	// zero Checked value, so the manifest is unchecked. No request on them has
	// any authority.
	CodeNotChecked Code = "authority_declarations_not_checked"
	// CodeCeilingUndeclared: the manifest declares a scale, and a task type
	// declares neither authority_level nor grant_ceiling. The specification
	// defines the code (SPEC.md:1484).
	CodeCeilingUndeclared Code = "authority_ceiling_undeclared"
)

// Codes for the §4.17 permission and its cap.
const (
	// CodePermissionUnknown: an authority value is not initiative,
	// requires_approval or denied.
	CodePermissionUnknown Code = "authority_permission_unknown"
	// CodeActionUndeclared: a custom action has no declared authority value.
	CodeActionUndeclared Code = "authority_action_undeclared"
	// CodeCapUndefined: the capping table of §3.13 has no value for the level:
	// the level is not one of its five rows, or the scale is not the fixed scale
	// of the table.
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
	// CodeScopeDimensionUnknown: the attempt uses an unknown dimension.
	CodeScopeDimensionUnknown Code = "action_scope_dimension_unknown"
	// CodeScopeTokenInvalid: the attempted token is empty or exceeds 4,096 bytes
	// (MaxTokenLength).
	CodeScopeTokenInvalid Code = "action_scope_token_invalid"
	// CodeScopePathNotCanonical: the attempted path, or a paths entry that
	// applies to it, is not in canonical form, so matching is not safe.
	CodeScopePathNotCanonical Code = "action_scope_path_not_canonical"
	// CodeScopeLimit: a list has more than 128 entries (MaxPatterns), or an
	// entry exceeds 256 bytes (MaxPatternLength).
	CodeScopeLimit Code = "action_scope_limit_exceeded"
	// CodeScopeUnreadable: a list of an action_scope or of its deny block cannot
	// be read in full.
	CodeScopeUnreadable Code = "action_scope_unreadable"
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
	// CodeSpendCurrency: the currency differs from the declared currency.
	CodeSpendCurrency Code = "spend_currency_mismatch"
	// CodeSpendLimit: allowed_vendors has more than 256 entries (MaxVendors). It
	// is not read.
	CodeSpendLimit Code = "spend_vendors_limit_exceeded"
	// CodeSpendAmountInvalid: the amount or max_spend is negative, infinite
	// or not a number.
	CodeSpendAmountInvalid Code = "spend_amount_invalid"
)

// Codes for the eligibility grant (SPEC §4.3c).
const (
	// CodeEligibleWrongKind: load_eligible is declared on a unit that is not a
	// skill or a playbook.
	CodeEligibleWrongKind Code = "load_eligible_wrong_kind"
	// CodeEligibleSkillNoScope: a skill declares load_eligible: true and no
	// action_scope.
	CodeEligibleSkillNoScope Code = "load_eligible_skill_without_action_scope"
	// CodeUnitNotEligible: the unit has no eligibility grant, so it is not
	// enacted.
	CodeUnitNotEligible Code = "unit_not_eligible"
	// CodeEligibleInlineStep: an eligible playbook has an inline step.
	CodeEligibleInlineStep Code = "load_eligible_playbook_inline_step"
	// CodeStepTargetIneligible: a step of an eligible playbook uses an
	// ineligible unit.
	CodeStepTargetIneligible Code = "playbook_step_target_ineligible"
	// CodeStepTargetIneligibleUnreachable: a step of an ineligible playbook uses
	// an ineligible unit.
	CodeStepTargetIneligibleUnreachable Code = "playbook_step_target_ineligible_unreachable"
	// CodeStepTargetNeverEligible: a step uses a unit of a kind that can
	// never be eligible (executable, service, unknown).
	CodeStepTargetNeverEligible Code = "playbook_step_target_never_eligible"
	// CodeStepTargetPlaybook: a step uses a playbook.
	CodeStepTargetPlaybook Code = "playbook_step_target_playbook"
	// CodeStepTargetNotSkill: a step uses a unit that is not a skill.
	CodeStepTargetNotSkill Code = "playbook_step_target_not_skill"
	// CodeStepTargetUnresolved: the uses field of a step refers to an undeclared
	// unit.
	CodeStepTargetUnresolved Code = "playbook_step_target_unresolved"
	// CodeStepTargetComposed: a step uses a unit from a composed manifest. The
	// eligibility of the unit is unverified.
	CodeStepTargetComposed Code = "playbook_step_target_composed_unverified"
)

// Codes for escalation (SPEC §3.14).
const (
	// CodeRequestedLevelUnknown: the requested level is not on the scale.
	CodeRequestedLevelUnknown Code = "escalation_requested_level_unknown"
	// CodeNotGrantable: the effective level is none because of an error, and a
	// grant cannot correct a manifest. The code also applies to a result that
	// Evaluate did not return.
	CodeNotGrantable Code = "escalation_not_grantable"
	// CodeScaleMismatch: the result was evaluated on a different scale than the
	// scale of the requested level.
	CodeScaleMismatch Code = "escalation_scale_mismatch"
	// CodeRequestNotAbove: the level of a grant request does not exceed the
	// current level, or the current level is not on the scale.
	CodeRequestNotAbove Code = "escalation_requested_level_not_above_current"
	// CodeTriggerUnknown: a trigger is not in the vocabulary.
	CodeTriggerUnknown Code = "escalation_trigger_unknown"
	// CodeGrantScopeUnknown: a grant_scope is not in the vocabulary.
	CodeGrantScopeUnknown Code = "grant_scope_unknown"
	// CodeGrantScopeNotSingleUse: a confidence_below_threshold grant is not
	// single_use.
	CodeGrantScopeNotSingleUse Code = "grant_scope_not_single_use"
	// CodeBindingNotGrantable: a source that holds the minimum level is not a
	// grant_ceiling source, so a grant request cannot name it.
	CodeBindingNotGrantable Code = "escalation_binding_source_not_grantable"
	// CodeNoCeilingDeclared: the outcome of a LevelCheck is within_ceiling,
	// because no applicable declaration sets a ceiling. The code is not a
	// refusal, and it does not grant the requested level.
	CodeNoCeilingDeclared Code = "escalation_no_ceiling_declared"
	// CodeGrantUnknownSource: a grant names a source that is not in the root
	// grant_ceiling. Without a root grant_ceiling, every source is unknown.
	CodeGrantUnknownSource Code = "grant_unknown_source"
	// CodeGrantNoSource: a grant names no source, so it has no effect.
	CodeGrantNoSource Code = "grant_without_source"
	// CodeGrantUnknownLevel: a grant names a level that is not on the scale.
	CodeGrantUnknownLevel Code = "grant_unknown_level"
)

// Codes for the steps of a playbook and their depends_on graph (SPEC §4.3b).
// The first group makes the graph unusable.
const (
	// CodeStepsEmpty: a playbook declares no steps, or an empty list.
	CodeStepsEmpty Code = "playbook_steps_empty"
	// CodeStepsLimit: a playbook has more than 512 steps (MaxSteps).
	CodeStepsLimit Code = "playbook_steps_limit_exceeded"
	// CodeStepIDEmpty: a step has no id, or an empty one.
	CodeStepIDEmpty Code = "playbook_step_id_empty"
	// CodeStepIDTooLong: a step id exceeds 256 bytes (MaxStepIDLength).
	CodeStepIDTooLong Code = "playbook_step_id_too_long"
	// CodeStepIDDuplicate: two steps of one playbook have the same id.
	CodeStepIDDuplicate Code = "playbook_step_id_duplicate"
	// CodeStepDependsOnLimit: a depends_on list has more than 64 entries
	// (MaxStepDependencies).
	CodeStepDependsOnLimit Code = "playbook_step_depends_on_limit_exceeded"
	// CodeStepDependsOnUnknown: a depends_on list names an undeclared step.
	CodeStepDependsOnUnknown Code = "playbook_step_depends_on_unknown"
	// CodeStepEscalationLimit: a step has more than 16 escalation triggers
	// (MaxStepTriggers).
	CodeStepEscalationLimit Code = "playbook_step_escalation_limit_exceeded"
	// CodeStepsCycle: the depends_on graph has a cycle. A step that depends on
	// itself counts as a cycle.
	CodeStepsCycle Code = "playbook_steps_cycle"

	// CodeStepNoUsesNoAction: a step declares neither uses nor action.
	CodeStepNoUsesNoAction Code = "playbook_step_neither_uses_nor_action"
	// CodeStepUsesAndAction: a step declares both uses and action. The used unit
	// takes precedence; the action serves as a description.
	CodeStepUsesAndAction Code = "playbook_step_uses_and_action"
	// CodeStepIDNonStandard: a step id does not match the pattern of a unit id.
	CodeStepIDNonStandard Code = "playbook_step_id_nonstandard"
	// CodeStepDependsOnDuplicate: a depends_on list names a step twice. The
	// second entry is dropped.
	CodeStepDependsOnDuplicate Code = "playbook_step_depends_on_duplicate"
	// CodeStepDependsOnLater: a step depends on a step declared after it, so the
	// declaration order is not a valid enactment order.
	CodeStepDependsOnLater Code = "playbook_step_depends_on_later_step"
	// CodeStepDefaultSkipsBranch: a step without depends_on follows a step that
	// declares one, and does not wait for an earlier step without dependents.
	// The default dependency is the previous step only.
	CodeStepDefaultSkipsBranch Code = "playbook_step_default_skips_branch"
	// CodeStepOnFailureUnknown: on_failure is not abort, continue or escalate.
	// It is treated as abort.
	CodeStepOnFailureUnknown Code = "playbook_step_on_failure_unknown"
	// CodeStepEscalationUnknown: an escalation trigger is not in the vocabulary
	// of §3.14. It is treated as a trigger that always fires.
	CodeStepEscalationUnknown Code = "playbook_step_escalation_unknown"
	// CodeStepTimeoutInvalid: the timeout is not an ISO 8601 duration. The step
	// cannot be enacted.
	CodeStepTimeoutInvalid Code = "playbook_step_timeout_invalid"
	// CodeStepNoSuccessCondition: a step declares no success_condition, so
	// normal termination completes it.
	CodeStepNoSuccessCondition Code = "playbook_step_success_condition_absent"
	// CodeStepContinueHasDependents: other steps depend on a step with
	// on_failure: continue, explicitly or through the default depends_on. If the
	// step fails, they are never enacted.
	CodeStepContinueHasDependents Code = "playbook_step_continue_has_dependents"
)

// Codes for a playbook as a whole and for what its steps use.
const (
	// CodeStepsOnOtherKind: steps are declared on a unit that is not a
	// playbook. They are not enacted.
	CodeStepsOnOtherKind Code = "playbook_steps_on_other_kind"
	// CodePlaybookNotEligible: the playbook has no eligibility grant, so none of
	// its steps may be enacted.
	CodePlaybookNotEligible Code = "playbook_not_eligible"
	// CodePlaybookNotEnactable: another step of the playbook can never be
	// enacted, so the playbook cannot be enacted as written and none of its
	// steps is started.
	CodePlaybookNotEnactable Code = "playbook_not_enactable"
	// CodePlanNotChecked: the plan was not created by CheckPlaybook, for example
	// a zero Plan, so it is unchecked. None of its steps is enacted.
	CodePlanNotChecked Code = "playbook_plan_not_checked"
	// CodePlaybookScopeUnverified: the playbook declares an action_scope, and
	// the union of the scopes of its steps cannot be computed. The declaration
	// is not checked.
	CodePlaybookScopeUnverified Code = "playbook_action_scope_unverified"
	// CodePlaybookScopeExceedsUnion: an entry in the declared action_scope of
	// the playbook is not in the scope of any unit that its steps use.
	CodePlaybookScopeExceedsUnion Code = "playbook_action_scope_exceeds_union"
	// CodeStepLevelOmitted: a step declares no authority_level, and the
	// action_scope of the unit it uses has allow entries.
	CodeStepLevelOmitted Code = "playbook_step_authority_level_omitted"
	// CodeStepSelfNullified: on one dimension, the effective deny of the step
	// contains every entry that the used unit allows.
	CodeStepSelfNullified Code = "playbook_step_scope_self_nullified"
	// CodeNestingCycle: playbooks use each other in a cycle. A playbook that
	// uses itself counts as a cycle.
	CodeNestingCycle Code = "playbook_nesting_cycle"
	// CodeNestingLimit: the nesting check received more than 4,096 playbooks
	// (MaxPlaybooks).
	CodeNestingLimit Code = "playbook_nesting_limit_exceeded"
)

// Codes for a run of a playbook.
const (
	// CodeRunUnknownStep: a record or a request names a step that is not in the
	// playbook.
	CodeRunUnknownStep Code = "playbook_run_unknown_step"
	// CodeRunDuplicateRecord: two records name the same step.
	CodeRunDuplicateRecord Code = "playbook_run_duplicate_record"
	// CodeRunRecordInvalid: a record contains a value outside the vocabulary, a
	// grant request that is invalid for the state of the step, or a cancelled or
	// superseded step in a run that did not abort.
	CodeRunRecordInvalid Code = "playbook_run_record_invalid"
	// CodeRunDependencyViolated: a record shows that a step was enacted before
	// all of its dependencies completed successfully.
	CodeRunDependencyViolated Code = "playbook_run_dependency_violated"
	// CodeRunEnactedWithoutGrant: a record shows that a step was enacted while
	// its grant request was pending, denied or expired.
	CodeRunEnactedWithoutGrant Code = "playbook_run_enacted_without_grant"
	// CodeRunNotSequential: the caller declares the run as sequential, and a
	// record shows that a step started before an earlier step in the enactment
	// order was settled (SPEC.md:2015-2016).
	CodeRunNotSequential Code = "playbook_run_not_sequential"
	// CodeRunAborted: the run aborted. No further step may start.
	CodeRunAborted Code = "playbook_run_aborted"

	// CodeStepDependencyNotComplete: a dependency of the step has not completed:
	// it has not started, is running, or will be enacted again.
	CodeStepDependencyNotComplete Code = "playbook_step_dependency_not_complete"
	// CodeStepDependencyFailed: a dependency of the step failed with on_failure:
	// continue.
	CodeStepDependencyFailed Code = "playbook_step_dependency_failed"
	// CodeStepDependencyBlocked: a dependency of the step can no longer be
	// enacted.
	CodeStepDependencyBlocked Code = "playbook_step_dependency_blocked"
	// CodeStepDependencyNotEvaluated: a dependency of the step terminated
	// normally, and its success_condition was not evaluated.
	CodeStepDependencyNotEvaluated Code = "playbook_step_dependency_not_evaluated"
	// CodeStepDependencySuspended: a dependency of the step is waiting for a
	// grant.
	CodeStepDependencySuspended Code = "playbook_step_dependency_suspended"
	// CodeStepNotNext: the run is sequential, and another step precedes this
	// step.
	CodeStepNotNext Code = "playbook_step_not_next"

	// CodeStepNotEvaluated: the step terminated normally and its
	// success_condition was not evaluated.
	CodeStepNotEvaluated Code = "playbook_step_success_condition_not_evaluated"
	// CodeStepGrantRequired: the step failed with on_failure: escalate, and no
	// grant request is recorded.
	CodeStepGrantRequired Code = "playbook_step_grant_required"
	// CodeStepGrantPending: the grant request of the step is pending.
	CodeStepGrantPending Code = "playbook_step_grant_pending"
	// CodeStepGrantRefused: the grant request of the step was denied or expired,
	// which aborts the run.
	CodeStepGrantRefused Code = "playbook_step_grant_refused"
	// CodeStepReenactGranted: the step failed with on_failure: escalate, and the
	// grant request was granted. The step may be enacted again.
	CodeStepReenactGranted Code = "playbook_step_reenactment_granted"
	// CodeStepInFlightAtAbort: the step was running when the run aborted. Cancel
	// the step, or let it finish and record it as superseded.
	CodeStepInFlightAtAbort Code = "playbook_step_in_flight_at_abort"

	// CodeStepCompleted: the step completed successfully and cannot be enacted
	// again.
	CodeStepCompleted Code = "playbook_step_completed"
	// CodeStepRunning: the step is running, so it cannot be enacted now.
	CodeStepRunning Code = "playbook_step_running"
	// CodeStepFailed: the step failed and cannot be enacted.
	CodeStepFailed Code = "playbook_step_failed"
	// CodeStepBlocked: the step can no longer be enacted in this run.
	CodeStepBlocked Code = "playbook_step_blocked"
	// CodeStepEscalation: an escalation trigger of the step fires. The step
	// requires a grant request before it is enacted.
	CodeStepEscalation Code = "playbook_step_escalation_required"
	// CodeStepAttemptsLimit: a decision was requested for more than 256 attempts
	// (MaxAttempts).
	CodeStepAttemptsLimit Code = "playbook_step_attempts_limit_exceeded"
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
