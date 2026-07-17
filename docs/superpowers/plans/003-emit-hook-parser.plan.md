# Issue 003 — `ccmon emit` + Claude Hook Parser Implementation Plan

> **For agentic workers:** Execute task-by-task with checkbox tracking. Baseline: all existing tests green before starting.

**Goal:** Claude Code hook stdin'ini jenerik `event.Event`'e çeviren `claudecode.ParseHookInput` fonksiyonunu ve bu olayı append-only spool'a yazıp (varsa) çalışan `serve`'e dürtme atan, **her koşulda exit 0** olan `ccmon emit` hattını inşa etmek. Claude Code oturumlarını asla yavaşlatmadan/bozmadan olay üretmek.

**Architecture:** `ParseHookInput` yalnız `internal/source/claudecode` içinde yaşar; hook olay adına göre `switch` yapar, tanınmayan/ilgisiz yükü `(zero, false)` ile reddeder (hata değil), tam stdin'i kayıpsız biçimde `Event.Raw` alanına compact JSON olarak saklar ve `now` parametresiyle zaman damgası basar. `cmd/ccmon/emit.go` içindeki `runEmit` stdin'i okur, parse eder, `store.Append` ile spool'a düşürür, `serve.json` varsa 100 ms zaman aşımlı `POST /api/nudge` atar; tüm hatalar yutulur ve süreç daima 0 döner.

## Interfaces

### Consumes (issue 002'den — master'dan birebir)

```go
// internal/event
type Event struct {
	V         int             `json:"v"`
	TS        time.Time       `json:"ts"`
	Harness   string          `json:"harness"`
	SessionID string          `json:"session_id"`
	Project   string          `json:"project,omitempty"`
	Kind      Kind            `json:"kind"`
	Task      *TaskRef        `json:"task,omitempty"`
	Raw       json.RawMessage `json:"raw,omitempty"`
}
type TaskRef struct {
	ID        string     `json:"id"`
	Type      TaskType   `json:"type"`
	Title     string     `json:"title,omitempty"`
	Status    TaskStatus `json:"status,omitempty"`
	OutputRef string     `json:"output_ref,omitempty"`
}
const (
	KindSessionStarted  Kind = "session_started"
	KindSessionEnded    Kind = "session_ended"
	KindPromptSubmitted Kind = "prompt_submitted"
	KindTurnEnded       Kind = "turn_ended"
	KindTaskStarted     Kind = "task_started"
	KindTaskEnded       Kind = "task_ended"
	KindNotification    Kind = "notification"
)
const (
	TaskShell    TaskType = "shell"
	TaskSubagent TaskType = "subagent"
	TaskWorkflow TaskType = "workflow"
)
const (
	StatusCompleted TaskStatus = "completed"
	StatusFailed    TaskStatus = "failed"
	StatusStopped   TaskStatus = "stopped"
)
func Marshal(e Event) ([]byte, error)
func Unmarshal(line []byte) (Event, error)

// internal/store
type Store struct{ Dir string }
func New(dir string) *Store
func (s *Store) Append(e event.Event) error

// internal/paths
func EventsDir() (string, error) // DataDir()/events
func ServeFile() (string, error) // DataDir()/serve.json
```

### Produces (sonraki issue'lar dayanır — master'dan birebir)

```go
// internal/source/claudecode
const Harness = "claude-code"
func ParseHookInput(stdin []byte, now time.Time) (e event.Event, ok bool)
func toolTaskID(sessionID, agentID, promptID, toolName string, toolInput json.RawMessage) string // paket-içi (unexported)

// cmd/ccmon
// emit alt komutu: stdin→ParseHookInput→store.Append→nudge→exit 0 (HER KOŞULDA)
```

**Master vs. issue imza notu:** Issue 003 metni gayriresmî olarak `ParseHookInput(stdin []byte, env Env)` yazar; **master `ParseHookInput(stdin []byte, now time.Time)` imzasını kilitler ve bağlayıcı olan budur.** Bu plan master'a uyar: hiçbir `Env` tipi yoktur, zaman `now time.Time` parametresiyle enjekte edilir (global kısıt: zaman çekirdeğe `time.Now()` ile sızmaz; tek `time.Now()` çağrısı `main.go`'nun emit dalındadır).

