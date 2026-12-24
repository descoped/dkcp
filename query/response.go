package query

import (
	"fmt"

	"github.com/descoped/dkcp/diag"
)

// The scorers. A request names one in Request.Scorer and the response
// repeats it in Response.Scoring, so that a result can be reproduced
// (finding Q3).
const (
	// ScorerBaseline is the text of the specification in both steps that
	// compare a term with the text of a unit:
	//
	//   - the scoring table of SPEC §15.4 read strictly: for each term, 5
	//     points when a trigger contains it, 3 when the intent does, 1 when
	//     the id, the path or an alias does, each award once per term;
	//   - the not_for step of SPEC §15.11: an entry matches when it
	//     contains a term (SPEC.md:4372-4373, "case-insensitive substring,
	//     the same matching basis as §15.4").
	//
	// "Contains" means substring in both, whatever the length of the term.
	// It is the default, and it is what a caller that passes explicit terms
	// must get: a result that follows the text can be compared with any
	// other implementation's. The cost of the text is measured in finding
	// Q9 of docs/spec-findings.md: the word "I" of a question fires every
	// not_for entry with the letter in it, and removes a strict unit from
	// the question it answers. That is why ScorerGuarded exists.
	ScorerBaseline = "baseline"
	// ScorerGuarded differs from the baseline in the same two steps, and
	// in both it is not the text of the specification:
	//
	//   - in the scoring table a term of fewer than GuardedTermLength code
	//     points matches a field only as a whole word (finding Q1);
	//   - in the not_for step an entry matches a term, of any length, only
	//     where the term begins and ends at word boundaries of the entry
	//     (finding Q9).
	//
	// It is the scorer for terms that come from a question in free text,
	// where the short words ("a", "I", "is", "do") are contained in almost
	// every text and would otherwise decide the ranking and fire almost
	// every not_for entry. A caller that turns a question into terms with
	// SplitQuestion asks for it: the question form of the command line and
	// the query string of the MCP tool do.
	ScorerGuarded = "guarded"
	// ScorerHybrid merges two rankings by reciprocal rank fusion: that of
	// ScorerGuarded, and one by the similarities that the request brings along
	// (Request.Semantic). It is an experiment, not the text of the
	// specification, and never a default (finding Q15).
	//
	// A similarity can bring in a unit that no term matched, and it can change
	// the order. It lifts no other step: the predicates, not_for, supersession,
	// the budget and the limit leave a unit out under the code they have for it
	// under ScorerGuarded.
	//
	// The score is not comparable with that of the other scorers. It is the sum
	// of 1/(FusionConstant+rank) over the two rankings, in billionths.
	ScorerHybrid = "hybrid"
)

// GuardedTermLength is the length, in Unicode code points, below which
// ScorerGuarded matches a term as a whole word only. A term of three code
// points or more is matched by substring, as in the baseline. In a script
// written without spaces every character is a word of its own, so a short
// term there still matches inside a run of characters.
const GuardedTermLength = 3

// The match reasons: the places a term was found. A result lists them
// sorted.
const (
	// ReasonAlias: a query term matched an alias of the unit.
	ReasonAlias = "alias"
	// ReasonID: a query term matched the id of the unit.
	ReasonID = "id"
	// ReasonIntent: a query term matched the intent of the unit.
	ReasonIntent = "intent"
	// ReasonPath: a query term matched the path of the unit.
	ReasonPath = "path"
	// ReasonSemantic: the unit is in the semantic ranking of ScorerHybrid. No
	// other scorer returns this reason.
	ReasonSemantic = "semantic"
	// ReasonTrigger: a query term matched a trigger of the unit.
	ReasonTrigger = "trigger"
)

