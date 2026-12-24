package cli

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/authority"
	"github.com/descoped/dkcp/cmd/dkcp/internal/composed"
	"github.com/descoped/dkcp/cmd/dkcp/internal/terms"
	"github.com/descoped/dkcp/cmd/dkcp/internal/truststate"
	"github.com/descoped/dkcp/cmd/dkcp/internal/usage"
	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/eval"
	"github.com/descoped/dkcp/federation"
	"github.com/descoped/dkcp/governance"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/query"
	"github.com/descoped/dkcp/scaffold"
	"github.com/descoped/dkcp/signature"
	"github.com/descoped/dkcp/sync"
	"github.com/descoped/dkcp/trust"
)

// TestExitCodeRule is the rule of the help text, for every command and
// every input a command bounds or reads:
//
//   - exit code 1 is the answer "no" about what the command was asked
//     about (the manifest, its envelope, the content its hashes cover, a
//     code, a question), and an input over its size limit is such an answer;
//   - exit code 2 is no answer: wrong arguments, a file that is missing or
//     cannot be read at all, a key file that cannot be used, a file that
//     cannot be written, a limit that ended the work early.
//
// One condition has one code and one exit code in every command that can
// meet it. The exception is a manifest that is refused: for query and eval,
// which ask questions of it, the manifest is what they answer from and not what
// they are asked about, so there it is no answer, as a key file is for verify.
func TestExitCodeRule(t *testing.T) {
	t.Setenv(envProvider, "")
	t.Setenv(envEmbedProvider, "")
	t.Setenv("OPENAI_API_KEY", "")
	signed(t, signature.EdDSA)
	envelope := readFile(t, "knowledge.yaml.sig")
	tooLarge := "project: x\n" + strings.Repeat("# padding\n", maxManifestBytes/10+1)
	writeFile(t, "large.yaml", tooLarge)
	writeFile(t, "large.yaml.sig", envelope)
	writeFile(t, "bad.yaml", "project: [unclosed\n")
	writeFile(t, "large.sig", envelope+strings.Repeat(" ", signature.MaxEnvelopeSize))
	writeFile(t, "cut.sig", envelope[:len(envelope)/2])
	writeFile(t, "large.pem", strings.Repeat("A", maxKeyFileBytes+1))
	writeFile(t, "large.pub", strings.Repeat("A", maxKeyFileBytes+1))
	writeFile(t, "garbage.pem", "not a key\n")
	writeFile(t, "garbage.pub", "not a key\n")
	if err := os.Mkdir("adir", 0o755); err != nil {
		t.Fatal(err)
	}
	// A file one byte over the largest the hasher reads. It is never
	// written: the size is enough for the hasher to refuse it.
	writeFile(t, "big.bin", "")
	if err := os.Truncate("big.bin", integrity.DefaultMaxFileSize+1); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "big.yaml", strings.Replace(projectManifest(contentHashLines("")...), "docs/guide.md", "big.bin", 1))
	writeFile(t, "gone.yaml", strings.Replace(projectManifest(contentHashLines("")...), "docs/guide.md", "docs/absent.md", 1))
	writeFile(t, "keyid.yaml", strings.Replace(projectManifest(contentHashLines(unitContent)...),
		"units:\n", "trust:\n  content_integrity:\n    signing:\n      enabled: true\n      method: jws\n      key_id: \"a\\ab\"\nunits:\n", 1))
	writeFile(t, "synced.yaml", readFile(t, "knowledge.yaml"))
	if code, _, errOut := run(t, "sync", "--write", "synced.yaml"); code != ExitOK {
		t.Fatalf("sync: %s", errOut)
	}
	// Two units, in sync, but for one thing about the second.
	second := func(file, path string, lines ...string) {
		b := strings.Builder{}
		b.WriteString("  - id: second\n    path: " + path + "\n    intent: \"What is it?\"\n    scope: global\n    audience: [agent]\n")
		for _, line := range lines {
			b.WriteString("    " + line + "\n")
		}
		synced := readFile(t, "synced.yaml")
		at := strings.Index(synced, "hints:\n  total")
		if at < 0 {
			t.Fatalf("no sums in\n%s", synced)
		}
		writeFile(t, file, strings.Replace(synced[:at], "units:\n", "units:\n"+b.String(), 1)+strings.Replace(synced[at:], "unit_count: 1", "unit_count: 2", 1))
	}
	second("unread.yaml", "big.bin")
	second("unread-hash.yaml", "big.bin", contentHashLines("")...)
	second("unread-marked.yaml", "big.bin", "x-dkcp-review: scaffold")
	second("unread-drift.yaml", "big.bin")
	writeFile(t, "unread-drift.yaml", strings.Replace(readFile(t, "unread-drift.yaml"), "size_bytes: ", "size_bytes: 1", 1))
	second("case.yaml", "docs/GUIDE.md")
	second("missing.yaml", "docs/absent.md")
	second("missing-hash.yaml", "docs/absent.md", contentHashLines("")...)
	writeFile(t, "other/data.bin", "other\n")
	second("odd.yaml", "other/data.bin", append(contentHashLines("x"), "x-dkcp-review: odd")...)
	second("resized.yaml", "other/data.bin", "hints: {size_bytes: 1}", "x-dkcp-review: scaffold")
	links := symlink(t, "nothing-here", "dangling")
	// A usage database without events.
	empty, err := sql.Open("sqlite", "empty.db")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := empty.Exec("PRAGMA user_version = 1"); err != nil {
		t.Fatal(err)
	}
	empty.Close()

	const (
		no     = ExitFindings // an answer about the input
		cannot = ExitUsage    // no answer
	)
	type row struct {
		name string
		args []string
		exit int
		code string
		// json is what the --json output holds, when it is not the code.
		json string
		// linked rows need a symbolic link.
		linked bool
	}
	var rows []row
	add := func(name string, exit int, code string, args ...string) {
		rows = append(rows, row{name: name, args: args, exit: exit, code: code, linked: strings.Contains(strings.Join(args, " "), "dangling")})
	}

	// The manifest, in each command that reads one.
	manifestCommands := map[string][]string{
		"authority":    {"authority"},
		"federation":   {"federation"},
		"validate":     {"validate"},
		"hash --check": {"hash", "--check"},
		"sign":         {"sign", "--key", "key.pem"},
		"verify":       {"verify", "--key", "key.pub"},
		"check":        {"check"},
		"sync":         {"sync"},
		"sync --write": {"sync", "--write"},
	}
	for name, args := range manifestCommands {
		with := func(file string) []string { return append(append([]string{}, args...), file) }
		add(name+": a manifest over the size limit", no, string(diag.TooLarge), with("large.yaml")...)
		add(name+": a manifest that does not exist", cannot, CodeFileUnreadable, with("absent.yaml")...)
		add(name+": a directory as the manifest", cannot, CodeFileNotRegular, with("adir")...)
		add(name+": a symbolic link to nothing as the manifest", cannot, CodeFileUnreadable, with("dangling")...)
	}
	add("sign --allow-invalid: a manifest over the size limit", no, string(diag.TooLarge), "sign", "--key", "key.pem", "--allow-invalid", "large.yaml")
	add("validate: a manifest the reader refuses", no, string(diag.InvalidYAML), "validate", "bad.yaml")
	add("hash --check: a manifest the reader refuses", no, CodeManifestInvalid, "hash", "--check", "bad.yaml")
	add("sign: a manifest the reader refuses", no, CodeManifestInvalid, "sign", "--key", "key.pem", "bad.yaml")
	add("sign: a key id in the manifest that cannot be used", no, string(signature.ReasonKeyIDInvalid), "sign", "--key", "key.pem", "keyid.yaml")

	// The authority a manifest gives. An error that takes authority away is a
	// "no" about the manifest; a manifest that cannot be composed is no answer.
	writeFile(t, "ceiling.yaml", strings.Replace(projectManifest("kind: skill"), "units:\n", "grant_ceiling: commit\nunits:\n", 1))
	writeFile(t, "grant.yaml", projectManifest("kind: skill", "load_eligible: yes"))
	add("authority: a manifest the reader refuses", no, CodeManifestInvalid, "authority", "bad.yaml")
	add("authority: a grant_ceiling that cannot be read", no, string(governance.CodeCeilingUnreadable), "authority", "ceiling.yaml")
	add("authority: a grant that cannot be read", no, string(authority.CodeFieldUnreadable), "authority", "grant.yaml")
	add("authority: an id that no unit has", no, CodeUnitUnknown, "authority", "--unit", "nope")
	add("authority: an include that is not fetched", cannot, string(diag.CompositionRemoteUnsupported), "authority", "remote.yaml")
	add("authority: an empty root", cannot, CodeUsage, "authority", "--root", "")
	add("authority: an empty id", cannot, CodeUsage, "authority", "--unit", "")
	add("authority: two manifests", cannot, CodeUsage, "authority", "knowledge.yaml", "gone.yaml")
	add("authority: a time that is none", cannot, CodeTimeInvalid, "authority", "--now", "yesterday")
	add("authority: an empty time", cannot, CodeUsage, "authority", "--now", "")

	// A question. The manifest is what it is asked of.
	add("query: a question no unit answers", no, CodeNoResults, "query", "zeppelin")
	rows[len(rows)-1].json = `"results": []`
	add("query: every unit is left out by a filter", no, CodeNoResults, "query", "--audience", "human", "deploy")
	rows[len(rows)-1].json = `"code": "audience"`
	add("query: a manifest over the size limit", cannot, string(diag.TooLarge), "query", "--manifest", "large.yaml", "deploy")
	add("query: a manifest that does not exist", cannot, CodeFileUnreadable, "query", "--manifest", "absent.yaml", "deploy")
	add("query: a directory as the manifest", cannot, CodeFileNotRegular, "query", "--manifest", "adir", "deploy")
	add("query: a symbolic link to nothing as the manifest", cannot, CodeFileUnreadable, "query", "--manifest", "dangling", "deploy")
	add("query: a manifest the reader refuses", cannot, CodeManifestInvalid, "query", "--manifest", "bad.yaml", "deploy")
	add("query: a question and --term", cannot, CodeUsage, "query", "--term", "deploy", "deploy")
	add("query: an empty question", cannot, terms.CodeNoSearchTerm, "query", "")
	add("query: a question of punctuation", cannot, terms.CodeNoSearchTerm, "query", "???")
	add("query: an empty term", cannot, terms.CodeNoSearchTerm, "query", "--term", "")
	add("query: a time that is none", cannot, CodeTimeInvalid, "query", "--now", "yesterday", "deploy")
	add("query: a question over the limit", cannot, query.CodeQuestionTooLong, "query", strings.Repeat("word ", 2000))
	add("query: a term over the limit", cannot, query.CodeTermTooLong, "query", "--term", strings.Repeat("a", 300))
	add("query: a scorer that does not exist", cannot, query.CodeScorerUnknown, "query", "--scorer", "best", "deploy")
	add("query: a level that does not exist", cannot, query.CodeSensitivityMaxUnknown, "query", "--sensitivity-max", "secret", "deploy")
	add("query: a negative limit", cannot, query.CodeLimitNegative, "query", "--limit", "-1", "deploy")
	add("query: a negative budget", cannot, query.CodeBudgetNegative, "query", "--max-token-budget", "-1", "deploy")
	add("query: a date that is none", cannot, query.CodeAsOfInvalid, "query", "--as-of", "soon", "deploy")
	add("query: a federation scope that does not exist", cannot, query.CodeFederationScopeUnknown, "query", "--federation-scope", "all", "deploy")
	add("query: a value of --on-missing-estimate that does not exist", cannot, query.CodeOnMissingEstimateUnknown, "query", "--on-missing-estimate", "guess", "deploy")
	add("query: all temporal and another date", cannot, query.CodeTemporalQueryConflict, "query", "--include-all-temporal", "--as-of", "2020-01-01", "deploy")

	add("query: --fetch without the scope", cannot, CodeUsage, "query", "--fetch", "deploy")
	add("query: an allowlist without the scope", cannot, CodeUsage, "query", "--allowlist", "keys.yaml", "deploy")
	add("query: an empty origin", cannot, CodeUsage, "query", "--federation-scope", "declared", "--origin", "", "deploy")

	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	outside := filepath.ToSlash(t.TempDir())
	writeFile(t, outside+"/keys.yaml", "version: 1\nkeys: []\n")
	// The questions of a file. A threshold that is missed is the "no"; a file of
	// cases that cannot be used is no answer.
	writeFile(t, ".kcp/eval.yaml", "cases:\n  - {id: a, question: zeppelin, expect: [guide]}\n")
	writeFile(t, "large-cases.yaml", "cases: []\n"+strings.Repeat("# padding\n", eval.MaxFileBytes/10+1))
	writeFile(t, "bad-cases.yaml", "cases:\n  - {id: a, question: Why?, expect: [guide], weight: 2}\n")
	writeFile(t, "gone-cases.yaml", "cases:\n  - {id: a, question: Why?, expect: [nope]}\n")
	writeFile(t, "not-cases.yaml", "cases:\n  - {id: a, question: zeppelin, not_expect: [guide]}\n")
	writeFile(t, outside+"/knowledge.yaml", projectManifest())
	add("eval: no file of cases", cannot, CodeFileUnreadable, "eval", outside+"/knowledge.yaml")
	add("eval: a hit rate at 1 below its threshold", no, CodeThresholdMissed, "eval", "--min-hit-at-1", "0.1")
	add("eval: a hit rate at 3 below its threshold", no, CodeThresholdMissed, "eval", "--min-hit-at-3", "0.1")
	add("eval: a hit rate that does not exist", cannot, CodeThresholdNotMeasured, "eval", "--eval", "not-cases.yaml", "--min-hit-at-1", "0.1")
	add("eval: a file of cases that does not exist", cannot, CodeFileUnreadable, "eval", "--eval", "absent.yaml")
	add("eval: a directory as the file of cases", cannot, CodeFileNotRegular, "eval", "--eval", "adir")
	add("eval: a file of cases over the size limit", cannot, string(diag.TooLarge), "eval", "--eval", "large-cases.yaml")
	add("eval: a file of cases with an unknown field", cannot, CodeEvalFileInvalid, "eval", "--eval", "bad-cases.yaml")
	add("eval: a unit that does not exist", cannot, CodeEvalFileInvalid, "eval", "--eval", "gone-cases.yaml")
	add("eval: a manifest over the size limit", cannot, string(diag.TooLarge), "eval", "large.yaml")
	add("eval: a manifest the reader refuses", cannot, CodeManifestInvalid, "eval", "bad.yaml")
	add("eval: two manifests", cannot, CodeUsage, "eval", "knowledge.yaml", "gone.yaml")
	add("eval: a rate over 1", cannot, CodeUsage, "eval", "--min-hit-at-1", "80")
	add("eval: a rate that is no number", cannot, CodeUsage, "eval", "--min-hit-at-3", "NaN")
	add("eval: a negative number of unwanted units", cannot, CodeUsage, "eval", "--max-unwanted", "-1")
	add("eval: an empty file name", cannot, CodeUsage, "eval", "--eval", "")
	add("eval: a level that does not exist", cannot, query.CodeSensitivityMaxUnknown, "eval", "--sensitivity-max", "secret")

	// The declared manifests. No row here opens a connection: the manifests
	// are not signed, so --fetch is refused for them.
	entry := func(more string) string {
		return projectManifest() + "manifests:\n  - id: leaf\n    url: https://leaf.example/knowledge.yaml\n" + more
	}
	writeFile(t, "hub.yaml", entry(""))
	writeFile(t, "bad-mirror.yaml", entry("    local_mirror: bad.yaml\n"))
	writeFile(t, "dangling-mirror.yaml", entry("    local_mirror: outside-link.yaml\n"))
	if links {
		symlink(t, outside+"/keys.yaml", "outside-link.yaml")
	}
	writeFile(t, "tampered-mirror.yaml", entry("    local_mirror: tampered.yaml\n"))
	writeFile(t, "tampered.yaml", projectManifest())
	writeFile(t, "tampered.yaml.sig", envelope)
	add("query: no result, and a manifest that was not read", cannot, query.CodeFederationScopeLocal, "query", "--federation-scope", "declared", "--manifest", "hub.yaml", "zeppelin")
	add("query: no result, and a manifest that is refused", cannot, query.CodeFederationScopeLocal, "query", "--federation-scope", "declared", "--manifest", "tampered-mirror.yaml", "zeppelin")
	add("federation: a manifest the reader refuses", no, CodeManifestInvalid, "federation", "bad.yaml")
	add("federation: a mirror the reader refuses", no, string(federation.StateMalformed), "federation", "bad-mirror.yaml")
	add("federation: a mirror outside the project", no, string(federation.StateMirrorRefused), "federation", "dangling-mirror.yaml")
	add("federation: a mirror whose signature does not verify", no, trust.CodeManifestFailed, "federation", "tampered-mirror.yaml")
	add("federation: --fetch for a manifest that is not trusted", cannot, federation.CauseFetchNotAllowed, "federation", "--fetch", "hub.yaml")
	add("federation: a depth of nothing", cannot, CodeUsage, "federation", "--depth", "0")
	add("federation: a depth over the limit", cannot, CodeUsage, "federation", "--depth", "6")
	add("federation: all temporal and a date", cannot, CodeUsage, "federation", "--include-all-temporal", "--as-of", "2026-01-01")
	add("federation: an empty root", cannot, CodeUsage, "federation", "--root", "")
	add("federation: a date that is none", cannot, CodeTimeInvalid, "federation", "--as-of", "soon")
	add("federation: a time that is none", cannot, CodeTimeInvalid, "federation", "--now", "yesterday")
	add("federation: two manifests", cannot, CodeUsage, "federation", "knowledge.yaml", "hub.yaml")

	// The render. A manifest that is refused is a "no": the command is asked for what may be read of it.
	writeFile(t, outside+"/bad.yaml", "version: 9\n")
	writeFile(t, "inside-keys.yaml", "version: 1\nkeys: []\n")
	writeFile(t, "old-render.yaml", "render: {}\n")
	writeFile(t, "remote.yaml", projectManifest()+"composition:\n  includes:\n    - source: https://example.com/knowledge.yaml\n")
	add("render: a manifest over the size limit", no, string(diag.TooLarge), "render", "large.yaml")
	add("render: a manifest the reader refuses", no, CodeManifestInvalid, "render", "bad.yaml")
	add("render: a signature that does not verify", no, string(diag.RenderTierFailed), "render", "tampered.yaml")
	add("render: a file that is not the render", no, CodeRenderDiffers, "render", "--check", "old-render.yaml")
	add("render: a manifest that does not exist", cannot, CodeFileUnreadable, "render", "absent.yaml")
	add("render: a file to compare that does not exist", cannot, CodeFileUnreadable, "render", "--check", "absent.yaml")
	add("render: an allowlist that does not exist", cannot, CodeFileUnreadable, "render", "--allowlist", outside+"/absent.yaml")
	add("render: an allowlist that is refused", cannot, string(trust.CodeAllowlistVersionUnsupported), "render", "--allowlist", outside+"/bad.yaml")
	add("render: an allowlist beside the manifest", cannot, CodeAllowlistInManifestTree, "render", "--allowlist", "inside-keys.yaml")
	add("render: a date that is none", cannot, CodeTimeInvalid, "render", "--as-of", "soon")
	add("render: a level that does not exist", cannot, string(diag.RenderOptionInvalid), "render", "--sensitivity-max", "secret")
	add("render: --out and --check", cannot, CodeUsage, "render", "--out", "x.yaml", "--check", "old-render.yaml")
	add("render: the manifest as the output file", cannot, CodeUsage, "render", "--out", "knowledge.yaml")
	add("render: an output file in a directory that does not exist", cannot, CodeWriteFailed, "render", "--out", "absent/x.yaml")
	add("render: an include that is not fetched", cannot, string(diag.RenderCompositionUnresolved), "render", "remote.yaml")
	writeFile(t, os.Getenv("HOME")+"/.kcp/"+truststate.FileName, "damaged")
	rollback := []string{"render", "--rollback-check", "--origin", "github.com/acme/handbook"}
	add("render: a state of the rollback check that is damaged", cannot, string(truststate.CodeDamaged), rollback...)
	add("render: another manifest than the one accepted", no, CodeRollbackAcceptMismatch, append(rollback, "--accept-rollback", "sha256:"+strings.Repeat("0", 64))...)
	add("render: a digest to accept that is none", cannot, integrity.CodeValueMalformed, append(rollback, "--accept-rollback", "sha256:0f")...)
	add("render: an empty digest to accept", cannot, CodeUsage, append(rollback, "--accept-rollback", "")...)
	add("render: a digest to accept without the check", cannot, CodeUsage, "render", "--accept-rollback", "sha256:"+strings.Repeat("0", 64))

	// The files the manifest describes. A difference is a "no" about the
	// manifest; files that were not all compared are no answer.
	writeFile(t, "a%2fb.yaml", projectManifest())
	add("validate --check-files: content that does not exist", no, string(diag.ContentHashNotVerified), "validate", "--check-files", "gone.yaml")
	add("validate --check-files: content over the size limit", no, string(diag.ContentHashNotVerified), "validate", "--check-files", "big.yaml")
	add("validate --check-files: a limit reached", cannot, string(diag.FileChecksSkipped), "validate", "--check-files", "--max-hash-bytes", "1")
	add("validate --check-files: a name that cannot be looked up", cannot, string(diag.RootUnusable), "validate", "--check-files", "a%2fb.yaml")
	add("validate --check-files: a root that does not exist", cannot, CodeFileUnreadable, "validate", "--check-files", "--root", "absent")
	add("validate --check-files: a root that does not hold the manifest", cannot, composed.CodeManifestOutsideRoot, "validate", "--check-files", "--root", "docs")
	add("validate: a root without --check-files", cannot, CodeUsage, "validate", "--root", ".")

	// The fields a tool computes. A difference is a "no" about the manifest.
	add("sync: fields that are not up to date", no, string(sync.ReasonAbsent), "sync")
	add("sync: a manifest the reader refuses", no, CodeManifestInvalid, "sync", "bad.yaml")
	add("sync: a limit reached before a change was found", cannot, string(diag.FileChecksSkipped), "sync", "--hashes", "existing", "--max-hash-bytes", "1", "synced.yaml")
	add("sync --write: a limit reached", cannot, string(diag.FileChecksSkipped), "sync", "--write", "--max-hash-bytes", "1")
	for _, file := range []string{"unread.yaml", "unread-hash.yaml"} {
		add("sync: a file that was not read, "+file, cannot, string(diag.FileChecksSkipped), "sync", file)
		add("sync --write: a file that was not read, "+file, cannot, string(diag.FileChecksSkipped), "sync", "--write", file)
		add("check: a file that was not read, "+file, cannot, string(diag.FileChecksSkipped), "check", file)
		add("check --strict: a file that was not read, "+file, cannot, string(diag.FileChecksSkipped), "check", "--strict", file)
	}
	add("sync: a change, and a file that was not read", no, string(sync.ReasonStale), "sync", "unread-drift.yaml")
	add("sync --write: a change, and a file that was not read", cannot, string(diag.FileChecksSkipped), "sync", "--write", "unread-drift.yaml")
	add("sync: a value that has to be left", no, string(diag.SyncReviewMarkerUnknown), "sync", "odd.yaml")
	add("sync --write: a value that has to be left", no, string(diag.SyncReviewMarkerUnknown), "sync", "--write", "odd.yaml")
	add("sync: the hash of a file that does not exist", no, string(diag.ContentHashNotVerified), "sync", "missing-hash.yaml")
	add("sync: a limit on one file of nothing", cannot, CodeUsage, "sync", "--max-file-bytes", "0")
	add("sync: a limit on the entries of nothing", cannot, CodeUsage, "sync", "--max-unit-entries", "0")
	add("sync: a value of --hashes that does not exist", cannot, CodeUsage, "sync", "--hashes", "some")
	add("sync: a limit of nothing", cannot, CodeUsage, "sync", "--max-dir-entries", "0")
	add("sync: two manifests", cannot, CodeUsage, "sync", "knowledge.yaml", "gone.yaml")
	add("sync: a name that cannot be looked up", cannot, string(diag.RootUnusable), "sync", "a%2fb.yaml")

	add("check: fields that are not up to date", no, string(diag.ComputedFieldAbsent), "check")
	add("check: drift, and a file that was not read", no, string(diag.ComputedFieldStale), "check", "unread-drift.yaml")
	add("check: a path in another letter case", no, string(diag.PathCaseMismatch), "check", "case.yaml")
	add("check: a path that names no file", no, string(diag.PathNotFound), "check", "missing.yaml")
	add("check: a value that a sync has to leave", no, string(diag.SyncReviewMarkerUnknown), "check", "odd.yaml")
	add("check: a file that no unit covers", no, string(diag.UnlistedFile), "check", "--include", "big.bin", "synced.yaml")
	add("check: a manifest the reader refuses", no, CodeManifestInvalid, "check", "bad.yaml")
	add("check: a limit reached before drift was found", cannot, string(diag.FileChecksSkipped), "check", "--max-hash-bytes", "1", "synced.yaml")
	add("check: a limit on the entries", cannot, string(diag.FileChecksSkipped), "check", "--max-dir-entries", "1", "synced.yaml")
	add("check: a pattern that is none", cannot, string(scaffold.CodePatternInvalid), "check", "--include", "[")
	add("check: a time that is none", cannot, CodeTimeInvalid, "check", "--now", "yesterday")
	add("check: a value of --hashes that does not exist", cannot, CodeUsage, "check", "--hashes", "some")

	// A confirmation. A unit that cannot be confirmed is a "no" about the
	// manifest.
	for name, file := range map[string]string{"does not exist": "absent.yaml", "is a directory": "adir", "is a link to nothing": "dangling"} {
		code := CodeFileUnreadable
		if file == "adir" {
			code = CodeFileNotRegular
		}
		add("accept: a manifest that "+name, cannot, code, "accept", "--manifest", file, "guide")
	}
	add("accept: a manifest over the size limit", no, string(diag.TooLarge), "accept", "--manifest", "large.yaml", "guide")
	add("accept: a manifest the reader refuses", no, CodeManifestInvalid, "accept", "--manifest", "bad.yaml", "guide")
	add("accept: an id that no unit has", no, string(diag.AcceptUnitUnknown), "accept", "nope")
	add("accept: content that does not exist", no, string(diag.ContentHashNotVerified), "accept", "--manifest", "gone.yaml", "guide")
	add("accept: a limit reached", cannot, string(diag.FileChecksSkipped), "accept", "--max-hash-bytes", "1", "guide")
	add("accept: a file that was not read", cannot, string(diag.FileChecksSkipped), "accept", "--manifest", "unread-marked.yaml", "second")
	add("accept: a file that was not read, and an id that no unit has", no, string(diag.AcceptUnitUnknown), "accept", "--manifest", "unread-marked.yaml", "second", "nope")
	add("accept: content of another size", no, string(diag.SizeBytesMismatch), "accept", "--manifest", "resized.yaml", "second")
	add("accept --hash: content that is not what was read", no, string(diag.AcceptDigestMismatch), "accept", "--hash", "sha256:"+strings.Repeat("0", 64), "guide")
	add("accept --hash: a digest that is none", cannot, integrity.CodeValueMalformed, "accept", "--hash", "sha256:0f", "guide")
	add("accept --hash: an algorithm that is none", cannot, integrity.CodeAlgorithmUnsupported, "accept", "--hash", "md5:0f", "guide")
	add("accept --hash: two units", cannot, CodeUsage, "accept", "--hash", "sha256:"+strings.Repeat("0", 64), "guide", "faq")
	add("accept --hash: every unit", cannot, CodeUsage, "accept", "--hash", "sha256:"+strings.Repeat("0", 64), "--all")
	add("accept: no unit", cannot, CodeUsage, "accept")
	add("accept: units and --all", cannot, CodeUsage, "accept", "--all", "guide")

	// A dry run gets as far as the first request, with a provider that needs
	// no variable. What needs an answer is in author_test.go.
	writeFile(t, "tune-cases.yaml", tuningCases(t))
	for _, command := range []string{"draft", "review", "summarize", "eval generate", "tune"} {
		words := strings.Fields(command)
		if command == "eval generate" || command == "tune" {
			words = append(words, "--eval", "tune-cases.yaml")
		}
		dry := func(more ...string) []string {
			return slices.Concat(words, []string{"--dry-run", "--provider", "openai", "--model", "m"}, more)
		}
		add(command+": a manifest over the size limit", no, string(diag.TooLarge), dry("--manifest", "large.yaml", "guide")...)
		add(command+": a manifest the reader refuses", no, CodeManifestInvalid, dry("--manifest", "bad.yaml", "guide")...)
		add(command+": an id that no unit has", no, CodeUnitUnknown, dry("nope")...)
		add(command+": content that does not exist", no, CodeContentUnreadable, dry("--manifest", "gone.yaml", "guide")...)
		add(command+": no provider", cannot, "not_configured", slices.Concat(words, []string{"guide"})...)
		add(command+": no key", cannot, "not_configured", slices.Concat(words, []string{"--provider", "openai", "--model", "m", "guide"})...)
		add(command+": a provider that is none", cannot, "not_configured", slices.Concat(words, []string{"--dry-run", "--provider", "nobody", "--model", "m", "guide"})...)
		add(command+": --write and --dry-run", cannot, CodeUsage, dry("--write")...)
		add(command+": no call", cannot, CodeUsage, dry("--max-calls", "0")...)
		add(command+": a cache that is a file", cannot, CodeCacheUnusable, dry("--cache", "docs/guide.md")...)
	}
	// The index reads no unit file, so content that is missing is nothing to it.
	index := func(more ...string) []string {
		return append([]string{"index", "--dry-run", "--provider", "openai", "--model", "m"}, more...)
	}
	add("index: a manifest over the size limit", no, string(diag.TooLarge), index("--manifest", "large.yaml")...)
	add("index: a manifest the reader refuses", no, CodeManifestInvalid, index("--manifest", "bad.yaml")...)
	add("index: an id that no unit has", no, CodeUnitUnknown, index("nope")...)
	add("index: no provider", cannot, "not_configured", "index")
	add("index: no key", cannot, "not_configured", "index", "--provider", "openai", "--model", "m")
	add("index: a provider without embeddings", cannot, "not_configured", "index", "--provider", "anthropic", "--model", "m")
	add("index: --write and --dry-run", cannot, CodeUsage, index("--write")...)
	add("index: no call", cannot, CodeUsage, index("--max-calls", "0")...)
	add("index: a cache that is a file", cannot, CodeCacheUnusable, index("--cache", "docs/guide.md")...)
	writeFile(t, ".kcp/index/openai-other.json", "{}")
	add("index: a file that is no index", cannot, "index_invalid", "index", "--dry-run", "--provider", "openai", "--model", "other")
	writeFile(t, ".kcp/index/openai-dir.json/x", "")
	add("index: a directory as the index", cannot, CodeIndexFileForeign, "index", "--dry-run", "--provider", "openai", "--model", "dir")

	// The scorer hybrid, as far as it goes without a provider.
	local := []string{"--scorer", "hybrid", "--provider", "openai_compatible", "--base-url", "http://127.0.0.1:1", "--no-cache", "--model"}
	hybridAsks := map[string][]string{"query": {"query", "deploy"}, "eval": {"eval"}}
	for command, words := range hybridAsks {
		add(command+": hybrid without a provider", cannot, "not_configured", append(slices.Clone(words), "--scorer", "hybrid")...)
		add(command+": hybrid without an index", cannot, CodeIndexMissing, slices.Concat(words, local, []string{"m"})...)
		add(command+": a provider for another scorer", cannot, CodeUsage, append(slices.Clone(words), "--provider", "openai")...)
	}
	add("query: hybrid with --term", cannot, CodeUsage, slices.Concat([]string{"query", "--term", "deploy"}, local, []string{"m"})...)

	// The file of cases of the two commands that have one.
	for _, words := range [][]string{{"eval", "generate"}, {"tune"}} {
		with := func(file string) []string {
			return append(slices.Clone(words), "--dry-run", "--provider", "openai", "--model", "m", "--eval", file)
		}
		name := strings.Join(words, " ")
		add(name+": a file of cases with an unknown field", cannot, CodeEvalFileInvalid, with("bad-cases.yaml")...)
		add(name+": a case with a unit that does not exist", cannot, CodeEvalFileInvalid, with("gone-cases.yaml")...)
		add(name+": a file of cases over the size limit", cannot, string(diag.TooLarge), with("large-cases.yaml")...)
		add(name+": a directory as the file of cases", cannot, CodeFileNotRegular, with("adir")...)
		add(name+": an empty file name", cannot, CodeUsage, with("")...)
	}
	add("tune: no file of cases", cannot, CodeFileUnreadable, "tune", "--dry-run", "--provider", "openai", "--model", "m", "--eval", "absent.yaml")
	add("tune: too few cases", cannot, CodeTuneTooFewCases, "tune", "--dry-run", "--provider", "openai", "--model", "m")
	add("eval generate: a directory that does not exist", cannot, CodeFileUnreadable, "eval", "generate", "--dry-run", "--provider", "openai", "--model", "m", "--eval", "absent/cases.yaml")

	// A first manifest, asked of a directory.
	add("init: no file to describe", no, string(scaffold.CodeNoFiles), "init", "adir")
	add("init: a directory that does not exist", cannot, CodeFileUnreadable, "init", "--project", "p", "absent")
	add("init: a directory that does not exist, and no name", cannot, CodeFileUnreadable, "init", "absent")
	add("init: a file as the directory", cannot, CodeFileUnreadable, "init", "knowledge.yaml")
	add("init: a manifest that exists", cannot, CodeFileExists, "init", "--write")
	add("init: a pattern that is none", cannot, string(scaffold.CodePatternInvalid), "init", "--include", "/docs")
	add("init: a limit on the entries", cannot, string(scaffold.CodeScanLimit), "init", "--max-dir-entries", "1")
	add("init: a limit on the content", cannot, string(scaffold.CodeScanLimit), "init", "--max-hash-bytes", "1")
	add("init: an empty project name", cannot, CodeUsage, "init", "--project", "")
	add("init: two directories", cannot, CodeUsage, "init", ".", "docs")

	// The envelope.
	add("verify: an envelope over the size limit", no, string(signature.ReasonEnvelopeTooLarge), "verify", "--key", "key.pub", "--sig", "large.sig")
	add("verify: an envelope cut short", no, string(signature.ReasonEnvelopeNotJSON), "verify", "--key", "key.pub", "--sig", "cut.sig")
	add("verify: no envelope", no, CodeEnvelopeMissing, "verify", "--key", "key.pub", "--sig", "absent.sig")
	add("verify: no key", no, CodeNoKeyGiven, "verify")
	add("verify: a directory as the envelope", cannot, CodeFileNotRegular, "verify", "--key", "key.pub", "--sig", "adir")
	add("verify: a symbolic link to nothing as the envelope", cannot, CodeFileUnreadable, "verify", "--key", "key.pub", "--sig", "dangling")

	// A key file is a tool of the command, not what it is asked about.
	for name, c := range map[string]struct {
		args      []string
		malformed string
	}{
		"sign":   {[]string{"sign", "--key"}, string(signature.ReasonKeyMalformed)},
		"verify": {[]string{"verify", "--key"}, string(signature.ReasonPublicKeyMalformed)},
	} {
		with := func(file string) []string { return append(append([]string{}, c.args...), file) }
		ext := map[string]string{"sign": ".pem", "verify": ".pub"}[name]
		add(name+": a key file over the size limit", cannot, CodeFileTooLarge, with("large"+ext)...)
		add(name+": a key file that does not exist", cannot, CodeFileUnreadable, with("absent"+ext)...)
		add(name+": a directory as the key file", cannot, CodeFileNotRegular, with("adir")...)
		add(name+": a symbolic link to nothing as the key file", cannot, CodeFileUnreadable, with("dangling")...)
		add(name+": a key file that holds no key", cannot, c.malformed, with("garbage"+ext)...)
	}

	// Content. hash asks no question, so it has no "no"; hash --check and
	// sign ask whether the declared hashes hold.
	add("hash: a path that does not exist", cannot, integrity.CodeNotFound, "hash", "absent.md")
	add("hash: a file over the size limit", cannot, integrity.CodeTooLarge, "hash", "big.bin")
	add("hash: a path that leaves the root", cannot, integrity.CodeEscapesRoot, "hash", "--root", "docs", "../big.bin")
	add("hash: a symbolic link to nothing", cannot, integrity.CodeNotFound, "hash", "dangling")
	add("hash: a root that does not exist", cannot, CodeFileUnreadable, "hash", "--root", "absent", "guide.md")
	add("hash --check: content over the size limit", no, integrity.CodeTooLarge, "hash", "--check", "big.yaml")
	add("hash --check: content that does not exist", no, integrity.CodeNotFound, "hash", "--check", "gone.yaml")
	add("sign: content over the size limit", no, CodeContentHashNotFresh, "sign", "--key", "key.pem", "big.yaml")
	add("sign: content that does not exist", no, CodeContentHashNotFresh, "sign", "--key", "key.pem", "gone.yaml")

	// Over the budget for all units there is no answer, not a "no".
	writeFile(t, "wrong.yaml", projectManifest(contentHashLines("another text")...))
	for _, file := range []string{"synced.yaml", "wrong.yaml"} {
		add("hash --check: the budget is spent, "+file, cannot, integrity.CodeBudgetExceeded, "hash", "--check", "--max-hash-bytes", "1", file)
		add("sign: the budget is spent, "+file, cannot, integrity.CodeBudgetExceeded, "sign", "--key", "key.pem", "--max-hash-bytes", "1", file)
		add("render: the budget is spent, "+file, cannot, string(diag.RenderHashBudgetExceeded), "render", "--max-hash-bytes", "1", file)
	}
	for _, args := range [][]string{{"hash", "--check"}, {"sign", "--key", "key.pem"}, {"render"}, {"validate", "--check-files"}, {"sync"}} {
		add(args[0]+": a budget of no bytes", cannot, CodeUsage, append(slices.Clone(args), "--max-hash-bytes", "0")...)
		add(args[0]+": a budget of no entries", cannot, CodeUsage, append(slices.Clone(args), "--max-hash-entries", "0")...)
	}
	add("hash: a budget without --check", cannot, CodeUsage, "hash", "--max-hash-entries", "5", "docs")

	writeFile(t, "marked.yaml", projectManifest(append(contentHashLines(unitContent), "x-dkcp-review: draft")...))
	add("sign: a unit that nobody has reviewed", no, CodeUnitsNotReviewed, "sign", "--key", "key.pem", "marked.yaml")

	// Arguments and files to write.
	add("sign: an envelope file inside a hashed unit", cannot, CodeOutputInHashedUnit, "sign", "--key", "key.pem", "--out", "docs/guide.md")
	add("sign: an envelope file over the manifest", cannot, CodeUsage, "sign", "--key", "key.pem", "--out", "knowledge.yaml")
	add("sign: an envelope file in a directory that does not exist", cannot, CodeWriteFailed, "sign", "--key", "key.pem", "--out", "absent/x.sig")
	add("keygen: a key file that exists", cannot, CodeFileExists, "keygen", "--algorithm", signature.EdDSA, "--out", "key.pem")
	add("keygen: an algorithm that is not registered", cannot, string(signature.ReasonAlgorithmUnregistered), "keygen", "--algorithm", "RSA", "--out", "new.pem")
	add("validate: a time that is none", cannot, CodeTimeInvalid, "validate", "--now", "yesterday")
	add("validate: an empty time", cannot, CodeUsage, "validate", "--now", "")
	add("explain: a code that no package declares", no, CodeUnknownCode, "explain", "no_such_code")
	add("explain: no code", cannot, CodeUsage, "explain")
	// The usage log. A database that does not exist is the answer "nothing
	// has been recorded"; one that exists and cannot be used is no answer.
	add("stats: no usage database", no, string(usage.CodeNoData), "stats", "--db", "absent.db")
	add("stats: no usage database, in a directory that does not exist", no, string(usage.CodeNoData), "stats", "--db", "absent/usage.db")
	add("stats: a file that is not a database", cannot, string(usage.CodeDatabaseUnusable), "stats", "--db", "garbage.pem")
	add("stats: a directory as the database", cannot, string(usage.CodeDatabaseUnusable), "stats", "--db", "adir")
	add("stats: a symbolic link to nothing as the database", cannot, CodeFileUnreadable, "stats", "--db", "dangling")
	add("stats: a period of no days", cannot, CodePeriodInvalid, "stats", "--db", "empty.db", "--days", "0")
	add("stats: a time that is none", cannot, CodePeriodInvalid, "stats", "--db", "empty.db", "--since", "soon")
	add("stats: an argument it does not take", cannot, CodeUsage, "stats", "--db", "empty.db", "extra")

	for _, command := range []string{"validate", "hash", "keygen", "sign", "verify", "query", "render", "explain", "stats", "sync", "check", "accept", "init", "authority", "federation", "eval", "eval generate", "draft", "review", "summarize", "tune", "index"} {
		add(command+": a flag it does not have", cannot, CodeUsage, append(strings.Fields(command), "--nope")...)
	}

	// jsonCommands print one JSON document with --json; the exit code and
	// the code must be the same there.
	jsonCommands := map[string]bool{"validate": true, "hash": true, "verify": true, "query": true, "render": true, "stats": true, "sync": true, "check": true, "accept": true, "authority": true, "federation": true, "eval": true, "draft": true, "review": true, "summarize": true, "tune": true, "index": true}
	for _, tc := range rows {
		t.Run(tc.name, func(t *testing.T) {
			if tc.linked && !links {
				t.Skip("no symbolic link on this system")
			}
			code, out, errOut := run(t, tc.args...)
			if code != tc.exit {
				t.Fatalf("exit %d, want %d\nstdout %q\nstderr %q", code, tc.exit, out, errOut)
			}
			switch tc.exit {
			case cannot:
				// No answer: nothing on standard output, and the code is
				// the last thing on standard error.
				if out != "" || !strings.HasSuffix(errOut, " ["+tc.code+"]\n") {
					t.Errorf("stdout %q\nstderr %q", out, errOut)
				}
			case no:
				all := out + errOut
				if !strings.Contains(all, "["+tc.code+"]") && !strings.Contains(all, " "+tc.code+": ") {
					t.Errorf("the code %s is not in the output\nstdout %q\nstderr %q", tc.code, out, errOut)
				}
			}
			if !jsonCommands[tc.args[0]] || tc.code == CodeUsage && strings.HasSuffix(tc.name, "does not have") {
				return
			}
			jcode, jout, jerr := run(t, withJSON(tc.args)...)
			want := tc.json
			if want == "" {
				want = `"` + tc.code + `"`
			}
			if jcode != tc.exit || !strings.Contains(jout, want) || jerr != "" {
				t.Errorf("--json: exit %d, want %d; %s must be in the document\nstdout %q\nstderr %q", jcode, tc.exit, want, jout, jerr)
			}
		})
	}

	// None of the refusals left a file behind.
	for _, file := range []string{"large.yaml.sig.tmp", "bad.yaml.sig", "big.yaml.sig", "gone.yaml.sig", "keyid.yaml.sig", "new.pem", "absent", "absent.db"} {
		if exists(file) {
			t.Errorf("%s was written", file)
		}
	}
	if readFile(t, "large.yaml.sig") != envelope || readFile(t, "docs/guide.md") != unitContent {
		t.Error("a refused command changed a file")
	}
}

