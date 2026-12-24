// Command gen writes the list of dkcp's stable codes: table_gen.go in the
// package codes, which the explain command prints from, and
// docs/diagnostics.md at the root of the repository.
//
// It reads the Go source of the packages that declare codes and takes each
// code and its meaning from the doc comment of the constant. The severity
// of a diagnostic comes from the table of package diag, the one the
// validator uses; a doc comment that states another is an error here.
// Nothing is listed by hand, so the list cannot drift from the code.
//
// Run it with "go generate ./..." in cmd/dkcp.
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/descoped/dkcp/cmd/dkcp/internal/codes"
	"github.com/descoped/dkcp/diag"
)

// source is one package whose constants declare codes.
type source struct {
	// dir is the package directory relative to the root of the repository.
	dir string
	// title and about head the package's section of the document.
	title, about string
	// severity, when set, gives the severity of each code of the package
	// and whether strict validation raises it. The package's codes are then
	// diagnostics: every one must be known to it, and a doc comment that
	// states a severity must state the same.
	severity func(code string) (severity string, strict, known bool)
}

// diagSeverity reads the table of package diag.
func diagSeverity(code string) (severity string, strict, known bool) {
	s, known := diag.DefaultSeverity(diag.Code(code))
	return s.String(), diag.RaisedByStrict(diag.Code(code)), known
}

// sources are the packages read, in the order of the document.
var sources = []source{
	{dir: "diag", title: "Reading and validating a manifest", severity: diagSeverity,
		about: "The diagnostics of `dkcp validate`, from the packages `document`, `manifest` and `validate`, and those of `dkcp sync`, `dkcp check`, `dkcp accept`, `dkcp draft`, `dkcp review`, `dkcp summarize`, `dkcp eval`, `dkcp eval generate`, `dkcp tune` and `dkcp index`, from the packages `sync`, `drift` and `eval`."},
	{dir: "integrity", title: "Content hashes",
		about: "Why a `content_hash` could not be computed or did not verify: `dkcp hash` and `dkcp sign`."},
	{dir: "signature", title: "Signature envelopes and keys",
		about: "Why an envelope is malformed, a signature did not verify, or a key or a signing request was refused: `dkcp keygen`, `dkcp sign` and `dkcp verify`."},
	{dir: "cmd/dkcp/internal/cli", title: "The commands",
		about: "Refusals and warnings of the commands themselves."},
	{dir: "cmd/dkcp/internal/composed", title: "The composition of a manifest",
		about: "Why the directory tree that a manifest and its includes are read from cannot be used: every command with `--root`. The codes of a composition are in the first list."},
	{dir: "cmd/dkcp/internal/terms", title: "Search terms",
		about: "Why a question or a list of terms is refused before it reaches the query engine: `dkcp query`, `dkcp eval` and `dkcp mcp`."},
	{dir: "trust", title: "Trust",
		about: "Why an allowlist was refused, why a manifest has its trust tier, and why a unit was not served: `dkcp render` and `dkcp mcp`."},
	{dir: "render", title: "The trusted render",
		about: "Why a value is not in the output of `dkcp render`: the reasons of its `sanitization.dropped` and `sanitization.quarantined`. Its refusals, and the reasons that make a unit a pointer, are in the first list."},
	{dir: "governance", title: "Governance",
		about: "Reasons for the decisions of the `governance` package: `dkcp authority`. The codes about one attempt, one purchase, one level or a run belong to a runtime, and no command prints them."},
	{dir: "authority", title: "Authority of a manifest",
		about: "What `dkcp authority` reports beside the codes of the `governance` package."},
	{dir: "query", title: "Queries",
		about: "Why the `query` package refuses a request, leaves a unit out, or matched it: `dkcp query`. Its warnings are in the first list."},
	{dir: "sync", title: "Computed fields",
		about: "Why `dkcp sync`, `dkcp accept`, `dkcp draft`, `dkcp review`, `dkcp summarize` or `dkcp tune` changes a field. Its refusals and warnings are in the first list."},
	{dir: "author", title: "Calls to a model",
		about: "Why a unit was not sent to a model, why its answer was refused, and why a call failed: `dkcp draft`, `dkcp review`, `dkcp summarize`, `dkcp eval generate`, `dkcp tune` and `dkcp index`. The codes of an index and of a call are also those of `--scorer hybrid`."},
	{dir: "scaffold", title: "Scaffolds",
		about: "Why `dkcp init` leaves a file out or has no manifest to give, and why the scan of `dkcp check` failed."},
	{dir: "yamledit", title: "Edits of a YAML file",
		about: "Why the `yamledit` package refuses a file or an edit. The commands that write a manifest name them in the message of `sync_not_editable`."},
	{dir: "temporal", title: "Validity windows",
		about: "The `temporal` package. No command prints its code yet."},
	{dir: "federation", title: "Federation",
		about: "The state each declared source ends in, the state of its signature file, and the cause of a refusal: `dkcp federation`, the warnings of `dkcp query --federation-scope declared`, and the warnings and the `refusal` of `dkcp mcp --federation-scope declared`."},
	{dir: "federation/netguard", title: "Remote addresses and fetches",
		about: "Why an address or a fetch is refused, as the cause of a state of `dkcp federation --fetch`."},
	{dir: "cmd/dkcp/internal/mcpserver", title: "The MCP server",
		about: "Refusals and warnings of `dkcp mcp`, in a tool result, an HTTP response or a start error."},
	{dir: "cmd/dkcp/internal/catalog", title: "The catalog of the MCP server",
		about: "Why `dkcp mcp` does not open a manifest, and what it warns of when it opens or serves one."},
	{dir: "cmd/dkcp/internal/usage", title: "The usage log",
		about: "Why the usage database cannot be read or written, or an event is not recorded: `dkcp stats`, and the usage log of `dkcp mcp` and `dkcp render`."},
	{dir: "cmd/dkcp/internal/truststate", title: "The state of the rollback check",
		about: "Why no manifest is judged when the rollback check is on: `dkcp render` and `dkcp mcp` with `--rollback-check`. The reason of an older manifest is `rollback_suspected`, in the list Trust."},
}

