package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// These tests are about what a hidden unit can still change or show after
// the gate has hidden it: the names of other units, and the parts of an
// answer that the SDK builds from its own state and not from a result of
// this package.

// agentUnit is a unit that passes every gate.
func agentUnit(id string) Unit {
	return Unit{ID: id, Path: id + ".md", Intent: "about " + id, Audience: []string{"agent"}, Sensitivity: "public"}
}

// TestResourceListCursorsNameNoHiddenUnit walks a resource list of more
// than two pages. The SDK pages its registered resources in URI order,
// 1000 to a page, and the cursor to the next page is the URI of the last
// registered resource of the page. Hidden units are placed where they would
// be named if they were registered: one at position 1000, a whole page of
// them after it, and one at the very end.
func TestResourceListCursorsNameNoHiddenUnit(t *testing.T) {
	const total = 2500
	f := newFake("Paging")
	f.source(Manifest{ID: "bad", Project: "Bad", Trust: Trust{Tier: TierFailed}})
	cfg := testConfig()
	cfg.AgentOnly = true
	cfg.SensitivityMax = "internal"
	cfg.NoDeprecated = true

	id := func(i int) string { return fmt.Sprintf("u%04d", i) }
	hidden := map[string]bool{}
	var visible []string
	for i := 0; i < total; i++ {
		u := agentUnit(id(i))
		manifest := ""
		// Were every unit registered, the index would be first, u0000
		// second, and u0998 the last of the first page: the unit a cursor
		// names. u0999 to u1998 would be the whole second page.
		switch {
		case i == 998, i == total-1:
			u.Audience = []string{"human"}
		case i >= 999 && i <= 1998:
			switch i % 4 {
			case 0:
				u.Audience = []string{"human"}
			case 1:
				u.Sensitivity = "confidential"
			case 2:
				u.Sensitivity = ""
			case 3:
				u.Deprecated = true
			}
		case i == 10:
			manifest = "bad"
		case i == 500:
			u.Sensitivity = "top-secret"
		case i == 2100:
			u.Deprecated = true
		default:
			visible = append(visible, u.ID)
		}
		if !slices.Contains(visible, u.ID) {
			hidden[u.ID] = true
		}
		f.add(manifest, u, "content of "+u.ID)
	}

	// Of the units that are registered, the one at position 1000 is outside
	// its validity window. It is not hidden: the page leaves it out and the
	// cursor may name it.
	expired := visible[998]
	for i := range f.units[""] {
		if f.units[""][i].ID == expired {
			f.units[""][i].Temporal = &Temporal{ValidUntil: "2026-01-31", NotAfter: day(2026, 2, 1).Add(-time.Nanosecond)}
		}
	}

	cs := connect(t, f, cfg)
	slug := projectSlug("Paging")
	all, cursors := walkResourceList(t, cs)

	if len(cursors) < 1 {
		t.Fatalf("%d cursors: the list was not paged", len(cursors))
	}
	registered := map[string]bool{indexURI(slug): true}
	for _, v := range visible {
		registered[unitURI(slug, v)] = true
	}
	for _, c := range cursors {
		for h := range hidden {
			if strings.Contains(c, h) {
				t.Errorf("a cursor names the hidden unit %s: %s", h, c)
			}
		}
		if !registered[c] {
			t.Errorf("a cursor names %s, which is not a resource a client may know", c)
		}
	}

	want := map[string]bool{indexURI(slug): true}
	for _, v := range visible {
		if v != expired {
			want[unitURI(slug, v)] = true
		}
	}
	got := map[string]bool{}
	for _, r := range all {
		if got[r.URI] {
			t.Errorf("%s is listed twice", r.URI)
		}
		got[r.URI] = true
		if !want[r.URI] {
			t.Errorf("%s is listed and should not be", r.URI)
		}
	}
	for uri := range want {
		if !got[uri] {
			t.Errorf("%s is not listed", uri)
		}
	}
	if len(got) != total-len(hidden)-1+1 {
		t.Errorf("%d resources listed, want the index and %d units", len(got), total-len(hidden)-1)
	}

	// The unit outside its window is named by the first cursor. That shows
	// a client nothing it cannot ask for: a search with include_all_temporal
	// returns the same unit with the same URI.
	if cursors[0] != unitURI(slug, expired) {
		t.Errorf("the first cursor is %s, want the URI of %s", cursors[0], expired)
	}
	var out SearchOutput
	call(t, cs, ToolSearch, map[string]any{"query": expired, "include_all_temporal": true}, &out)
	if len(out.Results) != 1 || out.Results[0].URI != unitURI(slug, expired) {
		t.Errorf("a search with include_all_temporal does not show %s: %+v", expired, out.Results)
	}

	// A hidden unit has no URI at all: a read is the SDK's answer for a URI
	// it does not know, and a cursor a client makes up for it lists nothing
	// that is hidden.
	for h := range hidden {
		_, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: unitURI(slug, h)})
		if code := readCode(t, err); code != CodeUnitNotFound {
			t.Fatalf("reading the hidden unit %s: %q", h, code)
		}
	}
}

