# Issue 006 — `ccmon serve` (HTTP API + SSE + dürtme) Implementation Plan

> **For agentic workers:** Execute task-by-task with checkbox tracking. Baseline: all existing tests green before starting.

**Goal:** Türetilmiş oturum/görev durumunu yalnız `127.0.0.1` üzerinde yayınlayan HTTP sunucusu: `GET /api/state` (tam durum), `GET /api/events` (SSE, durum değişince `state` olayı), `GET /api/tasks/{id}/output?tail=N` (görev çıktısı), `POST /api/nudge` (yeniden okuma tetikler) ve `GET /` (issue 007'nin dolduracağı panel yer tutucusu). Açılışta bayat `serve.json` temizlenir, yeni yazılır, eski spool dosyaları budanır; düzgün kapanışta `serve.json` silinir.

**Architecture:** `Server` bir `*store.Store` ile isteğe bağlı ekstra `source.Source`'ları sarar; istek anında `store.ReadAll` + `engine.Reduce(events, now)` ile durumu hesaplar (küçük hacim, v1 için yeterli). Canlı yayın için `Run` bir tail döngüsü (`store.Tail` fsnotify + `nudge` + ekstra kaynaklar) çalıştırır; her tetikte durum yeniden hesaplanır ve yalnız `Sessions` değiştiyse SSE hub'ı üzerinden tüm bağlı istemcilere yayılır. `Run` bloklayan tasarımdır: kilitli imzayı korur, ctx iptaline dek servis eder ve dönmeden önce `serve.json`'u siler (böylece kapanış temizliği garanti olur); testler portu `serve.json`'dan okur.

## Interfaces

### Consumes (önceki issue'lardan — master'dan birebir)

```go
// internal/event
type Kind string
const (
	KindSessionStarted  Kind = "session_started"
	KindSessionEnded    Kind = "session_ended"
	KindPromptSubmitted Kind = "prompt_submitted"
	KindTurnEnded       Kind = "turn_ended"
	KindTaskStarted     Kind = "task_started"
	KindTaskEnded       Kind = "task_ended"
	KindNotification    Kind = "notification"
)
type TaskType string
const ( TaskShell TaskType = "shell"; TaskSubagent TaskType = "subagent"; TaskWorkflow TaskType = "workflow" )
type TaskRef struct {
	ID        string     `json:"id"`
	Type      TaskType   `json:"type"`
	Title     string     `json:"title,omitempty"`
	Status    TaskStatus `json:"status,omitempty"`
	OutputRef string     `json:"output_ref,omitempty"`
}
type Event struct {
	V int `json:"v"`; TS time.Time `json:"ts"`; Harness string `json:"harness"`
	SessionID string `json:"session_id"`; Project string `json:"project,omitempty"`
	Kind Kind `json:"kind"`; Task *TaskRef `json:"task,omitempty"`; Raw json.RawMessage `json:"raw,omitempty"`
}

// internal/store
type Store struct{ Dir string }
func New(dir string) *Store
func (s *Store) Append(e event.Event) error
func (s *Store) ReadAll() (events []event.Event, skipped int, err error)
func (s *Store) Tail(ctx context.Context) (*Tailer, error)
func (s *Store) Prune(now time.Time, olderThan time.Duration) error
type Tailer struct{ /* opak */ }
func (t *Tailer) Events() <-chan event.Event
func (t *Tailer) Skipped() int64

// internal/engine
type SessionStatus string
const ( SessionWorking SessionStatus = "working"; SessionWaitingInput SessionStatus = "waiting_input"
	SessionIdle SessionStatus = "idle"; SessionStale SessionStatus = "stale"; SessionEnded SessionStatus = "ended" )
type Task struct {
	ID string `json:"id"`; SessionID string `json:"session_id"`; Type event.TaskType `json:"type"`
	Title string `json:"title"`; Status TaskState `json:"status"`; StartedAt time.Time `json:"started_at"`
	EndedAt time.Time `json:"ended_at,omitzero"`; OutputRef string `json:"output_ref,omitempty"`
}
type Session struct {
	ID string `json:"id"`; Harness string `json:"harness"`; Project string `json:"project"`; Title string `json:"title"`
	Status SessionStatus `json:"status"`; LastActivity time.Time `json:"last_activity"`; Tasks []Task `json:"tasks"`
}
type State struct { Sessions []Session `json:"sessions"`; GeneratedAt time.Time `json:"generated_at"` }
func Reduce(events []event.Event, now time.Time) State

// internal/source
type Source interface { Events(ctx context.Context) (<-chan event.Event, error) }

// internal/paths
func EventsDir() (string, error) // DataDir()/events
func ServeFile() (string, error) // DataDir()/serve.json
```

### Produces (sonraki issue'ların dayandığı — master'dan birebir)

```go
// internal/api
type ServeInfo struct {
	Port int `json:"port"`
	PID  int `json:"pid"`
}
type Server struct{ /* plan 006 */ }
func NewServer(st *store.Store, extra []source.Source) *Server
func (s *Server) Run(ctx context.Context, port int) (actualPort int, err error)
// Uçlar: GET /api/state · GET /api/events (SSE, event:"state") · GET /api/tasks/{id}/output?tail=N · POST /api/nudge (204) · GET /
// Açılış: bayat serve.json temizle (ölü PID), yeni serve.json yaz, store.Prune(7*24h); kapanış: serve.json sil

// cmd/ccmon
func runServe(args []string) error // --port <int> (vars 0=otomatik)
```

**Not (issue 007 için):** Bu planda `GET /` sade bir metin yer tutucu döner; issue 007 `handleRoot`'u gömülü panele (`web/embed.go`) çevirecektir. `NewServer` imzasına panel parametresi eklenmez (kilitli); 007 `server.go`'daki `handleRoot`'u değiştirir.

---

### Task 1: Paket iskeleti + `GET /api/state`

**Files**
- Create: `internal/api/server.go`
- Test: `internal/api/server_test.go`

Bu görev `NewServer`, `Server` gövdesi, istek-anı durum hesaplama (`computeState`), `/api/state` ve `/` yer tutucusunu kurar. Durum `store.ReadAll` + `engine.Reduce` ile hesaplanır; testte `now` sabitlenir, fixture olayları `session_started`+`session_ended` olduğundan türetilen durum (`ended`) `now`'dan bağımsızdır.

- [ ] **1.1 — Failing test yaz.** `internal/api/server_test.go` dosyasını oluştur:

```go
package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/store"
)

var testNow = time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)

// newTestServer wires a Server over a fresh temp spool and points CCMON_DIR at it.
func newTestServer(t *testing.T, events ...event.Event) *Server {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CCMON_DIR", dir)
	eventsDir := filepath.Join(dir, "events")
	if err := os.MkdirAll(eventsDir, 0o755); err != nil {
		t.Fatalf("mkdir events: %v", err)
	}
	st := store.New(eventsDir)
	for _, e := range events {
		if err := st.Append(e); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	return NewServer(st, nil)
}

func getBody(t *testing.T, url string) (string, int) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("get %s: %v", url, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(data), resp.StatusCode
}

func TestStateEndpoint(t *testing.T) {
	start := testNow.Add(-2 * time.Minute)
	end := testNow.Add(-1 * time.Minute)
	s := newTestServer(t,
		event.Event{V: 1, TS: start, Harness: "claude-code", SessionID: "sess-1", Project: "proj-a", Kind: event.KindSessionStarted},
		event.Event{V: 1, TS: end, Harness: "claude-code", SessionID: "sess-1", Project: "proj-a", Kind: event.KindSessionEnded},
	)
	s.now = func() time.Time { return testNow }

	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/state")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content-type = %q, want application/json", ct)
	}
	var got engine.State
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Sessions) != 1 {
		t.Fatalf("sessions = %d, want 1", len(got.Sessions))
	}
	sess := got.Sessions[0]
	if sess.ID != "sess-1" {
		t.Errorf("id = %q, want sess-1", sess.ID)
	}
	if sess.Status != engine.SessionEnded {
		t.Errorf("status = %q, want %q", sess.Status, engine.SessionEnded)
	}
	if sess.Project != "proj-a" {
		t.Errorf("project = %q, want proj-a", sess.Project)
	}
	if !sess.LastActivity.Equal(end) {
		t.Errorf("last_activity = %v, want %v", sess.LastActivity, end)
	}
}
```

- [ ] **1.2 — Testi çalıştır, derleme hatasıyla RED gör.**
  - Komut: `go test ./internal/api/`
  - Beklenen: `# github.com/BahtiyarB/ccmon/internal/api [build failed]` ve `undefined: NewServer` / `s.routes undefined` benzeri satırlar; sonda `FAIL github.com/BahtiyarB/ccmon/internal/api [build failed]`.

- [ ] **1.3 — Minimal implementasyon.** `internal/api/server.go` dosyasını oluştur:

```go
package api

import (
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/source"
	"github.com/BahtiyarB/ccmon/internal/store"
)

// ServeInfo is the JSON content of ~/.ccmon/serve.json.
type ServeInfo struct {
	Port int `json:"port"`
	PID  int `json:"pid"`
}

// Server serves the derived state over a loopback-only HTTP API.
type Server struct {
	store *store.Store
	extra []source.Source
	now   func() time.Time

	mu          sync.Mutex
	extraEvents []event.Event
}

// NewServer builds a server over the given store and optional extra sources.
func NewServer(st *store.Store, extra []source.Source) *Server {
	return &Server{
		store: st,
		extra: extra,
		now:   time.Now,
	}
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("GET /", s.handleRoot)
	return mux
}

// computeState derives the full state on demand from the spool plus any
// accumulated events from extra sources.
func (s *Server) computeState(now time.Time) engine.State {
	events, _, err := s.store.ReadAll()
	if err != nil {
		events = nil
	}
	s.mu.Lock()
	if len(s.extraEvents) > 0 {
		events = append(events, s.extraEvents...)
	}
	s.mu.Unlock()
	return engine.Reduce(events, now)
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.computeState(s.now()))
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "ccmon serve is running. The web panel is served here (issue 007).\n")
}
```

- [ ] **1.4 — Testi çalıştır, PASS gör.**
  - Komut: `go test ./internal/api/`
  - Beklenen: `ok  	github.com/BahtiyarB/ccmon/internal/api  0.0XXs`.

- [ ] **1.5 — Commit.**
  - `git add internal/api/server.go internal/api/server_test.go`
  - `git commit -m "feat(api): add serve scaffold and /api/state endpoint" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"`

---

### Task 2: `GET /api/tasks/{id}/output?tail=N`

**Files**
- Modify: `internal/api/server.go`
- Test: `internal/api/server_test.go`

Var olan görevin `output_ref` dosyasından son N satırı döner. Bilinmeyen id → 404; `output_ref`siz görev → 200 boş; dosya yoksa/okunamıyorsa → 200 boş (dayanıklılık). `tail` yoksa/geçersizse varsayılan 200. Go 1.22 `ServeMux` `{id}` deseni ve `r.PathValue("id")` kullanılır.

- [ ] **2.1 — Failing test ekle.** `internal/api/server_test.go` sonuna ekle:

```go
func TestTaskOutputEndpoint(t *testing.T) {
	outFile := filepath.Join(t.TempDir(), "t1.output")
	if err := os.WriteFile(outFile, []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatalf("write output: %v", err)
	}
	base := testNow.Add(-time.Minute)
	s := newTestServer(t,
		event.Event{V: 1, TS: base, Harness: "claude-code", SessionID: "sess-1", Kind: event.KindSessionStarted},
		event.Event{V: 1, TS: base.Add(time.Second), Harness: "claude-code", SessionID: "sess-1",
			Kind: event.KindTaskStarted,
			Task: &event.TaskRef{ID: "t1", Type: event.TaskShell, Title: "echo hi", OutputRef: outFile}},
		event.Event{V: 1, TS: base.Add(2 * time.Second), Harness: "claude-code", SessionID: "sess-1",
			Kind: event.KindTaskStarted,
			Task: &event.TaskRef{ID: "t2", Type: event.TaskShell, Title: "no output"}},
	)
	s.now = func() time.Time { return testNow }

	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	// existing output file, last 2 lines
	body, code := getBody(t, ts.URL+"/api/tasks/t1/output?tail=2")
	if code != http.StatusOK {
		t.Fatalf("t1 status = %d, want 200", code)
	}
	if body != "line2\nline3" {
		t.Errorf("t1 body = %q, want %q", body, "line2\nline3")
	}

	// unknown id -> 404
	if _, code := getBody(t, ts.URL+"/api/tasks/does-not-exist/output"); code != http.StatusNotFound {
		t.Errorf("missing id status = %d, want 404", code)
	}

	// task without output_ref -> 200 empty
	body, code = getBody(t, ts.URL+"/api/tasks/t2/output")
	if code != http.StatusOK {
		t.Fatalf("t2 status = %d, want 200", code)
	}
	if body != "" {
		t.Errorf("t2 body = %q, want empty", body)
	}
}
```

- [ ] **2.2 — Testi çalıştır, RED gör.**
  - Komut: `go test ./internal/api/ -run TestTaskOutputEndpoint`
  - Beklenen: derleme hatası `s.handleTaskOutput undefined` (rota henüz yok) veya 404 yerine mismatch; `FAIL github.com/BahtiyarB/ccmon/internal/api [build failed]`.

- [ ] **2.3 — Rota kaydını ekle.** `server.go` içindeki `routes()` gövdesini şu hale getir:

```go
func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("GET /api/tasks/{id}/output", s.handleTaskOutput)
	mux.HandleFunc("GET /", s.handleRoot)
	return mux
}
```

- [ ] **2.4 — Handler ve yardımcıları ekle.** `server.go` sonuna ekle:

```go
func (s *Server) handleTaskOutput(w http.ResponseWriter, r *http.Request) {
	task, found := findTask(s.computeState(s.now()), r.PathValue("id"))
	if !found {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if task.OutputRef == "" {
		return
	}
	data, err := os.ReadFile(task.OutputRef)
	if err != nil {
		return // missing or unreadable output file -> 200 empty
	}
	_, _ = w.Write(lastLines(data, parseTail(r.URL.Query().Get("tail"))))
}

func findTask(st engine.State, id string) (engine.Task, bool) {
	for _, sess := range st.Sessions {
		for _, task := range sess.Tasks {
			if task.ID == id {
				return task, true
			}
		}
	}
	return engine.Task{}, false
}

const defaultTail = 200

func parseTail(raw string) int {
	if raw == "" {
		return defaultTail
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return defaultTail
	}
	return n
}

func lastLines(data []byte, n int) []byte {
	trimmed := bytes.TrimRight(data, "\n")
	if len(trimmed) == 0 {
		return nil
	}
	lines := bytes.Split(trimmed, []byte("\n"))
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return bytes.Join(lines, []byte("\n"))
}
```

- [ ] **2.5 — Import bloğunu güncelle.** `server.go` import bloğuna `"bytes"`, `"os"`, `"strconv"` ekle (nihai hali):

```go
import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/source"
	"github.com/BahtiyarB/ccmon/internal/store"
)
```

- [ ] **2.6 — Testi çalıştır, PASS gör.**
  - Komut: `go test ./internal/api/`
  - Beklenen: `ok  	github.com/BahtiyarB/ccmon/internal/api  0.0XXs`.

- [ ] **2.7 — Commit.**
  - `git add internal/api/server.go internal/api/server_test.go`
  - `git commit -m "feat(api): add /api/tasks/{id}/output endpoint" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"`

---

### Task 3: SSE `GET /api/events` + `POST /api/nudge` + canlı döngü

**Files**
- Create: `internal/api/sse.go`
- Modify: `internal/api/server.go`
- Test: `internal/api/sse_test.go`

SSE hub'ı tam-durum JSON'unu bağlı istemcilere yayar (her mesaj tam durum olduğundan yavaş istemcide düşürme güvenli). `runLoop` `store.Tail` (fsnotify) + `nudge` + ekstra kaynak olaylarını dinler; her tetikte `recompute` çağrılır, yalnız `Sessions` değişince yayılır (`GeneratedAt` her hesapta değiştiği için karşılaştırmada hariç tutulur). Test SSE istemcisini bağlar, spool'a yeni oturum ekler, `nudge` atar ve güncel `state` olayında yeni oturumu bekler (2 sn son tarih; kabul kriterindeki ≤1 sn/≤200 ms performans hedefini işlevsel olarak kapsar).

- [ ] **3.1 — Failing test yaz.** `internal/api/sse_test.go` dosyasını oluştur:

```go
package api

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
)

func TestSSEStateUpdate(t *testing.T) {
	s := newTestServer(t) // empty spool
	s.now = func() time.Time { return testNow }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.runLoop(ctx)

	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("connect sse: %v", err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type = %q, want text/event-stream", ct)
	}
	reader := bufio.NewReader(resp.Body)

	// initial state event (empty spool -> no sessions)
	first := readSSEEvent(t, reader)
	if !strings.Contains(first, "event: state") {
		t.Fatalf("first event missing state marker: %q", first)
	}

	// append a new session, then nudge to shorten latency
	if err := s.store.Append(event.Event{
		V: 1, TS: testNow, Harness: "claude-code", SessionID: "sess-live",
		Kind: event.KindSessionStarted,
	}); err != nil {
		t.Fatalf("append: %v", err)
	}
	if _, err := http.Post(ts.URL+"/api/nudge", "", nil); err != nil {
		t.Fatalf("nudge: %v", err)
	}

	// next state event must include the new session
	got := readSSEEvent(t, reader)
	if !strings.Contains(got, "sess-live") {
		t.Fatalf("update event missing new session: %q", got)
	}
}

// readSSEEvent reads one SSE event (up to a blank line) with a 2s deadline.
func readSSEEvent(t *testing.T, r *bufio.Reader) string {
	t.Helper()
	type result struct {
		text string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		var b strings.Builder
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				ch <- result{b.String(), err}
				return
			}
			if line == "\n" {
				ch <- result{b.String(), nil}
				return
			}
			b.WriteString(line)
		}
	}()
	select {
	case res := <-ch:
		if res.err != nil {
			t.Fatalf("read sse: %v", res.err)
		}
		return res.text
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for sse event")
		return ""
	}
}
```

- [ ] **3.2 — Testi çalıştır, RED gör.**
  - Komut: `go test ./internal/api/ -run TestSSEStateUpdate`
  - Beklenen: derleme hatası `s.runLoop undefined` / `s.hub undefined` / `s.nudgeCh undefined`; `FAIL github.com/BahtiyarB/ccmon/internal/api [build failed]`.

- [ ] **3.3 — SSE hub ve handler'ı ekle.** `internal/api/sse.go` dosyasını oluştur:

```go
package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
)

// sseHub fans the latest full-state JSON out to all connected clients.
type sseHub struct {
	mu      sync.Mutex
	clients map[chan []byte]struct{}
}

func newHub() *sseHub {
	return &sseHub{clients: make(map[chan []byte]struct{})}
}

func (h *sseHub) add(ch chan []byte) {
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
}

func (h *sseHub) remove(ch chan []byte) {
	h.mu.Lock()
	if _, ok := h.clients[ch]; ok {
		delete(h.clients, ch)
		close(ch)
	}
	h.mu.Unlock()
}

func (h *sseHub) broadcast(data []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.clients {
		select {
		case ch <- data:
		default: // slow client; it will receive the next full state
		}
	}
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan []byte, 4)
	s.hub.add(ch)
	defer s.hub.remove(ch)

	if initial, err := json.Marshal(s.computeState(s.now())); err == nil {
		writeSSE(w, initial)
		flusher.Flush()
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case data, ok := <-ch:
			if !ok {
				return
			}
			writeSSE(w, data)
			flusher.Flush()
		}
	}
}

func writeSSE(w io.Writer, data []byte) {
	fmt.Fprintf(w, "event: state\ndata: %s\n\n", data)
}
```

- [ ] **3.4 — Server gövdesini büyüt.** `server.go` içindeki `Server` struct'ını ve `NewServer`'ı şu hale getir:

```go
// Server serves the derived state over a loopback-only HTTP API.
type Server struct {
	store   *store.Store
	extra   []source.Source
	now     func() time.Time
	hub     *sseHub
	nudgeCh chan struct{}

	mu          sync.Mutex
	extraEvents []event.Event
	lastKey     []byte
}

// NewServer builds a server over the given store and optional extra sources.
func NewServer(st *store.Store, extra []source.Source) *Server {
	return &Server{
		store:   st,
		extra:   extra,
		now:     time.Now,
		hub:     newHub(),
		nudgeCh: make(chan struct{}, 1),
	}
}
```

- [ ] **3.5 — Nudge handler, recompute ve döngüyü ekle.** `server.go` sonuna ekle:

```go
func (s *Server) handleNudge(w http.ResponseWriter, r *http.Request) {
	select {
	case s.nudgeCh <- struct{}{}:
	default: // a re-read is already pending
	}
	w.WriteHeader(http.StatusNoContent)
}

// recompute derives the current state and broadcasts it only if the session
// set changed (GeneratedAt is excluded so idle recomputes do not spam clients).
func (s *Server) recompute() {
	st := s.computeState(s.now())
	full, err := json.Marshal(st)
	if err != nil {
		return
	}
	key, err := json.Marshal(st.Sessions)
	if err != nil {
		return
	}
	s.mu.Lock()
	changed := !bytes.Equal(key, s.lastKey)
	s.lastKey = key
	s.mu.Unlock()
	if changed {
		s.hub.broadcast(full)
	}
}

// runLoop keeps the broadcast state fresh from the spool tail, nudges, and any
// extra sources until ctx is cancelled.
func (s *Server) runLoop(ctx context.Context) {
	tailer, err := s.store.Tail(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ccmon: tail failed: %v\n", err)
		return
	}
	extraCh := s.fanInExtra(ctx)
	s.recompute()
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-tailer.Events():
			if !ok {
				return
			}
			s.recompute()
		case <-s.nudgeCh:
			s.recompute()
		case e, ok := <-extraCh:
			if !ok {
				extraCh = nil
				continue
			}
			s.mu.Lock()
			s.extraEvents = append(s.extraEvents, e)
			s.mu.Unlock()
			s.recompute()
		}
	}
}

// fanInExtra merges every extra source's channel into one; returns nil when
// there are no extra sources (a nil channel is never selected).
func (s *Server) fanInExtra(ctx context.Context) <-chan event.Event {
	if len(s.extra) == 0 {
		return nil
	}
	out := make(chan event.Event)
	for _, src := range s.extra {
		ch, err := src.Events(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ccmon: source failed: %v\n", err)
			continue
		}
		go func(c <-chan event.Event) {
			for {
				select {
				case <-ctx.Done():
					return
				case e, ok := <-c:
					if !ok {
						return
					}
					select {
					case out <- e:
					case <-ctx.Done():
						return
					}
				}
			}
		}(ch)
	}
	return out
}
```

- [ ] **3.6 — Rota kaydını ve import'ları güncelle.** `routes()`'a SSE ve nudge rotalarını ekle:

```go
func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("GET /api/events", s.handleEvents)
	mux.HandleFunc("GET /api/tasks/{id}/output", s.handleTaskOutput)
	mux.HandleFunc("POST /api/nudge", s.handleNudge)
	mux.HandleFunc("GET /", s.handleRoot)
	return mux
}
```

`server.go` import bloğuna `"context"` ve `"fmt"` ekle (nihai hali):

```go
import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/source"
	"github.com/BahtiyarB/ccmon/internal/store"
)
```

- [ ] **3.7 — Testleri çalıştır, PASS gör.**
  - Komut: `go test ./internal/api/`
  - Beklenen: `ok  	github.com/BahtiyarB/ccmon/internal/api  0.XXs` (SSE testi ~anında geçer).

- [ ] **3.8 — Commit.**
  - `git add internal/api/sse.go internal/api/server.go internal/api/sse_test.go`
  - `git commit -m "feat(api): add SSE /api/events stream and /api/nudge trigger" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"`

---

### Task 4: `Run` yaşam döngüsü — loopback bind + `serve.json` + prune

**Files**
- Modify: `internal/api/server.go`
- Test: `internal/api/server_test.go`

`Run` sırasıyla: bayat `serve.json`'u temizler (PID canlıysa "zaten çalışıyor" hatası, değilse dosyayı siler), `store.Prune(now, 7*24h)` koşar, `127.0.0.1:port` dinleyicisini açar (`port 0` → otomatik), `serve.json`'u (`port`,`pid`) yazar, canlı döngüyü ve HTTP sunucusunu başlatır, ctx iptaline dek bloklar, sonra HTTP'yi kapatır ve `serve.json`'u siler. PID canlılığı Windows'ta `os.FindProcess` başarısı (handle açılırsa canlı), diğer platformlarda `Signal(0)` ile denetlenir; test için `Server.alive` alanı enjekte edilebilir. Loopback-only bağlama `listen(0)` dinleyicisinin `Addr().IP.IsLoopback()` özelliğiyle doğrulanır.

- [ ] **4.1 — Failing test ekle.** `internal/api/server_test.go` sonuna ekle:

```go
func TestListenBindsLoopbackOnly(t *testing.T) {
	ln, err := listen(0)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("addr type = %T, want *net.TCPAddr", ln.Addr())
	}
	if !addr.IP.IsLoopback() {
		t.Errorf("bound IP = %v, want loopback", addr.IP)
	}
}

// waitServeInfo polls serve.json until want(info) holds or the deadline passes.
func waitServeInfo(t *testing.T, path string, want func(ServeInfo) bool) ServeInfo {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if info, err := readServeInfo(path); err == nil && want(info) {
			return info
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("serve.json condition not met at %s", path)
	return ServeInfo{}
}

func TestRunServeJSONLifecycle(t *testing.T) {
	s := newTestServer(t) // sets CCMON_DIR to a fresh temp dir
	s.now = func() time.Time { return testNow }
	servePath, err := paths.ServeFile()
	if err != nil {
		t.Fatalf("serve file: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	type runResult struct {
		port int
		err  error
	}
	done := make(chan runResult, 1)
	go func() {
		p, err := s.Run(ctx, 0)
		done <- runResult{p, err}
	}()

	info := waitServeInfo(t, servePath, func(i ServeInfo) bool { return i.PID == os.Getpid() })
	if info.Port <= 0 {
		t.Errorf("serve.json port = %d, want > 0", info.Port)
	}

	cancel()
	res := <-done
	if res.err != nil {
		t.Fatalf("run returned error: %v", res.err)
	}
	if res.port != info.Port {
		t.Errorf("run port = %d, want %d", res.port, info.Port)
	}
	if _, err := os.Stat(servePath); !os.IsNotExist(err) {
		t.Errorf("serve.json still present after shutdown (stat err = %v)", err)
	}
}

func TestRunCleansStaleServeJSON(t *testing.T) {
	s := newTestServer(t)
	s.now = func() time.Time { return testNow }
	s.alive = func(int) bool { return false } // treat any recorded pid as dead
	servePath, err := paths.ServeFile()
	if err != nil {
		t.Fatalf("serve file: %v", err)
	}
	if err := writeServeInfo(servePath, ServeInfo{Port: 65000, PID: 999999}); err != nil {
		t.Fatalf("seed stale serve.json: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := s.Run(ctx, 0)
		done <- err
	}()

	info := waitServeInfo(t, servePath, func(i ServeInfo) bool { return i.PID == os.Getpid() })
	if info.Port == 65000 {
		t.Errorf("stale serve.json was not replaced (port still 65000)")
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("run returned error: %v", err)
	}
}
```

- [ ] **4.2 — Testi çalıştır, RED gör.**
  - Komut: `go test ./internal/api/ -run "TestListen|TestRun"`
  - Beklenen: derleme hatası `undefined: listen` / `s.Run undefined` / `s.alive undefined` / `undefined: readServeInfo`; `FAIL github.com/BahtiyarB/ccmon/internal/api [build failed]`.

- [ ] **4.3 — `alive` alanını ekle.** `server.go` `Server` struct'ına ve `NewServer`'a ekle (nihai hali):

```go
// Server serves the derived state over a loopback-only HTTP API.
type Server struct {
	store   *store.Store
	extra   []source.Source
	now     func() time.Time
	alive   func(pid int) bool
	hub     *sseHub
	nudgeCh chan struct{}

	mu          sync.Mutex
	extraEvents []event.Event
	lastKey     []byte
}

// NewServer builds a server over the given store and optional extra sources.
func NewServer(st *store.Store, extra []source.Source) *Server {
	return &Server{
		store:   st,
		extra:   extra,
		now:     time.Now,
		alive:   pidAlive,
		hub:     newHub(),
		nudgeCh: make(chan struct{}, 1),
	}
}
```

- [ ] **4.4 — Bind, serve.json ve Run'ı ekle.** `server.go` sonuna ekle:

```go
func listen(port int) (net.Listener, error) {
	return net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
}

func writeServeInfo(path string, info ServeInfo) error {
	data, err := json.Marshal(info)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func readServeInfo(path string) (ServeInfo, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ServeInfo{}, err
	}
	var info ServeInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return ServeInfo{}, err
	}
	return info, nil
}

// cleanupStaleServe removes a serve.json whose process is gone; if a live
// server owns it, it returns an error. A missing file is fine.
func (s *Server) cleanupStaleServe(path string) error {
	info, err := readServeInfo(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return os.Remove(path) // corrupt/unreadable -> treat as stale
	}
	if s.alive(info.PID) {
		return fmt.Errorf("ccmon serve already running (pid %d, port %d)", info.PID, info.Port)
	}
	return os.Remove(path)
}

// pidAlive reports whether a process with the given pid currently exists.
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false // Windows: OpenProcess failed -> gone
	}
	if runtime.GOOS == "windows" {
		_ = p.Release()
		return true
	}
	return p.Signal(syscall.Signal(0)) == nil
}

// Run cleans any stale serve.json, prunes old spool files, binds the loopback
// listener, writes serve.json, serves until ctx is cancelled, then removes
// serve.json. It returns the port it listened on.
func (s *Server) Run(ctx context.Context, port int) (int, error) {
	servePath, err := paths.ServeFile()
	if err != nil {
		return 0, fmt.Errorf("resolve serve file: %w", err)
	}
	if err := s.cleanupStaleServe(servePath); err != nil {
		return 0, err
	}
	if err := s.store.Prune(s.now(), 7*24*time.Hour); err != nil {
		fmt.Fprintf(os.Stderr, "ccmon: prune failed: %v\n", err)
	}
	ln, err := listen(port)
	if err != nil {
		return 0, fmt.Errorf("listen: %w", err)
	}
	actualPort := ln.Addr().(*net.TCPAddr).Port
	if err := writeServeInfo(servePath, ServeInfo{Port: actualPort, PID: os.Getpid()}); err != nil {
		_ = ln.Close()
		return actualPort, fmt.Errorf("write serve file: %w", err)
	}
	fmt.Fprintf(os.Stdout, "ccmon serve listening on http://127.0.0.1:%d\n", actualPort)

	loopCtx, loopCancel := context.WithCancel(ctx)
	go s.runLoop(loopCtx)

	httpSrv := &http.Server{Handler: s.routes()}
	serveErr := make(chan error, 1)
	go func() { serveErr <- httpSrv.Serve(ln) }()

	var runErr error
	select {
	case <-ctx.Done():
	case err := <-serveErr:
		if err != nil && err != http.ErrServerClosed {
			runErr = err
		}
	}

	loopCancel()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	_ = os.Remove(servePath)
	return actualPort, runErr
}
```

- [ ] **4.5 — Import'ları güncelle.** `server.go` import bloğuna `"net"`, `"runtime"`, `"syscall"` ve `internal/paths`'i ekle (nihai hali):

```go
import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/paths"
	"github.com/BahtiyarB/ccmon/internal/source"
	"github.com/BahtiyarB/ccmon/internal/store"
)
```

`server_test.go` import bloğuna `"context"`, `"net"` ve `internal/paths`'i ekle (nihai hali):

```go
import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/paths"
	"github.com/BahtiyarB/ccmon/internal/store"
)
```

- [ ] **4.6 — Testleri çalıştır, PASS gör.**
  - Komut: `go test ./internal/api/`
  - Beklenen: `ok  	github.com/BahtiyarB/ccmon/internal/api  0.XXs`.

- [ ] **4.7 — Commit.**
  - `git add internal/api/server.go internal/api/server_test.go`
  - `git commit -m "feat(api): add serve lifecycle with loopback bind and serve.json" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"`

---

### Task 5: `ccmon serve` alt komut kablolaması

**Files**
- Modify: `cmd/ccmon/main.go`

Bu görev CLI girişini bağlar; spec §9 seam listesinde `serve` uçtan-uca testi yoktur (S5 yalnız `emit` içindir), bu yüzden bu tutkal kod birim testiyle değil, derleme + `go vet` + isteğe bağlı elle duman testiyle doğrulanır. `main.go` iskeleti issue 001'de oluşturulmuştur ve `os.Args[1]` switch'i `serve` → `runServe` yönlendirir; burada `runServe` gövdesi doldurulur.

- [ ] **5.1 — RED: serve komutunun eksik olduğunu gör.** `cmd/ccmon/main.go` içinde `runServe` bir stub'sa (ör. "not implemented" döner) veya switch `serve`'ü bağlamıyorsa, derleme/çalışma bunu gösterir.
  - Komut: `go build ./...`
  - Beklenen: `runServe` henüz `internal/api`'yi kullanmıyorsa build geçer ama komut işlevsizdir; bu görev sonunda işlevsel olur. (Bir stub varsa onu değiştir.)

- [ ] **5.2 — `runServe`'ü uygula.** `cmd/ccmon/main.go` içindeki `runServe` fonksiyonunu tam gövdeyle değiştir (yoksa ekle) ve `os.Args[1]` switch'inde `"serve"` durumunun `runServe(os.Args[2:])` çağırdığından emin ol:

```go
func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	port := fs.Int("port", 0, "TCP port to listen on (0 = choose automatically)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	eventsDir, err := paths.EventsDir()
	if err != nil {
		return err
	}
	st := store.New(eventsDir)
	srv := api.NewServer(st, nil)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if _, err := srv.Run(ctx, *port); err != nil {
		return err
	}
	return nil
}
```

- [ ] **5.3 — `main.go` import'larını doğrula/ekle.** `runServe` şu import'ları gerektirir; `cmd/ccmon/main.go` import bloğunda eksik olanları ekle:

```go
import (
	"context"
	"flag"
	"os"
	"os/signal"
	"syscall"

	"github.com/BahtiyarB/ccmon/internal/api"
	"github.com/BahtiyarB/ccmon/internal/paths"
	"github.com/BahtiyarB/ccmon/internal/store"
	// ... 001/003/005 tarafından eklenen mevcut import'lar korunur
)
```

- [ ] **5.4 — Derleme, vet ve tüm testler.**
  - Komut: `go build ./...`
  - Beklenen: hatasız (çıktı yok).
  - Komut: `go vet ./...`
  - Beklenen: hatasız (çıktı yok).
  - Komut: `go test ./...`
  - Beklenen: tüm paketler `ok`; hiçbiri `FAIL` değil.

- [ ] **5.5 — İsteğe bağlı elle duman testi (birim test değil).** PowerShell'de:
  - `go run ./cmd/ccmon serve --port 0` çalıştır; stdout'ta `ccmon serve listening on http://127.0.0.1:PORT` satırını gör.
  - Ayrı bir pencerede `Invoke-WebRequest "http://127.0.0.1:PORT/api/state"` → 200 + JSON.
  - `~/.ccmon/serve.json` içeriğini kontrol et (`port`,`pid`).
  - İlk pencerede `Ctrl+C` → süreç durur, `serve.json` silinir (`Test-Path $HOME\.ccmon\serve.json` → `False`).

- [ ] **5.6 — Commit.**
  - `git add cmd/ccmon/main.go`
  - `git commit -m "feat(cmd): wire ccmon serve subcommand" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"`

---

## Kabul Kriterleri Eşlemesi

| Kabul kriteri (issue 006) | Görev | Test / doğrulama |
|---|---|---|
| S4 `httptest`: `/api/state` fixture spool'dan beklenen JSON'u döner | Task 1 | `TestStateEndpoint` |
| SSE: yeni olay eklenince ≤1 sn güncel `state`; nudge sonrası ≤200 ms | Task 3 | `TestSSEStateUpdate` (append + nudge → yeni oturum) |
| `/tasks/{id}/output`: var olan dosyada son N satır; olmayan id → 404; output_ref'siz görev → 200 boş | Task 2 | `TestTaskOutputEndpoint` |
| serve.json yaşam döngüsü: açılışta doğru içerik, SIGINT/SIGTERM'de silinir; bayat dosya açılışta temizlenir | Task 4 (+ Task 5 sinyal kablolaması) | `TestRunServeJSONLifecycle`, `TestRunCleansStaleServeJSON` |
| 127.0.0.1 dışına bağlanmadığı doğrulanır | Task 4 | `TestListenBindsLoopbackOnly` |
| Kapsam: `ccmon serve [--port 0]` otomatik port | Task 5 | `go build`/`go vet` + elle duman testi (5.5) |
| Kapsam: `GET /` gömülü panel ucu (yer tutucu; 007 doldurur) | Task 1 | `handleRoot` (200 metin yanıtı) |
