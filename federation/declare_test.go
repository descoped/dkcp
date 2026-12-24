package federation

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
)

// errorCode returns the code of an *Error, and "" for any other value.
func errorCode(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// Rule: what can be decided about an entry without reading another file
// (SPEC §3.6, C18; findings FD3, FD9, FD10, FD13, FD14, FD20, FD24).
func TestConformanceDeclaredVectors(t *testing.T) {
	var file struct {
		Vectors []struct {
			Name               string          `json:"name"`
			AsOf               string          `json:"as_of"`
			IncludeAllTemporal bool            `json:"include_all_temporal"`
			Environment        string          `json:"environment"`
			SkipArchive        bool            `json:"skip_archive"`
			PrimaryURL         string          `json:"primary_url"`
			Manifests          json.RawMessage `json:"manifests"`
			Error              string          `json:"error"`
			Expected           []struct {
				ID       string  `json:"id"`
				State    string  `json:"state"`
				Cause    string  `json:"cause"`
				Relation *string `json:"relation"`
			} `json:"expected"`
			Unreadable int  `json:"unreadable"`
			Open       bool `json:"_open"`
		} `json:"vectors"`
	}
	readVectors(t, "declared-entries.json", &file)
	ran, open := 0, 0
	for _, v := range file.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			// JSON is YAML, so the list goes into the manifest as written.
			m := parse(t, "project: vector\nmanifests: "+string(v.Manifests)+"\n")
			// An as_of that cannot be read stays invalid, and Declare must
			// refuse it: the caller's parse error is not needed for that.
			at, _ := temporal.ParseBound(v.AsOf)
			d, err := Declare(m, DeclareOptions{
				At: at, IncludeAllTemporal: v.IncludeAllTemporal, Environment: v.Environment,
				SkipArchive: v.SkipArchive, PrimaryURL: v.PrimaryURL,
			})
			if got := errorCode(err); got != v.Error {
				t.Fatalf("error code = %q, want %q (%v)", got, v.Error, err)
			}
			if len(d.Entries) != len(v.Expected) {
				t.Fatalf("%d entries, want %d", len(d.Entries), len(v.Expected))
			}
			if d.Unreadable != v.Unreadable {
				t.Errorf("%d unreadable, want %d", d.Unreadable, v.Unreadable)
			}
			for i, want := range v.Expected {
				got := d.Entries[i]
				if got.ID != want.ID || string(got.State) != want.State {
					t.Errorf("entry %d = %q %s, want %q %s (%s)", i, got.ID, got.State, want.ID, want.State, got.Detail)
				}
				if got.Cause != want.Cause {
					t.Errorf("entry %d cause = %q, want %q", i, got.Cause, want.Cause)
				}
				if want.Relation != nil && string(got.Relation) != *want.Relation {
					t.Errorf("entry %d relation = %q, want %q", i, got.Relation, *want.Relation)
				}
				if got.Index != i {
					t.Errorf("entry %d has Index %d", i, got.Index)
				}
			}
		})
		ran++
		if v.Open {
			open++
		}
	}
	if ran != wantDeclaredVectors || open != wantDeclaredOpen {
		t.Fatalf("ran %d vectors, %d open; want %d and %d", ran, open, wantDeclaredVectors, wantDeclaredOpen)
	}
}

// Rule: the clock is a parameter. With no effective date nothing is
// declared, and "now" is never assumed; a caller that wants no temporal
// filter says so.
func TestDeclareNeedsAnInstant(t *testing.T) {
	m := parse(t, doc("hub", ref("a")))
	invalid, _ := temporal.ParseBound("2026-02-30")
	for name, at := range map[string]temporal.Bound{"absent": {}, "invalid": invalid} {
		if _, err := Declare(m, DeclareOptions{At: at}); errorCode(err) != CodeInstantInvalid {
			t.Errorf("%s instant: error %v, want %s", name, err, CodeInstantInvalid)
		}
	}
	d, err := Declare(m, DeclareOptions{IncludeAllTemporal: true})
	if err != nil || len(d.Active()) != 1 {
		t.Errorf("IncludeAllTemporal with no instant: %v, %+v", err, d)
	}
}

