package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// TestCatalogContractAtStart gives New a catalog that breaks one promise of
// its contract. When the breach is in the primary manifest the server does
// not start; when it is in a source, the source is refused with the code and
// nothing of it is served.
func TestCatalogContractAtStart(t *testing.T) {
	src := func(f *fakeCatalog) {
		f.source(Manifest{ID: "src", Project: "SECRET", Trust: Trust{Tier: TierUnsigned}})
	}
	unsigned := Trust{Tier: TierUnsigned}
	tests := []struct {
		name  string
		build func(f *fakeCatalog)
		code  string
		start bool // the server does not start
	}{
		{"a unit id twice in the primary manifest", func(f *fakeCatalog) {
			f.add("", agentUnit("x"), "")
		}, CodeDuplicateUnitID, true},
		{"the first manifest has an id", func(f *fakeCatalog) { f.manifests[0].ID = "p" }, CodeCatalogInvalid, true},
		{"a second manifest with the empty id", func(f *fakeCatalog) {
			f.manifests = append(f.manifests, Manifest{Trust: unsigned})
		}, CodeDuplicateManifestID, true},
		{"a unit id twice in a source", func(f *fakeCatalog) {
			src(f)
			f.add("src", agentUnit("s"), "SECRET")
			f.add("src", agentUnit("s"), "SECRET")
		}, CodeDuplicateUnitID, false},
		{"a source id twice", func(f *fakeCatalog) {
			src(f)
			f.manifests = append(f.manifests, Manifest{ID: "src", Project: "SECRET", Trust: unsigned})
			f.add("src", agentUnit("s"), "SECRET")
		}, CodeDuplicateManifestID, false},
		{"two federation entries for one source", func(f *fakeCatalog) {
			src(f)
			f.manifests[0].Federation = append(f.manifests[0].Federation, FederationEntry{ID: "src"})
			f.add("src", agentUnit("s"), "SECRET")
		}, CodeDuplicateManifestID, false},
		{"a source with no federation entry", func(f *fakeCatalog) {
			f.manifests = append(f.manifests, Manifest{ID: "src", Project: "SECRET", Trust: unsigned})
			f.add("src", agentUnit("s"), "SECRET")
		}, CodeManifestUndeclared, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFake("Contract")
			f.add("", agentUnit("x"), "x")
			tt.build(f)
			if tt.start {
				srv, err := New(context.Background(), f, testConfig())
				var start *StartError
				if srv != nil || !errors.As(err, &start) || start.Code != tt.code {
					t.Errorf("New: server %v, error %v, want the code %s", srv != nil, err, tt.code)
				}
				return
			}
			cs := connect(t, f, testConfig())
			var out ManifestsOutput
			res := call(t, cs, ToolListManifests, nil, &out)
			if len(out.Served) != 2 || out.Served[1].Served || out.Served[1].Refusal != tt.code {
				t.Errorf("list_manifests: %s", raw(t, res))
			}
			for _, p := range Paths() {
				got := probes[p](t, cs, "contract", "s")
				if got.present || got.content != "" || strings.Contains(raw(t, res)+got.response, "SECRET") {
					t.Errorf("%v shows the refused source: %+v", p, got)
				}
				if other := probes[p](t, cs, "contract", "x"); !other.present && other.content != "x" {
					t.Errorf("%v: the primary manifest is not served: %+v", p, other)
				}
			}
		})
	}
}

