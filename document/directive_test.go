package document_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
)

// The tests of the directives of a file (YAML 1.2.2 §6.8). A manifest is
// YAML 1.2 (SPEC §2): "%YAML 1.2" is read, any other version and "%TAG" are
// refused, each with its own code.

const manifestBody = "project: demo\nunits:\n  - id: a\n    path: x.md\n"

// TestYAML12DirectiveIsRead: the file states the version the specification
// requires, and is read as the same document as without the directive.
func TestYAML12DirectiveIsRead(t *testing.T) {
	want := mustParse(t, "---\n"+manifestBody).Value()
	for _, src := range []string{
		"%YAML 1.2\n---\n" + manifestBody,
		"%YAML 1.2\n--- # the manifest\n" + manifestBody,
		"%YAML 1.2\n---\n" + manifestBody + "...\n",
	} {
		if got := mustParse(t, src).Value(); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", src, got, want)
		}
	}
	if root := mustParse(t, "%YAML 1.2\n--- {a: 1}\n"); root.Get("a").Text != "1" {
		t.Errorf("a document on the marker line: %v", root.Value())
	}
}

// TestOtherYAMLVersionIsRefused: every version but 1.2, the version the
// library itself would read (1.1) among them. The position is that of the
// version.
func TestOtherYAMLVersionIsRefused(t *testing.T) {
	for _, tt := range []struct {
		directive string
		column    int
	}{
		{"%YAML 1.1", 7},
		{"%YAML 1.3", 7},
		{"%YAML 2.0", 7},
		{"%YAML 1.0", 7},
		{"%YAML 0.2", 7},
		{"%YAML 1.02", 7},  // 1.2 to a parser that reads numbers; not the text the rule names
		{"%YAML 01.2", 7},  // the same
		{"%YAML 1.20", 7},  // version 1.20
		{"%YAML 1.257", 7}, // the library reads the numbers into eight bits
		{"%YAML 11.2", 7},
		{"%YAML   1.1", 9},
		{"%YAML\t1.1 # the old version", 7},
	} {
		d := wantRefusal(t, []byte(tt.directive+"\n---\n"+manifestBody), document.Limits{}, diag.YAMLVersionUnsupported)
		if d.Line != 1 || d.Column != tt.column {
			t.Errorf("%q: reported at %d:%d, want 1:%d", tt.directive, d.Line, d.Column, tt.column)
		}
	}
	// On a later line of the prefix.
	d := wantRefusal(t, []byte("# a manifest\n\n%YAML 1.1\n---\n"+manifestBody), document.Limits{}, diag.YAMLVersionUnsupported)
	if d.Line != 3 || d.Column != 7 || !strings.Contains(d.Message, "YAML 1.1") {
		t.Errorf("got %v", d)
	}
	// A long version is cut in the message.
	d = wantRefusal(t, []byte("%YAML 1."+strings.Repeat("9", 5000)+"\n---\na: 1\n"), document.Limits{}, diag.YAMLVersionUnsupported)
	if len(d.Message) > 400 {
		t.Errorf("the message is %d bytes", len(d.Message))
	}
}

// TestTagDirectiveIsRefused: a tag handle is of use only for tags outside
// the core schema, which are refused themselves.
func TestTagDirectiveIsRefused(t *testing.T) {
	for src, line := range map[string]int{
		"%TAG !e! tag:example.com,2000:app/\n---\na: !e!thing 1\n": 1,
		"%TAG ! tag:example.com,2000:\n---\na: 1\n":                1,
		"%TAG !! tag:example.com,2000:\n---\na: !!str 1\n":         1, // would turn !!str into another tag
		"%YAML 1.2\n%TAG !e! tag:example.com,2000:\n---\na: 1\n":   2,
		"# c\n%TAG !e! tag:example.com,2000:\n---\na: 1\n":         2,
		"%TAG\n---\na: 1\n": 1, // not well-formed either; refused as what it is
	} {
		d := wantRefusal(t, []byte(src), document.Limits{}, diag.TagDirectiveUnsupported)
		if d.Line != line || d.Column != 1 {
			t.Errorf("%q: reported at %d:%d, want %d:1", src, d.Line, d.Column, line)
		}
	}
}

