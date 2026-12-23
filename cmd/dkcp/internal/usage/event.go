package usage

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"
	"unicode/utf8"
)

// EventType is the event_type of a row in usage_events.
type EventType string

// The event types. A server writes Search and GetUnit. Inject is written by
// upstream's command hook. The next five are the lifecycle events of a
// procedural run, in the order a run emits them. These eight are SPEC.md
// §17's list; Filter is not in it.
const (
	// Search is one call of the search_knowledge tool.
	Search EventType = "search"
	// GetUnit is one unit's content returned to a client.
	GetUnit EventType = "get_unit"
	// Inject is context injected by a command hook.
	Inject EventType = "inject"
	// SkillSelected is a skill unit chosen to enact a task.
	SkillSelected EventType = "skill_selected"
	// PlanFormed is the plan of steps for the selected skill.
	PlanFormed EventType = "plan_formed"
	// Conclusion is a finding or decision reached while enacting the plan.
	Conclusion EventType = "conclusion"
	// ActionTrace is one governed action inside the skill's action scope.
	ActionTrace EventType = "action_trace"
	// VerdictEmitted is the terminal outcome of the run.
	VerdictEmitted EventType = "verdict_emitted"
	// Filter is a command whose output was filtered without an injection.
	// Upstream's kcp-commands and kcp-dashboard write it and kcp-dashboard
	// counts it; the spec does not list it.
	Filter EventType = "filter"
)

// EventTypes returns the event types a usage event may have: the eight of
// SPEC.md §17 in the spec's order, then Filter. It equals the enumeration in
// the JSON Schema of the proposal.
func EventTypes() []EventType {
	return []EventType{
		Search, GetUnit, Inject, SkillSelected, PlanFormed, Conclusion, ActionTrace, VerdictEmitted, Filter,
	}
}

func (t EventType) known() bool {
	for _, k := range EventTypes() {
		if t == k {
			return true
		}
	}
	return false
}

// TimestampLayout is the form of every timestamp this package writes: UTC
// with exactly three fractional digits, 24 characters. Readers compare
// timestamps as strings, and only a fixed width makes string order equal to
// time order.
const TimestampLayout = "2006-01-02T15:04:05.000Z"

// FormatTimestamp returns t in [TimestampLayout].
func FormatTimestamp(t time.Time) string {
	return t.UTC().Format(TimestampLayout)
}

// maxFieldBytes bounds every text value of an event except the query, which
// has its own limit in [Config].
const maxFieldBytes = 1024

// Event is one usage event: one row of usage_events, or one JSON line.
//
// A text field that is empty and a number that is nil are stored as NULL.
// The difference between nil and zero matters for the numbers: a search with
// no results has ResultCount 0, and a unit without a declared token estimate
// has TokenEstimate nil, which keeps it out of the "tokens saved" sum.
type Event struct {
	// Type is required and must be one of [EventTypes].
	Type EventType
	// Time is when the event happened. The zero value means "now" by the
	// recorder's clock.
	Time time.Time
	// Project is required: the manifest's project field.
	Project string
	// Query is the search text, on a Search event. The recorder stores it
	// as text or as a keyed hash, as configured.
	Query string
	// UnitID is the canonical id of the unit read (GetUnit), or of the skill
	// (lifecycle events). An alias is resolved before it is recorded.
	UnitID string
	// ResultCount is the number of results returned, on a Search event.
	ResultCount *int64
	// TokenEstimate is the unit's declared hints.token_estimate, on a
	// GetUnit event. Nil when the unit declares none.
	TokenEstimate *int64
	// ManifestTokenTotal is the sum of hints.token_estimate over all units
	// of the manifest.
	ManifestTokenTotal *int64
	// CorrelationID is a W3C Trace Context traceparent, or empty. Record
	// refuses a value that is not one; see [ValidTraceparent].
	CorrelationID string
	// SessionID is an opaque session identifier, or empty.
	SessionID string
}

// Int returns a pointer to n as an int64, for the optional numbers of an
// [Event].
func Int(n int) *int64 {
	v := int64(n)
	return &v
}

// validate reports the first reason e cannot be stored.
func (e Event) validate() error {
	if !e.Type.known() {
		return invalid(fmt.Sprintf("unknown event type %q", string(e.Type)))
	}
	if e.Project == "" {
		return invalid("project is empty")
	}
	for _, f := range []struct{ name, value string }{
		{"project", e.Project}, {"unit_id", e.UnitID}, {"session_id", e.SessionID},
	} {
		if len(f.value) > maxFieldBytes {
			return invalid(fmt.Sprintf("%s is longer than %d bytes", f.name, maxFieldBytes))
		}
		if !utf8.ValidString(f.value) {
			return invalid(f.name + " is not valid UTF-8")
		}
	}
	if !utf8.ValidString(e.Query) {
		return invalid("query is not valid UTF-8")
	}
	for _, f := range []struct {
		name  string
		value *int64
	}{
		{"result_count", e.ResultCount}, {"token_estimate", e.TokenEstimate},
		{"manifest_token_total", e.ManifestTokenTotal},
	} {
		if f.value != nil && *f.value < 0 {
			return invalid(f.name + " is negative")
		}
	}
	if e.CorrelationID != "" && !ValidTraceparent(e.CorrelationID) {
		return invalid("correlation_id is not a W3C traceparent")
	}
	return nil
}

