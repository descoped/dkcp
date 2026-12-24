package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/cmd/dkcp/internal/catalog"
	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/cmd/dkcp/internal/usage"
)

// servedManifest is served by the real catalog. Its units are those the
// session of these tests asks for.
const servedManifest = `kcp_version: "0.34"
project: cli-test
version: 1.0.0
updated: "2026-06-01"
units:
  - {id: for-agents, path: a.md, intent: "What do agents do?", scope: global, audience: [agent], triggers: [agents]}
  - {id: for-people, path: p.md, intent: "What do people do?", scope: global, audience: [human], triggers: [people]}
`

// manifestTree writes the manifest and its files, and gives the test a home
// directory of its own.
func manifestTree(t *testing.T, manifest string) (path, home string) {
	t.Helper()
	dir, home := t.TempDir(), t.TempDir()
	setHome(t, home)
	t.Setenv(usage.EnvPath, "")
	for name, text := range map[string]string{"knowledge.yaml": manifest, "a.md": "content for agents", "p.md": "content for people"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "knowledge.yaml"), home
}

func TestMCPServesARealManifest(t *testing.T) {
	path, home := manifestTree(t, servedManifest)
	code, out, errOut := runSession(t, 3, "mcp", "--agent-only", path)
	if code != ExitOK || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if !strings.Contains(out, "content for agents") || !strings.Contains(out, `"tier":"unsigned"`) ||
		strings.Contains(out, "content for people") || !strings.Contains(out, mcpserver.CodeUnitNotFound) {
		t.Errorf("stdout %s", out)
	}
	// Off by default: nothing is written to the home directory.
	if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
		t.Errorf("the home directory has %v, %v", entries, err)
	}
}

func TestMCPRefusesABadManifest(t *testing.T) {
	path, home := manifestTree(t, servedManifest)
	dir := filepath.Dir(path)
	hostile := strings.Replace(servedManifest, "project: cli-test", `project: cli-test
"\e]0;title\a": 1`, 1) + "  - {id: \"\\e[2J\", path: ../x.md}\n"
	for name, text := range map[string]string{"hostile.yaml": hostile, "signed.yaml": servedManifest, "signed.yaml.sig": "{}"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(home, "linked-keys.yaml")
	if err := errors.Join(os.WriteFile(filepath.Join(dir, "keys.yaml"), []byte("version: \"1\"\nkeys: []\n"), 0o644),
		os.Symlink(filepath.Join(dir, "keys.yaml"), link)); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		args []string
		exit int
		want string
	}{
		{"validation errors", []string{filepath.Join(dir, "hostile.yaml")}, ExitFindings, catalog.CodeManifestInvalid},
		{"a failed tier", []string{filepath.Join(dir, "signed.yaml")}, ExitFindings, mcpserver.CodeManifestRefused},
		{"below trusted", []string{path, "--require-trusted"}, ExitFindings, mcpserver.CodeManifestUntrusted},
		{"no file", []string{filepath.Join(dir, "none.yaml")}, ExitUsage, catalog.CodeManifestNotFound},
		{"no allowlist", []string{path, "--allowlist", filepath.Join(home, "none.yaml")}, ExitUsage, catalog.CodeAllowlistNotFound},
		{"an allowlist beside the manifest", []string{path, "--allowlist", filepath.Join(filepath.Dir(path), "keys.yaml")}, ExitUsage, CodeAllowlistInManifestTree},
		{"an allowlist that links into the tree", []string{path, "--allowlist", link}, ExitUsage, CodeAllowlistInManifestTree},
		{"an unknown scorer", []string{path, "--scorer", "best"}, ExitUsage, "scorer_unknown"},
		{"the scorer that sends the question away", []string{path, "--scorer", "hybrid"}, ExitUsage, "scorer_unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errOut := run(t, append([]string{"mcp"}, tt.args...)...)
			if code != tt.exit || out != "" || !strings.Contains(errOut, tt.want) {
				t.Errorf("code %d, stdout %q, stderr %q; want %d and %s", code, out, errOut, tt.exit, tt.want)
			}
			if strings.ContainsAny(errOut, "\x1b\x07") {
				t.Errorf("a control character of the manifest is on standard error: %q", errOut)
			}
		})
	}
}

