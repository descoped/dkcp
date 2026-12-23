package interop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// A Runner runs subjects over every input and writes their records under the data directory.
type Runner struct {
	Env Env
	// WorkRel is the build directory relative to the repository root, where generated inputs live.
	WorkRel string
	// Log receives one line per step.
	Log io.Writer
}

// A Transcript is the raw output of one validation, kept beside the records so that the normalisation can be
// checked, and tested, without the tool.
type Transcript struct {
	Input    string `json:"input"`
	ExitCode *int   `json:"exit_code"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	// TimedOutAfter is the time limit, as text, when the tool was stopped; empty otherwise.
	TimedOutAfter string `json:"timed_out_after,omitempty"`
}

func (t Transcript) raw() (Raw, error) {
	raw := Raw{ExitCode: t.ExitCode, Stdout: []byte(t.Stdout), Stderr: []byte(t.Stderr)}
	if t.TimedOutAfter != "" {
		d, err := time.ParseDuration(t.TimedOutAfter)
		if err != nil {
			return Raw{}, err
		}
		raw.TimedOut = d
	}
	return raw, nil
}

// Paths of what a run writes, relative to the data directory.
func recordsFile(subject string, op Operation) string {
	return filepath.Join("records", subject, string(op)+".json")
}

func transcriptsFile(subject string) string {
	return filepath.Join("raw", subject, "validate.json")
}

func rawQueryBase(subject, caseName string) string {
	return filepath.Join("raw", subject, "query", filepath.FromSlash(caseName))
}

// Run runs each subject over every validation input and every query case, and replaces that subject's records
// and raw output under the data directory.
func (r *Runner) Run(ctx context.Context, subjects []Subject) error {
	inputs, err := ValidationInputs(r.Env.Root, r.WorkRel)
	if err != nil {
		return err
	}
	cases, err := QueryCases(r.Env.Root)
	if err != nil {
		return err
	}
	data := filepath.Join(r.Env.Root, filepath.FromSlash(DataDir))
	for _, s := range subjects {
		version, err := s.Version(ctx)
		if err != nil {
			return fmt.Errorf("%s: %w", s.Name(), err)
		}
		validations, transcripts, err := r.validateAll(ctx, s, version, inputs)
		if err != nil {
			return fmt.Errorf("%s: %w", s.Name(), err)
		}
		queries, raws, err := r.queryAll(ctx, s, version, cases)
		if err != nil {
			return fmt.Errorf("%s: %w", s.Name(), err)
		}

		// Replace, never merge: a record of an input that no longer exists must not stay behind.
		for _, dir := range []string{filepath.Join(data, "records", s.Name()), filepath.Join(data, "raw", s.Name())} {
			if err := os.RemoveAll(dir); err != nil {
				return err
			}
		}
		if len(validations) > 0 {
			if err := writeRecords(filepath.Join(data, recordsFile(s.Name(), OpValidate)), validations); err != nil {
				return err
			}
			out, err := canonicalJSON(transcripts)
			if err != nil {
				return err
			}
			if err := writeFile(filepath.Join(data, transcriptsFile(s.Name())), out); err != nil {
				return err
			}
		}
		if len(queries) > 0 {
			if err := writeRecords(filepath.Join(data, recordsFile(s.Name(), OpQuery)), queries); err != nil {
				return err
			}
			for i, rec := range queries {
				if err := writeRawQuery(filepath.Join(data, rawQueryBase(s.Name(), rec.Case)), raws[i]); err != nil {
					return err
				}
			}
		}
		fmt.Fprintf(r.Log, "%-10s %s: %d validation records, %d query records\n",
			s.Name(), version, len(validations), len(queries))
	}
	return nil
}

// validateAll validates every input with one subject. The result is nil when the subject has no validate
// operation.
func (r *Runner) validateAll(ctx context.Context, s Subject, version string, inputs []ValidationInput) ([]Record, []Transcript, error) {
	recs := make([]Record, len(inputs))
	trs := make([]Transcript, len(inputs))
	err := each(ctx, len(inputs), func(i int) error {
		in := inputs[i]
		v, raw, err := s.Validate(ctx, in.Path)
		if err != nil {
			return fmt.Errorf("validate %s: %w", in.Path, err)
		}
		sum, err := sha256File(filepath.Join(r.Env.Root, filepath.FromSlash(in.Path)))
		if err != nil {
			return err
		}
		rec := Record{
			Subject: s.Name(), SubjectVersion: version, Operation: OpValidate,
			Input: in.Path, InputSHA256: sum, ExitCode: raw.ExitCode, Validation: &v,
		}
		if in.Expected != "" {
			exp, err := readExpectation(r.Env.Root, in.Expected)
			if err != nil {
				return err
			}
			exp = exp.judge(v)
			rec.Expected = &exp
		}
		recs[i] = rec
		trs[i] = Transcript{Input: in.Path, ExitCode: raw.ExitCode, Stdout: string(raw.Stdout), Stderr: string(raw.Stderr)}
		if raw.TimedOut > 0 {
			trs[i].TimedOutAfter = raw.TimedOut.String()
		}
		return nil
	})
	if errors.Is(err, ErrUnsupported) {
		return nil, nil, nil
	}
	return recs, trs, err
}

// queryAll runs every query case with one subject. The result is nil when the subject has no query operation.
func (r *Runner) queryAll(ctx context.Context, s Subject, version string, cases []QueryCase) ([]Record, []Raw, error) {
	recs := make([]Record, len(cases))
	raws := make([]Raw, len(cases))
	err := each(ctx, len(cases), func(i int) error {
		c := cases[i]
		out, raw, err := s.Query(ctx, c.Manifest, c.Request)
		if err != nil {
			return fmt.Errorf("query %s: %w", c.Name, err)
		}
		sum, err := sha256File(filepath.Join(r.Env.Root, filepath.FromSlash(c.Manifest)))
		if err != nil {
			return err
		}
		recs[i] = Record{
			Subject: s.Name(), SubjectVersion: version, Operation: OpQuery,
			Input: c.Manifest, InputSHA256: sum, Case: c.Name, ExitCode: raw.ExitCode, Query: &out,
		}
		raws[i] = raw
		return nil
	})
	if errors.Is(err, ErrUnsupported) {
		return nil, nil, nil
	}
	return recs, raws, err
}

// each calls fn(0..n-1) on a few goroutines and returns the error of the lowest index that failed. Results are
// stored by index, so the order of the output does not depend on scheduling. Once ctx is done it starts nothing
// more, waits for what is running and, when no call failed, returns the context's error.
func each(ctx context.Context, n int, fn func(i int) error) error {
	errs := make([]error, n)
	sem := make(chan struct{}, max(1, runtime.NumCPU()/2))
	var wg sync.WaitGroup
	var stopped error
	for i := range n {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
		}
		// Checked after the select, whichever case it took: with a free slot and a done context it takes
		// either.
		if stopped = ctx.Err(); stopped != nil {
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			errs[i] = fn(i)
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return stopped
}

// rawTimeoutExt ends the file that says a query got no answer: it holds the time limit, as text.
const rawTimeoutExt = ".timeout"

// writeRawQuery writes what the tool printed for one query, one file per stream that is not empty:
// <base>.stdout and <base>.stderr for a command-line subject, <base>.response.json and <base>.text for an MCP
// subject. A query that got no answer within the time limit has <base>.timeout and nothing else.
func writeRawQuery(base string, raw Raw) error {
	if raw.TimedOut > 0 {
		return writeFile(base+rawTimeoutExt, []byte(raw.TimedOut.String()+"\n"))
	}
	for ext, content := range map[string][]byte{
		".stdout":        raw.Stdout,
		".stderr":        raw.Stderr,
		".response.json": raw.Response,
		".text":          raw.Text,
	} {
		if len(content) == 0 {
			continue
		}
		if ext == ".response.json" {
			content = append(content[:len(content):len(content)], '\n')
		}
		if err := writeFile(base+ext, content); err != nil {
			return err
		}
	}
	return nil
}

// readRawQuery is the inverse of writeRawQuery. The exit code comes from the record.
func readRawQuery(base string, exitCode *int) (Raw, error) {
	raw := Raw{ExitCode: exitCode}
	for ext, dst := range map[string]*[]byte{
		".stdout":        &raw.Stdout,
		".stderr":        &raw.Stderr,
		".response.json": &raw.Response,
		".text":          &raw.Text,
	} {
		content, err := readBounded(base+ext, maxOutput)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return Raw{}, err
		}
		*dst = content
	}
	limit, err := readBounded(base+rawTimeoutExt, 64)
	switch {
	case os.IsNotExist(err):
	case err != nil:
		return Raw{}, err
	default:
		d, err := time.ParseDuration(strings.TrimSpace(string(limit)))
		if err != nil || d <= 0 {
			return Raw{}, fmt.Errorf("%s: not a time limit: %q", base+rawTimeoutExt, limit)
		}
		raw.TimedOut = d
	}
	return raw, nil
}

func writeRecords(file string, recs []Record) error {
	out, err := MarshalRecords(recs)
	if err != nil {
		return err
	}
	return writeFile(file, out)
}

func writeFile(file string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, content, 0o644)
}

func sha256File(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
