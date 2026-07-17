# Issue 002 — Event Schema + Spool Store Implementation Plan

> **For agentic workers:** Execute task-by-task with checkbox tracking. Baseline: all existing tests green before starting.

**Goal:** Harness-agnostik jenerik olay tipini (`internal/event`) ve dayanıklı, append-only JSONL spool'unu (`internal/store`: append + tail + prune) inşa etmek; ayrıca sonraki issue'ların ihtiyaç duyduğu dizin çözümleme (`internal/paths`) ve `Source` arayüzü (`internal/source`) iskeletini kurmak. Bu issue, tüm veri katmanının temelidir; çekirdek Claude Code'u tanımaz.

**Architecture:** Bir olay = spool'da bir JSONL satırıdır; `event.Marshal`/`Unmarshal` satır kodlamasını, `store` ise günlük dosya (`YYYY-MM-DD.jsonl`, UTC) yazımını yönetir. `Append` tek `Write` çağrısıyla satır+`'\n'` yazar (Windows `FILE_APPEND_DATA` ile süreçler-arası atomik); `ReadAll` bozuk satırları atlayıp sayar; `Tail` mevcutları yeniden oynatıp fsnotify ile canlı akıtır ve yarım satırı newline gelene dek bekletir. Testler yalnız spec §9'daki **S3** seam'inde (+ S1'in girdi tipi olan `event` kodlaması) yazılır.

### Interfaces

**Consumes (issue 001'den):** Yalnız iskele — module yolu `github.com/BahtiyarB/ccmon` (Go ≥ 1.22), boş paket dizinleri ve lefthook pre-commit (`go vet ./...` + `go test ./...` + `gofmt -l` boş). Bu issue hiçbir daha-önceki Go public API'sini tüketmez; temeldir.

**Produces (master'dan birebir; sonraki issue'lar bunlara dayanır):**

```go
// internal/event — 004 (engine), 003 (emit/parser), 009 (transcript) tüketir
type Kind string
const (
	KindSessionStarted  Kind = "session_started"
	KindSessionEnded    Kind = "session_ended"
	KindPromptSubmitted Kind = "prompt_submitted"
	KindTurnEnded       Kind = "turn_ended"
	KindTaskStarted     Kind = "task_started"
	KindTaskProgress    Kind = "task_progress" // v1'de üretilmez, rezerve
	KindTaskEnded       Kind = "task_ended"
	KindNotification    Kind = "notification"
)
type TaskType string
const (
	TaskShell    TaskType = "shell"
	TaskSubagent TaskType = "subagent"
	TaskWorkflow TaskType = "workflow"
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
	Status    TaskStatus `json:"status,omitempty"` // yalnız task_ended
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
func Marshal(e Event) ([]byte, error)      // tek JSONL satırı, '\n' İÇERMEZ
func Unmarshal(line []byte) (Event, error) // bilinmeyen alanları yok sayar

// internal/store — 003 (emit→Append), 006 (serve→Tail/Prune), 008 (tui→Tail) tüketir
type Store struct{ Dir string } // Dir: olay dizini (…/events)
func New(dir string) *Store
func (s *Store) Append(e event.Event) error
func (s *Store) ReadAll() (events []event.Event, skipped int, err error)
func (s *Store) Tail(ctx context.Context) (*Tailer, error)
func (s *Store) Prune(now time.Time, olderThan time.Duration) error
type Tailer struct{ /* iç alanlar */ }
func (t *Tailer) Events() <-chan event.Event // ctx iptalinde kapanır
func (t *Tailer) Skipped() int64             // atomik sayaç

// internal/paths — 003 (emit), 006 (serve) tüketir
func DataDir() (string, error)   // CCMON_DIR || ~/.ccmon ; MkdirAll
func EventsDir() (string, error) // DataDir()/events
func ServeFile() (string, error) // DataDir()/serve.json

// internal/source — 006 (serve), 009 (transcript) tüketir
type Source interface {
	Events(ctx context.Context) (<-chan event.Event, error)
}
```

**Global kısıtlar (bu planda geçerli):** dış bağımlılık allowlist yalnız bubbletea/lipgloss/fsnotify — bu issue fsnotify'ı ekler; zaman çekirdeğe `time.Now()` ile sızmaz (`Prune(now, …)`, olay `TS` çağırandan gelir); veri kökü `CCMON_DIR` ile override edilir; tüm testler Windows/PowerShell'de koşar (`go test ./...`); hata sarmalama `fmt.Errorf("...: %w", err)`.

**Not (kapsam):** Master dosya haritası `internal/paths/paths.go` ve `internal/source/source.go` dosyalarını da issue 002'ye atar (issue metninin "Kapsam" özetinde adları geçmese de). Başka hiçbir issue bu iki dosyayı üretmediğinden ve 003/006 bunlara bağımlı olduğundan, bu plan onları da kurar (Task 5). Master kuralı gereği (testler yalnız S1–S7 seam'lerinde) bu iki dosya için birim testi yazılmaz; doğrulama derleme + `go vet` iledir ve gerçek egzersiz S5 (emit e2e, issue 003) ile S4'te (serve, issue 006) yapılır.

