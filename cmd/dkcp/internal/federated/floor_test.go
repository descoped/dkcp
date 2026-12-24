package federated

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/trust"
)

// requiring is a manifest with the fields as its trust.agent_requirements.
func requiring(t *testing.T, fields string) *manifest.Manifest {
	t.Helper()
	text := head + "units: []\n"
	if fields != "" {
		text = "trust: {agent_requirements: {" + fields + "}}\n" + text
	}
	m, _ := manifest.Parse([]byte(text), document.Limits{})
	if m == nil {
		t.Fatalf("not a manifest: %s", text)
	}
	return m
}

// TestFloorOf (C21, finding FD36): what a governing manifest passes on, and
// which requirements of the governed one are weaker.
func TestFloorOf(t *testing.T) {
	const (
		noAttestation = "does not require attestation"
		noWay         = "declares neither"
		provider      = "trusts a provider"
		otherURL      = "its attestation_url differs"
		otherKeys     = "attestation_jwks"
		unreadable    = "cannot be read"
		require       = "require_attestation: true, "
		a, ab         = `trusted_providers: [a.example]`, `trusted_providers: [a.example, b.example]`
		url           = `attestation_url: "https://a.example/v1"`
		jwks          = `, attestation_jwks: "https://a.example/keys"`
	)
	for _, tt := range []struct {
		name, governing, governed string
		// weaker is part of the reason, and "" for requirements that are met.
		weaker string
	}{
		{"the requirement alone, met", require, require, ""},
		{"nothing declared", require, "", noAttestation},
		{"not required", require + a, a, noAttestation},
		{"a requirement without its provider", require + a, require, noWay},
		{"the same provider", require + a, require + a, ""},
		{"fewer providers", require + ab, require + a, ""},
		{"one more provider", require + a, require + ab, provider},
		{"an empty list accepts nobody", require + a, require + "trusted_providers: []", ""},
		{"nobody is accepted, and one is", require + "trusted_providers: []", require + a, provider},
		{"the same endpoint", require + url, require + url, ""},
		{"another endpoint", require + url, require + strings.Replace(url, "v1", "v2", 1), otherURL},
		{"the same keys", require + url + jwks, require + url + jwks, ""},
		{"other keys", require + url + jwks, require + url + strings.Replace(jwks, "keys", "old", 1), otherKeys},
		{"the certificate in place of the keys", require + url + jwks, require + url, otherKeys},
		{"keys in place of the certificate", require + url, require + url + jwks, otherKeys},
		// Either of the two satisfies the requirement, so one alone is no less.
		{"one of the two ways: the provider", require + a + ", " + url, require + a, ""},
		{"one of the two ways: the endpoint", require + a + ", " + url, require + url, ""},
		{"a way the governing one does not have: the provider", require + url, require + a, provider},
		{"a way the governing one does not have: the endpoint", require + a, require + a + ", " + url, otherURL},
		{"any attestation will do", require, require + ab + ", " + url, ""},
		{"providers without the requirement", a, "", noWay},
		{"more is required than asked for", a, require + a, ""},
		// On the governing side a value that cannot be read is the strictest.
		{"governing: the requirement unreadable", "require_attestation: maybe, ", "", noAttestation},
		{"governing: the list unreadable", require + "trusted_providers: 5", require + a, provider},
		{"governing: an entry unreadable", require + "trusted_providers: [a.example, [b.example]]", require + a, ""},
		{"governing: the endpoint unreadable", require + "attestation_url: [x]", require + url, otherURL},
		{"governing: the keys unreadable", require + url + ", attestation_jwks: [x]", require + url, otherKeys},
		// On the governed side it is nothing declared.
		{"governed: the requirement unreadable", require, "require_attestation: maybe", "its require_attestation cannot be read"},
		{"governed: the list unreadable", require + a, require + "trusted_providers: 5", noWay},
		{"governed: the only entry unreadable", require + a, require + "trusted_providers: [[a.example]]", noWay},
		{"governed: the endpoint unreadable", require + url, require + "attestation_url: [x]", noWay},
		{"governed: the keys unreadable", require + url + jwks, require + url + ", attestation_jwks: [x]", otherKeys},
	} {
		t.Run(tt.name, func(t *testing.T) {
			governed := requiring(t, tt.governed)
			for _, off := range []string{"", "propagate_to_governed: false"} {
				if f := FloorOf(requiring(t, strings.TrimSuffix(tt.governing, ", ")+", "+off), governed); f != nil {
					t.Errorf("%q: a floor without propagation: %+v", off, f)
				}
			}
			for _, on := range []string{"true", "maybe"} {
				f := FloorOf(requiring(t, "propagate_to_governed: "+on+", "+tt.governing), governed)
				if f == nil {
					t.Fatal("no floor")
				}
				if (f.Weaker == "") != (tt.weaker == "") || !strings.Contains(f.Weaker, tt.weaker) {
					t.Errorf("propagate %s: weaker %q, want %q", on, f.Weaker, tt.weaker)
				}
			}
		})
	}

	if f := FloorOf(requiring(t, "propagate_to_governed: true"), requiring(t, "")); f != nil {
		t.Errorf("a manifest that requires nothing: %+v", f)
	}
	for _, block := range []string{"trust: 5\n", "trust: {agent_requirements: 5}\n"} {
		m, _ := manifest.Parse([]byte(block+head+"units: []\n"), document.Limits{})
		if f := FloorOf(m, requiring(t, require+a)); f == nil || !f.RequireAttestation || !strings.Contains(f.Weaker, unreadable) {
			t.Errorf("%q: %+v", block, f)
		}
	}
}

