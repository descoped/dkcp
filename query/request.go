package query

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"maps"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/temporal"
)

// The limits of a request. They bound the work of one query: the cost of
// scoring is the size of the manifest times the number of terms.
const (
	// MaxTerms is the most terms a request may carry, counted as given,
	// before empty and repeated terms are dropped.
	MaxTerms = 64
	// MaxTermLength is the longest term, in Unicode code points.
	MaxTermLength = 256
	// MaxCapabilities is the most entries has_capabilities may carry.
	MaxCapabilities = 1024
	// MaxRequestBytes is the largest request ParseRequest reads.
	MaxRequestBytes = 64 << 10
	// DefaultLimit is the number of results returned when the request sets
	// neither a limit nor a token budget (SPEC §15.4).
	DefaultLimit = 5
)

// The values of Request.OnMissingEstimate. All three count a declared
// token_estimate. They differ in a unit without one, and only under a token
// budget.
const (
	// EstimateInclude counts such a unit as 0 tokens, so it is always
	// included, as the specification says (SPEC.md:4154-4155). Its
	// size_bytes is not looked at. It is the default. The unit can be of any
	// size: the response names it in the warning budget_estimate_missing and
	// has budget_exact false.
	EstimateInclude = "include"
	// EstimateSizeBytes counts a quarter of its size_bytes, rounded up. A
	// unit that declares neither counts as 0, with the same warning.
	EstimateSizeBytes = "size_bytes"
	// EstimateExclude counts a quarter of its size_bytes too, and leaves a
	// unit that declares neither out, with the code estimate_missing. It is
	// the value for a budget that must hold.
	EstimateExclude = "exclude"
)

// The values of Request.FederationScope (SPEC §15.8).
const (
	FederationLocal    = "local"
	FederationDeclared = "declared"
)

