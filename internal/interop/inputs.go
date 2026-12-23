package interop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// The places inputs come from and records go to, relative to the repository root.
const (
	// FixturesDir is the vendored upstream conformance suite.
	FixturesDir = "conformance/upstream/fixtures"
	// CorpusDir holds the vendored upstream example manifests.
	CorpusDir = "testdata/corpus/upstream"
	// DataDir is the harness's own directory: its inputs and the committed records.
	DataDir = "testdata/interop"
	// GeneratedDir, under the build directory, holds inputs too large to commit; see generated.go.
	GeneratedDir = "gen"
)

// maxInputFile bounds a case file or an expected file read by the harness.
const maxInputFile = 4 << 20

// A ValidationInput is one manifest to validate.
type ValidationInput struct {
	// Path is the manifest, relative to the repository root, with forward slashes.
	Path string
	// Expected is the fixture's expected file, or empty for an input that is not a conformance fixture.
	Expected string
}

// ValidationInputs lists every manifest the harness validates, sorted by path:
// each fixture of the upstream suite that has an expected file, each knowledge.yaml of the upstream corpus,
// each probe under testdata/interop/validation, the manifest of each query case, and the generated inputs under
// workRel.
func ValidationInputs(root, workRel string) ([]ValidationInput, error) {
	var inputs []ValidationInput
	walk := func(dir string, keep func(rel string) (ValidationInput, bool)) error {
		base := filepath.Join(root, filepath.FromSlash(dir))
		if _, err := os.Stat(base); os.IsNotExist(err) {
			return nil
		}
		return filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			if in, ok := keep(filepath.ToSlash(rel)); ok {
				inputs = append(inputs, in)
			}
			return nil
		})
	}
	yaml := func(rel string) (ValidationInput, bool) {
		return ValidationInput{Path: rel}, strings.HasSuffix(rel, ".yaml")
	}
	err := walk(FixturesDir, func(rel string) (ValidationInput, bool) {
		if !strings.HasSuffix(rel, ".yaml") {
			return ValidationInput{}, false
		}
		expected := strings.TrimSuffix(rel, ".yaml") + ".expected.json"
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(expected))); err != nil {
			return ValidationInput{}, false
		}
		return ValidationInput{Path: rel, Expected: expected}, true
	})
	if err != nil {
		return nil, err
	}
	err = walk(CorpusDir, func(rel string) (ValidationInput, bool) {
		return ValidationInput{Path: rel}, path.Base(rel) == "knowledge.yaml"
	})
	if err != nil {
		return nil, err
	}
	// The harness's own probes, and the manifests of the query cases: what a validator says about a manifest
	// that is then queried belongs to the picture.
	for _, dir := range []string{DataDir + "/validation", DataDir + "/queries"} {
		if err := walk(dir, yaml); err != nil {
			return nil, err
		}
	}
	if workRel != "" {
		if err := walk(workRel+"/"+GeneratedDir, yaml); err != nil {
			return nil, err
		}
	}
	slices.SortFunc(inputs, func(a, b ValidationInput) int { return strings.Compare(a.Path, b.Path) })
	return inputs, nil
}

// A QueryCase is one query against one manifest.
type QueryCase struct {
	// Name identifies the case: "<directory>/<name>" for a case under testdata/interop/queries, "corpus/<name>"
	// for a question over a corpus manifest.
	Name string
	// Manifest is relative to the repository root.
	Manifest string
	Request  Request
}

// caseFile is testdata/interop/queries/<directory>/requests.json. The manifest is knowledge.yaml beside it.
type caseFile struct {
	// Description says what the directory reconstructs or probes; Source cites the spec text it comes from.
	Description string `json:"description"`
	Source      string `json:"source,omitempty"`
	Cases       []struct {
		Name string `json:"name"`
		// Description says what this request settles, and Findings names the entries of docs/spec-findings.md.
		Description string   `json:"description"`
		Findings    []string `json:"findings,omitempty"`
		Request     Request  `json:"request"`
	} `json:"cases"`
}

// questionFile is testdata/interop/questions.json: natural questions over the larger corpus manifests.
type questionFile struct {
	Description string `json:"description"`
	// AsOf is the evaluation date of every question.
	AsOf      string `json:"as_of"`
	Questions []struct {
		Name     string `json:"name"`
		Manifest string `json:"manifest"`
		Question string `json:"question"`
	} `json:"questions"`
}

// QueryCases lists every query the harness runs, sorted by name.
func QueryCases(root string) ([]QueryCase, error) {
	var cases []QueryCase
	queries := filepath.Join(root, filepath.FromSlash(DataDir), "queries")
	entries, err := os.ReadDir(queries)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		var cf caseFile
		if err := readJSON(filepath.Join(queries, e.Name(), "requests.json"), &cf); err != nil {
			return nil, err
		}
		manifest := path.Join(DataDir, "queries", e.Name(), "knowledge.yaml")
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(manifest))); err != nil {
			return nil, err
		}
		for _, c := range cf.Cases {
			cases = append(cases, QueryCase{Name: e.Name() + "/" + c.Name, Manifest: manifest, Request: c.Request})
		}
	}

	var qf questionFile
	questions := filepath.Join(root, filepath.FromSlash(DataDir), "questions.json")
	if _, err := os.Stat(questions); err == nil {
		if err := readJSON(questions, &qf); err != nil {
			return nil, err
		}
		for _, q := range qf.Questions {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(q.Manifest))); err != nil {
				return nil, err
			}
			cases = append(cases, QueryCase{
				Name:     "corpus/" + q.Name,
				Manifest: q.Manifest,
				Request:  Request{Question: q.Question, AsOf: qf.AsOf},
			})
		}
	}

	seen := map[string]bool{}
	for _, c := range cases {
		switch {
		case seen[c.Name]:
			return nil, fmt.Errorf("query case %s is defined twice", c.Name)
		case c.Request.Question == "" && len(c.Request.RawCLIArgs) == 0:
			return nil, fmt.Errorf("query case %s has no question", c.Name)
		case c.Request.AsOf == "" && !c.Request.IncludeAllTemporal:
			// Without a date the tools read the clock, and the record would change from one day to the next.
			return nil, fmt.Errorf("query case %s sets neither as_of nor include_all_temporal", c.Name)
		case strings.ContainsAny(c.Name, `\: `) || path.Clean(c.Name) != c.Name:
			return nil, fmt.Errorf("query case name %q is not a plain relative path", c.Name)
		}
		seen[c.Name] = true
	}
	slices.SortFunc(cases, func(a, b QueryCase) int { return strings.Compare(a.Name, b.Name) })
	return cases, nil
}

// readJSON decodes one JSON file and rejects unknown fields, so a misspelled field in a case file is an error.
func readJSON(file string, v any) error {
	data, err := readBounded(file, maxInputFile)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}