// TestCatalogSizeLimits checks both limits at the limit and one over.
func TestCatalogSizeLimits(t *testing.T) {
	start := func(f *fakeCatalog) string {
		_, err := New(context.Background(), f, testConfig())
		var start *StartError
		if errors.As(err, &start) {
			return start.Code
		}
		if err != nil {
			t.Fatal(err)
		}
		return ""
	}
	f := newFake("Sources")
	for i := 1; i < maxManifests; i++ {
		f.source(Manifest{ID: fmt.Sprint("m", i), Trust: Trust{Tier: TierUnsigned}})
	}
	if code := start(f); code != "" {
		t.Errorf("%d manifests: %s", len(f.manifests), code)
	}
	f.source(Manifest{ID: "one-more", Trust: Trust{Tier: TierUnsigned}})
	if code := start(f); code != CodeCatalogTooLarge {
		t.Errorf("%d manifests: %q", len(f.manifests), code)
	}

	// The limit is on all manifests together.
	f = newFake("Units")
	f.source(Manifest{ID: "src", Trust: Trust{Tier: TierUnsigned}})
	for i := 0; i < maxUnits; i++ {
		f.units[[]string{"", "src"}[i%2]] = append(f.units[[]string{"", "src"}[i%2]], agentUnit(fmt.Sprint("u", i)))
	}
	if code := start(f); code != "" {
		t.Errorf("%d units: %s", maxUnits, code)
	}
	f.units["src"] = append(f.units["src"], agentUnit("one-more"))
	if code := start(f); code != CodeCatalogTooLarge {
		t.Errorf("%d units: %q", maxUnits+1, code)
	}
}

// TestUnitIDThatNoRequestCanName checks the length limit of an id at the
// limit and one over: a unit get_unit cannot be asked for is in no listing.
func TestUnitIDThatNoRequestCanName(t *testing.T) {
	f := newFake("Ids")
	atLimit := strings.Repeat("a", maxUnitIDBytes)
	f.add("", agentUnit(atLimit), "at the limit")
	f.add("", agentUnit(atLimit+"b"), "over")
	f.add("", agentUnit("not\xffutf8"), "invalid")
	ref := agentUnit("ref")
	ref.DependsOn = []string{atLimit + "b", "not\xffutf8"}
	f.add("", ref, "ref")
	cs := connect(t, f, testConfig())
	list, _ := walkResourceList(t, cs)
	if len(list) != 3 {
		t.Errorf("%d resources, want the index and two units", len(list))
	}
	for _, r := range list {
		if strings.Contains(r.Description, "Depends on") {
			t.Errorf("a reference to a unit that is not served: %q", r.Description)
		}
	}
	var out UnitOutput
	if call(t, cs, ToolGetUnit, map[string]any{"unit_id": atLimit}, &out); out.Results[0].Content != "at the limit" {
		t.Errorf("get_unit at the limit: %+v", out)
	}
}

// TestCatalogMemoryIsNotShared changes everything the catalog returned
// after the server was built. The gate must still decide on what it read.
func TestCatalogMemoryIsNotShared(t *testing.T) {
	f := newFake("Shared")
	f.source(Manifest{ID: "src", Trust: Trust{Tier: TierUnsigned}})
	f.manifests[0].Federation[0].Temporal = &Temporal{Invalid: true}
	hidden := agentUnit("hidden")
	hidden.Audience = []string{"human"}
	expired := agentUnit("expired")
	expired.Temporal = &Temporal{ValidUntil: "2026-01-01", NotAfter: day(2026, 1, 2).Add(-time.Nanosecond)}
	pinned := agentUnit("pinned")
	pinned.Hash = sha256Hex("other")
	f.add("", hidden, "SECRET")
	f.add("", expired, "SECRET")
	f.add("", pinned, "SECRET")
	f.add("src", agentUnit("sourced"), "SECRET")
	cfg := testConfig()
	cfg.AgentOnly = true
	cs := connect(t, f, cfg)

	f.manifests[0].Federation[0].Temporal.Invalid = false
	f.units[""][0].Audience[0] = "agent"
	f.units[""][1].Temporal.NotAfter = time.Time{}
	f.units[""][1].Temporal.ValidUntil = ""
	*f.units[""][2].Hash = *sha256Hex("SECRET")
	for _, id := range []string{"hidden", "expired", "pinned", "sourced"} {
		if res := call(t, cs, ToolGetUnit, map[string]any{"unit_id": id}, nil); !res.IsError || strings.Contains(raw(t, res), "SECRET") {
			t.Errorf("%s: %s", id, raw(t, res))
		}
	}
}

