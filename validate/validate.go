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
// The rules are static: they read the manifest and nothing else. Rules that
// need the file system (a path that does not exist, a content hash that does
// not match) are not part of this package yet; see Options.
package validate

import (
	"fmt"
	"time"

	"github.com/descoped/descoped-kcp/diag"
	"github.com/descoped/descoped-kcp/manifest"
)

// SpecVersion is the newest version of the KCP specification whose rules
// this package implements.
const SpecVersion = "0.34"

// Options configure Validate. The zero value applies every static rule that
// does not need the current time.
type Options struct {
	// Now is the time to judge validity windows against. When it is zero,
	// the rules that need the current time (an expired valid_until with no
	// successor) are skipped. The library never reads the clock itself.
	Now time.Time

	// Strict raises to an error the warnings for input that breaks a MUST of
	// the specification but that a consumer recovers from: a duplicate unit
	// id, an id or alias outside its pattern, and a trigger list over its
	// limits. A validator in CI wants these to fail; a consumer at run time
	// applies the recovery and continues.
	Strict bool

	// File system rules are added here in a later version: a root directory
	// handle that enables the checks for a missing path, a content hash that
	// does not match and a directory unit that contains the manifest. With
	// no such field set, Validate never touches the file system.
}

// Validate returns the diagnostics for a manifest, sorted by source
// position. The manifest is valid when none of them is an error.
//
// It does not repeat the diagnostics of manifest.Parse; a caller that wants
// the full picture appends the two lists. A nil manifest gives no
// diagnostics, because Parse has already said why there is none.
func Validate(m *manifest.Manifest, opts Options) []diag.Diagnostic {
	if m == nil {
		return nil
	}
	c := &checker{m: m, opts: opts, units: m.Units.Value(), byID: map[string]int{}}
	for i := range c.units {
		if id, ok := c.units[i].ID.Get(); ok && id != "" {
			if _, seen := c.byID[id]; !seen {
				c.byID[id] = i
			}
		}
	}
	for _, rule := range staticRules {
		rule(c)
	}
	// The seam for file system rules: a second list, run only when Options
	// carries a root directory.
	if opts.Strict {
		for i := range c.out {
			if c.out[i].Severity == diag.SeverityWarning && strictCodes[c.out[i].Code] {
				c.out[i].Severity = diag.SeverityError
			}
		}
	}
	diag.Sort(c.out)
	return c.out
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
}

// strictCodes are the warnings Options.Strict raises to errors.
var strictCodes = map[diag.Code]bool{
	diag.DuplicateUnitID: true,
	diag.UnitIDPattern:   true,
	diag.AliasPattern:    true,
	diag.AliasCollision:  true,
	diag.TriggerTooLong:  true,
	diag.TooManyTriggers: true,
}

type checker struct {
	m     *manifest.Manifest
	opts  Options
	out   []diag.Diagnostic
	units []manifest.Unit
	// byID maps a unit id to the index of its first occurrence.
	byID map[string]int
	// unit is the id of the unit being checked, for diagnostics.
	unit string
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

func (c *checker) add(sev diag.Severity, code diag.Code, p pos, path, format string, args ...any) {
	c.out = append(c.out, diag.Diagnostic{
		Code:     code,
		Severity: sev,
		Message:  fmt.Sprintf(format, args...),
		Path:     path,
		Unit:     c.unit,
		Line:     p.line,
		Column:   p.column,
	})
}

func (c *checker) errorf(code diag.Code, p pos, path, format string, args ...any) {
	c.add(diag.SeverityError, code, p, path, format, args...)
}

func (c *checker) warnf(code diag.Code, p pos, path, format string, args ...any) {
	c.add(diag.SeverityWarning, code, p, path, format, args...)
}

func (c *checker) infof(code diag.Code, p pos, path, format string, args ...any) {
	c.add(diag.SeverityInfo, code, p, path, format, args...)
}

// eachUnit calls f for every unit with the diagnostic context set to it.
func (c *checker) eachUnit(f func(i int, u *manifest.Unit, path string)) {
	for i := range c.units {
		c.unit = c.units[i].ID.Value()
		f(i, &c.units[i], fmt.Sprintf("units[%d]", i))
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

// oneOf warns when a set value is not in the vocabulary.
func (c *checker) oneOf(o manifest.Opt[string], vocabulary []string, code diag.Code, path string) {
	value, ok := o.Get()
	if !ok || contains(vocabulary, value) {
		return
	}
	c.warnf(code, at(o), path, "unknown value %q; known values are %s", value, list(vocabulary))
}

// required warns when a field the specification marks REQUIRED inside an
// optional block is absent, invalid or empty.
func (c *checker) required(o manifest.Opt[string], parent pos, path string) bool {
	if value, ok := o.Get(); ok && value != "" {
		return true
	}
	c.warnf(diag.RequiredFieldMissing, at(o).or(parent), path, "the required field is missing or empty")
	return false
}

// https warns when a set URL does not use HTTPS.
func (c *checker) https(o manifest.Opt[string], path string) {
	if value, ok := o.Get(); ok && !isHTTPS(value) {
		c.warnf(diag.HTTPSRequired, at(o), path, "the URL %q must use https", value)
	}
}
