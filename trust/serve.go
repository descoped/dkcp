package trust

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/descoped/dkcp/authority"
	"github.com/descoped/dkcp/governance"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/signature"
)

// Outcome says whether the content of a unit may be served, in the words of the serving fixtures.
type Outcome string

const (
	// Served: the content may be handed over.
	Served Outcome = "served"
	// Refused: the content must not be handed over. The unit may still be listed as a pointer: its id, path and
	// intent.
	Refused Outcome = "refused"
)

// ContentVerified is the content_verified value of a unit (SPEC.md §4.21.2).
type ContentVerified string

const (
	// ContentVerifiedTrue: the unit declares a content hash and the content has it.
	ContentVerifiedTrue ContentVerified = "true"
	// ContentVerifiedMismatch: the unit declares a content hash and the content does not have it, or could not
	// be checked.
	ContentVerifiedMismatch ContentVerified = "mismatch"
	// ContentVerifiedAbsent: the unit declares no content hash.
	ContentVerifiedAbsent ContentVerified = "absent"
)

// Codes of a refusal to serve a unit. They are stable. A refusal by the content hash check carries the code of
// the integrity package instead: content_hash_mismatch, content_hash_value_malformed,
// content_hash_algorithm_unsupported, content_not_found, content_escapes_root, content_too_large and the others.
const (
	// CodeManifestFailed: the trust tier of the manifest is failed or was not
	// evaluated. No content is served.
	CodeManifestFailed = "manifest_tier_failed"
	// CodeUnitMissing: no unit was given.
	CodeUnitMissing = "unit_missing"
	// CodeUnitDuplicateID: the unit has the same id as an earlier unit of the
	// manifest. Only the first unit with an id counts (SPEC §7,
	// manifest.EffectiveUnits).
	CodeUnitDuplicateID = "unit_duplicate_id"
	// CodeUnitNotInManifest: the unit is not in the manifest that the trust
	// decision was made for: it is from another manifest, or an entry of
	// composition.overrides. The tier does not apply to it. The code also
	// applies when the decision was made without a parsed manifest
	// (Input.Model).
	CodeUnitNotInManifest = "unit_not_in_manifest"
	// CodeRootMissing: no root directory for the content was given.
	CodeRootMissing = "root_missing"
	// CodeUnitPathMissing: the unit has no path, or the path is not a string. A
	// path that violates a lexical path rule has the code of that rule, such as
	// path_escapes_root.
	CodeUnitPathMissing = "unit_path_missing"
	// CodeKindNeverServed: the kind of the unit is service or executable. Such a
	// unit is a pointer at every tier (SPEC §16.3, C4).
	CodeKindNeverServed = "kind_never_served"
	// CodeKindUnknown: the kind of the unit is not defined by the specification,
	// or is not a string. The content is not served (SPEC §16.3).
	CodeKindUnknown = "kind_unknown"
	// CodeKindRequiresGrant: the kind of the unit is skill or playbook, and the
	// unit has no eligibility grant, load_eligible: true (SPEC §4.3c, §16.3).
	CodeKindRequiresGrant = "kind_requires_grant"
	// CodeGrantWithoutActionScope: a skill has an eligibility grant and declares
	// no action_scope, so its actions are unbounded (SPEC §4.3c).
	CodeGrantWithoutActionScope = "grant_without_action_scope"
	// CodeGrantRequiresTrusted: the unit has an eligibility grant, and the trust
	// tier of the manifest is below trusted. A grant counts only when a trusted
	// key signed the manifest.
	CodeGrantRequiresTrusted = "grant_requires_trusted_tier"
	// CodeUnitNamesManifest: the path of the unit is a manifest or its signature
	// envelope. The raw manifest contains the entries of every unit, including
	// units that a consumer hides. An agent reads the rendered artifact, "never
	// the raw manifest" (SPEC §14, finding TR22).
	CodeUnitNamesManifest = "unit_names_manifest"
)

// DefaultMaxContentSize is the largest unit content [Decision.Load] returns, 1 MiB.
const DefaultMaxContentSize int64 = 1 << 20

// ServeOptions are the consumer's settings for serving units. The zero value applies the defaults.
type ServeOptions struct {
	// RequireUnitHashes denies standing-context eligibility to a unit that declares no content hash
	// (SPEC.md §4.21.2, require_unit_hashes). It does not refuse the read.
	RequireUnitHashes bool
	// Hasher holds the limits of the content hash check and the name of the manifest file. The zero value
	// applies the defaults of the integrity package.
	Hasher integrity.Hasher
	// MaxContentSize is the largest content Load returns, in bytes. Zero or less means
	// [DefaultMaxContentSize].
	MaxContentSize int64
	// Manifests are further files that no unit may name: the manifests of a composition and their envelopes, from
	// [ManifestFiles]. The manifest that Hasher names and its envelope always count.
	Manifests []fs.FileInfo
}

