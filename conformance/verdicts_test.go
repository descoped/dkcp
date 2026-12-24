package conformance_test

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/validate"
)

var update = flag.Bool("update", false, "rewrite the golden files with the current verdicts")

// corpusDir is the vendored copy of upstream's own manifests: the root
// manifest of the specification repository and its examples.
const corpusDir = "../testdata/corpus/upstream"

// TestCorpusVerdicts reads every knowledge.yaml of the upstream corpus and
// compares the verdict with the golden file. These are manifests written by
// the authors of the specification, so a verdict of "invalid" or "refused"
// is either a finding about the specification or a defect here; the golden
// file makes each one a decision that shows up in review.
//
// Run with -update to accept new verdicts.
func TestCorpusVerdicts(t *testing.T) {
	files := walk(t, corpusDir, func(path string) bool {
		return filepath.Base(path) == "knowledge.yaml"
	})
	if len(files) == 0 {
		t.Fatal("no knowledge.yaml found under " + corpusDir)
	}
	compareGolden(t, "testdata/corpus-verdicts.golden", verdicts(t, corpusDir, files))
}

// TestFixtureVerdicts records the verdict and the diagnostic codes for every
// fixture of upstream's validation families, the ten without an expected
// file included. The conformance runner only looks at valid, counts and
// values; this pins the reason, so that a fixture cannot start to pass or
// fail for a different rule without the change being seen.
func TestFixtureVerdicts(t *testing.T) {
	files := walk(t, fixturesDir, func(path string) bool {
		rel, _ := filepath.Rel(fixturesDir, path)
		// The serving family holds signed manifests with their envelopes,
		// judged by the serving runner.
		return strings.HasSuffix(path, ".yaml") && !strings.HasPrefix(filepath.ToSlash(rel), "serving/")
	})
	compareGolden(t, "testdata/fixture-verdicts.golden", verdicts(t, fixturesDir, files))
}

func walk(t *testing.T, root string, keep func(path string) bool) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && keep(path) {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	return files
}

// verdicts renders one block per file: the verdict, then one line per
// severity with the codes found and how often.
func verdicts(t *testing.T, root string, files []string) string {
	t.Helper()
	var b strings.Builder
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(root, path)
		m, diags := manifest.Parse(data, document.Limits{})
		verdict := "valid"
		if m == nil || diag.HasErrors(diags) {
			// The file is refused before validation: the reader or the model
			// found an error.
			verdict = "refused"
		} else {
			diags = append(diags, validate.Validate(m, validate.Options{})...)
			if diag.HasErrors(diags) {
				verdict = "invalid"
			}
		}
		// One severity per code: what a stage reports is what the table of
		// package diag says, for every file of the suite and the corpus.
		for _, d := range diags {
			if want, known := diag.DefaultSeverity(d.Code); !known || d.Severity != want {
				t.Errorf("%s: %s is reported as %s; the table of package diag says %s (known: %v)", rel, d.Code, d.Severity, want, known)
			}
		}
		fmt.Fprintf(&b, "%s: %s\n", filepath.ToSlash(rel), verdict)
		for _, severity := range []diag.Severity{diag.SeverityError, diag.SeverityWarning, diag.SeverityInfo} {
			if line := codeCounts(diag.WithSeverity(diags, severity)); line != "" {
				fmt.Fprintf(&b, "  %-8s %s\n", severity.String(), line)
			}
		}
	}
	return b.String()
}

func codeCounts(diags []diag.Diagnostic) string {
	counts := map[diag.Code]int{}
	for _, d := range diags {
		counts[d.Code]++
	}
	codes := make([]string, 0, len(counts))
	for code := range counts {
		codes = append(codes, string(code))
	}
	sort.Strings(codes)
	for i, code := range codes {
		if n := counts[diag.Code(code)]; n > 1 {
			codes[i] = fmt.Sprintf("%s x%d", code, n)
		}
	}
	return strings.Join(codes, ", ")
}

func compareGolden(t *testing.T, golden, got string) {
	t.Helper()
	if *update {
		if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run the test with -update to create it)", err)
	}
	if got == string(want) {
		return
	}
	gotLines, wantLines := strings.Split(got, "\n"), strings.Split(string(want), "\n")
	for i := 0; i < len(gotLines) || i < len(wantLines); i++ {
		var g, w string
		if i < len(gotLines) {
			g = gotLines[i]
		}
		if i < len(wantLines) {
			w = wantLines[i]
		}
		if g != w {
			t.Fatalf("%s differs at line %d:\n  got:  %s\n  want: %s\nrun the test with -update if the change is intended",
				golden, i+1, g, w)
		}
	}
}
