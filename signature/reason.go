package signature

// Reason is the stable code of a refusal: why an envelope is malformed, why a candidate did not verify, or why a
// key or a signing request was refused. Tests and other programs match on the code. The text of an error may
// change; a code never does.
type Reason string

// Reasons an envelope is malformed under the strict parsing rules of SPEC.md §16.2a.
const (
	// ReasonEnvelopeTooLarge: the file exceeds 64 KiB ([MaxEnvelopeSize], rule
	// 1).
	ReasonEnvelopeTooLarge Reason = "envelope_too_large"
	// ReasonEnvelopeBOM: the file starts with a UTF-8 byte order mark (rule 2).
	ReasonEnvelopeBOM Reason = "envelope_bom"
	// ReasonEnvelopeNotUTF8: the file is not valid UTF-8 (rule 2).
	ReasonEnvelopeNotUTF8 Reason = "envelope_not_utf8"
	// ReasonEnvelopeNotJSON: the content is not exactly one JSON value with only JSON whitespace around it (rule 3).
	ReasonEnvelopeNotJSON Reason = "envelope_not_json"
	// ReasonEnvelopeNotObject: the JSON value is not an object (rule 4).
	ReasonEnvelopeNotObject Reason = "envelope_not_object"
	// ReasonEnvelopeDuplicateMember: the envelope object, or an element of additional_signatures, has two members
	// with the same name (rules 4 and 7).
	ReasonEnvelopeDuplicateMember Reason = "envelope_duplicate_member"
	// ReasonEnvelopeMemberMissing: key_id, algorithm, public_key or signature is absent (rules 5 and 7).
	ReasonEnvelopeMemberMissing Reason = "envelope_member_missing"
	// ReasonEnvelopeMemberNotString: key_id, algorithm, public_key or signature is not a JSON string (rules 5 and 7).
	ReasonEnvelopeMemberNotString Reason = "envelope_member_not_string"
	// ReasonEnvelopeLoneSurrogate: key_id, algorithm, public_key or signature
	// contains an unpaired escaped surrogate, so its value is not a sequence of
	// Unicode scalar values (rules 5 and 7; see the findings).
	ReasonEnvelopeLoneSurrogate Reason = "envelope_lone_surrogate"
	// ReasonEnvelopeKeyIDEmpty: key_id is the empty string (rules 5 and 7).
	ReasonEnvelopeKeyIDEmpty Reason = "envelope_key_id_empty"
	// ReasonEnvelopeBase64NotCanonical: public_key or signature is not canonical base64 (rules 6 and 7).
	ReasonEnvelopeBase64NotCanonical Reason = "envelope_base64_not_canonical"
	// ReasonEnvelopeAdditionalTopLevel: additional_signatures is present, is not an empty array, and the top-level
	// algorithm is not EdDSA (rule 7).
	ReasonEnvelopeAdditionalTopLevel Reason = "envelope_additional_top_level_not_eddsa"
	// ReasonEnvelopeAdditionalNotArray: additional_signatures is not an array (rule 7).
	ReasonEnvelopeAdditionalNotArray Reason = "envelope_additional_not_array"
	// ReasonEnvelopeAdditionalTooMany: additional_signatures has more than 4
	// elements ([MaxAdditionalSignatures], rule 7).
	ReasonEnvelopeAdditionalTooMany Reason = "envelope_additional_too_many"
	// ReasonEnvelopeAdditionalNotObject: an element of additional_signatures is not an object (rule 7).
	ReasonEnvelopeAdditionalNotObject Reason = "envelope_additional_element_not_object"
	// ReasonEnvelopeAdditionalUnknownMember: an element of additional_signatures has a member other than key_id,
	// algorithm, public_key and signature (rule 7). A nested additional_signatures is such a member.
	ReasonEnvelopeAdditionalUnknownMember Reason = "envelope_additional_unknown_member"
)

// Reasons a candidate did not verify.
const (
	// ReasonAlgorithmUnregistered: the algorithm is not in the registry.
	ReasonAlgorithmUnregistered Reason = "signature_algorithm_unregistered"
	// ReasonAlgorithmUnimplemented: the algorithm is registered, but this build
	// cannot verify it: its known-answer self-test failed.
	ReasonAlgorithmUnimplemented Reason = "signature_algorithm_unimplemented"
	// ReasonPublicKeyEncoding: the decoded public key does not have the prefix
	// and exact length that the registry defines.
	ReasonPublicKeyEncoding Reason = "signature_public_key_encoding"
	// ReasonSignatureLength: the decoded signature does not have the exact
	// length that the registry defines.
	ReasonSignatureLength Reason = "signature_length"
	// ReasonSignatureInvalid: the cryptographic verification failed.
	ReasonSignatureInvalid Reason = "signature_invalid"
)

// Reasons a key or a signing request is refused.
const (
	// ReasonKeyMalformed: the private key file is not one PKCS#8 PEM block of a registered algorithm.
	ReasonKeyMalformed Reason = "key_malformed"
	// ReasonKeyIDInvalid: a key id to be written violates the rules of
	// CheckKeyID: it is empty, exceeds 256 bytes, is not valid UTF-8, contains a
	// control character, or starts or ends with white space.
	ReasonKeyIDInvalid Reason = "key_id_invalid"
	// ReasonKeyReuse: two signatures of one envelope would share a public key, or the Ed25519 component of a hybrid
	// key equals an EdDSA key of the same envelope (RFC-0033 §5.3).
	ReasonKeyReuse Reason = "key_reuse"
	// ReasonSignShape: the request would produce an envelope that the strict
	// parser rejects, such as additional signatures under a top-level algorithm
	// other than EdDSA, or more than four of them.
	ReasonSignShape Reason = "sign_shape"
	// ReasonSignFailed: the cryptographic library failed to generate a key or a
	// signature.
	ReasonSignFailed Reason = "sign_failed"
)

// Error is the error type of this package. Every error the package returns is an *Error, so a caller can always
// read the code with errors.As.
type Error struct {
	// Reason is the stable code.
	Reason Reason
	// Rule is the number of the strict parsing rule of SPEC.md §16.2a that the envelope breaks, 1 to 7. It is 0 for
	// an error that is not a parse error.
	Rule int
	// Path names the place in the envelope, such as "signature" or "additional_signatures[1].key_id". It may be
	// empty.
	Path string
	// Detail is text for people. It is never matched by tests.
	Detail string
}

// Error returns the code, the place and the detail in one line.
func (e *Error) Error() string {
	s := "signature: " + string(e.Reason)
	if e.Path != "" {
		s += " at " + e.Path
	}
	if e.Detail != "" {
		s += ": " + e.Detail
	}
	return s
}
