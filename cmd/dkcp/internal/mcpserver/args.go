package mcpserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"unicode/utf8"

	"github.com/descoped/dkcp/temporal"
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

// maxArgumentDepth bounds how deeply the arguments may be nested. The
// deepest value a tool reads is a list of strings, at depth two.
const maxArgumentDepth = 32

// parseArgs reads the arguments object of a call. No arguments at all is
// an empty object.
//
// A key that occurs twice in one object is refused, at every depth. The
// JSON decoder would keep the last value and say nothing, and a client,
// a proxy or a log in front of the server may read the first: the two
// would then disagree about what was asked.
func parseArgs(raw json.RawMessage) (*arguments, *ErrorInfo) {
	a := &arguments{raw: map[string]json.RawMessage{}, used: map[string]bool{}}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return a, nil
	}
	if raw[0] != '{' {
		return nil, failure(CodeInvalidArguments, "the arguments must be a JSON object", nil)
	}
	if info := checkKeys(raw); info != nil {
		return nil, info
	}
	if err := json.Unmarshal(raw, &a.raw); err != nil {
		return nil, failure(CodeInvalidArguments, "the arguments must be a JSON object", nil)
	}
	return a, nil
}

// checkKeys returns an error when an object in the arguments has the same
// key twice, or when they are nested deeper than maxArgumentDepth. Over HTTP
// and stdio the whole message was checked before (see screen); a transport
// of the caller's own has only this check.
func checkKeys(raw []byte) *ErrorInfo {
	switch problem, key := walkJSON(raw, maxArgumentDepth, 0); problem {
	case jsonFine:
		return nil
	case jsonTooDeep:
		return failure(CodeInvalidArguments,
			fmt.Sprintf("the arguments are nested more than %d levels deep", maxArgumentDepth), nil)
	case jsonDuplicateKey:
		name := clean(key, 64)
		return failure(CodeInvalidArguments, fmt.Sprintf("the key %q is given more than once", name),
			map[string]any{"argument": name})
	default:
		return failure(CodeInvalidArguments, "the arguments must be a JSON object", nil)
	}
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

// filter reads a string argument that limits what is returned. An empty one
// is refused, as query.ParseRequest refuses it (finding CL13): it is what a
// value that was never filled in looks like, and read as "not given" it
// would remove the limit without a sign.
func (a *arguments) filter(name string, dst *string) bool {
	if !a.text(name, maxFilterBytes, dst) {
		return false
	}
	if *dst == "" {
		a.fail(name, "a string that is not empty; leave the argument out if it is not meant")
		return false
	}
	return true
}

// texts reads an argument that is a list of strings. When it is given, dst
// is never nil, so that an empty list differs from no list.
func (a *arguments) texts(name string, maxCount, maxLen int, dst *[]string) bool {
	v, ok := a.get(name)
	if !ok {
		return false
	}
	// The items are pointers because the decoder writes nothing for a null
	// and reports no error: in a []string a null would be an empty string.
	var items []*string
	if err := json.Unmarshal(v, &items); err != nil {
		a.fail(name, "a list of strings")
		return false
	}
	if len(items) > maxCount {
		a.fail(name, fmt.Sprintf("a list of at most %d strings", maxCount))
		return false
	}
	list := make([]string, 0, len(items))
	for _, item := range items {
		if item == nil {
			a.fail(name, "a list of strings with no null in it")
			return false
		}
		list = append(list, *item)
	}
	for _, s := range list {
		if len(s) > maxLen || !utf8.ValidString(s) {
			a.fail(name, fmt.Sprintf("a list of strings of at most %d bytes each", maxLen))
			return false
		}
	}
	*dst = list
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

// parseAsOf reads an as_of value by the one rule of the core
// (temporal.ParseBound): a date is the whole UTC day, a datetime with an
// offset is one instant (finding Q7). Anything else is refused, a datetime
// without an offset included: its instant depends on where it is read.
func parseAsOf(s string) (window, bool) {
	b, err := temporal.ParseBound(s)
	if err != nil || !b.Valid() {
		return window{}, false
	}
	return window{start: b.First(), end: b.Last()}, true
}