**Tasarım kararı — `Event.Raw` = tüm stdin (compact):** Master eşleme tablosu her olay için okunacak `raw.*` alanlarını (raw.source, raw.model, raw.prompt, raw.type, raw.message) sıralar; spec §4.1 `raw` için **kayıpsızlık** ilkesini koyar. Bu iki kısıtı da karşılayan en yalın çözüm: tam stdin'i compact edip (satır sonu içermez → `event.Marshal`'ın tek-satır garantisi korunur) `Raw`'a koymak. Böylece sıralanan her `raw.*` alanı otomatik mevcuttur ve engine (004) başlığı `raw.prompt`ten türetebilir.

**Bağımlılık sınırı notu:** `emit`'in dürtme yolu `serve.json`'ı (`{port, pid}`) **yerel anonim struct** ile okur; `internal/api.ServeInfo` tipini **import etmez**, çünkü `internal/api` issue 006'dır ve 003'ten sonra gelir. Bu, yürütme DAG'ına (003 → 005; 004 → 006) uyar.

---

### Task 1: `claudecode.ParseHookInput` — hook eşleme + golden testler (S2)

**Files:**
- Create: `internal/source/claudecode/hook.go`
- Create (test): `internal/source/claudecode/hook_test.go`
- Create (testdata): `internal/source/claudecode/testdata/hooks/*.json` (14 fixture)

Adımlar:

- [ ] **1.1 — Golden fixture'ları oluştur.** `internal/source/claudecode/testdata/hooks/` altında aşağıdaki 14 dosyayı **birebir** bu içerikle yaz. (Bunlar api-verification-notes.md §1'de doğrulanmış 2.1.201 alan adlarından türetilmiş şema-sadık yüklerdir; yürütme sırasında geçici bir hook + `claude -p` koşusuyla canlı yakalanan yüklerle alan adları teyit edilip gerekiyorsa değerler güncellenebilir, alan adları korunur.)

`session_start.json`
```json
{"session_id":"sess-abc123","transcript_path":"D:\\AI\\Projects\\demo\\.transcript.jsonl","cwd":"D:\\AI\\Projects\\demo","hook_event_name":"SessionStart","source":"startup","model":"claude-opus-4-8"}
```
`session_end.json`
```json
{"session_id":"sess-abc123","cwd":"D:\\AI\\Projects\\demo","hook_event_name":"SessionEnd"}
```
`user_prompt_submit.json`
```json
{"session_id":"sess-abc123","cwd":"D:\\AI\\Projects\\demo","hook_event_name":"UserPromptSubmit","prompt_id":"prompt-1","prompt":"Add validation to the parser"}
```
`stop.json`
```json
{"session_id":"sess-abc123","cwd":"D:\\AI\\Projects\\demo","hook_event_name":"Stop","last_assistant_message":"Done."}
```
`stop_subagent.json`
```json
{"session_id":"sess-abc123","cwd":"D:\\AI\\Projects\\demo","hook_event_name":"Stop","agent_id":"agent-77","last_assistant_message":"sub done"}
```
`subagent_start.json`
```json
{"session_id":"sess-abc123","cwd":"D:\\AI\\Projects\\demo","hook_event_name":"SubagentStart","agent_id":"agent-77","agent_type":"deep-research","agent_transcript_path":"D:\\AI\\Projects\\demo\\.agent-77.jsonl"}
```
`subagent_stop.json`
```json
{"session_id":"sess-abc123","cwd":"D:\\AI\\Projects\\demo","hook_event_name":"SubagentStop","agent_id":"agent-77","agent_type":"deep-research","agent_transcript_path":"D:\\AI\\Projects\\demo\\.agent-77.jsonl","last_assistant_message":"research complete"}
```
`task_created.json`
```json
{"session_id":"sess-abc123","cwd":"D:\\AI\\Projects\\demo","hook_event_name":"TaskCreated","task_id":"wf-5","task_title":"Nightly build"}
```
`task_completed.json`
```json
{"session_id":"sess-abc123","cwd":"D:\\AI\\Projects\\demo","hook_event_name":"TaskCompleted","task_id":"wf-5","task_title":"Nightly build"}
```
`pre_tool_use_bash.json`
```json
{"session_id":"sess-abc123","cwd":"D:\\AI\\Projects\\demo","hook_event_name":"PreToolUse","prompt_id":"prompt-1","tool_name":"Bash","tool_input":{"command":"go test ./...","run_in_background":true}}
```
`post_tool_use_bash.json`
```json
{"session_id":"sess-abc123","cwd":"D:\\AI\\Projects\\demo","hook_event_name":"PostToolUse","prompt_id":"prompt-1","tool_name":"Bash","tool_input":{"command":"go test ./...","run_in_background":true},"tool_response":{"stdout":"ok","exit_code":0}}
```
`post_tool_use_failure_bash.json`
```json
{"session_id":"sess-abc123","cwd":"D:\\AI\\Projects\\demo","hook_event_name":"PostToolUseFailure","prompt_id":"prompt-1","tool_name":"Bash","tool_input":{"command":"go test ./...","run_in_background":true},"tool_error":"exit status 1"}
```
`pre_tool_use_read.json`
```json
{"session_id":"sess-abc123","cwd":"D:\\AI\\Projects\\demo","hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{"file_path":"D:\\AI\\Projects\\demo\\main.go"}}
```
`notification.json`
```json
{"session_id":"sess-abc123","cwd":"D:\\AI\\Projects\\demo","hook_event_name":"Notification","type":"agent_needs_input","message":"Waiting for your approval"}
```