// TestHiddenUnitClaimsNoName checks that a hidden unit takes no id and no
// alias from a unit that is served. Text from a manifest that is refused,
// or from a unit this server hides, must not change what is served.
func TestHiddenUnitClaimsNoName(t *testing.T) {
	served := func(id string, aliases ...string) Unit {
		u := agentUnit(id)
		u.Aliases = aliases
		return u
	}
	forPeople := func(id string, aliases ...string) Unit {
		u := served(id, aliases...)
		u.Audience = []string{"human"}
		return u
	}

	tests := []struct {
		name  string
		build func(f *fakeCatalog)
		ask   string
		want  string // the id of the unit that answers
		from  string // its source manifest, "" for the primary
	}{
		{
			name: "the id of a unit in a refused manifest against a served alias",
			build: func(f *fakeCatalog) {
				f.source(Manifest{ID: "bad", Trust: Trust{Tier: TierFailed}})
				f.add("bad", served("ship-it"), "refused")
				f.add("", served("deploy-guide", "ship-it"), "served")
			},
			ask: "ship-it", want: "deploy-guide",
		},
		{
			name: "the id of a hidden unit, declared first, against a served alias",
			build: func(f *fakeCatalog) {
				f.add("", forPeople("ship-it"), "hidden")
				f.add("", served("deploy-guide", "ship-it"), "served")
			},
			ask: "ship-it", want: "deploy-guide",
		},
		{
			name: "the alias of a hidden unit, declared first, against a served alias",
			build: func(f *fakeCatalog) {
				f.add("", forPeople("handbook", "howto"), "hidden")
				f.add("", served("deploy-guide", "howto"), "served")
			},
			ask: "howto", want: "deploy-guide",
		},
		{
			name: "the alias of a unit in a refused manifest, loaded first, against a served alias",
			build: func(f *fakeCatalog) {
				f.source(Manifest{ID: "bad", Trust: Trust{Tier: TierFailed}})
				f.source(Manifest{ID: "good", Trust: Trust{Tier: TierUnsigned}})
				f.add("bad", served("handbook", "howto"), "refused")
				f.add("good", served("deploy-guide", "howto"), "served")
			},
			ask: "howto", want: "deploy-guide", from: "good",
		},
		{
			name: "the id of a hidden unit against the same id in a later manifest",
			build: func(f *fakeCatalog) {
				f.source(Manifest{ID: "platform", Trust: Trust{Tier: TierUnsigned}})
				f.add("", forPeople("guide"), "hidden")
				f.add("platform", served("guide"), "served")
			},
			ask: "guide", want: "guide", from: "platform",
		},
		{
			name: "a served id still wins over a served alias",
			build: func(f *fakeCatalog) {
				f.add("", served("deploy-guide", "ship-it"), "the alias")
				f.add("", served("ship-it"), "served")
			},
			ask: "ship-it", want: "ship-it",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFake("Names")
			tt.build(f)
			cfg := testConfig()
			cfg.AgentOnly = true
			cs := connect(t, f, cfg)

			var out UnitOutput
			res := call(t, cs, ToolGetUnit, map[string]any{"unit_id": tt.ask}, &out)
			if res.IsError {
				t.Fatalf("get_unit %q: %s", tt.ask, raw(t, res))
			}
			got := out.Results[0]
			if got.ID != tt.want || got.Content != "served" {
				t.Errorf("get_unit %q answered with %s (%q)", tt.ask, got.ID, got.Content)
			}
			if from := ""; got.SourceManifest != nil {
				from = *got.SourceManifest
				if from != tt.from {
					t.Errorf("source manifest %q, want %q", from, tt.from)
				}
			} else if tt.from != "" {
				t.Errorf("no source manifest, want %q", tt.from)
			}
			// The unit that answers is also the one with the resource URI.
			read, err := cs.ReadResource(context.Background(),
				&mcp.ReadResourceParams{URI: unitURI(projectSlug("Names"), tt.want)})
			if err != nil || read.Contents[0].Text != "served" {
				t.Errorf("reading the URI of %s: %v", tt.want, err)
			}
		})
	}
}

