package catalog

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
)

// TestChangedManifestIsReportedOnce: the catalog serves the version it judged
// until it is opened again. A change is logged at the next request, once, and
// a file that is only written again with the same bytes has not changed.
func TestChangedManifestIsReportedOnce(t *testing.T) {
	first := head + unitYAML("doc", "doc.md", hashLine("doc")) + unitYAML("plain", "plain.md")
	dir := writeTree(t, map[string]string{"knowledge.yaml": first, "doc.md": "doc", "plain.md": "one"})
	var log logBuffer
	opts := options()
	opts.Logger = log.logger()
	opts.Allowlist, opts.AllowlistOptional = filepath.Join(t.TempDir(), "trusted-keys.yaml"), true
	c := open(t, dir, opts)
	read := func(unit string) string {
		content, err := c.Read(context.Background(), mcpserver.UnitRef{Unit: unit}, 100)
		if err != nil {
			return codeOf(err)
		}
		return string(content.Data)
	}

	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "knowledge.yaml"), later, later); err != nil {
		t.Fatal(err)
	}
	if got := read("doc"); got != "doc" || log.String() != "" {
		t.Fatalf("the same bytes: read %q, log %q", got, log.String())
	}

	// The new manifest renames the unit and declares another hash.
	write(t, dir, "knowledge.yaml", head+unitYAML("renamed", "doc.md", hashLine("new doc")))
	write(t, dir, "plain.md", "two")
	if got := read("doc"); got != "doc" {
		t.Errorf("the judged version: %q", got)
	}
	write(t, dir, "doc.md", "new doc")
	if got := read("doc"); got != "content_hash_mismatch" {
		t.Errorf("bytes that no longer match: %q", got)
	}
	if got := read("plain"); got != "two" {
		t.Errorf("a unit without a hash has the bytes of its file: %q", got)
	}
	if got := read("renamed"); got != "unit_missing" {
		t.Errorf("a unit of the new version: %q", got)
	}
	write(t, dir, "knowledge.yaml.sig", "{}")
	write(t, filepath.Dir(opts.Allowlist), filepath.Base(opts.Allowlist), "keys: []\n")
	for range 3 {
		if _, err := c.Search(context.Background(), mcpserver.SearchRequest{Query: "doc", Now: testNow}); err != nil {
			t.Fatal(err)
		}
	}
	for _, code := range []string{CodeManifestChanged, CodeEnvelopeChanged, CodeAllowlistChanged} {
		if n := strings.Count(log.String(), "code="+code); n != 1 {
			t.Errorf("%s is logged %d times, want once:\n%s", code, n, log.String())
		}
	}

	// A restart serves the new version; its envelope is no envelope.
	if err := os.Remove(filepath.Join(dir, "knowledge.yaml.sig")); err != nil {
		t.Fatal(err)
	}
	c = open(t, dir, options())
	if got := read("renamed"); got != "new doc" {
		t.Errorf("after a restart: %q", got)
	}
}
