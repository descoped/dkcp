package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/trust"
)

var now = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

const head = "kcp_version: \"0.34\"\nproject: test\nversion: 1.0.0\n"

// unit is a unit that the task "deploy" selects, with extra fields.
func unit(id, path, fields string) string {
	return fmt.Sprintf("  - {id: %s, path: %s, intent: How to deploy, scope: project, audience: [agent], hints: {token_estimate: 10}%s}\n", id, path, fields)
}

// tree writes files to a new directory and returns a request for the task "deploy" on its knowledge.yaml.
func tree(t *testing.T, files map[string]string) Request {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return Request{Root: root, Manifest: "knowledge.yaml", Task: "deploy", Now: now}
}

func sign(t *testing.T, text string) (envelope string, key *signature.PrivateKey) {
	t.Helper()
	key, err := signature.GenerateKey(signature.EdDSA)
	if err != nil {
		t.Fatal(err)
	}
	data, err := signature.Sign([]byte(text), signature.Signer{KeyID: "k", Key: key})
	if err != nil {
		t.Fatal(err)
	}
	return string(data), key
}

func allow(t *testing.T, publicKey, scope string) trust.Allowlist {
	t.Helper()
	list, found := trust.ParseAllowlist([]byte("version: 1\nkeys:\n  - {key_id: k, public_key: " + publicKey + scope + "}\n"))
	if !list.Valid() {
		t.Fatal(found)
	}
	return list
}

func build(t *testing.T, req Request) *Result {
	t.Helper()
	res, err := Build(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// brief is a list of notes as "unit code".
func brief(notes []Note) []string {
	out := []string{}
	for _, n := range notes {
		out = append(out, strings.TrimSpace(n.Unit+" "+n.Code))
	}
	return out
}

func sources(r *Result) []string {
	out := []string{}
	for _, u := range r.Context {
		out = append(out, u.Source)
	}
	return out
}

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s = %q, want %q", what, got, want)
	}
}

// Rule: the manifest of the example shows each of its gates, and the context is in load order.
func TestExampleManifest(t *testing.T) {
	root, err := os.OpenRoot("testdata")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	res := build(t, Request{Root: root, Manifest: "knowledge.yaml", Task: "How do I deploy the service to production?", Now: now})
	same(t, "context", sources(res), []string{"release-checklist", "deploy-runbook"})
	same(t, "held back", brief(res.HeldBack), []string{"deploy-rollback content_hash_mismatch", "deploy-credentials unit_read_denied"})
	same(t, "left out", brief(res.LeftOut), []string{"local-setup not_for_strict", "on-call audience"})
	same(t, "warnings", brief(res.Warnings), nil)
	want, err := os.ReadFile("testdata/docs/deploy.md")
	if err != nil || res.Context[1].Content != string(want) {
		t.Errorf("content = %q, %v", res.Context[1].Content, err)
	}
}

