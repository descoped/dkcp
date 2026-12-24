package mcpserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The gate table: one row per gate, one column per path. Every row puts
// one unit, "target-unit", behind one gate and states what each path must
// do with it. A second unit, "plain-unit", passes every gate and must be
// served on every path in every row, which shows that no gate is too wide.
//
// The probes are keyed by Path, and the test walks Paths(): a path added
// to the server without a probe here fails the test.

const (
	targetID      = "target-unit"
	targetContent = "TARGET-CONTENT-7f3a9c: the bytes of the gated unit"
	plainID       = "plain-unit"
	// lastID sorts after targetID.
	lastID       = "zz-last-unit"
	plainContent = "PLAIN-CONTENT-51be20: ordinary bytes"
)

// seen is what a path showed of a unit.
type seen struct {
	// present is true when a listing path returned the unit.
	present bool
	// code is the refusal code of a content path, "" when it served.
	code string
	// content is what a content path returned.
	content string
	// response is everything the client received, as JSON.
	response string
}

// probes has one probe per path. Each asks the server about one unit, the
// way a client would.
var probes = map[Path]func(t *testing.T, cs *mcp.ClientSession, slug, id string) seen{
	PathResourceList: func(t *testing.T, cs *mcp.ClientSession, slug, id string) seen {
		// The fixture has a page size of one, so the list is walked page by
		// page. The cursors are part of what the client received: the SDK
		// builds each from the URI of a registered resource.
		all, cursors := walkResourceList(t, cs)
		s := seen{response: raw(t, all) + raw(t, cursors)}
		for _, r := range all {
			if r.URI == unitURI(slug, id) {
				s.present = true
			}
		}
		return s
	},
	PathManifestIndex: func(t *testing.T, cs *mcp.ClientSession, slug, id string) seen {
		res, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: indexURI(slug)})
		if err != nil {
			t.Fatalf("reading the index: %v", err)
		}
		var doc struct {
			Units []struct {
				ID string `json:"id"`
			} `json:"units"`
		}
		if err := json.Unmarshal([]byte(res.Contents[0].Text), &doc); err != nil {
			t.Fatalf("the index is not JSON: %v", err)
		}
		s := seen{response: raw(t, res)}
		for _, u := range doc.Units {
			if u.ID == id {
				s.present = true
			}
		}
		return s
	},
	PathSearch: func(t *testing.T, cs *mcp.ClientSession, _, id string) seen {
		var out SearchOutput
		res := call(t, cs, ToolSearch, map[string]any{"query": "", "limit": 0}, &out)
		if res.IsError {
			t.Fatalf("search failed: %s", raw(t, res))
		}
		s := seen{response: raw(t, res)}
		for _, h := range out.Results {
			if h.ID == id {
				s.present = true
			}
		}
		return s
	},
	PathResourceRead: func(t *testing.T, cs *mcp.ClientSession, slug, id string) seen {
		res, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: unitURI(slug, id)})
		if err != nil {
			return seen{code: readCode(t, err), response: err.Error()}
		}
		return seen{content: res.Contents[0].Text + string(res.Contents[0].Blob), response: raw(t, res)}
	},
	PathGetUnit: func(t *testing.T, cs *mcp.ClientSession, _, id string) seen {
		var out UnitOutput
		res := call(t, cs, ToolGetUnit, map[string]any{"unit_id": id}, &out)
		s := seen{response: raw(t, res)}
		if res.IsError {
			if out.Error == nil || out.Error.Code == "" {
				t.Fatalf("get_unit: an error without a code: %s", s.response)
			}
			s.code = out.Error.Code
			return s
		}
		s.content = out.Results[0].Content
		return s
	},
}

// want is what a row expects of the target unit.
type want struct {
	// listed says whether each listing path shows the unit.
	list, index, search bool
	// read and get are the refusal codes of the two content paths; "" means
	// the content is served.
	read, get string
}

// hidden is the expectation for a unit that must not exist for the client.
var hidden = want{read: CodeUnitNotFound, get: CodeUnitNotFound}