---

### Task 1: internal/event — olay şeması + JSONL kodlayıcı

**Files:**
- Create: `internal/event/event.go`
- Test: `internal/event/event_test.go`

Bu seam `event.Marshal`/`Unmarshal`'dır (S1'in girdi tipinin tel formatı; S3 gidiş-dönüşünün altındaki kodlama). Test önce yazılır.

- [ ] **RED — testi yaz.** `internal/event/event_test.go` dosyasını oluştur (external test paketi `event_test`, public API'yi test eder):

```go
package event_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
)

func TestMarshalUnmarshalRoundTrip(t *testing.T) {
	ts := time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)
	orig := event.Event{
		V:         1,
		TS:        ts,
		Harness:   "claude-code",
		SessionID: "abc",
		Project:   `D:\AI\Projects\X`,
		Kind:      event.KindTaskStarted,
		Task: &event.TaskRef{
			ID:        "t1",
			Type:      event.TaskSubagent,
			Title:     "docs deep-dive",
			OutputRef: `C:\out\t1.output`,
		},
		Raw: json.RawMessage(`{"agent_type":"docs"}`),
	}

	line, err := event.Marshal(orig)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if bytes.Contains(line, []byte{'\n'}) {
		t.Fatalf("Marshal output must not contain a newline, got %q", line)
	}

	got, err := event.Unmarshal(line)
	if err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if !got.TS.Equal(orig.TS) {
		t.Errorf("TS: got %v, want %v", got.TS, orig.TS)
	}
	if got.V != orig.V || got.Harness != orig.Harness || got.SessionID != orig.SessionID ||
		got.Project != orig.Project || got.Kind != orig.Kind {
		t.Errorf("scalar mismatch: got %+v, want %+v", got, orig)
	}
	if got.Task == nil {
		t.Fatalf("Task is nil after round-trip")
	}
	if got.Task.ID != orig.Task.ID || got.Task.Type != orig.Task.Type ||
		got.Task.Title != orig.Task.Title || got.Task.OutputRef != orig.Task.OutputRef {
		t.Errorf("Task mismatch: got %+v, want %+v", got.Task, orig.Task)
	}
	var gotRaw, wantRaw map[string]any
	if err := json.Unmarshal(got.Raw, &gotRaw); err != nil {
		t.Fatalf("got.Raw not valid JSON: %v", err)
	}
	if err := json.Unmarshal(orig.Raw, &wantRaw); err != nil {
		t.Fatalf("orig.Raw not valid JSON: %v", err)
	}
	if !reflect.DeepEqual(gotRaw, wantRaw) {
		t.Errorf("Raw not preserved: got %v, want %v", gotRaw, wantRaw)
	}
}

func TestUnmarshalIgnoresUnknownFields(t *testing.T) {
	line := []byte(`{"v":1,"ts":"2026-07-17T12:00:00Z","harness":"claude-code","session_id":"abc","kind":"turn_ended","future_field":{"nested":true},"another":42}`)
	got, err := event.Unmarshal(line)
	if err != nil {
		t.Fatalf("Unmarshal must ignore unknown fields, got error: %v", err)
	}
	if got.Kind != event.KindTurnEnded {
		t.Errorf("Kind: got %q, want %q", got.Kind, event.KindTurnEnded)
	}
	if got.SessionID != "abc" {
		t.Errorf("SessionID: got %q, want %q", got.SessionID, "abc")
	}
}
```

- [ ] **RED — koştur ve başarısızlığı gör.** PowerShell:

  ```
  go test ./internal/event/
  ```

  Beklenen (RED): `event` paketinin implementasyonu henüz yok, derleme başarısız. Örn.:

  ```
  # github.com/BahtiyarB/ccmon/internal/event
  no non-test Go files in D:\AI\Projects\ccmon\.worktrees\feature-v1\internal\event
  FAIL    github.com/BahtiyarB/ccmon/internal/event [build failed]
  ```

  (veya `undefined: event.Marshal`). Önemli olan: `ok` DEĞİL.

- [ ] **GREEN — minimal implementasyon.** `internal/event/event.go` dosyasını oluştur (master imzalarına birebir):

```go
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
```

- [ ] **GREEN — koştur ve geçtiğini gör.**

  ```
  go test ./internal/event/
  ```

  Beklenen (PASS):

  ```
  ok      github.com/BahtiyarB/ccmon/internal/event    0.1XXs
  ```

- [ ] **Commit.**

  ```
  git add internal/event/event.go internal/event/event_test.go
  git commit -m "feat(event): add event schema and JSONL codec" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 2: internal/store — süreçler-arası Append + ReadAll

**Files:**
- Create: `internal/store/store.go`
- Test: `internal/store/store_test.go`

Seam S3'ün yazma/okuma yarısı. Eşzamanlı append (≥4 goroutine × 100 olay, her Append kendi dosya tanıtıcısını açıp kapatarak ayrı-process semantiğini taklit eder) ve günlük-dosya sırası test edilir.

- [ ] **RED — testi yaz.** `internal/store/store_test.go` dosyasını oluştur (paylaşılan `mkEvent` yardımcısı burada tanımlanır; Task 4 aynı `store_test` paketinde onu yeniden kullanır):

```go
package store_test

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/store"
)

