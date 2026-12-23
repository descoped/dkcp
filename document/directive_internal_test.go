package document

import (
	"bytes"
	"slices"
	"testing"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"

	"github.com/descoped/dkcp/diag"
)

// TestScanDirectives: which byte of the file is the minor version of a
// "%YAML 1.2" directive, and where the scan stops.
func TestScanDirectives(t *testing.T) {
	for name, tt := range map[string]struct {
		src  string
		want []int
	}{
		"no directive":                      {"a: 1\n", nil},
		"an empty file":                     {"", nil},
		"at the start":                      {"%YAML 1.2\n---\na: 1\n", []int{8}},
		"without a line break":              {"%YAML 1.2", []int{8}},
		"more blanks":                       {"%YAML \t 1.2\n---\n", []int{10}},
		"after a comment and a blank":       {"# c\n\n%YAML 1.2\n---\n", []int{13}},
		"after CR LF":                       {"# c\r\n%YAML 1.2\r\n---\r\n", []int{13}},
		"after CR":                          {"# c\r%YAML 1.2\r---\r", []int{12}},
		"twice":                             {"%YAML 1.2\n%YAML 1.2\n---\n", []int{8, 18}},
		"after the marker":                  {"---\n%YAML 1.2\n", nil},
		"after content":                     {"a: 1\n%YAML 1.2\n---\n", nil},
		"after an end marker":               {"...\n%YAML 1.2\n---\n", nil},
		"in a block scalar":                 {"--- |\n%YAML 1.2\n", nil},
		"in a quoted scalar":                {"\"\n%YAML 1.2\n\"\n", nil},
		"indented":                          {" %YAML 1.2\n---\n", nil},
		"in a comment":                      {"# %YAML 1.2\n#%YAML 1.2\n---\n", nil},
		"not a version":                     {"%YAML 1.2.0\n---\n", nil},
		"no blank before the version":       {"%YAML1.2\n---\n", nil},
		"another name":                      {"%YAMLX 1.2\n%yaml 1.2\n%FOO 1.2\n---\n", nil},
		"after an unknown directive":        {"%FOO 1\n%YAML 1.2\n---\n", []int{15}},
		"text after the version":            {"%YAML 1.2 x\n---\n", []int{8}},
		"after a line the scan cannot read": {"%YAML\n%YAML 1.2\n---\n", []int{14}},
	} {
		t.Run(name, func(t *testing.T) {
			got, ds := scanDirectives([]byte(tt.src))
			if ds != nil || !slices.Equal(got, tt.want) {
				t.Fatalf("got %v, %v; want %v", got, ds, tt.want)
			}
			for _, at := range got {
				if at < 2 || tt.src[at-2:at+1] != "1.2" {
					t.Errorf("offset %d is not the minor version of a 1.2", at)
				}
			}
		})
	}
	for src, code := range map[string]diag.Code{
		"%YAML 1.1\n---\n":            diag.YAMLVersionUnsupported,
		"%YAML 1.2\n%YAML 1.3\n---\n": diag.YAMLVersionUnsupported,
		"%TAG ! !x\n---\n":            diag.TagDirectiveUnsupported,
		"%YAML 1.2\n%TAG ! !x\n---\n": diag.TagDirectiveUnsupported,
	} {
		if got, ds := scanDirectives([]byte(src)); got != nil || len(ds) != 1 || ds[0].Code != code {
			t.Errorf("%q: got %v, %v; want %s", src, got, ds, code)
		}
	}
}

// TestVersion11IsACopyOfTheSameShape: the input of the library differs from
// the file in the one byte of each directive and in nothing else, so every
// offset, line and column is the same in both. The file itself is not
// written to, and a file without the directive is not copied at all.
func TestVersion11IsACopyOfTheSameShape(t *testing.T) {
	for _, src := range []string{
		"%YAML 1.2\n---\na: 1.2\nb: '%YAML 1.2'\n",
		"# c\r\n%YAML \t1.2 # 1.2\r\n--- |\n%YAML 1.2\n",
		"%YAML 1.2\n%YAML 1.2\n---\n",
	} {
		data := []byte(src)
		minors, ds := scanDirectives(data)
		if ds != nil || len(minors) == 0 {
			t.Fatalf("%q: %v, %v", src, minors, ds)
		}
		copied := version11(data, minors)
		if string(data) != src {
			t.Fatalf("the file was written to: %q", data)
		}
		if &copied[0] == &data[0] {
			t.Fatal("the library was given the file itself")
		}
		if len(copied) != len(data) {
			t.Fatalf("length %d, want %d", len(copied), len(data))
		}
		var changed []int
		for i := range data {
			if copied[i] != data[i] {
				changed = append(changed, i)
				if data[i] != '2' || copied[i] != '1' {
					t.Errorf("byte %d: %q became %q", i, data[i], copied[i])
				}
			}
		}
		if !slices.Equal(changed, minors) {
			t.Errorf("changed bytes %v, want %v", changed, minors)
		}
	}
	data := []byte("a: 1\n")
	if got := version11(data, nil); &got[0] != &data[0] {
		t.Error("a file without the directive needs no copy")
	}
}

// TestTheCopyEndsInLoad: nothing Parse returns shares memory with the copy.
// The text of every node is a string the library built, and the document
// holds the caller's bytes.
func TestTheCopyEndsInLoad(t *testing.T) {
	data := []byte("%YAML 1.2\n---\nversion: \"1.2\"\ntext: |\n  %YAML 1.2\n")
	doc, ds := Parse(data, Limits{})
	if doc == nil {
		t.Fatal(ds)
	}
	if &doc.data[0] != &data[0] {
		t.Error("the document does not hold the caller's bytes")
	}
	if got := doc.Root().Get("version").Text; got != "1.2" {
		t.Errorf("version = %q", got)
	}
	if got := doc.Root().Get("text").Text; got != "%YAML 1.2\n" {
		t.Errorf("text = %q", got)
	}
	if !bytes.HasPrefix(doc.Bytes(), []byte("%YAML 1.2\n")) {
		t.Errorf("Bytes = %q", doc.Bytes())
	}
}

