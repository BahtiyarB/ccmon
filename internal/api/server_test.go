package api

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/paths"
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
	if ct := resp.Header.Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("content-type = %q, want application/json; charset=utf-8", ct)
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

func TestHostHeaderAllowlist(t *testing.T) {
	s := newTestServer(t,
		event.Event{V: 1, TS: testNow.Add(-time.Minute), Harness: "claude-code", SessionID: "sess-1", Project: "proj-a", Kind: event.KindSessionStarted},
	)
	s.now = func() time.Time { return testNow }
	h := s.routes()

	cases := []struct {
		name string
		host string
		want int
	}{
		{"loopback ip with port", "127.0.0.1:8787", http.StatusOK},
		{"localhost with port", "localhost:8787", http.StatusOK},
		{"loopback ip no port", "127.0.0.1", http.StatusOK},
		{"rebinding attacker host", "attacker.example", http.StatusForbidden},
		{"attacker host with port", "attacker.example:8787", http.StatusForbidden},
		{"empty host", "", http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/state", nil)
			req.Host = tc.host
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("Host %q -> status %d, want %d", tc.host, rec.Code, tc.want)
			}
		})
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

func TestTaskOutputEndpointStripsCRLF(t *testing.T) {
	outFile := filepath.Join(t.TempDir(), "t1.output")
	if err := os.WriteFile(outFile, []byte("line1\r\nline2\r\nline3\r\n"), 0o644); err != nil {
		t.Fatalf("write output: %v", err)
	}
	base := testNow.Add(-time.Minute)
	s := newTestServer(t,
		event.Event{V: 1, TS: base, Harness: "claude-code", SessionID: "sess-1", Kind: event.KindSessionStarted},
		event.Event{V: 1, TS: base.Add(time.Second), Harness: "claude-code", SessionID: "sess-1",
			Kind: event.KindTaskStarted,
			Task: &event.TaskRef{ID: "t1", Type: event.TaskShell, Title: "echo hi", OutputRef: outFile}},
	)
	s.now = func() time.Time { return testNow }

	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	body, code := getBody(t, ts.URL+"/api/tasks/t1/output?tail=2")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if body != "line2\nline3" {
		t.Errorf("body = %q, want %q (no CR characters)", body, "line2\nline3")
	}
}

func TestRemoveServeFileMissingIsNil(t *testing.T) {
	if err := removeServeFile(filepath.Join(t.TempDir(), "nope.json")); err != nil {
		t.Fatalf("removeServeFile(missing) = %v, want nil", err)
	}
}

func TestRemoveServeFileNonRetryableReturnsFast(t *testing.T) {
	// A non-empty directory yields a non-retryable error on every platform
	// (ENOTEMPTY / ERROR_DIR_NOT_EMPTY — not a sharing/access transient), so
	// removeServeFile must return it at once rather than looping through its
	// ~500ms retry budget.
	sub := filepath.Join(t.TempDir(), "sub")
	if err := os.MkdirAll(filepath.Join(sub, "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	err := removeServeFile(sub)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("removeServeFile(non-empty dir) = nil, want error")
	}
	if elapsed > 200*time.Millisecond {
		t.Fatalf("removeServeFile looped %v on a non-retryable error, want immediate return", elapsed)
	}
}

func TestListenBindsLoopbackOnly(t *testing.T) {
	ln, err := listen(0)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("addr type = %T, want *net.TCPAddr", ln.Addr())
	}
	if !addr.IP.IsLoopback() {
		t.Errorf("bound IP = %v, want loopback", addr.IP)
	}
}