// The exclusion codes. A unit that is not in the results has the code of the
// first step of the pipeline that removed it. A unit that fails more than one
// predicate has the code of the first in the order of this list; that order
// decides the code only, never the result.
const (
	// ExcludedPathInvalid: the path of the unit was rejected, for example
	// because it leaves the manifest directory. No content can be loaded, so the
	// unit is never returned.
	ExcludedPathInvalid = "path_invalid"
	// ExcludedAudience: the audience of the unit does not include the requested
	// audience.
	ExcludedAudience = "audience"
	// ExcludedScope: the scope of the unit differs from the requested scope.
	ExcludedScope = "scope"
	// ExcludedKind: the kind of the unit differs from the requested kind.
	ExcludedKind = "kind"
	// ExcludedFormat: the format of the unit differs from the requested format.
	ExcludedFormat = "format"
	// ExcludedDeprecated: the unit is deprecated.
	ExcludedDeprecated = "deprecated"
	// ExcludedSensitivity: the sensitivity of the unit exceeds the ceiling.
	ExcludedSensitivity = "sensitivity"
	// ExcludedSensitivityUnknown: a sensitivity ceiling is set, and the unit
	// declares no sensitivity or an unknown one.
	ExcludedSensitivityUnknown = "sensitivity_unknown"
	// ExcludedCapabilities: the unit requires a capability that the agent does
	// not have, or its requirements cannot be read.
	ExcludedCapabilities = "capabilities"
	// ExcludedStale: the unit is stale under its freshness policy.
	ExcludedStale = "stale"
	// ExcludedOutsideValidity: the evaluation date is outside the validity
	// window of the unit.
	ExcludedOutsideValidity = "outside_validity"
	// ExcludedNoMatch: the query has terms, and the score of the unit is 0. With
	// ScorerHybrid, the unit is not in the semantic ranking either.
	ExcludedNoMatch = "no_match"
	// ExcludedNotForStrict: a not_for entry matched and not_for_strict is
	// true.
	ExcludedNotForStrict = "not_for_strict"
	// ExcludedNotForUnreadable: the query has terms, not_for_strict is true, and
	// the not_for value of the unit or one of its entries cannot be read, so it
	// is unknown whether it matches.
	ExcludedNotForUnreadable = "not_for_unreadable"
	// ExcludedSuperseded: the unit that superseded_by refers to is selectable:
	// active at the evaluation date and for the requested audience.
	ExcludedSuperseded = "superseded"
	// ExcludedEstimateMissing: a budget is set, on_missing_estimate is
	// exclude, and the unit declares neither token_estimate nor size_bytes.
	ExcludedEstimateMissing = "estimate_missing"
	// ExcludedOverBudget: the unit exceeds the remaining token budget. A unit
	// that was replaced by its summary has this code too.
	ExcludedOverBudget = "over_budget"
	// ExcludedLimit: the unit ranks below the result limit.
	ExcludedLimit = "limit"
)

// The error codes of a request that is refused.
const (
	// CodeTemporalQueryConflict: the request combines include_all_temporal with
	// an as_of other than today (SPEC §15.13).
	CodeTemporalQueryConflict = "temporal_query_conflict"
	// CodeRequestInvalid: the request is not a JSON request object, exceeds 64
	// KiB (MaxRequestBytes), or sets a field to "" (see ParseRequest).
	CodeRequestInvalid = "request_invalid"
	// CodeManifestMissing: no manifest was given.
	CodeManifestMissing = "manifest_missing"
	// CodeNowMissing: the request has no evaluation time.
	CodeNowMissing = "now_missing"
	// CodeNowInvalid: the evaluation time is outside the years 0000 to 9999
	// in UTC.
	CodeNowInvalid = "now_invalid"
	// CodeTooManyTerms: the query has more than 64 terms (MaxTerms).
	CodeTooManyTerms = "too_many_terms"
	// CodeTermTooLong: a term exceeds 256 Unicode code points (MaxTermLength).
	CodeTermTooLong = "term_too_long"
	// CodeTermInvalid: a term is not valid UTF-8.
	CodeTermInvalid = "term_invalid"
	// CodeSensitivityMaxUnknown: sensitivity_max is not a defined sensitivity
	// level.
	CodeSensitivityMaxUnknown = "sensitivity_max_unknown"
	// CodeBudgetNegative: max_token_budget is negative.
	CodeBudgetNegative = "max_token_budget_negative"
	// CodeLimitNegative: the limit is negative.
	CodeLimitNegative = "limit_negative"
	// CodeOnMissingEstimateUnknown: on_missing_estimate is not include,
	// size_bytes or exclude.
	CodeOnMissingEstimateUnknown = "on_missing_estimate_unknown"
	// CodeTooManyCapabilities: the request has more than 1,024 capabilities
	// (MaxCapabilities).
	CodeTooManyCapabilities = "too_many_capabilities"
	// CodeFederationScopeUnknown: federation_scope is not local or declared.
	CodeFederationScopeUnknown = "federation_scope_unknown"
	// CodeAsOfInvalid: as_of is neither a date nor an RFC 3339 datetime.
	CodeAsOfInvalid = "as_of_invalid"
	// CodeScorerUnknown: scorer is not baseline, guarded or hybrid.
	CodeScorerUnknown = "scorer_unknown"
	// CodeSemanticMissing: the scorer is hybrid, and the request has no semantic
	// input. The engine does not fall back to another scorer.
	CodeSemanticMissing = "semantic_missing"
	// CodeSemanticInvalid: the semantic input has no minimum similarity, a
	// similarity that is not a number from -1 to 1, or a similarity for a unit
	// that is not in the manifest. The code also applies to semantic input
	// without query terms or with a scorer that does not use it.
	CodeSemanticInvalid = "semantic_invalid"
	// CodeSemanticScope: the scorer is hybrid, and federation_scope is declared.
	// The similarities cover only units of the local manifest, so units of other
	// manifests would rank lower.
	CodeSemanticScope = "semantic_scope_unsupported"
	// CodeQuestionTooLong: the text given to SplitQuestion exceeds 8 KiB
	// (MaxQuestionBytes).
	CodeQuestionTooLong = "question_too_long"
	// CodeQuestionInvalid: the text given to SplitQuestion is not valid
	// UTF-8.
	CodeQuestionInvalid = "question_invalid"
)

