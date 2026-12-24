package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/descoped/dkcp/cmd/dkcp/internal/codes"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
)

const hashHelp = `Without --check the command prints the content hash of each path, a file or
a directory, exactly as a unit's content_hash is computed (SPEC 4.21.1):

  algorithm:hex  path

The paths are relative to --root, and no read leaves that directory: a path
or a symbolic link that points outside it is refused.

With --check the argument is a manifest. Every content_hash a unit declares
is verified against the content beside the manifest. Each one that does not
verify is printed with its code, and then one summary line:

  file:line:column: error code: message
  file: 3 of 4 content hashes verified

With --json the output is one JSON document. Without --check:

  {"root": ..., "results": [{"path", "algorithm", "value"} or {"path", "error", "message"}]}

With --check:

  {"file": ..., "declared": 4, "verified": 3,
   "units": [{"unit", "path", "line", "column", "status", "code", "message",
              "declared": {"algorithm", "value"}, "observed": {...}, "hints": [...]}]}

"status" is "verified", "mismatch" or "error"; a unit with any status but
"verified" is not verified.

Content that several units name is read once. When the units together need
more than --max-hash-bytes or --max-hash-entries allow, there is no answer:
the exit code is 2, with content_hash_budget_exceeded.

`

func hashCommand() *Command {
	return &Command{
		Name:    "hash",
		Summary: "Print the content hash of files and directories, or check the hashes a manifest declares.",
		Usage:   "[--algorithm <name>] [--root <dir>] [--max-file-bytes <n>] [--max-unit-entries <n>] [--json] <path>...\n       dkcp hash --check [--max-file-bytes <n>] [--max-unit-entries <n>] [--max-hash-bytes <n>] [--max-hash-entries <n>] [--json] [knowledge.yaml]",
		Run:     runHash,
	}
}

func runHash(app *App, fs *flag.FlagSet, args []string) int {
	algorithm := fs.String("algorithm", string(integrity.SHA256), "the hash algorithm: "+hashAlgorithmList())
	rootDir := fs.String("root", "", "the `directory` the paths are relative to and that no read leaves (default: the current directory)")
	check := fs.Bool("check", false, "verify every content_hash the manifest declares")
	asJSON := fs.Bool("json", false, "print one JSON document")
	limit := maxFileFlag(fs, "")
	budget := budgetFlags(fs, "with --check: ")
	withHelp(fs, hashHelp+exitCodesHelp(
		"every hash was computed; with --check, every declared content_hash verified",
		"with --check: a declared content_hash did not verify, or the manifest is refused. Never without --check, which asks no question: a path that cannot be hashed is exit code 2"))
	positional, exit, stop := app.parseInterleaved(fs, args)
	if stop {
		return exit
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	hasher, r := limit()
	if r != nil {
		return app.fail("hash", *asJSON, r)
	}

	ctx, cancel := interruptContext()
	defer cancel()

	if *check {
		switch {
		case set["algorithm"] || set["root"]:
			return app.fail("hash", *asJSON, refuse(ExitUsage, CodeUsage,
				"--check takes the algorithm of each content_hash and the directory of the manifest; --algorithm and --root do not apply"))
		case len(positional) > 1:
			return app.fail("hash", *asJSON, refuse(ExitUsage, CodeUsage, "--check takes one manifest at most, got %d", len(positional)))
		}
		path := defaultManifest
		if len(positional) == 1 {
			path = positional[0]
		}
		if hasher.Budget, r = budget(); r != nil {
			return app.fail("hash", *asJSON, r)
		}
		return runHashCheck(ctx, app, path, hasher, *asJSON)
	}

	if set["max-hash-bytes"] || set["max-hash-entries"] {
		return app.fail("hash", *asJSON, refuse(ExitUsage, CodeUsage, "--max-hash-bytes and --max-hash-entries need --check"))
	}
	alg := integrity.Algorithm(*algorithm)
	if !alg.Supported() {
		return app.fail("hash", *asJSON, refuse(ExitUsage, integrity.CodeAlgorithmUnsupported,
			"unknown algorithm %q: %s", *algorithm, hashAlgorithmList()))
	}
	if len(positional) == 0 {
		return app.fail("hash", *asJSON, refuse(ExitUsage, CodeUsage, "name at least one file or directory, or give --check"))
	}
	dir := *rootDir
	if dir == "" {
		dir = "."
	}
	// Every read goes through the root: the operating system refuses a path
	// or a symbolic link that leaves the directory, so no check on the path
	// string is needed, and none is made.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return app.fail("hash", *asJSON, refuse(ExitUsage, CodeFileUnreadable, "--root %s: %v", dir, underlying(err)))
	}
	defer root.Close()

	out := hashJSON{Root: dir, Results: []hashResult{}}
	exit = ExitOK
	for _, path := range positional {
		res := hashResult{Path: path}
		// The library takes forward slashes on every system.
		d, err := hasher.Hash(ctx, root, filepath.ToSlash(path), alg)
		if err != nil {
			res.Error, res.Message = integrityCode(err), integrityMessage(err, filepath.ToSlash(path))
			exit = ExitUsage
		} else {
			res.Algorithm, res.Value = string(d.Algorithm), d.Value
		}
		out.Results = append(out.Results, res)
	}
	if *asJSON {
		if err := app.writeJSON(out, "  "); err != nil {
			return app.fail("hash", false, refuse(ExitUsage, CodeWriteFailed, "%v", err))
		}
		return exit
	}
	for _, res := range out.Results {
		if res.Error != "" {
			app.errf("dkcp hash: %s: %s [%s]\n", printable(res.Path), printable(res.Message), res.Error)
			continue
		}
		app.outf("%s:%s  %s\n", res.Algorithm, res.Value, printable(res.Path))
	}
	return exit
}

