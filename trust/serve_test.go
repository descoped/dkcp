package trust

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/manifest"
)

const head = "kcp_version: \"0.6\"\nproject: serve-test\nversion: 1.0.0\nunits:\n"

// unitOf parses a manifest with one unit, written as the lines after "- id: u", and returns the unit.
func unitOf(t *testing.T, lines string) *manifest.Unit {
	t.Helper()
	text := head + "  - id: u\n    intent: \"A unit.\"\n"
	for _, line := range strings.Split(strings.TrimRight(lines, "\n"), "\n") {
		text += "    " + line + "\n"
	}
	m, _ := parseLenient(t, text)
	u := m.UnitByID("u")
	if u == nil {
		t.Fatalf("no unit in:\n%s", text)
	}
	return u
}

// contentDir is a manifest directory with a document, a directory unit, a link that leaves the directory and a
// file outside it.
func contentDir(t *testing.T) (root *os.Root, dir string) {
	t.Helper()
	dir = t.TempDir()
	write := func(name, content string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("doc.md", "# Document\n")
	write("docs/a.md", "a\n")
	write("docs/b.md", "b\n")
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link.md")); err != nil {
		t.Fatal(err)
	}
	return openRoot(t, dir), dir
}

func sha(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

var (
	trusted  = Decision{Tier: TierTrusted}
	known    = Decision{Tier: TierKnown}
	unsigned = Decision{Tier: TierUnsigned}
	failed   = Decision{Tier: TierFailed}
)

// both decides a unit with ForUnit and with Load and checks that they agree.
func both(t *testing.T, d Decision, root *os.Root, u *manifest.Unit, opts ServeOptions) UnitDecision {
	t.Helper()
	ctx := context.Background()
	got := of(d, u).ForUnit(ctx, root, u, opts)
	data, loaded := of(d, u).Load(ctx, root, u, opts)
	if loaded.Outcome != got.Outcome || loaded.Code != got.Code || loaded.ContentVerified != got.ContentVerified ||
		loaded.StandingContext != got.StandingContext {
		t.Errorf("ForUnit gives %s %q %s, Load gives %s %q %s", got.Outcome, got.Code, got.ContentVerified,
			loaded.Outcome, loaded.Code, loaded.ContentVerified)
	}
	if (data != nil) != (loaded.Outcome == Served) {
		t.Errorf("Load returns %d bytes with outcome %s", len(data), loaded.Outcome)
	}
	if (got.Outcome == Served) != (got.Code == "") {
		t.Errorf("outcome %s with code %q", got.Outcome, got.Code)
	}
	return got
}

// TestForUnitFailedTierServesNothing: nothing is served from a manifest whose tier is failed, and nothing under
// a Decision that Decide did not make (SPEC.md §16.2: MUST NOT render or serve).
func TestForUnitFailedTierServesNothing(t *testing.T) {
	root, _ := contentDir(t)
	u := unitOf(t, "path: doc.md")
	for _, d := range []Decision{failed, {}, {Tier: "Trusted"}} {
		got := both(t, d, root, u, ServeOptions{})
		if got.Outcome != Refused || got.Code != CodeManifestFailed || got.StandingContext {
			t.Errorf("tier %q: %+v", d.Tier, got)
		}
	}
}

// TestForUnitKindGate: knowledge, schema and policy are served. A service and an executable never are. An
// unknown kind fails closed. A skill or a playbook is served only with the eligibility grant, in a trusted
// manifest, and a skill also needs its action_scope (SPEC.md §16.3, §4.3c, C4).
func TestForUnitKindGate(t *testing.T) {
	root, _ := contentDir(t)
	grant := "load_eligible: true\n"
	scope := "action_scope:\n  tools: [Read]\n"
	cases := []struct {
		name  string
		lines string
		tier  Decision
		want  string // the refusal code, or "" for served
	}{
		{"no kind is knowledge", "path: doc.md", unsigned, ""},
		{"knowledge", "path: doc.md\nkind: knowledge", unsigned, ""},
		{"schema", "path: doc.md\nkind: schema", known, ""},
		{"policy", "path: doc.md\nkind: policy", trusted, ""},
		{"service", "path: doc.md\nkind: service", trusted, CodeKindNeverServed},
		{"executable", "path: doc.md\nkind: executable", trusted, CodeKindNeverServed},
		{"executable with a grant", "path: doc.md\nkind: executable\n" + grant + scope, trusted, CodeKindNeverServed},
		{"unknown kind", "path: doc.md\nkind: widget", trusted, CodeKindUnknown},
		{"kind in another case", "path: doc.md\nkind: Knowledge", trusted, CodeKindUnknown},
		{"kind is a list", "path: doc.md\nkind: [knowledge]", trusted, CodeKindUnknown},
		{"kind is empty text", "path: doc.md\nkind: \"\"", trusted, CodeKindUnknown},
		{"skill", "path: doc.md\nkind: skill", trusted, CodeKindRequiresGrant},
		{"skill, unsigned", "path: doc.md\nkind: skill", unsigned, CodeKindRequiresGrant},
		{"skill with load_eligible false", "path: doc.md\nkind: skill\nload_eligible: false\n" + scope, trusted, CodeKindRequiresGrant},
		{"skill with load_eligible as text", "path: doc.md\nkind: skill\nload_eligible: \"true\"\n" + scope, trusted, CodeKindRequiresGrant},
		{"skill with a grant and no action_scope", "path: doc.md\nkind: skill\n" + grant, trusted, CodeGrantWithoutActionScope},
		{"skill with a grant and an unreadable action_scope", "path: doc.md\nkind: skill\n" + grant + "action_scope: all", trusted, CodeGrantWithoutActionScope},
		{"skill with a grant, known", "path: doc.md\nkind: skill\n" + grant + scope, known, CodeGrantRequiresTrusted},
		{"skill with a grant, unsigned", "path: doc.md\nkind: skill\n" + grant + scope, unsigned, CodeGrantRequiresTrusted},
		{"skill with a grant, trusted", "path: doc.md\nkind: skill\n" + grant + scope, trusted, ""},
		{"playbook", "path: doc.md\nkind: playbook", trusted, CodeKindRequiresGrant},
		{"playbook with a grant, trusted", "path: doc.md\nkind: playbook\n" + grant, trusted, ""},
		{"playbook with a grant, known", "path: doc.md\nkind: playbook\n" + grant, known, CodeGrantRequiresTrusted},
		{"knowledge with a grant", "path: doc.md\nkind: knowledge\n" + grant, unsigned, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := both(t, tc.tier, root, unitOf(t, tc.lines), ServeOptions{})
			if got.Code != tc.want {
				t.Errorf("outcome %s with code %q, want code %q", got.Outcome, got.Code, tc.want)
			}
		})
	}
}