// Request is a query: the request of SPEC §15.2 with the same field names in
// JSON, and Now, Limit, Scorer, Semantic, OnMissingEstimate, Kind and Format
// added. Kind and Format are dkcp extensions that the specification does not
// define. A request that leaves the added fields out, apart from Now, is the
// specification's request and is answered as the specification says.
//
// The zero Request with Now set is the default query: no terms, no filter but
// the defaults of the specification (deprecated units left out, units outside
// their validity window left out), and the first five units.
//
// A text field that is "" is not set. That holds for a Request built in Go;
// in JSON a field that is not set is left out, and ParseRequest refuses "".
//
// A field with a default other than its zero value is a pointer, and nil
// means the default. In Go 1.26 and later new(true) and new(8000) write such
// a value in one expression.
type Request struct {
	// Terms are the search terms. Each is matched whole, never split into
	// words; use SplitQuestion to turn a question into terms. An empty term
	// and a term that repeats an earlier one, compared in normal form, are
	// dropped. With no terms every unit matches with score 0.
	Terms []string `json:"terms,omitzero"`
	// Scorer names the scorer: ScorerBaseline (the default: substring, as
	// the specification says, in the scoring table and in the not_for
	// step), ScorerGuarded (short terms score as whole words only, and a
	// not_for entry matches whole words only) or ScorerHybrid (guarded, merged
	// with Semantic). Set ScorerGuarded when the terms come from
	// SplitQuestion.
	Scorer string `json:"scorer,omitzero"`
	// Semantic is the semantic ranking for ScorerHybrid, which needs it. With
	// any other scorer it is refused.
	Semantic *Semantic `json:"semantic,omitzero"`

	// Audience keeps the units whose audience list includes this value.
	// The comparison is literal.
	Audience string `json:"audience,omitzero"`
	// Scope keeps the units with this scope: global, project or module.
	Scope string `json:"scope,omitzero"`
	// Kind keeps the units of this kind, such as knowledge or skill. A unit
	// that declares none is of kind knowledge. A dkcp extension: SPEC §15.2
	// has no such field. Empty means no filter.
	Kind string `json:"kind,omitzero"`
	// Format keeps the units that declare this format, such as markdown.
	// A dkcp extension: SPEC §15.2 has no such field. Empty means no
	// filter.
	Format string `json:"format,omitzero"`
	// SensitivityMax is the ceiling: public, internal, confidential or
	// restricted. A unit above it is left out, and so is a unit whose
	// sensitivity is not known (finding Q8).
	SensitivityMax string `json:"sensitivity_max,omitzero"`

	// MaxTokenBudget is the most tokens the results may cost together.
	// Nil means no budget. Zero is a budget of zero, not "no budget".
	MaxTokenBudget *int64 `json:"max_token_budget,omitzero"`
	// IncludeSummaries lets the budget step return a unit's summary unit
	// when the unit itself does not fit. Nil means true.
	IncludeSummaries *bool `json:"include_summaries,omitzero"`
	// OnMissingEstimate says what the budget step does with a unit that
	// declares no token_estimate: EstimateInclude (the default),
	// EstimateSizeBytes or EstimateExclude (finding Q4).
	OnMissingEstimate string `json:"on_missing_estimate,omitzero"`

	// ExcludeDeprecated leaves out deprecated units. Nil means true.
	ExcludeDeprecated *bool `json:"exclude_deprecated,omitzero"`
	// HasCapabilities is the set of capabilities the agent has. A unit that
	// requires a capability outside it is left out.
	//
	// Nil means no filter, and every unit passes. A list that is set and
	// empty is an agent with no capabilities: it filters, and only units
	// that require nothing pass. A caller that builds the list with append
	// must therefore start from []string{} and not from a nil slice, or an
	// agent for which it finds no capability is given every unit. Nil is not
	// read as the empty list, because SPEC §15.2 makes the field optional
	// and a request that leaves it out has no filter (SPEC §15.6); JSON
	// tells the two apart as an absent field and [].
	HasCapabilities []string `json:"has_capabilities,omitzero"`
	// ExcludeStale leaves out units that are stale by their freshness
	// policy on the day of Now.
	ExcludeStale bool `json:"exclude_stale,omitzero"`
	// FederationScope is local or declared. Under declared an index of
	// NewFederatedIndex answers from the local manifest and the manifests it
	// was given. An Index of NewIndex, and Run, have one manifest: declared is
	// then answered as local, with a warning, as SPEC §15.8 requires of an
	// implementation without federation.
	FederationScope string `json:"federation_scope,omitzero"`

	// AsOf is the evaluation date of the validity windows: a date
	// (YYYY-MM-DD, the whole UTC day) or an RFC 3339 datetime (an instant).
	// Empty means the UTC day of Now.
	AsOf string `json:"as_of,omitzero"`
	// IncludeAllTemporal returns units whatever their validity window and
	// whether or not they are superseded, each with its temporal block.
	// Together with an AsOf other than today it is the error
	// temporal_query_conflict.
	IncludeAllTemporal bool `json:"include_all_temporal,omitzero"`

	// Limit is the most results to return. Nil means DefaultLimit, or no
	// limit when MaxTokenBudget is set, because the budget is then the
	// limit (finding Q5). Zero means no limit, unlike a MaxTokenBudget of
	// zero, which is the smallest budget: a request for no results asks
	// nothing, while a budget of zero still returns the units that cost
	// nothing. SPEC §15.4 only says that the limit may be configurable; the
	// case score-limit-zero-no-cap pins this reading as open.
	Limit *int `json:"limit,omitzero"`

	// Now is the evaluation time. It is required: the engine never reads a
	// clock, so the same request always gives the same response. A time
	// outside the years 0000 to 9999 in UTC is refused: no validity window
	// can be compared with it.
	Now time.Time `json:"now,omitzero"`
}

// ParseRequest reads a request from JSON. The field names are those of SPEC
// §15.2, with now, limit, scorer, semantic, on_missing_estimate, kind and
// format added.
//
// Reading is strict, because a request field that is misspelled and ignored
// is a filter that silently does not apply. All of these are refused with the
// code request_invalid: an unknown field, a field name in another case, a
// name given twice, a value of the wrong type, null as an entry of a list or a
// member of an object inside the request,
// text that is not UTF-8, data after the object, a value that is no object,
// and input larger than MaxRequestBytes. A field written as null is absent.
//
// A text field that is written as "" is refused with request_invalid too. In
// a Request "" means that the field is not set, so the filter would be off:
// a client that fills sensitivity_max from a variable that is not set would
// be given restricted units. "" is no level, audience, scope, kind, format,
// date or name of a scorer, and a client that wants no filter leaves the
// field out.
//
// The values themselves are checked by Run.
func ParseRequest(data []byte) (Request, *Error) {
	if len(data) > MaxRequestBytes {
		return Request{}, newError(CodeRequestInvalid, "the request is larger than %d bytes", MaxRequestBytes)
	}
	var req Request
	if err := json.Unmarshal(data, &req, json.RejectUnknownMembers(true)); err != nil {
		return Request{}, newError(CodeRequestInvalid, "the request is not a valid request object: %v", err)
	}
	if err := checkWritten(data); err != nil {
		return Request{}, err
	}
	return req, nil
}

