package yamledit

import "testing"

// Rule: Check gives the refusal Apply gives for one edit, with its path, and
// says nothing about how edits fit together.
func TestCheck(t *testing.T) {
	f, err := Parse([]byte("a: &x 1\nb: *x\nc: 2\nunits:\n  - k: 1\n"))
	if err != nil {
		t.Fatal(err)
	}
	c := Set(Path{Key("c")}, Int(3))
	for _, tt := range []struct {
		name  string
		edits []Edit
		code  Code
	}{
		{"none", nil, ""},
		{"good", []Edit{c, Set(Path{Key("units"), Index(0), Key("n")}, Int(1))}, ""},
		{"alias", []Edit{c, Set(Path{Key("b")}, Int(3))}, CodeAlias},
		{"anchor", []Edit{Set(Path{Key("a")}, Int(3)), Delete(Path{Key("b")})}, CodeAnchored},
		{"no such item", []Edit{Set(Path{Key("units"), Index(1), Key("n")}, Int(1))}, CodePathNotFound},
		{"twice the same node", []Edit{c, c}, ""},
	} {
		if got := CodeOf(f.Check(tt.edits...)); got != tt.code {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.code)
		}
		if _, err := f.Apply(tt.edits...); tt.code != "" && CodeOf(err) != tt.code {
			t.Errorf("%s: Apply gives %v", tt.name, err)
		}
	}
}
