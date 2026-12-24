package interop

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// LoadRecords reads every record file under <root>/testdata/interop/records and returns the records by subject.
func LoadRecords(root string) (map[string][]Record, error) {
	base := filepath.Join(root, filepath.FromSlash(DataDir), "records")
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil, err
	}
	bySubject := map[string][]Record{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		for _, op := range Operations {
			recs, err := ReadRecords(filepath.Join(base, e.Name(), string(op)+".json"))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, err
			}
			for _, r := range recs {
				if r.Subject != e.Name() || r.Operation != op {
					return nil, fmt.Errorf("%s/%s.json holds a record of %s %s", e.Name(), op, r.Subject, r.Operation)
				}
			}
			bySubject[e.Name()] = append(bySubject[e.Name()], recs...)
		}
	}
	return bySubject, nil
}

// Reports derives the generated text files from the records: one comparison per pair of subjects that share an
// operation, and the list of fixtures on which a subject and the suite disagree. The keys are file paths
// relative to the data directory, with forward slashes. The reports are a function of the records alone, so a
// test can check the committed ones without running any tool.
func Reports(bySubject map[string][]Record) (map[string][]byte, error) {
	names := slices.Sorted(maps.Keys(bySubject))

	out := map[string][]byte{}
	for i, a := range names {
		for _, b := range names[i+1:] {
			if a == DkcpName || b == DkcpName {
				continue // docs/interop-report.md compares dkcp with the reference tools
			}
			if !shareOperation(bySubject[a], bySubject[b]) {
				continue
			}
			var buf bytes.Buffer
			if err := WriteDifferences(&buf, a, b, Compare(bySubject[a], bySubject[b])); err != nil {
				return nil, err
			}
			out["diffs/"+a+"--"+b+".txt"] = buf.Bytes()
		}
	}
	out["reports/fixture-disagreements.txt"] = fixtureReport(names, bySubject)
	return out, nil
}

func shareOperation(a, b []Record) bool {
	ops := map[Operation]bool{}
	for _, r := range a {
		ops[r.Operation] = true
	}
	return slices.ContainsFunc(b, func(r Record) bool { return ops[r.Operation] })
}

// fixtureReport lists, per subject, the conformance fixtures whose expected outcome the subject does not meet.
func fixtureReport(names []string, bySubject map[string][]Record) []byte {
	var b strings.Builder
	b.WriteString("# Conformance fixtures on which a subject and the suite's expected outcome disagree\n")
	b.WriteString("# Rules: conformance/upstream/README.md, applied as written; see docs/interop.md.\n")
	b.WriteString("# dkcp is asked with its file checks on, which the conformance suite does not do: a fixture that names a file\n")
	b.WriteString("# the suite does not have disagrees here (finding F6) and passes in `just conformance`.\n")
	for _, name := range names {
		recs := slices.Clone(bySubject[name])
		SortRecords(recs)
		total, disagree := 0, 0
		var lines []string
		for _, r := range recs {
			if r.Expected == nil || r.Validation == nil {
				continue
			}
			total++
			if r.Expected.Agrees {
				continue
			}
			disagree++
			mark := "verdict agrees"
			if !r.Expected.VerdictAgrees {
				mark = "VERDICT DIFFERS"
			}
			lines = append(lines, fmt.Sprintf("  %s (%s)", strings.TrimPrefix(r.Input, FixturesDir+"/"), mark))
			for _, d := range r.Expected.Disagreements {
				lines = append(lines, "    "+d)
			}
		}
		if total == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n%s: %d of %d fixtures disagree\n", name, disagree, total)
		for _, l := range lines {
			b.WriteString(l + "\n")
		}
	}
	return []byte(b.String())
}

// WriteReports writes the reports for the records under root, replacing the two report directories, and the
// interoperability report. It returns what makes a run fail: see Problems.
func WriteReports(root string) ([]string, error) {
	bySubject, err := LoadRecords(root)
	if err != nil {
		return nil, err
	}
	reports, err := Reports(bySubject)
	if err != nil {
		return nil, err
	}
	report, problems, err := InteropReport(root, bySubject)
	if err != nil {
		return nil, err
	}
	if err := writeFile(filepath.Join(root, filepath.FromSlash(ReportFile)), report); err != nil {
		return nil, err
	}
	data := filepath.Join(root, filepath.FromSlash(DataDir))
	for _, dir := range []string{"diffs", "reports"} {
		if err := os.RemoveAll(filepath.Join(data, dir)); err != nil {
			return nil, err
		}
	}
	for rel, content := range reports {
		if err := writeFile(filepath.Join(data, filepath.FromSlash(rel)), content); err != nil {
			return nil, err
		}
	}
	return problems, nil
}
