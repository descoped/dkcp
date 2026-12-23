package governance

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The proposed vectors are the tables of these tests. Each test asserts the
// number of cases it read, so that a vector cannot go missing unnoticed.
const vectorDir = "../conformance/proposed/vectors/governance"

func loadVectors(t *testing.T, name string, into any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(vectorDir, name))
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
}

func wantCount(t *testing.T, what string, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: %d cases, want %d", what, got, want)
	}
}

type vecHeader struct {
	Note    string   `json:"_note"`
	Finding []string `json:"_finding"`
	Spec    string   `json:"spec"`
}

type vecSource struct {
	ID          string  `json:"id"`
	Level       *string `json:"authority_level"`
	UnitRef     *string `json:"unit_ref"`
	TaskTypeRef *string `json:"task_type_ref"`
	AgentRef    *string `json:"agent_ref"`
}

type vecCeiling struct {
	Sources   []vecSource `json:"sources"`
	Mandatory []string    `json:"mandatory_sources"`
}

type vecEntity struct {
	ID      string      `json:"id"`
	Level   *string     `json:"authority_level"`
	Ceiling *vecCeiling `json:"grant_ceiling"`
}

type vecManifest struct {
	Scale     []string    `json:"authority_level_scale"`
	Units     []vecEntity `json:"units"`
	TaskTypes []vecEntity `json:"task_types"`
	Agents    []vecEntity `json:"agents"`
	Ceiling   *vecCeiling `json:"grant_ceiling"`
}

type vecSubject struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

type vecRequest struct {
	Subjects []vecSubject `json:"subjects"`
	Levels   []struct {
		Label string  `json:"label"`
		Level *string `json:"authority_level"`
	} `json:"levels"`
}

type vecGrant struct {
	Sources []string `json:"sources"`
	Level   string   `json:"level"`
}

type vecRef struct {
	Origin string `json:"origin"`
	ID     string `json:"id"`
}

type vecResult struct {
	Status  string   `json:"status"`
	Level   string   `json:"level"`
	Binding []vecRef `json:"binding"`
	Codes   []string `json:"codes"`
}

func optLevel(p *string) OptLevel {
	if p == nil {
		return OptLevel{}
	}
	return Level(*p)
}

func (c *vecCeiling) build() *Ceiling {
	if c == nil {
		return nil
	}
	out := &Ceiling{Sources: []Source{}, Mandatory: c.Mandatory}
	for _, s := range c.Sources {
		out.Sources = append(out.Sources, Source{ID: s.ID, Level: optLevel(s.Level), UnitRef: optString(s.UnitRef), TaskTypeRef: optString(s.TaskTypeRef), AgentRef: optString(s.AgentRef)})
	}
	return out
}

func buildEntities(in []vecEntity) []Entity {
	var out []Entity
	for _, e := range in {
		out = append(out, Entity{ID: e.ID, Level: optLevel(e.Level), Ceiling: e.Ceiling.build()})
	}
	return out
}

func (m vecManifest) build() Declarations {
	return Declarations{
		Scale:     NewScale(m.Scale),
		Units:     buildEntities(m.Units),
		TaskTypes: buildEntities(m.TaskTypes),
		Agents:    buildEntities(m.Agents),
		Ceiling:   m.Ceiling.build(),
	}
}

func (r vecRequest) build() Request {
	var out Request
	for _, s := range r.Subjects {
		out.Subjects = append(out.Subjects, Subject{Kind: RefKind(s.Kind), ID: s.ID})
	}
	for _, l := range r.Levels {
		out.Levels = append(out.Levels, InlineLevel{Label: l.Label, Level: optLevel(l.Level)})
	}
	return out
}

func buildGrants(in []vecGrant) []Grant {
	var out []Grant
	for _, g := range in {
		out = append(out, Grant(g))
	}
	return out
}