// Rule: a manifest or a request that has to be refused gives a stable code and no context.
func TestRefusal(t *testing.T) {
	good := head + "units:\n" + unit("a", "a.md", "")
	envelope, key := sign(t, good)
	pinned := allow(t, key.PublicKey(), `, scope: {domains: ["github.com/acme"]}`)
	acme := trust.Origin{Value: "github.com/acme/handbook", Evidence: trust.EvidenceAsserted}
	for _, tt := range []struct {
		name  string
		files map[string]string
		edit  func(*Request)
		code  string
	}{
		{"no manifest", nil, nil, "composition_source_not_found"},
		{"a manifest outside the root", nil, func(r *Request) { r.Manifest = "../knowledge.yaml" }, "path_escapes_root"},
		{"a manifest over the size limit", map[string]string{"knowledge.yaml": good + strings.Repeat("#", 1<<20)}, nil, "too_large"},
		{"text that is no manifest", map[string]string{"knowledge.yaml": "a: [\n"}, nil, codeManifestInvalid},
		{"a manifest with a validation error", map[string]string{"knowledge.yaml": head + "units:\n  - {id: a, intent: x}\n"}, nil, codeManifestInvalid},
		{"a unit path that leaves the directory", map[string]string{"knowledge.yaml": head + "units:\n" + unit("a", "../a.md", "")}, nil, codeManifestInvalid},
		{"an error comes before the trust tier", map[string]string{"knowledge.yaml": head + "units:\n  - {id: a, intent: x}\n", "knowledge.yaml.sig": envelope}, nil, codeManifestInvalid},
		{"a signature of other bytes", map[string]string{"knowledge.yaml": good + "# changed\n", "knowledge.yaml.sig": envelope}, nil, "signature_invalid"},
		{"no signature from a pinned origin", map[string]string{"knowledge.yaml": good}, func(r *Request) { r.Allowlist, r.Origin = pinned, acme }, "pinned_origin_unsigned"},
		{"an unknown origin under an allowlist with a scope", map[string]string{"knowledge.yaml": good}, func(r *Request) { r.Allowlist = pinned }, "origin_unknown"},
		{"an include that is not there", map[string]string{"knowledge.yaml": head + "composition: {includes: [{source: ./b/knowledge.yaml}]}\nunits: []\n"}, nil, "composition_source_not_found"},
		{"a composed manifest with an error", map[string]string{
			"knowledge.yaml":   head + "composition: {includes: [{source: ./b/knowledge.yaml}]}\nunits: []\n",
			"b/knowledge.yaml": head + "units:\n  - {id: b, intent: x}\n",
		}, nil, codeManifestInvalid},
		{"a task without a word", map[string]string{"knowledge.yaml": good}, func(r *Request) { r.Task = " ?! " }, codeNoSearchTerm},
		{"a task that is too long", map[string]string{"knowledge.yaml": good}, func(r *Request) { r.Task = strings.Repeat("a", query.MaxQuestionBytes+1) }, query.CodeQuestionTooLong},
		{"no clock", map[string]string{"knowledge.yaml": good}, func(r *Request) { r.Now = time.Time{} }, query.CodeNowMissing},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := tree(t, tt.files)
			if tt.edit != nil {
				tt.edit(&req)
			}
			res, err := Build(t.Context(), req)
			var refused *Refusal
			if !errors.As(err, &refused) || refused.Code != tt.code || res != nil {
				t.Errorf("Build = %+v, %v; want the code %s", res, err, tt.code)
			}
		})
	}
}

// Rule: the refusal of a manifest that cannot be parsed names the reason, which only the parser reports.
func TestRefusalNamesTheParseError(t *testing.T) {
	_, err := Build(t.Context(), tree(t, map[string]string{"knowledge.yaml": "a: [\n"}))
	if err == nil || !strings.Contains(err.Error(), "invalid_yaml") {
		t.Errorf("err = %v", err)
	}
}

// Rule: every gate holds a selected unit back with its code. The unit "ok" beside it is served.
func TestGates(t *testing.T) {
	digest, err := integrity.Sum("sha256", []byte("other text"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, path, fields string
		edit               func(*Request)
		code               string
	}{
		{"the author denies the read", "a.md", ", authority: {read: denied}", func(r *Request) { r.Approved = []string{"a"} }, "unit_read_denied"},
		{"a person must approve", "a.md", ", authority: {read: requires_approval}", nil, "unit_approval_required"},
		{"a person approved", "a.md", ", authority: {read: requires_approval}", func(r *Request) { r.Approved = []string{"a"} }, ""},
		{"a restriction", "a.md", ", compliance: {restrictions: [no-external-llm]}", nil, "unit_restriction_not_cleared"},
		{"a restriction that is respected", "a.md", ", compliance: {restrictions: [no-external-llm]}", func(r *Request) { r.Respected = []string{"no-external-llm"} }, ""},
		{"restricted access", "a.md", ", access: restricted", nil, codeRestricted},
		{"a skill", "a.md", ", kind: skill, load_eligible: true, action_scope: {tools: [read]}", nil, codeKindNotServable},
		{"a service", "a.md", ", kind: service", nil, trust.CodeKindNeverServed},
		{"another content hash", "a.md", ", content_hash: {algorithm: sha256, value: " + digest.Value + "}", nil, integrity.CodeMismatch},
		{"the manifest under another name", "handbook.yaml", "", func(r *Request) { r.Manifest = "handbook.yaml" }, trust.CodeUnitNamesManifest},
		{"a missing file", "none.md", "", nil, integrity.CodeNotFound},
		{"a link out of the root", "link.md", "", nil, integrity.CodeEscapesRoot},
		{"bytes that are not text", "binary", "", nil, codeNotText},
		{"no room for the content", "a.md", "", func(r *Request) { r.MaxBytes = 7 }, integrity.CodeTooLarge},
		{"no room at all", "a.md", "", func(r *Request) { r.MaxBytes = 2 }, integrity.CodeTooLarge},
	} {
		t.Run(tt.name, func(t *testing.T) {
			text := head + "units:\n" + unit("ok", "ok.md", "") + unit("a", tt.path, tt.fields)
			req := tree(t, map[string]string{
				"knowledge.yaml": text, "handbook.yaml": text, "ok.md": "ok", "a.md": "the text of a", "binary": "\xff\xfe",
			})
			if tt.path == "link.md" {
				outside := filepath.Join(t.TempDir(), "secret.md")
				if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, filepath.Join(req.Root.Name(), "link.md")); err != nil {
					t.Skipf("cannot create a symbolic link here: %v", err)
				}
			}
			if tt.edit != nil {
				tt.edit(&req)
			}
			res := build(t, req)
			context, held := []string{"ok", "a"}, []string{}
			if tt.code != "" {
				context, held = []string{"ok"}, []string{"a " + tt.code}
			}
			same(t, "context", sources(res), context)
			same(t, "held back", brief(res.HeldBack), held)
		})
	}
}

