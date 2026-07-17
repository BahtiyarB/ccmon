# ccmon v1 — Master Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking. Her issue'nun ayrıntılı planı `docs/superpowers/plans/NNN-*.plan.md` dosyalarındadır; bu master, kilitli arayüzleri ve yürütme sırasını tanımlar.

**Goal:** Claude Code oturumlarını ve arka plan görevlerini (shell/subagent/workflow) izleyen, IDE'den bağımsız tek-binary Go aracı (web paneli + TUI).

**Architecture:** Hook'lar `ccmon emit` ile append-only JSONL spool'a olay yazar; saf `engine.Reduce` olaylardan durum türetir; `ccmon serve` (HTTP+SSE+gömülü panel) ve `ccmon tui` (bubbletea) aynı çekirdeği tüketir. Claude bilgisi yalnız `internal/source/claudecode` içindedir.

**Tech Stack:** Go 1.22+; yalnız üç dış bağımlılık: `github.com/charmbracelet/bubbletea` (v1.x), `github.com/charmbracelet/lipgloss` (v1.x), `github.com/fsnotify/fsnotify` (v1.x). HTTP stdlib. CLI stdlib `flag` + elle alt komut dağıtımı (cobra YOK).

## Global Constraints

- Go ≥ 1.22; module yolu `github.com/BahtiyarB/ccmon`
- Dış bağımlılık allowlist: bubbletea, lipgloss, fsnotify (+ dolaylıları). Yeni bağımlılık = plan değişikliği gerektirir
- Windows birincil hedef: her test Windows'ta koşar; yol işlemleri `filepath` ile
- NFR1: `emit` her koşulda exit 0; toplam bütçe ~200 ms; stderr'e en fazla tek satır log
- NFR3: `serve` yalnız `127.0.0.1`
- Zaman asla `time.Now()` ile çekirdeğe sızmaz: `Reduce(events, now)` ve benzeri fonksiyonlar `now` parametresi alır (test edilebilirlik)
- Dizinler: veri kökü `CCMON_DIR` env değişkeniyle override edilebilir (testler için); varsayılan `~/.ccmon`
- TDD: her görev RED→GREEN döngüsüyle; testler YALNIZ spec §9'daki S1-S7 seam'lerinde
- Commit mesajları İngilizce, conventional-commit önekli: `feat|fix|test|chore|docs`, opsiyonel kapsam — örn. `feat(store): ...`; her görev sonunda commit

## Kilitli Arayüz Sözleşmeleri

Aşağıdaki imzalar TÜM issue planları için bağlayıcıdır. Bir planın farklı imzaya ihtiyacı varsa plan güncellenmeden kod yazılmaz.

### `internal/event`

```go
package event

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

func Marshal(e Event) ([]byte, error)        // tek JSONL satırı, '\n' İÇERMEZ
func Unmarshal(line []byte) (Event, error)   // bilinmeyen alanları yok sayar
```

### `internal/store`

```go
package store

type Store struct{ Dir string } // Dir: olay dizini (…/events)

func New(dir string) *Store
func (s *Store) Append(e event.Event) error            // günlük dosya "2006-01-02.jsonl", O_APPEND|O_CREATE, satır+'\n' tek Write
func (s *Store) ReadAll() (events []event.Event, skipped int, err error) // dosya adı sırasıyla; bozuk satır atlanır
func (s *Store) Tail(ctx context.Context) (*Tailer, error) // ReadAll + fsnotify canlı takip; yarım satır newline'a dek bekletilir
func (s *Store) Prune(now time.Time, olderThan time.Duration) error // yalnız eski günlük dosyaları siler

type Tailer struct{ /* iç alanlar plan 002'de */ }

func (t *Tailer) Events() <-chan event.Event // ctx iptalinde kapanır
func (t *Tailer) Skipped() int64             // atomik sayaç
```

### `internal/engine`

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
	ID        string          `json:"id"`
	SessionID string          `json:"session_id"`
	Type      event.TaskType  `json:"type"`
	Title     string          `json:"title"`
	Status    TaskState       `json:"status"`
	StartedAt time.Time       `json:"started_at"`
	EndedAt   time.Time       `json:"ended_at,omitzero"` // çalışıyorsa zero
	OutputRef string          `json:"output_ref,omitempty"`
}

type Session struct {
	ID           string        `json:"id"`
	Harness      string        `json:"harness"`
	Project      string        `json:"project"`
	Title        string        `json:"title"`
	Status       SessionStatus `json:"status"`
	LastActivity time.Time     `json:"last_activity"`
	Tasks        []Task        `json:"tasks"` // önce running (StartedAt artan), sonra bitenler (EndedAt azalan)
}

