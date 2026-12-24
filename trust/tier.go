package trust

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/temporal"
)

// Tier is the trust tier of a manifest (SPEC.md §16.2). It is the consumer's decision; a producer cannot assign
// one to itself.
type Tier string

const (
	// TierTrusted: a verified signature from an allowlisted key whose scope, if it has one, covers the origin.
	TierTrusted Tier = "trusted"
	// TierKnown: a verified signature that does not reach trusted: the key is not allowlisted or is out of its
	// scope, or a cap applies. The origin is not pinned.
	TierKnown Tier = "known"
	// TierUnsigned: no signature envelope, and the origin is not pinned.
	TierUnsigned Tier = "unsigned"
	// TierFailed: the manifest is refused. Nothing is rendered and nothing is served.
	TierFailed Tier = "failed"
)

// Reason is the stable code of a rule that failed or capped a tier, or that explains a tier below trusted. Tests
// and other programs match on the code. The two the specification names are used as written; a failed signature
// carries the code of the signature package unchanged.
type Reason string

// The reasons of the specification's own vocabulary.
const (
	// ReasonOriginEvidenceDerived: every condition of trusted holds, and the origin that satisfies the key's scope
	// has only derived evidence. The tier is capped at known (SPEC.md §16.2, C13).
	ReasonOriginEvidenceDerived Reason = "origin_evidence_derived"
	// ReasonSignatureNotQuantumSafe: the allowlist policy require_quantum_safe is set and the determining
	// signature is not in a quantum-safe algorithm. The tier is capped at known (SPEC.md §16.2b, C28).
	ReasonSignatureNotQuantumSafe Reason = "signature_not_quantum_safe"
)

// Reasons for the failed tier.
const (
	// ReasonAllowlistInvalid: the allowlist was refused when it was read. The second reason of the decision is
	// the code of the error, such as allowlist_duplicate_key_id.
	ReasonAllowlistInvalid Reason = "allowlist_invalid"
	// ReasonOriginNotNormalized: Input.Origin.Value is not an origin in normal form, or names a default port
	// (443, 80, 22, 9418). A scope is compared with the origin as text, so such an origin would be outside every
	// scope and every pin.
	ReasonOriginNotNormalized Reason = "origin_not_normalized"
	// ReasonEnvelopeNotProvided: the Input does not say whether a signature envelope exists. A caller sets
	// Envelope with [NoEnvelope], [EnvelopeBytes] or [ReadEnvelope]; a missing answer is never read as unsigned.
	ReasonEnvelopeNotProvided Reason = "envelope_not_provided"
	// ReasonEnvelopeUnreadable: the envelope file exists and could not be read.
	ReasonEnvelopeUnreadable Reason = "envelope_unreadable"
	// ReasonManifestModelMismatch: the parsed manifest in Input.Model was not parsed from Input.Manifest.
	// A verifier judges the bytes it parsed.
	ReasonManifestModelMismatch Reason = "manifest_model_mismatch"
	// ReasonPinnedOriginUnsigned: the origin is pinned and the manifest has no signature envelope.
	ReasonPinnedOriginUnsigned Reason = "pinned_origin_unsigned"
	// ReasonPinnedOriginKeyNotAllowlisted: the origin is pinned and the signature is from a key that is not on
	// the allowlist.
	ReasonPinnedOriginKeyNotAllowlisted Reason = "pinned_origin_key_not_allowlisted"
	// ReasonPinnedOriginKeyOutOfScope: the origin is pinned and the signature is from an allowlisted key whose
	// scope does not cover the origin.
	ReasonPinnedOriginKeyOutOfScope Reason = "pinned_origin_key_out_of_scope"
	// ReasonQuantumSafeSignatureRequired: the origin is quantum-safe pinned and no verified signature in a
	// quantum-safe algorithm has allowlist standing. Decision.QuantumSafePinnedBy names the key id of the entry
	// that created the pin (SPEC.md §16.2b, C27).
	ReasonQuantumSafeSignatureRequired Reason = "quantum_safe_signature_required"
	// ReasonOriginUnknown: no origin could be derived, the allowlist pins some origin, and the consumer chose to
	// refuse such a manifest (Options.RefuseUnknownOrigin).
	ReasonOriginUnknown Reason = "origin_unknown"
	// ReasonDeclaredSignatureMissing: the manifest declares that it is signed, it has no envelope, and the
	// consumer chose to refuse such a manifest (Options.RequireDeclaredSignature).
	ReasonDeclaredSignatureMissing Reason = "declared_signature_missing"
	// ReasonManifestModelMissing: the consumer chose a setting that limits by what the manifest declares
	// (Options.CapExpired, Options.RequireDeclaredSignature, Options.CheckRollback) and no parsed manifest was
	// given, so the setting cannot be applied.
	ReasonManifestModelMissing Reason = "manifest_model_missing"
	// ReasonRetrievalURLMissing: the origin has fetched evidence, the manifest has a serving.manifest list, and no
	// retrieval URL was given to compare with it (SPEC.md §3.12, C22).
	ReasonRetrievalURLMissing Reason = "retrieval_url_missing"
	// ReasonRevokedKeyInvalid: an entry of Options.RevokedKeys names no key, or its public key is not in the
	// encoding of any registered algorithm. It would match nothing, and the key it was meant for would stay
	// accepted.
	ReasonRevokedKeyInvalid Reason = "revoked_key_invalid"
	// ReasonKeyRevoked: a verified signature is from a key the consumer lists as revoked (Options.RevokedKeys).
	ReasonKeyRevoked Reason = "key_revoked"
	// ReasonRollbackSuspected: the signature is valid, and the consumer has accepted a newer manifest of the same
	// project from the same origin and key: the version or the updated date is older than the last one seen, or it is
	// missing and was there before (Options.CheckRollback, finding T3).
	ReasonRollbackSuspected Reason = "rollback_suspected"
	// ReasonRollbackHistoryMissing: the rollback check was asked for and Input.Seen has no answer for a verified
	// signature, or one that cannot be compared. "Not looked up" is never read as "not seen before".
	ReasonRollbackHistoryMissing Reason = "rollback_history_missing"
	// ReasonNoVerifiedCandidate: the signature check reported the envelope as verified without a verified
	// top-level signature. The signature package never does; the reason exists so that such a result fails.
	ReasonNoVerifiedCandidate Reason = "no_verified_candidate"
)

