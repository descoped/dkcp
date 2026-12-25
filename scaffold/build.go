package scaffold

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/sync"
	"github.com/descoped/dkcp/validate"
	"github.com/descoped/dkcp/yamledit"
)

const (
	// maxFileBytes is how much of a file is read for its heading and links.
	maxFileBytes int64 = 1 << 20
	// DefaultMaxReadBytes is how much of all files together is read for
	// that, 256 MiB. The content hashes have their own limit.
	DefaultMaxReadBytes int64 = 256 << 20
)

// firstVersion is the version of a manifest that nobody has versioned yet.
const firstVersion = "0.1.0"

// Options configure Build. Root, Project and Now are required.
type Options struct {
	// Root is the directory the manifest will be in. Every file is read
	// through it. Build does not close it.
	Root *os.Root
	// Project is the name of the project.
	Project string
	// Now is the clock: its UTC date is the value of "updated".
	Now time.Time
	// Scan says which files become units.
	Scan ScanOptions
	// OmitComputed makes a manifest without the computed fields. It has
	// sync.ComputedField, so that a later sync and a check leave them out
	// too.
	OmitComputed bool
	// Files bounds the reading for the computed fields.
	Files validate.FileLimits
	// MaxReadBytes bounds the reading for headings and links; zero or less
	// means DefaultMaxReadBytes.
	MaxReadBytes int64
}

// Result is a scaffolded manifest.
type Result struct {
	// Manifest is the text of the manifest. It has no error of the
	// validator, and a sync of it changes nothing.
	Manifest []byte
	// Units is the number of units.
	Units int
	// Skipped is what the scan left out.
	Skipped []Skipped
	// Diagnostics are those of the sync that computed the fields.
	Diagnostics []diag.Diagnostic
}

// unit is one unit before it is written.
type unit struct {
	id, path string
	facts
	dependsOn []string
}

// Build scans the root and returns a manifest with one unit for each file.
// It writes nothing. Every error is an *Error, and a limit that was reached
// is one: a manifest of half a project would look complete.
//
// ctx may be nil, which is context.Background().
func Build(ctx context.Context, opts Options) (*Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	found, err := Scan(ctx, opts.Root, opts.Scan)
	if err != nil {
		return nil, err
	}
	if len(found.Files) == 0 {
		return nil, &Error{Code: CodeNoFiles, Detail: "no file matches the include patterns"}
	}
	left := opts.MaxReadBytes
	if left <= 0 {
		left = DefaultMaxReadBytes
	}
	units := make([]unit, len(found.Files))
	for i, name := range found.Files {
		units[i].path = name
		if err := ctx.Err(); err != nil {
			return nil, &Error{Code: CodeScanLimit, Detail: "the operation was interrupted", Err: err}
		}
		// A file that cannot be read is still there. It becomes a unit with
		// the facts of its name, and the sync below reports it.
		content, err := readUpTo(opts.Root, name, maxFileBytes)
		if err != nil {
			content = nil
		}
		if left -= int64(len(content)); left < 0 {
			return nil, limitReached("the files exceed the total text limit for the heading scan")
		}
		units[i].facts = describe(name, whole(content, maxFileBytes))
	}
	assignIDs(units)
	link(units)

	src, err := write(opts, units)
	if err != nil {
		return nil, err
	}
	plan, err := sync.NewPlan(ctx, src, sync.Options{Root: opts.Root, ManifestPath: opts.Scan.Manifest, Now: opts.Now, Files: opts.Files})
	if err != nil {
		return nil, failure(err)
	}
	// One file that was not read, because it is very large or cannot be
	// opened, has its unit all the same, and the diagnostics say that the
	// unit has no hash.
	if plan.Limited() {
		return nil, limitReached("not all files could be hashed")
	}
	out, err := plan.Apply()
	if err != nil {
		return nil, failure(err)
	}
	return &Result{Manifest: out, Units: len(units), Skipped: found.Skipped, Diagnostics: plan.Diagnostics()}, nil
}

// failure gives an error of the packages that write the manifest a code of
// this one. A manifest over the size limit is the one that a caller can do
// something about.
func failure(err error) *Error {
	tooLarge := yamledit.CodeOf(err) == yamledit.CodeTooLarge
	var e *sync.Error
	if errors.As(err, &e) {
		tooLarge = tooLarge || diag.Has(e.Diagnostics, diag.TooLarge)
	}
	if tooLarge {
		return &Error{Code: CodeManifestTooLarge, Detail: "too many files for one manifest; use narrower patterns, or one manifest per directory"}
	}
	return &Error{Code: CodeNotWritten, Err: err}
}

// assignIDs gives every unit an id that no other unit has.
func assignIDs(units []unit) {
	forms := []func(name string) string{
		func(name string) string { return slug(strings.TrimSuffix(name, path.Ext(name))) },
		slug,
		func(name string) string {
			sum := sha256.Sum256([]byte(name))
			return strings.Trim(slug(name)+"-"+hex.EncodeToString(sum[:6]), "-")
		},
	}
	// All units that share an id go on to the next form, so that the id of
	// one does not depend on which of them was named first. A later form of
	// one unit can meet an earlier form of another; both then go on.
	form := make([]int, len(units))
	for {
		owners := map[string][]int{}
		for i := range units {
			units[i].id = forms[form[i]](units[i].path)
			owners[units[i].id] = append(owners[units[i].id], i)
		}
		again := false
		for id, sharing := range owners {
			if len(sharing) < 2 && id != "" {
				continue
			}
			for _, i := range sharing {
				if form[i]+1 < len(forms) {
					form[i]++
					again = true
				}
			}
		}
		if !again {
			return
		}
	}
}