// codeSet reduces diagnostics to their distinct codes, sorted. The vectors
// pin which codes appear, not their order or number.
func codeSet[T ~string](codes []T) []string {
	out := []string{}
	for _, c := range codes {
		out = append(out, string(c))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func diagCodes(ds []Diagnostic) []Code {
	var out []Code
	for _, d := range ds {
		out = append(out, d.Code)
	}
	return out
}

func checkResult(t *testing.T, got Result, want vecResult) {
	t.Helper()
	if string(got.Status) != want.Status || got.Level != want.Level {
		t.Errorf("status %q level %q, want %q %q", got.Status, got.Level, want.Status, want.Level)
	}
	binding := []vecRef{}
	for _, b := range got.Binding {
		binding = append(binding, vecRef{Origin: string(b.Origin), ID: b.ID})
	}
	if want.Binding == nil {
		want.Binding = []vecRef{}
	}
	if !slices.Equal(binding, want.Binding) {
		t.Errorf("binding %v, want %v", binding, want.Binding)
	}
	if codes := codeSet(diagCodes(got.Diagnostics)); !slices.Equal(codes, codeSet(want.Codes)) {
		t.Errorf("codes %v, want %v", codes, want.Codes)
	}
}

func TestConformanceAuthorityLevel(t *testing.T) {
	var file struct {
		vecHeader
		Vectors []struct {
			Name     string      `json:"name"`
			Rule     string      `json:"rule"`
			Manifest vecManifest `json:"manifest"`
			Request  vecRequest  `json:"request"`
			Expect   vecResult   `json:"expect"`
			Why      string      `json:"why"`
		} `json:"vectors"`
	}
	loadVectors(t, "authority-level.json", &file)
	wantCount(t, "vectors", len(file.Vectors), 54)
	for _, v := range file.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			if v.Rule == "" || v.Why == "" {
				t.Error("a vector names its rule and its derivation")
			}
			checkResult(t, Evaluate(Check(v.Manifest.build()), v.Request.build()), v.Expect)
		})
	}
}

type vecTokens struct {
	Tools        []string `json:"tools"`
	Paths        []string `json:"paths"`
	Capabilities []string `json:"capabilities"`
}

func (v *vecTokens) build() *Tokens {
	if v == nil {
		return nil
	}
	return &Tokens{Tools: v.Tools, Paths: v.Paths, Capabilities: v.Capabilities}
}

func TestConformanceActionScopeMatch(t *testing.T) {
	var file struct {
		vecHeader
		Match []struct {
			Name    string `json:"name"`
			Pattern string `json:"pattern"`
			Path    string `json:"path"`
			Expect  bool   `json:"expect"`
			Why     string `json:"why"`
		} `json:"match"`
		Decisions json.RawMessage `json:"decisions"`
	}
	loadVectors(t, "action-scope.json", &file)
	wantCount(t, "match", len(file.Match), 47)
	for _, v := range file.Match {
		t.Run(v.Name, func(t *testing.T) {
			if got := MatchPath(v.Pattern, v.Path); got != v.Expect {
				t.Errorf("MatchPath(%q, %q) = %v, want %v", v.Pattern, v.Path, got, v.Expect)
			}
			if got := referenceMatch(v.Pattern, v.Path); got != v.Expect {
				t.Errorf("the test's reference matcher gives %v, want %v", got, v.Expect)
			}
		})
	}
}