// TestHiddenReferenceIsNotShown checks that a reference to an id that only
// a hidden unit has is dropped, and that the same id is shown when a served
// unit has it too.
func TestHiddenReferenceIsNotShown(t *testing.T) {
	build := func(withServed bool) *mcp.ClientSession {
		f := newFake("Refs")
		f.source(Manifest{ID: "platform", Trust: Trust{Tier: TierUnsigned}})
		hiddenUnit := agentUnit("shared-id")
		hiddenUnit.Audience = []string{"human"}
		f.add("", hiddenUnit, "hidden")
		a := agentUnit("a-unit")
		a.DependsOn = []string{"shared-id", "names-nothing"}
		f.add("", a, "a")
		if withServed {
			f.add("platform", agentUnit("shared-id"), "served")
		}
		cfg := testConfig()
		cfg.AgentOnly = true
		return connect(t, f, cfg)
	}
	describe := func(cs *mcp.ClientSession) string {
		all, _ := walkResourceList(t, cs)
		for _, r := range all {
			if r.Name == "a-unit" {
				return r.Description
			}
		}
		t.Fatal("a-unit is not listed")
		return ""
	}
	if d := describe(build(false)); !strings.Contains(d, "Depends on: names-nothing") {
		t.Errorf("the id of a hidden unit is shown as a dependency, or the other one is gone:\n%s", d)
	}
	if d := describe(build(true)); !strings.Contains(d, "Depends on: shared-id, names-nothing") {
		t.Errorf("an id that a served unit has is not shown as a dependency:\n%s", d)
	}
}

// clock is a time that a test moves while a server reads it.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

// TestResourceDescriptionsDoNotDependOnTheClock pins a property the server
// relies on: the list entries are built once, at start, so nothing in them
// may depend on the time. A unit that depends on a unit outside its
// validity window has the same description as when that unit was inside
// it, whether the window closed before the server started or while it ran.
func TestResourceDescriptionsDoNotDependOnTheClock(t *testing.T) {
	before := testNow                                      // 15 June: b-unit is valid
	after := time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC) // b-unit has expired

	fixture := func() *fakeCatalog {
		f := newFake("Clock")
		a := agentUnit("a-unit")
		a.DependsOn = []string{"b-unit"}
		a.SummaryUnit = "b-unit"
		f.add("", a, "a")
		b := agentUnit("b-unit")
		b.Temporal = &Temporal{ValidUntil: "2026-06-30", NotAfter: day(2026, 7, 1).Add(-time.Nanosecond)}
		f.add("", b, "b")
		return f
	}
	entries := func(cs *mcp.ClientSession) map[string]string {
		all, _ := walkResourceList(t, cs)
		out := map[string]string{}
		for _, r := range all {
			out[r.Name] = raw(t, r)
		}
		return out
	}

	c := &clock{now: before}
	cfg := testConfig()
	cfg.Now = c.Now
	running := connect(t, fixture(), cfg)

	atStart := entries(running)
	if !strings.Contains(atStart["a-unit"], "Depends on: b-unit") || atStart["b-unit"] == "" {
		t.Fatalf("before the window closes: %v", atStart)
	}

	// The window closes while the server runs.
	c.set(after)
	later := entries(running)
	if later["a-unit"] != atStart["a-unit"] {
		t.Errorf("the entry of a-unit changed with the clock:\n%s\n%s", atStart["a-unit"], later["a-unit"])
	}
	if _, listed := later["b-unit"]; listed {
		t.Error("b-unit is listed outside its window")
	}

	// The window had closed before the server started.
	cfg = testConfig()
	cfg.Now = func() time.Time { return after }
	startedLate := entries(connect(t, fixture(), cfg))
	if startedLate["a-unit"] != atStart["a-unit"] {
		t.Errorf("the entry of a-unit depends on when the server started:\n%s\n%s",
			atStart["a-unit"], startedLate["a-unit"])
	}
	if _, listed := startedLate["b-unit"]; listed {
		t.Error("b-unit is listed outside its window")
	}
}