type State struct {
	Sessions    []Session `json:"sessions"` // grup sırası: working, waiting_input, idle, stale, ended; grup içi LastActivity azalan
	GeneratedAt time.Time `json:"generated_at"`
}

func Reduce(events []event.Event, now time.Time) State // SAF; deterministik

type Engine struct{ /* iç alanlar plan 004'te */ } // artımlı sarmalayıcı
func New() *Engine
func (g *Engine) Apply(e event.Event)
func (g *Engine) State(now time.Time) State // davranışı Reduce ile birebir aynı
```

Kurallar (S1 senaryolarının kaynağı): `prompt_submitted`→working; `turn_ended`(yalnız ana oturum)→waiting_input; idle = durum waiting_input İKEN son olaydan (LastActivity) bu yana geçen süre kesin > IdleAfter — işlenen HER olay (notification dahil) LastActivity'yi ilerletir, yani waiting_input sırasında gelen bir notification idle başlangıcını erteler (kanonik semantik; tek kilitli zaman alanı LastActivity olduğundan); working+StaleAfter olaysız→stale (açık görevler→stopped); `session_ended`→ended (açık görevler→stopped); aynı ID'ye ikinci `task_started`→running'e döner; `task_ended` boş-olmayan `task.output_ref` taşıyorsa görevin output_ref'i güncellenir, boşsa MEVCUT değer korunur (v1.2 workflow transcript-dir köprüsü — kontrolör onaylı kilitli-kural genişletmesi); bilinmeyen Kind yok sayılır; başlık: ilk `prompt_submitted.raw.prompt`ten ≤60 karakter (yoksa boş, transcript zenginleştirir); `session_started` mevcut oturuma gelirse durum sıfırlanmaz yalnız LastActivity güncellenir.

### `internal/source`

```go
package source

type Source interface {
	Events(ctx context.Context) (<-chan event.Event, error) // ctx iptalinde kanal kapanır
}
```

### `internal/source/claudecode`

```go
package claudecode

const Harness = "claude-code"

// ParseHookInput: stdin JSON → jenerik olay. Tanınmayan/ilgisiz olay VE session_id'siz/boş
// session_id'li yükler → ok=false (hata DEĞİL).
func ParseHookInput(stdin []byte, now time.Time) (e event.Event, ok bool)

// Sentetik shell görev kimliği (Pre/Post eşleştirme; emit süreçleri arası deterministik):
// sha256(session_id + "\x00" + agent_id + "\x00" + prompt_id + "\x00" + tool_name + "\x00" + canonical(tool_input)) ilk 12 hex
func toolTaskID(sessionID, agentID, promptID, toolName string, toolInput json.RawMessage) string

type InstallResult struct {
	Changed    bool
	BackupPath string // ilk değişiklikte "<settings>.bak"
}

func Install(settingsPath, binPath string) (InstallResult, error)   // idempotent; ccmon dışı girişlere dokunmaz; bozuk JSON → değişiklik yapmadan hata
func Uninstall(settingsPath string) (InstallResult, error)          // "bizim" giriş: args[0]=="emit" && basename(command)∈{ccmon,ccmon.exe}
func HooksUpToDate(settingsPath, binPath string) (bool, error)

// Transcript okuyucu (issue 009): source.Source implementasyonu; sentetik olaylar spool'a YAZILMAZ
type TranscriptSource struct{ ProjectsDir string } // varsayılan ~/.claude/projects
func (t *TranscriptSource) Events(ctx context.Context) (<-chan event.Event, error)
```

Hook eşlemesi (doğrulanmış stdin alanlarıyla — bkz. `docs/api-verification-notes.md`):
`SessionStart`→session_started (raw.source, raw.model saklanır) · `SessionEnd`→session_ended · `UserPromptSubmit`→prompt_submitted (raw.prompt) · `Stop` ve `agent_id` BOŞ→turn_ended, doluysa ok=false · `SubagentStart/Stop`→task_started/ended{type:subagent, id:agent_id, title:agent_type, output_ref:agent_transcript_path, Stop'ta status:completed} · `TaskCreated/Completed`→task_started/ended{type:workflow, id:task_id, title:task_title, status:completed} · `PreToolUse(Bash)`→task_started{type:shell, id:toolTaskID(...), title:tool_input.command ilk 60 kr} · `PostToolUse(Bash)`→task_ended{status:completed} · `PostToolUseFailure(Bash)`→task_ended{status:failed} · `Notification`→notification (raw.type, raw.message)

### `internal/paths`

```go
package paths

