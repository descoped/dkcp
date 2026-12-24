package sync_test

// One failing test for each defect the review confirmed. See
// docs/findings-inbox/sync-review.md for the evidence and the fixes.

import (
	"context"
	"strings"
	"testing"

	"github.com/descoped/dkcp/sync"
)

const rvDraft = "    discovery: {verification_status: declared, source: llm_inference, confidence: 0.6}\n    x-dkcp-review: draft\n"

// Finding R1. A unit without a hash has a size that its file does not have,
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

// Finding R1. The same unit is accepted: validated gets the date of today
// for content that is visibly not the content the manifest describes.
func TestReviewAcceptOfAnotherSize(t *testing.T) {
	root, _ := tree{"a.md": "other content\n"}.build(t)
	src := head + unit("a", "a.md", "    hints: {size_bytes: 2}\n    x-dkcp-review: scaffold\n")
	if _, err := acceptance(root, src, sync.AcceptOptions{Units: []string{"a"}}); err == nil {
		t.Error("a unit that declares 2 bytes was accepted over a file of 14")
	}
}

// Finding R2. The marker and the block of a draft are the last lines of a
// file without a final line break. Each can be deleted, both together
// cannot, and the acceptance fails.
func TestReviewAcceptAtTheEndOfAFile(t *testing.T) {
	root, _ := tree{"a.md": "a\n"}.build(t)
	src := strings.TrimSuffix(head+unit("a", "a.md", hash("a\n")+rvDraft), "\n")
	p, err := acceptance(root, src, sync.AcceptOptions{All: true})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Apply()
	if err != nil {
		t.Fatalf("a draft cannot be accepted: %v", err)
	}
	if strings.Contains(string(out), "discovery") || strings.HasSuffix(string(out), "\n") {
		t.Errorf("%s", out)
	}
}

// Finding R3. A file over the limit on one file is there. An acceptance
// refuses it with "there is no content to confirm".
func TestReviewAcceptOfALargeFile(t *testing.T) {
	root, _ := tree{"a.md": "123456789"}.build(t)
	opts := sync.AcceptOptions{Root: root, Now: now, Units: []string{"a"}}
	opts.Files.Hasher.MaxFileSize = 4
	_, err := sync.NewAcceptance(context.Background(), []byte(head+unit("a", "a.md", "    x-dkcp-review: scaffold\n")), opts)
	if err != nil && strings.Contains(refusals(t, err), "accept_content_missing") {
		t.Errorf("the file is there: %v", err)
	}
}
