package claudecode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "hooks", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return data
}

func jsonEqual(t *testing.T, a, b []byte) bool {
	t.Helper()
	var av, bv any
	if err := json.Unmarshal(a, &av); err != nil {
		t.Fatalf("unmarshal a: %v", err)
	}
	if err := json.Unmarshal(b, &bv); err != nil {
		t.Fatalf("unmarshal b: %v", err)
	}
	return reflect.DeepEqual(av, bv)
}

func isHex12(s string) bool {
	if len(s) != 12 {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func TestParseHookInput_Golden(t *testing.T) {
	now := time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		file string
		want event.Event
	}{
		{
			file: "session_start.json",
			want: event.Event{
				V: 1, TS: now, Harness: Harness,
				SessionID: "sess-abc123", Project: `D:\AI\Projects\demo`,
				Kind: event.KindSessionStarted,
			},
		},
		{
			file: "session_end.json",
			want: event.Event{
				V: 1, TS: now, Harness: Harness,
				SessionID: "sess-abc123", Project: `D:\AI\Projects\demo`,
				Kind: event.KindSessionEnded,
			},
		},
		{
			file: "user_prompt_submit.json",
			want: event.Event{
				V: 1, TS: now, Harness: Harness,
				SessionID: "sess-abc123", Project: `D:\AI\Projects\demo`,
				Kind: event.KindPromptSubmitted,
			},
		},
		{
			file: "stop.json",
			want: event.Event{
				V: 1, TS: now, Harness: Harness,
				SessionID: "sess-abc123", Project: `D:\AI\Projects\demo`,
				Kind: event.KindTurnEnded,
			},
		},
		{
			file: "subagent_start.json",
			want: event.Event{
				V: 1, TS: now, Harness: Harness,
				SessionID: "sess-abc123", Project: `D:\AI\Projects\demo`,
				Kind: event.KindTaskStarted,
				Task: &event.TaskRef{
					ID: "9f65917d", Type: event.TaskSubagent,
					Title:     "deep-research",
					OutputRef: `C:\Users\bahtiyar\.claude\projects\demo\subagents\agent-9f65917d.jsonl`,
				},
			},
		},
		{
			file: "subagent_stop.json",
			want: event.Event{
				V: 1, TS: now, Harness: Harness,
				SessionID: "sess-abc123", Project: `D:\AI\Projects\demo`,
				Kind: event.KindTaskEnded,
				Task: &event.TaskRef{
					ID: "9f65917d", Type: event.TaskSubagent,
					Title: "deep-research", Status: event.StatusCompleted,
					OutputRef: `C:\Users\bahtiyar\.claude\projects\demo\subagents\agent-9f65917d.jsonl`,
				},
			},
		},
		{
			file: "task_created.json",
			want: event.Event{
				V: 1, TS: now, Harness: Harness,
				SessionID: "sess-abc123", Project: `D:\AI\Projects\demo`,
				Kind: event.KindTaskStarted,
				Task: &event.TaskRef{
					ID: "wf-5", Type: event.TaskTodo, Title: "Nightly build",
				},
			},
		},
		{
			file: "task_completed.json",
			want: event.Event{
				V: 1, TS: now, Harness: Harness,
				SessionID: "sess-abc123", Project: `D:\AI\Projects\demo`,
				Kind: event.KindTaskEnded,
				Task: &event.TaskRef{
					ID: "wf-5", Type: event.TaskTodo, Title: "Nightly build",
					Status: event.StatusCompleted,
				},
			},
		},
		{
			file: "notification.json",
			want: event.Event{
				V: 1, TS: now, Harness: Harness,
				SessionID: "sess-abc123", Project: `D:\AI\Projects\demo`,
				Kind: event.KindNotification,
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			stdin := readFixture(t, tc.file)
			got, ok := ParseHookInput(stdin, now)
			if !ok {
				t.Fatalf("ParseHookInput(%s) ok=false, want true", tc.file)
			}
			if got.V != tc.want.V {
				t.Errorf("V = %d, want %d", got.V, tc.want.V)
			}
			if !got.TS.Equal(tc.want.TS) {
				t.Errorf("TS = %s, want %s", got.TS, tc.want.TS)
			}
			if got.Harness != tc.want.Harness {
				t.Errorf("Harness = %q, want %q", got.Harness, tc.want.Harness)
			}
			if got.SessionID != tc.want.SessionID {
				t.Errorf("SessionID = %q, want %q", got.SessionID, tc.want.SessionID)
			}
			if got.Project != tc.want.Project {
				t.Errorf("Project = %q, want %q", got.Project, tc.want.Project)
			}
			if got.Kind != tc.want.Kind {
				t.Errorf("Kind = %q, want %q", got.Kind, tc.want.Kind)
			}
			if !reflect.DeepEqual(got.Task, tc.want.Task) {
				t.Errorf("Task = %+v, want %+v", got.Task, tc.want.Task)
			}
			if !jsonEqual(t, got.Raw, stdin) {
				t.Errorf("Raw = %s, want json-equal to fixture", got.Raw)
			}
		})
	}
}

func TestParseHookInput_Rejected(t *testing.T) {
	now := time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		stdin []byte
	}{
		{"stop_from_subagent", readFixture(t, "stop_subagent.json")},
		{"non_bash_tool", readFixture(t, "pre_tool_use_read.json")},
		{"empty", []byte{}},
		{"malformed", []byte("{not json")},
		{"unknown_event", []byte(`{"session_id":"x","cwd":"c","hook_event_name":"Frobnicate"}`)},
		{"missing_session_id", []byte(`{"cwd":"c","hook_event_name":"SessionStart"}`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseHookInput(tc.stdin, now)
			if ok {
				t.Fatalf("ParseHookInput ok=true, want false")
			}
			if !reflect.DeepEqual(got, event.Event{}) {
				t.Errorf("returned non-zero event: %+v", got)
			}
		})
	}
}