const (
	tableFile    = "cmd/dkcp/internal/codes/table_gen.go"
	documentFile = "docs/diagnostics.md"
)

func main() {
	root, err := repositoryRoot()
	if err == nil {
		var files map[string][]byte
		if files, err = generate(root); err == nil {
			for name, content := range files {
				if err = os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), content, 0o644); err != nil {
					break
				}
			}
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

// repositoryRoot walks up from the working directory to the directory that
// holds the core module: the one with a go.mod and the diag package.
func repositoryRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "diag", "codes.go")); err == nil {
			if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
				return dir, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("the root of the repository was not found above the working directory")
		}
		dir = parent
	}
}

// generate returns the content of the two generated files, by their path
// relative to the root of the repository, with forward slashes.
func generate(root string) (map[string][]byte, error) {
	var all []codes.Entry
	for _, src := range sources {
		entries, err := readPackage(root, src)
		if err != nil {
			return nil, err
		}
		if len(entries) == 0 {
			return nil, fmt.Errorf("%s declares no code: the package moved, or its constants were renamed", src.dir)
		}
		all = append(all, entries...)
	}
	table, err := tableSource(all)
	if err != nil {
		return nil, err
	}
	return map[string][]byte{tableFile: table, documentFile: []byte(document(all))}, nil
}

// readPackage returns the codes that the package in src.dir declares, in
// the order of its files and of the declarations in each.
func readPackage(root string, src source) ([]codes.Entry, error) {
	names, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(src.dir), "*.go"))
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	var entries []codes.Entry
	seen := map[string]string{}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, name, nil, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		for _, e := range readFile(file) {
			e.Package = src.dir
			if src.severity != nil {
				severity, strict, known := src.severity(e.Code)
				if !known {
					return nil, fmt.Errorf("%s: %s has no severity in the package's table", src.dir, e.Name)
				}
				if e.Severity != "" && (e.Severity != severity || e.Strict != strict) {
					return nil, fmt.Errorf("%s: the doc comment of %s says %q (strict: %v), the package's table says %q (strict: %v)",
						src.dir, e.Name, e.Severity, e.Strict, severity, strict)
				}
				e.Severity, e.Strict = severity, strict
			}
			if other, dup := seen[e.Code]; dup {
				return nil, fmt.Errorf("%s: %s and %s declare the same code %q", src.dir, other, e.Name, e.Code)
			}
			seen[e.Code] = e.Name
			entries = append(entries, e)
		}
	}
	return entries, nil
}

// codeName matches the name of a constant that holds a code in a package
// whose codes are untyped strings.
var codeName = regexp.MustCompile(`^(Code|Reason|Warn|Warning|Hint|Excluded|Cause)[A-Z]`)