// TestForUnitContentHash: a unit that declares a content hash is served only when the content has it. A
// mismatch, a declaration that cannot be read and content that cannot be hashed are refused, each with the code
// of the integrity package (SPEC.md §4.21.2, C11).
func TestForUnitContentHash(t *testing.T) {
	root, _ := contentDir(t)
	good := sha("# Document\n")
	hash := func(algorithm, value string) string {
		return "content_hash:\n  algorithm: " + algorithm + "\n  value: \"" + value + "\""
	}
	cases := []struct {
		name     string
		lines    string
		want     string
		verified ContentVerified
	}{
		{"match", "path: doc.md\n" + hash("sha256", good), "", ContentVerifiedTrue},
		{"match in upper case", "path: doc.md\n" + hash("sha256", strings.ToUpper(good)), "", ContentVerifiedTrue},
		{"mismatch", "path: doc.md\n" + hash("sha256", sha("something else")), integrity.CodeMismatch, ContentVerifiedMismatch},
		{"value too short", "path: doc.md\n" + hash("sha256", good[:40]), integrity.CodeValueMalformed, ContentVerifiedMismatch},
		{"value not hex", "path: doc.md\n" + hash("sha256", strings.Repeat("z", 64)), integrity.CodeValueMalformed, ContentVerifiedMismatch},
		{"algorithm not supported", "path: doc.md\n" + hash("md5", good[:32]), integrity.CodeAlgorithmUnsupported, ContentVerifiedMismatch},
		{"no algorithm", "path: doc.md\ncontent_hash:\n  value: \"" + good + "\"", integrity.CodeAlgorithmUnsupported, ContentVerifiedMismatch},
		{"no value", "path: doc.md\ncontent_hash:\n  algorithm: sha256", integrity.CodeValueMalformed, ContentVerifiedMismatch},
		{"content_hash is text", "path: doc.md\ncontent_hash: \"" + good + "\"", integrity.CodeValueMalformed, ContentVerifiedMismatch},
		{"file is missing", "path: gone.md\n" + hash("sha256", good), integrity.CodeNotFound, ContentVerifiedMismatch},
		{"link leaves the directory", "path: link.md\n" + hash("sha256", sha("secret\n")), integrity.CodeEscapesRoot, ContentVerifiedMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := unitOf(t, tc.lines)
			for _, d := range []Decision{trusted, known, unsigned} {
				got := both(t, d, root, u, ServeOptions{})
				if got.Code != tc.want || got.ContentVerified != tc.verified {
					t.Errorf("tier %s: outcome %s, code %q, content_verified %s; want code %q, %s",
						d.Tier, got.Outcome, got.Code, got.ContentVerified, tc.want, tc.verified)
				}
			}
		})
	}
}

