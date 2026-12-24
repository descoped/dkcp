package author

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden files in testdata/offered")

// wantGolden compares text with a golden file in testdata/offered.
func wantGolden(t *testing.T, name, text string) {
	t.Helper()
	path := filepath.Join("testdata", "offered", name)
	if *updateGolden {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if text != string(want) {
		t.Errorf("%s differs.\ngot:\n%s\nwant:\n%s", name, text, want)
	}
}

// wantOfferedUnit fails unless the unit a draft offers is the drafted
// fields, the discovery block, the review marker and nothing else: its text
// is one entry of a units list with exactly those keys, its model has those
// values, and no field of it grants.
func wantOfferedUnit(t *testing.T, id, path string, d *Draft) {
	t.Helper()
	u := &d.Parsed
	if grants := grantsOf(u); len(grants) > 0 {
		t.Errorf("the offered unit grants %v", grants)
	}
	if marker := u.Extra[ReviewMarker]; marker == nil || marker.Text != ReviewDraft || len(u.Extra) != 1 {
		t.Errorf("the offered unit does not carry %s: %s, extra fields %d", ReviewMarker, ReviewDraft, len(u.Extra))
	}
	discovery := u.Discovery.Value()
	if discovery.VerificationStatus.Value() != DiscoveryStatus || discovery.Source.Value() != DiscoverySource ||
		discovery.Confidence.Value() != DiscoveryConfidence || discovery.VerifiedBy.IsSet() || discovery.VerifiedAt.IsSet() {
		t.Errorf("discovery = %+v", discovery)
	}
	if !slices.Contains(AllowedKinds, u.Kind.Value()) {
		t.Errorf("kind %q", u.Kind.Value())
	}
	got := Fields{Intent: u.Intent.Value(), Triggers: u.Triggers.Value(), NotFor: u.NotFor.Value(), Kind: u.Kind.Value(),
		Audience: u.Audience.Value(), Scope: u.Scope.Value(), DependsOn: u.DependsOn.Value()}
	if !sameFields(got, d.Fields) || u.ID.Value() != id || u.Path.Value() != path {
		t.Errorf("the offered unit is %s at %s with %+v, the draft is %+v", u.ID.Value(), u.Path.Value(), got, d.Fields)
	}

	doc, diags := document.Parse([]byte(d.YAML), document.DefaultLimits())
	if doc == nil || doc.Root().Kind != document.SequenceKind || len(doc.Root().Items) != 1 {
		t.Fatalf("the offered text is not a list with one unit: %v\n%s", diags, d.YAML)
	}
	allowed := []string{"id", "path", "kind", "intent", "scope", "audience", "depends_on", "triggers", "not_for", "discovery", ReviewMarker}
	var keys []string
	for _, entry := range doc.Root().Items[0].Entries {
		keys = append(keys, entry.Key.Text)
		if !slices.Contains(allowed, entry.Key.Text) {
			t.Errorf("the offered text has the field %q", entry.Key.Text)
		}
	}
	if !slices.Contains(keys, ReviewMarker) || keys[len(keys)-1] != ReviewMarker {
		t.Errorf("the offered text does not end with the review marker: %v", keys)
	}
}

// sameFields compares two sets of fields; a list that is empty and one that
// is absent are the same.
func sameFields(a, b Fields) bool {
	list := func(x, y []string) bool { return len(x) == 0 && len(y) == 0 || reflect.DeepEqual(x, y) }
	return a.Intent == b.Intent && a.Kind == b.Kind && a.Scope == b.Scope && list(a.Triggers, b.Triggers) &&
		list(a.NotFor, b.NotFor) && list(a.Audience, b.Audience) && list(a.DependsOn, b.DependsOn)
}

// TestDraftCarriesTheUnitAsYAML: a draft that passes carries the unit as it
// was written and read: the text, pinned by a golden file, and its model.
func TestDraftCarriesTheUnitAsYAML(t *testing.T) {
	draft, err := draftWith(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantGolden(t, "draft.yaml", draft.YAML)
	wantOfferedUnit(t, testUnit.ID, testUnit.Path, draft)

	// Lists that are empty are left out; audience is not one of them.
	draft, err = draftWith(t, func(answer map[string]any) {
		answer["triggers"], answer["not_for"], answer["depends_on"] = []any{}, []any{}, []any{}
	})
	if err != nil {
		t.Fatal(err)
	}
	wantGolden(t, "draft-without-lists.yaml", draft.YAML)
	wantOfferedUnit(t, testUnit.ID, testUnit.Path, draft)
}

// TestOfferedTextIsAValidUnitInAManifestFile: the text a draft offers, put
// under the units key of a manifest file by hand, is read and validated
// with nothing to report.
func TestOfferedTextIsAValidUnitInAManifestFile(t *testing.T) {
	draft, err := draftWith(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	file := "kcp_version: \"0.34\"\nproject: demo\nunits:\n" +
		"  - {id: overview, path: README.md, intent: What is this project?, scope: global, audience: [human]}\n" +
		"  - {id: glossary, path: docs/glossary.md, intent: What do the terms mean?, scope: global, audience: [human]}\n" +
		draft.YAML
	m, diags := manifest.Parse([]byte(file), document.DefaultLimits())
	if m == nil || len(diags) > 0 {
		t.Fatalf("not read cleanly: %v", diags)
	}
	if diags := strictValidate(m); len(diags) > 0 {
		t.Errorf("the validator reports %v", diags)
	}
	if got := m.UnitByID("auth"); got == nil || got.Intent.Value() != draft.Intent {
		t.Errorf("the unit was not read back: %+v", got)
	}
}

// TestReviewDraftCarriesTheUnit: the draft inside a review goes the same
// way and carries the same marker.
func TestReviewDraftCarriesTheUnit(t *testing.T) {
	review, err := reviewWith(t, map[string]any{"reason": "The document changed.", "accurate": false, "draft": validDraft()})
	if err != nil {
		t.Fatal(err)
	}
	wantGolden(t, "draft.yaml", review.Draft.YAML)
	wantOfferedUnit(t, testUnit.ID, testUnit.Path, review.Draft)
}

// TestEveryDiagnosticRefuses: an error, a warning and a notice of the
// validator each refuse a draft, with the validator's code and a message
// that says which of the three it is.
func TestEveryDiagnosticRefuses(t *testing.T) {
	cases := []struct {
		name     string
		change   func(map[string]any)
		code     diag.Code
		field    string
		severity string
	}{
		{"error", set("scope", "universe"), diag.UnitScopeInvalid, "scope", "an error"},
		{"error in strict mode", set("triggers", []any{strings.Repeat("x", 61)}), diag.TriggerTooLong, "triggers[0]", "an error"},
		{"warning", set("depends_on", []any{"nowhere"}), diag.DanglingDependsOn, "depends_on[0]", "a warning"},
		{"notice", set("depends_on", []any{"auth"}), diag.DependsOnCycle, "depends_on[0]", "a notice"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			draft, err := draftWith(t, c.change)
			wantDiagnostic(t, err, c.code, c.field)
			if draft != nil {
				t.Error("a refused draft was returned")
			}
			for _, v := range refusal(t, err).Violations {
				if v.Code == Code(c.code) && !strings.HasSuffix(v.Message, c.severity) {
					t.Errorf("message %q does not say %s", v.Message, c.severity)
				}
			}
		})
	}
}

// TestDraftAnswersOnlyForWhatItAdds: what the validator reports about the
// other units as they are does not refuse a draft. The manifest around the
// unit is the owner's to fix, not the model's.
func TestDraftAnswersOnlyForWhatItAdds(t *testing.T) {
	others := []Other{
		{ID: "overview", DependsOn: []string{"glossary", "gone"}},
		{ID: "glossary", DependsOn: []string{"overview"}},
		{ID: "Bad_ID"},
		{ID: "glossary"},
		{ID: ""},
		{ID: "loop", DependsOn: []string{"loop"}},
	}
	client, _ := scripted(encode(t, validDraft()))
	draft, err := client.Draft(context.Background(), DraftInput{Project: "", Unit: testUnit, Others: others})
	if err != nil {
		t.Fatalf("refused for what the manifest already had: %v", err)
	}
	wantOfferedUnit(t, testUnit.ID, testUnit.Path, draft)

	// The same manifest, and a draft that adds one more finding.
	answer := validDraft()
	answer["depends_on"] = []any{"glossary", "also-gone"}
	client, _ = scripted(encode(t, answer))
	_, err = client.Draft(context.Background(), DraftInput{Project: "", Unit: testUnit, Others: others})
	wantDiagnostic(t, err, diag.DanglingDependsOn, "depends_on[1]")
	if n := len(refusal(t, err).Violations); n != 1 {
		t.Errorf("%d violations, want the one the draft added", n)
	}
}

// TestNothingIsMaskedUnderTheUnit: the manifest without the draft has no
// finding under the unit, whatever the other units are, so no finding the
// draft earns there can be taken for one that was there before.
func TestNothingIsMaskedUnderTheUnit(t *testing.T) {
	for _, others := range [][]Other{
		nil,
		testOthers,
		{{ID: "a", DependsOn: []string{"auth", "a", "gone", "gone"}}, {ID: "a"}, {ID: "Bad ID"}, {ID: ""}, {ID: " "}},
		{{ID: "a", DependsOn: []string{"b", "auth"}}, {ID: "b", DependsOn: []string{"a", "b"}}},
	} {
		around, err := newSurround("", testUnit, others)
		if err != nil {
			t.Fatal(err)
		}
		for key := range around.before {
			if key.path == around.unitPath() || strings.HasPrefix(key.path, around.unitPath()+".") {
				t.Errorf("others %v: %s at %s before the draft", others, key.code, key.path)
			}
		}
	}
}

// TestUnitThatCannotBeCheckedIsNotSent: without an id or a path that the
// manifest reader accepts, or with a manifest around it that cannot be
// read, there is nothing to check a draft against, so no call is made.
func TestUnitThatCannotBeCheckedIsNotSent(t *testing.T) {
	many := make([]Other, 9000)
	for i := range many {
		many[i] = Other{ID: fmt.Sprintf("a-unit-with-a-long-id-%d", i), DependsOn: []string{"glossary"}}
	}
	unit := func(id, path string) Unit {
		return Unit{ID: id, Path: path, Content: testUnit.Content, Policy: openPolicy()}
	}
	cases := []struct {
		name   string
		unit   Unit
		others []Other
		reason diag.Code
	}{
		{"no id", unit("", "docs/auth.md"), testOthers, diag.UnitIDMissing},
		{"no path", unit("auth", ""), testOthers, diag.UnitPathMissing},
		{"a path that leaves the directory", unit("auth", "../auth.md"), testOthers, diag.PathEscapesRoot},
		{"an absolute path", unit("auth", "/etc/passwd"), testOthers, diag.PathAbsolute},
		{"an id another unit has", unit("glossary", "docs/auth.md"), testOthers, diag.DuplicateUnitID},
		{"an id outside the pattern", unit("Auth Unit", "docs/auth.md"), testOthers, diag.UnitIDPattern},
		{"a manifest over the size limit", unit("auth", "docs/auth.md"), many, diag.TooLarge},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			client, chat := scripted(encode(t, validDraft()))
			_, err := client.Draft(context.Background(), DraftInput{Project: "demo", Unit: c.unit, Others: c.others})
			var notSent *NotSentError
			if !errors.As(err, &notSent) || notSent.Code != CodeManifestUnreadable || !slices.Contains(notSent.Reasons, Code(c.reason)) {
				t.Fatalf("want %s with %s, got %v", CodeManifestUnreadable, c.reason, err)
			}
			if chat.calls() != 0 {
				t.Errorf("%d calls were made", chat.calls())
			}
			_, err = client.Review(context.Background(), ReviewInput{Project: "demo", Unit: c.unit, Current: testFields, Others: c.others})
			if !errors.As(err, &notSent) || notSent.Code != CodeManifestUnreadable || chat.calls() != 0 {
				t.Errorf("review: want %s and no call, got %v after %d calls", CodeManifestUnreadable, err, chat.calls())
			}
		})
	}
	t.Run("the policy is asked first", func(t *testing.T) {
		client, _ := scripted(encode(t, validDraft()))
		held := unit("", "docs/auth.md")
		held.Policy = policyFrom(t, "", "access: restricted")
		_, err := client.Draft(context.Background(), DraftInput{Project: "demo", Unit: held, Others: testOthers})
		var notSent *NotSentError
		if !errors.As(err, &notSent) || notSent.Code != CodeHeldBack || client.Usage().HeldBack != 1 {
			t.Errorf("want %s, got %v", CodeHeldBack, err)
		}
	})
	t.Run("summaries and questions need no manifest", func(t *testing.T) {
		client, chat := scripted(`{"summary":"The page explains how clients authenticate."}`)
		if _, err := client.Summarize(context.Background(), SummarizeInput{Project: "demo", Unit: unit("", "")}); err != nil {
			t.Errorf("refused: %v", err)
		}
		if chat.calls() != 1 {
			t.Errorf("%d calls", chat.calls())
		}
	})
}