// TestDirectiveErrorsThatStay: what was an error before "%YAML 1.2" was
// read is still one, with the code it had.
func TestDirectiveErrorsThatStay(t *testing.T) {
	for name, tt := range map[string]struct {
		src          string
		code         diag.Code
		line, column int
	}{
		"two version directives":              {"%YAML 1.2\n%YAML 1.2\n---\na: 1\n", diag.InvalidYAML, 2, 1},
		"a directive after content":           {"a: 1\n%YAML 1.2\n---\nb: 2\n", diag.InvalidYAML, 2, 1},
		"a directive after the marker":        {"---\n%YAML 1.2\n---\na: 1\n", diag.InvalidYAML, 2, 1},
		"a directive in a second document":    {"a: 1\n...\n%YAML 1.2\n---\nb: 2\n", diag.InvalidYAML, 3, 1},
		"a second document with a directive":  {"%YAML 1.2\n---\na: 1\n...\n%YAML 1.2\n---\nb: 2\n", diag.InvalidYAML, 5, 1},
		"two documents after a directive":     {"%YAML 1.2\n---\na: 1\n---\nb: 2\n", diag.MultipleDocuments, 4, 1},
		"a directive and no marker":           {"%YAML 1.2\na: 1\n", diag.InvalidYAML, 2, 2},
		"text after the version":              {"%YAML 1.2 x\n---\na: 1\n", diag.InvalidYAML, 1, 11},
		"a comment without a space before it": {"%YAML 1.2#c\n---\na: 1\n", diag.InvalidYAML, 1, 10},
		"no version":                          {"%YAML\n---\na: 1\n", diag.InvalidYAML, 1, 6},
		"half a version":                      {"%YAML 1\n---\na: 1\n", diag.InvalidYAML, 1, 8},
		"three numbers":                       {"%YAML 1.2.0\n---\na: 1\n", diag.InvalidYAML, 1, 10},
		"no space before the version":         {"%YAML1.2\n---\na: 1\n", diag.InvalidYAML, 1, 7},
		"the name in lower case":              {"%yaml 1.2\n---\na: 1\n", diag.InvalidYAML, 1, 6},
		"an unknown directive":                {"%FOO 1.2\n---\na: 1\n", diag.InvalidYAML, 1, 5},
		"an indented directive":               {" %YAML 1.2\n---\na: 1\n", diag.InvalidYAML, 1, 2},
	} {
		t.Run(name, func(t *testing.T) {
			d := wantRefusal(t, []byte(tt.src), document.Limits{}, tt.code)
			if d.Line != tt.line || d.Column != tt.column {
				t.Errorf("reported at %d:%d, want %d:%d (%s)", d.Line, d.Column, tt.line, tt.column, d.Message)
			}
		})
	}
}

