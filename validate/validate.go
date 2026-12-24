// Package validate applies the rules of the KCP specification to a manifest
// and reports what it finds as diagnostics.
//
// An error makes the manifest invalid. A warning marks something an author
// should fix and leaves the manifest valid. An info notice records a default
// that was applied or a recovery that was made.
//
// Where the specification, its fixtures and its reference code disagree, the
// behaviour here follows the fixtures first and the specification second;
// docs/spec-findings.md records each such choice.
//
// The static rules read the manifest and nothing else, and always run. The
// file system rules compare the manifest with the directory it sits in: a
// path that names no file, a content hash that does not match, a signature
// file the manifest does not declare. They run only when Options.Root is
// set; see FileLimits for their bounds.
package validate

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
)

// SpecVersion is the newest version of the KCP specification whose rules
// this package implements.
const SpecVersion = "0.34"

// Options configure Validate. The zero value applies every static rule that
// does not need the current time.
type Options struct {
	// Now is the time to judge validity windows against. When it is zero,
	// or outside the years 0000 to 9999, the one rule that needs the
	// current time (an expired valid_until with no successor) does not
	// run, and an info notice with the code temporal_expiry_not_checked
	// says so when the manifest has a valid_until that the rule would have
	// judged. The library never reads the clock itself.
	Now time.Time

	// Strict raises to an error the warnings for input that breaks a MUST of
	// the specification but that a consumer recovers from: a duplicate unit
	// id, an id or alias outside its pattern, and a trigger list over its
	// limits. A validator in CI wants these to fail; a consumer at run time
	// applies the recovery and continues.
	Strict bool

	// MaxDiagnostics is the most diagnostics Validate returns, the notice
	// of truncation included; zero means DefaultMaxDiagnostics, and the
	// smallest limit is 2. When there are more, the first MaxDiagnostics-1
	// in the order of the rules are listed, and the last entry, with the
	// code diagnostics_truncated, says how many are not. If any diagnostic
	// is an error, an error is among those listed, so the verdict does not
	// depend on the limit. With a limit of 3 or more, the diagnostics that
	// say the file system rules did not run or did not check everything
	// (root_unusable, file_checks_skipped) are always listed too. The same
	// manifest always gives the same list.
	MaxDiagnostics int

	// QualifiedIDs accepts a unit id that composition has put prefixes on:
	// one or more prefixes and an id, joined by colons, each part matching
	// the id pattern (SPEC §3.11, "<prefix>:<id>"). Set it for a manifest
	// that the compose package returned. In a manifest as written, a colon
	// in a unit id stays outside the pattern.
	QualifiedIDs bool

	// Root is the directory tree the manifest sits in, and switches the
	// file system rules on. When it is nil, Validate never touches the file
	// system and the three fields below are not read.
	//
	// Every file is reached through the root, so a unit path or a symbolic
	// link that leaves it is refused by the operating system. Unit paths
	// are relative to the directory of the manifest (SPEC §4.3); when
	// ManifestPath has a directory part, that directory is opened inside
	// Root and the rules are confined to it. Validate does not close Root.
	//
	// The file a unit path names is the one the operating system opens for
	// it. A ".." in a path is the parent of the directory before it only
	// when that is a directory and not a symbolic link; a path that goes up
	// from anything else is reported with path_ambiguous and not looked up.
	//
	// The rules report what the manifest says that the tree contradicts.
	// A file in the tree that no unit names is not reported: finding such
	// files is the work of package sync.
	Root *os.Root

	// ManifestPath is the path of the manifest relative to Root, with
	// forward slashes. Empty means "knowledge.yaml". The file need not
	// exist: a manifest that is not saved yet is validated against the
	// place it will have. The signature file is looked for at this path
	// with ".sig" added (SPEC §16.2a). A path with a ".." segment is
	// refused with root_unusable.
	ManifestPath string

	// Context ends the file system rules early when it is cancelled or its
	// deadline passes; nil means context.Background(). What was not checked
	// is counted in an info notice with the code file_checks_skipped.
	Context context.Context

	// Files bounds the work of the file system rules. The zero value
	// applies the defaults.
	Files FileLimits
}

// DefaultMaxDiagnostics is the limit on the number of diagnostics when
// Options.MaxDiagnostics is zero.
const DefaultMaxDiagnostics = 1000

// Validate returns the diagnostics for a manifest, sorted by source
// position. The manifest is valid when none of them is an error.
//
// With Options.Root set it also applies the file system rules. The same
// manifest and the same tree give the same diagnostics in the same order on
// every platform, with two exceptions that the rules name in their
// comments: a path that differs from a file name only in its Unicode normal
// form, and a run that a context or a limit ended early.
//
// It does not repeat the diagnostics of manifest.Parse; a caller that wants
// the full picture appends the two lists. A nil manifest gives no
// diagnostics, because Parse has already said why there is none.
func Validate(m *manifest.Manifest, opts Options) []diag.Diagnostic {
	if m == nil {
		return nil
	}
	c := newChecker(m, opts)
	for _, rule := range staticRules {
		rule(c)
	}
	if opts.Root != nil {
		checkFiles(c)
	}
	c.diags.Sort()
	return c.diags.Diagnostics()
}