// mkEvent builds a minimal valid event for store tests.
func mkEvent(ts time.Time, sid string, kind event.Kind) event.Event {
	return event.Event{
		V:         1,
		TS:        ts,
		Harness:   "claude-code",
		SessionID: sid,
		Kind:      kind,
	}
}

func TestAppendReadAllOrdersByDay(t *testing.T) {
	s := store.New(t.TempDir())
	day1 := time.Date(2026, 7, 16, 23, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 7, 17, 1, 0, 0, 0, time.UTC)
	// Append the later day first; ReadAll must still return day1 before day2
	// (filename order), proving chronological ordering across day files.
	if err := s.Append(mkEvent(day2, "s1", event.KindTurnEnded)); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(mkEvent(day1, "s1", event.KindSessionStarted)); err != nil {
		t.Fatal(err)
	}
	events, skipped, err := s.ReadAll()
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if skipped != 0 {
		t.Fatalf("skipped = %d, want 0", skipped)
	}
	if len(events) != 2 {
		t.Fatalf("len(events) = %d, want 2", len(events))
	}
	if events[0].Kind != event.KindSessionStarted || events[1].Kind != event.KindTurnEnded {
		t.Fatalf("ReadAll not ordered by day file: got %q then %q", events[0].Kind, events[1].Kind)
	}
}

func TestConcurrentAppendNoInterleaving(t *testing.T) {
	s := store.New(t.TempDir())
	base := time.Date(2026, 7, 17, 10, 0, 0, 0, time.UTC) // same day => one file => max contention
	const workers, perWorker = 4, 100
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				if err := s.Append(mkEvent(base, fmt.Sprintf("s%d", w), event.KindPromptSubmitted)); err != nil {
					t.Errorf("Append: %v", err)
					return
				}
			}
		}(w)
	}
	wg.Wait()

	events, skipped, err := s.ReadAll()
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if skipped != 0 {
		t.Fatalf("skipped = %d, want 0 (interleaved writes corrupted a line)", skipped)
	}
	if len(events) != workers*perWorker {
		t.Fatalf("len(events) = %d, want %d", len(events), workers*perWorker)
	}
}
```

- [ ] **RED — koştur ve başarısızlığı gör.**

  ```
  go test ./internal/store/
  ```

  Beklenen (RED): `store` paketi yok, derleme başarısız. Örn.:

  ```
  # github.com/BahtiyarB/ccmon/internal/store
  no non-test Go files in D:\AI\Projects\ccmon\.worktrees\feature-v1\internal\store
  FAIL    github.com/BahtiyarB/ccmon/internal/store [build failed]
  ```

  (veya `undefined: store.New`).

- [ ] **GREEN — minimal implementasyon.** `internal/store/store.go` dosyasını oluştur:

```go
// Package store implements ccmon's append-only JSONL event spool: one file per
// UTC day, cross-process-safe appends, corruption-tolerant reads, live tailing
// (tailer.go) and retention pruning.
package store

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BahtiyarB/ccmon/internal/event"
)

