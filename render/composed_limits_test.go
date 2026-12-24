package render

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/trust"
)

const limitsHead = "kcp_version: \"0.34\"\nproject: p\n"

func limitsUnit(id, field string) string {
	return "units:\n  - id: " + id + "\n    path: " + id + ".md\n    intent: \"What is it?\"\n    scope: global\n    audience: [agent]\n    " + field + "\n"
}

// pinned is a composition block with one include that is pinned to its bytes, so that nothing but the subject of the
// test makes a unit a pointer.
func pinned(source, content string) string {
	sum := sha256.Sum256([]byte(content))
	return fmt.Sprintf("composition:\n  includes:\n    - source: %s\n      integrity: {manifest_hash: {algorithm: sha256, value: \"%s\"}}\n",
		source, hex.EncodeToString(sum[:]))
}

func composedScenario(head, base string, more map[string]string) scenario {
	files := map[string]string{"base.yaml": base, "a.md": "text\n", "k.md": "text\n"}
	for name, content := range more {
		files[name] = content
	}
	return scenario{manifest: limitsHead + head, signer: org, origin: pinnedOrigin, files: files}
}

// Rule (K21): the sensitivity a unit states in its own manifest decides in the render of a manifest that includes it,
// whatever the visibility default at the root of its manifest says.
func TestComposedSensitivityDecidesTheRender(t *testing.T) {
	for name, tc := range map[string]struct{ root, unit string }{
		"a root visibility default below it": {"visibility: {default: public}\n", "sensitivity: restricted"},
		"a root compliance that is no level": {"compliance: {sensitivity: secret}\n", "license: MIT"},
	} {
		t.Run(name, func(t *testing.T) {
			base := limitsHead + tc.root + limitsUnit("a", tc.unit)
			s := composedScenario(pinned("base.yaml", base), base, nil)
			if u := unitOf(t, s.render(t), "a"); u.LoadEligible || !slices.Contains(u.Reasons, string(diag.UnitSensitivityNotCleared)) {
				t.Errorf("without a ceiling: %+v", u)
			}
			s.options.SensitivityMax = "restricted"
			if strings.Contains(tc.unit, "restricted") {
				s.options.SensitivityMax = "confidential"
			}
			if res := s.render(t); len(res.Units) != 0 {
				t.Errorf("under a ceiling of %s: %+v", s.options.SensitivityMax, res.Units)
			}
		})
	}
}

// Rule (K22): the attestation that a manifest in the middle requires is not lost in the render.
func TestComposedAttestationIsNotLost(t *testing.T) {
	base := limitsHead + limitsUnit("a", "access: restricted")
	middle := limitsHead + "trust: {agent_requirements: {require_attestation: true}}\n" + pinned("base.yaml", base)
	s := composedScenario(pinned("middle.yaml", middle), base, map[string]string{"middle.yaml": middle})
	if err := s.refused(t, diag.RenderCompositionUnresolved); !diag.Has(err.Diagnostics, diag.CompositionAttestationLost) {
		t.Errorf("diagnostics = %v", err.Diagnostics)
	}

	s.manifest = limitsHead + "trust: {agent_requirements: {require_attestation: true}}\n" + pinned("middle.yaml", middle)
	if out := string(s.render(t).Output); !strings.Contains(out, "requires_attestation: true") {
		t.Errorf("the composing manifest requires attestation and the unit does not say so:\n%s", out)
	}
}

// Rule (K25): an included manifest whose units cannot be read in full gives no render.
func TestComposedUnreadableUnitsGiveNoRender(t *testing.T) {
	base := limitsHead + limitsUnit("a", "license: MIT") + "  - b\n"
	s := composedScenario(pinned("base.yaml", base), base, nil)
	if err := s.refused(t, diag.RenderCompositionUnresolved); !diag.Has(err.Diagnostics, diag.CompositionEntryMalformed) {
		t.Errorf("diagnostics = %v", err.Diagnostics)
	}
}

// Rule (TR22): no unit of a composition names one of its manifests: not a unit of the composing manifest, not an
// included one, and not through a link.
func TestUnitThatNamesAManifestIsAPointer(t *testing.T) {
	base := limitsHead + strings.Replace(limitsUnit("a", "license: MIT"), "a.md", "base.yaml", 1)
	own := strings.TrimPrefix(limitsUnit("own", "license: MIT"), "units:\n") + strings.TrimPrefix(limitsUnit("inc", "license: MIT"), "units:\n") +
		strings.TrimPrefix(limitsUnit("k", "license: MIT"), "units:\n")
	own += strings.TrimPrefix(limitsUnit("sig", "license: MIT"), "units:\n")
	own = strings.NewReplacer("own.md", "./knowledge.yaml", "inc.md", "base.yaml", "sig.md", "base.yaml.sig").Replace(own)
	res := composedScenario(pinned("base.yaml", base)+"units:\n"+own, base, map[string]string{"base.yaml.sig": "{}\n"}).render(t)
	for _, id := range []string{"own", "inc", "sig", "a"} {
		if u := unitOf(t, res, id); u.LoadEligible || !slices.Contains(u.Reasons, trust.CodeUnitNamesManifest) {
			t.Errorf("%s: %+v", id, u)
		}
	}
	if u := unitOf(t, res, "k"); !u.LoadEligible {
		t.Errorf("a unit beside them: %+v", u)
	}
}
