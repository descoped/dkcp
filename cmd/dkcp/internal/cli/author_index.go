package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/descoped/dkcp/author"
	"github.com/descoped/dkcp/cmd/dkcp/internal/composed"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/internal/rootfs"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/sync"
	"github.com/descoped/dkcp/trust"
	"github.com/descoped/dkcp/validate"
)

func indexCommand() *Command { return newIndexCommand(time.Now) }

func newIndexCommand(now func() time.Time) *Command {
	c := authorCommand{name: "index", op: author.OpIndex, does: "embed", now: now}
	return &Command{
		Name:    c.name,
		Summary: "Let a model make a vector of each unit, for the experimental scorer hybrid of query and eval.",
		Usage:   authorUsage,
		Run:     c.run,
	}
}

const indexHelp = `An embedding model gives a vector for the text of each unit: its intent, its
triggers and, when hints.summary_unit names one, its summary. "dkcp query
--scorer hybrid" and "dkcp eval --scorer hybrid" compare the vector of a question
with them. The scorer is an experiment; "dkcp help query" has what was measured.

Without --write nothing is written. With it the vectors go to .kcp/index/ beside
the manifest, one file for each provider and model, with a digest of each text.
Without a unit id all units are taken, those of included manifests too. Only a
unit whose text changed is embedded again. A unit that left the manifest or is
held back has no vector in the written file.

A summary that cannot be read, or is not the content the manifest describes, is
left out of the text, and the output says so. A text is cut at 8,000 characters.
A symbolic link on the way to the file (index_file_foreign) and a file that this
command did not write (index_invalid) are never replaced. The file does not know
the address of a server: delete it when --base-url names another server with a
model of the same name. The file is a cache:
keep it out of version control, with .kcp/index/ in .gitignore.
`

const embedProviderHelp = `
The text is sent to a provider that you name, and never without one:

  --provider or $DKCP_EMBED_PROVIDER  openai, gemini, openrouter or
                                      openai_compatible (with a base URL)
  --model    or $DKCP_EMBED_MODEL     the embedding model; there is no default
  --base-url or $DKCP_EMBED_BASE_URL  another address, such as a local server
  --key-env  or $DKCP_EMBED_KEY_ENV   the variable that holds the API key

The variables are read only when --provider is not given. DKCP_PROVIDER and
DKCP_MODEL do not count here: they name a model that writes texts. The key comes
from the usual variable of the provider (OPENAI_API_KEY, GEMINI_API_KEY or
GOOGLE_API_KEY, OPENROUTER_API_KEY); a server on this machine may need none.
`

const indexOutputHelp = `
Before the first call the command prints on standard error the provider, the
units it sends and the units it holds back, and first the warnings about the
manifests it includes, such as an exclude that names no unit
(composition_target_unknown).

A unit is held back by what the manifest says about it or about its summary, by
the rules and with the codes of "dkcp draft". --include-sensitive <unit id> sends
that unit all the same; it does not lift a denial. A unit whose indexing is
read-only or denies index is held back from this command alone (index_denied),
and so is the text that such a summary would go into. The same holds for one that
denies cache-permanently (cache_permanently_denied), because the file is kept.

--dry-run prints how many calls and bytes would be sent, needs no key and sends
nothing. One call has up to 100 texts; --max-calls bounds the calls of one run.
Vectors are kept in the cache of the other commands (dkcp/author), so "dkcp
index" and then "dkcp index --write" is paid once. That of a unit with the
restriction no-logging is not kept there.

With --json the result is one JSON document, with the members of "dkcp draft":

  {"file", "command", "verdict": "nothing_to_do", "dry_run", "unchanged",
     "changes" or "written",
   "complete", "provider", "model", "base_url",
   "units": [{"id", "path", "outcome": "embedded", "current", "would_send",
     "held_back", "left", "refused", "failed" or "not_sent",
     "problems": [{"code", "field", "message"}], "overridden": [codes],
     "cached"}],
   "changes": [], "files": [paths written], "diagnostics": [...],
   "usage": {"calls", "bytes", "input_tokens", "output_tokens",
     "cache_hits"},
   "index": {"file", "vectors", "dimensions"}}

`

