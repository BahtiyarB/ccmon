// Package engine derives session and task state from a generic event stream.
// Reduce is a pure function of (events, now); Engine is its incremental wrapper
// producing byte-for-byte identical output.
package engine

import (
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
	// Event handling is grown in later tasks; task 1 accumulates nothing.
}

func (b *builder) snapshot(now time.Time) State {
	return State{Sessions: make([]Session, 0), GeneratedAt: now}
}
