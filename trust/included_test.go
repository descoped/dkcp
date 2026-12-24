package trust

import (
	"context"
	"slices"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
)

// bothIncluded decides a unit with ForIncluded and with LoadIncluded and checks that they agree.
func bothIncluded(t *testing.T, d Decision, root func() (string, UnitDecision), forUnit UnitDecision) (string, UnitDecision) {
	t.Helper()
	data, loaded := root()
	if loaded.Outcome != forUnit.Outcome || loaded.Code != forUnit.Code || loaded.StandingContext != forUnit.StandingContext ||
		loaded.ContentVerified != forUnit.ContentVerified {
		t.Errorf("tier %s: ForIncluded gives %+v, LoadIncluded gives %+v", d.Tier, forUnit, loaded)
	}
	if loaded.Outcome != Served && data != "" {
		t.Errorf("a refused unit with content %q", data)
	}
	return data, loaded
}

// TestIncludedUnitRules: what a unit of an included manifest may do, for every tier of the composing manifest and
// for an include that is verified and one that is not (SPEC.md:1269-1282, RFC-0022 §2.2, §16.3).
func TestIncludedUnitRules(t *testing.T) {
	grant := string(diag.UnitIncludeGrant)
	unverified := string(diag.UnitIncludeUnverified)
	root, _ := contentDir(t)
	const everything = "load_eligible: true\naction_scope:\n  tools: [Read]\n"
	for _, tc := range []struct {
		name, lines string
		// The refusal codes at trusted, known and unsigned, for a verified include and for another one.
		verified, other [3]string
		reasons         []string // of a verified include; another one has unverified after them
	}{
		{"knowledge", "kind: knowledge", [3]string{}, [3]string{unverified, "", ""}, nil},
		{"schema", "kind: schema", [3]string{}, [3]string{unverified, "", ""}, nil},
		{"policy", "kind: policy", [3]string{}, [3]string{unverified, "", ""}, nil},
		{"skill with a grant", "kind: skill\n" + everything, [3]string{grant, grant, grant}, [3]string{grant, grant, grant}, []string{grant}},
		{"skill", "kind: skill", [3]string{grant, grant, grant}, [3]string{grant, grant, grant}, []string{grant}},
		{"playbook with a grant", "kind: playbook\n" + everything, [3]string{grant, grant, grant}, [3]string{grant, grant, grant}, []string{grant}},
		{"service", "kind: service", [3]string{CodeKindNeverServed, CodeKindNeverServed, CodeKindNeverServed},
			[3]string{CodeKindNeverServed, CodeKindNeverServed, CodeKindNeverServed}, []string{CodeKindNeverServed}},
		{"executable with a grant", "kind: executable\n" + everything, [3]string{CodeKindNeverServed, CodeKindNeverServed, CodeKindNeverServed},
			[3]string{CodeKindNeverServed, CodeKindNeverServed, CodeKindNeverServed}, []string{CodeKindNeverServed}},
		{"unknown kind", "kind: widget", [3]string{CodeKindUnknown, CodeKindUnknown, CodeKindUnknown},
			[3]string{CodeKindUnknown, CodeKindUnknown, CodeKindUnknown}, []string{CodeKindUnknown}},
		{"kind that is no text", "kind: [knowledge]", [3]string{CodeKindUnknown, CodeKindUnknown, CodeKindUnknown},
			[3]string{CodeKindUnknown, CodeKindUnknown, CodeKindUnknown}, []string{CodeKindUnknown}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := unitOf(t, "path: x\n"+tc.lines)
			if got := IncludeReasons(u, true); !slices.Equal(got, tc.reasons) {
				t.Errorf("reasons %v, want %v", got, tc.reasons)
			}
			if got, want := IncludeReasons(u, false), append(slices.Clone(tc.reasons), unverified); !slices.Equal(got, want) {
				t.Errorf("reasons without a verified include %v, want %v", got, want)
			}
			for i, d := range []Decision{trusted, known, unsigned} {
				for verified, want := range map[bool]string{true: tc.verified[i], false: tc.other[i]} {
					if code, detail := d.IncludedRefusal(u, verified); code != want || (code == "") != (detail == "") {
						t.Errorf("tier %s, verified %t: refusal %q (%s), want %q", d.Tier, verified, code, detail, want)
					}
					from := Included{Verified: verified, Path: "doc.md"}
					data, got := bothIncluded(t, d, func() (string, UnitDecision) {
						b, l := d.LoadIncluded(context.Background(), root, u, from, ServeOptions{})
						return string(b), l
					}, d.ForIncluded(context.Background(), root, u, from, ServeOptions{}))
					if got.Code != want {
						t.Errorf("tier %s, verified %t: %+v, want %q", d.Tier, verified, got, want)
					}
					if want == "" && data != "# Document\n" {
						t.Errorf("tier %s, verified %t: content %q", d.Tier, verified, data)
					}
					if standing := want == "" && d.Tier == TierTrusted; got.StandingContext != standing {
						t.Errorf("tier %s, verified %t: standing context %t, want %t", d.Tier, verified, got.StandingContext, standing)
					}
				}
			}
		})
	}
	if got := IncludeReasons(nil, true); !slices.Equal(got, []string{CodeUnitMissing}) {
		t.Errorf("no unit: %v", got)
	}
}

