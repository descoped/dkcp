package diag

// Codes of the federation package, on the diagnostics of a source it read.
const (
	// FederationCompositionNotRead (warning): a manifest read through a
	// manifests entry includes other manifests (SPEC §3.11), and federation does
	// not read them. The source has only the units that the file declares
	// itself; the units of its includes are missing.
	FederationCompositionNotRead Code = "federation_composition_not_read"
	// GovernedAttestationWeaker (warning): the declaring manifest has weaker
	// attestation requirements than a manifest that governs it. The governing
	// manifest is declared with the relationship governs or an unknown one, and
	// propagates its trust.agent_requirements (propagate_to_governed). Weaker
	// means that the declaring manifest does not require attestation, or accepts
	// a provider, an attestation_url or an attestation_jwks that the governing
	// manifest does not (C21, SPEC.md:4798-4803, finding FD36).
	GovernedAttestationWeaker Code = "governed_attestation_weaker"
)
