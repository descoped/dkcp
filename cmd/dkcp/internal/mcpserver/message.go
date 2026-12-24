package mcpserver

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
)

// This file reads the raw text of a message before the SDK does. The SDK
// decodes a message into Go values, and what is wrong with the text is then
// gone: a key given twice has the last value, and the size of a batch is
// known when its requests already run. The HTTP guard and the stdio reader
// both call screen, so the two transports refuse the same messages.

// Limits on one message.
const (
	// maxMessageBytes bounds one message: an HTTP request body, or a line
	// over stdio. The largest valid tool call is a few kilobytes.
	maxMessageBytes = maxRequestBodyBytes
	// maxBatchMessages is the number of messages in one batch. A client that
	// opens a conversation sends a handful of list requests together; sixteen
	// leaves room for that. A tool call can answer with a megabyte, so a
	// batch multiplies the work a small request asks for.
	maxBatchMessages = 16
	// maxMessageDepth is how deeply a message may be nested. The arguments
	// of a tool, limited by maxArgumentDepth, are at depth three.
	maxMessageDepth = 64
	// maxRequestIDBytes bounds the id of a request, which is repeated in its
	// answer, and maxMethodBytes the name of a method, which is repeated in
	// the error for one that is not known.
	maxRequestIDBytes = 256
	maxMethodBytes    = 256
)

// messageRefusal says why a message does not reach the SDK.
type messageRefusal struct {
	rpcCode int64
	code    string
	message string
	// id is the id of the refused request as the client wrote it, or nil
	// when it is not known.
	id json.RawMessage
	// broken means the text is not a JSON-RPC message at all, so that a
	// reader of a stream cannot trust what follows it.
	broken bool
}

// answer is the JSON-RPC response for the refusal, without a line break. It
// is written by hand because the SDK's encoder leaves out an id that is
// null, and JSON-RPC 2.0 section 5 requires it.
func (r *messageRefusal) answer() []byte {
	id := r.id
	if id == nil {
		id = json.RawMessage("null")
	}
	out, err := json.Marshal(struct {
		Version string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Error   *jsonrpc.Error  `json:"error"`
	}{"2.0", id, codedError(r.rpcCode, r.code, r.message)})
	if err != nil {
		return []byte(`{"jsonrpc":"2.0","id":null,"error":{"code":-32603,"message":"internal error","data":{"code":"` + CodeInternalError + `"}}}`)
	}
	return out
}

func invalidRequest(message string) *messageRefusal {
	return &messageRefusal{rpcCode: jsonrpc.CodeInvalidRequest, code: CodeInvalidRequest, message: message}
}

func messageTooLarge() *messageRefusal {
	return &messageRefusal{rpcCode: jsonrpc.CodeInvalidRequest, code: CodeRequestTooLarge, broken: true,
		message: fmt.Sprintf("the message is larger than %d bytes", maxMessageBytes)}
}

// screen checks one message, or one batch, and returns nil when the SDK may
// read it. raw has at most maxMessageBytes.
func screen(raw []byte) *messageRefusal {
	raw = trimJSON(raw)
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return &messageRefusal{rpcCode: jsonrpc.CodeParseError, code: CodeParseError, broken: true,
			message: "the message is not JSON in UTF-8"}
	}
	switch problem, key := walkJSON(raw, maxMessageDepth, maxBatchMessages); problem {
	case jsonFine:
	case jsonTooLong:
		return &messageRefusal{rpcCode: jsonrpc.CodeInvalidRequest, code: CodeBatchTooLarge,
			message: fmt.Sprintf("the batch has more than %d messages; none of them was run", maxBatchMessages)}
	case jsonTooDeep:
		return &messageRefusal{rpcCode: jsonrpc.CodeInvalidRequest, code: CodeMessageTooDeep, id: requestID(raw),
			message: fmt.Sprintf("the message is nested more than %d levels deep", maxMessageDepth)}
	case jsonDuplicateKey:
		return &messageRefusal{rpcCode: jsonrpc.CodeInvalidRequest, code: CodeDuplicateKey, id: requestID(raw),
			message: fmt.Sprintf("the key %q is given more than once in one object", clean(key, 64))}
	default:
		return &messageRefusal{rpcCode: jsonrpc.CodeParseError, code: CodeParseError, broken: true,
			message: "the message is not JSON in UTF-8"}
	}

	if raw[0] != '[' {
		return screenOne(raw)
	}
	var batch []json.RawMessage
	if err := json.Unmarshal(raw, &batch); err != nil || len(batch) == 0 {
		r := invalidRequest("a batch must hold at least one message")
		r.broken = true
		return r
	}
	ids := map[string]bool{}
	for _, one := range batch {
		if r := screenOne(one); r != nil {
			r.id = nil // the refusal is of the whole batch
			return r
		}
		// The answers of a batch are told apart by their ids only.
		if id := requestID(one); id != nil {
			if ids[string(id)] {
				return invalidRequest("two requests of the batch have the same id; none of them was run")
			}
			ids[string(id)] = true
		}
	}
	return nil
}

