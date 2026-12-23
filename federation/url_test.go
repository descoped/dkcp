package federation

import "testing"

// Rule: two manifest URLs are the same manifest when their identity is the
// same text, and the signature envelope is looked for beside the manifest
// (SPEC §3.6, §16.2a; findings FD3 and FD8).
func TestConformanceURLIdentityVectors(t *testing.T) {
	var file struct {
		Vectors []struct {
			Name         string  `json:"name"`
			URL          string  `json:"url"`
			Identity     *string `json:"identity"`
			State        string  `json:"state"`
			SignatureURL *string `json:"signature_url"`
			Open         bool    `json:"_open"`
		} `json:"vectors"`
	}
	readVectors(t, "url-identity.json", &file)
	ran, open := 0, 0
	for _, v := range file.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			identity, state, _ := Identity(v.URL)
			wantIdentity, wantSignature := "", ""
			if v.Identity != nil {
				wantIdentity = *v.Identity
			}
			if v.SignatureURL != nil {
				wantSignature = *v.SignatureURL
			}
			if identity != wantIdentity || string(state) != v.State {
				t.Errorf("Identity(%q) = %q, %q; want %q, %q", v.URL, identity, state, wantIdentity, v.State)
			}
			if got := SignatureURL(v.URL); got != wantSignature {
				t.Errorf("SignatureURL(%q) = %q, want %q", v.URL, got, wantSignature)
			}
			if identity == "" {
				return
			}
			// An identity is its own identity: normalising twice changes
			// nothing, so the visited set has one key per manifest.
			if again, state, _ := Identity(identity); again != identity || state != "" {
				t.Errorf("Identity(%q) = %q, %q: not stable", identity, again, state)
			}
		})
		ran++
		if v.Open {
			open++
		}
	}
	if ran != wantURLVectors || open != wantURLOpen {
		t.Fatalf("ran %d vectors, %d open; want %d and %d", ran, open, wantURLVectors, wantURLOpen)
	}
}
