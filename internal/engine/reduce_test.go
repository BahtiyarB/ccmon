package engine

import (
	"encoding/json"
	"reflect"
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

func TestReduce_Tasks(t *testing.T) {
	sid := "s1"
	evts := []event.Event{
		ev(at(0), sid, event.KindSessionStarted),
		promptEv(at(1*time.Second), sid, "run tasks"),
		taskStartEv(at(2*time.Second), sid, "shell-1", event.TaskShell, "go build ./..."),
		taskEndEv(at(3*time.Second), sid, "shell-1", event.StatusCompleted),
		taskStartEv(at(4*time.Second), sid, "sub-1", event.TaskSubagent, "docs agent"),
		taskEndEv(at(5*time.Second), sid, "sub-1", event.StatusFailed),
		taskStartEv(at(6*time.Second), sid, "wf-1", event.TaskWorkflow, "workflow"),
		taskEndEv(at(7*time.Second), sid, "wf-1", event.StatusStopped),
		taskStartEv(at(8*time.Second), sid, "shell-2", event.TaskShell, "npm test"),
	}
	now := at(9 * time.Second)
	s := Reduce(evts, now).Sessions[0]
	if len(s.Tasks) != 4 {
		t.Fatalf("expected 4 tasks, got %d", len(s.Tasks))
	}
	// Running first (shell-2), then ended by EndedAt descending.
	want := []struct {
		id     string
		status TaskState
	}{
		{"shell-2", TaskRunning},
		{"wf-1", TaskStopped},
		{"sub-1", TaskFailed},
		{"shell-1", TaskCompleted},
	}
	for i, w := range want {
		if s.Tasks[i].ID != w.id || s.Tasks[i].Status != w.status {
			t.Errorf("task[%d] = (%s,%s), want (%s,%s)", i, s.Tasks[i].ID, s.Tasks[i].Status, w.id, w.status)
		}
	}
	if s.Tasks[0].SessionID != sid {
		t.Errorf("task SessionID = %q, want %q", s.Tasks[0].SessionID, sid)
	}
	if s.Tasks[0].Type != event.TaskShell {
		t.Errorf("task Type = %q, want %q", s.Tasks[0].Type, event.TaskShell)
	}
	if s.Tasks[0].Title != "npm test" {
		t.Errorf("task Title = %q, want %q", s.Tasks[0].Title, "npm test")
	}
}

func TestReduce_OpenTasksStopped(t *testing.T) {
	// Case A: session goes stale while a task is still running.
	sid := "s1"
	evtsA := []event.Event{
		promptEv(at(0), sid, "long job"),
		taskStartEv(at(1*time.Second), sid, "shell-1", event.TaskShell, "sleep 999"),
	}
	nowA := at(1 * time.Second).Add(10*time.Minute + 1*time.Second)
	sA := Reduce(evtsA, nowA).Sessions[0]
	if sA.Status != SessionStale {
		t.Fatalf("session status = %q, want %q", sA.Status, SessionStale)
	}
	if len(sA.Tasks) != 1 || sA.Tasks[0].Status != TaskStopped {
		t.Fatalf("stale open task = %+v, want stopped", sA.Tasks)
	}
	if !sA.Tasks[0].EndedAt.Equal(sA.LastActivity) {
		t.Errorf("stopped task EndedAt = %v, want %v", sA.Tasks[0].EndedAt, sA.LastActivity)
	}

	// Case B: session_ended while a task is still running.
	sid2 := "s2"
	evtsB := []event.Event{
		promptEv(at(0), sid2, "job"),
		taskStartEv(at(1*time.Second), sid2, "sub-1", event.TaskSubagent, "agent"),
		ev(at(2*time.Second), sid2, event.KindSessionEnded),
	}
	nowB := at(3 * time.Second)
	sB := Reduce(evtsB, nowB).Sessions[0]
	if sB.Status != SessionEnded {
		t.Fatalf("session status = %q, want %q", sB.Status, SessionEnded)
	}
	if len(sB.Tasks) != 1 || sB.Tasks[0].Status != TaskStopped {
		t.Fatalf("ended open task = %+v, want stopped", sB.Tasks)
	}
}

func TestReduce_TaskRestart(t *testing.T) {
	sid := "s1"
	evts := []event.Event{
		promptEv(at(0), sid, "retry"),
		taskStartEv(at(1*time.Second), sid, "shell-1", event.TaskShell, "cmd"),
		taskEndEv(at(2*time.Second), sid, "shell-1", event.StatusCompleted),
		taskStartEv(at(3*time.Second), sid, "shell-1", event.TaskShell, "cmd"),
	}
	now := at(4 * time.Second)
	s := Reduce(evts, now).Sessions[0]
	if len(s.Tasks) != 1 {
		t.Fatalf("expected 1 task, got %d", len(s.Tasks))
	}
	if s.Tasks[0].Status != TaskRunning {
		t.Errorf("Status = %q, want %q", s.Tasks[0].Status, TaskRunning)
	}
	if !s.Tasks[0].EndedAt.IsZero() {
		t.Errorf("EndedAt = %v, want zero after restart", s.Tasks[0].EndedAt)
	}
}

// TestReduce_WorkflowAsyncLaunchKeepsRunning pins the mechanism the v1.2.2
// PostToolUse(Workflow) async-launch fix relies on: re-emitting task_started
// (same task id) for an already-running task keeps it running and fills in
// output_ref, unlike task_ended which would mark it finished. See
// internal/source/claudecode/hook.go workflowAsyncLaunch and
// docs/api-verification-notes.md.
func TestReduce_WorkflowAsyncLaunchKeepsRunning(t *testing.T) {
	sid := "s1"
	pre := taskStartEv(at(1*time.Second), sid, "wf-1", event.TaskWorkflow, "deep-research-tiered")
	post := taskStartEv(at(1*time.Second+2*time.Millisecond), sid, "wf-1", event.TaskWorkflow, "deep-research-tiered")
	post.Task.OutputRef = `C:\wf\wf_b3f02d8f-afb`
	evts := []event.Event{
		ev(at(0), sid, event.KindSessionStarted),
		pre,
		post,
	}
	s := Reduce(evts, at(1*time.Minute)).Sessions[0]
	if len(s.Tasks) != 1 {
		t.Fatalf("expected 1 task (same id), got %d", len(s.Tasks))
	}
	task := s.Tasks[0]
	if task.Status != TaskRunning {
		t.Errorf("Status = %q, want %q (async_launched must not end the task)", task.Status, TaskRunning)
	}
	if !task.EndedAt.IsZero() {
		t.Errorf("EndedAt = %v, want zero (task is still running)", task.EndedAt)
	}
	if task.OutputRef != `C:\wf\wf_b3f02d8f-afb` {
		t.Errorf("OutputRef = %q, want %q (transcriptDir picked up via task_started)", task.OutputRef, `C:\wf\wf_b3f02d8f-afb`)
	}
}

func TestReduce_UnknownEventsIgnored(t *testing.T) {
	sid := "s1"
	// An event with an unrecognized kind must not create or mutate a session.
	evts := []event.Event{
		ev(at(0), sid, event.KindSessionStarted),
		ev(at(1*time.Second), "ghost", event.Kind("totally_unknown")),
		promptEv(at(2*time.Second), sid, "hi"),
	}
	got := Reduce(evts, at(3*time.Second))
	if len(got.Sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(got.Sessions))
	}
	if got.Sessions[0].ID != sid {
		t.Errorf("session ID = %q, want %q", got.Sessions[0].ID, sid)
	}
	// An unknown harness on a known kind is passed through, not dropped
	// (the engine is harness-agnostic).
	evts2 := []event.Event{
		{V: 1, TS: at(0), Harness: "some-other-cli", SessionID: "x", Kind: event.KindSessionStarted},
	}
	got2 := Reduce(evts2, at(1*time.Second))
	if len(got2.Sessions) != 1 || got2.Sessions[0].Harness != "some-other-cli" {
		t.Fatalf("unknown harness session = %+v, want passthrough", got2.Sessions)
	}
}