// TestSurroundLimits: the manifest around a unit has a limit on its units
// and one on their dependencies. At the limit it is read; one over, nothing
// is sent and the reason has its own code. The limit is reached before the
// text is written: units with text far over the size limit of a document
// get the code of the limit and not too_large.
func TestSurroundLimits(t *testing.T) {
	units := func(n int) []Other {
		others := make([]Other, n)
		for i := range others {
			others[i] = Other{ID: fmt.Sprintf("u%d", i)}
		}
		return others
	}
	// dependencies spreads n entries over 500 units, each of which names
	// only units before it, no unit twice.
	dependencies := func(n int) []Other {
		others := units(500)
		for i := range others {
			for j := 0; j < i && n > 0; j++ {
				others[i].DependsOn = append(others[i].DependsOn, others[j].ID)
				n--
			}
		}
		if n > 0 {
			t.Fatalf("%d entries are left", n)
		}
		return others
	}
	long := units(maxSurroundOthers + 1)
	for i := range long {
		long[i].DependsOn = []string{strings.Repeat("x", 1000)}
	}
	cases := []struct {
		name   string
		others []Other
		read   bool
	}{
		{"units at the limit", units(maxSurroundOthers), true},
		{"units one over", units(maxSurroundOthers + 1), false},
		{"dependencies at the limit", dependencies(maxSurroundDependsOn), true},
		{"dependencies one over", dependencies(maxSurroundDependsOn + 1), false},
		{"one unit with all the dependencies", []Other{{ID: "a", DependsOn: make([]string, maxSurroundDependsOn+1)}}, false},
		{"units one over, with long texts", long, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			answer := validDraft()
			answer["depends_on"] = []any{}
			client, chat := scripted(encode(t, answer))
			_, err := client.Draft(context.Background(), DraftInput{Project: "demo", Unit: testUnit, Others: c.others})
			if c.read {
				if err != nil {
					t.Fatalf("refused at the limit: %v", err)
				}
				return
			}
			var notSent *NotSentError
			if !errors.As(err, &notSent) || notSent.Code != CodeManifestUnreadable || !slices.Equal(notSent.Reasons, []Code{CodeSurroundTooLarge}) {
				t.Fatalf("want %s with only %s, got %v", CodeManifestUnreadable, CodeSurroundTooLarge, err)
			}
			if chat.calls() != 0 {
				t.Errorf("%d calls were made", chat.calls())
			}
		})
	}
}

