package usage

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The JSON Schema of the proposal is checked here with a small validator
// for the keywords the schema uses, so that the test needs no dependency. A
// keyword it does not know fails the test instead of passing unnoticed.

type schemaDoc struct {
	root map[string]any
}

func loadSchema(t *testing.T) schemaDoc {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(proposalDir, "usage-event.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatalf("usage-event.schema.json: %v", err)
	}
	return schemaDoc{root: root}
}

func (d schemaDoc) def(name string) map[string]any {
	return d.root["$defs"].(map[string]any)[name].(map[string]any)
}

// validate returns the reasons value does not satisfy schema.
func (d schemaDoc) validate(schema map[string]any, value any, at string) []string {
	var problems []string
	fail := func(format string, args ...any) {
		problems = append(problems, at+": "+fmt.Sprintf(format, args...))
	}
	for keyword, arg := range schema {
		switch keyword {
		case "$schema", "title", "description", "$defs":
		case "$ref":
			name := strings.TrimPrefix(arg.(string), "#/$defs/")
			problems = append(problems, d.validate(d.def(name), value, at)...)
		case "oneOf":
			matches := 0
			for _, sub := range arg.([]any) {
				if len(d.validate(sub.(map[string]any), value, at)) == 0 {
					matches++
				}
			}
			if matches != 1 {
				fail("matches %d of the oneOf schemas, want 1", matches)
			}
		case "type":
			var allowed []string
			switch a := arg.(type) {
			case string:
				allowed = []string{a}
			case []any:
				for _, s := range a {
					allowed = append(allowed, s.(string))
				}
			}
			if !slices.Contains(allowed, jsonType(value)) && !(jsonType(value) == "integer" && slices.Contains(allowed, "number")) {
				fail("is %s, want %v", jsonType(value), allowed)
			}
		case "const":
			if value != arg {
				fail("is %v, want %v", value, arg)
			}
		case "enum":
			if !slices.Contains(arg.([]any), value) {
				fail("%v is not in %v", value, arg)
			}
		case "pattern":
			if s, ok := value.(string); ok && !regexp.MustCompile(arg.(string)).MatchString(s) {
				fail("%q does not match %s", s, arg)
			}
		case "minLength":
			if s, ok := value.(string); ok && float64(len([]rune(s))) < arg.(float64) {
				fail("%q is shorter than %v", s, arg)
			}
		case "minimum":
			if n, ok := value.(float64); ok && n < arg.(float64) {
				fail("%v is below %v", n, arg)
			}
		case "required":
			if obj, ok := value.(map[string]any); ok {
				for _, key := range arg.([]any) {
					if _, has := obj[key.(string)]; !has {
						fail("lacks %q", key)
					}
				}
			}
		case "properties":
			if obj, ok := value.(map[string]any); ok {
				for key, sub := range arg.(map[string]any) {
					if v, has := obj[key]; has {
						problems = append(problems, d.validate(sub.(map[string]any), v, at+"."+key)...)
					}
				}
			}
		case "additionalProperties":
			if obj, ok := value.(map[string]any); ok && arg == false {
				props, _ := schema["properties"].(map[string]any)
				for key := range obj {
					if _, known := props[key]; !known {
						fail("has the unknown key %q", key)
					}
				}
			}
		case "items":
			if list, ok := value.([]any); ok {
				for i, v := range list {
					problems = append(problems, d.validate(arg.(map[string]any), v, fmt.Sprintf("%s[%d]", at, i))...)
				}
			}
		default:
			fail("the test's validator does not know the keyword %q", keyword)
		}
	}
	return problems
}

func jsonType(v any) string {
	switch n := v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case float64:
		if n == float64(int64(n)) {
			return "integer"
		}
		return "number"
	case []any:
		return "array"
	default:
		return "object"
	}
}

func (d schemaDoc) check(t *testing.T, name string, line []byte) []string {
	t.Helper()
	var value any
	if err := json.Unmarshal(line, &value); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return d.validate(d.root, value, name)
}

func readLines(t *testing.T, path string) [][]byte {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var lines [][]byte
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		lines = append(lines, append([]byte(nil), scanner.Bytes()...))
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return lines
}

