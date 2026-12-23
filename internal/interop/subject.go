package interop

import (
	"context"
	"errors"
	"time"
)

// Operation names what a subject was asked to do with an input.
type Operation string

// The two operations of the harness.
const (
	OpValidate Operation = "validate"
	OpQuery    Operation = "query"
)

// ErrUnsupported is returned by a subject for an operation its tool does not have. The runner writes no record
// for it.
var ErrUnsupported = errors.New("interop: the subject does not support this operation")

// A Subject is one implementation under observation. Each method runs the tool once and returns what it did;
// an error means the harness could not observe the tool (it is missing, or printed something the normaliser
// does not understand), never that the tool rejected the input.
//
// Manifest paths are relative to the repository root, with forward slashes; the tool runs with the repository
// root as its working directory.
type Subject interface {
	// Name identifies the subject in records and file names, for example "kcp-cli".
	Name() string
	// Version is the version of the tool that is installed, read from the tool or its package metadata.
	Version(ctx context.Context) (string, error)
	// Validate parses and validates one manifest.
	Validate(ctx context.Context, manifestPath string) (Validation, Raw, error)
	// Query runs one query against one manifest.
	Query(ctx context.Context, manifestPath string, req Request) (QueryOutcome, Raw, error)
}

// Raw is what the tool printed, before normalisation. Absolute paths of the repository and of the temporary
// home directory are replaced by <root> and <home>; nothing else is changed.
type Raw struct {
	// ExitCode is the exit status of the process, or nil for a subject that is not one process per operation.
	ExitCode *int
	// Stdout and Stderr are the two output streams of a command-line subject.
	Stdout, Stderr []byte
	// TimedOut is the time limit, when the tool was stopped because it had not finished within it.
	TimedOut time.Duration
	// Response is the JSON-RPC response of an MCP subject, as one line, and Text is the text content inside it.
	Response, Text []byte
}

// Request is a query in the vocabulary of SPEC §15. A subject passes on the fields its tool accepts and names
// the others in QueryOutcome.NotAccepted.
type Request struct {
	// Question is the query text, given to the tool as one string. Each tool splits it into terms itself.
	Question string `json:"question"`
	// AsOf is the evaluation date. Every request sets it (or IncludeAllTemporal), so that no result depends on
	// the day the harness runs.
	AsOf               string   `json:"as_of,omitempty"`
	IncludeAllTemporal bool     `json:"include_all_temporal,omitempty"`
	Audience           string   `json:"audience,omitempty"`
	Scope              string   `json:"scope,omitempty"`
	SensitivityMax     string   `json:"sensitivity_max,omitempty"`
	ExcludeDeprecated  *bool    `json:"exclude_deprecated,omitempty"`
	MaxTokenBudget     *int     `json:"max_token_budget,omitempty"`
	IncludeSummaries   *bool    `json:"include_summaries,omitempty"`
	HasCapabilities    []string `json:"has_capabilities,omitempty"`
	ExcludeStale       *bool    `json:"exclude_stale,omitempty"`
	FederationScope    string   `json:"federation_scope,omitempty"`
	// RawCLIArgs are appended unchanged to the command line of a command-line subject. A probe uses them to see
	// what a tool does with a flag it does not document.
	RawCLIArgs []string `json:"raw_cli_args,omitempty"`
}

// setFields lists the optional fields of the request that carry a value, by their JSON names, in a fixed order.
func (r Request) setFields() []string {
	var out []string
	add := func(set bool, name string) {
		if set {
			out = append(out, name)
		}
	}
	add(r.AsOf != "", "as_of")
	add(r.Audience != "", "audience")
	add(r.ExcludeDeprecated != nil, "exclude_deprecated")
	add(r.ExcludeStale != nil, "exclude_stale")
	add(r.FederationScope != "", "federation_scope")
	add(len(r.HasCapabilities) > 0, "has_capabilities")
	add(r.IncludeAllTemporal, "include_all_temporal")
	add(r.IncludeSummaries != nil, "include_summaries")
	add(r.MaxTokenBudget != nil, "max_token_budget")
	add(r.Scope != "", "scope")
	add(r.SensitivityMax != "", "sensitivity_max")
	return out
}

// Renormalise turns the raw output of a reference subject into the normalised result again, without running
// the tool. It is how the committed records are checked against the committed raw output. The boolean is
// false for a subject the harness has no normaliser for.
func Renormalise(subject string, op Operation, raw Raw) (*Validation, *QueryOutcome, bool, error) {
	switch {
	case subject == "kcp-cli" && op == OpValidate:
		v, err := normaliseCLIValidate(raw)
		return &v, nil, true, err
	case subject == "kcp-python" && op == OpValidate:
		v, err := normaliseParserValidate("python -m kcp", raw)
		return &v, nil, true, err
	case subject == "kcp-java" && op == OpValidate:
		v, err := normaliseParserValidate("java KcpCli", raw)
		return &v, nil, true, err
	case subject == "kcp-cli" && op == OpQuery:
		q, err := normaliseCLIQuery(raw)
		return nil, &q, true, err
	case subject == "kcp-mcp" && op == OpQuery:
		q, err := normaliseMCPQuery(raw)
		return nil, &q, true, err
	}
	return nil, nil, false, nil
}
