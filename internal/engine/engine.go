// Package engine derives session and task state from a generic event stream.
// Reduce is a pure function of (events, now); Engine is its incremental wrapper
// producing byte-for-byte identical output.
package engine

import (
	"encoding/json"
	"sort"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
)

type SessionStatus string

const (
	SessionWorking      SessionStatus = "working"
	SessionWaitingInput SessionStatus = "waiting_input"
	SessionIdle         SessionStatus = "idle"
	SessionStale        SessionStatus = "stale"
	SessionEnded        SessionStatus = "ended"
)

type TaskState string

const (
	TaskRunning   TaskState = "running"
	TaskCompleted TaskState = "completed"
	TaskFailed    TaskState = "failed"
	TaskStopped   TaskState = "stopped"
)

const (
	IdleAfter  = 5 * time.Minute
	StaleAfter = 10 * time.Minute
)

type Task struct {
	ID        string         `json:"id"`
	SessionID string         `json:"session_id"`
	Type      event.TaskType `json:"type"`
	Title     string         `json:"title"`
	Status    TaskState      `json:"status"`
	StartedAt time.Time      `json:"started_at"`
	EndedAt   time.Time      `json:"ended_at,omitzero"`
	OutputRef string         `json:"output_ref,omitempty"`
}

type Session struct {
	ID           string        `json:"id"`
	Harness      string        `json:"harness"`
	Project      string        `json:"project"`
	Title        string        `json:"title"`
	Status       SessionStatus `json:"status"`
	LastActivity time.Time     `json:"last_activity"`
	Tasks        []Task        `json:"tasks"`
}

type State struct {
	Sessions    []Session `json:"sessions"`
	GeneratedAt time.Time `json:"generated_at"`
}

// builder is the shared accumulator behind both Reduce and Engine.
type builder struct {
	sessions map[string]*sessAcc
}

type sessAcc struct {
	id           string
	harness      string
	project      string
	title        string
	base         SessionStatus
	lastActivity time.Time
	tasks        map[string]*taskAcc
}

type taskAcc struct {
	id        string
	sessionID string
	typ       event.TaskType
	title     string
	status    TaskState
	startedAt time.Time
	endedAt   time.Time
	outputRef string
}

func newBuilder() *builder {
	return &builder{sessions: make(map[string]*sessAcc)}
}

func (b *builder) apply(e event.Event) {
	if e.SessionID == "" {
		return
	}
	if !handledKind(e.Kind) {
		return
	}
	s := b.getOrCreate(e)
	switch e.Kind {
	case event.KindPromptSubmitted:
		s.base = SessionWorking
		if s.title == "" {
			if p := promptText(e.Raw); p != "" {
				s.title = truncateRunes(p, 60)
			}
		}
	case event.KindTurnEnded:
		s.base = SessionWaitingInput
	case event.KindSessionEnded:
		s.base = SessionEnded
	case event.KindTaskStarted:
		if e.Task != nil {
			t := s.tasks[e.Task.ID]
			if t == nil {
				t = &taskAcc{id: e.Task.ID, sessionID: s.id}
				s.tasks[e.Task.ID] = t
			}
			t.status = TaskRunning
			t.startedAt = e.TS
			t.endedAt = time.Time{}
			if e.Task.Title != "" {
				t.title = e.Task.Title
			}
			if e.Task.Type != "" {
				t.typ = e.Task.Type
			}
			if e.Task.OutputRef != "" {
				t.outputRef = e.Task.OutputRef
			}
		}
	case event.KindTaskEnded:
		if e.Task != nil {
			t := s.tasks[e.Task.ID]
			if t == nil {
				t = &taskAcc{
					id:        e.Task.ID,
					sessionID: s.id,
					typ:       e.Task.Type,
					title:     e.Task.Title,
					startedAt: e.TS,
					outputRef: e.Task.OutputRef,
				}
				s.tasks[e.Task.ID] = t
			}
			t.status = taskStateFromStatus(e.Task.Status)
			t.endedAt = e.TS
			// The workflow output bridge: PreToolUse(Workflow) carries no
			// output_ref, so the transcript dir only arrives on task_ended.
			if e.Task.OutputRef != "" {
				t.outputRef = e.Task.OutputRef
			}
		}
	}
}

