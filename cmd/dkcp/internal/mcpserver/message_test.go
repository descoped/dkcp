package mcpserver

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
)

func ping(id string) string { return `{"jsonrpc":"2.0","id":` + id + `,"method":"ping"}` }

// nested is a ping whose params are nested so that the message has depth
// levels.
func nested(depth int) string {
	n := depth - 2
	return `{"jsonrpc":"2.0","id":7,"method":"ping","params":{"x":` + strings.Repeat("[", n) + strings.Repeat("]", n) + `}}`
}

// TestScreen checks what is refused before the SDK reads a message, with
// the code, the id in the answer and whether a stream can go on.
func TestScreen(t *testing.T) {
	long := func(n int) string { return `"` + strings.Repeat("a", n-2) + `"` }
	method := func(n int) string {
		return `{"jsonrpc":"2.0","id":7,"method":"` + strings.Repeat("m", n) + `"}`
	}
	var pings []string
	for i := 0; i <= maxBatchMessages; i++ {
		pings = append(pings, ping(fmt.Sprint(i)))
	}
	tests := []struct {
		name, in, code, id string
		broken             bool
	}{
		{"a request", ping("7"), "", "", false},
		{"a notification", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, "", "", false},
		{"white space around it", " \t" + ping("7") + "\r", "", "", false},
		{"a form feed before it", "\f" + ping("7"), CodeParseError, "null", true},
		{"a no-break space after it", ping("7") + "\u00a0", CodeParseError, "null", true},
		{"a form feed alone", "\f", CodeParseError, "null", true},
		{"the same key in two objects", `{"jsonrpc":"2.0","id":7,"method":"ping","params":{"a":{"k":1},"b":{"k":1},"id":1,"method":2}}`, "", "", false},
		{"keys that differ in case", `{"jsonrpc":"2.0","id":7,"method":"ping","ID":8}`, "", "", false},

		{"method twice", `{"jsonrpc":"2.0","id":7,"method":"ping","method":"tools/list"}`, CodeDuplicateKey, "7", false},
		{"method twice, once escaped", `{"jsonrpc":"2.0","id":"x","method":"ping","\u006dethod":"tools/list"}`, CodeDuplicateKey, `"x"`, false},
		{"params twice", `{"jsonrpc":"2.0","id":7,"method":"ping","params":{},"params":{}}`, CodeDuplicateKey, "7", false},
		{"id twice", `{"jsonrpc":"2.0","id":7,"id":8,"method":"ping"}`, CodeDuplicateKey, "null", false},
		{"jsonrpc twice", `{"jsonrpc":"2.0","jsonrpc":"2.0","id":7,"method":"ping"}`, CodeDuplicateKey, "7", false},
		{"name twice", `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"a","name":"b"}}`, CodeDuplicateKey, "7", false},
		{"a key twice deep in it", `{"jsonrpc":"2.0","id":7,"method":"ping","params":{"_meta":[{"k":1,"k":1}]}}`, CodeDuplicateKey, "7", false},
		{"a key twice in a batch", `[` + ping("1") + `,{"jsonrpc":"2.0","id":2,"method":"ping","method":"ping"}]`, CodeDuplicateKey, "null", false},

		{"nested to the limit", nested(maxMessageDepth), "", "", false},
		{"nested one over", nested(maxMessageDepth + 1), CodeMessageTooDeep, "7", false},
		{"nested 5000 levels", nested(5000), CodeMessageTooDeep, "7", false},

		{"a batch of the limit", "[" + strings.Join(pings[:maxBatchMessages], ",") + "]", "", "", false},
		{"a batch of one over", "[" + strings.Join(pings, ",") + "]", CodeBatchTooLarge, "null", false},
		{"a batch of numbers, one over", "[1" + strings.Repeat(",1", maxBatchMessages) + "]", CodeBatchTooLarge, "null", false},
		{"two requests of a batch with one id", "[" + ping("1") + "," + ping("1") + "]", CodeInvalidRequest, "null", false},
		{"an empty batch", "[]", CodeInvalidRequest, "null", true},
		{"a batch in a batch", "[[" + ping("1") + "]]", CodeInvalidRequest, "null", true},

		{"an id of the limit", ping(long(maxRequestIDBytes)), "", "", false},
		{"an id of one over", ping(long(maxRequestIDBytes + 1)), CodeInvalidRequest, "null", false},
		{"a method of the limit", method(maxMethodBytes), "", "", false},
		{"a method of one over", method(maxMethodBytes + 1), CodeInvalidRequest, "7", false},

		{"not JSON", "not json", CodeParseError, "null", true},
		{"two messages", ping("1") + ping("2"), CodeParseError, "null", true},
		{"a trailing comma", `{"jsonrpc":"2.0","id":7,"method":"ping",}`, CodeParseError, "null", true},
		{"not UTF-8", `{"jsonrpc":"2.0","id":7,"method":"` + "\xff" + `"}`, CodeParseError, "null", true},
		{"nothing", "", CodeParseError, "null", true},
		{"a number", "42", CodeInvalidRequest, "null", true},
		{"another version", `{"jsonrpc":"1.0","id":7,"method":"ping"}`, CodeInvalidRequest, "7", true},
		{"an id that is an object", `{"jsonrpc":"2.0","id":{},"method":"ping"}`, CodeInvalidRequest, "null", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := screen([]byte(tt.in))
			if tt.code == "" {
				if r != nil {
					t.Fatalf("refused: %s", r.answer())
				}
				return
			}
			if r == nil {
				t.Fatal("not refused")
			}
			var answer struct {
				Version string          `json:"jsonrpc"`
				ID      json.RawMessage `json:"id"`
				Error   struct {
					Code int64 `json:"code"`
					Data struct {
						Code string `json:"code"`
					} `json:"data"`
				} `json:"error"`
			}
			if err := json.Unmarshal(r.answer(), &answer); err != nil {
				t.Fatal(err)
			}
			want := int64(jsonrpc.CodeInvalidRequest)
			if tt.code == CodeParseError {
				want = jsonrpc.CodeParseError
			}
			if answer.Version != "2.0" || answer.Error.Data.Code != tt.code || answer.Error.Code != want || string(answer.ID) != tt.id || r.broken != tt.broken {
				t.Errorf("answer %s, broken %v; want the code %s, the id %s, broken %v", r.answer(), r.broken, tt.code, tt.id, tt.broken)
			}
		})
	}
}

