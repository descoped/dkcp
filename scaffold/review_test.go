package scaffold_test

// One failing test for each defect the review confirmed. See
// docs/findings-inbox/sync-review.md for the evidence and the fixes.

import (
	"context"
	"strings"
	"testing"

	"github.com/descoped/dkcp/document"
	"github.com/descoped/dkcp/manifest"
	"github.com/descoped/dkcp/scaffold"
)

func rvIntent(t *testing.T, content string) string {
	t.Helper()
	root := tree{"a.md": content}.build(t)
	made, err := scaffold.Build(context.Background(), scaffold.Options{Root: root, Project: "p", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	m, _ := manifest.Parse(made.Manifest, document.Limits{})
	return m.Units.Value()[0].Intent.Value()
}

// Finding R10. A byte order mark hides the first heading, and the second one
// becomes the question.
func TestReviewByteOrderMark(t *testing.T) {
	if got := rvIntent(t, "\ufeff# Billing\n\n## Install\n"); got != "What does Billing cover?" {
		t.Errorf("the intent is %q", got)
	}
}

// Finding R11. The first MiB of a file is read. When it ends inside a
// character the text is taken for no text, and the heading is lost.
func TestReviewLargeFileCutInACharacter(t *testing.T) {
	for _, pad := range []int{0, 1} {
		content := "# Billing\n\n" + strings.Repeat("a", pad) + strings.Repeat("é", 1<<19)
		if got := rvIntent(t, content); got != "What does Billing cover?" {
			t.Errorf("with %d bytes more: the intent is %q", pad, got)
		}
	}
}

// Finding R12. A heading without a letter or a digit gives an intent that
// asks nothing. CL17 names the path when there is no useful heading.
func TestReviewHeadingWithoutAWord(t *testing.T) {
	for _, heading := range []string{"...", "?", ":", "How to ..."} {
		if got := rvIntent(t, "# "+heading+"\n"); got != "What does a.md contain?" {
			t.Errorf("%q: the intent is %q", heading, got)
		}
	}
}

// Finding R13. A directory called knowledge.yaml is not a manifest, and the
// documents beside it are left out as if it were.
func TestReviewDirectoryNamedAsTheManifest(t *testing.T) {
	root := tree{"docs/a.md": "# a\n", "docs/knowledge.yaml/b.md": "# b\n"}.build(t)
	if files, skipped := scan(t, root, scaffold.ScanOptions{}); !strings.Contains(files, "docs/a.md") {
		t.Errorf("files %q, skipped %q", files, skipped)
	}
}

// Finding R14. A nil context is context.Background() for sync, drift and
// validate, and a panic here.
func TestReviewNilContext(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("a panic: %v", r)
		}
	}()
	root := tree{"a.md": "# a\n"}.build(t)
	var none context.Context
	if _, err := scaffold.Scan(none, root, scaffold.ScanOptions{}); err != nil {
		t.Error(err)
	}
}
