package diag

// Codes of the federation package, on the diagnostics of a source it read.
const (
	// FederationCompositionNotRead (warning): a manifest that was read
	// through a manifests entry includes others (SPEC §3.11), and federation
	// does not read them. The units of the source are the ones the file
	// declares itself, so units its author published are missing.
	FederationCompositionNotRead Code = "federation_composition_not_read"
)