- [ ] **1.2 — Başarısız testi yaz.** `internal/source/claudecode/hook_test.go` dosyasını aşağıdaki tam içerikle oluştur. Üç seam testi: deterministik golden tablo, ret senaryoları, shell görev kimliği eşleştirme.

```go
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
					ID: "agent-77", Type: event.TaskSubagent,
					Title:     "deep-research",
					OutputRef: `D:\AI\Projects\demo\.agent-77.jsonl`,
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
					ID: "agent-77", Type: event.TaskSubagent,
					Title: "deep-research", Status: event.StatusCompleted,
					OutputRef: `D:\AI\Projects\demo\.agent-77.jsonl`,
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
					ID: "wf-5", Type: event.TaskWorkflow, Title: "Nightly build",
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
					ID: "wf-5", Type: event.TaskWorkflow, Title: "Nightly build",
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
		if e.Task.Title != "go test ./..." {
			t.Errorf("Task.Title = %q, want %q", e.Task.Title, "go test ./...")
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
```

- [ ] **1.3 — Testi çalıştır, RED gör.** `hook.go` henüz yok; paket derlenmez.
```powershell
go test ./internal/source/claudecode/
```
Beklenen çıktı (derleme hatası = geçerli RED):
```
# github.com/BahtiyarB/ccmon/internal/source/claudecode [github.com/BahtiyarB/ccmon/internal/source/claudecode.test]
internal\source\claudecode\hook_test.go:XX:YY: undefined: ParseHookInput
internal\source\claudecode\hook_test.go:XX:YY: undefined: Harness
FAIL    github.com/BahtiyarB/ccmon/internal/source/claudecode [build failed]
```

- [ ] **1.4 — Minimal implementasyonu yaz.** `internal/source/claudecode/hook.go` dosyasını aşağıdaki tam içerikle oluştur.

```go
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
			Title: in.TaskTitle,
		}
	case "TaskCompleted":
		base.Kind = event.KindTaskEnded
		base.Task = &event.TaskRef{
			ID:     in.TaskID,
			Type:   event.TaskWorkflow,
			Title:  in.TaskTitle,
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
```

- [ ] **1.5 — Testi çalıştır, GREEN gör.**
```powershell
go test ./internal/source/claudecode/
```
Beklenen çıktı:
```
ok      github.com/BahtiyarB/ccmon/internal/source/claudecode    0.XXs
```

- [ ] **1.6 — vet.**
```powershell
go vet ./internal/source/claudecode/
```
Beklenen: çıktı yok, exit 0.

- [ ] **1.7 — Commit.**
```
git add internal/source/claudecode/
git commit -m "feat: add Claude Code hook parser with golden fixtures

Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
```

---

### Task 2: `ccmon emit` uçtan uca + dürtme (S5)

**Files:**
- Create: `cmd/ccmon/emit.go`
- Create (test): `cmd/ccmon/emit_e2e_test.go`
- Modify: `cmd/ccmon/main.go`

