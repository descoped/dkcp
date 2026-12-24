package interop

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
)

// The three verdicts of a validation.
const (
	// VerdictValid: the tool accepted the manifest (warnings may be present).
	VerdictValid = "valid"
	// VerdictInvalid: the tool rejected the manifest, at parse or at validation.
	VerdictInvalid = "invalid"
	// VerdictError: the tool failed without giving a verdict (an uncaught exception, a timeout).
	VerdictError = "error"
)

// A Record is what one subject did with one input in one operation. Records are the unit of comparison.
type Record struct {
	Subject        string    `json:"subject"`
	SubjectVersion string    `json:"subject_version"`
	Operation      Operation `json:"operation"`
	// Input is the manifest, as a path relative to the repository root.
	Input string `json:"input"`
	// InputSHA256 is the SHA-256 of the manifest's bytes, so a record names exactly what was run.
	InputSHA256 string `json:"input_sha256"`
	// Case names the query case; empty for a validation.
	Case string `json:"case,omitempty"`
	// ExitCode is the exit status of the tool, or absent for a subject that is not one process per operation.
	ExitCode   *int          `json:"exit_code,omitempty"`
	Validation *Validation   `json:"validation,omitempty"`
	Expected   *Expectation  `json:"expected,omitempty"`
	Query      *QueryOutcome `json:"query,omitempty"`
	// The answers of the operations a probe asks for; see Prober.
	Values      *ValuesOutcome      `json:"values,omitempty"`
	Signature   *SignatureOutcome   `json:"signature,omitempty"`
	Digest      *DigestOutcome      `json:"digest,omitempty"`
	Composition *CompositionOutcome `json:"composition,omitempty"`
}

// Validation is the normalised result of a validate operation.
type Validation struct {
	// Verdict is one of VerdictValid, VerdictInvalid and VerdictError.
	Verdict string `json:"verdict"`
	// ParseError is true when the tool rejected the manifest while parsing, before validation.
	ParseError bool `json:"parse_error"`
	// Errors and Warnings are the tool's own messages, in the order it printed them.
	Errors   []string `json:"errors"`
	Warnings []string `json:"warnings"`
	// Infos are the messages of the severity below a warning. Only dkcp has one.
	Infos        []string `json:"infos,omitempty"`
	ErrorCount   int      `json:"error_count"`
	WarningCount int      `json:"warning_count"`
	// UnitCount and RelationshipCount are nil when the tool did not print them.
	UnitCount         *int `json:"unit_count"`
	RelationshipCount *int `json:"relationship_count"`
	// KCPVersion is the manifest's kcp_version as the tool printed it; empty when it printed none.
	KCPVersion string `json:"kcp_version,omitempty"`
}

// Expectation is a conformance fixture's own expected outcome, and whether the subject met it.
type Expectation struct {
	// File is the fixture's expected file, relative to the repository root.
	File string `json:"file"`
	// Valid, UnitCount and RelationshipCount are nil when the fixture does not state them.
	Valid                    *bool `json:"valid"`
	ParseError               bool  `json:"parse_error"`
	ParseErrorAlsoAcceptable bool  `json:"parse_error_also_acceptable"`
	UnitCount                *int  `json:"unit_count"`
	RelationshipCount        *int  `json:"relationship_count"`
	// Warnings is the number of warnings the fixture lists, or nil when it has no such field.
	Warnings *int `json:"warnings"`
	// HasValues is true when the fixture asserts parsed values; a command-line tool does not show them, so
	// they are never checked here.
	HasValues bool `json:"has_values"`
	// WarningsBesidesMissingFiles is the number of the subject's warnings that are not about a unit file that
	// does not exist on disk. Only these count for the rule "warnings expected"; see Expectation.judge.
	WarningsBesidesMissingFiles int `json:"warnings_besides_missing_files"`
	// VerdictAgrees compares only acceptance: the fixture expects the manifest to be accepted, and the subject
	// accepted it, or both reject.
	VerdictAgrees bool `json:"verdict_agrees"`
	// Agrees is true when every rule of the suite that the subject's output can show holds.
	Agrees bool `json:"agrees"`
	// Disagreements names each rule that does not hold.
	Disagreements []string `json:"disagreements"`
}