func newChecker(m *manifest.Manifest, opts Options) *checker {
	limit := opts.MaxDiagnostics
	if limit <= 0 {
		limit = DefaultMaxDiagnostics
	}
	c := &checker{m: m, opts: opts, units: m.Units.Value(), byID: map[string]int{}, includes: includesOf(m), diags: diag.NewCollector(limit)}
	for i := range c.units {
		if id, ok := c.units[i].ID.Get(); ok && id != "" {
			if _, seen := c.byID[id]; !seen {
				c.byID[id] = i
			}
		}
	}
	return c
}

// staticRules are the rules that read only the manifest, in the order of the
// specification.
var staticRules = []func(*checker){
	checkRoot,
	checkUnits,
	checkReferences,
	checkRelationships,
	checkTemporal,
	checkDiscovery,
	checkAccess,
	checkGovernedUnits,
	checkPlaybooks,
	checkCharters,
	checkAuthorityLevels,
	checkGrantCeiling,
	checkDelegationAndCompliance,
	checkFederation,
	checkComposition,
	checkServing,
	checkTrustAndAuth,
	checkPaymentAndLimits,
	reportRulesNotRun,
}

type checker struct {
	m     *manifest.Manifest
	opts  Options
	diags *diag.Collector
	// units is the list as written. Validation judges what the author
	// wrote, so a later unit that repeats an id is checked like any other.
	units []manifest.Unit
	// byID maps a unit id to the index of its first occurrence.
	byID map[string]int
	// includes says which ids an include may supply.
	includes includes
	// unit is the id of the unit being checked, for diagnostics.
	unit string
	// expiryNotChecked is set when a window that the expiry rule would
	// judge was met and Options.Now is zero or not a usable time.
	expiryNotChecked bool
}

// maxSteps is the most steps a loc holds. The deepest path a rule builds
// has eight.
const maxSteps = 12

// loc is the path of a field in the manifest, such as
// units[3].hints.token_estimate. It is a short list of steps, passed by
// value, and becomes text only when a diagnostic is listed: most fields are
// never reported, and a rule that built the text for every field it looks
// at would spend most of its time doing that.
type loc struct {
	steps [maxSteps]locStep
	n     int
}

// locStep is a field name, or the index of a list entry when name is empty.
type locStep struct {
	name  string
	index int
}

// field returns the path of a root field. The name may hold several names
// joined by dots.
func field(name string) loc { return loc{}.field(name) }

// field returns the path of a field under l.
func (l loc) field(name string) loc {
	if l.n < maxSteps {
		l.steps[l.n] = locStep{name: name}
		l.n++
	}
	return l
}

// item returns the path of entry i of the list at l.
func (l loc) item(i int) loc {
	if l.n < maxSteps {
		l.steps[l.n] = locStep{index: i}
		l.n++
	}
	return l
}

