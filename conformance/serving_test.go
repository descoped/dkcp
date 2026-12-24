package conformance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/trust"
)

// The totals for the serving runner at spec tag v0.34.0: 28 case directories under fixtures/serving, each with an
// expected.json. All pass, and there is no exception list.
//
// A change in these numbers means the suite or the implementation changed. Find out which; never adjust the
// numbers to make the test pass.
const (
	wantServingCases  = 28
	wantServingPassed = 28
)

// The number of proposed trust cases in conformance/proposed/vectors/trust. A case that is added or removed
// changes this number and the table in that directory's README.
const wantProposedTrustCases = 42

// Of these, the cases with "_open": true, whose result the specification does not decide. They pin the answer this
// implementation proposes and gives.
const wantProposedTrustOpen = 16

const (
	servingDir       = "upstream/fixtures/serving"
	proposedTrustDir = "proposed/vectors/trust"
	// repositoryRoot is the repository root seen from this package. A proposed case may name files there.
	repositoryRoot = ".."
	// servingManifest is the name of the manifest in a case directory.
	servingManifest = "knowledge.yaml"
)

// servingRunnerFamily says which of upstream's two runner families this implementation belongs to. Upstream
// splits them by one property: the renderer ("cli") applies scope pinning and origins, the bridges ("bridge") do
// not. This implementation applies both, so where a fixture's if_unsupported block is written for one family, it
// is the cli block that describes it.
const servingRunnerFamily = "cli"

// servingOutcome is the part of an expected.json that the main block and the if_unsupported block share.
type servingOutcome struct {
	ServerStartup string  `json:"server_startup"`
	SignatureTier *string `json:"signature_tier"`
	// Reads is in the schema of if_unsupported and is never used from there: the suite's README says the block
	// may differ from the main one only in server_startup and signature_tier.
	Reads map[string]string `json:"reads"`
}

// servingExpected is an expected.json of a serving case. The first group is upstream's schema (conformance/
// upstream/README.md, "Serving conformance"). The second group is the extension the proposed cases use; it is
// described in conformance/proposed/vectors/trust/README.md and is refused in an upstream case.
type servingExpected struct {
	servingOutcome
	Requires                  []string        `json:"requires"`
	IfUnsupported             *servingOutcome `json:"if_unsupported"`
	IfUnsupportedRunnerFamily string          `json:"if_unsupported_runner_family"`
	Origin                    *string         `json:"origin"`
	TrustQuantumSafePinned    *bool           `json:"trust_quantum_safe_pinned"`
	TrustSignatureAlgorithm   *string         `json:"trust_signature_algorithm"`

	OriginEvidence    string            `json:"origin_evidence"`
	Corroborated      bool              `json:"origin_corroborated"`
	RetrievedFrom     string            `json:"retrieved_from"`
	Source            *servingSource    `json:"source"`
	Options           *servingOptions   `json:"options"`
	Reasons           *[]string         `json:"reasons"`
	Warnings          *[]string         `json:"warnings"`
	AllowlistCodes    *[]string         `json:"allowlist_codes"`
	SignatureStatus   *string           `json:"signature_status"`
	TrustPinned       *bool             `json:"trust_pinned"`
	PinnedBy          *string           `json:"trust_quantum_safe_pinned_by"`
	DeterminingKeyID  *string           `json:"trust_signature_key_id"`
	ReadCodes         map[string]string `json:"read_codes"`
	StandingContext   map[string]bool   `json:"standing_context"`
	UnsupportedKeyIDs *[]string         `json:"unsupported_key_ids"`

	// open is the member _open of a proposed case.
	open bool
}

// servingSource names a manifest that lives elsewhere in the repository, for a case about files that must be
// read in place. Dir is relative to the repository root.
type servingSource struct {
	Dir      string `json:"dir"`
	Manifest string `json:"manifest"`
}

// servingOptions are the consumer settings of a proposed case.
type servingOptions struct {
	AllowDerivedOrigin       bool     `json:"allow_derived_origin"`
	RefuseUnknownOrigin      bool     `json:"refuse_unknown_origin"`
	RequireDeclaredSignature bool     `json:"require_declared_signature"`
	RequireUnitHashes        bool     `json:"require_unit_hashes"`
	CapExpired               bool     `json:"cap_expired"`
	Now                      string   `json:"now"`
	RevokedKeyIDs            []string `json:"revoked_key_ids"`
}

// upstreamServingFields are the members an upstream expected.json may have. A member that is not listed fails
// the case, so that a field added upstream is noticed and not ignored.
var upstreamServingFields = map[string]bool{
	"server_startup": true, "signature_tier": true, "reads": true, "requires": true, "if_unsupported": true,
	"if_unsupported_runner_family": true, "origin": true, "trust_quantum_safe_pinned": true,
	"trust_signature_algorithm": true,
}

