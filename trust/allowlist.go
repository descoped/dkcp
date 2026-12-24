package trust

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/signature"
)

const (
	// MaxAllowlistSize is the largest allowlist file read, in bytes. A hybrid key takes about 2.7 KiB, so the limit
	// leaves room for some hundreds of keys.
	MaxAllowlistSize = 1 << 20
	// MaxAllowlistKeys is the largest number of entries under keys.
	MaxAllowlistKeys = 1024
	// MaxAllowlistDiagnostics is the most diagnostics kept for one allowlist. An error is never dropped in
	// favour of a warning, so a refused allowlist stays refused.
	MaxAllowlistDiagnostics = 1000
	// AllowlistFileName is the name of the allowlist file in the consumer's ~/.kcp directory, and beside the
	// manifest in a serving fixture.
	AllowlistFileName = "trusted-keys.yaml"
	// AllowlistVersion is the only value of the version member this package reads. The member is optional.
	AllowlistVersion = "1"
)

// Codes of the diagnostics an allowlist gives. They are stable. A diagnostic of error severity means the file is
// refused: [Decide] then gives failed for every manifest, because a trust root that cannot be read in full may
// hold a pin or a limit that was not seen. The codes of the document package (too_large, not_utf8, bom_present,
// invalid_yaml, duplicate_key and the others) are passed on unchanged and are errors too.
const (
	// CodeAllowlistNotMapping (error): the top level of the file is not a mapping.
	CodeAllowlistNotMapping diag.Code = "allowlist_not_mapping"
	// CodeAllowlistUnknownMember (error): the file, an entry or a scope has an
	// unknown member. A misspelled scope would allowlist the key for every
	// origin, and a member of a later format, such as a revocation, would be
	// ignored.
	CodeAllowlistUnknownMember diag.Code = "allowlist_unknown_member"
	// CodeAllowlistVersionUnsupported (error): the version field is present and
	// is not 1.
	CodeAllowlistVersionUnsupported diag.Code = "allowlist_version_unsupported"
	// CodeAllowlistKeysNotList (error): the keys field is not a list.
	CodeAllowlistKeysNotList diag.Code = "allowlist_keys_not_list"
	// CodeAllowlistTooManyKeys (error): the keys list has more than 1,024
	// entries ([MaxAllowlistKeys]).
	CodeAllowlistTooManyKeys diag.Code = "allowlist_too_many_keys"
	// CodeAllowlistEntryNotMapping (error): an entry of the keys list is not a
	// mapping.
	CodeAllowlistEntryNotMapping diag.Code = "allowlist_entry_not_mapping"
	// CodeAllowlistDuplicateKeyID (error): two entries have the same key_id. The
	// allowlist maps a key id to one key (SPEC §16.2), and the result would
	// depend on the order of the entries.
	CodeAllowlistDuplicateKeyID diag.Code = "allowlist_duplicate_key_id"
	// CodeAllowlistScopeInvalid (error): the scope of an entry is not a mapping
	// with a domains list of non-empty strings. An unreadable scope is always an
	// error, because a scope limits a key and pins an origin.
	CodeAllowlistScopeInvalid diag.Code = "allowlist_scope_invalid"
	// CodeAllowlistPolicyInvalid (error): the policy field is not a mapping.
	CodeAllowlistPolicyInvalid diag.Code = "allowlist_policy_invalid"
	// CodeAllowlistRequireQuantumSafeNotBoolean (error):
	// policy.require_quantum_safe is present and is not a boolean. The verifier
	// assigns the tier failed (SPEC §16.2b).
	CodeAllowlistRequireQuantumSafeNotBoolean diag.Code = "allowlist_require_quantum_safe_not_boolean"

	// CodeAllowlistEntryIncomplete (warning): an entry has no key_id or no
	// public_key, or one of them is not a string. The entry matches nothing
	// (SPEC §16.2a). Its scope still pins.
	CodeAllowlistEntryIncomplete diag.Code = "allowlist_entry_incomplete"
	// CodeAllowlistAlgorithmUnregistered (warning): the algorithm of an entry is
	// present and is not registered. The entry matches nothing (SPEC §16.2a).
	// Its scope still pins.
	CodeAllowlistAlgorithmUnregistered diag.Code = "allowlist_algorithm_unregistered"
	// CodeAllowlistPublicKeyEncoding (warning): the public_key of an entry is
	// not the canonical base64 encoding of a key for its algorithm, such as a
	// hybrid key without algorithm. The entry matches nothing (RFC-0032 §7,
	// RFC-0033 §8). Its scope still pins.
	CodeAllowlistPublicKeyEncoding diag.Code = "allowlist_public_key_encoding"
	// CodeAllowlistSharedComponentKey (warning): two entries contain the same
	// Ed25519 key or the same ML-DSA key, as a whole key or as a component of a
	// hybrid key (RFC-0033 §5.3).
	CodeAllowlistSharedComponentKey diag.Code = "allowlist_shared_component_key"
	// CodeAllowlistScopeEmpty (warning): the scope of an entry has no domains.
	// It covers no origin, so the key is trusted for no origin and pins none.
	CodeAllowlistScopeEmpty diag.Code = "allowlist_scope_empty"
	// CodeAllowlistScopeNotNormalized (error): a scope domain is not a
	// normalized origin: it has a scheme, credentials, an upper-case host, a
	// trailing slash, a .git suffix or white space. Scope matching is exact, so
	// the domain would cover no origin and the intended pin would be missing.
	CodeAllowlistScopeNotNormalized diag.Code = "allowlist_scope_not_normalized"
	// CodeAllowlistPolicyUnknownMember (warning): the policy has a member other
	// than require_quantum_safe. The member is ignored (SPEC §16.2b).
	CodeAllowlistPolicyUnknownMember diag.Code = "allowlist_policy_unknown_member"

	// CodeAllowlistEntryUnscoped (info): an entry has no scope. The key is
	// trusted for every origin and pins none.
	CodeAllowlistEntryUnscoped diag.Code = "allowlist_entry_unscoped"

	// CodeAllowlistUnreadable (error): the allowlist file exists and could not be read.
	CodeAllowlistUnreadable diag.Code = "allowlist_unreadable"
)

