package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/store"
)

var testNow = time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)

// newTestServer wires a Server over a fresh temp spool and points CCMON_DIR at it.
func newTestServer(t *testing.T, events ...event.Event) *Server {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CCMON_DIR", dir)
	eventsDir := filepath.Join(dir, "events")
	if err := os.MkdirAll(eventsDir, 0o755); err != nil {
		t.Fatalf("mkdir events: %v", err)
	}
	st := store.New(eventsDir)
	for _, e := range events {
		if err := st.Append(e); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	return NewServer(st, nil)
}

func getBody(t *testing.T, url string) (string, int) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("get %s: %v", url, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(data), resp.StatusCode
}

func TestStateEndpoint(t *testing.T) {
	start := testNow.Add(-2 * time.Minute)
	end := testNow.Add(-1 * time.Minute)
	s := newTestServer(t,
		event.Event{V: 1, TS: start, Harness: "claude-code", SessionID: "sess-1", Project: "proj-a", Kind: event.KindSessionStarted},
		event.Event{V: 1, TS: end, Harness: "claude-code", SessionID: "sess-1", Project: "proj-a", Kind: event.KindSessionEnded},
	)
	s.now = func() time.Time { return testNow }

	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/state")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content-type = %q, want application/json", ct)
	}
	var got engine.State
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Sessions) != 1 {
		t.Fatalf("sessions = %d, want 1", len(got.Sessions))
	}
	sess := got.Sessions[0]
	if sess.ID != "sess-1" {
		t.Errorf("id = %q, want sess-1", sess.ID)
	}
	if sess.Status != engine.SessionEnded {
		t.Errorf("status = %q, want %q", sess.Status, engine.SessionEnded)
	}
	if sess.Project != "proj-a" {
		t.Errorf("project = %q, want proj-a", sess.Project)
	}
	if !sess.LastActivity.Equal(end) {
		t.Errorf("last_activity = %v, want %v", sess.LastActivity, end)
	}
}

func TestTaskOutputEndpoint(t *testing.T) {
	outFile := filepath.Join(t.TempDir(), "t1.output")
	if err := os.WriteFile(outFile, []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatalf("write output: %v", err)
	}
	base := testNow.Add(-time.Minute)
	s := newTestServer(t,
		event.Event{V: 1, TS: base, Harness: "claude-code", SessionID: "sess-1", Kind: event.KindSessionStarted},
		event.Event{V: 1, TS: base.Add(time.Second), Harness: "claude-code", SessionID: "sess-1",
			Kind: event.KindTaskStarted,
			Task: &event.TaskRef{ID: "t1", Type: event.TaskShell, Title: "echo hi", OutputRef: outFile}},
		event.Event{V: 1, TS: base.Add(2 * time.Second), Harness: "claude-code", SessionID: "sess-1",
			Kind: event.KindTaskStarted,
			Task: &event.TaskRef{ID: "t2", Type: event.TaskShell, Title: "no output"}},
	)
	s.now = func() time.Time { return testNow }

	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	// existing output file, last 2 lines
	body, code := getBody(t, ts.URL+"/api/tasks/t1/output?tail=2")
	if code != http.StatusOK {
		t.Fatalf("t1 status = %d, want 200", code)
	}
	if body != "line2\nline3" {
		t.Errorf("t1 body = %q, want %q", body, "line2\nline3")
	}

	// unknown id -> 404
	if _, code := getBody(t, ts.URL+"/api/tasks/does-not-exist/output"); code != http.StatusNotFound {
		t.Errorf("missing id status = %d, want 404", code)
	}

	// task without output_ref -> 200 empty
	body, code = getBody(t, ts.URL+"/api/tasks/t2/output")
	if code != http.StatusOK {
		t.Fatalf("t2 status = %d, want 200", code)
	}
	if body != "" {
		t.Errorf("t2 body = %q, want empty", body)
	}
}