// readFile returns the codes declared in one file: every string constant
// of the type Code, Reason, State or SignatureState, and every untyped
// string constant whose name starts with Code, Reason, Warn, Warning, Hint,
// Excluded or Cause.
func readFile(file *ast.File) []codes.Entry {
	var entries []codes.Entry
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		// A long const block is divided by comments that stand alone, such
		// as "Units (SPEC §4).". Each one heads the constants after it.
		docs := map[*ast.CommentGroup]bool{}
		for _, spec := range gen.Specs {
			if vs, ok := spec.(*ast.ValueSpec); ok && vs.Doc != nil {
				docs[vs.Doc] = true
			}
		}
		var headings []*ast.CommentGroup
		for _, group := range file.Comments {
			if group.Pos() > gen.Pos() && group.End() < gen.End() && !docs[group] {
				headings = append(headings, group)
			}
		}
		declHeading := ""
		if gen.Doc != nil {
			declHeading = oneLine(gen.Doc.Text())
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok || len(vs.Names) != 1 || len(vs.Values) != 1 {
				continue
			}
			lit, ok := vs.Values[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				continue
			}
			name := vs.Names[0].Name
			typeName := ""
			if ident, ok := vs.Type.(*ast.Ident); ok {
				typeName = ident.Name
			}
			switch {
			case typeName == "Code" || typeName == "Reason" || typeName == "State" || typeName == "SignatureState":
			case typeName == "" && codeName.MatchString(name):
			default:
				continue
			}
			code, err := strconv.Unquote(lit.Value)
			if err != nil || code == "" {
				continue
			}
			heading := declHeading
			for _, group := range headings {
				if group.End() < vs.Pos() {
					heading = oneLine(group.Text())
				}
			}
			doc := vs.Doc.Text()
			if !gen.Lparen.IsValid() {
				// A constant declared alone has its comment on the
				// declaration, and no group to take a heading from.
				doc, heading = gen.Doc.Text(), ""
			}
			entries = append(entries, describe(name, code, doc, heading))
		}
	}
	return entries
}

var (
	// docForm matches "Name: text" and "Name (severity): text".
	docForm = regexp.MustCompile(`^(\w+)(?: \(([^)]*)\))?: (.*)$`)
	// meansForm matches "Name means text" and "Name is the code of text",
	// the other ways a package words the comment of a code.
	meansForm = regexp.MustCompile(`^(\w+) (?:means|is the code of) (.*)$`)
	// section and line references to the specification, KCP RFCs with
	// their four digits, and findings of docs/spec-findings.md.
	refForms = []*regexp.Regexp{
		regexp.MustCompile(`SPEC(?:\.md)? §[0-9][0-9a-z.]*(?:(?:, | to | and )§[0-9][0-9a-z.]*)*`),
		regexp.MustCompile(`SPEC\.md:[0-9]+(?:-[0-9]+)?`),
		regexp.MustCompile(`RFC-[0-9]{4}(?: §[0-9][0-9.]*)?`),
		regexp.MustCompile(`finding [A-Z]{1,2}[0-9]+`),
	}
)

// describe builds the entry of one constant from its doc comment and the
// heading of its group.
func describe(name, code, doc, heading string) codes.Entry {
	e := codes.Entry{Code: code, Name: name, Text: oneLine(doc)}
	note := ""
	if m := docForm.FindStringSubmatch(e.Text); m != nil && m[1] == name {
		note, e.Text = m[2], m[3]
	} else if m := meansForm.FindStringSubmatch(e.Text); m != nil && m[1] == name {
		e.Text = m[2]
	}
	// A severity is stated for the constant, or once for its whole group
	// ("All are errors.", "(all warnings)").
	switch {
	case note != "":
		words := strings.Split(note, ", ")
		e.Severity = words[0]
		e.Strict = len(words) == 2 && words[1] == "strict"
	case strings.Contains(heading, "All are errors"):
		e.Severity = "error"
	case strings.Contains(heading, "all warnings"):
		e.Severity = "warning"
	case strings.HasPrefix(name, "Warn"):
		e.Severity = "warning"
	case strings.HasPrefix(name, "Hint"):
		e.Severity = "hint"
	}
	e.Text = upperFirst(e.Text)
	e.Refs = references(e.Text)
	if len(e.Refs) == 0 {
		// The heading of a group names the section its rules come from.
		e.Refs = references(heading)
	}
	return e
}

// references returns the citations in text, in the order written.
func references(text string) []string {
	type found struct {
		at  int
		ref string
	}
	var all []found
	for _, form := range refForms {
		for _, loc := range form.FindAllStringIndex(text, -1) {
			all = append(all, found{loc[0], strings.TrimRight(text[loc[0]:loc[1]], ".")})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].at < all[j].at })
	var refs []string
	for _, f := range all {
		ref := strings.Replace(f.ref, "SPEC.md §", "SPEC §", 1)
		if len(refs) == 0 || refs[len(refs)-1] != ref {
			refs = append(refs, ref)
		}
	}
	return refs
}

