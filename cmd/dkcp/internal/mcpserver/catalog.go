package mcpserver

import (
	"context"
	"errors"
	"time"

	"github.com/descoped/dkcp/manifest"
)

// Catalog is the port between the server and the rest of dkcp: the parser,
// the trust verdict, the query engine and the confined file access. The
// server reads everything it serves through it.
//
// The server calls Manifests and Units once, when it is built, and keeps the
// answer. It calls Search and Read on requests. An implementation must be
// safe for concurrent use.
type Catalog interface {
	// Manifests returns the manifests to serve. The first is the primary
	// manifest; the others are federation sources loaded from a local mirror.
	// No two have the same id, and each source has one entry in the primary
	// manifest's manifests block. The server does not serve a manifest that
	// breaks this.
	Manifests(ctx context.Context) ([]Manifest, error)

	// Units returns the units of the manifest with the given id, in
	// declaration order, with the root defaults merged into each unit. No two
	// units have the same id: a duplicate is resolved before (the first wins).
	// The server does not serve a manifest that has an id twice, because Read
	// names a unit by its id.
	Units(ctx context.Context, manifestID string) ([]Unit, error)

	// Search runs the query of SPEC.md §15 over req.Candidates and nothing
	// else. The server has already passed every candidate through its gates.
	//
	// An error that the client caused is returned as an *Error with a code;
	// any other error is reported to the client as an internal error. The
	// client gets the code; the message goes to the server's log.
	//
	// The server shows of the response only what it can check against its own
	// unit list (see gate.checkResult).
	Search(ctx context.Context, req SearchRequest) (SearchResponse, error)

	// Read returns the bytes of a unit's file, read through the root of the
	// manifest's directory. It returns ErrTooLarge when the file is larger
	// than limit bytes, ErrOutsideRoot when the path leaves the manifest's
	// directory, and ErrNoContent when there is no regular file at the path. For
	// any other refusal it returns an *Error: the client gets the code when it
	// is one of dkcp's codes, with a message of the server; Message goes to
	// the log. Every other error is content_unavailable to the client.
	Read(ctx context.Context, ref UnitRef, limit int64) (Content, error)
}

// Errors a Catalog returns from Read. The server maps each to a refusal code.
var (
	// ErrTooLarge means the unit's file is larger than the limit given to Read.
	ErrTooLarge = errors.New("the unit content exceeds the size limit")
	// ErrOutsideRoot means the unit's path leaves the manifest's directory,
	// by its text or through a symbolic link.
	ErrOutsideRoot = errors.New("the unit path is outside the manifest directory")
	// ErrNoContent means there is no regular file at the unit's path.
	ErrNoContent = errors.New("the unit has no readable file")
)

// Error is an error with a stable code that the server shows to the client,
// such as temporal_query_conflict. The code is lower-case letters, digits,
// "_", "-" and ".". Message is for the operator.
type Error struct {
	Code    string
	Message string
}

// Error implements the error interface. A nil *Error in an error value is a
// mistake of the catalog, and formatting it must not panic.
func (e *Error) Error() string {
	if e == nil {
		return "a nil *Error returned as an error"
	}
	return e.Code + ": " + e.Message
}

// Trust tiers of SPEC.md §16.2. Any other value is read as TierFailed.
const (
	TierTrusted  = "trusted"
	TierKnown    = "known"
	TierUnsigned = "unsigned"
	TierFailed   = "failed"
)

// Manifest describes one manifest the catalog serves.
type Manifest struct {
	// ID is empty for the primary manifest. For a federation source it is the
	// id of its entry in the primary manifest's manifests block, and it is
	// what a search result reports as source_manifest.
	ID string
	// Project, Version and KCPVersion are the manifest's root fields.
	Project    string
	Version    string
	KCPVersion string
	// Trust is the verdict on this manifest alone. Trust never passes from
	// one manifest to another.
	Trust Trust
	// Attestation is trust.agent_requirements, or nil when not declared.
	Attestation *Attestation
	// Floor is what a federation source requires of the primary manifest when
	// it governs it, or nil when it passes nothing on. The server applies it
	// while an entry with MayGovern has the manifest.
	Floor *Floor
	// Federation holds the entries of the manifests block, in declaration
	// order. The server reads it from the primary manifest only.
	Federation []FederationEntry
	// Relationships holds the entries of the relationships block.
	Relationships []Relationship
	// Warnings are what a client should know about the manifest as a whole,
	// such as units that are not loaded. They go to every client: one must
	// not depend on a unit that a gate can hide.
	Warnings []CatalogWarning
}

