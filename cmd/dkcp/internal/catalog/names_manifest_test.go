package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestUnitThatNamesTheManifest: the content of a visible unit never
// carries what the server hides.
func TestUnitThatNamesTheManifest(t *testing.T) {
	for name, hidden := range hiddenUnits {
		for _, path := range []string{"knowledge.yaml", "./knowledge.yaml", "link.md"} {
			dir := writeTree(t, map[string]string{
				"knowledge.yaml": head + unitYAML("index", path, "sensitivity: public") + hidden, "m.md": "hidden text"})
			if err := os.Symlink("knowledge.yaml", filepath.Join(dir, "link.md")); err != nil {
				t.Fatal(err)
			}
			cs := overMemory(t, newServer(t, open(t, dir, options()), hidingConfig()))
			if content, code := getUnit(t, cs, "index"); strings.Contains(content, marker) {
				t.Errorf("%s, path %s: get_unit gave the hidden unit out (code %q):\n%.900s", name, path, code, content)
			} else if code != "unit_names_manifest" {
				t.Errorf("%s, path %s: code %q", name, path, code)
			}
			if text, _ := resourceCode(cs, "knowledge://catalog-test/index"); strings.Contains(text, marker) {
				t.Errorf("%s, path %s: resources/read gave the hidden unit out", name, path)
			}
		}
	}
}

// TestUnitThatNamesAnIncludedManifest: neither does the manifest that is
// included, with the units that the author excluded.
func TestUnitThatNamesAnIncludedManifest(t *testing.T) {
	lib := head + hiddenUnits["by audience"] + unitYAML("self", "knowledge.yaml", "sensitivity: public")
	dir := writeTree(t, map[string]string{
		"knowledge.yaml":     composing("{includes: [{source: lib/knowledge.yaml, "+pin(lib)+"}]}", unitYAML("peek", "lib/knowledge.yaml", "sensitivity: public")),
		"lib/knowledge.yaml": lib, "lib/m.md": "x"})
	cs := overMemory(t, newServer(t, open(t, dir, options()), hidingConfig()))
	for _, id := range []string{"peek", "self"} {
		if content, code := getUnit(t, cs, id); strings.Contains(content, marker) || code == "" {
			t.Errorf("%s: code %q, hidden unit given out: %v", id, code, strings.Contains(content, marker))
		}
	}
}
