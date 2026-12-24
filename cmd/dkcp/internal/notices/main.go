// Command notices writes packaging/THIRD_PARTY_NOTICES.txt: the licence
// texts of everything that is linked into the dkcp binary and is not dkcp
// itself. The file goes into every archive and package.
//
// The components come from "go list -deps", asked once for each platform in
// .goreleaser.yaml, because the modules that are linked differ between
// platforms. The texts come from the source of each component: every licence
// file in the directory of a linked package and in the directories above it,
// up to the root of its module. A component without one is an error.
//
// Run it with "go generate ./..." in cmd/dkcp. A test fails when the file is
// out of date.
package main

//go:generate go run .

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	outputFile  = "packaging/THIRD_PARTY_NOTICES.txt"
	configFile  = ".goreleaser.yaml"
	commandDir  = "cmd/dkcp"
	ownModule   = "github.com/descoped/dkcp"
	standardLib = "The Go standard library and runtime"
)

func main() {
	err := func() error {
		root, err := repositoryRoot()
		if err != nil {
			return err
		}
		text, err := generate(root)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(root, filepath.FromSlash(outputFile)), text, 0o644)
	}()
	if err != nil {
		fmt.Fprintln(os.Stderr, "notices:", err)
		os.Exit(1)
	}
}

// repositoryRoot walks up from the working directory to the directory that
// holds the GoReleaser configuration.
func repositoryRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, configFile)); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no %s above the working directory", configFile)
		}
		dir = parent
	}
}

// generate returns the content of the notices file.
func generate(root string) ([]byte, error) {
	config, err := os.ReadFile(filepath.Join(root, configFile))
	if err != nil {
		return nil, err
	}
	targets, err := parseTargets(string(config))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", configFile, err)
	}
	components, err := linkedComponents(filepath.Join(root, filepath.FromSlash(commandDir)), targets)
	if err != nil {
		return nil, err
	}
	return format(components)
}

// platform is one build target.
type platform struct{ goos, goarch, variant string }

var targetItem = regexp.MustCompile(`^- ([a-z0-9]+)_([a-z0-9]+)(?:_([a-z0-9]+))?$`)

// parseTargets reads the platforms from the "targets" list of the GoReleaser
// configuration, so that a platform added there is covered here too. It
// reads that one list and is no YAML parser; a list in any other form than
// one "- os_arch" per line is an error and never an empty answer.
func parseTargets(config string) ([]platform, error) {
	var out []platform
	inList, lists := false, 0
	for line := range strings.Lines(config) {
		text := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(text, "targets:"):
			if text != "targets:" {
				return nil, errors.New("write the targets as a block list, one per line")
			}
			inList = true
			lists++
		case !inList || text == "" || strings.HasPrefix(text, "#"):
		case strings.HasPrefix(text, "- "):
			m := targetItem.FindStringSubmatch(text)
			if m == nil {
				return nil, fmt.Errorf("%q is not a target such as linux_amd64", text)
			}
			out = append(out, platform{m[1], m[2], m[3]})
		default:
			inList = false
		}
	}
	if lists != 1 || len(out) == 0 {
		return nil, fmt.Errorf("want one list of targets, found %d lists with %d targets", lists, len(out))
	}
	return out, nil
}

// component is the standard library or one module.
type component struct {
	// name is the module path and version.
	name string
	// root is the directory of the component's source.
	root string
	// dirs are the directories of its linked packages.
	dirs map[string]bool
}

// listed is the part of the output of "go list -json" that is read here.
type listed struct {
	Dir      string
	Standard bool
	Module   *struct {
		Path, Version, Dir string
		Main               bool
		Replace            *struct{ Path, Version string }
	}
}

// linkedComponents returns what is linked into the command in dir on any of
// the platforms, the standard library first and the modules by path.
func linkedComponents(dir string, targets []platform) ([]*component, error) {
	goroot, err := goCommand(dir, nil, "env", "GOROOT")
	if err != nil {
		return nil, err
	}
	std := &component{name: standardLib, root: strings.TrimSpace(string(goroot)), dirs: map[string]bool{}}
	modules := map[string]*component{}
	for _, p := range targets {
		env := []string{"GOOS=" + p.goos, "GOARCH=" + p.goarch, "CGO_ENABLED=0"}
		if p.goarch == "arm" && p.variant != "" {
			env = append(env, "GOARM="+p.variant)
		}
		out, err := goCommand(dir, env, "list", "-deps", "-json=Dir,Standard,Module", ".")
		if err != nil {
			return nil, fmt.Errorf("%s/%s: %w", p.goos, p.goarch, err)
		}
		for dec := json.NewDecoder(bytes.NewReader(out)); ; {
			var pkg listed
			if err := dec.Decode(&pkg); err == io.EOF {
				break
			} else if err != nil {
				return nil, err
			}
			switch m := pkg.Module; {
			case pkg.Standard:
				std.dirs[pkg.Dir] = true
			case m == nil:
				return nil, fmt.Errorf("%s belongs to no module", pkg.Dir)
			case m.Main || m.Path == ownModule || strings.HasPrefix(m.Path, ownModule+"/"):
				// The command itself, and the other modules of this
				// repository, which a replace line points at.
			case m.Replace != nil && m.Replace.Version == "":
				return nil, fmt.Errorf("%s is replaced by a local directory, so its version and its licence are not known", m.Path)
			default:
				name := m.Path + " " + m.Version
				if m.Replace != nil {
					name = m.Replace.Path + " " + m.Replace.Version + " (in place of " + m.Path + ")"
				}
				if modules[name] == nil {
					modules[name] = &component{name: name, root: m.Dir, dirs: map[string]bool{}}
				}
				modules[name].dirs[pkg.Dir] = true
			}
		}
	}
	out := []*component{std}
	for _, c := range modules {
		out = append(out, c)
	}
	slices.SortFunc(out[1:], func(a, b *component) int { return cmp.Compare(a.name, b.name) })
	return out, nil
}

