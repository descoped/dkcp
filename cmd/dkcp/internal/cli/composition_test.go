package cli

import (
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/cmd/dkcp/internal/composed"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/signature"
)

const proposedCompositions = "../../../../conformance/proposed/composition"

// compositionCase is what a proposed composition case expects, as far as the
// output of the commands shows it.
type compositionCase struct {
	Entry   string
	Error   string
	Valid   *bool
	Units   *[]struct{ ID, From, Path, Integrity string }
	Codes   *[]string
	Options struct {
		Keep bool `json:"keep_failed_includes_as_pointers"`
	}
}

func compositionCases(t *testing.T) map[string]compositionCase {
	t.Helper()
	files, err := filepath.Glob(proposedCompositions + "/*/expected.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("%d cases, %v", len(files), err)
	}
	cases := map[string]compositionCase{}
	for _, file := range files {
		var c compositionCase
		if err := json.Unmarshal([]byte(readFile(t, file)), &c); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if c.Entry == "" {
			c.Entry = "knowledge.yaml"
		}
		cases[filepath.Dir(file)] = c
	}
	return cases
}

// TestQueryCompositionCases runs every proposed composition case through the
// command. A query without a term, with the filters off, gives every unit of
// the composed manifest, so the case's own list of units is what must come
// out: the ids in order, the manifest each unit is from, and its path. A case
// with an error must give no answer, with that code. The case is the only
// source of the expectations, but for the two in invalidAsWritten.
func TestQueryCompositionCases(t *testing.T) {
	// The composing manifest of these cases is an error before it is composed
	// (V13): the command validates it first, and refuses it with that code.
	invalidAsWritten := map[string]diag.Code{
		"exclude-without-id-refused":     diag.ListEntryMalformed,
		"include-without-source-refused": diag.ListEntryMalformed,
		"integrity-unreadable-pin-fails": diag.ContentHashMalformed,
	}
	ran, refused, unstated, compared := 0, 0, 0, 0
	for dir, want := range compositionCases(t) {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			if want.Options.Keep {
				t.Skip("the command has no option to go on past a failed include")
			}
			ran++
			code, out, errOut := run(t, "query", "--json", "--now", fixedNow, "--manifest", filepath.Join(dir, filepath.FromSlash(want.Entry)), "--root", dir,
				"--include-deprecated", "--include-all-temporal", "--limit", "0")
			doc := decodeQuery(t, out)
			invalid := want.Valid != nil && !*want.Valid
			if want.Codes != nil {
				for _, code := range *want.Codes {
					severity, _ := diag.DefaultSeverity(diag.Code(code))
					invalid = invalid || severity == diag.SeverityError
				}
			}
			if want.Error != "" || invalid {
				refused++
				if code != ExitUsage || doc.Error == nil || doc.Results != nil {
					t.Fatalf("exit %d, %s%s", code, out, errOut)
				}
				if code, ok := invalidAsWritten[filepath.Base(dir)]; ok {
					if doc.Error.Code != CodeManifestInvalid || !diag.Has(doc.Diagnostics, code) {
						t.Errorf("code %s, want %s with %s: %s", doc.Error.Code, CodeManifestInvalid, code, out)
					}
					return
				}
				if want.Error != "" && doc.Error.Code != want.Error && !diag.Has(doc.Diagnostics, diag.Code(want.Error)) {
					t.Errorf("code %s, want %s: %s", doc.Error.Code, want.Error, out)
				}
				return
			}
			if doc.Error != nil {
				if doc.Error.Code == CodeManifestInvalid && want.Valid == nil && want.Codes == nil {
					unstated++ // The case is about another value and says nothing about the validity.
					return
				}
				t.Fatalf("exit %d, %s", code, out)
			}
			if want.Units == nil {
				return
			}
			compared++
			base := path.Dir(want.Entry)
			byID := map[string]queryResult{}
			for _, r := range doc.Results {
				byID[r.UnitID] = r
			}
			if len(doc.Results)+len(doc.Excluded) != len(*want.Units) {
				t.Errorf("%d results and %d excluded, want %d units", len(doc.Results), len(doc.Excluded), len(*want.Units))
			}
			for _, u := range *want.Units {
				r, ok := byID[u.ID]
				if !ok {
					// A unit can be outside the filters that cannot be turned off.
					if !slices.ContainsFunc(doc.Excluded, func(x query.Exclusion) bool { return x.UnitID == u.ID }) {
						t.Errorf("%s is missing: %s", u.ID, out)
					}
					continue
				}
				from := want.Entry
				if r.IncludedFrom != "" {
					from = path.Join(base, r.IncludedFrom)
				}
				if from != u.From {
					t.Errorf("%s is from %s, want %s", u.ID, from, u.From)
				}
				if u.Path != "" && r.Path != u.Path {
					t.Errorf("%s: path %s, want %s", u.ID, r.Path, u.Path)
				}
			}
		})
	}
	if ran != 71 || refused != 25 || unstated != 1 || compared != 23 {
		t.Errorf("%d cases ran, %d refused, %d without a statement, %d compared; find out why the numbers changed", ran, refused, unstated, compared)
	}
}

