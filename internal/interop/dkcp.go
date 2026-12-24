package interop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/descoped/dkcp/compose"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/validate"
)

// DkcpName is the name of this implementation in records and reports.
const DkcpName = "dkcp"

// dkcpVersion stands in the records in place of a version number: the records of dkcp describe the source tree
// they are committed with, and TestDkcpRecordsAreCurrent keeps it so.
const dkcpVersion = "source"

// EvaluationTime is the clock of the dkcp subject. The reference tools read the wall clock, and every input has
// its bounds far from the present, so one fixed time gives the answer of any day (docs/interop.md, "The clock").
var EvaluationTime = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// Dkcp is this implementation as a subject. It calls the packages directly, so it needs no build and no
// reference tool, and the tests can make its records again.
type Dkcp struct {
	root string
}

// NewDkcp returns the subject for the repository at root.
func NewDkcp(root string) *Dkcp { return &Dkcp{root: root} }

// Name implements Subject.
func (*Dkcp) Name() string { return DkcpName }

// Version implements Subject.
func (*Dkcp) Version(context.Context) (string, error) { return dkcpVersion, nil }

func (d *Dkcp) read(rel string) ([]byte, error) {
	return readBounded(filepath.Join(d.root, filepath.FromSlash(rel)), maxInputFile)
}

// Validate implements Subject. The files beside the manifest are checked too, as `dkcp validate --check-files`
// does, because the reference tools always check that the file of a unit exists.
func (d *Dkcp) Validate(ctx context.Context, manifestPath string) (Validation, Raw, error) {
	data, err := d.read(manifestPath)
	if err != nil {
		return Validation{}, Raw{}, err
	}
	v := Validation{Verdict: VerdictValid, Errors: []string{}, Warnings: []string{}}
	m, diags := manifest.Parse(data, document.Limits{})
	if m == nil || diag.HasErrors(diags) {
		v.ParseError = true
	} else {
		units, relationships := len(m.Units.Or(nil)), len(m.Relationships.Or(nil))
		v.UnitCount, v.RelationshipCount, v.KCPVersion = &units, &relationships, m.KCPVersion.Or("")
		root, err := os.OpenRoot(filepath.Join(d.root, filepath.FromSlash(path.Dir(manifestPath))))
		if err != nil {
			return Validation{}, Raw{}, err
		}
		defer root.Close()
		diags = append(diags, validate.Validate(m, validate.Options{
			Now: EvaluationTime, Root: root, ManifestPath: path.Base(manifestPath), Context: ctx,
		})...)
	}
	for _, dg := range diags {
		line := string(dg.Code) + ": " + dg.Message
		switch dg.Severity {
		case diag.SeverityError:
			v.Errors = append(v.Errors, line)
		case diag.SeverityWarning:
			v.Warnings = append(v.Warnings, line)
		default:
			v.Infos = append(v.Infos, line)
		}
	}
	v.ErrorCount, v.WarningCount = len(v.Errors), len(v.Warnings)
	if v.ErrorCount > 0 {
		v.Verdict = VerdictInvalid
	}
	return v, Raw{}, nil
}

// Query implements Subject. The question becomes terms through query.SplitQuestion and is answered with the
// baseline scorer, which is the text of SPEC §15 in every step; the guarded scorer that `dkcp query` uses for a
// question differs from the text on purpose and would hide what is compared here.
func (d *Dkcp) Query(_ context.Context, manifestPath string, req Request) (QueryOutcome, Raw, error) {
	out := QueryOutcome{Request: req, NotAccepted: []string{}, Results: []Result{}}
	if len(req.RawCLIArgs) > 0 {
		out.NotAccepted = append(out.NotAccepted, "raw_cli_args")
	}
	data, err := d.read(manifestPath)
	if err != nil {
		return QueryOutcome{}, Raw{}, err
	}
	m, diags := manifest.Parse(data, document.Limits{})
	if m == nil || diag.HasErrors(diags) {
		out.Error = firstErrorCode(diags)
		return out, Raw{}, nil
	}
	terms, refused := query.SplitQuestion(req.Question)
	if refused != nil {
		out.Error = refused.Code
		return out, Raw{}, nil
	}
	q := query.Request{
		Terms: terms, Scorer: query.ScorerBaseline, Now: EvaluationTime,
		AsOf: req.AsOf, IncludeAllTemporal: req.IncludeAllTemporal,
		Audience: req.Audience, Scope: req.Scope, SensitivityMax: req.SensitivityMax,
		ExcludeDeprecated: req.ExcludeDeprecated, IncludeSummaries: req.IncludeSummaries,
		HasCapabilities: req.HasCapabilities, FederationScope: req.FederationScope,
		ExcludeStale: req.ExcludeStale != nil && *req.ExcludeStale,
	}
	if req.MaxTokenBudget != nil {
		q.MaxTokenBudget = new(int64(*req.MaxTokenBudget))
	}
	resp := query.Run(m, q)
	if resp.Error != nil {
		out.Error = resp.Error.Code
		return out, Raw{}, nil
	}
	for i, r := range resp.Results {
		res := Result{
			Rank: i + 1, ID: r.UnitID, Score: r.Score, MatchReason: orEmpty(r.MatchReason), Path: r.Path,
			Caution: r.Caution, MatchedAlias: r.MatchedAlias,
		}
		if r.TokenEstimate != nil {
			res.TokenEstimate = new(int(*r.TokenEstimate))
		}
		if r.SummaryUnit != nil {
			res.SummaryUnit = *r.SummaryUnit
		}
		out.Results = append(out.Results, res)
	}
	return out, Raw{}, nil
}

