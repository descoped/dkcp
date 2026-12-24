package federation

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
)

const vectorDir = "../conformance/proposed/vectors/federation/"

// The numbers of vectors the files hold, and how many of them pin a choice
// the specification leaves open. A test that reads fewer has lost cases, so
// each test asserts both.
const (
	wantPinVectors        = 62
	wantPinOpen           = 24
	wantURLVectors        = 42
	wantURLOpen           = 30
	wantDeclaredVectors   = 56
	wantDeclaredOpen      = 25
	wantResolutionVectors = 47
	wantResolutionOpen    = 25
)

func readVectors(t *testing.T, name string, into any) {
	t.Helper()
	data, err := os.ReadFile(vectorDir + name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, into); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

// day is the effective date of the tests that are not about time.
var day = mustBound("2026-01-01")

func mustBound(s string) temporal.Bound {
	b, err := temporal.ParseBound(s)
	if err != nil {
		panic(err)
	}
	return b
}

// parse reads a manifest and fails the test on any error diagnostic.
func parse(t testing.TB, data string) *manifest.Manifest {
	t.Helper()
	m, ds := manifest.Parse([]byte(data), document.Limits{})
	if m == nil || diag.HasErrors(ds) {
		t.Fatalf("the test manifest does not parse: %v", ds)
	}
	return m
}

// doc returns a small manifest: a project, a version, one unit and the
// given manifests entries, each a line of flow YAML such as
// `{id: b, url: "https://b.example/knowledge.yaml"}`.
func doc(project string, entries ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "kcp_version: \"0.34\"\nproject: %s\nversion: \"1.0.0\"\n", project)
	if len(entries) > 0 {
		b.WriteString("manifests:\n")
		for _, e := range entries {
			b.WriteString("  - " + e + "\n")
		}
	}
	fmt.Fprintf(&b, "units:\n  - id: %s-overview\n    path: docs/%s.md\n    intent: \"What is %s?\"\n", project, project, project)
	return b.String()
}

// ref returns a manifests entry for https://<name>.example/knowledge.yaml
// with the id name, and any further fields.
func ref(name string, more ...string) string {
	fields := append([]string{"id: " + name, "url: \"" + site(name) + "\""}, more...)
	return "{" + strings.Join(fields, ", ") + "}"
}

func site(name string) string { return "https://" + name + ".example/knowledge.yaml" }
