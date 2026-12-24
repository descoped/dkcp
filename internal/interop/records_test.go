package interop

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The tests in this file check the committed records under testdata/interop against the committed raw output
// and inputs. They run no reference tool, so they need no Node, Python or Java.

// repoRoot is the repository root, two directories above this package.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(FixturesDir))); err != nil {
		t.Fatalf("repository root not found: %v", err)
	}
	return root
}

func committedRecords(t *testing.T) (string, map[string][]Record) {
	t.Helper()
	root := repoRoot(t)
	bySubject, err := LoadRecords(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(bySubject) == 0 {
		t.Fatal("no committed records")
	}
	return root, bySubject
}

func dataPath(root string, rel string) string {
	return filepath.Join(root, filepath.FromSlash(DataDir), rel)
}

// A record file is byte for byte what MarshalRecords writes: decoding and encoding it changes nothing.
func TestCommittedRecordFilesAreCanonical(t *testing.T) {
	root := repoRoot(t)
	files, err := filepath.Glob(dataPath(root, filepath.Join("records", "*", "*.json")))
	if err != nil || len(files) == 0 {
		t.Fatalf("no record files: %v", err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		recs, err := UnmarshalRecords(data)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		again, err := MarshalRecords(recs)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(data, again) {
			t.Errorf("%s is not in canonical form", file)
		}
	}
}

// Nothing the harness wrote names a place on the machine that produced it. The inputs are left out: a probe
// may hold an absolute path on purpose.
func TestCommittedDataHasNoAbsolutePaths(t *testing.T) {
	root := repoRoot(t)
	inputs := []string{dataPath(root, "queries"), dataPath(root, "validation")}
	err := filepath.WalkDir(dataPath(root, ""), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if slices.Contains(inputs, p) {
				return filepath.SkipDir
			}
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, marker := range []string{"/Users/", "/home/", "/private/", "/var/folders/", "/tmp/"} {
			if bytes.Contains(data, []byte(marker)) {
				t.Errorf("%s contains %q", p, marker)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Every validation record is what the normaliser reads from the committed transcript of the tool's output.
func TestValidationRecordsFollowFromTranscripts(t *testing.T) {
	root, bySubject := committedRecords(t)
	for subject, recs := range bySubject {
		var transcripts []Transcript
		data, err := os.ReadFile(dataPath(root, transcriptsFile(subject)))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &transcripts); err != nil {
			t.Fatalf("%s: %v", subject, err)
		}
		byInput := map[string]Transcript{}
		for _, tr := range transcripts {
			byInput[tr.Input] = tr
		}
		checked := 0
		for _, rec := range recs {
			if rec.Operation != OpValidate {
				continue
			}
			tr, ok := byInput[rec.Input]
			if !ok {
				t.Errorf("%s: no transcript for %s", subject, rec.Input)
				continue
			}
			raw, err := tr.raw()
			if err != nil {
				t.Fatal(err)
			}
			got, _, known, err := Renormalise(subject, OpValidate, raw)
			if !known {
				break
			}
			if err != nil {
				t.Errorf("%s %s: %v", subject, rec.Input, err)
				continue
			}
			if !reflect.DeepEqual(got, rec.Validation) {
				t.Errorf("%s %s: record %+v, transcript gives %+v", subject, rec.Input, *rec.Validation, *got)
			}
			if !reflect.DeepEqual(tr.ExitCode, rec.ExitCode) {
				t.Errorf("%s %s: exit code differs between record and transcript", subject, rec.Input)
			}
			checked++
		}
		t.Logf("%s: %d validation records checked", subject, checked)
	}
}

// Every query record is what the normaliser reads from the committed raw output of the tool.
func TestQueryRecordsFollowFromRawOutput(t *testing.T) {
	root, bySubject := committedRecords(t)
	for subject, recs := range bySubject {
		if subject == DkcpName {
			continue // no raw output; TestDkcpRecordsAreCurrent makes its records again
		}
		checked := 0
		for _, rec := range recs {
			if rec.Operation != OpQuery {
				continue
			}
			raw, err := readRawQuery(dataPath(root, rawQueryBase(subject, rec.Case)), rec.ExitCode)
			if err != nil {
				t.Fatal(err)
			}
			_, got, known, err := Renormalise(subject, OpQuery, raw)
			if !known {
				break
			}
			if err != nil {
				t.Errorf("%s %s: %v", subject, rec.Case, err)
				continue
			}
			// The request and the fields the tool does not accept are not in the tool's output.
			got.Request, got.NotAccepted = rec.Query.Request, rec.Query.NotAccepted
			if !reflect.DeepEqual(got, rec.Query) {
				t.Errorf("%s %s:\nrecord %+v\nraw    %+v", subject, rec.Case, *rec.Query, *got)
			}
			checked++
		}
		t.Logf("%s: %d query records checked", subject, checked)
	}
}

// The agreement of a record with its fixture is what the suite's rules give for the record's validation.
func TestFixtureExpectationsAreJudged(t *testing.T) {
	root, bySubject := committedRecords(t)
	for subject, recs := range bySubject {
		for _, rec := range recs {
			if rec.Expected == nil {
				continue
			}
			exp, err := readExpectation(root, rec.Expected.File)
			if err != nil {
				t.Fatal(err)
			}
			if got := exp.judge(*rec.Validation); !reflect.DeepEqual(got, *rec.Expected) {
				t.Errorf("%s %s: record %+v, rules give %+v", subject, rec.Input, *rec.Expected, got)
			}
		}
	}
}

// The records cover exactly the inputs: one validation record per input and validating subject, one query
// record per case and querying subject, each made from the bytes the input has now.
func TestRecordsCoverTheInputs(t *testing.T) {
	root, bySubject := committedRecords(t)
	inputs, err := ValidationInputs(root, "")
	if err != nil {
		t.Fatal(err)
	}
	// Generated inputs are not committed; write them where the records say they were.
	gen := t.TempDir()
	if err := Generate(gen); err != nil {
		t.Fatal(err)
	}
	sums := map[string]string{}
	wantValidate := []string{}
	for _, in := range inputs {
		sum, err := sha256File(filepath.Join(root, filepath.FromSlash(in.Path)))
		if err != nil {
			t.Fatal(err)
		}
		sums[in.Path] = sum
		wantValidate = append(wantValidate, in.Path)
	}
	generated, err := os.ReadDir(gen)
	if err != nil {
		t.Fatal(err)
	}
	generatedSums := map[string]string{}
	for _, e := range generated {
		sum, err := sha256File(filepath.Join(gen, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		generatedSums[e.Name()] = sum
	}
	cases, err := QueryCases(root)
	if err != nil {
		t.Fatal(err)
	}
	wantQuery := []string{}
	for _, c := range cases {
		wantQuery = append(wantQuery, c.Name)
		sum, err := sha256File(filepath.Join(root, filepath.FromSlash(c.Manifest)))
		if err != nil {
			t.Fatal(err)
		}
		sums[c.Manifest] = sum
	}

	for subject, recs := range bySubject {
		var gotValidate, gotQuery []string
		for _, rec := range recs {
			if rec.Operation != OpValidate && rec.Operation != OpQuery {
				continue
			}
			want, known := sums[rec.Input]
			if name, ok := strings.CutPrefix(rec.Input, ".interop/"+GeneratedDir+"/"); ok {
				want, known = generatedSums[name]
			} else if rec.Operation == OpValidate {
				gotValidate = append(gotValidate, rec.Input)
			}
			if rec.Operation == OpQuery {
				gotQuery = append(gotQuery, rec.Case)
			}
			if !known {
				t.Errorf("%s: record for %s, which is not an input", subject, rec.Input)
			} else if want != rec.InputSHA256 {
				t.Errorf("%s: %s has changed since its record was made", subject, rec.Input)
			}
		}
		slices.Sort(gotQuery)
		if len(gotValidate) > 0 && !slices.Equal(gotValidate, wantValidate) {
			t.Errorf("%s: validation records do not match the inputs: %d records, %d inputs",
				subject, len(gotValidate), len(wantValidate))
		}
		if len(gotQuery) > 0 && !slices.Equal(gotQuery, wantQuery) {
			t.Errorf("%s: query records do not match the cases: %d records, %d cases",
				subject, len(gotQuery), len(wantQuery))
		}
	}
}

// The committed comparisons and the fixture report are what Reports derives from the committed records.
func TestCommittedReportsAreCurrent(t *testing.T) {
	root, bySubject := committedRecords(t)
	want, err := Reports(bySubject)
	if err != nil {
		t.Fatal(err)
	}
	for rel, content := range want {
		got, err := os.ReadFile(dataPath(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Errorf("%s: %v", rel, err)
			continue
		}
		if !bytes.Equal(got, content) {
			t.Errorf("%s is not what the records give; run `go run ./internal/interop/cmd/interop reports`", rel)
		}
	}
	for _, dir := range []string{"diffs", "reports"} {
		entries, err := os.ReadDir(dataPath(root, dir))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if _, ok := want[dir+"/"+e.Name()]; !ok {
				t.Errorf("%s/%s is not a report of the current records", dir, e.Name())
			}
		}
	}
}