// trimJSON removes the white space of JSON (RFC 8259 section 2) from both
// ends. bytes.TrimSpace also removes a form feed and U+00A0, for example,
// which the SDK then finds in the message and cannot read.
func trimJSON(raw []byte) []byte { return bytes.Trim(raw, " \t\r\n") }

// screenOne checks what is one JSON value and has no key twice.
func screenOne(raw []byte) *messageRefusal {
	if _, err := jsonrpc.DecodeMessage(raw); err != nil {
		r := invalidRequest("the message is not a JSON-RPC 2.0 message")
		r.id, r.broken = requestID(raw), true
		return r
	}
	// A map keeps the keys as they are; a struct would also match "ID".
	var head map[string]json.RawMessage
	if err := json.Unmarshal(raw, &head); err != nil {
		r := invalidRequest("the message is not a JSON-RPC 2.0 message")
		r.broken = true
		return r
	}
	if len(head["id"]) > maxRequestIDBytes {
		return invalidRequest(fmt.Sprintf("the id of the request is longer than %d bytes", maxRequestIDBytes))
	}
	if len(head["method"]) > maxMethodBytes+2 {
		// The two bytes are the quotes; an escape counts as it is written.
		r := invalidRequest(fmt.Sprintf("the name of the method is longer than %d bytes", maxMethodBytes))
		r.id = requestID(raw)
		return r
	}
	return nil
}

// requestID returns the id of a request object as it is written, when the
// object has exactly one, it is a string or a number and it is not too
// long. raw is valid JSON.
func requestID(raw []byte) json.RawMessage {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil
	}
	var id json.RawMessage
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil
		}
		if key == "id" {
			if id != nil {
				return nil
			}
			id = v
		}
	}
	if len(id) == 0 || len(id) > maxRequestIDBytes || (id[0] != '"' && id[0] != '-' && (id[0] < '0' || id[0] > '9')) {
		return nil
	}
	return id
}

// jsonProblem is what walkJSON found.
type jsonProblem int

const (
	jsonFine jsonProblem = iota
	jsonInvalid
	jsonTooDeep
	jsonTooLong
	jsonDuplicateKey
)

// walkJSON reads one JSON document token by token and reports the first
// problem: an object with the same key twice (key then names it), nesting
// deeper than maxDepth, or, when the document is a list, more than maxItems
// items in it. Keys are compared as decoded strings, so "a" and "\u0061"
// are one key. The work is bounded by the size of the document, which the
// transport has already limited.
func walkJSON(raw []byte, maxDepth, maxItems int) (problem jsonProblem, key string) {
	// frame is one open object or array. wantKey says that the next token of
	// an object is a key.
	type frame struct {
		object  bool
		wantKey bool
		keys    map[string]bool
	}
	var stack []frame
	items := 0
	// began and ended mark the start and the end of a value.
	began := func() bool {
		if len(stack) == 1 && !stack[0].object {
			items++
		}
		return items <= maxItems
	}
	ended := func() {
		if n := len(stack); n > 0 && stack[n-1].object {
			stack[n-1].wantKey = true
		}
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // a number is not parsed here, so its size cannot fail the walk
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return jsonFine, ""
		}
		if err != nil {
			return jsonInvalid, ""
		}
		if d, ok := tok.(json.Delim); ok {
			if d == '}' || d == ']' {
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
				ended()
				continue
			}
			if !began() {
				return jsonTooLong, ""
			}
			if len(stack) == maxDepth {
				return jsonTooDeep, ""
			}
			stack = append(stack, frame{object: d == '{', wantKey: d == '{'})
			continue
		}
		if n := len(stack); n > 0 && stack[n-1].wantKey {
			f := &stack[n-1]
			name, _ := tok.(string)
			if f.keys[name] {
				return jsonDuplicateKey, name
			}
			if f.keys == nil {
				f.keys = map[string]bool{}
			}
			f.keys[name] = true
			f.wantKey = false
			continue
		}
		if !began() {
			return jsonTooLong, ""
		}
		ended()
	}
}

