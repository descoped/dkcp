package query_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
)

// This file is the independent review of the package: a second model of the
// query, written from SPEC.md (tag v0.34.0) and the register
// docs/spec-findings.md before the code of the package was read, and a
// comparison of the two on generated manifests.
//
// The model works on the plain values a manifest is written with (text,
// numbers, booleans, lists and maps), not on package manifest, so the reading
// of every field is checked too. It is written for plainness and not for
// speed. A comment gives the line of SPEC.md a step comes from, or the entry
// of the register when the text is silent.

// ---------------------------------------------------------------------------
// The model: values

type rvMap = map[string]any

// rvText reads a text field: any scalar gives its source text (finding P1).
// written is false for a field that is not there or null.
func rvText(m rvMap, key string) (text string, written, readable bool) {
	switch v := m[key].(type) {
	case nil:
		return "", false, false
	case string:
		return v, true, true
	case bool:
		return fmt.Sprint(v), true, true
	case int64:
		return fmt.Sprint(v), true, true
	}
	return "", true, false
}

// rvTrue reads a boolean field: only the YAML 1.2 boolean counts, anything
// else is undeclared (SPEC.md:149-151). All of them default to false.
func rvTrue(m rvMap, key string) bool { return m[key] == true }

func rvInt(m rvMap, key string) (n int64, written, readable bool) {
	v, there := m[key]
	if !there || v == nil {
		return 0, false, false
	}
	n, ok := v.(int64)
	return n, true, ok
}

func rvBlock(m rvMap, key string) (block rvMap, written, readable bool) {
	v, there := m[key]
	if !there || v == nil {
		return nil, false, false
	}
	block, ok := v.(rvMap)
	return block, true, ok
}

// rvList reads a list of text. lost says that something the author wrote in
// it could not be read: the value is no list, or an entry is no text.
func rvList(m rvMap, key string) (items []string, written, lost bool) {
	v, there := m[key]
	if !there || v == nil {
		return nil, false, false
	}
	list, ok := v.([]any)
	if !ok {
		return nil, true, true
	}
	for i := range list {
		text, there, readable := rvText(rvMap{"x": list[i]}, "x")
		if !there || !readable {
			lost = true
			continue
		}
		items = append(items, text)
	}
	return items, true, lost
}

// ---------------------------------------------------------------------------
// The model: text

// rvNormal is NFC, simple case folding, NFC (finding Q2).
func rvNormal(text string) string {
	fold := rvFold()
	var b strings.Builder
	for _, r := range rvFormC(text) {
		if to, ok := fold[r]; ok {
			r = to
		}
		b.WriteRune(r)
	}
	return rvFormC(b.String())
}

// rvFormC is Normalization Form C with no limit on the marks in a row, which
// norm.NFC has (finding R7). A text without marks in a row is left to
// norm.NFC. For any other the three steps are written out: decompose, order
// each pair of neighbours until none is out of order, and compose by a table
// of the pairs that compose.
func rvFormC(text string) string {
	class := func(r rune) uint8 { return norm.NFD.PropertiesString(string(r)).CCC() }
	run, longest := 0, 0
	for _, r := range text {
		if run++; r < 0x300 {
			run = 0
		}
		longest = max(longest, run)
	}
	if longest < 8 {
		return norm.NFC.String(text)
	}
	var runes []rune
	for _, r := range text {
		runes = append(runes, []rune(norm.NFD.String(string(r)))...)
	}
	for i := range runes {
		for j := i; j > 0 && class(runes[j]) != 0 && class(runes[j-1]) > class(runes[j]); j-- {
			runes[j-1], runes[j] = runes[j], runes[j-1]
		}
	}
	pairs := rvPairs()
	var out []rune
	starter := -1
	for _, r := range runes {
		if starter >= 0 {
			free := true
			for _, between := range out[starter+1:] {
				free = free && class(between) != 0 && class(between) < class(r)
			}
			if composed, ok := pairs[[2]rune{out[starter], r}]; ok && free {
				out[starter] = composed
				continue
			}
		}
		if class(r) == 0 {
			starter = len(out)
		}
		out = append(out, r)
	}
	return string(out)
}

// rvPairs is every pair of code points that Form C composes: a code point
// that is in Form C decomposes into its last code point and what the others
// compose to.
var rvPairs = sync.OnceValue(func() map[[2]rune]rune {
	pairs := map[[2]rune]rune{}
	for r := rune(0xC0); r <= unicode.MaxRune; r++ {
		if !utf8.ValidRune(r) || !norm.NFC.IsNormalString(string(r)) {
			continue
		}
		parts := []rune(norm.NFD.String(string(r)))
		if len(parts) < 2 {
			continue
		}
		last := len(parts) - 1
		if first := []rune(norm.NFC.String(string(parts[:last]))); len(first) == 1 {
			pairs[[2]rune{first[0], parts[last]}] = r
		}
	}
	return pairs
})

// rvFold is the simple case folding of every code point that has one: the
// entries with status C and S of the Unicode file CaseFolding.txt. The full
// folding of golang.org/x/text/cases gives the entries with status C, which
// are those that fold to one code point. The entries with status S are the
// code points that have a longer full folding, written out here.
var rvFold = sync.OnceValue(func() map[rune]rune {
	fold := map[rune]rune{'\u1E9E': '\u00DF', '\u1FBC': '\u1FB3', '\u1FCC': '\u1FC3', '\u1FFC': '\u1FF3',
		'\u1FD3': '\u0390', '\u1FE3': '\u03B0', '\uFB05': '\uFB06'}
	for i := range rune(8) {
		fold[0x1F88+i], fold[0x1F98+i], fold[0x1FA8+i] = 0x1F80+i, 0x1F90+i, 0x1FA0+i
	}
	folder := cases.Fold()
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if !utf8.ValidRune(r) {
			continue
		}
		if to := []rune(folder.String(string(r))); len(to) == 1 && to[0] != r {
			fold[r] = to[0]
		}
	}
	// Cherokee folds to the capital letters, which were encoded first.
	// golang.org/x/text/cases goes the other way; CaseFolding.txt has
	// "13F8; C; 13F0" and "AB70; C; 13A0".
	for r := rune(0x13A0); r <= 0x13F5; r++ {
		delete(fold, r)
	}
	for i := range rune(6) {
		fold[0x13F8+i] = 0x13F0 + i
	}
	for i := range rune(80) {
		fold[0xAB70+i] = 0x13A0 + i
	}
	return fold
})

// rvContains is case-insensitive substring (SPEC.md:4131-4133), on text that
// is in normal form already.
func rvContains(field, term string) bool { return strings.Contains(field, term) }

// rvContainsWords is the rule of the scorer guarded: the term stands in the
// field and both its ends are word boundaries (finding Q9). A word is a
// longest run of letters, digits and combining marks; a character of a
// script written without spaces is a word of its own.
func rvContainsWords(field, term string) bool {
	f, t := []rune(field), []rune(term)
	boundary := func(at int) bool {
		if at == 0 || at == len(f) {
			return true
		}
		return !(rvWordRune(f[at-1]) && rvWordRune(f[at]) && !rvUnspaced(f[at-1]) && !rvUnspaced(f[at]))
	}
	for at := 0; at+len(t) <= len(f); at++ {
		if slices.Equal(f[at:at+len(t)], t) && boundary(at) && boundary(at+len(t)) {
			return true
		}
	}
	return false
}

func rvWordRune(r rune) bool { return unicode.In(r, unicode.L, unicode.Nd, unicode.M) }

func rvUnspaced(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar)
}

// ---------------------------------------------------------------------------
// The model: time

// rvSpan is a stretch of time with both ends included.
type rvSpan struct{ from, to time.Time }

func rvDay(y int, m time.Month, d int) *rvSpan {
	start := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return &rvSpan{start, start.AddDate(0, 0, 1).Add(-1)}
}

func rvInstant(y int, m time.Month, d, h, min int) *rvSpan {
	at := time.Date(y, m, d, h, min, 0, 0, time.UTC)
	return &rvSpan{at, at}
}

// rvDates holds every date the generator writes and what it means, worked
// out by hand: a date is the whole UTC day, a datetime with an offset is an
// instant, anything else cannot be read (finding Q7).
var rvDates = map[string]*rvSpan{
	"2025-12-31":                rvDay(2025, 12, 31),
	"2026-06-14":                rvDay(2026, 6, 14),
	"2026-06-15":                rvDay(2026, 6, 15),
	"2026-06-16":                rvDay(2026, 6, 16),
	"2027-01-01":                rvDay(2027, 1, 1),
	"2024-02-29":                rvDay(2024, 2, 29),
	"2026-06-15T00:00:00Z":      rvInstant(2026, 6, 15, 0, 0),
	"2026-06-15T09:00:00Z":      rvInstant(2026, 6, 15, 9, 0),
	"2026-06-15T12:00:00Z":      rvInstant(2026, 6, 15, 12, 0),
	"2026-06-15T18:00:00Z":      rvInstant(2026, 6, 15, 18, 0),
	"2026-06-16T01:00:00+02:00": rvInstant(2026, 6, 15, 23, 0),
	"2026-06-14T23:30:00-01:00": rvInstant(2026, 6, 15, 0, 30),
	"2026-06-16T00:00:00Z":      rvInstant(2026, 6, 16, 0, 0),
	"2026-02-30":                nil,
	"2025-02-29":                nil,
	"2026-6-15":                 nil,
	"2026-06-15T12:00:00":       nil,
	"2026-06-15 12:00:00Z":      nil,
	"2026-06-15T24:00:00Z":      nil,
	"tomorrow":                  nil,
	"":                          nil,
	" 2026-06-15":               nil,
	"20260615":                  nil,
}