// slug writes a path with the characters of an id (SPEC §4.2): lower-case
// ASCII letters, digits, dots and hyphens.
func slug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-.")
}

// link gives every unit the ids of the units its file links to. The links of
// a set of documents go both ways as a rule, and a dependency cannot
// (SPEC §4.7): the link that closes a cycle is left out, in a walk that
// starts from the units in their order.
func link(units []unit) {
	byPath := make(map[string]int, len(units))
	for i := range units {
		byPath[units[i].path] = i
	}
	const (
		unseen = iota
		onPath
		done
	)
	state := make([]int, len(units))
	var visit func(i int)
	visit = func(i int) {
		state[i] = onPath
		for _, target := range units[i].links {
			j, ok := byPath[target]
			if !ok || state[j] == onPath {
				continue
			}
			units[i].dependsOn = append(units[i].dependsOn, units[j].id)
			if state[j] == unseen {
				visit(j)
			}
		}
		state[i] = done
	}
	for i := range units {
		if state[i] == unseen {
			visit(i)
		}
	}
}

// intent returns one sentence on what a unit answers (SPEC §4.4), as far as
// the file says it. A heading that is a question stays as it is. Any other
// heading gets the summary of the file, which has the words a reader asks
// with. The field is required, so a file without either gets a question that
// names the path; the review marker says what all of this is worth.
func (u *unit) intent() string {
	h := u.heading
	const howTo = "how to "
	if strings.HasSuffix(h, "?") {
		return h
	}
	if len(h) > len(howTo) && strings.EqualFold(h[:len(howTo)], howTo) {
		if hasWord(h[len(howTo):]) {
			return "How do I " + strings.TrimRight(h[len(howTo):], ".:! ") + "?"
		}
		h = "" // such as "How to ...": it names nothing
	}
	h, summary := strings.TrimRight(h, ".:! "), strings.TrimRight(u.summary, ".:! ")
	switch {
	case h == "" && summary == "":
		return "What does " + u.path + " contain?"
	case summary == "":
		return "What does " + h + " cover?"
	case h == "" || startsWith(summary, h):
		return summary
	}
	return h + ": " + summary
}

// startsWith reports whether a sentence begins with a heading, as in "dkcp is
// a library" below the heading "dkcp".
func startsWith(sentence, heading string) bool {
	if len(sentence) < len(heading) || !strings.EqualFold(sentence[:len(heading)], heading) {
		return false
	}
	next, _ := utf8.DecodeRuneInString(sentence[len(heading):])
	return !unicode.IsLetter(next) && !unicode.IsDigit(next)
}

// scope follows the depth of the file.
func (u *unit) scope() string {
	switch strings.Count(u.path, "/") {
	case 0:
		return manifest.ScopeGlobal
	case 1:
		return manifest.ScopeProject
	}
	return manifest.ScopeModule
}

func (u *unit) audience() []string {
	switch strings.ToLower(path.Base(u.path)) {
	case "agents.md", "claude.md", "llms.txt":
		return []string{"agent"}
	}
	return []string{"human", "agent"}
}

// write returns the manifest without its computed fields.
func write(opts Options, units []unit) ([]byte, error) {
	list := make([]yamledit.Value, len(units))
	for i := range units {
		u := &units[i]
		fields := []yamledit.Field{yamledit.F("id", yamledit.String(u.id)), yamledit.F("path", yamledit.String(u.path))}
		add := func(key string, value yamledit.Value) { fields = append(fields, yamledit.F(key, value)) }
		if u.schema {
			add("kind", yamledit.String("schema"))
		}
		add("intent", yamledit.String(u.intent()))
		if u.format != "" {
			add("format", yamledit.String(u.format))
		}
		add("scope", yamledit.String(u.scope()))
		add("audience", yamledit.Strings(u.audience()...))
		if len(u.dependsOn) > 0 {
			add("depends_on", yamledit.Strings(u.dependsOn...))
		}
		add(sync.ReviewField, yamledit.String(sync.ReviewScaffold))
		list[i] = yamledit.Map(fields...)
	}
	file, err := yamledit.Parse([]byte("kcp_version: \"" + validate.SpecVersion + "\"\n"))
	if err != nil {
		return nil, failure(err)
	}
	set := func(key string, value yamledit.Value) yamledit.Edit {
		return yamledit.Set(yamledit.Path{yamledit.Key(key)}, value)
	}
	edits := []yamledit.Edit{set("project", yamledit.String(opts.Project)), set("version", yamledit.String(firstVersion))}
	if opts.OmitComputed {
		edits = append(edits, set(sync.ComputedField, yamledit.String(sync.ComputedOmit)))
	}
	if patterns, ok := scanValue(opts.Scan); ok {
		edits = append(edits, set(ScanField, patterns))
	}
	out, err := file.Apply(append(edits, set("units", yamledit.Seq(list...)))...)
	if err != nil {
		return nil, failure(err)
	}
	return out, nil
}
