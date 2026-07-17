package api

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
)

func TestSSEStateUpdate(t *testing.T) {
	s := newTestServer(t) // empty spool
	s.now = func() time.Time { return testNow }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.runLoop(ctx)

	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("connect sse: %v", err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type = %q, want text/event-stream", ct)
	}
	reader := bufio.NewReader(resp.Body)

	// initial state event (empty spool -> no sessions)
	first := readSSEEvent(t, reader)
	if !strings.Contains(first, "event: state") {
		t.Fatalf("first event missing state marker: %q", first)
	}

	// append a new session, then nudge to shorten latency
	if err := s.store.Append(event.Event{
		V: 1, TS: testNow, Harness: "claude-code", SessionID: "sess-live",
		Kind: event.KindSessionStarted,
	}); err != nil {
		t.Fatalf("append: %v", err)
	}
	if _, err := http.Post(ts.URL+"/api/nudge", "", nil); err != nil {
		t.Fatalf("nudge: %v", err)
	}

	// next state event must include the new session
	got := readSSEEvent(t, reader)
	if !strings.Contains(got, "sess-live") {
		t.Fatalf("update event missing new session: %q", got)
	}
}

// readSSEEvent reads one SSE event (up to a blank line) with a 2s deadline.
func readSSEEvent(t *testing.T, r *bufio.Reader) string {
	t.Helper()
	type result struct {
		text string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		var b strings.Builder
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				ch <- result{b.String(), err}
				return
			}
			if line == "\n" {
				ch <- result{b.String(), nil}
				return
			}
			b.WriteString(line)
		}
	}()
	select {
	case res := <-ch:
		if res.err != nil {
			t.Fatalf("read sse: %v", res.err)
		}
		return res.text
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for sse event")
		return ""
	}
}