// rvDate reads a date or a datetime. The dates of the generator are in the
// table above; any other text is read here, character by character
// (TestModelDates checks this reading against the table).
func rvDate(text string) *rvSpan {
	if span, ok := rvDates[text]; ok {
		return span
	}
	return rvReadDate(text)
}

func rvReadDate(text string) *rvSpan {
	ok := true
	number := func(at, digits, low, high int) int {
		n := 0
		for i := at; i < at+digits; i++ {
			if i >= len(text) || text[i] < '0' || text[i] > '9' {
				ok = false
				return 0
			}
			n = n*10 + int(text[i]-'0')
		}
		ok = ok && low <= n && n <= high
		return n
	}
	sign := func(at int, any string) byte {
		if at >= len(text) || !strings.Contains(any, text[at:at+1]) {
			ok = false
			return 0
		}
		return text[at]
	}
	year, month, day := number(0, 4, 0, 9999), number(5, 2, 1, 12), number(8, 2, 1, 31)
	sign(4, "-")
	sign(7, "-")
	if !ok || time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC).Day() != day {
		return nil
	}
	if len(text) == 10 {
		return rvDay(year, time.Month(month), day)
	}
	sign(10, "T")
	hour, minute, second := number(11, 2, 0, 23), number(14, 2, 0, 59), number(17, 2, 0, 59)
	sign(13, ":")
	sign(16, ":")
	at, nanos := 19, 0
	if ok && at < len(text) && text[at] == '.' {
		scale := 100_000_000
		for at++; at < len(text) && '0' <= text[at] && text[at] <= '9'; at++ {
			nanos += scale * int(text[at]-'0')
			ok = ok && scale > 0
			scale /= 10
		}
		ok = ok && at > 20
	}
	offset := 0
	switch sign(at, "Z+-") {
	case 'Z':
		ok = ok && at+1 == len(text)
	case '+':
		offset = number(at+1, 2, 0, 23)*60 + number(at+4, 2, 0, 59)
		sign(at+3, ":")
		ok = ok && at+6 == len(text)
	case '-':
		offset = -number(at+1, 2, 0, 23)*60 - number(at+4, 2, 0, 59)
		sign(at+3, ":")
		ok = ok && at+6 == len(text)
	}
	if !ok {
		return nil
	}
	moment := time.Date(year, time.Month(month), day, hour, minute, second, nanos, time.UTC).
		Add(-time.Duration(offset) * time.Minute)
	if moment.Year() < 0 || moment.Year() > 9999 {
		return nil
	}
	return &rvSpan{moment, moment}
}