// Rule: a skill is held back in a trusted manifest too, where the trust package serves one that has a grant.
func TestSkillOfATrustedManifest(t *testing.T) {
	text := head + "units:\n" + unit("a", "a.md", ", kind: skill, load_eligible: true, action_scope: {tools: [read]}")
	envelope, key := sign(t, text)
	req := tree(t, map[string]string{"knowledge.yaml": text, "knowledge.yaml.sig": envelope, "a.md": "a"})
	req.Allowlist = allow(t, key.PublicKey(), "")
	res := build(t, req)
	if res.Tier != trust.TierTrusted {
		t.Fatalf("tier = %s", res.Tier)
	}
	same(t, "held back", brief(res.HeldBack), []string{"a " + codeKindNotServable})
}

// Rule: a unit of an included manifest is read beside the manifest that wrote its path, and the trust tier covers it
// only through a manifest_hash.
func TestIncludedUnits(t *testing.T) {
	shared := head + "units:\n" + unit("b", "b.md", "")
	digest, err := integrity.Sum("sha256", []byte(shared))
	if err != nil {
		t.Fatal(err)
	}
	pin := ", integrity: {manifest_hash: {algorithm: sha256, value: " + digest.Value + "}}"
	for _, tt := range []struct {
		name, pin             string
		known                 bool
		context, held, warned []string
	}{
		{"trusted with a hash", pin, false, []string{"b", "a"}, []string{}, []string{}},
		{"trusted without a hash", "", false, []string{"a"}, []string{"b unit_include_unverified"}, []string{}},
		{"known without a hash", "", true, []string{"b", "a"}, []string{}, []string{"b " + codeSourceTrustLower}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			text := head + "composition: {includes: [{source: ../shared/knowledge.yaml" + tt.pin + "}]}\nunits:\n" + unit("a", "a.md", "")
			envelope, key := sign(t, text)
			req := tree(t, map[string]string{
				"app/knowledge.yaml": text, "app/knowledge.yaml.sig": envelope, "app/a.md": "a",
				"shared/knowledge.yaml": shared, "shared/b.md": "b",
			})
			req.Manifest = "app/knowledge.yaml"
			if !tt.known {
				req.Allowlist = allow(t, key.PublicKey(), "")
			}
			res := build(t, req)
			same(t, "context", sources(res), tt.context)
			same(t, "held back", brief(res.HeldBack), tt.held)
			warned := slices.DeleteFunc(brief(res.Warnings), func(s string) bool { return !strings.HasSuffix(s, codeSourceTrustLower) })
			same(t, "warnings", warned, tt.warned)
		})
	}
}

// Rule: the limit and the token budget hold, also for a unit that declares no size, and zero means the default.
func TestLimits(t *testing.T) {
	var units strings.Builder
	files := map[string]string{}
	for i := range defaultLimit + 1 {
		id := fmt.Sprintf("u%d", i)
		units.WriteString(unit(id, id+".md", ""))
		files[id+".md"] = id
	}
	files["knowledge.yaml"] = head + "units:\n  - {id: none, path: u0.md, intent: How to deploy, scope: project, audience: [agent]}\n" + units.String()
	req := tree(t, files)
	res := build(t, req)
	same(t, "context", sources(res), []string{"u0", "u1", "u2", "u3", "u4"})
	same(t, "left out", brief(res.LeftOut), []string{"none estimate_missing", "u5 limit"})
	req.TokenBudget = 15
	res = build(t, req)
	same(t, "context", sources(res), []string{"u0"})
	req.TokenBudget, req.MaxBytes = 0, 4
	res = build(t, req)
	same(t, "context", sources(res), []string{"u0", "u1"})
	same(t, "held back", brief(res.HeldBack), []string{"u2 content_too_large", "u3 content_too_large", "u4 content_too_large"})
}