// Store is a spool rooted at Dir (the …/events directory).
type Store struct{ Dir string }

// New returns a Store rooted at dir.
func New(dir string) *Store { return &Store{Dir: dir} }

// Append writes e as a single JSONL line to the day file named after e.TS (UTC),
// e.g. "2026-07-17.jsonl". The line plus its terminating newline are written in
// one Write on an O_APPEND handle, which is atomic across processes on Windows
// (FILE_APPEND_DATA) and POSIX for small records.
func (s *Store) Append(e event.Event) error {
	line, err := event.Marshal(e)
	if err != nil {
		return fmt.Errorf("marshal event: %w", err)
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return fmt.Errorf("create events dir: %w", err)
	}
	name := e.TS.UTC().Format("2006-01-02") + ".jsonl"
	f, err := os.OpenFile(filepath.Join(s.Dir, name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open spool file: %w", err)
	}
	defer f.Close()
	rec := make([]byte, 0, len(line)+1)
	rec = append(rec, line...)
	rec = append(rec, '\n')
	if _, err := f.Write(rec); err != nil {
		return fmt.Errorf("append event: %w", err)
	}
	return nil
}

// ReadAll reads every day file in filename (chronological) order and returns the
// decoded events. Corrupt (unparseable) non-empty lines are skipped and counted
// in skipped rather than failing the whole read.
func (s *Store) ReadAll() (events []event.Event, skipped int, err error) {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, 0, nil
		}
		return nil, 0, fmt.Errorf("read events dir: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, en := range entries {
		if en.IsDir() || !strings.HasSuffix(en.Name(), ".jsonl") {
			continue
		}
		names = append(names, en.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		data, rerr := os.ReadFile(filepath.Join(s.Dir, name))
		if rerr != nil {
			return events, skipped, fmt.Errorf("read spool file %s: %w", name, rerr)
		}
		for _, line := range bytes.Split(data, []byte{'\n'}) {
			line = bytes.TrimRight(line, "\r")
			if len(bytes.TrimSpace(line)) == 0 {
				continue
			}
			ev, uerr := event.Unmarshal(line)
			if uerr != nil {
				skipped++
				continue
			}
			events = append(events, ev)
		}
	}
	return events, skipped, nil
}
```

- [ ] **GREEN — koştur ve geçtiğini gör.** (Yarış dedektörüyle eşzamanlılığı doğrula.)

  ```
  go test -race ./internal/store/
  ```

  Beklenen (PASS):

  ```
  ok      github.com/BahtiyarB/ccmon/internal/store    0.XXXs
  ```

- [ ] **Commit.**

  ```
  git add internal/store/store.go internal/store/store_test.go
  git commit -m "feat(store): add cross-process append and ReadAll" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 3: internal/store — Prune (7 günlük retention)

**Files:**
- Modify: `internal/store/store.go`
- Test: `internal/store/store_test.go` (yeni test ekle)

`Prune` yalnız adı `YYYY-MM-DD` olan ve tarihi `now-olderThan`'dan kesinlikle eski olan günlük dosyaları siler; adı tarih olmayan dosyalara dokunmaz. Sınır netliği için testte `now` gece yarısı UTC seçilir.

- [ ] **RED — testi yaz.** `internal/store/store_test.go` içine şu testi ekle ve import bloğuna `"os"` ve `"path/filepath"` ekle (mevcut importlar: `fmt`, `sync`, `testing`, `time`, `event`, `store`):

```go
func TestPruneRemovesOnlyOldFiles(t *testing.T) {
	dir := t.TempDir()
	s := store.New(dir)
	now := time.Date(2026, 7, 17, 0, 0, 0, 0, time.UTC) // midnight => cutoff is 2026-07-10 00:00
	files := map[string]bool{ // name -> should still exist after prune
		"2026-07-17.jsonl": true,
		"2026-07-11.jsonl": true,
		"2026-07-10.jsonl": true,  // exactly 7 days old: kept (not strictly older)
		"2026-07-09.jsonl": false, // 8 days old: removed
		"2026-07-01.jsonl": false,
		"not-a-date.jsonl": true, // non-dated name: never touched
	}
	for name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Prune(now, 7*24*time.Hour); err != nil {
		t.Fatalf("Prune: %v", err)
	}
	for name, wantExist := range files {
		_, statErr := os.Stat(filepath.Join(dir, name))
		gotExist := statErr == nil
		if gotExist != wantExist {
			t.Errorf("%s: exists=%v, want exists=%v", name, gotExist, wantExist)
		}
	}
}
```

- [ ] **RED — koştur ve başarısızlığı gör.**

  ```
  go test ./internal/store/ -run TestPruneRemovesOnlyOldFiles
  ```

  Beklenen (RED): `Prune` metodu yok, derleme başarısız:

  ```
  # github.com/BahtiyarB/ccmon/internal/store_test [github.com/BahtiyarB/ccmon/internal/store.test]
  internal\store\store_test.go: s.Prune undefined (type *store.Store has no field or method Prune)
  FAIL    github.com/BahtiyarB/ccmon/internal/store [build failed]
  ```

- [ ] **GREEN — minimal implementasyon.** `internal/store/store.go` import bloğuna `"time"` ekle (mevcut: `bytes`, `fmt`, `os`, `path/filepath`, `sort`, `strings`, `event`) ve dosyanın sonuna şu metodu ekle:

```go
// Prune removes day files whose date is strictly older than now-olderThan.
// Files whose name is not a YYYY-MM-DD date are left untouched.
func (s *Store) Prune(now time.Time, olderThan time.Duration) error {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read events dir: %w", err)
	}
	cutoff := now.Add(-olderThan)
	for _, en := range entries {
		if en.IsDir() || !strings.HasSuffix(en.Name(), ".jsonl") {
			continue
		}
		day, perr := time.Parse("2006-01-02", strings.TrimSuffix(en.Name(), ".jsonl"))
		if perr != nil {
			continue // not a dated spool file; leave it alone
		}
		if day.Before(cutoff) {
			if rerr := os.Remove(filepath.Join(s.Dir, en.Name())); rerr != nil {
				return fmt.Errorf("remove stale spool file %s: %w", en.Name(), rerr)
			}
		}
	}
	return nil
}
```

- [ ] **GREEN — koştur ve geçtiğini gör.**

  ```
  go test ./internal/store/
  ```

  Beklenen (PASS):

  ```
  ok      github.com/BahtiyarB/ccmon/internal/store    0.XXXs
  ```

- [ ] **Commit.**

  ```
  git add internal/store/store.go internal/store/store_test.go
  git commit -m "feat(store): add Prune for 7-day spool retention" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 4: internal/store — fsnotify Tail (yarım-satır bekletmeli)

**Files:**
- Create: `internal/store/tailer.go`
- Test: `internal/store/tailer_test.go`
- Modify: `go.mod`, `go.sum` (fsnotify eklenir)

Seam S3'ün canlı-okuma yarısı. `Tail` önce mevcut olayları yeniden oynatır, sonra fsnotify ile dizini izleyip yeni satırları akıtır; newline'ı henüz gelmemiş yarım satır bekletilir; bozuk satır atlanıp `Skipped()` sayacı artırılır. fsnotify API'si `docs/api-verification-notes.md` §3 ile doğrulanmıştır: `NewWatcher()`, `watcher.Events`/`watcher.Errors`, `watcher.Add(dir)` (dizin izlenir, dosya adına göre filtrelenir), `ev.Has(fsnotify.Create|Write)`, `ev.Name`.

- [ ] **Bağımlılık ekle (allowlist içi: fsnotify).** PowerShell:

  ```
  go get github.com/fsnotify/fsnotify@v1.8.0
  go mod tidy
  ```

  (v1.x pin; gerekirse v1.x içinde bump edilebilir. Yeni bir bağımlılık DEĞİL — master allowlist'inde.)

- [ ] **RED — testi yaz.** `internal/store/tailer_test.go` dosyasını oluştur (aynı `store_test` paketi; `mkEvent` Task 2'den gelir, burada `mustMarshal` ve `readEvents` tanımlanır):

```go
package store_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/store"
)

