package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/paths"
	"github.com/BahtiyarB/ccmon/internal/source"
	"github.com/BahtiyarB/ccmon/internal/source/claudecode"
	"github.com/BahtiyarB/ccmon/internal/store"
)

// runServeAndWaitPort mirrors cmd/ccmon's runServe wiring (NewServer + Run)
// over a cancellable context (the S4 seam's established shutdown pattern,
// per TestRunServeJSONLifecycle) and returns once serve.json shows this
// process listening.
func runServeAndWaitPort(t *testing.T, srv *Server) (port int, cancel context.CancelFunc, done <-chan error) {
	t.Helper()
	servePath, err := paths.ServeFile()
	if err != nil {
		t.Fatalf("serve file: %v", err)
	}
	ctx, cancelFn := context.WithCancel(context.Background())
	d := make(chan error, 1)
	go func() {
		_, err := srv.Run(ctx, 0)
		d <- err
	}()
	info := waitServeInfo(t, servePath, func(i ServeInfo) bool { return i.PID == os.Getpid() })
	return info.Port, cancelFn, d
}

// pollState polls GET /api/state on port until want returns true or the
// deadline passes, returning the last decoded state.
func pollState(t *testing.T, port int, want func(engine.State) bool) engine.State {
	t.Helper()
	url := fmt.Sprintf("http://127.0.0.1:%d/api/state", port)
	deadline := time.Now().Add(3 * time.Second)
	var st engine.State
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err == nil {
			func() {
				defer resp.Body.Close()
				data, _ := io.ReadAll(resp.Body)
				_ = json.Unmarshal(data, &st)
			}()
			if want(st) {
				return st
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("state condition not met within deadline; last state: %+v", st)
	return st
}

// TestServeDiscoversTranscriptSession exercises the same wiring cmd/ccmon's
// runServe uses (NewServer(store, []source.Source{&claudecode.TranscriptSource{}}))
// end-to-end over HTTP (S4 seam): a session that only exists as a transcript
// file (never written to the spool) must appear via GET /api/state, title
// enriched from the transcript's first prompt.
func TestServeDiscoversTranscriptSession(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CCMON_DIR", dir)
	eventsDir := filepath.Join(dir, "events")
	if err := os.MkdirAll(eventsDir, 0o755); err != nil {
		t.Fatalf("mkdir events: %v", err)
	}

	// The transcript source's default ProjectsDir resolution is ~/.claude/projects
	// (os.UserHomeDir()); point that at a temp dir the same way
	// TestTranscriptSource_DefaultDirDiscovery does.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	projDir := filepath.Join(home, ".claude", "projects", "D--Proj-Beta")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("mkdir fixture project dir: %v", err)
	}
	// Reuse (copy, don't move) the existing S7 enrichment fixture.
	fixture := filepath.Join("..", "source", "claudecode", "testdata", "transcripts", "enrich", "D--Proj-Beta", "sess-beta.jsonl")
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "sess-beta.jsonl"), data, 0o644); err != nil {
		t.Fatalf("write fixture copy: %v", err)
	}

	srv := NewServer(store.New(eventsDir), []source.Source{&claudecode.TranscriptSource{}})

	port, cancel, done := runServeAndWaitPort(t, srv)

	st := pollState(t, port, func(st engine.State) bool {
		for _, s := range st.Sessions {
			if s.ID == "sess-beta-0002" {
				return true
			}
		}
		return false
	})

	var found *engine.Session
	for i := range st.Sessions {
		if st.Sessions[i].ID == "sess-beta-0002" {
			found = &st.Sessions[i]
		}
	}
	if found == nil {
		t.Fatalf("session sess-beta-0002 not discovered: %+v", st.Sessions)
	}
	if found.Title != "Add pagination to the users endpoint" {
		t.Errorf("title = %q, want enriched title from transcript's first prompt", found.Title)
	}
	if found.Project != `D:\AI\Projects\Beta` {
		t.Errorf("project = %q, want D:\\AI\\Projects\\Beta", found.Project)
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("run returned error: %v", err)
	}
}

// TestServeStartsWithoutProjectsDir asserts that when ~/.claude/projects does
// not exist at all, serve still starts cleanly and /api/state responds
// (the transcript source's Glob tolerates a missing directory).
func TestServeStartsWithoutProjectsDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CCMON_DIR", dir)
	eventsDir := filepath.Join(dir, "events")
	if err := os.MkdirAll(eventsDir, 0o755); err != nil {
		t.Fatalf("mkdir events: %v", err)
	}

	home := t.TempDir() // fresh; no .claude/projects subdirectory created
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	srv := NewServer(store.New(eventsDir), []source.Source{&claudecode.TranscriptSource{}})

	port, cancel, done := runServeAndWaitPort(t, srv)

	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/state", port))
	if err != nil {
		t.Fatalf("get /api/state: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("run returned error: %v", err)
	}
}