// Rule: under a sensitivity ceiling a unit above it and a unit that declares no level are left out.
func TestSensitivityCeiling(t *testing.T) {
	req := tree(t, map[string]string{"a.md": "a", "knowledge.yaml": head + "units:\n" +
		unit("a", "a.md", ", sensitivity: internal") + unit("b", "a.md", ", sensitivity: confidential") + unit("c", "a.md", "")})
	req.SensitivityMax = "internal"
	res := build(t, req)
	same(t, "context", sources(res), []string{"a"})
	same(t, "left out", brief(res.LeftOut), []string{"b sensitivity", "c sensitivity_unknown"})
}

// Rule: what does not hold a unit back and matters to the host is a warning.
func TestWarnings(t *testing.T) {
	req := tree(t, map[string]string{"a.md": "a", "b.md": "b", "knowledge.yaml": head +
		"manifests: [{id: other, url: \"https://example.com/knowledge.yaml\"}]\nunits:\n" +
		unit("a", "a.md", ", not_for: [\"How to deploy a database\"]") + unit("b", "b.md", ", compliance: {restrictions: [no-ai-training]}")})
	res := build(t, req)
	same(t, "context", sources(res), []string{"b", "a"})
	same(t, "warnings", brief(res.Warnings), []string{"federation_scope_local", "a " + codeNotForMatch, "b " + codeRestrictionsApply})
}

// Rule: a cancelled run gives no context.
func TestCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if res, err := Build(ctx, tree(t, nil)); !errors.Is(err, context.Canceled) || res != nil {
		t.Errorf("Build = %v, %v", res, err)
	}
}

// Rule: context.go can be copied into another module, so it imports no internal package.
func TestContextUsesPublicPackagesOnly(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "context.go", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range file.Imports {
		if strings.Contains(spec.Path.Value, "/internal/") {
			t.Errorf("context.go imports %s", spec.Path.Value)
		}
	}
}

// home makes dir the home directory of the test, on every system.
func home(t *testing.T, dir string) {
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}

// command runs the program.
func command(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errs bytes.Buffer
	code = run(t.Context(), args, now, &out, &errs)
	return code, out.String(), errs.String()
}

// Rule: the program prints the same result as text and as JSON.
func TestOutput(t *testing.T) {
	home(t, t.TempDir())
	args := []string{"-manifest", "testdata/knowledge.yaml", "-task", "deploy to production"}
	code, out, errs := command(t, args...)
	if code != 0 || errs != "" || !strings.Contains(out, "\n  | # Deploy to production\n") || !strings.Contains(out, "content_hash_mismatch") {
		t.Errorf("text: %d, %s%s", code, out, errs)
	}
	code, out, errs = command(t, append(args, "-json")...)
	var res Result
	if err := json.Unmarshal([]byte(out), &res); code != 0 || errs != "" || err != nil || len(res.Context) != 2 || len(res.HeldBack) != 2 {
		t.Errorf("JSON: %d, %v, %s%s", code, err, out, errs)
	}
}

// Rule: text of the publisher cannot control the terminal.
func TestTextIsPrintable(t *testing.T) {
	out := text(&Result{Context: []Untrusted{{"a\x1b[2J", "one\x1b[2J\rtwo\u202e\nheld back:"}}, HeldBack: []Note{{"a\n", "code", "x\x1b"}}})
	if strings.ContainsAny(out, "\x1b\r\u202e") || !strings.Contains(out, "  | held back:\n") {
		t.Errorf("text = %q", out)
	}
}

// Rule: an allowlist that was named has to exist, and the one in ~/.kcp counts when none is named.
func TestAllowlistFile(t *testing.T) {
	dir := t.TempDir()
	home(t, dir)
	args := []string{"-manifest", "testdata/knowledge.yaml", "-task", "deploy"}
	if code, _, errs := command(t, append(args, "-allowlist", filepath.Join(dir, "none.yaml"))...); code != 1 || errs == "" {
		t.Errorf("a named file that is not there: %d, %s", code, errs)
	}
	_, key := sign(t, "x")
	list := "version: 1\nkeys:\n  - {key_id: k, public_key: " + key.PublicKey() + ", scope: {domains: [\"github.com/acme\"]}}\n"
	if err := errors.Join(os.Mkdir(filepath.Join(dir, ".kcp"), 0o755), os.WriteFile(filepath.Join(dir, ".kcp", trust.AllowlistFileName), []byte(list), 0o644)); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := command(t, append(args, "-origin", "github.com/acme/handbook")...); code != 1 || !strings.Contains(errs, "pinned_origin_unsigned") {
		t.Errorf("a pin of the default file: %d, %s", code, errs)
	}
}