// screenedReader is the reading end of the stdio transport: it gives the
// SDK only the lines that screen lets through, and answers the others
// itself.
//
// A line that is a JSON-RPC message and breaks a rule is answered and
// dropped, and the session goes on. A line that is no such message is
// answered and then given to the SDK, which ends the session: after it the
// reader and the client may not agree where a message starts.
type screenedReader struct {
	src *bufio.Reader
	// answers is the writer the SDK writes to, too.
	answers io.Writer
	close   func() error

	line []byte // what is left of the line that is being read
	err  error  // set at the end of the input
}

// Read implements io.Reader. The SDK calls it from one goroutine.
func (r *screenedReader) Read(p []byte) (int, error) {
	for len(r.line) == 0 {
		if r.err != nil {
			return 0, r.err
		}
		if err := r.next(); err != nil {
			r.err = err
		}
	}
	n := copy(p, r.line)
	r.line = r.line[n:]
	return n, nil
}

// next reads one line into r.line, or leaves r.line empty when the line is
// blank or was refused.
func (r *screenedReader) next() error {
	var line []byte
	for {
		part, err := r.src.ReadSlice('\n')
		line = append(line, part...)
		if len(bytes.TrimRight(line, "\r\n")) > maxMessageBytes {
			if werr := r.refuse(messageTooLarge()); werr != nil {
				return werr
			}
			return fmt.Errorf("%s: a message is larger than %d bytes", CodeRequestTooLarge, maxMessageBytes)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if len(trimJSON(line)) > 0 {
			refusal := screen(line)
			if refusal != nil {
				if werr := r.refuse(refusal); werr != nil {
					return werr
				}
			}
			if refusal == nil || refusal.broken {
				r.line = line
			}
		}
		return err
	}
}

func (r *screenedReader) refuse(refusal *messageRefusal) error {
	_, err := r.answers.Write(append(refusal.answer(), '\n'))
	return err
}

// Close implements io.Closer.
func (r *screenedReader) Close() error { return r.close() }

// lockedWriter lets the SDK and the screenedReader write to one stream. Each
// writes a whole line with one call.
type lockedWriter struct {
	mu sync.Mutex
	io.WriteCloser
}

// Write implements io.Writer.
func (w *lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.WriteCloser.Write(p)
}

// screenBody reads the body of an HTTP request and screens it. It answers a
// request it refuses, and returns false then. The body the SDK reads is the
// one that was checked.
func (g *httpGuard) screenBody(w http.ResponseWriter, r *http.Request) bool {
	mediaType, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";")
	if !strings.EqualFold(strings.TrimSpace(mediaType), "application/json") {
		g.refuse(w, r, http.StatusUnsupportedMediaType, CodeContentTypeUnsupported, "the Content-Type must be application/json")
		return false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMessageBytes))
	status, refusal := http.StatusBadRequest, (*messageRefusal)(nil)
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		status, refusal = http.StatusRequestEntityTooLarge, messageTooLarge()
	case err != nil:
		g.refuse(w, r, http.StatusBadRequest, CodeRequestUnreadable, "the request body could not be read")
		return false
	default:
		refusal = screen(body)
	}
	if refusal != nil {
		g.log.Warn("HTTP request refused", "code", refusal.code, "remote", r.RemoteAddr, "method", r.Method)
		g.write(w, status, refusal.answer())
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return true
}
