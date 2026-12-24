package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/trust"
)

func TestReadRefusals(t *testing.T) {
	large := strings.Repeat("x", 101)
	dir := writeTree(t, map[string]string{
		"knowledge.yaml": head + unitYAML("missing", "missing.md") + unitYAML("directory", "folder") +
			unitYAML("large", "large.md") + unitYAML("fits", "fits.md") + unitYAML("changed", "fits.md", hashLine("before")),
		"folder/a.md": "a", "large.md": large, "fits.md": large[:100],
	})
	c := open(t, dir, options())
	tests := []struct {
		unit, code string
	}{
		{"missing", integrity.CodeNotFound},
		{"directory", integrity.CodeNotRegular},
		{"large", integrity.CodeTooLarge},
		{"fits", ""},
		{"changed", integrity.CodeMismatch},
		{"no-such", trust.CodeUnitMissing},
	}
	for _, tt := range tests {
		content, err := c.Read(context.Background(), mcpserver.UnitRef{Unit: tt.unit}, 100)
		if codeOf(err) != tt.code || (err != nil) != (content.Data == nil) {
			t.Errorf("%s: %d bytes, %v; want %q", tt.unit, len(content.Data), err, tt.code)
		}
	}
	for _, limit := range []int64{0, -1} {
		if _, err := c.Read(context.Background(), mcpserver.UnitRef{Unit: "fits"}, limit); !errors.Is(err, mcpserver.ErrTooLarge) {
			t.Errorf("limit %d: %v", limit, err)
		}
	}
	if _, err := c.Read(context.Background(), mcpserver.UnitRef{Manifest: "other", Unit: "fits"}, 100); err == nil {
		t.Error("a unit of another manifest was read")
	}
}

// TestReadRefusalReachesTheClient: the client gets the code of the refusal on
// both ways to read, and neither a path nor the text of the operating system.
func TestReadRefusalReachesTheClient(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"knowledge.yaml": head + unitYAML("missing", "private/gone.md") + unitYAML("directory", "private") +
			unitYAML("changed", "private/a.md", hashLine("before")) + unitYAML("skill", "private/a.md", "kind: skill", "load_eligible: true", "action_scope: {tools: [read]}") +
			unitYAML("playbook", "private/a.md", "kind: playbook", "steps: [{id: one, uses: changed}]"),
		"private/a.md": "after",
	})
	cs := overMemory(t, newServer(t, open(t, dir, options()), mcpserver.Config{}))
	for unit, want := range map[string]string{
		"missing": integrity.CodeNotFound, "directory": integrity.CodeNotRegular, "changed": integrity.CodeMismatch,
		"playbook": trust.CodeKindRequiresGrant,
		// The server refuses this kind before it asks the catalog.
		"skill": mcpserver.CodeKindNotServable,
	} {
		var out mcpserver.UnitOutput
		call(t, cs, mcpserver.ToolGetUnit, map[string]any{"unit_id": unit}, &out)
		if out.Error == nil || out.Error.Code != want {
			t.Errorf("get_unit %s: %+v, want %s", unit, out.Error, want)
			continue
		}
		_, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "knowledge://catalog-test/" + unit})
		var rpc *jsonrpc.Error
		if !errors.As(err, &rpc) || !strings.Contains(string(rpc.Data), `"`+want+`"`) {
			t.Errorf("resources/read %s: %v, want %s", unit, err, want)
			continue
		}
		for _, text := range []string{out.Error.Message, fmt.Sprint(out.Error.Data), rpc.Message, string(rpc.Data)} {
			if strings.Contains(text, "private") || strings.Contains(text, dir) || strings.Contains(text, "no such file") {
				t.Errorf("%s: the refusal tells too much: %q", unit, text)
			}
		}
	}
}