// TestDirectiveOnlyAtTheStartOfTheStream: text that reads "%YAML 1.2" at
// the start of a line inside a scalar is content. It is never taken for a
// directive, and it reaches the caller as it was written.
func TestDirectiveOnlyAtTheStartOfTheStream(t *testing.T) {
	for name, tt := range map[string]struct {
		src  string
		want any
	}{
		"a block scalar at the top":   {"--- |\n%YAML 1.2\n%TAG ! !x\n", "%YAML 1.2\n%TAG ! !x\n"},
		"a folded scalar at the top":  {"--- >\n%YAML 1.2\n", "%YAML 1.2\n"},
		"a double-quoted scalar":      {"a: \"x\n%YAML 1.2\n  y\"\n", map[string]any{"a": "x %YAML 1.2 y"}},
		"a single-quoted scalar":      {"a: 'x\n\n%YAML 1.2\n'\n", map[string]any{"a": "x\n%YAML 1.2 "}},
		"a quoted scalar at the top":  {"\"\n%YAML 1.2\n\"\n", " %YAML 1.2 "},
		"a block scalar in a mapping": {"a: |\n  %YAML 1.2\nb: '%YAML 1.2'\n", map[string]any{"a": "%YAML 1.2\n", "b": "%YAML 1.2"}},
		"a plain scalar":              {"a: %YAML 1.2\n", nil},
		"after a real directive":      {"%YAML 1.2\n--- |\n%YAML 1.2\n%YAML 1.1\n", "%YAML 1.2\n%YAML 1.1\n"},
		"a comment":                   {"# %YAML 1.1\n#%YAML 1.1\na: 1 # %TAG ! !x\n", map[string]any{"a": int64(1)}},
	} {
		t.Run(name, func(t *testing.T) {
			doc, ds := document.Parse([]byte(tt.src), document.Limits{})
			if tt.want == nil {
				// "%" cannot start a plain scalar: an error of the YAML
				// grammar, and not one about a directive.
				if doc != nil || ds[0].Code != diag.InvalidYAML {
					t.Fatalf("got %v, %v", doc, ds)
				}
				return
			}
			if doc == nil {
				t.Fatalf("refused: %v", ds)
			}
			if got := doc.Root().Value(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

// TestDirectiveAfterCommentsAndWithAnyLineBreak: comment lines and blank
// lines may stand before, between and after directives (YAML 1.2.2
// productions 82 and 202), and a line ends at LF, CR LF or CR.
func TestDirectiveAfterCommentsAndWithAnyLineBreak(t *testing.T) {
	want := map[string]any{"a": int64(1)}
	for name, src := range map[string]string{
		"CR LF":                    "%YAML 1.2\r\n---\r\na: 1\r\n",
		"CR":                       "%YAML 1.2\r---\ra: 1\r",
		"mixed":                    "# c\r\n\r%YAML 1.2\n---\r\na: 1\n",
		"a comment line before":    "# a manifest\n%YAML 1.2\n---\na: 1\n",
		"a blank line before":      "\n%YAML 1.2\n---\na: 1\n",
		"blank and comment before": "\n   \n  # indented comment\n#\n%YAML 1.2\n---\na: 1\n",
		"a comment on the line":    "%YAML 1.2 # the version of the specification\n---\na: 1\n",
		"comments after":           "%YAML 1.2\n# c\n\n---\na: 1\n",
		"tabs and spaces":          "%YAML \t 1.2 \t\n---\na: 1\n",
		"a line of tabs before":    "\t\n%YAML 1.2\n---\na: 1\n",
	} {
		t.Run(name, func(t *testing.T) {
			if got := mustParse(t, src).Value(); !reflect.DeepEqual(got, want) {
				t.Errorf("got %v", got)
			}
		})
	}
	// The same prefixes do not hide another version or a tag directive.
	for _, src := range []string{
		"%YAML 1.1\r\n---\r\na: 1\r\n", "%YAML 1.1\r---\ra: 1\r", "# c\r\n\r%YAML 1.1\n---\na: 1\n",
		"\n   \n  # c\n#\n%YAML 1.3\n---\na: 1\n", "\t\n%YAML 1.1\n---\na: 1\n",
	} {
		wantRefusal(t, []byte(src), document.Limits{}, diag.YAMLVersionUnsupported)
	}
	wantRefusal(t, []byte("#c\r\n%TAG ! !x\r\n---\r\na: 1\r\n"), document.Limits{}, diag.TagDirectiveUnsupported)
}

// TestDirectiveTheParserFindsElsewhereIsRefused: the library skips a leading
// "..." line and then honours a directive. Such a directive is not at the
// start of the file, so "%YAML 1.2" there is not read; and one the library
// accepts on its own, version 1.1 or a tag handle, is refused from what the
// library reports, not let through.
func TestDirectiveTheParserFindsElsewhereIsRefused(t *testing.T) {
	d := wantRefusal(t, []byte("...\n%YAML 1.1\n---\na: 1\n"), document.Limits{}, diag.YAMLVersionUnsupported)
	if d.Line != 2 || d.Column != 1 {
		t.Errorf("reported at %d:%d, want 2:1", d.Line, d.Column)
	}
	d = wantRefusal(t, []byte("...\n# c\n%TAG !e! tag:example.com,2000:\n---\na: 1\n"), document.Limits{}, diag.TagDirectiveUnsupported)
	if d.Line != 3 || d.Column != 1 {
		t.Errorf("reported at %d:%d, want 3:1", d.Line, d.Column)
	}
	wantRefusal(t, []byte("...\n%YAML 1.2\n---\na: 1\n"), document.Limits{}, diag.InvalidYAML)
}

// TestDirectiveKeepsEveryPosition: line and column of every node are those
// of the file as written.
func TestDirectiveKeepsEveryPosition(t *testing.T) {
	src := "# a manifest\n%YAML 1.2 # the version\n---\nproject: demo\nunits:\n  - id: a\n    path: \"x.md\"\n    note: |\n      text\n"
	root := mustParse(t, src)
	for _, tt := range []struct {
		name         string
		node         *document.Node
		line, column int
	}{
		{"root", root, 4, 1},
		{"project key", root.Entries[0].Key, 4, 1},
		{"project", root.Get("project"), 4, 10},
		{"units", root.Get("units"), 6, 3},
		{"unit", root.Get("units").Items[0], 6, 5},
		{"id", root.Get("units").Items[0].Get("id"), 6, 9},
		{"path key", root.Get("units").Items[0].Entries[1].Key, 7, 5},
		{"path", root.Get("units").Items[0].Get("path"), 7, 11},
		{"note", root.Get("units").Items[0].Get("note"), 8, 11},
	} {
		if tt.node.Line != tt.line || tt.node.Column != tt.column {
			t.Errorf("%s at %d:%d, want %d:%d", tt.name, tt.node.Line, tt.node.Column, tt.line, tt.column)
		}
		// The position points at the text of the node in the file.
		if tt.node.Kind == document.ScalarKind && tt.node.Style == document.Plain {
			line := strings.Split(src, "\n")[tt.node.Line-1]
			if !strings.HasPrefix(line[tt.node.Column-1:], tt.node.Text) {
				t.Errorf("%s: %d:%d does not point at %q", tt.name, tt.node.Line, tt.node.Column, tt.node.Text)
			}
		}
	}
}

// TestDirectiveKeepsThePositionOfEveryDiagnostic: a refusal after the
// directive is reported where it is in the file.
func TestDirectiveKeepsThePositionOfEveryDiagnostic(t *testing.T) {
	for name, tt := range map[string]struct {
		body         string
		code         diag.Code
		line, column int
	}{
		"a duplicate key":         {"a: 1\nb: 2\n  \na: 3\n", diag.DuplicateKey, 4, 1},
		"a tag":                   {"a: 1\nb:\n  c: !!python/object x\n", diag.UnsupportedTag, 3, 6},
		"a merge key":             {"a: {b: 1}\nc:\n  <<: {d: 1}\n", diag.MergeKey, 3, 3},
		"a key that is a list":    {"a: 1\n? [x]\n: 1\n", diag.NonScalarKey, 2, 3},
		"an alias cycle":          {"a: 1\nb: &x [*x]\n", diag.AliasCycle, 2, 8},
		"YAML that does not hold": {"a: 1\nb: [1, 2\nc: 3\n", diag.InvalidYAML, 3, 2},
		"a second document":       {"a: 1\n---\nb: 2\n", diag.MultipleDocuments, 2, 1},
		"a line break of 1.1":     {"a: 1\nb: x\u2028y\n", diag.UnsupportedLineBreak, 2, 5},
	} {
		t.Run(name, func(t *testing.T) {
			// The same body without the directive gives the position in
			// the body; the directive and the marker are two lines more.
			plain := wantRefusal(t, []byte(tt.body), document.Limits{}, tt.code)
			if plain.Line != tt.line || plain.Column != tt.column {
				t.Fatalf("without a directive: %d:%d, want %d:%d", plain.Line, plain.Column, tt.line, tt.column)
			}
			with := wantRefusal(t, []byte("%YAML 1.2\n---\n"+tt.body), document.Limits{}, tt.code)
			if with.Line != tt.line+2 || with.Column != tt.column || with.Message != plain.Message {
				t.Errorf("with a directive: %d:%d %q, want %d:%d %q", with.Line, with.Column, with.Message, tt.line+2, tt.column, plain.Message)
			}
		})
	}
}

// TestDirectiveOnEveryUpstreamFile is the proof over real files that reading
// "%YAML 1.2" changes nothing but the version: every validation fixture,
// corpus manifest and proposed pair is read three times, as written, behind
// "%YAML 1.2" and behind a comment line of the same length. The directive
// and the comment must give the same tree with the same positions, or the
// same refusal at the same position; and against the file as written every
// node is the same, moved down by the lines that were added.
func TestDirectiveOnEveryUpstreamFile(t *testing.T) {
	var files []string
	for _, dir := range []string{
		"../conformance/upstream/fixtures", "../conformance/proposed/fixtures", "../testdata/corpus/upstream",
	} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(path, ".yaml") {
				files = append(files, path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	read, refused := 0, 0
	for _, path := range files {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		// A file that has its own "---" gets the directive alone.
		added, marker := 2, "---\n"
		if startsWithMarker(src) {
			added, marker = 1, ""
		}
		directive := []byte("%YAML 1.2\n" + marker + string(src))
		comment := []byte("#YAML 1.2\n" + marker + string(src))
		kept := bytes.Clone(directive)

		withDirective, dd := document.Parse(directive, document.Limits{})
		withComment, cd := document.Parse(comment, document.Limits{})
		asWritten, _ := document.Parse(src, document.Limits{})

		if !bytes.Equal(directive, kept) {
			t.Fatalf("%s: Parse changed its input", path)
		}
		if !reflect.DeepEqual(dd, cd) {
			t.Errorf("%s: diagnostics differ:\n directive %v\n comment   %v", path, dd, cd)
			continue
		}
		if (withDirective == nil) != (withComment == nil) {
			t.Errorf("%s: read with one and refused with the other", path)
			continue
		}
		if withDirective == nil {
			refused++
			continue
		}
		read++
		if !reflect.DeepEqual(withDirective.Root(), withComment.Root()) {
			t.Errorf("%s: the trees differ", path)
		}
		if asWritten == nil {
			t.Errorf("%s: read behind a directive and refused as written", path)
			continue
		}
		if at := firstDifference(asWritten.Root(), withDirective.Root(), added, map[*document.Node]bool{}); at != "" {
			t.Errorf("%s: %s", path, at)
		}
	}
	t.Logf("%d files: %d read, %d refused the same way", len(files), read, refused)
	if read < 200 || refused < 5 {
		t.Errorf("the test must cover files that are read and files that are refused: %d read, %d refused of %d", read, refused, len(files))
	}
}

// startsWithMarker reports whether the first line of src that is not blank
// or a comment starts a document with "---".
func startsWithMarker(src []byte) bool {
	for _, line := range strings.Split(string(src), "\n") {
		text := strings.TrimSpace(line)
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		return strings.HasPrefix(line, "---")
	}
	return false
}

// firstDifference compares two trees that must be equal but for the line of
// every node, which is moved down by lines in b. It returns a description
// of the first difference, or "".
func firstDifference(a, b *document.Node, lines int, seen map[*document.Node]bool) string {
	if seen[a] {
		return ""
	}
	seen[a] = true
	if a.Kind != b.Kind || a.Text != b.Text || a.Style != b.Style || a.Tag != b.Tag ||
		len(a.Entries) != len(b.Entries) || len(a.Items) != len(b.Items) {
		return "a node at line " + itoa(a.Line) + " differs in content"
	}
	if a.Line+lines != b.Line || a.Column != b.Column {
		return "the node at " + itoa(a.Line) + ":" + itoa(a.Column) + " is at " + itoa(b.Line) + ":" + itoa(b.Column) +
			" behind " + itoa(lines) + " more lines"
	}
	for i := range a.Entries {
		if d := firstDifference(a.Entries[i].Key, b.Entries[i].Key, lines, seen); d != "" {
			return d
		}
		if d := firstDifference(a.Entries[i].Value, b.Entries[i].Value, lines, seen); d != "" {
			return d
		}
	}
	for i := range a.Items {
		if d := firstDifference(a.Items[i], b.Items[i], lines, seen); d != "" {
			return d
		}
	}
	return ""
}

func itoa(n int) string { return strconv.Itoa(n) }

// TestDirectiveNeverChangesTheBytes: the bytes a signature covers are the
// caller's bytes. Parse does not write to them, and Document.Bytes returns
// that same slice, with "%YAML 1.2" as it was written.
func TestDirectiveNeverChangesTheBytes(t *testing.T) {
	for _, src := range []string{
		"%YAML 1.2\n---\n" + manifestBody,
		"# c\n\n%YAML 1.2 # d\n---\n" + manifestBody,
		"%YAML 1.2\r\n---\r\na: 1\r\n",
		"%YAML 1.2\n%YAML 1.2\n---\na: 1\n", // refused; still not changed
		"%YAML 1.2\n---\na: [1\n",           // refused; still not changed
	} {
		data := []byte(src)
		doc, _ := document.Parse(data, document.Limits{})
		if string(data) != src {
			t.Fatalf("Parse wrote to its input: %q", data)
		}
		if doc == nil {
			continue
		}
		got := doc.Bytes()
		if len(got) != len(data) || &got[0] != &data[0] {
			t.Errorf("Bytes is not the slice Parse was given")
		}
		if !bytes.Contains(got, []byte("%YAML 1.2")) {
			t.Errorf("Bytes = %q", got)
		}
	}
}

// TestFilesWithoutContent: a file with nothing to read gives a stable
// result, never a panic.
func TestFilesWithoutContent(t *testing.T) {
	for name, tt := range map[string]struct {
		src  string
		code diag.Code // empty: read, and the root is null
	}{
		"an empty file":                    {"", diag.EmptyDocument},
		"a line break":                     {"\n", diag.EmptyDocument},
		"blank lines":                      {"  \n\n   \n", diag.EmptyDocument},
		"only comments":                    {"# a\n  # b\n", diag.EmptyDocument},
		"a comment without a line break":   {"# a", diag.EmptyDocument},
		"only an end marker":               {"...\n", diag.EmptyDocument},
		"only a directive":                 {"%YAML 1.2\n", diag.InvalidYAML},
		"a directive without a line break": {"%YAML 1.2", diag.InvalidYAML},
		"directives and comments":          {"# c\n%YAML 1.2\n# d\n", diag.InvalidYAML},
		"only another version":             {"%YAML 1.1\n", diag.YAMLVersionUnsupported},
		"only a tag directive":             {"%TAG ! !x\n", diag.TagDirectiveUnsupported},
		"only a percent sign":              {"%", diag.InvalidYAML},
		"only the marker":                  {"---\n", ""},
		"the marker without a line break":  {"---", ""},
		"the marker and a comment":         {"--- # nothing\n", ""},
		"both markers":                     {"---\n...\n", ""},
		"a directive and the marker":       {"%YAML 1.2\n---\n", ""},
		"a directive, the marker, the end": {"%YAML 1.2\n---\n...\n", ""},
		"two markers":                      {"---\n---\n", diag.MultipleDocuments},
	} {
		t.Run(name, func(t *testing.T) {
			if tt.code != "" {
				wantRefusal(t, []byte(tt.src), document.Limits{}, tt.code)
				return
			}
			// A document that is there and holds nothing: one null. The
			// model refuses it, because its root is not a mapping.
			root := mustParse(t, tt.src)
			if root.Kind != document.ScalarKind || !root.IsNull() || root.Text != "" {
				t.Errorf("root = %v %q", root.Kind, root.Text)
			}
		})
	}
}

// Rule: Directive11 changes the version digit of a "%YAML 1.2" directive and
// nothing else, and never the document's own bytes.
func TestDirective11(t *testing.T) {
	for _, tt := range []struct{ src, want string }{
		{"a: 1\n", "a: 1\n"},
		{"%YAML 1.2\n---\na: 1.2\n", "%YAML 1.1\n---\na: 1.2\n"},
		{"# %YAML 1.2\n%YAML  1.2 # c\r\n---\na: \"%YAML 1.2\"\n", "# %YAML 1.2\n%YAML  1.1 # c\r\n---\na: \"%YAML 1.2\"\n"},
	} {
		doc, ds := document.Parse([]byte(tt.src), document.Limits{})
		if doc == nil {
			t.Fatalf("%q: %v", tt.src, ds)
		}
		if got := string(doc.Directive11()); got != tt.want {
			t.Errorf("%q gives %q", tt.src, got)
		}
		if string(doc.Bytes()) != tt.src {
			t.Errorf("the document changed: %q", doc.Bytes())
		}
	}
}