// CatalogWarning is a warning of the catalog that the server passes on. The
// client gets the code with the meaning that dkcp explain prints for it.
type CatalogWarning struct {
	Code string
	// Message is for the operator's log.
	Message string
	// Field is the field the warning is about, such as depends_on, or empty.
	// The server shows the names it knows (warningFields).
	Field string
	// Ref names the unit the warning is about, or the first when there are
	// several; its Unit is empty when there is none.
	Ref UnitRef
}

// Relationship is one entry of a manifest's relationships block.
type Relationship struct {
	From string
	To   string
	Type string
}

// Trust is the trust tier of a manifest with the reasons that produced it.
type Trust struct {
	// Tier is one of the Tier constants.
	Tier string
	// Reasons names every rule that raised, capped or failed the tier.
	Reasons []string
}

// Attestation is the trust.agent_requirements block of SPEC.md §3.2. The
// server returns it as data when it refuses a restricted unit. It never
// calls any of the addresses.
type Attestation struct {
	Required         bool
	TrustedProviders []string
	AttestationURL   string
	AttestationJWKS  string
}

// Floor is the attestation that a governing manifest requires for the
// restricted units of the primary manifest (C21). The server returns it as data
// and calls none of the addresses.
type Floor struct {
	Attestation
	// Weaker says what the primary manifest lacks, or is empty when it meets
	// the floor. The client sees it, so it holds no text of a manifest.
	Weaker string
}

// FederationEntry is one entry of the manifests block of SPEC.md §3.6.
type FederationEntry struct {
	ID           string
	URL          string
	Label        string
	Relationship string
	// MayGovern says that the source governs the primary manifest, or that its
	// relationship cannot be read, which must not remove a floor.
	MayGovern       bool
	HasLocalMirror  bool
	UpdateFrequency string
	VersionPin      string
	VersionPolicy   string
	// Temporal is the validity window of the source, or nil.
	Temporal *Temporal
	// Address is the url in the form in which two entries are compared: at any
	// date the first active entry with an address has the manifest, and the
	// others add nothing (SPEC.md:940-942). It is empty for an entry that was
	// not read, which takes the address from no other.
	Address string
	// Refusal is the code of why the catalog has no manifest for the entry
	// although it was asked for it, or empty. An answer then lacks the units of
	// the entry, and the server says so. The refusal of a manifest that the
	// catalog has is in its trust tier.
	Refusal string
}

// Temporal is a validity window of SPEC.md §4.22 and §3.6. The declared
// texts are kept for display; the server decides with the instants.
type Temporal struct {
	// ValidFrom, ValidUntil and SupersededBy are the declared values.
	ValidFrom    string
	ValidUntil   string
	SupersededBy string
	// NotBefore is the first instant of the window and NotAfter the last,
	// both inclusive. A bound declared as a date covers the whole UTC day:
	// NotBefore is its first instant and NotAfter its last. The zero time
	// means the window is open on that side.
	NotBefore time.Time
	NotAfter  time.Time
	// Invalid means a bound was declared and could not be read. Such a
	// window never holds, because a field that limits is read as its most
	// restrictive value. A declared text without its instant is read the
	// same way.
	Invalid bool
}

// Hash is a declared content_hash of SPEC.md §4.21.
type Hash struct {
	// Algorithm is sha256, sha384 or sha512.
	Algorithm string
	// Value is the digest in hexadecimal.
	Value string
}

// Unit is one knowledge unit: the fields the listing shows and the gates
// decide on. Every string comes from the manifest and is untrusted.
type Unit struct {
	ID      string
	Aliases []string
	Path    string
	Intent  string
	// Kind is empty for the default, knowledge.
	Kind  string
	Scope string
	// Audience, Triggers and DependsOn are the declared lists.
	Audience  []string
	Triggers  []string
	DependsOn []string
	// Access is empty, public, authenticated or restricted. Any other value
	// is read as restricted.
	Access string
	// Sensitivity is the effective value: the unit's, else the manifest's
	// compliance.sensitivity, else empty for undeclared.
	Sensitivity string
	Deprecated  bool
	// Withdrawn says that discovery calls what the unit describes deprecated
	// (verification_status, SPEC.md §4.18), its own block or that of the root.
	Withdrawn bool
	// Load is what the author says against an agent that loads the content,
	// from manifest.LoadLimits, with the root defaults.
	Load manifest.LoadLimits
	// TokenEstimate is hints.token_estimate, or nil when not declared.
	TokenEstimate *int
	// SummaryUnit is hints.summary_unit, or empty.
	SummaryUnit string
	// Temporal is the effective validity window, or nil for always valid.
	Temporal *Temporal
	// NotFor is the declared not_for list. The server shows none of it; it
	// checks a caution of the query engine against it.
	NotFor []string
	// Hash is the declared content_hash, or nil.
	Hash *Hash
	// MIMEType is resolved from content_type, format and the file extension.
	// Empty means text/plain.
	MIMEType string
	// Refusal is the code of why the content of the unit is never served,
	// whatever the request, or empty. Read refuses the unit with the same code.
	Refusal string
	// Included says where a unit comes from that the manifest includes from
	// another one (SPEC.md §3.11). It is nil for a unit the manifest declares
	// itself.
	Included *Included
}