// mustMarshal marshals e or fails the test.
func mustMarshal(t *testing.T, e event.Event) []byte {
	t.Helper()
	b, err := event.Marshal(e)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	return b
}

// readEvents reads exactly n events from ch or fails on timeout/close.
func readEvents(t *testing.T, ch <-chan event.Event, n int) []event.Event {
	t.Helper()
	out := make([]event.Event, 0, n)
	deadline := time.After(5 * time.Second)
	for len(out) < n {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("channel closed after %d events, want %d", len(out), n)
			}
			out = append(out, ev)
		case <-deadline:
			t.Fatalf("timeout: got %d events, want %d", len(out), n)
		}
	}
	return out
}

func TestTailReplaysThenStreams(t *testing.T) {
	s := store.New(t.TempDir())
	base := time.Date(2026, 7, 17, 9, 0, 0, 0, time.UTC)
	// two events written BEFORE Tail starts -> must be replayed
	if err := s.Append(mkEvent(base, "s1", event.KindSessionStarted)); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(mkEvent(base.Add(time.Second), "s1", event.KindPromptSubmitted)); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tl, err := s.Tail(ctx)
	if err != nil {
		t.Fatalf("Tail: %v", err)
	}

	got := readEvents(t, tl.Events(), 2)
	if got[0].Kind != event.KindSessionStarted || got[1].Kind != event.KindPromptSubmitted {
		t.Fatalf("replay order: got %q then %q", got[0].Kind, got[1].Kind)
	}

	// a third event appended WHILE tailing -> must stream live
	if err := s.Append(mkEvent(base.Add(2*time.Second), "s1", event.KindTurnEnded)); err != nil {
		t.Fatal(err)
	}
	live := readEvents(t, tl.Events(), 1)
	if live[0].Kind != event.KindTurnEnded {
		t.Fatalf("live event: got %q, want %q", live[0].Kind, event.KindTurnEnded)
	}
	if tl.Skipped() != 0 {
		t.Fatalf("Skipped = %d, want 0", tl.Skipped())
	}
}

