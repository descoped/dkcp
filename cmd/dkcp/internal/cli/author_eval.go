package cli

import (
	"bytes"
	"crypto/rand"
	"errors"
	"flag"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/descoped/dkcp/author"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/eval"
	"github.com/descoped/dkcp/internal/rootfs"
	"github.com/descoped/dkcp/query"
)

// caseFile is the file of cases of "dkcp eval generate" and "dkcp tune".
type caseFile struct {
	// path is the file as a person names it.
	path string
	// root is the directory that the file is written in, and name the file in
	// it. close closes the root when it is not that of the manifest.
	root  *os.Root
	name  string
	close func()
	// read is the content when the run began, and nil when there was no file.
	read []byte
	// content is read with the added new cases, and suite what it says.
	content []byte
	suite   *eval.Suite
	added   int
}

// newCase is a case that a model wrote.
type newCase struct {
	ID        string   `json:"id"`
	Question  string   `json:"question"`
	Expect    []string `json:"expect,omitempty"`
	NotExpect []string `json:"not_expect,omitempty"`
}

// casesPath is the file of cases as a person names it.
func (r *authorRun) casesPath(given string) string {
	if given != "" {
		return given
	}
	return filepath.ToSlash(filepath.Join(filepath.Dir(r.path), eval.DefaultFile))
}

// openCases reads the file of cases before anything is sent. What is wrong with
// it, and whatever would keep a new case from being written, is refused here.
func (r *authorRun) openCases(given string) (*refusal, []diag.Diagnostic) {
	f := &caseFile{path: r.casesPath(given), root: r.p.root, name: r.beside(eval.DefaultFile), close: func() {}, suite: &eval.Suite{}}
	r.cases = f
	if r.op == author.OpTune {
		var refused *refusal
		if given == "" {
			f.read, refused = readBesideManifest(r.path, eval.DefaultFile, f.path)
		} else {
			f.read, refused = readEvalFile(given)
		}
		if refused != nil {
			return refused, nil
		}
	} else {
		if given != "" {
			root, err := os.OpenRoot(filepath.Dir(given))
			if err != nil {
				return refuse(ExitUsage, CodeFileUnreadable, "%s: %v", f.path, underlying(err)), nil
			}
			f.root, f.name, f.close = root, filepath.Base(given), func() { root.Close() }
		}
		var refused *refusal
		if f.read, refused = f.look(); refused != nil {
			f.close()
			return refused, nil
		}
	}
	refused, ds := r.checkCases()
	if refused != nil {
		f.close()
	}
	return refused, ds
}

// checkCases reads the cases and asks their questions once.
func (r *authorRun) checkCases() (*refusal, []diag.Diagnostic) {
	f := r.cases
	invalid := func(ds []diag.Diagnostic) (*refusal, []diag.Diagnostic) {
		return refuse(ExitUsage, CodeEvalFileInvalid, "%s cannot be used (%s), so nothing was sent", f.path,
			plural(len(diag.WithSeverity(ds, diag.SeverityError)), "error")), ds
	}
	if f.read != nil {
		suite, ds := eval.Parse(f.read)
		if suite == nil {
			return invalid(ds)
		}
		f.content, f.suite = f.read, suite
	}
	report, ds, refused := r.askCases(f.suite)
	switch {
	case ds != nil:
		return invalid(ds)
	case refused != nil:
		return refused, nil
	}
	if r.op == author.OpTune {
		r.before, r.measured, r.shown = report, report, r.showable(f.suite)
		return r.enoughCases(), nil
	}
	// A case that no file has shows whether one can be added.
	probe := eval.Case{ID: f.freeID("probe"), Question: "A probe?", Expect: []eval.UnitRef{{ID: "probe"}}, Draft: true}
	if _, _, err := eval.Append(f.content, []eval.Case{probe}); err != nil {
		return invalid(caseDiagnostics(err))
	}
	return nil, nil
}