// Reasons for a tier of known.
const (
	// ReasonKeyNotAllowlisted: the signature verified and no allowlist entry equals it in key id, algorithm and
	// public key.
	ReasonKeyNotAllowlisted Reason = "key_not_allowlisted"
	// ReasonKeyOutOfScope: the signature verified and equals an allowlist entry whose scope does not cover the
	// origin.
	ReasonKeyOutOfScope Reason = "key_out_of_scope"
	// ReasonServingURLNotDeclared: the manifest was retrieved over HTTP(S) from a URL that its serving.manifest
	// list does not hold. The tier is capped at known (SPEC.md §3.12, C22).
	ReasonServingURLNotDeclared Reason = "serving_url_not_declared"
	// ReasonServingBindingUnchecked: the manifest was retrieved over HTTP(S) and no parsed manifest was given, so
	// its serving.manifest list could not be read. The tier is capped at known.
	ReasonServingBindingUnchecked Reason = "serving_binding_unchecked"
	// ReasonManifestExpired: the root temporal.valid_until of the manifest is in the past, or cannot be read, and
	// the consumer chose to cap such a manifest (Options.CapExpired).
	ReasonManifestExpired Reason = "manifest_expired"
	// ReasonRollbackNotChecked: the consumer asked for the rollback check (Options.CheckRollback) and it could not be
	// made: the origin is unknown, or the manifest has neither a version nor an updated date that compares. The tier
	// is capped at known.
	ReasonRollbackNotChecked Reason = "rollback_not_checked"
)

// Codes of the warnings of a decision.
const (
	// WarningCandidateUnsupported: an additional signature is in an algorithm that is not registered or not
	// implemented. It was not checked and has no part in the tier. It must be shown, never dropped (C25).
	WarningCandidateUnsupported = "signature_candidate_unsupported"
	// WarningSharedComponentKey: two signatures of the envelope hold the same Ed25519 key or the same ML-DSA
	// key (RFC-0033 §5.3).
	WarningSharedComponentKey = "shared_component_key"
	// WarningOriginUnknown: no origin could be derived and the allowlist has scopes, so a manifest that should be
	// pinned is not (SPEC.md §16.2).
	WarningOriginUnknown = "origin_unknown_pins_not_applied"
	// WarningServingURLNotDeclared names the retrieval URL and the declared list when C22 applies. It has the code
	// of the reason, because it says the same thing.
	WarningServingURLNotDeclared = string(ReasonServingURLNotDeclared)
	// WarningSigningDeclaredEnvelopeAbsent: the manifest declares trust.content_integrity.signing.enabled and
	// has no envelope.
	WarningSigningDeclaredEnvelopeAbsent = "signing_declared_envelope_absent"
	// WarningDeclaredKeyIDMismatch: the manifest declares a signing key id and no verified signature has it.
	WarningDeclaredKeyIDMismatch = "declared_key_id_mismatch"
	// WarningRevokedKeySignature: a verified signature is from a key in Options.RevokedKeys and another
	// signature decided the tier. The revoked one gave no standing.
	WarningRevokedKeySignature = "revoked_key_signature"
	// WarningRollbackSuspected: a verified signature belongs to a history with a newer manifest, and another signature
	// decided the tier. It has the code of the reason, because it says the same thing.
	WarningRollbackSuspected = string(ReasonRollbackSuspected)
	// WarningRollbackNotChecked: the rollback check was asked for and could not be made. It is given at every tier but
	// failed, also for an unsigned manifest, where there is no signature the check could rest on.
	WarningRollbackNotChecked = string(ReasonRollbackNotChecked)
	// HintCRLFSuspected: the signature is not valid over the manifest bytes and is valid over the same text with
	// the other line endings. Version control rewrote the file (finding T2). The tier stays failed.
	HintCRLFSuspected = "crlf_suspected"
	// HintStaleEnvelopeSuspected: the envelope is well formed and its signature is not valid over the manifest
	// bytes, with either line ending. The usual cause is an envelope made for another version of the manifest
	// (finding SG1).
	HintStaleEnvelopeSuspected = "stale_envelope_suspected"
)

// SignatureStatus is the state of a signature in the terms of the render output (RFC-0032 §8).
type SignatureStatus string

const (
	// StatusValid: verified, with allowlist standing.
	StatusValid SignatureStatus = "valid"
	// StatusUnknownKey: verified, without allowlist standing.
	StatusUnknownKey SignatureStatus = "unknown-key"
	// StatusAbsent: there is no signature envelope.
	StatusAbsent SignatureStatus = "absent"
	// StatusInvalid: the envelope is malformed or a signature did not verify.
	StatusInvalid SignatureStatus = "invalid"
	// StatusUnsupported: the algorithm is not registered or not implemented; nothing was checked.
	StatusUnsupported SignatureStatus = "unsupported"
	// StatusUnchecked: the decision failed before the envelope was looked at.
	StatusUnchecked SignatureStatus = "unchecked"
)

// Candidate is one signature of the envelope with what the decision found about it.
type Candidate struct {
	// Position is 0 for the top-level signature and 1 to 4 for an additional signature.
	Position int
	// KeyID, Algorithm and PublicKey are the candidate's strings as its author wrote them. For a candidate that
	// was not verified they prove nothing.
	KeyID     string
	Algorithm string
	PublicKey string
	// QuantumSafe is the quantum_safe value of the algorithm's registry row.
	QuantumSafe bool
	// Checked is the result of the signature check.
	Checked signature.Status
	// CheckReason says why the check failed or was not made.
	CheckReason signature.Reason
	// Standing says the candidate verified and equals an allowlist entry, in key id, algorithm and public key,
	// that has no scope or whose scope covers the origin. Only a verified candidate can have standing.
	Standing bool
	// OutOfScope says the candidate verified and equals an allowlist entry whose scope does not cover the origin.
	OutOfScope bool
	// ViaScope says the standing comes from an entry with a scope, so it rests on the origin.
	ViaScope bool
	// Revoked says the candidate verified and its key is one of Options.RevokedKeys. Such a candidate has no
	// standing, whatever the allowlist holds.
	Revoked bool
	// Determining says this candidate gave the tier. It is the same candidate as Decision.Determining.
	Determining bool
	// Status is valid for a candidate with standing, unknown-key for a verified candidate without it,
	// unsupported for one that was not checked, and invalid for one that failed or whose key is revoked.
	Status SignatureStatus
	// Recency is the answer of the rollback check for this candidate. It is empty for a candidate that was not
	// verified or whose key is revoked, and RecencyOff when the check was not asked for.
	Recency Recency

	// history is the ID of the history the candidate belongs to, or empty, and last what was seen of it.
	history string
	last    Seen
}

