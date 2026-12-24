package conformance_test

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/descoped/dkcp/compose"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/render"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/trust"
)

const renderVectors = "proposed/vectors/render/render.json"

// The number of vectors the file holds, and how many of them pin today's answer on a point the spec leaves open. A test
// that reads fewer has lost cases.
const (
	wantRenderVectors     = 48
	wantOpenRenderVectors = 30
)

type renderRecord struct {
	Path     string `json:"path"`
	Reason   string `json:"reason"`
	Original string `json:"original_sha256"`
}

type renderVector struct {
	Name              string           `json:"name"`
	Files             []fileSystemNode `json:"files"`
	Tier              trust.Tier       `json:"tier"`
	AsOf              string           `json:"as_of"`
	SensitivityMax    string           `json:"sensitivity_max"`
	RequireUnitHashes bool             `json:"require_unit_hashes"`
	Open              bool             `json:"open"`
	Error             string           `json:"error"`
	Units             []struct {
		ID              string `json:"id"`
		LoadEligible    bool   `json:"load_eligible"`
		ContentVerified string `json:"content_verified"`
		Reason          string `json:"reason"`
	} `json:"units"`
	Dropped     []renderRecord `json:"dropped"`
	Quarantined []renderRecord `json:"quarantined"`
	Stats       *render.Stats  `json:"stats"`
}

// TestConformanceProposedRender runs the proposed render vectors: a small tree with a manifest, the trust tier the
// consumer decided, and what the render says about each unit and each value it withholds
// (conformance/proposed/vectors/README.md). The upstream suite has no such family.
func TestConformanceProposedRender(t *testing.T) {
	data, err := os.ReadFile(renderVectors)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Vectors []renderVector `json:"vectors"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	open := 0
	for _, v := range file.Vectors {
		if v.Open {
			open++
		}
		t.Run(v.Name, func(t *testing.T) { runRenderVector(t, v) })
	}
	if len(file.Vectors) != wantRenderVectors || open != wantOpenRenderVectors {
		t.Fatalf("%d vectors, %d open; want %d and %d", len(file.Vectors), open, wantRenderVectors, wantOpenRenderVectors)
	}
}

func runRenderVector(t *testing.T, v renderVector) {
	root := materialiseTree(t, v.Files)
	src, err := root.ReadFile("knowledge.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m, diags := manifest.Parse(src, document.Limits{})
	if m == nil {
		t.Fatal(diags)
	}
	in := render.Input{Manifest: m, Decision: decisionOfTier(t, src, m, v.Tier), Root: root,
		Options: render.Options{SensitivityMax: v.SensitivityMax, RequireUnitHashes: v.RequireUnitHashes}}
	if v.AsOf != "" {
		if in.Options.AsOf, err = temporal.ParseBound(v.AsOf); err != nil {
			t.Fatal(err)
		}
	}
	if !m.Composition.IsAbsent() {
		in.Composition = compose.ComposeBytes(context.Background(), compose.NewRootLoader(root, document.Limits{}), "knowledge.yaml", src, compose.Options{})
	}
	res, err := render.Render(context.Background(), in)
	if v.Error != "" {
		if res != nil || string(render.CodeOf(err)) != v.Error {
			t.Fatalf("got %v, want the refusal %s", err, v.Error)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	doc, diags := document.Parse(res.Output, document.Limits{})
	if doc == nil {
		t.Fatal(diags)
	}
	units := doc.Root().Get("units").Items
	if len(units) != len(v.Units) {
		t.Fatalf("%d units, want %d\n%s", len(units), len(v.Units), res.Output)
	}
	for i, want := range v.Units {
		eligible, _ := units[i].Get("load_eligible").Bool()
		reason := ""
		if len(res.Units[i].Reasons) > 0 {
			reason = res.Units[i].Reasons[0]
		}
		if units[i].Get("id").Text != want.ID || eligible != want.LoadEligible || units[i].Get("content_verified").Text != want.ContentVerified || reason != want.Reason {
			t.Errorf("unit %d: %+v, content_verified %s; want %+v", i, res.Units[i], units[i].Get("content_verified").Text, want)
		}
	}
	// The records and the counts are read from the output, which is what another implementation gives. Their order is
	// not compared: nothing in the specification says it.
	records := doc.Root().Get("sanitization")
	compareRecords(t, "dropped", records.Get("dropped"), v.Dropped)
	compareRecords(t, "quarantined", records.Get("quarantined"), v.Quarantined)
	if v.Stats != nil && res.Stats != *v.Stats {
		t.Errorf("stats %+v, want %+v", res.Stats, *v.Stats)
	}
}

func compareRecords(t *testing.T, name string, got *document.Node, want []renderRecord) {
	t.Helper()
	var have []renderRecord
	for _, n := range got.Items {
		r := renderRecord{Path: n.Get("path").Text, Reason: n.Get("reason").Text}
		if original := n.Get("original_sha256"); original != nil {
			r.Original = original.Text
		}
		have = append(have, r)
	}
	for _, r := range want {
		if !slices.Contains(have, r) {
			t.Errorf("%s: %+v is missing in %+v", name, r, have)
		}
	}
	if len(have) != len(want) {
		t.Errorf("%s: %+v, want %+v", name, have, want)
	}
}

// decisionOfTier makes the decision a vector names: the manifest is signed by an allowlisted key, by an unknown key, or
// by nobody, and for failed its origin is pinned and it is unsigned.
func decisionOfTier(t *testing.T, src []byte, m *manifest.Manifest, tier trust.Tier) trust.Decision {
	t.Helper()
	key, err := signature.GenerateKey(signature.EdDSA)
	if err != nil {
		t.Fatal(err)
	}
	in := trust.Input{Manifest: src, Model: m, Envelope: trust.NoEnvelope()}
	if tier == trust.TierTrusted || tier == trust.TierKnown {
		envelope, err := signature.Sign(src, signature.Signer{KeyID: "vector", Key: key})
		if err != nil {
			t.Fatal(err)
		}
		in.Envelope = trust.EnvelopeBytes(envelope)
	}
	if tier == trust.TierTrusted || tier == trust.TierFailed {
		entry := trust.Key{KeyID: "vector", Algorithm: key.Algorithm(), PublicKey: key.PublicKey(), Domains: []string{"example.com/org"}}
		allowlist, diags := trust.NewAllowlist([]trust.Key{entry}, trust.Policy{})
		if !allowlist.Valid() {
			t.Fatal(diags)
		}
		in.Allowlist = allowlist
		in.Origin = trust.Origin{Value: "example.com/org/repo", Evidence: trust.EvidenceAsserted}
	}
	d := trust.Decide(in)
	if d.Tier != tier {
		t.Fatalf("the tier is %s, the vector says %s: %s", d.Tier, tier, d.Detail)
	}
	return d
}
