// Package packaging holds the scripts and files that .goreleaser.yaml uses,
// and the tests of what must stay true about them. See docs/packaging.md.
package packaging

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

func readConfig(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile("../.goreleaser.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var config map[string]any
	if err := yaml.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	return config
}

// TestNothingCanBeUploaded holds the configuration to building only, also
// when somebody runs GoReleaser without --snapshot and with a token. Only the
// release workflow uploads, and what it creates is a draft.
func TestNothingCanBeUploaded(t *testing.T) {
	config := readConfig(t)
	// GoReleaser publishes with a section of its own for each channel, such
	// as dockers_v2, blobs, scoops or publishers. A section that is not
	// known to be harmless here is refused.
	allowed := []string{"version", "project_name", "builds", "archives", "nfpms", "checksum", "snapshot",
		"changelog", "release", "announce", "homebrew_casks"}
	for key := range config {
		if !slices.Contains(allowed, key) {
			t.Errorf("section %q: does it upload anything?", key)
		}
	}
	if release, _ := config["release"].(map[string]any); release["disable"] != true {
		t.Errorf("release.disable is %v, want true", release["disable"])
	}
	if announce, _ := config["announce"].(map[string]any); announce["skip"] != true {
		t.Errorf("announce.skip is %v, want true", announce["skip"])
	}
	casks, _ := config["homebrew_casks"].([]any)
	if len(casks) == 0 {
		t.Error("no homebrew_casks")
	}
	for _, c := range casks {
		if cask, _ := c.(map[string]any); cask["skip_upload"] != true {
			t.Errorf("cask %v: skip_upload is %v, want true", cask["name"], cask["skip_upload"])
		}
	}
}

// TestLicence: every package names the licence of the LICENSE file, and every
// archive and package holds that file.
func TestLicence(t *testing.T) {
	text, err := os.ReadFile("../LICENSE")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "Apache License") || !strings.Contains(string(text), "Version 2.0, January 2004") {
		t.Error("LICENSE is not the Apache License 2.0")
	}
	config := readConfig(t)
	for _, section := range []string{"archives", "nfpms"} {
		entries, _ := config[section].([]any)
		if len(entries) == 0 {
			t.Errorf("%s: no entry", section)
		}
		for _, e := range entries {
			entry, _ := e.(map[string]any)
			if section == "nfpms" && entry["license"] != "Apache-2.0" {
				t.Errorf("%s %v: license is %v", section, entry["id"], entry["license"])
			}
			files, _ := entry[map[string]string{"archives": "files", "nfpms": "contents"}[section]].([]any)
			if !slices.ContainsFunc(files, func(f any) bool { m, _ := f.(map[string]any); return m["src"] == "LICENSE" }) {
				t.Errorf("%s %v: no LICENSE file", section, entry["id"])
			}
		}
	}
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch v := v.(type) {
		case map[string]any:
			for key, value := range v {
				if (key == "license" || key == "licence") && value != "Apache-2.0" {
					t.Errorf("%s.%s is %v", path, key, value)
				}
				walk(path+"."+key, value)
			}
		case []any:
			for _, value := range v {
				walk(path+"[]", value)
			}
		}
	}
	walk("", config)
}

func TestReleaseNotes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script for macOS and Linux")
	}
	changelog := filepath.Join(t.TempDir(), "CHANGELOG.md")
	text := "# Changelog\n\n## [Unreleased]\n\n- next\n\n## [0.1.10] - 2027-02-02\n\n- ten\n\n" +
		"## [0.1.1] - 2027-01-02\r\n\n### Fixed\n- one\r\n  and more\n- two\n\nA\nB\n\n```sh\n## a\nb\n```\n\n## [0.1.0] - 2027-01-01\n"
	if err := os.WriteFile(changelog, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		version, want string
		ok            bool
	}{
		{"0.1.10", "- ten\n\n", true},
		{"0.1.1", "### Fixed\n- one and more\n- two\n\nA B\n\n```sh\n## a\nb\n```\n\n", true},
		{"0.1.0", "", false},
		{"0.2.0", "", false},
	} {
		out, err := exec.Command("/bin/sh", "release-notes.sh", tc.version, changelog).Output()
		if (err == nil) != tc.ok || string(out) != tc.want {
			t.Errorf("%s: %q, error %v; want %q, ok %v", tc.version, out, err, tc.want, tc.ok)
		}
	}
}

// An open code block would take the sections after it into the notes.
func TestReleaseNotesWithAnOpenCodeBlock(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script for macOS and Linux")
	}
	changelog := filepath.Join(t.TempDir(), "CHANGELOG.md")
	if err := os.WriteFile(changelog, []byte("## [0.2.0]\n\n```sh\na\n\n## [0.1.0]\n\n- old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/bin/sh", "release-notes.sh", "0.2.0", changelog).Output(); err == nil {
		t.Errorf("no error, output %q", out)
	}
}