// TestIncludedTier: the tier of the composing manifest reaches an included one only through a verified hash.
func TestIncludedTier(t *testing.T) {
	for _, tc := range []struct {
		d               Decision
		verified, other Tier
	}{
		{trusted, TierTrusted, TierUnsigned}, {known, TierKnown, TierUnsigned}, {unsigned, TierUnsigned, TierUnsigned},
		{failed, TierFailed, TierFailed}, {Decision{}, "", ""},
	} {
		if got := tc.d.IncludedTier(true); got != tc.verified {
			t.Errorf("%q, verified: %q", tc.d.Tier, got)
		}
		if got := tc.d.IncludedTier(false); got != tc.other {
			t.Errorf("%q, not verified: %q", tc.d.Tier, got)
		}
	}
}

// TestIncludedUnitIsReadFromItsOwnManifest: the path is the one of Included, never the composed one, and the hash,
// the path rules and the failed tier hold as for a unit of the manifest itself.
func TestIncludedUnitIsReadFromItsOwnManifest(t *testing.T) {
	root, _ := contentDir(t)
	hash := func(content string) string {
		return "\ncontent_hash:\n  algorithm: sha256\n  value: \"" + sha(content) + "\""
	}
	for _, tc := range []struct {
		name  string
		d     Decision
		lines string
		path  string
		want  string
	}{
		{"the composed path is not used", trusted, "path: docs/a.md", "doc.md", ""},
		{"the hash holds", trusted, "path: docs/a.md" + hash("# Document\n"), "doc.md", ""},
		{"the hash does not hold", trusted, "path: docs/a.md" + hash("a\n"), "doc.md", integrity.CodeMismatch},
		{"the hash does not hold, unsigned", unsigned, "path: docs/a.md" + hash("a\n"), "doc.md", integrity.CodeMismatch},
		{"no path", trusted, "path: docs/a.md", "", CodeUnitPathMissing},
		{"a path that leaves the directory", trusted, "path: docs/a.md", "../doc.md", string(diag.PathEscapesRoot)},
		{"a link that leaves the directory", trusted, "path: docs/a.md", "link.md", integrity.CodeEscapesRoot},
		{"no file", trusted, "path: docs/a.md", "none.md", integrity.CodeNotFound},
		{"the failed tier", failed, "path: docs/a.md", "doc.md", CodeManifestFailed},
		{"no decision", Decision{}, "path: docs/a.md", "doc.md", CodeManifestFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, from := unitOf(t, tc.lines), Included{Verified: true, Path: tc.path}
			data, got := bothIncluded(t, tc.d, func() (string, UnitDecision) {
				b, l := tc.d.LoadIncluded(context.Background(), root, u, from, ServeOptions{})
				return string(b), l
			}, tc.d.ForIncluded(context.Background(), root, u, from, ServeOptions{}))
			if got.Code != tc.want || (tc.want == "" && data != "# Document\n") {
				t.Errorf("%+v with %q, want %q", got, data, tc.want)
			}
		})
	}
	if got := trusted.ForIncluded(context.Background(), nil, unitOf(t, "path: x"), Included{Verified: true, Path: "doc.md"}, ServeOptions{}); got.Code != CodeRootMissing {
		t.Errorf("no directory: %+v", got)
	}
	required := trusted.ForIncluded(context.Background(), root, unitOf(t, "path: x"), Included{Verified: true, Path: "doc.md"}, ServeOptions{RequireUnitHashes: true})
	if required.Outcome != Served || required.StandingContext {
		t.Errorf("without a required hash the content is served and has no standing: %+v", required)
	}
}
