package trust_test

import (
	"fmt"

	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/trust"
)

// A manifest signed by a key that the consumer allowlists for one organisation, loaded from a repository of that
// organisation, is trusted. The same manifest without its envelope is refused, because the origin is pinned.
func ExampleDecide() {
	manifest := []byte("kcp_version: \"0.6\"\nproject: handbook\nversion: 1.0.0\nunits: []\n")

	// The producer's side: a key and a signature envelope. A real key is read with signature.ParsePrivateKey.
	key, err := signature.GenerateKey(signature.EdDSA)
	if err != nil {
		fmt.Println(err)
		return
	}
	envelope, err := signature.Sign(manifest, signature.Signer{KeyID: "acme-2026", Key: key})
	if err != nil {
		fmt.Println(err)
		return
	}

	// The consumer's side: the allowlist, read with trust.ReadAllowlist from the consumer's own directory.
	allowlist, _ := trust.ParseAllowlist([]byte("version: 1\nkeys:\n" +
		"  - key_id: acme-2026\n    public_key: " + key.PublicKey() + "\n" +
		"    scope:\n      domains: [\"github.com/Acme\"]\n"))
	origin := trust.Origin{Value: trust.NormalizeOrigin("git@github.com:Acme/handbook.git"), Evidence: trust.EvidenceAsserted}

	signed := trust.Decide(trust.Input{Manifest: manifest, Envelope: trust.EnvelopeBytes(envelope), Allowlist: allowlist, Origin: origin})
	fmt.Println(signed.Tier, signed.ServingAllowed(), signed.Determining.KeyID)

	stripped := trust.Decide(trust.Input{Manifest: manifest, Envelope: trust.NoEnvelope(), Allowlist: allowlist, Origin: origin})
	fmt.Println(stripped.Tier, stripped.ServingAllowed(), stripped.Reasons)

	// Output:
	// trusted true acme-2026
	// failed false [pinned_origin_unsigned]
}

// A scope domain covers an origin segment by segment.
func ExampleScopeCovers() {
	fmt.Println(trust.ScopeCovers("github.com/Acme", "github.com/Acme/handbook"))
	fmt.Println(trust.ScopeCovers("github.com/Acme", "github.com/AcmeEvil/handbook"))
	// Output:
	// true
	// false
}