// goCommand runs the go command in dir. The settings of the caller that
// change which packages are listed are cleared: flags, and a workspace file.
func goCommand(dir string, env []string, args ...string) ([]byte, error) {
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "GOFLAGS=", "GOWORK=off"), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s: %w\n%s", strings.Join(args, " "), err, stderr.Bytes())
	}
	return out, nil
}

// licenceFile matches the names of files that hold a licence, a copyright
// notice or the authors that a licence text refers to.
var licenceFile = regexp.MustCompile(`(?i)^(.*LICEN[CS]E.*|COPYING.*|COPYRIGHT.*|NOTICE.*|PATENTS.*|AUTHORS.*)$`)

// sourceFile matches files that are program text whatever their name says.
var sourceFile = regexp.MustCompile(`(?i)\.(go|s|c|h|sh|py|js|json|ya?ml)$`)

// notice is one licence file.
type notice struct {
	// name is the path of the file in its component, with forward slashes.
	name, text string
}

// notices returns the licence files of a component, those of its root
// first. A text that several files hold is returned once.
func (c *component) notices() ([]notice, error) {
	dirs := map[string]bool{c.root: true}
	for dir := range c.dirs {
		rel, err := filepath.Rel(c.root, dir)
		if err != nil || !filepath.IsLocal(rel) {
			return nil, fmt.Errorf("%s: the package directory %s is outside %s", c.name, dir, c.root)
		}
		for ; rel != "."; rel = filepath.Dir(rel) {
			dirs[filepath.Join(c.root, rel)] = true
		}
	}
	var found []notice
	for dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.IsDir() || !licenceFile.MatchString(e.Name()) || sourceFile.MatchString(e.Name()) {
				continue
			}
			n, err := readNotice(c.root, filepath.Join(dir, e.Name()))
			if err != nil {
				return nil, err
			}
			found = append(found, n)
		}
	}
	if c.name == standardLib && !slices.ContainsFunc(found, func(n notice) bool { return n.name == "LICENSE" }) {
		// Homebrew moves the licence of Go one directory up.
		n, err := readNotice(filepath.Dir(c.root), filepath.Join(filepath.Dir(c.root), "LICENSE"))
		if err != nil {
			return nil, fmt.Errorf("the licence of Go is neither in %s nor above it: %w", c.root, err)
		}
		found = append(found, n)
	}
	slices.SortFunc(found, func(a, b notice) int {
		return cmp.Or(
			cmp.Compare(strings.Count(a.name, "/"), strings.Count(b.name, "/")),
			cmp.Compare(a.name, b.name))
	})
	seen := map[string]bool{}
	found = slices.DeleteFunc(found, func(n notice) bool {
		again := seen[n.text]
		seen[n.text] = true
		return again
	})
	// AUTHORS, NOTICE and PATENTS files come with a licence and are none.
	if !slices.ContainsFunc(found, func(n notice) bool {
		base := strings.ToUpper(path.Base(n.name))
		return strings.HasPrefix(base, "LICEN") || strings.HasPrefix(base, "COPYING")
	}) {
		return nil, fmt.Errorf("%s has no licence file in %s", c.name, c.root)
	}
	return found, nil
}

// readNotice reads one licence file. Line endings become line feeds and
// blank lines around the text go, so that the result is the same everywhere.
func readNotice(root, file string) (notice, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return notice{}, err
	}
	rel, err := filepath.Rel(root, file)
	if err != nil {
		return notice{}, err
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.TrimRight(strings.TrimLeft(text, "\n"), " \t\n")
	if text == "" {
		return notice{}, fmt.Errorf("%s is empty", file)
	}
	return notice{name: filepath.ToSlash(rel), text: text}, nil
}

const header = `Third-party notices
===================

The dkcp program contains the components listed here, which are the work of
others. This file holds the licence texts that come with them. dkcp itself is
under the Apache License 2.0, see the file LICENSE.

A component is listed when it is part of the program on at least one platform.

Generated by "just generate". Do not edit.

`

// format returns the text of the notices file.
func format(components []*component) ([]byte, error) {
	var out bytes.Buffer
	out.WriteString(header)
	for _, c := range components {
		fmt.Fprintf(&out, "  %s\n", c.name)
	}
	rule := strings.Repeat("=", 80)
	for _, c := range components {
		notices, err := c.notices()
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&out, "\n%s\n%s\n%s\n", rule, c.name, rule)
		for _, n := range notices {
			fmt.Fprintf(&out, "\n--- %s ---\n\n%s\n", n.name, n.text)
		}
	}
	return out.Bytes(), nil
}
