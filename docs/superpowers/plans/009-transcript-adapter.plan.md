# Issue 009 — Transcript okuyucu (ikincil kaynak) Implementation Plan

> **For agentic workers:** Execute task-by-task with checkbox tracking. Baseline: all existing tests green before starting.

**Goal:** Hook kurulmadan önce başlamış Claude Code oturumlarını `~/.claude/projects/*/*.jsonl` transcript dosyalarından keşfetmek ve mevcut oturumların başlık/model bilgisini zenginleştirmek. Kaynak `source.Source` arayüzünü uygular; ürettiği sentetik olaylar **spool'a yazılmaz**, yalnız engine'e beslenir. v1'de görev türetme yoktur — sadece keşif + zenginleştirme.

**Architecture:** `TranscriptSource.Events(ctx)` proje dizinlerini `filepath.Glob` ile tarar; her `.jsonl` dosyasını satır satır okuyup (bir dosyadan) en fazla iki sentetik olay üretir: keşif için `session_started` (harness, session_id, project=cwd, raw={source,model}) ve başlık zenginleştirmesi için `prompt_submitted` (ilk kullanıcı mesajı → raw.prompt). Engine'deki mevcut kurallar ("ilk `prompt_submitted` başlığı belirler", "`session_started` mevcut oturuma gelirse yalnız LastActivity güncellenir") sayesinde hook verisi transcript'e karşı **doğal olarak kazanır**: serve/tui hook olaylarını transcript zenginleştirmesinden önce reduce eder, böylece hook'un `prompt_submitted`'ı ilk sırada kalır.

**Tasarım notları (bağlayıcı kararlar):**
- **Zaman kaynağı:** Sentetik olayların `TS` alanı transcript satırlarının `timestamp` alanından türetilir (asla `time.Now()`). `session_started.TS` = ilk zaman damgalı satır; `prompt_submitted.TS` = son zaman damgalı satır (recency ⇒ engine `LastActivity` tahmini). Bu, issue'daki "mtime → son aktivite tahmini" niyetini karşılar ama golden testler için **deterministik** (içerikten türetilir, dosya mtime'ına bağlı değil).
- **Dosya-içi dayanıklılık:** Tek bir bozuk/yarım JSON satırı atlanır (tarama sürer). Bir dosya yalnızca hiç oturum çıkarılamıyorsa (session_id yok veya zaman damgası yok) veya okuma hatasında atlanır ve `Skipped()` sayacı artar.
- **Enrichment yönü:** Transcript hiçbir alanı ezmez; engine'e ek olay olarak akar. Hook olayları önce reduce edildiğinden hook başlığı/projesi korunur.

## Interfaces