func TestParseHookInput_TaskTitleSubjectFallback(t *testing.T) {
	now := time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)

	// task_title only (no task_subject): falls back to task_title for
	// forward/back compat with the documented-but-unobserved field name.
	titleOnly := []byte(`{"session_id":"sess-1","cwd":"c","hook_event_name":"TaskCreated","task_id":"wf-1","task_title":"Docs-only field"}`)
	got, ok := ParseHookInput(titleOnly, now)
	if !ok {
		t.Fatal("ParseHookInput(titleOnly) ok=false")
	}
	if got.Task.Title != "Docs-only field" {
		t.Errorf("Title = %q, want %q (task_title fallback)", got.Task.Title, "Docs-only field")
	}

	// Both present: task_subject (the real field) takes precedence.
	both := []byte(`{"session_id":"sess-1","cwd":"c","hook_event_name":"TaskCompleted","task_id":"wf-1","task_subject":"Real field","task_title":"Docs-only field"}`)
	got, ok = ParseHookInput(both, now)
	if !ok {
		t.Fatal("ParseHookInput(both) ok=false")
	}
	if got.Task.Title != "Real field" {
		t.Errorf("Title = %q, want %q (task_subject precedence)", got.Task.Title, "Real field")
	}
}

func TestParseHookInput_WorkflowTasks(t *testing.T) {
	now := time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)

	// tool_input.name wins over the script's embedded name.
	named, ok := ParseHookInput(readFixture(t, "pre_tool_use_workflow_named.json"), now)
	if !ok {
		t.Fatal("pre_tool_use_workflow_named ok=false")
	}
	if named.Kind != event.KindTaskStarted {
		t.Errorf("named.Kind = %q, want %q", named.Kind, event.KindTaskStarted)
	}
	if named.Task.Type != event.TaskWorkflow {
		t.Errorf("named.Task.Type = %q, want %q", named.Task.Type, event.TaskWorkflow)
	}
	if named.Task.Title != "my-workflow" {
		t.Errorf("named title = %q, want %q (tool_input.name wins)", named.Task.Title, "my-workflow")
	}

	// No name field: title comes from the script's `name: '...'` meta line.
	pre, ok := ParseHookInput(readFixture(t, "pre_tool_use_workflow_script.json"), now)
	if !ok {
		t.Fatal("pre_tool_use_workflow_script ok=false")
	}
	if pre.Task.Type != event.TaskWorkflow {
		t.Errorf("pre.Task.Type = %q, want %q", pre.Task.Type, event.TaskWorkflow)
	}
	if pre.Task.Title != "deep-research-tiered" {
		t.Errorf("pre title = %q, want %q (script name regex)", pre.Task.Title, "deep-research-tiered")
	}

	// PostToolUse(Workflow): completed, transcript dir captured into output_ref.
	post, ok := ParseHookInput(readFixture(t, "post_tool_use_workflow.json"), now)
	if !ok {
		t.Fatal("post_tool_use_workflow ok=false")
	}
	if post.Kind != event.KindTaskEnded {
		t.Errorf("post.Kind = %q, want %q", post.Kind, event.KindTaskEnded)
	}
	if post.Task.Status != event.StatusCompleted {
		t.Errorf("post status = %q, want completed", post.Task.Status)
	}
	wantDir := `C:\Users\bahtiyar\.claude\projects\demo\subagents\workflows\wf_9f65917d-ff1`
	if post.Task.OutputRef != wantDir {
		t.Errorf("post output_ref = %q, want %q (Transcript dir bridge)", post.Task.OutputRef, wantDir)
	}

	// Pre and Post of the same Workflow call share a deterministic id.
	if pre.Task.ID != post.Task.ID {
		t.Errorf("workflow task IDs differ: pre=%q post=%q", pre.Task.ID, post.Task.ID)
	}
	if !isHex12(pre.Task.ID) {
		t.Errorf("workflow Task.ID = %q, want 12 lowercase hex chars", pre.Task.ID)
	}

	// PostToolUse(Workflow) with a real captured async-launch tool_response
	// (a JSON object, status "async_launched"): the Workflow tool returned an
	// async handle immediately, so the card must stay running (task_started,
	// not task_ended) while still picking up the transcriptDir output_ref.
	async, ok := ParseHookInput(readFixture(t, "post_tool_use_workflow_async.json"), now)
	if !ok {
		t.Fatal("post_tool_use_workflow_async ok=false")
	}
	if async.Kind != event.KindTaskStarted {
		t.Errorf("async.Kind = %q, want %q (async_launched keeps the card running)", async.Kind, event.KindTaskStarted)
	}
	if async.Task.Status != "" {
		t.Errorf("async.Task.Status = %q, want empty (status is only set on task_ended)", async.Task.Status)
	}
	wantAsyncDir := `C:\Users\bahtiyar\.claude\projects\demo\subagents\workflows\wf_b3f02d8f-afb`
	if async.Task.OutputRef != wantAsyncDir {
		t.Errorf("async.Task.OutputRef = %q, want %q (transcriptDir field, not text-regex)", async.Task.OutputRef, wantAsyncDir)
	}
	if async.Task.ID != pre.Task.ID {
		t.Errorf("async.Task.ID = %q, want %q (same tool call as pre)", async.Task.ID, pre.Task.ID)
	}
	// The fixture's tool_response.workflowName ("ccmon-doc-denetimi") deliberately
	// differs from tool_input.script's meta name ("deep-research-tiered"): the
	// async re-emit's title must prefer tool_response.workflowName (the tool's
	// real run name, filled in only once the run actually starts) over the
	// tool_input-derived name Pre had to guess with.
	if async.Task.Title != "ccmon-doc-denetimi" {
		t.Errorf("async.Task.Title = %q, want %q (tool_response.workflowName wins over tool_input.script name)", async.Task.Title, "ccmon-doc-denetimi")
	}
}