// ofSize is a ping of exactly n bytes.
func ofSize(n int) string {
	const head, tail = `{"jsonrpc":"2.0","id":7,"method":"ping","params":{"x":"`, `"}}`
	return head + strings.Repeat("a", n-len(head)-len(tail)) + tail
}

// TestMessageSizeLimit sends a message of the largest size and one byte
// more, over both transports.
func TestMessageSizeLimit(t *testing.T) {
	srv := newServer(t, docsFixture(), nil)
	endpoint := serveOverHTTP(t, srv)
	if status, body := reviewPost(t, endpoint, ofSize(maxMessageBytes), nil); status != http.StatusOK {
		t.Errorf("http, at the limit: %d %s", status, body)
	}
	status, body := reviewPost(t, endpoint, ofSize(maxMessageBytes+1), nil)
	if status != http.StatusRequestEntityTooLarge || !strings.Contains(body, CodeRequestTooLarge) {
		t.Errorf("http, one over: %d %s", status, body)
	}

	conn := reviewOpen(t, srv)
	conn.initialize("2025-06-18")
	conn.write(ofSize(maxMessageBytes))
	if _, ok := conn.answer(7, 5*time.Second); !ok {
		t.Error("stdio, at the limit: no answer")
	}
	conn.write(ofSize(maxMessageBytes + 1))
	line, ok := <-conn.lines
	if !ok || !strings.Contains(line, CodeRequestTooLarge) {
		t.Errorf("stdio, one over: %.200s", line)
	}
	if err := <-conn.done; err == nil || !strings.Contains(err.Error(), CodeRequestTooLarge) {
		t.Errorf("stdio, one over: Run returned %v", err)
	}
}