func (b *builder) getOrCreate(e event.Event) *sessAcc {
	s := b.sessions[e.SessionID]
	if s == nil {
		s = &sessAcc{
			id:      e.SessionID,
			harness: e.Harness,
			project: e.Project,
			base:    SessionWorking,
			tasks:   make(map[string]*taskAcc),
		}
		b.sessions[e.SessionID] = s
	}
	if e.TS.After(s.lastActivity) {
		s.lastActivity = e.TS
	}
	return s
}

func (b *builder) snapshot(now time.Time) State {
	sessions := make([]Session, 0, len(b.sessions))
	for _, s := range b.sessions {
		sessions = append(sessions, s.session(now))
	}
	sort.SliceStable(sessions, func(i, j int) bool {
		a, c := sessions[i], sessions[j]
		ra, rc := statusRank(a.Status), statusRank(c.Status)
		if ra != rc {
			return ra < rc
		}
		if !a.LastActivity.Equal(c.LastActivity) {
			return a.LastActivity.After(c.LastActivity)
		}
		return a.ID < c.ID
	})
	return State{Sessions: sessions, GeneratedAt: now}
}

func (s *sessAcc) session(now time.Time) Session {
	status := s.effectiveStatus(now)
	forceStop := status == SessionStale || status == SessionEnded

	tasks := make([]Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		task := Task{
			ID:        t.id,
			SessionID: t.sessionID,
			Type:      t.typ,
			Title:     t.title,
			Status:    t.status,
			StartedAt: t.startedAt,
			EndedAt:   t.endedAt,
			OutputRef: t.outputRef,
		}
		if forceStop && task.Status == TaskRunning {
			task.Status = TaskStopped
			task.EndedAt = s.lastActivity
		}
		tasks = append(tasks, task)
	}
	sortTasks(tasks)
	return Session{
		ID:           s.id,
		Harness:      s.harness,
		Project:      s.project,
		Title:        s.title,
		Status:       status,
		LastActivity: s.lastActivity,
		Tasks:        tasks,
	}
}

func sortTasks(tasks []Task) {
	sort.SliceStable(tasks, func(i, j int) bool {
		a, c := tasks[i], tasks[j]
		ar, cr := a.Status == TaskRunning, c.Status == TaskRunning
		if ar != cr {
			return ar // running first
		}
		if ar {
			if !a.StartedAt.Equal(c.StartedAt) {
				return a.StartedAt.Before(c.StartedAt) // StartedAt ascending
			}
			return a.ID < c.ID
		}
		if !a.EndedAt.Equal(c.EndedAt) {
			return a.EndedAt.After(c.EndedAt) // EndedAt descending
		}
		return a.ID < c.ID
	})
}

func (s *sessAcc) effectiveStatus(now time.Time) SessionStatus {
	switch s.base {
	case SessionWaitingInput:
		if now.Sub(s.lastActivity) > IdleAfter {
			return SessionIdle
		}
		return SessionWaitingInput
	case SessionWorking:
		if now.Sub(s.lastActivity) > StaleAfter {
			return SessionStale
		}
		return SessionWorking
	default:
		return s.base
	}
}

func promptText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var p struct {
		Prompt string `json:"prompt"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return ""
	}
	return p.Prompt
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func statusRank(st SessionStatus) int {
	switch st {
	case SessionWorking:
		return 0
	case SessionWaitingInput:
		return 1
	case SessionIdle:
		return 2
	case SessionStale:
		return 3
	case SessionEnded:
		return 4
	default:
		return 5
	}
}

func handledKind(k event.Kind) bool {
	switch k {
	case event.KindSessionStarted, event.KindSessionEnded,
		event.KindPromptSubmitted, event.KindTurnEnded,
		event.KindTaskStarted, event.KindTaskEnded,
		event.KindTaskProgress, event.KindNotification:
		return true
	default:
		return false
	}
}

func taskStateFromStatus(st event.TaskStatus) TaskState {
	switch st {
	case event.StatusFailed:
		return TaskFailed
	case event.StatusStopped:
		return TaskStopped
	default: // completed or empty
		return TaskCompleted
	}
}

// Engine is the incremental wrapper over the shared builder. Its State is
// byte-for-byte identical to Reduce(appliedEvents, now).
type Engine struct {
	b *builder
}

func New() *Engine { return &Engine{b: newBuilder()} }

func (g *Engine) Apply(e event.Event) { g.b.apply(e) }

func (g *Engine) State(now time.Time) State { return g.b.snapshot(now) }