// hiddenMarker is in every field of the hidden unit of the next test.
const hiddenMarker = "zq-hidden-7781"

// TestNothingTheSDKBuildsNamesAHiddenUnit goes through every answer that
// the SDK, and not this package, builds from the state of the server, and
// checks that none holds text of a hidden unit. Where the client itself
// sends the URI of the hidden unit, the answer must be the same as for a
// URI that names nothing.
func TestNothingTheSDKBuildsNamesAHiddenUnit(t *testing.T) {
	f := newFake("Sdk")
	// The hidden unit sorts between two served ones, and each page holds one
	// resource, so its URI would be in a cursor if it were registered.
	f.add("", agentUnit("a-unit"), "a")
	f.add("", Unit{
		ID: "m-" + hiddenMarker, Aliases: []string{"alias-" + hiddenMarker}, Path: "p-" + hiddenMarker + ".md",
		Intent: "intent " + hiddenMarker, Audience: []string{"human"}, Triggers: []string{"t-" + hiddenMarker},
	}, "content "+hiddenMarker)
	f.add("", agentUnit("z-unit"), "z")
	// A served unit whose file cannot be read makes the server write a log
	// line. The log is the operator's; none of it goes to a client.
	f.add("", agentUnit("broken-unit"), "b")
	f.readErr[UnitRef{Unit: "broken-unit"}] = errors.New("open /srv/" + hiddenMarker + ": permission denied")

	cfg := testConfig()
	cfg.AgentOnly = true
	cfg.pageSize = 1
	srv, err := New(context.Background(), f, cfg)
	if err != nil {
		t.Fatal(err)
	}

	// A client that listens for everything a server can send on its own.
	var mu sync.Mutex
	var pushed []string
	note := func(kind string, v any) {
		mu.Lock()
		defer mu.Unlock()
		pushed = append(pushed, kind+": "+raw(t, v))
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "listener", Version: "0"}, &mcp.ClientOptions{
		//lint:ignore SA1019 the deprecated logging feature is listened to on purpose: the server must send nothing through it
		LoggingMessageHandler:       func(_ context.Context, r *mcp.LoggingMessageRequest) { note("log", r.Params) },
		ResourceListChangedHandler:  func(_ context.Context, r *mcp.ResourceListChangedRequest) { note("resource list changed", r.Params) },
		ResourceUpdatedHandler:      func(_ context.Context, r *mcp.ResourceUpdatedNotificationRequest) { note("resource updated", r.Params) },
		ToolListChangedHandler:      func(_ context.Context, r *mcp.ToolListChangedRequest) { note("tool list changed", r.Params) },
		PromptListChangedHandler:    func(_ context.Context, r *mcp.PromptListChangedRequest) { note("prompt list changed", r.Params) },
		ProgressNotificationHandler: func(_ context.Context, r *mcp.ProgressNotificationClientRequest) { note("progress", r.Params) },
	})
	ctx, cancel := context.WithCancel(context.Background())
	serverSide, clientSide := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx, serverSide) }()
	cs, err := client.Connect(ctx, clientSide, nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	defer func() {
		cs.Close()
		cancel()
		<-done
	}()

	bg := context.Background()
	slug := projectSlug("Sdk")
	hiddenURI := unitURI(slug, "m-"+hiddenMarker)
	unknownURI := unitURI(slug, "m-names-nothing")

	// answer is what one request gave: the result, or the whole error.
	answer := func(v any, err error) string {
		if err == nil {
			return raw(t, v)
		}
		var werr *jsonrpc.Error
		if errors.As(err, &werr) {
			return fmt.Sprintf("error %d %s %s", werr.Code, werr.Message, werr.Data)
		}
		return "error " + err.Error()
	}
	// The client asks the server to send it every log message it has.
	//lint:ignore SA1019 the test asks for the deprecated feature on purpose: the server must send nothing through it
	_ = cs.SetLoggingLevel(bg, &mcp.SetLoggingLevelParams{Level: "debug"})

	// Answers that do not take a unit from the client: none may hold the
	// marker.
	resources, cursors := walkResourceList(t, cs)
	if len(cursors) < 3 {
		t.Fatalf("%d cursors with a page size of one", len(cursors))
	}
	closed := map[string]string{
		"initialize":         raw(t, cs.InitializeResult()),
		"resources/list":     raw(t, resources) + raw(t, cursors),
		"tools/list":         answer(cs.ListTools(bg, nil)),
		"resources/template": answer(cs.ListResourceTemplates(bg, nil)),
		"prompts/list":       answer(cs.ListPrompts(bg, nil)),
		"server/discover":    answer(cs.Discover(bg, nil)),
		"index":              answer(cs.ReadResource(bg, &mcp.ReadResourceParams{URI: indexURI(slug)})),
		"search":             answer(cs.CallTool(bg, &mcp.CallToolParams{Name: ToolSearch, Arguments: map[string]any{"query": "", "limit": 0, "include_all_temporal": true, "exclude_deprecated": false}})),
		"list_manifests":     answer(cs.CallTool(bg, &mcp.CallToolParams{Name: ToolListManifests})),
		"a broken unit":      answer(cs.CallTool(bg, &mcp.CallToolParams{Name: ToolGetUnit, Arguments: map[string]any{"unit_id": "broken-unit"}})),
		"a broken resource":  answer(cs.ReadResource(bg, &mcp.ReadResourceParams{URI: unitURI(slug, "broken-unit")})),
		"an unknown tool":    answer(cs.CallTool(bg, &mcp.CallToolParams{Name: "no_such_tool"})),
		"an unknown prompt":  answer(cs.GetPrompt(bg, &mcp.GetPromptParams{Name: "no_such_prompt"})),
		"a made-up cursor":   answer(cs.ListResources(bg, &mcp.ListResourcesParams{Cursor: "AAAA"})),
	}
	for name, text := range closed {
		if strings.Contains(text, hiddenMarker) {
			t.Errorf("%s holds text of the hidden unit: %s", name, text)
		}
	}

	// Answers to a request in which the client names a unit: the hidden one
	// and one that does not exist must get the same answer.
	same := map[string]func(uri, id string) string{
		"resources/read": func(uri, _ string) string {
			return answer(cs.ReadResource(bg, &mcp.ReadResourceParams{URI: uri}))
		},
		"resources/subscribe": func(uri, _ string) string {
			return answer(nil, cs.Subscribe(bg, &mcp.SubscribeParams{URI: uri}))
		},
		"resources/unsubscribe": func(uri, _ string) string {
			return answer(nil, cs.Unsubscribe(bg, &mcp.UnsubscribeParams{URI: uri}))
		},
		"completion/complete for a resource": func(uri, _ string) string {
			return answer(cs.Complete(bg, &mcp.CompleteParams{
				Ref:      &mcp.CompleteReference{Type: "ref/resource", URI: uri},
				Argument: mcp.CompleteParamsArgument{Name: "unit_id", Value: "m-"},
			}))
		},
		"get_unit": func(_, id string) string {
			return answer(cs.CallTool(bg, &mcp.CallToolParams{Name: ToolGetUnit, Arguments: map[string]any{"unit_id": id}}))
		},
		"get_unit by alias": func(_, id string) string {
			return answer(cs.CallTool(bg, &mcp.CallToolParams{Name: ToolGetUnit,
				Arguments: map[string]any{"unit_id": strings.Replace(id, "m-", "alias-", 1)}}))
		},
		"a cursor the client made for the unit": func(uri, _ string) string {
			// The page after the named URI. Only what follows it is listed,
			// and that is the same for both: z-unit.
			res, err := cs.ListResources(bg, &mcp.ListResourcesParams{Cursor: makeCursor(t, uri)})
			if err != nil {
				return answer(nil, err)
			}
			var uris []string
			for _, r := range res.Resources {
				uris = append(uris, r.URI)
			}
			next := ""
			if res.NextCursor != "" {
				next = cursorURI(t, res.NextCursor)
			}
			return fmt.Sprint(uris, next)
		},
	}
	for name, ask := range same {
		forHidden := strings.ReplaceAll(ask(hiddenURI, "m-"+hiddenMarker), hiddenMarker, "X")
		forUnknown := strings.ReplaceAll(ask(unknownURI, "m-names-nothing"), "names-nothing", "X")
		if forHidden != forUnknown {
			t.Errorf("%s tells a hidden unit from one that does not exist:\n%s\n%s", name, forHidden, forUnknown)
		}
	}

	// Nothing was pushed to the client: no log message, no notification.
	// One more round trip, so that anything sent before it has arrived.
	if _, err := cs.ListTools(bg, nil); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(pushed) != 0 {
		t.Errorf("the server sent the client messages of its own: %v", pushed)
	}
}

