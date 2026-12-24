package sync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/descoped/dkcp/diag"
	"github.com/descoped/dkcp/yamledit"
)

// Rule: the result is read and validated again. A result that is not the
// manifest the plan describes, or that the validator refuses, is an error
// and no bytes. NewPlan makes no such plan, so the plan is changed here.
func TestResultIsCheckedAgain(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.md"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	src := "kcp_version: \"0.34\"\nproject: p\nunits:\n  - id: a\n    path: a.md\n    intent: i\n    scope: global\n    audience: [agent]\n"
	key := func(keys ...string) yamledit.Path {
		var p yamledit.Path
		for _, k := range keys {
			p = append(p, yamledit.Key(k))
		}
		return p
	}
	for _, tt := range []struct {
		name  string
		spoil func(p *Plan)
		code  diag.Code
		cause diag.Code
	}{
		{"as planned", func(*Plan) {}, "", ""},
		{"an edit the plan does not list", func(p *Plan) {
			p.edits = append(p.edits, yamledit.Set(key("language"), yamledit.String("en")))
		}, diag.SyncResultInvalid, ""},
		{"a change without an edit", func(p *Plan) { p.edits = p.edits[:len(p.edits)-1] }, diag.SyncResultInvalid, ""},
		{"another value than listed", func(p *Plan) {
			p.edits[len(p.edits)-1] = yamledit.Set(key("updated"), yamledit.String("2020-01-01"))
		}, diag.SyncResultInvalid, ""},
		{"a result the validator refuses", func(p *Plan) {
			p.edits = append(p.edits, yamledit.Set(append(key("units"), yamledit.Index(0), yamledit.Key("path")), yamledit.String("../a.md")))
		}, diag.SyncResultInvalid, diag.PathEscapesRoot},
		{"edits that contradict each other", func(p *Plan) { p.edits = append(p.edits, p.edits...) }, diag.SyncNotEditable, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p, err := NewPlan(context.Background(), []byte(src), Options{Root: root, Now: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)})
			if err != nil {
				t.Fatal(err)
			}
			tt.spoil(p)
			out, err := p.Apply()
			var e *Error
			if errors.As(err, &e); tt.code == "" {
				if err != nil || out == nil {
					t.Fatalf("%q, %v", out, err)
				}
				return
			}
			if e == nil || e.Code != tt.code || out != nil {
				t.Fatalf("error %v, bytes %q", err, out)
			}
			if tt.cause != "" && !diag.Has(e.Diagnostics, tt.cause) {
				t.Errorf("no %s: %v", tt.cause, e.Diagnostics)
			}
			if e.Error() == "" {
				t.Error("no message")
			}
		})
	}
}
