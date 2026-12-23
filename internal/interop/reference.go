package interop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// Two files say what made the committed records. They are kept apart because they answer different questions.
//
// reference.json identifies the reference: the upstream tag and commit, the version of each reference package,
// and the versions of the libraries the setup pins. A run on any machine must give the same file; it is part of
// what `just interop` checks.
//
// host.json describes the machine the committed records were made on: operating system, architecture and the
// versions of Node, npm, Python, Java and Maven. A run on another machine does not rewrite it, so that the
// check can pass there; it reports the differences instead.
const (
	referenceFile = "reference.json"
	hostFile      = "host.json"
)

// Reference identifies the reference implementations the records describe.
type Reference struct {
	// Upstream is the repository, tag and commit the reference tools were built from.
	Upstream map[string]string `json:"upstream"`
	// Subjects maps each subject to the version of its package.
	Subjects map[string]string `json:"subjects"`
	// Libraries are the versions of the libraries a reference tool is built with, where the setup fixes them:
	// the YAML parsers of the Python and Java tools.
	Libraries map[string]string `json:"libraries"`
}

// Host is a machine and its toolchain.
type Host struct {
	// Platform is the operating system and architecture, as GOOS/GOARCH.
	Platform string `json:"platform"`
	// Toolchain maps a tool that builds or runs the reference tools to its version.
	Toolchain map[string]string `json:"toolchain"`
}

// Merge returns r with what a run produced laid over it: the upstream it used, and the versions of the subjects
// it ran and of the libraries it built with. Entries of a subject that was not run stay, as its records do.
func (r Reference) Merge(run Reference) Reference {
	out := Reference{Upstream: maps.Clone(run.Upstream), Subjects: map[string]string{}, Libraries: map[string]string{}}
	maps.Copy(out.Subjects, r.Subjects)
	maps.Copy(out.Subjects, present(run.Subjects))
	maps.Copy(out.Libraries, r.Libraries)
	// A library of a tool that is not built on this machine has no version here.
	maps.Copy(out.Libraries, present(run.Libraries))
	return out
}

// Differences lists where the host of a run differs from h, the host the records were made on, one line each.
// A tool the run's host does not have is left out: it produced nothing there.
func (h Host) Differences(run Host) []string {
	var lines []string
	line := func(name, here, recorded string) {
		if recorded == "" {
			recorded = "not recorded"
		}
		lines = append(lines, fmt.Sprintf("%-9s %s here, %s for the committed records", name, here, recorded))
	}
	if run.Platform != h.Platform {
		line("platform", run.Platform, h.Platform)
	}
	for _, tool := range slices.Sorted(maps.Keys(run.Toolchain)) {
		if here := run.Toolchain[tool]; here != "" && here != h.Toolchain[tool] {
			line(tool, here, h.Toolchain[tool])
		}
	}
	return lines
}

// present returns the entries of m that have a value.
func present(m map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		if v != "" {
			out[k] = v
		}
	}
	return out
}

// ReadReference reads the committed reference.json. A missing file is an empty Reference.
func ReadReference(root string) (Reference, error) {
	var r Reference
	_, err := readDataFile(root, referenceFile, &r)
	return r, err
}

// WriteReference writes reference.json.
func WriteReference(root string, r Reference) error {
	r.Subjects, r.Libraries = present(r.Subjects), present(r.Libraries)
	return writeDataFile(root, referenceFile, r)
}

// ReadHost reads the committed host.json. The boolean is false when there is none.
func ReadHost(root string) (Host, bool, error) {
	var h Host
	found, err := readDataFile(root, hostFile, &h)
	return h, found, err
}

// WriteHost writes host.json.
func WriteHost(root string, h Host) error {
	h.Toolchain = present(h.Toolchain)
	return writeDataFile(root, hostFile, h)
}

func readDataFile(root, name string, into any) (bool, error) {
	path := filepath.Join(root, filepath.FromSlash(DataDir), name)
	data, err := readBounded(path, 1<<20)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return false, fmt.Errorf("%s: %w", path, err)
	}
	return true, nil
}

func writeDataFile(root, name string, v any) error {
	out, err := canonicalJSON(v)
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(root, filepath.FromSlash(DataDir), name), out)
}