// String renders the path. The names come from the rules; the one name
// that comes from the manifest, a custom authority action, is cut before it
// is added. So the length of a path is bounded.
func (l loc) String() string {
	var b strings.Builder
	for _, step := range l.steps[:l.n] {
		if step.name == "" {
			b.WriteByte('[')
			b.WriteString(strconv.Itoa(step.index))
			b.WriteByte(']')
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		b.WriteString(step.name)
	}
	return b.String()
}

// pos is a source position.
type pos struct{ line, column int }

// at is the position of a field's value.
func at[T any](o manifest.Opt[T]) pos {
	line, column := o.Pos()
	return pos{line, column}
}

// atBlock is the position of a mapping.
func atBlock(b manifest.Block) pos { return pos{b.Line, b.Column} }

// or returns p, or fallback when p is unknown.
func (p pos) or(fallback pos) pos {
	if p.line == 0 {
		return fallback
	}
	return p
}

// full reports whether a diagnostic of the severity would not be listed. A
// rule that loops over a long list checks it to stop early.
func (c *checker) full(sev diag.Severity) bool {
	return !c.diags.Accepts(sev)
}

func (c *checker) add(sev diag.Severity, code diag.Code, p pos, path loc, format string, args ...any) {
	// Which warnings strict validation raises is said once, in the table
	// of package diag.
	if c.opts.Strict && sev == diag.SeverityWarning && diag.RaisedByStrict(code) {
		sev = diag.SeverityError
	}
	// Nothing is built for a diagnostic that would not be listed: neither
	// the message nor the path.
	if !c.diags.Accepts(sev) {
		c.diags.Omit(1)
		return
	}
	c.diags.Add(c.build(sev, code, p, path, format, args...))
}

// notice adds a diagnostic that says what the run as a whole did not do. It
// is listed also when Options.MaxDiagnostics left out others: without it the
// list would read as the result of a complete run.
func (c *checker) notice(sev diag.Severity, code diag.Code, p pos, path loc, format string, args ...any) {
	c.diags.AddNotice(c.build(sev, code, p, path, format, args...))
}

func (c *checker) build(sev diag.Severity, code diag.Code, p pos, path loc, format string, args ...any) diag.Diagnostic {
	// A value from the manifest is cut before it is repeated in a message.
	for i, arg := range args {
		if text, ok := arg.(string); ok {
			args[i] = diag.Clip(text, diag.MaxValueLength)
		}
	}
	return diag.Diagnostic{
		Code:     code,
		Severity: sev,
		Message:  fmt.Sprintf(format, args...),
		Path:     path.String(),
		Unit:     diag.Clip(c.unit, diag.MaxValueLength),
		Line:     p.line,
		Column:   p.column,
	}
}

func (c *checker) errorf(code diag.Code, p pos, path loc, format string, args ...any) {
	c.add(diag.SeverityError, code, p, path, format, args...)
}

func (c *checker) warnf(code diag.Code, p pos, path loc, format string, args ...any) {
	c.add(diag.SeverityWarning, code, p, path, format, args...)
}

func (c *checker) infof(code diag.Code, p pos, path loc, format string, args ...any) {
	c.add(diag.SeverityInfo, code, p, path, format, args...)
}

// eachUnit calls f for every unit with the diagnostic context set to it.
func (c *checker) eachUnit(f func(i int, u *manifest.Unit, path loc)) {
	for i := range c.units {
		c.unit = c.units[i].ID.Value()
		f(i, &c.units[i], field("units").item(i))
	}
	c.unit = ""
}

// hasUnit reports whether a unit with the id is declared. Only canonical ids
// count; an alias is never a reference target (SPEC §4.2a).
func (c *checker) hasUnit(id string) bool {
	_, ok := c.byID[id]
	return ok
}

// unitByID returns the first unit with the id, or nil.
func (c *checker) unitByID(id string) *manifest.Unit {
	if i, ok := c.byID[id]; ok {
		return &c.units[i]
	}
	return nil
}

// includes says which ids the includes of the manifest can supply.
type includes struct {
	// flat is true when an include has no prefix. It can supply any id, also
	// one with a colon: the manifest it names may itself include others under
	// a prefix.
	flat     bool
	prefixes map[string]bool
}

func includesOf(m *manifest.Manifest) includes {
	out := includes{prefixes: map[string]bool{}}
	for _, include := range m.Composition.Value().Includes.Value() {
		// A prefix that cannot be read is "", so nothing is said to be
		// unknown because of it. The composition refuses such an entry.
		prefix := include.As.Value()
		out.flat = out.flat || prefix == ""
		out.prefixes[prefix] = true
	}
	return out
}

// supply reports whether an include may supply the unit with the id. Whether
// one does is known after the composition only.
func (in includes) supply(id string) bool {
	prefix, _, prefixed := strings.Cut(id, ":")
	return in.flat || prefixed && in.prefixes[prefix]
}

// maybeIncluded reports whether an include may supply a unit that this
// manifest does not declare, and says that the reference was not checked. A
// composed manifest has no includes left, so there every reference is checked.
func (c *checker) maybeIncluded(id string, p pos, path loc) bool {
	if !c.includes.supply(id) {
		return false
	}
	c.infof(diag.IncludedReferenceUnchecked, p, path,
		"unit %q is not in this manifest; an included manifest may supply it, which is not checked here", id)
	return true
}

// oneOf warns when a set value is not in the vocabulary.
func (c *checker) oneOf(o manifest.Opt[string], vocabulary []string, code diag.Code, path loc) {
	value, ok := o.Get()
	if !ok || contains(vocabulary, value) {
		return
	}
	c.warnf(code, at(o), path, "unknown value %q; known values are %s", value, list(vocabulary))
}

// blank reports whether a text says nothing: it is empty, or holds only
// white space. White space is the Unicode White_Space property, as it is for
// an empty trigger (manifest.TriggerKey). A required text that is blank is
// missing (finding A12): nothing can be read from it, as from no text.
func blank(text string) bool { return strings.TrimSpace(text) == "" }

// required warns when a field the specification marks REQUIRED inside an
// optional block is absent, invalid or blank.
func (c *checker) required(o manifest.Opt[string], parent pos, path loc) bool {
	if value, ok := o.Get(); ok && !blank(value) {
		return true
	}
	c.warnf(diag.RequiredFieldMissing, at(o).or(parent), path, "the required field is missing or empty")
	return false
}

// https warns when a set URL does not use HTTPS.
func (c *checker) https(o manifest.Opt[string], path loc) {
	if value, ok := o.Get(); ok && !isHTTPS(value) {
		c.warnf(diag.HTTPSRequired, at(o), path, "the URL %q must use https", value)
	}
}