// TestSymbolicLinks: a link inside the directory is followed, one that
// leaves it is refused, for a unit, for the manifest and for its envelope.
func TestSymbolicLinks(t *testing.T) {
	outside := writeTree(t, map[string]string{"secret.md": "secret", "knowledge.yaml": head + unitYAML("doc", "in.md")})
	dir := writeTree(t, map[string]string{
		"knowledge.yaml": head + unitYAML("inside", "inside.md") + unitYAML("outside", "outside.md") + unitYAML("through", "link/secret.md"),
		"in.md":          "in",
	})
	for link, target := range map[string]string{
		"inside.md": "in.md", "outside.md": filepath.Join(outside, "secret.md"), "link": outside,
	} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Skipf("no symbolic links here: %v", err)
		}
	}
	cs := overMemory(t, newServer(t, open(t, dir, options()), mcpserver.Config{}))
	for unit, want := range map[string]string{"inside": "", "outside": mcpserver.CodePathOutsideRoot, "through": mcpserver.CodePathOutsideRoot} {
		if content, code := getUnit(t, cs, unit); code != want || strings.Contains(content, "secret") {
			t.Errorf("%s: %q, code %q, want %q", unit, content, code, want)
		}
	}

	linked := t.TempDir()
	if err := os.Symlink(filepath.Join(outside, "knowledge.yaml"), filepath.Join(linked, "knowledge.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(context.Background(), filepath.Join(linked, "knowledge.yaml"), options()); startCode(t, err) != CodeManifestUnreadable {
		t.Errorf("a manifest outside its directory: %v", err)
	}
	// An envelope that is there and cannot be read is no "unsigned".
	if err := os.Symlink(filepath.Join(outside, "none"), filepath.Join(dir, "knowledge.yaml.sig")); err != nil {
		t.Fatal(err)
	}
	if tier := open(t, dir, options()).decision.Tier; tier != trust.TierFailed {
		t.Errorf("an unreadable envelope: tier %s", tier)
	}
}

// TestServedBytesHaveTheirHash is the property of the server: every byte it
// returns for a unit with a declared hash has that hash, for random trees,
// while the files change underneath, with concurrent sessions over both
// transports.
func TestServedBytesHaveTheirHash(t *testing.T) {
	seed := uint64(time.Now().UnixNano())
	t.Logf("seed %d", seed)
	rng := rand.New(rand.NewPCG(seed, 1))

	const units = 6
	text, original, dir := head, map[string]string{}, t.TempDir()
	for i := range units {
		id := fmt.Sprintf("u%d", i)
		original[id] = fmt.Sprintf("%s %d", id, rng.Uint64()) + strings.Repeat("y", rng.IntN(20_000))
		write(t, dir, id+".md", original[id])
		text += unitYAML(id, id+".md", hashLine(original[id]))
	}
	write(t, dir, "knowledge.yaml", text)
	srv := newServer(t, open(t, dir, options()), mcpserver.Config{})

	stop := make(chan struct{})
	var writer sync.WaitGroup
	writer.Go(func() {
		for n := 0; ; n++ {
			select {
			case <-stop:
				return
			default:
			}
			id := fmt.Sprintf("u%d", n%units)
			path := filepath.Join(dir, id+".md")
			// In place, so that a reader can see a half-written file; then the
			// original again, so that reads succeed too.
			_ = os.WriteFile(path, []byte(original[id][:n%len(original[id])]+"changed"), 0o644)
			if n%3 != 0 {
				_ = os.WriteFile(path, []byte(original[id]), 0o644)
			}
			runtime.Gosched()
		}
	})

	var readers sync.WaitGroup
	var mu sync.Mutex
	served, refused := 0, 0
	for _, connect := range transports {
		for range 3 {
			cs := connect(t, srv)
			readers.Go(func() {
				for n := range 40 {
					id := fmt.Sprintf("u%d", n%units)
					var out mcpserver.UnitOutput
					if err := callTool(cs, mcpserver.ToolGetUnit, map[string]any{"unit_id": id}, &out); err != nil {
						t.Error(err)
						return
					}
					mu.Lock()
					if out.Error != nil {
						refused++
					} else {
						served++
						r := out.Results[0]
						sum := sha256.Sum256([]byte(r.Content))
						if hex.EncodeToString(sum[:]) != sha(original[id]) || r.ContentVerified != "verified" {
							t.Errorf("%s: served %d bytes that do not have the declared hash", id, len(r.Content))
						}
					}
					mu.Unlock()
					// The search and the lists run beside the reads.
					var found mcpserver.SearchOutput
					if err := callTool(cs, mcpserver.ToolSearch, map[string]any{"query": "handbook"}, &found); err != nil || len(found.Results) == 0 {
						t.Errorf("search: %d results, %v", len(found.Results), err)
						return
					}
				}
			})
		}
	}
	readers.Wait()
	close(stop)
	writer.Wait()
	t.Logf("%d served, %d refused", served, refused)
}

