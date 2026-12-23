package diag_test

import (
	"encoding/json"
	"testing"

	"github.com/descoped/dkcp/diag"
)

func TestString(t *testing.T) {
	d := diag.Diagnostic{
		Code: diag.DuplicateKey, Severity: diag.SeverityError, Message: "the key appears twice",
		Path: "units[1].id", Unit: "a", Line: 3, Column: 5,
	}
	if got, want := d.String(), "error duplicate_key 3:5 units[1].id (unit a): the key appears twice"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
	bare := diag.Diagnostic{Code: diag.TooLarge, Severity: diag.SeverityWarning, Message: "m"}
	if got, want := bare.String(), "warning too_large: m"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
	// A result that covers several files names the file before the position.
	d.Source = "base/knowledge.yaml"
	if got, want := d.String(), "error duplicate_key base/knowledge.yaml 3:5 units[1].id (unit a): the key appears twice"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
	out, err := json.Marshal(diag.Diagnostic{Code: "c", Severity: diag.SeverityInfo, Message: "m", Source: "a.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(out), `{"code":"c","severity":"info","message":"m","source":"a.yaml"}`; got != want {
		t.Errorf("JSON = %s, want %s", got, want)
	}
}

func TestSeverityNamesAndJSON(t *testing.T) {
	for s, want := range map[diag.Severity]string{
		diag.SeverityInfo: "info", diag.SeverityWarning: "warning", diag.SeverityError: "error",
	} {
		if s.String() != want {
			t.Errorf("String() = %q, want %q", s.String(), want)
		}
	}
	out, err := json.Marshal(diag.Diagnostic{Code: "c", Severity: diag.SeverityError, Message: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(out), `{"code":"c","severity":"error","message":"m"}`; got != want {
		t.Errorf("JSON = %s, want %s", got, want)
	}
}

func TestHelpers(t *testing.T) {
	ds := []diag.Diagnostic{
		{Code: "b", Severity: diag.SeverityWarning, Line: 2, Column: 1},
		{Code: "a", Severity: diag.SeverityError, Line: 1, Column: 9},
		{Code: "c", Severity: diag.SeverityInfo},
		{Code: "a", Severity: diag.SeverityWarning, Line: 2, Column: 1},
	}
	if !diag.HasErrors(ds) || diag.HasErrors(ds[2:]) {
		t.Error("HasErrors is wrong")
	}
	if !diag.Has(ds, "c") || diag.Has(ds, "z") {
		t.Error("Has is wrong")
	}
	if got := diag.WithSeverity(ds, diag.SeverityWarning); len(got) != 2 || got[0].Code != "b" {
		t.Errorf("WithSeverity = %v", got)
	}
	diag.Sort(ds)
	var order string
	for _, d := range ds {
		order += string(d.Code)
	}
	if order != "caab" {
		t.Errorf("Sort order = %s, want caab", order)
	}
}

func TestClip(t *testing.T) {
	tests := []struct {
		text string
		max  int
		want string
	}{
		{"short", 10, "short"},
		{"exactly10!", 10, "exactly10!"},
		{"exactly10!x", 10, "exactly10!..."},
		{"", 0, ""},
		{"abc", 0, "..."},
		// "ø" is two bytes: a cut inside it steps back to its start.
		{"aøø", 2, "a..."},
		{"aøø", 3, "aø..."},
		// "𝒳" is four bytes.
		{"𝒳𝒳", 5, "𝒳..."},
		{"𝒳𝒳", 7, "𝒳..."},
		// Bytes that are not UTF-8 are cut where they stand.
		{"\x80\x80\x80\x80\x80\x80", 5, "\x80\x80..."},
	}
	for _, tt := range tests {
		if got := diag.Clip(tt.text, tt.max); got != tt.want {
			t.Errorf("Clip(%q, %d) = %q, want %q", tt.text, tt.max, got, tt.want)
		}
	}
}