// indexJSON says what is in the index file, or would be.
type indexJSON struct {
	File string `json:"file"`
	// Vectors is the number of units with a vector, and Dimensions the length of
	// each, 0 when there is none.
	Vectors    int `json:"vectors"`
	Dimensions int `json:"dimensions"`
}

// vectorFile is the index of "dkcp index" and of the scorer hybrid.
type vectorFile struct {
	// name is the file in the directory of the manifest, and shown its path as
	// a person writes it.
	name, shown string
	// read is the content when the run began, nil when there was no file, and
	// old what it says.
	read []byte
	old  *author.Index
	// texts is what is embedded of each unit of the composed manifest, and
	// fresh the new vectors, both by the position of the unit.
	texts []unitText
	fresh map[int]author.Vector
}

// unitText is what is embedded of one unit.
type unitText struct {
	text string
	// policies are those of the unit and of its summary.
	policies []author.Policy
	// note says why the summary of the unit was left out.
	note *authorProblem
}

// unitTexts returns the text of every unit of m. index, query and eval all make
// it here, because a vector counts only for the text it was made from.
func unitTexts(ctx context.Context, manifestPath, rootDir string, m *manifest.Manifest, resolved *composed.Resolution) ([]unitText, *refusal) {
	units := m.Units.Value()
	position := map[string]int{}
	for i := range units {
		if _, seen := position[units[i].ID.Value()]; !seen {
			position[units[i].ID.Value()] = i
		}
	}
	var wanted []int // the units that are the summary of another
	for i := range units {
		if at, ok := position[units[i].Hints.Value().SummaryUnit.Value()]; ok && at != i && !slices.Contains(wanted, at) {
			wanted = append(wanted, at)
		}
	}
	type summary struct {
		text    string
		problem *authorProblem
	}
	summaries := map[int]summary{}
	if len(wanted) > 0 {
		root, name, refused := openManifestRoot(manifestPath, rootDir)
		if refused != nil {
			return nil, refused
		}
		defer root.Close()
		serve := trust.ServeOptions{Hasher: integrity.Hasher{Manifest: name}}
		if resolved != nil {
			var manifests []string
			for _, source := range resolved.Sources {
				manifests = append(manifests, source.ID.Name)
			}
			serve.Manifests = trust.ManifestFiles(root, manifests)
		}
		some := make([]manifest.Unit, len(wanted))
		for n, at := range wanted {
			some[n] = units[at]
		}
		reduced := *m
		reduced.Units = manifest.Some(some)
		contents, found := validate.Contents(&reduced, validate.Options{Root: root, ManifestPath: name, Context: ctx})
		if contents == nil {
			return nil, refuse(ExitUsage, string(diag.RootUnusable), "%s: %s", manifestPath, messageOf(found, diag.RootUnusable))
		}
		for n, at := range wanted {
			data, problem := readContent(root, path.Join(path.Dir(name), some[n].Path.Value()), serve, &some[n], contents[n])
			if _, ours := sync.SummarySource(data); ours {
				_, data, _ = bytes.Cut(data, []byte("\n")) // the digest line is no text
			}
			summaries[at] = summary{string(data), problem}
		}
	}

	texts := make([]unitText, len(units))
	for i := range units {
		u := &units[i]
		t := unitText{policies: []author.Policy{author.PolicyOf(m, u)}}
		text := ""
		if at, ok := position[u.Hints.Value().SummaryUnit.Value()]; ok && at != i {
			s := summaries[at]
			text = s.text
			if s.problem != nil {
				t.note = &authorProblem{Code: s.problem.Code, Field: "hints.summary_unit", Message: "embedded without its summary: " + s.problem.Message}
			} else {
				t.policies = append(t.policies, author.PolicyOf(m, &units[at]))
			}
		}
		t.text = author.IndexText(u.Intent.Value(), u.EffectiveTriggers(), text)
		texts[i] = t
	}
	return texts, nil
}

// openVectors reads the index of a provider and a model beside the manifest.
// A file that is not such an index is refused, whoever asks.
func openVectors(root *os.Root, manifestName, manifestPath, provider, model string) (*vectorFile, *refusal) {
	name := author.IndexPath(provider, model)
	f := &vectorFile{name: path.Join(path.Dir(manifestName), name), shown: filepath.ToSlash(filepath.Join(filepath.Dir(manifestPath), name))}
	if refused := f.look(root); refused != nil || f.read == nil {
		return f, refused
	}
	var err error
	if f.old, err = author.ParseIndex(f.read); err == nil {
		err = f.old.MadeWith(provider, model)
	}
	if err != nil {
		return f, f.refuse(err)
	}
	return f, nil
}

