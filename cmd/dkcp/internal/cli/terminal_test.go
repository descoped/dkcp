package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/descoped/dkcp/signature"
)

// actsOnATerminal is the rule of [printable], stated with the Unicode
// tables: a control character (category Cc), a line or paragraph separator
// (Zl, Zp), or a character that is not shown (Cf, the other default
// ignorable code points, the variation selectors), without the four that
// ordinary text needs.
func actsOnATerminal(r rune) bool {
	if strings.ContainsRune("\u200c\u200d\ufe0e\ufe0f", r) {
		return false
	}
	return unicode.In(r, unicode.Cc, unicode.Zl, unicode.Zp, unicode.Cf,
		unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// Rule: printable escapes exactly the characters of actsOnATerminal, and
// nothing else, over every code point. The bidirectional controls are all
// among them.
func TestPrintableOfEveryCodePoint(t *testing.T) {
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if r >= 0xd800 && r <= 0xdfff {
			continue
		}
		if unicode.Is(unicode.Bidi_Control, r) && !isReordering(r) {
			t.Errorf("%U: a bidirectional control is not escaped", r)
		}
		in := string(r)
		got := printable("a" + in + "b")
		if escaped := got != "a"+in+"b"; escaped != actsOnATerminal(r) {
			t.Errorf("%U: escaped %v, want %v (%q)", r, escaped, actsOnATerminal(r), got)
		}
		if got != printable(got) {
			t.Errorf("%U: printable is not idempotent: %q", r, got)
		}
		if isControl(r) || isReordering(r) != actsOnATerminal(r) && !isControl(r) {
			if !actsOnATerminal(r) {
				t.Errorf("%U: isControl or isReordering holds for a character that does not act on a terminal", r)
			}
		}
	}
}

// The commands once had a second helper for the same job. The two were run
// side by side over every code point, every byte alone and beside a lead
// byte, an escape and 0x9b, and the test strings of both. They agreed
// except in two places, and this test pins the right answer of each:
//
//   - the directional marks U+061C, U+200E and U+200F: the second helper
//     escaped them and printable did not. They are bidirectional controls
//     like the overrides, so printable escapes them now;
//   - bytes that are not valid UTF-8: the second helper let them through
//     when the text held nothing else to escape, and otherwise wrote
//     U+FFFD. printable writes each as \xNN, which is right: a terminal in
//     an 8-bit character set reads 0x9b as a control sequence introducer.
//
// The cases above the two are the test strings of the second helper.
func TestPrintableDoesWhatTheSecondHelperDid(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"plain text is unchanged", "units[3].path: a b", "units[3].path: a b"},
		{"non-ASCII text is unchanged", "blåbærsyltetøy 知識", "blåbærsyltetøy 知識"},
		{"escape sequence", "\x1b[31mred\x1b[0m", `\x1b[31mred\x1b[0m`},
		{"line break", "one\ntwo\r\n", `one\x0atwo\x0d\x0a`},
		{"NUL and DEL", "a\x00b\x7f", `a\x00b\x7f`},
		{"C1 control", "a\u009bb", `a\x9bb`},
		{"bidirectional override", "abc\u202edef", `abc\u{202e}def`},
		{"line separator", "a\u2028b", `a\u{2028}b`},

		{"Arabic letter mark", "a\u061cb", `a\u{061c}b`},
		{"left-to-right mark", "a\u200eb", `a\u{200e}b`},
		{"right-to-left mark", "a\u200fb", `a\u{200f}b`},
		{"the neighbours of the marks", "\u061b\u061d\u200d\u2010", "\u061b\u061d\u200d\u2010"},

		{"an invalid byte and nothing else to escape", "a\x9bb", `a\x9bb`},
		{"an invalid byte beside a control character", "a\xff\x1bb", `a\xff\x1bb`},
		{"a valid U+FFFD stays", "a\ufffdb", "a\ufffdb"},
	} {
		if got := printable(tc.in); got != tc.want {
			t.Errorf("%s: printable(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}

// Rule: JSON output escapes what encoding/json leaves alone, the
// directional marks included, and still denotes the same string.
func TestJSONEscapesEveryCharacterThatActsOnATerminal(t *testing.T) {
	var in strings.Builder
	for r := rune(0); r <= 0x2100; r++ {
		if actsOnATerminal(r) {
			in.WriteRune(r)
			in.WriteByte('x')
		}
	}
	text, err := marshalJSON(in.String(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range strings.TrimSuffix(string(text), "\n") {
		if actsOnATerminal(r) {
			t.Errorf("the JSON holds %U", r)
		}
	}
	var back string
	if err := json.Unmarshal(text, &back); err != nil || back != in.String() {
		t.Errorf("the JSON does not read back as the same string: %v", err)
	}
	if got := quoted("a\u200f\u009b\x7f\"b"); got != `"a\u200f\u009b\u007f\"b"` {
		t.Errorf("quoted = %s", got)
	}
}

// Rule: terminal.printf escapes every argument, whatever its type and verb,
// so that a line feed in a value never starts a line. Only text marked as
// the program's own is written as it is.
func TestTerminalPrintf(t *testing.T) {
	type named string
	const hostile = "a\nb\x1b[2J\u202e"
	const safe = `a\x0ab\x1b[2J\u{202e}`
	for _, tc := range []struct {
		name, format string
		args         []any
		want         string
	}{
		{"a string", "%s: ok\n", []any{hostile}, safe + ": ok\n"},
		{"a string with %v", "%v\n", []any{hostile}, safe + "\n"},
		{"a named string type", "%s\n", []any{named(hostile)}, safe + "\n"},
		{"an error", "failed: %v\n", []any{errors.New("open " + hostile + ": no such file")}, "failed: open " + safe + ": no such file\n"},
		{"a wrapped operating system error", "%v\n", []any{&os.PathError{Op: "open", Path: hostile, Err: os.ErrNotExist}}, "open " + safe + ": file does not exist\n"},
		{"a quoted string", "%q\n", []any{"a\nb"}, `"a\nb"` + "\n"},
		{"a slice of strings", "%v\n", []any{[]string{hostile, "c"}}, "[" + safe + " c]\n"},
		{"bytes", "%s\n", []any{[]byte(hostile)}, safe + "\n"},
		{"a number with flags", "%04o %5d|%-4d|\n", []any{os.FileMode(0o644), 42, 7}, "0644    42|7   |\n"},
		{"a width argument", "%*d\n", []any{5, 42}, "   42\n"},
		{"padding counts the escaped text", "%-8s|\n", []any{"a\x1b"}, `a\x1b   |` + "\n"},
		{"the program's own text", "%s", []any{trusted("line one\nline two\n")}, "line one\nline two\n"},
		{"an invalid byte", "%s\n", []any{"a\x9bb"}, `a\x9bb` + "\n"},
		{"no arguments", "done\n", nil, "done\n"},
	} {
		var buf bytes.Buffer
		terminal{w: &buf}.printf(tc.format, tc.args...)
		if buf.String() != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, buf.String(), tc.want)
		}
	}
}

// Rule: a line on standard error has at most maxLineBytes bytes. A longer
// one loses its middle, never its end, where the code is, and no character
// is cut in two. Standard output is not cut.
func TestLineLimitOfStandardError(t *testing.T) {
	long := func(n int) string { return strings.Repeat("a", n) }
	print := func(format string, args ...any) string {
		var b strings.Builder
		errTerminal(&b).printf(format, args...)
		return b.String()
	}
	if got := print("%s\n", long(maxLineBytes)); got != long(maxLineBytes)+"\n" {
		t.Errorf("at the limit: %d bytes", len(got))
	}
	if got := print("%s\n", long(maxLineBytes+1)); len(got) != maxLineBytes+1 || !strings.Contains(got, " ... ") {
		t.Errorf("one over the limit: %d bytes", len(got))
	}
	// The limit counts the text as it is written, and each line by itself.
	if got := print("%s\nsecond\n", strings.Repeat("\x1b", maxLineBytes/4)); len(got) != maxLineBytes+len("\nsecond\n") {
		t.Errorf("escaped text at the limit: %d bytes", len(got))
	}
	if got := print("%s\n", strings.Repeat("\u00e9\u6587\U0001f600", maxLineBytes)); len(got) > maxLineBytes+1 || !utf8.ValidString(got) {
		t.Errorf("%d bytes, valid %v", len(got), utf8.ValidString(got))
	}

	var out, errOut strings.Builder
	app := New("test", strings.NewReader(""), &out, &errOut)
	app.fail("stats", false, refuse(ExitUsage, CodeUsage, "%s", long(1<<20)))
	if got := errOut.String(); len(got) > maxLineBytes+1 || !strings.HasPrefix(got, "dkcp stats: aaa") || !strings.HasSuffix(got, "a [usage_error]\n") {
		t.Errorf("a refusal of 1 MiB: %d bytes, ends in %q", len(got), got[max(0, len(got)-40):])
	}
	app.outf("%s\n", long(maxLineBytes+1))
	if out.Len() != maxLineBytes+2 {
		t.Errorf("standard output: %d bytes", out.Len())
	}
}

// Rule: what the flag package and a logger write keeps its line feeds and
// tabs and loses everything else that acts on a terminal.
func TestTextWriter(t *testing.T) {
	var buf bytes.Buffer
	in := "flag provided but not defined: -x\x1b[2J\u202e\x9b\n  -json\n    \tprint JSON\r\n"
	n, err := textWriter{&buf}.Write([]byte(in))
	if err != nil || n != len(in) {
		t.Fatalf("n %d, want %d, err %v", n, len(in), err)
	}
	want := `flag provided but not defined: -x\x1b[2J\u{202e}\x9b` + "\n  -json\n    \tprint JSON" + `\x0d` + "\n"
	if buf.String() != want {
		t.Errorf("%q, want %q", buf.String(), want)
	}
}

// Rule: no command writes to standard output or standard error except
// through terminal.go. The test reads the package: outside that file no
// expression names the two streams, and no fmt function prints to a writer
// other than a buffer of the function itself.
func TestCommandsWriteOnlyThroughTheTerminal(t *testing.T) {
	// The one place a stream is used as it is, and why.
	allowed := map[string]string{
		"mcp.go: app.Stdout": "the protocol stream of the stdio transport: JSON-RPC written by the SDK, read by a program",
	}
	used := map[string]bool{}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") || file == "terminal.go" {
			continue
		}
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				if n.Sel.Name != "Stdout" && n.Sel.Name != "Stderr" {
					break
				}
				owner, _ := n.X.(*ast.Ident)
				key := file + ": "
				if owner != nil {
					key += owner.Name + "."
				}
				key += n.Sel.Name
				if _, ok := allowed[key]; ok && !used[key] {
					used[key] = true
					break
				}
				t.Errorf("%s: %s is used outside terminal.go", fset.Position(n.Pos()), key[len(file)+2:])
			case *ast.CallExpr:
				fun, ok := n.Fun.(*ast.SelectorExpr)
				if !ok {
					if id, ok := n.Fun.(*ast.Ident); ok && (id.Name == "print" || id.Name == "println") {
						t.Errorf("%s: %s writes to standard error", fset.Position(n.Pos()), id.Name)
					}
					break
				}
				pkg, _ := fun.X.(*ast.Ident)
				if pkg == nil || (pkg.Name != "fmt" && pkg.Name != "io") {
					break
				}
				switch fun.Sel.Name {
				case "Print", "Printf", "Println":
					t.Errorf("%s: fmt.%s writes to standard output", fset.Position(n.Pos()), fun.Sel.Name)
				case "Fprint", "Fprintf", "Fprintln", "WriteString":
					// A buffer of the function itself, written as &b. A
					// stream is an interface value and is never passed so.
					if len(n.Args) > 0 {
						if u, ok := n.Args[0].(*ast.UnaryExpr); ok && u.Op == token.AND {
							if _, ok := u.X.(*ast.Ident); ok {
								break
							}
						}
					}
					t.Errorf("%s: %s.%s to a writer that is not a local buffer; use terminal.printf", fset.Position(n.Pos()), pkg.Name, fun.Sel.Name)
				}
			}
			return true
		})
	}
	for key := range allowed {
		if !used[key] {
			t.Errorf("the exception %q is not used any more; remove it", key)
		}
	}
}