// Warning is something a caller must show and that did not change the tier.
type Warning struct {
	// Code is the stable code.
	Code string
	// KeyID names the signature or the allowlist entry the warning is about, when there is one.
	KeyID string
	// Detail is text for people. It is never matched by tests.
	Detail string
}

// Decision is the result of [Decide].
type Decision struct {
	// Tier is the trust tier.
	Tier Tier
	// Reasons holds the code of every rule that failed the tier, capped it, or kept it below trusted, in the
	// order the rules were applied. It is empty for trusted and for a plain unsigned.
	Reasons []Reason
	// Detail explains the first reason to a person.
	Detail string
	// Origin is the origin the rules used: the unknown origin when none was given.
	Origin Origin
	// Pinned says an allowlist scope covers the origin, so a signature is required. PinnedBy is the key id of
	// the first entry that pins it, in the order of the allowlist file. That file is the consumer's own, so its
	// order is not chosen by the party being judged; which entry is named changes no tier.
	Pinned   bool
	PinnedBy string
	// QuantumSafePinned says a scope of an entry with a quantum-safe algorithm covers the origin, so a
	// quantum-safe signature is required. QuantumSafePinnedBy is the key id of the first such entry. The field is
	// always evaluated: false means no such pin applies.
	QuantumSafePinned   bool
	QuantumSafePinnedBy string
	// SignatureStatus is valid, unknown-key, absent, invalid or unchecked. It is not lowered by a cap: a
	// manifest capped at known still has a valid signature.
	SignatureStatus SignatureStatus
	// Candidates holds every signature of the envelope, in envelope order: it mirrors the file, and Position
	// names each entry. It is empty when there is no envelope or the envelope is malformed. Nothing else in a
	// Decision depends on that order.
	Candidates []Candidate
	// Determining is the candidate that gave the tier: of all verified candidates, the one that by itself gives
	// the highest tier. It is nil for the failed tier and when there is no envelope.
	Determining *Candidate
	// Warnings are to be shown to the consumer. Warnings about single signatures are in envelope order.
	Warnings []Warning
	// Rollback is the answer of the rollback check for the manifest: that of the determining signature, or
	// RecencyOlder when the check failed the tier. It is RecencyOff when the check was not asked for and
	// RecencyNotChecked when it was asked for and not made.
	Rollback Recency
	// RequireUnitHashes says standing-context eligibility is limited to units with a verified content hash,
	// because the trusted tier rests on a corroborated origin (C14).
	RequireUnitHashes bool

	// model is Input.Model once it is known to be parsed from the judged bytes. ForUnit uses it to refuse a unit
	// that is not a unit of this manifest.
	model *manifest.Manifest
}

// ServingAllowed reports whether anything may be served from the manifest: a server may start, a renderer may
// emit. It is false for the failed tier, and for a Decision that Decide did not produce.
func (d Decision) ServingAllowed() bool {
	switch d.Tier {
	case TierTrusted, TierKnown, TierUnsigned:
		return true
	}
	return false
}

// DecidedFor reports whether the decision was made for this parsed manifest: m is the [Input.Model] whose bytes were
// judged. A caller that emits something from a manifest asks before it relies on the tier, because a tier says
// nothing about any other manifest.
func (d Decision) DecidedFor(m *manifest.Manifest) bool { return m != nil && d.model == m }

// HasReason reports whether the decision carries the reason.
func (d Decision) HasReason(r Reason) bool {
	for _, have := range d.Reasons {
		if have == r {
			return true
		}
	}
	return false
}

// HasWarning reports whether the decision carries a warning with the code.
func (d Decision) HasWarning(code string) bool {
	for _, w := range d.Warnings {
		if w.Code == code {
			return true
		}
	}
	return false
}

// Unsupported returns the candidates that were not checked. A caller shows each of them.
func (d Decision) Unsupported() []Candidate {
	var out []Candidate
	for _, c := range d.Candidates {
		if c.Checked == signature.StatusUnsupported {
			out = append(out, c)
		}
	}
	return out
}

// EnvelopeFile is the content of a manifest's signature envelope file, <manifest>.sig, or the fact that there is
// no such file. The zero value is neither: [Decide] refuses it, so that a caller who forgets the envelope never
// gets unsigned for a signed manifest.
type EnvelopeFile struct {
	state envelopeState
	data  []byte
	err   error
}

type envelopeState uint8

const (
	envelopeUnset envelopeState = iota
	envelopeAbsent
	envelopePresent
	envelopeUnreadable
)

// NoEnvelope says there is no <manifest>.sig file.
func NoEnvelope() EnvelopeFile { return EnvelopeFile{state: envelopeAbsent} }

// EnvelopeBytes is the content of a <manifest>.sig file that exists. An empty file is a malformed envelope, not
// an absent one.
func EnvelopeBytes(data []byte) EnvelopeFile {
	return EnvelopeFile{state: envelopePresent, data: data}
}

// Present reports whether there is an envelope file.
func (e EnvelopeFile) Present() bool {
	return e.state == envelopePresent || e.state == envelopeUnreadable
}