// servingResult is what running one case gave.
type servingResult struct {
	failures []string
	// substituted says the if_unsupported block was the expectation, because a required capability is missing.
	substituted bool
	detail      string
	note        string
	expected    servingExpected
}

// TestConformanceServing runs upstream's 28 serving cases against the trust package and asserts the totals.
//
// For each case directory it reads knowledge.yaml, knowledge.yaml.sig when there is one and trusted-keys.yaml
// when there is one, decides the trust tier, and decides each read. It compares with expected.json:
//
//   - server_startup is "refused" exactly when the tier is failed, or the manifest cannot be read.
//   - signature_tier, when given, is the tier. It is also checked against the signature status, which is how
//     upstream's renderer runner reads the field (valid is trusted, unknown-key is known, absent is unsigned), so
//     both of upstream's readings hold here.
//   - origin, when given, is the origin with asserted evidence. Otherwise the origin is unknown.
//   - trust_quantum_safe_pinned and trust_signature_algorithm, when given, are the quantum-safe pin and the
//     algorithm of the determining signature.
//   - reads is compared only when the server starts, as upstream's runners do. Each read is decided twice, by
//     ForUnit and by Load, and both must give the expected outcome. When startup is refused, every unit of the
//     manifest must be refused.
//   - requires names capabilities. "signature:<algorithm>" is asked of the signature package's self-test;
//     "pin:quantum-safe-scope" is implemented. When one is missing and the case has an if_unsupported block for
//     this runner family, that block's server_startup and signature_tier are the expectation.
//
// There is no list of excepted cases.
func TestConformanceServing(t *testing.T) {
	dirs := servingCaseDirs(t, servingDir)
	passed, failed, substituted := 0, 0, 0
	for _, dir := range dirs {
		name := filepath.Base(dir)
		r := runServingCase(dir, false)
		if r.substituted {
			substituted++
		}
		if len(r.failures) > 0 {
			failed++
			t.Errorf("FAIL %s\n        - %s", name, strings.Join(r.failures, "\n        - "))
			continue
		}
		passed++
		t.Logf("PASS %s%s", name, r.detail)
	}
	t.Logf("serving conformance: %d cases, %d passed, %d failed, %d judged by if_unsupported",
		len(dirs), passed, failed, substituted)
	if len(dirs) != wantServingCases || passed != wantServingPassed || failed != 0 {
		t.Errorf("serving conformance: %d cases, %d passed, %d failed; want %d cases, %d passed, 0 failed",
			len(dirs), passed, failed, wantServingCases, wantServingPassed)
	}
}

// TestConformanceProposedTrust runs the proposed trust cases and asserts their number. A case is a directory in
// the layout of upstream's serving fixtures; its expected.json may use the extension members of servingExpected,
// which conformance/proposed/vectors/trust/README.md describes. Every case states its tier, its reasons and its
// warnings in full, and says in its _note which finding it pins and that its expected values were decided by
// hand.
func TestConformanceProposedTrust(t *testing.T) {
	dirs := servingCaseDirs(t, proposedTrustDir)
	passed, open := 0, 0
	for _, dir := range dirs {
		name := filepath.Base(dir)
		r := runServingCase(dir, true)
		if r.expected.SignatureTier == nil || r.expected.Reasons == nil || r.expected.Warnings == nil {
			r.failures = append(r.failures, "a proposed case states signature_tier, reasons and warnings")
		}
		if !strings.HasPrefix(r.note, "Finding ") {
			r.failures = append(r.failures, "the _note does not start with the finding the case pins")
		}
		if !strings.Contains(r.note, "decided by hand") {
			r.failures = append(r.failures, "the _note does not say that the expected values were decided by hand")
		}
		if len(r.failures) > 0 {
			t.Errorf("FAIL %s\n        - %s", name, strings.Join(r.failures, "\n        - "))
			continue
		}
		passed++
		state := "PASS"
		if r.expected.open {
			open++
			state = "OPEN"
		}
		t.Logf("%s %s%s", state, name, r.detail)
	}
	t.Logf("proposed trust cases: %d cases, %d passed, %d of them open", len(dirs), passed, open)
	if len(dirs) != wantProposedTrustCases || passed != wantProposedTrustCases || open != wantProposedTrustOpen {
		t.Errorf("proposed trust cases: %d cases, %d passed, %d open; want %d of %d, %d open",
			len(dirs), passed, open, wantProposedTrustCases, wantProposedTrustCases, wantProposedTrustOpen)
	}
}