func TestTailSkipsCorruptLine(t *testing.T) {
	dir := t.TempDir()
	valid1 := mustMarshal(t, mkEvent(time.Date(2026, 7, 17, 9, 0, 0, 0, time.UTC), "s1", event.KindSessionStarted))
	valid2 := mustMarshal(t, mkEvent(time.Date(2026, 7, 17, 9, 0, 1, 0, time.UTC), "s1", event.KindTurnEnded))
	var content []byte
	content = append(content, valid1...)
	content = append(content, '\n')
	content = append(content, []byte("{ this is not valid json\n")...)
	content = append(content, valid2...)
	content = append(content, '\n')
	if err := os.WriteFile(filepath.Join(dir, "2026-07-17.jsonl"), content, 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tl, err := store.New(dir).Tail(ctx)
	if err != nil {
		t.Fatalf("Tail: %v", err)
	}
	got := readEvents(t, tl.Events(), 2)
	if got[0].Kind != event.KindSessionStarted || got[1].Kind != event.KindTurnEnded {
		t.Fatalf("events around corrupt line: got %q then %q", got[0].Kind, got[1].Kind)
	}
	// receiving valid2 happens-after the corrupt line was counted (sequential
	// processing + channel send), so Skipped is guaranteed to be 1 here.
	if tl.Skipped() != 1 {
		t.Fatalf("Skipped = %d, want 1", tl.Skipped())
	}
}

func TestTailWaitsForCompleteLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "2026-07-17.jsonl")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tl, err := store.New(dir).Tail(ctx)
	if err != nil {
		t.Fatalf("Tail: %v", err)
	}

	line := mustMarshal(t, mkEvent(time.Date(2026, 7, 17, 9, 0, 0, 0, time.UTC), "s1", event.KindPromptSubmitted))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	// write the record WITHOUT its newline: Tail must NOT emit yet
	if _, err := f.Write(line); err != nil {
		f.Close()
		t.Fatal(err)
	}
	select {
	case ev := <-tl.Events():
		f.Close()
		t.Fatalf("emitted a partial line: %q", ev.Kind)
	case <-time.After(300 * time.Millisecond):
	}

	// complete the line: the event must now arrive
	if _, err := f.Write([]byte{'\n'}); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()

	got := readEvents(t, tl.Events(), 1)
	if got[0].Kind != event.KindPromptSubmitted {
		t.Fatalf("after completion: got %q, want %q", got[0].Kind, event.KindPromptSubmitted)
	}
}
```

- [ ] **RED — koştur ve başarısızlığı gör.**

  ```
  go test ./internal/store/ -run TestTail
  ```

  Beklenen (RED): `Tail`, `Tailer`, `Events`, `Skipped` yok, derleme başarısız:

  ```
  # github.com/BahtiyarB/ccmon/internal/store_test [github.com/BahtiyarB/ccmon/internal/store.test]
  internal\store\tailer_test.go: s.Tail undefined (type *store.Store has no field or method Tail)
  FAIL    github.com/BahtiyarB/ccmon/internal/store [build failed]
  ```

- [ ] **GREEN — minimal implementasyon.** `internal/store/tailer.go` dosyasını oluştur:

```go
package store

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/fsnotify/fsnotify"

	"github.com/BahtiyarB/ccmon/internal/event"
)