// ReadEnvelope reads the signature envelope of the manifest file manifestName through root: the file with
// ".sig" added to the name. A file that does not exist is [NoEnvelope]. A file that exists and cannot be read,
// and a symbolic link whose target is missing, give an EnvelopeFile that Decide refuses with
// envelope_unreadable. A file over signature.MaxEnvelopeSize is not read in full; the strict parser refuses it
// as too large.
func ReadEnvelope(root *os.Root, manifestName string) EnvelopeFile {
	data, err := readLimited(root, manifestName+signature.EnvelopeSuffix, signature.MaxEnvelopeSize)
	switch {
	case err == nil:
		return EnvelopeBytes(data)
	case errors.Is(err, fs.ErrNotExist) && !nameExists(root, manifestName+signature.EnvelopeSuffix):
		return NoEnvelope()
	case errors.Is(err, errTooLarge):
		// One byte more than the limit is enough for the parser to refuse it under strict rule 1.
		return EnvelopeBytes(make([]byte, signature.MaxEnvelopeSize+1))
	}
	return EnvelopeFile{state: envelopeUnreadable, err: err}
}

// RevokedKey names a key the consumer no longer accepts. An entry with only a key id matches every key under
// that id; one with only a public key matches that key under any id. An entry with neither, or with a public key
// that no registered algorithm encodes that way, names no key and makes every decision failed.
type RevokedKey struct {
	// KeyID is the key id of the revoked key, or empty.
	KeyID string
	// PublicKey is the canonical base64 of the revoked key, as the allowlist and the envelope write it, or empty.
	PublicKey string
}

// Options are the consumer's own settings. The zero Options gives the tiers of the specification.
type Options struct {
	// AllowDerivedOrigin accepts derived origin evidence for reaching trusted through a scope (C13,
	// allow_derived_origin). It accepts the risk of a relocated manifest.
	AllowDerivedOrigin bool
	// RefuseUnknownOrigin gives failed to a manifest with no derivable origin when the allowlist has scopes
	// (SPEC.md §16.2, strict mode). Without it such a manifest gets a warning.
	RefuseUnknownOrigin bool
	// RequireDeclaredSignature gives failed to a manifest that declares
	// trust.content_integrity.signing.enabled: true and has no envelope. The specification gives such a manifest
	// unsigned; this setting is this implementation's and is off by default. It needs Input.Model: without it
	// every manifest is failed (manifest_model_missing).
	RequireDeclaredSignature bool
	// CapExpired caps at known a manifest whose root temporal.valid_until is before Input.Now, or cannot be
	// read. This setting is this implementation's (finding T3) and is off by default. It needs Input.Model:
	// without it every manifest is failed (manifest_model_missing).
	CapExpired bool
	// RevokedKeys are keys the consumer no longer accepts. A signature from one gives no standing: alone it makes
	// the manifest failed, and beside other signatures it is reported with a warning and the others decide.
	// This setting is this implementation's (finding T3); the allowlist format has no revocation.
	RevokedKeys []RevokedKey
	// CheckRollback compares the manifest with the last one seen of the same project from the same origin and key,
	// which the caller gives in Input.Seen. An older manifest is failed (rollback_suspected), and one for which the
	// check cannot be made is not tiered above known (rollback_not_checked). This setting is this implementation's
	// (finding T3) and is off by default. It needs Input.Model: without it every manifest is failed
	// (manifest_model_missing).
	CheckRollback bool
}

// Input is everything a decision depends on. Decide reads nothing else: no file, no clock, no network.
type Input struct {
	// Manifest is the exact bytes of the manifest file. The signature covers these bytes as they are.
	Manifest []byte
	// Envelope is the manifest's signature envelope file, or the fact that there is none. It must be set.
	Envelope EnvelopeFile
	// Allowlist is the consumer's allowlist. The zero Allowlist is no allowlist.
	Allowlist Allowlist
	// Origin is where the manifest was loaded from. The zero Origin is unknown.
	Origin Origin
	// Model is the manifest parsed from the same bytes, for what it declares about itself: serving.manifest and
	// trust.content_integrity.signing. It may be nil when no option needs it; the decision then gives the tier
	// only, ForUnit and Load refuse every unit, and a fetched manifest is not tiered above known. A model that was
	// parsed from other bytes, or built in code and so parsed from none, is refused.
	Model *manifest.Manifest
	// RetrievedFrom is the final URL, after redirects, when the manifest was retrieved over HTTP(S). It is empty
	// for a manifest read from a file or a checkout. With fetched evidence that does not come from corroborating
	// a checkout it must be set: a manifest with a serving.manifest list is failed without it.
	RetrievedFrom string
	// Now is the time of the decision. It is used only by Options.CapExpired.
	Now time.Time
	// Seen is what the consumer remembers, by [History.ID]. It is used only with Options.CheckRollback, and then has
	// an entry for each of [Decision.Histories]: the zero Seen for a history with no manifest yet. A missing entry
	// fails the manifest (rollback_history_missing). A caller learns the histories from a first decision without the
	// option, looks them up, and decides again.
	Seen map[string]Seen
	// Options are the consumer's settings.
	Options Options
}

