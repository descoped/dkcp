package trust

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/descoped/dkcp/signature"
)

// TestDeclaredSigningThatCannotBeRead: with RequireDeclaredSignature the declaration limits, so one that is
// written and cannot be read, at any of its four levels, is read as "declares signing". A manifest with such a
// declaration and no envelope is failed under the option, and has the warning without it. A declaration that
// says false, and none at all, declare nothing.
func TestDeclaredSigningThatCannotBeRead(t *testing.T) {
	strict := Options{RequireDeclaredSignature: true}
	for _, block := range []string{
		"trust: [1]\n",
		"trust: yes\n",
		"trust:\n  content_integrity: [1]\n",
		"trust:\n  content_integrity:\n    signing: on\n",
		"trust:\n  content_integrity:\n    signing:\n      enabled: \"true\"\n",
		"trust:\n  content_integrity:\n    signing:\n      enabled: [true]\n",
		"trust:\n  content_integrity:\n    signing:\n      enabled: 1\n",
	} {
		text := plain + block
		model, _ := parseLenient(t, text)
		d := Decide(Input{Manifest: []byte(text), Envelope: NoEnvelope(), Model: model, Options: strict})
		wantDecision(t, d, TierFailed, ReasonDeclaredSignatureMissing)
		d = Decide(Input{Manifest: []byte(text), Envelope: NoEnvelope(), Model: model})
		wantDecision(t, d, TierUnsigned)
		if !d.HasWarning(WarningSigningDeclaredEnvelopeAbsent) {
			t.Errorf("%q: warnings %v", block, d.Warnings)
		}
	}
	for _, block := range []string{
		"",
		"trust: {}\n",
		"trust: ~\n",
		"trust:\n  content_integrity:\n    signing:\n      enabled: false\n",
		"trust:\n  content_integrity:\n    signing:\n      key_id: k\n",
	} {
		text := plain + block
		model, _ := parseLenient(t, text)
		d := Decide(Input{Manifest: []byte(text), Envelope: NoEnvelope(), Model: model, Options: strict})
		wantDecision(t, d, TierUnsigned)
		if len(d.Warnings) != 0 {
			t.Errorf("%q: warnings %v", block, d.Warnings)
		}
	}
}

// TestForUnitIsAUnitOfTheManifest: a decision made with the parsed manifest serves only the units of that
// manifest as a consumer reads it. Of two units with one id the first is the unit (SPEC.md §7); the later one is
// refused, however the caller got hold of it. A unit of another manifest is refused. A unit with no id repeats
// no id and is judged as any unit.
func TestForUnitIsAUnitOfTheManifest(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"first.md": "first\n", "second.md": "second\n", "other.md": "other\n", "anonymous.md": "anonymous\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root := openRoot(t, dir)
	text := head +
		"  - id: doc\n    path: first.md\n    intent: \"The unit.\"\n" +
		"  - id: other\n    path: other.md\n    intent: \"Another unit.\"\n" +
		"  - id: doc\n    path: second.md\n    intent: \"A later unit with the id of the first.\"\n" +
		"  - path: anonymous.md\n    intent: \"A unit with no id.\"\n"
	model, _ := parseLenient(t, text)
	k := newKey(t, signature.EdDSA, "k")
	d := Decide(Input{Manifest: []byte(text), Envelope: EnvelopeBytes(sign(t, []byte(text), k)), Model: model, Allowlist: allow(t, Policy{}, k.entry())})
	wantDecision(t, d, TierTrusted)
	ctx := context.Background()

	written := model.Units.Value()
	if len(written) != 4 || len(model.EffectiveUnits()) != 3 {
		t.Fatalf("%d units written, %d effective", len(written), len(model.EffectiveUnits()))
	}
	// The list as written, which a careless caller might walk.
	wantCodes := []string{"", "", CodeUnitDuplicateID, ""}
	for i := range written {
		got := both(t, d, root, &written[i], ServeOptions{})
		if got.Code != wantCodes[i] || (got.Outcome == Served) != (wantCodes[i] == "") {
			t.Errorf("unit %d as written: %s with code %q, want code %q", i, got.Outcome, got.Code, wantCodes[i])
		}
	}
	// The consumer view: copies of the units, all served, and the content is the first unit's.
	effective := model.EffectiveUnits()
	for i := range effective {
		if got := both(t, d, root, &effective[i], ServeOptions{}); got.Outcome != Served {
			t.Errorf("effective unit %d: %s with code %q", i, got.Outcome, got.Code)
		}
	}
	if data, got := d.Load(ctx, root, model.UnitByID("doc"), ServeOptions{}); string(data) != "first\n" || got.Outcome != Served {
		t.Errorf("doc: %q, %+v", data, got)
	}
	if data, got := d.Load(ctx, root, &written[2], ServeOptions{}); data != nil || got.Code != CodeUnitDuplicateID {
		t.Errorf("the later unit: %q, %+v", data, got)
	}

	// A unit of another manifest: an id this manifest has at another position, and an id it does not have.
	foreign, _ := parseLenient(t, head+"  - id: stranger\n    path: first.md\n    intent: \"x\"\n\n\n  - id: other\n    path: first.md\n    intent: \"x\"\n")
	if got := both(t, d, root, foreign.UnitByID("stranger"), ServeOptions{}); got.Code != CodeUnitNotInManifest {
		t.Errorf("a unit with an unknown id: %s with code %q", got.Outcome, got.Code)
	}
	if got := both(t, d, root, foreign.UnitByID("other"), ServeOptions{}); got.Code != CodeUnitDuplicateID {
		t.Errorf("a unit of another manifest with a known id: %s with code %q", got.Outcome, got.Code)
	}

	// A decision made without the parsed manifest cannot make the check.
	bare := Decide(Input{Manifest: []byte(text), Envelope: NoEnvelope()})
	if got := bare.ForUnit(ctx, root, &written[2], ServeOptions{}); got.Outcome != Served {
		t.Errorf("without a model: %s with code %q", got.Outcome, got.Code)
	}
}