// TestMCPOperatorStatements: the flags with which the operator states an
// approval and a respected restriction. A name that fits nothing is a warning,
// because the unit that was meant stays refused.
func TestMCPOperatorStatements(t *testing.T) {
	limited := strings.Replace(servedManifest, "triggers: [agents]",
		"triggers: [agents], authority: {read: requires_approval}, compliance: {restrictions: [no-external-llm, no-logging]}", 1)
	for name, tt := range map[string]struct {
		args           []string
		served         bool
		code, reported string
	}{
		"nothing stated":        {nil, false, "unit_approval_required", ""},
		"approved":              {[]string{"--approved-unit", "for-agents"}, false, "unit_restriction_not_cleared", ""},
		"one restriction":       {[]string{"--approved-unit", "for-agents", "--respects-restriction", "no-logging"}, false, "unit_restriction_not_cleared", ""},
		"all stated":            {[]string{"--approved-unit", "for-agents", "--respects-restriction", "no-logging", "--respects-restriction", "no-external-llm"}, true, "", ""},
		"another unit":          {[]string{"--approved-unit", "for-agent"}, false, "unit_approval_required", "the approved unit id does not match a served unit"},
		"no such restriction":   {[]string{"--respects-restriction", "no-loging"}, false, "unit_approval_required", "not defined by the KCP specification"},
		"only the restrictions": {[]string{"--respects-restriction", "no-logging", "--respects-restriction", "no-external-llm"}, false, "unit_approval_required", ""},
	} {
		t.Run(name, func(t *testing.T) {
			path, _ := manifestTree(t, limited)
			code, out, errOut := runSession(t, 3, append([]string{"mcp", path}, tt.args...)...)
			if code != ExitOK || strings.Contains(out, "content for agents") != tt.served || !strings.Contains(out, tt.code) {
				t.Errorf("code %d, stdout %s", code, out)
			}
			if (errOut == "") != (tt.reported == "") || !strings.Contains(errOut, tt.reported) {
				t.Errorf("stderr %q, want %q", errOut, tt.reported)
			}
		})
	}
	path, _ := manifestTree(t, limited)
	for _, args := range [][]string{{"--approved-unit", ""}, {"--respects-restriction", ""}, {"--respects-restriction", "human-approval-required"}} {
		code, out, errOut := run(t, append([]string{"mcp", path}, args...)...)
		if code != ExitUsage || out != "" || !strings.Contains(errOut, "["+mcpserver.CodeConfigInvalid+"]") {
			t.Errorf("%q: code %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
}

// TestMCPOriginForms: --origin takes the URL of the remote as well as the
// normal form of an origin, as render does.
func TestMCPOriginForms(t *testing.T) {
	keys := renderProject(t)
	for origin, want := range map[string]int{
		"github.com/acme/handbook":             ExitOK,
		"https://github.com/acme/handbook.git": ExitOK,
		"git@github.com:acme/handbook.git":     ExitOK,
		"github.com/other/handbook":            ExitFindings,
		"https://github.com/other/handbook":    ExitFindings,
	} {
		code, _, errOut := runSession(t, 3, "mcp", "--require-trusted", "--allowlist", keys, "--origin", origin, "knowledge.yaml")
		if code != want {
			t.Errorf("%s: code %d, want %d, stderr %q", origin, code, want, errOut)
		}
	}
}

// TestMCPWarnsWhatIsNotServed: a federation is named at the start.
func TestMCPWarnsWhatIsNotServed(t *testing.T) {
	path, _ := manifestTree(t, strings.Replace(servedManifest, "units:", "manifests:\n  - {id: other, url: \"https://example.org/knowledge.yaml\"}\nunits:", 1))
	code, _, errOut := runSession(t, 3, "mcp", path)
	if code != ExitOK || !strings.Contains(errOut, "dkcp mcp: warning: ") || !strings.HasSuffix(errOut, " ["+catalog.CodeFederationNotResolved+"]\n") {
		t.Errorf("code %d, stderr %q", code, errOut)
	}
}

// TestMCPFederationScope: --federation-scope declared serves the declared
// manifests from their mirrors, and an empty or unknown value is an error.
func TestMCPFederationScope(t *testing.T) {
	const searching = `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"search_knowledge","arguments":{"query":"remote"}}}` + "\n"
	path, _ := manifestTree(t, strings.Replace(servedManifest, "units:", "manifests:\n  - {id: other, url: \"https://example.org/knowledge.yaml\", local_mirror: other.yaml}\n"+
		"  - {id: absent, url: \"https://example.net/knowledge.yaml\"}\nunits:", 1))
	mirror := strings.Replace(strings.Replace(servedManifest, "for-agents", "remote", 1), "for-people", "remote-people", 1)
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "other.yaml"), []byte(mirror), 0o644); err != nil {
		t.Fatal(err)
	}
	for value, want := range map[string]struct {
		found   bool
		warning string
	}{"declared": {true, "not_fetched"}, "local": {false, catalog.CodeFederationNotResolved}} {
		code, out, errOut := runSessionWith(t, session+searching, 4, "mcp", "--federation-scope", value, path)
		if code != ExitOK || strings.Contains(out, `"source_manifest":"other"`) != want.found ||
			strings.Contains(out, "federation_scope_partial") != want.found || !strings.HasSuffix(errOut, " ["+want.warning+"]\n") {
			t.Errorf("%s: code %d, stdout %s, stderr %q", value, code, out, errOut)
		}
	}
	for _, value := range []string{"", "all", "Declared"} {
		code, out, errOut := run(t, "mcp", "--federation-scope", value, path)
		if code != ExitUsage || out != "" || !strings.Contains(errOut, "--federation-scope") || !strings.Contains(errOut, "["+CodeUsage+"]") {
			t.Errorf("%q: code %d, stdout %q, stderr %q", value, code, out, errOut)
		}
	}
}

// TestMCPUsageLog: the log is on with the flag or the variable, stores no
// query text unless told to, and is what dkcp stats reads.
func TestMCPUsageLog(t *testing.T) {
	const searching = `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"search_knowledge","arguments":{"query":"agents secretword"}}}` + "\n"
	for _, tt := range []struct {
		name   string
		args   []string
		env    bool
		stored bool
		text   bool
	}{
		{"the flag", []string{"--usage-log"}, false, true, false},
		{"the variable", nil, true, true, false},
		{"the flag turns the variable off", []string{"--usage-log=false"}, true, false, false},
		{"with the text", []string{"--usage-log", "--usage-log-text"}, false, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path, home := manifestTree(t, servedManifest)
			db := filepath.Join(home, ".kcp", "usage.db")
			if tt.env {
				db = filepath.Join(home, "elsewhere.db")
				t.Setenv(usage.EnvPath, db)
			}
			code, _, errOut := runSessionWith(t, session+searching, 4, append([]string{"mcp", path}, tt.args...)...)
			if code != ExitOK || errOut != "" {
				t.Fatalf("code %d, stderr %q", code, errOut)
			}
			if _, err := os.Stat(db); (err == nil) != tt.stored {
				t.Fatalf("the database: %v, want stored %v", err, tt.stored)
			}
			if !tt.stored {
				return
			}
			stats, err := usage.ReadStats(context.Background(), db, usage.StatsQuery{Since: time.Now().Add(-time.Hour)})
			if err != nil {
				t.Fatal(err)
			}
			_, report, _ := run(t, "stats", "--db", db)
			if strings.Contains(report, "secretword") != tt.text {
				t.Errorf("query text in the report: want %v\n%s", tt.text, report)
			}
			if stats.TotalSearches != 1 || stats.TotalGets != 2 {
				t.Errorf("stats %+v", stats)
			}
		})
	}
}

// TestMCPServesWithoutAUsageLogThatFails: a log that cannot be opened is a
// warning.
func TestMCPServesWithoutAUsageLogThatFails(t *testing.T) {
	path, home := manifestTree(t, servedManifest)
	t.Setenv(usage.EnvPath, home) // a directory is no database
	code, out, errOut := runSession(t, 3, "mcp", path)
	if code != ExitOK || !strings.Contains(out, "content for agents") || !strings.Contains(errOut, "the usage log is disabled") {
		t.Errorf("code %d, stdout %s, stderr %q", code, out, errOut)
	}
}
