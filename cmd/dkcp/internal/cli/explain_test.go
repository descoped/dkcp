package cli

import (
	"strings"
	"testing"

	"github.com/descoped/dkcp/cmd/dkcp/internal/codes"
	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/signature"
)

func TestExplainPrintsTheEntryOfACode(t *testing.T) {
	code, out, errOut := run(t, "explain", string(diag.UnitIDPattern))
	want := "unit_id_pattern\n" +
		"  severity:  warning (error with --strict)\n" +
		"  declared:  diag (UnitIDPattern)\n" +
		"  see:       SPEC §4\n" +
		"  An id has characters outside lowercase letters, digits, dots and hyphens.\n"
	if code != ExitOK || out != want || errOut != "" {
		t.Errorf("exit %d, stderr %q\n got %q\nwant %q", code, errOut, out, want)
	}
}

// TestExplainKnowsEveryCodeACommandPrints takes codes of each package a
// command passes on, and of the commands themselves, and asks for each.
func TestExplainKnowsEveryCodeACommandPrints(t *testing.T) {
	for _, code := range []string{
		string(diag.TooLarge), string(diag.ProjectMissing), string(diag.DiagnosticsTruncated), string(diag.RumoredConfidenceCeiling),
		integrity.CodeMismatch, integrity.CodeCoversManifest, integrity.HintCRLFSuspected,
		string(signature.ReasonSignatureInvalid), string(signature.ReasonEnvelopeNotJSON), string(signature.ReasonKeyMalformed),
		CodeUsage, CodeFileUnreadable, CodeFileNotRegular, CodeFileTooLarge, CodeFileExists, CodeWriteFailed, CodeOutputInHashedUnit, CodeTimeInvalid,
		CodeManifestInvalid, CodeContentHashNotFresh, CodeUnitPathUnusable, CodeKeyFilePermissive, CodeKeyIDDiffers,
		string(signature.ReasonPublicKeyMalformed), CodeEnvelopeMissing, CodeNoKeyGiven, CodeKeyNotMatched, CodeEnvelopeNotVerified,
		CodeSharedComponentKey, CodeUnknownCode, CodePeriodInvalid, CodeSessionFailed, CodeTokenUnreadable, CodeTokenFilePermissive,
		mcpserver.CodeCatalogFailed, mcpserver.CodeDuplicateKey, mcpserver.CodeServerBusy, mcpserver.CodeExcluded,
	} {
		exit, out, errOut := run(t, "explain", code)
		if exit != ExitOK || !strings.HasPrefix(out, code+"\n") || errOut != "" {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", code, exit, out, errOut)
		}
	}
}

func TestExplainPrintsEveryEntryOfTheList(t *testing.T) {
	for _, e := range codes.All() {
		exit, out, _ := run(t, "explain", e.Code)
		if exit != ExitOK || !strings.Contains(out, e.Format()) {
			t.Errorf("%s (%s): exit %d, the entry is not in the output", e.Code, e.Package, exit)
		}
	}
}

func TestExplainACodeOfSeveralPackagesPrintsAll(t *testing.T) {
	_, out, _ := run(t, "explain", integrity.CodeMismatch)
	if strings.Count(out, "content_hash_mismatch\n") != 4 || !strings.Contains(out, "diag (ContentHashMismatch)") || !strings.Contains(out, "integrity (CodeMismatch)") || !strings.Contains(out, "mcpserver (CodeContentHashMismatch)") || !strings.Contains(out, "render (ReasonContentHashMismatch)") {
		t.Errorf("stdout %q", out)
	}
}

func TestExplainExitCodes(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		exit int
		code string
	}{
		{"1: an unknown code", []string{"no_such_code"}, ExitFindings, CodeUnknownCode},
		{"1: codes are matched exactly", []string{"Duplicate_Unit_ID"}, ExitFindings, CodeUnknownCode},
		{"1: a control character in the code is not echoed", []string{"a\x1b[2Jb"}, ExitFindings, CodeUnknownCode},
		{"2: no code", nil, ExitUsage, CodeUsage},
		{"2: two codes", []string{"too_large", "not_utf8"}, ExitUsage, CodeUsage},
	} {
		exit, out, errOut := run(t, append([]string{"explain"}, tc.args...)...)
		if exit != tc.exit || out != "" || !strings.HasSuffix(errOut, " ["+tc.code+"]\n") || strings.ContainsRune(errOut, '\x1b') {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", tc.name, exit, out, errOut)
		}
	}
}