// TestNoAnswerMayBeCachedForOthers checks the cache fields the SDK adds to
// every list and every resource read. Its default lets any intermediary
// keep an answer and serve it to another client; the answers of this
// server depend on its gates, the day and a bearer token.
func TestNoAnswerMayBeCachedForOthers(t *testing.T) {
	cs := connect(t, docsFixture(), testConfig())
	bg := context.Background()
	answers := map[string]func() (any, error){
		"resources/list":           func() (any, error) { return cs.ListResources(bg, nil) },
		"resources/templates/list": func() (any, error) { return cs.ListResourceTemplates(bg, nil) },
		"tools/list":               func() (any, error) { return cs.ListTools(bg, nil) },
		"prompts/list":             func() (any, error) { return cs.ListPrompts(bg, nil) },
		"server/discover":          func() (any, error) { return cs.Discover(bg, nil) },
		"resources/read of the index": func() (any, error) {
			return cs.ReadResource(bg, &mcp.ReadResourceParams{URI: "knowledge://acme-docs/manifest"})
		},
		"resources/read of a unit": func() (any, error) {
			return cs.ReadResource(bg, &mcp.ReadResourceParams{URI: "knowledge://acme-docs/deploy-guide"})
		},
	}
	for name, ask := range answers {
		res, err := ask()
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		c, ok := res.(interface {
			GetTTLMs() int
			GetCacheScope() string
		})
		if !ok {
			t.Errorf("%s: the result has no cache fields", name)
			continue
		}
		if c.GetCacheScope() != "private" || c.GetTTLMs() != 0 {
			t.Errorf("%s: cacheScope %q, ttlMs %d; want private and 0", name, c.GetCacheScope(), c.GetTTLMs())
		}
	}
}

