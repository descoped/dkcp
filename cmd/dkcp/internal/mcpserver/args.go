package mcpserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"time"
	"unicode/utf8"
)

// arguments decodes the arguments of a tool call. The server does this
// itself, and not through the SDK's typed handlers, for two reasons: a
// wrong argument must come back with the stable code invalid_arguments, and
// an argument the tool does not declare must be ignored with a warning, as
// the reference server ignores it, and not refused.
//
// The first error sticks: the caller reads every argument and checks err
// once.
type arguments struct {
	raw  map[string]json.RawMessage
	used map[string]bool
	err  *ErrorInfo
}

// parseArgs reads the arguments object of a call. No arguments at all is
// an empty object.
func parseArgs(raw json.RawMessage) (*arguments, *ErrorInfo) {
	a := &arguments{raw: map[string]json.RawMessage{}, used: map[string]bool{}}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return a, nil
	}
	if err := json.Unmarshal(raw, &a.raw); err != nil {
		return nil, failure(CodeInvalidArguments, "the arguments must be a JSON object", nil)
	}
	return a, nil
}

// get returns the raw value of an argument. A null value is the same as no
// value.
func (a *arguments) get(name string) (json.RawMessage, bool) {
	a.used[name] = true
	v, ok := a.raw[name]
	if !ok || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
		return nil, false
	}
	return v, true
}

func (a *arguments) fail(name, want string) {
	if a.err == nil {
		a.err = failure(CodeInvalidArguments, fmt.Sprintf("argument %q must be %s", name, want),
			map[string]any{"argument": name})
	}
}

// text reads a string argument of at most max bytes into dst and reports
// whether it was given.
func (a *arguments) text(name string, max int, dst *string) bool {
	v, ok := a.get(name)
	if !ok {
		return false
	}
	var s string
	if err := json.Unmarshal(v, &s); err != nil || !utf8.ValidString(s) {
		a.fail(name, "a string")
		return false
	}
	if len(s) > max {
		a.fail(name, fmt.Sprintf("at most %d bytes long", max))
		return false
	}
	*dst = s
	return true
}

// texts reads an argument that is a list of strings. When it is given, dst
// is never nil, so that an empty list differs from no list.
func (a *arguments) texts(name string, maxCount, maxLen int, dst *[]string) bool {
	v, ok := a.get(name)
	if !ok {
		return false
	}
	var list []string
	if err := json.Unmarshal(v, &list); err != nil {
		a.fail(name, "a list of strings")
		return false
	}
	if len(list) > maxCount {
		a.fail(name, fmt.Sprintf("a list of at most %d strings", maxCount))
		return false
	}
	for _, s := range list {
		if len(s) > maxLen || !utf8.ValidString(s) {
			a.fail(name, fmt.Sprintf("a list of strings of at most %d bytes each", maxLen))
			return false
		}
	}
	*dst = nonNil(list)
	return true
}

// integer reads a whole number between min and max into dst.
func (a *arguments) integer(name string, min, max int, dst **int) bool {
	v, ok := a.get(name)
	if !ok {
		return false
	}
	n, err := strconv.ParseInt(string(bytes.TrimSpace(v)), 10, 64)
	if err != nil {
		a.fail(name, "a whole number")
		return false
	}
	if n < int64(min) || n > int64(max) {
		a.fail(name, fmt.Sprintf("between %d and %d", min, max))
		return false
	}
	value := int(n)
	*dst = &value
	return true
}

// boolean reads a true or false argument, def when it is not given.
func (a *arguments) boolean(name string, def bool) bool {
	v, ok := a.get(name)
	if !ok {
		return def
	}
	var b bool
	if err := json.Unmarshal(v, &b); err != nil {
		a.fail(name, "true or false")
		return def
	}
	return b
}

// warnings returns one warning for each argument the tool did not read, in
// a fixed order. The result is never nil.
func (a *arguments) warnings() []Warning {
	var unknown []string
	for name := range a.raw {
		if !a.used[name] {
			unknown = append(unknown, name)
		}
	}
	sort.Strings(unknown)
	const maxReported = 16
	if len(unknown) > maxReported {
		unknown = unknown[:maxReported]
	}
	out := make([]Warning, 0, len(unknown))
	for _, name := range unknown {
		out = append(out, Warning{
			Code:    WarnUnknownArgument,
			Message: fmt.Sprintf("argument %q is not known to this tool and was ignored", clean(name, 64)),
		})
	}
	return out
}

// parseAsOf reads an as_of value: a date is the whole UTC day, a datetime
// one instant (finding Q7). A datetime without a zone is read as UTC.
func parseAsOf(s string) (window, bool) {
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return dayWindow(t), true
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999"} {
		if t, err := time.Parse(layout, s); err == nil {
			t = t.UTC()
			return window{start: t, end: t}, true
		}
	}
	return window{}, false
}
