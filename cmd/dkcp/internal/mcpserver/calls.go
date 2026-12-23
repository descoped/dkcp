package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Every request of a client runs under the rules of this file: it has a
// deadline, it is cancelled when the client goes away and when the server
// stops, only so many run at a time, its answer has a largest size, and a
// panic in it ends that request and nothing else. The SDK has no option for
// any of these, so they are in a receiving middleware around its handlers.
//
// What cannot be stopped: Go has no way to end a goroutine from outside. A
// catalog call that ignores its context goes on after the client has its
// error. It keeps its place among the maxCallsInFlight until it returns, so
// at most that many are ever left running; when all places are taken this
// way the server answers server_busy. A panic in a goroutine that the
// catalog starts itself, and a fatal error of the Go runtime, still end the
// process: only the goroutine that panics can recover.

const (
	// DefaultCallTimeout is how long one request may take, from its arrival
	// to its answer, unless Config.CallTimeout says otherwise. A read of a
	// local file and a search in memory take milliseconds. Twenty seconds is
	// long enough for a slow disk or a network file system, and shorter than
	// the minute after which common clients give up, so the client gets an
	// error with a code and not a connection that says nothing.
	DefaultCallTimeout = 20 * time.Second

	// maxCallsInFlight is the number of requests that run at a time in the
	// whole server, those left running by a catalog that ignores its context
	// included.
	maxCallsInFlight = 32
	// maxCallsPerConnection is the number of requests of one HTTP request (a
	// batch) or of one stdio session that run at a time.
	maxCallsPerConnection = 4
	// maxCallsWaiting is the number of requests that wait for a place. One
	// more is refused with server_busy.
	maxCallsWaiting = 128
	// maxAnswerBytes bounds one HTTP answer, the answers of a batch together,
	// and one answer over stdio. The largest answer for a unit of the default
	// content limit is about 12 MiB: get_unit returns the text twice, as text
	// and as structured content, and JSON writes a control character in six
	// bytes.
	maxAnswerBytes = 16 << 20
	// answerReserveBytes is the part of maxAnswerBytes that is not for
	// results: the JSON-RPC envelopes and ids of a batch, and the short errors
	// that replace results that do not fit.
	answerReserveBytes = 64 << 10

	// stopGrace is how long Run waits for the SDK to end a session after its
	// context is cancelled.
	stopGrace = 5 * time.Second
)

// BusyErrorCode is the JSON-RPC error code of a request the server did not
// start because too many others run or wait. The request may be sent again.
// The stable code CodeServerBusy is in the error's data.
const BusyErrorCode = -32051

// Errors that say why a call ended without a result of its own.
var (
	errPanicked = errors.New("the call panicked")
	errTimeout  = errors.New("the call took longer than the server allows")
	errBusy     = errors.New("too many calls run or wait")
	errGone     = errors.New("the client is gone or the server is stopping")
)

// codedError is a JSON-RPC error whose data holds a stable code.
func codedError(rpcCode int64, code, message string) *jsonrpc.Error {
	data, err := json.Marshal(map[string]string{"code": code})
	if err != nil {
		data = nil // a map of two strings always encodes
	}
	return &jsonrpc.Error{Code: rpcCode, Message: message, Data: data}
}

// callError is the answer to a call that ended with one of the errors above.
// It says nothing about the cause: that is in the log.
func callError(err error) error {
	switch {
	case errors.Is(err, errPanicked):
		return codedError(jsonrpc.CodeInternalError, CodeInternalError, "the request failed inside the server")
	case errors.Is(err, errTimeout):
		return codedError(jsonrpc.CodeInternalError, CodeCallTimeout, "the request took longer than the server allows")
	case errors.Is(err, errBusy):
		return codedError(BusyErrorCode, CodeServerBusy, "the server is busy; send the request again later")
	case errors.Is(err, errGone):
		return codedError(jsonrpc.CodeInternalError, CodeCallCancelled, "the request was cancelled")
	default:
		return err
	}
}

// calls counts the requests of the whole server.
type calls struct {
	timeout time.Duration
	log     *slog.Logger
	running chan struct{}
	waiting chan struct{}
}

func newCalls(timeout time.Duration, log *slog.Logger) *calls {
	return &calls{
		timeout: timeout,
		log:     log,
		running: make(chan struct{}, maxCallsInFlight),
		waiting: make(chan struct{}, maxCallsWaiting),
	}
}

// connection is what the requests of one HTTP request or of one stdio
// session share. It reaches the middleware as a value of the context: the
// SDK hides the end of that context from a handler for the older protocol
// versions, and passes its values on.
type connection struct {
	// life is done when the client is gone or the server stops.
	life  context.Context
	slots chan struct{}
	// budget is what is left of maxAnswerBytes for the answers of one HTTP
	// request. It is nil for a session, where each answer has its own.
	budget *atomic.Int64
}

type connectionKey struct{}

// withConnection returns ctx with a new connection whose life is ctx.
func withConnection(ctx context.Context, oneAnswer bool) context.Context {
	c := &connection{life: ctx, slots: make(chan struct{}, maxCallsPerConnection)}
	if oneAnswer {
		c.budget = new(atomic.Int64)
		c.budget.Store(maxAnswerBytes - answerReserveBytes)
	}
	return context.WithValue(ctx, connectionKey{}, c)
}

// fits reports whether an answer of n bytes fits, and takes it from the
// budget when it does.
func (c *connection) fits(n int64) bool {
	if c.budget == nil {
		return n <= maxAnswerBytes-answerReserveBytes
	}
	for {
		left := c.budget.Load()
		if n > left {
			return false
		}
		if c.budget.CompareAndSwap(left, left-n) {
			return true
		}
	}
}

