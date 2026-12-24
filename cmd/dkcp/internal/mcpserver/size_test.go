package mcpserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// wireSize is the size of a result as the SDK writes it. The SDK encodes a
// result without the escapes for HTML and may put it into a batch, which
// adds them; the larger of the two counts.
func wireSize(t testing.TB, res any) int64 {
	t.Helper()
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var plain bytes.Buffer
	enc := json.NewEncoder(&plain)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(res); err != nil {
		t.Fatal(err)
	}
	return int64(max(len(raw), plain.Len()-1))
}

// awkward has every kind of character that JSON writes longer than it is.
const awkward = "a\"\\\b\f\n\r\t\x00\x1f\x7f<>&\u2028\u2029\u00e9\u6587\U0001f600\ufffd"

// TestAnswerSizeIsAnUpperBound compares the count with the encoded size for
// every kind of result: it is never below it, and above it by the slack of
// the parts only.
func TestAnswerSizeIsAnUpperBound(t *testing.T) {
	long := strings.Repeat(awkward, 1000)
	envelope := toolResult(map[string]any{"content": long, "warnings": []string{long}}, true, long, "", long)
	spaced := &mcp.CallToolResult{StructuredContent: json.RawMessage("{ \"a<\" : \"\u2028&\" }")}
	other := &mcp.CallToolResult{StructuredContent: map[string]any{"a": long, "b": 1, "c": nil},
		Content: []mcp.Content{&mcp.ImageContent{Data: []byte(long), MIMEType: "image/png"}, &mcp.TextContent{Text: "x",
			Meta: mcp.Meta{"k": long}, Annotations: &mcp.Annotations{Priority: 0.123456789, Audience: []mcp.Role{"user"}}}}}
	resource := &mcp.Resource{URI: long, Name: long, Title: long, Description: long, MIMEType: long, Size: 1 << 60,
		Meta: mcp.Meta{long: long, "n": 1.5, "list": []string{long}}, Icons: []mcp.Icon{{Source: long}},
		Annotations: &mcp.Annotations{Priority: 0.12345678901234567, LastModified: long, Audience: []mcp.Role{"user", "assistant"}}}
	for name, tt := range map[string]struct {
		res   mcp.Result
		parts int64
	}{
		"a tool result":                   {envelope, 4},
		"no content":                      {&mcp.CallToolResult{}, 1},
		"raw structured content":          {spaced, 1},
		"other content":                   {other, 3},
		"a resource, text":                {&mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: long, MIMEType: "text/plain", Text: long, Meta: mcp.Meta{"w": long}}}}, 2},
		"a resource, bytes":               {&mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: "u", Blob: []byte(long)}}}, 2},
		"a resource, no bytes":            {&mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: "u", Blob: []byte{}}}}, 2},
		"a list of resources":             {&mcp.ListResourcesResult{NextCursor: long, Resources: []*mcp.Resource{resource, {}, resource}}, 6},
		"an empty list of resources":      {&mcp.ListResourcesResult{Resources: []*mcp.Resource{}}, 1},
		"a result that is encoded whole":  {&mcp.ListToolsResult{Tools: []*mcp.Tool{{Name: "n", Description: long}}}, 0},
		"a resource with a nil in a list": {&mcp.ListResourcesResult{Resources: []*mcp.Resource{nil}}, 2},
	} {
		got, want := answerSize(tt.res, nil), wireSize(t, tt.res)
		if got < want || got > want+tt.parts*partSlack+64 {
			t.Errorf("%s: counted %d bytes, the answer has %d", name, got, want)
		}
	}
	coded := &jsonrpc.Error{Code: 1, Message: long, Data: json.RawMessage(`{"a":"<"}`)}
	if got, want := answerSize(nil, coded), wireSize(t, coded); got < want || got > want+partSlack {
		t.Errorf("an error: counted %d bytes, the answer has %d", got, want)
	}
	if got := answerSize(nil, errors.New(long)); got < stringSize(long) {
		t.Errorf("a plain error: counted %d bytes", got)
	}
}

// FuzzStringSize compares stringSize and rawSize with json.Marshal.
func FuzzStringSize(f *testing.F) {
	f.Add(awkward)
	f.Add("not UTF-8: \xff\xe2\x80")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if got := stringSize(s); got < int64(len(raw)) || utf8.ValidString(s) && got != int64(len(raw)) {
			t.Fatalf("stringSize(%q) = %d, json.Marshal writes %d bytes", s, got, len(raw))
		}
		if !json.Valid([]byte(s)) {
			return
		}
		again, err := json.Marshal(json.RawMessage(s))
		if err != nil {
			t.Fatal(err)
		}
		if got := rawSize(json.RawMessage(s)); got < int64(len(again)) {
			t.Fatalf("rawSize(%q) = %d, json.Marshal writes %d bytes", s, got, len(again))
		}
	})
}

// largeAnswers are the results with a megabyte of content and a full page
// of the resource list.
func largeAnswers() map[string]mcp.Result {
	text := strings.Repeat("text <b> \n", DefaultMaxContentBytes/10)
	page := &mcp.ListResourcesResult{}
	for range mcp.DefaultPageSize {
		page.Resources = append(page.Resources, &mcp.Resource{URI: "knowledge://a/b", Name: "b", Description: text[:500],
			Meta: mcp.Meta{"trust_tier": "unsigned"}, Annotations: &mcp.Annotations{Audience: []mcp.Role{"user"}}})
	}
	return map[string]mcp.Result{
		"get_unit": toolResult(map[string]any{"content": text}, false, text),
		"read":     &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: "u", Text: text}}},
		"list":     page,
	}
}

// TestAnswerSizeDoesNotEncodeTheAnswer measures what answerSize allocates
// for an answer of half a megabyte or more: a few kilobytes, not a copy.
func TestAnswerSizeDoesNotEncodeTheAnswer(t *testing.T) {
	for name, res := range largeAnswers() {
		least := uint64(1 << 62)
		// Another goroutine may allocate meanwhile, so the least of some
		// runs counts.
		for range 10 {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			answerSize(res, nil)
			runtime.ReadMemStats(&after)
			least = min(least, after.TotalAlloc-before.TotalAlloc)
		}
		if least > 32<<10 {
			t.Errorf("%s: %d bytes allocated for an answer of %d", name, least, wireSize(t, res))
		}
	}
}

func BenchmarkAnswerSize(b *testing.B) {
	for name, res := range largeAnswers() {
		b.Run(name+"/counted", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				answerSize(res, nil)
			}
		})
		b.Run(name+"/encoded", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				encodedSize(res)
			}
		})
	}
}
