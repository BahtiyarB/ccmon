package claudecode

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
)

// Harness identifies events produced from Claude Code hook payloads.
const Harness = "claude-code"

// hookInput mirrors the routing fields Claude Code sends across hook events
// (verified against Claude Code 2.1.201; see docs/api-verification-notes.md).
// Non-routing fields are not decoded here: the full payload is preserved
// losslessly in Event.Raw.
type hookInput struct {
	SessionID           string          `json:"session_id"`
	CWD                 string          `json:"cwd"`
	HookEventName       string          `json:"hook_event_name"`
	PromptID            string          `json:"prompt_id"`
	AgentID             string          `json:"agent_id"`
	AgentType           string          `json:"agent_type"`
	AgentTranscriptPath string          `json:"agent_transcript_path"`
	TaskID              string          `json:"task_id"`
	TaskSubject         string          `json:"task_subject"`
	TaskTitle           string          `json:"task_title"`
	ToolName            string          `json:"tool_name"`
	ToolInput           json.RawMessage `json:"tool_input"`
}

// ParseHookInput converts a Claude Code hook stdin payload into a generic
// event. Unrecognized or irrelevant payloads return ok=false (never an error);
// now stamps the event timestamp (a parameter for testability).
func ParseHookInput(stdin []byte, now time.Time) (event.Event, bool) {
	var in hookInput
	if err := json.Unmarshal(stdin, &in); err != nil {
		return event.Event{}, false
	}
	if in.HookEventName == "" || in.SessionID == "" {
		return event.Event{}, false
	}
	raw, err := compactJSON(stdin)
	if err != nil {
		return event.Event{}, false
	}
	base := event.Event{
		V:         1,
		TS:        now.UTC(),
		Harness:   Harness,
		SessionID: in.SessionID,
		Project:   in.CWD,
		Raw:       raw,
	}
	switch in.HookEventName {
	case "SessionStart":
		base.Kind = event.KindSessionStarted
	case "SessionEnd":
		base.Kind = event.KindSessionEnded
	case "UserPromptSubmit":
		base.Kind = event.KindPromptSubmitted
	case "Stop":
		if in.AgentID != "" {
			return event.Event{}, false
		}
		base.Kind = event.KindTurnEnded
	case "SubagentStart":
		base.Kind = event.KindTaskStarted
		base.Task = &event.TaskRef{
			ID:        in.AgentID,
			Type:      event.TaskSubagent,
			Title:     in.AgentType,
			OutputRef: in.AgentTranscriptPath,
		}
	case "SubagentStop":
		base.Kind = event.KindTaskEnded
		base.Task = &event.TaskRef{
			ID:        in.AgentID,
			Type:      event.TaskSubagent,
			Title:     in.AgentType,
			Status:    event.StatusCompleted,
			OutputRef: in.AgentTranscriptPath,
		}
	case "TaskCreated":
		base.Kind = event.KindTaskStarted
		base.Task = &event.TaskRef{
			ID:    in.TaskID,
			Type:  event.TaskWorkflow,
			Title: taskTitle(in),
		}
	case "TaskCompleted":
		base.Kind = event.KindTaskEnded
		base.Task = &event.TaskRef{
			ID:     in.TaskID,
			Type:   event.TaskWorkflow,
			Title:  taskTitle(in),
			Status: event.StatusCompleted,
		}
	case "PreToolUse":
		if in.ToolName != "Bash" {
			return event.Event{}, false
		}
		base.Kind = event.KindTaskStarted
		base.Task = &event.TaskRef{
			ID:    toolTaskID(in.SessionID, in.AgentID, in.PromptID, in.ToolName, in.ToolInput),
			Type:  event.TaskShell,
			Title: bashTitle(in.ToolInput),
		}
	case "PostToolUse":
		if in.ToolName != "Bash" {
			return event.Event{}, false
		}
		base.Kind = event.KindTaskEnded
		base.Task = &event.TaskRef{
			ID:     toolTaskID(in.SessionID, in.AgentID, in.PromptID, in.ToolName, in.ToolInput),
			Type:   event.TaskShell,
			Title:  bashTitle(in.ToolInput),
			Status: event.StatusCompleted,
		}
	case "PostToolUseFailure":
		if in.ToolName != "Bash" {
			return event.Event{}, false
		}
		base.Kind = event.KindTaskEnded
		base.Task = &event.TaskRef{
			ID:     toolTaskID(in.SessionID, in.AgentID, in.PromptID, in.ToolName, in.ToolInput),
			Type:   event.TaskShell,
			Title:  bashTitle(in.ToolInput),
			Status: event.StatusFailed,
		}
	case "Notification":
		base.Kind = event.KindNotification
	default:
		return event.Event{}, false
	}
	return base, true
}

// toolTaskID derives a deterministic shell-task id so a PreToolUse event and
// its matching PostToolUse/PostToolUseFailure (emitted by separate processes)
// share the same id. It hashes the identifying fields with NUL separators and
// keeps the first 12 hex characters.
func toolTaskID(sessionID, agentID, promptID, toolName string, toolInput json.RawMessage) string {
	h := sha256.New()
	h.Write([]byte(sessionID))
	h.Write([]byte{0})
	h.Write([]byte(agentID))
	h.Write([]byte{0})
	h.Write([]byte(promptID))
	h.Write([]byte{0})
	h.Write([]byte(toolName))
	h.Write([]byte{0})
	h.Write(canonicalJSON(toolInput))
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// taskTitle returns the TaskCreated/TaskCompleted title. Real payloads carry
// it as task_subject; task_title falls back for forward/back compat with the
// (unobserved) documented field name.
func taskTitle(in hookInput) string {
	if in.TaskSubject != "" {
		return in.TaskSubject
	}
	return in.TaskTitle
}

// bashTitle extracts the Bash command and truncates it to 60 characters.
func bashTitle(toolInput json.RawMessage) string {
	var ti struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(toolInput, &ti); err != nil {
		return ""
	}
	return truncateRunes(ti.Command, 60)
}

// canonicalJSON returns a stable, key-sorted encoding of raw so identical tool
// inputs hash identically regardless of key order or whitespace.
func canonicalJSON(raw json.RawMessage) []byte {
	if len(raw) == 0 {
		return []byte("null")
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return raw
	}
	out, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return out
}

// compactJSON strips insignificant whitespace (and thus any newlines) so the
// payload can be embedded in a single JSONL line via event.Marshal.
func compactJSON(data []byte) (json.RawMessage, error) {
	var buf bytes.Buffer
	if err := json.Compact(&buf, data); err != nil {
		return nil, err
	}
	return json.RawMessage(buf.Bytes()), nil
}

// truncateRunes returns the first n runes of s.
func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
