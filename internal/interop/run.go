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
		probed, err := Probe(ctx, s, r.Env.Root, filepath.Join(r.Env.Work, "trees"), version, inputs)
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
		}
		// dkcp is asked through its packages, so there is no raw output to keep.
		if len(transcripts) > 0 && s.Name() != DkcpName {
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
				if s.Name() == DkcpName {
					break
				}
				if err := writeRawQuery(filepath.Join(data, rawQueryBase(s.Name(), rec.Case)), raws[i]); err != nil {
					return err
				}
			}
		}
		for op, recs := range probed {
			if err := writeRecords(filepath.Join(data, recordsFile(s.Name(), op)), recs); err != nil {
				return err
			}
		}
		fmt.Fprintf(r.Log, "%-10s %s: %d validation, %d query, %d values, %d signature, %d digest and %d composition records\n",
			s.Name(), version, len(validations), len(queries),
			len(probed[OpValues]), len(probed[OpSignature]), len(probed[OpDigest]), len(probed[OpComposition]))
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

// Probe asks a subject for every operation of Prober and returns the records by operation. An operation the
// subject does not have is absent. Trees that a digest case describes are written under scratch.
func Probe(ctx context.Context, s Subject, root, scratch, version string, inputs []ValidationInput) (map[Operation][]Record, error) {
	p, ok := s.(Prober)
	if !ok {
		return nil, nil
	}
	sums := map[string]string{}
	record := func(op Operation, input, name string) (Record, error) {
		sum, ok := sums[input]
		if !ok {
			var err error
			if sum, err = sha256File(filepath.Join(root, filepath.FromSlash(input))); err != nil {
				return Record{}, err
			}
			sums[input] = sum
		}
		return Record{Subject: s.Name(), SubjectVersion: version, Operation: op, Input: input, InputSHA256: sum, Case: name}, nil
	}
	out := map[Operation][]Record{}
	// add stores one operation's answers: n of them, or the error the subject gave.
	add := func(op Operation, want, got int, err error, fill func(i int) (Record, error)) error {
		switch {
		case errors.Is(err, ErrUnsupported):
			return nil
		case err != nil:
			return fmt.Errorf("%s: %w", op, err)
		case got != want:
			return fmt.Errorf("%s: %d answers for %d cases", op, got, want)
		}
		recs := make([]Record, want)
		for i := range recs {
			if recs[i], err = fill(i); err != nil {
				return err
			}
		}
		out[op] = recs
		return nil
	}

	var manifests []string
	for _, in := range inputs {
		// The generated input is about limits. Its values would be ten thousand equal lines.
		if !strings.Contains(in.Path, "/"+GeneratedDir+"/") {
			manifests = append(manifests, in.Path)
		}
	}
	values, err := p.Values(ctx, manifests)
	err = add(OpValues, len(manifests), len(values), err, func(i int) (Record, error) {
		rec, err := record(OpValues, manifests[i], "")
		rec.Values = &values[i]
		return rec, err
	})
	if err != nil {
		return nil, err
	}

	signed, err := SignatureCases(root)
	if err != nil {
		return nil, err
	}
	signatures, err := p.Signatures(ctx, signed)
	err = add(OpSignature, len(signed), len(signatures), err, func(i int) (Record, error) {
		rec, err := record(OpSignature, signed[i].Input, signed[i].Name)
		rec.Signature = &signatures[i]
		return rec, err
	})
	if err != nil {
		return nil, err
	}

	if err := os.RemoveAll(scratch); err != nil {
		return nil, err
	}
	hashed, err := DigestCases(root, scratch)
	if err != nil {
		return nil, err
	}
	digests, err := p.Digests(ctx, hashed)
	err = add(OpDigest, len(hashed), len(digests), err, func(i int) (Record, error) {
		rec, err := record(OpDigest, hashed[i].Input, hashed[i].Name)
		rec.Digest = &digests[i]
		return rec, err
	})
	if err != nil {
		return nil, err
	}

	composed, err := CompositionCases(root)
	if err != nil {
		return nil, err
	}
	compositions, err := p.Compositions(ctx, composed)
	err = add(OpComposition, len(composed), len(compositions), err, func(i int) (Record, error) {
		rec, err := record(OpComposition, composed[i].Input, composed[i].Name)
		rec.Composition = &compositions[i]
		return rec, err
	})
	return out, err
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
