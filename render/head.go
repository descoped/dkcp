package render

import (
	"maps"
	"path"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/lint"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/trust"
)

// The whitelist: schema/render-schema.json of the specification at v0.34.0, $id kcp-render-schema-0.3. A test
// compares the lists with the vendored text of that file.
var (
	topScalars         = []string{"project", "version", "updated", "language", "license"}
	unitFields         = []string{"id", "aliases", "kind", "path", "intent", "format", "content_type", "language", "scope", "audience", "license", "validated", "update_frequency", "triggers", "not_for", "payment", "rate_limits"}
	manifestBlocks     = []string{"payment", "rate_limits", "serving"}
	relationshipFields = []string{"from", "to", "type"}
	federationFields   = []string{"id", "url", "relationship", "context", "agent_identity"}
	provenanceFields   = []string{"publisher", "publisher_url", "contact", "publisher_did"}
	requirementFields  = []string{"require_attestation", "trusted_providers", "attestation_url", "attestation_jwks", "propagate_to_governed"}
	structureFields    = []string{"primary", "contains", "density"}
)

// renderBlock is the render block: what the output was made from and with.
func (r *renderer) renderBlock() object {
	o := object{}
	if v, ok := r.value("kcp_version", "kcp_version", r.written.KCPVersion); ok {
		o = append(o, member{"kcp_version", v})
	}
	o = append(o, member{"renderer", Renderer}, member{"lint_rules", lint.Version})
	// The settings that change which units are eligible or present are part of what the output says.
	if at := r.in.Options.AsOf; !at.IsZero() {
		o = append(o, member{"as_of", at.String()})
	}
	if level := r.in.Options.SensitivityMax; level != "" {
		o = append(o, member{"sensitivity_max", level})
	}
	if len(r.approved) > 0 {
		o = append(o, member{"approved_units", r.approved})
	}
	return append(o, member{"source", object{{"path", r.name}, {"sha256", r.source}}})
}

// head renders the fields at the root of the manifest: the project, the trust block, and the payment, rate_limits
// and serving blocks. It records every other root field. The lists of units, relationships and federated manifests
// are rendered on their own.
func (r *renderer) head() (project, trustBlock, blocks object) {
	var provenance, requirements object
	for name, f := range fields(reflect.ValueOf(*r.written)) {
		switch {
		case name == "units" || name == "relationships" || name == "manifests" || name == "kcp_version":
		case name == "composition":
			if !f.IsAbsent() {
				r.drop(name, ReasonCompositionResolved, leaves(f))
			}
		case name == "trust":
			if !f.IsSet() {
				r.dropField(name, f)
				continue
			}
			provenance, requirements = r.trustClaims()
		case slices.Contains(topScalars, name):
			if v, ok := r.value(name, name, f); ok {
				if name == "project" {
					name = "name"
				}
				project = append(project, member{name, v})
			}
		case slices.Contains(manifestBlocks, name):
			if v, ok := r.value(name, name, f); ok {
				blocks = append(blocks, member{name, v})
			}
		default:
			r.dropField(name, f)
		}
	}
	r.extra("", reflect.ValueOf(*r.written))
	return project, r.trust(provenance, requirements), blocks
}

// trustClaims renders the two parts of the manifest's trust block that the schema has.
func (r *renderer) trustClaims() (provenance, requirements object) {
	block := r.written.Trust.Value()
	written := false
	for name, f := range fields(reflect.ValueOf(block)) {
		written = written || !f.IsAbsent()
		switch {
		case name == "provenance" && f.IsSet():
			provenance = r.block("trust.provenance", block.Provenance, provenanceFields)
		case name == "agent_requirements" && f.IsSet():
			requirements = r.block("trust.agent_requirements", block.AgentRequirements, requirementFields)
		default:
			r.dropField("trust."+name, f)
		}
	}
	r.extra("trust", reflect.ValueOf(block))
	if !written && len(block.Extra) == 0 {
		r.drop("trust", ReasonNotInSchema, 1)
	}
	return provenance, requirements
}

// block renders a set field that is a mapping, with a whitelist.
func (r *renderer) block(path string, f field, whitelist []string) object {
	v := valueOf(f)
	o := r.object(path, v, whitelist)
	if len(o) == 0 && leavesOf(v) == 0 {
		r.rendered()
	}
	return o
}

// trust is the trust block: the consumer's decision first, then what the manifest claims.
func (r *renderer) trust(provenance, requirements object) object {
	d := r.in.Decision
	o := object{
		{"tier", string(d.Tier)},
		{"origin", d.Origin.Value},
		{"origin_evidence", string(d.Origin.Evidence)},
		{"pinned", d.Pinned},
		{"quantum_safe_pinned", d.QuantumSafePinned},
	}
	if len(d.Reasons) > 0 {
		o = append(o, member{"reason", string(d.Reasons[0])})
	}
	signature := object{{"method", "jws"}}
	if c := d.Determining; c != nil {
		signature = append(signature, candidate(*c)...)
		if c.Standing {
			signature = append(signature, member{"key_source", "allowlist:" + r.allowlistName()})
		}
	}
	signature = append(signature, member{"status", string(d.SignatureStatus)})
	var others list
	for _, c := range d.Candidates {
		if !c.Determining {
			others = append(others, append(candidate(c), member{"status", string(c.Status)}))
		}
	}
	if len(others) > 0 {
		signature = append(signature, member{"additional", others})
	}
	o = append(o, member{"signature", signature})
	if len(provenance) > 0 {
		o = append(o, member{"provenance", provenance})
	}
	if len(requirements) > 0 {
		o = append(o, member{"agent_requirements", requirements})
	}
	return o
}