// Decide computes the trust tier of a manifest from the input alone. It never panics and has no error return:
// whatever cannot be decided is the failed tier with a reason.
//
// The rules, in order (SPEC.md §16.2, §16.2a, §16.2b; RFC-0032 §5; RFC-0033 §6.3):
//
//  1. Input that cannot be judged gives failed: a refused allowlist, a revoked key that names no key, an Input
//     that does not say whether an envelope exists, a model parsed from other bytes, no model for an option that
//     needs one, an origin that is not in the form NormalizeOrigin gives, and a fetched manifest with a
//     serving.manifest list and no retrieval URL.
//  2. The origin is pinned when the scope of any allowlist entry covers it, and quantum-safe pinned when such an
//     entry has a quantum-safe algorithm. An unknown origin is never pinned.
//  3. With no envelope the tier is unsigned, or failed when the origin is pinned.
//  4. The envelope is verified by the signature package. A malformed envelope, a top-level signature that is
//     unsupported or fails, and an additional signature that fails each give failed.
//  5. Only verified candidates are matched against the allowlist. A candidate has standing when an entry equals
//     it in key id, algorithm and public key and has no scope or a scope that covers the origin, and its key is
//     not revoked.
//  6. Every verified candidate is judged by itself. Without standing it gives known, or failed when the origin
//     is pinned. On a quantum-safe pinned origin a candidate gives failed unless it has standing and a
//     quantum-safe algorithm. A candidate with a revoked key gives failed.
//  7. With standing a candidate gives trusted, unless a cap lowers it to known: derived origin evidence under a
//     scoped key (C13), a retrieval URL outside serving.manifest (C22), or the policy require_quantum_safe with
//     a candidate that is not quantum-safe (C28). Every cap that applies is named.
//  8. With Options.CheckRollback a candidate gives failed when the last manifest seen in its history is newer than
//     this one, and at most known when the check cannot be made. [Seen.Compare] has the rule.
//  9. The tier of the manifest is the highest tier that any one verified candidate gives by itself, and
//     Determining is that candidate.
//
// # The tier does not depend on the order of signatures
//
// Rule 9 departs from the text of the specification (finding TR3). SPEC.md §16.2a lets one candidate decide: the
// first quantum-safe one with standing, or else the first with standing, in envelope order. Where that candidate
// is capped and a later one is not, the text gives known and Decide gives trusted. Decide never gives a tier that
// the text does not give for one of the signatures alone.
//
// The envelope is not itself signed, so whoever delivers the files can reorder its signatures and remove any of
// them. A rule that reads "the first signature with standing" is therefore decided by the party being judged,
// and a rule that gives a lower tier because a second valid signature is present only invites dropping it. So:
//
//   - Adding a valid signature never lowers the tier, and removing one never raises it.
//   - Every order of the same signatures gives the same tier, the same reasons and the same determining
//     candidate.
//
// When several candidates give the same tier, Determining is chosen by a fixed preference that does not look at
// the position: a candidate with standing before an allowlisted one out of scope before one that is not
// allowlisted before a revoked one; then a quantum-safe algorithm (SPEC.md §16.2a); then fewer reasons; then
// standing that does not rest on the origin; then the reasons, the key id, the algorithm and the public key in
// byte order. Two candidates still equal after that are the same key under the same id, and the earlier one is
// named.
//
// A signature that fails its check makes the whole envelope failed, wherever it stands (SPEC.md §16.2a); that
// is the signature package's rule. The statements above are about signatures that verify.
//
// # What follows an order, and why
//
// Nothing that follows an order changes a tier. Each of these names something to a person:
//
//   - Candidates is in envelope order, because it mirrors the file; Position says where each entry stands.
//   - Warnings about single signatures (not checked, revoked) are in envelope order. A warning about where the
//     manifest is served comes before those about the origin and its pins.
//   - For an envelope that fails, the reason is that of the first failing signature in envelope order, as
//     signature.Result gives it, and for a malformed envelope the first parsing rule it breaks. The tier is
//     failed in every order, and each candidate's own result is in Candidates.
//   - PinnedBy and QuantumSafePinnedBy name the first pinning entry with a key id in the order of the allowlist,
//     and a refused allowlist is reported by the first error in that file. The allowlist is the consumer's own file.
//   - Reasons are in the order of the rules above, not in the order of anything in the input.
//
// Order-free besides the signatures: the entries of the allowlist, the domains of a scope, the entries of
// serving.manifest and of Options.RevokedKeys. Decide does not read the units of the manifest; see
// [Decision.ForUnit] for those.
func Decide(in Input) Decision {
	return decide(in, signature.Verify)
}

