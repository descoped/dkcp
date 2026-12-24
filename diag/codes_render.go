package diag

// Codes of the render package. The first group refuses the whole render: no output exists. The second group says
// why one unit is rendered as a pointer, with load_eligible false. A pointer can also carry a code of the trust,
// the integrity or the document packages, such as kind_never_served or content_hash_mismatch.
const (
	// RenderTierFailed (error): the trust tier of the manifest is failed.
	// Nothing is rendered (SPEC §16.1, C2).
	RenderTierFailed Code = "render_tier_failed"
	// RenderDecisionMismatch (error): the trust decision was made for another
	// manifest than the one to render.
	RenderDecisionMismatch Code = "render_decision_mismatch"
	// RenderManifestInvalid (error): the units value is not a list, or an entry
	// is not a mapping, so the list of units is incomplete.
	RenderManifestInvalid Code = "render_manifest_invalid"
	// RenderCompositionUnresolved (error): the manifest has a composition block,
	// and no resolved composition of exactly these bytes was given (SPEC §16.5,
	// C15).
	RenderCompositionUnresolved Code = "render_composition_unresolved"
	// RenderOptionInvalid (error): a render option has an invalid value, such as
	// an evaluation time that is not a date, an unknown sensitivity level as the
	// ceiling, or an approved unit id that is not in the render.
	RenderOptionInvalid Code = "render_option_invalid"
	// RenderTooLarge (error): the output exceeds the size limit (default 16
	// MiB).
	RenderTooLarge Code = "render_too_large"
	// RenderHashBudgetExceeded (error): verification of the declared content
	// hashes exceeds the limit on bytes or directory entries.
	RenderHashBudgetExceeded Code = "render_hash_budget_exceeded"
	// RenderCancelled (error): the context of the render ended before every unit
	// was evaluated.
	RenderCancelled Code = "render_cancelled"

	// UnitTierBelowTrusted (info): the trust tier of the manifest is below
	// trusted, so no unit is eligible for standing context (SPEC §16.2).
	UnitTierBelowTrusted Code = "unit_tier_below_trusted"
	// UnitHashRequired (info): eligibility requires a verified content hash, and
	// the unit declares none (SPEC §4.21.2, C14). The MCP server refuses the
	// content of a unit from a local mirror with the same code.
	UnitHashRequired Code = "unit_hash_required"
	// UnitReadDenied (info): the manifest denies agents access to the content:
	// authority.read is denied, indexing is none or denies read, or
	// delegation.max_depth is 0; or one of these fields cannot be read (SPEC
	// §4.17, §4.6c, §3.4). The MCP server refuses the content with the same
	// code.
	UnitReadDenied Code = "unit_read_denied"
	// UnitApprovalRequired (info): loading the content requires human approval,
	// and the operator has not confirmed it: authority.read is
	// requires_approval, delegation.human_in_the_loop.required is true, or the
	// restriction human-approval-required is set; or one of these fields cannot
	// be read (SPEC §4.17, §3.4, §3.5). The MCP server refuses the content with
	// the same code.
	UnitApprovalRequired Code = "unit_approval_required"
	// UnitRestrictionNotCleared (info): the unit has a processing restriction,
	// such as no-external-llm, and the operator has not confirmed that the
	// environment respects it; or the list of restrictions cannot be read (SPEC
	// §3.5, §14.1). The MCP server refuses the content with the same code.
	UnitRestrictionNotCleared Code = "unit_restriction_not_cleared"
	// UnitDeprecated (info): the unit is deprecated, or its deprecated field cannot be read (SPEC §4.13).
	UnitDeprecated Code = "unit_deprecated"
	// UnitOutsideValidity (info): the evaluation time is outside the validity
	// window of the unit, or the window cannot be read (SPEC §4.22).
	UnitOutsideValidity Code = "unit_outside_validity"
	// UnitValidityNotJudged (info): the unit, or the unit that supersedes it,
	// has a validity window, and the render has no evaluation time.
	UnitValidityNotJudged Code = "unit_validity_not_judged"
	// UnitSuperseded (info): the unit that superseded_by refers to is active, or
	// superseded_by cannot be read (SPEC §4.22).
	UnitSuperseded Code = "unit_superseded"
	// UnitSensitivityNotCleared (info): the sensitivity of the unit is
	// confidential, restricted or unreadable, and no configured sensitivity
	// ceiling admits it (SPEC §4.12).
	UnitSensitivityNotCleared Code = "unit_sensitivity_not_cleared"
	// UnitIncludeUnverified (info): the unit is from an included manifest that
	// is not pinned by a verified hash or signer (SPEC §3.11, C17).
	UnitIncludeUnverified Code = "unit_include_unverified"
	// UnitIncludeGrant (info): the unit is a skill or a playbook of an included
	// manifest. An eligibility grant counts only in the signed manifest.
	UnitIncludeGrant Code = "unit_include_grant"
	// UnitHeldForReview (info): a field of the unit was quarantined, or its id
	// could not be rendered. The unit requires human review (SPEC §16.3).
	UnitHeldForReview Code = "unit_held_for_review"
)