// TestFloorOfAnEntry: which entries put a floor on the manifest that declares
// them. The declared manifest governs the declaring one (SPEC.md:774) and never
// the other way round.
func TestFloorOfAnEntry(t *testing.T) {
	const (
		demands = "trust: {agent_requirements: {require_attestation: true, trusted_providers: [a.example], propagate_to_governed: true}}\n"
		unit    = "units:\n  - {id: %, path: a.md, intent: \"What is it?\", scope: global, audience: [agent]}\n"
	)
	leaf := func(id, more string) string { return more + head + strings.ReplaceAll(unit, "%", id) }
	entry := func(id, more string) string {
		return "  - {id: " + id + ", url: \"https://" + id + ".example/k.yaml\", local_mirror: " + id + ".yaml" + more + "}\n"
	}
	for _, tt := range []struct {
		name  string
		files map[string]string
		depth int
		// want are the entries with a floor that the declaring manifest does not meet.
		want []string
	}{
		{"governs", map[string]string{"": entry("s", ", relationship: governs"), "s": leaf("s", demands)}, 1, []string{"s"}},
		{"a misspelt governs", map[string]string{"": entry("s", ", relationship: govern"), "s": leaf("s", demands)}, 1, []string{"s"}},
		{"other relationships", map[string]string{
			"":  entry("s", ", relationship: peer") + entry("t", "") + entry("u", ", relationship: child"),
			"s": leaf("s", demands), "t": leaf("t", demands), "u": leaf("u", demands)}, 1, nil},
		{"the declaring manifest demands", map[string]string{"trust": demands, "": entry("s", ", relationship: governs"), "s": leaf("s", "")}, 1, nil},
		{"outside its window", map[string]string{"": entry("s", ", relationship: governs, temporal: {valid_until: \"2020-01-01\"}"), "s": leaf("s", demands)}, 1, nil},
		{"not read", map[string]string{"": entry("s", ", relationship: governs")}, 1, nil},
		{"refused by its signature", map[string]string{"": entry("s", ", relationship: governs"), "s": leaf("s", demands), "s.yaml.sig": "{}"}, 1, nil},
		// The first entry has the manifest, and the second one says that it governs.
		{"one url under two entries", map[string]string{
			"": entry("s", "") + "  - {id: again, url: \"https://s.example/k.yaml\", relationship: governs}\n", "s": leaf("s", demands)}, 1, []string{"again"}},
		{"of a declared manifest", map[string]string{
			"": entry("s", ""), "s": leaf("s", "manifests:\n"+entry("t", ", relationship: governs")), "t": leaf("t", demands)}, 2, []string{"t"}},
		{"the first manifest governs a declared one", map[string]string{"trust": demands,
			"": entry("s", ""), "s": leaf("s", "manifests:\n  - {id: up, url: \"https://up.example/k.yaml\", local_mirror: knowledge.yaml, relationship: governs}\n")}, 2, []string{"up"}},
		{"itself", map[string]string{"trust": demands, "": "  - {id: self, url: \"https://self.example/k.yaml\", local_mirror: knowledge.yaml, relationship: governs}\n"}, 1, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			text := tt.files["trust"] + head + "manifests:\n" + tt.files[""] + strings.ReplaceAll(unit, "%", "own")
			for name, content := range tt.files {
				if name == "" || name == "trust" {
					continue
				}
				if !strings.HasSuffix(name, ".sig") {
					name += ".yaml"
				}
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(dir, "knowledge.yaml"), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			m, _ := manifest.Parse([]byte(text), document.Limits{})
			now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			r, err := Resolve(t.Context(), Input{Manifest: m, Root: root, Name: "knowledge.yaml", At: temporal.Day(now), Now: now, Depth: tt.depth,
				Decision: trust.Decision{Tier: trust.TierUnsigned}})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for i := range r.Sources {
				if text := r.WeakerThanFloor(i, "knowledge.yaml"); text != "" {
					got = append(got, r.Sources[i].Entry.ID)
					governed := "knowledge.yaml"
					if tt.depth == 2 {
						governed = "'s'"
					}
					if !strings.Contains(text, "'"+r.Sources[i].Entry.ID+"'") || !strings.Contains(text, governed) {
						t.Errorf("the text does not name both manifests: %s", text)
					}
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("weaker than the floor of %v, want %v", got, tt.want)
			}
		})
	}
}
