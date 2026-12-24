package cli

import (
	"bytes"
	"crypto/rand"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/sync"
	"github.com/descoped/dkcp/validate"
)

// What the commands that keep a manifest share: sync, check and accept.

// projectFiles is a manifest file and the directory it describes.
type projectFiles struct {
	// path is the manifest as it was named on the command line.
	path string
	// data is its content. A change is written only over these bytes.
	data []byte
	// root is the directory of the manifest, and name the manifest in it.
	root *os.Root
	name string
}

// openProject reads the manifest and opens its directory. The caller closes
// the root. A manifest that is a symbolic link to a file outside its
// directory is refused here, before any work: the rules about files do not
// look one up either.
func openProject(path string) (*projectFiles, *refusal) {
	data, r := readManifest(path)
	if r != nil {
		return nil, r
	}
	if _, _, r := realManifest(path); r != nil {
		return nil, r
	}
	root, name, r := openManifestRoot(path, "")
	if r != nil {
		return nil, r
	}
	return &projectFiles{path: path, data: data, root: root, name: name}, nil
}

// signatureStale returns the warning that the signature file beside the
// manifest does not cover it after a change, when there is such a file. With
// written false the change is only shown, and the file still covers the
// manifest that is there.
func (p *projectFiles) signatureStale(written bool) []diag.Diagnostic {
	if _, err := p.root.Lstat(p.name + signature.EnvelopeSuffix); err != nil {
		return nil
	}
	says := ` does not cover the changed manifest; sign it again with "dkcp sign"`
	if !written {
		says = ` will not cover the manifest once these changes are written; sign it again after that with "dkcp sign"`
	}
	return []diag.Diagnostic{{Code: diag.SignatureStale, Severity: diag.SeverityWarning,
		Message: "the signature file " + quoted(p.path+signature.EnvelopeSuffix) + says}}
}

// manifestArgument returns the one manifest a command was given, or the
// default.
func manifestArgument(positional []string) (string, *refusal) {
	switch len(positional) {
	case 0:
		return defaultManifest, nil
	case 1:
		return positional[0], nil
	}
	return "", refuse(ExitUsage, CodeUsage, "one manifest at most, got %d", len(positional))
}

// limitFlags declares the limits on reading that a real project can meet,
// see the validate command.
func limitFlags(fs *flag.FlagSet) func() (validate.FileLimits, *refusal) {
	entries := fs.Int("max-dir-entries", validate.DefaultMaxDirEntries, "the most directory entries listed. Raise it for a unit in a very large directory")
	budget := budgetFlags(fs, "")
	one := maxFileFlag(fs, "")
	return func() (validate.FileLimits, *refusal) {
		return fileLimits(*entries, budget, one)
	}
}

// fileLimits reads the limits of the rules about files from their flags.
func fileLimits(entries int, budget func() (*integrity.Budget, *refusal), one func() (integrity.Hasher, *refusal)) (validate.FileLimits, *refusal) {
	if entries < 1 {
		return validate.FileLimits{}, refuse(ExitUsage, CodeUsage, "--max-dir-entries must be at least 1")
	}
	all, r := budget()
	if r != nil {
		return validate.FileLimits{}, r
	}
	hasher, r := one()
	return validate.FileLimits{MaxDirEntries: entries, MaxHashBytes: all.MaxBytes, MaxHashEntries: all.MaxEntries, Hasher: hasher}, r
}

// budgetFlags declares the limits on what is read to hash the content of all
// units together. Every command that hashes the units of a manifest has them,
// because a command over the budget has no answer until it is raised. prefix
// goes before the text of each flag.
func budgetFlags(fs *flag.FlagSet, prefix string) func() (*integrity.Budget, *refusal) {
	size := fs.Int64("max-hash-bytes", integrity.DefaultMaxRunBytes, prefix+"the most `bytes` hashed for all units together. Raise it for a project with more hashed content")
	entries := fs.Int("max-hash-entries", integrity.DefaultMaxRunEntries, prefix+"the most entries (files, directories and links) hashed for all directory units together. Raise it for a project with more files in such units")
	return func() (*integrity.Budget, *refusal) {
		if *size < 1 || *entries < 1 {
			return nil, refuse(ExitUsage, CodeUsage, "--max-hash-bytes and --max-hash-entries must be at least 1")
		}
		return &integrity.Budget{MaxBytes: *size, MaxEntries: *entries}, nil
	}
}

