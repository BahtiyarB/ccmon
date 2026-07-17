# Issue 010 — E2E Smoke Test + README Implementation Plan

> **For agentic workers:** Execute task-by-task with checkbox tracking. Baseline: all existing tests green before starting.

**Goal:** Gerçek bir Claude Code oturumuyla `ccmon`'un uçtan uca çalıştığını (kurulum → emit → serve/panel → TUI → oturum kapanışı) belgelenmiş adımlarla doğrulamak, PRD başarı ölçütü 1-2'yi (≤2 sn dürtme / ≤5 sn fsnotify görünürlük, gözlemlenebilir gecikmesiz `emit`) ölçmek ve sıfırdan kurulumu mümkün kılan bir README yazmak.

**Architecture:** Bu issue kod üretmez; yalnızca 001-009'da inşa edilmiş kilitli genel arayüzleri (CLI alt komutları + HTTP API) siyah kutu olarak sürerek doğrular ve belgeler. Doğrulama iki katmanlıdır: (1) gerçek `claude` oturumu gerektirmeyen, PowerShell ile tümüyle tekrar üretilebilir **otomatik ön-uçuş** (fixture hook yükleri → `emit` → `serve` → `/api/state`, gecikme ölçümüyle); (2) insan gözüyle teyit edilen, gerçek `claude` oturumlu **manuel duman senaryosu** (web paneli + TUI). Tüm çıktı `docs/smoke-2026-07-17.md`'ye kaydedilir.

### TDD biçimi hakkında (bağlayıcı not)

Master dosya haritasında (`docs/superpowers/plans/00-master.md`, satır: `README.md, docs/smoke-*.md`) issue 010'un ürettiği tek şey **belgelerdir** — yeni Go üretim kodu veya yeni seam testi YOKTUR (010 spec §9'daki hiçbir S1-S7 seam'ini adlandırmaz ve DAG'ın terminal düğümüdür; ona bağlı issue yoktur). Bu nedenle plan formatının "tam Go test kodu" / "tam Go implementasyon kodu" alt-adımları bu issue'ya birebir uygulanamaz. TDD'nin RED→GREEN döngüsü burada **çalıştırılabilir doğrulama birimlerine** eşlenir: her adımda önce beklenen gözlem tanımlanır (RED — henüz sağlanmamış), sonra gerçek komut PowerShell'de koşulur ve çıktı beklenene karşı doğrulanır (GREEN). Bu, master dosya haritasına birebir uyar (yalnız `README.md` + `docs/smoke-2026-07-17.md` + duman ekran görüntüleri oluşturulur) ve hiçbir kilitli arayüzden sapmaz.

### Ön Koşullar

