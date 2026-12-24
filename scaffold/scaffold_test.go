package scaffold_test

import (
	"context"
	"errors"
	"flag"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/scaffold"
	"github.com/descoped/dkcp/sync"
	"github.com/descoped/dkcp/validate"
)

var update = flag.Bool("update-golden", false, "write the golden files")

var now = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)

// tree is a directory to create: a path to its content. Content that starts
// with "-> " is the target of a symbolic link.
type tree map[string]string

func (tr tree) build(t testing.TB) *os.Root {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "root")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(tr))
	for name := range tr {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if target, ok := strings.CutPrefix(tr[name], "-> "); ok {
			if err := os.Symlink(filepath.FromSlash(target), p); err != nil {
				t.Skipf("cannot create a symbolic link here: %v", err)
			}
			continue
		}
		if err := os.WriteFile(p, []byte(tr[name]), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}

func codeOf(err error) scaffold.Code {
	var e *scaffold.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// project is a tree with a case of every rule of the scan.
var project = tree{
	"README.md":                  "# The Tool\n\nSee [the guide](docs/guide.md) and [the API](api/openapi.yaml).\n",
	"AGENTS.md":                  "# How to work here\n\n[readme](README.md)\n",
	"llms.txt":                   "# The Tool\n",
	"notes.txt":                  "not asked for\n",
	"main.go":                    "package main\n",
	"docs/guide.md":              "How do I deploy?\n====\n\n[back](../README.md) [faq](faq.md#one) [img](logo.png)\n",
	"docs/faq.md":                "no heading\n",
	"docs/logo.png":              "\x89PNG",
	"docs/data/prices.csv":       "a,b\n",
	"docs/data/order.json":       `{"$schema": "https://json-schema.org/draft/2020-12/schema", "title": "Order"}`,
	"docs/link.md":               "-> ../../outside",
	"docs/.draft/x.md":           "# hidden\n",
	"docs/build/x.md":            "# output\n",
	"docs/part/knowledge.yaml":   "project: part\n",
	"docs/part/x.md":             "# elsewhere\n",
	"api/openapi.yaml":           "openapi: 3.1.0\ninfo: {title: Orders API, version: 1.0.0}\n",
	"node_modules/p/openapi.yml": "openapi: 3.1.0\n",
	"src/deep/README.md":         "# not asked for\n",
	"knowledge.yaml":             "the manifest\n",
	"knowledge.yaml.sig":         "{}\n",
}

func scan(t *testing.T, root *os.Root, opts scaffold.ScanOptions) (files, skipped string) {
	t.Helper()
	found, err := scaffold.Scan(context.Background(), root, opts)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range found.Skipped {
		out = append(out, s.Path+":"+string(s.Reason))
	}
	return strings.Join(found.Files, " "), strings.Join(out, " ")
}

// Rule: the default patterns find documents and API descriptions, and what
// a pattern could have found and was left out is reported with a reason.
func TestScanDefaults(t *testing.T) {
	files, skipped := scan(t, project.build(t), scaffold.ScanOptions{})
	if want := "AGENTS.md README.md api/openapi.yaml docs/data/order.json docs/data/prices.csv docs/faq.md docs/guide.md llms.txt"; files != want {
		t.Errorf("found   %s\nwant    %s", files, want)
	}
	want := "docs/build:directory_excluded docs/link.md:not_a_regular_file docs/logo.png:file_type_unknown docs/part:nested_manifest node_modules:directory_excluded"
	if skipped != want {
		t.Errorf("skipped %s\nwant    %s", skipped, want)
	}
}

// Rule: a nested manifest is found by the default name and by the name the
// manifest in the root has.
func TestScanNestedManifestNames(t *testing.T) {
	root := tree{
		"kcp.yaml": "the manifest\n", "docs/a.md": "# a\n",
		"docs/one/kcp.yaml": "project: one\n", "docs/one/x.md": "# x\n",
		"docs/two/knowledge.yaml": "project: two\n", "docs/two/x.md": "# x\n",
	}.build(t)
	files, skipped := scan(t, root, scaffold.ScanOptions{Manifest: "kcp.yaml"})
	if files != "docs/a.md" || skipped != "docs/one:nested_manifest docs/two:nested_manifest" {
		t.Errorf("found %s, skipped %s", files, skipped)
	}
}

func TestScanPatterns(t *testing.T) {
	root := project.build(t)
	for _, tc := range []struct {
		name, include, exclude, files, skipped string
	}{
		{"include replaces the defaults", "notes.txt", "", "notes.txt", ""},
		{"a pattern that names a hidden directory", "docs/.draft/*.md", "", "docs/.draft/x.md", ""},
		{"a pattern that names an excluded directory", "docs/build/**", "", "docs/build/x.md", ""},
		{"a wildcard does not name one", "docs/*/x.md", "", "", "docs/build:directory_excluded docs/part:nested_manifest"},
		{"a type asked for by its ending", "docs/*.png", "", "docs/logo.png", ""},
		{"any file is only documents", "*", "", "AGENTS.md README.md llms.txt notes.txt", "main.go:file_type_unknown"},
		{"exclude a file", "*.md", "AGENTS.md", "README.md", ""},
		{"exclude a directory", "", "docs", "AGENTS.md README.md api/openapi.yaml llms.txt", "node_modules:directory_excluded"},
		{"exclude wins and is not reported", "docs/**", "docs/data/ **/*.png docs/link.md docs/build docs/part", "docs/faq.md docs/guide.md", ""},
		{"the manifest is never found", "knowledge.*", "", "", ""},
		{"nothing", "gone/**", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files, skipped := scan(t, root, scaffold.ScanOptions{Include: strings.Fields(tc.include), Exclude: strings.Fields(tc.exclude)})
			if files != tc.files || skipped != tc.skipped {
				t.Errorf("found   %s\nwant    %s\nskipped %s\nwant    %s", files, tc.files, skipped, tc.skipped)
			}
		})
	}
	for _, opts := range []scaffold.ScanOptions{{Include: []string{"["}}, {Exclude: []string{"../x"}}} {
		if _, err := scaffold.Scan(context.Background(), root, opts); codeOf(err) != scaffold.CodePatternInvalid {
			t.Errorf("%v: %v", opts, err)
		}
	}
}

// Rule: a name that cannot be shown as it is does not become a unit path.
func TestScanNames(t *testing.T) {
	names := tree{"docs/a b.md": "", "docs/x\u202ey.md": "", "docs/é.md": ""}
	want := "docs/x\u202ey.md:name_not_usable"
	if runtime.GOOS != "windows" {
		names["docs/what?.md"] = ""
		want = "docs/what?.md:name_not_usable " + want
	}
	root := names.build(t)
	files, skipped := scan(t, root, scaffold.ScanOptions{})
	if files != "docs/a b.md docs/é.md" || skipped != want {
		t.Errorf("%q, %q", files, skipped)
	}
}

// Rule: a scan that reaches a limit has no result.
func TestScanLimits(t *testing.T) {
	root := tree{"docs/a/b/c.md": "", "docs/d.md": "", "docs/e.md": ""}.build(t)
	for name, opts := range map[string]scaffold.ScanOptions{"entries": {MaxEntries: 4}, "files": {MaxFiles: 2}, "depth": {MaxDepth: 2}} {
		if found, err := scaffold.Scan(context.Background(), root, opts); found != nil || codeOf(err) != scaffold.CodeScanLimit {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := scaffold.Scan(context.Background(), root, scaffold.ScanOptions{MaxEntries: 6, MaxFiles: 3, MaxDepth: 3}); err != nil {
		t.Errorf("at the limits: %v", err)
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := scaffold.Scan(ended, root, scaffold.ScanOptions{}); codeOf(err) != scaffold.CodeScanLimit || !errors.Is(err, context.Canceled) {
		t.Errorf("ended: %v", err)
	}
	if _, err := scaffold.Scan(context.Background(), nil, scaffold.ScanOptions{}); codeOf(err) != scaffold.CodeScanUnreadable {
		t.Errorf("no root: %v", err)
	}
}

func TestScanUnreadableDirectory(t *testing.T) {
	root := tree{"docs/a.md": "", "docs/shut/b.md": ""}.build(t)
	shut := filepath.Join(root.Name(), "docs", "shut")
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(shut, 0o755)
	if _, err := os.ReadDir(shut); err == nil {
		t.Skip("the permissions of a directory are not enforced here")
	}
	if _, err := scaffold.Scan(context.Background(), root, scaffold.ScanOptions{}); codeOf(err) != scaffold.CodeScanUnreadable {
		t.Error(err)
	}
	if _, err := scaffold.Scan(context.Background(), root, scaffold.ScanOptions{Exclude: []string{"docs/shut"}}); err != nil {
		t.Errorf("excluded: %v", err)
	}
}

func build(t *testing.T, root *os.Root, name string) *scaffold.Result {
	t.Helper()
	r, err := scaffold.Build(context.Background(), scaffold.Options{Root: root, Project: name, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// checkScaffold holds what is true of every scaffold: no error, no warning,
// nothing for a sync to change, a marker on every unit and no claim that a
// person looked at it.
func checkScaffold(t *testing.T, root *os.Root, r *scaffold.Result) {
	t.Helper()
	m, ds := manifest.Parse(r.Manifest, document.Limits{})
	if m == nil {
		t.Fatalf("%v\n%s", ds, r.Manifest)
	}
	ds = append(ds, validate.Validate(m, validate.Options{Now: now, Root: root})...)
	for _, d := range ds {
		if d.Severity != diag.SeverityInfo {
			t.Errorf("%s", d)
		}
	}
	for _, u := range m.Units.Value() {
		if marker, _ := sync.Marker(&u); marker != sync.ReviewScaffold || u.Validated.IsSet() || u.Discovery.IsSet() {
			t.Errorf("unit %s: marker %q, validated %q", u.ID.Value(), marker, u.Validated.Value())
		}
	}
	plan, err := sync.NewPlan(context.Background(), r.Manifest, sync.Options{Root: root, Now: now.AddDate(0, 0, 9)})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Changes()) != 0 {
		t.Errorf("a sync changes %v", plan.Changes())
	}
}

func TestBuildGolden(t *testing.T) {
	files := maps.Clone(project)
	delete(files, "knowledge.yaml.sig") // it is no envelope, and the validator would say so
	root := files.build(t)
	r := build(t, root, "the-tool")
	checkScaffold(t, root, r)
	golden := filepath.Join("testdata", "project.yaml")
	if *update {
		if err := os.WriteFile(golden, r.Manifest, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(r.Manifest) != string(want) {
		t.Errorf("got\n%s", r.Manifest)
	}
	if again := build(t, root, "the-tool"); string(again.Manifest) != string(r.Manifest) {
		t.Error("the same tree gave another manifest")
	}
}

// Rule: text from a file or a name stays text in the manifest, whatever it
// looks like in YAML.
func TestBuildQuotesHostileText(t *testing.T) {
	root := tree{
		"docs/a.md": "# a: b # {x} [y] & *z\n", "docs/b.md": "# - \"quoted\" 'text' \\n\n", "docs/c.md": "# <<: *a\n",
		"docs/no.md": "# null\n", "docs/123.md": "# 1e3\n", "docs/it's #1 x.md": "# %TAG\n", "docs/d.md": "# ---\n# ok\n",
	}.build(t)
	r := build(t, root, "yes: \"p\"\nunits: []")
	checkScaffold(t, root, r)
	m, _ := manifest.Parse(r.Manifest, document.Limits{})
	if m.Project.Value() != "yes: \"p\"\nunits: []" || len(m.Units.Value()) != 7 {
		t.Errorf("%s", r.Manifest)
	}
}

func TestBuildRefusals(t *testing.T) {
	opts := func(root *os.Root) scaffold.Options { return scaffold.Options{Root: root, Project: "p", Now: now} }
	_, err := scaffold.Build(context.Background(), opts(tree{"main.go": ""}.build(t)))
	if codeOf(err) != scaffold.CodeNoFiles {
		t.Errorf("no files: %v", err)
	}
	root := tree{"a.md": "# a\n", "b.md": "# b\n"}.build(t)
	o := opts(root)
	o.MaxReadBytes = 5
	if _, err = scaffold.Build(context.Background(), o); codeOf(err) != scaffold.CodeScanLimit {
		t.Errorf("text: %v", err)
	}
	o = opts(root)
	o.Files.MaxHashBytes = 5
	if _, err = scaffold.Build(context.Background(), o); codeOf(err) != scaffold.CodeScanLimit {
		t.Errorf("hashes: %v", err)
	}
	o = opts(root)
	o.Now = time.Time{}
	if _, err = scaffold.Build(context.Background(), o); codeOf(err) != scaffold.CodeNotWritten {
		t.Errorf("no clock: %v", err)
	}
	many := tree{}
	for i := range 3000 {
		many["docs/"+strings.Repeat("long-directory-name/", 5)+strings.Repeat("n", i%50+1)+string(rune('a'+i%26))+strings.Repeat("m", i/50)+".md"] = "# x\n"
	}
	if _, err = scaffold.Build(context.Background(), opts(many.build(t))); codeOf(err) != scaffold.CodeManifestTooLarge {
		t.Errorf("a manifest over the limit: %v", err)
	}
}

// Property: the documents of this repository can be scaffolded.
func TestBuildThisRepository(t *testing.T) {
	root, err := os.OpenRoot("..")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	r := build(t, root, "dkcp")
	if r.Units < 10 {
		t.Errorf("%d units", r.Units)
	}
	checkScaffold(t, root, r)
}
