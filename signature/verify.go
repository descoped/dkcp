package signature

import (
	"encoding/base64"
	"strconv"
	"unicode/utf8"
)

// Status is the result of checking one candidate.
type Status string

const (
	// StatusVerified: the signature is valid over the manifest bytes under the declared algorithm.
	StatusVerified Status = "verified"
	// StatusFailed: the key or signature encoding is wrong, or the cryptographic check failed.
	StatusFailed Status = "failed"
	// StatusUnsupported: the algorithm is not registered, or this build does not implement it. Nothing was checked.
	// An unsupported additional signature never counts toward a tier and is never dropped: a caller reports it.
	StatusUnsupported Status = "unsupported"
)

// Candidate is one signature of an envelope with the result of checking it.
type Candidate struct {
	// Position is 0 for the top-level signature and 1 to 4 for additional_signatures[Position-1].
	Position int
	// KeyID, Algorithm and PublicKey are the candidate's strings, exactly as the allowlist binding compares them.
	KeyID     string
	Algorithm string
	PublicKey string
	// Registered says the algorithm is a row of the registry.
	Registered bool
	// Implemented says this build can verify the algorithm (see [Implemented]).
	Implemented bool
	// QuantumSafe is the quantum_safe value of the registry row. It is false for an unregistered algorithm.
	QuantumSafe bool
	// Status is the result of the check.
	Status Status
	// Reason says why the status is failed or unsupported. It is empty for a verified candidate.
	Reason Reason
}

// Result is the result of verifying an envelope against a manifest.
type Result struct {
	// Verified is true when the envelope is well formed, the top-level signature verified, and every additional
	// signature in an implemented algorithm verified. When it is false, the tier is failed whatever the allowlist
	// says.
	Verified bool
	// Reason says why Verified is false: the parse error of a malformed envelope, or else the reason of the first
	// candidate, in envelope order, that makes the result fail. It is empty when Verified is true.
	Reason Reason
	// Rule is the number of the strict parsing rule a malformed envelope breaks, 1 to 7, and 0 otherwise.
	Rule int
	// Detail is text for people.
	Detail string
	// Candidates holds every signature of the envelope in envelope order, the top level first. Every one is
	// checked, also after an earlier one failed. It is empty when the envelope is malformed.
	Candidates []Candidate
}

// Unsupported returns the candidates that were not checked because their algorithm is not registered or not
// implemented. A caller must report them (SPEC.md §16.2a).
func (r Result) Unsupported() []Candidate {
	var unsupported []Candidate
	for _, c := range r.Candidates {
		if c.Status == StatusUnsupported {
			unsupported = append(unsupported, c)
		}
	}
	return unsupported
}

// VerifiedCandidates returns the candidates whose signature verified, and none at all when the result is not
// verified. It is what a caller matches against an allowlist. Candidates itself also holds entries that were not
// checked: an unsupported entry still carries the key id and public key its author wrote, so matching every
// candidate would let anyone claim an allowlisted key by copying its two strings beside a garbage signature.
func (r Result) VerifiedCandidates() []Candidate {
	if !r.Verified {
		return nil
	}
	var verified []Candidate
	for _, c := range r.Candidates {
		if c.Status == StatusVerified {
			verified = append(verified, c)
		}
	}
	return verified
}

// SharedComponentKey reports whether two verified candidates of the envelope hold the same Ed25519 key or the same
// ML-DSA key, as a whole key or as a component of a hybrid key. Such an envelope verifies; a caller should warn,
// because one compromised key then counts twice (RFC-0033 §5.3). Like [Result.VerifiedCandidates] it looks only at
// what verified, so it is false for a result that is not verified and for an entry that was not checked.
func (r Result) SharedComponentKey() bool {
	verified := r.VerifiedCandidates()
	for i, a := range verified {
		for _, b := range verified[i+1:] {
			if SharesComponentKey(a.Algorithm, a.PublicKey, b.Algorithm, b.PublicKey) {
				return true
			}
		}
	}
	return false
}

// Verify parses envelope, the content of a <manifest>.sig file, and checks every signature in it against manifest,
// the exact bytes of the manifest file. It never panics and has no error return: every problem, from a malformed
// envelope to an error in the cryptographic library, is a Result that is not verified, with a reason.
//
// Verify is for an envelope file that exists. A manifest with no <manifest>.sig file is unsigned, which is another
// result than failed, and the caller's to give: an empty file passed here is a malformed envelope.
//
// Verify does not read an allowlist and does not choose a tier. The caller decides which verified candidate
// determines the tier.
func Verify(manifest, envelope []byte) Result {
	env, perr := parseEnvelope(envelope)
	if perr != nil {
		return Result{Reason: perr.Reason, Rule: perr.Rule, Detail: perr.Error()}
	}
	return VerifyEnvelope(manifest, env)
}

