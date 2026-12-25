package scaffold_test

import (
	"context"
	"strings"
	"testing"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/scaffold"
)

// Rule: patterns that are not the defaults are in the manifest, and read back
// as they were given.
func TestBuildWritesThePatterns(t *testing.T) {
	root := tree{"docs/a.md": "# A\n", "docs/b.txt": "b\n", "notes/c.md": "# C\n"}.build(t)
	for _, scan := range []scaffold.ScanOptions{{}, {Include: []string{"docs/**", "notes/*.md"}}, {Exclude: []string{"*.txt", "docs/b.txt"}}, {Include: []string{"**/*.md"}, Exclude: []string{"notes"}}} {
		r, err := scaffold.Build(context.Background(), scaffold.Options{Root: root, Project: "p", Now: now, Scan: scan})
		if err != nil {
			t.Fatal(err)
		}
		checkScaffold(t, root, r)
		m, _ := manifest.Parse(r.Manifest, document.Limits{})
		include, exclude, err := scaffold.Patterns(m)
		if err != nil || strings.Join(include, " ") != strings.Join(scan.Include, " ") || strings.Join(exclude, " ") != strings.Join(scan.Exclude, " ") {
			t.Errorf("%+v: %v, %v, %v", scan, include, exclude, err)
		}
		if written := strings.Contains(string(r.Manifest), scaffold.ScanField); written != (len(scan.Include)+len(scan.Exclude) > 0) {
			t.Errorf("%+v: the field is written: %v", scan, written)
		}
	}
}

func TestPatternsThatCannotBeRead(t *testing.T) {
	for _, value := range []string{"docs/**", "[docs/**]", "{include: docs/**}", "{include: [[a]]}", "{include: [null]}", "{includes: [a]}"} {
		m, _ := manifest.Parse([]byte("project: p\nx-dkcp-scan: "+value+"\n"), document.Limits{})
		if _, _, err := scaffold.Patterns(m); codeOf(err) != scaffold.CodePatternInvalid {
			t.Errorf("%s: %v", value, err)
		}
	}
	m, _ := manifest.Parse([]byte("project: p\nx-dkcp-scan:\n"), document.Limits{})
	if _, _, err := scaffold.Patterns(m); err != nil {
		t.Errorf("an empty field: %v", err)
	}
}

// Rule: a manifest without computed fields has none of them, and a sync adds
// none.
func TestBuildOmitsComputedFields(t *testing.T) {
	root := tree{"docs/a.md": "# A\n"}.build(t)
	r, err := scaffold.Build(context.Background(), scaffold.Options{Root: root, Project: "p", Now: now, OmitComputed: true})
	if err != nil {
		t.Fatal(err)
	}
	checkScaffold(t, root, r)
	for _, field := range []string{"content_hash", "hints", "updated"} {
		if strings.Contains(string(r.Manifest), field) {
			t.Errorf("%s is written:\n%s", field, r.Manifest)
		}
	}
}