func TestReduce_SessionGroupingAndDeterminism(t *testing.T) {
	evts := []event.Event{
		// ended session, with the MOST RECENT activity among the degraded groups
		promptEv(at(0), "ended", "e"),
		ev(at(30*time.Second), "ended", event.KindSessionEnded),
		// stale session (working, no events for >10m)
		promptEv(at(0), "stale", "s"),
		// idle session (waiting_input, >5m)
		promptEv(at(0), "idle", "i"),
		ev(at(1*time.Second), "idle", event.KindTurnEnded),
		// waiting_input session (turn ends late so it stays waiting)
		promptEv(at(0), "waiting", "w"),
		ev(at(11*time.Minute), "waiting", event.KindTurnEnded),
		// working session, freshest activity
		promptEv(at(0), "working", "wk"),
		promptEv(at(11*time.Minute), "working", "wk2"),
	}
	now := at(11*time.Minute + 30*time.Second)

	got := Reduce(evts, now)
	gotIDs := make([]string, len(got.Sessions))
	for i, s := range got.Sessions {
		gotIDs[i] = s.ID
	}
	wantIDs := []string{"working", "waiting", "idle", "stale", "ended"}
	if !reflect.DeepEqual(gotIDs, wantIDs) {
		t.Fatalf("session order = %v, want %v", gotIDs, wantIDs)
	}

	// Determinism: repeated reduction of identical input yields identical State.
	// Go map iteration is randomized, so equality proves the sort is total.
	if !reflect.DeepEqual(Reduce(evts, now), Reduce(evts, now)) {
		t.Errorf("Reduce is not deterministic for identical input")
	}
}

