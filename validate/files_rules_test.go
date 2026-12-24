package validate_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/validate"
)

func files(pairs ...string) map[string]string {
	m := map[string]string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		m[pairs[i]] = pairs[i+1]
	}
	return m
}

func fhit(name string, tr tree, src string) fileCase {
	return fileCase{name: name, tree: tr, src: src, hit: true}
}

func fmiss(name string, tr tree, src string) fileCase {
	return fileCase{name: name, tree: tr, src: src}
}

func (c fileCase) with(opts func(*validate.Options)) fileCase {
	c.opts = opts
	return c
}

// lock takes every permission from a file, and skips the test where that
// does not stop this user from reading it.
func lock(name string) func(t *testing.T, dir string) {
	return func(t *testing.T, dir string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.Chmod(p, 0); err != nil {
			t.Skip(err)
		}
		t.Cleanup(func() { os.Chmod(p, 0o755) })
		if f, err := os.Open(p); err == nil {
			f.Close()
			t.Skip("permissions do not stop this user")
		}
	}
}

// decomposed skips the test unless the file system finds a name written in
// one Unicode normal form under the other, as APFS and HFS+ do.
func decomposed(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(dir, "caf\u00e9.md")); err != nil {
		t.Skip("this file system compares names by their bytes, so the composed name is not found at all")
	}
}

var (
	aFile  = tree{files: files("a.md", "a\n")}
	docs   = tree{files: files("docs/a.md", "a\n", "docs/sub/b.md", "b\n")}
	docsOK = dirSHA(files("a.md", "a\n", "sub/b.md", "b\n"))
)

// upTree has a file x.md at the root and another in docs, and a link to a
// directory two levels down: "link/.." is the root as text and docs for the
// file system.
var upTree = tree{
	files:    files("x.md", "root\n", "docs/x.md", "docs\n", "docs/sub/b.md", "b\n"),
	symlinks: files("link", "docs/sub", "beside", "docs", "nowhere", "gone"),
}