// checkWritten refuses what a Request cannot show once it is read: a value
// that is null as a whole, a text field written as "", and a null among the
// entries of a list or the members of an object, which reads as "" or 0. The rule is by the form of the value
// and not by a list of names, so a field that is added later has it too. data
// is known to be readable as a Request.
func checkWritten(data []byte) *Error {
	var members map[string]jsontext.Value
	if err := json.Unmarshal(data, &members); err != nil || members == nil {
		return newError(CodeRequestInvalid, "the request is not a JSON object")
	}
	// In sorted order, so that a request with two problems always gives the
	// same message.
	for _, name := range slices.Sorted(maps.Keys(members)) {
		value := members[name]
		switch value.Kind() {
		case jsontext.KindString:
			var text string
			if err := json.Unmarshal(value, &text); err != nil || text == "" {
				return newError(CodeRequestInvalid, "%s is empty; leave the field out to set nothing", name)
			}
		case jsontext.KindBeginArray:
			var entries []jsontext.Value
			if err := json.Unmarshal(value, &entries); err != nil {
				return newError(CodeRequestInvalid, "%s cannot be read", name)
			}
			for i, entry := range entries {
				if entry.Kind() == jsontext.KindNull {
					return newError(CodeRequestInvalid, "%s[%d] is null", name, i)
				}
			}
		case jsontext.KindBeginObject:
			if hasNull(value) {
				return newError(CodeRequestInvalid, "%s has a value that is null", name)
			}
		}
	}
	return nil
}

// hasNull reports whether an object has a null in it, at any depth.
func hasNull(object jsontext.Value) bool {
	for dec := jsontext.NewDecoder(bytes.NewReader(object)); ; {
		token, err := dec.ReadToken()
		if err != nil {
			return false // the end: the value was read before
		}
		if token.Kind() == jsontext.KindNull {
			return true
		}
	}
}

// settings is a request after its values are checked and its defaults are
// applied.
type settings struct {
	terms []string // in normal form, without empty and repeated terms
	// wholeWord[i] is set when terms[i] matches a field only as a whole
	// word: a short term under the guarded and the hybrid scorer. Nil under
	// the baseline.
	wholeWord []bool
	scorer    string
	// notFor is the not_for rule of the scorer: substring under the
	// baseline, whole words under the other two.
	notFor notForRule

	audience, scope, kind, format string
	ceiling                       int // rank of sensitivity_max, -1 when not set

	budget           int64
	budgetSet        bool
	includeSummaries bool
	// costFromSize counts size_bytes where a unit has no token_estimate,
	// and excludeNoCost leaves out a unit whose cost is still not known.
	costFromSize, excludeNoCost bool

	excludeDeprecated bool
	capabilities      map[string]struct{} // nil when not set
	excludeStale      bool

	includeAllTemporal bool
	limit              int // 0 means no limit

	// declared is set for federation_scope: declared.
	declared bool
}