// tree writes files below a new directory and returns it.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		writeFile(t, filepath.Join(dir, filepath.FromSlash(name)), text)
	}
	return dir
}

const composingHead = "kcp_version: \"0.34\"\nproject: %s\nversion: 1.0.0\n"

// manifestOf is a manifest with a composition block, when one is given, and
// the units.
func manifestOf(project, composition string, units ...string) string {
	s := fmt.Sprintf(composingHead, project)
	if composition != "" {
		s += "composition: " + composition + "\n"
	}
	if len(units) == 0 {
		return s + "units: []\n"
	}
	return s + "units:\n  - " + strings.Join(units, "\n  - ") + "\n"
}

func compositionUnit(id, path, more string) string {
	if more != "" {
		more = ", " + more
	}
	return fmt.Sprintf("{id: %s, path: %s, intent: \"What about %s?\", scope: global, audience: [agent]%s}", id, path, id, more)
}

func pinOf(manifest string) string {
	return fmt.Sprintf("integrity: {manifest_hash: {algorithm: sha256, value: \"%s\"}}", sha256Hex(manifest))
}

// brokenCompositions are the ways a composition fails, with the code and
// whether the manifests themselves forbid it.
func brokenCompositions() map[string]struct {
	files  map[string]string
	code   diag.Code
	forbid bool
} {
	own := compositionUnit("own", "own.md", "")
	lib := manifestOf("lib", "", compositionUnit("guide", "guide.md", ""))
	type broken = struct {
		files  map[string]string
		code   diag.Code
		forbid bool
	}
	return map[string]broken{
		"a missing include": {map[string]string{"knowledge.yaml": manifestOf("root", "{includes: [{source: ./lib/knowledge.yaml}]}", own)},
			diag.CompositionSourceNotFound, false},
		"a wrong hash": {map[string]string{"knowledge.yaml": manifestOf("root", "{includes: [{source: ./lib/knowledge.yaml, "+pinOf("other")+"}]}", own),
			"lib/knowledge.yaml": lib}, diag.CompositionIntegrityFailed, true},
		"a cycle": {map[string]string{"knowledge.yaml": manifestOf("root", "{includes: [{source: ./a.yaml}]}", own),
			"a.yaml": manifestOf("a", "{includes: [{source: ./b.yaml}]}"), "b.yaml": manifestOf("b", "{includes: [{source: ./a.yaml}]}")},
			diag.CompositionCycle, true},
		"a source that is no manifest": {map[string]string{"knowledge.yaml": manifestOf("root", "{includes: [{source: ./lib/knowledge.yaml}]}", own),
			"lib/knowledge.yaml": "- a list\n"}, diag.CompositionSourceInvalid, true},
		"a source outside the root": {map[string]string{"knowledge.yaml": manifestOf("root", "{includes: [{source: ../lib/knowledge.yaml}]}", own)},
			diag.PathEscapesRoot, false},
		"a source on another host": {map[string]string{"knowledge.yaml": manifestOf("root", "{includes: [{source: \"https://example.com/knowledge.yaml\"}]}", own)},
			diag.CompositionRemoteUnsupported, false},
		"an included unit with an error": {map[string]string{"knowledge.yaml": manifestOf("root", "{includes: [{source: ./lib/knowledge.yaml}]}", own),
			"lib/knowledge.yaml": manifestOf("lib", "", "{id: guide, intent: \"no path\", scope: global, audience: [agent]}")},
			CodeManifestInvalid, true},
	}
}

