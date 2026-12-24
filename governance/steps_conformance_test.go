package governance

import (
	"maps"
	"reflect"
	"slices"
	"testing"
)

// vecStep is a step with the manifest's field names. A key that is absent
// is an absent field.
type vecStep struct {
	ID               string    `json:"id"`
	Uses             *string   `json:"uses"`
	Action           *string   `json:"action"`
	DependsOn        *[]string `json:"depends_on"`
	Level            *string   `json:"authority_level"`
	Escalation       []string  `json:"escalation"`
	SuccessCondition *string   `json:"success_condition"`
	OnFailure        *string   `json:"on_failure"`
	Timeout          *string   `json:"timeout"`
}

func optString(p *string) OptString {
	if p == nil {
		return OptString{}
	}
	return String(*p)
}

func buildSteps(in []vecStep) []StepDecl {
	out := []StepDecl{}
	for _, s := range in {
		d := StepDecl{
			ID: s.ID, Uses: optString(s.Uses), Action: s.Action != nil, Level: optLevel(s.Level),
			Escalation: s.Escalation, SuccessCondition: s.SuccessCondition != nil,
			OnFailure: optString(s.OnFailure), Timeout: optString(s.Timeout),
		}
		if s.DependsOn != nil {
			d.DependsOn = List(*s.DependsOn...)
		}
		out = append(out, d)
	}
	return out
}

type vecStepDiag struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Step     string `json:"step"`
	Subject  string `json:"subject"`
	Ref      string `json:"ref"`
}

type vecRecord struct {
	Step         string `json:"step"`
	Phase        string `json:"phase"`
	Condition    string `json:"condition"`
	Approval     string `json:"approval"`
	FailureGrant string `json:"failure_grant"`
}

func buildRecords(in []vecRecord) []StepRecord {
	var out []StepRecord
	for _, r := range in {
		out = append(out, StepRecord{
			Step: r.Step, Phase: StepPhase(r.Phase), Condition: ConditionOutcome(r.Condition),
			Approval: GrantOutcome(r.Approval), FailureGrant: GrantOutcome(r.FailureGrant),
		})
	}
	return out
}

type vecBlocker struct {
	Step string `json:"step"`
	Code string `json:"code"`
}

type vecStepState struct {
	Status    string       `json:"status"`
	Failure   string       `json:"failure"`
	Code      string       `json:"code"`
	BlockedBy []vecBlocker `json:"blocked_by"`
}

type vecGraph struct {
	Name   string    `json:"name"`
	Rule   string    `json:"rule"`
	Steps  []vecStep `json:"steps"`
	Expect struct {
		Usable    bool                `json:"usable"`
		Problem   string              `json:"problem"`
		Order     []string            `json:"order"`
		DependsOn map[string][]string `json:"depends_on"`
		Requires  map[string][]string `json:"requires"`
		OnFailure map[string]string   `json:"on_failure"`
		Cycles    [][]string          `json:"cycles"`
		Codes     []vecStepDiag       `json:"codes"`
	} `json:"expect"`
	Why string `json:"why"`
}

type stepsFile struct {
	vecHeader
	Graphs      []vecGraph `json:"graphs"`
	Independent []struct {
		Graph  string `json:"graph"`
		A      string `json:"a"`
		B      string `json:"b"`
		Expect bool   `json:"expect"`
		Why    string `json:"why"`
	} `json:"independent"`
	Runs []struct {
		Name       string      `json:"name"`
		Rule       string      `json:"rule"`
		Graph      string      `json:"graph"`
		Concurrent bool        `json:"concurrent"`
		Records    []vecRecord `json:"records"`
		Expect     struct {
			Status    string                  `json:"status"`
			Code      string                  `json:"code"`
			Subject   string                  `json:"subject"`
			Enactable []string                `json:"enactable"`
			WaitingOn []string                `json:"waiting_on"`
			Steps     map[string]vecStepState `json:"steps"`
		} `json:"expect"`
		Why string `json:"why"`
	} `json:"runs"`
	OnFailure []struct {
		Declared *string `json:"declared"`
		Expect   string  `json:"expect"`
		Known    bool    `json:"known"`
		Why      string  `json:"why"`
	} `json:"on_failure"`
	Timeouts []struct {
		Value string `json:"value"`
		Valid bool   `json:"valid"`
		Why   string `json:"why"`
	} `json:"timeouts"`
	Nesting []struct {
		Name      string `json:"name"`
		Playbooks []struct {
			ID   string   `json:"id"`
			Uses []string `json:"uses"`
		} `json:"playbooks"`
		Expect struct {
			Cycles [][]string `json:"cycles"`
			Code   string     `json:"code"`
		} `json:"expect"`
		Why string `json:"why"`
	} `json:"nesting"`
}

