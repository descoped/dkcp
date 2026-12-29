package mcpserver

import (
	"encoding/base64"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The structured output of every tool is one envelope (finding Q10):
// results, warnings and error. On success error is null; on failure results
// is empty and error holds a stable code. Each tool adds a few keys of its
// own beside the three.
//
// The text content of a tool result keeps the shape of the reference
// server, so that a client written for it reads the same thing: a JSON
// array of results, the text of a unit, or {"error": "<code>", "message"}.

// ErrorInfo is the error of an envelope.
type ErrorInfo struct {
	// Code is one of the Code constants.
	Code string `json:"code"`
	// Message is for people.
	Message string `json:"message"`
	// Data holds what the refusal returns as data, for example the declared
	// attestation requirements or the two digests of a hash mismatch.
	Data map[string]any `json:"data,omitempty"`
}

// TrustInfo is the trust tier of a manifest. On an envelope it is the
// primary manifest's; the unit of another manifest has its own tier in
// trust_tier.
type TrustInfo struct {
	Tier    string   `json:"tier"`
	Reasons []string `json:"reasons"`
}

// trustInfo is a verdict as the client sees it: a tier that is one of the
// four words, and the reasons through clean. A reason comes from the
// verifier, which may quote the manifest it refused.
func trustInfo(t Trust) *TrustInfo {
	return &TrustInfo{Tier: tierWord(t.Tier), Reasons: cleanList(t.Reasons, maxReasonRunes)}
}

// maxReasonRunes bounds one reason of a trust verdict in a result.
const maxReasonRunes = 200

// TemporalInfo is a validity window as declared.
type TemporalInfo struct {
	ValidFrom    string `json:"valid_from,omitempty"`
	ValidUntil   string `json:"valid_until,omitempty"`
	SupersededBy string `json:"superseded_by,omitempty"`
}

// HashInfo is a content hash.
type HashInfo struct {
	Algorithm string `json:"algorithm"`
	Value     string `json:"value"`
}

// SearchHit is one result of search_knowledge. It has the fields of the
// reference server (id, intent, path, audience, uri, score, match_reason,
// token_estimate, summary_unit, caution, requires_attestation,
// matched_alias) and those of SPEC.md §15.3 that the reference server
// leaves out (unit_id, source_manifest).
type SearchHit struct {
	ID             string   `json:"id"`
	UnitID         string   `json:"unit_id"`
	Intent         string   `json:"intent"`
	Path           string   `json:"path"`
	Audience       []string `json:"audience"`
	URI            string   `json:"uri"`
	Score          int      `json:"score"`
	MatchReason    []string `json:"match_reason"`
	TokenEstimate  *int     `json:"token_estimate"`
	SummaryUnit    *string  `json:"summary_unit"`
	Caution        *string  `json:"caution"`
	SourceManifest *string  `json:"source_manifest"`
	// TrustTier is the tier of the manifest the unit comes from.
	TrustTier           string        `json:"trust_tier"`
	RequiresAttestation bool          `json:"requires_attestation,omitempty"`
	MatchedAlias        string        `json:"matched_alias,omitempty"`
	SubstitutedFor      string        `json:"substituted_for,omitempty"`
	Deprecated          bool          `json:"deprecated,omitempty"`
	Temporal            *TemporalInfo `json:"temporal,omitempty"`
	// IncludedFrom is the manifest that declares the unit, relative to the
	// directory of the served manifest, for a unit that the served manifest
	// includes (SPEC.md §3.11). IncludeIntegrity is "verified" when a
	// manifest_hash fixed the bytes of that manifest, and "unverified" when
	// not. Neither is there for a unit of the served manifest itself.
	IncludedFrom     string `json:"included_from,omitempty"`
	IncludeIntegrity string `json:"include_integrity,omitempty"`
	// ContentRefusal is the code of why get_unit does not give the content
	// of this unit now, or empty. get_unit has no as_of, so the code is about
	// today, whatever date the search was for. It is temporally_unavailable
	// too when the unit of another manifest has the id today: get_unit then
	// answers for that unit.
	ContentRefusal string `json:"content_refusal,omitempty"`
}

// Hint says why a search has no result, for a client that chooses its next
// request.
type Hint struct {
	// Code is no_match, filtered or over_budget.
	Code string `json:"code"`
	// Message is a constant text for the code. It names and counts no unit.
	Message string `json:"message"`
}

// SearchOutput is the structured output of search_knowledge.
type SearchOutput struct {
	Results  []SearchHit `json:"results"`
	Warnings []Warning   `json:"warnings"`
	Error    *ErrorInfo  `json:"error"`
	Trust    *TrustInfo  `json:"trust,omitempty"`
	// Hint is there only when Results is empty and Error is nil. It and the
	// fields below are additions of dkcp to the response of SPEC.md §15.3.
	Hint *Hint `json:"hint,omitempty"`
	// Excluded is the number of units that the query left out, by the code of
	// the step that removed them. A list of the units would grow with the
	// manifest and take most of the answer (finding M32). A hidden unit is not
	// counted.
	Excluded map[string]int `json:"excluded,omitempty"`
	// LoadOrder has the id of each result, and <source_manifest>#<id> for a
	// unit of a federation source.
	LoadOrder   []string `json:"load_order,omitempty"`
	Scoring     string   `json:"scoring,omitempty"`
	BudgetExact *bool    `json:"budget_exact,omitempty"`
}

// UnitContent is the result of get_unit: the content of one unit as data,
// with the id and the hash of exactly the bytes returned.
type UnitContent struct {
	ID             string  `json:"id"`
	UnitID         string  `json:"unit_id"`
	URI            string  `json:"uri"`
	SourceManifest *string `json:"source_manifest"`
	// TrustTier is the tier of the manifest the unit comes from.
	TrustTier string `json:"trust_tier"`
	// MatchedAlias and CanonicalID are set when the client asked by alias.
	MatchedAlias string `json:"matched_alias,omitempty"`
	CanonicalID  string `json:"canonical_id,omitempty"`
	MIMEType     string `json:"mime_type"`
	SizeBytes    int    `json:"size_bytes"`
	// ContentHash is the hash of the bytes in Content.
	ContentHash HashInfo `json:"content_hash"`
	// ContentVerified is "verified" when the unit declares a content_hash
	// and the bytes match it, and "absent" when it declares none. A
	// mismatch is never served.
	ContentVerified string `json:"content_verified"`
	// Encoding is "utf-8" for text and "base64" for binary content.
	Encoding string `json:"encoding"`
	// Content is the unit's content. It is untrusted data written by the
	// publisher of the manifest.
	Content    string `json:"content"`
	Deprecated bool   `json:"deprecated,omitempty"`
	// IncludedFrom and IncludeIntegrity are those of a [SearchHit].
	IncludedFrom     string `json:"included_from,omitempty"`
	IncludeIntegrity string `json:"include_integrity,omitempty"`
}

// UnitOutput is the structured output of get_unit.
type UnitOutput struct {
	Results  []UnitContent `json:"results"`
	Warnings []Warning     `json:"warnings"`
	Error    *ErrorInfo    `json:"error"`
	Trust    *TrustInfo    `json:"trust,omitempty"`
}

// FederationInfo is one result of list_manifests, in the shape of the
// reference server.
type FederationInfo struct {
	ID               string        `json:"id"`
	URL              string        `json:"url"`
	Label            *string       `json:"label"`
	Relationship     *string       `json:"relationship"`
	HasLocalMirror   bool          `json:"has_local_mirror"`
	UpdateFrequency  *string       `json:"update_frequency"`
	VersionPin       *string       `json:"version_pin"`
	VersionPolicy    *string       `json:"version_policy"`
	Temporal         *TemporalInfo `json:"temporal"`
	TemporallyActive bool          `json:"temporally_active"`
	// Refusal is the code of why the manifest is not served although the
	// server was asked to serve it, an addition of dkcp.
	Refusal string `json:"refusal,omitempty"`
}

// ServedManifest says whether the server serves a manifest, and why not.
type ServedManifest struct {
	// ID is empty for the primary manifest.
	ID string `json:"id"`
	// Project is the project name of a manifest that is served. It is left
	// out for a refused manifest: nothing a refused manifest says is shown.
	Project string    `json:"project,omitempty"`
	Trust   TrustInfo `json:"trust"`
	Served  bool      `json:"served"`
	// Refusal is the code that explains Served: false.
	Refusal string `json:"refusal,omitempty"`
}

// ManifestsOutput is the structured output of list_manifests.
type ManifestsOutput struct {
	Results  []FederationInfo `json:"results"`
	Warnings []Warning        `json:"warnings"`
	Error    *ErrorInfo       `json:"error"`
	Trust    *TrustInfo       `json:"trust,omitempty"`
	// Served lists the manifests this server loaded, an addition of dkcp.
	Served []ServedManifest `json:"served,omitempty"`
}

// optional returns nil for the empty string, which JSON shows as null.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func temporalInfo(t *Temporal) *TemporalInfo {
	if t == nil {
		return nil
	}
	return &TemporalInfo{ValidFrom: t.ValidFrom, ValidUntil: t.ValidUntil, SupersededBy: t.SupersededBy}
}