// Tailer replays the existing spool and then streams newly appended events
// discovered via fsnotify. A trailing partial line (no newline yet) is held back
// until its newline arrives.
type Tailer struct {
	events  chan event.Event
	skipped int64
	dir     string
	offsets map[string]int64 // day file -> bytes already consumed (run goroutine only)
}

// Events returns the live event channel; it is closed when ctx is cancelled.
func (t *Tailer) Events() <-chan event.Event { return t.events }

// Skipped returns the number of corrupt lines skipped so far.
func (t *Tailer) Skipped() int64 { return atomic.LoadInt64(&t.skipped) }

// Tail replays existing events then watches Dir for new ones. The watcher runs
// until ctx is cancelled, at which point the Events channel is closed.
func (s *Store) Tail(ctx context.Context) (*Tailer, error) {
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("create events dir: %w", err)
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, fmt.Errorf("create watcher: %w", err)
	}
	if err := w.Add(s.Dir); err != nil {
		w.Close()
		return nil, fmt.Errorf("watch events dir: %w", err)
	}
	t := &Tailer{
		events:  make(chan event.Event, 256),
		dir:     s.Dir,
		offsets: make(map[string]int64),
	}
	go t.run(ctx, w)
	return t, nil
}

func (t *Tailer) run(ctx context.Context, w *fsnotify.Watcher) {
	defer close(t.events)
	defer w.Close()

	t.replayAll(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-w.Events:
			if !ok {
				return
			}
			if !ev.Has(fsnotify.Create) && !ev.Has(fsnotify.Write) {
				continue
			}
			if !strings.HasSuffix(ev.Name, ".jsonl") {
				continue
			}
			if !t.drainFile(ctx, ev.Name) {
				return
			}
		case _, ok := <-w.Errors:
			if !ok {
				return
			}
			// ignore watcher errors; the watcher keeps working
		}
	}
}

func (t *Tailer) replayAll(ctx context.Context) {
	entries, err := os.ReadDir(t.dir)
	if err != nil {
		return
	}
	names := make([]string, 0, len(entries))
	for _, en := range entries {
		if en.IsDir() || !strings.HasSuffix(en.Name(), ".jsonl") {
			continue
		}
		names = append(names, en.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		if !t.drainFile(ctx, filepath.Join(t.dir, name)) {
			return
		}
	}
}

// drainFile reads complete lines appended to path since the last read and emits
// them. A trailing partial line (bytes after the last newline) is left unread so
// it is re-read once its newline arrives. Returns false only if ctx was
// cancelled mid-send.
func (t *Tailer) drainFile(ctx context.Context, path string) bool {
	name := filepath.Base(path)
	f, err := os.Open(path)
	if err != nil {
		return true
	}
	defer f.Close()
	off := t.offsets[name]
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return true
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return true
	}
	lastNL := bytes.LastIndexByte(data, '\n')
	if lastNL < 0 {
		return true // no complete line yet; keep offset, wait for newline
	}
	t.offsets[name] = off + int64(lastNL) + 1
	for _, line := range bytes.Split(data[:lastNL], []byte{'\n'}) {
		line = bytes.TrimRight(line, "\r")
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		ev, uerr := event.Unmarshal(line)
		if uerr != nil {
			atomic.AddInt64(&t.skipped, 1)
			continue
		}
		select {
		case <-ctx.Done():
			return false
		case t.events <- ev:
		}
	}
	return true
}
```

- [ ] **GREEN — koştur ve geçtiğini gör.** (Yarış dedektörüyle: goroutine + fsnotify + kanal.)

  ```
  go test -race ./internal/store/
  ```

  Beklenen (PASS):

  ```
  ok      github.com/BahtiyarB/ccmon/internal/store    1.XXXs
  ```

- [ ] **Commit.**

  ```
  git add internal/store/tailer.go internal/store/tailer_test.go go.mod go.sum
  git commit -m "feat(store): add fsnotify Tail with partial-line buffering" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 5: internal/paths + internal/source — dizin çözümleme ve Source seam'i

**Files:**
- Create: `internal/paths/paths.go`
- Create: `internal/source/source.go`