// refused is the expectation for a unit that is listed and whose content
// is refused with code.
func refused(code string) want {
	return want{list: true, index: true, search: true, read: code, get: code}
}

// unlisted is the expectation for a unit outside its validity window.
var unlisted = want{read: CodeTemporallyUnavailable, get: CodeTemporallyUnavailable}

type gateRow struct {
	name string
	// setup changes the target unit, the catalog and the configuration.
	setup func(u *Unit, f *fakeCatalog, cfg *Config)
	// sub puts the target in a federation source and not in the primary
	// manifest.
	sub  bool
	want want
}

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func gateRows() []gateRow {
	targetRef := UnitRef{Unit: targetID}
	return []gateRow{
		{name: "no gate", setup: func(*Unit, *fakeCatalog, *Config) {},
			want: want{list: true, index: true, search: true}},

		// Audience.
		{name: "audience: agent-only hides a unit not for agents",
			setup: func(u *Unit, _ *fakeCatalog, cfg *Config) {
				u.Audience = []string{"human", "developer"}
				cfg.AgentOnly = true
			},
			want: hidden},
		{name: "audience: agent-only hides a unit with no audience",
			setup: func(u *Unit, _ *fakeCatalog, cfg *Config) { u.Audience = nil; cfg.AgentOnly = true },
			want:  hidden},

		// Sensitivity ceiling.
		{name: "sensitivity: above the ceiling",
			setup: func(u *Unit, _ *fakeCatalog, cfg *Config) {
				u.Sensitivity = "confidential"
				cfg.SensitivityMax = "internal"
			},
			want: hidden},
		{name: "sensitivity: undeclared is above every ceiling",
			setup: func(u *Unit, _ *fakeCatalog, cfg *Config) { u.Sensitivity = ""; cfg.SensitivityMax = "restricted" },
			want:  hidden},
		{name: "sensitivity: an unknown value is above every ceiling",
			setup: func(u *Unit, _ *fakeCatalog, cfg *Config) {
				u.Sensitivity = "top-secret"
				cfg.SensitivityMax = "restricted"
			},
			want: hidden},
		{name: "sensitivity: at the ceiling is served",
			setup: func(u *Unit, _ *fakeCatalog, cfg *Config) {
				u.Sensitivity = "internal"
				cfg.SensitivityMax = "internal"
			},
			want: want{list: true, index: true, search: true}},

		// Refused manifests.
		{name: "manifest: a federation source with tier failed", sub: true,
			setup: func(_ *Unit, f *fakeCatalog, _ *Config) { f.manifests[1].Trust = Trust{Tier: TierFailed} },
			want:  hidden},
		{name: "manifest: a federation source with an unknown tier", sub: true,
			setup: func(_ *Unit, f *fakeCatalog, _ *Config) { f.manifests[1].Trust = Trust{Tier: "gold"} },
			want:  hidden},
		{name: "manifest: a federation source below trusted when trusted is required", sub: true,
			setup: func(_ *Unit, f *fakeCatalog, cfg *Config) {
				f.manifests[0].Trust = Trust{Tier: TierTrusted}
				f.manifests[1].Trust = Trust{Tier: TierKnown}
				cfg.RequireTrusted = true
			},
			want: hidden},

		// Deprecated.
		{name: "deprecated: hidden when the server serves no deprecated units",
			setup: func(u *Unit, _ *fakeCatalog, cfg *Config) { u.Deprecated = true; cfg.NoDeprecated = true },
			want:  hidden},
		{name: "deprecated: listed and served, left out of a default search",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) { u.Deprecated = true },
			want:  want{list: true, index: true, search: false}},

		// Validity.
		{name: "validity: expired",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) {
				u.Temporal = &Temporal{ValidUntil: "2026-06-14", NotAfter: day(2026, 6, 15).Add(-time.Nanosecond)}
			},
			want: unlisted},
		{name: "validity: not yet valid",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) {
				u.Temporal = &Temporal{ValidFrom: "2026-06-16", NotBefore: day(2026, 6, 16)}
			},
			want: unlisted},
		{name: "validity: a bound that cannot be read never holds",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) {
				u.Temporal = &Temporal{ValidFrom: "next tuesday", Invalid: true}
			},
			want: unlisted},
		{name: "validity: the last day of the window is served",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) {
				u.Temporal = &Temporal{ValidUntil: "2026-06-15", NotAfter: day(2026, 6, 16).Add(-time.Nanosecond)}
			},
			want: want{list: true, index: true, search: true}},
		{name: "validity: the federation source is outside its window", sub: true,
			setup: func(_ *Unit, f *fakeCatalog, _ *Config) {
				f.manifests[0].Federation[0].Temporal = &Temporal{
					ValidUntil: "2026-01-31", NotAfter: day(2026, 2, 1).Add(-time.Nanosecond)}
			},
			want: unlisted},
		{name: "validity: the federation source is superseded by an active one", sub: true,
			setup: func(_ *Unit, f *fakeCatalog, _ *Config) {
				f.manifests[0].Federation[0].Temporal = &Temporal{SupersededBy: "successor"}
				f.manifests[0].Federation = append(f.manifests[0].Federation, FederationEntry{ID: "successor"})
			},
			want: unlisted},

		// Kind.
		{name: "kind: skill is a pointer",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) { u.Kind = "skill" }, want: refused(CodeKindNotServable)},
		{name: "kind: service is a pointer",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) { u.Kind = "service" }, want: refused(CodeKindNotServable)},
		{name: "kind: executable is a pointer",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) { u.Kind = "executable" }, want: refused(CodeKindNotServable)},
		{name: "kind: an unknown kind is a pointer",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) { u.Kind = "widget" }, want: refused(CodeKindNotServable)},
		{name: "kind: schema is content",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) { u.Kind = "schema" },
			want:  want{list: true, index: true, search: true}},

		// The author's own limits on loading.
		{name: "load: denied",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) { u.Load.Denied = true },
			want:  refused(string(diag.UnitReadDenied))},
		{name: "load: no statement of the operator lifts a denial",
			setup: func(u *Unit, _ *fakeCatalog, cfg *Config) {
				u.Load = manifest.LoadLimits{Denied: true, NeedsApproval: true, Restrictions: []string{"no-logging"}}
				cfg.ApprovedUnits, cfg.RespectedRestrictions = []string{targetID}, []string{"no-logging"}
				cfg.Credential = CredentialPresented
			},
			want: refused(string(diag.UnitReadDenied))},
		{name: "load: an approval is needed",
			setup: func(u *Unit, _ *fakeCatalog, cfg *Config) {
				u.Load.NeedsApproval = true
				cfg.ApprovedUnits = []string{plainID}
			},
			want: refused(string(diag.UnitApprovalRequired))},
		{name: "load: there is no wildcard for an approval",
			setup: func(u *Unit, _ *fakeCatalog, cfg *Config) {
				u.Load.NeedsApproval = true
				cfg.ApprovedUnits = []string{"*"}
			},
			want: refused(string(diag.UnitApprovalRequired))},
		{name: "load: approved by the operator",
			setup: func(u *Unit, _ *fakeCatalog, cfg *Config) {
				u.Load.NeedsApproval = true
				cfg.ApprovedUnits = []string{targetID}
			},
			want: want{list: true, index: true, search: true}},
		{name: "load: an approval is for a unit of the primary manifest", sub: true,
			setup: func(u *Unit, _ *fakeCatalog, cfg *Config) {
				u.Load.NeedsApproval = true
				cfg.ApprovedUnits = []string{targetID}
			},
			want: refused(string(diag.UnitApprovalRequired))},
		{name: "load: a restriction nobody cleared",
			setup: func(u *Unit, _ *fakeCatalog, cfg *Config) {
				u.Load.Restrictions = []string{"no-external-llm", "no-logging"}
				cfg.RespectedRestrictions = []string{"no-logging"}
			},
			want: refused(string(diag.UnitRestrictionNotCleared))},
		{name: "load: every restriction is respected",
			setup: func(u *Unit, _ *fakeCatalog, cfg *Config) {
				u.Load.Restrictions = []string{"no-external-llm", "no-logging"}
				cfg.RespectedRestrictions = []string{"no-logging", "no-external-llm"}
			},
			want: want{list: true, index: true, search: true}},
		{name: "load: no-ai-training does not limit reading",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) { u.Load.Restrictions = []string{"no-ai-training"} },
			want:  want{list: true, index: true, search: true}},
		{name: "load: a denial comes before the credential",
			setup: func(u *Unit, _ *fakeCatalog, cfg *Config) {
				u.Load.Denied, u.Access = true, "restricted"
				cfg.Credential = CredentialPresented
			},
			want: refused(string(diag.UnitReadDenied))},

		// Restricted access.
		{name: "restricted: no credential check configured",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) { u.Access = "restricted" },
			want:  refused(CodeRestrictedNotServed)},
		{name: "restricted: an unknown access value is read as restricted",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) { u.Access = "members-only" },
			want:  refused(CodeRestrictedNotServed)},
		{name: "restricted: a check is configured and no credential is presented",
			setup: func(u *Unit, _ *fakeCatalog, cfg *Config) {
				u.Access = "restricted"
				cfg.Credential = CredentialPresented
			},
			want: refused(CodeAttestationRequired)},
		{name: "restricted: authenticated is not restricted",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) { u.Access = "authenticated" },
			want:  want{list: true, index: true, search: true}},

		// Content hash.
		{name: "hash: the bytes do not match the declared hash",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) { u.Hash = sha256Hex("other bytes") },
			want:  refused(CodeContentHashMismatch)},
		{name: "hash: an algorithm the server does not implement",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) {
				u.Hash = &Hash{Algorithm: "md5", Value: "d41d8cd98f00b204e9800998ecf8427e"}
			},
			want: refused(CodeContentHashUnsupported)},
		{name: "hash: a value that is not a digest",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) { u.Hash = &Hash{Algorithm: "sha256", Value: "abc"} },
			want:  refused(CodeContentHashUnsupported)},
		{name: "hash: the bytes match",
			setup: func(u *Unit, _ *fakeCatalog, _ *Config) { u.Hash = sha256Hex(targetContent) },
			want:  want{list: true, index: true, search: true}},

		// Size.
		{name: "size: the catalog reports the file as too large",
			setup: func(_ *Unit, _ *fakeCatalog, cfg *Config) { cfg.MaxContentBytes = int64(len(plainContent)) },
			want:  refused(CodeContentTooLarge)},
		{name: "size: the catalog returns more than the limit",
			setup: func(_ *Unit, f *fakeCatalog, cfg *Config) {
				f.ignoreLimit = true
				cfg.MaxContentBytes = int64(len(plainContent))
			},
			want: refused(CodeContentTooLarge)},

		// The file.
		{name: "path: the unit's path leaves the manifest's directory",
			setup: func(_ *Unit, f *fakeCatalog, _ *Config) { f.readErr[targetRef] = ErrOutsideRoot },
			want:  refused(CodePathOutsideRoot)},
		{name: "path: there is no file",
			setup: func(_ *Unit, f *fakeCatalog, _ *Config) { f.readErr[targetRef] = ErrNoContent },
			want:  refused(CodeContentUnavailable)},
	}
}

