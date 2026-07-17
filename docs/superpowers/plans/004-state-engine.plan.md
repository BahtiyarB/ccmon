# Issue 004 — State Engine (Reducer) Implementation Plan

> **For agentic workers:** Execute task-by-task with checkbox tracking. Baseline: all existing tests green before starting.

**Goal:** Olay dizisinden (`[]event.Event`) oturum ve görev durumunu türeten saf, deterministik çekirdeği (`engine.Reduce`) ve onun artımlı sarmalayıcısını (`engine.Engine`) TDD ile inşa etmek.

**Architecture:** `Reduce` ve `Engine`, aynı gizli biriktirici (`builder`) üzerinden çalışır: `builder.apply(e)` olayları oturum/görev haritasına işler (saf mutasyon, zaman yok), `builder.snapshot(now)` ise anlık projeksiyonu üretir — canlılık kuralları (`idle`/`stale`) ve açık görevlerin `stopped` işaretlenmesi burada `now`'a göre hesaplanır. Bu paylaşım sayesinde `Engine.State(now)` çıktısı `Reduce(events, now)` ile birebir aynıdır; `map` üzerinde gezinme rastgele olduğundan çıktı, tam sıralı karşılaştırıcılarla (durum grubu → son aktivite → ID) deterministik kılınır.

**Interfaces**

