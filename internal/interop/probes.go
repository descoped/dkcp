package interop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
)

// The reference tools answer the operations of Prober through a probe: a short program in the tool's own
// language (probes/) that imports the built package, calls the function and prints the result as JSON. What it
// prints is the record, so there is no raw output to keep beside it.

const probesDir = "internal/interop/probes"

// probe runs one probe program with a request on its standard input and decodes its answer.
func (e Env) probe(ctx context.Context, request, answer any, name string, args ...string) error {
	in, err := json.Marshal(request)
	if err != nil {
		return err
	}
	raw, err := e.runWith(ctx, bytes.NewReader(in), e.Root, name, args...)
	if err != nil {
		return err
	}
	if raw.TimedOut > 0 {
		return fmt.Errorf("the probe gave no answer within %s", raw.TimedOut)
	}
	if *raw.ExitCode != 0 {
		return fmt.Errorf("the probe failed with exit code %d: %s", *raw.ExitCode, firstLine(bytes.TrimSpace(raw.Stderr)))
	}
	dec := json.NewDecoder(bytes.NewReader(raw.Stdout))
	dec.DisallowUnknownFields()
	if err := dec.Decode(answer); err != nil {
		return fmt.Errorf("the probe's answer: %w", err)
	}
	return nil
}

func (e Env) probeFile(name string) string {
	return filepath.Join(e.Root, filepath.FromSlash(probesDir), name)
}

// valuesRequest is what every probe reads for OpValues.
func valuesRequest(manifests []string) map[string]any {
	return map[string]any{
		"manifests": manifests, "root_fields": rootFields, "unit_fields": unitFields, "relationship_fields": relationshipFields,
	}
}

func (c *CLI) probe(ctx context.Context, op Operation, request, answer any) error {
	return c.env.probe(ctx, request, answer, "node", c.env.probeFile("probe.mjs"), filepath.Dir(c.script()), string(op))
}

// Values implements Prober.
func (c *CLI) Values(ctx context.Context, manifests []string) (out []ValuesOutcome, err error) {
	err = c.probe(ctx, OpValues, valuesRequest(manifests), &out)
	return out, err
}

// Signatures implements Prober.
func (c *CLI) Signatures(ctx context.Context, cases []SignatureCase) (out []SignatureOutcome, err error) {
	request := make([]map[string][]byte, len(cases))
	for i, sc := range cases {
		request[i] = map[string][]byte{"manifest": sc.Manifest, "envelope": sc.Envelope}
	}
	err = c.probe(ctx, OpSignature, request, &out)
	return out, err
}

// Digests implements Prober.
func (c *CLI) Digests(ctx context.Context, cases []DigestCase) (out []DigestOutcome, err error) {
	request := make([]map[string]string, len(cases))
	for i, dc := range cases {
		request[i] = map[string]string{"dir": dc.Dir, "path": dc.Path, "algorithm": dc.Algorithm}
	}
	err = c.probe(ctx, OpDigest, request, &out)
	return out, err
}

// Compositions implements Prober.
func (c *CLI) Compositions(ctx context.Context, cases []CompositionCase) (out []CompositionOutcome, err error) {
	request := make([]map[string]string, len(cases))
	for i, cc := range cases {
		request[i] = map[string]string{"dir": cc.Dir, "entry": cc.Entry}
	}
	err = c.probe(ctx, OpComposition, request, &out)
	return out, err
}

// Values implements Prober.
func (p *Python) Values(ctx context.Context, manifests []string) (out []ValuesOutcome, err error) {
	err = p.env.probe(ctx, valuesRequest(manifests), &out, p.python(), p.env.probeFile("probe.py"))
	return out, err
}

// Values implements Prober.
func (j *Java) Values(ctx context.Context, manifests []string) (out []ValuesOutcome, err error) {
	parser, snakeyaml, err := j.jars()
	if err != nil {
		return nil, err
	}
	err = j.env.probe(ctx, valuesRequest(manifests), &out, "java",
		"-cp", parser+string(filepath.ListSeparator)+snakeyaml, j.env.probeFile("Probe.java"))
	return out, err
}

// valuesOnly gives the parsers, which have no other function the harness asks for, the rest of Prober.
type valuesOnly struct{}

func (valuesOnly) Signatures(context.Context, []SignatureCase) ([]SignatureOutcome, error) {
	return nil, ErrUnsupported
}

func (valuesOnly) Digests(context.Context, []DigestCase) ([]DigestOutcome, error) {
	return nil, ErrUnsupported
}

func (valuesOnly) Compositions(context.Context, []CompositionCase) ([]CompositionOutcome, error) {
	return nil, ErrUnsupported
}
