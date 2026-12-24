package usage

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"
)

// MaxQuarantineRows is the most quarantined fields of one render that are stored, each as a row. The counter of the
// render is always the full number, so a reader sees when there were more.
const MaxQuarantineRows = 1000

// RenderEvent is one render of a manifest: one row of render_events, and one row of quarantine_events for each field
// that was held back. It names the manifest by digest and holds no text of it but the paths of the fields.
type RenderEvent struct {
	// Time is when the render ran. The zero value means "now" by the recorder's clock.
	Time time.Time
	// SourcePath is the manifest as the render names it, and SourceSHA256 the digest of its bytes in lower-case hex.
	SourcePath, SourceSHA256 string
	// Origin is the origin that the trust tier was decided for; empty means that it is unknown, and is stored as
	// NULL.
	Origin string
	// Tier is trusted, known, unsigned or failed. At failed nothing was rendered and the counters are zero.
	Tier string
	// Pinned says that the allowlist pins the origin.
	Pinned bool
	// RendererVersion and LintRules are those of the render.
	RendererVersion, LintRules string
	// The four counters of the render. FieldsIn is the sum of the other three.
	FieldsIn, FieldsRendered, FieldsDropped, FieldsQuarantined int64
	// Quarantined are the fields held back. At most [MaxQuarantineRows] of them are stored.
	Quarantined []QuarantinedField
}

// QuarantinedField is one field that a render held back.
type QuarantinedField struct {
	// Path is the field, such as units[1].intent, and Reason the code that says why.
	Path, Reason string
	// OriginalSHA256 is the digest of the value that was held back, in lower-case hex.
	OriginalSHA256 string
}

// validate reports the first reason e cannot be stored.
func (e RenderEvent) validate() error {
	text := func(name, value string) error {
		switch {
		case value == "":
			return invalid(name + " is empty")
		case len(value) > maxFieldBytes:
			return invalid(fmt.Sprintf("%s is longer than %d bytes", name, maxFieldBytes))
		case !utf8.ValidString(value):
			return invalid(name + " is not valid UTF-8")
		}
		return nil
	}
	digest := func(name, value string) error {
		if len(value) != 64 || !lowerHex(value, false) {
			return invalid(name + " is not a SHA-256 in lower-case hex")
		}
		return nil
	}
	if !slices.Contains([]string{"trusted", "known", "unsigned", "failed"}, e.Tier) {
		return invalid(fmt.Sprintf("unknown tier %q", e.Tier))
	}
	for _, f := range [][2]string{{"source_path", e.SourcePath}, {"renderer_version", e.RendererVersion}, {"lint_rules", e.LintRules}} {
		if err := text(f[0], f[1]); err != nil {
			return err
		}
	}
	if e.Origin != "" {
		if err := text("origin", e.Origin); err != nil {
			return err
		}
	}
	if err := digest("source_sha256", e.SourceSHA256); err != nil {
		return err
	}
	if min(e.FieldsRendered, e.FieldsDropped, e.FieldsQuarantined) < 0 ||
		e.FieldsIn != e.FieldsRendered+e.FieldsDropped+e.FieldsQuarantined {
		return invalid("fields_in is not the sum of the other counters")
	}
	if int64(len(e.Quarantined)) != e.FieldsQuarantined {
		return invalid("fields_quarantined is not the number of quarantined fields")
	}
	for _, q := range e.stored() {
		if err := text("reason", q.Reason); err != nil {
			return err
		}
		if err := digest("original_sha256", q.OriginalSHA256); err != nil {
			return err
		}
		if q.Path == "" || !utf8.ValidString(q.Path) {
			return invalid("field_path is empty or not valid UTF-8")
		}
	}
	return nil
}

// stored are the quarantined fields that get a row.
func (e RenderEvent) stored() []QuarantinedField {
	return e.Quarantined[:min(len(e.Quarantined), MaxQuarantineRows)]
}

// RecordRender validates e and puts it in the queue, as [Log.Record] does with a usage event. It does not wait.
func (l *Log) RecordRender(ctx context.Context, e RenderEvent) error {
	if err := ctx.Err(); err != nil {
		return cancelled(err)
	}
	if err := e.validate(); err != nil {
		return err
	}
	if e.Time.IsZero() {
		e.Time = l.now()
	}
	// The queue outlives the call, and the list is the caller's.
	e.Quarantined = slices.Clone(e.stored())
	return l.enqueue(entry{render: &e})
}

// insertRender writes the rows of one render.
func insertRender(ctx context.Context, tx *sql.Tx, e *RenderEvent) error {
	pinned := 0
	if e.Pinned {
		pinned = 1
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO render_events
		(timestamp, source_path, source_sha256, origin, tier, pinned, renderer_version, lint_rules,
		 fields_in, fields_rendered, fields_dropped, fields_quarantined)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		FormatTimestamp(e.Time), e.SourcePath, e.SourceSHA256, sql.NullString{String: e.Origin, Valid: e.Origin != ""}, e.Tier, pinned,
		e.RendererVersion, e.LintRules, e.FieldsIn, e.FieldsRendered, e.FieldsDropped, e.FieldsQuarantined)
	if err != nil || len(e.Quarantined) == 0 {
		return err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return err
	}
	insert, err := tx.PrepareContext(ctx, `INSERT INTO quarantine_events (render_event_id, field_path, reason, original_sha256)
		VALUES (?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer insert.Close()
	for _, q := range e.Quarantined {
		// A path holds keys of the manifest, which may be long; its start still says where the field is.
		if _, err := insert.ExecContext(ctx, id, truncateQuery(q.Path, maxFieldBytes), q.Reason, q.OriginalSHA256); err != nil {
			return err
		}
	}
	return nil
}
