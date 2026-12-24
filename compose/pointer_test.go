package compose

import (
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
)

var keep = Options{KeepFailedIncludesAsPointers: true}

// wrong is a pin that the bytes of no test manifest match.
var wrong = pin("sha256", sha256Of("other bytes"))

// Rule: with KeepFailedIncludesAsPointers a failed include does not fail
// the composition. The include entry is the pointer: it is listed as
// failed, with the pin, the declared value and the value found, a warning
// says so, the bytes are not parsed, and no unit of them is in the composed
// manifest (SPEC §3.11, finding K15).
func TestFailedIncludeKeptAsPointer(t *testing.T) {
	failing := doc("", u("secret", "access: public"))
	files := map[string]string{
		"knowledge.yaml": doc(includes("source: good.yaml\nas: g", "source: bad.yaml\nas: b\n"+wrong), u("local")),
		"good.yaml":      doc("", u("x")),
		"bad.yaml":       failing,
	}
	res := ok(t, files, keep)
	wantIDs(t, res, "g:x", "local")
	wantCodes(t, res, diag.CompositionIncludeUnverified, diag.CompositionIncludeFailed)
	warning := find(res.Diagnostics, diag.CompositionIncludeFailed)[0]
	if warning.Severity != diag.SeverityWarning || warning.Path != "composition.includes[1].integrity.manifest_hash" {
		t.Errorf("the warning is %v at %q", warning.Severity, warning.Path)
	}
	for _, part := range []string{sha256Of("other bytes"), sha256Of(failing), "manifest_hash"} {
		if !strings.Contains(warning.Message, part) {
			t.Errorf("the warning does not record %q: %s", part, warning.Message)
		}
	}
	entry := res.Includes[1]
	if entry.Integrity != Failed || !entry.Pointer || entry.Field != "manifest_hash" ||
		entry.Expected != "sha256:"+sha256Of("other bytes") || entry.Observed != "sha256:"+sha256Of(failing) {
		t.Errorf("the include entry is %+v", entry)
	}
	if res.Includes[0].Pointer {
		t.Error("an include that did not fail is marked as a pointer")
	}
	source := res.Sources[entry.Source]
	if source.Manifest != nil || source.Integrity != Failed {
		t.Errorf("the failed source was parsed (%v) or is %v", source.Manifest != nil, source.Integrity)
	}
}

// Rule: without the option, the default, the same composition fails.
func TestFailedIncludeFailsByDefault(t *testing.T) {
	res := run(t, map[string]string{
		"knowledge.yaml": doc(includes("source: bad.yaml\nas: b\n" + wrong)),
		"bad.yaml":       doc("", u("x")),
	})
	if res.Manifest != nil || !diag.Has(res.Diagnostics, diag.CompositionIntegrityFailed) || res.Includes[0].Pointer {
		t.Errorf("the composition did not fail: %v", res.Diagnostics)
	}
}