var rvDateNames = func() []string {
	names := make([]string, 0, len(rvDates))
	for name := range rvDates {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}()

// rvNow is the evaluation time: noon of 2026-06-15 in UTC, written in a zone
// where it is already the 16th.
var rvNow = time.Date(2026, 6, 16, 2, 0, 0, 0, time.FixedZone("", 14*3600))

// ---------------------------------------------------------------------------
// The model: the answer

type rvResult struct {
	id, path, caution, substitutedFor, alias string
	score                                    int
	reasons                                  []string
	estimate                                 *int64
	summary                                  *string
	temporal                                 string
}

type rvAnswer struct {
	errors   []string // every error code that applies; one of them must be given
	results  []rvResult
	excluded [][2]string
	exact    bool
	used     int64
	budget   bool
	warnings []string
	// before[a][b] says that b must be loaded before a.
	before map[string]map[string]bool
}

const rvUnknownLevel = 99

// rvLevel ranks one sensitivity field: SPEC.md:4077 gives the order.
func rvLevel(m rvMap, key string) (rank int, written bool) {
	text, written, _ := rvText(m, key)
	if !written {
		return 0, false
	}
	if at := slices.Index([]string{"public", "internal", "confidential", "restricted"}, text); at >= 0 {
		return at, true
	}
	return rvUnknownLevel, true
}

// rvSensitivity is the level a ceiling is compared with (finding Q8, from
// SPEC.md:3104-3116 and :641): higher number, more sensitive.
func rvSensitivity(root, unit rvMap) int {
	visibility, own, ok := rvBlock(unit, "visibility")
	if own && !ok {
		return rvUnknownLevel
	}
	if rank, written := rvLevel(visibility, "default"); written {
		return rank
	}
	flat := -1
	if rank, written := rvLevel(unit, "sensitivity"); written {
		flat = rank
	}
	compliance, written, ok := rvBlock(unit, "compliance")
	if written && !ok {
		return rvUnknownLevel
	}
	if rank, written := rvLevel(compliance, "sensitivity"); written {
		flat = max(flat, rank)
	}
	// A visibility block of the unit replaces the root's (SPEC.md:1123).
	if !own {
		visibility, written, ok := rvBlock(root, "visibility")
		if written && !ok {
			return rvUnknownLevel
		}
		if rank, written := rvLevel(visibility, "default"); written {
			return max(flat, rank)
		}
	}
	if flat >= 0 {
		return flat
	}
	compliance, written, ok = rvBlock(root, "compliance")
	if written && !ok {
		return rvUnknownLevel
	}
	if rank, written := rvLevel(compliance, "sensitivity"); written {
		return rank
	}
	return rvUnknownLevel // SPEC.md:2813: undeclared is unknown, not public
}

// rvTemporal gives one field of the effective temporal block: the unit's, or
// the root's when the unit does not write it (SPEC.md:3567).
func rvTemporal(root, unit rvMap, key string) (text string, written, readable bool) {
	own, there, ok := rvBlock(unit, "temporal")
	if there && !ok {
		return "", true, false
	}
	if text, written, readable = rvText(own, key); written {
		return text, written, readable
	}
	defaults, there, ok := rvBlock(root, "temporal")
	if there && !ok {
		return "", true, false
	}
	return rvText(defaults, key)
}

// rvSuccessor gives the effective superseded_by. It is a reference and not a
// limiting field, so a value that cannot be read is undeclared (P1) and the
// root's applies.
func rvSuccessor(root, unit rvMap) string {
	own, _, _ := rvBlock(unit, "temporal")
	if to, _, readable := rvText(own, "superseded_by"); readable {
		return to
	}
	defaults, _, _ := rvBlock(root, "temporal")
	to, _, _ := rvText(defaults, "superseded_by")
	return to
}

// rvTemporalBlock is the effective block a result carries under
// include_all_temporal (SPEC.md:4458), as text; "" when there is none. A
// bound that is not text is left out; the warning validity_unreadable says so
// (finding R6).
func rvTemporalBlock(root, unit rvMap) string {
	show := func(key, value string) string {
		if value == "" {
			return ""
		}
		return key + "=" + value + ";"
	}
	bound := func(key string) string {
		text, _, _ := rvTemporal(root, unit, key)
		return show(key, text)
	}
	return bound("valid_from") + bound("valid_until") + show("superseded_by", rvSuccessor(root, unit))
}

// rvActive is SPEC.md:4442-4446 with both bounds included (:3559-3561) and a
// date read as the whole day.
func rvActive(root, unit rvMap, at rvSpan) bool {
	from, to := at.from, at.to
	if text, written, readable := rvTemporal(root, unit, "valid_from"); written {
		span := rvDate(text)
		if !readable || span == nil {
			return false
		}
		if span.from.After(from) {
			from = span.from
		}
	}
	if text, written, readable := rvTemporal(root, unit, "valid_until"); written {
		span := rvDate(text)
		if !readable || span == nil {
			return false
		}
		if span.to.Before(to) {
			to = span.to
		}
	}
	return !from.After(to)
}

// rvStale is SPEC.md:4177-4184. The unit's policy replaces the root's as a
// whole (SPEC.md:1080).
func rvStale(root, unit rvMap, today rvSpan) bool {
	policy, written, ok := rvBlock(unit, "freshness_policy")
	if !written {
		policy, written, ok = rvBlock(root, "freshness_policy")
	}
	if !written {
		return false
	}
	age, limited, readable := rvInt(policy, "max_age_days")
	switch {
	case !ok, limited && !readable:
		age = 0
	case !limited:
		return false
	}
	text, written, readable := rvText(unit, "validated")
	if !written {
		return false
	}
	span := rvDate(text)
	if !readable || span == nil {
		return true
	}
	days := int64(today.from.Sub(span.from.Truncate(24*time.Hour)) / (24 * time.Hour))
	return days > age
}

func rvCapability(name string) string { return strings.TrimPrefix(name, "tool:") }

// rvTriggers are the triggers a consumer reads (SPEC.md:2550-2554, P8, E11).
func rvTriggers(unit rvMap) []string {
	written, _, _ := rvList(unit, "triggers")
	var out []string
	for _, trigger := range written {
		cut := string([]rune(trigger)[:min(60, len([]rune(trigger)))])
		key := rvNormal(cut)
		if strings.TrimSpace(key) == "" || slices.Contains(out, key) || len(out) == 20 {
			continue
		}
		out = append(out, key)
	}
	return out
}

// rvRequestErrors lists every code a request is refused with (E2).
func rvRequestErrors(req query.Request) (codes []string) {
	add := func(bad bool, code string) {
		if bad {
			codes = append(codes, code)
		}
	}
	oneOf := func(value string, allowed ...string) bool { return value == "" || slices.Contains(allowed, value) }
	add(req.Now.IsZero(), "now_missing")
	year := req.Now.UTC().Year()
	add(year < 0 || year > 9999, "now_invalid")
	add(len(req.Terms) > 64, "too_many_terms")
	for _, term := range req.Terms {
		add(!utf8.ValidString(term), "term_invalid")
		add(utf8.RuneCountInString(term) > 256, "term_too_long")
	}
	add(!oneOf(req.Scorer, "baseline", "guarded"), "scorer_unknown")
	add(!oneOf(req.SensitivityMax, "public", "internal", "confidential", "restricted"), "sensitivity_max_unknown")
	add(!oneOf(req.OnMissingEstimate, "include", "size_bytes", "exclude"), "on_missing_estimate_unknown")
	add(!oneOf(req.FederationScope, "local", "declared"), "federation_scope_unknown")
	add(req.MaxTokenBudget != nil && *req.MaxTokenBudget < 0, "max_token_budget_negative")
	add(req.Limit != nil && *req.Limit < 0, "limit_negative")
	add(len(req.HasCapabilities) > 1024, "too_many_capabilities")
	add(req.AsOf != "" && rvDate(req.AsOf) == nil, "as_of_invalid")
	// SPEC.md:4463-4465, with only the date of today as the default (E4).
	add(req.IncludeAllTemporal && req.AsOf != "" && rvDate(req.AsOf) != nil && req.AsOf != req.Now.UTC().Format("2006-01-02"),
		"temporal_query_conflict")
	return codes
}

// rvAsk answers a request over a manifest.
func rvAsk(root rvMap, req query.Request) rvAnswer {
	var out rvAnswer
	if out.errors = rvRequestErrors(req); len(out.errors) > 0 {
		return out
	}
	isTrue := func(p *bool) bool { return p == nil || *p }
	year, month, day := req.Now.UTC().Date()
	today := *rvDay(year, month, day)
	at := today
	if req.AsOf != "" {
		at = *rvDate(req.AsOf)
	}
	guarded := req.Scorer == "guarded"

	var terms []string
	for _, term := range req.Terms {
		if term = rvNormal(term); term != "" && !slices.Contains(terms, term) {
			terms = append(terms, term)
		}
	}
	scores := func(field, term string) bool {
		if guarded && utf8.RuneCountInString(term) < 3 {
			return rvContainsWords(field, term)
		}
		return rvContains(field, term)
	}
	// notFor gives the first entry that matches (SPEC.md:4372-4373), and
	// whether something in the list could not be read.
	notFor := func(m rvMap) (entry string, matched bool) {
		entries, _, _ := rvList(m, "not_for")
		for _, entry := range entries {
			for _, term := range terms {
				if guarded && rvContainsWords(rvNormal(entry), term) || !guarded && rvContains(rvNormal(entry), term) {
					return entry, true
				}
			}
		}
		return "", false
	}

	// The units: the first of each id (SPEC.md:3678).
	type unit struct {
		rvMap
		id      string
		place   int
		code    string
		score   int
		reasons []string
		alias   string
		caution string
	}
	var units []*unit
	byID := map[string]*unit{}
	noID, repeated := false, false
	list, _ := root["units"].([]any)
	for _, item := range list {
		m := item.(rvMap)
		id, _, _ := rvText(m, "id")
		switch {
		case id == "":
			noID = true
		case byID[id] != nil:
			repeated = true
		default:
			u := &unit{rvMap: m, id: id, place: len(units)}
			units = append(units, u)
			byID[id] = u
		}
	}

	// Supersession (SPEC.md:3563-3566): the successor is active and passes
	// the audience filter. The entry that closes a cycle is ignored (E8).
	successor := map[*unit]*unit{}
	for _, u := range units {
		if to := byID[rvSuccessor(root, u.rvMap)]; to != nil {
			successor[u] = to
		}
	}
	cycle := false
	walked := map[*unit]bool{}
	for _, start := range units {
		path := map[*unit]bool{}
		for u := start; u != nil && !walked[u]; {
			path[u] = true
			next := successor[u]
			if path[next] {
				delete(successor, u)
				cycle = true
				next = nil
			}
			u = next
		}
		for u := range path {
			walked[u] = true
		}
	}
	hasAudience := func(u *unit) bool {
		if req.Audience == "" {
			return true
		}
		list, _, _ := rvList(u.rvMap, "audience")
		canon := func(s string) string { return strings.ReplaceAll(s, "devops", "operator") } // SPEC.md:2398
		return slices.ContainsFunc(list, func(entry string) bool { return canon(entry) == canon(req.Audience) })
	}
	superseded := func(u *unit) bool {
		next := successor[u]
		return !req.IncludeAllTemporal && next != nil && rvActive(root, next.rvMap, at) && hasAudience(next)
	}
	// notForLost says that a term might match an entry that nobody can read:
	// the text is silent, and Q9 records what follows.
	notForLost := func(m rvMap) bool {
		_, _, lost := rvList(m, "not_for")
		return lost && len(terms) > 0
	}
	strictHit := func(u *unit) bool {
		_, matched := notFor(u.rvMap)
		return (matched || notForLost(u.rvMap)) && rvTrue(u.rvMap, "not_for_strict")
	}

	// predicate gives the first filter that leaves the unit out.
	predicate := func(u *unit) string {
		textOr := func(key, def string) string {
			if text, _, readable := rvText(u.rvMap, key); readable {
				return text
			}
			return def
		}
		if !hasAudience(u) { // SPEC.md:4075
			return "audience"
		}
		if req.Scope != "" && textOr("scope", "global") != req.Scope { // :4076, :3737
			return "scope"
		}
		if req.Kind != "" && textOr("kind", "knowledge") != req.Kind { // :1779
			return "kind"
		}
		if req.Format != "" && textOr("format", "") != req.Format {
			return "format"
		}
		if isTrue(req.ExcludeDeprecated) && rvTrue(u.rvMap, "deprecated") { // :4080
			return "deprecated"
		}
		if req.SensitivityMax != "" { // :4077
			ceiling, _ := rvLevel(rvMap{"x": req.SensitivityMax}, "x")
			switch level := rvSensitivity(root, u.rvMap); {
			case level == rvUnknownLevel:
				return "sensitivity_unknown"
			case level > ceiling:
				return "sensitivity"
			}
		}
		if req.HasCapabilities != nil { // :4161-4169
			needs, _, lost := rvList(u.rvMap, "requires_capabilities")
			if lost {
				return "capabilities"
			}
			for _, need := range needs {
				if !slices.ContainsFunc(req.HasCapabilities, func(has string) bool {
					return rvCapability(has) == rvCapability(need)
				}) {
					return "capabilities"
				}
			}
		}
		if req.ExcludeStale && rvStale(root, u.rvMap, today) {
			return "stale"
		}
		if !req.IncludeAllTemporal && !rvActive(root, u.rvMap, at) {
			return "outside_validity"
		}
		return ""
	}

	// Score, not_for, supersession.
	var candidates []*unit
	for _, u := range units {
		if u.code = predicate(u); u.code != "" {
			continue
		}
		id, _, _ := rvText(u.rvMap, "id")
		path, _, _ := rvText(u.rvMap, "path")
		intent, _, _ := rvText(u.rvMap, "intent")
		aliases, _, _ := rvList(u.rvMap, "aliases")
		triggers := rvTriggers(u.rvMap)
		found := map[string]bool{}
		for _, term := range terms { // SPEC.md:4129-4133
			if slices.ContainsFunc(triggers, func(trigger string) bool { return scores(trigger, term) }) {
				u.score += 5
				found["trigger"] = true
			}
			if scores(rvNormal(intent), term) {
				u.score += 3
				found["intent"] = true
			}
			inID, inPath := scores(rvNormal(id), term), scores(rvNormal(path), term)
			inAlias := slices.ContainsFunc(aliases, func(alias string) bool { return scores(rvNormal(alias), term) })
			if inID || inPath || inAlias {
				u.score++
			}
			found["id"] = found["id"] || inID
			found["path"] = found["path"] || inPath
			found["alias"] = found["alias"] || inAlias
		}
		for _, reason := range []string{"alias", "id", "intent", "path", "trigger"} {
			if found[reason] {
				u.reasons = append(u.reasons, reason)
			}
		}
		for _, alias := range aliases {
			if u.alias == "" && slices.ContainsFunc(terms, func(term string) bool { return scores(rvNormal(alias), term) }) {
				u.alias = alias
			}
		}
		if len(terms) > 0 && u.score == 0 {
			u.code = "no_match"
			continue
		}
		if entry, matched := notFor(u.rvMap); matched { // SPEC.md:4376-4382
			if rvTrue(u.rvMap, "not_for_strict") {
				u.code = "not_for_strict"
				continue
			}
			u.score = max(1, u.score/2)
			u.caution = "not_for match: '" + entry + "'"
		} else if strictHit(u) {
			u.code = "not_for_unreadable"
			continue
		}
		if superseded(u) {
			u.code = "superseded"
			continue
		}
		candidates = append(candidates, u)
	}

	// SPEC.md:4135-4136, with the caution between score and declaration
	// order because of :4379-4380 (finding Q9).
	slices.SortStableFunc(candidates, func(a, b *unit) int {
		if a.score != b.score {
			return b.score - a.score
		}
		if (a.caution == "") != (b.caution == "") {
			if a.caution == "" {
				return -1
			}
			return 1
		}
		return a.place - b.place
	})

	// Budget (SPEC.md:4145-4155, Q4, Q5).
	cost := func(u *unit) (tokens int64, known bool) {
		hints, _, _ := rvBlock(u.rvMap, "hints")
		if n, _, ok := rvInt(hints, "token_estimate"); ok && n >= 0 {
			return n, true
		}
		// SPEC.md:4154-4155 looks at token_estimate only. The other two
		// values of on_missing_estimate count the bytes (Q4).
		bySize := req.OnMissingEstimate == "size_bytes" || req.OnMissingEstimate == "exclude"
		if n, _, ok := rvInt(hints, "size_bytes"); bySize && ok && n >= 0 {
			tokens = n / 4
			if n%4 != 0 {
				tokens++
			}
			return tokens, true
		}
		return 0, false
	}
	type taken struct{ unit, instead *unit }
	var picks []taken
	if req.MaxTokenBudget == nil {
		for _, u := range candidates {
			picks = append(picks, taken{unit: u})
		}
	} else {
		left := *req.MaxTokenBudget
		returned := map[*unit]bool{}
		for _, u := range candidates {
			if returned[u] {
				continue
			}
			tokens, known := cost(u)
			if !known && req.OnMissingEstimate == "exclude" {
				u.code = "estimate_missing"
				continue
			}
			if tokens <= left {
				left -= tokens
				returned[u] = true
				picks = append(picks, taken{unit: u})
				continue
			}
			u.code = "over_budget"
			hints, _, _ := rvBlock(u.rvMap, "hints")
			name, _, _ := rvText(hints, "summary_unit")
			summary := byID[name]
			if !isTrue(req.IncludeSummaries) || summary == nil || summary == u || returned[summary] ||
				predicate(summary) != "" || superseded(summary) || strictHit(summary) {
				continue
			}
			tokens, known = cost(summary)
			if tokens > left || !known && req.OnMissingEstimate == "exclude" {
				continue
			}
			left -= tokens
			returned[summary] = true
			picks = append(picks, taken{unit: summary, instead: u})
		}
	}

	// The cap (SPEC.md:4138, Q5).
	limit := 5
	if req.MaxTokenBudget != nil {
		limit = 0
	}
	if req.Limit != nil {
		limit = *req.Limit
	}
	if limit > 0 && len(picks) > limit {
		for _, pick := range picks[limit:] {
			if pick.unit.code == "" {
				pick.unit.code = "limit"
			}
		}
		picks = picks[:limit]
	}

	out.budget, out.exact = req.MaxTokenBudget != nil, true
	isResult := map[*unit]bool{}
	for _, pick := range picks {
		u, from := pick.unit, pick.unit
		result := rvResult{alias: u.alias}
		if pick.instead != nil {
			from = pick.instead
			result.substitutedFor, result.alias = from.id, ""
		}
		isResult[u] = true
		result.id, result.score, result.reasons, result.caution = u.id, from.score, from.reasons, from.caution
		result.path, _, _ = rvText(u.rvMap, "path")
		hints, _, _ := rvBlock(u.rvMap, "hints")
		if n, _, ok := rvInt(hints, "token_estimate"); ok {
			result.estimate = &n
		}
		if name, _, ok := rvText(hints, "summary_unit"); ok && name != "" {
			result.summary = &name
		}
		if req.IncludeAllTemporal {
			result.temporal = rvTemporalBlock(root, u.rvMap)
		}
		tokens, known := cost(u)
		out.used += tokens
		out.exact = out.exact && known
		out.results = append(out.results, result)
	}
	for _, u := range units {
		if !isResult[u] {
			out.excluded = append(out.excluded, [2]string{u.id, u.code})
		}
	}

	warn := func(when bool, code string) {
		if when {
			out.warnings = append(out.warnings, code)
		}
	}
	warn(repeated, "duplicate_unit_id")
	warn(req.FederationScope == "declared", "federation_scope_local")
	_, rootHit := notFor(root)
	warn(rootHit, "manifest_not_for_match")
	warn(!rootHit && notForLost(root), "not_for_unreadable")
	warn(cycle, "temporal_superseded_cycle")
	warn(noID, "unit_id_missing")
	warn(out.budget && !out.exact, "budget_estimate_missing")
	// A rule that could not judge a unit it let through says so, once for
	// each field. wrong is a value that is there and has another type.
	wrong := func(m rvMap, key string) bool {
		v := m[key]
		switch v.(type) {
		case nil:
			return false
		case []any, rvMap:
			return true
		}
		_, isBool := v.(bool)
		return (key == "deprecated" || key == "not_for_strict") && !isBool
	}
	about := map[string]bool{}
	for _, pick := range picks {
		u, ranked := pick.unit.rvMap, pick.unit
		if pick.instead != nil {
			ranked = pick.instead
		}
		unread := ranked.caution == "" && notForLost(ranked.rvMap)
		about["not_for"] = about["not_for"] || unread
		about["strict"] = about["strict"] || (unread || ranked.caution != "") && wrong(ranked.rvMap, "not_for_strict")
		about["deprecated"] = about["deprecated"] || isTrue(req.ExcludeDeprecated) && wrong(u, "deprecated")
		about["scope"] = about["scope"] || req.Scope != "" && wrong(u, "scope")
		about["kind"] = about["kind"] || req.Kind != "" && wrong(u, "kind")
		for _, key := range []string{"valid_from", "valid_until"} {
			text, written, readable := rvTemporal(root, u, key)
			about["window"] = about["window"] || req.IncludeAllTemporal && written && (!readable || rvDate(text) == nil)
		}
		own, _, _ := rvBlock(u, "temporal")
		if own["superseded_by"] == nil {
			own, _, _ = rvBlock(root, "temporal")
		}
		about["superseded_by"] = about["superseded_by"] || wrong(own, "superseded_by")
	}
	warn(about["not_for"], "not_for_unreadable")
	warn(about["window"], "validity_unreadable")
	for _, field := range []string{"strict", "deprecated", "scope", "kind", "superseded_by"} {
		warn(about[field], "wrong_type")
	}

	// Dependencies (SPEC.md:2522-2528): the entry that closes a cycle is
	// ignored.
	kept := map[*unit][]*unit{}
	state := map[*unit]int{}
	var walk func(u *unit)
	walk = func(u *unit) {
		state[u] = 1
		names, _, _ := rvList(u.rvMap, "depends_on")
		for _, name := range names {
			if to := byID[name]; to != nil && state[to] != 1 {
				kept[u] = append(kept[u], to)
				if state[to] == 0 {
					walk(to)
				}
			}
		}
		state[u] = 2
	}
	for _, u := range units {
		if state[u] == 0 {
			walk(u)
		}
	}
	out.before = map[string]map[string]bool{}
	for _, u := range units {
		needs := map[string]bool{}
		var collect func(u *unit)
		collect = func(u *unit) {
			for _, to := range kept[u] {
				if !needs[to.id] {
					needs[to.id] = true
					collect(to)
				}
			}
		}
		collect(u)
		out.before[u.id] = needs
	}
	// The load order reads the depends_on of the results and of all they
	// need.
	partial := false
	for _, u := range units {
		loaded := isResult[u]
		for _, pick := range picks {
			loaded = loaded || out.before[pick.unit.id][u.id]
		}
		_, _, lost := rvList(u.rvMap, "depends_on")
		partial = partial || loaded && lost
	}
	warn(partial, "wrong_type")
	slices.Sort(out.warnings)
	return out
}

// rvCompare says where a response differs from the model's answer.
func rvCompare(got query.Response, want rvAnswer) string {
	if len(want.errors) > 0 {
		if got.Error == nil {
			return fmt.Sprintf("no error, want one of %v", want.errors)
		}
		if !slices.Contains(want.errors, got.Error.Code) {
			return fmt.Sprintf("error %s, want one of %v", got.Error.Code, want.errors)
		}
		if got.Results != nil || got.Excluded != nil || got.LoadOrder != nil || got.Warnings != nil ||
			got.BudgetExact != nil || got.BudgetUsed != nil || got.Scoring != "" {
			return "a refused request has more than its error"
		}
		return ""
	}
	if got.Error != nil {
		return "error " + got.Error.Code + ", want none"
	}
	show := func(id string, score int, reasons []string, more ...any) string {
		return fmt.Sprintf("%s=%d%v%q", id, score, reasons, more)
	}
	num := func(n *int64) string {
		if n == nil {
			return "-"
		}
		return fmt.Sprint(*n)
	}
	str := func(s *string) string {
		if s == nil {
			return "-"
		}
		return "+" + *s
	}
	block := func(t *query.Temporal) (text string) {
		if t == nil {
			return ""
		}
		for _, field := range [][2]string{{"valid_from", t.ValidFrom}, {"valid_until", t.ValidUntil}, {"superseded_by", t.SupersededBy}} {
			if field[1] != "" {
				text += field[0] + "=" + field[1] + ";"
			}
		}
		return text
	}
	var g, w, ids []string
	for _, r := range got.Results {
		g = append(g, show(r.UnitID, r.Score, r.MatchReason, r.Path, r.Caution, r.SubstitutedFor, r.MatchedAlias, num(r.TokenEstimate), str(r.SummaryUnit), block(r.Temporal)))
		ids = append(ids, r.UnitID)
	}
	for _, r := range want.results {
		w = append(w, show(r.id, r.score, r.reasons, r.path, r.caution, r.substitutedFor, r.alias, num(r.estimate), str(r.summary), r.temporal))
	}
	if !slices.Equal(g, w) {
		return fmt.Sprintf("results\n got %s\nwant %s", strings.Join(g, "\n     "), strings.Join(w, "\n     "))
	}
	g, w = nil, nil
	for _, e := range got.Excluded {
		g = append(g, e.UnitID+":"+e.Code)
	}
	for _, e := range want.excluded {
		w = append(w, e[0]+":"+e[1])
	}
	if !slices.Equal(g, w) {
		return fmt.Sprintf("excluded\n got %v\nwant %v", g, w)
	}
	if want.budget != (got.BudgetExact != nil) || want.budget != (got.BudgetUsed != nil) {
		return "budget figures present without a budget, or absent with one"
	}
	if want.budget && (*got.BudgetExact != want.exact || *got.BudgetUsed != want.used) {
		return fmt.Sprintf("budget exact=%v used=%d, want %v %d", *got.BudgetExact, *got.BudgetUsed, want.exact, want.used)
	}
	var codes []string
	for _, warning := range got.Warnings {
		codes = append(codes, string(warning.Code))
	}
	slices.Sort(codes)
	if !slices.Equal(codes, want.warnings) {
		return fmt.Sprintf("warnings %v, want %v", codes, want.warnings)
	}
	// Load order: the ids of the results, each after what it depends on.
	if len(got.LoadOrder) != len(ids) {
		return fmt.Sprintf("load_order %v of results %v", got.LoadOrder, ids)
	}
	free := true
	for i, id := range got.LoadOrder {
		if !slices.Contains(ids, id) || slices.Contains(got.LoadOrder[:i], id) {
			return fmt.Sprintf("load_order %v of results %v", got.LoadOrder, ids)
		}
		for _, later := range got.LoadOrder[i+1:] {
			if want.before[id][later] {
				return fmt.Sprintf("load_order %v: %s needs %s", got.LoadOrder, id, later)
			}
			free = free && !want.before[later][id]
		}
	}
	if free && !slices.Equal(got.LoadOrder, ids) {
		return fmt.Sprintf("load_order %v without a dependency, results %v", got.LoadOrder, ids)
	}
	return ""
}

// ---------------------------------------------------------------------------
// The generator

// rvPick gives a number from 0 to n-1. It is a random source or the bytes of
// a fuzz input.
type rvPick func(n int) int

func (pick rvPick) one(of ...string) string { return of[pick(len(of))] }
func (pick rvPick) chance(percent int) bool { return pick(100) < percent }

var rvWords = []string{
	"deploy", "Deploy", "deployment", "api", "API", "a", "i", "I", "Go", "sso", "é", "E\u0301", "e", "straße",
	"STRASSE", "STRAẞE", "ΟΔΟΣ", "οδος", "J\u030C", "\u01F0", "kunde", "\u212Aunde", "部署", "署", "手順", "ค่", "ค",
	"v2", "2", "-", "/", ".", " ", "ſso", "Ж", "用api", "\u0301", "x_y", "y",
	"øl", "ølet",
}

func (pick rvPick) text() string {
	var b strings.Builder
	for n := pick(4); n >= 0; n-- {
		b.WriteString(pick.one(rvWords...))
		b.WriteString(pick.one("", " ", " ", "-"))
	}
	return b.String()
}

var rvIDs = []string{"a", "b", "c", "d", "e", "api-deploy", "kunde.v2", "sso"}

// odd gives, now and then, a value of a type the field does not have.
func (pick rvPick) odd(value any) any {
	if !pick.chance(4) {
		return value
	}
	return []any{nil, true, int64(7), "yes", []any{"x"}, rvMap{"x": "y"}, []any{}, "", rvMap{}}[pick(9)]
}

func (pick rvPick) list(most int, item func() string) any {
	list := []any{}
	for n := pick(most + 1); n > 0; n-- {
		var value any = item()
		if pick.chance(2) {
			value = []any{nil, []any{"x"}, rvMap{}, int64(2), true}[pick(5)]
		}
		list = append(list, value)
	}
	return list
}

func (pick rvPick) level() string {
	return pick.one("public", "internal", "confidential", "restricted", "Public", "secret")
}

func (pick rvPick) date() any { return pick.odd(pick.one(rvDateNames...)) }

func (pick rvPick) temporal() any {
	block := rvMap{}
	if pick.chance(50) {
		block["valid_from"] = pick.date()
	}
	if pick.chance(50) {
		block["valid_until"] = pick.date()
	}
	if pick.chance(40) {
		block["superseded_by"] = pick.odd(pick.one(rvIDs...))
	}
	return pick.odd(block)
}

func (pick rvPick) freshness() any {
	block := rvMap{}
	if pick.chance(85) {
		block["max_age_days"] = pick.odd([]any{int64(0), int64(1), int64(200), int64(-1), int64(math.MaxInt64)}[pick(5)])
	}
	return pick.odd(block)
}

func (pick rvPick) manifest() rvMap {
	root := rvMap{"kcp_version": "0.34", "project": "p"}
	put := func(m rvMap, percent int, key string, value func() any) {
		if pick.chance(percent) {
			m[key] = value()
		}
	}
	capability := func() string { return pick.one("tool:x", "x", "y", "tool:y", "role:x", "tool:tool:x", "X", "") }
	sensitivity := func() any { return pick.odd(rvMap{"sensitivity": pick.odd(pick.level())}) }
	visibility := func() any {
		block := rvMap{}
		put(block, 80, "default", func() any { return pick.odd(pick.level()) })
		put(block, 20, "conditions", func() any {
			return []any{rvMap{"when": rvMap{"environment": "local"}, "then": rvMap{"sensitivity": "public"}}}
		})
		return pick.odd(block)
	}
	put(root, 12, "temporal", pick.temporal)
	put(root, 15, "freshness_policy", pick.freshness)
	put(root, 15, "visibility", visibility)
	put(root, 15, "compliance", sensitivity)
	put(root, 10, "not_for", func() any { return pick.odd(pick.list(2, pick.text)) })

	units := []any{}
	for n := 1 + pick(7); n > 0; n-- {
		unit := rvMap{"path": pick.one("docs/a.md", "API/deploy.md", "e.md", "kunde/x_y.md"), "intent": pick.text(), "id": pick.one(rvIDs...)}
		if pick.chance(2) {
			delete(unit, "id")
		}
		put(unit, 60, "triggers", func() any { return pick.odd(pick.list(3, pick.text)) })
		put(unit, 3, "triggers", func() any {
			list := []any{}
			for i := range 22 + pick(3) {
				list = append(list, []any{fmt.Sprint("t", i), "", "Api", strings.Repeat("é", 59) + "deploy"}[min(3, pick(12))])
			}
			return append(list, "sso")
		})
		put(unit, 20, "aliases", func() any { return pick.odd(pick.list(3, pick.text)) })
		put(unit, 70, "audience", func() any {
			return pick.odd(pick.list(2, func() string { return pick.one("agent", "human", "Agent") }))
		})
		put(unit, 60, "scope", func() any { return pick.odd(pick.one("global", "module", "project")) })
		put(unit, 30, "kind", func() any { return pick.odd(pick.one("knowledge", "skill")) })
		put(unit, 30, "format", func() any { return pick.odd(pick.one("markdown", "pdf")) })
		put(unit, 20, "deprecated", func() any { return []any{true, true, false, "yes", "true", nil}[pick(6)] })
		put(unit, 60, "sensitivity", func() any { return pick.odd(pick.level()) })
		put(unit, 15, "visibility", visibility)
		put(unit, 15, "compliance", sensitivity)
		put(unit, 30, "requires_capabilities", func() any { return pick.odd(pick.list(2, capability)) })
		put(unit, 40, "validated", pick.date)
		put(unit, 30, "freshness_policy", pick.freshness)
		put(unit, 35, "temporal", pick.temporal)
		put(unit, 35, "not_for", func() any { return pick.odd(pick.list(3, pick.text)) })
		put(unit, 25, "not_for_strict", func() any { return []any{true, true, true, false, "true", nil}[pick(6)] })
		put(unit, 30, "depends_on", func() any { return pick.odd(pick.list(3, func() string { return pick.one(rvIDs...) })) })
		put(unit, 75, "hints", func() any {
			hints := rvMap{}
			size := func() any {
				return pick.odd([]any{int64(0), int64(1), int64(5), int64(7), int64(10), int64(-5), int64(math.MaxInt64)}[pick(7)])
			}
			put(hints, 65, "token_estimate", size)
			put(hints, 30, "size_bytes", size)
			put(hints, 50, "summary_unit", func() any { return pick.odd(pick.one(rvIDs...)) })
			return pick.odd(hints)
		})
		units = append(units, unit)
	}
	root["units"] = units
	return root
}

func (pick rvPick) request() query.Request {
	req := query.Request{Now: rvNow}
	for n := pick(4); n > 0; n-- {
		term := pick.one(rvWords...)
		if pick.chance(20) {
			term = pick.text()
		}
		if pick.chance(3) {
			term = ""
		}
		req.Terms = append(req.Terms, term)
	}
	if pick.chance(40) {
		req.Scorer = pick.one("guarded", "guarded", "guarded", "baseline")
	}
	if pick.chance(20) {
		req.Audience = pick.one("agent", "human")
	}
	if pick.chance(10) {
		req.Scope = pick.one("global", "module")
	}
	if pick.chance(7) {
		req.Kind = pick.one("knowledge", "skill")
	}
	if pick.chance(7) {
		req.Format = pick.one("markdown", "pdf")
	}
	if pick.chance(25) {
		req.SensitivityMax = pick.one("public", "internal", "confidential", "restricted")
	}
	if pick.chance(50) {
		req.MaxTokenBudget = new([]int64{0, 1, 5, 10, 17, 30, math.MaxInt64}[pick(7)])
	}
	if pick.chance(15) {
		req.IncludeSummaries = new(pick.chance(50))
	}
	if pick.chance(35) {
		req.OnMissingEstimate = pick.one("include", "size_bytes", "exclude")
	}
	if pick.chance(25) {
		req.ExcludeDeprecated = new(pick.chance(30))
	}
	if pick.chance(20) {
		req.HasCapabilities = []string{}
		for n := pick(3); n > 0; n-- {
			req.HasCapabilities = append(req.HasCapabilities, pick.one("tool:x", "x", "y", "role:x", "tool:tool:x", ""))
		}
	}
	req.ExcludeStale = pick.chance(25)
	if pick.chance(5) {
		req.FederationScope = pick.one("local", "declared")
	}
	if pick.chance(25) {
		req.AsOf = pick.one(rvDateNames...)
	}
	req.IncludeAllTemporal = pick.chance(15)
	if pick.chance(30) {
		req.Limit = new(pick(5))
	}
	if pick.chance(1) {
		switch pick(9) {
		case 0:
			req.Now = time.Time{}
		case 1:
			req.Terms = append(req.Terms, "a\xff")
		case 2:
			req.Terms = append(req.Terms, strings.Repeat("é", 257))
		case 3:
			req.Terms = make([]string, 65)
		case 4:
			req.Scorer = "Baseline"
		case 5:
			req.SensitivityMax = "Public"
		case 6:
			req.Limit = new(-1)
		case 7:
			req.MaxTokenBudget = new(int64(-1))
		case 8:
			req.Now = time.Date(9999, 12, 31, 23, 0, 0, 0, time.FixedZone("", -2*3600))
		}
	}
	return req
}

func rvParse(t testing.TB, root rvMap) (*manifest.Manifest, []byte) {
	t.Helper()
	text, err := json.Marshal(root) // JSON is YAML
	if err != nil {
		t.Fatal(err)
	}
	m, diags := manifest.Parse(text, document.Limits{})
	if m == nil || diag.HasErrors(diags) {
		t.Fatalf("the generated manifest does not parse: %v\n%s", diags, text)
	}
	return m, text
}

// rvCheck compares one generated case and returns the difference.
func rvCheck(t testing.TB, root rvMap, req query.Request) string {
	m, text := rvParse(t, root)
	got := query.Run(m, req)
	if problem := rvCompare(got, rvAsk(root, req)); problem != "" {
		asked, _ := json.Marshal(req)
		return fmt.Sprintf("%s\nrequest  %s\nmanifest %s", problem, asked, text)
	}
	return ""
}

// rvRace says that the test binary has the race detector in it, which makes
// the comparison many times slower.
var rvRace = func() bool {
	info, ok := debug.ReadBuildInfo()
	return ok && slices.ContainsFunc(info.Settings, func(s debug.BuildSetting) bool {
		return s.Key == "-race" && s.Value == "true"
	})
}()

// TestModelAgrees compares the package with the model on generated manifests
// and requests. DKCP_MODEL_CASES sets another number of cases.
//
// It also counts what the generated cases reach, so that a change of the
// generator cannot make the comparison an empty one.
func TestModelAgrees(t *testing.T) {
	cases := 60_000
	if n, err := strconv.Atoi(os.Getenv("DKCP_MODEL_CASES")); err == nil {
		cases = n
	}
	if rvRace || testing.Short() {
		cases = min(cases, 20_000)
	}
	workers := runtime.GOMAXPROCS(0)
	var wg sync.WaitGroup
	var mu sync.Mutex
	reached := map[string]int{}
	for w := range workers {
		wg.Go(func() {
			random := rand.New(rand.NewPCG(20261224, uint64(w)))
			pick := rvPick(random.IntN)
			mine := map[string]int{}
			for range cases/workers + 1 {
				root, req := pick.manifest(), pick.request()
				if problem := rvCheck(t, root, req); problem != "" {
					t.Errorf("worker %d: %s", w, problem)
					return
				}
				want := rvAsk(root, req)
				mine["compared"]++
				for _, code := range want.errors {
					mine["error "+code]++
				}
				for _, e := range want.excluded {
					mine["excluded "+e[1]]++
				}
				for _, code := range want.warnings {
					mine["warning "+code]++
				}
				for _, r := range want.results {
					mine["a result"]++
					if r.caution != "" {
						mine["a caution"]++
					}
					if r.substitutedFor != "" {
						mine["a substitute"]++
					}
					for _, reason := range r.reasons {
						mine["reason "+reason]++
					}
				}
			}
			mu.Lock()
			defer mu.Unlock()
			for name, n := range mine {
				reached[name] += n
			}
		})
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	for _, name := range []string{
		"a result", "a caution", "a substitute",
		"reason trigger", "reason intent", "reason id", "reason path", "reason alias",
		"excluded audience", "excluded scope", "excluded kind", "excluded format", "excluded deprecated",
		"excluded sensitivity", "excluded sensitivity_unknown", "excluded capabilities", "excluded stale",
		"excluded outside_validity", "excluded no_match", "excluded not_for_strict", "excluded not_for_unreadable", "excluded superseded",
		"excluded estimate_missing", "excluded over_budget", "excluded limit",
		"error now_missing", "error now_invalid", "error too_many_terms", "error term_too_long", "error term_invalid",
		"error scorer_unknown", "error sensitivity_max_unknown", "error max_token_budget_negative",
		"error limit_negative", "error as_of_invalid", "error temporal_query_conflict",
		"warning duplicate_unit_id", "warning unit_id_missing", "warning federation_scope_local",
		"warning manifest_not_for_match", "warning temporal_superseded_cycle", "warning not_for_unreadable",
		"warning budget_estimate_missing", "warning validity_unreadable", "warning wrong_type",
	} {
		if reached[name] == 0 {
			t.Errorf("no generated case has %s", name)
		}
	}
	names := make([]string, 0, len(reached))
	for name, n := range reached {
		names = append(names, fmt.Sprintf("%s: %d", name, n))
	}
	slices.Sort(names)
	t.Log(strings.Join(names, ", "))
}

// FuzzModel is the comparison with the choices taken from fuzz input.
func FuzzModel(f *testing.F) {
	for seed := range uint64(50) {
		random := rand.New(rand.NewPCG(7, seed))
		data := make([]byte, 600)
		for i := range data {
			data[i] = byte(random.IntN(256))
		}
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		pick := rvPick(func(n int) int {
			if len(data) == 0 {
				return 0
			}
			v := int(data[0])
			data = data[1:]
			return v * n / 256
		})
		// The request comes first, so that a short input still has one.
		req := pick.request()
		if problem := rvCheck(t, pick.manifest(), req); problem != "" {
			t.Fatal(problem)
		}
	})
}

// rvTree turns a parsed document into the plain values the model reads.
func rvTree(n *document.Node) any {
	switch n.Kind {
	case document.MappingKind:
		m := rvMap{}
		for _, e := range n.Entries {
			m[e.Key.Text] = rvTree(e.Value)
		}
		return m
	case document.SequenceKind:
		list := []any{}
		for _, item := range n.Items {
			list = append(list, rvTree(item))
		}
		return list
	}
	if n.IsNull() {
		return nil
	}
	if v, ok := n.Bool(); ok {
		return v
	}
	if v, ok := n.Int(); ok && fmt.Sprint(v) == n.Text {
		return v
	}
	return n.Text
}

// TestModelAgreesWithProposedCases gives every case of
// conformance/proposed/query to the model, and compares its answer with the
// expected file and with the package. The model never saw the cases while it
// was written, so an expected value that is wrong shows here.
func TestModelAgreesWithProposedCases(t *testing.T) {
	dir := filepath.Join("..", "conformance", "proposed", "query")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		count++
		if strings.HasPrefix(entry.Name(), "hybrid-") || entry.Name() == "error-semantic-missing" {
			continue // the model has the two scorers that are about words; hybrid_test.go has the third
		}
		t.Run(entry.Name(), func(t *testing.T) {
			read := func(name string) []byte {
				data, err := os.ReadFile(filepath.Join(dir, entry.Name(), name))
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			var want struct {
				Error   string
				Results []struct {
					UnitID         string   `json:"unit_id"`
					Score          int      `json:"score"`
					MatchReason    []string `json:"match_reason"`
					Caution        string   `json:"caution"`
					SubstitutedFor string   `json:"substituted_for"`
				}
				Excluded []struct {
					UnitID string `json:"unit_id"`
					Code   string
				}
				BudgetExact *bool     `json:"budget_exact"`
				BudgetUsed  *int64    `json:"budget_used"`
				LoadOrder   *[]string `json:"load_order"`
				Warnings    *[]string
			}
			if err := json.Unmarshal(read("expected.json"), &want); err != nil {
				t.Fatal(err)
			}
			req, reqErr := query.ParseRequest(read("request.json"))
			if reqErr != nil {
				if reqErr.Code != want.Error {
					t.Fatalf("the request is refused with %s, want %q", reqErr.Code, want.Error)
				}
				return
			}
			doc, diags := document.Parse(read("knowledge.yaml"), document.Limits{})
			if doc == nil {
				t.Fatal(diags)
			}
			root := rvTree(doc.Root()).(rvMap)
			answer := rvAsk(root, req)
			m, _ := manifest.FromDocument(doc)
			if problem := rvCompare(query.Run(m, req), answer); problem != "" {
				t.Errorf("the package and the model differ: %s", problem)
			}

			if want.Error != "" {
				if !slices.Contains(answer.errors, want.Error) {
					t.Errorf("the case expects the error %s, the model %v", want.Error, answer.errors)
				}
				return
			}
			var expected, got []string
			for _, r := range want.Results {
				slices.Sort(r.MatchReason)
				expected = append(expected, fmt.Sprintf("%s %d %v %q %q", r.UnitID, r.Score, r.MatchReason, r.Caution, r.SubstitutedFor))
			}
			for _, e := range want.Excluded {
				expected = append(expected, e.UnitID+":"+e.Code)
			}
			for _, r := range answer.results {
				got = append(got, fmt.Sprintf("%s %d %v %q %q", r.id, r.score, r.reasons, r.caution, r.substitutedFor))
			}
			for _, e := range answer.excluded {
				got = append(got, e[0]+":"+e[1])
			}
			if !slices.Equal(expected, got) || len(answer.errors) > 0 {
				t.Errorf("the case expects %v\nthe model gives  %v %v", expected, got, answer.errors)
			}
			if (want.BudgetExact != nil) != answer.budget || want.BudgetExact != nil && *want.BudgetExact != answer.exact {
				t.Errorf("budget_exact differs from the model's %v", answer.exact)
			}
			if want.BudgetUsed != nil && *want.BudgetUsed != answer.used {
				t.Errorf("budget_used %d, the model %d", *want.BudgetUsed, answer.used)
			}
			if want.Warnings != nil && !slices.Equal(slices.Sorted(slices.Values(*want.Warnings)), slices.Clip(answer.warnings)) {
				t.Errorf("warnings %v, the model %v", *want.Warnings, answer.warnings)
			}
			if want.LoadOrder != nil {
				for i, id := range *want.LoadOrder {
					for _, later := range (*want.LoadOrder)[i+1:] {
						if answer.before[id][later] {
							t.Errorf("load_order %v: %s needs %s", *want.LoadOrder, id, later)
						}
					}
				}
			}
		})
	}
	if count != 184 {
		t.Errorf("%d cases, want 184", count)
	}
}

// TestModelDates checks the reading of dates of the model against the table
// that was worked out by hand.
func TestModelDates(t *testing.T) {
	for text, want := range rvDates {
		got := rvReadDate(text)
		if (got == nil) != (want == nil) || got != nil && *got != *want {
			t.Errorf("%q reads as %v, want %v", text, got, want)
		}
	}
}

// TestModelNormalForm compares the folding of the package with
// CaseFolding.txt as rvFold gives it, for every code point, and the whole
// normal form for every code point between letters and before a combining
// mark, where the second pass of Form C matters.
func TestModelNormalForm(t *testing.T) {
	if cases.UnicodeVersion != unicode.Version || norm.Version != unicode.Version {
		t.Fatalf("Unicode versions: cases %s, norm %s, standard library %s", cases.UnicodeVersion, norm.Version, unicode.Version)
	}
	wrong := 0
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if !utf8.ValidRune(r) {
			continue
		}
		c := string(r)
		for _, text := range []string{c, "A" + c + "b", c + "\u030C", c + "\u0345", "\u1100" + c} {
			if got, want := query.Normalize(text), rvNormal(text); got != want {
				if wrong++; wrong <= 10 {
					t.Errorf("Normalize(%+q) = %+q, want %+q", text, got, want)
				}
			}
		}
	}
	if wrong > 0 {
		t.Errorf("%d differences", wrong)
	}

	// Runs of marks longer than norm.NFC keeps in Form C.
	random := rand.New(rand.NewPCG(30, 30))
	marks := []rune{0x0316, 0x0317, 0x0301, 0x0308, 0x0323, 0x0327, 0x0334, 0x0345, 0x0344, 0x3099}
	for range 2_000 {
		text := []rune{[]rune("exJK\u00C5\uAC00\u0301")[random.IntN(7)]}
		for range 20 + random.IntN(40) {
			text = append(text, marks[random.IntN(len(marks))])
		}
		if got, want := query.Normalize(string(text)), rvNormal(string(text)); got != want {
			t.Fatalf("Normalize(%+q) = %+q, want %+q", string(text), got, want)
		}
	}
}

