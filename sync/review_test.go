package sync_test

// One test for each defect the review confirmed. See
// docs/findings-inbox/sync-review.md for the evidence and the fixes.

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/integrity"
	"github.com/descoped/dkcp/sync"
	"github.com/descoped/dkcp/validate"
)

const rvDraft = "    discovery: {verification_status: declared, source: llm_inference, confidence: 0.6}\n    x-dkcp-review: draft\n"

// Finding R5. A unit without a hash has a size that its file does not have,
// so the content changed after the size was written. A sync writes the new
// size and a hash of the new content, and no marker. Nothing in the result
// says that the content was changed after it was confirmed.
func TestReviewSizeShowsTheChange(t *testing.T) {
	root, _ := tree{"a.md": "other content\n"}.build(t)
	src := head + unit("a", "a.md", "    hints: {size_bytes: 2, token_estimate: 1, token_estimate_method: estimated}\n")
	for name, policy := range map[string]sync.HashPolicy{"all": sync.HashAll, "existing": sync.HashExisting} {
		out := apply(t, plan(t, root, src, sync.Options{Hashes: policy}))
		if marker, _ := sync.Marker(&parse(t, out).Units.Value()[0]); marker != sync.ReviewChanged {
			t.Errorf("%s: the size went from 2 to 14 and the marker is %q", name, marker)
		}
	}
}

// Finding R5. The same unit is accepted: validated gets the date of today
// for content that is visibly not the content the manifest describes.
func TestReviewAcceptOfAnotherSize(t *testing.T) {
	root, _ := tree{"a.md": "other content\n"}.build(t)
	src := head + unit("a", "a.md", "    hints: {size_bytes: 2}\n    x-dkcp-review: scaffold\n")
	if _, err := acceptance(root, src, sync.AcceptOptions{Units: []string{"a"}}); err == nil {
		t.Error("a unit that declares 2 bytes was accepted over a file of 14")
	}
}

// Finding R6. The marker and the block of a draft are the last two fields of
// a unit in flow style, or the last lines of a file without a final line
// break. Each can be deleted, both together cannot, and the acceptance fails.
func TestReviewAcceptOfADraft(t *testing.T) {
	root, _ := tree{"a.md": "a\n"}.build(t)
	flow := "{id: a, path: a.md, intent: i, scope: global, audience: [agent], validated: \"2026-01-01\""
	draft := ", discovery: {verification_status: declared, source: llm_inference, confidence: 0.6}, x-dkcp-review: draft"
	for name, src := range map[string]string{
		"flow style":            head + "  - " + flow + draft + "}\n",
		"no final line break":   strings.TrimSuffix(head+unit("a", "a.md", hash("a\n")+rvDraft), "\n"),
		"no break, CRLF breaks": strings.ReplaceAll(strings.TrimSuffix(head+unit("a", "a.md", hash("a\n")+rvDraft), "\n"), "\n", "\r\n"),
	} {
		p, err := acceptance(root, src, sync.AcceptOptions{All: true})
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.Apply()
		if err != nil {
			t.Errorf("%s: a draft cannot be accepted: %v", name, err)
			continue
		}
		if strings.Contains(string(out), "discovery") || strings.HasSuffix(string(out), "\n") != strings.HasSuffix(src, "\n") {
			t.Errorf("%s: %s", name, out)
		}
	}
}

// Finding R7. A file over the limit on one file is there. An acceptance
// refuses it with "there is no content to confirm".
func TestReviewAcceptOfALargeFile(t *testing.T) {
	root, _ := tree{"a.md": "123456789"}.build(t)
	opts := sync.AcceptOptions{Root: root, Now: now, Units: []string{"a"}}
	opts.Files.Hasher.MaxFileSize = 4
	_, err := sync.NewAcceptance(context.Background(), []byte(head+unit("a", "a.md", "    x-dkcp-review: scaffold\n")), opts)
	if got := refusals(t, err); strings.Contains(got, "accept_content_missing") || !strings.Contains(got, "file_checks_skipped") {
		t.Errorf("the file is there, and was not read: %v", err)
	}
}