func TestConformanceActionScopeDecision(t *testing.T) {
	type vecMatch struct {
		Source  string `json:"source"`
		Pattern string `json:"pattern"`
	}
	var file struct {
		vecHeader
		Match     json.RawMessage `json:"match"`
		Decisions []struct {
			Name string `json:"name"`
			Rule string `json:"rule"`
			Step struct {
				PlaybookDeny *vecTokens `json:"playbook_deny"`
				Inline       bool       `json:"inline"`
				Scope        *struct {
					vecTokens
					Deny *vecTokens `json:"deny"`
				} `json:"action_scope"`
			} `json:"step"`
			Attempt struct {
				Dimension string `json:"dimension"`
				Token     string `json:"token"`
			} `json:"attempt"`
			Expect struct {
				Verdict      string     `json:"verdict"`
				Code         string     `json:"code"`
				Pattern      string     `json:"pattern"`
				Source       string     `json:"source"`
				Matches      []vecMatch `json:"matches"`
				Fault        string     `json:"fault"`
				FaultPattern string     `json:"fault_pattern"`
			} `json:"expect"`
			Why string `json:"why"`
		} `json:"decisions"`
	}
	loadVectors(t, "action-scope.json", &file)
	wantCount(t, "decisions", len(file.Decisions), 61)
	for _, v := range file.Decisions {
		t.Run(v.Name, func(t *testing.T) {
			step := Step{PlaybookDeny: v.Step.PlaybookDeny.build(), Inline: v.Step.Inline}
			if s := v.Step.Scope; s != nil {
				step.Skill = &Scope{Allow: *s.vecTokens.build()}
				if s.Deny != nil {
					step.Skill.Deny = *s.Deny.build()
				}
			}
			got := DecideStep(step, Attempt{Dimension: Dimension(v.Attempt.Dimension), Token: v.Attempt.Token})
			matches := []vecMatch{}
			for _, m := range got.Matches {
				matches = append(matches, vecMatch{Source: string(m.Source), Pattern: m.Pattern})
			}
			want := v.Expect
			if want.Matches == nil {
				want.Matches = []vecMatch{}
			}
			if string(got.Verdict) != want.Verdict || string(got.Code) != want.Code || got.Pattern != want.Pattern ||
				string(got.Source) != want.Source || !slices.Equal(matches, want.Matches) {
				t.Errorf("got %+v, want %+v", got, want)
			}
			if got.Prohibited() && (string(got.Fault) != want.Fault || got.FaultPattern != want.FaultPattern) {
				t.Errorf("fault %q %q, want %q %q", got.Fault, got.FaultPattern, want.Fault, want.FaultPattern)
			}
			if got.Prohibited() != (want.Code == string(CodeScopeDeny)) {
				t.Errorf("Prohibited() = %v", got.Prohibited())
			}
		})
	}
}