- Issue 001-009 tamamlanmış ve `main`'e (veya bu worktree dalına) alınmış; tam test paketi yeşil.
- Manuel görevler (Task 3-4) için yerelde çalışan **Claude Code 2.1.201** (`docs/api-verification-notes.md`'de doğrulanan sürüm) ve bir tarayıcı gerekir.
- Go ≥ 1.22 PATH'te; `go env GOPATH` çözülebilir.
- Otomatik görevler (Task 2) gerçek `claude` gerektirmez; tümüyle CI/geliştirici makinesinde tekrar üretilebilir.

### Interfaces

Bu issue aşağıdaki kilitli arayüzleri **tüketir** (master'dan birebir kopyalanmıştır); hiçbirini değiştirmez ve **hiçbir arayüz üretmez** (belge-yalnızca terminal issue).

Tüketilen — `cmd/ccmon` (master §`cmd/ccmon`):

```go
// main.go: os.Args[1] switch → runInstall/runUninstall/runDoctor/runEmit/runServe/runTui
// Bayraklar: install/uninstall/doctor: --settings <path> (vars: ~/.claude/settings.json), install: --bin <path> (vars: os.Executable())
//            serve: --port <int> (vars 0=otomatik)
// emit: bayrak yok; stdin→ParseHookInput→store.Append→nudge (serve.json varsa POST /api/nudge, 100ms timeout)→exit 0 (HER KOŞULDA)
// --version: sürüm basar (ldflags ile gömülür, vars "dev")
```

Tüketilen — `internal/api` (master §`internal/api`):

```go
func NewServer(st *store.Store, extra []source.Source) *Server
func (s *Server) Run(ctx context.Context, port int) (actualPort int, err error)
// Uçlar: GET /api/state · GET /api/events (SSE, event:"state") · GET /api/tasks/{id}/output?tail=N · POST /api/nudge (204) · GET / (gömülü panel)
// Açılış: bayat serve.json temizle (ölü PID), yeni serve.json yaz, store.Prune(7*24h); kapanış: serve.json sil
```

Tüketilen — `internal/paths` (master §`internal/paths`):

```go
func DataDir() (string, error)   // CCMON_DIR || ~/.ccmon ; MkdirAll
func EventsDir() (string, error) // DataDir()/events
func ServeFile() (string, error) // DataDir()/serve.json
```

Tüketilen — `/api/state` JSON şekli (master §`internal/engine` `State`/`Session`/`Task`; doğrulamada bu alan adları kullanılır):

```go
type Session struct {
	ID           string        `json:"id"`
	Harness      string        `json:"harness"`
	Project      string        `json:"project"`
	Title        string        `json:"title"`
	Status       SessionStatus `json:"status"`        // working|waiting_input|idle|stale|ended
	LastActivity time.Time     `json:"last_activity"`
	Tasks        []Task        `json:"tasks"`
}
type Task struct {
	ID        string         `json:"id"`
	SessionID string         `json:"session_id"`
	Type      event.TaskType `json:"type"`   // shell|subagent|workflow
	Title     string         `json:"title"`
	Status    TaskState      `json:"status"` // running|completed|failed|stopped
	StartedAt time.Time      `json:"started_at"`
	EndedAt   time.Time      `json:"ended_at,omitzero"`
	OutputRef string         `json:"output_ref,omitempty"`
}
type State struct {
	Sessions    []Session `json:"sessions"`
	GeneratedAt time.Time `json:"generated_at"`
}
```

Üretilen: **yok.** 010 DAG'ın son düğümüdür; sonraki hiçbir issue ona bağlı değildir. Çıktılar yalnız `README.md` ve duman belgesi ailesidir: runbook `docs/smoke-2026-07-17.md` ile onun iki ekran görüntüsü `docs/smoke-2026-07-17-panel-web.png` + `docs/smoke-2026-07-17-tui.png`. Ekran görüntüleri runbook ile aynı `docs/smoke-2026-07-17` gövde adını paylaşır; böylece hepsi master dosya haritasındaki `README.md, docs/smoke-*` (belgeler / 010) satırının kapsamına girer ve ayrı bir `docs/img/` yolu üretilmez (hiçbir başka issue'nun bildirdiği dosyayla çakışmaz).

---

## Baseline doğrulaması (herhangi bir görevden önce)

Master global kısıt: başlamadan önce mevcut paket tümüyle yeşil olmalı. PowerShell'de repo kökünde koş:

```powershell
go test ./...
go vet ./...
gofmt -l .
```

Beklenen: `go test` → `ok` satırları, hata yok; `go vet` → çıktı yok, exit 0; `gofmt -l .` → **hiçbir satır basmaz** (biçim temiz). Herhangi biri kırmızıysa, önce ilgili issue'yu düzelt; bu plan yalnız yeşil temelde başlar.

---

### Task 1: Duman testi runbook iskeleti + binary kurulumu

**Files:**
- Create: `docs/smoke-2026-07-17.md`

Bu görev belgelenmiş adım dizisini (runbook) oluşturur ve sonraki görevlerin sürdüğü binary'yi kurar. Manuel/otomatik tüm adımlar bu dosyaya kaydedilecek.

- [ ] **(RED — beklenen gözlem henüz yok)** Runbook dosyasının var olmadığını doğrula. Repo kökünde:
  ```powershell
  Test-Path docs/smoke-2026-07-17.md
  ```
  Beklenen çıktı: `False`.

- [ ] **Binary'yi kur ve yolunu yakala.** `ccmon` spec §6'daki dağıtım yoluyla (`go install`) kurulur; ikili `GOPATH\bin` altına düşer (repo dışı — repo kirlenmez).
  ```powershell
  go install ./cmd/ccmon
  $bin = Join-Path (& go env GOPATH) 'bin\ccmon.exe'
  & $bin --version
  ```
  Beklenen: `go install` sessizce başarılı (exit 0); son komut sürüm satırı basar (ör. `dev` veya ldflags sürümü). `$bin` yolu sonraki tüm görevlerde kullanılır.

- [ ] **Runbook iskeletini yaz.** `docs/smoke-2026-07-17.md` dosyasını tam olarak aşağıdaki içerikle oluştur (İngilizce başlıklar; operatör "Observed" bölümlerini koşum sırasında doldurur):

  ````markdown
  # ccmon v1 — End-to-End Smoke Test — 2026-07-17

  Operator: ___  ·  Host OS: Windows 11  ·  Claude Code: 2.1.201  ·  ccmon: `ccmon --version` = ___

  This runbook verifies the full pipeline end-to-end and records PRD success
  metrics 1-2 (spec §1 / prd.md §Başarı Ölçütleri):

  1. A background task (subagent/shell) becomes visible in the panel within
     **≤2 s** (nudge path) / **≤5 s** (fsnotify path) after its hook fires.
  2. `emit` adds no observable delay/error to any session (exit 0, ~200 ms budget).

  Two layers: (A) an automated, `claude`-free pre-flight that is fully
  reproducible; (B) a human-confirmed manual run with a real `claude` session.

  ---

  ## A. Automated pre-flight (fixture-driven, no real claude)

  Filled by Task 2. Uses temp `CCMON_DIR`, `ccmon emit` with real hook payloads,
  `ccmon serve --port 0`, and `GET /api/state`.

  | Measurement | Target | Observed |
  |---|---|---|
  | Pipeline correctness (session + shell task visible) | present | ___ |
  | Nudge-path visibility latency | ≤ 2000 ms | ___ ms |
  | fsnotify-path visibility latency | ≤ 5000 ms | ___ ms |
  | `emit` wall-clock (median of 5) | ~200 ms budget | ___ ms |
  | `emit` exit code | 0 | ___ |

  ```text
  (paste the pre-flight console transcript here)
  ```

  ---

  ## B. Manual run — web panel (real claude session)

  Filled by Task 3.

  | Step | Command / action | Expected | Observed |
  |---|---|---|---|
  | 1 | `ccmon install` | hooks installed; `settings.json.bak` created | ___ |
  | 2 | `ccmon doctor` | every check ✓ | ___ |
  | 3 | `ccmon serve` + open browser | panel loads at 127.0.0.1:<port> | ___ |
  | 4 | real `claude` session: submit a prompt that spawns a subagent + a background shell | session appears **working**; subagent + shell task rows appear within ~1-2 s | ___ |
  | 5 | let the tasks finish | task rows flip to **completed** | ___ |
  | 6 | end the `claude` session (exit) | session moves to **ended** group | ___ |

  Screenshot: `docs/smoke-2026-07-17-panel-web.png`

  ```text
  (paste doctor output and any notes here)
  ```

  ---

  ## C. Manual run — TUI (real claude session)

  Filled by Task 4.

  | Step | Command / action | Expected | Observed |
  |---|---|---|---|
  | 1 | `ccmon tui` (serve NOT required) | session list renders | ___ |
  | 2 | real `claude` session with a background shell | task appears live (fsnotify) | ___ |
  | 3 | `↑`/`↓` + `Enter` | navigate + focus a session | ___ |
  | 4 | `s` | session column hides; task+output area widens; selection kept | ___ |
  | 5 | `o` on a task with output_ref | opens output in the default app | ___ |
  | 6 | end `claude`; then `q` | session → ended; TUI exits cleanly | ___ |

  Screenshot: `docs/smoke-2026-07-17-tui.png`

  ```text
  (paste TUI notes here)
  ```

  ---

  ## D. Result / release readiness

  Filled by Task 6.

  - [ ] `go test ./...` green
  - [ ] `go vet ./...` clean
  - [ ] `lefthook run pre-commit` green
  - [ ] Latency measurements within targets (≤2 s nudge / ≤5 s fsnotify)
  - [ ] README enables a zero-context install
  ````

- [ ] **(GREEN — beklenen gözlem sağlandı)** İskeletin var olduğunu ve zorunlu bölümleri içerdiğini doğrula:
  ```powershell
  Test-Path docs/smoke-2026-07-17.md
  Select-String -Path docs/smoke-2026-07-17.md -Pattern '## A\.','## B\.','## C\.','## D\.' | Measure-Object | ForEach-Object Count
  ```
  Beklenen: birinci komut `True`; ikinci komut `4` (dört bölüm başlığı bulunur).

- [ ] **Commit.**
  ```powershell
  git add docs/smoke-2026-07-17.md
  git commit -m @'
  docs: add v1 smoke-test runbook skeleton

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>
  '@
  ```

---

### Task 2: Otomatik ön-uçuş + gecikme ölçümü (fixture, gerçek claude yok)

**Files:**
- Modify: `docs/smoke-2026-07-17.md` (bölüm A tablosu + transkript)

Bu görev PRD başarı ölçütü 1-2'yi gerçek `claude` gerekmeden, tümüyle tekrar üretilebilir biçimde ölçer. Geçici bir `CCMON_DIR` kullanır; kullanıcının gerçek `~/.ccmon` ve `~/.claude` verisine dokunmaz ve `install` çağırmaz.

- [ ] **Ön-uçuş ortamını kur ve serve'i başlat.** PowerShell:
  ```powershell
  $bin = Join-Path (& go env GOPATH) 'bin\ccmon.exe'
  $env:CCMON_DIR = Join-Path $env:TEMP 'ccmon-smoke'
  Remove-Item -Recurse -Force $env:CCMON_DIR -ErrorAction SilentlyContinue

  $serve = Start-Process -FilePath $bin -ArgumentList 'serve','--port','0' -PassThru -WindowStyle Hidden
  $serveJson = Join-Path $env:CCMON_DIR 'serve.json'
  $deadline = (Get-Date).AddSeconds(10)
  while (-not (Test-Path $serveJson) -and (Get-Date) -lt $deadline) { Start-Sleep -Milliseconds 50 }
  $port = (Get-Content $serveJson -Raw | ConvertFrom-Json).port
  "serve up on port $port (pid $($serve.Id))"
  ```
  Beklenen: `serve up on port <N> (pid <M>)` — serve otomatik port seçer ve `CCMON_DIR/serve.json`'a `{port,pid}` yazar (master §api açılış davranışı).

- [ ] **(RED — beklenen gözlem henüz yok)** Taze spool'da durumun boş olduğunu doğrula:
  ```powershell
  $state = Invoke-RestMethod "http://127.0.0.1:$port/api/state"
  @($state.sessions).Count
  ```
  Beklenen çıktı: `0` (henüz olay yok — kırmızı temel).

- [ ] **Boru hattı doğruluğu + dürtme yolu gecikmesi (≤2 sn).** `serve.json` yerinde olduğundan `emit` dürtme atar. Gerçek hook yükleri (`docs/api-verification-notes.md` §1 alan adları) tek satırlık JSON olarak stdin'e verilir:
  ```powershell
  $sw = [System.Diagnostics.Stopwatch]::StartNew()
  '{"hook_event_name":"UserPromptSubmit","session_id":"smoke-nudge","cwd":"D:/demo/ccmon-smoke","transcript_path":"D:/demo/t.jsonl","prompt":"nudge latency probe"}' | & $bin emit
  '{"hook_event_name":"PreToolUse","session_id":"smoke-nudge","cwd":"D:/demo/ccmon-smoke","tool_name":"Bash","tool_input":{"command":"npm test","run_in_background":true}}' | & $bin emit
  $found = $false
  while (-not $found -and $sw.ElapsedMilliseconds -lt 2000) {
      $state = Invoke-RestMethod "http://127.0.0.1:$port/api/state"
      $found = [bool]($state.sessions | Where-Object { $_.id -eq 'smoke-nudge' })
      if (-not $found) { Start-Sleep -Milliseconds 50 }
  }
  $sw.Stop()
  "nudge path visible in $($sw.ElapsedMilliseconds) ms (target <=2000)"
  $s = $state.sessions | Where-Object { $_.id -eq 'smoke-nudge' }
  "status=$($s.status) title=$($s.title) taskType=$($s.tasks[0].type) taskTitle=$($s.tasks[0].title) taskStatus=$($s.tasks[0].status)"
  ```
  Beklenen (GREEN): görünürlük süresi `<= 2000` (tipik olarak < 200 ms); ikinci satır `status=working title=nudge latency probe taskType=shell taskTitle=npm test taskStatus=running`. Bu, `UserPromptSubmit`→working ve `PreToolUse(Bash)`→shell task_started eşlemesini (master §claudecode hook eşlemesi) uçtan uca kanıtlar.

- [ ] **fsnotify yolu gecikmesi (≤5 sn).** Dürtmeyi devre dışı bırakmak için `serve.json`'ı sil (master: "serve.json varsa POST /api/nudge" — yoksa dürtme atılmaz); serve çalışmaya devam eder ve olayı yalnız fsnotify ile yakalar:
  ```powershell
  Remove-Item $serveJson -ErrorAction SilentlyContinue
  $sw = [System.Diagnostics.Stopwatch]::StartNew()
  '{"hook_event_name":"UserPromptSubmit","session_id":"smoke-fsnotify","cwd":"D:/demo/ccmon-smoke","transcript_path":"D:/demo/t2.jsonl","prompt":"fsnotify latency probe"}' | & $bin emit
  $found = $false
  while (-not $found -and $sw.ElapsedMilliseconds -lt 5000) {
      $state = Invoke-RestMethod "http://127.0.0.1:$port/api/state"
      $found = [bool]($state.sessions | Where-Object { $_.id -eq 'smoke-fsnotify' })
      if (-not $found) { Start-Sleep -Milliseconds 100 }
  }
  $sw.Stop()
  "fsnotify path visible in $($sw.ElapsedMilliseconds) ms (target <=5000)"
  ```
  Beklenen (GREEN): `fsnotify path visible in <N> ms` ve `<N> <= 5000`.

- [ ] **`emit` bütçesi + exit 0 (başarı ölçütü 2).** Dürtmesiz (serve.json yok) 5 koşumun medyan duvar-saati; `emit` her koşulda exit 0:
  ```powershell
  $times = 1..5 | ForEach-Object {
      (Measure-Command { '{"hook_event_name":"UserPromptSubmit","session_id":"smoke-emit","cwd":"D:/demo/ccmon-smoke","transcript_path":"D:/demo/t.jsonl","prompt":"emit budget probe"}' | & $bin emit }).TotalMilliseconds
  }
  "emit median: $([math]::Round((($times | Sort-Object))[2],1)) ms (budget ~200 ms)"
  "emit exit code: $LASTEXITCODE"
  ```
  Beklenen (GREEN): medyan tipik olarak birkaç yüz ms altında; `emit exit code: 0`.

- [ ] **Temizle.**
  ```powershell
  Stop-Process -Id $serve.Id -Force -ErrorAction SilentlyContinue
  Remove-Item -Recurse -Force $env:CCMON_DIR -ErrorAction SilentlyContinue
  Remove-Item Env:\CCMON_DIR -ErrorAction SilentlyContinue
  ```
  Beklenen: hata yok; serve durur, geçici veri silinir.

- [ ] **Ölçümleri kaydet.** `docs/smoke-2026-07-17.md` bölüm A tablosundaki her `___` alanını yukarıdaki dört komuttan gelen gerçek değerlerle doldur ve tüm konsol çıktısını bölüm A'daki ` ```text ``` bloğuna yapıştır. Tüm hedefler karşılanmalı: dürtme ≤ 2000 ms, fsnotify ≤ 5000 ms, emit exit 0.

- [ ] **Doğrula (GREEN).** Doldurulmuş tabloda hedef aşımı olmadığını göz + komutla teyit et:
  ```powershell
  Select-String -Path docs/smoke-2026-07-17.md -Pattern 'Nudge-path','fsnotify-path','exit code'
  ```
  Beklenen: üç satır da doldurulmuş (`___` kalmamış) ve ölçüm değerleri hedef içinde.

- [ ] **Commit.**
  ```powershell
  git add docs/smoke-2026-07-17.md
  git commit -m @'
  docs: record fixture-driven pipeline pre-flight and latency measurements

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>
  '@
  ```

---

### Task 3: Manuel duman senaryosu — web paneli (gerçek claude oturumu)

**Files:**
- Modify: `docs/smoke-2026-07-17.md` (bölüm B)
- Create: `docs/smoke-2026-07-17-panel-web.png` (ekran görüntüsü — koşum sırasında yakalanır)

Bu görev insan gözüyle teyit gerektirir (issue etiketi: "duman testi insan gözüyle teyit"). `install` gerçek `~/.claude/settings.json`'ı değiştirir; `.bak` yedeği alınır ve Task 6 sonunda `uninstall` ile geri alınır. Bu, kullanıcının kendi makinesinde bilinçli bir yan etkidir ve duman testinin özüdür.

- [ ] **(RED)** Bölüm B'nin henüz doldurulmadığını doğrula:
  ```powershell
  Select-String -Path docs/smoke-2026-07-17.md -Pattern '## B\.' -Context 0,12
  ```
  Beklenen: "Observed" sütununda `___` alanları görünür (henüz koşulmadı).

- [ ] **Hook'ları kur.** İkili yolu Task 1'deki `$bin`.
  ```powershell
  $bin = Join-Path (& go env GOPATH) 'bin\ccmon.exe'
  & $bin install
  ```
  Beklenen: kurulum başarı mesajı; ilk koşuda `~/.claude/settings.json.bak` oluşur. Çıktıyı bölüm B adım 1'e kaydet.

- [ ] **Sağlık denetimi — hepsi ✓.**
  ```powershell
  & $bin doctor
  ```
  Beklenen (GREEN): her satır ✓ — binary yolu çalıştırılabilir, hook'lar kurulu ve güncel, spool dizini yazılabilir, `~/.claude` bulundu (serve henüz kapalıysa serve satırı bilgilendirici olabilir). Çıktıyı bölüm B adım 2'ye yapıştır.

- [ ] **Sunucuyu başlat ve tarayıcıda aç.** Bu terminali açık bırak:
  ```powershell
  & $bin serve
  ```
  Beklenen: `listening on 127.0.0.1:<port>` benzeri satır. Tarayıcıda `http://127.0.0.1:<port>` aç; panel yüklenir. Bölüm B adım 3'e kaydet.

- [ ] **Gerçek `claude` oturumu koş.** İKİNCİ bir terminalde bir Claude Code oturumu aç ve hem bir subagent hem de bir arka plan shell komutu tetikleyen bir istem ver (ör. "run the test suite in the background and spawn a subagent to summarize the README"). Panelde gözle:
  - Oturum **working** olarak belirir, başlık ilk istemden türetilir (≤60 kr).
  - subagent görev satırı (tip: subagent) ve shell görev satırı (tip: shell) olaydan ~1-2 sn sonra görünür.
  - Görevler bitince satır durumu **completed**'a döner.

  Görünürlük gecikmesini gözle onayla (Task 2 sert ölçümü zaten kaydetti; burada gerçek oturumla niteliksel teyit). Paneli yakala → `docs/smoke-2026-07-17-panel-web.png`. Gözlemleri bölüm B adım 4-5'e yaz.

- [ ] **Oturumu kapat → `ended` geçişi.** İkinci terminalde `claude` oturumunu bitir (çıkış). Panelde oturum **ended** grubuna geçer. Bölüm B adım 6'ya kaydet. Ardından serve terminalinde `Ctrl+C` ile sunucuyu durdur (kapanışta `serve.json` silinir).

- [ ] **Doğrula (GREEN).** Bölüm B tablosunda tüm "Observed" alanları doldurulmuş ve ekran görüntüsü mevcut:
  ```powershell
  Test-Path docs/smoke-2026-07-17-panel-web.png
  (Select-String -Path docs/smoke-2026-07-17.md -Pattern '___').Count
  ```
  Beklenen: birinci `True`; ikinci sayı bölüm C/D'deki henüz doldurulmamış alanlar dışında bölüm B için `___` kalmamalı (bölüm B satırları doldurulmuş).

- [ ] **Commit.**
  ```powershell
  git add docs/smoke-2026-07-17.md docs/smoke-2026-07-17-panel-web.png
  git commit -m @'
  docs: record web-panel smoke run with a real claude session

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>
  '@
  ```

---

### Task 4: Manuel duman senaryosu — TUI (gerçek claude oturumu)

**Files:**
- Modify: `docs/smoke-2026-07-17.md` (bölüm C)
- Create: `docs/smoke-2026-07-17-tui.png` (ekran görüntüsü)

TUI, serve gerektirmeden `store.Tail` + engine'i doğrudan kullanır (master §008). Hook'lar Task 3'te zaten kurulu.

- [ ] **(RED)** Bölüm C'nin doldurulmadığını doğrula:
  ```powershell
  Select-String -Path docs/smoke-2026-07-17.md -Pattern '## C\.' -Context 0,10
  ```
  Beklenen: "Observed" sütununda `___` alanları.

- [ ] **TUI'yi başlat (serve KAPALI).**
  ```powershell
  $bin = Join-Path (& go env GOPATH) 'bin\ccmon.exe'
  & $bin tui
  ```
  Beklenen: sol sütunda oturum listesi, sağ sütunda görevler, alt panelde çıktı önizlemesi render edilir. Serve çalışmıyorken de canlıdır (fsnotify).

- [ ] **Gerçek `claude` oturumu koş ve etkileşimi doğrula.** İkinci terminalde bir arka plan shell komutu tetikleyen bir Claude Code oturumu aç. TUI'de:
  - Görev canlı belirir (fsnotify yolu).
  - `↑`/`↓` ile gezin, `Enter` ile bir oturuma odaklan.
  - `s` ile oturum sütununu gizle → görev+çıktı alanı genişler, seçili oturum başlıkta gösterilir, seçim korunur; tekrar `s` ile geri getir.
  - Bir görevin `output_ref`'i varsa `o` ile çıktıyı varsayılan uygulamada aç (yoksa durum çubuğunda uyarı).

  TUI'yi yakala → `docs/smoke-2026-07-17-tui.png`. Gözlemleri bölüm C adım 1-5'e yaz.

- [ ] **Oturumu kapat → `ended`; TUI'den çık.** `claude` oturumunu bitir; TUI'de oturum **ended**'e geçer. `q` ile TUI temiz çıkış yapar. Bölüm C adım 6'ya kaydet.

- [ ] **Doğrula (GREEN).**
  ```powershell
  Test-Path docs/smoke-2026-07-17-tui.png
  Select-String -Path docs/smoke-2026-07-17.md -Pattern 'session column hides'
  ```
  Beklenen: birinci `True`; ikinci satır bulunur ve "Observed" alanı doldurulmuş (`s` toggle davranışı teyit edildi).

- [ ] **Commit.**
  ```powershell
  git add docs/smoke-2026-07-17.md docs/smoke-2026-07-17-tui.png
  git commit -m @'
  docs: record TUI smoke run with a real claude session

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>
  '@
  ```

---

### Task 5: README.md

**Files:**
- Create: `README.md`

README, herkese açık `github.com/BahtiyarB/ccmon` deposunun giriş belgesi olduğundan ve komut yoğun olduğundan İngilizce yazılır (master konvansiyonu: komutlar/commit'ler İngilizce). Sıfır bağlamlı bir okuyucu yalnız bu belgeyle kurulumu tamamlayabilmeli.

- [ ] **(RED)** README'nin var olmadığını doğrula:
  ```powershell
  Test-Path README.md
  ```
  Beklenen: `False`.

- [ ] **README'yi yaz.** `README.md` dosyasını tam olarak aşağıdaki içerikle oluştur:

  ````markdown
  # ccmon

  Live monitoring for Claude Code sessions and their background tasks
  (background shells, subagents, workflows) — a single static Go binary with a
  web panel and a TUI. IDE- and harness-independent: it reads Claude Code's
  official hook events and on-disk state, and never slows down or breaks a
  session.

  ## Why

  Outside the Claude Desktop app, Claude Code gives no visual surface for the
  background work happening inside a session. `ccmon` reconstructs that view
  from Claude Code's official hooks plus on-disk transcripts, so you can watch
  every session on your machine — and the tasks inside it — from a browser or a
  terminal.

  ## How it works

  Claude Code hooks call `ccmon emit` on every event; `emit` appends a generic
  JSON line to an append-only spool (`~/.ccmon/events/YYYY-MM-DD.jsonl`). A pure
  reducer derives session/task state from those events. `ccmon serve` (HTTP +
  SSE + embedded panel) and `ccmon tui` both consume the same core. When `serve`
  is running, `emit` sends it a 100 ms best-effort nudge for near-instant
  updates; otherwise fsnotify picks up changes within a few seconds. Nothing is
  lost if no component is running — the spool is the source of truth. See the
  full design in [docs/superpowers/specs/2026-07-17-ccmon-design.md](docs/superpowers/specs/2026-07-17-ccmon-design.md).

  ## Install

  Requires Go 1.22+.

  ```powershell
  go install github.com/BahtiyarB/ccmon/cmd/ccmon@latest
  ```

  This drops `ccmon` (or `ccmon.exe` on Windows) into `$(go env GOPATH)\bin`.
  Make sure that directory is on your `PATH`. To build from source instead:

  ```powershell
  git clone https://github.com/BahtiyarB/ccmon
  cd ccmon
  go build -o ccmon ./cmd/ccmon
  ```

  ## Quick start

  Three commands:

  ```powershell
  ccmon install    # add the hooks to ~/.claude/settings.json (backs up + idempotent)
  ccmon doctor     # verify: binary, hooks, spool, ~/.claude — every line should be OK
  ccmon serve      # start the panel on 127.0.0.1:<auto-port>, then open it in a browser
  ```

  Prefer the terminal? Run `ccmon tui` instead of `ccmon serve` — it needs no
  server. Start a Claude Code session in any terminal or IDE and watch its
  sessions and background tasks appear live.

  ## Screenshots

  Web panel:

  ![web panel](docs/smoke-2026-07-17-panel-web.png)

  TUI:

  ![tui](docs/smoke-2026-07-17-tui.png)

  ## Performance

  Background tasks show up in the panel within the design targets — **≤2 s** on
  the nudge path (server running) and **≤5 s** on the fsnotify path — and `emit`
  runs within its ~200 ms budget while always exiting 0, so it never delays a
  Claude Code session. Recorded measurements from a local end-to-end run are in
  [docs/smoke-2026-07-17.md](docs/smoke-2026-07-17.md).

  ## Known limitations (v1)

  - **`Ctrl+B` background gap:** backgrounding a running shell with `Ctrl+B` has
    no instant hook, so a `PreToolUse(Bash)` whose `PostToolUse` never arrives
    stays shown as a running shell (this is the correct, honest behavior).
  - **Transcript enrichment is best-effort:** the `~/.claude/projects/*.jsonl`
    schema is not an official contract; if it changes, only title/model
    enrichment is lost — hook-based monitoring is unaffected.
  - **Workflow hooks depend on Claude Code version:** `TaskCreated` /
    `TaskCompleted` mapping targets Claude Code 2.1.201; older/newer versions may
    differ.
  - **Read-only, localhost-only:** v1 monitors only (no stop/kill), binds only to
    `127.0.0.1`, and has no auth.

  ## Uninstall

  ```powershell
  ccmon uninstall
  ```

  Removes only the entries `ccmon install` added; every other hook in your
  `settings.json` is left byte-for-byte intact. The `.bak` backup taken at first
  install is left in place.

  ## License

  MIT — see [LICENSE](LICENSE).
  ````

- [ ] **Doğrula (GREEN).** Zorunlu bölümlerin ve komutların varlığını teyit et:
  ```powershell
  Test-Path README.md
  $patterns = '## Why','## Install','## Quick start','## Known limitations','## Uninstall','ccmon install','ccmon serve','ccmon tui','go install github.com/BahtiyarB/ccmon'
  ($patterns | Where-Object { Select-String -Path README.md -Pattern $_ -SimpleMatch -Quiet }).Count
  ```
  Beklenen: birinci çıktı `True`; sayım çıktısı `9` (dokuz kalıbın hepsi en az bir kez bulunur — her kalıp, kaç ayrı satırda geçtiğine bakılmaksızın bir kez sayılır; bu yüzden düz `Select-String … | Measure-Object` kullanılmaz: o, kalıpları değil eşleşen satırları sayardı ve bu README için 12 döndürürdü). Ayrıca hiçbir `TODO`/`TBD` kalmamalı:
  ```powershell
  (Select-String -Path README.md -Pattern 'TODO|TBD').Count
  ```
  Beklenen: `0`.

- [ ] **Commit.**
  ```powershell
  git add README.md
  git commit -m @'
  docs: add README with install, quick start, architecture, and limits

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>
  '@
  ```

---

### Task 6: Nihai doğrulama kapısı + kapanış

**Files:**
- Modify: `docs/smoke-2026-07-17.md` (bölüm D — sonuç)

Bu görev, master global kapısını (test + vet + lefthook) çalıştırır, sonucu kaydeder ve duman testinin gerçek `claude` yan etkisini geri alır.

- [ ] **(RED)** Bölüm D onay kutularının işaretsiz olduğunu doğrula:
  ```powershell
  Select-String -Path docs/smoke-2026-07-17.md -Pattern '## D\.' -Context 0,7
  ```
  Beklenen: `- [ ]` işaretsiz kutular.

- [ ] **Tam doğrulama paketini koş.** Repo kökünde:
  ```powershell
  go test ./...
  go vet ./...
  gofmt -l .
  lefthook run pre-commit
  ```
  Beklenen (GREEN): `go test` tüm paketlerde `ok`; `go vet` çıktısız (exit 0); `gofmt -l .` hiçbir satır basmaz; `lefthook run pre-commit` üç kontrolü (vet + test + gofmt) yeşil koşar. Herhangi biri kırmızıysa dur, kök nedeni düzelt, tekrar koş.

- [ ] **Duman yan etkisini geri al.** Gerçek makinede hook'ları söküp doğrula:
  ```powershell
  $bin = Join-Path (& go env GOPATH) 'bin\ccmon.exe'
  & $bin uninstall
  & $bin doctor
  ```
  Beklenen: `uninstall` yalnız ccmon girişlerini kaldırır; `doctor` artık hook'ların kurulu olmadığını (✗ hooks) ama diğer denetimlerin (binary, spool, ~/.claude) tutarlı olduğunu raporlar. Not: kurulu kalması istenirse bu adım atlanabilir; duman testi temizliği için yapılır.

- [ ] **Sonucu kaydet.** `docs/smoke-2026-07-17.md` bölüm D'deki beş onay kutusunu işaretle (`- [x]`) ve gerçek kapı çıktılarını (test/vet/lefthook özet satırları) altına yapıştır.

- [ ] **Doğrula (GREEN).** Tüm kutuların işaretli olduğunu teyit et:
  ```powershell
  (Select-String -Path docs/smoke-2026-07-17.md -Pattern '- \[x\]').Count
  ```
  Beklenen: `>= 5` (bölüm D'nin beş kriteri işaretli).

- [ ] **Commit.**
  ```powershell
  git add docs/smoke-2026-07-17.md
  git commit -m @'
  chore: record final verification gates green and close v1 smoke

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>
  '@
  ```

---

## Kabul Kriterleri Eşlemesi

| # | Kabul Kriteri (issue 010) | Karşılayan görev(ler) |
|---|---|---|
| 1 | Duman senaryosu adım adım koşuldu, her adım çıktısı kaydedildi (`docs/smoke-2026-MM-DD.md`) | Task 1 (runbook `docs/smoke-2026-07-17.md`), Task 3 (web paneli, gerçek oturum), Task 4 (TUI, gerçek oturum) |
| 2 | Gecikme ölçümleri hedef içinde (≤2 sn dürtme / ≤5 sn fsnotify) | Task 2 (otomatik ölçüm: dürtme + fsnotify + emit bütçesi); Task 3 (gerçek oturumla niteliksel teyit) |
| 3 | README ile sıfırdan kurulum, dokümana bakan biri tarafından tamamlanabilir | Task 5 (README: install, 3-komut hızlı başlangıç, mimari + spec linki, ekran görüntüleri, bilinen sınırlar, uninstall) |
| 4 | Tüm testler + `go vet` + lefthook yeşil | Task 6 (nihai kapı: `go test ./...` + `go vet ./...` + `gofmt -l` + `lefthook run pre-commit`); Baseline (başlangıç yeşili) |
| — | PRD başarı ölçütü 1-2 ölçümü README'ye not edildi | Task 2 (ölçüm) + Task 5 (README §Performance, smoke dokümanına link) + Task 6 (sonuç kaydı) |