// TestCheckDirectives: what the library says it read is compared with what
// scanDirectives allowed.
func TestCheckDirectives(t *testing.T) {
	stream := func(version *yaml.VersionDirective, tags ...yaml.TagDirective) *yaml.Node {
		return &yaml.Node{Kind: yaml.StreamNode, Line: 2, Column: 1, Stream: &yaml.Stream{Version: version, TagDirectives: tags}}
	}
	v11 := &yaml.VersionDirective{Major: 1, Minor: 1}
	for name, tt := range map[string]struct {
		head     *yaml.Node
		declared bool
		want     diag.Code
	}{
		"no stream node":                           {nil, false, ""},
		"no directive":                             {stream(nil), false, ""},
		"the 1.2 that was allowed":                 {stream(v11), true, ""},
		"a version the scan did not see":           {stream(v11), false, diag.YAMLVersionUnsupported},
		"a tag handle the scan did not see":        {stream(nil, yaml.TagDirective{Handle: "!e!", Prefix: "x"}), false, diag.TagDirectiveUnsupported},
		"a tag handle beside the 1.2":              {stream(v11, yaml.TagDirective{Handle: "!e!", Prefix: "x"}), true, diag.TagDirectiveUnsupported},
		"the changed byte was not read as version": {stream(nil), true, diag.InvalidYAML},
	} {
		t.Run(name, func(t *testing.T) {
			ds := checkDirectives(tt.head, tt.declared)
			if tt.want == "" {
				if ds != nil {
					t.Errorf("got %v", ds)
				}
				return
			}
			if len(ds) != 1 || ds[0].Code != tt.want || ds[0].Severity != diag.SeverityError || ds[0].Line != 2 || ds[0].Column != 1 {
				t.Errorf("got %v, want %s at 2:1", ds, tt.want)
			}
		})
	}
}

// FuzzDirectives holds the two checks of the directive reading against
// arbitrary bytes: the copy for the library differs from the file only in
// the minor version of a "%YAML 1.2" directive, and when the library then
// reads a document, it read that byte as the version of the document.
//
// The second holds for the input Parse gives scanDirectives: UTF-8 without
// a byte order mark and without the line breaks of YAML 1.1. The fuzzer
// found why the order matters: in "#<U+2029>0\n%YAML 1.2" the library ends
// the comment at U+2029 and reads "0" as content, so the next line is not
// a directive to it.
func FuzzDirectives(f *testing.F) {
	for _, s := range []string{
		"%YAML 1.2\n---\na: 1\n", "# c\n\n%YAML 1.2 # d\n---\na: 1\n", "%YAML 1.2\r\n---\r\na: 1\r\n", "%YAML 1.2\r---\ra: 1\r",
		"%YAML 1.2\n%YAML 1.2\n---\n", "...\n%YAML 1.2\n---\na: 1\n", "\t\n%YAML 1.2\n---\n", "%FOO\n%YAML 1.2\n---\n",
		"--- |\n%YAML 1.2\n", "\"\n%YAML 1.2\n\"\n", "%YAML 1.2\n--- |\n%YAML 1.2\n", "%YAML 1.2 x\n---\n", "%YAML 1.2\na: 1\n",
		"%YAML  1.2\t\n# c\n---\n- %YAML 1.2\n", "\n \n#\n%YAML 1.2\n", "%YAML 1.2", "%YAML 1.2\n---\n...\n%YAML 1.2\n---\n",
		"#\u20290\n%YAML 1.2", "#\u0085a: 1\n%YAML 1.2\n---\n", "\xEF\xBB\xBF%YAML 1.2\n---\n", "# \x00\n%YAML 1.2\n---\na: 1\n",
	} {
		f.Add([]byte(s))
	}
	lim := Limits{MaxBytes: 16 << 10, MaxNodes: 5000, MaxDepth: 32}.withDefaults()
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > lim.MaxBytes {
			return
		}
		kept := bytes.Clone(data)
		minors, ds := scanDirectives(data)
		if ds != nil && minors != nil {
			t.Fatalf("offsets and a refusal: %v, %v", minors, ds)
		}
		copied := version11(data, minors)
		if !bytes.Equal(data, kept) {
			t.Fatal("the file was written to")
		}
		if len(copied) != len(data) {
			t.Fatal("the copy has another length")
		}
		changed := 0
		for i := range data {
			if copied[i] != data[i] {
				changed++
				if !slices.Contains(minors, i) || i < 7 || string(data[i-2:i+1]) != "1.2" || copied[i] != '1' {
					t.Fatalf("byte %d changed from %q to %q", i, data[i], copied[i])
				}
			}
		}
		if changed != len(minors) {
			t.Fatalf("%d bytes changed, %d directives", changed, len(minors))
		}
		if len(minors) == 0 || hasBOM(data) || !utf8.Valid(data) {
			return
		}
		if _, _, name := unsupportedLineBreak(data); name != "" {
			return
		}
		docs, head, lds := load(copied, lim)
		if lds != nil || len(docs) == 0 {
			return
		}
		if head == nil || head.Stream == nil || head.Stream.Version == nil {
			t.Fatalf("the library read a document and no version directive in %q", data)
		}
	})
}