// TestForUnitDirectoryHash: a directory unit with a declared hash is checked as a tree by ForUnit. Load serves
// single files and refuses a directory.
func TestForUnitDirectoryHash(t *testing.T) {
	root, _ := contentDir(t)
	ctx := context.Background()
	digest, err := integrity.Hash(ctx, root, "docs", integrity.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	u := unitOf(t, "path: docs\ncontent_hash:\n  algorithm: sha256\n  value: \""+digest.Value+"\"")
	if got := of(trusted, u).ForUnit(ctx, root, u, ServeOptions{}); got.Outcome != Served || got.ContentVerified != ContentVerifiedTrue {
		t.Errorf("ForUnit: %+v", got)
	}
	bad := unitOf(t, "path: docs\ncontent_hash:\n  algorithm: sha256\n  value: \""+sha("x")+"\"")
	if got := of(trusted, bad).ForUnit(ctx, root, bad, ServeOptions{}); got.Code != integrity.CodeMismatch {
		t.Errorf("ForUnit with another digest: %+v", got)
	}
	for _, unit := range []*manifest.Unit{u, unitOf(t, "path: docs")} {
		data, got := of(trusted, unit).Load(ctx, root, unit, ServeOptions{})
		if data != nil || got.Outcome != Refused || got.Code != integrity.CodeNotRegular || got.ContentVerified == ContentVerifiedTrue {
			t.Errorf("Load of a directory: %d bytes, %+v", len(data), got)
		}
	}
	if got := of(trusted, unitOf(t, "path: docs")).ForUnit(ctx, root, unitOf(t, "path: docs"), ServeOptions{}); got.Outcome != Served {
		t.Errorf("ForUnit of a directory with no hash: %+v", got)
	}
}

// TestForUnitWithoutHash: a unit that declares no content hash is served when its path names something inside
// the manifest directory. Nothing outside the root is read (rule 5).
func TestForUnitWithoutHash(t *testing.T) {
	root, _ := contentDir(t)
	cases := []struct {
		name  string
		lines string
		want  string
	}{
		{"a file", "path: doc.md", ""},
		{"a file in a directory", "path: docs/a.md", ""},
		{"a path that goes down and up", "path: docs/../doc.md", ""},
		{"null content_hash", "path: doc.md\ncontent_hash:", ""},
		{"missing file", "path: gone.md", integrity.CodeNotFound},
		{"a file used as a directory", "path: doc.md/x.md", integrity.CodeNotFound},
		{"link that leaves the directory", "path: link.md", integrity.CodeEscapesRoot},
		{"parent directory", "path: ../secret.md", "path_escapes_root"},
		{"absolute path", "path: /etc/hosts", "path_absolute"},
		{"URL", "path: \"https://acme.example/doc.md\"", "path_has_scheme"},
		{"backslash", "path: \"docs\\\\a.md\"", "path_backslash"},
		{"no path", "kind: knowledge", CodeUnitPathMissing},
		{"path is a list", "path: [doc.md]", CodeUnitPathMissing},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := both(t, unsigned, root, unitOf(t, tc.lines), ServeOptions{})
			if got.Code != tc.want {
				t.Errorf("outcome %s with code %q, want code %q", got.Outcome, got.Code, tc.want)
			}
			if tc.want == "" && got.ContentVerified != ContentVerifiedAbsent {
				t.Errorf("content_verified %s", got.ContentVerified)
			}
		})
	}
}

