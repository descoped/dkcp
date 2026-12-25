// Package drift reports where a manifest and the files it describes no
// longer agree. It has no model, opens no network connection and writes
// nothing.
//
// Check brings together what four packages know:
//
//   - every field a sync would change (package sync). Content that is not
//     the content of the declared hash is content_hash_mismatch; the other
//     fields are computed_field_absent and computed_field_stale. There is no
//     tolerance for an estimate that is a little off: a manifest without
//     drift is one that a sync does not change;
//   - the paths of the units (package validate): path_not_found and the
//     other rules for a path;
//   - the signature file (packages validate and signature): one that is
//     declared and missing, one that is malformed, and signature_stale for
//     one that does not cover the bytes of the manifest. It says nothing
//     about who signed;
//   - the files that a scaffold would find and no unit covers (package
//     scaffold): unlisted_file.
//
// A manifest that omits the computed fields (sync.ComputedField) has no drift
// for a field that is absent.
//
// It adds what the manifest says about itself: units with a review marker,
// units whose validated is older than their freshness policy allows, and
// references to units that do not exist.
//
// A diagnostic of error severity is drift. A warning is not, unless the
// caller asks for strictness: a review marker is a warning, so that a build
// can pass between the change of a file and the day somebody has read it.
// Some codes that a validator gives as warnings are errors here, because
// they are the drift this package is for: a path that names no file, or
// names it in a way that only some platforms find, signature_file_missing
// and the references to unknown units.
//
// What was not compared is neither drift nor the absence of it. Content that
// was not read, because of a limit or an error of the file system, and a
// signature file in an algorithm this build does not have make the report
// not Complete, with diagnostics of info severity.
package drift

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/scaffold"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/sync"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/validate"
)

// Options configure Check. Root and Now are required.
type Options struct {
	// Root and ManifestPath are those of sync.Options.
	Root         *os.Root
	ManifestPath string
	// Now is the clock the age of validated is judged by.
	Now time.Time
	// Hashes says whether a unit without a content_hash is drift: with
	// sync.HashAll it is.
	Hashes sync.HashPolicy
	// Files bounds the reading of the content of the units.
	Files validate.FileLimits
	// Scan says which files a unit has to cover. Its Manifest field is not
	// read. Without Include or without Exclude, that list is the one in the
	// scaffold.ScanField of the manifest.
	Scan scaffold.ScanOptions
	// MaxDiagnostics is the most diagnostics a report lists, the notice of
	// truncation included; zero means validate.DefaultMaxDiagnostics. The
	// infos are left out first and the errors last. It limits the list and
	// nothing else: Counts, Drifted and Complete are about everything that
	// was found.
	MaxDiagnostics int
}

// maxFindings is the most diagnostics a check holds in memory while it
// works. It is far over what a manifest of 1 MiB gives. A check that meets
// it all the same is not complete.
const maxFindings = 1 << 18

// Counts are the numbers of findings by severity.
type Counts struct{ Error, Warning, Info int }

// Report is the result of a check.
type Report struct {
	// Diagnostics are the findings, sorted by source position. The
	// diagnostic of a file that no unit covers has the path of the file in
	// Source.
	Diagnostics []diag.Diagnostic
	// Counts are the numbers of all findings, those that are not listed
	// included.
	Counts Counts
	// Complete is false when something was not compared: a limit, the end of
	// the context or an error of the file system kept content from being
	// read, or the signature could not be checked. The diagnostic
	// file_checks_skipped or signature_not_checked then says what was left
	// out. A report that is not complete and has no drift says nothing about
	// the manifest, and it must not be read as "no drift".
	Complete bool
}

// Drifted reports whether the manifest has drifted from its files: there is
// a finding of error severity, or with strict a warning. It does not depend
// on how many diagnostics are listed.
func (r *Report) Drifted(strict bool) bool {
	return r.Counts.Error > 0 || strict && r.Counts.Warning > 0
}

type checker struct {
	opts  Options
	m     *manifest.Manifest
	units []manifest.Unit
	found *diag.Collector
	// incomplete says why the check did not see everything.
	incomplete bool
}

// Check compares the manifest in src with the files under opts.Root.
//
// A manifest that cannot be synced at all has no report: the error is the
// *sync.Error of sync.NewPlan. An include or exclude pattern that is none is
// the *scaffold.Error of the scan.
func Check(ctx context.Context, src []byte, opts Options) (*Report, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	plan, err := sync.NewPlan(ctx, src, sync.Options{
		Root: opts.Root, ManifestPath: opts.ManifestPath, Now: opts.Now, Hashes: opts.Hashes, Files: opts.Files,
		MaxDiagnostics: maxFindings,
	})
	if err != nil {
		return nil, err
	}
	m, _ := manifest.Parse(src, document.Limits{}) // NewPlan read the same bytes
	limit := opts.MaxDiagnostics
	if limit <= 0 {
		limit = validate.DefaultMaxDiagnostics
	}
	c := &checker{opts: opts, m: m, units: m.Units.Value(), found: diag.NewCollector(maxFindings)}
	c.fields(plan)
	c.files(plan)
	c.references()
	c.age()
	c.unreviewed(plan)
	c.signature(src)
	if err := c.unlisted(ctx); err != nil {
		return nil, err
	}
	c.found.Sort()
	report := &Report{Diagnostics: c.found.Shortened(limit), Complete: !c.incomplete && !c.found.Truncated()}
	for _, d := range c.found.Diagnostics() {
		switch d.Severity {
		case diag.SeverityError:
			report.Counts.Error++
		case diag.SeverityWarning:
			report.Counts.Warning++
		default:
			report.Counts.Info++
		}
	}
	return report, nil
}

