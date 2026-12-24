package catalog

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/descoped/dkcp/cmd/dkcp/internal/federated"
	"github.com/descoped/dkcp/cmd/dkcp/internal/mcpserver"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/federation"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/trust"
)

// source is a manifest that the manifest of the catalog declares, read from its
// local mirror.
type source struct {
	// desc has the verdict on this manifest alone.
	desc     mcpserver.Manifest
	model    *manifest.Manifest
	decision trust.Decision
	// root is the directory of the mirror, for the units of the source, and dir
	// its path in the tree. root is nil for a manifest that is refused.
	root *os.Root
	dir  string
	// units are served from the index first on in the list of the query engine.
	units []mcpserver.Unit
	first int
}

// sourceOf returns the source with the id, or nil.
func (c *Catalog) sourceOf(manifestID string) *source {
	i := slices.IndexFunc(c.sources, func(s *source) bool { return s.desc.ID == manifestID })
	if i < 0 {
		return nil
	}
	return c.sources[i]
}

// federate reads the declared manifests from their mirrors, once. Every entry is
// read, whatever its validity window: the server applies the window at each
// request. A manifest that is not used is reported by its entry or its tier, and
// takes nothing else with it.
func (c *Catalog) federate(ctx context.Context, in federated.Input) error {
	found, err := federated.ResolveEach(ctx, in)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return refuse(CodeManifestUnreadable, "the declared manifests cannot be read: %v", err)
	}
	for i := range found {
		s := &found[i]
		entry := &c.desc.Federation[i]
		c.watchMirror(path.Dir(in.Name), s)
		switch s.State {
		case federation.StateEntryMalformed, federation.StateLimitCount:
			// Not read, so it takes the url from no other entry.
		default:
			entry.Address = s.Entry.Identity
		}
		if s.State == federation.StateCycle {
			// The mirror is a copy of the manifest that is served already.
			continue
		}
		if err := c.addSource(s, in.Manifest); err != nil {
			entry.Refusal = string(federation.StateMirrorUnreadable)
			c.warnSource(s, entry.Refusal, "is not served, its directory cannot be opened: "+err.Error())
		} else if !s.Usable() {
			if !s.State.Resolved() || s.Refusal != trust.CodeManifestFailed {
				entry.Refusal = s.Reason()
			}
			c.warnSource(s, s.Reason(), "is not served from its local mirror")
		}
		if next := s.Entry.Ref.Temporal.Value().SupersededBy; !next.IsAbsent() && strings.TrimSpace(next.Or("")) == "" {
			c.warnSource(s, string(federation.StateEntryMalformed), "has a superseded_by that cannot be read, so it is active at no date")
		}
	}
	return nil
}

// addSource adds the manifest of a source: with its units when it is used, and
// with its verdict alone when its tier is failed. declaring is the manifest that
// declares it.
func (c *Catalog) addSource(s *federated.Source, declaring *manifest.Manifest) error {
	out := &source{desc: mcpserver.Manifest{ID: s.Entry.ID, Trust: tierOf(s.Decision)}, model: s.Manifest, decision: s.Decision}
	switch {
	case s.Usable():
	case s.Refusal == trust.CodeManifestFailed:
		out.model, out.first = &manifest.Manifest{}, len(c.engine)
		c.sources = append(c.sources, out)
		return nil
	default:
		return nil
	}
	out.dir = path.Dir(s.MirrorPath)
	var err error
	if out.root, err = c.tree.OpenRoot(filepath.FromSlash(out.dir)); err != nil {
		return err
	}
	describeRoot(&out.desc, s.Manifest)
	if f := federated.FloorOf(s.Manifest, declaring); f != nil {
		out.desc.Floor = &mcpserver.Floor{Weaker: f.Weaker, Attestation: mcpserver.Attestation{Required: f.RequireAttestation,
			TrustedProviders: f.TrustedProviders, AttestationURL: f.AttestationURL, AttestationJWKS: f.AttestationJWKS}}
	}
	for _, w := range s.Decision.Warnings {
		c.warnSource(s, w.Code, "is served, and the decision about its trust says: "+w.Detail)
	}
	for _, d := range s.Diagnostics {
		if d.Code == diag.FederationCompositionNotRead {
			c.warnSource(s, string(d.Code), "has includes, and their units are not served")
			out.desc.Warnings = append(out.desc.Warnings, mcpserver.CatalogWarning{Code: string(d.Code), Message: d.Message})
		}
	}
	if !s.Pin.Satisfied() {
		c.warnSource(s, string(s.Pin.Code), "has the version '"+diag.Clip(s.Pin.Version, diag.MaxValueLength)+
			"', which the version_pin does not accept; it is served all the same")
	}
	out.first = len(c.engine)
	out.units = c.addUnits(s.Entry.ID, s.Manifest, func(unit *mcpserver.Unit, u *manifest.Unit) {
		if u.ContentHash.IsAbsent() {
			unit.Refusal = string(diag.UnitHashRequired)
		}
	})
	c.sources = append(c.sources, out)
	return nil
}

