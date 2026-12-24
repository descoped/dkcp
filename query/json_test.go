package query

import (
	"bytes"
	"encoding/json"
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

// goldenManifest has one unit for each thing a response can say about a
// unit.
const goldenManifest = `
not_for: ["Rollback of the legacy pipeline"]
temporal: {recorded_at: "2026-03-28"}
units:
  - id: deploy-guide
    path: docs/deploy-guide.md
    intent: "How do I deploy the service?"
    triggers: [deploy, release]
    depends_on: [concepts]
    hints: {token_estimate: 1200}
  - id: deploy-runbook
    path: runbooks/prod.md
    intent: "How is production rolled out?"
    aliases: [prod-rollout, deploy-prod]
    triggers: [deploy, rollout]
    not_for: ["Legacy pipeline"]
    hints: {token_estimate: 6000, summary_unit: deploy-runbook-tldr}
  - id: deploy-runbook-tldr
    path: runbooks/prod-tldr.md
    intent: "What are the key points of the production rollout?"
    hints: {token_estimate: 300}
  - id: concepts
    path: docs/concepts.md
    intent: "What does deploy mean here?"
    hints: {size_bytes: 1001}
  - id: old-deploy
    path: docs/old.md
    intent: "How was the service deployed before?"
    triggers: [deploy]
    temporal: {valid_until: "2026-01-01", superseded_by: deploy-guide}
  - id: internal-deploy
    path: docs/internal.md
    intent: "Who may deploy?"
    audience: [human]
  - id: deploy-guide
    path: docs/duplicate.md
    intent: "A second unit with the same id"
  - id: unrelated
    path: docs/hr.md
    intent: "How do I book a holiday?"
`

// TestResponseJSON pins the JSON of a response, field for field and in
// order, against a golden file: an answered query with a budget, a
// substitution, a caution and warnings; a query under include_all_temporal;
// and a refused request. Run with -update to rewrite the files after a
// change that is meant.
func TestResponseJSON(t *testing.T) {
	m := parse(t, goldenManifest)
	cases := map[string]Request{
		"response-budget": {
			Terms:           []string{"deploy", "legacy"},
			MaxTokenBudget:  new(int64(2000)),
			FederationScope: FederationDeclared,
			Now:             testNow,
		},
		"response-all-temporal": {
			Terms:              []string{"deploy"},
			IncludeAllTemporal: true,
			Limit:              new(2),
			Now:                testNow,
		},
		"response-refused": {
			AsOf:               "2025-06-15",
			IncludeAllTemporal: true,
			Now:                testNow,
		},
	}
	for name, req := range cases {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			enc := json.NewEncoder(&buf)
			enc.SetEscapeHTML(false)
			enc.SetIndent("", "  ")
			if err := enc.Encode(Run(m, req)); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join("testdata", name+".golden.json")
			if *update {
				if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(buf.Bytes(), want) {
				t.Errorf("the response differs from %s:\n%s", path, buf.Bytes())
			}
		})
	}
}

// TestRequestJSONRoundTrip checks that a request written as JSON reads back
// as the same request, so a request can be logged and replayed.
func TestRequestJSONRoundTrip(t *testing.T) {
	requests := []Request{
		{Now: testNow},
		{
			Terms: []string{"deploy", "café"}, Audience: "agent", Scope: "module", Kind: "skill", Format: "markdown",
			SensitivityMax: "internal", MaxTokenBudget: new(int64(0)), IncludeSummaries: new(false),
			OnMissingEstimate: EstimateExclude, ExcludeDeprecated: new(false), HasCapabilities: []string{},
			ExcludeStale: true, FederationScope: FederationLocal, AsOf: "2026-06-01", Limit: new(0), Now: testNow,
		},
	}
	m := parse(t, goldenManifest)
	for _, req := range requests {
		data, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		back, perr := ParseRequest(data)
		if perr != nil {
			t.Fatalf("%s: %v", data, perr)
		}
		again, err := json.Marshal(back)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(data, again) {
			t.Errorf("round trip:\n%s\n%s", data, again)
		}
		first, _ := json.Marshal(Run(m, req))
		second, _ := json.Marshal(Run(m, back))
		if !bytes.Equal(first, second) {
			t.Errorf("the request read back gives another response:\n%s\n%s", first, second)
		}
	}
}

// TestWarningCodesAreDeclaredInDiag: a warning of a response is a
// diag.Diagnostic, so its code must be one the diag package declares and
// documents. The test reads the registry and checks the five codes of this
// package against it, and then every warning that any fixture case and any
// request of the table below produces.
func TestWarningCodesAreDeclaredInDiag(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "../diag/codes.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	declared := map[string]bool{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			value, err := strconv.Unquote(vs.Values[0].(*ast.BasicLit).Value)
			if err != nil {
				t.Fatal(err)
			}
			if vs.Doc == nil {
				t.Errorf("code %s has no documentation", vs.Names[0].Name)
			}
			declared[value] = true
		}
	}
	codes := []string{
		CodeFederationScopeLocal, CodeFederationScopePartial, CodeManifestNotFor, CodeUnitIDMissing, CodeDuplicateUnitID, CodeSupersededCycle,
		CodeNotForUnreadable, CodeBudgetEstimateMissing, CodeValidityUnreadable, CodeWrongType,
	}
	for _, code := range codes {
		if !declared[code] {
			t.Errorf("the warning code %q is not declared in diag/codes.go", code)
		}
	}

	seen := map[string]bool{}
	check := func(name string, resp Response) {
		for _, w := range resp.Warnings {
			seen[string(w.Code)] = true
			if !declared[string(w.Code)] {
				t.Errorf("%s: the warning code %q is not declared in diag/codes.go", name, w.Code)
			}
			if w.Severity != diag.SeverityWarning || w.Message == "" {
				t.Errorf("%s: a warning needs the severity warning and a message: %+v", name, w)
			}
		}
	}
	for _, c := range fixtureCases(t) {
		req, ok := c.parseRequest(t)
		if !ok {
			continue
		}
		m, _ := manifest.Parse(c.manifest, document.Limits{})
		check(c.name, Run(m, req))
		req.FederationScope = FederationDeclared
		check(c.name+" (declared)", Run(m, req))
	}
	m := parse(t, `
not_for: ["Billing questions"]
units:
  - {path: a.md, intent: "no id"}
  - {id: a, path: a.md, intent: "billing", temporal: {superseded_by: b}}
  - {id: a, path: a.md, intent: "again"}
  - {id: b, path: b.md, intent: "billing", temporal: {superseded_by: a}}
`)
	check("the manifest", mustRun(t, m, Request{Terms: []string{"billing"}, FederationScope: FederationDeclared}))
	m = parse(t, `
units:
  - {id: a, path: a.md, intent: "billing", not_for: "Refunds", deprecated: "yes", temporal: "2026"}
`)
	check("the units", mustRun(t, m, Request{
		Terms: []string{"billing"}, IncludeAllTemporal: true, MaxTokenBudget: new(int64(1)),
	}))
	check("a federation", federate(t, "\nunits: []\n", Federation{Sources: []Source{{ID: "leaf", Manifest: m}}, Unlisted: 1}, Request{}))
	for _, code := range codes {
		if !seen[code] {
			t.Errorf("no response of this test carried the warning %q", code)
		}
	}
}