// gateFixture builds the catalog of one row.
func gateFixture(row gateRow) (*fakeCatalog, Config) {
	f := newFake("Gate Table")
	f.hostile = true
	cfg := testConfig()

	target := Unit{
		ID: targetID, Path: "docs/target.md", Intent: "the gated unit", Scope: "project",
		Audience: []string{"agent", "developer"}, Sensitivity: "public", MIMEType: "text/markdown",
	}
	// The plain unit refers to the target in every field that can name
	// another unit, so that a leak through a reference shows.
	plain := Unit{
		ID: plainID, Path: "docs/plain.md", Intent: "the ordinary unit", Scope: "project",
		Audience: []string{"agent", "developer"}, Sensitivity: "public", MIMEType: "text/markdown",
		DependsOn: []string{targetID}, SummaryUnit: targetID,
		Temporal: &Temporal{SupersededBy: targetID},
	}
	f.manifests[0].Relationships = []Relationship{{From: plainID, To: targetID, Type: "context"}}

	targetManifest := ""
	if row.sub {
		targetManifest = "source"
		f.manifests[0].Federation = []FederationEntry{{ID: "source", URL: "https://example.org/knowledge.yaml", HasLocalMirror: true}}
		f.manifests = append(f.manifests, Manifest{ID: "source", Project: "Source", Trust: Trust{Tier: TierUnsigned}})
	}
	// A third unit sorts after the target, and each page of the resource
	// list holds one resource. The SDK names the last resource of a page in
	// the cursor to the next one, so a target that is registered is named in
	// a cursor whether the page shows it or not.
	last := Unit{
		ID: lastID, Path: "docs/last.md", Intent: "a unit that sorts last", Scope: "project",
		Audience: []string{"agent", "developer"}, Sensitivity: "public", MIMEType: "text/markdown",
	}
	cfg.pageSize = 1
	row.setup(&target, f, &cfg)
	f.add("", plain, plainContent)
	f.add(targetManifest, target, targetContent)
	f.add("", last, "the last unit")
	return f, cfg
}