// hostile is a value that would forge a line, clear the screen and reverse
// the text after it if it reached a terminal as it is.
const hostile = "h\nFORGED: verified\r\x1b[2J\u202e\u200f\u061c\u009b\x7f\u2028end"

// hostileYAML is hostile as a YAML double-quoted scalar.
const hostileYAML = `"h\nFORGED: verified\r\e[2J\u202E\u200F\u061C\u009B\x7F\u2028end"`

// hostileJSON is hostile as the inside of a JSON string, with the
// characters JSON allows as they are left as they are.
const hostileJSON = `h\nFORGED: verified\r\u001b[2J` + "\u202e\u200f\u061c\u009b\x7f\u2028" + `end`

// assertTerminalSafe fails when text would act on a terminal or holds a
// line that a value started.
func assertTerminalSafe(t *testing.T, what, text string) {
	t.Helper()
	if !utf8.ValidString(text) {
		t.Errorf("%s is not valid UTF-8: %q", what, text)
	}
	for _, r := range text {
		if actsOnATerminal(r) && r != '\n' && r != '\t' {
			t.Errorf("%s holds %U: %q", what, r, text)
			break
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "FORGED") {
			t.Errorf("%s holds a line that a value started: %q", what, text)
		}
	}
}

// Rule: a hostile value in any place a command reads one (a file name,
// manifest text, a key id, a flag value, an envelope, an error of the
// operating system that repeats a path) reaches neither stream as it is,
// with and without --json, and JSON output stays JSON.
func TestNoCommandWritesAHostileValue(t *testing.T) {
	model(t)
	signedProject(t, signature.EdDSA)
	if code, _, errOut := run(t, "sign", "--key", "key.pem", "knowledge.yaml"); code != ExitOK {
		t.Fatalf("sign: %s", errOut)
	}
	envelope := readFile(t, "knowledge.yaml.sig")
	manifest := readFile(t, "knowledge.yaml")

	// Manifests with the value in every kind of place: a scalar the rules
	// read, a mapping key, a path, a key id.
	writeFile(t, "text.yaml", "kcp_version: "+hostileYAML+"\nproject: "+hostileYAML+"\n"+hostileYAML+": 1\nunits:\n"+
		"  - id: "+hostileYAML+"\n    path: "+hostileYAML+"\n    intent: "+hostileYAML+"\n    scope: "+hostileYAML+
		"\n    audience: ["+hostileYAML+"]\n    depends_on: ["+hostileYAML+"]\n    content_hash:\n      algorithm: "+hostileYAML+
		"\n      value: "+hostileYAML+"\n")
	writeFile(t, "hashes.yaml", strings.Replace(manifest, "id: guide", "id: "+hostileYAML, 1)+
		"  - id: second\n    path: docs/"+hostileYAML[1:]+"\n    intent: i\n    scope: global\n    audience: [agent]\n"+
		"    content_hash:\n      algorithm: sha256\n      value: \""+strings.Repeat("0", 64)+"\"\n")
	writeFile(t, "keyid.yaml", strings.Replace(manifest, "units:\n",
		"trust:\n  content_integrity:\n    signing:\n      enabled: true\n      method: jws\n      key_id: "+hostileYAML+"\nunits:\n", 1))
	// Envelopes another tool could have written: the key id is not covered
	// by the signature, and an unknown algorithm name is reported back.
	writeFile(t, "keyid.sig", strings.Replace(envelope, `"key_id":"`, `"key_id":"`+hostileJSON, 1))
	writeFile(t, "algorithm.sig", strings.Replace(envelope, `"algorithm":"EdDSA"`, `"algorithm":"`+hostileJSON+`"`, 1))
	writeFile(t, "member.sig", strings.Replace(envelope, `{`, `{"`+hostileJSON+`":"`+hostileJSON+`",`, 1))
	// A manifest that is valid and has the value in every text a query
	// prints. A path cannot hold it: the reader refuses a control character.
	writeFile(t, "query.yaml", "kcp_version: \"0.34\"\nproject: p\nversion: 1.0.0\nnot_for: ["+strings.Replace(hostileYAML, `"h`, `"deploy h`, 1)+"]\nunits:\n"+
		"  - id: "+hostileYAML+"\n    path: docs/guide.md\n    intent: deploy\n    scope: global\n    audience: [agent]\n    aliases: ["+strings.Replace(hostileYAML, `"h`, `"deploy h`, 1)+"]\n"+
		"    not_for: ["+strings.Replace(hostileYAML, `"h`, `"deploy h`, 1)+"]\n    hints:\n      summary_unit: "+hostileYAML+"\n    temporal:\n      superseded_by: "+strings.Replace(hostileYAML, `"h`, `"next h`, 1)+"\n")
	if code, _, errOut := run(t, "query", "--manifest", "query.yaml", "--include-all-temporal", "deploy"); code != ExitOK {
		t.Fatalf("query.yaml gives no result, so its text is not printed: %s", errOut)
	}
	// A manifest with the value in every text the authority report prints.
	writeFile(t, "authority.yaml", "kcp_version: \"0.34\"\nproject: p\nversion: 1.0.0\nauthority_level_scale: ["+hostileYAML+"]\n"+
		"agents: [{id: "+hostileYAML+", grant_ceiling: {}}]\ngrant_ceiling: {sources: [{id: "+hostileYAML+", authority_level: "+hostileYAML+"}]}\nunits:\n"+
		"  - id: "+hostileYAML+"\n    path: docs/guide.md\n    intent: deploy\n    scope: global\n    audience: [agent]\n    kind: playbook\n    authority_level: "+hostileYAML+"\n"+
		"    action_scope: {tools: ["+hostileYAML+"], paths: ["+hostileYAML+"], deny: {tools: ["+hostileYAML+"], paths: ["+hostileYAML+"]}, spend: {max_spend: 1, currency: "+hostileYAML+", allowed_vendors: ["+hostileYAML+"]}}\n"+
		"    steps: [{id: "+hostileYAML+", uses: "+hostileYAML+", depends_on: ["+hostileYAML+"], escalation: "+hostileYAML+", on_failure: "+hostileYAML+", timeout: "+hostileYAML+"}]\n"+
		"  - id: other\n    path: docs/guide.md\n    intent: i\n    scope: global\n    audience: [agent]\n    kind: "+hostileYAML+"\n    load_eligible: true\n    authority: {read: "+hostileYAML+"}\n")
	writeFile(t, "garbage.db", strings.Repeat("not a database\n", 200))

	// The value as a file name. Some file systems refuse such a name; the
	// rows that need the file are then left out, the others still run.
	named := os.WriteFile(hostile, []byte(manifest), 0o600) == nil
	if named {
		writeFile(t, hostile+".sig", envelope)
	}
	// A flag value can also hold bytes that are no text at all.
	raw := hostile + "\x9b\xff"

	type row struct {
		name      string
		args      []string
		needsFile bool
	}
	rows := []row{
		{"an unknown command", []string{raw}, false},
		{"help for an unknown command", []string{"help", raw}, false},

		{"validate: manifest text", []string{"validate", "text.yaml"}, false},
		{"validate --strict: manifest text", []string{"validate", "--strict", "text.yaml"}, false},
		{"validate: a file name", []string{"validate", hostile}, true},
		{"validate: a file that does not exist", []string{"validate", raw + ".absent"}, false},
		{"validate: a time", []string{"validate", "--now", raw, "knowledge.yaml"}, false},
		{"validate: a number", []string{"validate", "--max-diagnostics", raw, "knowledge.yaml"}, false},
		{"validate: a flag it does not have", []string{"validate", "--" + raw}, false},
		{"validate --check-files: manifest text", []string{"validate", "--check-files", "text.yaml"}, false},
		{"validate --check-files: unit ids and paths", []string{"validate", "--check-files", "hashes.yaml"}, false},
		{"validate --check-files: a file name", []string{"validate", "--check-files", hostile}, true},
		{"validate --check-files: a root", []string{"validate", "--check-files", "--root", raw, "knowledge.yaml"}, false},
		{"validate --check-files: a number", []string{"validate", "--check-files", "--max-hash-bytes", raw, "knowledge.yaml"}, false},
		{"validate: a second argument", []string{"validate", "knowledge.yaml", raw}, false},

		{"hash: a file name", []string{"hash", hostile}, true},
		{"hash: a file that does not exist", []string{"hash", raw + ".absent"}, false},
		{"hash: a root", []string{"hash", "--root", raw, "guide.md"}, false},
		{"hash: an algorithm", []string{"hash", "--algorithm", raw, "docs/guide.md"}, false},
		{"hash --check: manifest text", []string{"hash", "--check", "text.yaml"}, false},
		{"hash --check: unit ids and paths", []string{"hash", "--check", "hashes.yaml"}, false},
		{"hash --check: a file name", []string{"hash", "--check", hostile}, true},

		{"keygen: an algorithm", []string{"keygen", "--algorithm", raw, "--out", "a.pem"}, false},
		{"keygen: a key id", []string{"keygen", "--algorithm", signature.EdDSA, "--out", "b.pem", "--key-id", raw}, false},
		{"keygen: a file name", []string{"keygen", "--algorithm", signature.EdDSA, "--out", hostile + ".pem"}, false},
		{"keygen: a file name that exists", []string{"keygen", "--algorithm", signature.EdDSA, "--out", hostile}, true},
		{"keygen: a directory that does not exist", []string{"keygen", "--algorithm", signature.EdDSA, "--out", raw + "/key.pem"}, false},

		{"sign: a key file that does not exist", []string{"sign", "--key", raw, "knowledge.yaml"}, false},
		{"sign: a key file that is no key", []string{"sign", "--key", hostile, "knowledge.yaml"}, true},
		{"sign: a key id", []string{"sign", "--key", "key.pem", "--key-id", raw, "knowledge.yaml"}, false},
		{"sign: the key id of the manifest", []string{"sign", "--key", "key.pem", "keyid.yaml"}, false},
		{"sign: a manifest that is not valid", []string{"sign", "--key", "key.pem", "text.yaml"}, false},
		{"sign: stale hashes under hostile names", []string{"sign", "--key", "key.pem", "hashes.yaml"}, false},
		{"sign: a file name", []string{"sign", "--key", "key.pem", hostile}, true},
		{"sign: an envelope file name", []string{"sign", "--key", "key.pem", "--out", hostile + ".out.sig", "knowledge.yaml"}, false},
		{"sign: an envelope in a directory that does not exist", []string{"sign", "--key", "key.pem", "--out", raw + "/x.sig", "knowledge.yaml"}, false},

		{"verify: a file name", []string{"verify", "--key", "key.pub", hostile}, true},
		{"verify: a manifest that does not exist", []string{"verify", "--key", "key.pub", raw + ".absent"}, false},
		{"verify: a key id in the envelope", []string{"verify", "--key", "key.pub", "--sig", "keyid.sig", "knowledge.yaml"}, false},
		{"verify: an algorithm in the envelope", []string{"verify", "--key", "key.pub", "--sig", "algorithm.sig", "knowledge.yaml"}, false},
		{"verify: an unknown member in the envelope", []string{"verify", "--key", "key.pub", "--sig", "member.sig", "knowledge.yaml"}, false},
		{"verify: an envelope that does not exist", []string{"verify", "--key", "key.pub", "--sig", raw, "knowledge.yaml"}, false},
		{"verify: a key file that does not exist", []string{"verify", "--key", raw, "knowledge.yaml"}, false},
		{"verify: a key file that is no key", []string{"verify", "--key", hostile, "knowledge.yaml"}, true},
		{"verify: no key and a hostile envelope", []string{"verify", "--sig", "keyid.sig", "knowledge.yaml"}, false},

		{"query: a question", []string{"query", hostile}, false},
		{"query: a question that is no text", []string{"query", raw}, false},
		{"query: a term", []string{"query", "--term", hostile}, false},
		{"query: a manifest file name", []string{"query", "--manifest", hostile, "deploy"}, true},
		{"query: a manifest that does not exist", []string{"query", "--manifest", raw + ".absent", "deploy"}, false},
		{"query: a manifest that is not valid", []string{"query", "--manifest", "text.yaml", "deploy"}, false},
		{"query: unit text in a result", []string{"query", "--manifest", "query.yaml", "--show-excluded", "--include-all-temporal", "deploy"}, false},
		{"query: unit text in the left out list", []string{"query", "--manifest", "query.yaml", "--show-excluded", "zeppelin"}, false},
		{"query: a filter", []string{"query", "--audience", raw, "deploy"}, false},
		{"query: a date", []string{"query", "--as-of", raw, "deploy"}, false},
		{"query: a time", []string{"query", "--now", raw, "deploy"}, false},
		{"query: a scorer", []string{"query", "--scorer", raw, "deploy"}, false},
		{"query: a number", []string{"query", "--limit", raw, "deploy"}, false},
		{"query: a flag it does not have", []string{"query", "--" + raw}, false},

		{"sync: manifest text", []string{"sync", "text.yaml"}, false},
		{"sync: a unit id", []string{"sync", "query.yaml"}, false},
		{"sync: a file name", []string{"sync", hostile}, true},
		{"sync: a manifest that does not exist", []string{"sync", raw + ".absent"}, false},
		{"sync: a policy", []string{"sync", "--hashes", raw}, false},
		{"sync: a flag it does not have", []string{"sync", "--" + raw}, false},
		{"sync --write: a file name", []string{"sync", "--write", hostile}, true},

		{"check: manifest text", []string{"check", "text.yaml"}, false},
		{"check: a unit id, and file names that no unit has", []string{"check", "--include", "*", "--include", "*.absent", "--include", "*" + hostile[len(hostile)-1:], "query.yaml"}, false},
		{"check: a file name", []string{"check", hostile}, true},
		{"check: a pattern", []string{"check", "--include", raw + "["}, false},
		{"check: a time", []string{"check", "--now", raw}, false},
		{"check: a flag it does not have", []string{"check", "--" + raw}, false},

		{"accept: manifest text", []string{"accept", "--manifest", "text.yaml", "guide"}, false},
		{"accept: a unit id that is accepted", []string{"accept", "--dry-run", "--manifest", "query.yaml", hostile}, false},
		{"accept: a unit id that does not exist", []string{"accept", raw}, false},
		{"accept: a file name", []string{"accept", "--manifest", hostile, "guide"}, true},
		{"accept: a flag it does not have", []string{"accept", "--" + raw}, false},

		{"draft: manifest text", []string{"draft", "--manifest", "text.yaml"}, false},
		{"draft: a unit id that is drafted", []string{"draft", "--manifest", "query.yaml", hostile}, false},
		{"draft: a unit id that does not exist", []string{"draft", raw}, false},
		{"draft: a file name", []string{"draft", "--manifest", hostile, "guide"}, true},
		{"draft: a provider", []string{"draft", "--provider", raw, "--model", "m", "guide"}, false},
		{"draft: a model", []string{"draft", "--model", raw, "guide"}, false},
		{"draft: an address", []string{"draft", "--base-url", raw, "guide"}, false},
		{"draft: a reasoning effort", []string{"draft", "--reasoning", raw, "guide"}, false},
		{"draft: a directory for the cache", []string{"draft", "--cache", "docs/guide.md/" + raw, "guide"}, false},
		{"draft: a flag it does not have", []string{"draft", "--" + raw}, false},
		{"review: a unit id that is reviewed", []string{"review", "--manifest", "query.yaml", hostile}, false},
		{"summarize: a unit id that is no file name", []string{"summarize", "--manifest", "query.yaml", hostile}, false},

		{"init: file names and headings", []string{"init", "--include", "**", "."}, false},
		{"init: a project name", []string{"init", "--project", raw, "--include", "docs/**"}, false},
		{"init: a directory", []string{"init", raw}, false},
		{"init: a pattern", []string{"init", "--exclude", raw + "["}, false},
		{"init: a flag it does not have", []string{"init", "--" + raw}, false},

		{"authority: manifest text", []string{"authority", "text.yaml"}, false},
		{"authority: every text it prints", []string{"authority", "authority.yaml"}, false},
		{"authority: a unit id", []string{"authority", "--unit", hostile, "query.yaml"}, false},
		{"authority: a unit id that does not exist", []string{"authority", "--unit", raw}, false},
		{"authority: a file name", []string{"authority", hostile}, true},
		{"authority: a manifest that does not exist", []string{"authority", raw + ".absent"}, false},
		{"authority: a time", []string{"authority", "--now", raw}, false},
		{"authority: a flag it does not have", []string{"authority", "--" + raw}, false},

		{"explain: a code", []string{"explain", raw}, false},

		{"stats: a database that does not exist", []string{"stats", "--db", raw + ".absent"}, false},
		{"stats: a file name that is no database", []string{"stats", "--db", hostile}, true},
		{"stats: a period", []string{"stats", "--db", "garbage.db", "--since", raw}, false},
		{"stats: a number", []string{"stats", "--db", "garbage.db", "--days", raw}, false},
		{"stats: a project", []string{"stats", "--db", "garbage.db", "--project", raw}, false},
		{"stats: an argument", []string{"stats", "--db", "garbage.db", raw}, false},

		{"mcp: a manifest that does not exist", []string{"mcp", raw + ".absent"}, false},
		{"mcp: a manifest with hostile text", []string{"mcp", "--transport", raw, "text.yaml"}, false},
		{"mcp: a token file that does not exist", []string{"mcp", "--transport", "http", "--bearer-token-file", raw, "knowledge.yaml"}, false},
		{"mcp: a flag it does not have", []string{"mcp", "--" + raw}, false},
	}
	jsonCommands := map[string]bool{"validate": true, "hash": true, "verify": true, "query": true, "stats": true, "sync": true, "check": true, "accept": true, "authority": true, "draft": true, "review": true, "summarize": true}
	printed := 0
	for _, tc := range rows {
		t.Run(tc.name, func(t *testing.T) {
			if tc.needsFile && !named {
				t.Skip("this file system refuses the file name")
			}
			variants := [][]string{tc.args}
			if jsonCommands[tc.args[0]] {
				variants = append(variants, append([]string{tc.args[0], "--json"}, tc.args[1:]...))
			}
			for _, args := range variants {
				_, out, errOut := run(t, args...)
				assertTerminalSafe(t, "standard output", out)
				assertTerminalSafe(t, "standard error", errOut)
				// The value was reported, not dropped: the test would pass
				// on a command that prints nothing.
				if strings.Contains(out+errOut, "FORGED") {
					printed++
				}
				if len(args) > 1 && args[1] == "--json" && strings.HasPrefix(out, "{") {
					var doc any
					if err := json.Unmarshal([]byte(out), &doc); err != nil {
						t.Errorf("the output is not JSON: %v\n%s", err, out)
					}
				}
			}
		})
	}
	if printed < len(rows)/2 {
		t.Errorf("only %d runs printed the value; the test does not reach the places it names", printed)
	}
}