// ManifestFiles looks up manifests by their path in root, with forward slashes, and the signature envelope beside
// each. A file that does not exist or cannot be looked up is left out. The result is never nil.
func ManifestFiles(root *os.Root, names []string) []fs.FileInfo {
	files := []fs.FileInfo{}
	for _, name := range names {
		for _, own := range []string{name, name + signature.EnvelopeSuffix} {
			if info, err := root.Stat(filepath.FromSlash(own)); err == nil {
				files = append(files, info)
			}
		}
	}
	return files
}

// NamesManifest reports whether the path name in root leads to a manifest or to its signature envelope. It compares
// files, not paths, so a link to the manifest is the manifest. A path that leads to nothing is no manifest.
func (opts ServeOptions) NamesManifest(root *os.Root, name string) bool {
	info, err := root.Stat(name)
	return err == nil && opts.isManifest(root, info)
}

func (opts ServeOptions) isManifest(root *os.Root, info fs.FileInfo) bool {
	same := func(have fs.FileInfo) bool { return os.SameFile(have, info) }
	return slices.ContainsFunc(opts.Manifests, same) ||
		slices.ContainsFunc(ManifestFiles(root, []string{cmp.Or(opts.Hasher.Manifest, integrity.DefaultManifest)}), same)
}

// UnitDecision is the result of [Decision.ForUnit] and [Decision.Load] for one unit.
type UnitDecision struct {
	// UnitID is the id of the unit.
	UnitID string
	// Outcome is served or refused.
	Outcome Outcome
	// Code says why the unit is refused. It is empty for a served unit.
	Code string
	// Detail is text for people. It is never matched by tests.
	Detail string
	// Kind is the kind of the unit as the decision read it.
	Kind string
	// ContentVerified is true, mismatch or absent. It is empty when the decision was made before the content
	// hash was looked at.
	ContentVerified ContentVerified
	// Integrity is the result of the content hash check, when the unit declares a hash and the check was made.
	Integrity integrity.Result
	// StandingContext says the content may be placed in an agent's standing context: the unit is served, the
	// manifest is trusted, and the unit has a verified content hash where one is required. All other served
	// content enters a context only inside an explicit untrusted-data frame (RFC-0018 §6.4). Content with
	// standing is data as well: the signature says who published it, not that an agent may follow it.
	StandingContext bool
}

// ForUnit decides whether the content of a unit may be served under this decision. It reads the content only to
// check a declared content hash, through root, the directory of the manifest; a path or a symbolic link that
// leaves the root is refused by the operating system. It never panics.
//
// The rules, in order:
//
//  1. Nothing is served from a manifest whose tier is failed.
//  2. The unit is a unit of the manifest the decision was made for, as a consumer reads it: a later unit that
//     repeats an id is refused, and so is a unit that is not in the manifest's list of units. The check is made
//     when [Input.Model] was given; the units of a manifest are manifest.EffectiveUnits and manifest.UnitByID.
//     The unit a caller gives only selects: every rule below reads the manifest's own unit, so a unit of other
//     bytes with the id and the position of a unit of this manifest gets this manifest's path, kind and hash.
//  3. A unit of kind service or executable, and a unit of an unknown kind, is never served. A skill or a
//     playbook is served only when it carries the eligibility grant, a skill also declares its action_scope,
//     and the manifest is trusted (SPEC.md §16.3, §4.3c). The grant is read by the governance package.
//  4. A unit that declares a content hash is served only when the content has it. A mismatch, a declaration
//     that cannot be read and content that cannot be hashed are all refused (SPEC.md §4.21.2, C11).
//  5. A unit whose path names a manifest or its signature envelope is never served, by whatever path (SPEC.md §14).
//     This comes before the content hash, so the code is unit_names_manifest and not that of the hash.
//  6. A unit that declares no content hash is served when its path names a regular file or a directory inside
//     the root.
//
// The answer is an upper bound: what the trust tier and the unit's own declarations allow at most. A server may
// be stricter and often is. dkcp's MCP server does not serve the content of a skill at all, whatever the grant
// says, and it applies the unit's access level and sensitivity and what its author says against loading
// (manifest.LoadLimits), which are not rules of this package.
// No caller may serve what ForUnit refuses.
//
// The decision for one unit does not depend on any other unit or on the order of units in the manifest, apart
// from rule 2: of two units with one id the first in the file is the unit (SPEC.md §7).
//
// ForUnit answers for the content as it is now. A caller that hands over the bytes of a file uses [Decision.Load],
// which checks the hash on the bytes it returns (C12).
func (d Decision) ForUnit(ctx context.Context, root *os.Root, u *manifest.Unit, opts ServeOptions) UnitDecision {
	return d.forUnit(ctx, root, u, nil, opts)
}