// hashAlgorithmList names the algorithms of a content hash, from the
// package that implements them.
func hashAlgorithmList() string {
	var names []string
	for _, a := range integrity.Algorithms() {
		names = append(names, string(a))
	}
	return strings.Join(names, ", ")
}

// integrityCode returns the stable code of an error of package integrity.
func integrityCode(err error) string {
	var e *integrity.Error
	if errors.As(err, &e) && e != nil {
		return e.Code
	}
	return integrity.CodeUnreadable
}

// integrityMessage returns what an error of package integrity says to a
// person, without its code, which the caller prints in its own place. The
// text is the detail of the error, or else the meaning of its code; the
// text of the operating system, which differs from one system to the next,
// is used only when there is neither. The path inside the error is named
// when it is not the path that was asked for: a file under a directory.
func integrityMessage(err error, asked string) string {
	var e *integrity.Error
	if !errors.As(err, &e) || e == nil {
		return err.Error()
	}
	text := e.Detail
	if text == "" {
		for _, entry := range codes.Lookup(e.Code) {
			if entry.Package == "integrity" && entry.Text != "" {
				// An entry is a sentence; here it follows a colon.
				text = strings.ToLower(entry.Text[:1]) + strings.TrimSuffix(entry.Text[1:], ".")
			}
		}
	}
	if text == "" && e.Err != nil {
		text = underlying(e.Err).Error()
	}
	if e.Path != "" && e.Path != asked {
		return e.Path + ": " + text
	}
	return text
}

// hashJSON is the --json output of hash without --check.
type hashJSON struct {
	// Root is the directory the paths are relative to.
	Root string `json:"root"`
	// Results has one entry for each path, in the order given.
	Results []hashResult `json:"results"`
}

// hashResult is the digest of one path, or why there is none.
type hashResult struct {
	Path      string `json:"path"`
	Algorithm string `json:"algorithm,omitempty"`
	// Value is the digest in lower-case hex.
	Value string `json:"value,omitempty"`
	// Error is the stable code when the path could not be hashed.
	Error   string `json:"error,omitempty"`
	Message string `json:"message,omitempty"`
}

// hashCheckJSON is the --json output of hash --check.
type hashCheckJSON struct {
	// File is the manifest as it was named on the command line.
	File string `json:"file"`
	// Declared is the number of units that declare a content_hash, and
	// Verified the number of those whose content has the declared digest.
	Declared int `json:"declared"`
	Verified int `json:"verified"`
	// Units has one entry for each unit that declares a content_hash, in
	// the order of the manifest.
	Units []unitHash `json:"units"`
}