func loadSteps(t *testing.T) (stepsFile, map[string]StepGraph) {
	t.Helper()
	var file stepsFile
	loadVectors(t, "steps.json", &file)
	graphs := map[string]StepGraph{}
	for _, v := range file.Graphs {
		if _, dup := graphs[v.Name]; dup {
			t.Fatalf("graph %q is named twice", v.Name)
		}
		graphs[v.Name] = NewStepGraph(buildSteps(v.Steps))
	}
	return file, graphs
}

// emptyNil makes a nil list and an empty one compare equal.
func emptyNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func TestConformanceStepGraph(t *testing.T) {
	file, graphs := loadSteps(t)
	wantCount(t, "graphs", len(file.Graphs), 34)
	for _, v := range file.Graphs {
		t.Run(v.Name, func(t *testing.T) {
			if v.Rule == "" || v.Why == "" {
				t.Error("a vector names its rule and its derivation")
			}
			g, want := graphs[v.Name], v.Expect
			if g.Usable() != want.Usable || string(g.Problem()) != want.Problem {
				t.Errorf("usable %v problem %q, want %v %q", g.Usable(), g.Problem(), want.Usable, want.Problem)
			}
			codes := []vecStepDiag{}
			for _, d := range g.Diagnostics() {
				codes = append(codes, vecStepDiag{Code: string(d.Code), Severity: string(d.Severity), Step: d.Subject, Ref: d.Ref})
			}
			if !slices.Equal(codes, emptyNil(want.Codes)) {
				t.Errorf("codes\n got %v\nwant %v", codes, want.Codes)
			}
			if !reflect.DeepEqual(emptyNil(g.Cycles()), emptyNil(want.Cycles)) {
				t.Errorf("cycles %v, want %v", g.Cycles(), want.Cycles)
			}
			if !slices.Equal(g.Order(), want.Order) {
				t.Errorf("order %v, want %v", g.Order(), want.Order)
			}
			if !want.Usable {
				if want.Order != nil || want.DependsOn != nil || want.Requires != nil || want.OnFailure != nil {
					t.Error("a graph that is not usable answers nothing")
				}
				for _, s := range v.Steps {
					if _, ok := g.DependsOn(s.ID); ok {
						t.Errorf("DependsOn(%q) answers on a graph that is not usable", s.ID)
					}
				}
				return
			}
			if len(want.DependsOn) != len(v.Steps) || len(want.Requires) != len(v.Steps) || len(want.OnFailure) != len(v.Steps) {
				t.Fatal("the vector gives depends_on, requires and on_failure for every step")
			}
			for _, s := range v.Steps {
				if got, _ := g.DependsOn(s.ID); !slices.Equal(got, want.DependsOn[s.ID]) {
					t.Errorf("DependsOn(%q) = %v, want %v", s.ID, got, want.DependsOn[s.ID])
				}
				if got, _ := g.Requires(s.ID); !slices.Equal(got, want.Requires[s.ID]) {
					t.Errorf("Requires(%q) = %v, want %v", s.ID, got, want.Requires[s.ID])
				}
				if got, _ := g.OnFailure(s.ID); string(got) != want.OnFailure[s.ID] {
					t.Errorf("OnFailure(%q) = %q, want %q", s.ID, got, want.OnFailure[s.ID])
				}
			}
		})
	}
}

func TestConformanceStepIndependence(t *testing.T) {
	file, graphs := loadSteps(t)
	wantCount(t, "independent", len(file.Independent), 11)
	for _, v := range file.Independent {
		t.Run(v.Graph+"/"+v.A+"/"+v.B, func(t *testing.T) {
			g, ok := graphs[v.Graph]
			if !ok || v.Why == "" {
				t.Fatalf("graph %q, why %q", v.Graph, v.Why)
			}
			if got := g.Independent(v.A, v.B); got != v.Expect {
				t.Errorf("Independent(%q, %q) = %v, want %v", v.A, v.B, got, v.Expect)
			}
			if got := g.Independent(v.B, v.A); got != v.Expect {
				t.Errorf("Independent is not symmetric for %q and %q", v.A, v.B)
			}
		})
	}
}