// add adds a finding about a unit, or about the root for an index below 0.
func (c *checker) add(code diag.Code, i int, field, format string, args ...any) {
	severity, _ := diag.DefaultSeverity(code)
	d := diag.Diagnostic{Code: code, Severity: severity, Message: fmt.Sprintf(format, args...), Path: field}
	if i >= 0 {
		u := &c.units[i]
		d.Path = fmt.Sprintf("units[%d].%s", i, field)
		d.Unit, d.Line, d.Column = clip(u.ID.Value()), u.Line, u.Column
	}
	c.found.Add(d)
}

func clip(text string) string { return diag.Clip(text, diag.MaxValueLength) }

// fields reports what a sync would change. Its review marker and the date of
// the manifest are left out: they record the change of another field, and
// that one is reported.
func (c *checker) fields(plan *sync.Plan) {
	for _, change := range plan.Changes() {
		old, now := clip(change.Old), clip(change.New)
		switch {
		case change.Field == sync.ReviewField, change.Reason == sync.ReasonManifestChanged:
		case change.Reason == sync.ReasonContentChanged:
			since := ""
			if day, ok := c.units[change.Index].Validated.Get(); ok {
				since = "; the unit was validated " + clip(day)
			}
			c.add(diag.ContentHashMismatch, change.Index, change.Field,
				"the content changed: it has the digest %s, but the manifest declares %s%s", now, old, since)
		case change.Reason == sync.ReasonAbsent:
			c.add(diag.ComputedFieldAbsent, change.Index, change.Field, "the field is missing; a sync would write %s", now)
		default:
			c.add(diag.ComputedFieldStale, change.Index, change.Field, "the field is %q, but the value computed from the files is %s", old, now)
		}
	}
}

// raised are the codes that are more serious here than where they come from.
//
// The five about a path say that it names no file, or none on every
// platform. All of them are errors, so the answer does not depend on the
// file system: a name in another letter case is path_case_mismatch where the
// file system ignores case and where it does not, and a name in another
// Unicode form is path_name_mismatch on one and path_not_found on the other.
//
// The last two are the codes of a unit whose fields could not be compared,
// or not be made true: "no drift was found" would be wrong about it.
var raised = map[diag.Code]bool{
	diag.PathNotFound:            true,
	diag.PathCaseMismatch:        true,
	diag.PathNameMismatch:        true,
	diag.PathAmbiguous:           true,
	diag.PathNotPortable:         true,
	diag.SignatureFileMissing:    true,
	diag.DanglingDependsOn:       true,
	diag.DanglingReference:       true,
	diag.DanglingRelationship:    true,
	diag.SyncReviewMarkerUnknown: true,
	diag.SyncNotEditable:         true,
}

func raise(d diag.Diagnostic) diag.Diagnostic {
	if raised[d.Code] {
		d.Severity = diag.SeverityError
	}
	return d
}

// files passes on what the sync could not look at.
func (c *checker) files(plan *sync.Plan) {
	ds := plan.Diagnostics()
	c.incomplete = c.incomplete || !plan.Complete() || diag.Has(ds, diag.DiagnosticsTruncated)
	unread := map[string]bool{}
	for _, i := range plan.Unread() {
		unread[fmt.Sprintf("units[%d", i)] = true
	}
	explained := map[string]bool{}
	for _, d := range ds {
		if unit, _, ok := strings.Cut(d.Path, "]"); ok && raise(d).Severity == diag.SeverityError {
			explained[unit] = true
		}
	}
	for _, d := range ds {
		unit, _, _ := strings.Cut(d.Path, "]")
		switch {
		case unread[unit] && aboutReading[d.Code]:
			// That content was not read says nothing about it. The report
			// is not complete, and this says which unit is the reason.
			d.Severity = diag.SeverityInfo
			c.found.Add(d)
			continue
		case d.Code == diag.SyncUnitSkipped && explained[unit]:
			continue // the error about the same unit says why
		}
		c.found.Add(raise(d))
	}
}

// aboutReading are the codes that say of a unit that its content was not
// read. For a validator a declared hash that was not verified is an error;
// here the question is whether the content changed, and that is not known.
var aboutReading = map[diag.Code]bool{
	diag.SyncUnitSkipped:        true,
	diag.PathUnreadable:         true,
	diag.ContentHashNotVerified: true,
}