// digestOf returns the digest for the JSON output, or nil for no digest, so
// that the member is left out.
func digestOf(d integrity.Digest) *integrity.Digest {
	if d.IsZero() {
		return nil
	}
	return &d
}

// unitHash is the result of verifying the content_hash of one unit.
type unitHash struct {
	// Unit is the id of the unit, or "units[n]" for a unit without one.
	Unit string `json:"unit"`
	// Path is the unit's path as the manifest writes it.
	Path string `json:"path,omitempty"`
	// Line and Column are the position of the content_hash block.
	Line   int `json:"line,omitempty"`
	Column int `json:"column,omitempty"`
	// Status is "verified", "mismatch" or "error".
	Status string `json:"status"`
	// Code is empty for a verified unit and the stable code otherwise.
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
	// Declared is the digest the manifest declares, when it is well formed.
	Declared *integrity.Digest `json:"declared,omitempty"`
	// Observed is the digest of the content, when one could be computed.
	Observed *integrity.Digest `json:"observed,omitempty"`
	// Hints name a likely cause of a mismatch, such as crlf_suspected.
	Hints []string `json:"hints,omitempty"`
}

func (u unitHash) verified() bool { return u.Status == string(integrity.StatusVerified) }

// verifyContentHashes verifies every content_hash the manifest declares
// against the content in the directory of the manifest file. The units are
// those the author wrote, a repeated id included: each declared hash is a
// claim, and a claim that does not hold is reported whichever unit makes it.
//
// Reads go through an os.Root opened at the manifest's directory, so a unit
// path or a symbolic link cannot reach a file outside it.
//
// The budget of the hasher bounds all units together. When it is spent there
// is a refusal and no result: a list that leaves hashes out would read as the
// answer about the manifest.
func verifyContentHashes(ctx context.Context, manifestPath string, m *manifest.Manifest, hasher integrity.Hasher) ([]unitHash, *refusal) {
	units := m.Units.Value()
	declared := false
	for i := range units {
		declared = declared || !units[i].ContentHash.IsAbsent()
	}
	if !declared {
		// No directory is opened for a manifest that declares no hash.
		return nil, nil
	}
	dir := filepath.Dir(manifestPath)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, refuse(ExitUsage, CodeFileUnreadable, "%s: %v", dir, underlying(err))
	}
	defer root.Close()
	// The hasher looks for the manifest and its envelope inside a unit: a
	// hash that covers them can never be right.
	hasher.Manifest = filepath.Base(manifestPath)

	var out []unitHash
	for i := range units {
		u := &units[i]
		if u.ContentHash.IsAbsent() {
			continue
		}
		res := unitHash{Unit: u.ID.Value(), Path: u.Path.Value()}
		if res.Unit == "" {
			res.Unit = fmt.Sprintf("units[%d]", i)
		}
		res.Line, res.Column = u.ContentHash.Pos()
		path, hasPath := u.Path.Get()
		switch {
		case u.ContentHash.IsInvalid():
			res.Status, res.Code = string(integrity.StatusError), string(diag.ContentHashMalformed)
			res.Message = "the content_hash is not a mapping of algorithm and value"
		case !hasPath || path == "":
			res.Status, res.Code = string(integrity.StatusError), CodeUnitPathUnusable
			res.Message = "the unit has no usable path, so there is no content to hash"
		default:
			h := u.ContentHash.Value()
			v := hasher.Verify(ctx, root, path, integrity.Digest{
				Algorithm: integrity.Algorithm(h.Algorithm.Value()), Value: h.Value.Value(),
			})
			if v.Code == integrity.CodeBudgetExceeded {
				limit, most := hasher.Budget.Exceeded()
				return nil, refuse(ExitUsage, v.Code, "verifying the content hashes of %s needs more than %d %s; raise %s", manifestPath, most, limit, budgetFlag(limit))
			}
			res.Status, res.Code, res.Hints = string(v.Status), v.Code, v.Hints
			res.Declared, res.Observed = digestOf(v.Declared), digestOf(v.Observed)
			switch {
			case v.Status == integrity.StatusMismatch:
				res.Message = fmt.Sprintf("the content has the digest %s, the manifest declares %s", v.Observed, v.Declared)
			case v.Err != nil:
				res.Message = integrityMessage(v.Err, path)
			}
		}
		out = append(out, res)
	}
	return out, nil
}

