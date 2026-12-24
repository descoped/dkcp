// Package query answers "which units should an agent load for this task":
// the query engine of SPEC §15.
//
// A Request carries search terms, filters, a token budget and a limit. Run
// returns the matching units ranked, each with its score and the reasons for
// it, and every other unit with the code of the step that left it out. The
// engine is deterministic: it reads no clock (the time is Request.Now), no
// file and no network, and the same request on the same manifest gives the
// same response byte for byte.
//
// The specification's text, its worked examples and the reference code do
// not agree on the algorithm. This package implements the baseline that
// docs/spec-findings.md proposes (findings Q1 to Q15), and the fixtures in
// conformance/proposed/query pin it case by case.
//
// # The pipeline
//
// Predicates on one unit cannot affect each other, so their order is not
// part of the algorithm. The steps after them are ordered.
//
//  1. Predicates: audience, scope, kind, format, deprecated, sensitivity,
//     capabilities, staleness and the validity window.
//  2. Score, for each term: 5 points when any trigger contains the term, 3
//     when the intent does, 1 when the id, the path or an alias does. Each
//     award is given once per term, so a term gives at most 9 points. With
//     terms given, a unit that scores 0 is left out; with none, every unit
//     matches with score 0.
//  3. not_for: when an entry of the unit's not_for contains a term, a unit
//     with not_for_strict is left out, and any other gets the score
//     max(1, score/2) and a caution. "Contains" is substring under
//     ScorerBaseline, as SPEC.md:4372-4373 says, and whole words under
//     ScorerGuarded and ScorerHybrid (finding Q9). Where not_for cannot be read in full and
//     no other entry matches, a strict unit is left out and any other gets
//     a warning.
//  4. Supersession: a unit is left out when its superseded_by successor is
//     selectable, which SPEC §4.22 defines as active at the evaluation
//     instant and passing the audience filter. The successor need not match
//     a term or pass any other filter, so a query can return nothing where
//     the one matching unit is superseded. Skipped under
//     include_all_temporal.
//  5. Sort: score, highest first; at equal score a unit without a caution
//     before a unit with one; then declaration order. ScorerHybrid replaces
//     the scores before this step, see below.
//  6. Budget, when max_token_budget is set: walk the whole sorted list and
//     take each unit that fits what is left; for a unit that does not fit,
//     take its summary unit instead when that fits. The cost of a unit is
//     its token_estimate, and 0 without one, which SPEC.md:4154-4155 says
//     and on_missing_estimate can change (finding Q4).
//  7. Cap at the limit. The default of five applies only without a budget.
//  8. Load order: the results again, in rank order, with the units a result
//     depends on moved before it.
//
// Under federation_scope: declared an index of NewFederatedIndex answers from
// several manifests by the same steps: their units are one list, the local ones
// first and then those of each source as declared. A reference (superseded_by,
// summary_unit, depends_on) stays in the manifest that makes it.
//
// # Matching
//
// Terms are taken as given and never split into words. All matching is "the
// field contains the term" on text in the normal form of Normalize: Unicode
// Normalization Form C and simple case folding, the same in every locale.
// Two named scorers decide what "contains" means, a third merges the second
// with a semantic ranking, and the response names the one that was used.
//
// ScorerBaseline, the default, is the text of the specification: substring,
// in the scoring table and in the not_for step, whatever the length of the
// term. Explicit terms are answered with it.
//
// ScorerGuarded is for terms that come from a question in free text, which
// SplitQuestion turns into terms. It differs from the specification in two
// steps: a term of fewer than three code points scores only as a whole
// word, and a not_for entry matches a term only as whole words of the
// entry. Without it the word "I" of a question scores for almost every unit
// and fires every not_for entry with the letter i in it.
//
// # The semantic ranking
//
// ScorerHybrid is an experiment (finding Q15). The request brings a similarity
// for each unit (Request.Semantic), and the engine does not know where the
// numbers come from: it calls no model. The steps are those of ScorerGuarded
// with two differences. In step 2 a unit with score 0 stays when its similarity
// reaches the cut-off of the request. Before step 5 the units that are left are
// ranked twice, by their score and by similarity, and each gets the sum of
// 1/(FusionConstant+rank) over the rankings that have it: reciprocal rank
// fusion. So a similarity changes the order and can bring a unit in, and never
// lifts a step that leaves a unit out.
//
// # What is added to the specification's request
//
// A request with none of the fields below, apart from now, is the request
// of SPEC §15.2 and is answered by the rules above.
//
//   - now: the evaluation time. Required, because the engine reads no clock.
//   - limit: the cap that SPEC §15.4 fixes at five.
//   - scorer: baseline, guarded or hybrid.
//   - semantic: the similarities for hybrid, which needs them.
//   - on_missing_estimate: size_bytes counts the size of a unit that has no
//     token_estimate, and exclude also leaves out a unit that has neither,
//     with the code estimate_missing.
//   - kind and format: filters on the unit's kind and format. They are dkcp
//     extensions: the specification defines no such request field. Their
//     exclusion codes are kind and format.
//
// # Fields that limit
//
// A field that limits what is returned is read to deny when it is wrong
// (rule R3 of docs/spec-findings.md). The manifest package holds the rule
// as one table, manifest.LimitingFields, and this package reads every such
// field through it. Under sensitivity_max the sensitivity compared is
// manifest.SensitivityForCeiling: visibility.default when the unit has one
// (SPEC §4.16), because a request names no environment and no role, and
// unknown, which no ceiling admits, when nothing declares a level or a
// written value cannot be read. A temporal bound that cannot be read makes
// the unit never active, and a validated date or a max_age_days that cannot
// be read makes a dated unit stale. requires_capabilities has no most
// restrictive value, so a unit that writes it with a wrong type, or with
// one entry that cannot be read, fails every capability filter. A unit whose
// path was refused is never returned.
//
// A field that does not limit counts as not declared when it cannot be read.
// The unit is returned, and the response has a warning when that decided the
// answer to this request: a rule that could not be applied is never silent.
//
// # Bounds
//
// A request carries at most MaxTerms terms of at most MaxTermLength code
// points. The text of a manifest is put in normal form once, when the Index
// is built; a query then costs the size of that text times the number of
// terms, plus a sort of the candidates.
package query
