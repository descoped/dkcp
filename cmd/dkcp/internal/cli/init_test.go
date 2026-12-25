package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/descoped/dkcp/scaffold"
)

// documents makes a directory "shop" with documents and no manifest the
// place of a test.
func documents(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	for name, content := range map[string]string{
		"shop/README.md":                   "# Shop\n\nStart with [orders](docs/orders.md).\n",
		"shop/docs/orders.md":              "# How to place an order\n\nSee [returns](returns.md).\n",
		"shop/docs/returns.md":             "When can I return something?\n----\n[back](orders.md)\n",
		"shop/docs/photo.jpg":              "\xff\xd8",
		"shop/docs/part/README.md":         "# Part\n",
		"shop/docs/part/knowledge.yaml":    "project: part\n",
		"shop/node_modules/x/openapi.yaml": "openapi: 3.1.0\n",
	} {
		writeFile(t, name, content)
	}
}

// TestInitOutput pins the manifest, the notes and what --write says.
func TestInitOutput(t *testing.T) {
	documents(t)
	code, printed, notes := runWithClock(t, testClock, "init", "shop")
	if code != ExitOK || exists("shop/knowledge.yaml") {
		t.Fatalf("exit %d, %q", code, notes)
	}
	golden(t, "init/knowledge.yaml", printed)
	golden(t, "init/notes.txt", strings.ReplaceAll(notes, `\`, "/"))
	code, out, errOut := runWithClock(t, testClock, "init", "--write", "shop")
	if code != ExitOK {
		t.Fatalf("exit %d, %q", code, errOut)
	}
	golden(t, "init/written.txt", strings.ReplaceAll(out, `\`, "/"))
	if readFile(t, "shop/knowledge.yaml") != printed {
		t.Error("the file is not what was printed")
	}
}

// Property: the way of a new project. The scaffold is valid and has no
// drift, only its markers; a sync has nothing to change; and once every unit
// is accepted a strict check is clean.
func TestInitThenEveryCommand(t *testing.T) {
	documents(t)
	t.Chdir("shop")
	for _, step := range []struct {
		exit int
		args []string
	}{
		{ExitOK, []string{"init", "--write"}},
		{ExitOK, []string{"validate", "--strict", "--check-files"}},
		{ExitOK, []string{"sync"}},
		{ExitOK, []string{"check"}},
		{ExitFindings, []string{"check", "--strict"}},
		{ExitOK, []string{"accept", "readme"}},
		{ExitFindings, []string{"check", "--strict"}},
		{ExitOK, []string{"accept", "--all"}},
		{ExitOK, []string{"check", "--strict"}},
		{ExitOK, []string{"sync"}},
	} {
		if code, out, errOut := run(t, step.args...); code != step.exit {
			t.Fatalf("%v: exit %d, want %d\n%s%s", step.args, code, step.exit, out, errOut)
		}
	}
}

// Rule: nothing that is at the place of the manifest is overwritten: not a
// file, not a directory, not a link and not what a link points at.
func TestInitNeverOverwrites(t *testing.T) {
	documents(t)
	t.Chdir("shop")
	refused := func(what string) {
		t.Helper()
		code, out, errOut := run(t, "init", "--write")
		if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, " ["+CodeFileExists+"]\n") {
			t.Errorf("%s: exit %d, %q, %q", what, code, out, errOut)
		}
	}
	writeFile(t, "knowledge.yaml", "mine\n")
	refused("a file")
	if readFile(t, "knowledge.yaml") != "mine\n" {
		t.Error("the file was overwritten")
	}
	if code, out, _ := run(t, "init"); code != ExitOK || !strings.HasPrefix(out, "kcp_version:") {
		t.Errorf("printing is not writing: exit %d", code)
	}
	os.Remove("knowledge.yaml")
	if symlink(t, "elsewhere.yaml", "knowledge.yaml") {
		refused("a link to nothing")
		if exists("elsewhere.yaml") {
			t.Error("written through the link")
		}
	}
}

func TestInitReadOnlyDirectory(t *testing.T) {
	documents(t)
	if err := os.Chmod("shop", 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod("shop", 0o755)
	if f, err := os.Create("shop/probe"); err == nil {
		f.Close()
		t.Skip("the permissions of a directory are not enforced here")
	}
	code, out, errOut := run(t, "init", "--write", "shop")
	if code != ExitUsage || out != "" || !strings.HasSuffix(errOut, " ["+CodeWriteFailed+"]\n") {
		t.Errorf("exit %d, %q, %q", code, out, errOut)
	}
}

func TestInitFlags(t *testing.T) {
	documents(t)
	_, out, _ := run(t, "init", "--project", "a: \x1b[31mshop\n", "--include", "docs/*.md", "--exclude", "**/returns.md", "shop")
	if strings.Count(out, "- id: ") != 1 || !strings.Contains(out, "docs/orders.md") {
		t.Errorf("%s", out)
	}
	writeFile(t, "p.yaml", out)
	if code, vout, _ := run(t, "validate", "p.yaml"); code != ExitOK {
		t.Errorf("a hostile project name: %s\n%s", vout, out)
	}
	if _, help, _ := run(t, "help", "init"); !strings.Contains(help, scaffold.DefaultIncludes()[0]) || !strings.Contains(help, "node_modules") {
		t.Error("the help does not list the patterns")
	}
}

// Property: the way of a project that keeps no computed fields in its
// manifest. A change of a document needs no sync, the patterns of the init are
// those of the check, and a token budget works on the sizes of the files.
func TestInitOmitComputed(t *testing.T) {
	documents(t)
	t.Chdir("shop")
	step := func(exit int, args ...string) string {
		t.Helper()
		code, out, errOut := run(t, args...)
		if code != exit {
			t.Fatalf("%v: exit %d, want %d\n%s%s", args, code, exit, out, errOut)
		}
		return out
	}
	step(ExitOK, "init", "--write", "--omit-computed", "--exclude", "README.md")
	step(ExitOK, "accept", "--all")
	made := readFile(t, "knowledge.yaml")
	for _, field := range []string{"content_hash", "hints", "updated", "x-dkcp-review"} {
		if strings.Contains(made, field) {
			t.Errorf("%s is written:\n%s", field, made)
		}
	}
	writeFile(t, "docs/orders.md", "# How to place an order\n\nSee [returns](returns.md). "+strings.Repeat("More. ", 100)+"\n")
	step(ExitOK, "check", "--strict")
	step(ExitOK, "sync", "--write")
	step(ExitOK, "validate", "--strict", "--check-files")
	if readFile(t, "knowledge.yaml") != made {
		t.Error("the manifest changed")
	}

	const budget = "--max-token-budget=20"
	if out := step(ExitOK, "query", budget, "--on-missing-estimate", "exclude", "order return"); !strings.Contains(out, "1. docs-returns ") || !strings.Contains(out, "1 over_budget") {
		t.Errorf("a budget over the files:\n%s", out)
	}
	// The same through a manifest that includes this one.
	writeFile(t, "../hub/knowledge.yaml", "kcp_version: \"0.34\"\nproject: hub\nversion: 1.0.0\ncomposition: {includes: [{source: ../shop/knowledge.yaml, as: shop}]}\nunits: []\n")
	if out := step(ExitOK, "query", "--manifest", "../hub/knowledge.yaml", "--root", "..", budget, "--on-missing-estimate", "exclude", "order return"); !strings.Contains(out, "1. shop:docs-returns ") {
		t.Errorf("a budget over an included manifest:\n%s", out)
	}
	writeFile(t, "docs/new.md", "# New\n")
	if out := step(ExitFindings, "check"); !strings.Contains(out, "unlisted_file") || strings.Contains(out, "README") {
		t.Errorf("a new file:\n%s", out)
	}
}