func TestReduce_SessionStartedOnExistingSessionIsNoOp(t *testing.T) {
	sid := "s1"
	t0, t1, t2 := at(0), at(1*time.Second), at(2*time.Second)
	evts := []event.Event{
		ev(t0, sid, event.KindSessionStarted),
		promptEv(t1, sid, "ilk başlık"),
		ev(t2, sid, event.KindSessionStarted), // repeated session_started on an existing session
	}
	got := Reduce(evts, t2)
	if len(got.Sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(got.Sessions))
	}
	s := got.Sessions[0]
	if s.Status != SessionWorking {
		t.Errorf("Status = %q, want %q", s.Status, SessionWorking)
	}
	if s.Title != "ilk başlık" {
		t.Errorf("Title = %q, want %q", s.Title, "ilk başlık")
	}
	if !s.LastActivity.Equal(t2) {
		t.Errorf("LastActivity = %v, want %v", s.LastActivity, t2)
	}
}

func TestReduce_NotificationPostponesIdle(t *testing.T) {
	sid := "s1"
	turnEnd := at(2 * time.Second)
	notif := at(4 * time.Minute)
	evts := []event.Event{
		ev(at(0), sid, event.KindSessionStarted),
		promptEv(at(1*time.Second), sid, "hi"),
		ev(turnEnd, sid, event.KindTurnEnded),
		ev(notif, sid, event.KindNotification),
	}

	// 5:01 after turn_ended, but only 1:01 after the notification: the
	// notification's LastActivity postpones idle.
	now := turnEnd.Add(5*time.Minute + 1*time.Second)
	if s := Reduce(evts, now).Sessions[0]; s.Status != SessionWaitingInput {
		t.Errorf("at 5:01 after turn_ended Status = %q, want %q", s.Status, SessionWaitingInput)
	}
	// 5:01 after the notification itself -> idle.
	now = notif.Add(5*time.Minute + 1*time.Second)
	if s := Reduce(evts, now).Sessions[0]; s.Status != SessionIdle {
		t.Errorf("at 5:01 after notification Status = %q, want %q", s.Status, SessionIdle)
	}
}

func TestReduce_TaskEndedWithoutStart(t *testing.T) {
	sid := "s1"
	t1 := at(1 * time.Second)
	e := taskEndEv(t1, sid, "orphan", event.StatusFailed)
	e.Task.Type = event.TaskShell
	evts := []event.Event{
		ev(at(0), sid, event.KindSessionStarted),
		e,
	}
	s := Reduce(evts, t1).Sessions[0]
	if len(s.Tasks) != 1 {
		t.Fatalf("expected 1 task, got %d", len(s.Tasks))
	}
	tk := s.Tasks[0]
	if tk.ID != "orphan" {
		t.Errorf("ID = %q, want %q", tk.ID, "orphan")
	}
	if tk.Status != TaskFailed {
		t.Errorf("Status = %q, want %q", tk.Status, TaskFailed)
	}
	if !tk.StartedAt.Equal(t1) {
		t.Errorf("StartedAt = %v, want %v", tk.StartedAt, t1)
	}
	if !tk.EndedAt.Equal(t1) {
		t.Errorf("EndedAt = %v, want %v", tk.EndedAt, t1)
	}
}

func TestReduce_ExactThresholdBoundary(t *testing.T) {
	t.Run("waiting_input at exactly IdleAfter is not idle", func(t *testing.T) {
		sid := "s1"
		evts := []event.Event{
			ev(at(0), sid, event.KindSessionStarted),
			promptEv(at(1*time.Second), sid, "hi"),
			ev(at(2*time.Second), sid, event.KindTurnEnded),
		}
		turnEnd := at(2 * time.Second)
		now := turnEnd.Add(5 * time.Minute) // exactly IdleAfter, not >
		if s := Reduce(evts, now).Sessions[0]; s.Status != SessionWaitingInput {
			t.Errorf("at exactly 5:00 Status = %q, want %q", s.Status, SessionWaitingInput)
		}
	})

	t.Run("working at exactly StaleAfter is not stale", func(t *testing.T) {
		sid := "s1"
		evts := []event.Event{
			ev(at(0), sid, event.KindSessionStarted),
			promptEv(at(1*time.Second), sid, "build it"),
		}
		last := at(1 * time.Second)
		now := last.Add(10 * time.Minute) // exactly StaleAfter, not >
		if s := Reduce(evts, now).Sessions[0]; s.Status != SessionWorking {
			t.Errorf("at exactly 10:00 Status = %q, want %q", s.Status, SessionWorking)
		}
	})
}