// TestParseHookInput_WorkflowScriptPathIDAndTitle pins the fix for a
// field-verified bug (2026-07-19 live run): for a scriptPath-invoked
// Workflow call, Claude Code enriches PostToolUse.tool_input with a resolved
// "script" field that PreToolUse never carries (see
// docs/api-verification-notes.md), which used to make the Pre and the
// async-launch Post/re-emit hash to two different task ids (duplicate card,
// unbound children). Both must now derive the same id, and Pre's title
// should fall back to the scriptPath basename (stripped of its trailing
// "-wf_<runID>" and extension) rather than the bare "workflow" literal.
func TestParseHookInput_WorkflowScriptPathIDAndTitle(t *testing.T) {
	now := time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)

	pre, ok := ParseHookInput(readFixture(t, "pre_tool_use_workflow_scriptpath.json"), now)
	if !ok {
		t.Fatal("pre_tool_use_workflow_scriptpath ok=false")
	}
	if pre.Task.Title != "ccmon-doc-denetimi" {
		t.Errorf("pre title = %q, want %q (scriptPath basename fallback)", pre.Task.Title, "ccmon-doc-denetimi")
	}

	async, ok := ParseHookInput(readFixture(t, "post_tool_use_workflow_scriptpath_async.json"), now)
	if !ok {
		t.Fatal("post_tool_use_workflow_scriptpath_async ok=false")
	}
	if async.Kind != event.KindTaskStarted {
		t.Errorf("async.Kind = %q, want %q (async_launched keeps the card running)", async.Kind, event.KindTaskStarted)
	}
	if async.Task.Title != "ccmon-doc-denetimi" {
		t.Errorf("async title = %q, want %q (script meta name)", async.Task.Title, "ccmon-doc-denetimi")
	}
	wantDir := `C:\Users\bahtiyar\.claude\projects\demo\subagents\workflows\wf_ebd40ccb-2f4`
	if async.Task.OutputRef != wantDir {
		t.Errorf("async output_ref = %q, want %q", async.Task.OutputRef, wantDir)
	}

	if pre.Task.ID != async.Task.ID {
		t.Errorf("workflow task IDs diverge across the tool_input enrichment: pre=%q async=%q, want equal", pre.Task.ID, async.Task.ID)
	}
	if !isHex12(pre.Task.ID) {
		t.Errorf("Task.ID = %q, want 12 lowercase hex chars", pre.Task.ID)
	}
}