// decide is Decide with the signature check as a parameter, so that a test can give the result of a build that
// does not implement an algorithm.
func decide(in Input, verify func(manifest, envelope []byte) signature.Result) Decision {
	d := Decision{Tier: TierFailed, Origin: in.Origin.effective(), SignatureStatus: StatusUnchecked, Rollback: RecencyOff}
	if in.Options.CheckRollback {
		d.Rollback = RecencyNotChecked
	}
	if !in.Envelope.Present() && in.Envelope.state != envelopeUnset {
		d.SignatureStatus = StatusAbsent
	}

	// Rule 1.
	if !in.Allowlist.Valid() {
		return d.fail(ReasonAllowlistInvalid, "the allowlist was refused: "+string(in.Allowlist.InvalidCode()),
			Reason(in.Allowlist.InvalidCode()))
	}
	for i, r := range in.Options.RevokedKeys {
		if !r.namesKey() {
			return d.fail(ReasonRevokedKeyInvalid, fmt.Sprintf("entry %d of the revoked keys names no key: it has neither "+
				"a key id nor a public key, or its public key is not the canonical base64 of a key", i+1))
		}
	}
	switch in.Envelope.state {
	case envelopeUnset:
		return d.fail(ReasonEnvelopeNotProvided, "the input does not say whether a signature envelope exists")
	case envelopeUnreadable:
		return d.fail(ReasonEnvelopeUnreadable, "the signature envelope could not be read: "+errText(in.Envelope.err))
	}
	if in.Model != nil {
		if doc := in.Model.Document(); doc == nil || !bytes.Equal(doc.Bytes(), in.Manifest) {
			return d.fail(ReasonManifestModelMismatch, "the parsed manifest was not parsed from the bytes being judged")
		}
	}
	d.model = in.Model
	if in.Model == nil && (in.Options.CapExpired || in.Options.RequireDeclaredSignature || in.Options.CheckRollback) {
		return d.fail(ReasonManifestModelMissing, "a setting depends on what the manifest declares and no parsed manifest was given")
	}

	if d.Origin.Known() {
		problem := d.Origin.unreadable
		if problem == "" {
			problem = originProblem(d.Origin.Value)
		}
		if problem != "" {
			d.Origin.Value = RefusedOrigin
			return d.fail(ReasonOriginNotNormalized, problem)
		}
	}
	// A manifest that was fetched, and not only compared with a fetched one, has a retrieval URL.
	urlMissing := in.RetrievedFrom == "" && d.Origin.Evidence == EvidenceFetched && !d.Origin.Corroborated
	if urlMissing && assertsServing(in.Model) {
		return d.fail(ReasonRetrievalURLMissing, "the manifest was fetched and has a serving.manifest list, and the URL it "+
			"was retrieved from was not given")
	}
	servingReason, servingDetail := servingBinding(in.Model, in.RetrievedFrom)
	switch {
	case servingReason != "":
		d.warn(string(servingReason), "", servingDetail)
	case urlMissing && in.Model == nil:
		servingReason, servingDetail = ReasonServingBindingUnchecked, "the manifest was fetched and neither its retrieval "+
			"URL nor the parsed manifest was given, so serving.manifest could not be compared"
		d.warn(string(servingReason), "", servingDetail)
	}

	// Rule 2.
	var pin, quantumSafePin *Key
	if d.Origin.Known() {
		pin, quantumSafePin = in.Allowlist.pins(d.Origin.Value)
	}
	if pin != nil {
		d.Pinned, d.PinnedBy = true, pin.KeyID
	}
	if quantumSafePin != nil {
		d.QuantumSafePinned, d.QuantumSafePinnedBy = true, quantumSafePin.KeyID
	}
	if !d.Origin.Known() && in.Allowlist.HasScopes() {
		if in.Options.RefuseUnknownOrigin {
			return d.fail(ReasonOriginUnknown, "no origin could be derived and the allowlist pins origins")
		}
		d.warn(WarningOriginUnknown, "", "no origin could be derived, so no scope can pin this manifest")
	}

	// Rule 3.
	if !in.Envelope.Present() {
		declared := declaresSigning(in.Model)
		switch {
		case quantumSafePin != nil:
			return d.fail(ReasonQuantumSafeSignatureRequired, fmt.Sprintf("the manifest is unsigned and its origin is "+
				"quantum-safe pinned by the allowlist entry %s", quantumSafePin.label()))
		case pin != nil:
			return d.fail(ReasonPinnedOriginUnsigned, fmt.Sprintf("the manifest is unsigned and its origin is pinned "+
				"by the allowlist entry %s", pin.label()))
		case declared && in.Options.RequireDeclaredSignature:
			return d.fail(ReasonDeclaredSignatureMissing, "the manifest declares that it is signed and has no envelope")
		}
		if declared {
			d.warn(WarningSigningDeclaredEnvelopeAbsent, "", "the manifest declares that it is signed and has no envelope")
		}
		if in.Options.CheckRollback {
			d.warn(WarningRollbackNotChecked, "", "the manifest is unsigned, so it cannot be told whether it is older than "+
				"one seen before")
		}
		d.Tier = TierUnsigned
		return d
	}

	// Rule 4.
	result := verify(in.Manifest, in.Envelope.data)
	d.Candidates = make([]Candidate, len(result.Candidates))
	for i, c := range result.Candidates {
		d.Candidates[i] = Candidate{Position: c.Position, KeyID: c.KeyID, Algorithm: c.Algorithm,
			PublicKey: c.PublicKey, QuantumSafe: c.QuantumSafe, Checked: c.Status, CheckReason: c.Reason,
			Status: StatusInvalid}
		if c.Status == signature.StatusUnsupported {
			d.Candidates[i].Status = StatusUnsupported
			d.warn(WarningCandidateUnsupported, c.KeyID, fmt.Sprintf("the signature at position %d is in the algorithm "+
				"%q, which was not checked: %s", c.Position, clip(c.Algorithm), c.Reason))
		}
	}
	if result.SharedComponentKey() {
		d.warn(WarningSharedComponentKey, "", "two signatures of the envelope share a component key; a component "+
			"key must not be used in any other key (RFC-0033 §5.3)")
	}
	if !result.Verified {
		d.SignatureStatus = StatusInvalid
		d.failedSignatureHints(in, result, verify)
		return d.fail(Reason(result.Reason), "the signature envelope did not verify: "+result.Detail)
	}

	// Rule 5. VerifiedCandidates returns none unless the whole result verified, so a candidate that was not
	// checked, or that sits beside a failed one, is never compared with the allowlist.
	verified := map[int]bool{}
	for _, c := range result.VerifiedCandidates() {
		verified[c.Position] = true
	}
	if !verified[0] {
		// A verified result always has a verified top level. A result without one breaks that promise, and
		// nothing is built on it.
		d.SignatureStatus = StatusInvalid
		return d.fail(ReasonNoVerifiedCandidate, "the envelope is reported as verified and has no verified "+
			"top-level signature")
	}
	for i := range d.Candidates {
		c := &d.Candidates[i]
		if !verified[c.Position] || c.Checked != signature.StatusVerified {
			continue
		}
		c.Status, c.Recency = StatusUnknownKey, RecencyOff
		if revoked(in.Options.RevokedKeys, c) {
			c.Revoked, c.Status, c.Recency = true, StatusInvalid, ""
			continue
		}
		if d.Origin.Known() && d.model != nil {
			c.history = historyID(d.Origin.Value, c, d.model)
		}
		entry := in.Allowlist.match(c.KeyID, c.Algorithm, c.PublicKey)
		switch {
		case entry == nil:
		case !entry.HasScope:
			c.Standing, c.Status = true, StatusValid
		case d.Origin.Known() && entry.Covers(d.Origin.Value):
			c.Standing, c.ViaScope, c.Status = true, true, StatusValid
		default:
			c.OutOfScope = true
		}
	}
	if key, declared := declaredKeyID(in.Model); declared && !hasVerifiedKeyID(d.Candidates, key) {
		d.warn(WarningDeclaredKeyIDMismatch, key, "the manifest declares a signing key id that no verified signature has")
	}

	if in.Options.CheckRollback && !d.checkRollback(in.Seen) {
		return d.fail(ReasonRollbackHistoryMissing, "the rollback check was asked for and nothing usable was given about "+
			"the manifests seen before")
	}

	// Rules 6 to 8. Each verified candidate is judged by itself. What the manifest and the consumer's settings
	// say is the same for every candidate, so it is worked out once.
	rules := candidateRules{pin: pin, quantumSafePin: quantumSafePin,
		escalates:          d.Origin.escalates(in.Options.AllowDerivedOrigin),
		requireQuantumSafe: in.Allowlist.Policy().RequireQuantumSafe,
		expired:            in.Options.CapExpired && expired(in.Model, in.Now),
		servingReason:      servingReason, servingDetail: servingDetail, model: d.model, origin: d.Origin}

	// Rule 9. The best outcome is found with a comparison that does not look at the position.
	best, bestOutcome := -1, outcome{}
	for i := range d.Candidates {
		c := &d.Candidates[i]
		if !verified[c.Position] || c.Checked != signature.StatusVerified {
			continue
		}
		o := rules.judge(c)
		if best < 0 || preferred(c, o, &d.Candidates[best], bestOutcome) {
			best, bestOutcome = i, o
		}
	}
	det := &d.Candidates[best]
	for i := range d.Candidates {
		if c := &d.Candidates[i]; c.Revoked && i != best {
			d.warn(WarningRevokedKeySignature, c.KeyID, fmt.Sprintf("the signature at position %d is from a revoked "+
				"key; it gives no standing", c.Position))
		} else if c.Recency == RecencyOlder && i != best {
			d.warn(WarningRollbackSuspected, c.KeyID, fmt.Sprintf("the signature at position %d: %s", c.Position, c.olderText(d.model)))
		}
	}
	d.SignatureStatus = bestOutcome.status
	if bestOutcome.tier == TierFailed {
		if det.Recency == RecencyOlder {
			d.Rollback = RecencyOlder
		}
		return d.fail(bestOutcome.reasons[0], bestOutcome.detail, bestOutcome.reasons[1:]...)
	}
	det.Determining = true
	d.Determining = det
	d.Tier, d.Reasons, d.Detail = bestOutcome.tier, bestOutcome.reasons, bestOutcome.detail
	d.Rollback = det.Recency
	if d.Rollback == RecencyNotChecked {
		d.warn(WarningRollbackNotChecked, "", notCheckedText(d.Origin))
	}
	d.RequireUnitHashes = d.Tier == TierTrusted && det.ViaScope && d.Origin.Corroborated
	return d
}