Bu issue'nun **tükettiği** (önceki issue'lardan) ve **ürettiği** (sonraki issue'ların dayandığı) imzalar — master'dan birebir kopyalanmıştır.

**Consumes:**

```go
// internal/event (issue 002)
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
const (
	KindSessionStarted  Kind = "session_started"
	KindPromptSubmitted Kind = "prompt_submitted"
)

// internal/source (issue 002)
type Source interface {
	Events(ctx context.Context) (<-chan event.Event, error) // ctx iptalinde kanal kapanır
}

// internal/engine (issue 004) — yalnız 009'un entegrasyon testlerinde kullanılır
func Reduce(events []event.Event, now time.Time) State
type Session struct {
	ID           string        `json:"id"`
	Harness      string        `json:"harness"`
	Project      string        `json:"project"`
	Title        string        `json:"title"`
	Status       SessionStatus `json:"status"`
	LastActivity time.Time     `json:"last_activity"`
	Tasks        []Task        `json:"tasks"`
}

// internal/source/claudecode (issue 003, aynı paket) — transcript.go kullanır, yeniden TANIMLAMAZ
const Harness = "claude-code"
```

**Produces:**

```go
// internal/source/claudecode (bu issue)
// Transcript okuyucu (issue 009): source.Source implementasyonu; sentetik olaylar spool'a YAZILMAZ
type TranscriptSource struct{ ProjectsDir string } // varsayılan ~/.claude/projects
func (t *TranscriptSource) Events(ctx context.Context) (<-chan event.Event, error)
```

> **Not:** Master'ın kilitli genel yüzeyi (`ProjectsDir` alanı + `Events` metodu) birebir korunur. Dayanıklılık sayacı için eklenen **dışa aktarılmayan** `skipped int64` alanı ve `Skipped() int64` erişimci `store.Tailer.Skipped()` ile simetriktir; kilitli imzaları değiştirmez.

---

### Ön Koşul (Baseline)

- [ ] Çalışma dizini worktree kökü olsun; mevcut paketler derlensin ve testler yeşil olsun:
  ```powershell
  go build ./... ; go test ./...
  ```
  Beklenen: `ok` (mevcut issue'lar 001–004 tamamlanmış). Eğer `internal/source/claudecode` paketinde `hook.go` (issue 003) `Harness` sabitini tanımlıyorsa, bu plan onu **kullanır**, yeniden tanımlamaz.

---

### Task 1: Oturum keşfi — `session_started` üretimi (S7 golden)

`TranscriptSource` iskeleti + tek dosyadan tek `session_started` olayı. Kullanıcı metni içermeyen bir fixture ile çıktı tam olarak bir olaydır (başlık zenginleştirmesi Task 2'de eklenir).

**Files:**
- Create: `internal/source/claudecode/transcript.go`
- Create (test): `internal/source/claudecode/transcript_test.go`
- Create (fixture): `internal/source/claudecode/testdata/transcripts/discovery/D--Proj-Alpha/sess-alpha.jsonl`

Adımlar:

- [ ] **Fixture oluştur.** `internal/source/claudecode/testdata/transcripts/discovery/D--Proj-Alpha/sess-alpha.jsonl` (gerçek transcript satır biçimlerinden türetilmiş; kullanıcı metni yok → yalnız keşif):
  ```jsonl
  {"type":"queue-operation","sessionId":"sess-alpha-0001","timestamp":"2026-07-10T08:00:00.000Z","operation":"queued"}
  {"type":"assistant","sessionId":"sess-alpha-0001","cwd":"D:\\AI\\Projects\\Alpha","timestamp":"2026-07-10T08:00:05.000Z","message":{"role":"assistant","model":"claude-fable-5","content":[{"type":"text","text":"Starting"}]},"uuid":"a1","version":"2.1.201"}
  ```

- [ ] **Failing test yaz.** `internal/source/claudecode/transcript_test.go` (harici test paketi — yalnız public seam'ler test edilir):
  ```go
  package claudecode_test

  import (
  	"context"
  	"encoding/json"
  	"path/filepath"
  	"testing"
  	"time"

  	"github.com/BahtiyarB/ccmon/internal/event"
  	claudecode "github.com/BahtiyarB/ccmon/internal/source/claudecode"
  )

  // collect drains a TranscriptSource's channel to a slice.
  func collect(t *testing.T, src *claudecode.TranscriptSource) []event.Event {
  	t.Helper()
  	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
  	defer cancel()
  	ch, err := src.Events(ctx)
  	if err != nil {
  		t.Fatalf("Events: %v", err)
  	}
  	var got []event.Event
  	for e := range ch {
  		got = append(got, e)
  	}
  	return got
  }

  // rawMap unmarshals an event's Raw field into a string map.
  func rawMap(t *testing.T, raw json.RawMessage) map[string]string {
  	t.Helper()
  	m := map[string]string{}
  	if err := json.Unmarshal(raw, &m); err != nil {
  		t.Fatalf("raw not a string object: %v (%s)", err, raw)
  	}
  	return m
  }

  func TestTranscriptSource_Discovers(t *testing.T) {
  	src := &claudecode.TranscriptSource{ProjectsDir: filepath.Join("testdata", "transcripts", "discovery")}
  	got := collect(t, src)

  	if len(got) != 1 {
  		t.Fatalf("want 1 event, got %d: %+v", len(got), got)
  	}
  	e := got[0]
  	if e.Kind != event.KindSessionStarted {
  		t.Errorf("kind = %q, want %q", e.Kind, event.KindSessionStarted)
  	}
  	if e.SessionID != "sess-alpha-0001" {
  		t.Errorf("session_id = %q, want sess-alpha-0001", e.SessionID)
  	}
  	if e.Harness != claudecode.Harness {
  		t.Errorf("harness = %q, want %q", e.Harness, claudecode.Harness)
  	}
  	if e.Project != `D:\AI\Projects\Alpha` {
  		t.Errorf("project = %q, want D:\\AI\\Projects\\Alpha", e.Project)
  	}
  	wantTS := time.Date(2026, 7, 10, 8, 0, 0, 0, time.UTC)
  	if !e.TS.Equal(wantTS) {
  		t.Errorf("ts = %v, want %v", e.TS, wantTS)
  	}
  	m := rawMap(t, e.Raw)
  	if m["source"] != "transcript" {
  		t.Errorf("raw.source = %q, want transcript", m["source"])
  	}
  	if m["model"] != "claude-fable-5" {
  		t.Errorf("raw.model = %q, want claude-fable-5", m["model"])
  	}
  }
  ```

- [ ] **Testi çalıştır (RED).**
  ```powershell
  go test ./internal/source/claudecode/ -run TestTranscriptSource_Discovers -v
  ```
  Beklenen: derleme hatası — `transcript.go` henüz yok:
  ```
  # github.com/BahtiyarB/ccmon/internal/source/claudecode_test [build failed]
  .\transcript_test.go:..: undefined: claudecode.TranscriptSource
  FAIL	github.com/BahtiyarB/ccmon/internal/source/claudecode [build failed]
  ```
  (Satır numarası ortama göre değişir; sinyal `undefined: claudecode.TranscriptSource`.)

- [ ] **Minimal implementasyon.** `internal/source/claudecode/transcript.go` (tam dosya):
  ```go
  package claudecode

  import (
  	"bufio"
  	"bytes"
  	"context"
  	"encoding/json"
  	"fmt"
  	"os"
  	"path/filepath"
  	"sort"
  	"time"

  	"github.com/BahtiyarB/ccmon/internal/event"
  	"github.com/BahtiyarB/ccmon/internal/source"
  )

  // Compile-time check: *TranscriptSource satisfies source.Source.
  var _ source.Source = (*TranscriptSource)(nil)

  // TranscriptSource reads Claude Code transcript JSONL files as a secondary,
  // best-effort source: it discovers sessions and enriches titles/models.
  // Synthetic events it produces are never written back to the spool.
  type TranscriptSource struct {
  	ProjectsDir string // default resolved to ~/.claude/projects in Events
  }

  // transcriptLine is the subset of a transcript JSONL record ccmon reads.
  // Unknown fields are ignored.
  type transcriptLine struct {
  	Type      string        `json:"type"`
  	SessionID string        `json:"sessionId"`
  	CWD       string        `json:"cwd"`
  	Timestamp string        `json:"timestamp"`
  	Message   transcriptMsg `json:"message"`
  }

  type transcriptMsg struct {
  	Model   string          `json:"model"`
  	Content json.RawMessage `json:"content"`
  }

  // Events implements source.Source: it scans <ProjectsDir>/*/*.jsonl and emits
  // synthetic events on the returned channel. The channel closes when scanning
  // finishes or ctx is cancelled.
  func (t *TranscriptSource) Events(ctx context.Context) (<-chan event.Event, error) {
  	matches, err := filepath.Glob(filepath.Join(t.ProjectsDir, "*", "*.jsonl"))
  	if err != nil {
  		return nil, fmt.Errorf("glob transcripts: %w", err)
  	}
  	sort.Strings(matches)

  	out := make(chan event.Event)
  	go func() {
  		defer close(out)
  		for _, path := range matches {
  			evs, perr := parseTranscriptFile(path)
  			if perr != nil {
  				continue
  			}
  			for _, e := range evs {
  				select {
  				case out <- e:
  				case <-ctx.Done():
  					return
  				}
  			}
  		}
  	}()
  	return out, nil
  }

  // parseTranscriptFile reads one transcript file and returns its synthetic
  // events. It returns an error when no session can be identified.
  func parseTranscriptFile(path string) ([]event.Event, error) {
  	data, err := os.ReadFile(path)
  	if err != nil {
  		return nil, fmt.Errorf("read transcript %s: %w", path, err)
  	}

  	var (
  		sessionID string
  		project   string
  		model     string
  		startTS   time.Time
  		haveStart bool
  	)

  	sc := bufio.NewScanner(bytes.NewReader(data))
  	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024) // tolerate large tool_result lines
  	for sc.Scan() {
  		line := bytes.TrimSpace(sc.Bytes())
  		if len(line) == 0 {
  			continue
  		}
  		var rec transcriptLine
  		if err := json.Unmarshal(line, &rec); err != nil {
  			return nil, fmt.Errorf("transcript %s: %w", path, err)
  		}
  		if sessionID == "" && rec.SessionID != "" {
  			sessionID = rec.SessionID
  		}
  		if project == "" && rec.CWD != "" {
  			project = rec.CWD
  		}
  		if ts, ok := parseTS(rec.Timestamp); ok && !haveStart {
  			startTS = ts
  			haveStart = true
  		}
  		if rec.Type == "assistant" && model == "" {
  			model = rec.Message.Model
  		}
  	}
  	if err := sc.Err(); err != nil {
  		return nil, fmt.Errorf("scan transcript %s: %w", path, err)
  	}
  	if sessionID == "" || !haveStart {
  		return nil, fmt.Errorf("transcript %s: no identifiable session", path)
  	}

  	sessRaw, err := json.Marshal(map[string]string{"source": "transcript", "model": model})
  	if err != nil {
  		return nil, fmt.Errorf("marshal session raw: %w", err)
  	}
  	return []event.Event{{
  		V:         1,
  		TS:        startTS,
  		Harness:   Harness,
  		SessionID: sessionID,
  		Project:   project,
  		Kind:      event.KindSessionStarted,
  		Raw:       sessRaw,
  	}}, nil
  }

  // parseTS parses an RFC3339 transcript timestamp into UTC.
  func parseTS(s string) (time.Time, bool) {
  	if s == "" {
  		return time.Time{}, false
  	}
  	ts, err := time.Parse(time.RFC3339, s)
  	if err != nil {
  		return time.Time{}, false
  	}
  	return ts.UTC(), true
  }
  ```

- [ ] **Testi çalıştır (GREEN).**
  ```powershell
  go test ./internal/source/claudecode/ -run TestTranscriptSource_Discovers -v
  ```
  Beklenen:
  ```
  --- PASS: TestTranscriptSource_Discovers (0.00s)
  PASS
  ok  	github.com/BahtiyarB/ccmon/internal/source/claudecode	0.0..s
  ```

- [ ] **Commit.**
  ```powershell
  git add internal/source/claudecode/transcript.go internal/source/claudecode/transcript_test.go internal/source/claudecode/testdata/transcripts/discovery
  git commit -m "feat(claudecode): discover sessions from transcript files" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 2: Başlık/model zenginleştirmesi — `prompt_submitted` + hook önceliği

Kullanıcı mesajı içeren dosyalar için ikinci sentetik olay (`prompt_submitted`, `TS`=son aktivite) üretilir; ayrıca engine üzerinden "hook verisi kazanır" davranışı doğrulanır.

**Files:**
- Modify: `internal/source/claudecode/transcript.go`
- Modify (test): `internal/source/claudecode/transcript_test.go`
- Create (fixture): `internal/source/claudecode/testdata/transcripts/enrich/D--Proj-Beta/sess-beta.jsonl`

Adımlar:

- [ ] **Fixture oluştur.** `internal/source/claudecode/testdata/transcripts/enrich/D--Proj-Beta/sess-beta.jsonl` (string-form ilk prompt + araç-sonucu list-form user satırı gürültüsü):
  ```jsonl
  {"type":"user","sessionId":"sess-beta-0002","cwd":"D:\\AI\\Projects\\Beta","timestamp":"2026-07-11T09:00:00.000Z","message":{"role":"user","content":"Add pagination to the users endpoint"},"uuid":"u1","version":"2.1.201"}
  {"type":"assistant","sessionId":"sess-beta-0002","cwd":"D:\\AI\\Projects\\Beta","timestamp":"2026-07-11T09:00:04.000Z","message":{"role":"assistant","model":"claude-opus-4-8","content":[{"type":"text","text":"On it"}]},"uuid":"a1"}
  {"type":"user","sessionId":"sess-beta-0002","cwd":"D:\\AI\\Projects\\Beta","timestamp":"2026-07-11T09:03:00.000Z","message":{"role":"user","content":[{"tool_use_id":"tu1","type":"tool_result","content":"ok"}]},"uuid":"u2"}
  ```

- [ ] **Failing test yaz.** `transcript_test.go` içine iki fonksiyon ekle. Önce import bloğuna engine ekle:
  ```go
  	"github.com/BahtiyarB/ccmon/internal/engine"
  ```
  Sonra fonksiyonları ekle:
  ```go
  // findSession returns the session with the given id or fails the test.
  func findSession(t *testing.T, st engine.State, id string) engine.Session {
  	t.Helper()
  	for _, s := range st.Sessions {
  		if s.ID == id {
  			return s
  		}
  	}
  	t.Fatalf("session %q not found (%d sessions in state)", id, len(st.Sessions))
  	return engine.Session{}
  }

  func TestTranscriptSource_EnrichesTitle(t *testing.T) {
  	src := &claudecode.TranscriptSource{ProjectsDir: filepath.Join("testdata", "transcripts", "enrich")}
  	got := collect(t, src)

  	if len(got) != 2 {
  		t.Fatalf("want 2 events (session_started + prompt_submitted), got %d: %+v", len(got), got)
  	}
  	if got[0].Kind != event.KindSessionStarted {
  		t.Errorf("event[0] kind = %q, want session_started", got[0].Kind)
  	}
  	if m := rawMap(t, got[0].Raw); m["model"] != "claude-opus-4-8" {
  		t.Errorf("raw.model = %q, want claude-opus-4-8", m["model"])
  	}

  	p := got[1]
  	if p.Kind != event.KindPromptSubmitted {
  		t.Fatalf("event[1] kind = %q, want prompt_submitted", p.Kind)
  	}
  	if p.SessionID != "sess-beta-0002" {
  		t.Errorf("prompt session_id = %q, want sess-beta-0002", p.SessionID)
  	}
  	// prompt_submitted carries the last activity timestamp (recency).
  	wantTS := time.Date(2026, 7, 11, 9, 3, 0, 0, time.UTC)
  	if !p.TS.Equal(wantTS) {
  		t.Errorf("prompt ts = %v, want %v (last activity)", p.TS, wantTS)
  	}
  	if m := rawMap(t, p.Raw); m["prompt"] != "Add pagination to the users endpoint" {
  		t.Errorf("raw.prompt = %q, want first user message", m["prompt"])
  	}
  }

  func TestTranscriptEnrichment_HookDataWins(t *testing.T) {
  	src := &claudecode.TranscriptSource{ProjectsDir: filepath.Join("testdata", "transcripts", "enrich")}
  	tx := collect(t, src) // transcript enrichment events for sess-beta-0002

  	start := time.Date(2026, 7, 11, 9, 0, 0, 0, time.UTC)
  	hook := []event.Event{
  		{V: 1, TS: start, Harness: claudecode.Harness, SessionID: "sess-beta-0002",
  			Project: `D:\AI\Projects\Beta`, Kind: event.KindSessionStarted},
  		{V: 1, TS: start.Add(1 * time.Minute), Harness: claudecode.Harness, SessionID: "sess-beta-0002",
  			Project: `D:\AI\Projects\Beta`, Kind: event.KindPromptSubmitted,
  			Raw: json.RawMessage(`{"prompt":"HOOK real prompt"}`)},
  	}
  	// Serve/tui ordering contract: hook events are reduced before transcript enrichment.
  	all := append(append([]event.Event{}, hook...), tx...)
  	st := engine.Reduce(all, start.Add(2*time.Minute))

  	s := findSession(t, st, "sess-beta-0002")
  	if s.Title != "HOOK real prompt" {
  		t.Errorf("title = %q, want hook prompt to win over transcript enrichment", s.Title)
  	}
  	if s.Project != `D:\AI\Projects\Beta` {
  		t.Errorf("project = %q, transcript must not overwrite hook project", s.Project)
  	}
  }
  ```

- [ ] **Testi çalıştır (RED).**
  ```powershell
  go test ./internal/source/claudecode/ -run "TestTranscriptSource_EnrichesTitle|TestTranscriptEnrichment_HookDataWins" -v
  ```
  Beklenen: `TestTranscriptSource_EnrichesTitle` başarısız — mevcut implementasyon yalnız `session_started` üretiyor:
  ```
  --- FAIL: TestTranscriptSource_EnrichesTitle (0.00s)
      transcript_test.go:..: want 2 events (session_started + prompt_submitted), got 1: [...]
  FAIL
  ```
  (`TestTranscriptEnrichment_HookDataWins` bu aşamada geçebilir; sinyal olarak `EnrichesTitle` başarısızlığı yeterlidir.)

- [ ] **Implementasyon.** `transcript.go`'da iki değişiklik. (1) Import bloğuna `strings` ekle:
  ```go
  	"strings"
  ```
  (2) `parseTranscriptFile` fonksiyonunun tamamını aşağıdakiyle değiştir:
  ```go
  // parseTranscriptFile reads one transcript file and returns its synthetic
  // events. It returns an error when no session can be identified.
  func parseTranscriptFile(path string) ([]event.Event, error) {
  	data, err := os.ReadFile(path)
  	if err != nil {
  		return nil, fmt.Errorf("read transcript %s: %w", path, err)
  	}

  	var (
  		sessionID   string
  		project     string
  		model       string
  		firstPrompt string
  		startTS     time.Time
  		lastTS      time.Time
  		haveStart   bool
  	)

  	sc := bufio.NewScanner(bytes.NewReader(data))
  	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024) // tolerate large tool_result lines
  	for sc.Scan() {
  		line := bytes.TrimSpace(sc.Bytes())
  		if len(line) == 0 {
  			continue
  		}
  		var rec transcriptLine
  		if err := json.Unmarshal(line, &rec); err != nil {
  			return nil, fmt.Errorf("transcript %s: %w", path, err)
  		}
  		if sessionID == "" && rec.SessionID != "" {
  			sessionID = rec.SessionID
  		}
  		if project == "" && rec.CWD != "" {
  			project = rec.CWD
  		}
  		if ts, ok := parseTS(rec.Timestamp); ok {
  			if !haveStart {
  				startTS = ts
  				haveStart = true
  			}
  			lastTS = ts
  		}
  		if rec.Type == "assistant" && model == "" {
  			model = rec.Message.Model
  		}
  		if rec.Type == "user" && firstPrompt == "" {
  			if txt := userText(rec.Message.Content); txt != "" {
  				firstPrompt = txt
  			}
  		}
  	}
  	if err := sc.Err(); err != nil {
  		return nil, fmt.Errorf("scan transcript %s: %w", path, err)
  	}
  	if sessionID == "" || !haveStart {
  		return nil, fmt.Errorf("transcript %s: no identifiable session", path)
  	}

  	sessRaw, err := json.Marshal(map[string]string{"source": "transcript", "model": model})
  	if err != nil {
  		return nil, fmt.Errorf("marshal session raw: %w", err)
  	}
  	evs := []event.Event{{
  		V:         1,
  		TS:        startTS,
  		Harness:   Harness,
  		SessionID: sessionID,
  		Project:   project,
  		Kind:      event.KindSessionStarted,
  		Raw:       sessRaw,
  	}}
  	if firstPrompt != "" {
  		promptRaw, err := json.Marshal(map[string]string{"prompt": firstPrompt})
  		if err != nil {
  			return nil, fmt.Errorf("marshal prompt raw: %w", err)
  		}
  		evs = append(evs, event.Event{
  			V:         1,
  			TS:        lastTS, // recency -> drives engine LastActivity
  			Harness:   Harness,
  			SessionID: sessionID,
  			Project:   project,
  			Kind:      event.KindPromptSubmitted,
  			Raw:       promptRaw,
  		})
  	}
  	return evs, nil
  }

  // userText extracts plain text from a transcript user message's content,
  // which may be a JSON string or an array of content blocks. Tool-result
  // arrays (no "text" block) yield an empty string.
  func userText(raw json.RawMessage) string {
  	if len(raw) == 0 {
  		return ""
  	}
  	var s string
  	if err := json.Unmarshal(raw, &s); err == nil {
  		return strings.TrimSpace(s)
  	}
  	var blocks []struct {
  		Type string `json:"type"`
  		Text string `json:"text"`
  	}
  	if err := json.Unmarshal(raw, &blocks); err == nil {
  		var b strings.Builder
  		for _, blk := range blocks {
  			if blk.Type == "text" && blk.Text != "" {
  				if b.Len() > 0 {
  					b.WriteByte(' ')
  				}
  				b.WriteString(blk.Text)
  			}
  		}
  		return strings.TrimSpace(b.String())
  	}
  	return ""
  }
  ```

- [ ] **Testi çalıştır (GREEN).**
  ```powershell
  go test ./internal/source/claudecode/ -run "TestTranscriptSource_EnrichesTitle|TestTranscriptEnrichment_HookDataWins" -v
  ```
  Beklenen:
  ```
  --- PASS: TestTranscriptSource_EnrichesTitle (0.00s)
  --- PASS: TestTranscriptEnrichment_HookDataWins (0.00s)
  PASS
  ok  	github.com/BahtiyarB/ccmon/internal/source/claudecode	0.0..s
  ```

- [ ] **Commit.**
  ```powershell
  git add internal/source/claudecode/transcript.go internal/source/claudecode/transcript_test.go internal/source/claudecode/testdata/transcripts/enrich
  git commit -m "feat(claudecode): enrich session title and model from transcripts" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 3: Dayanıklılık — bozuk dosya atlanır + sayaç; yarım satır tolere edilir

Bozuk bir dosya taramayı düşürmez: atlanır ve `Skipped()` artar. Bir dosyanın sonundaki yarım (kesik) satır o dosyanın geçerli olaylarını düşürmez.

**Files:**
- Modify: `internal/source/claudecode/transcript.go`
- Modify (test): `internal/source/claudecode/transcript_test.go`
- Create (fixture): `internal/source/claudecode/testdata/transcripts/resilient/good/sess-good.jsonl`
- Create (fixture): `internal/source/claudecode/testdata/transcripts/resilient/corrupt/sess-corrupt.jsonl`
- Create (fixture): `internal/source/claudecode/testdata/transcripts/resilient/partial/sess-partial.jsonl`

Adımlar:

- [ ] **Fixture'ları oluştur.**

  `internal/source/claudecode/testdata/transcripts/resilient/good/sess-good.jsonl`:
  ```jsonl
  {"type":"user","sessionId":"sess-good-0003","cwd":"D:\\AI\\Projects\\Good","timestamp":"2026-07-12T10:00:00.000Z","message":{"role":"user","content":"Fix the flaky test"},"uuid":"u1"}
  ```

  `internal/source/claudecode/testdata/transcripts/resilient/corrupt/sess-corrupt.jsonl` (hiç geçerli JSON satırı yok → oturum çıkarılamaz):
  ```jsonl
  this is not json
  { "broken": ][ }
  ```

  `internal/source/claudecode/testdata/transcripts/resilient/partial/sess-partial.jsonl` (geçerli ilk satır + kesik son satır):
  ```jsonl
  {"type":"user","sessionId":"sess-part-0004","cwd":"D:\\AI\\Projects\\Part","timestamp":"2026-07-13T11:00:00.000Z","message":{"role":"user","content":"Deploy the service"},"uuid":"u1"}
  {"type":"assistant","sessionId":"sess-part-0004","cwd":"D:\\AI\\Projects\\Part","timestamp":"2026-07-13T11:00:03.000Z","message":{"role":"assistant","model":"claude-fable-5","content":[{"type":"text","tex
  ```

- [ ] **Failing test yaz.** `transcript_test.go` içine ekle:
  ```go
  func TestTranscriptSource_ToleratesCorruptFiles(t *testing.T) {
  	src := &claudecode.TranscriptSource{ProjectsDir: filepath.Join("testdata", "transcripts", "resilient")}
  	got := collect(t, src)

  	ids := map[string]bool{}
  	for _, e := range got {
  		ids[e.SessionID] = true
  	}
  	if !ids["sess-good-0003"] {
  		t.Errorf("good session missing: a corrupt file dropped the whole scan")
  	}
  	if !ids["sess-part-0004"] {
  		t.Errorf("partial (truncated last line) session missing: file wrongly dropped")
  	}
  	if ids["sess-corrupt-9999"] {
  		t.Errorf("corrupt file must not yield events")
  	}
  	if n := src.Skipped(); n != 1 {
  		t.Errorf("Skipped() = %d, want 1 (the corrupt file)", n)
  	}
  }
  ```

- [ ] **Testi çalıştır (RED).**
  ```powershell
  go test ./internal/source/claudecode/ -run TestTranscriptSource_ToleratesCorruptFiles -v
  ```
  Beklenen: derleme hatası — `Skipped` metodu yok:
  ```
  # github.com/BahtiyarB/ccmon/internal/source/claudecode_test [build failed]
  .\transcript_test.go:..: src.Skipped undefined (type *claudecode.TranscriptSource has no field or method Skipped)
  FAIL	github.com/BahtiyarB/ccmon/internal/source/claudecode [build failed]
  ```

- [ ] **Implementasyon.** `transcript.go`'da dört değişiklik. (1) Import bloğuna `sync/atomic` ekle:
  ```go
  	"sync/atomic"
  ```
  (2) `TranscriptSource` struct'ına dışa aktarılmayan sayaç alanı ekle ve `Skipped` metodunu ekle:
  ```go
  // TranscriptSource reads Claude Code transcript JSONL files as a secondary,
  // best-effort source: it discovers sessions and enriches titles/models.
  // Synthetic events it produces are never written back to the spool.
  type TranscriptSource struct {
  	ProjectsDir string // default resolved to ~/.claude/projects in Events

  	skipped int64 // atomic: transcript files skipped due to parse/read errors
  }

  // Skipped reports how many transcript files were skipped during the last scan.
  func (t *TranscriptSource) Skipped() int64 {
  	return atomic.LoadInt64(&t.skipped)
  }
  ```
  (3) `Events` içindeki hata dalında sayaç artışını ekle — `if perr != nil { continue }` bloğunu değiştir:
  ```go
  			evs, perr := parseTranscriptFile(path)
  			if perr != nil {
  				atomic.AddInt64(&t.skipped, 1)
  				continue
  			}
  ```
  (4) `parseTranscriptFile` içindeki satır ayrıştırma dalında, bozuk/yarım satırda dosyayı düşürmek yerine satırı atla — şu satırı:
  ```go
  		if err := json.Unmarshal(line, &rec); err != nil {
  			return nil, fmt.Errorf("transcript %s: %w", path, err)
  		}
  ```
  şununla değiştir:
  ```go
  		if err := json.Unmarshal(line, &rec); err != nil {
  			continue // tolerate a single corrupt/partial line; keep scanning
  		}
  ```
  (Tamamen bozuk dosyalar `sessionID == "" || !haveStart` koruması sayesinde hata döndürür ve sayaca girer.)

- [ ] **Testi çalıştır (GREEN).**
  ```powershell
  go test ./internal/source/claudecode/ -run TestTranscriptSource_ToleratesCorruptFiles -v
  ```
  Beklenen:
  ```
  --- PASS: TestTranscriptSource_ToleratesCorruptFiles (0.00s)
  PASS
  ok  	github.com/BahtiyarB/ccmon/internal/source/claudecode	0.0..s
  ```

- [ ] **Commit.**
  ```powershell
  git add internal/source/claudecode/transcript.go internal/source/claudecode/transcript_test.go internal/source/claudecode/testdata/transcripts/resilient
  git commit -m "feat(claudecode): tolerate corrupt transcript files during scan" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 4: Varsayılan proje dizini + keşif entegrasyonu (`~/.claude/projects`)

`ProjectsDir` boşsa gerçek dünya konumu `~/.claude/projects` çözülür; hook kurulmadan başlatılmış bir oturum bu varsayılan konumdan keşfedilip engine State'inde görünür (entegrasyon senaryosu).

**Files:**
- Modify: `internal/source/claudecode/transcript.go`
- Modify (test): `internal/source/claudecode/transcript_test.go`

Adımlar:

- [ ] **Failing test yaz.** `transcript_test.go` import bloğuna `os` ekle:
  ```go
  	"os"
  ```
  Sonra fonksiyonu ekle:
  ```go
  func TestTranscriptSource_DefaultDirDiscovery(t *testing.T) {
  	home := t.TempDir()
  	t.Setenv("USERPROFILE", home) // Windows home (os.UserHomeDir)
  	t.Setenv("HOME", home)        // POSIX home

  	dir := filepath.Join(home, ".claude", "projects", "D--Proj-Disco")
  	if err := os.MkdirAll(dir, 0o755); err != nil {
  		t.Fatal(err)
  	}
  	line := `{"type":"user","sessionId":"sess-disco-0005","cwd":"D:\\AI\\Projects\\Disco",` +
  		`"timestamp":"2026-07-13T15:00:00.000Z","message":{"role":"user",` +
  		`"content":"Investigate the memory leak"},"uuid":"u1"}` + "\n"
  	if err := os.WriteFile(filepath.Join(dir, "sess-disco.jsonl"), []byte(line), 0o644); err != nil {
  		t.Fatal(err)
  	}

  	src := &claudecode.TranscriptSource{} // empty ProjectsDir -> default ~/.claude/projects
  	evs := collect(t, src)

  	now := time.Date(2026, 7, 13, 15, 30, 0, 0, time.UTC)
  	st := engine.Reduce(evs, now)

  	s := findSession(t, st, "sess-disco-0005")
  	if s.Project != `D:\AI\Projects\Disco` {
  		t.Errorf("discovered project = %q, want D:\\AI\\Projects\\Disco", s.Project)
  	}
  }
  ```

- [ ] **Testi çalıştır (RED).**
  ```powershell
  go test ./internal/source/claudecode/ -run TestTranscriptSource_DefaultDirDiscovery -v
  ```
  Beklenen: `ProjectsDir` boşken glob göreli desene düşer, hiçbir dosya bulunmaz, oturum keşfedilemez:
  ```
  --- FAIL: TestTranscriptSource_DefaultDirDiscovery (0.00s)
      transcript_test.go:..: session "sess-disco-0005" not found (0 sessions in state)
  FAIL
  ```

- [ ] **Implementasyon.** `transcript.go`'da `Events` fonksiyonunun tamamını, varsayılan dizin çözümlemesi eklenmiş haliyle değiştir:
  ```go
  // Events implements source.Source: it scans <ProjectsDir>/*/*.jsonl and emits
  // synthetic events on the returned channel. When ProjectsDir is empty it
  // defaults to ~/.claude/projects. The channel closes when scanning finishes
  // or ctx is cancelled.
  func (t *TranscriptSource) Events(ctx context.Context) (<-chan event.Event, error) {
  	dir := t.ProjectsDir
  	if dir == "" {
  		home, err := os.UserHomeDir()
  		if err != nil {
  			return nil, fmt.Errorf("resolve home dir: %w", err)
  		}
  		dir = filepath.Join(home, ".claude", "projects")
  	}
  	matches, err := filepath.Glob(filepath.Join(dir, "*", "*.jsonl"))
  	if err != nil {
  		return nil, fmt.Errorf("glob transcripts: %w", err)
  	}
  	sort.Strings(matches)

  	out := make(chan event.Event)
  	go func() {
  		defer close(out)
  		for _, path := range matches {
  			evs, perr := parseTranscriptFile(path)
  			if perr != nil {
  				atomic.AddInt64(&t.skipped, 1)
  				continue
  			}
  			for _, e := range evs {
  				select {
  				case out <- e:
  				case <-ctx.Done():
  					return
  				}
  			}
  		}
  	}()
  	return out, nil
  }
  ```

- [ ] **Testi çalıştır (GREEN).**
  ```powershell
  go test ./internal/source/claudecode/ -run TestTranscriptSource_DefaultDirDiscovery -v
  ```
  Beklenen:
  ```
  --- PASS: TestTranscriptSource_DefaultDirDiscovery (0.00s)
  PASS
  ok  	github.com/BahtiyarB/ccmon/internal/source/claudecode	0.0..s
  ```

- [ ] **Tüm paketi ve projeyi doğrula (regresyon yok).**
  ```powershell
  go vet ./internal/source/claudecode/ ; go test ./...
  ```
  Beklenen: `go vet` sessiz (çıktı yok), ardından tüm paketler için `ok` / `no test files`; hiçbir `FAIL` yok.

- [ ] **Commit.**
  ```powershell
  git add internal/source/claudecode/transcript.go internal/source/claudecode/transcript_test.go
  git commit -m "feat(claudecode): default transcript source to ~/.claude/projects" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

## Kabul Kriterleri Eşlemesi

| Kabul Kriteri (issue 009) | Görev |
|---|---|
| S7 golden: gerçek transcript fixture'larından beklenen sentetik olaylar | Task 1 (`session_started` golden) + Task 2 (`prompt_submitted` golden) |
| Hook'lu oturumda transcript zenginleştirmesi mevcut alanları EZMEZ | Task 2 (`TestTranscriptEnrichment_HookDataWins`) |
| Bozuk/yarım JSONL dosyası tüm taramayı düşürmez | Task 3 (`TestTranscriptSource_ToleratesCorruptFiles`) |
| Hook kurulmadan başlatılan gerçek bir oturum panelde keşfedilir (entegrasyon senaryosu) | Task 4 (`TestTranscriptSource_DefaultDirDiscovery`) |
