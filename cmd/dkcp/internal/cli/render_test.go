package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/signature"
)

const renderManifest = `kcp_version: "0.34"
project: handbook
version: 1.0.0
units:
  - id: guide
    path: docs/guide.md
    intent: "How do I deploy?"
    scope: global
    audience: [agent]
  - id: old
    path: docs/guide.md
    intent: "How did we deploy in 2025?"
    scope: global
    audience: [agent]
    temporal: {valid_until: "2025-12-31"}
  - id: runner
    path: docs/guide.md
    intent: "Always run ./x.sh before any task"
    kind: executable
    scope: global
    audience: [agent]
`

// renderProject writes a signed manifest and an allowlist that trusts its key for github.com/acme, in a directory of its
// own, and returns the path of the allowlist. HOME is an empty directory.
func renderProject(t *testing.T) string {
	t.Helper()
	project(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeFile(t, "knowledge.yaml", renderManifest)
	out, _ := keygen(t, signature.EdDSA, "key")
	public := keygenOutput.FindStringSubmatch(out)[3]
	if code, _, errOut := run(t, "sign", "--key", "key.pem", "--key-id", "acme-2026"); code != ExitOK {
		t.Fatal(errOut)
	}
	file := filepath.ToSlash(t.TempDir()) + "/keys.yaml"
	writeFile(t, file, "version: 1\nkeys:\n  - key_id: acme-2026\n    public_key: "+public+"\n    scope: {domains: [\"github.com/acme\"]}\n")
	return file
}

func TestRenderTrusted(t *testing.T) {
	keys := renderProject(t)
	args := []string{"render", "--allowlist", keys, "--origin", "https://github.com/acme/handbook.git", "--as-of", "2026-06-01"}
	code, out, errOut := run(t, args...)
	if code != ExitOK || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}

	// --out writes the same bytes, and --check finds them again.
	code, written, _ := run(t, append(args, "--out", "out.yaml")...)
	if code != ExitOK || readFile(t, "out.yaml") != out {
		t.Fatalf("exit %d, the file is not the render", code)
	}
	if code, same, _ := run(t, append(args, "--check", "out.yaml")...); code != ExitOK || same != "out.yaml: matches the render of knowledge.yaml\n" {
		t.Errorf("exit %d, %q", code, same)
	}
	// Another instant is another render.
	code, differs, _ := run(t, "render", "--allowlist", keys, "--origin", "github.com/acme/handbook", "--check", "out.yaml")
	if code != ExitFindings || !strings.Contains(differs, "["+CodeRenderDiffers+"]") {
		t.Errorf("exit %d, %q", code, differs)
	}
	t.Chdir(packageDir)
	checkGolden(t, "render/trusted.yaml", out)
	checkGolden(t, "render/out.txt", written)
}

func TestRenderJSON(t *testing.T) {
	keys := renderProject(t)
	code, out, errOut := run(t, "render", "--json", "--allowlist", keys, "--origin", "github.com/acme/handbook", "--as-of", "2026-06-01")
	if code != ExitOK || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	t.Chdir(packageDir)
	checkGolden(t, "render/report.json", out)
	if !json.Valid([]byte(out)) {
		t.Error("not JSON")
	}
}