// candidate renders one signature. The key id and the algorithm are text of the envelope, which is no more trusted
// than the manifest, and a value that would not be rendered from a manifest is left out here too.
func candidate(c trust.Candidate) object {
	var o object
	if reason, _ := text("algorithm", c.Algorithm); reason == "" && isToken(c.Algorithm) {
		o = append(o, member{"algorithm", c.Algorithm})
	}
	// Nothing is known about an algorithm that has no row in the registry (RFC-0033 §9).
	if c.Status != trust.StatusUnsupported {
		o = append(o, member{"quantum_safe", c.QuantumSafe})
	}
	if reason, _ := text("key_id", c.KeyID); reason == "" && c.KeyID != "" {
		o = append(o, member{"key_id", c.KeyID})
	}
	return o
}

func (r *renderer) allowlistName() string {
	if r.in.AllowlistName == "" {
		return trust.AllowlistFileName
	}
	return path.Base(filepath.ToSlash(r.in.AllowlistName))
}

// edges renders the relationships and the federated manifests. Nothing is fetched, so the tier of every federated
// manifest is unrendered (RFC-0018 §7).
func (r *renderer) edges() object {
	var out object
	if f := r.m.Relationships; !f.IsAbsent() {
		out = append(out, r.edgeList("relationships", f, len(f.Value()), func(i int) (reflect.Value, bool) {
			e := f.Value()[i]
			return reflect.ValueOf(e), r.withheld[e.From.Value()] || r.withheld[e.To.Value()]
		}, relationshipFields, nil)...)
	}
	if f := r.written.Manifests; !f.IsAbsent() {
		out = append(out, r.edgeList("manifests", f, len(f.Value()), func(i int) (reflect.Value, bool) {
			return reflect.ValueOf(f.Value()[i]), false
		}, federationFields, object{{"target_tier", "unrendered"}})...)
	}
	return out
}

func (r *renderer) edgeList(name string, f field, n int, at func(int) (reflect.Value, bool), whitelist []string, more object) object {
	if f.IsInvalid() {
		r.drop(name, ReasonInvalidValue, 1)
		return nil
	}
	if f.Dropped() > 0 {
		r.drop(name, ReasonInvalidValue, f.Dropped())
	}
	if n == 0 && f.Dropped() == 0 {
		r.rendered()
	}
	items := list{}
	for i := range n {
		v, hidden := at(i)
		where := indexed(name, i)
		count := max(1, leavesOf(v))
		if hidden {
			r.drop(where, ReasonSensitivityAboveMax, count)
			continue
		}
		if leavesOf(v) == 0 {
			r.drop(where, ReasonInvalidValue, 1)
			continue
		}
		items = append(items, append(r.object(where, v, whitelist), more...))
	}
	key := name
	if name == "manifests" {
		key = "federation"
	}
	return object{{key, items}}
}

// sanitization is the record of what is not in the output, and of the units that are pointers.
func (r *renderer) sanitization() object {
	o := object{{"schema", Schema}}
	dropped := list{}
	for _, d := range r.drops {
		item := object{{"path", d.Path}, {"reason", d.Reason}}
		if d.Expected != "" {
			item = append(item, member{"algorithm", d.Algorithm}, member{"expected", d.Expected})
		}
		if d.Observed != "" {
			item = append(item, member{"observed", d.Observed})
		}
		dropped = append(dropped, item)
	}
	quarantined := list{}
	for _, q := range r.quarantines {
		quarantined = append(quarantined, object{{"path", q.Path}, {"reason", q.Reason},
			{"original_sha256", q.OriginalSHA256}, {"action", "held_for_review"}})
	}
	pointers := list{}
	for _, c := range r.pointers() {
		pointers = append(pointers, object{{"reason", c.Reason}, {"units", c.Units}})
	}
	return append(o, member{"dropped", dropped}, member{"quarantined", quarantined}, member{"pointers", pointers},
		member{"stats", object{
			{"fields_in", r.stats.In},
			{"fields_rendered", r.stats.Rendered},
			{"fields_dropped", r.stats.Dropped},
			{"fields_quarantined", r.stats.Quarantined},
		}})
}

// pointers counts the units that are pointers, each under the first of its reasons.
func (r *renderer) pointers() []Count {
	counts := map[string]int{}
	for _, u := range r.outUnits {
		if !u.LoadEligible {
			counts[u.Reasons[0]]++
		}
	}
	var out []Count
	for _, reason := range slices.Sorted(maps.Keys(counts)) {
		out = append(out, Count{Reason: reason, Units: counts[reason]})
	}
	return out
}

// aboveCeiling reports whether the consumer's sensitivity ceiling leaves the unit out.
func (r *renderer) aboveCeiling(u *manifest.Unit) bool {
	limit, set := manifest.SensitivityRank(r.in.Options.SensitivityMax)
	if !set {
		return false
	}
	level, known := r.m.SensitivityForCeiling(u)
	rank, _ := manifest.SensitivityRank(level)
	return !known || rank > limit
}

// sensitivityReason returns the code for a unit whose sensitivity nobody cleared. A ceiling clears every unit it
// admits.
func (r *renderer) sensitivityReason(u *manifest.Unit) string {
	if r.in.Options.SensitivityMax != "" {
		return ""
	}
	level, known := r.m.SensitivityForCeiling(u)
	if !known {
		if !r.m.EffectiveVisibility(u).IsAbsent() {
			return string(diag.UnitSensitivityNotCleared)
		}
		// Not declared, or declared and not readable, which reads as restricted here.
		level = r.m.EffectiveSensitivity(u).Or("")
	}
	if rank, ok := manifest.SensitivityRank(level); ok && rank >= sensitiveRank || !ok && level != "" {
		return string(diag.UnitSensitivityNotCleared)
	}
	return ""
}

var sensitiveRank, _ = manifest.SensitivityRank(manifest.SensitivityConfidential)