func TestConformanceRunState(t *testing.T) {
	file, graphs := loadSteps(t)
	wantCount(t, "runs", len(file.Runs), 54)
	names := map[string]bool{}
	for _, v := range file.Runs {
		t.Run(v.Name, func(t *testing.T) {
			g, ok := graphs[v.Graph]
			if !ok || v.Rule == "" || v.Why == "" || names[v.Name] {
				t.Fatalf("graph %q, rule %q, why %q, or the name is used twice", v.Graph, v.Rule, v.Why)
			}
			names[v.Name] = true
			got, want := g.Progress(buildRecords(v.Records), v.Concurrent), v.Expect
			if string(got.Status) != want.Status || string(got.Code) != want.Code || got.Subject != want.Subject {
				t.Errorf("status %q code %q subject %q, want %q %q %q", got.Status, got.Code, got.Subject, want.Status, want.Code, want.Subject)
			}
			if !slices.Equal(emptyNil(got.Enactable), emptyNil(want.Enactable)) {
				t.Errorf("enactable %v, want %v", got.Enactable, want.Enactable)
			}
			if !slices.Equal(emptyNil(got.WaitingOn), emptyNil(want.WaitingOn)) {
				t.Errorf("waiting_on %v, want %v", got.WaitingOn, want.WaitingOn)
			}
			if want.Status == string(RunRefused) {
				if got.Steps != nil || want.Steps != nil {
					t.Error("a refused run has no step states")
				}
				return
			}
			if len(want.Steps) != len(got.Steps) {
				t.Fatalf("the vector gives %d step states, the run has %d", len(want.Steps), len(got.Steps))
			}
			for _, s := range got.Steps {
				w := want.Steps[s.ID]
				blockers := []vecBlocker{}
				for _, b := range s.BlockedBy {
					blockers = append(blockers, vecBlocker{Step: b.Step, Code: string(b.Code)})
				}
				if string(s.Status) != w.Status || string(s.Failure) != w.Failure || string(s.Code) != w.Code ||
					!slices.Equal(blockers, emptyNil(w.BlockedBy)) {
					t.Errorf("step %q: %+v, want %+v", s.ID, s, w)
				}
			}
		})
	}
}

func TestConformanceStepTables(t *testing.T) {
	file, _ := loadSteps(t)
	wantCount(t, "on_failure", len(file.OnFailure), 7)
	for _, v := range file.OnFailure {
		got, known := ParseOnFailure(optString(v.Declared))
		if string(got) != v.Expect || known != v.Known || v.Why == "" {
			t.Errorf("ParseOnFailure(%v) = %q, %v, want %q, %v", optString(v.Declared), got, known, v.Expect, v.Known)
		}
	}
	wantCount(t, "timeouts", len(file.Timeouts), 23)
	for _, v := range file.Timeouts {
		if got := ValidTimeout(v.Value); got != v.Valid || v.Why == "" {
			t.Errorf("ValidTimeout(%q) = %v, want %v", v.Value, got, v.Valid)
		}
	}
	wantCount(t, "nesting", len(file.Nesting), 5)
	for _, v := range file.Nesting {
		var in []PlaybookUses
		for _, p := range v.Playbooks {
			in = append(in, PlaybookUses{ID: p.ID, Uses: p.Uses})
		}
		cycles, code := NestingCycles(in)
		if !reflect.DeepEqual(emptyNil(cycles), emptyNil(v.Expect.Cycles)) || string(code) != v.Expect.Code || v.Why == "" {
			t.Errorf("%s: cycles %v code %q, want %v %q", v.Name, cycles, code, v.Expect.Cycles, v.Expect.Code)
		}
	}
}

type vecScope struct {
	vecTokens
	Deny *vecTokens `json:"deny"`
}

func (s *vecScope) build() *Scope {
	if s == nil {
		return nil
	}
	out := &Scope{Allow: *s.vecTokens.build()}
	if s.Deny != nil {
		out.Deny = *s.Deny.build()
	}
	return out
}

type vecPlaybookUnit struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"`
	LoadEligible *bool     `json:"load_eligible"`
	Level        *string   `json:"authority_level"`
	Scope        *vecScope `json:"action_scope"`
	Composed     bool      `json:"composed"`
	Steps        []vecStep `json:"steps"`
}

func (u vecPlaybookUnit) unit() Unit {
	out := Unit{ID: u.ID, Kind: u.Kind, HasActionScope: u.Scope != nil}
	if u.LoadEligible != nil {
		out.LoadEligible = Bool(*u.LoadEligible)
	}
	return out
}

type vecReason struct {
	Code    string      `json:"code"`
	Effect  string      `json:"effect"`
	Final   bool        `json:"final"`
	Step    string      `json:"step"`
	Binding []vecRef    `json:"binding"`
	Trigger string      `json:"trigger"`
	Attempt *vecAttempt `json:"attempt"`
	Source  string      `json:"source"`
	Pattern string      `json:"pattern"`
}