// unreviewed reports the units with a review marker, with the digest a person
// can give to an acceptance to confirm this content and no later one.
func (c *checker) unreviewed(plan *sync.Plan) {
	for _, d := range sync.Unreviewed(c.m) {
		var i int
		if _, err := fmt.Sscanf(d.Path, "units[%d]", &i); err == nil {
			if digest := plan.Digest(i); !digest.IsZero() {
				d.Message += "; current digest of the content: " + digest.String()
			}
		}
		c.found.Add(d)
	}
}

// references reports the references to units that do not exist, and those
// that were not checked because an included manifest may supply the unit.
func (c *checker) references() {
	for _, d := range validate.Validate(c.m, validate.Options{Now: c.opts.Now, MaxDiagnostics: maxFindings}) {
		switch d.Code {
		case diag.DiagnosticsTruncated:
			c.incomplete = true
		case diag.DanglingDependsOn, diag.DanglingReference, diag.DanglingRelationship, diag.IncludedReferenceUnchecked:
			c.found.Add(raise(d))
		}
	}
}

// age reports the units that are stale by the freshness policy that applies
// to them (SPEC §3.7).
func (c *checker) age() {
	today := temporal.Day(c.opts.Now)
	for i := range c.units {
		u := &c.units[i]
		most, ok := c.m.EffectiveFreshnessPolicy(u).Value().MaxAgeDays.Get()
		if !ok {
			continue
		}
		// An error is a value that is no date. Stale reads it as stale.
		validated, _ := temporal.ParseField(u.Validated)
		if !temporal.Stale(validated, today, most) {
			continue
		}
		if days, ok := temporal.AgeDays(validated, today); ok {
			c.add(diag.UnitStale, i, "validated", "the unit was validated %d days ago; its freshness policy allows %d", days, most)
		} else {
			c.add(diag.UnitStale, i, "validated", "validated is not a date, so compliance with the freshness policy of %d days cannot be determined", most)
		}
	}
}

// signature reports what is wrong with the signature file, and whether it
// covers the manifest.
func (c *checker) signature(src []byte) {
	envelope, ds := validate.SignatureFile(c.m, validate.Options{Root: c.opts.Root, ManifestPath: c.opts.ManifestPath})
	for _, d := range ds {
		c.found.Add(raise(d))
	}
	if envelope == nil {
		return
	}
	const field = "trust.content_integrity.signing"
	result := signature.Verify(src, envelope)
	if result.Verified {
		return
	}
	for _, candidate := range result.Candidates {
		if candidate.Status == signature.StatusFailed {
			c.add(diag.SignatureStale, -1, field,
				"the signature file does not match the current manifest (%s); sign it again", candidate.Reason)
			return
		}
	}
	c.incomplete = true
	c.add(diag.SignatureNotChecked, -1, field, "the signature file was not checked: %s", result.Reason)
}

// unlisted reports the files that a scaffold would find and no unit covers.
// A unit covers the file at its path, and every file below its path when it
// names a directory. The paths are compared as text: a unit that names a
// link does not cover the file behind it.
func (c *checker) unlisted(ctx context.Context) error {
	dir, name := path.Split(c.opts.ManifestPath)
	scan := c.opts.Scan
	include, exclude, err := scaffold.Patterns(c.m)
	if err != nil {
		return err
	}
	if len(scan.Include) == 0 {
		scan.Include = include
	}
	if len(scan.Exclude) == 0 {
		scan.Exclude = exclude
	}
	scan.Manifest = name
	if scan.Manifest == "" {
		scan.Manifest = integrity.DefaultManifest
	}
	root := c.opts.Root
	if dir = path.Clean(dir); dir != "." {
		sub, err := root.OpenRoot(filepath.FromSlash(dir))
		if err != nil {
			return &sync.Error{Code: diag.RootUnusable, Err: err}
		}
		defer sub.Close()
		root = sub
	}
	found, err := scaffold.Scan(ctx, root, scan)
	var failed *scaffold.Error
	if errors.As(err, &failed) {
		if failed.Code == scaffold.CodePatternInvalid {
			return failed
		}
		c.incomplete = true
		c.found.AddNotice(diag.Diagnostic{Code: diag.FileChecksSkipped, Severity: diag.SeverityInfo,
			Message: "the scan for files without a unit failed: " + failed.Error()})
		return nil
	}
	covered := make(map[string]bool, len(c.units))
	for i := range c.units {
		covered[path.Clean(c.units[i].Path.Value())] = true
	}
	for _, file := range found.Files {
		at := file
		for at != "." && !covered[at] {
			at = path.Dir(at)
		}
		if covered[at] {
			continue
		}
		c.found.Add(diag.Diagnostic{Code: diag.UnlistedFile, Severity: diag.SeverityError,
			Message: fmt.Sprintf("the file %q has no unit; add a unit, or exclude the file from the scan", clip(file)), Source: file})
	}
	return nil
}
