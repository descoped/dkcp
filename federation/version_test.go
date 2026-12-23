package federation

import (
	"slices"
	"testing"
)

// pinResults maps the result names of the vector file to the codes.
var pinResults = map[string]PinCode{
	"satisfied":     PinSatisfied,
	"not_satisfied": PinNotSatisfied,
	"pin_invalid":   PinInvalid,
	"unverifiable":  PinUnverifiable,
}

// Rule: a version pin is compared by Semantic Versioning 2.0.0 under the
// policy of the entry (SPEC §3.6 "Version pinning"; findings FD5 and FD6).
func TestConformanceVersionPinVectors(t *testing.T) {
	var file struct {
		Vectors []struct {
			Name    string  `json:"name"`
			Pin     string  `json:"pin"`
			Policy  *string `json:"policy"`
			Version *string `json:"version"`
			Result  string  `json:"result"`
			// Enforced: the consumer enforces pins (Options.EnforcePins).
			Enforced bool `json:"enforced"`
			Open     bool `json:"_open"`
		} `json:"vectors"`
	}
	readVectors(t, "version-pin.json", &file)
	ran, open := 0, 0
	for _, v := range file.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			want, known := pinResults[v.Result]
			if !known {
				t.Fatalf("unknown result %q in the vector", v.Result)
			}
			pin := Pin{Version: v.Pin}
			if v.Policy != nil {
				pin.Declared = *v.Policy
			}
			pin.Policy = policyOf(pin.Declared)
			if v.Enforced {
				pin = pin.Enforced()
			}
			version := ""
			if v.Version != nil {
				version = *v.Version
			}
			got := CheckPin(pin, version)
			if got.Code != want {
				t.Errorf("CheckPin(%q %s, %q) = %q, want %q", v.Pin, pin.Policy, version, got.Code, want)
			}
			if got.Satisfied() != (want == PinSatisfied) {
				t.Errorf("Satisfied() = %v with the code %q", got.Satisfied(), got.Code)
			}
		})
		ran++
		if v.Open {
			open++
		}
	}
	if ran != wantPinVectors || open != wantPinOpen {
		t.Fatalf("ran %d vectors, %d open; want %d and %d", ran, open, wantPinVectors, wantPinOpen)
	}
}

// Rule: an entry without a version_pin has no pin outcome, whatever the
// manifest's version is.
func TestNoPinIsSatisfied(t *testing.T) {
	for _, version := range []string{"", "1.0.0", "not a version"} {
		got := CheckPin(Pin{}, version)
		if got.Code != PinNone || !got.Satisfied() || got.Version != version || got.Policy != "" {
			t.Errorf("CheckPin(no pin, %q) = %+v", version, got)
		}
	}
}

// Rule: an absent policy and an unknown one are both compatible (SPEC §3.6:
// "Unknown values MUST be treated as compatible").
func TestPolicyDefault(t *testing.T) {
	for declared, want := range map[string]Policy{
		"": PolicyCompatible, "compatible": PolicyCompatible, "exact": PolicyExact, "minimum": PolicyMinimum,
		"Exact": PolicyCompatible, "strict": PolicyCompatible, "sequence": PolicyCompatible,
	} {
		if got := policyOf(declared); got != want {
			t.Errorf("policyOf(%q) = %q, want %q", declared, got, want)
		}
	}
}