Bu iki dosya master dosya haritasında issue 002'ye atanmıştır ancak S1–S7 seam'lerinden hiçbiri değildir (`source.Source` saf bir arayüz; `paths` basit env/yol çözümü). Master kuralı gereği (testler yalnız seam'lerde) birim testi YAZILMAZ; doğrulama derleme + `go vet` iledir. `CCMON_DIR` override'ı ve gerçek yol davranışı S5 (emit e2e, issue 003) ve S4'te (serve, issue 006) uçtan uca egzersiz edilir.

- [ ] **Source arayüzünü oluştur.** `internal/source/source.go`:

```go
// Package source defines the harness-agnostic event source boundary. Adapters
// (e.g. internal/source/claudecode) implement Source; the core never imports them.
package source

import (
	"context"

	"github.com/BahtiyarB/ccmon/internal/event"
)

// Source produces a stream of events until ctx is cancelled, at which point the
// returned channel is closed.
type Source interface {
	Events(ctx context.Context) (<-chan event.Event, error)
}
```

- [ ] **paths çözümleyicisini oluştur.** `internal/paths/paths.go`:

```go
// Package paths resolves ccmon's on-disk locations, honoring the CCMON_DIR
// override used by tests.
package paths

import (
	"fmt"
	"os"
	"path/filepath"
)

// DataDir returns ccmon's data root, honoring the CCMON_DIR override, and ensures
// it exists. Default: ~/.ccmon.
func DataDir() (string, error) {
	dir := os.Getenv("CCMON_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home dir: %w", err)
		}
		dir = filepath.Join(home, ".ccmon")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create data dir: %w", err)
	}
	return dir, nil
}

// EventsDir returns the spool directory (DataDir/events) and ensures it exists.
func EventsDir() (string, error) {
	root, err := DataDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "events")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create events dir: %w", err)
	}
	return dir, nil
}

// ServeFile returns the path to the serve advertisement file (DataDir/serve.json).
func ServeFile() (string, error) {
	root, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "serve.json"), nil
}
```

- [ ] **Derleme + vet ile doğrula (seam olmadığından test yok).**

  ```
  go build ./...
  go vet ./...
  ```

  Beklenen (PASS): her iki komut da çıktısız ve exit 0.

- [ ] **Tüm süiti ve biçimi doğrula (issue 001 lefthook geçitleriyle aynı).**

  ```
  go test ./...
  gofmt -l .
  ```

  Beklenen (PASS): `go test ./...` her paket için `ok`; `gofmt -l .` çıktısı BOŞ (biçimlenmemiş dosya yok).

- [ ] **Commit.**

  ```
  git add internal/paths/paths.go internal/source/source.go
  git commit -m "feat(paths,source): add data-dir resolution and Source seam" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

## Kabul Kriterleri Eşlemesi

| # | Kabul kriteri (issue 002) | Karşılayan görev(ler) |
|---|---|---|
| 1 | S3 gidiş-dönüş: yazılan olaylar Tail'den aynı sırayla ve kayıpsız okunur (temp dizin) | **Task 4** (`TestTailReplaysThenStreams` — replay + canlı akış) · destek: **Task 2** (`TestAppendReadAllOrdersByDay`) |
| 2 | Eşzamanlı append (≥4 goroutine × ≥100 olay, ayrı-process simülasyonu): satır karışması yok, toplam sayı doğru | **Task 2** (`TestConcurrentAppendNoInterleaving`, `-race`) |
| 3 | Bozuk satır içeren dosyada Tail kalan olayları verir, sayaç artar | **Task 4** (`TestTailSkipsCorruptLine`) |
| 4 | `Prune` yalnız 7 günden eski dosyaları siler | **Task 3** (`TestPruneRemovesOnlyOldFiles`) |
| 5 | Testler Windows'ta geçer (PowerShell, `go test ./...`) | **Task 1–5** (tüm testler `go test ./...` ile Windows'ta; fsnotify Windows notları §3 doğrulandı) |
| — | Kapsam: `event` şeması + JSONL Marshal/Unmarshal (bilinmeyen alanlar yok sayılır, satır `'\n'` içermez) | **Task 1** (`TestMarshalUnmarshalRoundTrip`, `TestUnmarshalIgnoresUnknownFields`) |
| — | Kapsam (dosya haritası): `internal/paths`, `internal/source` iskeleti | **Task 5** (derleme + `go vet`, master seam kuralı gereği birim testsiz) |
| — | Kapsam: yarım satır newline'a kadar bekletilir | **Task 4** (`TestTailWaitsForCompleteLine`) |
