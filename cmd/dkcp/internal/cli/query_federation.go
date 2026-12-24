package cli

import (
	"path"

	"github.com/descoped/dkcp/cmd/dkcp/internal/federated"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/federation"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/temporal"
	"github.com/descoped/dkcp/trust"
)

// declaredManifest is a declared manifest that took part in a query.
type declaredManifest struct {
	// ID is manifests[].id, the source_manifest of its results.
	ID string `json:"id"`
	// ReadFrom is where it was read: its mirror, relative to the directory of
	// the manifest that was queried, or its URL. The path of a unit is
	// relative to it.
	ReadFrom string `json:"read_from"`
	// Tier is its trust tier, by its own signature.
	Tier        string   `json:"tier"`
	TierReasons []string `json:"tier_reasons"`
}

// federatedQuery is what a query with --federation-scope declared is answered
// from.
type federatedQuery struct {
	index     *query.Index
	manifests []declaredManifest
	// incomplete says that a declared manifest took no part.
	incomplete bool
	// warnings are about the manifests and not about the request.
	warnings []diag.Diagnostic
}

// federate reads the manifests that c declares and prepares the query over
// them and m, the manifest that is queried: c, or its composition.
func federate(c checked, m *manifest.Manifest, q federationRequest) (federatedQuery, *refusal) {
	ctx, cancel := interruptContext()
	defer cancel()
	res, decision, r := readFederation(ctx, q)
	if r != nil {
		return federatedQuery{}, r
	}
	fed, used := res.Query()
	out := federatedQuery{
		index: query.NewFederatedIndex(m, fed), manifests: []declaredManifest{},
		incomplete: len(fed.Missing)+fed.Unlisted > 0,
	}
	warn := func(code, message, source string) {
		out.warnings = append(out.warnings, diag.Diagnostic{
			Code: diag.Code(code), Severity: diag.SeverityWarning, Message: message, Source: source,
		})
	}
	if !decision.ServingAllowed() {
		warn(trust.CodeManifestFailed, "a consumer that decides on trust refuses this manifest: "+decision.Detail, "")
	}
	for _, w := range decision.Warnings {
		warn(w.Code, w.Detail, "")
	}
	if *q.flags.fetch && !federated.MayFetch(decision, q.checked.invalid()) {
		warn(federation.CauseFetchNotAllowed, "nothing was fetched for this manifest: its trust tier is "+string(decision.Tier)+
			reasonList(tierReasons(decision))+", and only a trusted manifest may name what is fetched", "")
	}
	for _, i := range used {
		s := &res.Sources[i]
		from := q.relative(s)
		out.manifests = append(out.manifests, declaredManifest{
			ID: s.Entry.ID, ReadFrom: from, Tier: string(s.Decision.Tier), TierReasons: tierReasons(s.Decision),
		})
		for _, w := range s.Decision.Warnings {
			warn(w.Code, w.Detail, from)
		}
		for _, d := range diag.WithSeverity(s.Diagnostics, diag.SeverityWarning) {
			// The other warnings are for "dkcp validate" of that manifest.
			if d.Code == diag.FederationCompositionNotRead {
				d.Source = from
				out.warnings = append(out.warnings, d)
			}
		}
	}
	for i := range res.Sources {
		if text := res.WeakerThanFloor(i, q.path); text != "" {
			warn(string(diag.GovernedAttestationWeaker), text, "")
		}
		s := &res.Sources[i]
		if s.Depth == 1 && !s.Pin.Satisfied() {
			warn(string(s.Pin.Code), "the manifest declared as '"+diag.Clip(s.Entry.ID, diag.MaxValueLength)+"' has the version '"+
				diag.Clip(s.Pin.Version, diag.MaxValueLength)+"', which the version_pin '"+diag.Clip(s.Entry.Pin.Version, diag.MaxValueLength)+
				"' ("+string(s.Pin.Policy)+") does not accept; it is used all the same", "")
		}
	}
	return out, nil
}

// relative is where a source was read: its URL, or its mirror relative to the
// directory of the manifest that declares it, as the paths of the units are.
func (q federationRequest) relative(s *federated.Source) string {
	if s.MirrorPath == "" {
		return s.RetrievedFrom
	}
	// A mirror that was read has passed the path rule. It is relative to the
	// manifest as written, for the one hop of a query.
	return path.Clean(s.Entry.LocalMirror)
}

// manifest returns the declared manifest with the id, or nil.
func (f *federatedQuery) manifest(id string) *declaredManifest {
	for i := range f.manifests {
		if f.manifests[i].ID == id {
			return &f.manifests[i]
		}
	}
	return nil
}

// locate puts the file in the place of the id of a manifest in the warnings of
// the query engine, which knows the ids only.
func (f *federatedQuery) locate(ds []diag.Diagnostic) {
	for i := range ds {
		if m := f.manifest(ds[i].Source); m != nil {
			ds[i].Source = m.ReadFrom
		}
	}
}

// code is the code of an answer that lacks a declared manifest.
func (f *federatedQuery) code(resp *query.Response) string {
	for _, d := range resp.Warnings {
		if d.Code == diag.FederationScopePartial {
			return string(d.Code)
		}
	}
	return string(diag.FederationScopeLocal)
}

// asOfDate is the effective date of a request that the query engine accepted
// (C18): as_of, or today in UTC.
func asOfDate(req query.Request) temporal.Bound {
	if req.AsOf != "" {
		if b, err := temporal.ParseBound(req.AsOf); err == nil {
			return b
		}
	}
	return temporal.Day(req.Now)
}