// TestSensitivityCeilingHidesManifests: with a ceiling, an entry of the
// manifests block that has no unit within it appears in no answer: its id, its
// address and its label can name a private project. The entry of a manifest that
// is refused or not loaded has no known sensitivity and is hidden too.
func TestSensitivityCeilingHidesManifests(t *testing.T) {
	const secret = "acme-secret"
	entry := func(id string) FederationEntry {
		return FederationEntry{ID: id, URL: "https://example.org/" + id + "/knowledge.yaml", Label: "About " + id, HasLocalMirror: true}
	}
	fixture := func() *fakeCatalog {
		f := newFake("Acme Docs")
		private, open, refused, absent := entry(secret), entry("open"), entry(secret+"-refused"), entry(secret+"-absent")
		private.MayGovern = true
		absent.Refusal = "federation_not_resolved"
		// The entry that is shown names a hidden one as its successor.
		open.Temporal = &Temporal{SupersededBy: secret + "-absent"}
		f.manifests[0].Federation = []FederationEntry{private, open, refused, absent}
		f.manifests = append(f.manifests,
			Manifest{ID: secret, Project: secret, Trust: Trust{Tier: TierUnsigned},
				Floor: &Floor{Attestation: Attestation{Required: true}, Weaker: secret + " asks for more"}},
			Manifest{ID: "open", Project: "Open", Trust: Trust{Tier: TierUnsigned}},
			Manifest{ID: secret + "-refused", Project: secret, Trust: Trust{Tier: TierFailed}})
		unit := func(id, sensitivity, access string) Unit {
			u := agentUnit(id)
			u.Sensitivity, u.Access = sensitivity, access
			return u
		}
		f.add("", unit("payroll", "public", "restricted"), "salaries\n")
		f.add(secret, unit(secret+"-plan", "confidential", ""), secret)
		f.add(secret, unit(secret+"-note", "", ""), secret)
		f.add("open", unit("open-guide", "public", ""), "open\n")
		f.add("open", unit(secret+"-in-open", "confidential", ""), secret)
		f.add(secret+"-refused", unit(secret+"-claim", "public", ""), secret)
		return f
	}

	// answers is everything a client can get, with the ids that were listed.
	answers := func(t *testing.T, ceiling string) (map[string]string, []string) {
		cfg := testConfig()
		cfg.SensitivityMax, cfg.Credential = ceiling, CredentialPresented
		cs := connect(t, fixture(), cfg)
		var list ManifestsOutput
		manifests := raw(t, call(t, cs, ToolListManifests, nil, &list))
		index, err := cs.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: "knowledge://acme-docs/manifest"})
		if err != nil {
			t.Fatal(err)
		}
		listed, cursors := walkResourceList(t, cs)
		var ids []string
		for _, r := range list.Results {
			ids = append(ids, r.ID)
		}
		return map[string]string{
			"list_manifests": manifests,
			"index":          raw(t, index),
			"resources/list": raw(t, listed) + raw(t, cursors),
			"search":         raw(t, call(t, cs, ToolSearch, map[string]any{"query": "", "limit": 0, "include_all_temporal": true}, nil)),
			"refusal":        raw(t, call(t, cs, ToolGetUnit, map[string]any{"unit_id": "payroll"}, nil)),
			"content":        raw(t, call(t, cs, ToolGetUnit, map[string]any{"unit_id": "payroll", "attestation": "x"}, nil)),
		}, ids
	}

	limited, ids := answers(t, "internal")
	for name, text := range limited {
		if strings.Contains(text, secret) {
			t.Errorf("%s names a hidden manifest: %s", name, text)
		}
	}
	if !slices.Equal(ids, []string{"open"}) {
		t.Errorf("listed %v, want only open", ids)
	}
	// What a client has to know stays: units are missing, and a manifest governs.
	if !strings.Contains(limited["search"], "federation_scope_partial") || strings.Contains(limited["search"], "returns the reason") {
		t.Errorf("the warning about missing units: %s", limited["search"])
	}
	if !strings.Contains(limited["refusal"], "governing_requirements") || !strings.Contains(limited["content"], "governed_attestation_weaker") {
		t.Errorf("the requirements of the governing manifest are missing: %s, %s", limited["refusal"], limited["content"])
	}

	// The same server without a ceiling, and with the highest one.
	all, ids := answers(t, "")
	if len(ids) != 4 {
		t.Errorf("without a ceiling: listed %v, want all four", ids)
	}
	for _, name := range []string{"list_manifests", "index", "resources/list", "search", "refusal", "content"} {
		if !strings.Contains(all[name], secret) {
			t.Errorf("without a ceiling, %s does not name the manifest: %s", name, all[name])
		}
	}
	if _, ids = answers(t, "restricted"); !slices.Equal(ids, []string{secret, "open"}) {
		t.Errorf("with the ceiling restricted: listed %v", ids)
	}
}

// TestSensitivityCeilingAndSharedAddress: two entries can name one address for
// different periods, and the manifest is loaded for the first one only.
func TestSensitivityCeilingAndSharedAddress(t *testing.T) {
	f := newFake("Acme Docs")
	f.manifests[0].Federation = []FederationEntry{{ID: "first", Address: "a"}, {ID: "second", Address: "a"}, {ID: "third", Address: "b"}}
	f.manifests = append(f.manifests, Manifest{ID: "first", Trust: Trust{Tier: TierUnsigned}})
	f.add("first", agentUnit("guide"), "guide\n")
	cfg := testConfig()
	cfg.SensitivityMax = "public"
	var list ManifestsOutput
	call(t, connect(t, f, cfg), ToolListManifests, nil, &list)
	var ids []string
	for _, r := range list.Results {
		ids = append(ids, r.ID)
	}
	if !slices.Equal(ids, []string{"first", "second"}) {
		t.Errorf("listed %v, want first and second", ids)
	}
}
