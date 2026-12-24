package cli

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/descoped/dkcp/author"
	"github.com/descoped/dkcp/eval"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/sync"
)

// maxTuneProblems is how many cases that speak against one proposal are listed.
const maxTuneProblems = 20

// proposedTerms are the two lists that a model proposed.
type proposedTerms struct {
	Triggers []string `json:"triggers"`
	NotFor   []string `json:"not_for"`
}

// measurement is what "dkcp tune" measured, before and after what was kept.
type measurement struct {
	Scoring string `json:"scoring"`
	// HeldOut are the ids of the cases that no request had.
	HeldOut     []string     `json:"held_out"`
	TuningPart  measuredPart `json:"tuning_part"`
	HeldOutPart measuredPart `json:"held_out_part"`
	// Moved are the cases whose rank is another one after.
	Moved []movedCase `json:"moved"`
}

type measuredPart struct {
	Cases       int         `json:"cases"`
	RankedCases int         `json:"ranked_cases"`
	Before      partNumbers `json:"before"`
	After       partNumbers `json:"after"`
}

type partNumbers struct {
	HitRateAt1         *float64 `json:"hit_rate_at_1"`
	HitRateAt3         *float64 `json:"hit_rate_at_3"`
	MeanReciprocalRank *float64 `json:"mean_reciprocal_rank"`
	Unwanted           int      `json:"unwanted"`
}

type movedCase struct {
	ID      string `json:"id"`
	HeldOut bool   `json:"held_out"`
	// RankBefore and RankAfter are null when no expected unit was found.
	RankBefore *int `json:"rank_before"`
	RankAfter  *int `json:"rank_after"`
}

// wentWrong reports whether a case is one to tune for.
func wentWrong(c *eval.Result) bool { return c.Misrouted() || len(c.Unwanted) > 0 }

// enoughCases refuses to tune when one of the two parts measures no rank: on
// the tuning part nothing could rise, and without the other nothing would show
// what a rise is worth. A file whose questions all go right needs no tuning and
// is not refused.
func (r *authorRun) enoughCases() *refusal {
	held := r.before.Part((*eval.Case).HeldOut)
	if !slices.ContainsFunc(r.before.Cases, func(c eval.Result) bool { return wentWrong(&c) }) || held.Ranked > 0 && held.Ranked < r.before.Ranked {
		return nil
	}
	part := "the part that is held out"
	if held.Ranked > 0 {
		part = "the part that is not held out"
	}
	return refuse(ExitUsage, CodeTuneTooFewCases, "%s has %s with expect, and %s has none of them, so nothing was tuned; add cases",
		r.cases.path, plural(r.before.Ranked, "case"), part)
}