// TestCompositionThatFailsGivesNoAnswer: dkcp query gives no answer and dkcp
// mcp does not start, with the code of the composition error. For the server
// the exit code is 1 when the manifests forbid the composition and 2 when it
// could not be resolved, as for dkcp render. For a query it is 2: 1 is the
// answer that no unit fits the question.
func TestCompositionThatFailsGivesNoAnswer(t *testing.T) {
	for name, tc := range brokenCompositions() {
		t.Run(name, func(t *testing.T) {
			setHome(t, t.TempDir())
			manifest := filepath.Join(tree(t, tc.files), "knowledge.yaml")
			for _, args := range [][]string{{"query", "--manifest", manifest, "own"}, {"query", "--json", "--manifest", manifest, "own"}} {
				code, out, errOut := run(t, args...)
				if code != ExitUsage || !strings.Contains(out+errOut, string(tc.code)) || strings.Contains(out, "own.md") {
					t.Errorf("%v: exit %d, want %d with %s\n%s%s", args[:2], code, ExitUsage, tc.code, out, errOut)
				}
			}
			exit := ExitUsage
			if tc.forbid {
				exit = ExitFindings
			}
			code, out, errOut := run(t, "mcp", manifest)
			if code != exit || out != "" || !strings.HasSuffix(errOut, "["+string(tc.code)+"]\n") {
				t.Errorf("mcp: exit %d, want %d with %s\n%s%s", code, exit, tc.code, out, errOut)
			}
			if tc.code == CodeManifestInvalid {
				return // dkcp render warns of an invalid manifest and renders it
			}
			if code, out, errOut = run(t, "render", manifest); code != exit || out != "" || !strings.Contains(errOut, string(tc.code)) {
				t.Errorf("render: exit %d, want %d with %s\n%s%s", code, exit, tc.code, out, errOut)
			}
		})
	}
}

// composedProject is a manifest that includes two manifests, one of which
// includes a third, with an override, an exclude and a unit of each kind of
// limit. Three of the manifests have a README.md.
func composedProject(t *testing.T) string {
	t.Helper()
	inner := manifestOf("inner", "", compositionUnit("deep", "README.md", ""))
	a := manifestOf("a", "{includes: [{source: inner/knowledge.yaml, as: inner, "+pinOf(inner)+"}]}",
		compositionUnit("readme", "README.md", ""),
		compositionUnit("secret", "secret.md", "access: restricted"),
		compositionUnit("people", "people.md", "audience: [human]"),
		compositionUnit("gone", "gone.md", ""))
	a = strings.ReplaceAll(a, "audience: [agent], audience: [human]", "audience: [human]")
	b := manifestOf("b", "", compositionUnit("readme", "README.md", "sensitivity: confidential"), compositionUnit("open", "open.md", "sensitivity: public"))
	root := manifestOf("root", "{includes: [{source: a/knowledge.yaml, as: a, "+pinOf(a)+"}, {source: b/knowledge.yaml, as: b}], "+
		"overrides: [{id: \"b:open\", intent: \"How do we override?\"}], excludes: [{id: \"a:gone\"}]}",
		compositionUnit("readme", "README.md", "sensitivity: public"))
	return tree(t, map[string]string{
		"knowledge.yaml": root, "a/knowledge.yaml": a, "b/knowledge.yaml": b, "a/inner/knowledge.yaml": inner,
		"README.md": "of the root", "a/README.md": "of a", "b/README.md": "of b", "a/inner/README.md": "of inner",
		"a/secret.md": "a secret", "a/people.md": "for people", "a/gone.md": "excluded", "b/open.md": "open",
	})
}

