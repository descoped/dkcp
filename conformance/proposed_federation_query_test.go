package conformance_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/federation"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/trust"
	"github.com/descoped/dkcp/validate"
)

// The totals for the federated query cases in conformance/proposed/federation,
// see the README there.
const (
	wantFederatedCases = 12
	wantFederatedOpen  = 9
)

// TestConformanceProposedFederatedQuery runs every case under
// conformance/proposed/federation through the packages federation, trust,
// validate and query. The command dkcp query runs the same cases in its own
// module, and there the trust_warnings of a case are compared too.
func TestConformanceProposedFederatedQuery(t *testing.T) {
	entries, err := os.ReadDir("proposed/federation")
	if err != nil {
		t.Fatal(err)
	}
	ran, open := 0, 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		ran++
		t.Run(entry.Name(), func(t *testing.T) {
			dir := filepath.Join("proposed/federation", entry.Name())
			read := func(name string) []byte {
				data, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			var want map[string]any
			if err := json.Unmarshal(read("expected.json"), &want); err != nil {
				t.Fatal(err)
			}
			if want["_open"] == true {
				open++
			}
			local, ds := manifest.Parse(read("knowledge.yaml"), document.Limits{})
			req, reqErr := query.ParseRequest(read("request.json"))
			if local == nil || diag.HasErrors(ds) || reqErr != nil {
				t.Fatal(ds, reqErr)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			response, err := json.Marshal(query.NewFederatedIndex(local, federationOf(t, local, root, req)).Run(req))
			if err != nil {
				t.Fatal(err)
			}
			for _, problem := range compareFederated(t, response, want) {
				t.Error(problem)
			}
		})
	}
	if ran != wantFederatedCases || open != wantFederatedOpen {
		t.Errorf("ran %d cases, %d open; want %d and %d", ran, open, wantFederatedCases, wantFederatedOpen)
	}
}

// federationOf reads the mirrors of the declared manifests and says which of
// them take part.
func federationOf(t *testing.T, local *manifest.Manifest, root *os.Root, req query.Request) query.Federation {
	t.Helper()
	at := temporal.Day(req.Now)
	declared, err := federation.Declare(local, federation.DeclareOptions{At: at})
	if err != nil {
		t.Fatal(err)
	}
	res, err := federation.Resolve(t.Context(), federation.Primary{Manifest: local, Path: "knowledge.yaml"},
		federation.Options{At: at, IncludeAllTemporal: req.IncludeAllTemporal, Root: root})
	if err != nil {
		t.Fatal(err)
	}
	var f query.Federation
	for _, s := range res.Sources {
		if s.Depth > 1 || s.State == federation.StateInactiveWindow || s.State == federation.StateInactiveSuperseded {
			continue
		}
		reason := ""
		if !s.State.Resolved() {
			reason = string(s.State)
		} else if d := trust.Decide(trust.Input{
			Manifest: s.Bytes(), Envelope: trust.ReadEnvelope(root, filepath.FromSlash(path.Clean(s.MirrorPath))),
			Origin: trust.OriginOf(s.Entry.Identity, trust.EvidenceDerived), Model: s.Manifest, Now: req.Now,
		}); !d.ServingAllowed() {
			reason = trust.CodeManifestFailed
		} else if diag.HasErrors(validate.Validate(s.Manifest, validate.Options{Now: req.Now})) {
			reason = "manifest_invalid"
		}
		if reason != "" {
			f.Missing = append(f.Missing, query.Missing{ID: s.Entry.ID, Reason: reason})
			continue
		}
		source := query.Source{ID: s.Entry.ID, Manifest: s.Manifest}
		if state := declared.Entries[s.Entry.Index].State; state != federation.StateActive {
			source.Caution = "source_manifest " + string(state)
		}
		f.Sources = append(f.Sources, source)
	}
	return f
}

// compareFederated compares the JSON of a response with an expected.json: the
// results in order, each with the keys that the case states, the excluded
// units in order, the codes of the warnings, and the other keys that the case
// has.
func compareFederated(t *testing.T, response []byte, want map[string]any) (problems []string) {
	t.Helper()
	var got map[string]any
	if err := json.Unmarshal(response, &got); err != nil {
		t.Fatal(err)
	}
	fail := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	list := func(v any) []any { l, _ := v.([]any); return l }
	for _, key := range []string{"results", "excluded"} {
		g, w := list(got[key]), list(want[key])
		if len(g) != len(w) {
			fail("%s: got %v, want %v", key, g, w)
			continue
		}
		for i := range w {
			have := g[i].(map[string]any)
			for name, value := range w[i].(map[string]any) {
				if !reflect.DeepEqual(have[name], value) {
					fail("%s[%d].%s: got %v, want %v", key, i, name, have[name], value)
				}
			}
			if _, stated := w[i].(map[string]any)["caution"]; !stated && have["caution"] != nil {
				fail("%s[%d]: the caution %q is not expected", key, i, have["caution"])
			}
		}
	}
	codes := []any{}
	for _, w := range list(got["warnings"]) {
		codes = append(codes, w.(map[string]any)["code"])
	}
	if !reflect.DeepEqual(codes, want["warnings"]) {
		fail("warnings: got %v, want %v", codes, want["warnings"])
	}
	for _, key := range []string{"load_order", "budget_used"} {
		if value, stated := want[key]; stated && !reflect.DeepEqual(got[key], value) {
			fail("%s: got %v, want %v", key, got[key], value)
		}
	}
	return problems
}
