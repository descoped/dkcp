package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/cmd/dkcp/internal/truststate"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/trust"
)

// signVersion signs the manifest of renderProject with another version.
func signVersion(t *testing.T, version string) (manifest string) {
	t.Helper()
	manifest = strings.Replace(renderManifest, "version: 1.0.0", "version: "+version, 1)
	writeFile(t, "knowledge.yaml", manifest)
	if exists("knowledge.yaml.sig") {
		if err := os.Remove("knowledge.yaml.sig"); err != nil {
			t.Fatal(err)
		}
	}
	if code, _, errOut := run(t, "sign", "--key", "key.pem", "--key-id", "acme-2026"); code != ExitOK {
		t.Fatal(errOut)
	}
	return manifest
}

// TestRenderRollbackIsOptIn: without the flag an older manifest is rendered as before, the report says that the check
// is off, and nothing is written to the home directory.
func TestRenderRollbackIsOptIn(t *testing.T) {
	keys := renderProject(t)
	for _, version := range []string{"2.0.0", "1.0.0"} {
		signVersion(t, version)
		code, out, errOut := run(t, "render", "--json", "--allowlist", keys, "--origin", handbook)
		if code != ExitOK || errOut != "" || !strings.Contains(out, `"rollback": "off"`) {
			t.Errorf("exit %d, stderr %q\n%s", code, errOut, out)
		}
	}
	if files := homeFiles(t); len(files) != 0 {
		t.Errorf("the home directory has %v", files)
	}
}

// TestRenderRollback: the first run says that it had nothing to compare with, a newer manifest is taken, an older one
// is refused with the way to accept it, and accepting it needs the digest of these bytes.
func TestRenderRollback(t *testing.T) {
	keys := renderProject(t)
	args := []string{"render", "--rollback-check", "--allowlist", keys, "--origin", handbook}
	signVersion(t, "1.0.0")
	code, first, errOut := run(t, args...)
	if code != ExitOK || !strings.Contains(errOut, "["+string(truststate.CodeCreated)+"]") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	// The check is about the reader's own history, so the render does not depend on it.
	if _, without, _ := run(t, "render", "--allowlist", keys, "--origin", handbook); without != first {
		t.Error("the check changed the render")
	}
	signVersion(t, "2.0.0")
	if code, _, errOut := run(t, args...); code != ExitOK || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	older := signVersion(t, "1.0.0")
	code, out, errOut := run(t, append(args, "--out", "out.yaml")...)
	accept := "--accept-rollback sha256:" + sha256Hex(older)
	if code != ExitFindings || out != "" || exists("out.yaml") {
		t.Errorf("exit %d, stdout %q", code, out)
	}
	for _, want := range []string{string(trust.ReasonRollbackSuspected), "version 2.0.0", "version 1.0.0", "--origin " + handbook, accept, "[" + string(diag.RenderTierFailed) + "]"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr lacks %q: %s", want, errOut)
		}
	}

	code, _, errOut = run(t, append(args, "--accept-rollback", "sha256:"+strings.Repeat("0", 64))...)
	if code != ExitFindings || !strings.Contains(errOut, "["+CodeRollbackAcceptMismatch+"]") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	if code, _, _ := run(t, args...); code != ExitFindings {
		t.Errorf("exit %d: a digest that does not match accepted something", code)
	}
	if code, _, errOut := run(t, append(args, "--accept-rollback", "sha256:"+sha256Hex(older))...); code != ExitOK || errOut != "" {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	if code, _, errOut := run(t, args...); code != ExitOK || errOut != "" {
		t.Errorf("exit %d, stderr %q: the older manifest was not remembered", code, errOut)
	}
}

// TestRollbackVariable: the variable turns the check on and names the file, and the flag turns it off again.
func TestRollbackVariable(t *testing.T) {
	keys := renderProject(t)
	state := filepath.Join(t.TempDir(), "state.db")
	t.Setenv(truststate.EnvPath, state)
	args := []string{"render", "--json", "--allowlist", keys, "--origin", handbook}
	if code, out, _ := run(t, append(args, "--rollback-check=false")...); code != ExitOK || !strings.Contains(out, `"rollback": "off"`) || exists(state) {
		t.Errorf("exit %d\n%s", code, out)
	}
	for _, want := range []string{"first_seen", "not_older"} {
		if code, out, _ := run(t, args...); code != ExitOK || !strings.Contains(out, `"rollback": "`+want+`"`) {
			t.Errorf("exit %d, want %s\n%s", code, want, out)
		}
	}
	if files := homeFiles(t); len(files) != 0 || !exists(state) {
		t.Errorf("the home directory has %v", files)
	}
}

// TestRenderSaysWhenRollbackIsNotChecked: without an origin, and for an unsigned manifest, the check that was asked
// for is reported as not made, and writes nothing.
func TestRenderSaysWhenRollbackIsNotChecked(t *testing.T) {
	renderProject(t)
	for _, name := range []string{"no origin", "unsigned"} {
		if name == "unsigned" {
			if err := os.Remove("knowledge.yaml.sig"); err != nil {
				t.Fatal(err)
			}
		}
		code, out, _ := run(t, "render", "--json", "--rollback-check")
		var report renderReport
		if err := json.Unmarshal([]byte(out), &report); err != nil || code != ExitOK || report.Trust.Rollback != string(trust.RecencyNotChecked) {
			t.Fatalf("%s: %v, exit %d, rollback %q", name, err, code, report.Trust.Rollback)
		}
		if len(report.Warnings) != 1 || report.Warnings[0].Code != trust.WarningRollbackNotChecked {
			t.Errorf("%s: warnings %+v", name, report.Warnings)
		}
	}
	if files := homeFiles(t); len(files) != 0 {
		t.Errorf("the home directory has %v", files)
	}
}

// TestMCPRollback: the server and the render share one state. The server does not start for an older manifest, nor
// when the state cannot be used.
func TestMCPRollback(t *testing.T) {
	keys := renderProject(t)
	signVersion(t, "2.0.0")
	if code, _, errOut := run(t, "render", "--rollback-check", "--allowlist", keys, "--origin", handbook); code != ExitOK {
		t.Fatal(errOut)
	}
	args := []string{"mcp", "--rollback-check", "--allowlist", keys, "--origin", handbook, "knowledge.yaml"}
	if code, _, errOut := runSession(t, 3, args...); code != ExitOK || strings.Contains(errOut, "rollback") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	older := signVersion(t, "1.0.0")
	code, out, errOut := run(t, args...)
	if code != ExitFindings || out != "" || !strings.Contains(errOut, "["+mcpserver.CodeManifestRefused+"]") ||
		!strings.Contains(errOut, "["+string(trust.ReasonRollbackSuspected)+"]") || !strings.Contains(errOut, "sha256:"+sha256Hex(older)) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if code, _, _ := runSession(t, 3, "mcp", "--allowlist", keys, "--origin", handbook, "knowledge.yaml"); code != ExitOK {
		t.Errorf("exit %d: the check is not off by default", code)
	}
	writeFile(t, filepath.Join(os.Getenv("HOME"), ".kcp", truststate.FileName), "damaged")
	if code, out, errOut := run(t, args...); code != ExitUsage || out != "" || !strings.Contains(errOut, "["+string(truststate.CodeDamaged)+"]") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	t.Setenv(truststate.EnvPath, "relative.db")
	if code, _, errOut := run(t, args...); code != ExitUsage || !strings.Contains(errOut, "["+string(truststate.CodeUnusable)+"]") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}