// The examples of the proposal, the event fixture of the upstream comparison
// and upstream's own conformance fixture for a prohibited attempt all
// satisfy the schema.
func TestJSONSchemaAcceptsTheExamples(t *testing.T) {
	doc := loadSchema(t)
	kinds := map[string]int{}
	for _, file := range []string{filepath.Join(proposalDir, "examples.jsonl"), filepath.Join("testdata", "upstream", "events.jsonl")} {
		for i, line := range readLines(t, file) {
			name := fmt.Sprintf("%s:%d", filepath.Base(file), i+1)
			for _, problem := range doc.check(t, name, line) {
				t.Error(problem)
			}
			var head struct{ Kind string }
			if err := json.Unmarshal(line, &head); err != nil {
				t.Fatal(err)
			}
			kinds[head.Kind]++
		}
	}
	for _, kind := range []string{"usage", "render", "grant_request", "prohibited_attempt"} {
		if kinds[kind] == 0 {
			t.Errorf("no example of kind %q", kind)
		}
	}

	fixture, err := os.ReadFile(upstreamFixture)
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range doc.check(t, "upstream's prohibited-attempt.json", fixture) {
		t.Error(problem)
	}
}

// The schema refuses what it should: each line is a valid event with one
// thing wrong.
func TestJSONSchemaRefuses(t *testing.T) {
	doc := loadSchema(t)
	const ok = `{"kind":"usage","timestamp":"2026-12-23T09:15:30.123Z","event_type":"search","project":"p","query":"q","unit_id":null,"result_count":1,"token_estimate":null,"manifest_token_total":null,"correlation_id":null,"session_id":null}`
	if problems := doc.check(t, "valid", []byte(ok)); len(problems) != 0 {
		t.Fatalf("the valid line is refused: %v", problems)
	}
	cases := map[string]string{
		"missing key":        strings.Replace(ok, `,"session_id":null`, ``, 1),
		"unknown key":        strings.Replace(ok, `"session_id":null`, `"session_id":null,"extra":1`, 1),
		"unknown kind":       strings.Replace(ok, `"usage"`, `"other"`, 1),
		"unknown event type": strings.Replace(ok, `"search"`, `"fetch"`, 1),
		"local timestamp":    strings.Replace(ok, `30.123Z`, `30.123+01:00`, 1),
		"empty project":      strings.Replace(ok, `"project":"p"`, `"project":""`, 1),
		"null project":       strings.Replace(ok, `"project":"p"`, `"project":null`, 1),
		"negative count":     strings.Replace(ok, `"result_count":1`, `"result_count":-1`, 1),
		"fractional count":   strings.Replace(ok, `"result_count":1`, `"result_count":1.5`, 1),
		"bad traceparent":    strings.Replace(ok, `"correlation_id":null`, `"correlation_id":"trace-1"`, 1),
	}
	for name, line := range cases {
		if problems := doc.check(t, name, []byte(line)); len(problems) == 0 {
			t.Errorf("%s: the schema accepts %s", name, line)
		}
	}
}

// What the recorder would write as a JSON line satisfies the schema, and the
// event types in Go are the schema's enumeration.
func TestJSONLineSatisfiesTheSchema(t *testing.T) {
	doc := loadSchema(t)
	for _, typ := range EventTypes() {
		line, err := JSONLine(Event{Type: typ, Time: testTime, Project: "alpha", Query: "q", UnitID: "u",
			ResultCount: Int(1), TokenEstimate: Int(2), ManifestTokenTotal: Int(3), CorrelationID: validTraceparent, SessionID: "s"})
		if err != nil {
			t.Fatal(err)
		}
		for _, problem := range doc.check(t, string(typ), line) {
			t.Error(problem)
		}
	}
	enum := doc.def("usage")["properties"].(map[string]any)["event_type"].(map[string]any)["enum"].([]any)
	var inSchema []EventType
	for _, e := range enum {
		inSchema = append(inSchema, EventType(e.(string)))
	}
	if !slices.Equal(inSchema, EventTypes()) {
		t.Errorf("the schema lists %v, EventTypes returns %v", inSchema, EventTypes())
	}
}

// The usage object of the schema has one key per column of usage_events,
// apart from the row id, plus "kind".
func TestJSONSchemaKeysAreTheColumns(t *testing.T) {
	doc := loadSchema(t)
	want, err := schemaColumns(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	tables := map[string]string{
		"usage": "usage_events", "grant_request": "grant_request_events", "prohibited_attempt": "prohibited_attempt_events",
	}
	for def, table := range tables {
		var columnNames []string
		for _, c := range want {
			if c.table == table && !c.primaryKey {
				columnNames = append(columnNames, c.name)
			}
		}
		var keys []string
		for key := range doc.def(def)["properties"].(map[string]any) {
			if key != "kind" {
				keys = append(keys, key)
			}
		}
		slices.Sort(columnNames)
		slices.Sort(keys)
		if !slices.Equal(columnNames, keys) {
			t.Errorf("%s: columns %v, schema keys %v", table, columnNames, keys)
		}
	}
}