// TestQueryAnswersFromTheComposedManifest: includes, prefixes, overrides,
// excludes and the filters, as the output of the command shows them.
func TestQueryAnswersFromTheComposedManifest(t *testing.T) {
	manifest := filepath.Join(composedProject(t), "knowledge.yaml")
	for _, tc := range []struct {
		args string
		want string
	}{
		{"--limit 0", "a:inner:deep a:readme a:secret a:people b:readme b:open readme"},
		{"--limit 0 --audience agent", "a:inner:deep a:readme a:secret b:readme b:open readme"},
		{"--limit 0 --sensitivity-max public", "b:open readme"},
		{"--limit 0 --sensitivity-max confidential", "b:readme b:open readme"},
		{"override", "b:open"},
		{"gone", ""},
	} {
		_, out, errOut := run(t, append([]string{"query", "--json", "--manifest", manifest}, strings.Fields(tc.args)...)...)
		doc := decodeQuery(t, out)
		ids := strings.Fields(resultIDs(responseOf(doc)))
		want := strings.Fields(tc.want)
		slices.Sort(ids)
		slices.Sort(want)
		if !slices.Equal(ids, want) {
			t.Errorf("%s: %v, want %v\n%s", tc.args, ids, want, errOut)
		}
		for _, r := range doc.Results {
			from := map[string]string{"a:inner:deep": "a/inner/knowledge.yaml", "readme": ""}
			want, ok := from[r.UnitID]
			if !ok {
				want = r.UnitID[:1] + "/knowledge.yaml"
			}
			if r.IncludedFrom != want {
				t.Errorf("%s is included from %q, want %q", r.UnitID, r.IncludedFrom, want)
			}
		}
	}
}

// TestCompositionRootFlag: an include beside the directory of the manifest
// needs --root, in every command, and a root that does not hold the manifest
// is refused.
func TestCompositionRootFlag(t *testing.T) {
	setHome(t, t.TempDir())
	dir := tree(t, map[string]string{
		"app/knowledge.yaml": manifestOf("app", "{includes: [{source: ../lib/knowledge.yaml, as: lib}]}", compositionUnit("own", "own.md", "")),
		"lib/knowledge.yaml": manifestOf("lib", "", compositionUnit("guide", "guide.md", "")),
		"app/own.md":         "own", "lib/guide.md": "the guide of lib",
	})
	manifest := filepath.Join(dir, "app", "knowledge.yaml")
	if code, _, errOut := run(t, "query", "--manifest", manifest, "guide"); code != ExitUsage || !strings.Contains(errOut, string(diag.PathEscapesRoot)) {
		t.Errorf("without --root: exit %d, %s", code, errOut)
	}
	code, out, errOut := run(t, "query", "--json", "--manifest", manifest, "--root", dir, "guide")
	doc := decodeQuery(t, out)
	if code != ExitOK || len(doc.Results) != 1 || doc.Results[0].IncludedFrom != "../lib/knowledge.yaml" || doc.Results[0].Path != "../lib/guide.md" {
		t.Errorf("exit %d, %s%s", code, out, errOut)
	}
	code, out, errOut = runSessionWith(t, session+readUnits("lib:guide"), 4, "mcp", "--root", dir, manifest)
	if code != ExitOK || !strings.Contains(out, "the guide of lib") || !strings.Contains(out, `"included_from":"../lib/knowledge.yaml"`) {
		t.Errorf("mcp: exit %d, %s%s", code, out, errOut)
	}
	for _, args := range [][]string{{"query", "--manifest", manifest, "--root", filepath.Join(dir, "lib"), "guide"}, {"mcp", "--root", filepath.Join(dir, "lib"), manifest}} {
		if code, _, errOut := run(t, args...); code != ExitUsage || !strings.Contains(errOut, composed.CodeManifestOutsideRoot) {
			t.Errorf("%s: exit %d, %s", args[0], code, errOut)
		}
	}
	plain := filepath.Join(dir, "lib", "knowledge.yaml")
	if code, _, errOut := run(t, "query", "--manifest", plain, "--root", filepath.Join(dir, "app"), "guide"); code != ExitUsage || !strings.Contains(errOut, composed.CodeManifestOutsideRoot) {
		t.Errorf("a manifest without a composition: exit %d, %s", code, errOut)
	}
}

// readUnits are the lines of a session that ask for units, with the ids 4, 5
// and so on.
func readUnits(ids ...string) string {
	var b strings.Builder
	for i, id := range ids {
		fmt.Fprintf(&b, `{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"get_unit","arguments":{"unit_id":%q}}}`+"\n", i+4, id)
	}
	return b.String()
}