// Included is the origin of a unit that a composition brought into the
// manifest, and what follows from it. The catalog decides it, by the rule of
// package trust; the server applies it.
type Included struct {
	// From is the manifest that declares the unit: its path relative to the
	// directory of the composing manifest, as Unit.Path is.
	From string
	// Verified says that a manifest_hash fixed the bytes of every manifest on
	// the way from the composing one.
	Verified bool
	// Tier is one of the Tier constants: how far the content is trusted. It
	// is never above that of the composing manifest.
	Tier string
	// Refusal is the code why the content is never served, or empty. Read
	// refuses the unit with the same code.
	Refusal string
}

// UnitRef names one unit of one manifest.
type UnitRef struct {
	// Manifest is Manifest.ID, empty for the primary manifest.
	Manifest string
	// Unit is Unit.ID.
	Unit string
}

// Content is what Read returns.
type Content struct {
	// Data is the raw bytes of the file.
	Data []byte
}

// SearchRequest is the query request of SPEC.md §15.2 as the design of dkcp
// extends it.
type SearchRequest struct {
	// Query is the question as the client wrote it. The catalog turns it
	// into terms with the one splitting rule of dkcp (finding Q12). Terms,
	// when not empty, is used as given and Query is ignored.
	Query string
	Terms []string
	// Audience, Scope and SensitivityMax are filters; empty means not set.
	Audience       string
	Scope          string
	SensitivityMax string
	// MaxTokenBudget is nil when the client set no budget.
	MaxTokenBudget *int
	// IncludeSummaries and ExcludeDeprecated hold the effective values; the
	// server has applied the defaults (true and true).
	IncludeSummaries  bool
	ExcludeDeprecated bool
	// HasCapabilities is nil when the client did not declare capabilities,
	// and an empty list when it declared none.
	HasCapabilities []string
	ExcludeStale    bool
	// AsOf is the declared date or datetime, or empty for today.
	AsOf               string
	IncludeAllTemporal bool
	// Limit is nil when the client set none; the engine then applies its
	// default.
	Limit *int
	// Now is the evaluation time. The engine never reads the clock.
	Now time.Time
	// Candidates are the only units the query may know of, in catalog order:
	// every unit that is not hidden from the client. The filters above are
	// not applied to them: a deprecated unit and one outside its validity
	// window are among them, and Search leaves them out as the request says.
	Candidates []UnitRef
}

// SearchResponse is the query response of SPEC.md §15.3 as the design of
// dkcp extends it.
type SearchResponse struct {
	Results []SearchResult
	// Excluded lists the candidates that were left out, each with the code
	// of the step that removed it.
	Excluded []Exclusion
	// LoadOrder lists the results so that each unit follows its dependencies.
	LoadOrder []UnitRef
	// Scoring names the scorer, for example baseline.
	Scoring string
	// BudgetInexact is true when a budget was set and a selected unit had no
	// token estimate.
	BudgetInexact bool
	// Warnings are those of the query engine. One about a unit that was not a
	// candidate is not shown.
	Warnings []CatalogWarning
}

// SearchResult is one selected unit. The server takes only the fields below
// from the engine; path, intent and the rest come from its own unit list.
type SearchResult struct {
	Ref   UnitRef
	Score int
	// MatchReason lists the scoring rules that contributed: trigger, intent,
	// id, path, alias, semantic.
	MatchReason []string
	// MatchedAlias is the alias a term matched, or empty.
	MatchedAlias string
	// Caution is the not_for caution of SPEC.md §15.3, "not_for match: "
	// followed by an entry of the unit's NotFor in single quotes, or empty.
	Caution string
	// SubstitutedFor is the id of the unit this summary unit stands in for
	// under a token budget, or empty.
	SubstitutedFor string
}

// Exclusion says why the query left a candidate out.
type Exclusion struct {
	Ref  UnitRef
	Code string
}
