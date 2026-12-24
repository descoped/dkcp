package diag

// Codes of the render package. The first group refuses the whole render: no output exists. The second group says
// why one unit is rendered as a pointer, with load_eligible false. A pointer can also carry a code of the trust,
// the integrity or the document packages, such as kind_never_served or content_hash_mismatch.
const (
	// RenderTierFailed (error): the trust tier of the manifest is failed, so nothing is emitted (SPEC §16.1, C2).
	RenderTierFailed Code = "render_tier_failed"
	// RenderDecisionMismatch (error): the trust decision was not made for the manifest that is to be rendered.
	RenderDecisionMismatch Code = "render_decision_mismatch"
	// RenderManifestInvalid (error): the list of units is not a list, or an entry of it is not a mapping, so not
	// every unit is known.
	RenderManifestInvalid Code = "render_manifest_invalid"
	// RenderCompositionUnresolved (error): the manifest has a composition block and no resolved composition of
	// exactly these bytes was given (SPEC §16.5, C15).
	RenderCompositionUnresolved Code = "render_composition_unresolved"
	// RenderOptionInvalid (error): an option of the render cannot be read, such as an instant that is no date or
	// a sensitivity ceiling that is no level.
	RenderOptionInvalid Code = "render_option_invalid"
	// RenderTooLarge (error): the output is larger than the limit.
	RenderTooLarge Code = "render_too_large"
	// RenderHashBudgetExceeded (error): checking the declared content hashes reads more bytes or directory entries
	// than the limit.
	RenderHashBudgetExceeded Code = "render_hash_budget_exceeded"
	// RenderCancelled (error): the context of the render ended before every unit was judged.
	RenderCancelled Code = "render_cancelled"

	// UnitTierBelowTrusted (info): the manifest is not trusted, so no unit is eligible for standing context
	// (SPEC §16.2).
	UnitTierBelowTrusted Code = "unit_tier_below_trusted"
	// UnitHashRequired (info): eligibility needs a verified content hash and the unit declares none (SPEC
	// §4.21.2, C14).
	UnitHashRequired Code = "unit_hash_required"
	// UnitReadDenied (info): the author lets no agent load the content: authority.read is denied, indexing is none
	// or denies read, or delegation.max_depth is 0; or one of these fields cannot be read (SPEC §4.17, §4.6c, §3.4).
	// The MCP server refuses the content with the same code.
	UnitReadDenied Code = "unit_read_denied"
	// UnitApprovalRequired (info): a person must approve before an agent loads the content, and no operator stated
	// that one did: authority.read is requires_approval, delegation.human_in_the_loop.required is true, or the
	// restriction human-approval-required is there; or one of these fields cannot be read (SPEC §4.17, §3.4, §3.5).
	// The MCP server refuses the content with the same code.
	UnitApprovalRequired Code = "unit_approval_required"
	// UnitRestrictionNotCleared (info): the unit has a processing restriction, such as no-external-llm, and no
	// operator stated that the environment respects it; or the list of restrictions cannot be read (SPEC §3.5,
	// §14.1). The MCP server refuses the content with the same code.
	UnitRestrictionNotCleared Code = "unit_restriction_not_cleared"
	// UnitDeprecated (info): the unit is deprecated, or its deprecated field cannot be read (SPEC §4.13).
	UnitDeprecated Code = "unit_deprecated"
	// UnitOutsideValidity (info): the unit is not valid at the instant of the render, or its validity window
	// cannot be read (SPEC §4.22).
	UnitOutsideValidity Code = "unit_outside_validity"
	// UnitValidityNotJudged (info): the unit, or the unit that supersedes it, has a validity window and the
	// render was given no instant.
	UnitValidityNotJudged Code = "unit_validity_not_judged"
	// UnitSuperseded (info): the unit that this unit names in superseded_by is active, or the name cannot be read
	// (SPEC §4.22).
	UnitSuperseded Code = "unit_superseded"
	// UnitSensitivityNotCleared (info): the unit is confidential or restricted, or its sensitivity cannot be
	// read, and the consumer set no sensitivity ceiling that admits it (SPEC §4.12).
	UnitSensitivityNotCleared Code = "unit_sensitivity_not_cleared"
	// UnitIncludeUnverified (info): the unit comes from an included manifest whose bytes are not pinned by a
	// verified hash or signer (SPEC §3.11, C17).
	UnitIncludeUnverified Code = "unit_include_unverified"
	// UnitIncludeGrant (info): the unit is a skill or a playbook of an included manifest; a grant counts only in
	// the manifest that is signed.
	UnitIncludeGrant Code = "unit_include_grant"
	// UnitHeldForReview (info): a field of the unit was quarantined, or its id could not be rendered, so a person
	// has to look at the unit first (SPEC §16.3).
	UnitHeldForReview Code = "unit_held_for_review"
)
