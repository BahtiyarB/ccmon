package engine

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
)

// baseTime is the anchor for all engine table tests; at(d) offsets from it.
var baseTime = time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)

func at(d time.Duration) time.Time { return baseTime.Add(d) }

func ev(ts time.Time, sid string, kind event.Kind) event.Event {
	return event.Event{V: 1, TS: ts, Harness: "claude-code", SessionID: sid, Kind: kind}
}

func promptEv(ts time.Time, sid, prompt string) event.Event {
	raw, _ := json.Marshal(map[string]string{"prompt": prompt})
	e := ev(ts, sid, event.KindPromptSubmitted)
	e.Raw = raw
	return e
}

func taskStartEv(ts time.Time, sid, id string, typ event.TaskType, title string) event.Event {
	e := ev(ts, sid, event.KindTaskStarted)
	e.Task = &event.TaskRef{ID: id, Type: typ, Title: title}
	return e
}

func taskEndEv(ts time.Time, sid, id string, st event.TaskStatus) event.Event {
	e := ev(ts, sid, event.KindTaskEnded)
	e.Task = &event.TaskRef{ID: id, Status: st}
	return e
}

func TestReduce_Empty(t *testing.T) {
	now := at(0)
	got := Reduce(nil, now)
	if len(got.Sessions) != 0 {
		t.Fatalf("expected 0 sessions, got %d", len(got.Sessions))
	}
	if !got.GeneratedAt.Equal(now) {
		t.Fatalf("GeneratedAt = %v, want %v", got.GeneratedAt, now)
	}
	// An event with an empty session_id must never create a session.
	got = Reduce([]event.Event{ev(now, "", event.KindPromptSubmitted)}, now)
	if len(got.Sessions) != 0 {
		t.Fatalf("empty session_id must not create a session, got %d", len(got.Sessions))
	}
}