// TestMCPServesAComposedManifest: the built command answers from the composed
// manifest over standard input and output.
func TestMCPServesAComposedManifest(t *testing.T) {
	setHome(t, t.TempDir())
	manifest := filepath.Join(composedProject(t), "knowledge.yaml")
	ids := []string{"readme", "a:readme", "b:readme", "a:inner:deep", "a:secret", "a:people", "a:gone"}
	code, out, errOut := runSessionWith(t, session+readUnits(ids...), 3+len(ids), "mcp", "--agent-only", manifest)
	if code != ExitOK {
		t.Fatalf("exit %d, %s", code, errOut)
	}
	want := map[string]string{"readme": "of the root", "a:readme": "of a", "b:readme": "of b", "a:inner:deep": "of inner",
		"a:secret": "restricted_not_served", "a:people": "unit_not_found", "a:gone": "unit_not_found"}
	answers := map[string]string{}
	for line := range strings.Lines(out) {
		var m struct {
			ID     json.Number
			Result struct {
				Structured struct {
					Results []struct{ Content string }
					Error   *struct{ Code string }
				} `json:"structuredContent"`
			}
		}
		if json.Unmarshal([]byte(line), &m) != nil {
			continue
		}
		n, _ := m.ID.Int64()
		if n < 4 || int(n) >= 4+len(ids) {
			continue
		}
		s := m.Result.Structured
		switch {
		case s.Error != nil:
			answers[ids[n-4]] = s.Error.Code
		case len(s.Results) == 1:
			answers[ids[n-4]] = s.Results[0].Content
		}
	}
	for id, w := range want {
		if answers[id] != w {
			t.Errorf("%s: %q, want %q", id, answers[id], w)
		}
	}
	for _, text := range []string{"a secret", "for people", "excluded"} {
		if strings.Contains(out, text) {
			t.Errorf("the output has %q", text)
		}
	}
}

// TestMCPGivesNoMoreThanTheRender: for a trusted manifest, a unit whose
// content the server gives has load_eligible: true in the render, whatever
// its include is.
func TestMCPGivesNoMoreThanTheRender(t *testing.T) {
	setHome(t, t.TempDir())
	lib := manifestOf("lib", "", compositionUnit("plain", "plain.md", ""), compositionUnit("play", "play.md", "kind: playbook, load_eligible: true, steps: [{id: s, uses: skill}]"),
		compositionUnit("skill", "skill.md", "kind: skill, load_eligible: true, action_scope: {tools: [read]}"))
	files := map[string]string{"pinned/knowledge.yaml": lib, "loose/knowledge.yaml": lib, "own.md": "own"}
	for _, name := range []string{"plain.md", "play.md", "skill.md"} {
		files["pinned/"+name], files["loose/"+name] = "content", "content"
	}
	root := manifestOf("root", "{includes: [{source: pinned/knowledge.yaml, as: pinned, "+pinOf(lib)+"}, {source: loose/knowledge.yaml, as: loose}]}",
		compositionUnit("own", "own.md", ""))
	files["knowledge.yaml"] = root
	dir := tree(t, files)
	key, err := signature.GenerateKey(signature.EdDSA)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := signature.Sign([]byte(root), signature.Signer{KeyID: "team", Key: key})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "knowledge.yaml.sig"), string(envelope))
	keys := filepath.Join(t.TempDir(), "trusted-keys.yaml")
	writeFile(t, keys, fmt.Sprintf("keys:\n  - key_id: team\n    algorithm: EdDSA\n    public_key: %q\n", key.PublicKey()))
	manifest := filepath.Join(dir, "knowledge.yaml")

	report := struct {
		Trust struct{ Tier string }
		Units []struct {
			ID           string `json:"id"`
			LoadEligible bool   `json:"load_eligible"`
		}
	}{}
	code, out, errOut := run(t, "render", "--json", "--allowlist", keys, manifest)
	if err := json.Unmarshal([]byte(out), &report); err != nil || code != ExitOK || report.Trust.Tier != "trusted" || len(report.Units) != 7 {
		t.Fatalf("exit %d, %v\n%s%s", code, err, out, errOut)
	}
	var served []string
	for _, u := range report.Units {
		code, out, errOut := runSessionWith(t, session+readUnits(u.ID), 4, "mcp", "--require-trusted", "--allowlist", keys, manifest)
		if code != ExitOK {
			t.Fatalf("%s: exit %d, %s", u.ID, code, errOut)
		}
		if strings.Contains(out, `"content":"`) {
			served = append(served, u.ID)
			if !u.LoadEligible {
				t.Errorf("the server gives the content of %s, which the render does not allow", u.ID)
			}
		}
	}
	if !slices.Equal(served, []string{"pinned:plain", "own"}) {
		t.Errorf("served %v", served)
	}
}