// TestEveryHelpStatesTheExitCodeRule: the rule is in the help of each
// command that can answer "no", and a command that cannot says so.
func TestEveryHelpStatesTheExitCodeRule(t *testing.T) {
	for command, answers := range map[string]bool{
		"validate": true, "hash": true, "sign": true, "verify": true, "explain": true, "stats": true, "query": true, "render": true, "sync": true, "check": true, "accept": true, "init": true, "authority": true, "federation": true, "eval": true, "draft": true, "review": true, "summarize": true, "tune": true, "index": true, "keygen": false,
	} {
		_, help, _ := run(t, "help", command)
		if !strings.Contains(help, "exit codes:\n  0  ") || !strings.Contains(help, "\n  2  execution error: ") {
			t.Errorf("%s: the help has no list of exit codes:\n%s", command, help)
		}
		if got := strings.Contains(help, exitCodeRule); got != answers {
			t.Errorf("%s: the rule is in the help: %v, want %v", command, got, answers)
		}
		if got := strings.Contains(help, "\n  1  "); got != answers {
			t.Errorf("%s: the help lists exit code 1: %v, want %v", command, got, answers)
		}
		if !answers && !strings.Contains(help, "never exits with code 1") {
			t.Errorf("%s: the help does not say that the command has no exit code 1", command)
		}
	}
}

// TestExitCodeRuleNamesTheManifestLimit: the help states the limit as text.
func TestExitCodeRuleNamesTheManifestLimit(t *testing.T) {
	if want := fmt.Sprintf("size limit of %d MiB", maxManifestBytes>>20); !strings.Contains(exitCodeRule, want) {
		t.Errorf("the exit code rule does not contain %q:\n%s", want, exitCodeRule)
	}
}
