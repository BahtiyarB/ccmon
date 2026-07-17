package claudecode_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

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