// askCases asks the questions of a suite of the manifest with what it includes,
// as "dkcp eval" does without a flag. It returns a report, or the diagnostics
// of cases that cannot be run, or a refusal.
func (r *authorRun) askCases(suite *eval.Suite) (*eval.Report, []diag.Diagnostic, *refusal) {
	none := flag.NewFlagSet("eval", flag.ContinueOnError)
	req, refused := addRequestFlags(none).request(none, func() time.Time { return r.now })
	if refused != nil {
		return nil, nil, refused
	}
	report, err := eval.Run(r.ctx, r.all, suite, askedAs(req))
	var invalid *eval.InvalidError
	var asked *query.Error
	switch {
	case errors.As(err, &invalid):
		return nil, invalid.Diagnostics, nil
	case errors.As(err, &asked):
		return nil, nil, refuse(ExitUsage, asked.Code, "%s", asked.Message)
	case err != nil:
		return nil, nil, refuse(ExitUsage, CodeUsage, "%v", err)
	}
	return report, nil, nil
}

func caseDiagnostics(err error) []diag.Diagnostic {
	var invalid *eval.InvalidError
	if errors.As(err, &invalid) {
		return invalid.Diagnostics
	}
	return []diag.Diagnostic{{Code: diag.EvalNotEditable, Severity: diag.SeverityError, Message: err.Error()}}
}

// expects reports whether a case names the unit in expect.
func (f *caseFile) expects(id string) bool {
	return slices.ContainsFunc(f.suite.Cases, func(c eval.Case) bool { return names(c.Expect, id) })
}

func names(refs []eval.UnitRef, id string) bool {
	return slices.ContainsFunc(refs, func(ref eval.UnitRef) bool { return ref.ID == id })
}

// freeID returns the first of base-1, base-2 and so on that no case has.
func (f *caseFile) freeID(base string, also ...eval.Case) string {
	for n := 1; ; n++ {
		id := base + "-" + strconv.Itoa(n)
		same := func(c eval.Case) bool { return c.ID == id }
		if !slices.ContainsFunc(f.suite.Cases, same) && !slices.ContainsFunc(also, same) {
			return id
		}
	}
}

// addCases adds what a model wrote about a unit to the cases of the run. The
// new file is read as "dkcp eval" reads it, and every new case is asked, before
// anything counts. When one of them cannot be asked, none is added: an answer is
// taken whole or refused.
func (r *authorRun) addCases(unit *authorUnit, q *author.EvalQuestions) {
	f := r.cases
	var cases []eval.Case
	add := func(base string, questions []string, expected bool) {
		for _, question := range questions {
			key := eval.QuestionKey(question)
			same := func(c eval.Case) bool { return eval.QuestionKey(c.Question) == key }
			if slices.ContainsFunc(f.suite.Cases, same) || slices.ContainsFunc(cases, same) {
				unit.RepeatedQuestions = append(unit.RepeatedQuestions, question)
				continue
			}
			c := eval.Case{ID: f.freeID(base, cases...), Question: question, Draft: true}
			shown := newCase{ID: c.ID, Question: question}
			if expected {
				c.Expect, shown.Expect = []eval.UnitRef{{ID: unit.ID}}, []string{unit.ID}
			} else {
				c.NotExpect, shown.NotExpect = []eval.UnitRef{{ID: unit.ID}}, []string{unit.ID}
			}
			cases, unit.Cases = append(cases, c), append(unit.Cases, shown)
		}
	}
	add(unit.ID, q.ShouldAnswer, true)
	add(unit.ID+"-not", q.ShouldNotAnswer, false)
	unit.Outcome = outcomeGenerated
	if len(cases) == 0 {
		return
	}
	_, ds, refused := r.askCases(&eval.Suite{Cases: cases})
	if refused != nil {
		r.broken = refused
		return
	}
	if ds == nil {
		content, suite, err := eval.Append(f.content, cases)
		if err == nil {
			f.content, f.suite, f.added = content, suite, f.added+len(cases)
			return
		}
		ds = caseDiagnostics(err)
	}
	unit.Outcome, unit.Cases, unit.RepeatedQuestions = outcomeRefused, nil, nil
	for _, d := range ds {
		unit.Problems = append(unit.Problems, authorProblem{Code: string(d.Code), Field: d.Path, Message: d.Message})
	}
}