type vecAttempt struct {
	Dimension string `json:"dimension"`
	Token     string `json:"token"`
}

type enactmentFile struct {
	vecHeader
	Playbooks []struct {
		Name     string            `json:"name"`
		Rule     string            `json:"rule"`
		Manifest vecManifest       `json:"manifest"`
		Playbook vecPlaybookUnit   `json:"playbook"`
		Units    []vecPlaybookUnit `json:"units"`
		Expect   struct {
			Enactable       bool                `json:"enactable"`
			Problem         string              `json:"problem"`
			InlineSteps     int                 `json:"inline_steps"`
			ScopeVerifiable bool                `json:"scope_verifiable"`
			Codes           []vecStepDiag       `json:"codes"`
			Blocked         map[string][]string `json:"blocked"`
		} `json:"expect"`
		Why string `json:"why"`
	} `json:"playbooks"`
	Enactments []struct {
		Name       string       `json:"name"`
		Rule       string       `json:"rule"`
		Playbook   string       `json:"playbook"`
		Step       string       `json:"step"`
		Concurrent bool         `json:"concurrent"`
		Records    []vecRecord  `json:"records"`
		Subjects   []vecSubject `json:"subjects"`
		Grants     []vecGrant   `json:"grants"`
		Required   *string      `json:"required"`
		Confidence *float64     `json:"confidence"`
		Threshold  *float64     `json:"threshold"`
		Attempts   []vecAttempt `json:"attempts"`
		Expect     struct {
			Verdict   string      `json:"verdict"`
			Run       string      `json:"run"`
			Status    string      `json:"status"`
			Reasons   []vecReason `json:"reasons"`
			Authority *vecResult  `json:"authority"`
			Scope     []string    `json:"scope"`
		} `json:"expect"`
		Why string `json:"why"`
	} `json:"enactments"`
}

func optNumber(p *float64) OptNumber {
	if p == nil {
		return OptNumber{}
	}
	return Number(*p)
}

// loadEnactments builds the plan of every playbook vector. The playbook and
// the units its steps use are added to the manifest's units, with the
// authority_level each declares.
func loadEnactments(t *testing.T) (enactmentFile, map[string]Plan) {
	t.Helper()
	var file enactmentFile
	loadVectors(t, "step-enactment.json", &file)
	plans := map[string]Plan{}
	for _, v := range file.Playbooks {
		if _, dup := plans[v.Name]; dup {
			t.Fatalf("playbook %q is named twice", v.Name)
		}
		decl := v.Manifest.build()
		decl.Units = append(decl.Units, Entity{ID: v.Playbook.ID, Level: optLevel(v.Playbook.Level)})
		p := Playbook{Unit: v.Playbook.unit(), Scope: v.Playbook.Scope.build(), Steps: buildSteps(v.Playbook.Steps), Targets: map[string]StepTarget{}}
		for _, u := range v.Units {
			decl.Units = append(decl.Units, Entity{ID: u.ID, Level: optLevel(u.Level)})
			p.Targets[u.ID] = StepTarget{Unit: u.unit(), Scope: u.Scope.build(), Composed: u.Composed}
		}
		plans[v.Name] = CheckPlaybook(p, Check(decl))
	}
	return file, plans
}

func TestConformancePlaybookCheck(t *testing.T) {
	file, plans := loadEnactments(t)
	wantCount(t, "playbooks", len(file.Playbooks), 21)
	for _, v := range file.Playbooks {
		t.Run(v.Name, func(t *testing.T) {
			if v.Rule == "" || v.Why == "" {
				t.Error("a vector names its rule and its derivation")
			}
			pl, want := plans[v.Name], v.Expect
			if pl.Enactable() != want.Enactable || string(pl.Graph().Problem()) != want.Problem {
				t.Errorf("enactable %v problem %q, want %v %q", pl.Enactable(), pl.Graph().Problem(), want.Enactable, want.Problem)
			}
			if pl.InlineSteps() != want.InlineSteps || pl.ScopeVerifiable() != want.ScopeVerifiable {
				t.Errorf("inline steps %d, scope verifiable %v, want %d, %v", pl.InlineSteps(), pl.ScopeVerifiable(), want.InlineSteps, want.ScopeVerifiable)
			}
			codes := []vecStepDiag{}
			for _, d := range pl.Diagnostics() {
				codes = append(codes, vecStepDiag{Code: string(d.Code), Severity: string(d.Severity), Subject: d.Subject, Ref: d.Ref})
			}
			if !slices.Equal(codes, emptyNil(want.Codes)) {
				t.Errorf("codes\n got %v\nwant %v", codes, want.Codes)
			}
			blocked := map[string][]string{}
			for i, rs := range pl.StaticReasons() {
				for _, r := range rs {
					if r.Effect != EffectRefuse || !r.Final {
						t.Errorf("a static reason is a final refusal: %+v", r)
					}
					id := v.Playbook.Steps[i].ID
					blocked[id] = append(blocked[id], string(r.Code))
				}
			}
			if !maps.EqualFunc(blocked, want.Blocked, func(a, b []string) bool { return slices.Equal(a, b) }) {
				t.Errorf("blocked %v, want %v", blocked, want.Blocked)
			}
		})
	}
}