// TestModelSplitQuestion compares SplitQuestion with the four steps its
// comment and finding Q12 state, written out again.
func TestModelSplitQuestion(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 5))
	pick := rvPick(random.IntN)
	pieces := append([]string{"?", "!", "(", ")", "$", "\u00A0", "\u3000", "\n", "\t", "«", "»", "。", "\u200B", "_", "+"}, rvWords...)
	for range 100_000 {
		var b strings.Builder
		for n := pick(12); n > 0; n-- {
			b.WriteString(pick.one(pieces...))
			b.WriteString(pick.one("", " "))
		}
		var want []string
		word := []rune{}
		flush := func() {
			for len(word) > 0 && unicode.In(word[0], unicode.P, unicode.S) {
				word = word[1:]
			}
			for len(word) > 0 && unicode.In(word[len(word)-1], unicode.P, unicode.S) {
				word = word[:len(word)-1]
			}
			if term := string(word); term != "" && !slices.Contains(want, term) {
				want = append(want, term)
			}
			word = nil
		}
		for _, r := range rvNormal(b.String()) {
			if unicode.Is(unicode.White_Space, r) {
				flush()
				continue
			}
			word = append(word, r)
		}
		flush()
		got, err := query.SplitQuestion(b.String())
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("SplitQuestion(%q) = %q, %v; want %q", b.String(), got, err, want)
		}
	}
}