func TestParseHookInput_ShellTasks(t *testing.T) {
	now := time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)

	pre, ok := ParseHookInput(readFixture(t, "pre_tool_use_bash.json"), now)
	if !ok {
		t.Fatal("pre_tool_use_bash ok=false")
	}
	post, ok := ParseHookInput(readFixture(t, "post_tool_use_bash.json"), now)
	if !ok {
		t.Fatal("post_tool_use_bash ok=false")
	}
	fail, ok := ParseHookInput(readFixture(t, "post_tool_use_failure_bash.json"), now)
	if !ok {
		t.Fatal("post_tool_use_failure_bash ok=false")
	}

	if pre.Kind != event.KindTaskStarted {
		t.Errorf("pre.Kind = %q, want %q", pre.Kind, event.KindTaskStarted)
	}
	if post.Kind != event.KindTaskEnded {
		t.Errorf("post.Kind = %q, want %q", post.Kind, event.KindTaskEnded)
	}
	if fail.Kind != event.KindTaskEnded {
		t.Errorf("fail.Kind = %q, want %q", fail.Kind, event.KindTaskEnded)
	}

	for _, e := range []event.Event{pre, post, fail} {
		if e.Task == nil {
			t.Fatal("shell event has nil Task")
		}
		if e.Task.Type != event.TaskShell {
			t.Errorf("Task.Type = %q, want %q", e.Task.Type, event.TaskShell)
		}
		// The human-readable tool_input.description titles the card (Desktop's
		// card title), not the raw command.
		if e.Task.Title != "Run the full Go test suite" {
			t.Errorf("Task.Title = %q, want %q", e.Task.Title, "Run the full Go test suite")
		}
	}

	if post.Task.Status != event.StatusCompleted {
		t.Errorf("post status = %q, want completed", post.Task.Status)
	}
	if fail.Task.Status != event.StatusFailed {
		t.Errorf("fail status = %q, want failed", fail.Task.Status)
	}

	// Pre/Post/Failure of the same tool call must share a deterministic id.
	if pre.Task.ID != post.Task.ID || pre.Task.ID != fail.Task.ID {
		t.Errorf("shell task IDs differ: pre=%q post=%q fail=%q",
			pre.Task.ID, post.Task.ID, fail.Task.ID)
	}
	if !isHex12(pre.Task.ID) {
		t.Errorf("Task.ID = %q, want 12 lowercase hex chars", pre.Task.ID)
	}

	// run_in_background flag is preserved losslessly in Raw.
	var rawObj struct {
		ToolInput struct {
			RunInBackground bool `json:"run_in_background"`
		} `json:"tool_input"`
	}
	if err := json.Unmarshal(pre.Raw, &rawObj); err != nil {
		t.Fatalf("unmarshal pre.Raw: %v", err)
	}
	if !rawObj.ToolInput.RunInBackground {
		t.Errorf("run_in_background not preserved in Raw")
	}
}

// TestParseHookInput_ShellTitleDescriptionFallback pins change A: a Bash card's
// title is tool_input.description when present, and falls back to the command
// (first 60 chars) when it is absent.
func TestParseHookInput_ShellTitleDescriptionFallback(t *testing.T) {
	now := time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)

	// No description: title falls back to the command.
	noDesc := []byte(`{"session_id":"sess-1","cwd":"c","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"ls -la"}}`)
	got, ok := ParseHookInput(noDesc, now)
	if !ok {
		t.Fatal("ParseHookInput(noDesc) ok=false")
	}
	if got.Task.Title != "ls -la" {
		t.Errorf("Title = %q, want %q (command fallback)", got.Task.Title, "ls -la")
	}

	// Description present: it wins over the command.
	withDesc := []byte(`{"session_id":"sess-1","cwd":"c","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"ls -la","description":"List directory contents"}}`)
	got, ok = ParseHookInput(withDesc, now)
	if !ok {
		t.Fatal("ParseHookInput(withDesc) ok=false")
	}
	if got.Task.Title != "List directory contents" {
		t.Errorf("Title = %q, want %q (description wins)", got.Task.Title, "List directory contents")
	}
}