// heldOut returns the ids of the cases that are held out.
func (r *authorRun) heldOut() []string {
	ids := []string{}
	for i := range r.before.Cases {
		if c := r.before.Cases[i].Case; c.HeldOut() {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

// questionsAbout returns the questions of the tuning part that should reach the
// unit and do not, and those it is found for wrongly, by the manifest with what
// was kept so far. It is the one place that hands questions to a request, and
// only a case that showable lets through passes it.
func (r *authorRun) questionsAbout(id string) (missed []author.Missed, wrong []string) {
	for i := range r.measured.Cases {
		c := &r.measured.Cases[i]
		if !r.shown[i] {
			continue
		}
		expected := names(c.Case.Expect, id)
		switch {
		case expected && c.Misrouted():
			m := author.Missed{Question: c.Case.Question}
			if c.First != nil {
				m.First = r.rival(c.First.UnitID)
			}
			missed = append(missed, m)
		case !expected && c.Misrouted() && c.First != nil && c.First.UnitID == id,
			slices.ContainsFunc(c.Unwanted, func(p eval.Placed) bool { return p.UnitID == id }):
			wrong = append(wrong, c.Case.Question)
		}
	}
	return missed, wrong
}

// showable says for each case of the suite whether a request may have its
// question: the case is not held out, and heldQuestions does not name the
// question. It is worked out once for a run, because questionsAbout goes through
// every case for every unit, and a tuning changes nothing that a policy reads.
func (r *authorRun) showable(suite *eval.Suite) []bool {
	held := heldQuestions(r.all, suite, r.maySend)
	shown := make([]bool, len(suite.Cases))
	for i := range suite.Cases {
		c := &suite.Cases[i]
		shown[i] = !c.HeldOut() && !held[eval.QuestionKey(c.Question)]
	}
	return shown
}

// heldQuestions returns the questions that may not go to a provider, by
// eval.QuestionKey: those of the cases that name a unit that may not be sent.
// Which question a unit answers, or does not, says something about its content,
// as its intent does, so the policy of the unit covers it. The same question in
// another case says the same.
func heldQuestions(m *manifest.Manifest, suite *eval.Suite, maySend func(int) bool) map[string]bool {
	units := map[string]bool{}
	for i, u := range m.Units.Value() {
		if !maySend(i) {
			units[u.ID.Value()] = true
		}
	}
	isHeld := func(ref eval.UnitRef) bool { return units[ref.ID] }
	held := map[string]bool{}
	for i := range suite.Cases {
		if c := &suite.Cases[i]; slices.ContainsFunc(c.Expect, isHeld) || slices.ContainsFunc(c.NotExpect, isHeld) {
			held[eval.QuestionKey(c.Question)] = true
		}
	}
	return held
}

func (r *authorRun) misrouted(id string) bool {
	missed, wrong := r.questionsAbout(id)
	return len(missed)+len(wrong) > 0
}

// rival describes a unit that came first in place of another. When its policy
// speaks against sending it, the id goes alone.
func (r *authorRun) rival(id string) *author.Rival {
	rival := &author.Rival{ID: id}
	units := r.all.Units.Value()
	for i := range units {
		u := &units[i]
		if u.ID.Value() != id {
			continue
		}
		if !r.maySend(i) {
			return &author.Rival{ID: id}
		}
		rival.Fields = &author.Fields{Intent: u.Intent.Value(), Triggers: u.Triggers.Value(), NotFor: u.NotFor.Value()}
	}
	return rival
}

// orderForTuning puts the units that miss a question before those that are only
// found wrongly: the right unit is to be found, and often that settles both.
func (r *authorRun) orderForTuning() {
	var missing, others []*authorUnit
	for _, unit := range r.units {
		if r.ctx.Err() != nil {
			return
		}
		if missed, _ := r.questionsAbout(unit.ID); len(missed) > 0 {
			missing = append(missing, unit)
		} else {
			others = append(others, unit)
		}
	}
	r.units = append(missing, others...)
}

// judge decides about the terms that a model proposed for a unit: they are
// written into the manifest with what was kept before, every case is asked, and
// the terms stay only when that measures better. No model has a say in it.
func (r *authorRun) judge(unit *authorUnit, t *author.Tuned) {
	unit.Proposed = &proposedTerms{Triggers: orEmpty(t.Triggers), NotFor: orEmpty(t.NotFor)}
	drop := func(outcome string, problems ...authorProblem) {
		unit.Outcome, unit.fields = outcome, nil
		unit.Problems = append(unit.Problems, problems...)
	}
	unit.fields = &t.Parsed
	plan, err := r.plan()
	if err != nil {
		r.broken, _ = syncRefusal(r.path, err)
		return
	}
	if slices.Contains(plan.Left(), unit.index) {
		drop(outcomeLeft)
		r.leaveFor(unit, plan)
		return
	}
	if !slices.ContainsFunc(plan.Changes(), func(c sync.Change) bool {
		return c.Index == unit.index && (c.Field == "triggers" || c.Field == "not_for")
	}) {
		drop(outcomeNotKept, authorProblem{Code: CodeTuneNoChange, Message: "the model proposed no other term that may be written"})
		return
	}
	changed, err := plan.Apply()
	if err != nil {
		var e *sync.Error
		if !errors.As(err, &e) {
			r.broken, _ = syncRefusal(r.path, err)
			return
		}
		drop(outcomeLeft, authorProblem{Code: string(e.Code), Message: "the manifest cannot be written with these terms"})
		return
	}
	was, wasOwn := r.all, r.own
	all, own, refused, _ := r.whole(changed)
	if refused != nil {
		r.broken = refuse(refused.exit, refused.code, "%s cannot be read with the proposed terms, so nothing was written; what it includes may have changed while the command ran", r.path)
		return
	}
	r.all, r.own = all, own
	report, ds, refused := r.askCases(r.cases.suite)
	if ds != nil {
		refused = refuse(ExitUsage, CodeEvalFileInvalid, "%s cannot be asked of the changed manifest", r.cases.path)
	}
	if refused != nil {
		r.broken = refused
		return
	}
	if against := speakAgainst(eval.Compare(r.measured, report)); len(against) > 0 {
		r.all, r.own = was, wasOwn
		drop(outcomeNotKept, against...)
		return
	}
	r.measured = report
	unit.Outcome = outcomeTuned
	_, marked := sync.Marker(unit.unit)
	unit.WasConfirmed = !marked
}

// speakAgainst returns why a change is not kept, or nothing when it is: a case
// of the tuning part went better, and no case of either part went worse.
func speakAgainst(differences []eval.Difference) []authorProblem {
	var against []authorProblem
	gain := false
	for i := range differences {
		d := &differences[i]
		part := "a case of the tuning part"
		if d.Case.HeldOut() {
			part = "a case that is held out"
		}
		if d.Worse() {
			against = append(against, authorProblem{Code: CodeTuneCaseWorse, Case: d.Case.ID,
				Message: fmt.Sprintf("%s would go from rank %s to %s", part, rankText(d.Before), rankText(d.After))})
		}
		for _, id := range d.NewUnwanted {
			against = append(against, authorProblem{Code: CodeTuneUnwantedUnit, Case: d.Case.ID,
				Message: fmt.Sprintf("%s would find the unwanted unit %s", part, id)})
		}
		gain = gain || !d.Case.HeldOut() && (d.Better() || len(d.GoneUnwanted) > 0)
	}
	if len(against) == 0 && !gain {
		return []authorProblem{{Code: CodeTuneNoGain, Message: "no case of the tuning part would go better"}}
	}
	return against[:min(len(against), maxTuneProblems)]
}

func rankText(rank int) string {
	if rank == 0 {
		return "none"
	}
	return fmt.Sprint(rank)
}

func orEmpty(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

// measurement compares the manifest as it is with what was kept.
func (r *authorRun) measurement() *measurement {
	part := func(in func(*eval.Case) bool) measuredPart {
		before, after := r.before.Part(in), r.measured.Part(in)
		return measuredPart{Cases: len(before.Cases), RankedCases: before.Ranked, Before: numbersOf(before), After: numbersOf(after)}
	}
	out := &measurement{Scoring: r.before.Scoring, HeldOut: r.heldOut(), Moved: []movedCase{},
		TuningPart: part(func(c *eval.Case) bool { return !c.HeldOut() }), HeldOutPart: part((*eval.Case).HeldOut)}
	rank := func(n int) *int {
		if n == 0 {
			return nil
		}
		return &n
	}
	for _, d := range eval.Compare(r.before, r.measured) {
		if d.Before != d.After {
			out.Moved = append(out.Moved, movedCase{ID: d.Case.ID, HeldOut: d.Case.HeldOut(), RankBefore: rank(d.Before), RankAfter: rank(d.After)})
		}
	}
	return out
}

func numbersOf(report *eval.Report) partNumbers {
	rate := func(value float64, ok bool) *float64 {
		if !ok {
			return nil
		}
		return &value
	}
	return partNumbers{HitRateAt1: rate(report.HitRateAt1()), HitRateAt3: rate(report.HitRateAt3()),
		MeanReciprocalRank: rate(report.MeanReciprocalRank()), Unwanted: report.Unwanted}
}

// printProposal prints what a model proposed and was not kept, and that a unit
// has to be confirmed again.
func (r *authorRun) printProposal(unit *authorUnit) {
	if unit.Proposed != nil && unit.Outcome != outcomeTuned {
		r.app.outf("  proposed triggers: %s\n  proposed not_for: %s\n", cmp.Or(quotedList(unit.Proposed.Triggers), "(none)"), cmp.Or(quotedList(unit.Proposed.NotFor), "(none)"))
	}
	if unit.WasConfirmed {
		r.app.outf("  the unit had no review marker; with this change it is a draft again until a person accepts it\n")
	}
}

// printMeasurement prints the numbers of both parts.
func (r *authorRun) printMeasurement(m *measurement) {
	number := func(v *float64) string {
		if v == nil {
			return "none"
		}
		return fmt.Sprintf("%.3f", *v)
	}
	r.app.outf("\n%s, scorer %s\n", r.cases.path, m.Scoring)
	for _, part := range []struct {
		name string
		measuredPart
	}{{"tuning part", m.TuningPart}, {"held out", m.HeldOutPart}} {
		b, a := part.Before, part.After
		r.app.outf("  %s, %s: hit rate at 1 %s -> %s, at 3 %s -> %s, mean reciprocal rank %s -> %s, unwanted units in %d -> %d\n",
			part.name, plural(part.Cases, "case"), number(b.HitRateAt1), number(a.HitRateAt1), number(b.HitRateAt3), number(a.HitRateAt3),
			number(b.MeanReciprocalRank), number(a.MeanReciprocalRank), b.Unwanted, a.Unwanted)
	}
	r.app.outf("  held out, in no request: %s\n", cmp.Or(strings.Join(m.HeldOut, ", "), "(none)"))
	for _, c := range m.Moved {
		part := ""
		if c.HeldOut {
			part = " (held out)"
		}
		text := func(rank *int) string {
			if rank == nil {
				return "none"
			}
			return fmt.Sprint(*rank)
		}
		r.app.outf("  %s%s: rank %s -> %s\n", c.ID, part, text(c.RankBefore), text(c.RankAfter))
	}
	r.app.outf("\n")
}
