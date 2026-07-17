package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
)

// A valid UserPromptSubmit payload -> prompt_submitted (no Task; simple to
// assert on the spool line).
const validPayload = `{"session_id":"sess-e2e","cwd":"D:\\demo","hook_event_name":"UserPromptSubmit","prompt_id":"p1","prompt":"hello from e2e"}`

var ccmonBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "ccmon-emit-e2e")
	if err != nil {
		panic(err)
	}
	ccmonBin = filepath.Join(dir, "ccmon.exe")
	build := exec.Command("go", "build", "-o", ccmonBin, ".")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		os.RemoveAll(dir)
		panic("build failed: " + err.Error())
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type emitResult struct {
	exit   int
	stderr string
}

func runEmitBin(t *testing.T, ccmonDir, stdin string) emitResult {
	t.Helper()
	cmd := exec.Command(ccmonBin, "emit")
	cmd.Stdin = strings.NewReader(stdin)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	cmd.Env = append(os.Environ(), "CCMON_DIR="+ccmonDir)
	err := cmd.Run()
	exit := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run emit: %v", err)
		}
		exit = ee.ExitCode()
	}
	return emitResult{exit: exit, stderr: stderr.String()}
}

func readSingleSpoolLine(t *testing.T, ccmonDir string) []byte {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(ccmonDir, "events", "*.jsonl"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("expected 1 spool file, found %d: %v", len(matches), matches)
	}
	data, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatalf("read spool: %v", err)
	}
	trimmed := strings.TrimRight(string(data), "\n")
	if strings.Contains(trimmed, "\n") {
		t.Fatalf("expected single line, got:\n%s", trimmed)
	}
	return []byte(trimmed)
}

func serverPort(t *testing.T, srv *httptest.Server) int {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("atoi port: %v", err)
	}
	return p
}

func writeServeJSON(t *testing.T, ccmonDir string, port int) {
	t.Helper()
	if err := os.MkdirAll(ccmonDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	data, err := json.Marshal(map[string]int{"port": port, "pid": os.Getpid()})
	if err != nil {
		t.Fatalf("marshal serve.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ccmonDir, "serve.json"), data, 0o644); err != nil {
		t.Fatalf("write serve.json: %v", err)
	}
}

func deadPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return port
}

func TestEmit_WritesSpoolLine(t *testing.T) {
	dir := t.TempDir()
	out := runEmitBin(t, dir, validPayload)
	if out.exit != 0 {
		t.Fatalf("exit = %d, want 0; stderr=%q", out.exit, out.stderr)
	}
	line := readSingleSpoolLine(t, dir)
	e, err := event.Unmarshal(line)
	if err != nil {
		t.Fatalf("unmarshal spool line: %v", err)
	}
	if e.Kind != event.KindPromptSubmitted {
		t.Errorf("Kind = %q, want %q", e.Kind, event.KindPromptSubmitted)
	}
	if e.SessionID != "sess-e2e" {
		t.Errorf("SessionID = %q, want %q", e.SessionID, "sess-e2e")
	}
	if e.Harness != "claude-code" {
		t.Errorf("Harness = %q, want claude-code", e.Harness)
	}
}

func TestEmit_Nudge(t *testing.T) {
	t.Run("serve.json present -> nudge received", func(t *testing.T) {
		dir := t.TempDir()
		var hit atomic.Bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost && r.URL.Path == "/api/nudge" {
				hit.Store(true)
			}
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srv.Close()
		writeServeJSON(t, dir, serverPort(t, srv))

		out := runEmitBin(t, dir, validPayload)
		if out.exit != 0 {
			t.Fatalf("exit = %d, want 0", out.exit)
		}
		if !hit.Load() {
			t.Errorf("nudge not received by fake server")
		}
	})

	t.Run("no serve.json -> no request", func(t *testing.T) {
		dir := t.TempDir()
		var hit atomic.Bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hit.Store(true)
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srv.Close()

		out := runEmitBin(t, dir, validPayload)
		if out.exit != 0 {
			t.Fatalf("exit = %d, want 0", out.exit)
		}
		if hit.Load() {
			t.Errorf("nudge sent despite missing serve.json")
		}
	})
}

func TestEmit_AlwaysExitZero(t *testing.T) {
	t.Run("empty stdin", func(t *testing.T) {
		out := runEmitBin(t, t.TempDir(), "")
		if out.exit != 0 {
			t.Fatalf("exit = %d, want 0", out.exit)
		}
	})
	t.Run("malformed stdin", func(t *testing.T) {
		out := runEmitBin(t, t.TempDir(), "{not json")
		if out.exit != 0 {
			t.Fatalf("exit = %d, want 0", out.exit)
		}
	})
	t.Run("unwritable spool dir", func(t *testing.T) {
		tmp := t.TempDir()
		notDir := filepath.Join(tmp, "blocker")
		if err := os.WriteFile(notDir, []byte("x"), 0o644); err != nil {
			t.Fatalf("write blocker: %v", err)
		}
		// CCMON_DIR points at a regular file; MkdirAll must fail.
		out := runEmitBin(t, notDir, validPayload)
		if out.exit != 0 {
			t.Fatalf("exit = %d, want 0; stderr=%q", out.exit, out.stderr)
		}
		if strings.Count(strings.TrimSpace(out.stderr), "\n") > 0 {
			t.Errorf("stderr should be a single line, got:\n%s", out.stderr)
		}
		if !strings.HasPrefix(out.stderr, "ccmon:") {
			t.Errorf("stderr should have ccmon: prefix, got %q", out.stderr)
		}
	})
	t.Run("unreachable nudge", func(t *testing.T) {
		dir := t.TempDir()
		writeServeJSON(t, dir, deadPort(t))
		out := runEmitBin(t, dir, validPayload)
		if out.exit != 0 {
			t.Fatalf("exit = %d, want 0", out.exit)
		}
		// Spool line is still written despite the failed nudge.
		_ = readSingleSpoolLine(t, dir)
	})
}

func TestEmit_Budget(t *testing.T) {
	// No serve.json => no nudge attempt; measures the pure emit path.
	_ = runEmitBin(t, t.TempDir(), validPayload) // warm-up
	dir := t.TempDir()
	start := time.Now()
	out := runEmitBin(t, dir, validPayload)
	elapsed := time.Since(start)
	if out.exit != 0 {
		t.Fatalf("exit = %d, want 0", out.exit)
	}
	if elapsed >= 200*time.Millisecond {
		t.Errorf("emit took %s, want < 200ms (NFR1)", elapsed)
	}
}
