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
		Summary: "Compute one embedding per unit for semantic search (experimental).",
		Usage:   authorUsage,
		Run:     c.run,
	}
}

const indexHelp = `Computes one embedding per unit from its intent, its triggers and the summary in
hints.summary_unit, if there is one. "dkcp query --scorer hybrid" and "dkcp eval
--scorer hybrid" compare the embedding of a query with these embeddings. The
scorer is experimental; "dkcp help query" has benchmark results.

Without --write, nothing is written. With --write, the embeddings are stored in
.kcp/index/, relative to the manifest, one file per provider and model, with a
digest of each text. Without unit ids, the command processes all units, including
those of included manifests. Only units with changed text are embedded again. The
written file has no embedding for a unit that is excluded or no longer in the
manifest.

If a summary cannot be read or does not match the manifest, the unit is embedded
without it, and the output reports this. A text is truncated at 8,000 characters.
A symbolic link in the path (index_file_foreign) and a file that this command did
not write (index_invalid) are never replaced.

The index does not record the base URL. Delete the file when --base-url changes to
another server with the same model ID. The file can be generated again: add
.kcp/index/ to .gitignore.
`

const embedProviderHelp = `
Provider configuration (there is no default provider and no default model):

  --provider or $DKCP_EMBED_PROVIDER  openai, gemini, openrouter or
                                      openai_compatible (requires a base URL)
  --model    or $DKCP_EMBED_MODEL     embedding model ID
  --base-url or $DKCP_EMBED_BASE_URL  base URL, for example of a local server
  --key-env  or $DKCP_EMBED_KEY_ENV   environment variable with the API key

With --provider, all four variables are ignored. DKCP_PROVIDER and DKCP_MODEL
configure text generation and are not used here. Default API key variables:
OPENAI_API_KEY, GEMINI_API_KEY or GOOGLE_API_KEY, and OPENROUTER_API_KEY. A local
server may need no key.
`

const indexOutputHelp = `
Before the first call, the command prints to standard error the warnings about
included manifests, such as an exclude that matches no unit
(composition_target_unknown), then the provider, the units it sends and the units
it excludes.

A unit is excluded by the rules of "dkcp draft", applied to the unit and to its
summary unit, with the same codes. The command also excludes units with indexing:
read-only or with index in indexing.deny (index_denied), and units with
cache-permanently in indexing.deny (cache_permanently_denied), because the index
is a persistent file. --include-sensitive <unit id> sends the unit anyway; it
does not override read_denied, index_denied and cache_permanently_denied.

--dry-run prints the number of calls and bytes, requires no API key and sends
nothing. One call contains up to 100 texts. --max-calls limits the calls of one
run. Embeddings are cached in dkcp/author in the user cache directory, so "dkcp
index" followed by "dkcp index --write" sends each text once. Embeddings of a unit
with the restriction no-logging are not cached.

With --json, the output is one JSON document with the members of "dkcp draft":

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

The text output shows the outcomes "held_back", "left" and "refused" as
"excluded", "skipped" and "response rejected".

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
				t.note = &authorProblem{Code: s.problem.Code, Field: "hints.summary_unit", Message: "embedded without the summary: " + s.problem.Message}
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
		return refuse(ExitUsage, string(author.CodeIndexTooLarge), "%s exceeds the index size limit of %d bytes", f.shown, author.MaxIndexBytes)
	case errors.Is(err, rootfs.ErrNotRegular):
		return refuse(ExitUsage, CodeIndexFileForeign, "%s: the path is not a regular file or contains a symbolic link", f.shown)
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
	return refuse(ExitUsage, string(e.Code), "%s: %s; delete the file and run \"dkcp index --write\" to create it again", f.shown, e.Message)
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
				unit.Problems = append(unit.Problems, authorProblem{Code: string(code), Message: "the manifest does not allow an embedding of the unit"})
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
		return refuse(ExitUsage, string(notSent.Code), "%s; increase --max-calls", notSent.Message)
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
					"the model returned embeddings with other dimensions than those in %s; delete the file and run \"dkcp index --write\" to create it again", f.shown))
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
				return refuse(ExitUsage, CodeFileChanged, "%s changed while the command ran; nothing was written", f.shown)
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