// TestCancelledCallReturnsPromptly: a call returns when its context ends,
// also when every slot is taken by work that does not end.
func TestCancelledCallReturnsPromptly(t *testing.T) {
	c := open(t, writeTree(t, map[string]string{"knowledge.yaml": head + unitYAML("doc", "doc.md"), "doc.md": "doc"}), options())
	calls := map[string]func(context.Context) error{
		"Read": func(ctx context.Context) error {
			_, err := c.Read(ctx, mcpserver.UnitRef{Unit: "doc"}, 100)
			return err
		},
		"Search": func(ctx context.Context) error {
			_, err := c.Search(ctx, mcpserver.SearchRequest{Query: "doc", Now: testNow})
			return err
		},
		"Manifests": func(ctx context.Context) error { _, err := c.Manifests(ctx); return err },
		"Units":     func(ctx context.Context) error { _, err := c.Units(ctx, ""); return err },
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for name, f := range calls {
		if err := f(cancelled); !errors.Is(err, context.Canceled) {
			t.Errorf("%s with a cancelled context: %v", name, err)
		}
	}

	for range cap(c.slots) {
		c.slots <- struct{}{}
	}
	for _, name := range []string{"Read", "Search"} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		start := time.Now()
		if err := calls[name](ctx); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
			t.Errorf("%s while the catalog is busy: %v after %v", name, err, time.Since(start))
		}
		cancel()
	}

	// Work that hangs does not hold its caller, and a panic is an error.
	hang := make(chan struct{})
	defer close(hang)
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stop()
	if _, err := await(ctx, make(chan struct{}, 1), func() (int, error) { <-hang; return 0, nil }); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("await: %v", err)
	}
	if _, err := await(context.Background(), make(chan struct{}, 1), func() (int, error) { panic("x") }); err == nil {
		t.Error("await: a panic was lost")
	}
}

// TestWithdrawnUnitIsMarked (finding RD27): a unit that discovery calls
// deprecated, by its own block or that of the root, is a result with a warning.
// An operator who hides deprecated units hides it too.
func TestWithdrawnUnitIsMarked(t *testing.T) {
	const unit = "units:\n  - {id: guide, path: guide.md, intent: \"How is a login made?\", scope: global, audience: [agent]"
	for name, text := range map[string]string{
		"unit": unit + ", discovery: {verification_status: deprecated}}\n",
		"root": "discovery: {verification_status: deprecated}\n" + unit + "}\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeTree(t, map[string]string{"guide.md": "Text.\n",
				"knowledge.yaml": "kcp_version: \"0.34\"\nproject: p\nversion: 1.0.0\n" + text})
			c := open(t, dir, Options{})
			cs := overMemory(t, newServer(t, c, mcpserver.Config{}))
			marked := func(warnings []mcpserver.Warning) bool {
				return slices.ContainsFunc(warnings, func(w mcpserver.Warning) bool {
					return w.Code == mcpserver.CodeUnitDeprecated && w.UnitID == "guide"
				})
			}
			if out := search(t, cs, map[string]any{"query": "login"}); !slices.Equal(hitIDs(out), []string{"guide"}) || !marked(out.Warnings) {
				t.Errorf("search: %v, %+v", hitIDs(out), out.Warnings)
			}
			var out mcpserver.UnitOutput
			call(t, cs, mcpserver.ToolGetUnit, map[string]any{"unit_id": "guide"}, &out)
			if out.Error != nil || !marked(out.Warnings) {
				t.Errorf("get_unit: %+v", out)
			}
			hidden := overMemory(t, newServer(t, c, mcpserver.Config{NoDeprecated: true}))
			if _, code := getUnit(t, hidden, "guide"); code != mcpserver.CodeUnitNotFound {
				t.Errorf("with NoDeprecated: %q", code)
			}
		})
	}
}