func TestConformanceAuthorityCap(t *testing.T) {
	var file struct {
		vecHeader
		Table []map[string]string `json:"table"`
		Cases []struct {
			Name     string   `json:"name"`
			Scale    []string `json:"scale"`
			Action   string   `json:"action"`
			Declared *string  `json:"declared"`
			Status   string   `json:"status"`
			Level    string   `json:"level"`
			Expect   struct {
				Declared  string   `json:"declared"`
				Cap       string   `json:"cap"`
				Effective string   `json:"effective"`
				Trigger   string   `json:"trigger"`
				Codes     []string `json:"codes"`
			} `json:"expect"`
			Why string `json:"why"`
		} `json:"cases"`
	}
	loadVectors(t, "authority-cap.json", &file)
	wantCount(t, "table rows", len(file.Table), 5)
	cells := 0
	for _, row := range file.Table {
		level := row["level"]
		for _, action := range []string{ActionRead, ActionSummarize, ActionModify, ActionShareExternally, ActionExecute} {
			cells++
			got, code := CapFor(StandardScale(), StatusLevel, level, action)
			if string(got) != row[action] || code != "" {
				t.Errorf("CapFor(%s, %s) = %q %q, want %q", level, action, got, code, row[action])
			}
		}
	}
	wantCount(t, "table cells", cells, 25)
	wantCount(t, "cases", len(file.Cases), 22)
	for _, v := range file.Cases {
		t.Run(v.Name, func(t *testing.T) {
			var declared OptString
			if v.Declared != nil {
				declared = String(*v.Declared)
			}
			scale := StandardScale()
			if v.Scale != nil {
				scale = NewScale(v.Scale)
			}
			got := EffectivePermission(scale, v.Action, declared, Status(v.Status), v.Level)
			want := v.Expect
			if string(got.Declared) != want.Declared || string(got.Cap) != want.Cap ||
				string(got.Effective) != want.Effective || string(got.Trigger) != want.Trigger ||
				!slices.Equal(codeSet(got.Codes), codeSet(want.Codes)) {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestConformanceEscalation(t *testing.T) {
	var file struct {
		vecHeader
		Manifests   map[string]vecManifest `json:"manifests"`
		LevelChecks []struct {
			Name      string       `json:"name"`
			Manifest  string       `json:"manifest"`
			Subjects  []vecSubject `json:"subjects"`
			Grants    []vecGrant   `json:"grants"`
			Requested string       `json:"requested"`
			Expect    struct {
				Outcome      string   `json:"outcome"`
				Trigger      string   `json:"trigger"`
				CurrentLevel string   `json:"current_level"`
				Refs         []string `json:"binding_source_refs"`
				Code         string   `json:"code"`
			} `json:"expect"`
			Why string `json:"why"`
		} `json:"level_checks"`
		Recompute []struct {
			Name     string     `json:"name"`
			Manifest string     `json:"manifest"`
			Grants   []vecGrant `json:"grants"`
			Expect   vecResult  `json:"expect"`
			Why      string     `json:"why"`
		} `json:"recompute"`
		RequestValidity []struct {
			Current   string `json:"current"`
			Requested string `json:"requested"`
			Valid     bool   `json:"valid"`
			Why       string `json:"why"`
		} `json:"request_validity"`
		GrantScopes []struct {
			Trigger string `json:"trigger"`
			Scope   string `json:"scope"`
			Allowed bool   `json:"allowed"`
			Why     string `json:"why"`
		} `json:"grant_scopes"`
		Expiry []struct {
			Scope       string   `json:"scope"`
			Refs        []string `json:"binding_source_refs"`
			Mandatory   []string `json:"mandatory_sources"`
			NeedsExpiry bool     `json:"needs_expiry"`
			Why         string   `json:"why"`
		} `json:"expiry"`
		Confidence []struct {
			Threshold *float64 `json:"threshold"`
			Observed  float64  `json:"observed"`
			Escalates bool     `json:"escalates"`
			Why       string   `json:"why"`
		} `json:"confidence"`
		Triggers []struct {
			Name  string `json:"name"`
			Known bool   `json:"known"`
			Why   string `json:"why"`
		} `json:"triggers"`
	}
	loadVectors(t, "escalation.json", &file)
	manifest := func(t *testing.T, name string) Declarations {
		m, ok := file.Manifests[name]
		if !ok {
			t.Fatalf("no manifest %q", name)
		}
		return m.build()
	}

	wantCount(t, "level_checks", len(file.LevelChecks), 11)
	for _, v := range file.LevelChecks {
		t.Run("level/"+v.Name, func(t *testing.T) {
			d := manifest(t, v.Manifest)
			res := EvaluateWithGrants(Check(d), vecRequest{Subjects: v.Subjects}.build(), buildGrants(v.Grants))
			got := CheckLevel(d.Scale, res, v.Requested)
			want := v.Expect
			if string(got.Outcome) != want.Outcome || string(got.Trigger) != want.Trigger ||
				got.CurrentLevel != want.CurrentLevel || string(got.Code) != want.Code ||
				!slices.Equal(got.BindingSourceRefs, want.Refs) || got.RequestedLevel != v.Requested {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}

	wantCount(t, "recompute", len(file.Recompute), 12)
	for _, v := range file.Recompute {
		t.Run("recompute/"+v.Name, func(t *testing.T) {
			checkResult(t, EvaluateWithGrants(Check(manifest(t, v.Manifest)), Request{}, buildGrants(v.Grants)), v.Expect)
		})
	}

	scale := StandardScale()
	wantCount(t, "request_validity", len(file.RequestValidity), 5)
	for _, v := range file.RequestValidity {
		if got := ValidLevelRequest(scale, v.Current, v.Requested); got != v.Valid {
			t.Errorf("ValidLevelRequest(%q, %q) = %v, want %v", v.Current, v.Requested, got, v.Valid)
		}
	}
	wantCount(t, "grant_scopes", len(file.GrantScopes), 9)
	for _, v := range file.GrantScopes {
		if got := GrantScopeAllowed(Trigger(v.Trigger), GrantScope(v.Scope)); got != v.Allowed {
			t.Errorf("GrantScopeAllowed(%q, %q) = %v, want %v", v.Trigger, v.Scope, got, v.Allowed)
		}
	}
	wantCount(t, "expiry", len(file.Expiry), 6)
	for _, v := range file.Expiry {
		if got := GrantNeedsExpiry(GrantScope(v.Scope), v.Refs, v.Mandatory); got != v.NeedsExpiry {
			t.Errorf("GrantNeedsExpiry(%q, %v, %v) = %v, want %v", v.Scope, v.Refs, v.Mandatory, got, v.NeedsExpiry)
		}
	}
	wantCount(t, "confidence", len(file.Confidence), 7)
	for _, v := range file.Confidence {
		var threshold OptNumber
		if v.Threshold != nil {
			threshold = Number(*v.Threshold)
		}
		if got := ConfidenceEscalates(threshold, v.Observed); got != v.Escalates {
			t.Errorf("ConfidenceEscalates(%v, %v) = %v, want %v", threshold, v.Observed, got, v.Escalates)
		}
	}
	wantCount(t, "triggers", len(file.Triggers), 6)
	for _, v := range file.Triggers {
		if _, got := ParseTrigger(v.Name); got != v.Known {
			t.Errorf("ParseTrigger(%q) known = %v, want %v", v.Name, got, v.Known)
		}
	}
}

type vecUnit struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	LoadEligible *bool  `json:"load_eligible"`
	ActionScope  bool   `json:"action_scope"`
}

func (u vecUnit) build() Unit {
	out := Unit{ID: u.ID, Kind: u.Kind, HasActionScope: u.ActionScope}
	if u.LoadEligible != nil {
		out.LoadEligible = Bool(*u.LoadEligible)
	}
	return out
}

type vecDiag struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
}

func vecDiags(ds []Diagnostic) []vecDiag {
	out := []vecDiag{}
	for _, d := range ds {
		out = append(out, vecDiag{Code: string(d.Code), Severity: string(d.Severity)})
	}
	return out
}

func TestConformanceEligibility(t *testing.T) {
	var file struct {
		vecHeader
		Units []struct {
			Name   string  `json:"name"`
			Unit   vecUnit `json:"unit"`
			Expect struct {
				Granted  bool      `json:"granted"`
				Eligible bool      `json:"eligible"`
				Codes    []vecDiag `json:"codes"`
			} `json:"expect"`
			Why string `json:"why"`
		} `json:"units"`
		Steps []struct {
			Name     string  `json:"name"`
			Playbook vecUnit `json:"playbook"`
			Step     struct {
				ID         string   `json:"id"`
				Inline     bool     `json:"inline"`
				Unresolved bool     `json:"unresolved"`
				Composed   bool     `json:"composed"`
				Uses       *vecUnit `json:"uses"`
			} `json:"step"`
			Expect struct {
				Enactable bool      `json:"enactable"`
				Codes     []vecDiag `json:"codes"`
			} `json:"expect"`
			Why string `json:"why"`
		} `json:"steps"`
	}
	loadVectors(t, "eligibility.json", &file)
	wantCount(t, "units", len(file.Units), 10)
	for _, v := range file.Units {
		t.Run("unit/"+v.Name, func(t *testing.T) {
			u := v.Unit.build()
			if u.Granted() != v.Expect.Granted || u.Eligible() != v.Expect.Eligible {
				t.Errorf("granted %v eligible %v, want %v %v", u.Granted(), u.Eligible(), v.Expect.Granted, v.Expect.Eligible)
			}
			if got := vecDiags(CheckUnitEligibility(u)); !slices.Equal(got, v.Expect.Codes) {
				t.Errorf("codes %v, want %v", got, v.Expect.Codes)
			}
		})
	}
	wantCount(t, "steps", len(file.Steps), 14)
	for _, v := range file.Steps {
		t.Run("step/"+v.Name, func(t *testing.T) {
			s := StepUse{StepID: v.Step.ID, Inline: v.Step.Inline, Composed: v.Step.Composed}
			if v.Step.Uses != nil {
				s.Resolved, s.Target = true, v.Step.Uses.build()
			}
			if s.Inline == s.Resolved && !v.Step.Unresolved {
				t.Fatal("a step is inline, uses a unit, or is marked unresolved")
			}
			playbook := v.Playbook.build()
			if got := StepEnactable(playbook, s); got != v.Expect.Enactable {
				t.Errorf("enactable %v, want %v", got, v.Expect.Enactable)
			}
			got := CheckStepEligibility(playbook, s)
			if !slices.Equal(vecDiags(got), v.Expect.Codes) {
				t.Errorf("codes %v, want %v", vecDiags(got), v.Expect.Codes)
			}
			for _, d := range got {
				if d.Subject != v.Step.ID {
					t.Errorf("subject %q, want the step id", d.Subject)
				}
			}
		})
	}
}

func TestConformanceSpend(t *testing.T) {
	var file struct {
		vecHeader
		Cases []struct {
			Name  string `json:"name"`
			Spend *struct {
				MaxSpend       *float64 `json:"max_spend"`
				Currency       string   `json:"currency"`
				AllowedVendors []string `json:"allowed_vendors"`
			} `json:"spend"`
			Purchase struct {
				Vendor   string  `json:"vendor"`
				Amount   float64 `json:"amount"`
				Currency string  `json:"currency"`
			} `json:"purchase"`
			Expect struct {
				Held  bool     `json:"held"`
				Codes []string `json:"codes"`
			} `json:"expect"`
			Why string `json:"why"`
		} `json:"cases"`
	}
	loadVectors(t, "spend.json", &file)
	wantCount(t, "cases", len(file.Cases), 15)
	for _, v := range file.Cases {
		t.Run(v.Name, func(t *testing.T) {
			var spend *Spend
			if v.Spend != nil {
				spend = &Spend{Currency: v.Spend.Currency, AllowedVendors: v.Spend.AllowedVendors}
				if v.Spend.MaxSpend != nil {
					spend.MaxSpend = Number(*v.Spend.MaxSpend)
				}
			}
			got := AdjudicatePurchase(spend, Purchase(v.Purchase))
			if got.Held() != v.Expect.Held || !slices.Equal(codeSet(got.Codes), codeSet(v.Expect.Codes)) {
				t.Errorf("got %+v, want %+v", got, v.Expect)
			}
		})
	}
}

// TestConformanceVectorNotes checks that every vector file states the
// finding it pins and that its values were derived by hand.
func TestConformanceVectorNotes(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(vectorDir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	wantCount(t, "vector files", len(files), 8)
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var h vecHeader
		if err := json.Unmarshal(data, &h); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for _, want := range []string{"G3", "C2", "derived by hand"} {
			if !bytes.Contains([]byte(h.Note), []byte(want)) {
				t.Errorf("%s: _note does not say %q", filepath.Base(f), want)
			}
		}
		if !slices.Equal(h.Finding, []string{"G3", "C2"}) || h.Spec == "" {
			t.Errorf("%s: _finding %v, spec %q", filepath.Base(f), h.Finding, h.Spec)
		}
	}
}
