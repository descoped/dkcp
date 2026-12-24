package interop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The dkcp subject calls the packages of this module. Smoke runs a few of the same questions through the built
// command, so that the report also stands for what a user runs. It does not repeat the comparison: what the
// command adds to the packages has its own tests in cmd/dkcp.

// smokeValidations are a manifest that is valid, one with an error, and one that is refused while it is read.
var smokeValidations = []string{
	"testdata/interop/queries/probe-trigger-pairs/knowledge.yaml",
	"testdata/interop/validation/unit-without-audience.yaml",
	"testdata/interop/validation/path-url.yaml",
}

const (
	smokeQuery  = "corpus/q23"
	smokeDigest = "directory-nested"
	smokeSigned = "testdata/interop/signed/kcp-hybrid/knowledge.yaml"
)

// Smoke asks the dkcp command at bin and compares its answers with the committed records. It returns the number
// of answers that were compared.
func Smoke(ctx context.Context, root, bin string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	bySubject, err := LoadRecords(root)
	if err != nil {
		return 0, err
	}
	find := func(op Operation, name string) (Record, error) {
		for _, r := range bySubject[DkcpName] {
			if r.Operation == op && (r.Case == name || r.Case == "" && r.Input == name) {
				return r, nil
			}
		}
		return Record{}, fmt.Errorf("no %s record of %s for %s", op, DkcpName, name)
	}
	// run decodes the JSON the command prints. Its exit code says yes or no; only 2 means that it did not answer.
	run := func(answer any, args ...string) error {
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = root
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		var exit *exec.ExitError
		if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
			return fmt.Errorf("dkcp %s: %w: %s", strings.Join(args, " "), err, firstLine(stderr.Bytes()))
		}
		if err := json.Unmarshal(out, answer); err != nil {
			return fmt.Errorf("dkcp %s: %w", strings.Join(args, " "), err)
		}
		return nil
	}
	now := EvaluationTime.Format(time.RFC3339)
	n := 0
	same := func(what string, got, want any) error {
		if g, w := fmt.Sprint(got), fmt.Sprint(want); g != w {
			return fmt.Errorf("%s: the command says %s, the library %s", what, g, w)
		}
		n++
		return nil
	}

	for _, input := range smokeValidations {
		rec, err := find(OpValidate, input)
		if err != nil {
			return n, err
		}
		var got struct {
			Verdict     string `json:"verdict"`
			Diagnostics []struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"diagnostics"`
		}
		if err := run(&got, "validate", "--json", "--check-files", "--now", now, input); err != nil {
			return n, err
		}
		var lines []string
		for _, d := range got.Diagnostics {
			lines = append(lines, d.Code+": "+d.Message)
		}
		want := slices.Concat(rec.Validation.Errors, rec.Validation.Warnings, rec.Validation.Infos)
		slices.Sort(lines)
		slices.Sort(want)
		if err := same("validate "+input, []any{got.Verdict, lines}, []any{rec.Validation.Verdict, want}); err != nil {
			return n, err
		}
	}

	rec, err := find(OpQuery, smokeQuery)
	if err != nil {
		return n, err
	}
	var answer struct {
		Results []struct {
			ID    string `json:"unit_id"`
			Score int    `json:"score"`
		} `json:"results"`
	}
	err = run(&answer, "query", "--json", "--manifest", rec.Input, "--scorer", "baseline", "--now", now,
		"--as-of", rec.Query.Request.AsOf, "--", rec.Query.Request.Question)
	if err != nil {
		return n, err
	}
	var got, want []string
	for _, r := range answer.Results {
		got = append(got, fmt.Sprintf("%s=%d", r.ID, r.Score))
	}
	for _, r := range rec.Query.Results {
		want = append(want, fmt.Sprintf("%s=%d", r.ID, r.Score))
	}
	if err := same("query "+smokeQuery, got, want); err != nil {
		return n, err
	}

	if rec, err = find(OpDigest, smokeDigest); err != nil {
		return n, err
	}
	var hashed struct {
		Results []struct {
			Value string `json:"value"`
		} `json:"results"`
	}
	scratch, err := os.MkdirTemp("", "interop-smoke-")
	if err != nil {
		return n, err
	}
	defer os.RemoveAll(scratch)
	cases, err := DigestCases(root, scratch)
	if err != nil {
		return n, err
	}
	i := slices.IndexFunc(cases, func(c DigestCase) bool { return c.Name == smokeDigest })
	if i < 0 {
		return n, fmt.Errorf("no digest case %s", smokeDigest)
	}
	c := cases[i]
	if err := run(&hashed, "hash", "--json", "--algorithm", c.Algorithm, "--root", c.Dir, c.Path); err != nil {
		return n, err
	}
	if len(hashed.Results) != 1 {
		return n, fmt.Errorf("hash %s: %d results", smokeDigest, len(hashed.Results))
	}
	if err := same("hash "+smokeDigest, hashed.Results[0].Value, rec.Digest.Digest); err != nil {
		return n, err
	}

	// The reference CLI made this signature. Without a key the command gives no verdict about the signer, and
	// says for each signature whether it is valid for the key in the envelope.
	var verified struct {
		Signatures []struct {
			Valid bool `json:"valid_for_envelope_key"`
		} `json:"signatures"`
	}
	if err := run(&verified, "verify", "--json", smokeSigned); err != nil {
		return n, err
	}
	if len(verified.Signatures) != 1 {
		return n, fmt.Errorf("verify %s: %d signatures", filepath.Base(filepath.Dir(smokeSigned)), len(verified.Signatures))
	}
	return n, same("verify "+smokeSigned, verified.Signatures[0].Valid, true)
}