func invalid(msg string) *Error {
	return &Error{Code: CodeEventInvalid, Msg: "invalid usage event: " + msg}
}

// ValidTraceparent reports whether s is a W3C Trace Context traceparent
// header value of version 00: "00-" + 32 hex digits + "-" + 16 hex digits +
// "-" + 2 hex digits, lower case, with a trace id and a parent id that are
// not all zero.
func ValidTraceparent(s string) bool {
	if len(s) != 55 || s[:3] != "00-" || s[35] != '-' || s[52] != '-' {
		return false
	}
	return lowerHex(s[3:35], true) && lowerHex(s[36:52], true) && lowerHex(s[53:], false)
}

// lowerHex reports whether s is lower-case hex; with nonZero, also that it
// is not all zeros.
func lowerHex(s string, nonZero bool) bool {
	zero := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
		if c != '0' {
			zero = false
		}
	}
	return !nonZero || !zero
}

// row is an event as it is stored: the timestamp formatted, the query in its
// stored form, empty text as nil.
type row struct {
	Kind               string  `json:"kind"`
	Timestamp          string  `json:"timestamp"`
	EventType          string  `json:"event_type"`
	Project            string  `json:"project"`
	Query              *string `json:"query"`
	UnitID             *string `json:"unit_id"`
	ResultCount        *int64  `json:"result_count"`
	TokenEstimate      *int64  `json:"token_estimate"`
	ManifestTokenTotal *int64  `json:"manifest_token_total"`
	CorrelationID      *string `json:"correlation_id"`
	SessionID          *string `json:"session_id"`
}

// kindUsage is the "kind" of a usage event in the JSON Lines form.
const kindUsage = "usage"

// toRow validates e and returns its stored form. now supplies the time of an
// event without one; query maps the query text to what is stored.
func (e Event) toRow(now func() time.Time, query func(string) string) (row, error) {
	if err := e.validate(); err != nil {
		return row{}, err
	}
	t := e.Time
	if t.IsZero() {
		t = now()
	}
	r := row{
		Kind:               kindUsage,
		Timestamp:          FormatTimestamp(t),
		EventType:          string(e.Type),
		Project:            e.Project,
		UnitID:             optional(e.UnitID),
		ResultCount:        e.ResultCount,
		TokenEstimate:      e.TokenEstimate,
		ManifestTokenTotal: e.ManifestTokenTotal,
		CorrelationID:      optional(e.CorrelationID),
		SessionID:          optional(e.SessionID),
	}
	if e.Query != "" {
		r.Query = optional(query(e.Query))
	}
	return r, nil
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// JSONLine returns e as one line of the JSON Lines form of the usage log
// (docs/proposals/usage-schema/usage-event.schema.json), without the newline.
// Every key is present; an unset value is null. The event must carry its
// time, and the query is written as given.
func JSONLine(e Event) ([]byte, error) {
	if e.Time.IsZero() {
		return nil, invalid("time is not set")
	}
	r, err := e.toRow(nil, func(q string) string { return q })
	if err != nil {
		return nil, err
	}
	line, err := json.Marshal(r)
	if err != nil {
		return nil, errorf(CodeEventInvalid, err, "cannot encode the event")
	}
	return line, nil
}

// ParseJSONLine reads one line of the JSON Lines form of the usage log and
// returns its event. The line must be a usage event ("kind": "usage") with
// no key the schema does not define.
func ParseJSONLine(line []byte) (Event, error) {
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	var r row
	if err := dec.Decode(&r); err != nil {
		return Event{}, errorf(CodeEventInvalid, err, "invalid usage event: not a JSON object of the schema")
	}
	if dec.More() {
		return Event{}, invalid("more than one JSON value on the line")
	}
	if r.Kind != kindUsage {
		return Event{}, invalid(fmt.Sprintf("kind is %q, not %q", r.Kind, kindUsage))
	}
	// Parsing accepts any number of fractional digits after this layout's
	// seconds, which covers the forms the upstream writers produce.
	t, err := time.Parse("2006-01-02T15:04:05Z", r.Timestamp)
	if err != nil {
		return Event{}, invalid("timestamp is not UTC in the form " + TimestampLayout)
	}
	e := Event{
		Type:               EventType(r.EventType),
		Time:               t,
		Project:            r.Project,
		Query:              deref(r.Query),
		UnitID:             deref(r.UnitID),
		ResultCount:        r.ResultCount,
		TokenEstimate:      r.TokenEstimate,
		ManifestTokenTotal: r.ManifestTokenTotal,
		CorrelationID:      deref(r.CorrelationID),
		SessionID:          deref(r.SessionID),
	}
	if err := e.validate(); err != nil {
		return Event{}, err
	}
	return e, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