// Rule: a failed include is kept as a pointer only when leaving its units
// out cannot bring back a unit that they would have replaced. In every
// other case the composition fails, with the option set too. An include
// that is kept holds its prefix: no other manifest may use it.
func TestFailedIncludeNotKeptWhenItCouldReplace(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  diag.Code // the error, or "" when the include is kept
	}{
		{"no prefix: its units could have any id", map[string]string{
			"knowledge.yaml": doc(includes("source: good.yaml", "source: bad.yaml\n"+wrong)),
			"good.yaml":      doc("", u("x", "access: public")),
			"bad.yaml":       doc("", u("x", "access: restricted")),
		}, diag.CompositionIntegrityFailed},
		{"no prefix and no earlier include", map[string]string{
			"knowledge.yaml": doc(includes("source: bad.yaml\n" + wrong)),
			"bad.yaml":       doc("", u("x")),
		}, diag.CompositionIntegrityFailed},
		{"an earlier include has the same prefix", map[string]string{
			"knowledge.yaml": doc(includes("source: good.yaml\nas: p", "source: bad.yaml\nas: p\n"+wrong)),
			"good.yaml":      doc("", u("x", "access: public")),
			"bad.yaml":       doc("", u("x", "access: restricted")),
		}, diag.CompositionPrefixConflict},
		{"an earlier include without a prefix carries the prefix from below", map[string]string{
			"knowledge.yaml": doc(includes("source: mid.yaml", "source: bad.yaml\nas: p\n"+wrong)),
			"mid.yaml":       doc(includes("source: good.yaml\nas: p")),
			"good.yaml":      doc("", u("x")),
			"bad.yaml":       doc("", u("x")),
		}, diag.CompositionPrefixConflict},
		{"a later include has the same prefix: the failed one holds it", map[string]string{
			"knowledge.yaml": doc(includes("source: bad.yaml\nas: p\n"+wrong, "source: good.yaml\nas: p")),
			"good.yaml":      doc("", u("x")),
			"bad.yaml":       doc("", u("x")),
		}, diag.CompositionPrefixConflict},
		{"another prefix", map[string]string{
			"knowledge.yaml": doc(includes("source: good.yaml\nas: p", "source: bad.yaml\nas: pp\n"+wrong)),
			"good.yaml":      doc("", u("x")),
			"bad.yaml":       doc("", u("x")),
		}, ""},
		{"kept below, and here an earlier unit has the id it could have replaced", map[string]string{
			"knowledge.yaml": doc(includes("source: good.yaml\nas: p", "source: mid.yaml")),
			"mid.yaml":       doc(includes("source: bad.yaml\nas: p\n"+wrong), u("m")),
			"good.yaml":      doc("", u("x")),
			"bad.yaml":       doc("", u("x")),
		}, diag.CompositionPrefixConflict},
		{"kept below under a prefix of this manifest, where an earlier unit has that id", map[string]string{
			"knowledge.yaml": doc(includes("source: deep.yaml\nas: q", "source: mid.yaml\nas: q")),
			"deep.yaml":      doc(includes("source: good.yaml\nas: p")),
			"mid.yaml":       doc(includes("source: bad.yaml\nas: p\n"+wrong), u("m")),
			"good.yaml":      doc("", u("x")),
			"bad.yaml":       doc("", u("x")),
		}, diag.CompositionPrefixConflict},
		{"kept below, and nothing earlier here has such an id", map[string]string{
			"knowledge.yaml": doc(includes("source: good.yaml\nas: g", "source: mid.yaml\nas: q")),
			"mid.yaml":       doc(includes("source: bad.yaml\nas: p\n"+wrong), u("m")),
			"good.yaml":      doc("", u("x")),
			"bad.yaml":       doc("", u("x")),
		}, ""},
		{"the same bytes were read by an earlier entry without a pin", map[string]string{
			"knowledge.yaml": doc(includes("source: bad.yaml\nas: a", "source: bad.yaml\nas: b\n"+wrong)),
			"bad.yaml":       doc("", u("x")),
		}, diag.CompositionIntegrityFailed},
		{"a later entry without a pin names the bytes that failed", map[string]string{
			"knowledge.yaml": doc(includes("source: bad.yaml\nas: a\n"+wrong, "source: bad.yaml\nas: b")),
			"bad.yaml":       doc("", u("x")),
		}, ""},
		{"a later entry without a pin and without a prefix names the bytes that failed", map[string]string{
			"knowledge.yaml": doc(includes("source: bad.yaml\nas: a\n"+wrong, "source: bad.yaml")),
			"bad.yaml":       doc("", u("x")),
		}, diag.CompositionIntegrityFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := run(t, tt.files, keep)
			if kept := res.Manifest != nil; kept != (tt.want == "") {
				t.Fatalf("composed = %v, want the error %q: %v", kept, tt.want, res.Diagnostics)
			}
			for i := range res.Units {
				if name := res.Sources[res.Units[i].Source].ID.Name; name == "bad.yaml" {
					t.Errorf("the unit %q comes from the failed include", ids(res)[i])
				}
			}
			if tt.want == "" {
				if !diag.Has(res.Diagnostics, diag.CompositionIncludeFailed) {
					t.Errorf("no warning: %v", codesOf(res.Diagnostics))
				}
				return
			}
			if !diag.Has(res.Diagnostics, tt.want) {
				t.Errorf("the composition failed without %s: %v", tt.want, codesOf(res.Diagnostics))
			}
		})
	}
}

// Rule: every entry that names bytes which failed a pin is itself listed as
// failed and as a pointer, also when its own pin is absent.
func TestEveryEntryOfFailedBytesIsAPointer(t *testing.T) {
	res := ok(t, map[string]string{
		"knowledge.yaml": doc(includes("source: bad.yaml\nas: a\n"+wrong, "source: bad.yaml\nas: b")),
		"bad.yaml":       doc("", u("x")),
	}, keep)
	wantIDs(t, res)
	for i, entry := range res.Includes {
		if entry.Integrity != Failed || !entry.Pointer {
			t.Errorf("includes[%d] is %+v", i, entry)
		}
	}
	if res.Includes[1].Field != "" {
		t.Errorf("the second entry has no pin of its own, and names %q", res.Includes[1].Field)
	}
	if n := len(find(res.Diagnostics, diag.CompositionIncludeFailed)); n != 2 {
		t.Errorf("%d warnings, want one for each entry", n)
	}
}

// Rule: an override or an exclude that names a unit of a failed include
// kept as a pointer finds no unit, and says so.
func TestOverrideOfAPointerIsUnknown(t *testing.T) {
	res := ok(t, map[string]string{
		"knowledge.yaml": doc(includes("source: bad.yaml\nas: b\n"+wrong)+
			"  overrides:\n    - id: \"b:x\"\n      access: public\n  excludes:\n    - id: \"b:y\"\n", u("local")),
		"bad.yaml": doc("", u("x"), u("y")),
	}, keep)
	wantIDs(t, res, "local")
	if n := len(find(res.Diagnostics, diag.CompositionTargetUnknown)); n != 2 {
		t.Errorf("%d unknown targets, want 2: %v", n, res.Diagnostics)
	}
}
