package trust

import (
	"context"
	"encoding/json"
	"os"
	"testing"
)

const vectorDir = "../conformance/proposed/vectors/trust/"

// The numbers of vectors the files hold. A test that reads fewer has lost cases, so each test asserts its count.
const (
	wantOriginVectors       = 121
	wantScopeVectors        = 15
	wantServingURLVectors   = 32
	wantIncludedUnitVectors = 14
)

// readVectors reads a vector file and checks what every vector must carry: a name that is not used twice, a
// note, and a basis that says whether the expected value is the specification's or a proposed answer.
func readVectors[V any](t *testing.T, name string, want int, describe func(V) (name, basis, note string)) []V {
	t.Helper()
	data, err := os.ReadFile(vectorDir + name)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Note    string `json:"_note"`
		Finding string `json:"finding"`
		Spec    string `json:"spec"`
		Vectors []V    `json:"vectors"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if file.Note == "" || file.Finding == "" || file.Spec == "" {
		t.Errorf("%s: _note, finding and spec are required", name)
	}
	seen := map[string]bool{}
	for _, v := range file.Vectors {
		vectorName, basis, note := describe(v)
		if vectorName == "" || seen[vectorName] {
			t.Errorf("%s: the vector name %q is empty or used twice", name, vectorName)
		}
		seen[vectorName] = true
		if note == "" || (basis != "spec" && basis != "proposed") {
			t.Errorf("%s: vector %s has no note or no basis", name, vectorName)
		}
	}
	if len(file.Vectors) != want {
		t.Errorf("%s: %d vectors, want %d", name, len(file.Vectors), want)
	}
	return file.Vectors
}

// TestConformanceProposedOriginVectors: NormalizeOrigin gives the origin of every vector, and that origin is in
// normal form, so Decide accepts it as it is unless it names a default port (finding TR6).
func TestConformanceProposedOriginVectors(t *testing.T) {
	type vector struct {
		Name   string `json:"name"`
		Remote string `json:"remote"`
		Origin string `json:"origin"`
		Basis  string `json:"basis"`
		Note   string `json:"note"`
	}
	vectors := readVectors(t, "origin-normalisation.json", wantOriginVectors,
		func(v vector) (string, string, string) { return v.Name, v.Basis, v.Note })
	ran := 0
	for _, v := range vectors {
		if got := NormalizeOrigin(v.Remote); got != v.Origin {
			t.Errorf("%s: NormalizeOrigin(%q) = %q, want %q", v.Name, v.Remote, got, v.Origin)
		}
		if again := canonicalOrigin(v.Origin); v.Origin != "" && again != v.Origin {
			t.Errorf("%s: the origin %q is not in normal form: %q", v.Name, v.Origin, again)
		}
		ran++
	}
	if ran != wantOriginVectors {
		t.Errorf("ran %d vectors, want %d", ran, wantOriginVectors)
	}
}

// TestConformanceProposedScopeVectors: ScopeCovers, and an allowlist entry with that one domain, give the answer
// of every vector (SPEC.md §16.2).
func TestConformanceProposedScopeVectors(t *testing.T) {
	type vector struct {
		Name   string `json:"name"`
		Domain string `json:"domain"`
		Origin string `json:"origin"`
		Covers bool   `json:"covers"`
		Basis  string `json:"basis"`
		Note   string `json:"note"`
	}
	vectors := readVectors(t, "scope-matching.json", wantScopeVectors,
		func(v vector) (string, string, string) { return v.Name, v.Basis, v.Note })
	ran := 0
	for _, v := range vectors {
		if got := ScopeCovers(v.Domain, v.Origin); got != v.Covers {
			t.Errorf("%s: ScopeCovers(%q, %q) = %v, want %v", v.Name, v.Domain, v.Origin, got, v.Covers)
		}
		key := Key{KeyID: "k", PublicKey: fixtureKey, HasScope: true, Domains: []string{v.Domain}}
		if got := key.Covers(v.Origin); got != v.Covers {
			t.Errorf("%s: Key.Covers(%q) with the domain %q = %v, want %v", v.Name, v.Origin, v.Domain, got, v.Covers)
		}
		ran++
	}
	if ran != wantScopeVectors {
		t.Errorf("ran %d vectors, want %d", ran, wantScopeVectors)
	}
}

// TestConformanceProposedServingURLVectors: MatchServingURL gives the answer of every vector (SPEC.md §3.12).
func TestConformanceProposedServingURLVectors(t *testing.T) {
	type vector struct {
		Name      string   `json:"name"`
		Retrieved string   `json:"retrieved"`
		Declared  []string `json:"declared"`
		Match     bool     `json:"match"`
		Basis     string   `json:"basis"`
		Note      string   `json:"note"`
	}
	vectors := readVectors(t, "serving-url-matching.json", wantServingURLVectors,
		func(v vector) (string, string, string) { return v.Name, v.Basis, v.Note })
	ran := 0
	for _, v := range vectors {
		if got := MatchServingURL(v.Retrieved, v.Declared); got != v.Match {
			t.Errorf("%s: MatchServingURL(%q, %q) = %v, want %v", v.Name, v.Retrieved, v.Declared, got, v.Match)
		}
		ran++
	}
	if ran != wantServingURLVectors {
		t.Errorf("ran %d vectors, want %d", ran, wantServingURLVectors)
	}
}

// TestConformanceProposedIncludedUnitVectors: what a unit of an included manifest may do has the answer of every
// vector (findings MC9 and RD4).
func TestConformanceProposedIncludedUnitVectors(t *testing.T) {
	type vector struct {
		Name            string `json:"name"`
		Tier            Tier   `json:"tier"`
		Include         string `json:"include"`
		Kind            string `json:"kind"`
		LoadEligible    bool   `json:"load_eligible"`
		Content         string `json:"content"`
		Code            string `json:"code"`
		StandingContext bool   `json:"standing_context"`
		ShownTier       Tier   `json:"shown_tier"`
		Basis           string `json:"basis"`
		Note            string `json:"note"`
	}
	vectors := readVectors(t, "included-units.json", wantIncludedUnitVectors,
		func(v vector) (string, string, string) { return v.Name, v.Basis, v.Note })
	root, _ := contentDir(t)
	for _, v := range vectors {
		if v.Include != "verified" && v.Include != "unverified" {
			t.Errorf("%s: include %q", v.Name, v.Include)
		}
		lines := "path: x\nkind: " + v.Kind + "\naction_scope:\n  tools: [Read]\n"
		if v.LoadEligible {
			lines += "load_eligible: true\n"
		}
		d, verified := Decision{Tier: v.Tier}, v.Include == "verified"
		got := d.ForIncluded(context.Background(), root, unitOf(t, lines), Included{Verified: verified, Path: "doc.md"}, ServeOptions{})
		if string(got.Outcome) != v.Content || got.Code != v.Code || got.StandingContext != v.StandingContext {
			t.Errorf("%s: %s %q, standing context %t", v.Name, got.Outcome, got.Code, got.StandingContext)
		}
		if tier := d.IncludedTier(verified); tier != v.ShownTier {
			t.Errorf("%s: tier %s, want %s", v.Name, tier, v.ShownTier)
		}
	}
}