// The codes of the warnings of a response. A warning is a diag.Diagnostic,
// so every one of its codes is declared in the diag package; the names here
// are the same codes as text, for a caller that compares with the JSON.
const (
	// CodeFederationScopeLocal: federation_scope: declared was answered as
	// local: no declared manifest took part.
	CodeFederationScopeLocal = string(diag.FederationScopeLocal)
	// CodeFederationScopePartial: federation_scope: declared was answered
	// without one or more of the declared manifests.
	CodeFederationScopePartial = string(diag.FederationScopePartial)
	// CodeManifestNotFor: an entry of the manifest's own not_for matches a
	// term. The whole manifest may be the wrong place to search; no unit is
	// demoted or left out for it (SPEC §15.11).
	CodeManifestNotFor = string(diag.ManifestNotForMatch)
	// CodeUnitIDMissing: a unit has no id and cannot be returned. It is in
	// neither the results nor the excluded list. The same code as the
	// validator's.
	CodeUnitIDMissing = string(diag.UnitIDMissing)
	// CodeDuplicateUnitID: a unit repeats the id of an earlier one. The
	// first wins; the later unit is not a unit of the manifest. The same
	// code as the validator's.
	CodeDuplicateUnitID = string(diag.DuplicateUnitID)
	// CodeSupersededCycle: a superseded_by chain leads back to its start.
	// The entry that closes the cycle is ignored. The same code as the
	// validator's.
	CodeSupersededCycle = string(diag.TemporalSupersededCycle)
	// CodeNotForUnreadable: a returned unit, or the manifest itself, has a
	// not_for with something in it that cannot be read, so a match may have
	// been missed.
	CodeNotForUnreadable = string(diag.NotForUnreadable)
	// CodeBudgetEstimateMissing: a unit was returned under a token budget at
	// cost 0 because its cost is not known, so the results may cost more
	// than the budget.
	CodeBudgetEstimateMissing = string(diag.BudgetEstimateMissing)
	// CodeValidityUnreadable: include_all_temporal returned a unit whose
	// validity window cannot be read. No other request returns it.
	CodeValidityUnreadable = string(diag.ValidityUnreadable)
	// CodeWrongType: a returned unit has a value of the wrong type in
	// another field the query reads, and a rule took the field as not
	// declared; or an entry of the units list cannot be read. The same code
	// as the parser's.
	CodeWrongType = string(diag.WrongType)
)

// Response is the answer to a query. Either Error is set and nothing else
// is, or Error is nil and every unit of the manifest is in Results or in
// Excluded, once. Under federation_scope: declared that holds for the units
// of every manifest that took part.
//
// The same request on the same manifest always gives the same Response, and
// the same JSON, byte for byte.
type Response struct {
	// Error is set when the request was refused.
	Error *Error `json:"error,omitzero"`
	// Scoring names the scorer that was used: ScorerBaseline, ScorerGuarded or
	// ScorerHybrid.
	Scoring string `json:"scoring,omitzero"`
	// Semantic is set under ScorerHybrid only.
	Semantic *SemanticUse `json:"semantic,omitzero"`
	// Results are the selected units, best first.
	Results []Result `json:"results,omitzero"`
	// Excluded lists every other unit with the reason it was left out, in
	// declaration order.
	Excluded []Exclusion `json:"excluded,omitzero"`
	// LoadOrder is the ids of the results in an order in which every unit
	// comes after the units it depends on, directly or through others.
	// It is the rank order when no result depends on another. A dependency
	// moves the units it needs forward, so two units that do not depend on
	// each other can change places: with the rank x, y, z and x depending on
	// z, the order is z, x, y. A dependency never leads into another
	// manifest, and an entry is written as Result.Ref writes it.
	LoadOrder []string `json:"load_order,omitzero"`
	// BudgetExact and BudgetUsed are set when the request has a token
	// budget. BudgetUsed is the summed cost of the results. BudgetExact is
	// false when the cost of a result is not known and was counted as 0
	// (Request.OnMissingEstimate); BudgetUsed is then a lower bound, and the
	// warning budget_estimate_missing names the units.
	BudgetExact *bool  `json:"budget_exact,omitzero"`
	BudgetUsed  *int64 `json:"budget_used,omitzero"`
	// Warnings report what the caller should know and what does not change
	// the result. They are warnings of the query, not of the manifest: run
	// the validator for those.
	Warnings []diag.Diagnostic `json:"warnings,omitzero"`
}