// TestModelRequestSurvivesJSON writes generated requests as JSON and reads
// them back: the answer must be the same. An empty has_capabilities must
// stay a filter.
func TestModelRequestSurvivesJSON(t *testing.T) {
	random := rand.New(rand.NewPCG(9, 9))
	pick := rvPick(random.IntN)
	for range 5_000 {
		root, req := pick.manifest(), pick.request()
		if slices.ContainsFunc(req.Terms, func(term string) bool { return !utf8.ValidString(term) }) {
			continue
		}
		text, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		back, reqErr := query.ParseRequest(text)
		if reqErr != nil {
			t.Fatalf("%s: %v", text, reqErr)
		}
		m, _ := rvParse(t, root)
		a, _ := json.Marshal(query.Run(m, req))
		b, _ := json.Marshal(query.Run(m, back))
		if string(a) != string(b) {
			t.Fatalf("%s\n%s\n%s", text, a, b)
		}
	}
}

// rvFixed is the manifest of the request fuzzer: one unit for each thing a
// request can filter on.
func rvFixed() rvMap {
	random := rand.New(rand.NewPCG(3, 14))
	pick := rvPick(random.IntN)
	units := []any{}
	for i := range 40 {
		unit := pick.manifest()["units"].([]any)[0].(rvMap)
		unit["id"] = fmt.Sprintf("u%d", i)
		units = append(units, unit)
	}
	return rvMap{"kcp_version": "0.34", "project": "p", "units": units}
}