// guardCalls is the outermost receiving middleware.
func (s *Server) guardCalls(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		run := func(ctx context.Context) (mcp.Result, error) { return next(ctx, method, req) }
		if isImmediate(method) {
			res, err := protect(ctx, s.log, method, run)
			return res, callError(err)
		}
		conn, _ := ctx.Value(connectionKey{}).(*connection)
		if conn == nil {
			conn, _ = withConnection(ctx, false).Value(connectionKey{}).(*connection)
		}
		res, err := bounded(ctx, s.calls, conn, method, run)
		if err != nil {
			err = callError(err)
		}
		if !conn.fits(answerSize(res, err)) {
			s.log.Warn("an answer is over the limit and was replaced by an error", "method", method, "limit", maxAnswerBytes)
			return nil, codedError(jsonrpc.CodeInternalError, CodeAnswerTooLarge,
				fmt.Sprintf("the answer, or the answers of the batch together, would be larger than %d bytes", maxAnswerBytes))
		}
		return res, err
	}
}

// isImmediate reports whether a method runs at once, without a place among
// the calls in flight. These methods never reach the catalog, and a client
// that finds no answer to a ping takes the server for dead.
func isImmediate(method string) bool {
	return method == "initialize" || method == "ping" || strings.HasPrefix(method, "notifications/")
}

// answerSize is the number of bytes an answer takes as JSON.
func answerSize(res mcp.Result, err error) int64 {
	if err != nil {
		var coded *jsonrpc.Error
		if errors.As(err, &coded) && coded != nil {
			return int64(len(coded.Data)) + stringSize(coded.Message)
		}
		return stringSize(err.Error())
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return 0 // the SDK cannot encode it either and answers with an error
	}
	return int64(len(raw))
}

func stringSize(s string) int64 {
	raw, err := json.Marshal(s)
	if err != nil {
		return int64(len(s))
	}
	return int64(len(raw))
}

// bounded runs f as one call: with a deadline that starts now, with a place
// on the connection and in the server, and cancelled when the connection
// ends. It returns when f does or when the context ends, whichever is first.
func bounded[T any](ctx context.Context, c *calls, conn *connection, name string, f func(context.Context) (T, error)) (T, error) {
	var none T
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	timer := time.AfterFunc(c.timeout, func() { cancel(errTimeout) })
	defer timer.Stop()
	defer context.AfterFunc(conn.life, func() { cancel(errGone) })()

	if err := c.admit(ctx, conn); err != nil {
		return none, err
	}
	// The place on the connection is free when the call is answered, the
	// place in the server when the work has ended.
	defer func() { <-conn.slots }()

	type outcome struct {
		v   T
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		// Set first: runtime.Goexit in f runs the deferred function and
		// returns from nothing.
		out := outcome{err: errPanicked}
		defer func() {
			<-c.running
			done <- out
		}()
		out.v, out.err = protect(ctx, c.log, name, f)
	}()
	var out outcome
	select {
	case out = <-done:
	case <-ctx.Done():
		select {
		case out = <-done:
		default:
			cause, level := ended(ctx), slog.LevelInfo
			if errors.Is(cause, errTimeout) {
				level = slog.LevelWarn
			}
			c.log.Log(ctx, level, "a call was left behind", "call", name, "cause", cause)
			return none, cause
		}
	}
	// An error after the context ended is the end of the context, unless it
	// is an answer already.
	var coded *jsonrpc.Error
	if out.err != nil && ctx.Err() != nil && !errors.As(out.err, &coded) && !errors.Is(out.err, errPanicked) {
		return none, ended(ctx)
	}
	return out.v, out.err
}

// ended says why a context ended.
func ended(ctx context.Context) error {
	if errors.Is(context.Cause(ctx), errTimeout) {
		return errTimeout
	}
	return errGone
}

// admit waits for a place on the connection and then in the server. The
// caller frees both.
func (c *calls) admit(ctx context.Context, conn *connection) error {
	if ctx.Err() != nil {
		return ended(ctx)
	}
	select {
	case conn.slots <- struct{}{}:
		select {
		case c.running <- struct{}{}:
			return nil
		default:
			<-conn.slots
		}
	default:
	}
	select {
	case c.waiting <- struct{}{}:
		defer func() { <-c.waiting }()
	default:
		return errBusy
	}
	select {
	case conn.slots <- struct{}{}:
	case <-ctx.Done():
		return waited(ctx)
	}
	select {
	case c.running <- struct{}{}:
		return nil
	case <-ctx.Done():
		<-conn.slots
		return waited(ctx)
	}
}

// waited says why a call that never got a place ended.
func waited(ctx context.Context) error {
	if err := ended(ctx); !errors.Is(err, errTimeout) {
		return err
	}
	return errBusy
}

// Bounds on what one panic writes to the log.
const (
	maxPanicRunes = 1000
	maxStackBytes = 8 << 10
)

// protect runs f and turns a panic, and a runtime.Goexit, into errPanicked.
// The value and the stack go to the log and nowhere else.
func protect[T any](ctx context.Context, log *slog.Logger, name string, f func(context.Context) (T, error)) (v T, err error) {
	finished := false
	defer func() {
		if finished {
			return
		}
		value := recover()
		stack := debug.Stack()
		if len(stack) > maxStackBytes {
			stack = stack[:maxStackBytes]
		}
		var none T
		v, err = none, errPanicked
		log.Error("a call panicked", "call", name, "panic", clean(fmt.Sprint(value), maxPanicRunes), "stack", string(stack))
	}()
	v, err = f(ctx)
	finished = true
	return v, err
}