// forUnit is ForUnit for a unit of the judged manifest, when from is nil, and ForIncluded otherwise.
func (d Decision) forUnit(ctx context.Context, root *os.Root, u *manifest.Unit, from *Included, opts ServeOptions) UnitDecision {
	out, path, declared, ok := d.gate(root, u, from)
	if !ok {
		return out
	}
	if opts.NamesManifest(root, path) {
		return out.refuse(CodeUnitNamesManifest, "the path names a manifest or its signature envelope")
	}
	if !declared.IsZero() {
		out.Integrity = opts.Hasher.Verify(ctx, root, path, declared)
		if !out.Integrity.Verified() {
			out.ContentVerified = ContentVerifiedMismatch
			return out.refuse(out.Integrity.Code, "the content does not have the declared content hash")
		}
		out.ContentVerified = ContentVerifiedTrue
		return d.serve(out, opts)
	}
	out.ContentVerified = ContentVerifiedAbsent
	info, err := root.Stat(path)
	if err != nil {
		return out.refuse(classify(root, err), "the content could not be found: "+err.Error())
	}
	if !info.Mode().IsRegular() && !info.IsDir() {
		return out.refuse(integrity.CodeNotRegular, "the path is neither a regular file nor a directory")
	}
	return d.serve(out, opts)
}

// Load decides as [Decision.ForUnit] does and, for a served unit, returns the content of its file. A declared
// content hash is checked on exactly the bytes returned, so nothing can change between the check and the use
// (SPEC.md §4.21.2, at load time; C12). The content is nil unless the outcome is served.
//
// As for ForUnit, served is an upper bound and not yet a permission to give the content to an agent. The caller
// still applies what the author says against loading (manifest.LoadLimits), the access level and the sensitivity.
// examples/agentcontext is a host that does.
//
// Load serves a regular file of at most ServeOptions.MaxContentSize bytes. A unit whose path is a directory has
// no single content and is refused with content_not_regular. When the unit declares no content hash, a caller may
// list the directory and serve its files. When it declares one, the files cannot be served one by one: the hash
// covers the directory as a whole, so no single file is checked against it (C12).
func (d Decision) Load(ctx context.Context, root *os.Root, u *manifest.Unit, opts ServeOptions) ([]byte, UnitDecision) {
	return d.load(ctx, root, u, nil, opts)
}

// load is Load for a unit of the judged manifest, when from is nil, and LoadIncluded otherwise.
func (d Decision) load(ctx context.Context, root *os.Root, u *manifest.Unit, from *Included, opts ServeOptions) ([]byte, UnitDecision) {
	out, path, declared, ok := d.gate(root, u, from)
	if !ok {
		return nil, out
	}
	out.ContentVerified = ContentVerifiedAbsent
	if !declared.IsZero() {
		// Until the bytes are checked, the answer for a declared hash is never true.
		out.ContentVerified = ContentVerifiedMismatch
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, out.refuse(integrity.CodeCancelled, err.Error())
	}
	limit := opts.MaxContentSize
	if limit <= 0 {
		limit = DefaultMaxContentSize
	}
	if limit == math.MaxInt64 {
		// One byte more than the limit is read to see that a file is too large.
		limit--
	}
	f, err := openRead(root, path)
	if err != nil {
		return nil, out.refuse(classify(root, err), "the content could not be opened: "+err.Error())
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, out.refuse(integrity.CodeUnreadable, err.Error())
	}
	if !info.Mode().IsRegular() {
		return nil, out.refuse(integrity.CodeNotRegular, "the path does not name a regular file")
	}
	// By the file that was opened: the path can lead to another one a moment later.
	if opts.isManifest(root, info) {
		return nil, out.refuse(CodeUnitNamesManifest, "the path names a manifest or its signature envelope")
	}
	if info.Size() > limit {
		return nil, out.refuse(integrity.CodeTooLarge, fmt.Sprintf("the content is larger than %d bytes", limit))
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, out.refuse(integrity.CodeUnreadable, err.Error())
	}
	if int64(len(data)) > limit {
		return nil, out.refuse(integrity.CodeTooLarge, fmt.Sprintf("the content is larger than %d bytes", limit))
	}
	if !declared.IsZero() {
		observed, err := integrity.Sum(declared.Algorithm, data)
		out.Integrity = integrity.Result{Declared: declared, Observed: observed}
		switch {
		case err != nil:
			out.Integrity.Status, out.Integrity.Code, out.Integrity.Err = integrity.StatusError, codeOf(err), err
			return nil, out.refuse(out.Integrity.Code, err.Error())
		case observed != declared:
			out.Integrity.Status, out.Integrity.Code = integrity.StatusMismatch, integrity.CodeMismatch
			return nil, out.refuse(integrity.CodeMismatch, "the content does not have the declared content hash")
		}
		out.Integrity.Status = integrity.StatusVerified
		out.ContentVerified = ContentVerifiedTrue
	}
	return data, d.serve(out, opts)
}

