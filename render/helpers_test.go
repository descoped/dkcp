package render

import (
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/descoped/dkcp/compose"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/trust"
)

var update = flag.Bool("update", false, "rewrite the golden files")

const (
	pinnedOrigin    = "github.com/Cantara/lib-pcb"
	otherOrigin     = "github.com/example/sandbox"
	lookalikeOrigin = "github.com/CantaraEvil/lib-pcb"
)

// signer names who signs the manifest of a test.
type signer string

const (
	nobody   signer = ""
	org      signer = "cantara-org-2026"
	stranger signer = "helpful-key-2026"
)

// scenario is one render of a test: a manifest, who signed it, where it was loaded from, and its tree.
type scenario struct {
	manifest string
	// manifestPath is the path of the manifest in the tree; empty means knowledge.yaml.
	manifestPath string
	signer       signer
	// tampered is put behind the manifest after it was signed.
	tampered string
	origin   string
	evidence trust.Evidence
	// corroborated and allowDerived set the origin's flag and the consumer's option.
	corroborated, allowDerived bool
	files                      map[string]string
	noRoot                     bool
	compose                    compose.Options
	options                    Options
}

// input builds the input of a render. The signing key is made for the call: no output depends on it.
func (s scenario) input(t testing.TB) Input {
	t.Helper()
	key, err := signature.GenerateKey(signature.EdDSA)
	if err != nil {
		t.Fatal(err)
	}
	other, err := signature.GenerateKey(signature.EdDSA)
	if err != nil {
		t.Fatal(err)
	}
	allowlist, ds := trust.NewAllowlist([]trust.Key{{KeyID: string(org), Algorithm: key.Algorithm(), PublicKey: key.PublicKey(),
		Domains: []string{"cantara.no", "github.com/Cantara"}}}, trust.Policy{})
	if !allowlist.Valid() {
		t.Fatal(ds)
	}
	envelope := trust.NoEnvelope()
	if s.signer != nobody {
		with := key
		if s.signer == stranger {
			with = other
		}
		data, err := signature.Sign([]byte(s.manifest), signature.Signer{KeyID: string(s.signer), Key: with})
		if err != nil {
			t.Fatal(err)
		}
		envelope = trust.EnvelopeBytes(data)
	}
	data := []byte(s.manifest + s.tampered)
	m, ds := manifest.Parse(data, document.Limits{})
	if m == nil {
		t.Fatalf("the manifest cannot be read: %v", ds)
	}
	evidence := s.evidence
	if evidence == "" {
		evidence = trust.EvidenceAsserted
	}
	origin := trust.Origin{Value: s.origin, Evidence: evidence}
	origin.Corroborated = s.corroborated
	in := Input{
		Manifest: m,
		Decision: trust.Decide(trust.Input{Manifest: data, Envelope: envelope, Allowlist: allowlist, Origin: origin, Model: m,
			Options: trust.Options{AllowDerivedOrigin: s.allowDerived}}),
		ManifestPath: s.manifestPath,
		Options:      s.options,
	}
	if s.noRoot {
		return in
	}
	dir := t.TempDir()
	name := s.manifestPath
	if name == "" {
		name = "knowledge.yaml"
	}
	write(t, dir, name, string(data))
	for path, content := range s.files {
		write(t, dir, path, content)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	in.Root = root
	if !m.Composition.IsAbsent() {
		in.Composition = compose.ComposeBytes(context.Background(), compose.NewRootLoader(root, document.Limits{}), name, data, s.compose)
	}
	return in
}

func write(t testing.TB, dir, name, content string) {
	t.Helper()
	file := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// render renders the scenario, which must give an output, and checks what holds for every output.
func (s scenario) render(t testing.TB) *Result {
	t.Helper()
	res, err := Render(context.Background(), s.input(t))
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	checkOutput(t, res)
	return res
}

// refused renders the scenario, which must be refused with the code and give nothing.
func (s scenario) refused(t testing.TB, want diag.Code) *Error {
	t.Helper()
	res, err := Render(context.Background(), s.input(t))
	if res != nil || CodeOf(err) != want {
		t.Fatalf("got %v and an output %t, want the refusal %s", err, res != nil, want)
	}
	return err.(*Error)
}

// checkOutput checks the invariants of every render: the output reads back as YAML, holds only the keys of the
// schema and no character that acts on a reader, the leaf counts add up, and the records agree with the units.
func checkOutput(t testing.TB, res *Result) {
	t.Helper()
	doc, ds := document.Parse(res.Output, document.Limits{MaxBytes: 64 << 20, MaxNodes: 10_000_000})
	if doc == nil {
		t.Fatalf("the output is not YAML: %v\n%s", ds, res.Output)
	}
	checkKeys(t, doc.Root())
	for _, r := range string(res.Output) {
		if r != '\n' && r != ' ' && (unsafe(r) || r == '\t') && r != 0x200C {
			t.Fatalf("the output holds %U", r)
		}
	}
	s := res.Stats
	if s.In != s.Rendered+s.Dropped+s.Quarantined {
		t.Fatalf("the leaf counts do not add up: %+v", s)
	}
	units := doc.Root().Get("units").Items
	if len(units) != len(res.Units) {
		t.Fatalf("%d units in the output, %d in the result", len(units), len(res.Units))
	}
	pointers := 0
	for i, u := range res.Units {
		eligible, ok := units[i].Get("load_eligible").Bool()
		if !ok || eligible != u.LoadEligible || eligible != (len(u.Reasons) == 0) {
			t.Fatalf("unit %d: load_eligible is %t in the output, result %+v", i, eligible, u)
		}
		if !eligible {
			pointers++
		}
	}
	for _, c := range res.Pointers {
		pointers -= c.Units
	}
	if pointers != 0 {
		t.Fatalf("the counts of the pointers do not add up: %+v", res.Pointers)
	}
}

// The keys the output may have, by the key of the mapping they are in. A mapping that is not here is a block the
// schema passes on as a whole.
var outputKeys = map[string]string{
	"":             "render trust discovery project payment rate_limits serving units relationships federation sanitization",
	"render":       "kcp_version renderer lint_rules as_of sensitivity_max approved_units source",
	"source":       "path sha256",
	"trust":        "tier origin origin_evidence pinned quantum_safe_pinned reason signature provenance agent_requirements",
	"signature":    "method algorithm quantum_safe key_id key_source status additional",
	"additional":   "algorithm quantum_safe key_id status",
	"provenance":   "publisher publisher_url contact publisher_did",
	"discovery":    "verification_status source confidence",
	"project":      "name version updated language license",
	"units":        "id aliases kind path intent format content_type language scope audience license validated update_frequency triggers not_for payment rate_limits content_structure load_eligible invocation content_verified requires_attestation",
	"federation":   "id url relationship context agent_identity target_tier",
	"sanitization": "schema dropped quarantined pointers stats",
	"dropped":      "path reason algorithm expected observed",
	"quarantined":  "path reason original_sha256 action",
	"pointers":     "reason units",
	"stats":        "fields_in fields_rendered fields_dropped fields_quarantined",

	"relationships":     "from to type",
	"content_structure": "primary contains density",
}

func checkKeys(t testing.TB, root *document.Node) {
	t.Helper()
	check := func(in string, n *document.Node) {
		for _, e := range n.Entries {
			if !strings.Contains(" "+outputKeys[in]+" ", " "+e.Key.Text+" ") {
				t.Fatalf("the output has the key %q in %q", e.Key.Text, in)
			}
		}
	}
	check("", root)
	for _, e := range root.Entries {
		nodes := []*document.Node{e.Value}
		for len(nodes) > 0 {
			n := nodes[0]
			nodes = nodes[1:]
			if n.Kind == document.SequenceKind {
				nodes = append(nodes, n.Items...)
			}
			if n.Kind != document.MappingKind {
				continue
			}
			if _, known := outputKeys[e.Key.Text]; known {
				check(e.Key.Text, n)
			}
			for _, inner := range n.Entries {
				if _, known := outputKeys[inner.Key.Text]; !known {
					continue
				}
				for _, item := range append([]*document.Node{inner.Value}, inner.Value.Items...) {
					if item.Kind == document.MappingKind && !(e.Key.Text == "discovery") {
						check(inner.Key.Text, item)
					}
				}
			}
		}
	}
}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	file := filepath.Join("testdata", "golden", name)
	if *update {
		if err := os.WriteFile(file, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("%v (run the test with -update to create it)", err)
	}
	// Version control on Windows may write the file with CRLF.
	if strings.ReplaceAll(string(want), "\r\n", "\n") != string(got) {
		t.Errorf("%s differs; got:\n%s", file, got)
	}
}

func bound(t testing.TB, s string) temporal.Bound {
	t.Helper()
	b, err := temporal.ParseBound(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func droppedPaths(res *Result, reason string) []string {
	var out []string
	for _, d := range res.Dropped {
		if d.Reason == reason {
			out = append(out, d.Path)
		}
	}
	return out
}

func quarantinedPaths(res *Result) []string {
	var out []string
	for _, q := range res.Quarantined {
		out = append(out, q.Path)
	}
	return out
}

func unitOf(t testing.TB, res *Result, id string) Unit {
	t.Helper()
	for _, u := range res.Units {
		if u.ID == id {
			return u
		}
	}
	t.Fatalf("no unit %q in the output", id)
	return Unit{}
}
