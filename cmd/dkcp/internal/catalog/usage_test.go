package catalog

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/cmd/dkcp/internal/usage"
)

// memoryRecorder keeps the events, or fails.
type memoryRecorder struct {
	mu     sync.Mutex
	events []usage.Event
	err    error
}

func (r *memoryRecorder) Record(ctx context.Context, e usage.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if r.err != nil {
		return r.err
	}
	r.events = append(r.events, e)
	return nil
}

func (r *memoryRecorder) Close() error { return nil }

var usageTree = map[string]string{
	"knowledge.yaml": head + unitYAML("doc", "doc.md", "aliases: [guide]", "hints: {token_estimate: 30}") +
		unitYAML("gone", "gone.md", "hints: {token_estimate: 12}"),
	"doc.md": "the handbook",
}

// TestUsageEvents: a search with its text and its count, and a unit only
// after its content was read, under its canonical id (finding U13).
func TestUsageEvents(t *testing.T) {
	r := &memoryRecorder{}
	opts := options()
	opts.Recorder = r
	cs := overMemory(t, newServer(t, open(t, writeTree(t, usageTree), opts), mcpserver.Config{}))
	search(t, cs, map[string]any{"query": "handbook", "limit": 1})
	search(t, cs, map[string]any{"terms": []string{"aaa", "bbb"}})
	getUnit(t, cs, "guide")
	getUnit(t, cs, "gone")
	getUnit(t, cs, "no-such")
	resourceCode(cs, "knowledge://catalog-test/doc")

	if len(r.events) != 4 {
		t.Fatalf("%d events: %+v", len(r.events), r.events)
	}
	for i, want := range []struct {
		kind  usage.EventType
		text  string
		count int64
	}{{usage.Search, "handbook", 1}, {usage.Search, "aaa bbb", 0}, {usage.GetUnit, "doc", 30}, {usage.GetUnit, "doc", 30}} {
		e := r.events[i]
		count, text := e.ResultCount, e.Query
		if want.kind == usage.GetUnit {
			count, text = e.TokenEstimate, e.UnitID
		}
		if e.Type != want.kind || text != want.text || count == nil || *count != want.count ||
			e.Project != "catalog-test" || !e.Time.Equal(testNow) || e.ManifestTokenTotal == nil || *e.ManifestTokenTotal != 42 {
			t.Errorf("event %d: %+v, want %+v", i, e, want)
		}
	}
}

// TestUsageEventOfACallThatEnded: the content was handed out, so the event
// counts also when the client has gone away.
func TestUsageEventOfACallThatEnded(t *testing.T) {
	r := &memoryRecorder{}
	opts := options()
	opts.Recorder = r
	cat := open(t, writeTree(t, usageTree), opts)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cat.record(ctx, usage.Event{Type: usage.GetUnit, UnitID: "doc"})
	if len(r.events) != 1 {
		t.Errorf("%d events, want 1", len(r.events))
	}
}

// TestRefusalWithoutAnError: a refusal never counts zero errors.
func TestRefusalWithoutAnError(t *testing.T) {
	if text := invalid(nil).Error(); strings.Contains(text, "0 errors") {
		t.Error(text)
	}
}

// TestUsageRecorderNeverChangesAnAnswer: the answers with a recorder that
// fails are those without one, and the failure is logged once.
func TestUsageRecorderNeverChangesAnAnswer(t *testing.T) {
	var log logBuffer
	opts := options()
	opts.Recorder, opts.Logger = &memoryRecorder{err: errors.New("disk full")}, log.logger()
	cs := overMemory(t, newServer(t, open(t, writeTree(t, usageTree), opts), mcpserver.Config{}))
	for range 3 {
		if content, code := getUnit(t, cs, "doc"); content != "the handbook" || code != "" {
			t.Errorf("get_unit: %q, code %q", content, code)
		}
		if out := search(t, cs, map[string]any{"query": "handbook"}); len(out.Results) != 2 || out.Error != nil {
			t.Errorf("search: %+v", out)
		}
	}
	if n := strings.Count(log.String(), "disk full"); n != 1 {
		t.Errorf("the failure is logged %d times:\n%s", n, log.String())
	}
}