func TestCheckCask(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script for macOS and Linux")
	}
	mac, arm, amd, other := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("d", 64)
	cask := `cask "dkcp" do
  version "0.2.0"

  on_macos do
    sha256 "` + mac + `"

    url "https://example.com/v#{version}/dkcp_#{version}_darwin_arm64.tar.gz"
  end
  on_linux do
    on_arm do
      sha256 "` + arm + `"
      url "https://example.com/v#{version}/dkcp_#{version}_linux_arm64.tar.gz"
    end
    on_intel do
      sha256 "` + amd + `"
      url "https://example.com/v#{version}/dkcp_#{version}_linux_amd64.tar.gz"
    end
  end
end
`
	sums := mac + "  dkcp_0.2.0_darwin_arm64.tar.gz\n" + amd + "  dkcp_0.2.0_linux_amd64.tar.gz\n" + arm + "  dkcp_0.2.0_linux_arm64.tar.gz\n"
	for _, tc := range []struct {
		name, cask, version, sums, says string
	}{
		{"the cask of the release", cask, "0.2.0", sums, ""},
		{"an older cask", cask, "0.3.0", strings.ReplaceAll(sums, "0.2.0", "0.3.0"), "has version 0.2.0, not 0.3.0"},
		{"another checksum", strings.Replace(cask, amd, other, 1), "0.2.0", sums, "checksum of linux_amd64"},
		{"checksums of two platforms exchanged", strings.NewReplacer(arm, amd, amd, arm).Replace(cask), "0.2.0", sums, "checksum of linux_"},
		{"no archive in the release", cask, "0.2.0", strings.Replace(sums, "darwin", "other", 1), "no archive for darwin_arm64"},
		{"an empty cask", "", "0.2.0", sums, "not 0.2.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, text := range map[string]string{"cask": tc.cask, "sums": tc.sums} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			out, err := exec.Command("/bin/sh", "check-cask.sh", filepath.Join(dir, "cask"), tc.version, filepath.Join(dir, "sums")).CombinedOutput()
			if (err == nil) != (tc.says == "") || !strings.Contains(string(out), tc.says) {
				t.Errorf("error %v, output %q, want output with %q", err, out, tc.says)
			}
		})
	}
}

// signMacOS runs sign-macos.sh with a PATH that holds a codesign that only
// records its arguments, or none. No certificate of this machine is used.
func signMacOS(t *testing.T, hasCodesign bool, identity string, args ...string) (calls []string, output string, ok bool) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a shell script for macOS and Linux")
	}
	script, err := filepath.Abs("sign-macos.sh")
	if err != nil {
		t.Fatal(err)
	}
	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	if hasCodesign {
		fake := "#!/bin/sh\nfor a in \"$@\"; do printf '%s|' \"$a\"; done >>\"$FAKE_LOG\"\necho >>\"$FAKE_LOG\"\n"
		if err := os.WriteFile(filepath.Join(bin, "codesign"), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("/bin/sh", append([]string{script}, args...)...)
	cmd.Env = []string{"PATH=" + bin, "FAKE_LOG=" + log, "DKCP_SIGN_IDENTITY=" + identity}
	out, err := cmd.CombinedOutput()
	data, _ := os.ReadFile(log)
	return strings.Split(strings.TrimSpace(string(data)), "\n"), string(out), err == nil
}

func TestSignMacOS(t *testing.T) {
	const (
		identity = "Developer ID Application: Nobody (TEAM)"
		runtime  = "--options|runtime|--identifier|io.descoped.dkcp|a file|"
		verify   = "--verify|--strict|a file|"
	)
	for _, tc := range []struct {
		name        string
		hasCodesign bool
		identity    string
		os          string
		calls       []string
		ok          bool
		says        string
	}{
		{"ad hoc without an identity", true, "", "darwin",
			[]string{"--force|--sign|-|--timestamp=none|" + runtime, verify}, true, "ad hoc"},
		{"an identity takes a timestamp", true, identity, "darwin",
			[]string{"--force|--sign|" + identity + "|--timestamp|" + runtime, verify}, true, ""},
		{"a file for another system is left alone", true, identity, "linux", []string{""}, true, ""},
		{"no codesign, no identity: not signed, and it says so", false, "", "darwin", []string{""}, true, "not signed: a file"},
		{"no codesign and an identity is an error", false, identity, "darwin", []string{""}, false, "no codesign"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls, output, ok := signMacOS(t, tc.hasCodesign, tc.identity, tc.os, "a file")
			if ok != tc.ok || !slices.Equal(calls, tc.calls) || !strings.Contains(output, tc.says) {
				t.Errorf("ok %v, codesign %q, output %q\nwant ok %v, codesign %q, output with %q", ok, calls, output, tc.ok, tc.calls, tc.says)
			}
		})
	}
}