// gate applies the rules that need no content: the tier, the kind and the declarations of the unit. It returns
// the unit's path and its declared digest, the zero Digest when the unit declares none. ok is false when the
// unit is already refused. from is nil for a unit of the judged manifest.
func (d Decision) gate(root *os.Root, u *manifest.Unit, from *Included) (out UnitDecision, path string, declared integrity.Digest, ok bool) {
	out.Outcome = Refused
	if u == nil {
		return out.refuse(CodeUnitMissing, "no unit was given"), "", declared, false
	}
	out.UnitID = u.ID.Or("")
	out.Kind = u.KindOrDefault()
	if !d.ServingAllowed() {
		return out.refuse(CodeManifestFailed, "the manifest's trust tier is failed; nothing is served from it"), "", declared, false
	}

	if from == nil {
		// From here on the unit is the manifest's own, not the caller's value: what is decided and what is read
		// are the fields of the manifest the tier was given to.
		own, code, detail := d.ownUnit(u)
		if code != "" {
			return out.refuse(code, detail), "", declared, false
		}
		u = own
		out.Kind = u.KindOrDefault()
	}

	if u.Kind.IsInvalid() {
		out.Kind = u.Kind.Raw()
	}
	var code, detail string
	if from == nil {
		code, detail = d.kindRefusal(u)
	} else {
		code, detail = d.IncludedRefusal(u, from.Verified)
	}
	if code != "" {
		return out.refuse(code, detail), "", declared, false
	}

	path, hasPath := u.Path.Get()
	if from != nil {
		// The composed unit has its path relative to the composing manifest.
		path = from.Path
	}
	if u.Path.IsInvalid() {
		// The manifest reader refused the path and kept its text. The code says which rule it breaks.
		if code, problem := manifest.CheckPath(u.Path.Raw()); code != "" {
			return out.refuse(string(code), problem), "", declared, false
		}
	}
	if !hasPath || path == "" {
		return out.refuse(CodeUnitPathMissing, "the unit has no usable path"), "", declared, false
	}
	if code, problem := manifest.CheckPath(path); code != "" {
		return out.refuse(string(code), problem), "", declared, false
	}
	if root == nil {
		return out.refuse(CodeRootMissing, "no directory was given to read the content from"), "", declared, false
	}

	switch {
	case u.ContentHash.IsAbsent():
	case u.ContentHash.IsInvalid():
		// The author wrote an integrity claim that cannot be read. It is not read as no claim.
		out.ContentVerified = ContentVerifiedMismatch
		return out.refuse(integrity.CodeValueMalformed, "content_hash is written and is not a mapping"), "", declared, false
	default:
		hash := u.ContentHash.Value()
		parsed, err := integrity.Parse(hash.Algorithm.Or(""), hash.Value.Or(""))
		if err != nil {
			out.ContentVerified = ContentVerifiedMismatch
			out.Integrity = integrity.Result{Status: integrity.StatusError, Code: codeOf(err), Err: err}
			return out.refuse(out.Integrity.Code, err.Error()), "", declared, false
		}
		declared = parsed
	}
	return out, path, declared, true
}

// kindRefusal is rule 3 of ForUnit for a unit of the judged manifest: the code and the text of the refusal, or "".
func (d Decision) kindRefusal(u *manifest.Unit) (code, detail string) {
	code, detail, governed := kindRule(u)
	if code != "" || !governed {
		return code, detail
	}
	// The eligibility grant is the governance package's rule (SPEC.md §4.3c). It reads a load_eligible that is
	// not a boolean, and an action_scope that is not a mapping, as not written.
	kind := u.KindOrDefault()
	grant := authority.Unit(u)
	switch {
	case !grant.Granted():
		return CodeKindRequiresGrant, "a unit of kind " + kind + " is served only with load_eligible: true"
	case !grant.Eligible():
		return CodeGrantWithoutActionScope, "a skill with a grant and no action_scope is bounded in nothing"
	case d.Tier != TierTrusted:
		return CodeGrantRequiresTrusted, "an eligibility grant counts only in a trusted manifest"
	}
	return "", ""
}