// Key is one entry of the allowlist: a signing key the consumer accepts, and the origins it accepts it for.
type Key struct {
	// KeyID joins the entry to a signature's key_id.
	KeyID string
	// Algorithm is the registered algorithm the key is allowlisted for. An entry that writes none is an EdDSA
	// entry (SPEC.md §16.2a), and this field then holds "EdDSA".
	Algorithm string
	// PublicKey is the canonical base64 of the key's DER SubjectPublicKeyInfo. It is compared as a string.
	PublicKey string
	// HasScope says the entry has a scope. A scope limits the key to the origins it covers and pins those origins:
	// a manifest from one of them must carry a valid signature (SPEC.md §16.2).
	HasScope bool
	// Domains are the origins of the scope, such as "github.com/Acme". An origin is covered when it equals a
	// domain or continues it after a "/".
	Domains []string
	// SourceURL and Added are notes for people: where the key was obtained and when. Nothing reads them.
	SourceURL string
	Added     string
	// Line and Column are the 1-based position of the entry in the file. Zero for a key built in code.
	Line, Column int

	// usable says the entry can match a signature: it has a key id, a registered algorithm and a public key in
	// that algorithm's encoding.
	usable bool
	// scopeRefused says the scope was written in a form that refuses the file.
	scopeRefused bool
}

// Usable reports whether the entry can give a signature standing. It is false for an entry that matches nothing:
// one with no key id or no public key, an unregistered algorithm, or a key that is not in the encoding of its
// algorithm. The value is set when the allowlist is built; it is false for a Key that was not returned by an
// Allowlist.
func (k Key) Usable() bool { return k.usable }

// QuantumSafe reports whether the entry's algorithm is a quantum-safe row of the registry. With a scope, such
// an entry quantum-safe pins the origins the scope covers (SPEC.md §16.2b). The pin comes from the algorithm's
// place in the registry, so it does not depend on the key or on what this build can verify.
func (k Key) QuantumSafe() bool {
	row, ok := signature.Lookup(k.Algorithm)
	return ok && row.QuantumSafe
}

