package netguard

import (
	"io"
	"math"
	"strings"
	"testing"
	"time"
)

// TestLargestResponseLimitDoesNotOverflow is the review's input: a size
// limit of the largest int64, which a caller writes for "no limit". The
// read computed remaining+1, which overflows to a negative number, and
// sliced the buffer with it: the first Read of the body panicked.
//
// Rule: a limit of the largest value means no limit, and a limit just below
// it is a limit like any other.
func TestLargestResponseLimitDoesNotOverflow(t *testing.T) {
	for _, max := range []int64{math.MaxInt64, math.MaxInt64 - 1} {
		body := &limitedBody{body: io.NopCloser(strings.NewReader("abc")), remaining: max, max: max}
		got, err := io.ReadAll(body)
		if err != nil || string(got) != "abc" {
			t.Errorf("limit %d: body %q, err %v", max, got, err)
		}
	}

	// The same through the client, as a caller meets it.
	srv := newTLSServer(t, nil)
	client := newClient(Options{MaxResponseBytes: math.MaxInt64, Timeout: 5 * time.Second}, hooksFor(srv))
	if body, err := get(t, client, srv.URL); err != nil || body != "ok" {
		t.Errorf("through the client: body %q, err %v", body, err)
	}
}
