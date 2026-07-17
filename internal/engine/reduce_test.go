package engine

import (
	"encoding/json"
	"strings"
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

func TestReduce_SessionLifecycle(t *testing.T) {
	sid := "s1"
	cases := []struct {
		name   string
		events []event.Event
		want   SessionStatus
		title  string
	}{
		{
			name:   "started is working",
			events: []event.Event{ev(at(0), sid, event.KindSessionStarted)},
			want:   SessionWorking,
			title:  "",
		},
		{
			name: "prompt keeps working and sets title",
			events: []event.Event{
				ev(at(0), sid, event.KindSessionStarted),
				promptEv(at(1*time.Second), sid, "Fix the failing test"),
			},
			want:  SessionWorking,
			title: "Fix the failing test",
		},
		{
			name: "turn_ended is waiting_input",
			events: []event.Event{
				ev(at(0), sid, event.KindSessionStarted),
				promptEv(at(1*time.Second), sid, "hello"),
				ev(at(2*time.Second), sid, event.KindTurnEnded),
			},
			want:  SessionWaitingInput,
			title: "hello",
		},
		{
			name: "session_ended is ended",
			events: []event.Event{
				ev(at(0), sid, event.KindSessionStarted),
				ev(at(1*time.Second), sid, event.KindSessionEnded),
			},
			want:  SessionEnded,
			title: "",
		},
		{
			name:   "title truncated to 60 runes",
			events: []event.Event{promptEv(at(0), sid, strings.Repeat("a", 80))},
			want:   SessionWorking,
			title:  strings.Repeat("a", 60),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// now == last event instant, so no idle/stale threshold applies.
			now := at(2 * time.Second)
			got := Reduce(tc.events, now)
			if len(got.Sessions) != 1 {
				t.Fatalf("expected 1 session, got %d", len(got.Sessions))
			}
			s := got.Sessions[0]
			if s.ID != sid {
				t.Errorf("ID = %q, want %q", s.ID, sid)
			}
			if s.Status != tc.want {
				t.Errorf("Status = %q, want %q", s.Status, tc.want)
			}
			if s.Title != tc.title {
				t.Errorf("Title = %q, want %q", s.Title, tc.title)
			}
		})
	}
}

func TestReduce_IdleThreshold(t *testing.T) {
	sid := "s1"
	evts := []event.Event{
		ev(at(0), sid, event.KindSessionStarted),
		promptEv(at(1*time.Second), sid, "hi"),
		ev(at(2*time.Second), sid, event.KindTurnEnded),
	}
	turnEnd := at(2 * time.Second)

	// 4:59 after turn_ended -> still waiting_input.
	now := turnEnd.Add(4*time.Minute + 59*time.Second)
	if s := Reduce(evts, now).Sessions[0]; s.Status != SessionWaitingInput {
		t.Errorf("at 4:59 Status = %q, want %q", s.Status, SessionWaitingInput)
	}
	// 5:01 after turn_ended -> idle.
	now = turnEnd.Add(5*time.Minute + 1*time.Second)
	if s := Reduce(evts, now).Sessions[0]; s.Status != SessionIdle {
		t.Errorf("at 5:01 Status = %q, want %q", s.Status, SessionIdle)
	}
}

func TestReduce_StaleThreshold(t *testing.T) {
	sid := "s1"
	evts := []event.Event{
		ev(at(0), sid, event.KindSessionStarted),
		promptEv(at(1*time.Second), sid, "build it"),
	}
	last := at(1 * time.Second)

	// 9:59 after last event -> still working.
	now := last.Add(9*time.Minute + 59*time.Second)
	if s := Reduce(evts, now).Sessions[0]; s.Status != SessionWorking {
		t.Errorf("at 9:59 Status = %q, want %q", s.Status, SessionWorking)
	}
	// 10:01 after last event -> stale.
	now = last.Add(10*time.Minute + 1*time.Second)
	if s := Reduce(evts, now).Sessions[0]; s.Status != SessionStale {
		t.Errorf("at 10:01 Status = %q, want %q", s.Status, SessionStale)
	}
}
