package claudecode

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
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
	ToolResponse        json.RawMessage `json:"tool_response"`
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
			Type:  event.TaskTodo,
			Title: taskTitle(in),
		}
	case "TaskCompleted":
		base.Kind = event.KindTaskEnded
		base.Task = &event.TaskRef{
			ID:     in.TaskID,
			Type:   event.TaskTodo,
			Title:  taskTitle(in),
			Status: event.StatusCompleted,
		}
	case "PreToolUse":
		task, ok := toolTask(in)
		if !ok {
			return event.Event{}, false
		}
		base.Kind = event.KindTaskStarted
		base.Task = task
	case "PostToolUse":
		task, ok := toolTask(in)
		if !ok {
			return event.Event{}, false
		}
		base.Kind = event.KindTaskEnded
		task.Status = event.StatusCompleted
		if task.Type == event.TaskWorkflow {
			task.OutputRef = workflowOutputRef(in.ToolResponse)
		}
		base.Task = task
	case "PostToolUseFailure":
		task, ok := toolTask(in)
		if !ok {
			return event.Event{}, false
		}
		base.Kind = event.KindTaskEnded
		task.Status = event.StatusFailed
		if task.Type == event.TaskWorkflow {
			task.OutputRef = workflowOutputRef(in.ToolResponse)
		}
		base.Task = task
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

// toolTask builds the TaskRef for a Pre/Post tool-use event. Only the tools
// ccmon tracks (Bash → shell, Workflow → workflow) are recognized; anything
// else returns ok=false so ParseHookInput rejects the payload. The Pre/Post
// pair share a deterministic id via toolTaskID (identical tool_input).
func toolTask(in hookInput) (*event.TaskRef, bool) {
	switch in.ToolName {
	case "Bash":
		return &event.TaskRef{
			ID:    toolTaskID(in.SessionID, in.AgentID, in.PromptID, in.ToolName, in.ToolInput),
			Type:  event.TaskShell,
			Title: bashTitle(in.ToolInput),
		}, true
	case "Workflow":
		return &event.TaskRef{
			ID:    toolTaskID(in.SessionID, in.AgentID, in.PromptID, in.ToolName, in.ToolInput),
			Type:  event.TaskWorkflow,
			Title: workflowTitle(in.ToolInput),
		}, true
	default:
		return nil, false
	}
}

// workflowNameRe pulls the workflow name out of the script's YAML meta block
// (e.g. `name: 'deep-research-tiered'`) when tool_input.name is absent.
var workflowNameRe = regexp.MustCompile(`name:\s*'([^']+)'`)

// workflowTitle names a Workflow run from tool_input.name, falling back to the
// name declared inside tool_input.script, then to a literal "workflow".
func workflowTitle(toolInput json.RawMessage) string {
	var ti struct {
		Name   string `json:"name"`
		Script string `json:"script"`
	}
	if err := json.Unmarshal(toolInput, &ti); err == nil {
		if ti.Name != "" {
			return truncateRunes(ti.Name, 60)
		}
		if m := workflowNameRe.FindStringSubmatch(ti.Script); len(m) >= 2 {
			return truncateRunes(m[1], 60)
		}
	}
	return "workflow"
}

// transcriptDirRe captures the workflow transcript directory that
// PostToolUse(Workflow).tool_response announces on its own line.
var transcriptDirRe = regexp.MustCompile(`Transcript dir:\s*(.+)`)

// workflowOutputRef extracts the "Transcript dir: <path>" line from a
// PostToolUse(Workflow) tool_response and returns the path (the workflow's
// output bridge). tool_response is usually a JSON string; if it is a JSON
// object the raw bytes are searched as a fallback. Empty when no line matches.
func workflowOutputRef(toolResponse json.RawMessage) string {
	if len(toolResponse) == 0 {
		return ""
	}
	text := string(toolResponse)
	var s string
	if err := json.Unmarshal(toolResponse, &s); err == nil {
		text = s
	}
	m := transcriptDirRe.FindStringSubmatch(text)
	if len(m) < 2 {
		return ""
	}
	return strings.TrimSpace(m[1])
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
