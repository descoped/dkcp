package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoticesAreCurrent makes the file again and compares it with the
// committed one. It asks the go command what is linked, on every platform.
func TestNoticesAreCurrent(t *testing.T) {
	root, err := repositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	want, err := generate(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(outputFile)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s is out of date; run \"just generate\"", outputFile)
	}
}

func TestParseTargets(t *testing.T) {
	got, err := parseTargets("builds:\n  - id: a\n    targets:\n      # a comment\n      - linux_amd64\n\n      - linux_arm_7 \r\n    hooks:\n      - not_a_target\n")
	if err != nil || len(got) != 2 || got[0] != (platform{"linux", "amd64", ""}) || got[1] != (platform{"linux", "arm", "7"}) {
		t.Errorf("got %v, %v", got, err)
	}
	for name, config := range map[string]string{
		"no list":          "builds:\n  - id: a\n",
		"an empty list":    "targets:\nhooks:\n",
		"a flow list":      "targets: [linux_amd64]\n",
		"two lists":        "targets:\n  - linux_amd64\nx: 1\ntargets:\n  - linux_arm64\n",
		"another notation": "targets:\n  - linux_amd64\n  - go_first_class_targets\n  - \"linux_arm64\"\n",
	} {
		if got, err := parseTargets(config); err == nil {
			t.Errorf("%s: got %v, want an error", name, got)
		}
	}
}

// TestNoticesOfAComponent: the licence files are those of the linked
// packages and of the directories above them, each text once.
func TestNoticesOfAComponent(t *testing.T) {
	root := t.TempDir()
	for name, text := range map[string]string{
		"LICENSE":              "\nroot\r\nlicence\n\n",
		"AUTHORS":              "authors",
		"LICENSE.go":           "package p",
		"authorizer.go":        "package p",
		"a/b/licence.txt":      "nested",
		"a/COPYING":            "root\nlicence",
		"unlinked/LICENSE":     "not in the program",
		"notices/keep/main.go": "package p",
	} {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c := &component{name: "example.com/m v1.0.0", root: root, dirs: map[string]bool{filepath.Join(root, "a", "b"): true}}
	got, err := c.notices()
	if err != nil {
		t.Fatal(err)
	}
	want := []notice{{"AUTHORS", "authors"}, {"LICENSE", "root\nlicence"}, {"a/b/licence.txt", "nested"}}
	if len(got) != len(want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got %q, want %q", got[i], want[i])
		}
	}
}

// TestAComponentWithoutALicenceIsAnError: a list of authors, a notice and a
// patent grant come with a licence and are none.
func TestAComponentWithoutALicenceIsAnError(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"AUTHORS", "NOTICE", "PATENTS"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("text of "+name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c := &component{name: "example.com/m v1.0.0", root: root, dirs: map[string]bool{root: true}}
	if got, err := c.notices(); err == nil || !strings.Contains(err.Error(), "no licence file") {
		t.Errorf("got %q, %v", got, err)
	}
}