func TestReduce_TaskEndedOutputRef(t *testing.T) {
	t.Run("fill: task_ended sets output_ref when task_started had none", func(t *testing.T) {
		sid := "s1"
		started := taskStartEv(at(1*time.Second), sid, "w1", event.TaskWorkflow, "workflow")
		ended := taskEndEv(at(2*time.Second), sid, "w1", event.StatusCompleted)
		ended.Task.OutputRef = `C:\wf\dir`
		evts := []event.Event{
			ev(at(0), sid, event.KindSessionStarted),
			started,
			ended,
		}
		s := Reduce(evts, at(2*time.Second)).Sessions[0]
		if len(s.Tasks) != 1 {
			t.Fatalf("expected 1 task, got %d", len(s.Tasks))
		}
		if s.Tasks[0].OutputRef != `C:\wf\dir` {
			t.Errorf("OutputRef = %q, want %q", s.Tasks[0].OutputRef, `C:\wf\dir`)
		}
	})

	t.Run("no-clobber: empty output_ref on task_ended does not erase existing value", func(t *testing.T) {
		sid := "s1"
		started := taskStartEv(at(1*time.Second), sid, "a1", event.TaskSubagent, "agent")
		started.Task.OutputRef = `C:\agent.jsonl`
		ended := taskEndEv(at(2*time.Second), sid, "a1", event.StatusCompleted)
		evts := []event.Event{
			ev(at(0), sid, event.KindSessionStarted),
			started,
			ended,
		}
		s := Reduce(evts, at(2*time.Second)).Sessions[0]
		if len(s.Tasks) != 1 {
			t.Fatalf("expected 1 task, got %d", len(s.Tasks))
		}
		if s.Tasks[0].OutputRef != `C:\agent.jsonl` {
			t.Errorf("OutputRef = %q, want %q", s.Tasks[0].OutputRef, `C:\agent.jsonl`)
		}
	})
}

// TestReduce_TaskStartedTitleUpgrade pins the title-fill rule a repeated
// task_started applies to an existing task (mirrors TestReduce_
// TaskEndedOutputRef's output_ref rule): PostToolUse(Workflow)'s
// async-launch re-emit carries a better title (tool_input.script's meta
// name) than PreToolUse's fallback for scriptPath-invoked runs (see
// docs/api-verification-notes.md and hook.go's workflowTitle) — the second
// task_started for the same id must upgrade the title, and a re-emit with no
// title must never clear an existing one.
func TestReduce_TaskStartedTitleUpgrade(t *testing.T) {
	t.Run("fill/upgrade: a non-empty title on a repeated task_started replaces the existing one", func(t *testing.T) {
		sid := "s1"
		started := taskStartEv(at(1*time.Second), sid, "w1", event.TaskWorkflow, "workflow")
		restarted := taskStartEv(at(1*time.Second+2*time.Millisecond), sid, "w1", event.TaskWorkflow, "ccmon-doc-denetimi")
		evts := []event.Event{
			ev(at(0), sid, event.KindSessionStarted),
			started,
			restarted,
		}
		s := Reduce(evts, at(1*time.Second)).Sessions[0]
		if len(s.Tasks) != 1 {
			t.Fatalf("expected 1 task (same id), got %d", len(s.Tasks))
		}
		if s.Tasks[0].Title != "ccmon-doc-denetimi" {
			t.Errorf("Title = %q, want %q", s.Tasks[0].Title, "ccmon-doc-denetimi")
		}
	})

	t.Run("no-clobber: an empty title on a repeated task_started does not erase the existing one", func(t *testing.T) {
		sid := "s1"
		started := taskStartEv(at(1*time.Second), sid, "w1", event.TaskWorkflow, "ccmon-doc-denetimi")
		restarted := taskStartEv(at(1*time.Second+2*time.Millisecond), sid, "w1", event.TaskWorkflow, "")
		evts := []event.Event{
			ev(at(0), sid, event.KindSessionStarted),
			started,
			restarted,
		}
		s := Reduce(evts, at(1*time.Second)).Sessions[0]
		if len(s.Tasks) != 1 {
			t.Fatalf("expected 1 task (same id), got %d", len(s.Tasks))
		}
		if s.Tasks[0].Title != "ccmon-doc-denetimi" {
			t.Errorf("Title = %q, want %q (must not be cleared)", s.Tasks[0].Title, "ccmon-doc-denetimi")
		}
	})
}