// FuzzModelRequest gives arbitrary JSON to ParseRequest and compares the
// answer to whatever it accepts with the model's.
func FuzzModelRequest(f *testing.F) {
	root := rvFixed()
	m, _ := rvParse(f, root)
	index := query.NewIndex(m)
	random := rand.New(rand.NewPCG(11, 11))
	pick := rvPick(random.IntN)
	for range 100 {
		text, _ := json.Marshal(pick.request())
		f.Add(text)
	}
	f.Add([]byte(`{"now":"2026-06-15T12:00:00Z","as_of":"2026-06-15T23:59:59.999999999+23:59","terms":["\u0000"," "]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		req, err := query.ParseRequest(data)
		if err != nil {
			if err.Code != query.CodeRequestInvalid {
				t.Fatalf("%s: code %s", data, err.Code)
			}
			return
		}
		if problem := rvCompare(index.Run(req), rvAsk(root, req)); problem != "" {
			t.Fatalf("%s\nrequest %s", problem, data)
		}
	})
}

// TestModelConcurrentUse builds and queries one manifest from many
// goroutines, each of which overwrites every part of the responses it gets.
// Under -race it shows shared memory; without, a changed answer does.
func TestModelConcurrentUse(t *testing.T) {
	root := rvFixed()
	root["not_for"] = []any{"deploy"}
	root["temporal"] = rvMap{"superseded_by": "u3"}
	m, text := rvParse(t, root)
	before, _ := json.Marshal(m.Map())
	index := query.NewIndex(m)
	random := rand.New(rand.NewPCG(1, 2))
	pick := rvPick(random.IntN)
	var requests []query.Request
	var want []string
	for range 60 {
		req := pick.request()
		requests = append(requests, req)
		answer, _ := json.Marshal(query.Run(m, req))
		want = append(want, string(answer))
	}
	asked, _ := json.Marshal(requests)
	var wg sync.WaitGroup
	for worker := range 16 {
		wg.Go(func() {
			for i, req := range requests {
				shared := index
				if worker%2 == 0 {
					shared = query.NewIndex(m)
				}
				got := shared.Run(req)
				if answer, _ := json.Marshal(got); string(answer) != want[i] {
					t.Errorf("request %d: another answer from goroutine %d", i, worker)
				}
				for j := range got.Results {
					r := &got.Results[j]
					for k := range r.MatchReason {
						r.MatchReason[k] = "changed"
					}
					if r.TokenEstimate != nil {
						*r.TokenEstimate = -1
					}
					if r.SummaryUnit != nil {
						*r.SummaryUnit = "changed"
					}
					if r.Temporal != nil {
						*r.Temporal = query.Temporal{ValidFrom: "changed"}
					}
				}
				clear(got.Results)
				clear(got.Excluded)
				clear(got.LoadOrder)
				clear(got.Warnings)
				_ = append(got.Warnings[:0], diag.Diagnostic{Code: "changed"})
			}
		})
	}
	wg.Wait()
	if after, _ := json.Marshal(m.Map()); string(after) != string(before) {
		t.Errorf("a query changed the manifest %s", text)
	}
	if after, _ := json.Marshal(requests); string(after) != string(asked) {
		t.Error("a query changed a request")
	}
}

// TestModelExtremes runs values at the ends of their ranges, and manifests
// and requests that are missing or empty, built in code.
func TestModelExtremes(t *testing.T) {
	text := func(s string) manifest.Opt[string] { return manifest.Some(s) }
	unit := func(id string, hints manifest.UnitHints) manifest.Unit {
		return manifest.Unit{ID: text(id), Path: text("p"), Intent: text("bad \xff bytes"), Hints: manifest.Some(hints)}
	}
	most := manifest.Some(int64(math.MaxInt64))
	m := &manifest.Manifest{Units: manifest.Some([]manifest.Unit{
		unit("a", manifest.UnitHints{TokenEstimate: most}),
		unit("b", manifest.UnitHints{SizeBytes: most}),
		unit("c", manifest.UnitHints{TokenEstimate: manifest.Some(int64(math.MinInt64)), SummaryUnit: text("c")}),
		unit("a", manifest.UnitHints{}),
		{},
		{ID: text("")},
	})}
	got := query.Run(m, query.Request{Now: rvNow, MaxTokenBudget: new(int64(math.MaxInt64)), Limit: new(math.MaxInt),
		OnMissingEstimate: "size_bytes"})
	answer := fmt.Sprint(got.LoadOrder, got.Excluded, *got.BudgetUsed, *got.BudgetExact, len(got.Warnings))
	if want := fmt.Sprint([]string{"a", "c"}, []query.Exclusion{{UnitID: "b", Code: "over_budget"}}, int64(math.MaxInt64), false, 3); answer != want {
		t.Errorf("got %s, want %s", answer, want)
	}
	for name, refused := range map[string]query.Response{
		"no manifest":  query.Run(nil, query.Request{Now: rvNow}),
		"zero index":   new(query.Index).Run(query.Request{Now: rvNow}),
		"nil index":    (*query.Index)(nil).Run(query.Request{Now: rvNow}),
		"zero request": query.Run(m, query.Request{}),
	} {
		if refused.Error == nil || refused.Results != nil {
			t.Errorf("%s: %+v", name, refused)
		}
	}
	empty := query.Run(&manifest.Manifest{}, query.Request{Now: rvNow, Terms: []string{"x"}})
	if data, _ := json.Marshal(empty); string(data) != `{"scoring":"baseline","results":[],"excluded":[],"load_order":[],"warnings":[]}` {
		t.Errorf("an empty manifest: %s", data)
	}
	// Every list of a request at or over its limit.
	long := query.Request{Now: rvNow, HasCapabilities: make([]string, 1025)}
	if got := query.Run(m, long); got.Error == nil || got.Error.Code != "too_many_capabilities" {
		t.Errorf("1025 capabilities: %+v", got.Error)
	}
	full := query.Request{Now: rvNow, Scorer: "guarded"}
	for i := range 64 {
		full.Terms = append(full.Terms, strings.Repeat("𝄞", 250)+fmt.Sprintf("%06d", i))
	}
	if got := query.Run(m, full); got.Error != nil {
		t.Errorf("64 terms of 256 code points: %v", got.Error)
	}
}

// TestModelRareAnswers compares answers the generator does not reach: a tie of
// more units than a sort orders by insertion, a guarded term of two code
// points and three bytes, a whole word that overlaps a match inside a word,
// and a summary that matched nothing, took the place of a unit over the
// budget, and was then cut by the limit.
func TestModelRareAnswers(t *testing.T) {
	unit := func(id, intent string, more rvMap) any {
		u := rvMap{"id": id, "path": "docs/" + id + ".md", "intent": intent, "scope": "global", "audience": []any{"agent"}}
		maps.Copy(u, more)
		return u
	}
	hints := func(cost int64, summary string) rvMap {
		return rvMap{"hints": rvMap{"token_estimate": cost, "summary_unit": summary}}
	}
	var ties []any
	for i := range 200 {
		ties = append(ties, unit(fmt.Sprintf("u%d", i), []string{"deploy", "deploy", "api"}[i%3], nil))
	}
	for name, c := range map[string]struct {
		units []any
		req   query.Request
	}{
		"ties": {ties, query.Request{Now: rvNow, Terms: []string{"deploy", "api"}, Limit: new(0)}},
		"short term": {
			[]any{unit("a", "Hva er ølet?", nil), unit("b", "Hva er øl?", nil)},
			query.Request{Now: rvNow, Terms: []string{"øl"}, Scorer: "guarded"},
		},
		"overlapping matches": {
			[]any{unit("a", "x", rvMap{"not_for": []any{"ba a a"}, "not_for_strict": true})},
			query.Request{Now: rvNow, Terms: []string{"x", "a a"}, Scorer: "guarded"},
		},
		"summary cut by the limit": {
			[]any{unit("a", "deploy", hints(10, "b")), unit("c", "deploy", hints(6000, "d")), unit("d", "y", hints(100, "a"))},
			query.Request{Now: rvNow, Terms: []string{"deploy"}, MaxTokenBudget: new(int64(1000)), Limit: new(1)},
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := rvMap{"kcp_version": "0.34", "project": "p", "units": c.units}
			if problem := rvCheck(t, root, c.req); problem != "" {
				t.Error(problem)
			}
		})
	}
}

// TestModelWorkIsLinear times the largest answers at two sizes and logs both.
// It fails only when four times the input costs more than twenty times the
// time, which a square law does at every size tried.
func TestModelWorkIsLinear(t *testing.T) {
	if testing.Short() || rvRace {
		t.Skip("a measurement")
	}
	limits := document.Limits{MaxBytes: 64 << 20, MaxNodes: 20_000_000}
	parse := func(text string) *manifest.Manifest {
		m, diags := manifest.Parse([]byte(text), limits)
		if m == nil || diag.HasErrors(diags) {
			t.Fatal(diags)
		}
		return m
	}
	const head = "project: p\nkcp_version: \"0.34\"\nunits:\n"
	chain := func(n int) *manifest.Manifest {
		var b strings.Builder
		b.WriteString(head)
		for i := range n {
			fmt.Fprintf(&b, "  - {id: u%d, path: d/%d.md, intent: deploy it, scope: global, audience: [agent], triggers: [deploy, api], "+
				"hints: {token_estimate: 10, summary_unit: u%d}, depends_on: [u%d], temporal: {superseded_by: u%d}}\n", i, i, i+1, i+1, i+1)
		}
		return parse(b.String())
	}
	entry := func(n int) *manifest.Manifest {
		return parse(head + "  - {id: a, path: a.md, intent: x, scope: global, audience: [agent], not_for: [" + strings.Repeat("a", n) + "b]}\n")
	}
	same := []string{"x"}
	for i := range 63 {
		same = append(same, strings.Repeat("a", 256-i))
	}
	everything := query.Request{Now: rvNow, Terms: []string{"deploy", "api"}, IncludeAllTemporal: true, Limit: new(0)}
	overBudget := everything
	overBudget.MaxTokenBudget = new(int64(1))
	for _, c := range []struct {
		name  string
		build func(n int) *manifest.Manifest
		size  int
		req   query.Request
	}{
		{"units, all returned, one chain of depends_on", chain, 5_000, everything},
		{"units, a chain of superseded_by", chain, 5_000, query.Request{Now: rvNow, Terms: []string{"deploy"}}},
		{"units, none fits the budget", chain, 5_000, overBudget},
		{"bytes of one not_for entry, 64 terms, guarded", entry, 1 << 16, query.Request{Now: rvNow, Terms: same, Scorer: "guarded"}},
		{"bytes of one not_for entry, 64 terms, baseline", entry, 1 << 16, query.Request{Now: rvNow, Terms: append([]string{"x"}, strings.Repeat("a", 255)+"c")}},
	} {
		best := func(f func()) time.Duration {
			least := time.Hour
			for range 3 {
				start := time.Now()
				f()
				least = min(least, time.Since(start))
			}
			return least
		}
		var index, run [2]time.Duration
		for i, n := range []int{c.size, 4 * c.size} {
			m := c.build(n)
			ix := query.NewIndex(m)
			index[i] = best(func() { query.NewIndex(m) })
			run[i] = best(func() { ix.Run(c.req) })
		}
		t.Logf("%s: %d and %d: NewIndex %v and %v, Run %v and %v", c.name, c.size, 4*c.size, index[0], index[1], run[0], run[1])
		if index[1] > 20*index[0]+5*time.Millisecond || run[1] > 20*run[0]+5*time.Millisecond {
			t.Errorf("%s: more than linear", c.name)
		}
	}
}