// look reads the file.
func (f *vectorFile) look(root *os.Root) *refusal {
	data, there, err := readOwnFile(root, f.name, author.MaxIndexBytes)
	switch {
	case errors.Is(err, rootfs.ErrTooLarge):
		return refuse(ExitUsage, string(author.CodeIndexTooLarge), "%s is larger than %d bytes, the limit for an index", f.shown, author.MaxIndexBytes)
	case errors.Is(err, rootfs.ErrNotRegular):
		return refuse(ExitUsage, CodeIndexFileForeign, "%s: it, or a directory on the way, is not a plain file or directory", f.shown)
	case err != nil:
		return refuse(ExitUsage, CodeFileUnreadable, "%s: %v", f.shown, underlying(err))
	}
	if f.read = nil; there {
		f.read = append([]byte{}, data...)
	}
	return nil
}

// refuse is an error about the index as a refusal.
func (f *vectorFile) refuse(err error) *refusal {
	var e *author.IndexError
	if !errors.As(err, &e) {
		return refuse(ExitUsage, string(author.CodeIndexInvalid), "%s: %v", f.shown, err)
	}
	return refuse(ExitUsage, string(e.Code), "%s: %s; delete the file and run \"dkcp index --write\" to make it again", f.shown, e.Message)
}

// current returns the old vector of a unit when it was made from its text as it
// is now.
func (f *vectorFile) current(id string, i int) author.Vector {
	if f.old == nil {
		return nil
	}
	for n := range f.old.Entries {
		if e := &f.old.Entries[n]; e.ID == id {
			if e.TextSHA256 == author.TextDigest(f.texts[i].text) {
				return e.Vector
			}
			return nil
		}
	}
	return nil
}

// chooseTexts reads the index that is there, and says for each unit of the run
// whether its text is sent.
func (r *authorRun) chooseTexts() *refusal {
	var refused *refusal
	if r.vectors, refused = openVectors(r.p.root, r.p.name, r.path, r.settings.config.Provider, r.settings.model()); refused != nil {
		return refused
	}
	if r.vectors.texts, refused = unitTexts(r.ctx, r.path, r.rootDir, r.m, r.resolved); refused != nil {
		return refused
	}
	r.vectors.fresh = map[int]author.Vector{}
	for _, unit := range r.units {
		if unit.Outcome != "" {
			continue
		}
		t := r.vectors.texts[unit.index]
		decision := r.mayEmbed(unit.index)
		switch {
		case !decision.Send:
			unit.Outcome = outcomeHeldBack
			for _, code := range decision.Reasons {
				unit.Problems = append(unit.Problems, authorProblem{Code: string(code), Message: "the manifest speaks against sending the unit to a model for an index"})
			}
			continue
		case t.text == "":
			unit.leave(CodeContentUnreadable, "intent", "the unit has no intent, trigger or summary to embed")
			continue
		case r.vectors.current(unit.ID, unit.index) != nil:
			unit.Outcome = outcomeCurrent
		default:
			unit.Overridden, unit.content = decision.Reasons, []byte(t.text)
		}
		if t.note != nil {
			unit.Problems = append(unit.Problems, *t.note)
		}
	}
	return nil
}

func (r *authorRun) mayEmbed(i int) author.Decision {
	return author.MayIndex(r.vectors.texts[i].policies, slices.Contains(r.settings.include, r.m.Units.Value()[i].ID.Value()))
}