// check validates the request and applies the defaults. It refuses the first
// problem it finds, in a fixed order, so the code of a request with two
// problems is always the same.
func (req *Request) check() (*settings, *Error) {
	if req.Now.IsZero() {
		return nil, newError(CodeNowMissing, "now is required: the engine does not read a clock")
	}
	if !temporal.Day(req.Now).Valid() {
		return nil, newError(CodeNowInvalid, "now is outside the years 0000 to 9999 in UTC")
	}
	s := &settings{
		audience:           req.Audience,
		scope:              req.Scope,
		kind:               req.Kind,
		format:             req.Format,
		ceiling:            -1,
		includeSummaries:   true,
		excludeDeprecated:  true,
		excludeStale:       req.ExcludeStale,
		includeAllTemporal: req.IncludeAllTemporal,
		limit:              DefaultLimit,
	}

	if len(req.Terms) > MaxTerms {
		return nil, newError(CodeTooManyTerms, "%d terms; the limit is %d", len(req.Terms), MaxTerms)
	}
	seen := make(map[string]struct{}, len(req.Terms))
	for i, term := range req.Terms {
		if !utf8.ValidString(term) {
			return nil, newError(CodeTermInvalid, "terms[%d] is not valid UTF-8", i)
		}
		// The byte length is at most four times the count, so the count is
		// only taken for a term that could be within the limit.
		if len(term) > 4*MaxTermLength || utf8.RuneCountInString(term) > MaxTermLength {
			return nil, newError(CodeTermTooLong, "terms[%d] is longer than %d characters", i, MaxTermLength)
		}
		normal := Normalize(term)
		if normal == "" {
			continue
		}
		if _, repeated := seen[normal]; repeated {
			continue
		}
		seen[normal] = struct{}{}
		s.terms = append(s.terms, normal)
	}

	switch req.Scorer {
	case "", ScorerBaseline:
		s.scorer = ScorerBaseline
	case ScorerGuarded, ScorerHybrid:
		s.scorer = req.Scorer
		s.wholeWord = make([]bool, len(s.terms))
		for i, term := range s.terms {
			s.wholeWord[i] = utf8.RuneCountInString(term) < GuardedTermLength
		}
	default:
		return nil, newError(CodeScorerUnknown, "scorer must be %s, %s or %s", ScorerBaseline, ScorerGuarded, ScorerHybrid)
	}
	if err := req.checkSemantic(s); err != nil {
		return nil, err
	}
	s.notFor = notForRuleOf(s.scorer)

	if req.SensitivityMax != "" {
		rank, known := manifest.SensitivityRank(req.SensitivityMax)
		if !known {
			return nil, newError(CodeSensitivityMaxUnknown,
				"sensitivity_max must be public, internal, confidential or restricted")
		}
		s.ceiling = rank
	}

	if req.MaxTokenBudget != nil {
		if *req.MaxTokenBudget < 0 {
			return nil, newError(CodeBudgetNegative, "max_token_budget is negative")
		}
		s.budget, s.budgetSet = *req.MaxTokenBudget, true
		// The budget is the limit; the default of five applies only
		// without one (finding Q5).
		s.limit = 0
	}
	if req.IncludeSummaries != nil {
		s.includeSummaries = *req.IncludeSummaries
	}
	switch req.OnMissingEstimate {
	case "", EstimateInclude:
	case EstimateSizeBytes:
		s.costFromSize = true
	case EstimateExclude:
		s.costFromSize, s.excludeNoCost = true, true
	default:
		return nil, newError(CodeOnMissingEstimateUnknown, "on_missing_estimate must be include, size_bytes or exclude")
	}

	if req.ExcludeDeprecated != nil {
		s.excludeDeprecated = *req.ExcludeDeprecated
	}
	if req.HasCapabilities != nil {
		if len(req.HasCapabilities) > MaxCapabilities {
			return nil, newError(CodeTooManyCapabilities, "%d capabilities; the limit is %d",
				len(req.HasCapabilities), MaxCapabilities)
		}
		s.capabilities = make(map[string]struct{}, len(req.HasCapabilities))
		for _, c := range req.HasCapabilities {
			s.capabilities[capabilityKey(c)] = struct{}{}
		}
	}

	switch req.FederationScope {
	case "", FederationLocal:
	case FederationDeclared:
		if s.scorer == ScorerHybrid {
			return nil, newError(CodeSemanticScope, "the scorer %s answers from one manifest; federation_scope must be local", ScorerHybrid)
		}
		s.declared = true
	default:
		return nil, newError(CodeFederationScopeUnknown, "federation_scope must be local or declared")
	}

	if req.Limit != nil {
		if *req.Limit < 0 {
			return nil, newError(CodeLimitNegative, "limit is negative")
		}
		s.limit = *req.Limit
	}
	return s, nil
}

// capabilityKey is the form capabilities are compared in: a bare value and
// the same value with the prefix "tool:" are one capability, and any other
// prefix is part of the value (SPEC §15.6).
func capabilityKey(c string) string {
	const prefix = "tool:"
	if len(c) > len(prefix) && c[:len(prefix)] == prefix {
		return c[len(prefix):]
	}
	return c
}