// servingCaseDirs returns the directories under dir that hold an expected.json, sorted.
func servingCaseDirs(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "expected.json")); err == nil {
			dirs = append(dirs, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(dirs)
	return dirs
}

// readServingExpected reads an expected.json strictly: members that start with "_" are notes, and every other
// member must be known. An upstream case may use upstream's members only. The member _open is read with the notes.
func readServingExpected(path string, proposed bool) (servingExpected, string, error) {
	var exp servingExpected
	raw, err := os.ReadFile(path)
	if err != nil {
		return exp, "", err
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil {
		return exp, "", err
	}
	var note string
	for name, value := range members {
		if strings.HasPrefix(name, "_") {
			switch name {
			case "_note":
				_ = json.Unmarshal(value, &note)
			case "_open":
				if err := json.Unmarshal(value, &exp.open); err != nil {
					return exp, note, fmt.Errorf("_open: %w", err)
				}
			}
			delete(members, name)
			continue
		}
		if !proposed && !upstreamServingFields[name] {
			return exp, note, fmt.Errorf("expected.json has the member %q, which this runner does not know", name)
		}
	}
	if block, ok := members["if_unsupported"]; ok {
		// The block has the schema of the main one and may carry its own note.
		var inner map[string]json.RawMessage
		if err := json.Unmarshal(block, &inner); err != nil {
			return exp, note, err
		}
		for name := range inner {
			if strings.HasPrefix(name, "_") {
				delete(inner, name)
			}
		}
		members["if_unsupported"], _ = json.Marshal(inner)
	}
	clean, err := json.Marshal(members)
	if err != nil {
		return exp, note, err
	}
	dec := json.NewDecoder(bytes.NewReader(clean))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&exp); err != nil {
		return exp, note, err
	}
	if exp.ServerStartup != "ok" && exp.ServerStartup != "refused" {
		return exp, note, fmt.Errorf("server_startup is %q", exp.ServerStartup)
	}
	return exp, note, nil
}

// servingCapability reports whether this implementation has a capability a case requires.
func servingCapability(capability string) bool {
	kind, name, _ := strings.Cut(capability, ":")
	switch kind {
	case "signature":
		// Never a list of names: the self-test of the algorithm decides (RFC-0033 §4.5).
		return signature.Implemented(name)
	case "pin":
		return name == "quantum-safe-scope"
	}
	return false
}

// statusTier is how upstream's renderer runner reads signature_tier from the signature status.
var statusTier = map[trust.SignatureStatus]string{
	trust.StatusValid: "trusted", trust.StatusUnknownKey: "known", trust.StatusAbsent: "unsigned",
}

// runServingCase runs one case directory and returns the differences from its expected.json.
func runServingCase(dir string, proposed bool) (r servingResult) {
	fail := func(format string, args ...any) { r.failures = append(r.failures, fmt.Sprintf(format, args...)) }

	exp, note, err := readServingExpected(filepath.Join(dir, "expected.json"), proposed)
	r.note, r.expected = note, exp
	if err != nil {
		fail("expected.json: %v", err)
		return r
	}
	main := true
	for _, capability := range exp.Requires {
		if servingCapability(capability) {
			continue
		}
		family := exp.IfUnsupportedRunnerFamily
		if exp.IfUnsupported == nil || (family != "" && family != servingRunnerFamily) {
			continue
		}
		main, r.substituted = false, true
		exp.ServerStartup, exp.SignatureTier = exp.IfUnsupported.ServerStartup, exp.IfUnsupported.SignatureTier
		break
	}

	caseRoot, err := os.OpenRoot(dir)
	if err != nil {
		fail("%v", err)
		return r
	}
	defer caseRoot.Close()
	contentRoot, manifestName := caseRoot, servingManifest
	if exp.Source != nil {
		contentRoot, err = os.OpenRoot(filepath.Join(repositoryRoot, filepath.FromSlash(exp.Source.Dir)))
		if err != nil {
			fail("source: %v", err)
			return r
		}
		defer contentRoot.Close()
		manifestName = exp.Source.Manifest
	}

	manifestBytes, err := contentRoot.ReadFile(manifestName)
	if err != nil {
		fail("manifest: %v", err)
		return r
	}
	model, parseDiags := manifest.Parse(manifestBytes, document.Limits{})
	readable := model != nil && !diag.HasErrors(parseDiags)

	allowlist, allowlistDiags := trust.ReadAllowlist(caseRoot, trust.AllowlistFileName)
	if !proposed && !allowlist.Valid() {
		fail("the allowlist of an upstream case is refused: %s", allowlist.InvalidCode())
	}

	in := trust.Input{
		Manifest:      manifestBytes,
		Envelope:      trust.ReadEnvelope(contentRoot, manifestName),
		Allowlist:     allowlist,
		Model:         model,
		RetrievedFrom: exp.RetrievedFrom,
	}
	if exp.Origin != nil {
		in.Origin = trust.Origin{Value: *exp.Origin, Evidence: trust.EvidenceAsserted, Corroborated: exp.Corroborated}
		if exp.OriginEvidence != "" {
			in.Origin.Evidence = trust.Evidence(exp.OriginEvidence)
		}
	}
	serve := trust.ServeOptions{}
	if o := exp.Options; o != nil {
		in.Options = trust.Options{AllowDerivedOrigin: o.AllowDerivedOrigin, RefuseUnknownOrigin: o.RefuseUnknownOrigin,
			RequireDeclaredSignature: o.RequireDeclaredSignature, CapExpired: o.CapExpired}
		for _, id := range o.RevokedKeyIDs {
			in.Options.RevokedKeys = append(in.Options.RevokedKeys, trust.RevokedKey{KeyID: id})
		}
		if o.Now != "" {
			if err := in.Now.UnmarshalText([]byte(o.Now)); err != nil {
				fail("options.now: %v", err)
			}
		}
		serve.RequireUnitHashes = o.RequireUnitHashes
	}
	d := trust.Decide(in)

	startup := "ok"
	if !readable || !d.ServingAllowed() {
		startup = "refused"
	}
	r.detail = fmt.Sprintf(" (startup %s, tier %s", startup, d.Tier)
	if len(d.Reasons) > 0 {
		r.detail += fmt.Sprintf(", reasons %v", d.Reasons)
	}
	r.detail += ")"
	if startup != exp.ServerStartup {
		fail("server_startup: expected %s, got %s (tier %s, reasons %v, manifest readable: %v)",
			exp.ServerStartup, startup, d.Tier, d.Reasons, readable)
	}
	if d.ServingAllowed() != (d.Tier != trust.TierFailed) {
		fail("ServingAllowed is %v for tier %s", d.ServingAllowed(), d.Tier)
	}
	if exp.SignatureTier != nil {
		if string(d.Tier) != *exp.SignatureTier {
			fail("signature_tier: expected %s, got %s (reasons %v)", *exp.SignatureTier, d.Tier, d.Reasons)
		}
		// A cap lowers the tier and not the status, so the two readings are compared only where no cap applied.
		capped := d.Tier == trust.TierKnown && d.SignatureStatus == trust.StatusValid
		if byStatus, ok := statusTier[d.SignatureStatus]; !capped && *exp.SignatureTier != "failed" &&
			(!ok || byStatus != *exp.SignatureTier) {
			fail("signature_tier: expected %s, and the signature status is %s", *exp.SignatureTier, d.SignatureStatus)
		}
	}
	if main {
		if exp.TrustQuantumSafePinned != nil && d.QuantumSafePinned != *exp.TrustQuantumSafePinned {
			fail("trust_quantum_safe_pinned: expected %v, got %v", *exp.TrustQuantumSafePinned, d.QuantumSafePinned)
		}
		if exp.TrustSignatureAlgorithm != nil {
			if d.Determining == nil || d.Determining.Algorithm != *exp.TrustSignatureAlgorithm {
				fail("trust_signature_algorithm: expected %s, got %+v", *exp.TrustSignatureAlgorithm, d.Determining)
			}
		}
	}

	// The extension of the proposed cases.
	if exp.Reasons != nil && !equalStrings(reasonStrings(d.Reasons), *exp.Reasons) {
		fail("reasons: expected %v, got %v", *exp.Reasons, d.Reasons)
	}
	if exp.Warnings != nil {
		var got []string
		for _, w := range d.Warnings {
			got = append(got, w.Code)
		}
		if !equalStringSets(got, *exp.Warnings) {
			fail("warnings: expected %v, got %v", *exp.Warnings, got)
		}
	}
	if exp.AllowlistCodes != nil {
		var got []string
		for _, ad := range allowlistDiags {
			if ad.Severity != diag.SeverityInfo {
				got = append(got, string(ad.Code))
			}
		}
		if !equalStringSets(got, *exp.AllowlistCodes) {
			fail("allowlist_codes: expected %v, got %v", *exp.AllowlistCodes, got)
		}
	}
	if exp.SignatureStatus != nil && string(d.SignatureStatus) != *exp.SignatureStatus {
		fail("signature_status: expected %s, got %s", *exp.SignatureStatus, d.SignatureStatus)
	}
	if exp.TrustPinned != nil && d.Pinned != *exp.TrustPinned {
		fail("trust_pinned: expected %v, got %v", *exp.TrustPinned, d.Pinned)
	}
	if exp.PinnedBy != nil && d.QuantumSafePinnedBy != *exp.PinnedBy {
		fail("trust_quantum_safe_pinned_by: expected %q, got %q", *exp.PinnedBy, d.QuantumSafePinnedBy)
	}
	if exp.DeterminingKeyID != nil {
		if d.Determining == nil || d.Determining.KeyID != *exp.DeterminingKeyID {
			fail("trust_signature_key_id: expected %s, got %+v", *exp.DeterminingKeyID, d.Determining)
		}
	}
	if exp.UnsupportedKeyIDs != nil {
		var got []string
		for _, c := range d.Unsupported() {
			got = append(got, c.KeyID)
			if c.Standing || c.Determining {
				fail("the unchecked candidate %q has standing or determines the tier", c.KeyID)
			}
		}
		if !equalStringSets(got, *exp.UnsupportedKeyIDs) {
			fail("unsupported_key_ids: expected %v, got %v", *exp.UnsupportedKeyIDs, got)
		}
	}

	if model == nil {
		return r
	}
	ctx := context.Background()
	// The units as written, later duplicates of an id included: under a failed tier even those are refused.
	// The reads below go through UnitByID, the consumer's view.
	units := model.Units.Value()
	if startup == "refused" {
		// Nothing is read after a refused startup, so reads is not compared (upstream's README). What this
		// implementation adds: under a failed tier every read is refused.
		if d.Tier == trust.TierFailed {
			for i := range units {
				if u := d.ForUnit(ctx, contentRoot, &units[i], serve); u.Outcome != trust.Refused || u.Code != trust.CodeManifestFailed {
					fail("reads[%s] under a failed tier: got %s with code %q", u.UnitID, u.Outcome, u.Code)
				}
				if data, u := d.Load(ctx, contentRoot, &units[i], serve); data != nil || u.Outcome != trust.Refused {
					fail("load[%s] under a failed tier: got %s and %d bytes", u.UnitID, u.Outcome, len(data))
				}
			}
		}
		return r
	}
	if exp.ServerStartup != "ok" {
		return r
	}
	for _, id := range sortedIDs(exp.Reads) {
		want := exp.Reads[id]
		unit := model.UnitByID(id)
		if unit == nil {
			fail("reads[%s]: no such unit in the manifest", id)
			continue
		}
		got := d.ForUnit(ctx, contentRoot, unit, serve)
		if string(got.Outcome) != want {
			fail("reads[%s]: expected %s, got %s (code %q)", id, want, got.Outcome, got.Code)
		}
		if code, ok := exp.ReadCodes[id]; ok && got.Code != code {
			fail("read_codes[%s]: expected %q, got %q", id, code, got.Code)
		}
		if eligible, ok := exp.StandingContext[id]; ok && got.StandingContext != eligible {
			fail("standing_context[%s]: expected %v, got %v", id, eligible, got.StandingContext)
		}
		// The same read through Load, which returns the bytes it checked. A directory unit has no single
		// content, so Load is compared only for a unit whose path is a file.
		if info, err := contentRoot.Stat(unit.Path.Or("")); err == nil && info.IsDir() {
			continue
		}
		data, loaded := d.Load(ctx, contentRoot, unit, serve)
		if string(loaded.Outcome) != want {
			fail("load[%s]: expected %s, got %s (code %q)", id, want, loaded.Outcome, loaded.Code)
		}
		if (loaded.Outcome == trust.Served) != (data != nil) {
			fail("load[%s]: outcome %s with %d bytes", id, loaded.Outcome, len(data))
		}
		if loaded.Outcome == trust.Refused && got.Outcome == trust.Refused && loaded.Code != got.Code {
			fail("load[%s]: refused with %q, and ForUnit with %q", id, loaded.Code, got.Code)
		}
	}
	for id := range exp.ReadCodes {
		if _, ok := exp.Reads[id]; !ok {
			fail("read_codes[%s] has no entry in reads", id)
		}
	}
	return r
}

func reasonStrings(reasons []trust.Reason) []string {
	out := make([]string, len(reasons))
	for i, r := range reasons {
		out[i] = string(r)
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalStringSets(a, b []string) bool {
	a, b = append([]string(nil), a...), append([]string(nil), b...)
	sort.Strings(a)
	sort.Strings(b)
	return equalStrings(a, b)
}

func sortedIDs(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