Adımlar:

- [ ] **2.1 — Başarısız E2E testini yaz.** `cmd/ccmon/emit_e2e_test.go` dosyasını aşağıdaki tam içerikle oluştur. `TestMain` binary'yi bir kez derler; testler `os/exec` ile derlenmiş binary'yi çalıştırır (S5 seam'i).

```go
package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
)

// A valid UserPromptSubmit payload -> prompt_submitted (no Task; simple to
// assert on the spool line).
const validPayload = `{"session_id":"sess-e2e","cwd":"D:\\demo","hook_event_name":"UserPromptSubmit","prompt_id":"p1","prompt":"hello from e2e"}`

var ccmonBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "ccmon-emit-e2e")
	if err != nil {
		panic(err)
	}
	ccmonBin = filepath.Join(dir, "ccmon.exe")
	build := exec.Command("go", "build", "-o", ccmonBin, ".")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		os.RemoveAll(dir)
		panic("build failed: " + err.Error())
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type emitResult struct {
	exit   int
	stderr string
}

func runEmitBin(t *testing.T, ccmonDir, stdin string) emitResult {
	t.Helper()
	cmd := exec.Command(ccmonBin, "emit")
	cmd.Stdin = strings.NewReader(stdin)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	cmd.Env = append(os.Environ(), "CCMON_DIR="+ccmonDir)
	err := cmd.Run()
	exit := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run emit: %v", err)
		}
		exit = ee.ExitCode()
	}
	return emitResult{exit: exit, stderr: stderr.String()}
}

func readSingleSpoolLine(t *testing.T, ccmonDir string) []byte {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(ccmonDir, "events", "*.jsonl"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("expected 1 spool file, found %d: %v", len(matches), matches)
	}
	data, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatalf("read spool: %v", err)
	}
	trimmed := strings.TrimRight(string(data), "\n")
	if strings.Contains(trimmed, "\n") {
		t.Fatalf("expected single line, got:\n%s", trimmed)
	}
	return []byte(trimmed)
}

func serverPort(t *testing.T, srv *httptest.Server) int {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("atoi port: %v", err)
	}
	return p
}

func writeServeJSON(t *testing.T, ccmonDir string, port int) {
	t.Helper()
	if err := os.MkdirAll(ccmonDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	data, err := json.Marshal(map[string]int{"port": port, "pid": os.Getpid()})
	if err != nil {
		t.Fatalf("marshal serve.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ccmonDir, "serve.json"), data, 0o644); err != nil {
		t.Fatalf("write serve.json: %v", err)
	}
}

func deadPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return port
}

func TestEmit_WritesSpoolLine(t *testing.T) {
	dir := t.TempDir()
	out := runEmitBin(t, dir, validPayload)
	if out.exit != 0 {
		t.Fatalf("exit = %d, want 0; stderr=%q", out.exit, out.stderr)
	}
	line := readSingleSpoolLine(t, dir)
	e, err := event.Unmarshal(line)
	if err != nil {
		t.Fatalf("unmarshal spool line: %v", err)
	}
	if e.Kind != event.KindPromptSubmitted {
		t.Errorf("Kind = %q, want %q", e.Kind, event.KindPromptSubmitted)
	}
	if e.SessionID != "sess-e2e" {
		t.Errorf("SessionID = %q, want %q", e.SessionID, "sess-e2e")
	}
	if e.Harness != "claude-code" {
		t.Errorf("Harness = %q, want claude-code", e.Harness)
	}
}

func TestEmit_Nudge(t *testing.T) {
	t.Run("serve.json present -> nudge received", func(t *testing.T) {
		dir := t.TempDir()
		var hit atomic.Bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost && r.URL.Path == "/api/nudge" {
				hit.Store(true)
			}
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srv.Close()
		writeServeJSON(t, dir, serverPort(t, srv))

		out := runEmitBin(t, dir, validPayload)
		if out.exit != 0 {
			t.Fatalf("exit = %d, want 0", out.exit)
		}
		if !hit.Load() {
			t.Errorf("nudge not received by fake server")
		}
	})

	t.Run("no serve.json -> no request", func(t *testing.T) {
		dir := t.TempDir()
		var hit atomic.Bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hit.Store(true)
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srv.Close()

		out := runEmitBin(t, dir, validPayload)
		if out.exit != 0 {
			t.Fatalf("exit = %d, want 0", out.exit)
		}
		if hit.Load() {
			t.Errorf("nudge sent despite missing serve.json")
		}
	})
}

func TestEmit_AlwaysExitZero(t *testing.T) {
	t.Run("empty stdin", func(t *testing.T) {
		out := runEmitBin(t, t.TempDir(), "")
		if out.exit != 0 {
			t.Fatalf("exit = %d, want 0", out.exit)
		}
	})
	t.Run("malformed stdin", func(t *testing.T) {
		out := runEmitBin(t, t.TempDir(), "{not json")
		if out.exit != 0 {
			t.Fatalf("exit = %d, want 0", out.exit)
		}
	})
	t.Run("unwritable spool dir", func(t *testing.T) {
		tmp := t.TempDir()
		notDir := filepath.Join(tmp, "blocker")
		if err := os.WriteFile(notDir, []byte("x"), 0o644); err != nil {
			t.Fatalf("write blocker: %v", err)
		}
		// CCMON_DIR points at a regular file; MkdirAll must fail.
		out := runEmitBin(t, notDir, validPayload)
		if out.exit != 0 {
			t.Fatalf("exit = %d, want 0; stderr=%q", out.exit, out.stderr)
		}
		if strings.Count(strings.TrimSpace(out.stderr), "\n") > 0 {
			t.Errorf("stderr should be a single line, got:\n%s", out.stderr)
		}
		if !strings.HasPrefix(out.stderr, "ccmon:") {
			t.Errorf("stderr should have ccmon: prefix, got %q", out.stderr)
		}
	})
	t.Run("unreachable nudge", func(t *testing.T) {
		dir := t.TempDir()
		writeServeJSON(t, dir, deadPort(t))
		out := runEmitBin(t, dir, validPayload)
		if out.exit != 0 {
			t.Fatalf("exit = %d, want 0", out.exit)
		}
		// Spool line is still written despite the failed nudge.
		_ = readSingleSpoolLine(t, dir)
	})
}

func TestEmit_Budget(t *testing.T) {
	// No serve.json => no nudge attempt; measures the pure emit path.
	_ = runEmitBin(t, t.TempDir(), validPayload) // warm-up
	dir := t.TempDir()
	start := time.Now()
	out := runEmitBin(t, dir, validPayload)
	elapsed := time.Since(start)
	if out.exit != 0 {
		t.Fatalf("exit = %d, want 0", out.exit)
	}
	if elapsed >= 200*time.Millisecond {
		t.Errorf("emit took %s, want < 200ms (NFR1)", elapsed)
	}
}
```

- [ ] **2.2 — Testi çalıştır, RED gör.** `emit.go` yok ve `main.go`'nun emit dalı henüz issue-001 yer tutucusu; spool satırı üretilmez.
```powershell
go test ./cmd/ccmon/
```
Beklenen RED (temsili): emit yolu implemente edilmediği için `TestEmit_WritesSpoolLine` başarısız (issue-001 yer tutucusu hiç olay yazmadığından 0 spool dosyası), ya da `runEmit` tanımsızsa binary derlenmez ve `TestMain` panik verir.
```
--- FAIL: TestEmit_WritesSpoolLine (0.XXs)
    emit_e2e_test.go:XX: expected 1 spool file, found 0: []
FAIL
FAIL    github.com/BahtiyarB/ccmon/cmd/ccmon    0.XXs
```

- [ ] **2.3 — `emit.go`'yu yaz.** `cmd/ccmon/emit.go` dosyasını aşağıdaki tam içerikle oluştur.

```go
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/BahtiyarB/ccmon/internal/paths"
	"github.com/BahtiyarB/ccmon/internal/source/claudecode"
	"github.com/BahtiyarB/ccmon/internal/store"
)

// runEmit reads a Claude Code hook payload from stdin, appends the parsed
// generic event to the spool, and best-effort nudges a running serve. It never
// fails the calling hook: every path returns exit code 0.
func runEmit(stdin io.Reader, now time.Time) int {
	data, err := io.ReadAll(stdin)
	if err != nil {
		logEmit(fmt.Sprintf("read stdin: %v", err))
		return 0
	}
	e, ok := claudecode.ParseHookInput(data, now)
	if !ok {
		return 0 // unrecognized/irrelevant payload: silently skip
	}
	dir, err := paths.EventsDir()
	if err != nil {
		logEmit(fmt.Sprintf("events dir: %v", err))
		return 0
	}
	if err := store.New(dir).Append(e); err != nil {
		logEmit(fmt.Sprintf("append: %v", err))
		return 0
	}
	nudge()
	return 0
}

// nudge posts to a running serve instance if serve.json exists. All errors are
// swallowed; the request has a 100ms timeout so emit stays within budget.
func nudge() {
	f, err := paths.ServeFile()
	if err != nil {
		return
	}
	data, err := os.ReadFile(f)
	if err != nil {
		return // no serve.json => no nudge
	}
	var info struct {
		Port int `json:"port"`
		PID  int `json:"pid"`
	}
	if err := json.Unmarshal(data, &info); err != nil || info.Port == 0 {
		return
	}
	client := &http.Client{Timeout: 100 * time.Millisecond}
	target := fmt.Sprintf("http://127.0.0.1:%d/api/nudge", info.Port)
	req, err := http.NewRequest(http.MethodPost, target, nil)
	if err != nil {
		return
	}
	resp, err := client.Do(req)
	if err != nil {
		return // unreachable nudge => swallow
	}
	_ = resp.Body.Close()
}

// logEmit writes a single ccmon-prefixed line to stderr.
func logEmit(msg string) {
	fmt.Fprintln(os.Stderr, "ccmon: "+msg)
}
```

- [ ] **2.4 — `main.go`'yu bağla.** `cmd/ccmon/main.go`'daki emit alt komut dalının **tam olarak** `runEmit`'i çağırdığından emin ol; issue-001 iskeletinde emit için bir yer tutucu gövde ya da ikinci bir `runEmit` tanımı varsa **kaldır** (aksi halde çift bildirim derleme hatası verir). `os.Args[1]` switch'inde:
```go
case "emit":
	os.Exit(runEmit(os.Stdin, time.Now()))
```
`main.go`'nun `os` ve `time` paketlerini import ettiğinden emin ol (emit dalı `os.Stdin`, `os.Exit`, `time.Now` kullanır). `runEmit` yalnızca `emit.go` içinde tanımlıdır.

- [ ] **2.5 — Testi çalıştır, GREEN gör.**
```powershell
go test ./cmd/ccmon/
```
Beklenen çıktı:
```
ok      github.com/BahtiyarB/ccmon/cmd/ccmon    0.XXs
```

- [ ] **2.6 — Tüm süiti ve vet'i çalıştır.**
```powershell
go test ./...
go vet ./...
```
Beklenen: tüm paketler `ok`, vet çıktısı yok, exit 0.

- [ ] **2.7 — Commit.**
```
git add cmd/ccmon/emit.go cmd/ccmon/emit_e2e_test.go cmd/ccmon/main.go
git commit -m "feat: wire ccmon emit end-to-end with serve nudge

Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
```

---

## Kabul Kriterleri Eşlemesi

| # | Kabul kriteri (issue 003) | Karşılayan görev |
|---|---|---|
| 1 | S2: her fixture beklenen jenerik olaya eşlenir (golden test); `run_in_background` işareti ve `task.status` (completed/failed) doğru | Task 1 (`TestParseHookInput_Golden`, `TestParseHookInput_ShellTasks`) |
| 2 | S5: derlenmiş binary'ye stdin fixture verilince spool'da doğru satır oluşur (`os/exec`) | Task 2 (`TestEmit_WritesSpoolLine`) |
| 3 | Bozuk/boş stdin, yazılamayan spool dizini, ulaşılamayan nudge → hepsinde exit 0, stderr'e en fazla tek satır sessiz log | Task 2 (`TestEmit_AlwaysExitZero`) |
| 4 | serve.json varken sahte HTTP sunucusuna nudge düşer; yokken istek atılmaz | Task 2 (`TestEmit_Nudge`) |
| 5 | emit koşu süresi fixture'larda < 200 ms (Windows) | Task 2 (`TestEmit_Budget`) |