// budgetFlag names the flag that raises a limit of the budget.
func budgetFlag(limit integrity.Limit) string {
	if limit == integrity.LimitEntries {
		return "--max-hash-entries"
	}
	return "--max-hash-bytes"
}

// maxFileFlag declares the limits on the content of one unit: the bytes of
// one file, and the entries of one directory. Every command that hashes has
// them: a unit over a limit keeps a sync and a check from an answer, and a
// hash written with a higher limit has to verify with the same one. prefix
// goes before the text of each flag.
func maxFileFlag(fs *flag.FlagSet, prefix string) func() (integrity.Hasher, *refusal) {
	size := fs.Int64("max-file-bytes", integrity.DefaultMaxFileSize, prefix+"the largest file hashed, in `bytes`. Raise it for a project with a larger file")
	entries := fs.Int("max-unit-entries", integrity.DefaultMaxEntries, prefix+"the most entries (files, directories and links) under one directory unit. Raise it for a unit with a larger tree")
	return func() (integrity.Hasher, *refusal) {
		if *size < 1 || *entries < 1 {
			return integrity.Hasher{}, refuse(ExitUsage, CodeUsage, "--max-file-bytes and --max-unit-entries must be at least 1")
		}
		// A directory may hold the file, so its limit is at least as high.
		return integrity.Hasher{MaxFileSize: *size, MaxTotalSize: max(*size, integrity.DefaultMaxTotalSize), MaxEntries: *entries}, nil
	}
}

// notReadHelp tells a person what to do about content that was not read.
const notReadHelp = "raise the limit the diagnostics name (--max-file-bytes, --max-unit-entries, --max-hash-bytes, --max-hash-entries or --max-dir-entries), or make the file readable"

// hashPolicies are the values of --hashes.
var hashPolicies = map[string]sync.HashPolicy{"all": sync.HashAll, "existing": sync.HashExisting}

func hashesFlag(fs *flag.FlagSet) func() (sync.HashPolicy, *refusal) {
	value := fs.String("hashes", "all", "which units have a content_hash: `all`, or \"existing\" for those that declare one")
	return func() (sync.HashPolicy, *refusal) {
		policy, ok := hashPolicies[*value]
		if !ok {
			return 0, refuse(ExitUsage, CodeUsage, "--hashes %q is not \"all\" or \"existing\"", *value)
		}
		return policy, nil
	}
}

// manifestInvalid refuses a manifest that a command would work on.
func manifestInvalid(path string, errs []diag.Diagnostic) *refusal {
	return refuse(ExitFindings, CodeManifestInvalid, "%s is invalid (%s); \"dkcp validate\" says more", path, plural(len(errs), "error"))
}

// syncRefusal gives an error of package sync its exit code. A manifest that
// is invalid is a "no" about it; the others say that there is no answer.
func syncRefusal(path string, err error) (*refusal, []diag.Diagnostic) {
	var e *sync.Error
	if !errors.As(err, &e) {
		return refuse(ExitUsage, CodeUsage, "%s: %v", path, err), nil
	}
	if e.Code == diag.SyncManifestInvalid {
		errs := diag.WithSeverity(e.Diagnostics, diag.SeverityError)
		return manifestInvalid(path, errs), errs
	}
	text := messageOf(e.Diagnostics, e.Code)
	if text == "" {
		text = e.Error()
	}
	return refuse(ExitUsage, string(e.Code), "%s: %s", path, text), nil
}

// refusalWithJSON is refusalJSON with the diagnostics behind the refusal.
type refusalWithJSON struct {
	refusalJSON
	Diagnostics []diag.Diagnostic `json:"diagnostics,omitempty"`
}