// candidateRules holds what rules 6 to 8 need besides the candidate: the pins of the origin and what the
// manifest and the consumer's settings say. It is the same for every candidate of one decision.
type candidateRules struct {
	pin, quantumSafePin *Key
	escalates           bool
	requireQuantumSafe  bool
	expired             bool
	servingReason       Reason
	servingDetail       string
	model               *manifest.Manifest
	origin              Origin
}

// outcome is what one verified candidate gives by itself.
type outcome struct {
	tier    Tier
	reasons []Reason
	detail  string
	status  SignatureStatus
}

// judge applies rules 6 to 8 to one verified candidate. The result depends on the candidate and on the rules
// only: not on its position and not on any other candidate. That is what makes the tier of the manifest, the
// highest of these, the same for every order, and never lower for a signature more.
func (r candidateRules) judge(c *Candidate) outcome {
	o := r.judgeKey(c)
	if c.Recency == RecencyOlder && o.tier != TierFailed {
		return outcome{tier: TierFailed, reasons: []Reason{ReasonRollbackSuspected}, status: o.status, detail: c.olderText(r.model)}
	}
	return o
}

// judgeKey is judge for a manifest that is not older than one seen before.
func (r candidateRules) judgeKey(c *Candidate) outcome {
	switch {
	case c.Revoked:
		return outcome{tier: TierFailed, reasons: []Reason{ReasonKeyRevoked}, status: StatusInvalid,
			detail: fmt.Sprintf("the signature is from the revoked key %q", clip(c.KeyID))}
	case r.quantumSafePin != nil && !(c.Standing && c.QuantumSafe):
		return outcome{tier: TierFailed, reasons: []Reason{ReasonQuantumSafeSignatureRequired}, status: StatusUnknownKey,
			detail: fmt.Sprintf("the origin is quantum-safe pinned by the allowlist entry %s and no verified "+
				"quantum-safe signature has allowlist standing", r.quantumSafePin.label())}
	case !c.Standing:
		reason, pinnedReason := ReasonKeyNotAllowlisted, ReasonPinnedOriginKeyNotAllowlisted
		detail := "the signature is from a key that is not on the allowlist"
		if c.OutOfScope {
			reason, pinnedReason = ReasonKeyOutOfScope, ReasonPinnedOriginKeyOutOfScope
			detail = "the signature is from an allowlisted key whose scope does not cover the origin"
		}
		if r.pin != nil {
			return outcome{tier: TierFailed, reasons: []Reason{pinnedReason}, status: StatusUnknownKey,
				detail: detail + fmt.Sprintf("; the origin is pinned by the allowlist entry %s", r.pin.label())}
		}
		return outcome{tier: TierKnown, reasons: []Reason{reason}, status: StatusUnknownKey, detail: detail}
	}

	o := outcome{tier: TierTrusted, status: StatusValid}
	limit := func(reason Reason, detail string) {
		o.tier = TierKnown
		o.reasons = append(o.reasons, reason)
		if o.detail == "" {
			o.detail = detail
		}
	}
	if c.ViaScope && !r.escalates {
		limit(ReasonOriginEvidenceDerived, "the origin that satisfies the key's scope has only derived evidence")
	}
	if r.servingReason != "" {
		limit(r.servingReason, r.servingDetail)
	}
	if r.requireQuantumSafe && !c.QuantumSafe {
		limit(ReasonSignatureNotQuantumSafe, "the allowlist policy requires a quantum-safe signature and the "+
			"signature is in "+clip(c.Algorithm))
	}
	if r.expired {
		limit(ReasonManifestExpired, "the manifest's temporal.valid_until is in the past or cannot be read")
	}
	if c.Recency == RecencyNotChecked {
		limit(ReasonRollbackNotChecked, notCheckedText(r.origin))
	}
	return o
}

// preferred reports whether candidate a with its outcome is to determine the tier before candidate b with its
// outcome. It is a strict order that never looks at Position, so the choice is the same for every order of the
// envelope. The doc comment of [Decide] gives the order in words.
func preferred(a *Candidate, ao outcome, b *Candidate, bo outcome) bool {
	if x, y := tierRank(ao.tier), tierRank(bo.tier); x != y {
		return x > y
	}
	if x, y := allowlistRank(a), allowlistRank(b); x != y {
		return x < y
	}
	if a.QuantumSafe != b.QuantumSafe {
		return a.QuantumSafe
	}
	if len(ao.reasons) != len(bo.reasons) {
		return len(ao.reasons) < len(bo.reasons)
	}
	if a.ViaScope != b.ViaScope {
		return !a.ViaScope
	}
	for i := range ao.reasons {
		if ao.reasons[i] != bo.reasons[i] {
			return ao.reasons[i] < bo.reasons[i]
		}
	}
	if a.KeyID != b.KeyID {
		return a.KeyID < b.KeyID
	}
	if a.Algorithm != b.Algorithm {
		return a.Algorithm < b.Algorithm
	}
	if a.PublicKey != b.PublicKey {
		return a.PublicKey < b.PublicKey
	}
	// The same key under the same id, twice. The candidates are walked in envelope order, so the earlier one
	// stays.
	return false
}

