// Package event defines ccmon's harness-agnostic event schema and its JSONL
// wire encoding. One event is exactly one line in the spool.
package event

import (
	"encoding/json"
	"time"
)

type Kind string

const (
	KindSessionStarted  Kind = "session_started"
	KindSessionEnded    Kind = "session_ended"
	KindPromptSubmitted Kind = "prompt_submitted"
	KindTurnEnded       Kind = "turn_ended"
	KindTaskStarted     Kind = "task_started"
	KindTaskProgress    Kind = "task_progress" // reserved; not produced in v1
	KindTaskEnded       Kind = "task_ended"
	KindNotification    Kind = "notification"
)

type TaskType string

const (
	TaskShell    TaskType = "shell"
	TaskSubagent TaskType = "subagent"
	TaskWorkflow TaskType = "workflow"
	TaskTodo     TaskType = "todo" // TaskCreated/Completed todo-list items
)

type TaskStatus string

const (
	StatusCompleted TaskStatus = "completed"
	StatusFailed    TaskStatus = "failed"
	StatusStopped   TaskStatus = "stopped"
)

type TaskRef struct {
	ID        string     `json:"id"`
	Type      TaskType   `json:"type"`
	Title     string     `json:"title,omitempty"`
	Status    TaskStatus `json:"status,omitempty"` // only on task_ended
	OutputRef string     `json:"output_ref,omitempty"`
}

type Event struct {
	V         int             `json:"v"`
	TS        time.Time       `json:"ts"` // RFC3339, UTC
	Harness   string          `json:"harness"`
	SessionID string          `json:"session_id"`
	Project   string          `json:"project,omitempty"`
	Kind      Kind            `json:"kind"`
	Task      *TaskRef        `json:"task,omitempty"`
	Raw       json.RawMessage `json:"raw,omitempty"`
}

// Marshal encodes e as a single JSONL record. The returned bytes never contain
// a newline; the store is responsible for the line terminator.
func Marshal(e Event) ([]byte, error) {
	return json.Marshal(e)
}

// Unmarshal decodes a single JSONL record. Unknown fields are ignored so newer
// producers stay readable by older binaries.
func Unmarshal(line []byte) (Event, error) {
	var e Event
	if err := json.Unmarshal(line, &e); err != nil {
		return Event{}, err
	}
	return e, nil
}
