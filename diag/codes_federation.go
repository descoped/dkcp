package diag

// Codes of the federation package, on the diagnostics of a source it read.
const (
	// FederationCompositionNotRead (warning): a manifest that was read
	// through a manifests entry includes others (SPEC §3.11), and federation
	// does not read them. The units of the source are the ones the file
	// declares itself, so units its author published are missing.
	FederationCompositionNotRead Code = "federation_composition_not_read"
	// GovernedAttestationWeaker (warning): a manifest that is declared with
	// the relationship governs, or with one that is not known, passes its
	// trust.agent_requirements on (propagate_to_governed), and the manifest
	// that declares it asks for less attestation: it does not require one, or
	// accepts a provider, an attestation_url or an attestation_jwks that the
	// governing manifest does not (C21, SPEC.md:4798-4803, finding FD36).
	GovernedAttestationWeaker Code = "governed_attestation_weaker"
)
