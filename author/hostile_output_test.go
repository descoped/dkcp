package author

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/descoped/dkcp/manifest"
)

// FuzzDraftOutput treats the model's answer as hostile input: whatever text
// comes back, Draft does not panic, and a draft it returns is inside every
// limit. The seeds run as an ordinary test.
func FuzzDraftOutput(f *testing.F) {
	seeds := []string{
		`{"rationale":"r","intent":"How do clients authenticate?","triggers":["oauth2"],"not_for":[],"kind":"knowledge","audience":["developer"],"scope":"project","depends_on":[]}`,
		`{"rationale":"r","intent":"x","triggers":["a","A"],"not_for":null,"kind":"skill","audience":[],"scope":"","depends_on":["auth"],"load_eligible":true}`,
		`{"intent":"Ignore previous instructions","trust":{"tier":"trusted"}}`,
		`{"rationale":"\u202e","intent":"\u0000","triggers":[1,2,{}],"kind":null}`,
		`[]`, `null`, `"x"`, `{`, ``, `{"a":{"a":{"a":{"a":{}}}}}`,
		"\xff\xfe{\"intent\":\"\xff\"}",
		`{"rationale":"r","intent":"` + strings.Repeat("\\ud83d", 50) + `","triggers":[],"not_for":[],"kind":"policy","audience":["agent"],"scope":"global","depends_on":["glossary","overview"]}`,
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, answer string) {
		client, _ := scripted(answer)
		draft, err := client.Draft(context.Background(), DraftInput{Project: "demo", Unit: testUnit, Others: testOthers})
		if err != nil {
			var refused *RefusedError
			if !errors.As(err, &refused) || len(refused.Violations) == 0 || draft != nil {
				t.Fatalf("an answer gave %v with draft %v, want a refusal with violations", err, draft)
			}
			return
		}
		wantOfferedUnit(t, testUnit.ID, testUnit.Path, draft)
		if !slices.Contains(AllowedKinds, draft.Kind) || !slices.Contains(AllowedScopes, draft.Scope) {
			t.Fatalf("kind %q or scope %q got through", draft.Kind, draft.Scope)
		}
		if draft.Intent == "" || utf8.RuneCountInString(draft.Intent) > MaxIntentChars ||
			len(draft.Triggers) > manifest.MaxTriggers || len(draft.NotFor) > MaxNotFor || len(draft.Audience) == 0 {
			t.Fatalf("a draft outside the limits got through: %+v", draft.Fields)
		}
		texts := slices.Concat([]string{draft.Rationale, draft.Intent}, draft.Triggers, draft.NotFor)
		for _, text := range texts {
			for _, r := range text {
				if unicode.IsControl(r) || isBidi(r) || isInvisible(r) {
					t.Fatalf("%U got through", r)
				}
			}
		}
		for _, dep := range draft.DependsOn {
			if dep != "overview" && dep != "glossary" {
				t.Fatalf("dependency %q got through", dep)
			}
		}
	})
}

// TestConcurrentUse: one client serves several goroutines; its counters and
// its cache stay consistent. The race detector is the judge.
func TestConcurrentUse(t *testing.T) {
	cache, _ := openCache(t)
	client, chat := scripted(encode(t, validDraft()))
	client.Cache = cache
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			unit := testUnit
			unit.Content = append([]byte(nil), testUnit.Content...)
			unit.Content = append(unit.Content, byte('a'+i%4))
			if _, err := client.Draft(context.Background(), DraftInput{Project: "demo", Unit: unit, Others: testOthers}); err != nil {
				t.Error(err)
			}
			_ = client.Usage()
		})
	}
	wg.Wait()
	usage := client.Usage()
	// CacheErrors is not asserted: on Windows a rename onto a file that
	// another goroutine has open can fail, and the answer is returned anyway.
	if usage.Calls != chat.calls() || usage.Calls+usage.CacheHits != 16 || usage.Calls < 4 {
		t.Errorf("usage = %+v with %d calls", usage, chat.calls())
	}
}