// TestLoadReturnsTheBytesItChecked: Load returns the content of a served file, and for a declared hash these
// are the bytes the hash was computed over (C12).
func TestLoadReturnsTheBytesItChecked(t *testing.T) {
	root, dir := contentDir(t)
	ctx := context.Background()
	u := unitOf(t, "path: doc.md\ncontent_hash:\n  algorithm: sha256\n  value: \""+sha("# Document\n")+"\"")
	data, got := of(trusted, u).Load(ctx, root, u, ServeOptions{})
	if string(data) != "# Document\n" || got.Outcome != Served || got.ContentVerified != ContentVerifiedTrue ||
		!got.Integrity.Verified() || got.Integrity.Observed.Value != sha("# Document\n") {
		t.Fatalf("%q, %+v", data, got)
	}
	// The file changes after the manifest was written: the next load is refused, with nothing returned.
	if err := os.WriteFile(filepath.Join(dir, "doc.md"), []byte("# Changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	data, got = of(trusted, u).Load(ctx, root, u, ServeOptions{})
	if data != nil || got.Code != integrity.CodeMismatch || got.ContentVerified != ContentVerifiedMismatch ||
		got.Integrity.Observed.Value != sha("# Changed\n") {
		t.Errorf("%q, %+v", data, got)
	}
	data, got = of(unsigned, unitOf(t, "path: doc.md")).Load(ctx, root, unitOf(t, "path: doc.md"), ServeOptions{})
	if string(data) != "# Changed\n" || got.Outcome != Served || got.ContentVerified != ContentVerifiedAbsent {
		t.Errorf("without a hash: %q, %+v", data, got)
	}
}

// TestLoadSizeLimit: Load returns at most MaxContentSize bytes and refuses a larger file whole.
func TestLoadSizeLimit(t *testing.T) {
	root, dir := contentDir(t)
	ctx := context.Background()
	u := unitOf(t, "path: doc.md")
	content := "# Document\n"
	for _, tc := range []struct {
		limit int64
		want  string
	}{{int64(len(content)), ""}, {int64(len(content)) - 1, integrity.CodeTooLarge}, {1, integrity.CodeTooLarge}, {0, ""}, {-5, ""}} {
		data, got := of(unsigned, u).Load(ctx, root, u, ServeOptions{MaxContentSize: tc.limit})
		if got.Code != tc.want || (tc.want == "" && string(data) != content) || (tc.want != "" && data != nil) {
			t.Errorf("limit %d: %q, %+v", tc.limit, data, got)
		}
	}
	big := make([]byte, DefaultMaxContentSize+1)
	if err := os.WriteFile(filepath.Join(dir, "big.md"), big, 0o600); err != nil {
		t.Fatal(err)
	}
	if data, got := of(unsigned, unitOf(t, "path: big.md")).Load(ctx, root, unitOf(t, "path: big.md"), ServeOptions{}); data != nil || got.Code != integrity.CodeTooLarge {
		t.Errorf("a file over the default limit: %d bytes, %+v", len(data), got)
	}
}

// TestStandingContext: served content may enter an agent's standing context only from a trusted manifest, and
// only with a verified content hash where unit hashes are required (SPEC.md §4.21.2, C14). The requirement
// never refuses the read.
func TestStandingContext(t *testing.T) {
	root, _ := contentDir(t)
	plainUnit := unitOf(t, "path: doc.md")
	hashed := unitOf(t, "path: doc.md\ncontent_hash:\n  algorithm: sha256\n  value: \""+sha("# Document\n")+"\"")
	corroborated := Decision{Tier: TierTrusted, RequireUnitHashes: true}
	cases := []struct {
		name string
		d    Decision
		u    *manifest.Unit
		opts ServeOptions
		want bool
	}{
		{"trusted, no hash", trusted, plainUnit, ServeOptions{}, true},
		{"trusted, verified hash", trusted, hashed, ServeOptions{}, true},
		{"trusted, hashes required, no hash", trusted, plainUnit, ServeOptions{RequireUnitHashes: true}, false},
		{"trusted, hashes required, verified hash", trusted, hashed, ServeOptions{RequireUnitHashes: true}, true},
		{"corroborated origin, no hash", corroborated, plainUnit, ServeOptions{}, false},
		{"corroborated origin, verified hash", corroborated, hashed, ServeOptions{}, true},
		{"known, verified hash", known, hashed, ServeOptions{}, false},
		{"unsigned, no hash", unsigned, plainUnit, ServeOptions{}, false},
	}
	for _, tc := range cases {
		got := both(t, tc.d, root, tc.u, tc.opts)
		if got.Outcome != Served || got.StandingContext != tc.want {
			t.Errorf("%s: outcome %s, standing context %v, want %v", tc.name, got.Outcome, got.StandingContext, tc.want)
		}
	}
}

// TestForUnitMissingArguments: no unit and no root are refusals, not panics.
func TestForUnitMissingArguments(t *testing.T) {
	root, _ := contentDir(t)
	ctx := context.Background()
	u := unitOf(t, "path: doc.md")
	if got := trusted.ForUnit(ctx, root, nil, ServeOptions{}); got.Outcome != Refused || got.Code != CodeUnitMissing {
		t.Errorf("no unit: %+v", got)
	}
	if got := of(trusted, u).ForUnit(ctx, nil, u, ServeOptions{}); got.Outcome != Refused || got.Code != CodeRootMissing {
		t.Errorf("no root: %+v", got)
	}
	if data, got := of(trusted, u).Load(ctx, nil, u, ServeOptions{}); data != nil || got.Code != CodeRootMissing {
		t.Errorf("Load with no root: %+v", got)
	}
	if data, got := trusted.Load(ctx, root, nil, ServeOptions{}); data != nil || got.Code != CodeUnitMissing {
		t.Errorf("Load with no unit: %+v", got)
	}
	//lint:ignore SA1012 a nil context must not panic
	if data, got := of(trusted, u).Load(nil, root, u, ServeOptions{}); string(data) != "# Document\n" || got.Outcome != Served {
		t.Errorf("Load with a nil context: %+v", got)
	}
	// The kind gate comes before the root: a service is refused for its kind with or without a root.
	if got := of(trusted, unitOf(t, "path: doc.md\nkind: service")).ForUnit(ctx, nil, unitOf(t, "path: doc.md\nkind: service"), ServeOptions{}); got.Code != CodeKindNeverServed {
		t.Errorf("a service with no root: %+v", got)
	}
}

// TestForUnitCancelled: a cancelled context refuses the unit.
func TestForUnitCancelled(t *testing.T) {
	root, _ := contentDir(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	hashed := unitOf(t, "path: doc.md\ncontent_hash:\n  algorithm: sha256\n  value: \""+sha("# Document\n")+"\"")
	if got := of(trusted, hashed).ForUnit(ctx, root, hashed, ServeOptions{}); got.Outcome != Refused || got.Code != integrity.CodeCancelled {
		t.Errorf("ForUnit: %+v", got)
	}
	if data, got := of(trusted, hashed).Load(ctx, root, hashed, ServeOptions{}); data != nil || got.Code != integrity.CodeCancelled {
		t.Errorf("Load: %+v", got)
	}
}

// TestForUnitRefusedUnitKeepsItsIdentity: a refusal carries the unit's id and kind, so a caller can still list
// the unit as a pointer.
func TestForUnitRefusedUnitKeepsItsIdentity(t *testing.T) {
	root, _ := contentDir(t)
	got := of(trusted, unitOf(t, "path: doc.md\nkind: service")).ForUnit(context.Background(), root, unitOf(t, "path: doc.md\nkind: service"), ServeOptions{})
	if got.UnitID != "u" || got.Kind != manifest.KindService || got.Detail == "" {
		t.Errorf("%+v", got)
	}
}

// TestUnitThatNamesAManifest: ForUnit and Load refuse a unit whose path leads to the manifest, to its envelope or to
// another manifest of the composition, by whatever name and also with the right content hash (TR22).
func TestUnitThatNamesAManifest(t *testing.T) {
	root, dir := contentDir(t)
	for name, content := range map[string]string{"kcp.yaml": "own\n", "kcp.yaml.sig": "envelope\n", "docs/lib.yaml": "lib\n", "docs/other.yaml": "other\n"} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("kcp.yaml", filepath.Join(dir, "notes.md")); err != nil {
		t.Fatal(err)
	}
	lib, err := root.Stat("docs/lib.yaml")
	if err != nil {
		t.Fatal(err)
	}
	opts := ServeOptions{Hasher: integrity.Hasher{Manifest: "kcp.yaml"}, Manifests: []os.FileInfo{lib}}
	for lines, refused := range map[string]bool{
		"path: kcp.yaml":      true,
		"path: ./kcp.yaml":    true,
		"path: notes.md":      true,
		"path: kcp.yaml.sig":  true,
		"path: docs/lib.yaml": true,
		"path: docs/lib.yaml\ncontent_hash:\n  algorithm: sha256\n  value: \"" + sha("lib\n") + "\"": true,
		"path: docs/other.yaml": false,
		"path: doc.md":          false,
	} {
		u := unitOf(t, lines)
		data, loaded := of(trusted, u).Load(context.Background(), root, u, opts)
		judged := of(trusted, u).ForUnit(context.Background(), root, u, opts)
		if got := loaded.Code == CodeUnitNamesManifest; got != refused || (data == nil) != refused || loaded.Code != judged.Code {
			t.Errorf("%s: Load gives %q and %q, ForUnit gives %q", lines, data, loaded.Code, judged.Code)
		}
	}
}