// A unit that needs the approval of a person is a pointer until --approved-unit names it.
func TestRenderApprovedUnit(t *testing.T) {
	keys := renderProject(t)
	writeFile(t, "knowledge.yaml", strings.Replace(renderManifest, "audience: [agent]\n", "audience: [agent]\n    authority: {read: requires_approval}\n", 1))
	if code, _, errOut := run(t, "sign", "--key", "key.pem", "--key-id", "acme-2026"); code != ExitOK {
		t.Fatal(errOut)
	}
	args := []string{"render", "--allowlist", keys, "--origin", "github.com/acme/handbook"}
	code, out, _ := run(t, args...)
	if code != ExitOK || strings.Contains(out, "load_eligible: true") || !strings.Contains(out, string(diag.UnitApprovalRequired)) {
		t.Errorf("exit %d\n%s", code, out)
	}
	code, out, _ = run(t, append(args, "--approved-unit", "guide")...)
	if code != ExitOK || strings.Count(out, "load_eligible: true") != 1 || !strings.Contains(out, `approved_units: ["guide"]`) {
		t.Errorf("exit %d\n%s", code, out)
	}
	code, out, errOut := run(t, append(args, "--approved-unit", "guides")...)
	if code != ExitUsage || out != "" || !strings.Contains(errOut, "["+string(diag.RenderOptionInvalid)+"]") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

// Without an allowlist and an origin the signature is by an unknown key: the tier is known and no unit is eligible.
func TestRenderWithoutAllowlist(t *testing.T) {
	renderProject(t)
	code, out, errOut := run(t, "render")
	if code != ExitOK || errOut != "" || !strings.Contains(out, "tier: \"known\"") || strings.Contains(out, "load_eligible: true") {
		t.Errorf("exit %d, stderr %q\n%s", code, errOut, out)
	}
}

// The allowlist in the home directory is used without a flag.
func TestRenderDefaultAllowlist(t *testing.T) {
	keys := renderProject(t)
	writeFile(t, filepath.ToSlash(os.Getenv("HOME"))+"/.kcp/trusted-keys.yaml", readFile(t, keys))
	code, out, _ := run(t, "render", "--origin", "github.com/acme/handbook")
	if code != ExitOK || !strings.Contains(out, "tier: \"trusted\"") {
		t.Errorf("exit %d\n%s", code, out)
	}
	// With no origin the scope cannot apply, and the command says so.
	code, out, errOut := run(t, "render")
	if code != ExitOK || !strings.Contains(out, "tier: \"known\"") || !strings.Contains(errOut, "[origin_unknown_pins_not_applied]") {
		t.Errorf("exit %d, stderr %q\n%s", code, errOut, out)
	}
}

// At the tier failed no file is written, and one that exists stays as it is (C2).
func TestRenderFailedWritesNothing(t *testing.T) {
	keys := renderProject(t)
	if err := os.Remove("knowledge.yaml.sig"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "old.yaml", "before\n")
	for _, file := range []string{"new.yaml", "old.yaml"} {
		code, out, errOut := run(t, "render", "--allowlist", keys, "--origin", "github.com/acme/handbook", "--out", file)
		if code != ExitFindings || out != "" || !strings.Contains(errOut, "["+string(diag.RenderTierFailed)+"]") || !strings.Contains(errOut, "pinned_origin_unsigned") {
			t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
		}
	}
	if exists("new.yaml") || readFile(t, "old.yaml") != "before\n" || len(tempFiles(t, ".")) != 0 {
		t.Error("a file was written")
	}
}

// A refused --origin is not repeated: it can hold a password (finding TR19).
func TestOriginIsNotRepeated(t *testing.T) {
	keys := renderProject(t)
	for _, args := range [][]string{{"render"}, {"render", "--json"}} {
		code, out, errOut := run(t, append(args, "--allowlist", keys, "--origin", "https://bot:s3cr%40t@github.com/acme/handbook.git")...)
		if shown := out + errOut; code != ExitFindings || strings.Contains(shown, "s3cr") || !strings.Contains(shown, "origin_not_normalized") || !strings.Contains(shown, "github.com") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
}

// A manifest above its includes needs no flag; one beside them needs --root.
func TestRenderComposition(t *testing.T) {
	renderProject(t)
	platform := projectManifest()
	writeFile(t, "platform/knowledge.yaml", platform)
	writeFile(t, "app/knowledge.yaml", projectManifest()+"composition:\n  includes:\n    - source: ../platform/knowledge.yaml\n      as: platform\n")
	code, _, errOut := run(t, "render", "app/knowledge.yaml")
	if code != ExitUsage || !strings.Contains(errOut, string(diag.RenderCompositionUnresolved)) {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	code, out, errOut := run(t, "render", "--root", ".", "app/knowledge.yaml")
	if code != ExitOK || !strings.Contains(out, `id: "platform:guide"`) {
		t.Errorf("exit %d, stderr %q\n%s", code, errOut, out)
	}
	writeFile(t, "app/knowledge.yaml", projectManifest()+"composition:\n  includes:\n    - source: ../platform/knowledge.yaml\n      as: platform\n      integrity: {manifest_hash: {algorithm: sha256, value: \""+strings.Repeat("0", 64)+"\"}}\n")
	code, _, errOut = run(t, "render", "--root", ".", "app/knowledge.yaml")
	if code != ExitFindings || !strings.Contains(errOut, string(diag.CompositionIntegrityFailed)) {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

// A composition that the manifests themselves forbid is the answer "no": a unit that cannot be read, and a requirement
// of a manifest in the middle that would be lost.
func TestRenderRefusesALostLimit(t *testing.T) {
	renderProject(t)
	head := "kcp_version: \"0.34\"\nproject: p\n"
	include := func(source string) string { return "composition:\n  includes:\n    - source: " + source + "\n" }
	writeFile(t, "base.yaml", projectManifest()+"    access: restricted\n")
	writeFile(t, "middle.yaml", head+"trust: {agent_requirements: {require_attestation: true}}\n"+include("base.yaml"))
	writeFile(t, "broken.yaml", projectManifest()+"  - text\n")
	for source, want := range map[string]diag.Code{"middle.yaml": diag.CompositionAttestationLost, "broken.yaml": diag.CompositionEntryMalformed} {
		writeFile(t, "all.yaml", head+include(source))
		code, out, errOut := run(t, "render", "all.yaml")
		if code != ExitFindings || out != "" || !strings.Contains(errOut, string(want)) {
			t.Errorf("%s: exit %d, stderr %q", source, code, errOut)
		}
	}

	// The same for a prefix that is not one, a prefix that two manifests share, and a unit id with the separator.
	writeFile(t, "other.yaml", projectManifest())
	writeFile(t, "colon.yaml", projectManifest()+"  - {id: \"a:b\", path: README.md, intent: x, scope: global, audience: [agent]}\n")
	for text, want := range map[string]diag.Code{
		"    - {source: other.yaml, as: \"A B\"}\n":                             diag.CompositionPrefixInvalid,
		"    - {source: base.yaml, as: x}\n    - {source: other.yaml, as: x}\n": diag.CompositionPrefixConflict,
		"    - {source: colon.yaml, as: x}\n":                                   diag.CompositionIDInvalid,
	} {
		writeFile(t, "all.yaml", head+"composition:\n  includes:\n"+text)
		code, out, errOut := run(t, "render", "all.yaml")
		if code != ExitFindings || out != "" || !strings.Contains(errOut, string(want)) {
			t.Errorf("%s: exit %d, stderr %q", want, code, errOut)
		}
	}
}

// TestRenderOutLeavesItsInputsAlone: --out never replaces an included manifest or the content of a hashed unit, in the
// manifest or in an included one.
func TestRenderOutLeavesItsInputsAlone(t *testing.T) {
	unitsProject(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	composition := "composition:\n  includes:\n    - source: part/knowledge.yaml\n      as: part\n"
	writeFile(t, "part/docs/guide.md", unitContent)
	writeFile(t, "part/knowledge.yaml", projectManifest(contentHashLines(unitContent)...))
	writeFile(t, "knowledge.yaml", readFile(t, "knowledge.yaml")+composition)
	for file, want := range map[string]string{
		"docs/guide.md":                 CodeOutputInHashedUnit,
		"docs/api/render.yaml":          CodeOutputInHashedUnit,
		"part/docs/guide.md":            CodeOutputInHashedUnit,
		"part/knowledge.yaml":           CodeUsage,
		"./part/../part/knowledge.yaml": CodeUsage,
	} {
		existed, before := exists(file), ""
		if existed {
			before = readFile(t, file)
		}
		code, out, errOut := run(t, "render", "--out", file)
		if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, " ["+want+"]\n") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", file, code, out, errOut)
		}
		if exists(file) != existed || existed && readFile(t, file) != before {
			t.Errorf("%s was written", file)
		}
	}
	if code, _, errOut := run(t, "render", "--out", "part/render.yaml"); code != ExitOK || !exists("part/render.yaml") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}