func (c *Catalog) warnSource(s *federated.Source, code, what string) {
	c.warn(code, "the manifest declared as '%s' %s", diag.Clip(s.Entry.ID, diag.MaxValueLength), what)
}

// watchMirror watches the local mirror of an entry and the envelope beside it,
// also when they could not be read, and keeps both from being the content of a
// unit. dir is the directory of the manifest that declares the entry.
func (c *Catalog) watchMirror(dir string, s *federated.Source) {
	if code, _ := manifest.CheckPath(s.Entry.LocalMirror); s.Entry.LocalMirror == "" || code != "" {
		return
	}
	name := path.Join(dir, s.Entry.LocalMirror)
	if slices.Contains(c.manifests, name) {
		return
	}
	c.manifests = append(c.manifests, name)
	now := func(name string, limit int64) fileState {
		data, _, err := readFile(c.tree, filepath.FromSlash(name), limit)
		return stateOf(data, err)
	}
	limit := int64(document.DefaultMaxBytes)
	mirror, envelope := fileState{}, fileState{}
	if s.Digest.IsZero() {
		mirror = now(name, limit)
	} else {
		mirror = stateRead(s.Digest)
	}
	switch s.SignatureState {
	case federation.SignatureFound:
		envelope = stateOf(s.Signature, nil)
	case federation.SignatureAbsent:
		envelope = fileState{kind: "absent"}
	default:
		envelope = now(name+signature.EnvelopeSuffix, signature.MaxEnvelopeSize)
	}
	c.watchTree(CodeManifestChanged, name, limit, mirror)
	c.watchTree(CodeEnvelopeChanged, name+signature.EnvelopeSuffix, signature.MaxEnvelopeSize, envelope)
}

// loadSource reads a unit of a source below the directory of its mirror.
//
// The mirror is "a local copy of the remote manifest" (SPEC.md:761), and the
// specification does not say that the files of its units are copied with it. A
// file at the path can be a file of this project that is no content of the unit.
// So the content is served only when the unit declares a content_hash and the
// bytes have it (finding FD33).
//
// The file of a unit of the served manifest is refused as well: that manifest is
// the statement of this project about its file, and a mirror beside it must not
// give out what the project hides or limits.
func (c *Catalog) loadSource(ctx context.Context, s *source, u *manifest.Unit, opts trust.ServeOptions) ([]byte, error) {
	if u.ContentHash.IsAbsent() {
		return nil, &mcpserver.Error{Code: string(diag.UnitHashRequired), Message: "the unit of a local mirror declares no content_hash"}
	}
	data, d := s.decision.Load(ctx, s.root, u, opts)
	if d.Outcome != trust.Served {
		return nil, refusal(d)
	}
	if d.ContentVerified != trust.ContentVerifiedTrue {
		return nil, &mcpserver.Error{Code: integrity.CodeMismatch, Message: "the content was not checked against its content_hash"}
	}
	if c.ownsFile(path.Join(s.dir, u.Path.Or(""))) {
		return nil, &mcpserver.Error{Code: mcpserver.CodeFileOfPrimary, Message: "the file is that of a unit of the served manifest"}
	}
	return data, nil
}

// ownsFile reports whether the file at name in the tree, or a directory above
// it, is the file of a unit of the served manifest. It compares files and not
// paths, so a link to the file is the file.
func (c *Catalog) ownsFile(name string) bool {
	var above []os.FileInfo
	for ; ; name = path.Dir(name) {
		info, err := c.tree.Stat(filepath.FromSlash(name))
		if err != nil {
			return true // The file was just read. What it is now cannot be told.
		}
		above = append(above, info)
		if name == "." {
			break
		}
	}
	units := c.model.Units.Value()
	for i := range units {
		root, file := c.root, units[i].Path.Or("")
		if from, included := c.provenance(units[i].ID.Or("")); included {
			root, file = c.dirs[from.PathBase], from.DeclaredPath
		}
		if file == "" || root == nil {
			continue
		}
		info, err := root.Stat(filepath.FromSlash(file))
		if err == nil && slices.ContainsFunc(above, func(have os.FileInfo) bool { return os.SameFile(have, info) }) {
			return true
		}
	}
	return false
}