// embed asks for the vectors, many texts in a call.
func (r *authorRun) embed() {
	open := r.open()
	if len(open) == 0 {
		return
	}
	in := make([]author.UnitText, len(open))
	for n, unit := range open {
		in[n] = author.UnitText{Text: r.vectors.texts[unit.index].text, Policies: r.vectors.texts[unit.index].policies, IncludeSensitive: slices.Contains(r.settings.include, unit.ID)}
	}
	vectors, err := r.client.EmbedUnits(r.ctx, in)
	for n, unit := range open {
		if v := vectors[n]; v.Vector != nil {
			unit.Outcome, unit.Cached, r.vectors.fresh[unit.index] = outcomeEmbedded, v.Cached, v.Vector
			continue
		}
		if author.IsDryRun(err) {
			unit.Outcome = outcomeWouldSend
			continue
		}
		refused := embedRefusal(err)
		unit.Outcome = outcomeNotSent
		if vectors[n].Tried {
			unit.Outcome = outcomeFailed
			if _, ok := errors.AsType[*author.RefusedError](err); ok {
				unit.Outcome = outcomeRefused
			}
		}
		unit.Problems = append([]authorProblem{{Code: refused.code, Message: refused.message}}, unit.Problems...)
	}
}

// embedRefusal is the error of an embedding call as a refusal: there is no
// answer.
func embedRefusal(err error) *refusal {
	var refused *author.RefusedError
	var notSent *author.NotSentError
	var call *author.CallError
	switch {
	case errors.As(err, &refused) && len(refused.Violations) > 0:
		return refuse(ExitUsage, string(refused.Violations[0].Code), "%s", refused.Violations[0].Message)
	case errors.As(err, &notSent) && notSent.Code == author.CodeMaxCalls:
		return refuse(ExitUsage, string(notSent.Code), "%s; raise it with --max-calls", notSent.Message)
	case errors.As(err, &notSent):
		return refuse(ExitUsage, string(notSent.Code), "%s", notSent.Message)
	case errors.As(err, &call):
		return refuse(ExitUsage, string(call.Code), "%s", strings.TrimPrefix(call.Error(), "author: "))
	}
	return refuse(ExitUsage, string(author.CodeProviderError), "%v", err)
}

// finishIndex puts the index together, writes it when it is asked to, and
// prints the result.
func (r *authorRun) finishIndex(write, asJSON bool) int {
	out, exit := r.result()
	f := r.vectors
	index := &author.Index{Provider: r.settings.config.Provider, Model: r.settings.model()}
	units := r.m.Units.Value()
	count := map[string]int{}
	for i := range units {
		count[units[i].ID.Value()]++
	}
	for i := range units {
		id := units[i].ID.Value()
		vector := f.fresh[i]
		if vector == nil && r.mayEmbed(i).Send {
			vector = f.current(id, i)
		}
		if vector == nil || count[id] > 1 {
			continue
		}
		index.Entries = append(index.Entries, author.IndexEntry{ID: id, TextSHA256: author.TextDigest(f.texts[i].text), Vector: vector})
		index.Dimensions = len(vector)
	}
	if len(index.Entries) == 0 && f.old != nil {
		index.Dimensions = f.old.Dimensions
	}
	out.Index = &indexJSON{File: f.shown, Vectors: len(index.Entries), Dimensions: index.Dimensions}

	var content []byte
	if len(index.Entries) > 0 || f.old != nil {
		for i := range index.Entries {
			if len(index.Entries[i].Vector) != index.Dimensions {
				// Vectors that are kept and new ones cannot be compared.
				return r.app.fail(r.name, asJSON, refuse(ExitUsage, string(author.CodeIndexModelDiffers),
					"the model gives vectors of another length than those in %s; delete the file and run \"dkcp index --write\" to make it again", f.shown))
			}
		}
		var err error
		if content, err = index.Encode(); err != nil {
			return r.app.fail(r.name, asJSON, f.refuse(err))
		}
	}
	switch {
	case len(r.units) == 0:
		out.Verdict = verdictNothingToDo
	case r.settings.config.DryRun:
		out.Verdict = verdictDryRun
	case bytes.Equal(content, f.read):
	case !write:
		out.Verdict = verdictChanges
	default:
		read := f.read
		refused := writeOwnFile(r.p.root, f.name, content, func() *refusal {
			if refused := f.look(r.p.root); refused != nil {
				return refused
			}
			if !bytes.Equal(f.read, read) {
				return refuse(ExitUsage, CodeFileChanged, "%s was changed by something else; nothing was written", f.shown)
			}
			return nil
		})
		if refused != nil {
			return r.app.fail(r.name, asJSON, refused)
		}
		out.Verdict, out.Files = verdictWritten, append(out.Files, f.shown)
	}
	return r.show(out, exit, asJSON)
}