// kindRule is the part of rule 3 of ForUnit that holds for every unit, wherever it is declared: the refusal of a kind
// that is never served. governed says that the kind needs a grant.
func kindRule(u *manifest.Unit) (code, detail string, governed bool) {
	kind := u.KindOrDefault()
	switch {
	case u.Kind.IsInvalid():
		// kind limits what may be served, so a value of the wrong type is not read as the default.
		return CodeKindUnknown, "kind is not text", false
	case kind == manifest.KindKnowledge, kind == manifest.KindSchema, kind == manifest.KindPolicy:
		return "", "", false
	case kind == manifest.KindService, kind == manifest.KindExecutable:
		return CodeKindNeverServed, "a unit of kind " + kind + " is a pointer at every tier", false
	case governance.GovernedKind(kind):
		return "", "", true
	}
	return CodeKindUnknown, "the kind is not one this implementation knows", false
}

// ownUnit checks rule 2 of ForUnit and returns the unit of the judged manifest that u stands for. code and detail
// are the refusal for a unit that stands for none, which every unit is for a decision made without the parsed
// manifest.
//
// A caller may hold the unit itself (manifest.UnitByID, m.Units.Value()) or a copy (manifest.EffectiveUnits
// copies when it leaves a duplicate out). A copy is found by its position in the source. That does not prove that
// the copy has the fields of the manifest's unit: a unit parsed from other bytes can have the same id on the same
// line and another path. So the caller's value only selects, and the rest of the decision reads the manifest's
// own unit.
func (d Decision) ownUnit(u *manifest.Unit) (own *manifest.Unit, code, detail string) {
	if d.model == nil {
		return nil, CodeUnitNotInManifest, "the decision was made without the parsed manifest (Input.Model), so no unit " +
			"can be shown to be one of its units"
	}
	units := d.model.Units.Value()
	id := u.ID.Or("")
	for i := range units {
		if &units[i] == u {
			own = &units[i]
			break
		}
	}
	if own == nil && u.Line != 0 {
		for i := range units {
			if units[i].Line == u.Line && units[i].Column == u.Column {
				own = &units[i]
				break
			}
		}
	}
	if own == nil || own.ID.Or("") != id {
		// Also an entry of composition.overrides, which is a manifest.Unit and is no unit of the manifest.
		return nil, CodeUnitNotInManifest, "the unit is not a unit of the manifest the decision was made for"
	}
	if first := d.model.UnitByID(id); id != "" && first != own {
		return nil, CodeUnitDuplicateID, fmt.Sprintf("the unit repeats the id of the unit at line %d; the first unit "+
			"with an id is the unit", first.Line)
	}
	return own, "", ""
}

// serve marks the unit as served and sets its standing-context eligibility.
func (d Decision) serve(out UnitDecision, opts ServeOptions) UnitDecision {
	out.Outcome, out.Code, out.Detail = Served, "", ""
	hashRequired := opts.RequireUnitHashes || d.RequireUnitHashes
	out.StandingContext = d.Tier == TierTrusted && (out.ContentVerified == ContentVerifiedTrue || !hashRequired)
	return out
}

// refuse marks the unit as refused with a code.
func (out UnitDecision) refuse(code, detail string) UnitDecision {
	if code == "" {
		code = integrity.CodeUnreadable
	}
	out.Outcome, out.Code, out.Detail, out.StandingContext = Refused, code, detail, false
	return out
}

// codeOf returns the code of an error of the integrity package.
func codeOf(err error) string {
	var e *integrity.Error
	if errors.As(err, &e) && e.Code != "" {
		return e.Code
	}
	return integrity.CodeUnreadable
}

// classify turns an error of the operating system into a code of the integrity package: nothing is there, the
// path leaves the root, or the content is unreadable. The standard library does not export the error os.Root
// gives for a path that leaves it, so it is obtained from the root itself: ".." always leaves.
func classify(root *os.Root, err error) string {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return integrity.CodeNotFound
	}
	if errors.Is(err, os.ErrClosed) {
		// On a closed root the probe below fails the same way, and would name every error an escape.
		return integrity.CodeUnreadable
	}
	_, probe := root.Lstat("..")
	var pathErr *fs.PathError
	var errno syscall.Errno
	if errors.As(probe, &pathErr) && !errors.As(pathErr.Err, &errno) && errors.Is(err, pathErr.Err) {
		return integrity.CodeEscapesRoot
	}
	return integrity.CodeUnreadable
}