// upperFirst starts the text with a capital letter: a doc comment continues
// the sentence its constant's name begins, and an entry stands alone.
//
// A first word that is the name of a field, such as content_hash.value, is
// left as it is written.
func upperFirst(text string) string {
	word, _, _ := strings.Cut(text, " ")
	if text == "" || text[0] < 'a' || text[0] > 'z' || strings.ContainsAny(word, "_.") {
		return text
	}
	return string(text[0]-'a'+'A') + text[1:]
}

// oneLine joins the lines of a comment.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

var validSeverity = map[string]bool{"": true, "error": true, "warning": true, "info": true, "hint": true}

// tableSource returns table_gen.go.
func tableSource(entries []codes.Entry) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("// Code generated by go generate; DO NOT EDIT.\n// The source is the doc comments of the constants that declare the codes.\n\n")
	b.WriteString("package codes\n\nvar table = []Entry{\n")
	for _, e := range entries {
		if !validSeverity[e.Severity] {
			return nil, fmt.Errorf("%s: %s has the severity %q, which is not one", e.Package, e.Name, e.Severity)
		}
		fmt.Fprintf(&b, "\t{Code: %q, Package: %q, Name: %q", e.Code, e.Package, e.Name)
		if e.Severity != "" {
			fmt.Fprintf(&b, ", Severity: %q", e.Severity)
		}
		if e.Strict {
			b.WriteString(", Strict: true")
		}
		fmt.Fprintf(&b, ",\n\t\tText: %q", e.Text)
		if len(e.Refs) > 0 {
			fmt.Fprintf(&b, ",\n\t\tRefs: %#v", e.Refs)
		}
		b.WriteString("},\n")
	}
	b.WriteString("}\n")
	return format.Source(b.Bytes())
}

// document returns docs/diagnostics.md.
func document(entries []codes.Entry) string {
	var b strings.Builder
	// The front matter is for the website, which shows this file as a page.
	b.WriteString("---\ntitle: \"Diagnostic codes\"\ndescription: \"Every diagnostic, refusal and warning code of dkcp, " +
		"with its severity and meaning.\"\norder: 40\n---\n\n")
	b.WriteString("# Diagnostic codes\n\n")
	b.WriteString("<!-- Generated by `go generate ./...` in cmd/dkcp, from the doc comments of the constants. Do not edit. -->\n\n")
	b.WriteString("Every diagnostic, refusal and warning of dkcp carries a code. A code never changes once released; the message\n")
	b.WriteString("beside it may. Tests, CI scripts and other programs match the code.\n\n")
	b.WriteString("`dkcp explain <code>` prints the entry of one code.\n\n")
	b.WriteString("- **Severity** is `error` (the manifest is invalid), `warning` (the author should fix it; the manifest is valid),\n")
	b.WriteString("  `info` (a default was applied or a recovery was made) or `hint` (a likely cause). A warning marked \"error with\n")
	b.WriteString("  `--strict`\" is raised by `dkcp validate --strict`. A dash marks a code that is the reason of a refusal or of a\n")
	b.WriteString("  decision and has no severity.\n")
	b.WriteString("- **See** is what the declaration cites: a section or a line of `SPEC.md` at tag `v0.34.0`, a KCP RFC, or a finding\n")
	b.WriteString("  in [`spec-findings.md`](spec-findings.md).\n")
	b.WriteString("- Two packages may use one word for the same thing; such a code is listed under each.\n\n")
	fmt.Fprintf(&b, "%d codes in %d packages.\n", len(entries), len(sources))
	for _, src := range sources {
		fmt.Fprintf(&b, "\n## %s\n\n%s Declared in `%s`.\n\n", src.title, src.about, src.dir)
		b.WriteString("| Code | Severity | Meaning | See |\n|---|---|---|---|\n")
		for _, e := range entries {
			if e.Package != src.dir {
				continue
			}
			fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", e.Code, cell(e.SeverityText()), cell(e.Text), cell(strings.Join(e.Refs, "; ")))
		}
	}
	return b.String()
}

// cell makes text safe for a table cell.
func cell(text string) string {
	text = strings.ReplaceAll(text, "|", `\|`)
	text = strings.ReplaceAll(text, "<", "&lt;")
	return strings.ReplaceAll(text, "error with --strict", "error with `--strict`")
}