// Finding R4. A plan says which units it did not compare, whether a limit of
// the run or of one unit is the reason, and tells the two apart.
func TestReviewPlanComplete(t *testing.T) {
	root, _ := tree{"a.md": "123456789", "b.md": "12"}.build(t)
	src := head + unit("a", "a.md", "") + unit("b", "b.md", "") + unit("c", "gone.md", "")
	for name, c := range map[string]struct {
		files   validate.FileLimits
		unread  []int
		limited bool
	}{
		"room for all":          {unread: nil},
		"one file is too large": {files: validate.FileLimits{Hasher: integrity.Hasher{MaxFileSize: 4}}, unread: []int{0}},
		"the budget is spent":   {files: validate.FileLimits{MaxHashBytes: 4}, unread: []int{0, 1}, limited: true},
	} {
		p := plan(t, root, src, sync.Options{Files: c.files})
		if !slices.Equal(p.Unread(), c.unread) || p.Complete() != (c.unread == nil) || p.Limited() != c.limited {
			t.Errorf("%s: unread %v, complete %v, limited %v", name, p.Unread(), p.Complete(), p.Limited())
		}
		if diag.Has(p.Diagnostics(), diag.FileChecksSkipped) == p.Complete() {
			t.Errorf("%s: %v", name, p.Diagnostics())
		}
	}
}

// A plan is not settled when a declared value that is not true was left: the
// run must not say "in sync" about it.
func TestReviewPlanSettled(t *testing.T) {
	root, _ := tree{"a.md": "a\n"}.build(t)
	for name, c := range map[string]struct {
		extra   string
		path    string
		settled bool
	}{
		"a true hash":                       {hash("a\n"), "a.md", true},
		"a hash that is brought up to date": {hash("b\n"), "a.md", true},
		"an unknown marker over a change":   {hash("b\n") + "    x-dkcp-review: odd\n", "a.md", false},
		"an unknown marker, no change":      {hash("a\n") + "    x-dkcp-review: odd\n", "a.md", true},
		"a size that cannot be edited":      {hash("a\n") + "    hints: {size_bytes: &n 3}\n", "a.md", false},
		"the hash of a file that is gone":   {hash("a\n"), "gone.md", false},
		"a file that is gone, no hash":      {"", "gone.md", true},
	} {
		// The list is cut to its minimum: the answer does not depend on it.
		p := plan(t, root, head+unit("a", c.path, c.extra), sync.Options{MaxDiagnostics: diag.MinLimit})
		if p.Settled() != c.settled {
			t.Errorf("%s: settled %v\n%v", name, p.Settled(), p.Diagnostics())
		}
	}
	// A hash that was not compared is not known to be wrong.
	small := validate.FileLimits{Hasher: integrity.Hasher{MaxFileSize: 1}}
	if p := plan(t, root, head+unit("a", "a.md", hash("b\n")), sync.Options{Files: small}); !p.Settled() || p.Complete() {
		t.Errorf("not read: settled %v, complete %v\n%v", p.Settled(), p.Complete(), p.Diagnostics())
	}
}

// Rule: with the digest of what the person read, a unit is accepted only
// while its content has that digest, also when the manifest was brought up to
// date in between.
func TestAcceptDigest(t *testing.T) {
	root, _ := tree{"a.md": "new\n", "d/x.md": "x\n"}.build(t)
	digest := func(alg integrity.Algorithm, content string) integrity.Digest {
		d, err := integrity.Sum(alg, []byte(content))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	upper := digest(integrity.SHA256, "new\n")
	upper.Value = strings.ToUpper(upper.Value)
	synced := head + unit("a", "a.md", hash("new\n")+"    x-dkcp-review: changed\n")
	bare := head + unit("a", "a.md", "    x-dkcp-review: draft\n")
	for name, c := range map[string]struct {
		src  string
		read integrity.Digest
		want string
	}{
		"what was read":                {synced, digest(integrity.SHA256, "new\n"), ""},
		"what was read, in upper case": {synced, upper, ""},
		"what was read, no hash":       {bare, digest(integrity.SHA256, "new\n"), ""},
		"an older version":             {synced, digest(integrity.SHA256, "old\n"), "accept_digest_mismatch"},
		"an older version, no hash":    {bare, digest(integrity.SHA256, "old\n"), "accept_digest_mismatch"},
		"another algorithm":            {synced, digest(integrity.SHA512, "new\n"), "accept_digest_mismatch"},
		// A directory that is not declared as one gets no digest (SY2).
		"content without a digest": {head + unit("a", "d", ""), digest(integrity.SHA256, "new\n"), "accept_digest_mismatch"},
	} {
		_, err := acceptance(root, c.src, sync.AcceptOptions{Units: []string{"a"}, Digest: c.read})
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(refusals(t, err), c.want)) {
			t.Errorf("%s: %v", name, err)
		}
		// The three reasons have one code, and the message tells them apart.
		if says := map[string]string{"another algorithm": "is a sha512 digest", "content without a digest": "has no digest"}[name]; err != nil && !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	p := plan(t, root, bare, sync.Options{})
	if p.Digest(0) != digest(integrity.SHA256, "new\n") || !p.Digest(1).IsZero() || !p.Digest(-1).IsZero() {
		t.Errorf("digests %v %v", p.Digest(0), p.Digest(1))
	}
}