// failWith is fail for a refusal with diagnostics behind it.
func (a *App) failWith(command string, asJSON bool, file string, r *refusal, ds []diag.Diagnostic) int {
	if asJSON {
		doc := refusalWithJSON{refusalJSON: refusalJSON{Error: r.code, Message: r.message}, Diagnostics: ds}
		if err := a.writeJSON(doc, "  "); err == nil {
			return r.exit
		}
	}
	writeDiagnostics(a.err(), file, ds)
	return a.fail(command, false, r)
}

// writeChanges prints one line for each planned change of a field.
func writeChanges(t terminal, file string, changes []sync.Change) {
	shown := func(value string) string {
		if value == "" {
			return "(none)"
		}
		return value
	}
	for _, c := range changes {
		where := "root"
		if c.Index >= 0 {
			where = "unit " + c.Unit
		}
		t.printf("%s: %s: %s: %s -> %s [%s]\n", file, where, c.Field, shown(c.Old), shown(c.New), string(c.Reason))
	}
}

// replaceManifest writes the changed manifest in place of the one that was
// read, through a temporary file in the same directory and a rename. The
// permission bits stay.
//
// The manifest can be a symbolic link. The file behind it is replaced and
// the link stays, but only when that file is in the directory the manifest
// was named in: a repository must not be able to make a tool write
// somewhere else. Everything is done through an os.Root at that directory,
// so a link that is put in later does not lead out of it either.
//
// The file is read again straight before the rename, and is left alone when
// it is not what the change was made from. A write between that read and the
// rename is still lost; no portable call closes that gap.
func (p *projectFiles) replaceManifest(changed []byte) *refusal {
	failed := func(err error) *refusal {
		return refuse(ExitUsage, CodeWriteFailed, "%s: %v; nothing was written", p.path, underlying(err))
	}
	dir, name, r := realManifest(p.path)
	if r != nil {
		return r
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return failed(err)
	}
	defer root.Close()
	info, err := root.Lstat(name)
	switch {
	case err != nil:
		return failed(err)
	case !info.Mode().IsRegular():
		return refuse(ExitUsage, CodeFileNotRegular, "%s: not a regular file; nothing was written", p.path)
	case info.Mode().Perm()&0o200 == 0:
		// A rename would replace it all the same: it asks for the right to
		// write the directory only.
		return failed(errors.New("the file is read-only"))
	}

	temp := filepath.Join(filepath.Dir(name), "."+filepath.Base(name)+"."+rand.Text()+".tmp")
	f, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return failed(err)
	}
	_, err = f.Write(changed)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = root.Chmod(temp, info.Mode().Perm())
	}
	var now []byte
	if err == nil {
		now, err = readInRoot(root, name)
	}
	if err == nil && !bytes.Equal(now, p.data) {
		root.Remove(temp)
		return refuse(ExitUsage, CodeFileChanged, "%s was changed by something else while the command ran; nothing was written, run it again", p.path)
	}
	if err == nil {
		err = root.Rename(temp, name)
	}
	if err != nil {
		root.Remove(temp)
		return failed(err)
	}
	return nil
}

// realManifest returns the directory the manifest was named in and the path
// of the file in it, both without symbolic links.
func realManifest(path string) (dir, name string, r *refusal) {
	unreadable := func(err error) (string, string, *refusal) {
		return "", "", refuse(ExitUsage, CodeFileUnreadable, "%s: %v", path, underlying(err))
	}
	dir, err := realPath(filepath.Dir(path))
	if err != nil {
		return unreadable(err)
	}
	file, err := realPath(path)
	if err != nil {
		return unreadable(err)
	}
	if name, err = filepath.Rel(dir, file); err != nil || !filepath.IsLocal(name) {
		return "", "", refuse(ExitUsage, CodeLinkLeavesDirectory, "%s is a symbolic link to a file outside its directory", path)
	}
	return dir, name, nil
}

// realPath returns the absolute path without symbolic links.
func realPath(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	return filepath.Abs(real)
}

func readInRoot(root *os.Root, name string) ([]byte, error) {
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxManifestBytes+1))
}