// Covers reports whether the entry's scope covers the origin. An entry without a scope covers no origin in this
// sense: it has standing everywhere and pins nothing.
func (k Key) Covers(origin string) bool {
	if !k.HasScope || origin == "" {
		return false
	}
	for _, domain := range k.Domains {
		if ScopeCovers(domain, origin) {
			return true
		}
	}
	return false
}

// ScopeCovers reports whether a scope domain covers an origin. Matching is exact for each path segment:
// "github.com/Acme" covers "github.com/Acme" and "github.com/Acme/lib", and never "github.com/AcmeEvil"
// (SPEC.md §16.2). Nothing is normalised and case matters. An empty domain covers nothing.
func ScopeCovers(domain, origin string) bool {
	if domain == "" {
		return false
	}
	return origin == domain || strings.HasPrefix(origin, domain+"/")
}

// Policy is the policy mapping of the allowlist file.
type Policy struct {
	// RequireQuantumSafe caps at known every manifest whose determining signature is not in a quantum-safe
	// algorithm (SPEC.md §16.2b).
	RequireQuantumSafe bool
}

// Allowlist is the consumer's list of signing keys: the only trust root. The zero Allowlist is the defined state
// of a consumer with no allowlist file: it holds no key, pins no origin and has no policy.
//
// An Allowlist is built by [ParseAllowlist], [ReadAllowlist] or [NewAllowlist] and is not changed afterwards.
type Allowlist struct {
	keys   []Key
	policy Policy
	byID   map[string]int
	diags  []diag.Diagnostic
	// invalid is the code of the first error, and empty for an allowlist that can be used.
	invalid diag.Code
}

// Keys returns a copy of the entries, in file order.
func (a Allowlist) Keys() []Key {
	out := make([]Key, len(a.keys))
	for i, k := range a.keys {
		k.Domains = append([]string(nil), k.Domains...)
		out[i] = k
	}
	return out
}

// Policy returns the policy of the allowlist.
func (a Allowlist) Policy() Policy { return a.policy }

// Diagnostics returns what was found while the allowlist was built: errors that refuse it, warnings about entries
// that match nothing, and notes.
func (a Allowlist) Diagnostics() []diag.Diagnostic {
	return append([]diag.Diagnostic(nil), a.diags...)
}

// Valid reports whether the allowlist can be used. It is false when a diagnostic of error severity was given.
func (a Allowlist) Valid() bool { return a.invalid == "" }

// InvalidCode returns the code of the first error that refuses the allowlist, or "" for a valid one. The first is
// the first in the file, as an editor shows it: the order of the consumer's own file, and every error refuses
// the allowlist whichever is named. For an allowlist built in code, which has no positions, it is the smallest
// code.
func (a Allowlist) InvalidCode() diag.Code { return a.invalid }

// HasScopes reports whether any entry has a scope with a domain, so that some origin is pinned.
func (a Allowlist) HasScopes() bool {
	for i := range a.keys {
		if a.keys[i].HasScope && len(a.keys[i].Domains) > 0 {
			return true
		}
	}
	return false
}

// pins returns the entry that names a pin of the origin, and the one that names a quantum-safe pin: the first entry
// with a key id whose scope covers the origin, or else the first one without. Every entry with a scope pins, also one that matches nothing (RFC-0033 §8). An entry with a key id
// is returned before one without, because the reason of a pin names the key id (SPEC.md §16.2b).
//
// Whether an origin is pinned does not depend on the order of the entries. Which entry is returned does. It is
// used to name the pin to a person and for nothing else.
func (a Allowlist) pins(origin string) (ordinary, quantumSafe *Key) {
	for i := range a.keys {
		k := &a.keys[i]
		if !k.Covers(origin) {
			continue
		}
		if namesBetter(k, ordinary) {
			ordinary = k
		}
		if k.QuantumSafe() && namesBetter(k, quantumSafe) {
			quantumSafe = k
		}
	}
	return ordinary, quantumSafe
}