// tierRank orders the tiers a signed manifest can have: failed, known, trusted.
func tierRank(t Tier) int {
	switch t {
	case TierTrusted:
		return 2
	case TierKnown:
		return 1
	}
	return 0
}

// allowlistRank says how near a verified candidate is to the allowlist: 0 with standing, 1 for an allowlisted key
// whose scope does not cover the origin, 2 for a key that is not allowlisted, 3 for a revoked key.
func allowlistRank(c *Candidate) int {
	switch {
	case c.Standing:
		return 0
	case c.OutOfScope:
		return 1
	case c.Revoked:
		return 3
	}
	return 2
}

// fail sets the failed tier with its reasons and returns the decision.
func (d Decision) fail(reason Reason, detail string, more ...Reason) Decision {
	d.Tier = TierFailed
	d.Reasons = append([]Reason{reason}, more...)
	d.Detail = detail
	d.Determining = nil
	d.RequireUnitHashes = false
	for i := range d.Candidates {
		d.Candidates[i].Determining = false
	}
	return d
}

// warn adds a warning.
func (d *Decision) warn(code, keyID, detail string) {
	d.Warnings = append(d.Warnings, Warning{Code: code, KeyID: keyID, Detail: detail})
}

// failedSignatureHints names the likely cause when a well-formed envelope fails only on the cryptographic check:
// rewritten line endings when the signature is valid over the same text with the other line endings, and a stale
// envelope otherwise. The check with other bytes is made for the hint alone. Its result never reaches the tier.
func (d *Decision) failedSignatureHints(in Input, result signature.Result,
	verify func(manifest, envelope []byte) signature.Result) {
	if result.Reason != signature.ReasonSignatureInvalid {
		return
	}
	var other []byte
	switch {
	case bytes.Contains(in.Manifest, []byte("\r\n")):
		other = bytes.ReplaceAll(in.Manifest, []byte("\r\n"), []byte("\n"))
	case bytes.Contains(in.Manifest, []byte("\n")):
		other = bytes.ReplaceAll(in.Manifest, []byte("\n"), []byte("\r\n"))
	}
	if other != nil && verify(other, in.Envelope.data).Verified {
		d.warn(HintCRLFSuspected, "", "the signature is valid over the manifest with the other line endings: "+
			"version control converted the file; mark it -text in .gitattributes")
		return
	}
	d.warn(HintStaleEnvelopeSuspected, "", "the envelope is well formed and its signature is not valid over these "+
		"bytes: the envelope was probably made for another version of the manifest")
}

// namesKey reports whether the entry can match a key.
func (r RevokedKey) namesKey() bool {
	if r.PublicKey == "" {
		return r.KeyID != ""
	}
	for _, row := range signature.Registry() {
		if signature.ValidPublicKey(row.Name, r.PublicKey) {
			return true
		}
	}
	return false
}

// revoked reports whether the consumer lists the candidate's key as revoked. Every entry names a key.
func revoked(list []RevokedKey, c *Candidate) bool {
	for _, r := range list {
		if (r.KeyID == "" || r.KeyID == c.KeyID) && (r.PublicKey == "" || r.PublicKey == c.PublicKey) {
			return true
		}
	}
	return false
}

// declaresSigning reports whether the manifest declares trust.content_integrity.signing.enabled: true.
//
// The declaration limits: with Options.RequireDeclaredSignature it makes a manifest without an envelope failed.
// So a declaration that is written and cannot be read, at any of its four levels, is read as the restrictive
// value, true. Only a manifest that does not write it declares nothing (rule R3 of docs/spec-findings.md).
func declaresSigning(m *manifest.Manifest) bool {
	if m == nil {
		return false
	}
	contentIntegrity := m.Trust.Value().ContentIntegrity
	signing := contentIntegrity.Value().Signing
	enabled := signing.Value().Enabled
	if m.Trust.IsInvalid() || contentIntegrity.IsInvalid() || signing.IsInvalid() || enabled.IsInvalid() {
		return true
	}
	return enabled.Or(false)
}

// declaredKeyID returns trust.content_integrity.signing.key_id when the manifest declares one.
func declaredKeyID(m *manifest.Manifest) (string, bool) {
	if m == nil {
		return "", false
	}
	key, ok := m.Trust.Value().ContentIntegrity.Value().Signing.Value().KeyID.Get()
	return key, ok && key != ""
}

// hasVerifiedKeyID reports whether a verified candidate has the key id.
func hasVerifiedKeyID(candidates []Candidate, keyID string) bool {
	for _, c := range candidates {
		if c.Checked == signature.StatusVerified && c.KeyID == keyID {
			return true
		}
	}
	return false
}

// expired reports whether the manifest's root temporal.valid_until is before now. A value that cannot be read,
// and a decision with no time, count as expired: the setting limits, so what cannot be evaluated is read as the
// most restrictive answer. A manifest with no valid_until never expires.
//
// The root block is read here and not through manifest.EffectiveTemporal, which answers for a unit: it merges
// the root block into the unit's, and a root block that is not a mapping merges as nothing. This function is
// about the manifest as a whole, so it reads such a block as expired itself.
func expired(m *manifest.Manifest, now time.Time) bool {
	if m == nil {
		return false
	}
	if m.Temporal.IsInvalid() {
		return true
	}
	until := m.Temporal.Value().ValidUntil
	if until.IsAbsent() {
		return false
	}
	text, ok := until.Get()
	if !ok || now.IsZero() {
		return true
	}
	bound, err := temporal.ParseBound(text)
	if err != nil || !bound.Valid() {
		return true
	}
	return now.After(bound.Last())
}

// clip shortens text from an envelope before it goes into a message.
func clip(s string) string {
	const max = 80
	if len(s) <= max {
		return s
	}
	return strings.ToValidUTF8(s[:max], "") + "..."
}

func errText(err error) string {
	if err == nil {
		return "unknown error"
	}
	return err.Error()
}