// Rule: bad arguments are refused with a code, never guessed around.
func TestDeclareRefusesBadArguments(t *testing.T) {
	m := parse(t, doc("hub", ref("a")))
	if _, err := Declare(nil, DeclareOptions{At: day}); errorCode(err) != CodePrimaryMissing {
		t.Errorf("nil manifest: %v", err)
	}
	for _, url := range []string{"http://hub.example/knowledge.yaml", "knowledge.yaml", "https://user@hub.example/k.yaml"} {
		if _, err := Declare(m, DeclareOptions{At: day, PrimaryURL: url}); errorCode(err) != CodePrimaryURLInvalid {
			t.Errorf("primary url %q: %v", url, err)
		}
	}
	if e := (&Error{Code: CodePrimaryMissing}); e.Error() != CodePrimaryMissing {
		t.Errorf("Error() = %q", e.Error())
	}
	if e := (&Error{Code: CodeInstantInvalid, Detail: "x"}); e.Error() != CodeInstantInvalid+": x" {
		t.Errorf("Error() = %q", e.Error())
	}
}

// Rule: an unknown relationship is read as the most restrictive value in
// each direction (rule R3): it never grants what governs grants, and it
// never drops the limit governs sets.
func TestRelationFailSafe(t *testing.T) {
	cases := []struct {
		written   string
		want      Relation
		governs   bool
		mayGovern bool
	}{
		{"", RelationNone, false, false},
		{"relationship: child", RelationChild, false, false},
		{"relationship: foundation", RelationFoundation, false, false},
		{"relationship: governs", RelationGoverns, true, true},
		{"relationship: peer", RelationPeer, false, false},
		{"relationship: archive", RelationArchive, false, false},
		{"relationship: Governs", RelationUnknown, false, true},
		{"relationship: governs ", RelationGoverns, true, true}, // YAML drops the trailing space
		{"relationship: \"governs \"", RelationUnknown, false, true},
		{"relationship: owner", RelationUnknown, false, true},
		{"relationship: [governs]", RelationUnknown, false, true},
		{"relationship: {type: peer}", RelationUnknown, false, true},
	}
	for _, c := range cases {
		entry := ref("a")
		if c.written != "" {
			entry = ref("a", c.written)
		}
		m := parse(t, doc("hub", entry))
		d, err := Declare(m, DeclareOptions{At: day})
		if err != nil {
			t.Fatal(err)
		}
		got := d.Entries[0]
		// Composition asks the entry itself (manifest.ManifestRef).
		if may := m.Manifests.Value()[0].MayGovern(); may != c.mayGovern {
			t.Errorf("%q: the entry may govern: %v, want %v", c.written, may, c.mayGovern)
		}
		if got.Relation != c.want || got.Relation.Governs() != c.governs || got.Relation.MayGovern() != c.mayGovern {
			t.Errorf("%q: relation %q governs %v may govern %v; want %q %v %v", c.written,
				got.Relation, got.Relation.Governs(), got.Relation.MayGovern(), c.want, c.governs, c.mayGovern)
		}
		if got.State != StateActive {
			t.Errorf("%q: state %s; the entry is still declared", c.written, got.State)
		}
	}
}

// Rule: the number of entries read is bounded, and what is left out is
// counted.
func TestDeclareBoundsEntries(t *testing.T) {
	var entries []string
	for i := range 30 {
		entries = append(entries, ref(fmt.Sprintf("m%02d", i)))
	}
	m := parse(t, doc("hub", entries...))
	d, err := Declare(m, DeclareOptions{At: day, MaxEntries: 7})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Entries) != 7 || d.Omitted != 23 {
		t.Fatalf("%d entries, %d omitted; want 7 and 23", len(d.Entries), d.Omitted)
	}
	if d.Entries[6].ID != "m06" {
		t.Errorf("the entries kept are not the first: %q", d.Entries[6].ID)
	}
	d, err = Declare(m, DeclareOptions{At: day})
	if err != nil || len(d.Entries) != 30 || d.Omitted != 0 {
		t.Fatalf("default limit: %d entries, %d omitted, %v", len(d.Entries), d.Omitted, err)
	}
}

