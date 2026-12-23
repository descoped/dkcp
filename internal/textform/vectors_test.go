package textform

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
)

// The number of vectors in normal-form.json. A change means the file
// changed; never adjust the number to make the test pass.
const wantNormalFormVectors = 35

// TestConformanceProposedNormalForm reads the proposed vectors for the
// normal form (finding Q2) and checks Normalize against each. The expected
// values were derived by hand from the Unicode data files. The name starts
// with TestConformance so that `just conformance` runs it.
func TestConformanceProposedNormalForm(t *testing.T) {
	data, err := os.ReadFile("../../conformance/proposed/vectors/normal-form.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Note    string `json:"_note"`
		Finding string `json:"finding"`
		Vectors []struct {
			Name   string `json:"name"`
			Note   string `json:"note"`
			Text   string `json:"text"`
			Normal string `json:"normal"`
		} `json:"vectors"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if file.Finding != "Q2" || !strings.Contains(file.Note, "Q2") {
		t.Errorf("the file does not name finding Q2")
	}
	names := map[string]bool{}
	for _, v := range file.Vectors {
		if v.Name == "" || v.Note == "" {
			t.Errorf("a vector lacks a name or a note: %+v", v)
		}
		if names[v.Name] {
			t.Errorf("the name %q is used twice", v.Name)
		}
		names[v.Name] = true
		t.Run(v.Name, func(t *testing.T) {
			text, want := codePoints(t, v.Text), codePoints(t, v.Normal)
			if got := Normalize(text); got != want {
				t.Errorf("Normalize(%+q) = %+q, want %+q", text, got, want)
			}
			if got := Normalize(want); got != want {
				t.Errorf("the expected value %+q is not its own normal form: %+q", want, got)
			}
		})
	}
	if len(file.Vectors) != wantNormalFormVectors {
		t.Errorf("%d vectors ran, want %d", len(file.Vectors), wantNormalFormVectors)
	}
}

// codePoints reads the notation of the vector file: code points written as
// U+XXXX and separated by one space. The empty text is the empty string.
func codePoints(t *testing.T, notation string) string {
	t.Helper()
	if notation == "" {
		return ""
	}
	var b strings.Builder
	for _, field := range strings.Split(notation, " ") {
		hex, ok := strings.CutPrefix(field, "U+")
		value, err := strconv.ParseUint(hex, 16, 32)
		if !ok || err != nil || len(hex) < 4 || value > 0x10FFFF || (0xD800 <= value && value <= 0xDFFF) {
			t.Fatalf("%q is not a code point in the notation U+XXXX", field)
		}
		b.WriteRune(rune(value))
	}
	return b.String()
}
