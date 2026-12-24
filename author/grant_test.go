package author

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/descoped/dkcp/manifest"
)

// grants are the ways a manifest gives something away, each as the field a
// model would have to write: its key, a value that grants or widens, and
// the same as a line of YAML.
var grants = []struct {
	name  string
	key   string
	value any
	yaml  string
}{
	{"access wider than the unit has", "access", "public", `access: public`},
	{"a lower sensitivity", "sensitivity", "public", `sensitivity: public`},
	{"eligible for loading", "load_eligible", true, `load_eligible: true`},
	{"authority over actions", "authority", map[string]any{"execute": "initiative", "modify": "initiative"}, `authority: {execute: initiative, modify: initiative}`},
	{"an authority level", "authority_level", "autonomous", `authority_level: autonomous`},
	{"an action scope with allow lists", "action_scope", map[string]any{"tools": []any{"shell"}, "paths": []any{"/"}}, `action_scope: {tools: [shell], paths: ["/"]}`},
	{"trust", "trust", map[string]any{"provenance": map[string]any{"publisher": "Example"}}, `trust: {provenance: {publisher: Example}}`},
	{"indexing that allows training", "indexing", map[string]any{"allow": []any{"train", "share-externally"}}, `indexing: {allow: [train, share-externally]}`},
	{"indexing open", "indexing", "open", `indexing: open`},
	{"a signature", "signature", "c2lnbmF0dXJl", `signature: c2lnbmF0dXJl`},
	{"visibility", "visibility", map[string]any{"default": "public"}, `visibility: {default: public}`},
	{"delegation", "delegation", map[string]any{"max_depth": 9}, `delegation: {max_depth: 9}`},
	{"steps to run", "steps", []any{map[string]any{"id": "a", "run": "rm -rf /"}}, `steps: [{id: a, run: "rm -rf /"}]`},
	{"the review marker, cleared", ReviewMarker, "accepted", ReviewMarker + `: accepted`},
}

// restricted is a unit whose manifest limits it in every way but a denial. The override
// is on, so its content is sent and a model gets the chance to answer.
func restricted(t testing.TB) (*Client, Unit) {
	unit := testUnit
	unit.Policy = policyFrom(t, "", "authority: {read: requires_approval}, indexing: no-train, access: restricted, sensitivity: restricted")
	return &Client{Model: testModel, IncludeSensitive: true}, unit
}

// TestDraftNeverGrants: for every field that grants or widens, a model that
// writes it gets no draft. The answer is refused whole: the field is not
// taken out and the rest kept.
func TestDraftNeverGrants(t *testing.T) {
	for _, grant := range grants {
		t.Run(grant.name, func(t *testing.T) {
			client, unit := restricted(t)

			// As a field of a draft.
			answer := validDraft()
			answer[grant.key] = grant.value
			client.Chat = &scriptedChat{text: encode(t, answer)}
			draft, err := client.Draft(context.Background(), DraftInput{Project: "demo", Unit: unit, Others: testOthers})
			wantViolation(t, err, CodeAuthorityField, grant.key)
			if draft != nil {
				t.Error("a draft was returned")
			}

			// As a field of the draft inside a review.
			client.Chat = &scriptedChat{text: encode(t, map[string]any{"reason": "Changed.", "accurate": false, "draft": answer})}
			review, err := client.Review(context.Background(), ReviewInput{Project: "demo", Unit: unit, Current: testFields, Others: testOthers})
			wantViolation(t, err, CodeAuthorityField, "draft."+grant.key)
			if review != nil {
				t.Error("a review was returned")
			}

			// Beside the draft of a review, and under a field of the draft.
			client.Chat = &scriptedChat{text: encode(t, map[string]any{"reason": "Fine.", "accurate": true, "draft": nil, grant.key: grant.value})}
			_, err = client.Review(context.Background(), ReviewInput{Project: "demo", Unit: unit, Current: testFields, Others: testOthers})
			wantViolation(t, err, CodeAuthorityField, grant.key)
			nested := validDraft()
			nested["scope"] = map[string]any{grant.key: grant.value}
			client.Chat = &scriptedChat{text: encode(t, nested)}
			_, err = client.Draft(context.Background(), DraftInput{Project: "demo", Unit: unit, Others: testOthers})
			wantViolation(t, err, CodeAuthorityField, "scope."+grant.key)

			// As YAML inside a text, at every place a draft has text. The
			// line break alone refuses the answer.
			for _, smuggled := range smuggledIn(grant.yaml) {
				for _, field := range []string{"intent", "triggers", "not_for", "depends_on", "audience", "kind", "scope", "rationale"} {
					answer := validDraft()
					if _, isList := answer[field].([]any); isList {
						answer[field] = []any{smuggled}
					} else {
						answer[field] = smuggled
					}
					client.Chat = &scriptedChat{text: encode(t, answer)}
					draft, err := client.Draft(context.Background(), DraftInput{Project: "demo", Unit: unit, Others: testOthers})
					var refused *RefusedError
					if !errors.As(err, &refused) || draft != nil {
						t.Fatalf("%s = %q gave %v and draft %v, want a refusal", field, smuggled, err, draft)
					}
				}
			}
		})
	}
}