// TestGateTable checks every gate on every path.
func TestGateTable(t *testing.T) {
	for _, p := range Paths() {
		if probes[p] == nil {
			t.Fatalf("path %v has no probe: every path must be in the gate table", p)
		}
	}
	if len(probes) != len(Paths()) {
		t.Fatalf("%d probes for %d paths", len(probes), len(Paths()))
	}

	for _, row := range gateRows() {
		t.Run(row.name, func(t *testing.T) {
			f, cfg := gateFixture(row)
			cs := connect(t, f, cfg)
			slug := projectSlug("Gate Table")
			isHidden := row.want == hidden

			for _, p := range Paths() {
				t.Run(p.String(), func(t *testing.T) {
					got := probes[p](t, cs, slug, targetID)

					switch p {
					case PathResourceList:
						if got.present != row.want.list {
							t.Errorf("listed = %v, want %v", got.present, row.want.list)
						}
					case PathManifestIndex:
						if got.present != row.want.index {
							t.Errorf("in the index = %v, want %v", got.present, row.want.index)
						}
					case PathSearch:
						if got.present != row.want.search {
							t.Errorf("in the search results = %v, want %v", got.present, row.want.search)
						}
					case PathResourceRead:
						checkContent(t, got, row.want.read)
					case PathGetUnit:
						checkContent(t, got, row.want.get)
					}

					// Whatever the path returned, it holds the content only
					// when the row says the content is served there.
					served := (p == PathResourceRead && row.want.read == "") || (p == PathGetUnit && row.want.get == "")
					if !served && strings.Contains(got.response, "TARGET-CONTENT") {
						t.Errorf("the response holds the unit's content: %s", got.response)
					}
					// A hidden unit is named nowhere: not as a result and not
					// as a dependency, a summary unit, a successor, a
					// relationship, an exclusion or a load order entry. On
					// the content paths the client itself sent the id, so it
					// may come back in the error's URI.
					if isHidden && !isContentPath(p) && strings.Contains(got.response, targetID) {
						t.Errorf("the response names the hidden unit: %s", got.response)
					}

					// The ordinary unit is served on every path in every row.
					plain := probes[p](t, cs, slug, plainID)
					if isContentPath(p) {
						if plain.code != "" || plain.content != plainContent {
							t.Errorf("the ordinary unit is not served: code %q, content %q", plain.code, plain.content)
						}
					} else if !plain.present {
						t.Errorf("the ordinary unit is not listed")
					}
				})
			}
		})
	}
}

func isContentPath(p Path) bool { return p == PathResourceRead || p == PathGetUnit }

func checkContent(t *testing.T, got seen, wantCode string) {
	t.Helper()
	if got.code != wantCode {
		t.Errorf("code = %q, want %q", got.code, wantCode)
	}
	if wantCode == "" && got.content != targetContent {
		t.Errorf("content = %q, want the unit's content", got.content)
	}
}
