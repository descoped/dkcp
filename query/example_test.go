package query_test

import (
	"fmt"
	"strings"
	"time"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
)

const exampleManifest = `
kcp_version: "0.34"
project: example
version: 1.0.0
units:
  - id: deploy-runbook
    path: runbooks/deploy.md
    intent: "How do I deploy the service to production?"
    triggers: [deploy, rollout]
    hints: {token_estimate: 6000, summary_unit: deploy-tldr}
  - id: deploy-tldr
    path: runbooks/deploy-tldr.md
    intent: "The deployment steps on one page."
    hints: {token_estimate: 400}
  - id: api-authentication
    path: docs/api-auth.md
    intent: "How do services authenticate to the API?"
    triggers: [authentication, tokens]
    not_for: ["End-user login and session management"]
    not_for_strict: true
  - id: glossary
    path: docs/glossary.md
    intent: "What do our terms mean?"
`

// Terms and a token budget select units. The runbook does not fit the
// budget, so its summary is returned in its place, with the runbook's score.
func ExampleRun() {
	m, _ := manifest.Parse([]byte(exampleManifest), document.Limits{})

	budget := int64(1000)
	resp := query.Run(m, query.Request{
		Terms:          []string{"deploy"},
		MaxTokenBudget: &budget,
		Now:            time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC),
	})
	if err := resp.Err(); err != nil {
		fmt.Println(err)
		return
	}
	for _, r := range resp.Results {
		fmt.Printf("%s %d %v", r.UnitID, r.Score, r.MatchReason)
		if r.SubstitutedFor != "" {
			fmt.Printf(" in place of %s", r.SubstitutedFor)
		}
		fmt.Println()
	}
	for _, e := range resp.Excluded {
		fmt.Printf("left out: %s (%s)\n", e.UnitID, e.Code)
	}
	fmt.Println("tokens used:", *resp.BudgetUsed)
	// Output:
	// deploy-tldr 9 [id intent path trigger] in place of deploy-runbook
	// left out: deploy-runbook (over_budget)
	// left out: api-authentication (no_match)
	// left out: glossary (no_match)
	// tokens used: 400
}

// A request that cannot be answered is refused with a stable code.
func ExampleRun_refused() {
	m, _ := manifest.Parse([]byte(exampleManifest), document.Limits{})
	resp := query.Run(m, query.Request{
		SensitivityMax: "secret",
		Now:            time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC),
	})
	fmt.Println(resp.Error.Code)
	// Output:
	// sensitivity_max_unknown
}

// An Index prepares a manifest once for many queries. It is safe to share
// between goroutines. The second question shares the word "login" with the
// unit's not_for entry, and the unit is strict, so it is left out.
func ExampleNewIndex() {
	m, _ := manifest.Parse([]byte(exampleManifest), document.Limits{})
	ix := query.NewIndex(m)
	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)

	for _, question := range []string{"API tokens", "login tokens?"} {
		terms, err := query.SplitQuestion(question)
		if err != nil {
			fmt.Println(err.Code)
			continue
		}
		// Terms from a question are scored with the guarded scorer.
		resp := ix.Run(query.Request{Terms: terms, Scorer: query.ScorerGuarded, Now: now})
		fmt.Printf("%q:", question)
		for _, r := range resp.Results {
			fmt.Printf(" %s", r.UnitID)
		}
		for _, e := range resp.Excluded {
			if e.Code == query.ExcludedNotForStrict {
				fmt.Printf(" (%s is not for this)", e.UnitID)
			}
		}
		fmt.Println()
	}
	// Output:
	// "API tokens": api-authentication
	// "login tokens?": (api-authentication is not for this)
}

func ExampleSplitQuestion() {
	terms, _ := query.SplitQuestion(`How do I rotate an API-key, and "when"?`)
	fmt.Printf("%q\n", terms)
	terms, _ = query.SplitQuestion("Deploy deploy DEPLOY!")
	fmt.Printf("%q\n", terms)

	// A text over a bound is refused with a code, never cut.
	_, err := query.SplitQuestion(strings.Repeat("word ", 2000))
	fmt.Println(err.Code)
	// Output:
	// ["how" "do" "i" "rotate" "an" "api-key" "and" "when"]
	// ["deploy"]
	// question_too_long
}

func ExampleNormalize() {
	fmt.Println(query.Normalize("STRAßE"), query.Normalize("ΌΣΟΣ") == query.Normalize("όσος"))
	// Output:
	// straße true
}
