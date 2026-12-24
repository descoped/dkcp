package semver

import "testing"

// TestCompareIsTheOrderOfTheSpecification: each version of the list is lower than every later one, in both
// directions, and equal to itself. The pre-releases are the example of section 11 of Semantic Versioning 2.0.0.
func TestCompareIsTheOrderOfTheSpecification(t *testing.T) {
	ordered := []string{
		"0.0.0", "0.0.9", "0.0.10", "0.2.0", "0.10.0", "1.0.0-0", "1.0.0-2", "1.0.0-11", "1.0.0--", "1.0.0-1a",
		"1.0.0-RC", "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta", "1.0.0-beta.2", "1.0.0-beta.11",
		"1.0.0-rc.1", "1.0.0", "1.0.1", "1.1.0-rc.1", "1.1.0", "2.0.0", "10.0.0",
		"99999999999999999999.0.0", "100000000000000000000.0.0",
	}
	for i, a := range ordered {
		if !Valid(a) {
			t.Errorf("%q is a valid version", a)
		}
		for j, b := range ordered {
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got := Compare(a, b); got != want {
				t.Errorf("Compare(%q, %q) = %d, want %d", a, b, got, want)
			}
		}
	}
}

// TestBuildMetadataHasNoPrecedence: also when it holds a hyphen or a dot.
func TestBuildMetadataHasNoPrecedence(t *testing.T) {
	for _, pair := range [][2]string{
		{"1.0.0", "1.0.0+1"}, {"1.0.0+2", "1.0.0+1"}, {"1.0.0-rc.1+a-b.c", "1.0.0-rc.1"}, {"1.0.0+a-b", "1.0.0"},
	} {
		if !Valid(pair[0]) || !Valid(pair[1]) || Compare(pair[0], pair[1]) != 0 || Compare(pair[1], pair[0]) != 0 {
			t.Errorf("%q and %q have one precedence", pair[0], pair[1])
		}
	}
}

func TestValidRefusesWhatIsNoVersion(t *testing.T) {
	for _, v := range []string{"", "1", "1.0", "v1.0.0", "01.0.0", "1.0.0-01", "1.0.0-", "1.0.0+", "1.0.0-a..b", "1.0.0 ", "1.0.0.0", "1.0.0-é"} {
		if Valid(v) {
			t.Errorf("%q is not a version", v)
		}
	}
}
