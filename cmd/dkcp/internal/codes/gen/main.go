// Command gen writes the list of dkcp's stable codes: table_gen.go in the
// package codes, which the explain command prints from, and
// docs/diagnostics.md at the root of the repository.
//
// It reads the Go source of the packages that declare codes and takes each
// code, its severity and its meaning from the doc comment of the constant.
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
)

// source is one package whose constants declare codes.
type source struct {
	// dir is the package directory relative to the root of the repository.
	dir string
	// title and about head the package's section of the document.
	title, about string
	// severities says the package's codes are diagnostics, so every one of
	// them must have a severity.
	severities bool
}

// sources are the packages read, in the order of the document. The author
// module is not here: no command prints its codes yet.
var sources = []source{
	{dir: "diag", title: "Reading and validating a manifest", severities: true,
		about: "The diagnostics of `dkcp validate`, from the packages `document`, `manifest` and `validate`."},
	{dir: "integrity", title: "Content hashes",
		about: "Why a `content_hash` could not be computed or did not verify: `dkcp hash` and `dkcp sign`."},
	{dir: "signature", title: "Signature envelopes and keys",
		about: "Why an envelope is malformed, a signature did not verify, or a key or a signing request was refused: `dkcp keygen`, `dkcp sign` and `dkcp verify`."},
	{dir: "cmd/dkcp/internal/cli", title: "The commands",
		about: "Refusals and warnings of the commands themselves."},
	{dir: "governance", title: "Governance",
		about: "Reasons for the decisions of the `governance` package. No command prints them yet."},
	{dir: "temporal", title: "Validity windows",
		about: "The `temporal` package. No command prints its code yet."},
	{dir: "federation/netguard", title: "Remote addresses and fetches",
		about: "Why an address or a fetch is refused. No command fetches yet."},
	{dir: "cmd/dkcp/internal/mcpserver", title: "The MCP server",
		about: "Refusals and warnings of `dkcp mcp`, in a tool result, an HTTP response or a start error."},
}

// severityNotInComment gives the severity of a diag code whose doc comment
// does not state one. The generator fails when an entry here is no longer
// needed, so the table shrinks as the comments are completed.
var severityNotInComment = map[string]string{
	// manifest/path.go reports it as an error, like the other path codes.
	"path_percent_encoded": "error",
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
	used := map[string]bool{}
	for _, src := range sources {
		entries, err := readPackage(root, src, used)
		if err != nil {
			return nil, err
		}
		if len(entries) == 0 {
			return nil, fmt.Errorf("%s declares no code: the package moved, or its constants were renamed", src.dir)
		}
		all = append(all, entries...)
	}
	for code := range severityNotInComment {
		if !used[code] {
			return nil, fmt.Errorf("severityNotInComment has an entry for %q that is not needed: remove it", code)
		}
	}
	table, err := tableSource(all)
	if err != nil {
		return nil, err
	}
	return map[string][]byte{tableFile: table, documentFile: []byte(document(all))}, nil
}

// readPackage returns the codes that the package in src.dir declares, in
// the order of its files and of the declarations in each. It records in
// used every entry of severityNotInComment it needed.
func readPackage(root string, src source, used map[string]bool) ([]codes.Entry, error) {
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
			if e.Severity == "" && src.severities {
				sev, ok := severityNotInComment[e.Code]
				if !ok {
					return nil, fmt.Errorf("%s: the doc comment of %s states no severity", src.dir, e.Name)
				}
				e.Severity = sev
				used[e.Code] = true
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
var codeName = regexp.MustCompile(`^(Code|Reason|Warn|Hint)[A-Z]`)

// readFile returns the codes declared in one file: every string constant
// of the type Code or Reason, and every untyped string constant whose name
// starts with Code, Reason, Warn or Hint.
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
			case typeName == "Code" || typeName == "Reason":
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
	b.WriteString("# Codes\n\n")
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