// Rule: Declare passes on what the entry wrote and decides nothing about
// the fields it does not use.
func TestDeclareKeepsTheFields(t *testing.T) {
	m := parse(t, `project: hub
manifests:
  - id: platform
    url: "HTTPS://Platform.example/knowledge.yaml#top"
    label: "Platform"
    relationship: foundation
    update_frequency: weekly
    local_mirror: "./mirrors/platform.yaml"
    version_pin: "2.1.0"
    version_policy: minimum
    context: [prod]
    temporal: {valid_from: "2020-01-01", superseded_by: next}
    auth: {methods: [{type: oauth2, issuer: "https://auth.example"}]}
    agent_identity: {required: true, credential_hint: oauth2}
  - id: pinned-by-default
    url: "https://b.example/knowledge.yaml"
    version_pin: "1.0.0"
  - id: pinned-oddly
    url: "https://c.example/knowledge.yaml"
    version_pin: "1.0.0"
    version_policy: [exact]
`)
	d, err := Declare(m, DeclareOptions{At: day})
	if err != nil {
		t.Fatal(err)
	}
	e := d.Entries[0]
	if e.URL != "HTTPS://Platform.example/knowledge.yaml#top" || e.Identity != "https://platform.example/knowledge.yaml" {
		t.Errorf("url %q identity %q", e.URL, e.Identity)
	}
	if e.Label != "Platform" || e.UpdateFrequency != "weekly" || e.LocalMirror != "./mirrors/platform.yaml" {
		t.Errorf("fields: %+v", e)
	}
	if e.Pin != (Pin{Version: "2.1.0", Policy: PolicyMinimum, Declared: "minimum"}) {
		t.Errorf("pin: %+v", e.Pin)
	}
	if !e.HasWindow || e.SupersededBy != "next" || strings.Join(e.Context, ",") != "prod" || e.Line == 0 {
		t.Errorf("window, context or position: %+v", e)
	}
	if !e.Ref.Auth.IsSet() || !e.Ref.AgentIdentity.Value().Required.Or(false) {
		t.Errorf("auth and agent_identity are not passed on")
	}
	if got := d.Entries[1].Pin; got != (Pin{Version: "1.0.0", Policy: PolicyCompatible}) {
		t.Errorf("default policy: %+v", got)
	}
	if got := d.Entries[2].Pin; got.Policy != PolicyCompatible || got.Declared != "sequence" {
		t.Errorf("policy of the wrong type: %+v", got)
	}
	if d.Entries[1].HasWindow || d.Entries[1].Context != nil {
		t.Errorf("an entry with no temporal and no context: %+v", d.Entries[1])
	}
}

// Rule: a manifest built in code, with no source positions, is declared
// the same way.
func TestDeclareManifestBuiltInCode(t *testing.T) {
	m := &manifest.Manifest{Manifests: manifest.Some([]manifest.ManifestRef{
		{ID: manifest.Some("a"), URL: manifest.Some(site("a"))},
		{ID: manifest.Some("a"), URL: manifest.Some(site("b"))},
	})}
	d, err := Declare(m, DeclareOptions{At: day})
	if err != nil {
		t.Fatal(err)
	}
	if d.Entries[0].State != StateActive || d.Entries[1].State != StateDuplicateID {
		t.Errorf("states: %s, %s", d.Entries[0].State, d.Entries[1].State)
	}
}

// Rule: a context that is not a list of strings matches no environment. An
// agent that selects by environment does not fetch the entry; an agent that
// does not select is not affected.
func TestContextOfTheWrongType(t *testing.T) {
	for _, written := range []string{`context: prod`, `context: {prod: true}`, `context: [[prod]]`} {
		m := parse(t, doc("hub", ref("a", written)))
		d, err := Declare(m, DeclareOptions{At: day, Environment: "prod"})
		if err != nil {
			t.Fatal(err)
		}
		if got := d.Entries[0].State; got != StateSkippedContext {
			t.Errorf("%s with an environment: %s", written, got)
		}
		d, _ = Declare(m, DeclareOptions{At: day})
		if got := d.Entries[0].State; got != StateActive {
			t.Errorf("%s with no environment: %s", written, got)
		}
	}
}