// waitServeInfo polls serve.json until want(info) holds or the deadline passes.
func waitServeInfo(t *testing.T, path string, want func(ServeInfo) bool) ServeInfo {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if info, err := readServeInfo(path); err == nil && want(info) {
			return info
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("serve.json condition not met at %s", path)
	return ServeInfo{}
}

func TestRunServeJSONLifecycle(t *testing.T) {
	s := newTestServer(t) // sets CCMON_DIR to a fresh temp dir
	s.now = func() time.Time { return testNow }
	servePath, err := paths.ServeFile()
	if err != nil {
		t.Fatalf("serve file: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	type runResult struct {
		port int
		err  error
	}
	done := make(chan runResult, 1)
	go func() {
		p, err := s.Run(ctx, 0)
		done <- runResult{p, err}
	}()

	info := waitServeInfo(t, servePath, func(i ServeInfo) bool { return i.PID == os.Getpid() })
	if info.Port <= 0 {
		t.Errorf("serve.json port = %d, want > 0", info.Port)
	}

	cancel()
	res := <-done
	if res.err != nil {
		t.Fatalf("run returned error: %v", res.err)
	}
	if res.port != info.Port {
		t.Errorf("run port = %d, want %d", res.port, info.Port)
	}
	if _, err := os.Stat(servePath); !os.IsNotExist(err) {
		t.Errorf("serve.json still present after shutdown (stat err = %v)", err)
	}
}

func TestRunCleansStaleServeJSON(t *testing.T) {
	s := newTestServer(t)
	s.now = func() time.Time { return testNow }
	s.alive = func(int) bool { return false } // treat any recorded pid as dead
	servePath, err := paths.ServeFile()
	if err != nil {
		t.Fatalf("serve file: %v", err)
	}
	if err := writeServeInfo(servePath, ServeInfo{Port: 65000, PID: 999999}); err != nil {
		t.Fatalf("seed stale serve.json: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := s.Run(ctx, 0)
		done <- err
	}()

	info := waitServeInfo(t, servePath, func(i ServeInfo) bool { return i.PID == os.Getpid() })
	if info.Port == 65000 {
		t.Errorf("stale serve.json was not replaced (port still 65000)")
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("run returned error: %v", err)
	}
}

// spawnAndWaitDeadPID launches a trivial short-lived process, waits for it to
// exit, and returns its (now dead) PID so tests can exercise the real, un-
// injected pidAlive path against a genuinely gone process.
func spawnAndWaitDeadPID(t *testing.T) int {
	t.Helper()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/c", "exit", "0")
	} else {
		cmd = exec.Command("sh", "-c", "exit 0")
	}
	if err := cmd.Run(); err != nil {
		t.Fatalf("run short-lived process: %v", err)
	}
	return cmd.Process.Pid
}

// TestRunCleansStaleServeJSONRealDeadPID exercises the real pidAlive
// implementation (no s.alive injection) against a stale serve.json that
// records a genuinely dead PID. It must clean the file and start normally.
func TestRunCleansStaleServeJSONRealDeadPID(t *testing.T) {
	s := newTestServer(t) // real pidAlive; s.alive is NOT overridden
	s.now = func() time.Time { return testNow }
	servePath, err := paths.ServeFile()
	if err != nil {
		t.Fatalf("serve file: %v", err)
	}

	deadPID := spawnAndWaitDeadPID(t)
	if err := writeServeInfo(servePath, ServeInfo{Port: 65001, PID: deadPID}); err != nil {
		t.Fatalf("seed stale serve.json: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := s.Run(ctx, 0)
		done <- err
	}()

	info := waitServeInfo(t, servePath, func(i ServeInfo) bool { return i.PID == os.Getpid() })
	if info.Port == 65001 {
		t.Errorf("stale serve.json (dead real pid %d) was not replaced", deadPID)
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("run returned error: %v", err)
	}
}

// TestRunRefusesRealPIDAlive is the positive-case counterpart: a stale
// serve.json that names a PID which is genuinely alive (this test process
// itself) must make Run refuse to start, via the real pidAlive path.
func TestRunRefusesRealPIDAlive(t *testing.T) {
	s := newTestServer(t) // real pidAlive; s.alive is NOT overridden
	s.now = func() time.Time { return testNow }
	servePath, err := paths.ServeFile()
	if err != nil {
		t.Fatalf("serve file: %v", err)
	}
	if err := writeServeInfo(servePath, ServeInfo{Port: 65002, PID: os.Getpid()}); err != nil {
		t.Fatalf("seed live serve.json: %v", err)
	}

	if _, err := s.Run(context.Background(), 0); err == nil {
		t.Fatal("run succeeded, want already-running error")
	}
}
