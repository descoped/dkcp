package authority

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/descoped/dkcp/governance"
)

// TestConformanceUnreadable runs the vectors on what a field says that is
// written and cannot be read. JSON is YAML, so each manifest goes through the
// reader as it stands in the file.
func TestConformanceUnreadable(t *testing.T) {
	data, err := os.ReadFile("../conformance/proposed/vectors/governance/unreadable.json")
	if err != nil {
		t.Fatal(err)
	}
	type source struct{ Origin, ID string }
	var file struct {
		Vectors []struct {
			Name, Rule, Why string
			Manifest        map[string]any
			Request         struct{ Subjects []governance.Subject }
			Expect          struct {
				Status, Level string
				Binding       []source
				Codes         []governance.Code
			}
		}
		Decisions []struct {
			Name, Rule, Why string
			Step            struct {
				ActionScope   json.RawMessage `json:"action_scope"`
				PlaybookScope json.RawMessage `json:"playbook_scope"`
				Inline        bool
			}
			Attempt governance.Attempt
			Expect  struct {
				Verdict string
				Code    governance.Code
			}
		}
		Permissions []struct {
			Name, Rule, Why string
			Authority       json.RawMessage
			UnitAuthority   json.RawMessage `json:"unit_authority"`
			Action          string
			Expect          struct {
				Declared governance.Permission
				Codes    []governance.Code
			}
		}
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if a, b, c := len(file.Vectors), len(file.Decisions), len(file.Permissions); a != 19 || b != 11 || c != 5 {
		t.Errorf("%d, %d and %d cases, want 19, 11 and 5", a, b, c)
	}
	yaml := func(t *testing.T, m map[string]any) string {
		m["kcp_version"], m["project"], m["version"] = "0.34", "p", "1.0.0"
		out, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	derived := func(t *testing.T, rule, why string) {
		if rule == "" || why == "" {
			t.Error("a vector names its rule and its derivation")
		}
	}

	for _, v := range file.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			derived(t, v.Rule, v.Why)
			got := governance.Evaluate(Read(parse(t, yaml(t, v.Manifest))).Checked(), governance.Request{Subjects: v.Request.Subjects})
			var binding []source
			for _, b := range got.Binding {
				binding = append(binding, source{string(b.Origin), b.ID})
			}
			codes := codesOf(got)
			slices.Sort(codes)
			if string(got.Status) != v.Expect.Status || got.Level != v.Expect.Level ||
				!slices.Equal(binding, v.Expect.Binding) || !slices.Equal(slices.Compact(codes), v.Expect.Codes) {
				t.Errorf("got %s %q, binding %v, codes %v; want %+v", got.Status, got.Level, binding, codes, v.Expect)
			}
		})
	}
	for _, v := range file.Decisions {
		t.Run(v.Name, func(t *testing.T) {
			derived(t, v.Rule, v.Why)
			skill := map[string]any{"id": "s", "path": "s.md", "kind": "skill"}
			if v.Step.ActionScope != nil {
				skill["action_scope"] = v.Step.ActionScope
			}
			playbook := map[string]any{"id": "p", "path": "p.md", "kind": "playbook"}
			if v.Step.PlaybookScope != nil {
				playbook["action_scope"] = v.Step.PlaybookScope
			}
			m := parse(t, yaml(t, map[string]any{"units": []any{skill, playbook}}))
			units := m.Units.Value()
			step := governance.Step{Inline: v.Step.Inline}
			if !step.Inline {
				step.Skill = Scope(&units[0])
			}
			if s := Scope(&units[1]); s != nil {
				step.PlaybookDeny = &s.Deny
			}
			if got := governance.DecideStep(step, v.Attempt); string(got.Verdict) != v.Expect.Verdict || got.Code != v.Expect.Code {
				t.Errorf("got %s %s, want %+v", got.Verdict, got.Code, v.Expect)
			}
		})
	}
	for _, v := range file.Permissions {
		t.Run(v.Name, func(t *testing.T) {
			derived(t, v.Rule, v.Why)
			unit, root := map[string]any{"id": "u", "path": "u.md"}, map[string]any{}
			if v.UnitAuthority != nil {
				unit["authority"] = v.UnitAuthority
			}
			if v.Authority != nil {
				root["authority"] = v.Authority
			}
			root["units"] = []any{unit}
			m := parse(t, yaml(t, root))
			got := governance.EffectivePermission(governance.Scale{}, v.Action, Permission(m, &m.Units.Value()[0], v.Action), governance.StatusUnconstrained, "")
			if got.Declared != v.Expect.Declared || !slices.Equal(got.Codes, v.Expect.Codes) {
				t.Errorf("got %s %v, want %+v", got.Declared, got.Codes, v.Expect)
			}
		})
	}
}