Consumes — `internal/event` (issue 002, master'dan aynen):

```go
package event

type Kind string
const (
	KindSessionStarted  Kind = "session_started"
	KindSessionEnded    Kind = "session_ended"
	KindPromptSubmitted Kind = "prompt_submitted"
	KindTurnEnded       Kind = "turn_ended"
	KindTaskStarted     Kind = "task_started"
	KindTaskProgress    Kind = "task_progress"
	KindTaskEnded       Kind = "task_ended"
	KindNotification    Kind = "notification"
)

type TaskType string
const ( TaskShell TaskType = "shell"; TaskSubagent TaskType = "subagent"; TaskWorkflow TaskType = "workflow" )

type TaskStatus string
const ( StatusCompleted TaskStatus = "completed"; StatusFailed TaskStatus = "failed"; StatusStopped TaskStatus = "stopped" )

type TaskRef struct {
	ID        string     `json:"id"`
	Type      TaskType   `json:"type"`
	Title     string     `json:"title,omitempty"`
	Status    TaskStatus `json:"status,omitempty"`
	OutputRef string     `json:"output_ref,omitempty"`
}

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
```

Produces — `internal/engine` (bu issue; 006/008 tüketir; master'dan aynen):

```go
package engine

type SessionStatus string
const (
	SessionWorking      SessionStatus = "working"
	SessionWaitingInput SessionStatus = "waiting_input"
	SessionIdle         SessionStatus = "idle"
	SessionStale        SessionStatus = "stale"
	SessionEnded        SessionStatus = "ended"
)

type TaskState string
const ( TaskRunning TaskState = "running"; TaskCompleted TaskState = "completed"; TaskFailed TaskState = "failed"; TaskStopped TaskState = "stopped" )

const ( IdleAfter = 5 * time.Minute; StaleAfter = 10 * time.Minute )

type Task struct {
	ID        string          `json:"id"`
	SessionID string          `json:"session_id"`
	Type      event.TaskType  `json:"type"`
	Title     string          `json:"title"`
	Status    TaskState       `json:"status"`
	StartedAt time.Time       `json:"started_at"`
	EndedAt   time.Time       `json:"ended_at,omitzero"`
	OutputRef string          `json:"output_ref,omitempty"`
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

func Reduce(events []event.Event, now time.Time) State

type Engine struct{ /* iç alanlar bu planda */ }
func New() *Engine
func (g *Engine) Apply(e event.Event)
func (g *Engine) State(now time.Time) State
```

## Mimari Kararlar (bağlayıcı yorumlar)

Master satır 166'daki kilitli kural listesi S1 senaryolarının tek kaynağıdır. Aşağıdaki yorumlar o listeye ve issue 004 kapsamına göre sabittir:

- **Yeni görülen oturum → `working`** taban durumu alır (canlı/aktif); `session_started` mevcut oturuma tekrar gelirse taban durum sıfırlanmaz, yalnız `last_activity` güncellenir.
- **Taban durumu yalnız şu olaylarla değişir:** `prompt_submitted`→`working`, `turn_ended`→`waiting_input`, `session_ended`→`ended`. `turn_ended` olayı parser tarafından yalnız ana oturum için üretilir (api-verification-notes §1.2), bu yüzden reducer her `turn_ended`'i doğrudan `waiting_input`'e eşler.
- **Görev olayları taban durumu değiştirmez;** yalnız `last_activity`'yi ilerletir (canlılık için aktivite sayılır).
- **`notification` ve `task_progress`** v1'de durum-nötrdür: bilinen olaylardır, `last_activity`'yi günceller ama durum/görev değiştirmez (master kural listesi bunlar için durum geçişi tanımlamaz).
- **Eşikler kesin `>`:** `waiting_input` süresi `> IdleAfter` ise `idle`; `working` süresi `> StaleAfter` ise `stale` (4:59 dahil değil, 5:01 dahil; 9:59 dahil değil, 10:01 dahil).
- **Zorla durdurma:** oturum `stale` veya `ended` olduğunda hâlâ `running` olan görevler `stopped` işaretlenir; `EndedAt` = oturumun `last_activity`'si (en iyi deterministik tahmin).
- **Sıralama determinizmi:** oturumlar (durum grubu rank → `LastActivity` azalan → `ID` artan); görevler (önce `running`, `StartedAt` artan; sonra bitenler, `EndedAt` azalan; her ikisinde `ID` artan tie-break). Tam sıralı olduğundan `map` gezinme sırasından bağımsız aynı çıktı.
- `EndedAt` alanındaki `json:"...,omitzero"` etiketi Go 1.24+ gerektirir; go.mod (issue 001) bu sürümü hedefler. Struct master'dan aynen kopyalanmıştır.

## Başlangıç Doğrulaması

- [ ] `go test ./...` yeşil (issue 001 iskelet + 002 `internal/event`/`internal/store` tamam). Aksi hâlde önce onlar kapatılır.
- [ ] `internal/engine` dizini henüz yok; bu planla oluşturulacak.

---

### Task 1: Paket iskeleti + tipler + boş State

**Files**
- Create: `internal/engine/engine.go`
- Create: `internal/engine/reduce.go`
- Test: `internal/engine/reduce_test.go`

- [ ] **RED — testi yaz.** `internal/engine/reduce_test.go` oluştur (paylaşılan yardımcılar burada tanımlanır, sonraki görevler tekrar kullanır):

```go
package engine

import (
	"encoding/json"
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
```

- [ ] **RED — çalıştır.** PowerShell:
  ```
  go test ./internal/engine/ -run TestReduce_Empty -v
  ```
  Beklenen: derleme hatası (henüz `Reduce`/tipler yok):
  ```
  # github.com/BahtiyarB/ccmon/internal/engine [github.com/BahtiyarB/ccmon/internal/engine.test]
  internal\engine\reduce_test.go:XX: undefined: Reduce
  FAIL	github.com/BahtiyarB/ccmon/internal/engine [build failed]
  ```

- [ ] **GREEN — `internal/engine/engine.go` oluştur** (tüm public tipler + tam biriktirici struct'ları; `apply`/`snapshot` bu görevde henüz olay işlemez):

```go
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
```

- [ ] **GREEN — `internal/engine/reduce.go` oluştur:**

```go
package engine

import (
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
)

// Reduce derives State from an event slice at instant now. It is pure and
// deterministic: identical (events, now) always yield an identical State.
func Reduce(events []event.Event, now time.Time) State {
	b := newBuilder()
	for _, e := range events {
		b.apply(e)
	}
	return b.snapshot(now)
}
```

- [ ] **GREEN — çalıştır.** `go test ./internal/engine/ -run TestReduce_Empty -v` → beklenen:
  ```
  --- PASS: TestReduce_Empty (0.00s)
  PASS
  ok  	github.com/BahtiyarB/ccmon/internal/engine	0.00s
  ```

- [ ] **Commit.**
  ```
  git add internal/engine/engine.go internal/engine/reduce.go internal/engine/reduce_test.go
  git commit -m "feat(engine): add state types and empty Reduce skeleton

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 2: Oturum yaşam döngüsü — taban durumu + başlık

**Files**
- Modify: `internal/engine/engine.go`
- Test: `internal/engine/reduce_test.go` (yeni test + `strings` importu)

- [ ] **RED — testi yaz.** `reduce_test.go` import bloğuna `"strings"` ekle ve şu testi dosyanın sonuna ekle:

```go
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
```

- [ ] **RED — çalıştır.** `go test ./internal/engine/ -run TestReduce_SessionLifecycle -v` → beklenen (snapshot hâlâ boş dönüyor):
  ```
  --- FAIL: TestReduce_SessionLifecycle/started_is_working (0.00s)
      reduce_test.go:NN: expected 1 session, got 0
  ...
  FAIL	github.com/BahtiyarB/ccmon/internal/engine	0.00s
  ```

- [ ] **GREEN — `engine.go` importlarına `"encoding/json"` ve `"sort"` ekle** (`time`, `event` zaten var).

- [ ] **GREEN — `apply` metodunu değiştir** (boş gövde yerine) ve `getOrCreate`'i ekle:

```go
func (b *builder) apply(e event.Event) {
	if e.SessionID == "" {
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
```

- [ ] **GREEN — `snapshot` metodunu değiştir** (boş liste yerine gerçek projeksiyon; eşik yok, `Status = s.base`):

```go
func (b *builder) snapshot(now time.Time) State {
	sessions := make([]Session, 0, len(b.sessions))
	for _, s := range b.sessions {
		sessions = append(sessions, Session{
			ID:           s.id,
			Harness:      s.harness,
			Project:      s.project,
			Title:        s.title,
			Status:       s.base,
			LastActivity: s.lastActivity,
			Tasks:        make([]Task, 0),
		})
	}
	sort.SliceStable(sessions, func(i, j int) bool {
		a, c := sessions[i], sessions[j]
		if !a.LastActivity.Equal(c.LastActivity) {
			return a.LastActivity.After(c.LastActivity)
		}
		return a.ID < c.ID
	})
	return State{Sessions: sessions, GeneratedAt: now}
}
```

- [ ] **GREEN — `engine.go` sonuna yardımcıları ekle:**

```go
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
```

- [ ] **GREEN — çalıştır.** `go test ./internal/engine/ -run TestReduce -v` → hem `TestReduce_Empty` hem `TestReduce_SessionLifecycle` (5 alt-senaryo) PASS:
  ```
  --- PASS: TestReduce_Empty (0.00s)
  --- PASS: TestReduce_SessionLifecycle (0.00s)
  PASS
  ok  	github.com/BahtiyarB/ccmon/internal/engine	0.01s
  ```

- [ ] **Commit.**
  ```
  git add internal/engine/engine.go internal/engine/reduce_test.go
  git commit -m "feat(engine): derive session base status and title from lifecycle events

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 3: `idle` eşiği (waiting_input > 5 dk)

**Files**
- Modify: `internal/engine/engine.go`
- Test: `internal/engine/reduce_test.go`

- [ ] **RED — testi yaz.** `reduce_test.go` sonuna ekle:

```go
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
```

- [ ] **RED — çalıştır.** `go test ./internal/engine/ -run TestReduce_IdleThreshold -v` → beklenen (5:01 hâlâ `waiting_input` dönüyor):
  ```
  --- FAIL: TestReduce_IdleThreshold (0.00s)
      reduce_test.go:NN: at 5:01 Status = "waiting_input", want "idle"
  FAIL	github.com/BahtiyarB/ccmon/internal/engine	0.00s
  ```

- [ ] **GREEN — `snapshot`'ta durum atamasını değiştir.** `Status: s.base` satırını `Status: s.effectiveStatus(now)` yap ve `engine.go`'ya bu metodu ekle (bu görevde yalnız `idle` dalı):

```go
func (s *sessAcc) effectiveStatus(now time.Time) SessionStatus {
	if s.base == SessionWaitingInput && now.Sub(s.lastActivity) > IdleAfter {
		return SessionIdle
	}
	return s.base
}
```

- [ ] **GREEN — çalıştır.** `go test ./internal/engine/ -run TestReduce_IdleThreshold -v` → PASS. Ayrıca `go test ./internal/engine/` ile tüm önceki testler yeşil kalmalı.

- [ ] **Commit.**
  ```
  git add internal/engine/engine.go internal/engine/reduce_test.go
  git commit -m "feat(engine): mark idle sessions past the waiting_input threshold

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 4: `stale` eşiği (working + 10 dk olaysız)

**Files**
- Modify: `internal/engine/engine.go`
- Test: `internal/engine/reduce_test.go`

- [ ] **RED — testi yaz.** `reduce_test.go` sonuna ekle:

```go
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
```

- [ ] **RED — çalıştır.** `go test ./internal/engine/ -run TestReduce_StaleThreshold -v` → beklenen (10:01 hâlâ `working` dönüyor):
  ```
  --- FAIL: TestReduce_StaleThreshold (0.00s)
      reduce_test.go:NN: at 10:01 Status = "working", want "stale"
  FAIL	github.com/BahtiyarB/ccmon/internal/engine	0.00s
  ```

- [ ] **GREEN — `effectiveStatus`'u tam duruma genişlet** (idle + stale):

```go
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
```

- [ ] **GREEN — çalıştır.** `go test ./internal/engine/ -run "TestReduce_StaleThreshold|TestReduce_IdleThreshold" -v` → ikisi de PASS.

- [ ] **Commit.**
  ```
  git add internal/engine/engine.go internal/engine/reduce_test.go
  git commit -m "feat(engine): mark stale sessions past the working threshold

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 5: Görev yaşam döngüsü + görev sıralaması

**Files**
- Modify: `internal/engine/engine.go`
- Test: `internal/engine/reduce_test.go`

- [ ] **RED — testi yaz.** `reduce_test.go` sonuna ekle:

```go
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
```

- [ ] **RED — çalıştır.** `go test ./internal/engine/ -run TestReduce_Tasks -v` → beklenen (snapshot görevleri hâlâ boş kuruyor):
  ```
  --- FAIL: TestReduce_Tasks (0.00s)
      reduce_test.go:NN: expected 4 tasks, got 0
  FAIL	github.com/BahtiyarB/ccmon/internal/engine	0.00s
  ```

- [ ] **GREEN — `apply` içindeki `switch`'e görev dallarını ekle** (bu görevde `task_started` yalnız yoksa oluşturur — mevcut görevi yeniden başlatmaz; o kural Görev 7'de gelir):

```go
	case event.KindTaskStarted:
		if e.Task != nil {
			if _, ok := s.tasks[e.Task.ID]; !ok {
				s.tasks[e.Task.ID] = &taskAcc{
					id:        e.Task.ID,
					sessionID: s.id,
					typ:       e.Task.Type,
					title:     e.Task.Title,
					status:    TaskRunning,
					startedAt: e.TS,
					outputRef: e.Task.OutputRef,
				}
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
		}
```

- [ ] **GREEN — `snapshot`'ı `s.session(now)` çağrısına indir** ve görev projeksiyon/sıralamasını ekle. `snapshot`'ın gövdesindeki oturum kurulum döngüsünü şununla değiştir:

```go
func (b *builder) snapshot(now time.Time) State {
	sessions := make([]Session, 0, len(b.sessions))
	for _, s := range b.sessions {
		sessions = append(sessions, s.session(now))
	}
	sort.SliceStable(sessions, func(i, j int) bool {
		a, c := sessions[i], sessions[j]
		if !a.LastActivity.Equal(c.LastActivity) {
			return a.LastActivity.After(c.LastActivity)
		}
		return a.ID < c.ID
	})
	return State{Sessions: sessions, GeneratedAt: now}
}

func (s *sessAcc) session(now time.Time) Session {
	tasks := make([]Task, 0, len(s.tasks))
	for _, t := range s.tasks {
		tasks = append(tasks, Task{
			ID:        t.id,
			SessionID: t.sessionID,
			Type:      t.typ,
			Title:     t.title,
			Status:    t.status,
			StartedAt: t.startedAt,
			EndedAt:   t.endedAt,
			OutputRef: t.outputRef,
		})
	}
	sortTasks(tasks)
	return Session{
		ID:           s.id,
		Harness:      s.harness,
		Project:      s.project,
		Title:        s.title,
		Status:       s.effectiveStatus(now),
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
```

- [ ] **GREEN — `engine.go` sonuna eşleyiciyi ekle:**

```go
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
```

- [ ] **GREEN — çalıştır.** `go test ./internal/engine/ -run TestReduce_Tasks -v` → PASS; `go test ./internal/engine/` tümü yeşil.

- [ ] **Commit.**
  ```
  git add internal/engine/engine.go internal/engine/reduce_test.go
  git commit -m "feat(engine): track task lifecycle and running-first ordering

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 6: `stale`/`ended` olunca açık görevler → `stopped`

**Files**
- Modify: `internal/engine/engine.go`
- Test: `internal/engine/reduce_test.go`

- [ ] **RED — testi yaz.** `reduce_test.go` sonuna ekle:

```go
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
```

- [ ] **RED — çalıştır.** `go test ./internal/engine/ -run TestReduce_OpenTasksStopped -v` → beklenen (görev hâlâ `running`):
  ```
  --- FAIL: TestReduce_OpenTasksStopped (0.00s)
      reduce_test.go:NN: stale open task = [{... Status:running ...}], want stopped
  FAIL	github.com/BahtiyarB/ccmon/internal/engine	0.00s
  ```

- [ ] **GREEN — `session` metodunu, durum hesabını en başa alıp zorla-durdurma uygulayacak şekilde değiştir:**

```go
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
```

- [ ] **GREEN — çalıştır.** `go test ./internal/engine/ -run TestReduce_OpenTasksStopped -v` → PASS; `go test ./internal/engine/` tümü yeşil.

- [ ] **Commit.**
  ```
  git add internal/engine/engine.go internal/engine/reduce_test.go
  git commit -m "feat(engine): stop open tasks when a session goes stale or ends

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 7: Aynı ID'ye ikinci `task_started` → yeniden `running`

**Files**
- Modify: `internal/engine/engine.go`
- Test: `internal/engine/reduce_test.go`

- [ ] **RED — testi yaz.** `reduce_test.go` sonuna ekle:

```go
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
```

- [ ] **RED — çalıştır.** `go test ./internal/engine/ -run TestReduce_TaskRestart -v` → beklenen (ikinci `task_started` yok sayıldığı için görev hâlâ `completed`):
  ```
  --- FAIL: TestReduce_TaskRestart (0.00s)
      reduce_test.go:NN: Status = "completed", want "running"
  FAIL	github.com/BahtiyarB/ccmon/internal/engine	0.00s
  ```

- [ ] **GREEN — `apply` içindeki `KindTaskStarted` dalını, oluştur-veya-yeniden-başlat olacak şekilde değiştir:**

```go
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
```

- [ ] **GREEN — çalıştır.** `go test ./internal/engine/ -run TestReduce_TaskRestart -v` → PASS; `go test ./internal/engine/` tümü yeşil (Görev 5'in görev sırası/oluşturma senaryosu bu değişiklikle de geçer).

- [ ] **Commit.**
  ```
  git add internal/engine/engine.go internal/engine/reduce_test.go
  git commit -m "feat(engine): reset a task to running on a repeated task_started

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 8: Bilinmeyen `kind`/`harness` durumu bozmaz

**Files**
- Modify: `internal/engine/engine.go`
- Test: `internal/engine/reduce_test.go`

- [ ] **RED — testi yaz.** `reduce_test.go` sonuna ekle:

```go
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
```

- [ ] **RED — çalıştır.** `go test ./internal/engine/ -run TestReduce_UnknownEventsIgnored -v` → beklenen (bilinmeyen `kind` "ghost" oturumu oluşturuluyor, 2 oturum):
  ```
  --- FAIL: TestReduce_UnknownEventsIgnored (0.00s)
      reduce_test.go:NN: expected 1 session, got 2
  FAIL	github.com/BahtiyarB/ccmon/internal/engine	0.00s
  ```

- [ ] **GREEN — `apply`'ın en başına bilinen-kind koruması ekle** (boş `session_id` kontrolünden hemen sonra, `getOrCreate`'ten önce):

```go
	if !handledKind(e.Kind) {
		return
	}
```

- [ ] **GREEN — `engine.go` sonuna yardımcıyı ekle:**

```go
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
```

- [ ] **GREEN — çalıştır.** `go test ./internal/engine/ -run TestReduce_UnknownEventsIgnored -v` → PASS; `go test ./internal/engine/` tümü yeşil.

- [ ] **Commit.**
  ```
  git add internal/engine/engine.go internal/engine/reduce_test.go
  git commit -m "feat(engine): ignore events with unhandled kinds

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 9: Oturum grup sıralaması + determinizm

**Files**
- Modify: `internal/engine/engine.go`
- Test: `internal/engine/reduce_test.go` (yeni test + `reflect` importu)

- [ ] **RED — testi yaz.** `reduce_test.go` import bloğuna `"reflect"` ekle ve şu testi sona ekle:

```go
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
```

- [ ] **RED — çalıştır.** `go test ./internal/engine/ -run TestReduce_SessionGroupingAndDeterminism -v` → beklenen (sıra yalnız son-aktiviteye göre; `ended` (30s) ve `idle` (1s) grupları yanlış yerde):
  ```
  --- FAIL: TestReduce_SessionGroupingAndDeterminism (0.00s)
      reduce_test.go:NN: session order = [waiting working ended idle stale], want [working waiting idle stale ended]
  FAIL	github.com/BahtiyarB/ccmon/internal/engine	0.00s
  ```

- [ ] **GREEN — `snapshot`'taki oturum sıralamasını durum grubu birincil anahtarıyla değiştir.** `snapshot` içindeki `sort.SliceStable(sessions, ...)` çağrısını şununla değiştir:

```go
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
```

- [ ] **GREEN — `engine.go` sonuna sıralama rank'ini ekle:**

```go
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
```

- [ ] **GREEN — çalıştır.** `go test ./internal/engine/ -run TestReduce_SessionGroupingAndDeterminism -v` → PASS; `go test ./internal/engine/` tümü yeşil.

- [ ] **Commit.**
  ```
  git add internal/engine/engine.go internal/engine/reduce_test.go
  git commit -m "feat(engine): order sessions by status group and guarantee determinism

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 10: Artımlı `Engine` sarmalayıcısı = `Reduce`

**Files**
- Modify: `internal/engine/engine.go`
- Test: `internal/engine/engine_test.go`

- [ ] **RED — testi yaz.** Yeni dosya `internal/engine/engine_test.go`:

```go
package engine

import (
	"reflect"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
)

func TestEngineMatchesReduce(t *testing.T) {
	sid := "s1"
	evts := []event.Event{
		ev(at(0), sid, event.KindSessionStarted),
		promptEv(at(1*time.Second), sid, "do work"),
		taskStartEv(at(2*time.Second), sid, "shell-1", event.TaskShell, "go test ./..."),
		taskEndEv(at(3*time.Second), sid, "shell-1", event.StatusCompleted),
		taskStartEv(at(4*time.Second), sid, "sub-1", event.TaskSubagent, "agent"),
		ev(at(5*time.Second), sid, event.KindTurnEnded),
		ev(at(6*time.Second), "s2", event.KindSessionStarted),
		promptEv(at(7*time.Second), "s2", "second session"),
	}
	// Cover working, waiting/idle and stale windows (sub-1 becomes stopped at 11m).
	nows := []time.Time{
		at(7 * time.Second),
		at(7 * time.Second).Add(6 * time.Minute),
		at(7 * time.Second).Add(11 * time.Minute),
	}
	for _, now := range nows {
		g := New()
		for _, e := range evts {
			g.Apply(e)
		}
		if !reflect.DeepEqual(g.State(now), Reduce(evts, now)) {
			t.Errorf("Engine.State(%v) != Reduce(events, now)", now)
		}
	}
}
```

- [ ] **RED — çalıştır.** `go test ./internal/engine/ -run TestEngineMatchesReduce -v` → beklenen (henüz `New`/`Apply`/`State` yok):
  ```
  # github.com/BahtiyarB/ccmon/internal/engine [github.com/BahtiyarB/ccmon/internal/engine.test]
  internal\engine\engine_test.go:XX: undefined: New
  FAIL	github.com/BahtiyarB/ccmon/internal/engine [build failed]
  ```

- [ ] **GREEN — `engine.go` sonuna `Engine` sarmalayıcısını ekle** (aynı `builder`'ı kullandığı için davranış `Reduce` ile birebir aynıdır):

```go
// Engine is the incremental wrapper over the shared builder. Its State is
// byte-for-byte identical to Reduce(appliedEvents, now).
type Engine struct {
	b *builder
}

func New() *Engine { return &Engine{b: newBuilder()} }

func (g *Engine) Apply(e event.Event) { g.b.apply(e) }

func (g *Engine) State(now time.Time) State { return g.b.snapshot(now) }
```

- [ ] **GREEN — çalıştır.** `go test ./internal/engine/ -run TestEngineMatchesReduce -v` → PASS.

- [ ] **Kapanış doğrulaması (tam paket + statik denetim).** PowerShell:
  ```
  go test ./internal/engine/ -v
  go vet ./...
  go test ./...
  ```
  Hepsi yeşil olmalı; `go vet` çıktısı boş (hata yok).

- [ ] **Commit.**
  ```
  git add internal/engine/engine.go internal/engine/engine_test.go
  git commit -m "feat(engine): add incremental Engine wrapper matching Reduce

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

## Kabul Kriterleri Eşlemesi

| Kabul Kriteri (issue 004) | Karşılayan Görev(ler) |
|---|---|
| S1 tablo testleri: her durum geçişi için en az bir senaryo (boş → started → prompt → task start/end → stop → ended; idle/stale eşik sınırları 4:59↔5:01, 9:59↔10:01 dahil) | Görev 1 (boş), Görev 2 (started→prompt→turn_ended→ended + başlık), Görev 3 (idle 4:59/5:01), Görev 4 (stale 9:59/10:01), Görev 5 (task start/end), Görev 7 (görev restart), Görev 10 (uçtan uca zincir + çoklu oturum) |
| `task_ended`'i gelmeyen görev, oturum stale olunca `stopped` (ve `session_ended`'de) | Görev 6 |
| Bilinmeyen `kind`/`harness` olayları durumu bozmaz (yok sayılır / geçirgen) | Görev 8 |
| Aynı olay listesi + aynı `now` → deterministik aynı State (map sıralaması dâhil) | Görev 9 |
| (Kapsam) Artımlı sarmalayıcı `Engine.Apply`/`State` davranışı `Reduce` ile birebir aynı | Görev 10 |
| (Kapsam) Oturum başlığı ilk `prompt_submitted`ten ≤60 karakter; durum grubu → son aktivite sıralaması | Görev 2 (başlık/≤60), Görev 9 (sıralama) |