// writeHashFailures prints one line for each content hash that did not
// verify, in the form of a diagnostic, and returns how many verified.
func writeHashFailures(t terminal, file string, units []unitHash) (verified int) {
	for _, u := range units {
		if u.verified() {
			verified++
			continue
		}
		var b strings.Builder
		b.WriteString(printable(file))
		if u.Line > 0 {
			fmt.Fprintf(&b, ":%d:%d", u.Line, u.Column)
		}
		fmt.Fprintf(&b, ": error %s: unit %s", u.Code, printable(u.Unit))
		if u.Path != "" {
			fmt.Fprintf(&b, " (%s)", printable(u.Path))
		}
		fmt.Fprintf(&b, ": %s", printable(u.Message))
		for _, hint := range u.Hints {
			if hint == integrity.HintCRLFSuspected {
				b.WriteString("; the content has CRLF line endings, which version control may have written on checkout")
			}
			fmt.Fprintf(&b, " [%s]", hint)
		}
		t.printf("%s\n", b.String())
	}
	return verified
}

func runHashCheck(ctx context.Context, app *App, path string, hasher integrity.Hasher, asJSON bool) int {
	data, r := readManifest(path)
	if r != nil {
		return app.fail("hash", asJSON, r)
	}
	m, ds := manifest.Parse(data, document.Limits{})
	if m == nil || diag.HasErrors(ds) {
		// A manifest that the reader refuses has no units to check. The
		// reason is printed as validate prints it.
		if !asJSON {
			writeDiagnostics(app.err(), path, diag.WithSeverity(ds, diag.SeverityError))
		}
		return app.fail("hash", asJSON, refuse(ExitFindings, CodeManifestInvalid,
			"%s cannot be read as a manifest (%s); run \"dkcp validate\" for the diagnostics", path, firstErrorCode(ds)))
	}
	if m.Units.IsInvalid() || m.Units.Dropped() > 0 {
		// A unit that cannot be read may declare a hash.
		return app.fail("hash", asJSON, refuse(ExitFindings, CodeManifestInvalid,
			"the units of %s cannot all be read; run \"dkcp validate\" for the diagnostics", path))
	}
	units, r := verifyContentHashes(ctx, path, m, hasher)
	if r != nil {
		return app.fail("hash", asJSON, r)
	}

	out := hashCheckJSON{File: path, Declared: len(units), Units: units}
	if out.Units == nil {
		out.Units = []unitHash{}
	}
	for _, u := range units {
		if u.verified() {
			out.Verified++
		}
	}
	if asJSON {
		if err := app.writeJSON(out, "  "); err != nil {
			return app.fail("hash", false, refuse(ExitUsage, CodeWriteFailed, "%v", err))
		}
	} else {
		writeHashFailures(app.out(), path, units)
		if out.Declared == 0 {
			app.outf("%s: no unit declares a content_hash\n", printable(path))
		} else {
			app.outf("%s: %d of %s verified\n", printable(path), out.Verified, contentHashes(out.Declared))
		}
	}
	if out.Verified != out.Declared {
		return ExitFindings
	}
	return ExitOK
}

// contentHashes returns "1 content hash" or "3 content hashes".
func contentHashes(n int) string {
	if n == 1 {
		return "1 content hash"
	}
	return fmt.Sprintf("%d content hashes", n)
}

// firstErrorCode returns the code of the first diagnostic of error
// severity, for a one-line message.
func firstErrorCode(ds []diag.Diagnostic) string {
	for _, d := range ds {
		if d.Severity == diag.SeverityError {
			return string(d.Code)
		}
	}
	return string(diag.RootNotMapping)
}