// VerifyEnvelope checks every signature of a parsed envelope against the manifest bytes. See [Verify].
func VerifyEnvelope(manifest []byte, env Envelope) Result {
	return production.verify(manifest, env)
}

// checkShape holds an Envelope that was built by hand to the rules the parser applies to a file, so that
// [VerifyEnvelope] cannot be used to go around them.
func checkShape(env Envelope) *Error {
	if len(env.Additional) > 0 && env.Algorithm != EdDSA {
		return malformed(ReasonEnvelopeAdditionalTopLevel, 7, memberAdditional,
			"additional_signatures is allowed only under a top-level EdDSA signature")
	}
	if len(env.Additional) > MaxAdditionalSignatures {
		return malformed(ReasonEnvelopeAdditionalTooMany, 7, memberAdditional, "too many additional signatures")
	}
	for position, entry := range env.Entries() {
		memberRule, base64Rule, name := 5, 6, candidateName(position)
		if position > 0 {
			memberRule, base64Rule = 7, 7
		}
		for _, text := range [...]string{entry.KeyID, entry.Algorithm, entry.PublicKey, entry.Signature} {
			if !utf8.ValidString(text) {
				return malformed(ReasonEnvelopeLoneSurrogate, memberRule, name, "a member is not valid Unicode")
			}
		}
		if entry.KeyID == "" {
			return malformed(ReasonEnvelopeKeyIDEmpty, memberRule, name, "key_id is empty")
		}
		if !canonicalBase64(entry.PublicKey) || !canonicalBase64(entry.Signature) {
			return malformed(ReasonEnvelopeBase64NotCanonical, base64Rule, name,
				"public_key or signature is not canonical base64")
		}
	}
	return nil
}

// verifier holds the table a verification runs against. Production code has exactly one, over the registry. Tests
// build others to prove that the algorithm name selects the row and that the row's constants are what is enforced.
type verifier struct {
	table       []Row
	implemented func(Row) bool
}

var production = verifier{table: registry[:], implemented: selfTested}

func (v verifier) verify(manifest []byte, env Envelope) Result {
	if perr := checkShape(env); perr != nil {
		return Result{Reason: perr.Reason, Rule: perr.Rule, Detail: perr.Error()}
	}
	entries := env.Entries()
	result := Result{Verified: true, Candidates: make([]Candidate, 0, len(entries))}
	for position, entry := range entries {
		c := v.check(position, entry, manifest)
		result.Candidates = append(result.Candidates, c)
		// The top-level signature is never skipped, so there an unsupported algorithm fails the envelope. An
		// unsupported additional signature is recorded and changes nothing.
		fatal := c.Status == StatusFailed || (c.Status == StatusUnsupported && position == 0)
		if fatal && result.Verified {
			result.Verified = false
			result.Reason = c.Reason
			result.Detail = "candidate " + candidateName(position) + ": " + string(c.Reason)
		}
	}
	return result
}

// check verifies one entry. The algorithm is looked up by its name and by nothing else: nothing here derives an
// algorithm from the key.
func (v verifier) check(position int, entry Entry, manifest []byte) Candidate {
	c := Candidate{Position: position, KeyID: entry.KeyID, Algorithm: entry.Algorithm, PublicKey: entry.PublicKey}
	row, registered := lookupIn(v.table, entry.Algorithm)
	if !registered {
		c.Status, c.Reason = StatusUnsupported, ReasonAlgorithmUnregistered
		return c
	}
	c.Registered = true
	c.QuantumSafe = row.QuantumSafe
	if !v.implemented(row) {
		c.Status, c.Reason = StatusUnsupported, ReasonAlgorithmUnimplemented
		return c
	}
	c.Implemented = true
	c.Status, c.Reason = verifyEntry(row, entry, manifest)
	return c
}

// verifyEntry confirms the encoding of the key and the signature against the row, then runs the row's construction.
func verifyEntry(row Row, entry Entry, manifest []byte) (Status, Reason) {
	// Both strings are canonical base64 here: the parser and checkShape have required it.
	publicKey, err := base64.StdEncoding.Strict().DecodeString(entry.PublicKey)
	if err != nil {
		return StatusFailed, ReasonPublicKeyEncoding
	}
	sig, err := base64.StdEncoding.Strict().DecodeString(entry.Signature)
	if err != nil {
		return StatusFailed, ReasonSignatureLength
	}
	if reason := row.checkEncoding(publicKey, sig); reason != "" {
		return StatusFailed, reason
	}
	if valid, _ := runConstruction(row, publicKey, manifest, sig); !valid {
		return StatusFailed, ReasonSignatureInvalid
	}
	return StatusVerified, ""
}

func candidateName(position int) string {
	if position == 0 {
		return "top level"
	}
	return memberAdditional + "[" + strconv.Itoa(position-1) + "]"
}
