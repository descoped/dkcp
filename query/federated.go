package query

import (
	"fmt"
	"strings"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/manifest"
)

// Source is a manifest that the local manifest declares in its manifests
// block and that takes part in a query with federation_scope: declared.
type Source struct {
	// ID is manifests[].id, the source_manifest of every result from it.
	ID string
	// Manifest is the manifest that was read.
	Manifest *manifest.Manifest
	// Caution, when it is set, is put on every result from the manifest. SPEC
	// §3.6 asks for one on a result that is there only because
	// include_all_temporal switched the manifest-level filter off.
	Caution string
}

// Missing is a declared manifest that takes no part in the query although it
// should: it was not fetched, could not be read, or was refused.
type Missing struct {
	// ID is manifests[].id as written.
	ID string
	// Reason is the stable code of why, such as not_fetched.
	Reason string
}

// Federation is what became of the manifests that the local manifest
// declares. This package reads no file and opens no connection: the caller
// has read the manifests and has decided which of them may be used.
type Federation struct {
	// Sources are the manifests that take part, in declaration order.
	Sources []Source
	// Missing are the ones that do not. An entry that the manifest itself
	// rules out at the evaluation date is not one of them: a skipped manifest
	// is "invisible to the caller, identical to a sub-manifest with no
	// matching units" (SPEC §3.6).
	Missing []Missing
	// Unlisted is the number of declarations that have no name to report:
	// entries that cannot be read, and entries past a limit.
	Unlisted int
}

// federated is the part of an Index that only NewFederatedIndex sets.
type federated struct {
	// parts holds the index of each manifest, the local one first, and ids
	// the id of each, "" for the local one. offsets says where the units of
	// each part start in the units of the whole.
	parts    []*Index
	ids      []string
	offsets  []int
	cautions []string

	missing  []Missing
	unlisted int
}

// NewFederatedIndex prepares the local manifest and the manifests it declares
// for queries. A request with federation_scope: declared is answered from all
// of them, and any other request from the local manifest alone, as the Index
// of NewIndex answers it.
//
// The units of all manifests are candidates of one query: every filter, the
// scorer, the budget and the limit apply to them alike (SPEC §15.8). At equal
// score the local units come first, then those of each source in the order of
// Sources; that is declaration order read across manifests (finding FD31).
//
// The manifests stay apart in everything else. An id names a unit of its own
// manifest only, so superseded_by, hints.summary_unit and depends_on never
// lead into another manifest, and the root defaults of a manifest hold for
// its own units.
//
// When a declared manifest is missing, every response to declared says so:
// federation_scope_local when no declared manifest takes part, and otherwise
// federation_scope_partial.
func NewFederatedIndex(local *manifest.Manifest, f Federation) *Index {
	own := NewIndex(local)
	if local == nil {
		return own
	}
	ix := &Index{manifest: local, federated: &federated{
		missing: append([]Missing(nil), f.Missing...), unlisted: f.Unlisted,
	}}
	ix.add("", "", own)
	for _, source := range f.Sources {
		if source.Manifest == nil {
			// A source without a manifest cannot take part, and must not be
			// taken for one with no units.
			ix.federated.missing = append(ix.federated.missing, Missing{ID: source.ID, Reason: CodeManifestMissing})
			continue
		}
		ix.add(source.ID, source.Caution, NewIndex(source.Manifest))
	}
	return ix
}

// add appends the units of a part, with their references moved to where the
// units of the part now are.
func (ix *Index) add(id, caution string, part *Index) {
	f, offset := ix.federated, len(ix.units)
	for _, u := range part.units {
		u.part = len(f.parts)
		if u.summary >= 0 {
			u.summary += offset
		}
		if u.successor >= 0 {
			u.successor += offset
		}
		ix.units = append(ix.units, u)
	}
	f.parts, f.ids = append(f.parts, part), append(f.ids, id)
	f.offsets, f.cautions = append(f.offsets, offset), append(f.cautions, caution)
}

// partOf returns the index of the one manifest that unit i is from, and the
// offset of its units in ix.
func (ix *Index) partOf(i int) (own *Index, offset int) {
	if ix.federated == nil {
		return ix, 0
	}
	n := ix.units[i].part
	return ix.federated.parts[n], ix.federated.offsets[n]
}

// sourceOf returns the source_manifest of unit i, nil for a local unit.
func (ix *Index) sourceOf(i int) *string {
	if ix.federated == nil || ix.units[i].part == 0 {
		return nil
	}
	return clone(&ix.federated.ids[ix.units[i].part])
}

// sourceCaution returns the caution of the manifest that unit i is from.
func (ix *Index) sourceCaution(i int) string {
	if ix.federated == nil {
		return ""
	}
	return ix.federated.cautions[ix.units[i].part]
}

// refOf returns the name of unit i in a response; see Result.Ref.
func (ix *Index) refOf(i int) string {
	if source := ix.sourceOf(i); source != nil {
		return ref(*source, ix.units[i].id)
	}
	return ix.units[i].id
}

func ref(source, id string) string {
	if source == "" {
		return id
	}
	return source + "#" + id
}

// missingWarning says which declared manifests took no part, so that an
// answer without their units is never taken for the whole answer.
func (f *federated) missingWarning() []diag.Diagnostic {
	missing := len(f.missing) + f.unlisted
	if missing == 0 {
		return nil
	}
	var names []string
	for i, m := range f.missing {
		if i == maxNamedUnits {
			break
		}
		names = append(names, "'"+diag.Clip(m.ID, diag.MaxValueLength/2)+"' ("+m.Reason+")")
	}
	if more := len(f.missing) - len(names); more > 0 {
		names = append(names, fmt.Sprintf("%d more", more))
	}
	if f.unlisted > 0 {
		names = append(names, fmt.Sprintf("%d that were excluded by a limit or are invalid", f.unlisted))
	}
	d := diag.Diagnostic{Code: diag.FederationScopePartial, Severity: diag.SeverityWarning, Path: "manifests"}
	d.Message = fmt.Sprintf("%d federated manifests were not queried, and the results do not include their units: ", missing)
	if missing == 1 {
		d.Message = "a federated manifest was not queried, and the results do not include its units: "
	}
	if len(f.parts) == 1 {
		d.Code = diag.FederationScopeLocal
		d.Message = "federation_scope: declared was reduced to local, because no federated manifest was queried: "
	}
	d.Message += strings.Join(names, ", ")
	return []diag.Diagnostic{d}
}