var fileRules = []fileRule{
	{diag.PathNotFound, isWarning, []fileCase{
		fhit("nothing there", aFile, doc("", at("a", "b.md"))),
		fhit("directory missing", aFile, doc("", at("a", "docs/b.md"))),
		fhit("parent is a file", aFile, doc("", at("a", "a.md/b.md"))),
		fhit("link to nothing", tree{symlinks: files("link.md", "gone.md")}, doc("", at("a", "link.md"))),
		fhit("reported for every unit that names it", aFile, doc("", at("a", "a.md"), at("b", "b.md"), at("c", "b.md"))),
		fmiss("file", aFile, doc("", at("a", "a.md"))),
		fmiss("file under a directory", docs, doc("", at("a", "docs/sub/b.md"))),
		fmiss("directory", docs, doc("", at("a", "docs/"))),
		fmiss("up from a directory and back", upTree, doc("", at("a", "docs/../x.md"), at("b", "./x.md"), at("c", "docs/sub/../../x.md"))),
		fmiss("up from a name that does not exist has its own code", aFile, doc("", at("a", "missing/../a.md"))),
		fmiss("no path", aFile, head+"units:\n  - {id: a, intent: i, scope: global, audience: [agent]}\n"),
	}},
	{diag.PathIsDirectory, isWarning, []fileCase{
		fhit("no trailing slash, no hash", docs, doc("", at("a", "docs"))),
		fhit("nested", docs, doc("", at("a", "docs/sub"))),
		fmiss("trailing slash", docs, doc("", at("a", "docs/"))),
		fmiss("trailing slash and dot", docs, doc("", at("a", "docs/."))),
		fmiss("content_hash declared", docs, doc("", at("a", "docs", hash(docsOK)))),
		fmiss("the manifest's own directory", docs, doc("", at("a", "."))),
		fmiss("file", aFile, doc("", at("a", "a.md"))),
		fmiss("missing", aFile, doc("", at("a", "docs"))),
	}},
	{diag.PathNotDirectory, isWarning, []fileCase{
		fhit("trailing slash on a file", aFile, doc("", at("a", "a.md/"))),
		fhit("with a hash, which is still verified", aFile, doc("", at("a", "a.md/", hash(sha("a\n"))))),
		fmiss("file", aFile, doc("", at("a", "a.md"))),
		fmiss("directory", docs, doc("", at("a", "docs/"))),
	}},
	{diag.PathSymlink, isWarning, []fileCase{
		fhit("link to a file", tree{files: files("a.md", "a\n"), symlinks: files("link.md", "a.md")}, doc("", at("a", "link.md"))),
		fhit("link to a directory on the way", tree{files: files("docs/a.md", "a\n"), symlinks: files("d", "docs")}, doc("", at("a", "d/a.md"))),
		fhit("link to nothing", tree{symlinks: files("link.md", "gone.md")}, doc("", at("a", "link.md"))),
		fhit("followed: the hash of the target is verified", tree{files: files("a.md", "a\n"), symlinks: files("link.md", "a.md")},
			doc("", at("a", "link.md", hash(sha("a\n"))))),
		fmiss("file", aFile, doc("", at("a", "a.md"))),
		fmiss("link that leaves the root has its own code", tree{symlinks: files("out.md", "../outside.md")}, doc("", at("a", "out.md"))),
		fmiss("a link the path goes up from has its own code", upTree, doc("", at("a", "link/../x.md"))),
		fmiss("link inside a directory unit is not on the path", tree{files: files("docs/a.md", "a\n"), symlinks: files("docs/l.md", "a.md")}, doc("", at("a", "docs/"))),
	}},
	{diag.PathSymlinkEscapesRoot, isError, []fileCase{
		fhit("relative link out", tree{symlinks: files("out.md", "../outside.md")}, doc("", at("a", "out.md"))),
		fhit("directory link out, on the way", tree{symlinks: files("up", "..")}, doc("", at("a", "up/outside.md"))),
		fhit("directory link out that the path goes up from", tree{files: files("a.md", "a\n"), symlinks: files("up", "..")}, doc("", at("a", "up/../a.md"))),
		fhit("absolute link", tree{symlinks: files("abs.md", "/etc/hosts")}, doc("", at("a", "abs.md"))),
		fmiss("link that stays inside", tree{files: files("a.md", "a\n"), symlinks: files("link.md", "a.md")}, doc("", at("a", "link.md"))),
		fmiss("link out and back in", tree{files: files("docs/a.md", "a\n"), symlinks: files("docs/l.md", "../docs/a.md")}, doc("", at("a", "docs/l.md"))),
	}},
	{diag.PathNotRegular, isError, []fileCase{
		fhit("named pipe", tree{setup: func(t *testing.T, dir string) { makePipe(t, filepath.Join(dir, "pipe")) }}, doc("", at("a", "pipe"))),
		fhit("named pipe with a hash", tree{setup: func(t *testing.T, dir string) { makePipe(t, filepath.Join(dir, "pipe")) }},
			doc("", at("a", "pipe", hash(sha(""))))),
		fmiss("file", aFile, doc("", at("a", "a.md"))),
		fmiss("directory", docs, doc("", at("a", "docs/"))),
	}},
	{diag.PathUnreadable, isWarning, []fileCase{
		fhit("file without permission", tree{files: files("a.md", "a\n"), setup: lock("a.md")}, doc("", at("a", "a.md"))),
		fhit("under a directory without permission", tree{files: files("docs/a.md", "a\n"), setup: lock("docs")}, doc("", at("a", "docs/a.md"))),
		fmiss("file", aFile, doc("", at("a", "a.md"))),
		fmiss("missing", aFile, doc("", at("a", "b.md"))),
	}},
	{diag.PathCaseMismatch, isWarning, []fileCase{
		fhit("file name", tree{files: files("README.md", "r\n")}, doc("", at("a", "readme.md"))),
		fhit("directory name", tree{files: files("Docs/a.md", "a\n")}, doc("", at("a", "docs/a.md"))),
		fhit("beyond ASCII", tree{files: files("BL\u00c5B\u00c6R.md", "b\n")}, doc("", at("a", "bl\u00e5b\u00e6r.md"))),
		fhit("the directory itself", tree{files: files("Docs/a.md", "a\n")}, doc("", at("a", "docs/"))),
		fmiss("exact", tree{files: files("README.md", "r\n")}, doc("", at("a", "README.md"))),
		fmiss("another name", tree{files: files("README.md", "r\n")}, doc("", at("a", "read-me.md"))),
		fmiss("full case folding is not applied", tree{files: files("STRASSE.md", "s\n")}, doc("", at("a", "stra\u00dfe.md"))),
	}},
	{diag.PathNameMismatch, isWarning, []fileCase{
		fhit("composed name for a decomposed one", tree{files: files("cafe\u0301.md", "c\n"), setup: decomposed}, doc("", at("a", "caf\u00e9.md"))),
		fmiss("the name as stored", tree{files: files("cafe\u0301.md", "c\n")}, doc("", at("a", "cafe\u0301.md"))),
		fmiss("case has its own code", tree{files: files("README.md", "r\n")}, doc("", at("a", "readme.md"))),
	}},
	{diag.PathAmbiguous, isWarning, []fileCase{
		fhit("up from a link to a directory", upTree, doc("", at("a", "link/../x.md"))),
		fhit("up from a link, as a directory unit", upTree, doc("", at("a", "link/.."))),
		fhit("up from a link whose target is beside it", upTree, doc("", at("a", "beside/../x.md"))),
		fhit("up from a link to nothing", upTree, doc("", at("a", "nowhere/../x.md"))),
		fhit("up from a name that does not exist", upTree, doc("", at("a", "missing/../x.md"))),
		fhit("up from below a name that does not exist", upTree, doc("", at("a", "missing/more/../../x.md"))),
		fhit("up from a file", upTree, doc("", at("a", "x.md/../x.md"))),
		fhit("the second of two", upTree, doc("", at("a", "docs/../link/../x.md"))),
		fmiss("up from a directory", upTree, doc("", at("a", "docs/../x.md"))),
		fmiss("up twice from directories", upTree, doc("", at("a", "docs/sub/../../x.md"), at("b", "docs/sub/.."), at("c", "docs/sub/../"))),
		fmiss("up from a directory below a link", upTree, doc("", at("a", "beside/sub/../x.md"))),
		fmiss("through a link without going up", upTree, doc("", at("a", "link/b.md"))),
		fmiss("a link that leaves the root has its own code", tree{files: files("a.md", "a\n"), symlinks: files("up", "..")}, doc("", at("a", "up/../a.md"))),
		fmiss("a name in another letter case has its own code", tree{files: files("Docs/a.md", "a\n", "a.md", "a\n")}, doc("", at("a", "docs/../a.md"))),
		fmiss("no dot segment", upTree, doc("", at("a", "x.md"), at("b", "./docs//x.md"))),
	}},
	{diag.PathNotPortable, isWarning, []fileCase{
		fhit("question mark", aFile, doc("", at("a", "what?.md"))),
		fhit("colon after the first segment", aFile, doc("", at("a", "docs/a:b.md"))),
		fhit("device name", aFile, doc("", at("a", "aux"))),
		fhit("device name with an extension", aFile, doc("", at("a", "docs/NUL.md"))),
		fhit("serial port", aFile, doc("", at("a", "com1.txt"))),
		fhit("trailing dot", aFile, doc("", at("a", "docs./a.md"))),
		fhit("trailing space", aFile, doc("", at("a", "a.md "))),
		fhit("the file exists here", tree{files: files("docs/what.md", "w\n", "docs/nul.md", "n\n")}, doc("", at("a", "docs/nul.md"))),
		fhit("a segment that .. takes back", aFile, doc("", at("a", "aux/../a.md"))),
		fmiss("plain", aFile, doc("", at("a", "a.md"))),
		fmiss("device name inside a longer name", aFile, doc("", at("a", "console.md"), at("b", "com10.md"), at("c", "nulls/aux-1.md"))),
		fmiss("dot file and inner dots and spaces", aFile, doc("", at("a", ".config/a b.c.md"))),
	}},
	{diag.DuplicateUnitPath, isWarning, []fileCase{
		fhit("same text", aFile, doc("", at("a", "a.md"), at("b", "a.md"))),
		fhit("same after cleaning", upTree, doc("", at("a", "x.md"), at("b", "./docs/..//x.md"))),
		fhit("same after cleaning, in a directory", upTree, doc("", at("a", "docs/x.md"), at("b", "docs/sub/../x.md"))),
		fhit("directory with and without the slash", docs, doc("", at("a", "docs/"), at("b", "docs"))),
		fhit("a file that does not exist", aFile, doc("", at("a", "b.md"), at("b", "b.md"))),
		fhit("hard link", tree{files: files("a.md", "a\n"), hardlinks: files("b.md", "a.md")}, doc("", at("a", "a.md"), at("b", "b.md"))),
		fhit("symbolic link", tree{files: files("a.md", "a\n"), symlinks: files("b.md", "a.md")}, doc("", at("a", "a.md"), at("b", "b.md"))),
		fmiss("two files", tree{files: files("a.md", "a\n", "b.md", "a\n")}, doc("", at("a", "a.md"), at("b", "b.md"))),
		fmiss("a directory and a file in it", docs, doc("", at("a", "docs/"), at("b", "docs/a.md"))),
		fmiss("one unit", aFile, doc("", at("a", "a.md"))),
		// As text link/../x.md is x.md; the file system opens docs/x.md.
		// Neither is claimed.
		fmiss("a path that goes up from a link is not compared", upTree, doc("", at("a", "x.md"), at("b", "docs/x.md"), at("c", "link/../x.md"))),
	}},
	{diag.ContentHashMismatch, isError, []fileCase{
		fhit("file", aFile, doc("", at("a", "a.md", hash(sha("b\n"))))),
		fhit("directory", docs, doc("", at("a", "docs/", hash(sha("a\n"))))),
		fhit("line endings changed", tree{files: files("a.md", "a\r\nb\r\n")}, doc("", at("a", "a.md", hash(sha("a\nb\n"))))),
		fhit("the second of two units for one file", aFile, doc("", at("a", "a.md", hash(sha("a\n"))), at("b", "a.md", hash(sha("b\n"))))),
		fhit("sha512 of the wrong content", aFile, doc("", at("a", "a.md", "content_hash: {algorithm: sha512, value: "+strings.Repeat("0", 128)+"}"))),
		fmiss("file", aFile, doc("", at("a", "a.md", hash(sha("a\n"))))),
		fmiss("upper-case hexadecimal", aFile, doc("", at("a", "a.md", hash(strings.ToUpper(sha("a\n")))))),
		fmiss("directory", docs, doc("", at("a", "docs/", hash(docsOK)))),
		fmiss("directory without the slash", docs, doc("", at("a", "docs", hash(docsOK)))),
		fmiss("empty file", tree{files: files("e.md", "")}, doc("", at("a", "e.md", hash(sha(""))))),
		fmiss("no hash", aFile, doc("", at("a", "a.md"))),
		fmiss("a missing file is not a mismatch", aFile, doc("", at("a", "b.md", hash(sha("a\n"))))),
	}},
	{diag.UnitNamesManifest, isWarning, []fileCase{
		fhit("the manifest", aFile, doc("", at("a", "knowledge.yaml"))),
		fhit("the manifest with ./", aFile, doc("", at("a", "./knowledge.yaml"))),
		fhit("a link to the manifest", tree{files: files("a.md", "a\n"), symlinks: files("link.md", "knowledge.yaml")}, doc("", at("a", "link.md"))),
		fhit("the signature file", tree{files: files("knowledge.yaml.sig", envelope("k1"))}, doc(signed, at("a", "knowledge.yaml.sig"))),
		fmiss("a declared hash is an error of its own", aFile, doc("", at("a", "knowledge.yaml", hash(sha("x"))))),
		fmiss("another file", aFile, doc("", at("a", "a.md"))),
	}},
	{diag.HashCoversManifest, isError, []fileCase{
		fhit("the manifest's directory", aFile, doc("", at("a", ".", hash(sha("x"))))),
		fhit("the manifest itself", aFile, doc("", at("a", "knowledge.yaml", hash(sha("x"))))),
		fhit("the signature file", tree{files: files("knowledge.yaml.sig", envelope("k1"))}, doc(signed, at("a", "knowledge.yaml.sig", hash(sha("x"))))),
		fhit("a manifest under another name", aFile, doc("", at("a", "./", hash(sha("x"))))).with(func(o *validate.Options) {
			o.ManifestPath = "a.md"
		}),
		fmiss("a directory beside the manifest", docs, doc("", at("a", "docs/", hash(docsOK)))),
		fmiss("the manifest's directory without a hash", aFile, doc("", at("a", "."))),
		fmiss("the manifest itself without a hash", aFile, doc("", at("a", "knowledge.yaml"))),
	}},
	{diag.ContentHashNotVerified, isError, []fileCase{
		fhit("missing file", aFile, doc("", at("a", "b.md", hash(sha("a\n"))))),
		fhit("value of the wrong length", aFile, doc("", at("a", "a.md", hash(sha("a\n")+"0")))),
		fhit("name in another letter case", tree{files: files("README.md", "r\n")}, doc("", at("a", "readme.md", hash(sha("r\n"))))),
		fhit("path that is not portable", aFile, doc("", at("a", "what?.md", hash(sha("a\n"))))),
		fhit("link that leaves the root", tree{symlinks: files("out.md", "../outside.md")}, doc("", at("a", "out.md", hash(sha("a\n"))))),
		// The digest of each of the two files the path can name.
		fhit("path that goes up from a link, hash of the file beside the target", upTree, doc("", at("a", "link/../x.md", hash(sha("docs\n"))))),
		fhit("path that goes up from a link, hash of the file beside the link", upTree, doc("", at("a", "link/../x.md", hash(sha("root\n"))))),
		fhit("path that goes up from a name that does not exist", upTree, doc("", at("a", "missing/../x.md", hash(sha("root\n"))))),
		fhit("file over the limit for one unit", aFile, doc("", at("a", "a.md", hash(sha("a\n"))))).with(func(o *validate.Options) {
			o.Files.Hasher = integrity.Hasher{MaxFileSize: 1}
		}),
		fhit("directory with too many entries", docs, doc("", at("a", "docs/", hash(docsOK)))).with(func(o *validate.Options) {
			o.Files.Hasher = integrity.Hasher{MaxEntries: 2}
		}),
		fhit("unreadable file inside a directory", tree{files: files("docs/a.md", "a\n", "docs/b.md", "b\n"), setup: lock("docs/b.md")},
			doc("", at("a", "docs/", hash(sha("x"))))),
		fmiss("verified", aFile, doc("", at("a", "a.md", hash(sha("a\n"))))),
		fmiss("mismatch has its own code", aFile, doc("", at("a", "a.md", hash(sha("b\n"))))),
		fmiss("missing file without a hash", aFile, doc("", at("a", "b.md"))),
		fmiss("a hash the static rules refuse is reported there", aFile, doc("", at("a", "b.md", "content_hash: {algorithm: md5, value: abc}"))),
	}},
	{diag.HashCoversVCSMetadata, isWarning, []fileCase{
		fhit("git", tree{files: files("repo/.git/HEAD", "ref\n", "repo/a.md", "a\n")}, doc("", at("a", "repo/", hash(sha("x"))))),
		fhit("git worktree file", tree{files: files("repo/.git", "gitdir: x\n", "repo/a.md", "a\n")}, doc("", at("a", "repo/", hash(sha("x"))))),
		fhit("mercurial", tree{files: files("repo/.hg/store", "s\n")}, doc("", at("a", "repo/", hash(sha("x"))))),
		fhit("subversion", tree{files: files("repo/.svn/wc.db", "s\n")}, doc("", at("a", "repo/", hash(sha("x"))))),
		fhit("reported also when the hash matches", tree{files: files("repo/.git", "g\n")}, doc("", at("a", "repo/", hash(dirSHA(files(".git", "g\n")))))),
		fmiss("no metadata", docs, doc("", at("a", "docs/", hash(docsOK)))),
		fmiss("no hash", tree{files: files("repo/.git/HEAD", "ref\n")}, doc("", at("a", "repo/"))),
		fmiss("a file unit", tree{files: files("repo/.git/HEAD", "ref\n", "repo/a.md", "a\n")}, doc("", at("a", "repo/a.md", hash(sha("a\n"))))),
	}},
	{diag.SizeBytesMismatch, isWarning, []fileCase{
		fhit("larger", aFile, doc("", at("a", "a.md", "hints: {size_bytes: 3}"))),
		fhit("zero", aFile, doc("", at("a", "a.md", "hints: {size_bytes: 0}"))),
		fmiss("equal", aFile, doc("", at("a", "a.md", "hints: {size_bytes: 2}"))),
		fmiss("not declared", aFile, doc("", at("a", "a.md", "hints: {token_estimate: 900}"))),
		fmiss("directory", docs, doc("", at("a", "docs/", "hints: {size_bytes: 1}"))),
		fmiss("missing file", aFile, doc("", at("a", "b.md", "hints: {size_bytes: 1}"))),
	}},
	{diag.SignatureFileMissing, isWarning, []fileCase{
		fhit("declared, no file", aFile, doc(signed, at("a", "a.md"))),
		fhit("enabled with no method", aFile, doc("trust: {content_integrity: {signing: {enabled: true}}}", at("a", "a.md"))),
		fmiss("file present", tree{files: files("a.md", "a\n", "knowledge.yaml.sig", envelope("k1"))}, doc(signed, at("a", "a.md"))),
		fmiss("not declared", aFile, doc("", at("a", "a.md"))),
		fmiss("not enabled", aFile, doc("trust: {content_integrity: {signing: {enabled: false, method: jws}}}", at("a", "a.md"))),
		fmiss("http_signature leaves no file", aFile, doc("trust: {content_integrity: {signing: {enabled: true, method: http_signature}}}", at("a", "a.md"))),
		fmiss("the signature of another manifest", tree{files: files("a.md", "a\n", "other.yaml.sig", envelope("k1"))}, doc(signed, at("a", "a.md"))).with(func(o *validate.Options) {
			o.ManifestPath = "other.yaml"
		}),
	}},
	{diag.SignatureNotDeclared, isWarning, []fileCase{
		fhit("no trust block", tree{files: files("a.md", "a\n", "knowledge.yaml.sig", envelope("k1"))}, doc("", at("a", "a.md"))),
		fhit("not enabled", tree{files: files("a.md", "a\n", "knowledge.yaml.sig", envelope("k1"))},
			doc("trust: {content_integrity: {signing: {enabled: false, method: jws}}}", at("a", "a.md"))),
		fhit("another method", tree{files: files("a.md", "a\n", "knowledge.yaml.sig", envelope("k1"))},
			doc("trust: {content_integrity: {signing: {enabled: true, method: http_signature}}}", at("a", "a.md"))),
		fmiss("declared", tree{files: files("a.md", "a\n", "knowledge.yaml.sig", envelope("k1"))}, doc(signed, at("a", "a.md"))),
		fmiss("no file", aFile, doc("", at("a", "a.md"))),
		fmiss("a file that is no envelope has its own code", tree{files: files("a.md", "a\n", "knowledge.yaml.sig/x", "")}, doc("", at("a", "a.md"))),
	}},
	{diag.SignatureEnvelopeMalformed, isError, []fileCase{
		fhit("not JSON", tree{files: files("knowledge.yaml.sig", "key_id: k1\n")}, doc(signed, at("a", "a.md"))),
		fhit("empty", tree{files: files("knowledge.yaml.sig", "")}, doc(signed, at("a", "a.md"))),
		fhit("member missing", tree{files: files("knowledge.yaml.sig", `{"key_id":"k1","algorithm":"EdDSA"}`)}, doc(signed, at("a", "a.md"))),
		fhit("too large", tree{files: files("knowledge.yaml.sig", envelope("k1")+strings.Repeat(" ", 1<<16))}, doc(signed, at("a", "a.md"))),
		fhit("a directory", tree{files: files("knowledge.yaml.sig/x", "")}, doc(signed, at("a", "a.md"))),
		fhit("not declared either", tree{files: files("knowledge.yaml.sig", "{}")}, doc("", at("a", "a.md"))),
		fhit("named pipe", tree{setup: func(t *testing.T, dir string) { makePipe(t, filepath.Join(dir, "knowledge.yaml.sig")) }}, doc(signed, at("a", "a.md"))),
		fmiss("well formed", tree{files: files("a.md", "a\n", "knowledge.yaml.sig", envelope("k1"))}, doc(signed, at("a", "a.md"))),
		fmiss("well formed, surrounded by whitespace", tree{files: files("knowledge.yaml.sig", "\n "+envelope("k1")+"\n")}, doc(signed, at("a", "a.md"))),
		fmiss("no file", aFile, doc(signed, at("a", "a.md"))),
	}},
	{diag.SignatureKeyIDMismatch, isWarning, []fileCase{
		fhit("another key id", tree{files: files("knowledge.yaml.sig", envelope("k2"))}, doc(signed, at("a", "a.md"))),
		fmiss("the same key id", tree{files: files("knowledge.yaml.sig", envelope("k1"))}, doc(signed, at("a", "a.md"))),
		fmiss("carried by an additional signature", tree{files: files("knowledge.yaml.sig",
			`{"key_id":"k2","algorithm":"EdDSA","public_key":"AAAA","signature":"AAAA","additional_signatures":[`+envelope("k1")+`]}`)},
			doc(signed, at("a", "a.md"))),
		fmiss("no key id declared", tree{files: files("knowledge.yaml.sig", envelope("k2"))},
			doc("trust: {content_integrity: {signing: {enabled: true, method: jws}}}", at("a", "a.md"))),
		fmiss("malformed envelope has its own code", tree{files: files("knowledge.yaml.sig", "{}")}, doc(signed, at("a", "a.md"))),
	}},
	{diag.RootUnusable, isError, []fileCase{
		fhit("manifest path leaves the root", aFile, doc("", at("a", "a.md"))).with(func(o *validate.Options) { o.ManifestPath = "../knowledge.yaml" }),
		fhit("manifest path is absolute", aFile, doc("", at("a", "a.md"))).with(func(o *validate.Options) { o.ManifestPath = "/knowledge.yaml" }),
		fhit("manifest path is a directory", aFile, doc("", at("a", "a.md"))).with(func(o *validate.Options) { o.ManifestPath = "docs/" }),
		fhit("manifest path has a .. segment", docs, doc("", at("a", "a.md"))).with(func(o *validate.Options) { o.ManifestPath = "docs/../knowledge.yaml" }),
		fhit("the manifest is a link that leaves the root", tree{files: files("a.md", "a\n"), symlinks: files("kcp.yaml", "../outside.yaml")}, doc("", at("a", "a.md"))).with(func(o *validate.Options) { o.ManifestPath = "kcp.yaml" }),
		fhit("manifest path is not portable", aFile, doc("", at("a", "a.md"))).with(func(o *validate.Options) { o.ManifestPath = "nul.yaml" }),
		fhit("the manifest's directory does not exist", aFile, doc("", at("a", "a.md"))).with(func(o *validate.Options) { o.ManifestPath = "docs/knowledge.yaml" }),
		fhit("the manifest's directory is a file", aFile, doc("", at("a", "a.md"))).with(func(o *validate.Options) { o.ManifestPath = "a.md/knowledge.yaml" }),
		fhit("closed root", aFile, doc("", at("a", "a.md"))).with(func(o *validate.Options) { o.Root.Close() }),
		fmiss("defaults", aFile, doc("", at("a", "a.md"))),
		fmiss("manifest under another name", aFile, doc("", at("a", "a.md"))).with(func(o *validate.Options) { o.ManifestPath = "./kcp.yaml" }),
		fmiss("the manifest is a link inside the root", tree{files: files("a.md", "a\n"), symlinks: files("kcp.yaml", "knowledge.yaml")}, doc("", at("a", "a.md"))).with(func(o *validate.Options) { o.ManifestPath = "kcp.yaml" }),
		fmiss("manifest in a directory", docs, doc("", at("a", "a.md"))).with(func(o *validate.Options) { o.ManifestPath = "docs/knowledge.yaml" }),
	}},
	{diag.FileChecksSkipped, isInfo, []fileCase{
		fhit("limit on entries", tree{files: files("a.md", "a\n", "b.md", "b\n")}, doc("", at("a", "a.md"), at("b", "b.md"))).with(func(o *validate.Options) {
			o.Files.MaxEntries = 1
		}),
		fhit("limit on directory entries", tree{files: files("a.md", "a\n", "b.md", "b\n")}, doc("", at("a", "a.md"))).with(func(o *validate.Options) {
			o.Files.MaxDirEntries = 1
		}),
		fhit("limit on bytes hashed", tree{files: files("a.md", "a\n", "b.md", "b\n")},
			doc("", at("a", "a.md", hash(sha("a\n"))), at("b", "b.md", hash(sha("b\n"))))).with(func(o *validate.Options) {
			o.Files.MaxHashBytes = 2
		}),
		fmiss("everything checked", aFile, doc("", at("a", "a.md", hash(sha("a\n"))))),
		fmiss("a limit that is not reached", aFile, doc("", at("a", "a.md", hash(sha("a\n"))))).with(func(o *validate.Options) {
			o.Files = validate.FileLimits{MaxEntries: 1, MaxDirEntries: 2, MaxHashBytes: 2}
		}),
		fmiss("a limit of one unit is an error, not this notice", aFile, doc("", at("a", "a.md", hash(sha("a\n"))))).with(func(o *validate.Options) {
			o.Files.Hasher = integrity.Hasher{MaxFileSize: 1}
		}),
	}},
}