// QueryOutcome is the normalised result of a query operation.
type QueryOutcome struct {
	Request Request `json:"request"`
	// NotAccepted lists the fields of the request that the tool has no way to receive.
	NotAccepted []string `json:"request_fields_not_accepted"`
	// Results are the units the tool returned, in its order.
	Results []Result `json:"results"`
	// Echo is the question as the tool printed it back, when it prints one. It differs from the request's
	// question when the tool took something else on its command line for a part of the question.
	Echo string `json:"question_echoed,omitempty"`
	// Message is what the tool printed in place of results, for example that nothing matched.
	Message string `json:"message,omitempty"`
	// Error is the tool's error code or error text when it refused the query.
	Error string `json:"error,omitempty"`
}

// Result is one unit in a query result. A field the tool does not report is absent.
type Result struct {
	Rank        int      `json:"rank"`
	ID          string   `json:"id"`
	Score       int      `json:"score"`
	MatchReason []string `json:"match_reason"`
	Path        string   `json:"path"`
	Caution     string   `json:"caution,omitempty"`
	// TokenEstimate and SummaryUnit are reported by the bridge only.
	TokenEstimate       *int   `json:"token_estimate,omitempty"`
	SummaryUnit         string `json:"summary_unit,omitempty"`
	MatchedAlias        string `json:"matched_alias,omitempty"`
	RequiresAttestation bool   `json:"requires_attestation,omitempty"`
}

// key orders records and pairs them between two subjects.
func (r Record) key() string {
	return string(r.Operation) + "\x00" + r.Input + "\x00" + r.Case
}

// label is the human-readable form of key.
func (r Record) label() string {
	if r.Case != "" {
		return fmt.Sprintf("%s %s [%s]", r.Operation, r.Input, r.Case)
	}
	return fmt.Sprintf("%s %s", r.Operation, r.Input)
}

// SortRecords puts records in their canonical order: by operation, input, case and subject.
func SortRecords(recs []Record) {
	slices.SortStableFunc(recs, func(a, b Record) int {
		return cmp.Or(cmp.Compare(a.key(), b.key()), cmp.Compare(a.Subject, b.Subject))
	})
}

// MarshalRecords encodes records in the canonical form: sorted records, object keys in alphabetical order,
// two-space indentation, no HTML escaping, one trailing newline. Equal record sets give equal bytes.
func MarshalRecords(recs []Record) ([]byte, error) {
	sorted := slices.Clone(recs)
	SortRecords(sorted)
	if sorted == nil {
		sorted = []Record{}
	}
	return canonicalJSON(sorted)
}

// canonicalJSON encodes v with alphabetical object keys. Encoding through a generic value is what sorts the
// keys: encoding/json writes struct fields in declaration order and map keys in sorted order.
func canonicalJSON(v any) ([]byte, error) {
	first, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(first))
	dec.UseNumber()
	var generic any
	if err := dec.Decode(&generic); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(generic); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// UnmarshalRecords decodes a record file and rejects unknown fields, so a record written by a newer harness is
// not read as something else.
func UnmarshalRecords(data []byte) ([]Record, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var recs []Record
	if err := dec.Decode(&recs); err != nil {
		return nil, err
	}
	return recs, nil
}

// maxRecordFile bounds the size of a record file read from disk.
const maxRecordFile = 64 << 20

// ReadRecords reads one record file.
func ReadRecords(path string) ([]Record, error) {
	data, err := readBounded(path, maxRecordFile)
	if err != nil {
		return nil, err
	}
	recs, err := UnmarshalRecords(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return recs, nil
}

// readBounded reads a whole file and refuses one larger than limit. The limit is on the read itself, so a file
// that grows while it is read cannot get past it.
func readBounded(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s: over the limit of %d bytes", path, limit)
	}
	return data, nil
}
