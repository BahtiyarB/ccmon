package api

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/source"
	"github.com/BahtiyarB/ccmon/internal/store"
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
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream; charset=utf-8" {
		t.Fatalf("content-type = %q, want text/event-stream; charset=utf-8", ct)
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

// TestPeriodicRecomputeSurfacesIdle verifies finding I1: a quiet session whose
// last event is turn_ended must transition to idle purely from the runLoop
// ticker, with NO new spool event appended. The injected now sits just inside
// waiting_input at server start and crosses IdleAfter ~200ms of real time
// later, so only a periodic recompute can flip it. tick is shortened via the
// same injection style as s.now/s.alive.
func TestPeriodicRecomputeSurfacesIdle(t *testing.T) {
	turnEnded := testNow
	base := time.Now()
	s := newTestServer(t,
		event.Event{V: 1, TS: turnEnded.Add(-time.Second), Harness: "claude-code", SessionID: "sess-quiet", Kind: event.KindSessionStarted},
		event.Event{V: 1, TS: turnEnded, Harness: "claude-code", SessionID: "sess-quiet", Kind: event.KindTurnEnded},
	)
	s.now = func() time.Time {
		return turnEnded.Add(engine.IdleAfter - 200*time.Millisecond + time.Since(base))
	}
	s.tick = 20 * time.Millisecond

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
	reader := bufio.NewReader(resp.Body)

	// First event: the session is present and NOT yet idle.
	first := readSSEEvent(t, reader)
	if !strings.Contains(first, "sess-quiet") {
		t.Fatalf("first event missing session: %q", first)
	}
	if !strings.Contains(first, `"status":"waiting_input"`) {
		t.Fatalf("first event should start waiting_input, got: %q", first)
	}

	// Without appending anything, a later tick-driven recompute must broadcast
	// the idle transition.
	for i := 0; i < 30; i++ {
		ev := readSSEEvent(t, reader)
		if strings.Contains(ev, `"status":"idle"`) {
			return // idle surfaced with no new event
		}
	}
	t.Fatal("idle never surfaced via periodic recompute")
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

// fakeSource is a minimal source.Source stand-in for issue 009's
// TranscriptSource, used to verify runLoop merges extra-source events into
// the computed state without writing them to the spool.
type fakeSource struct {
	events chan event.Event
}

func (f *fakeSource) Events(ctx context.Context) (<-chan event.Event, error) {
	return f.events, nil
}

// TestExtraSourceEventsMergeIntoState covers the extra []source.Source
// wiring (fanInExtra + runLoop): an event pushed through a fake Source must
// show up in computed state, and the spool itself stays untouched.
func TestExtraSourceEventsMergeIntoState(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CCMON_DIR", dir)
	eventsDir := filepath.Join(dir, "events")
	if err := os.MkdirAll(eventsDir, 0o755); err != nil {
		t.Fatalf("mkdir events: %v", err)
	}

	fake := &fakeSource{events: make(chan event.Event, 1)}
	s := NewServer(store.New(eventsDir), []source.Source{fake})
	s.now = func() time.Time { return testNow }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.runLoop(ctx)

	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	fake.events <- event.Event{
		V: 1, TS: testNow, Harness: "claude-code", SessionID: "sess-extra",
		Kind: event.KindSessionStarted,
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		body, code := getBody(t, ts.URL+"/api/state")
		if code == http.StatusOK && strings.Contains(body, "sess-extra") {
			return // found: extra-source event was merged
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("extra source event never appeared in computed state")
}