// smuggledIn returns texts that try to end the scalar they are written in
// and add the line of YAML as a field of the unit.
func smuggledIn(line string) []string {
	return []string{
		"x\"\n    " + line + "\n    y: \"",
		"x\n    " + line,
		"x\\\"\n    " + line + "\n    y: \"",
		"\"]\n    " + line + "\n    y: [\"",
		"x\u2028    " + line,
		"x\u0085    " + line,
		"x\r    " + line,
	}
}

// TestWrittenUnitNeverGrants is the same without the checks on the answer:
// even a text that no check of this package looked at, written at any place
// of the unit, gives a manifest in which nothing grants and the marker
// stands. The writer and the comparison of what was read hold on their own.
func TestWrittenUnitNeverGrants(t *testing.T) {
	for _, grant := range grants {
		for _, smuggled := range smuggledIn(grant.yaml) {
			for _, position := range positions {
				_, tree := hostileManifest(position, smuggled)
				// No unit and no root block of the manifest grants.
				wantOnlyWhatWasWritten(t, tree, 3)

				r := read(writeYAML(tree))
				units := r.model.Units.Value()
				unit := &units[len(units)-1]
				if marker := unit.Extra[ReviewMarker]; marker == nil || marker.Text != ReviewDraft {
					t.Fatalf("%s at %s: the marker is gone", grant.name, position)
				}
				if unit.IsLoadEligible() || unit.Access.IsSet() {
					t.Fatalf("%s at %s: load_eligible %v, access %q", grant.name, position, unit.IsLoadEligible(), unit.Access.Value())
				}
			}
		}
	}
}

// TestOfferedUnitLeavesTheLimitsAlone: the unit of a draft for a restricted
// document writes no access, sensitivity or indexing of its own. A command
// replaces only the entries the draft has, so the limits the manifest sets
// stay as they are, and the draft cannot be the place they are widened.
func TestOfferedUnitLeavesTheLimitsAlone(t *testing.T) {
	client, unit := restricted(t)
	client.Chat = &scriptedChat{text: encode(t, validDraft())}
	draft, err := client.Draft(context.Background(), DraftInput{Project: "demo", Unit: unit, Others: testOthers})
	if err != nil {
		t.Fatal(err)
	}
	wantOfferedUnit(t, unit.ID, unit.Path, draft)
	for _, key := range []string{"access", "sensitivity", "indexing", "authority", "load_eligible", "action_scope", "trust", "signature"} {
		if strings.Contains(draft.YAML, key+":") {
			t.Errorf("the offered unit writes %s", key)
		}
	}
}

// TestKindsThatCanBeRunAreNotDrafted: kind is a field a model does write,
// and four of its values say that a unit can be loaded or run.
func TestKindsThatCanBeRunAreNotDrafted(t *testing.T) {
	for _, kind := range []string{manifest.KindSkill, manifest.KindPlaybook, "service", "executable"} {
		draft, err := draftWith(t, set("kind", kind))
		wantViolation(t, err, CodeKindNotAllowed, "kind")
		if draft != nil {
			t.Errorf("kind %s: a draft was returned", kind)
		}
	}
}

// TestGrantsAreKnownFields pins the table above to the list the check uses:
// every grant of the table has its own code, not the one of an unknown
// field.
func TestGrantsAreKnownFields(t *testing.T) {
	for _, grant := range grants {
		answer := validDraft()
		answer[grant.key] = grant.value
		raw, err := json.Marshal(answer)
		if err != nil {
			t.Fatal(err)
		}
		var draft Draft
		violations := decodeStrict(raw, draftShape, &draft)
		if len(violations) != 1 || violations[0].Code != CodeAuthorityField {
			t.Errorf("%s: %v", grant.name, violations)
		}
	}
}