// look reads the file through its place in the root. Nothing on the way there
// may be a symbolic link: an os.Root keeps a link inside the directory, and
// inside it a link could still lead the write to another file.
func (f *caseFile) look() ([]byte, *refusal) {
	notRegular := func(what string) ([]byte, *refusal) {
		return nil, refuse(ExitUsage, CodeFileNotRegular, "%s: %s; nothing is written through it", f.path, what)
	}
	unreadable := func(err error) ([]byte, *refusal) {
		return nil, refuse(ExitUsage, CodeFileUnreadable, "%s: %v", f.path, underlying(err))
	}
	if dir := path.Dir(f.name); dir != "." {
		info, err := f.root.Lstat(dir)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, nil
		case err != nil:
			return unreadable(err)
		case !info.IsDir():
			return notRegular("its directory is a symbolic link or no directory")
		}
	}
	info, err := f.root.Lstat(f.name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return unreadable(err)
	case !info.Mode().IsRegular():
		return notRegular("not a regular file")
	}
	file, err := rootfs.OpenRead(f.root, f.name)
	if err != nil {
		return unreadable(err)
	}
	defer file.Close()
	data, err := rootfs.ReadRegular(file, eval.MaxFileBytes)
	switch {
	case errors.Is(err, rootfs.ErrTooLarge):
		return nil, evalFileTooLarge(f.path)
	case err != nil:
		return unreadable(err)
	case data == nil:
		data = []byte{} // an empty file is there
	}
	return data, nil
}

// write puts the new content in place of what was read, through a temporary
// file in the same directory and a rename. As for the manifest, the file is read
// again straight before the rename and left alone when it is another one.
func (f *caseFile) write() *refusal {
	failed := func(err error) *refusal {
		return refuse(ExitUsage, CodeWriteFailed, "%s: %v; nothing was written", f.path, underlying(err))
	}
	if dir := path.Dir(f.name); dir != "." {
		if err := f.root.MkdirAll(dir, 0o755); err != nil {
			return failed(err)
		}
	}
	mode := fs.FileMode(0o644)
	if info, err := f.root.Lstat(f.name); err == nil {
		if mode = info.Mode().Perm(); mode&0o200 == 0 {
			// A rename would replace it all the same.
			return failed(errors.New("the file is read-only"))
		}
	}
	temp := path.Join(path.Dir(f.name), "."+rand.Text()+".tmp")
	file, err := f.root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return failed(err)
	}
	_, err = file.Write(f.content)
	if err == nil {
		err = file.Sync()
	}
	if cerr := file.Close(); err == nil {
		err = cerr
	}
	if err == nil && f.read != nil {
		err = f.root.Chmod(temp, mode)
	}
	var refused *refusal
	if err == nil {
		var now []byte
		now, refused = f.look()
		if refused == nil && (!bytes.Equal(now, f.read) || (now == nil) != (f.read == nil)) {
			refused = refuse(ExitUsage, CodeFileChanged, "%s was changed by something else while the command ran; nothing was written, run it again", f.path)
		}
		if refused == nil {
			err = f.root.Rename(temp, f.name)
		}
	}
	if err != nil {
		refused = failed(err)
	}
	if refused != nil {
		f.root.Remove(temp)
	}
	return refused
}

// printCases prints the new cases of a unit.
func (r *authorRun) printCases(unit *authorUnit) {
	for _, c := range unit.Cases {
		wants := "expect"
		if len(c.NotExpect) > 0 {
			wants = "not_expect"
		}
		r.app.outf("  %s: %s, %s %s\n", c.ID, quoted(c.Question), wants, unit.ID)
	}
	for _, question := range unit.RepeatedQuestions {
		r.app.outf("  there already: %s\n", quoted(question))
	}
}