// Rule: a consumer that enforces pins reads a version_policy it cannot read
// as exact, the most restrictive policy (R3). An absent policy was not
// written and stays the default. Without enforcement nothing changes.
func TestPolicyUnderEnforcement(t *testing.T) {
	cases := []struct {
		declared string
		known    bool
		enforced Policy
	}{
		{"", true, PolicyCompatible},
		{"compatible", true, PolicyCompatible},
		{"minimum", true, PolicyMinimum},
		{"exact", true, PolicyExact},
		{"exakt", false, PolicyExact},
		{"Exact", false, PolicyExact},
		{"EXACT", false, PolicyExact},
		{" exact", false, PolicyExact},
		{"strict", false, PolicyExact},
		{"sequence", false, PolicyExact}, // a value that is not text
	}
	for _, c := range cases {
		pin := Pin{Version: "2.1.0", Declared: c.declared, Policy: policyOf(c.declared)}
		if pin.PolicyKnown() != c.known {
			t.Errorf("%q: PolicyKnown() = %v", c.declared, pin.PolicyKnown())
		}
		if !c.known && pin.Policy != PolicyCompatible {
			t.Errorf("%q: without enforcement the policy is %s", c.declared, pin.Policy)
		}
		enforced := pin.Enforced()
		if enforced.Policy != c.enforced || enforced.Declared != c.declared || enforced.Version != pin.Version {
			t.Errorf("%q: Enforced() = %+v", c.declared, enforced)
		}
		// The result names the policy that was used.
		if got := CheckPin(enforced, "2.3.0").Policy; got != c.enforced {
			t.Errorf("%q: the result names %s", c.declared, got)
		}
	}
	// An entry with no pin has nothing to enforce.
	if got := (Pin{Declared: "exakt"}).Enforced(); got.Policy != "" || CheckPin(got, "1.0.0").Policy != "" {
		t.Errorf("no pin: %+v", got)
	}
}

// Rule: precedence is a total order. The example chain of Semantic
// Versioning 2.0.0 section 11.4, with releases around it, sorts into the
// order given and every pair compares consistently in both directions.
func TestSemverPrecedenceOrder(t *testing.T) {
	ordered := []string{
		"0.0.1", "0.1.0", "0.9.0", "0.10.0",
		"1.0.0-0", "1.0.0-1", "1.0.0-9", "1.0.0-10", "1.0.0-1a", "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta",
		"1.0.0-beta", "1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1", "1.0.0",
		"1.0.1", "1.1.0", "2.0.0", "10.0.0", "18446744073709551616.0.0",
	}
	parsed := make([]semver, len(ordered))
	for i, text := range ordered {
		v, ok := parseVersion(text)
		if !ok {
			t.Fatalf("%q does not parse", text)
		}
		parsed[i] = v
	}
	for i := range parsed {
		for j := range parsed {
			want := 0
			switch {
			case i < j:
				want = -1
			case i > j:
				want = 1
			}
			if got := parsed[i].compare(parsed[j]); got != want {
				t.Errorf("compare(%s, %s) = %d, want %d", ordered[i], ordered[j], got, want)
			}
		}
	}
	shuffled := slices.Clone(parsed)
	slices.Reverse(shuffled)
	slices.SortFunc(shuffled, semver.compare)
	for i := range shuffled {
		if shuffled[i].compare(parsed[i]) != 0 {
			t.Fatalf("sorted position %d differs", i)
		}
	}
}

// Rule: only the grammar of Semantic Versioning 2.0.0 is a version.
func TestSemverGrammar(t *testing.T) {
	valid := []string{
		"0.0.0", "1.2.3", "10.20.30", "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-0.3.7", "1.0.0-x.7.z.92",
		"1.0.0-x-y-z.--", "1.0.0+20130313144700", "1.0.0-beta+exp.sha.5114f85", "1.0.0+21AF26D3----117B344092BD",
		"1.0.0+0.build.1-rc.10000aaa-kk-0.1", "1.0.0-0A.is.legal",
	}
	invalid := []string{
		"", "1", "1.2", "1.2.3.4", "v1.2.3", "1.2.3-", "1.2.3+", "1.2.3-+", "01.1.1", "1.01.1", "1.1.01",
		"1.2.3-0123", "1.2.3-0123.0123", "1.2.3-a..b", "1.2.3+a..b", "1.2.3-ä", "1.2.3 ", " 1.2.3", "1.2.-3",
		"+1.2.3", "-1.2.3", "1.2.3+a+b", "1.2.3-a_b", "1,2,3", "1.2.x",
	}
	for _, text := range valid {
		if _, ok := parseVersion(text); !ok {
			t.Errorf("%q is a version and was refused", text)
		}
	}
	for _, text := range invalid {
		if _, ok := parseVersion(text); ok {
			t.Errorf("%q is not a version and was accepted", text)
		}
	}
}