// TestParseHookInput_SubagentStartDerivesOutputRef pins change B (parser half):
// a real SubagentStart carries no agent_transcript_path, so a regular agent's
// output_ref is derived from the session transcript_path + agent_id; a
// workflow-subagent (its wf_<id> directory is not derivable at Start) gets no
// derived ref; and an explicit agent_transcript_path, when present, still wins.
func TestParseHookInput_SubagentStartDerivesOutputRef(t *testing.T) {
	now := time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)

	regular := []byte(`{"session_id":"s","cwd":"c","transcript_path":"C:\\Users\\x\\.claude\\projects\\p\\sess.jsonl","hook_event_name":"SubagentStart","agent_id":"abcd1234","agent_type":"general-purpose"}`)
	got, ok := ParseHookInput(regular, now)
	if !ok {
		t.Fatal("ParseHookInput(regular) ok=false")
	}
	want := `C:\Users\x\.claude\projects\p\sess\subagents\agent-abcd1234.jsonl`
	if got.Task.OutputRef != want {
		t.Errorf("OutputRef = %q, want %q (derived at Start)", got.Task.OutputRef, want)
	}

	// A workflow-subagent's transcript sits under a wf_<unknown> directory that
	// cannot be derived at Start — no ref until Stop fills it.
	wfSub := []byte(`{"session_id":"s","cwd":"c","transcript_path":"C:\\Users\\x\\.claude\\projects\\p\\sess.jsonl","hook_event_name":"SubagentStart","agent_id":"abcd1234","agent_type":"workflow-subagent"}`)
	got, ok = ParseHookInput(wfSub, now)
	if !ok {
		t.Fatal("ParseHookInput(wfSub) ok=false")
	}
	if got.Task.OutputRef != "" {
		t.Errorf("workflow-subagent OutputRef = %q, want empty (not derivable at Start)", got.Task.OutputRef)
	}

	// An explicit agent_transcript_path (should the harness ever send one) wins
	// over derivation.
	explicit := []byte(`{"session_id":"s","cwd":"c","transcript_path":"C:\\Users\\x\\.claude\\projects\\p\\sess.jsonl","hook_event_name":"SubagentStart","agent_id":"abcd1234","agent_type":"general-purpose","agent_transcript_path":"C:\\explicit\\path.jsonl"}`)
	got, ok = ParseHookInput(explicit, now)
	if !ok {
		t.Fatal("ParseHookInput(explicit) ok=false")
	}
	if got.Task.OutputRef != `C:\explicit\path.jsonl` {
		t.Errorf("OutputRef = %q, want the explicit agent_transcript_path", got.Task.OutputRef)
	}
}

// TestSubagentStartRef pins subagentStartRef's separator-preserving,
// platform-independent derivation directly: transcript_path describes the
// monitored machine, not the runner, so a Windows-style path must derive with
// "\" and a POSIX-style path must derive with "/" regardless of GOOS (see the
// hook.go doc comment on subagentStartRef).
func TestSubagentStartRef(t *testing.T) {
	tests := []struct {
		name           string
		transcriptPath string
		agentID        string
		want           string
	}{
		{
			name:           "windows-style path",
			transcriptPath: `C:\Users\x\.claude\projects\p\sess.jsonl`,
			agentID:        "abcd1234",
			want:           `C:\Users\x\.claude\projects\p\sess\subagents\agent-abcd1234.jsonl`,
		},
		{
			name:           "posix-style path",
			transcriptPath: "/home/x/.claude/projects/p/sess.jsonl",
			agentID:        "abcd1234",
			want:           "/home/x/.claude/projects/p/sess/subagents/agent-abcd1234.jsonl",
		},
		{
			name:           "empty transcript_path",
			transcriptPath: "",
			agentID:        "abcd1234",
			want:           "",
		},
		{
			name:           "empty agent_id",
			transcriptPath: `C:\Users\x\sess.jsonl`,
			agentID:        "",
			want:           "",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := subagentStartRef(tc.transcriptPath, tc.agentID)
			if got != tc.want {
				t.Errorf("subagentStartRef(%q, %q) = %q, want %q", tc.transcriptPath, tc.agentID, got, tc.want)
			}
		})
	}
}