// Err returns the error of a refused request as an error value, or nil.
func (r *Response) Err() error {
	if r == nil || r.Error == nil {
		return nil
	}
	return r.Error
}

// Result is one selected unit.
type Result struct {
	// UnitID is the id of the unit to load. When SubstitutedFor is set it is
	// the id of the summary unit.
	UnitID string `json:"unit_id"`
	// Score is the relevance score. With SubstitutedFor set it is the score
	// of the unit the summary replaced.
	Score int `json:"score"`
	// Path is the unit's path, relative to the manifest, as written. It is
	// "" for a unit that declares none, which the validator reports as an
	// error. A unit whose path was refused is never a result
	// (ExcludedPathInvalid).
	Path string `json:"path"`
	// TokenEstimate is the unit's hints.token_estimate, nil when it declares
	// none.
	TokenEstimate *int64 `json:"token_estimate"`
	// SummaryUnit is the unit's hints.summary_unit, nil when it declares
	// none.
	SummaryUnit *string `json:"summary_unit"`
	// MatchReason is the set of places a term was found, sorted. It is
	// empty when the request has no terms.
	MatchReason []string `json:"match_reason"`
	// Ranks says which part each ranking had in the score. It is set under
	// ScorerHybrid only. With SubstitutedFor set it is about the unit the
	// summary replaced.
	Ranks *Ranks `json:"ranks,omitzero"`
	// MatchedAlias is the first alias of the unit that contains a term,
	// when "alias" is among the reasons (SPEC §4.2a).
	MatchedAlias string `json:"matched_alias,omitzero"`
	// Caution is set when a not_for entry matched and the unit was demoted:
	// "not_for match: '<entry>'", with the entry as written. The caution of
	// the federated manifest the unit is from (Source.Caution) follows it.
	Caution string `json:"caution,omitzero"`
	// SubstitutedFor is the id of the unit this summary was returned in
	// place of, because that unit did not fit the budget. It is a unit of
	// the same manifest.
	SubstitutedFor string `json:"substituted_for,omitzero"`
	// Temporal is the unit's effective temporal block. It is set only under
	// include_all_temporal, and only for a unit that has one (SPEC §15.13).
	Temporal *Temporal `json:"temporal,omitzero"`
	// SourceManifest is the manifests[].id of the federated manifest the unit
	// is from, and nil for a unit of the local manifest (SPEC §15.8). UnitID
	// and Path are then those of that manifest: the same id in two manifests
	// is two units, and the path is relative to where that manifest is.
	SourceManifest *string `json:"source_manifest"`
}

// Ref names the unit of the result among the units of all manifests of the
// query: its id, and for a unit of a federated manifest the id of that
// manifest and "#" before it, as in "payments-service#api-key-rotation". The
// id of a manifest has no "#".
func (r *Result) Ref() string {
	if r.SourceManifest == nil {
		return r.UnitID
	}
	return ref(*r.SourceManifest, r.UnitID)
}

// Temporal is the effective temporal block of a unit, as written: the unit's
// own fields, and the root's for the fields the unit does not set.
type Temporal struct {
	ValidFrom    string `json:"valid_from,omitzero"`
	ValidUntil   string `json:"valid_until,omitzero"`
	RecordedAt   string `json:"recorded_at,omitzero"`
	SupersededBy string `json:"superseded_by,omitzero"`
}

// Exclusion says why a unit is not in the results.
type Exclusion struct {
	UnitID string `json:"unit_id"`
	// Code is one of the Excluded constants.
	Code string `json:"code"`
	// SourceManifest is as in Result. It is left out of the JSON for a unit
	// of the local manifest.
	SourceManifest *string `json:"source_manifest,omitzero"`
}

// Error is a refused request. Code is stable and is what a program matches;
// Message is for people and may change.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Error implements the error interface.
func (e *Error) Error() string {
	return "query: " + e.Code + ": " + e.Message
}

func newError(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}
