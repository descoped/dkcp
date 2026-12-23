// Package signature reads, verifies and writes the detached signature of a KCP manifest.
//
// A manifest's signature is carried in a signature envelope: one JSON object in the file <manifest>.sig, over the
// exact bytes of the manifest file (SPEC.md §16.2a, RFC-0032). The envelope names its algorithm, and the algorithm
// must be a row of the closed KCP Signature Algorithm Registry: EdDSA (Ed25519) or ML-DSA-65-Ed25519 (the RFC 10073
// composite of ML-DSA-65 and Ed25519, RFC-0033).
//
// The package has four parts:
//
//   - [ParseEnvelope] applies the strict parsing rules. A malformed envelope is an error with a [Reason], never a
//     panic.
//   - [Registry], [Lookup] and [Implemented] expose the registry. It is a constant table in this package and is
//     never loaded at run time.
//   - [Verify] checks every signature of an envelope against the manifest bytes and returns one [Candidate] for
//     each, in envelope order.
//   - [GenerateKey], [ParsePrivateKey] and [Sign] are the producer side.
//
// The package does not decide a trust tier. Which candidate determines the tier depends on the consumer's allowlist,
// which is the trust package's concern. [Result] carries everything that decision needs.
//
// The package depends on the Go standard library only.
package signature
