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
	TranscriptPath      string          `json:"transcript_path"`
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
		// Real SubagentStart payloads carry no agent_transcript_path (field-
		// verified 2026-07-19); derive a regular agent's transcript path from
		// the session transcript_path so its preview/meta work while running.
		// An explicit agent_transcript_path, if ever present, still wins.
		ref := in.AgentTranscriptPath
		if ref == "" && in.AgentType != "workflow-subagent" {
			ref = subagentStartRef(in.TranscriptPath, in.AgentID)
		}
		base.Task = &event.TaskRef{
			ID:        in.AgentID,
			Type:      event.TaskSubagent,
			Title:     in.AgentType,
			OutputRef: ref,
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
		if task.Type == event.TaskWorkflow {
			task.OutputRef = workflowOutputRef(in.ToolResponse)
			if workflowAsyncLaunch(in.ToolResponse) {
				// The Workflow tool returned an async handle for a
				// still-running background run (see
				// docs/api-verification-notes.md): re-emit task_started for
				// the same task id instead of ending it. The engine's
				// task_started handling both keeps the task running and
				// (since OutputRef is now non-empty) fills in the
				// transcriptDir output_ref — task_ended would wrongly mark
				// the card finished within milliseconds of it starting.
				if name := workflowResponseName(in.ToolResponse); name != "" {
					// tool_response.workflowName is the tool's real run
					// name, filled in only once the run actually starts —
					// a better title than Pre's tool_input-derived guess
					// (e.g. the bare "workflow" fallback for scriptPath-
					// invoked calls). The engine's task_started handling
					// upgrades the existing task's title to this value.
					task.Title = truncateRunes(name, 60)
				}
				base.Kind = event.KindTaskStarted
				base.Task = task
				return base, true
			}
		}
		base.Kind = event.KindTaskEnded
		task.Status = event.StatusCompleted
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

// bashTitle returns the Bash card title: the human-readable
// tool_input.description (what Claude Desktop titles its Background-tasks cards
// with; field-verified 2026-07-19, see docs/api-verification-notes.md) when
// present, else the command's first 60 runes (the original behavior). Both are
// clamped to 60 runes.
func bashTitle(toolInput json.RawMessage) string {
	var ti struct {
		Command     string `json:"command"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(toolInput, &ti); err != nil {
		return ""
	}
	if ti.Description != "" {
		return truncateRunes(ti.Description, 60)
	}
	return truncateRunes(ti.Command, 60)
}

// subagentStartRef derives a regular (non-workflow) subagent's transcript path
// at SubagentStart time from the session transcript_path and agent_id. Claude
// Code stores such a transcript at
// "<session-transcript-without-.jsonl>\subagents\agent-<agent_id>.jsonl"
// (field-verified on disk 2026-07-19; see docs/api-verification-notes.md).
// Workflow-subagents live under a wf_<unknown> directory that is not derivable
// at Start, so the caller skips them. An empty transcript_path or agent_id
// yields "".
//
// transcript_path describes the monitored machine, not the machine running
// this code, so path/filepath (which assumes the host OS's separator) cannot
// be used here: on a Linux runner it would fail to split a Windows-style
// path. Instead the separator is detected as the last of "/" or "\" found in
// transcript_path (defaulting to "/" when neither appears) and reused
// verbatim to join the derived components.
func subagentStartRef(transcriptPath, agentID string) string {
	if transcriptPath == "" || agentID == "" {
		return ""
	}
	sep := "/"
	if i := strings.LastIndexAny(transcriptPath, `/\`); i >= 0 {
		sep = string(transcriptPath[i])
	}
	base := strings.TrimSuffix(transcriptPath, ".jsonl")
	return base + sep + "subagents" + sep + "agent-" + agentID + ".jsonl"
}

// toolTask builds the TaskRef for a Pre/Post tool-use event. Only the tools
// ccmon tracks (Bash → shell, Workflow → workflow) are recognized; anything
// else returns ok=false so ParseHookInput rejects the payload. The Pre/Post
// pair share a deterministic id via toolTaskID (identical tool_input, or for
// Workflow the normalized workflowHashInput — see its doc comment).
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
			ID:    toolTaskID(in.SessionID, in.AgentID, in.PromptID, in.ToolName, workflowHashInput(in.ToolInput)),
			Type:  event.TaskWorkflow,
			Title: workflowTitle(in.ToolInput),
		}, true
	default:
		return nil, false
	}
}

// workflowHashInput returns the tool_input bytes toolTaskID hashes for a
// Workflow call. For scriptPath-invoked runs, Claude Code enriches
// PostToolUse.tool_input with a resolved "script" field (the file's
// contents) that PreToolUse never carries (2026-07-19 live capture; see
// docs/api-verification-notes.md) — hashing the raw tool_input would then
// make Pre and Post/async-re-emit derive two different task ids for the
// same call. When scriptPath is present, only it is hashed (the script
// content it resolves to adds no distinguishing information); otherwise the
// tool_input is hashed unchanged.
func workflowHashInput(toolInput json.RawMessage) json.RawMessage {
	var ti struct {
		ScriptPath string `json:"scriptPath"`
	}
	if err := json.Unmarshal(toolInput, &ti); err == nil && ti.ScriptPath != "" {
		b, err := json.Marshal(struct {
			ScriptPath string `json:"scriptPath"`
		}{ti.ScriptPath})
		if err == nil {
			return b
		}
	}
	return toolInput
}

// workflowNameRe pulls the workflow name out of the script's YAML meta block
// (e.g. `name: 'deep-research-tiered'`) when tool_input.name is absent.
var workflowNameRe = regexp.MustCompile(`name:\s*'([^']+)'`)

// workflowTitle names a Workflow run from tool_input.name, falling back to
// the name declared inside tool_input.script, then to the tool_input.
// scriptPath basename (see scriptPathBasename), then to a literal "workflow".
func workflowTitle(toolInput json.RawMessage) string {
	var ti struct {
		Name       string `json:"name"`
		Script     string `json:"script"`
		ScriptPath string `json:"scriptPath"`
	}
	if err := json.Unmarshal(toolInput, &ti); err == nil {
		if ti.Name != "" {
			return truncateRunes(ti.Name, 60)
		}
		if m := workflowNameRe.FindStringSubmatch(ti.Script); len(m) >= 2 {
			return truncateRunes(m[1], 60)
		}
		if base := scriptPathBasename(ti.ScriptPath); base != "" {
			return truncateRunes(base, 60)
		}
	}
	return "workflow"
}

// scriptPathBasename recovers a workflow name guess from a scriptPath's file
// name, for PreToolUse(Workflow) calls where tool_input carries only
// scriptPath (no name or script text; see workflowHashInput's doc comment on
// why PostToolUse can carry more). Basenames are generated as
// "<workflow-name>-wf_<runID>.<ext>" (e.g.
// "ccmon-doc-denetimi-wf_b3f02d8f-afb.js"); the trailing "-wf_<runID>" and
// extension are stripped to recover "<workflow-name>". Empty scriptPath (or
// one with nothing left after stripping) returns "".
func scriptPathBasename(scriptPath string) string {
	base := scriptPath
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	if i := strings.LastIndex(base, "."); i > 0 {
		base = base[:i]
	}
	if i := strings.LastIndex(base, "-wf_"); i >= 0 {
		base = base[:i]
	}
	return base
}

// transcriptDirRe captures the workflow transcript directory that a
// synchronous/failed PostToolUse(Workflow).tool_response announces on its own
// text line (the fallback path; see workflowOutputRef).
var transcriptDirRe = regexp.MustCompile(`Transcript dir:\s*(.+)`)

// workflowResponse is the real captured object shape PostToolUse(Workflow)
// returns when the Workflow tool starts a background run and returns an async
// handle immediately, rather than the finished/failed result (2026-07-17 live
// test; see docs/api-verification-notes.md). Decoding also doubles as the
// object-vs-string discriminator: a plain-string tool_response fails to
// unmarshal into this struct.
type workflowResponse struct {
	Status        string `json:"status"`
	TranscriptDir string `json:"transcriptDir"`
	WorkflowName  string `json:"workflowName"`
}

// decodeWorkflowResponse decodes toolResponse as a workflowResponse object,
// returning ok=false (never an error) for non-object shapes such as a plain
// JSON string or an absent value.
func decodeWorkflowResponse(toolResponse json.RawMessage) (workflowResponse, bool) {
	var r workflowResponse
	if len(toolResponse) == 0 {
		return r, false
	}
	if err := json.Unmarshal(toolResponse, &r); err != nil {
		return workflowResponse{}, false
	}
	return r, true
}

// workflowAsyncLaunch reports whether a PostToolUse(Workflow) tool_response
// object signals the Workflow tool returned an async handle for a
// still-running background run (status "async_launched"), as opposed to a
// finished/failed result.
func workflowAsyncLaunch(toolResponse json.RawMessage) bool {
	r, ok := decodeWorkflowResponse(toolResponse)
	return ok && r.Status == "async_launched"
}

// workflowResponseName extracts a PostToolUse(Workflow) tool_response
// object's workflowName field (the Workflow tool's real run name). Empty for
// non-object responses or when the field is absent.
func workflowResponseName(toolResponse json.RawMessage) string {
	r, ok := decodeWorkflowResponse(toolResponse)
	if !ok {
		return ""
	}
	return r.WorkflowName
}

// workflowOutputRef extracts a PostToolUse/PostToolUseFailure(Workflow)
// tool_response's transcript-directory output_ref (the workflow's output
// bridge). An object response (the real async-launch shape) is read via its
// transcriptDir field; anything else falls back to scanning for the
// "Transcript dir: <path>" text line a synchronous/failure tool_response
// carries as a JSON string. Empty when neither yields a path.
func workflowOutputRef(toolResponse json.RawMessage) string {
	if len(toolResponse) == 0 {
		return ""
	}
	if r, ok := decodeWorkflowResponse(toolResponse); ok && r.TranscriptDir != "" {
		return strings.TrimSpace(r.TranscriptDir)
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