// namesBetter reports whether k is to name a pin in place of the entry found so far.
func namesBetter(k, found *Key) bool {
	return found == nil || found.KeyID == "" && k.KeyID != ""
}

// label names the entry in the text of a pin: by its key id, or by its line when it has none.
func (k *Key) label() string {
	switch {
	case k.KeyID != "":
		return fmt.Sprintf("%q", clip(k.KeyID))
	case k.Line > 0:
		return fmt.Sprintf("in line %d, which has no valid key_id", k.Line)
	}
	return "without a key_id"
}

// match returns the usable entry that equals the three strings in key id, algorithm and public key, the one join
// of SPEC.md §16.2a. Key ids are unique, so there is at most one.
func (a Allowlist) match(keyID, algorithm, publicKey string) *Key {
	i, ok := a.byID[keyID]
	if !ok {
		return nil
	}
	k := &a.keys[i]
	if !k.usable || k.Algorithm != algorithm || k.PublicKey != publicKey {
		return nil
	}
	return k
}

// NewAllowlist builds an allowlist from keys given in code, with the checks [ParseAllowlist] applies to a file:
// a duplicate key id or an empty scope domain refuses it, and an entry that can match nothing is reported.
// A key with domains has a scope whether or not HasScope is set, and an empty Algorithm means EdDSA.
func NewAllowlist(keys []Key, policy Policy) (Allowlist, []diag.Diagnostic) {
	own := make([]Key, len(keys))
	for i, k := range keys {
		k.Domains = append([]string(nil), k.Domains...)
		if len(k.Domains) > 0 {
			k.HasScope = true
		}
		if k.Algorithm == "" {
			k.Algorithm = signature.EdDSA
		}
		// A key taken from another allowlist carries that allowlist's verdict. It is decided again here.
		k.usable, k.scopeRefused = false, false
		own[i] = k
	}
	return build(own, policy, nil)
}

// ReadAllowlist reads the allowlist file name through root and parses it. A file that does not exist is the
// defined state of no allowlist: the zero Allowlist, with no diagnostic. A file that exists and cannot be read,
// a symbolic link whose target is missing, and a file larger than [MaxAllowlistSize] give a refused allowlist.
//
// The root is the consumer's own directory, such as ~/.kcp. An allowlist is never read from the repository of
// the manifest it is used to judge.
func ReadAllowlist(root *os.Root, name string) (Allowlist, []diag.Diagnostic) {
	data, err := readLimited(root, name, MaxAllowlistSize)
	switch {
	case errors.Is(err, fs.ErrNotExist) && !nameExists(root, name):
		return Allowlist{}, nil
	case errors.Is(err, errTooLarge):
		return refuse(nil, diag.Diagnostic{Code: diag.TooLarge, Severity: diag.SeverityError,
			Message: fmt.Sprintf("the allowlist file exceeds the limit of %d bytes", MaxAllowlistSize)})
	case err != nil:
		return refuse(nil, diag.Diagnostic{Code: CodeAllowlistUnreadable, Severity: diag.SeverityError,
			Message: "the allowlist file could not be read: " + err.Error()})
	}
	return ParseAllowlist(data)
}

// nameExists reports whether the name itself is there, also when it is a symbolic link whose target is missing.
// Such a link is a file that cannot be read, not the absence of a file: a consumer whose allowlist is a link into
// a directory that is not mounted has an allowlist.
func nameExists(root *os.Root, name string) bool {
	if root == nil {
		return false
	}
	_, err := root.Lstat(name)
	return err == nil
}

// errTooLarge is returned by readLimited for a file above the limit.
var errTooLarge = errors.New("file exceeds the size limit")

