package claudecode_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
	claudecode "github.com/BahtiyarB/ccmon/internal/source/claudecode"
)

// collect drains a TranscriptSource's channel to a slice.
func collect(t *testing.T, src *claudecode.TranscriptSource) []event.Event {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ch, err := src.Events(ctx)
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	var got []event.Event
	for e := range ch {
		got = append(got, e)
	}
	return got
}

// rawMap unmarshals an event's Raw field into a string map.
func rawMap(t *testing.T, raw json.RawMessage) map[string]string {
	t.Helper()
	m := map[string]string{}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("raw not a string object: %v (%s)", err, raw)
	}
	return m
}

func TestTranscriptSource_Discovers(t *testing.T) {
	src := &claudecode.TranscriptSource{ProjectsDir: filepath.Join("testdata", "transcripts", "discovery")}
	got := collect(t, src)

	if len(got) != 1 {
		t.Fatalf("want 1 event, got %d: %+v", len(got), got)
	}
	e := got[0]
	if e.Kind != event.KindSessionStarted {
		t.Errorf("kind = %q, want %q", e.Kind, event.KindSessionStarted)
	}
	if e.SessionID != "sess-alpha-0001" {
		t.Errorf("session_id = %q, want sess-alpha-0001", e.SessionID)
	}
	if e.Harness != claudecode.Harness {
		t.Errorf("harness = %q, want %q", e.Harness, claudecode.Harness)
	}
	if e.Project != `D:\AI\Projects\Alpha` {
		t.Errorf("project = %q, want D:\\AI\\Projects\\Alpha", e.Project)
	}
	wantTS := time.Date(2026, 7, 10, 8, 0, 0, 0, time.UTC)
	if !e.TS.Equal(wantTS) {
		t.Errorf("ts = %v, want %v", e.TS, wantTS)
	}
	m := rawMap(t, e.Raw)
	if m["source"] != "transcript" {
		t.Errorf("raw.source = %q, want transcript", m["source"])
	}
	if m["model"] != "claude-fable-5" {
		t.Errorf("raw.model = %q, want claude-fable-5", m["model"])
	}
}

// findSession returns the session with the given id or fails the test.
func findSession(t *testing.T, st engine.State, id string) engine.Session {
	t.Helper()
	for _, s := range st.Sessions {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("session %q not found (%d sessions in state)", id, len(st.Sessions))
	return engine.Session{}
}

func TestTranscriptSource_EnrichesTitle(t *testing.T) {
	src := &claudecode.TranscriptSource{ProjectsDir: filepath.Join("testdata", "transcripts", "enrich")}
	got := collect(t, src)

	if len(got) != 2 {
		t.Fatalf("want 2 events (session_started + prompt_submitted), got %d: %+v", len(got), got)
	}
	if got[0].Kind != event.KindSessionStarted {
		t.Errorf("event[0] kind = %q, want session_started", got[0].Kind)
	}
	if m := rawMap(t, got[0].Raw); m["model"] != "claude-opus-4-8" {
		t.Errorf("raw.model = %q, want claude-opus-4-8", m["model"])
	}

	p := got[1]
	if p.Kind != event.KindPromptSubmitted {
		t.Fatalf("event[1] kind = %q, want prompt_submitted", p.Kind)
	}
	if p.SessionID != "sess-beta-0002" {
		t.Errorf("prompt session_id = %q, want sess-beta-0002", p.SessionID)
	}
	// prompt_submitted carries the last activity timestamp (recency).
	wantTS := time.Date(2026, 7, 11, 9, 3, 0, 0, time.UTC)
	if !p.TS.Equal(wantTS) {
		t.Errorf("prompt ts = %v, want %v (last activity)", p.TS, wantTS)
	}
	if m := rawMap(t, p.Raw); m["prompt"] != "Add pagination to the users endpoint" {
		t.Errorf("raw.prompt = %q, want first user message", m["prompt"])
	}
}

func TestTranscriptEnrichment_HookDataWins(t *testing.T) {
	src := &claudecode.TranscriptSource{ProjectsDir: filepath.Join("testdata", "transcripts", "enrich")}
	tx := collect(t, src) // transcript enrichment events for sess-beta-0002

	start := time.Date(2026, 7, 11, 9, 0, 0, 0, time.UTC)
	hook := []event.Event{
		{V: 1, TS: start, Harness: claudecode.Harness, SessionID: "sess-beta-0002",
			Project: `D:\AI\Projects\Beta`, Kind: event.KindSessionStarted},
		{V: 1, TS: start.Add(1 * time.Minute), Harness: claudecode.Harness, SessionID: "sess-beta-0002",
			Project: `D:\AI\Projects\Beta`, Kind: event.KindPromptSubmitted,
			Raw: json.RawMessage(`{"prompt":"HOOK real prompt"}`)},
	}
	// Serve/tui ordering contract: hook events are reduced before transcript enrichment.
	all := append(append([]event.Event{}, hook...), tx...)
	st := engine.Reduce(all, start.Add(2*time.Minute))

	s := findSession(t, st, "sess-beta-0002")
	if s.Title != "HOOK real prompt" {
		t.Errorf("title = %q, want hook prompt to win over transcript enrichment", s.Title)
	}
	if s.Project != `D:\AI\Projects\Beta` {
		t.Errorf("project = %q, transcript must not overwrite hook project", s.Project)
	}
}

func TestTranscriptSource_ToleratesCorruptFiles(t *testing.T) {
	src := &claudecode.TranscriptSource{ProjectsDir: filepath.Join("testdata", "transcripts", "resilient")}
	got := collect(t, src)

	ids := map[string]bool{}
	for _, e := range got {
		ids[e.SessionID] = true
	}
	if !ids["sess-good-0003"] {
		t.Errorf("good session missing: a corrupt file dropped the whole scan")
	}
	if !ids["sess-part-0004"] {
		t.Errorf("partial (truncated last line) session missing: file wrongly dropped")
	}
	if ids["sess-corrupt-9999"] {
		t.Errorf("corrupt file must not yield events")
	}
	if n := src.Skipped(); n != 1 {
		t.Errorf("Skipped() = %d, want 1 (the corrupt file)", n)
	}
}

func TestTranscriptSource_DefaultDirDiscovery(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home) // Windows home (os.UserHomeDir)
	t.Setenv("HOME", home)        // POSIX home

	dir := filepath.Join(home, ".claude", "projects", "D--Proj-Disco")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"user","sessionId":"sess-disco-0005","cwd":"D:\\AI\\Projects\\Disco",` +
		`"timestamp":"2026-07-13T15:00:00.000Z","message":{"role":"user",` +
		`"content":"Investigate the memory leak"},"uuid":"u1"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "sess-disco.jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}

	src := &claudecode.TranscriptSource{} // empty ProjectsDir -> default ~/.claude/projects
	evs := collect(t, src)

	now := time.Date(2026, 7, 13, 15, 30, 0, 0, time.UTC)
	st := engine.Reduce(evs, now)

	s := findSession(t, st, "sess-disco-0005")
	if s.Project != `D:\AI\Projects\Disco` {
		t.Errorf("discovered project = %q, want D:\\AI\\Projects\\Disco", s.Project)
	}
}
