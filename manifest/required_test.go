package manifest_test

import (
	"slices"
	"testing"

	"github.com/descoped/dkcp/diag"
)

// Rule (SPEC §7, K18): a manifest has a project and at least one unit, and one
// that includes others needs no units of its own.
func TestMissing(t *testing.T) {
	const units = "units: [{id: a}]\n"
	const include = "composition: {includes: [{source: b.yaml}]}\n"
	for src, want := range map[string][]diag.Code{
		"{}":                                               {diag.ProjectMissing, diag.UnitsMissing},
		"project: p\n" + units:                             nil,
		"project: \" \"\n" + units:                         {diag.ProjectMissing},
		"project: [p]\n" + units:                           {diag.ProjectMissing},
		"project: null\n" + include:                        {diag.ProjectMissing},
		"project: p\nunits: null\n":                        {diag.UnitsMissing},
		"project: p\nunits: later\n":                       {diag.UnitsMissing},
		"project: p\nunits: []\n":                          {diag.UnitsEmpty},
		"project: p\nunits: [later]\n":                     {diag.ListEntryMalformed},
		"project: p\nunits: [later, {id: a}]\n":            nil,
		"project: p\n" + include:                           nil,
		"project: p\nunits: []\n" + include:                nil,
		"project: p\nunits: later\n" + include:             {diag.UnitsMissing},
		"project: p\nunits: [later]\n" + include:           {diag.ListEntryMalformed},
		"project: p\ncomposition: {includes: []}\n":        {diag.UnitsMissing},
		"project: p\ncomposition: {excludes: [{id: x}]}\n": {diag.UnitsMissing},
	} {
		m, _ := parse(t, src)
		got := m.Missing()
		if !slices.Equal(codes(got), want) {
			t.Errorf("%q: %v, want %v", src, got, want)
		}
		for _, d := range got {
			if d.Severity != diag.SeverityError || d.Path == "" || d.Message == "" || d.Line == 0 {
				t.Errorf("%q: %+v", src, d)
			}
		}
	}
}