func TestConformanceStepEnactment(t *testing.T) {
	file, plans := loadEnactments(t)
	wantCount(t, "enactments", len(file.Enactments), 50)
	names := map[string]bool{}
	for _, v := range file.Enactments {
		t.Run(v.Name, func(t *testing.T) {
			pl, ok := plans[v.Playbook]
			if !ok || v.Rule == "" || v.Why == "" || names[v.Name] {
				t.Fatalf("playbook %q, rule %q, why %q, or the name is used twice", v.Playbook, v.Rule, v.Why)
			}
			names[v.Name] = true
			q := StepQuery{
				Step: v.Step, Run: buildRecords(v.Records), Concurrent: v.Concurrent, Grants: buildGrants(v.Grants),
				Required: optString(v.Required), Confidence: optNumber(v.Confidence), Threshold: optNumber(v.Threshold),
			}
			for _, s := range v.Subjects {
				q.Subjects = append(q.Subjects, Subject{Kind: RefKind(s.Kind), ID: s.ID})
			}
			for _, a := range v.Attempts {
				q.Attempts = append(q.Attempts, Attempt{Dimension: Dimension(a.Dimension), Token: a.Token})
			}
			got, want := pl.Enactment(q), v.Expect
			if string(got.Verdict) != want.Verdict || string(got.Run) != want.Run || string(got.Status) != want.Status {
				t.Errorf("verdict %q run %q status %q, want %q %q %q", got.Verdict, got.Run, got.Status, want.Verdict, want.Run, want.Status)
			}
			if got.Enactable() != (want.Verdict == "enact") || got.Enactable() != (len(got.Reasons) == 0) {
				t.Errorf("Enactable() = %v with %d reasons", got.Enactable(), len(got.Reasons))
			}
			reasons := []vecReason{}
			for _, r := range got.Reasons {
				vr := vecReason{
					Code: string(r.Code), Effect: string(r.Effect), Final: r.Final, Step: r.Step,
					Trigger: string(r.Trigger), Source: string(r.Source), Pattern: r.Pattern,
				}
				for _, b := range r.Binding {
					vr.Binding = append(vr.Binding, vecRef{Origin: string(b.Origin), ID: b.ID})
				}
				if r.Attempt != (Attempt{}) {
					vr.Attempt = &vecAttempt{string(r.Attempt.Dimension), r.Attempt.Token}
				}
				reasons = append(reasons, vr)
			}
			if !reflect.DeepEqual(reasons, emptyNil(want.Reasons)) {
				t.Errorf("reasons\n got %s\nwant %s", showReasons(reasons), showReasons(want.Reasons))
			}
			if want.Authority != nil {
				a := *want.Authority
				a.Codes = codeSet(diagCodes(got.Authority.Diagnostics))
				checkResult(t, got.Authority, a)
			}
			if want.Scope != nil {
				var codes []string
				for _, d := range got.Scope {
					codes = append(codes, string(d.Code))
				}
				if !slices.Equal(codes, want.Scope) {
					t.Errorf("scope decisions %v, want %v", codes, want.Scope)
				}
			}
		})
	}
}

func showReasons(rs []vecReason) string {
	out := ""
	for _, r := range rs {
		out += "\n  " + r.Code + " " + r.Effect
		if r.Final {
			out += " final"
		}
		if r.Step != "" {
			out += " step=" + r.Step
		}
		if r.Trigger != "" {
			out += " trigger=" + r.Trigger
		}
		for _, b := range r.Binding {
			out += " binding=" + b.Origin + ":" + b.ID
		}
		if r.Attempt != nil {
			out += " attempt=" + r.Attempt.Dimension + ":" + r.Attempt.Token
		}
		if r.Source != "" {
			out += " source=" + r.Source + " pattern=" + r.Pattern
		}
	}
	return out
}