// TestWindowThatContradictsItself checks the validity windows a correct
// catalog never returns. None of them holds.
func TestWindowThatContradictsItself(t *testing.T) {
	noon := testNow
	for name, w := range map[string]*Temporal{
		"a start with no instant":           {ValidFrom: "2020-01-01"},
		"an end with no instant":            {ValidUntil: "2099-01-01"},
		"an end before the start, same day": {NotBefore: noon, NotAfter: noon.Add(-time.Hour)},
	} {
		if w.activeIn(dayWindow(testNow)) {
			t.Errorf("%s: the window holds", name)
		}
	}
	for name, w := range map[string]*Temporal{
		"no window":    nil,
		"no bounds":    {},
		"one instant":  {NotBefore: noon, NotAfter: noon},
		"a start only": {ValidFrom: "2020-01-01", NotBefore: day(2020, 1, 1)},
	} {
		if !w.activeIn(dayWindow(testNow)) {
			t.Errorf("%s: the window does not hold", name)
		}
	}
}

// TestLoggedCatalogText gives the server ids, reasons and errors of a
// megabyte with characters that act on a terminal. The log is JSON here,
// which leaves such characters as they are: what is in it went through
// clean, and no line is long.
func TestLoggedCatalogText(t *testing.T) {
	bad := "x\x1b[2J\u202e\u200b\nforged" + strings.Repeat("y", 1<<20)
	f := docsFixture()
	f.source(Manifest{ID: "src" + bad, Trust: Trust{Tier: TierFailed, Reasons: []string{"signature_invalid", bad}}})
	unusable := agentUnit(bad)
	f.add("", unusable, "x")
	index := agentUnit("manifest")
	f.add("", index, "x")
	cat := &hooked{fakeCatalog: f}
	cat.read = func(context.Context, UnitRef) (Content, error) { return Content{}, errors.New(bad) }
	cat.search = func(context.Context) (SearchResponse, error) {
		return SearchResponse{Results: []SearchResult{{Ref: UnitRef{Unit: bad}}}}, nil
	}
	var log reviewLog
	cfg := testConfig()
	cfg.Logger = slog.New(slog.NewJSONHandler(&log, nil))
	cs := connect(t, cat, cfg)
	call(t, cs, ToolGetUnit, map[string]any{"unit_id": "deploy-guide"}, nil)
	call(t, cs, ToolSearch, map[string]any{}, nil)
	for _, err := range []error{errors.New(bad), &Error{Code: CodeInvalidAsOf, Message: bad}} {
		cat.search = func(context.Context) (SearchResponse, error) { return SearchResponse{}, err }
		call(t, cs, ToolSearch, map[string]any{}, nil)
	}

	text := log.String()
	for _, want := range []string{"manifest refused", "invalid id", "content unavailable", "unexpected or duplicate unit", "search failed", "rejected a request"} {
		if !strings.Contains(text, want) {
			t.Errorf("no log line says %q", want)
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		if len(line) > 2000 {
			t.Errorf("a line of %d bytes: %.200s", len(line), line)
		}
		for _, r := range line {
			if isInvisible(r) || r < ' ' {
				t.Errorf("a line holds %U: %.200q", r, line)
				break
			}
		}
		if strings.Contains(line, `\u001b`) || strings.Contains(line, `\nforged`) {
			t.Errorf("a control character is in the log: %.200s", line)
		}
	}

	// The reasons of a refused primary manifest are in the start error.
	_, err := New(context.Background(), &hooked{fakeCatalog: f, manifests: func(context.Context) ([]Manifest, error) {
		return []Manifest{{Trust: Trust{Tier: TierFailed, Reasons: []string{bad}}}}, nil
	}}, testConfig())
	var start *StartError
	if !errors.As(err, &start) || start.Code != CodeManifestRefused || len(err.Error()) > 2000 || strings.ContainsAny(err.Error(), "\x1b\u202e\n") {
		t.Errorf("the start error has %d bytes: %.200q", len(err.Error()), err)
	}
}