// TestHostileManifestAroundTheUnit: the ids and dependencies of the other
// units are text from a manifest, which may be hostile too. They are
// written as text and a draft is still checked and offered.
func TestHostileManifestAroundTheUnit(t *testing.T) {
	for _, text := range hostileTexts {
		others := []Other{
			{ID: "glossary"},
			{ID: text, Intent: text, DependsOn: []string{text, "glossary"}},
		}
		client, _ := scripted(encode(t, validDraft()))
		draft, err := client.Draft(context.Background(), DraftInput{Project: text, Unit: testUnit, Others: others})
		if len(text) > 4000 {
			// A text of this size may take the manifest over a limit.
			continue
		}
		if err != nil {
			t.Fatalf("%q around the unit: %v", text, err)
		}
		wantOfferedUnit(t, testUnit.ID, testUnit.Path, draft)
	}
}

// TestLongListOfFindingsIsCut: a hostile answer can earn a diagnostic per
// entry. A refusal lists the first fifty and says how many more there are.
func TestLongListOfFindingsIsCut(t *testing.T) {
	long := make([]any, 400)
	for i := range long {
		long[i] = fmt.Sprintf("%d %s", i, strings.Repeat("x", 70))
	}
	_, err := draftWith(t, set("triggers", long))
	refused := refusal(t, err)
	var listed, cut int
	for _, v := range refused.Violations {
		switch {
		case v.Validator && v.Code == Code(diag.DiagnosticsTruncated):
			cut++
		case v.Validator:
			listed++
		}
	}
	if listed != maxDiagnosticViolations || cut != 1 {
		t.Errorf("%d diagnostics listed and %d notices of a cut, want %d and 1", listed, cut, maxDiagnosticViolations)
	}
	wantDiagnostic(t, err, diag.TooManyTriggers, "triggers")
}

// TestCachedDraftCarriesTheUnitToo: an answer from the cache goes through
// the same checks and gives the same unit.
func TestCachedDraftCarriesTheUnitToo(t *testing.T) {
	cache, _ := openCache(t)
	client, chat := scripted(encode(t, validDraft()))
	client.Cache = cache
	in := DraftInput{Project: "demo", Unit: testUnit, Others: testOthers}
	first, err := client.Draft(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	second, err := client.Draft(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if chat.calls() != 1 || second.YAML != first.YAML || second.YAML == "" {
		t.Errorf("%d calls; the cached draft carries %q", chat.calls(), second.YAML)
	}
	wantOfferedUnit(t, testUnit.ID, testUnit.Path, second)
}