// Values implements Prober.
func (d *Dkcp) Values(_ context.Context, manifests []string) ([]ValuesOutcome, error) {
	out := make([]ValuesOutcome, len(manifests))
	for i, rel := range manifests {
		data, err := d.read(rel)
		if err != nil {
			return nil, err
		}
		m, diags := manifest.Parse(data, document.Limits{})
		if m == nil || diag.HasErrors(diags) {
			out[i] = ValuesOutcome{ParseError: true}
			continue
		}
		out[i] = ValuesOutcome{Values: pickValues(m.Map())}
	}
	return out, nil
}

// Signatures implements Prober.
func (*Dkcp) Signatures(_ context.Context, cases []SignatureCase) ([]SignatureOutcome, error) {
	out := make([]SignatureOutcome, len(cases))
	for i, c := range cases {
		env, err := signature.ParseEnvelope(c.Envelope)
		if err != nil {
			var refused *signature.Error
			if !errors.As(err, &refused) {
				return nil, fmt.Errorf("%s: %w", c.Name, err)
			}
			out[i] = SignatureOutcome{Result: SignatureMalformed, Reason: string(refused.Reason)}
			continue
		}
		res := signature.VerifyEnvelope(c.Manifest, env)
		if !res.Verified {
			out[i] = SignatureOutcome{Result: SignatureFailed, Reason: string(res.Reason)}
			continue
		}
		out[i] = SignatureOutcome{Result: SignatureVerified}
		for _, cand := range res.Candidates {
			out[i].Candidates = append(out[i].Candidates,
				fmt.Sprintf("%d %s %s %s", cand.Position, cand.KeyID, cand.Algorithm, cand.Status))
		}
	}
	return out, nil
}

// Digests implements Prober.
func (*Dkcp) Digests(ctx context.Context, cases []DigestCase) ([]DigestOutcome, error) {
	out := make([]DigestOutcome, len(cases))
	for i, c := range cases {
		root, err := os.OpenRoot(c.Dir)
		if err != nil {
			return nil, err
		}
		digest, err := integrity.Hash(ctx, root, c.Path, integrity.Algorithm(c.Algorithm))
		root.Close()
		if err != nil {
			var refused *integrity.Error
			if !errors.As(err, &refused) {
				return nil, fmt.Errorf("%s: %w", c.Name, err)
			}
			out[i] = DigestOutcome{Error: string(refused.Code)}
			continue
		}
		out[i] = DigestOutcome{Digest: digest.Value}
	}
	return out, nil
}

// Compositions implements Prober.
func (*Dkcp) Compositions(ctx context.Context, cases []CompositionCase) ([]CompositionOutcome, error) {
	out := make([]CompositionOutcome, len(cases))
	for i, c := range cases {
		root, err := os.OpenRoot(c.Dir)
		if err != nil {
			return nil, err
		}
		res := compose.Compose(ctx, compose.NewRootLoader(root, document.Limits{}), c.Entry, compose.Options{})
		root.Close()
		o := CompositionOutcome{Includes: []string{}, Units: []string{}}
		// The includes of the entry manifest only: they are what both sides report.
		for _, inc := range res.Includes {
			if inc.From == 0 {
				o.Includes = append(o.Includes, inc.Ref+" "+inc.Integrity.String())
			}
		}
		if res.Manifest == nil {
			o.Error = firstErrorCode(res.Diagnostics)
		} else {
			units := res.Manifest.Units.Or(nil)
			for j := range units {
				o.Units = append(o.Units, units[j].ID.Or(""))
			}
		}
		out[i] = o
	}
	return out, nil
}

// noErrorCode is recorded for a refusal that gives no error diagnostic. No code of dkcp has this form, so such an
// answer is an unclassified difference and the run fails.
const noErrorCode = "refused without an error diagnostic"

// firstErrorCode returns the code of the first error among diags.
func firstErrorCode(diags []diag.Diagnostic) string {
	if errs := diag.WithSeverity(diags, diag.SeverityError); len(errs) > 0 {
		return string(errs[0].Code)
	}
	return noErrorCode
}