// readLimited reads a regular file through root, and refuses one larger than limit bytes without reading more.
func readLimited(root *os.Root, name string, limit int64) ([]byte, error) {
	if root == nil {
		return nil, errors.New("no root directory")
	}
	f, err := openRead(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	if info.Size() > limit {
		return nil, errTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errTooLarge
	}
	return data, nil
}

// ParseAllowlist reads the content of an allowlist file. The format is the one of RFC-0018 §9 as revised by
// RFC-0032 §7 and RFC-0033 §8, which is also what the serving fixtures carry:
//
//	version: 1                      # optional; only 1 is read
//	policy:                         # optional
//	  require_quantum_safe: false   # optional boolean
//	keys:
//	  - key_id: "acme-2026"         # required text
//	    algorithm: EdDSA            # optional; absent means EdDSA
//	    public_key: "MCowBQ..."     # required: canonical base64 of the DER SubjectPublicKeyInfo
//	    scope:                      # optional
//	      domains: ["github.com/Acme"]
//	    source_url: "https://..."   # optional note
//	    added: "2026-06-11"         # optional note
//	    method: jws                 # optional, ignored (RFC-0032 §7)
//
// The file is YAML, read with the limits and the refusals of the document package: at most [MaxAllowlistSize]
// bytes, UTF-8 with no byte order mark, one document, no duplicate key, no tag outside the YAML 1.2 core schema.
// A text member takes the source text of any scalar, so key_id: 2026 is the key id "2026".
//
// The returned diagnostics are those of [Allowlist.Diagnostics]. When one of them is an error the allowlist is
// refused and [Allowlist.Valid] is false. ParseAllowlist does not panic on any input.
func ParseAllowlist(data []byte) (Allowlist, []diag.Diagnostic) {
	doc, ds := document.Parse(data, document.Limits{MaxBytes: MaxAllowlistSize})
	if doc == nil {
		if !diag.HasErrors(ds) {
			ds = push(ds, diag.Diagnostic{Code: diag.InvalidYAML, Severity: diag.SeverityError,
				Message: "the allowlist file is not a valid YAML document"})
		}
		return refuse(ds)
	}
	root := doc.Root()
	if root == nil || root.Kind != document.MappingKind {
		return refuse(ds, errorAt(root, CodeAllowlistNotMapping, "", "the top level of an allowlist must be a mapping"))
	}

	var (
		keys   []Key
		policy Policy
	)
	for _, entry := range root.Entries {
		name, value := entry.Key.Text, entry.Value
		switch name {
		case "version":
			if value == nil || value.Kind != document.ScalarKind || value.Text != AllowlistVersion {
				ds = push(ds, errorAt(value, CodeAllowlistVersionUnsupported, "version",
					"only version 1 of the allowlist format is supported"))
			}
		case "policy":
			policy, ds = parsePolicy(value, ds)
		case "keys":
			keys, ds = parseKeys(value, ds)
		default:
			ds = push(ds, errorAt(entry.Key, CodeAllowlistUnknownMember, diag.Clip(name, diag.MaxValueLength),
				"unknown field; the fields of an allowlist are version, policy and keys"))
		}
	}
	return build(keys, policy, ds)
}

// parsePolicy reads the policy mapping.
func parsePolicy(n *document.Node, ds []diag.Diagnostic) (Policy, []diag.Diagnostic) {
	var p Policy
	if n == nil || n.Kind != document.MappingKind {
		if n != nil && n.IsNull() {
			return p, ds
		}
		return p, push(ds, errorAt(n, CodeAllowlistPolicyInvalid, "policy", "policy must be a mapping"))
	}
	for _, entry := range n.Entries {
		switch entry.Key.Text {
		case "require_quantum_safe":
			// A value that is present and is not a boolean is a configuration error (SPEC.md §16.2b). That
			// includes a null and the YAML 1.1 words yes and no, which are text.
			value, ok := false, false
			if entry.Value != nil && entry.Value.Kind == document.ScalarKind {
				value, ok = entry.Value.Bool()
			}
			if !ok {
				ds = push(ds, errorAt(entry.Value, CodeAllowlistRequireQuantumSafeNotBoolean,
					"policy.require_quantum_safe", "require_quantum_safe must be true or false"))
				continue
			}
			p.RequireQuantumSafe = value
		default:
			ds = push(ds, diagAt(entry.Key, CodeAllowlistPolicyUnknownMember, diag.SeverityWarning,
				"policy."+diag.Clip(entry.Key.Text, diag.MaxValueLength),
				"unknown field, ignored; the only field of policy is require_quantum_safe"))
		}
	}
	return p, ds
}

// parseKeys reads the keys list. It stops at the first entry above the limit.
func parseKeys(n *document.Node, ds []diag.Diagnostic) ([]Key, []diag.Diagnostic) {
	if n == nil || n.IsNull() {
		return nil, ds
	}
	if n.Kind != document.SequenceKind {
		return nil, push(ds, errorAt(n, CodeAllowlistKeysNotList, "keys", "keys must be a list"))
	}
	if len(n.Items) > MaxAllowlistKeys {
		return nil, push(ds, errorAt(n, CodeAllowlistTooManyKeys, "keys",
			fmt.Sprintf("keys has %d entries; the limit is %d", len(n.Items), MaxAllowlistKeys)))
	}
	keys := make([]Key, 0, len(n.Items))
	for i, item := range n.Items {
		path := fmt.Sprintf("keys[%d]", i)
		if item == nil || item.Kind != document.MappingKind {
			ds = push(ds, errorAt(item, CodeAllowlistEntryNotMapping, path, "an entry of keys must be a mapping"))
			continue
		}
		var k Key
		k, ds = parseKey(item, path, ds)
		keys = append(keys, k)
	}
	return keys, ds
}

// parseKey reads one entry. A member that is not text where text is expected leaves the field empty; build then
// reports the entry as one that matches nothing.
func parseKey(n *document.Node, path string, ds []diag.Diagnostic) (Key, []diag.Diagnostic) {
	k := Key{Line: n.Line, Column: n.Column, Algorithm: signature.EdDSA}
	for _, entry := range n.Entries {
		name, value := entry.Key.Text, entry.Value
		switch name {
		case "key_id":
			k.KeyID, _ = text(value)
		case "public_key":
			k.PublicKey, _ = text(value)
		case "algorithm":
			// An absent or null algorithm is EdDSA. One that is written and is not text is not a registered name.
			if value == nil || value.IsNull() {
				continue
			}
			if s, ok := text(value); ok {
				k.Algorithm = s
			} else {
				k.Algorithm = "(" + value.Kind.String() + ")"
			}
		case "scope":
			k.HasScope = true
			before := len(ds)
			k.Domains, ds = parseScope(value, path+".scope", ds)
			// A scope that was refused is reported once, not also as a scope with no domains.
			k.scopeRefused = len(ds) > before
		case "source_url":
			k.SourceURL, ds = note(value, path+".source_url", ds)
		case "added":
			k.Added, ds = note(value, path+".added", ds)
		case "method":
			// Shown in an early example and never read by any implementation: ignored (RFC-0032 §7).
		default:
			ds = push(ds, errorAt(entry.Key, CodeAllowlistUnknownMember,
				path+"."+diag.Clip(name, diag.MaxValueLength),
				"unknown field; the fields of an entry are key_id, algorithm, public_key, scope, source_url, added and method"))
		}
	}
	return k, ds
}

// parseScope reads scope: a mapping with the one member domains, a list of non-empty strings.
func parseScope(n *document.Node, path string, ds []diag.Diagnostic) ([]string, []diag.Diagnostic) {
	if n == nil || n.Kind != document.MappingKind {
		return nil, push(ds, errorAt(n, CodeAllowlistScopeInvalid, path,
			"scope must be a mapping with a domains list; an empty scope or a list is invalid"))
	}
	var domains []string
	for _, entry := range n.Entries {
		if entry.Key.Text != "domains" {
			ds = push(ds, errorAt(entry.Key, CodeAllowlistUnknownMember,
				path+"."+diag.Clip(entry.Key.Text, diag.MaxValueLength), "unknown field; the only field of scope is domains"))
			continue
		}
		list := entry.Value
		if list == nil || list.Kind != document.SequenceKind {
			ds = push(ds, errorAt(list, CodeAllowlistScopeInvalid, path+".domains", "domains must be a list of origins"))
			continue
		}
		for i, item := range list.Items {
			domain, ok := text(item)
			if !ok || domain == "" {
				ds = push(ds, errorAt(item, CodeAllowlistScopeInvalid, fmt.Sprintf("%s.domains[%d]", path, i),
					"a scope domain must be a non-empty string"))
				continue
			}
			domains = append(domains, domain)
		}
	}
	return domains, ds
}

// text returns the source text of a scalar that is not null. A text member takes any scalar as written: the
// type comes from the field, not from YAML.
func text(n *document.Node) (string, bool) {
	if n == nil || n.Kind != document.ScalarKind || n.IsNull() {
		return "", false
	}
	return n.Text, true
}

// note reads a member nothing depends on. A value that is not text is reported and left out.
func note(n *document.Node, path string, ds []diag.Diagnostic) (string, []diag.Diagnostic) {
	if n == nil || n.IsNull() {
		return "", ds
	}
	s, ok := text(n)
	if !ok {
		ds = push(ds, diagAt(n, diag.WrongType, diag.SeverityWarning, path, "the field is not a string and is ignored"))
	}
	return s, ds
}

// build applies the checks that do not depend on the file syntax and returns the finished allowlist.
func build(keys []Key, policy Policy, ds []diag.Diagnostic) (Allowlist, []diag.Diagnostic) {
	if len(keys) > MaxAllowlistKeys {
		return refuse(ds, diag.Diagnostic{Code: CodeAllowlistTooManyKeys, Severity: diag.SeverityError, Path: "keys",
			Message: fmt.Sprintf("keys has %d entries; the limit is %d", len(keys), MaxAllowlistKeys)})
	}
	byID := make(map[string]int, len(keys))
	// components maps a component key to the first entry that holds it, so that the check is linear in the
	// number of entries.
	components := map[string]int{}
	for i := range keys {
		k := &keys[i]
		path := fmt.Sprintf("keys[%d]", i)
		at := func(code diag.Code, sev diag.Severity, sub, message string) {
			p := path
			if sub != "" {
				p += "." + sub
			}
			ds = push(ds, diag.Diagnostic{Code: code, Severity: sev, Path: p, Line: k.Line, Column: k.Column,
				Message: message})
		}

		if k.HasScope {
			if len(k.Domains) == 0 && !k.scopeRefused {
				at(CodeAllowlistScopeEmpty, diag.SeverityWarning, "scope",
					"the scope has no domains: the key is trusted for no origin and pins none")
			}
			for _, domain := range k.Domains {
				if domain == "" {
					at(CodeAllowlistScopeInvalid, diag.SeverityError, "scope.domains", "a scope domain must be a non-empty string")
				} else if problem := domainProblem(domain); problem != "" {
					at(CodeAllowlistScopeNotNormalized, diag.SeverityError, "scope.domains",
						"the domain is not a valid origin and matches nothing: "+problem)
				}
			}
		} else {
			at(CodeAllowlistEntryUnscoped, diag.SeverityInfo, "",
				"the entry has no scope: the key is trusted for every origin and pins none")
		}

		if k.KeyID != "" {
			if first, dup := byID[k.KeyID]; dup {
				at(CodeAllowlistDuplicateKeyID, diag.SeverityError, "key_id",
					fmt.Sprintf("keys[%[2]d] also has the key id %[1]q", diag.Clip(k.KeyID, diag.MaxValueLength), first))
			} else {
				byID[k.KeyID] = i
			}
		}

		_, registered := signature.Lookup(k.Algorithm)
		switch {
		case k.KeyID == "" || k.PublicKey == "":
			at(CodeAllowlistEntryIncomplete, diag.SeverityWarning, "",
				"key_id or public_key is missing or not a string: the entry matches nothing")
		case !registered:
			at(CodeAllowlistAlgorithmUnregistered, diag.SeverityWarning, "algorithm",
				fmt.Sprintf("%q is not a registered algorithm: the entry matches nothing",
					diag.Clip(k.Algorithm, diag.MaxValueLength)))
		case !signature.ValidPublicKey(k.Algorithm, k.PublicKey):
			at(CodeAllowlistPublicKeyEncoding, diag.SeverityWarning, "public_key",
				"the public key is not the canonical base64 of a "+k.Algorithm+" key: the entry matches nothing")
		default:
			k.usable = true
			for _, component := range componentIndexKeys(k.Algorithm, k.PublicKey) {
				if first, shared := components[component]; shared {
					at(CodeAllowlistSharedComponentKey, diag.SeverityWarning, "public_key",
						fmt.Sprintf("the key shares a component key with keys[%d]; a component key must not be used in "+
							"any other key (RFC-0033 §5.3)", first))
				} else {
					components[component] = i
				}
			}
		}
	}

	a := Allowlist{keys: keys, policy: policy, byID: byID}
	return a.finish(ds)
}

// push adds a diagnostic to the list, up to MaxAllowlistDiagnostics. A file with a thousand entries and a
// thousand aliased domains could otherwise give a million of them. When the list is full, a warning or a note is
// dropped, and an error takes the last place unless an error already has it, so the list of a refused allowlist
// always holds an error.
func push(ds []diag.Diagnostic, d diag.Diagnostic) []diag.Diagnostic {
	if len(ds) < MaxAllowlistDiagnostics {
		return append(ds, d)
	}
	if last := len(ds) - 1; d.Severity == diag.SeverityError && ds[last].Severity != diag.SeverityError {
		ds[last] = d
	}
	return ds
}

// refuse returns an allowlist that holds nothing and is not valid.
func refuse(ds []diag.Diagnostic, more ...diag.Diagnostic) (Allowlist, []diag.Diagnostic) {
	for _, d := range more {
		ds = push(ds, d)
	}
	return Allowlist{}.finish(ds)
}

// finish sorts the diagnostics, records the first error and, for a refused allowlist, drops what was read: an
// allowlist that is not valid is never used in part.
func (a Allowlist) finish(ds []diag.Diagnostic) (Allowlist, []diag.Diagnostic) {
	if len(ds) >= MaxAllowlistDiagnostics {
		ds = append(ds, diag.Diagnostic{Code: diag.DiagnosticsTruncated, Severity: diag.SeverityInfo,
			Message: fmt.Sprintf("the list is limited to %d diagnostics and may be incomplete", MaxAllowlistDiagnostics)})
	}
	diag.Sort(ds)
	a.diags = ds
	for _, d := range ds {
		if d.Severity == diag.SeverityError {
			a.invalid = d.Code
			a.keys, a.byID, a.policy = nil, nil, Policy{}
			break
		}
	}
	return a, a.Diagnostics()
}

// domainProblem says why a scope domain can cover no origin, or returns "" for a domain that can. A domain is
// compared with origins as text, and Decide accepts an origin only in the form [NormalizeOrigin] gives and without
// a default port, so a domain has to be in that form too: no scheme, no credentials, a lower-case host, no trailing
// slash, no .git suffix, no white space (SPEC.md §16.2, origin derivation).
func domainProblem(domain string) string {
	if strings.ContainsAny(domain, asciiSpace) {
		return "it contains white space"
	}
	return originProblem(domain)
}

// componentIndexKeys returns one map key for each component key of a public key that has the encoding of its
// algorithm, as signature.ComponentKeys gives them. Each has a prefix naming its kind, so that keys of two kinds
// never compare equal. Two public keys share a component key exactly when their results have a string in common,
// which lets build find a shared key in one pass over the entries.
func componentIndexKeys(algorithm, publicKey string) []string {
	ed, mldsa, ok := signature.ComponentKeys(algorithm, publicKey)
	if !ok {
		return nil
	}
	keys := []string{"ed25519:" + string(ed)}
	if mldsa != nil {
		keys = append(keys, "mldsa:"+string(mldsa))
	}
	return keys
}

// errorAt is a diagnostic of error severity at the position of a node.
func errorAt(n *document.Node, code diag.Code, path, message string) diag.Diagnostic {
	return diagAt(n, code, diag.SeverityError, path, message)
}

// diagAt is a diagnostic at the position of a node. The node may be nil.
func diagAt(n *document.Node, code diag.Code, sev diag.Severity, path, message string) diag.Diagnostic {
	d := diag.Diagnostic{Code: code, Severity: sev, Path: path, Message: message}
	if n != nil {
		d.Line, d.Column = n.Line, n.Column
	}
	return d
}
