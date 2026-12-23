package trust

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"syscall"

	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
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
	// CodeManifestFailed: the manifest's tier is failed, or was never decided. Nothing is served from it.
	CodeManifestFailed = "manifest_tier_failed"
	// CodeUnitMissing: no unit was given.
	CodeUnitMissing = "unit_missing"
	// CodeRootMissing: no directory was given to read the content from.
	CodeRootMissing = "root_missing"
	// CodeUnitPathMissing: the unit has no path, or its path is not text. A path that breaks the lexical path
	// rule is refused with the code of that rule, such as path_escapes_root.
	CodeUnitPathMissing = "unit_path_missing"
	// CodeKindNeverServed: the unit's kind is service or executable. Such a unit is a pointer at every tier
	// (SPEC.md §16.3, C4).
	CodeKindNeverServed = "kind_never_served"
	// CodeKindUnknown: the unit's kind is not a kind of the specification, or is not text. It fails closed
	// (SPEC.md §16.3).
	CodeKindUnknown = "kind_unknown"
	// CodeKindRequiresGrant: the unit's kind is skill or playbook and it carries no eligibility grant,
	// load_eligible: true (SPEC.md §4.3c, §16.3).
	CodeKindRequiresGrant = "kind_requires_grant"
	// CodeGrantWithoutActionScope: a skill carries the grant and declares no action_scope, so nothing bounds
	// what it may touch (SPEC.md §4.3c).
	CodeGrantWithoutActionScope = "grant_without_action_scope"
	// CodeGrantRequiresTrusted: the unit carries an eligibility grant and the manifest is not trusted. A grant
	// is the manifest's own statement, and below trusted nobody the consumer accepts has made it.
	CodeGrantRequiresTrusted = "grant_requires_trusted_tier"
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
	// manifest is trusted, and the unit has a verified content hash where one is required. Below trusted,
	// served content enters a context only inside an explicit untrusted-data frame (RFC-0018 §6.4).
	StandingContext bool
}

// ForUnit decides whether the content of a unit may be served under this decision. It reads the content only to
// check a declared content hash, through root, the directory of the manifest; a path or a symbolic link that
// leaves the root is refused by the operating system. It never panics.
//
// The rules, in order:
//
//  1. Nothing is served from a manifest whose tier is failed.
//  2. A unit of kind service or executable, and a unit of an unknown kind, is never served. A skill or a
//     playbook is served only when it carries the eligibility grant, a skill also declares its action_scope,
//     and the manifest is trusted (SPEC.md §16.3, §4.3c).
//  3. A unit that declares a content hash is served only when the content has it. A mismatch, a declaration
//     that cannot be read and content that cannot be hashed are all refused (SPEC.md §4.21.2, C11).
//  4. A unit that declares no content hash is served when its path names a regular file or a directory inside
//     the root.
//
// ForUnit answers for the content as it is now. A caller that hands over the bytes of a file uses [Decision.Load],
// which checks the hash on the bytes it returns (C12).
func (d Decision) ForUnit(ctx context.Context, root *os.Root, u *manifest.Unit, opts ServeOptions) UnitDecision {
	out, path, declared, ok := d.gate(root, u)
	if !ok {
		return out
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
// Load serves a regular file of at most ServeOptions.MaxContentSize bytes. A unit whose path is a directory has
// no single content and is refused with content_not_regular; a caller lists it and serves its files one by one.
func (d Decision) Load(ctx context.Context, root *os.Root, u *manifest.Unit, opts ServeOptions) ([]byte, UnitDecision) {
	out, path, declared, ok := d.gate(root, u)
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
// unit is already refused.
func (d Decision) gate(root *os.Root, u *manifest.Unit) (out UnitDecision, path string, declared integrity.Digest, ok bool) {
	out.Outcome = Refused
	if u == nil {
		return out.refuse(CodeUnitMissing, "no unit was given"), "", declared, false
	}
	out.UnitID = u.ID.Or("")
	out.Kind = u.KindOrDefault()
	if !d.ServingAllowed() {
		return out.refuse(CodeManifestFailed, "the manifest's trust tier is failed; nothing is served from it"), "", declared, false
	}

	switch {
	case u.Kind.IsInvalid():
		// kind limits what may be served, so a value of the wrong type is not read as the default.
		out.Kind = u.Kind.Raw()
		return out.refuse(CodeKindUnknown, "kind is not text"), "", declared, false
	case out.Kind == manifest.KindKnowledge, out.Kind == manifest.KindSchema, out.Kind == manifest.KindPolicy:
	case out.Kind == manifest.KindService, out.Kind == manifest.KindExecutable:
		return out.refuse(CodeKindNeverServed, "a unit of kind "+out.Kind+" is a pointer at every tier"), "", declared, false
	case out.Kind == manifest.KindSkill, out.Kind == manifest.KindPlaybook:
		switch {
		case !u.IsLoadEligible():
			return out.refuse(CodeKindRequiresGrant, "a unit of kind "+out.Kind+" is served only with load_eligible: true"), "", declared, false
		case out.Kind == manifest.KindSkill && !u.ActionScope.IsSet():
			return out.refuse(CodeGrantWithoutActionScope, "a skill with a grant and no action_scope is bounded in nothing"), "", declared, false
		case d.Tier != TierTrusted:
			return out.refuse(CodeGrantRequiresTrusted, "an eligibility grant counts only in a trusted manifest"), "", declared, false
		}
	default:
		return out.refuse(CodeKindUnknown, "the kind is not one this implementation knows"), "", declared, false
	}

	path, hasPath := u.Path.Get()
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