// TestStdioRefusals checks the stream: a refused line is answered with the
// id of its request and not run, the session goes on, and a line that is no
// message is answered before it ends the session.
func TestStdioRefusals(t *testing.T) {
	srv := newServer(t, docsFixture(), nil)
	conn := reviewOpen(t, srv)
	conn.initialize("2025-06-18")
	for i, line := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"ping","method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping","params":{"x":` + strings.Repeat("[", 5000) + strings.Repeat("]", 5000) + `}}`,
	} {
		conn.write(line)
		answer, ok := conn.answer(i+1, 5*time.Second)
		if !ok || !strings.Contains(answer, `"error"`) || strings.Contains(answer, `"result"`) {
			t.Errorf("%.80s: %s", line, answer)
		}
	}
	conn.write("  \r")
	if _, ok := conn.request(3, "ping", "{}"); !ok {
		t.Fatal("the session ended")
	}
	conn.write("not json")
	line, ok := <-conn.lines
	if !ok || !strings.Contains(line, `"id":null`) || !strings.Contains(line, CodeParseError) {
		t.Errorf("not JSON: %s", line)
	}
	if err := <-conn.done; err == nil {
		t.Error("Run returned nil")
	}
}

// TestStdioLastLineWithoutLineBreak checks a message that the end of the
// input ends.
func TestStdioLastLineWithoutLineBreak(t *testing.T) {
	var out strings.Builder
	r := &screenedReader{src: bufio.NewReader(strings.NewReader(ping("1") + "\n\n" + `{"a":1,"a":2}` + "\n" + ping("2"))), answers: &out, close: func() error { return nil }}
	got, err := io.ReadAll(r)
	if err != nil || string(got) != ping("1")+"\n"+ping("2") {
		t.Errorf("the SDK reads %q, %v", got, err)
	}
	if strings.Count(out.String(), "\n") != 1 || !strings.Contains(out.String(), CodeDuplicateKey) {
		t.Errorf("answers %q", out.String())
	}
}

// TestHTTPRefusalsHaveACode checks the refusals of the guard and those of
// the SDK, which writes plain text.
func TestHTTPRefusalsHaveACode(t *testing.T) {
	endpoint := serveOverHTTP(t, newServer(t, docsFixture(), nil))
	for _, tt := range []struct {
		name, method, body string
		header             map[string]string
		status             int
		code               string
	}{
		{"GET", http.MethodGet, "", nil, 405, CodeMethodNotAllowed},
		{"DELETE", http.MethodDelete, "", nil, 405, CodeMethodNotAllowed},
		{"text", http.MethodPost, "not json", map[string]string{"Content-Type": "text/plain"}, 415, CodeContentTypeUnsupported},
		{"no JSON accepted", http.MethodPost, ping("1"), map[string]string{"Accept": "text/html"}, 400, CodeBadRequest},
		{"an unknown version", http.MethodPost, ping("1"), map[string]string{"Mcp-Protocol-Version": "1999-01-01"}, 400, CodeBadRequest},
		{"not JSON", http.MethodPost, "not json", nil, 400, CodeParseError},
		{"no body", http.MethodPost, "", nil, 400, CodeParseError},
	} {
		req, err := http.NewRequest(tt.method, endpoint, strings.NewReader(tt.body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		for k, v := range tt.header {
			req.Header.Set(k, v)
		}
		res, err := httpClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		var refusal struct {
			Error struct {
				Code any `json:"code"`
				Data struct {
					Code string `json:"code"`
				} `json:"data"`
			} `json:"error"`
		}
		if err := json.Unmarshal(body, &refusal); err != nil {
			t.Errorf("%s: not JSON: %s", tt.name, body)
		}
		if res.StatusCode != tt.status || (refusal.Error.Code != tt.code && refusal.Error.Data.Code != tt.code) ||
			res.Header.Get("Content-Type") != "application/json" {
			t.Errorf("%s: status %d, %s: %s", tt.name, res.StatusCode, res.Header.Get("Content-Type"), body)
		}
	}
}

// otherSpellings returns the spellings of a key that a decoder which ignores
// case takes for it: other letter cases, and the two characters outside
// ASCII that encoding/json folds to a letter, U+017F to s and U+212A to k.
func otherSpellings(key string) []string {
	var out []string
	for _, s := range []string{
		strings.ToUpper(key), strings.ToUpper(key[:1]) + key[1:],
		strings.ReplaceAll(key, "s", "\u017f"), strings.ReplaceAll(key, "k", "\u212a"),
	} {
		if s != key {
			out = append(out, s)
		}
	}
	return out
}

// TestKeysAreMatchedExactly pins that the SDK reads the keys of a message as
// JSON-RPC 2.0 section 2 asks, with regard to case. "method" and "Method"
// are then two keys and not one key twice, so screen lets both through, and
// the server acts on the exact one whichever comes last. If an SDK ignores
// case, this fails, and screen has to refuse such a message.
func TestKeysAreMatchedExactly(t *testing.T) {
	// encoding/json does ignore case: every spelling here is one that some
	// decoder takes for the key.
	for _, key := range []string{"method", "params", "jsonrpc", "cursor", "progressToken", "tasks"} {
		for _, other := range otherSpellings(key) {
			if !strings.EqualFold(key, other) {
				t.Errorf("%q is no spelling of %q", other, key)
			}
		}
	}

	envelope := map[string]string{"jsonrpc": `"2.0"`, "id": "7", "method": `"ping"`, "params": `{"a":1}`}
	wrong := map[string]string{"jsonrpc": `"1.0"`, "id": "8", "method": `"tools/list"`, "params": `{"a":2}`}
	for key := range envelope {
		for _, other := range otherSpellings(key) {
			for _, first := range []bool{true, false} {
				var parts []string
				for k, v := range envelope {
					parts = append(parts, fmt.Sprintf("%q:%s", k, v))
				}
				extra := fmt.Sprintf("%q:%s", other, wrong[key])
				if first {
					parts = append([]string{extra}, parts...)
				} else {
					parts = append(parts, extra)
				}
				text := []byte("{" + strings.Join(parts, ",") + "}")
				if r := screen(text); r != nil {
					t.Errorf("%s: refused: %s", text, r.answer())
				}
				m, err := jsonrpc.DecodeMessage(text)
				req, ok := m.(*jsonrpc.Request)
				if err != nil || !ok || req.Method != "ping" || req.ID.Raw() != int64(7) || string(req.Params) != `{"a":1}` {
					t.Errorf("%s: read as %+v, %v", text, m, err)
				}
			}
		}
	}

	// The keys of params, over a session: the other spelling names something
	// that exists, or nothing, and the exact key decides.
	f := docsFixture()
	f.add("", agentUnit("other"), "OTHER CONTENT")
	conn := reviewOpen(t, newServer(t, f, nil))
	conn.initialize("2025-06-18")
	id := 100
	ask := func(method, params string) string {
		id++
		answer, ok := conn.request(id, method, params)
		if !ok {
			t.Fatalf("%s %s: no answer", method, params)
		}
		return answer
	}
	pair := func(key, value, other, wrong, rest string) []string {
		a, b := fmt.Sprintf("%q:%s", key, value), fmt.Sprintf("%q:%s", other, wrong)
		return []string{"{" + a + "," + b + rest + "}", "{" + b + "," + a + rest + "}"}
	}
	for _, tt := range []struct{ method, key, value, wrong, rest, want string }{
		{"resources/read", "uri", `"knowledge://acme-docs/deploy-guide"`, `"knowledge://acme-docs/other"`, "", "# Deploy"},
		{"tools/call", "name", `"get_unit"`, `"list_manifests"`, `,"arguments":{"unit_id":"deploy-guide"}`, "# Deploy"},
		{"tools/call", "arguments", `{"unit_id":"deploy-guide"}`, `{"unit_id":"other"}`, `,"name":"get_unit"`, "# Deploy"},
	} {
		for _, other := range otherSpellings(tt.key) {
			for _, params := range pair(tt.key, tt.value, other, tt.wrong, tt.rest) {
				if answer := ask(tt.method, params); !strings.Contains(answer, tt.want) || strings.Contains(answer, "OTHER CONTENT") {
					t.Errorf("%s %s: %.300s", tt.method, params, answer)
				}
			}
			// The other spelling alone is a key the server does not know.
			if answer := ask(tt.method, fmt.Sprintf("{%q:%s%s}", other, tt.value, tt.rest)); strings.Contains(answer, "# Deploy") {
				t.Errorf("%s: the key %q is taken for %q: %.300s", tt.method, other, tt.key, answer)
			}
		}
	}
}

// TestCodedWriter gives the writer around the SDK handlers that refuse in
// each way net/http allows. The status always arrives, with one JSON body
// that has a code; an answer that is no refusal is passed on as it is.
func TestCodedWriter(t *testing.T) {
	plain := func(w http.ResponseWriter) { w.Header().Set("Content-Type", "text/plain; charset=utf-8") }
	for name, tt := range map[string]struct {
		handler http.HandlerFunc
		status  int
		code    string // empty: the body is passed on
		body    string
	}{
		"a refusal with a body": {func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", 400) }, 400, CodeBadRequest, "no"},
		"a refusal without a body": {func(w http.ResponseWriter, _ *http.Request) { plain(w); w.WriteHeader(405) },
			405, CodeMethodNotAllowed, "Method Not Allowed"},
		"a status and nothing else": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) },
			500, CodeInternalError, "Internal Server Error"},
		"a flush before the body": {func(w http.ResponseWriter, _ *http.Request) {
			plain(w)
			w.WriteHeader(415)
			_ = http.NewResponseController(w).Flush()
			_, _ = io.WriteString(w, "no")
		}, 415, CodeContentTypeUnsupported, "no"},
		"a length of the plain text": {func(w http.ResponseWriter, _ *http.Request) {
			plain(w)
			w.Header().Set("Content-Length", "2")
			w.WriteHeader(400)
			_, _ = io.WriteString(w, "no")
		}, 400, CodeBadRequest, "no"},
		"two statuses and two writes": {func(w http.ResponseWriter, _ *http.Request) {
			plain(w)
			w.WriteHeader(400)
			w.WriteHeader(500)
			_, _ = io.WriteString(w, "first")
			_, _ = io.WriteString(w, "second")
		}, 400, CodeBadRequest, "first"},
		"accepted, without a body": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(202) }, 202, "", ""},
		"a JSON error": {func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			_, _ = io.WriteString(w, "{}")
		}, 400, "", "{}"},
		"nothing at all": {func(http.ResponseWriter, *http.Request) {}, 200, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			g := &httpGuard{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				coded := &codedWriter{ResponseWriter: w, guard: g}
				tt.handler(coded, r)
				coded.finish()
			}))
			defer srv.Close()
			res, err := srv.Client().Get(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			body, err := io.ReadAll(res.Body)
			want := tt.body
			if tt.code != "" {
				want = string(refusalBody(tt.code, tt.body))
			}
			if err != nil || res.StatusCode != tt.status || string(body) != want {
				t.Errorf("status %d, body %q, %v; want %d, %q", res.StatusCode, body, err, tt.status, want)
			}
			if tt.code != "" && res.Header.Get("Content-Type") != "application/json" {
				t.Errorf("Content-Type %q", res.Header.Get("Content-Type"))
			}
		})
	}
}

// FuzzScreen checks the screen against a second reading of the text: what
// it lets through is JSON-RPC, has no key twice and is within the limits.
func FuzzScreen(f *testing.F) {
	f.Add([]byte(ping("7")))
	f.Add([]byte("[" + ping("1") + "," + ping("2") + "]"))
	f.Add([]byte(`{"jsonrpc":"2.0","id":7,"method":"ping","\u006dethod":"x"}`))
	f.Add([]byte(nested(maxMessageDepth + 1)))
	f.Add([]byte("\xff{}"))
	f.Add([]byte("\f{\"jsonrpc\":\"2.0\",\"method\":\"\"}"))
	f.Add([]byte(`{"jsonrpc":"2.0","id":7,"method":"ping","Method":"x","param\u017f":{},"PARAMS":{},"ID":8}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		r := screen(data)
		if r != nil {
			if !json.Valid(r.answer()) || r.code == "" {
				t.Fatalf("the answer %s", r.answer())
			}
			return
		}
		dup, deepest, err := reviewDuplicate(reviewDecoder(data), 0)
		if err != nil || dup || deepest > maxMessageDepth {
			t.Fatalf("let through: duplicate %v, depth %d, %v: %q", dup, deepest, err, data)
		}
		var batch []json.RawMessage
		if json.Unmarshal(data, &batch) != nil {
			batch = []json.RawMessage{data}
		}
		if len(batch) == 0 || len(batch) > maxBatchMessages {
			t.Fatalf("let through a batch of %d", len(batch))
		}
		for _, one := range batch {
			m, err := jsonrpc.DecodeMessage(one)
			if err != nil {
				t.Fatalf("let through %q: %v", one, err)
			}
			// The SDK must read the keys that screen checked, and no other.
			var keys map[string]json.RawMessage
			if err := json.Unmarshal(one, &keys); err != nil {
				t.Fatal(err)
			}
			req, isRequest := m.(*jsonrpc.Request)
			if _, has := keys["method"]; has != isRequest {
				t.Fatalf("%q: the SDK sees a method: %v, screen: %v", one, isRequest, has)
			}
			if isRequest && (req.ID.IsValid() != (requestID(one) != nil) || !bytes.Equal(req.Params, keys["params"])) {
				t.Fatalf("%q: the SDK reads the id %v and the params %q", one, req.ID, req.Params)
			}
		}
	})
}
