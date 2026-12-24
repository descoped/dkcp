package catalog

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/trust"
)

const (
	repository       = "../../../.."
	upstreamServing  = repository + "/conformance/upstream/fixtures/serving"
	proposedServing  = repository + "/conformance/proposed/vectors/trust"
	wantServingCases = 28 + 42
)

// invalidCases are the proposed cases whose manifest has a validation error on
// purpose: they are about how one bad declaration is read. The server refuses
// the whole manifest first (finding MC2). The runner checks that, and then
// compares the reads with validation left out.
var invalidCases = map[string]bool{
	"content-hash-declarations": true, "kind-gates-trusted": true, "kind-grant-below-trusted": true,
}

// servingCase is what the server exposes of an expected.json. The members are
// described in conformance/proposed/vectors/trust/README.md.
type servingCase struct {
	ServerStartup  string            `json:"server_startup"`
	SignatureTier  string            `json:"signature_tier"`
	Reads          map[string]string `json:"reads"`
	Reasons        []string          `json:"reasons"`
	Origin         string            `json:"origin"`
	OriginEvidence string            `json:"origin_evidence"`
	Corroborated   bool              `json:"origin_corroborated"`
	RetrievedFrom  string            `json:"retrieved_from"`
	Source         *struct {
		Dir      string `json:"dir"`
		Manifest string `json:"manifest"`
	} `json:"source"`
	Options struct {
		AllowDerivedOrigin       bool     `json:"allow_derived_origin"`
		RefuseUnknownOrigin      bool     `json:"refuse_unknown_origin"`
		RequireDeclaredSignature bool     `json:"require_declared_signature"`
		CapExpired               bool     `json:"cap_expired"`
		Now                      string   `json:"now"`
		RevokedKeyIDs            []string `json:"revoked_key_ids"`
	} `json:"options"`
}

// TestServingFixturesThroughTheServer runs every serving case of upstream and
// every proposed one through the catalog, the server and a client. The
// startup, the tier and the reasons must be those of the case, and a unit is
// readable exactly when trust serves it and the server's own gate, which is
// stricter for a skill, lets it through.
func TestServingFixturesThroughTheServer(t *testing.T) {
	count := 0
	for _, base := range []string{upstreamServing, proposedServing} {
		files, err := filepath.Glob(filepath.Join(base, "*", "expected.json"))
		if err != nil {
			t.Fatal(err)
		}
		sort.Strings(files)
		for _, file := range files {
			count++
			t.Run(filepath.Base(filepath.Dir(file)), func(t *testing.T) { runServingCase(t, filepath.Dir(file)) })
		}
	}
	if count != wantServingCases {
		t.Errorf("%d cases, want %d", count, wantServingCases)
	}
}

func runServingCase(t *testing.T, dir string) {
	raw, err := os.ReadFile(filepath.Join(dir, "expected.json"))
	if err != nil {
		t.Fatal(err)
	}
	var want servingCase
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "knowledge.yaml")
	if want.Source != nil {
		path = filepath.Join(repository, filepath.FromSlash(want.Source.Dir), want.Source.Manifest)
	}

	opts := options()
	opts.Allowlist, opts.AllowlistOptional = filepath.Join(dir, trust.AllowlistFileName), true
	opts.AllowDerivedOrigin = want.Options.AllowDerivedOrigin
	opts.input = func(in *trust.Input) {
		// The case states its origin in full; that of this repository's
		// checkout is not part of it.
		in.Origin = trust.Origin{Value: want.Origin, Evidence: trust.EvidenceAsserted, Corroborated: want.Corroborated}
		if want.OriginEvidence != "" {
			in.Origin.Evidence = trust.Evidence(want.OriginEvidence)
		}
		in.RetrievedFrom = want.RetrievedFrom
		in.Options.RefuseUnknownOrigin = want.Options.RefuseUnknownOrigin
		in.Options.RequireDeclaredSignature = want.Options.RequireDeclaredSignature
		in.Options.CapExpired = want.Options.CapExpired
		for _, id := range want.Options.RevokedKeyIDs {
			in.Options.RevokedKeys = append(in.Options.RevokedKeys, trust.RevokedKey{KeyID: id})
		}
		if want.Options.Now != "" {
			if err := in.Now.UnmarshalText([]byte(want.Options.Now)); err != nil {
				t.Fatal(err)
			}
		}
	}

	c, err := Open(context.Background(), path, opts)
	if invalidCases[filepath.Base(dir)] {
		if c != nil || startCode(t, err) != CodeManifestInvalid {
			t.Errorf("Open: %v, want %s", err, CodeManifestInvalid)
		}
		opts.unchecked = true
		c, err = Open(context.Background(), path, opts)
	}
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer c.Close()
	srv, err := mcpserver.New(context.Background(), c, mcpserver.Config{Now: clock})
	if refused := err != nil; refused != (want.ServerStartup == "refused") {
		t.Fatalf("startup: %v, want %s", err, want.ServerStartup)
	}
	if err != nil {
		if startCode(t, err) != mcpserver.CodeManifestRefused {
			t.Errorf("refused with %v", err)
		}
		for _, r := range want.Reasons {
			if !strings.Contains(err.Error(), r) {
				t.Errorf("the refusal does not name %s: %v", r, err)
			}
		}
		return
	}

	cs := overMemory(t, srv)
	var list mcpserver.ManifestsOutput
	call(t, cs, mcpserver.ToolListManifests, nil, &list)
	if want.SignatureTier != "" && list.Trust.Tier != want.SignatureTier {
		t.Errorf("tier %s, want %s", list.Trust.Tier, want.SignatureTier)
	}
	if want.Reasons != nil && !reflect.DeepEqual(append([]string{}, list.Trust.Reasons...), want.Reasons) {
		t.Errorf("reasons %v, want %v", list.Trust.Reasons, want.Reasons)
	}
	for id, outcome := range want.Reads {
		u := c.model.UnitByID(id)
		if u == nil {
			t.Fatalf("the case names the unit %s, which the manifest lacks", id)
		}
		served := outcome == "served" && u.KindOrDefault() != "skill"
		if info, err := os.Stat(filepath.Join(filepath.Dir(path), filepath.FromSlash(u.Path.Or("")))); err == nil && info.IsDir() {
			served = false // a directory has no single content
		}
		if a := u.AccessOrDefault(); a == manifest.AccessRestricted {
			served = false
		}
		if _, code := getUnit(t, cs, id); (code == "") != served {
			t.Errorf("get_unit %s: code %q, want served %v", id, code, served)
		}
	}
}
