// Package trust decides how far a consumer trusts a KCP manifest, and from that what may be served from it.
//
// It joins the parts that each check one thing: the signature package verifies the detached signature envelope, the
// integrity package verifies a unit's content hash, and the manifest package holds what the manifest declares.
// This package adds the consumer's side: the allowlist of signing keys, the origin the manifest was loaded from,
// and the rules of SPEC.md §16.2, §16.2a, §16.2b and §16.3 (RFC-0018, RFC-0019, RFC-0032, RFC-0033).
//
// There are three steps.
//
//   - [ParseAllowlist] reads the consumer's allowlist file, ~/.kcp/trusted-keys.yaml. The file is the only trust
//     root, so it is read strictly: what cannot be understood is refused with a code, and a refused allowlist makes
//     every decision failed.
//   - [Decide] computes the trust tier of a manifest: trusted, known, unsigned or failed, with the reasons, the
//     signature that determined it, the pins that applied and the warnings a caller must show.
//   - [Decision.ForUnit] and [Decision.Load] decide for one unit whether its content may be served, and Load
//     returns exactly the bytes that passed the content hash check.
//
// Four rules hold everywhere in the package.
//
//   - Fail closed. Every refusal has a stable code. No input makes a function panic or return a tier above what
//     the rules give; an input that cannot be read is read as the most restrictive value.
//   - Only a verified signature is matched against the allowlist. An envelope entry that was not checked, because
//     its algorithm is not registered or not implemented, still carries the key id and the public key its author
//     wrote. It never has standing, whatever the allowlist holds.
//   - The order of signatures decides nothing. An envelope is not itself signed, so whoever delivers it can
//     reorder its signatures and remove any of them. Each verified signature is judged by itself and the tier is
//     the highest that any one gives: a valid signature more never lowers a tier.
//   - No clock and no network. The time is a field of [Input], and nothing here opens a connection or calls a
//     model. Files are read only through an [os.Root], with a size limit.
//
// The tier is the consumer's decision about the manifest as a whole. A signature says who published a manifest,
// never that its content is safe: content served from a trusted manifest is still data, not instructions.
package trust