func DataDir() (string, error)   // CCMON_DIR || ~/.ccmon ; MkdirAll
func EventsDir() (string, error) // DataDir()/events
func ServeFile() (string, error) // DataDir()/serve.json
```

### `internal/api`

```go
package api

type ServeInfo struct {
	Port int `json:"port"`
	PID  int `json:"pid"`
}

type Server struct{ /* plan 006 */ }

func NewServer(st *store.Store, extra []source.Source) *Server
func (s *Server) Run(ctx context.Context, port int) (actualPort int, err error)
// Uçlar: GET /api/state · GET /api/events (SSE, event:"state") · GET /api/tasks/{id}/output?tail=N · POST /api/nudge (204) · GET / (gömülü panel)
// Açılış: bayat serve.json temizle (ölü PID), yeni serve.json yaz, store.Prune(7*24h); kapanış: serve.json sil
```

### `cmd/ccmon`

```go
// main.go: os.Args[1] switch → runInstall/runUninstall/runDoctor/runEmit/runServe/runTui
// Bayraklar: install/uninstall/doctor: --settings <path> (vars: ~/.claude/settings.json), install: --bin <path> (vars: os.Executable())
//            serve: --port <int> (vars 0=otomatik)
// emit: bayrak yok; stdin→ParseHookInput→store.Append→nudge (serve.json varsa POST /api/nudge, 100ms timeout)→exit 0 (HER KOŞULDA)
// --version: sürüm basar (ldflags ile gömülür, vars "dev")
```

## Dosya Haritası

| Dosya | Sorumluluk | Issue |
|---|---|---|
| `cmd/ccmon/main.go` | alt komut dağıtımı, bayraklar | 001 (iskelet), 003/005/006/008 (dolum) |
| `internal/event/event.go(+_test)` | olay tipi, JSONL | 002 |
| `internal/store/store.go`, `tailer.go` (+_test) | spool append/tail/prune | 002 |
| `internal/engine/engine.go`, `reduce.go` (+_test) | durum türetimi | 004 |
| `internal/paths/paths.go` | dizin çözümleme | 002 |
| `internal/source/source.go` | Source arayüzü | 002 |
| `internal/source/claudecode/hook.go` (+_test, testdata/hooks/) | hook parser | 003 |
| `internal/source/claudecode/install.go` (+_test, testdata/settings/) | install/uninstall/doctor denetimleri | 005 |
| `internal/source/claudecode/transcript.go` (+_test, testdata/transcripts/) | transcript kaynağı | 009 |
| `cmd/ccmon/emit.go` (+emit_e2e_test) | emit hattı | 003 |
| `internal/api/server.go`, `sse.go` (+_test) | HTTP+SSE | 006 |
| `web/index.html`, `web/app.js`, `web/style.css`, `web/embed.go` | panel | 007 |
| `internal/tui/model.go`, `view.go` (+model_test) | TUI | 008 |
| `lefthook.yml`, `.gitignore`, `LICENSE`, `.claude/settings.json` (git-guardrails) | altyapı | 001 |
| `go.mod`, `go.sum` | modül + bağımlılık kayıtları | 001 (oluşturma), 002/008 (bağımlılık ekleme) |
| `internal/api/embed_test.go` | gömülü panel varlık testi | 007 |
| `README.md`, `docs/smoke-*` (runbook .md + duman ekran görüntüleri .png) | belgeler | 010 |

## Yürütme Sırası ve Bağımlılıklar

```
001 iskelet ─► 002 event+store ─► 003 emit+parser ─► 005 install/doctor ─► ┐
                    └────────────► 004 engine ─► 006 serve ─► 007 panel ──► 010 e2e+README
                                        └──────► 008 tui ────────────────► ┘
                                        └──────► 009 transcript ─────────► ┘
```

Paralellik: 003 ile 004 paralel koşabilir (ikisi de yalnız 002'ye bağlı); 007, 008, 009 paralel koşabilir. Her issue kendi plan dosyasındaki görev sırasıyla, her görev RED→GREEN→commit döngüsüyle ilerler.

## Ortak Konvansiyonlar

- Hata stili: sarmalama `fmt.Errorf("...: %w", err)`; kullanıcıya dönük mesajlar İngilizce
- `emit` loglama: yalnız stderr, tek satır, `ccmon:` önekli; diğer komutlar normal stdout/stderr
- Test yardımcıları: `t.TempDir()`, `t.Setenv("CCMON_DIR", ...)`; global durum yok
- Fixture'lar `testdata/` altında; gerçek yüklerden alınır, sırlar temizlenir
- JSON encode: `encoding/json`; State JSON'unda zaman RFC3339
```