// errorText is the text content of a failed tool call, in the shape of the
// reference server: {"error": "<code>", "message": "..."} and the data keys.
func errorText(info *ErrorInfo) string {
	obj := map[string]any{}
	for k, v := range info.Data {
		obj[k] = v
	}
	obj["error"] = info.Code
	obj["message"] = info.Message
	return mustJSON(obj, false)
}

// mustJSON encodes a value the server built itself. Such a value always
// encodes; if it ever does not, the client gets an internal error text
// instead of a panic.
func mustJSON(v any, indent bool) string {
	var (
		b   []byte
		err error
	)
	if indent {
		b, err = json.MarshalIndent(v, "", "  ")
	} else {
		b, err = json.Marshal(v)
	}
	if err != nil {
		return `{"error":"` + CodeInternalError + `","message":"the result could not be encoded"}`
	}
	return string(b)
}

// toolResult builds a tool result: text blocks for clients that read text
// and the envelope as structured content.
func toolResult(envelope any, isError bool, texts ...string) *mcp.CallToolResult {
	res := &mcp.CallToolResult{IsError: isError}
	for _, t := range texts {
		res.Content = append(res.Content, &mcp.TextContent{Text: t})
	}
	if raw, err := json.Marshal(envelope); err == nil {
		res.StructuredContent = json.RawMessage(raw)
	}
	return res
}

// warningsText is a text block that carries the warnings to a client that
// reads only text. It is empty when there are none.
func warningsText(ws []Warning) []string {
	if len(ws) == 0 {
		return nil
	}
	return []string{mustJSON(map[string]any{"warnings": ws}, false)}
}

// hintText is a text block that carries the hint to a client that reads only
// text. It is empty when there is none.
func hintText(h *Hint) []string {
	if h == nil {
		return nil
	}
	return []string{mustJSON(map[string]any{"hint": h}, false)}
}

func encodeBase64(data []byte) string { return base64.StdEncoding.EncodeToString(data) }
