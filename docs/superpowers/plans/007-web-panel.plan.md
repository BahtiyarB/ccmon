# Issue 007 — Web Panel Implementation Plan

> **For agentic workers:** Execute task-by-task with checkbox tracking. Baseline: all existing tests green before starting.

**Goal:** `ccmon serve`'e `go:embed` ile gömülü, çerçevesiz (vanilla JS + SSE) canlı bir web paneli eklemek: durum gruplu oturum listesi, oturum genişletme → görev satırları, görev tıklama → çıktı görünümü (canlı tail) ve `prefers-color-scheme` ile koyu/açık tema. Panel yalnız `/api/*` uçlarını ve kendi statik varlıklarını (aynı origin) kullanır; harici kaynak yoktur (CSP dostu).

**Architecture:** Panel üç statik dosyadan oluşur (`web/index.html`, `web/style.css`, `web/app.js`); `web/embed.go` bunları `go:embed` ile paketleyip `http.FileServer` döndüren bir `Handler()` sunar. Issue 006'nın `internal/api` sunucusu yalnız `/api/*` rotalarını kaydeder; bu issue kök (`GET /`) rotasını `web.Handler()` ile bağlar, böylece `ccmon serve` aynı port üzerinden hem API'yi hem paneli sunar. Panel `EventSource("/api/events")` ile `state` olaylarına abone olup DOM'u yeniden çizer; görev çıktısını `GET /api/tasks/{id}/output?tail=200` ile çeker.

### Interfaces

**Consumes (önceki issue'lardan — master'dan aynen):**

`internal/api` (006):
```go
func NewServer(st *store.Store, extra []source.Source) *Server
func (s *Server) Run(ctx context.Context, port int) (actualPort int, err error)
// Uçlar: GET /api/state · GET /api/events (SSE, event:"state") · GET /api/tasks/{id}/output?tail=N · POST /api/nudge (204) · GET / (gömülü panel)
```

`internal/engine` (004) — panelin tükettiği JSON şekli:
```go
type Task struct {
	ID        string          `json:"id"`
	SessionID string          `json:"session_id"`
	Type      event.TaskType  `json:"type"`      // "shell" | "subagent" | "workflow"
	Title     string          `json:"title"`
	Status    TaskState       `json:"status"`    // "running" | "completed" | "failed" | "stopped"
	StartedAt time.Time       `json:"started_at"`
	EndedAt   time.Time       `json:"ended_at,omitzero"`
	OutputRef string          `json:"output_ref,omitempty"`
}

type Session struct {
	ID           string        `json:"id"`
	Harness      string        `json:"harness"`
	Project      string        `json:"project"`
	Title        string        `json:"title"`
	Status       SessionStatus `json:"status"`        // "working" | "waiting_input" | "idle" | "stale" | "ended"
	LastActivity time.Time     `json:"last_activity"`
	Tasks        []Task        `json:"tasks"`
}

type State struct {
	Sessions    []Session `json:"sessions"` // grup sırası: working, waiting_input, idle, stale, ended; grup içi LastActivity azalan
	GeneratedAt time.Time `json:"generated_at"`
}
```

`internal/store` (002) — yalnız S4 testinde sunucu kurmak için:
```go
func New(dir string) *Store
```

**Produces (sonraki issue'ların dayandığı — bu planda tanımlanır; master `web` paketine imza kilitlemez):**

`web` (bu issue):
```go
package web
func Handler() http.Handler // gömülü index.html/app.js/style.css'i aynı origin'den sunar
```
Issue 010 (e2e + README) `ccmon serve` → tarayıcı panelini görsel ve ağ-sekmesi doğrulamasıyla tüketir. `internal/api/server.go` kök rotası (`GET /`) bu issue'da `web.Handler()`'a bağlanır.

---

### Task 1: Panel statik varlıkları (HTML + CSS + vanilla-JS SSE istemcisi)

Bu görev üç statik dosyayı son haliyle yazar. Spec §9 uyarınca panel JS'i seam DEĞİLDİR; birim test yazılmaz. Doğrulama: dosyaların varlığı + "harici kaynak yok" (CSP/ağ kriteri) taraması. İşlevsel doğrulama Görev 2 (S4 gömme testi) ve Görev 3 (insan görsel kontrolü) ile yapılır.

**Files:**
- Create: `web/index.html`
- Create: `web/style.css`
- Create: `web/app.js`

**Steps:**

- [ ] **1.1** `web/index.html` dosyasını oluştur (tam içerik):

```html
<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <meta http-equiv="Content-Security-Policy" content="default-src 'self'; img-src 'self' data:">
  <link rel="icon" href="data:,">
  <title>ccmon</title>
  <link rel="stylesheet" href="/style.css">
</head>
<body>
  <header class="topbar">
    <h1>ccmon</h1>
    <span id="conn" class="conn conn--off">connecting…</span>
  </header>

  <main id="app" class="app">
    <div id="sessions" class="sessions"></div>
    <p id="empty" class="empty" hidden>No sessions yet. Run <code>ccmon install</code>, then start a Claude Code session.</p>
  </main>

  <aside id="output" class="output" hidden aria-live="polite">
    <div class="output__head">
      <span id="output-title" class="output__title"></span>
      <button id="output-close" class="output__close" type="button">×</button>
    </div>
    <pre id="output-body" class="output__body"></pre>
  </aside>

  <script src="/app.js"></script>
</body>
</html>
```

- [ ] **1.2** `web/style.css` dosyasını oluştur (tam içerik; açık tema varsayılan, `prefers-color-scheme: dark` ile koyu tema):

```css
:root {
  --bg: #f6f7f9;
  --panel: #ffffff;
  --panel-2: #f0f2f5;
  --border: #d8dce2;
  --text: #1b1f24;
  --muted: #616b76;
  --accent: #2563eb;
  --working: #2563eb;
  --waiting: #b45309;
  --idle: #6b7280;
  --stale: #b91c1c;
  --ended: #4b5563;
  --ok: #15803d;
  --fail: #b91c1c;
  --mono: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  --sans: system-ui, -apple-system, "Segoe UI", Roboto, sans-serif;
}
@media (prefers-color-scheme: dark) {
  :root {
    --bg: #0f1115;
    --panel: #171a21;
    --panel-2: #1e222b;
    --border: #2a2f3a;
    --text: #e6e9ef;
    --muted: #99a2b0;
    --accent: #60a5fa;
    --working: #60a5fa;
    --waiting: #fbbf24;
    --idle: #9ca3af;
    --stale: #f87171;
    --ended: #9ca3af;
    --ok: #4ade80;
    --fail: #f87171;
  }
}
* { box-sizing: border-box; }
body { margin: 0; font-family: var(--sans); background: var(--bg); color: var(--text); }
.topbar {
  display: flex; align-items: center; gap: .75rem;
  padding: .6rem 1rem; border-bottom: 1px solid var(--border);
  background: var(--panel); position: sticky; top: 0; z-index: 2;
}
.topbar h1 { font-size: 1rem; margin: 0; letter-spacing: .04em; }
.conn { font-size: .72rem; padding: .1rem .5rem; border-radius: 999px; border: 1px solid var(--border); color: var(--muted); }
.conn--on { color: var(--ok); border-color: var(--ok); }
.conn--off { color: var(--stale); border-color: var(--stale); }
.app { padding: 1rem; max-width: 900px; margin: 0 auto; }
.empty { color: var(--muted); text-align: center; margin-top: 3rem; }
.group { margin-bottom: 1.5rem; }
.group__head { display: flex; align-items: center; gap: .5rem; margin: 0 0 .5rem; font-size: .8rem; text-transform: uppercase; letter-spacing: .06em; color: var(--muted); }
.group__count { color: var(--muted); font-weight: 400; }
.session { border: 1px solid var(--border); border-radius: 8px; background: var(--panel); margin-bottom: .5rem; overflow: hidden; }
.session__head {
  display: flex; align-items: center; gap: .6rem; width: 100%; text-align: left;
  padding: .6rem .8rem; background: none; border: none; color: inherit; cursor: pointer; font: inherit;
}
.session__head:hover { background: var(--panel-2); }
.dot { width: .6rem; height: .6rem; border-radius: 50%; flex: none; }
.dot--working { background: var(--working); }
.dot--waiting_input { background: var(--waiting); }
.dot--idle { background: var(--idle); }
.dot--stale { background: var(--stale); }
.dot--ended { background: var(--ended); }
.session__title { font-weight: 600; flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.session__project { color: var(--muted); font-size: .78rem; margin-right: .4rem; }
.badge { font-size: .66rem; padding: .05rem .4rem; border-radius: 4px; border: 1px solid var(--stale); color: var(--stale); text-transform: uppercase; }
.dur { font-variant-numeric: tabular-nums; color: var(--muted); font-size: .78rem; font-family: var(--mono); }
.tasks { list-style: none; margin: 0; padding: 0; border-top: 1px solid var(--border); }
.task {
  display: flex; align-items: center; gap: .5rem; width: 100%; text-align: left;
  padding: .45rem .8rem .45rem 1.6rem; background: none; border: none; border-bottom: 1px solid var(--border);
  color: inherit; cursor: pointer; font: inherit;
}
.task:last-child { border-bottom: none; }
.task:hover { background: var(--panel-2); }
.task__icon { font-family: var(--mono); color: var(--muted); width: 1.4rem; flex: none; text-align: center; }
.task__title { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: .85rem; }
.task__status { font-size: .72rem; }
.st--running { color: var(--working); }
.st--completed { color: var(--ok); }
.st--failed { color: var(--fail); }
.st--stopped { color: var(--muted); }
.output {
  position: fixed; right: 0; top: 0; bottom: 0; width: min(560px, 90vw);
  background: var(--panel); border-left: 1px solid var(--border);
  display: flex; flex-direction: column; z-index: 3; box-shadow: -8px 0 24px rgba(0,0,0,.18);
}
.output__head { display: flex; align-items: center; gap: .5rem; padding: .6rem .8rem; border-bottom: 1px solid var(--border); }
.output__title { flex: 1; font-family: var(--mono); font-size: .82rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.output__close { background: none; border: none; color: var(--muted); font-size: 1.2rem; cursor: pointer; line-height: 1; }
.output__body { margin: 0; padding: .8rem; overflow: auto; flex: 1; font-family: var(--mono); font-size: .8rem; white-space: pre-wrap; word-break: break-word; }
```

- [ ] **1.3** `web/app.js` dosyasını oluştur (tam içerik; SSE istemcisi + render + çıktı çekmecesi):

```js
"use strict";

// ccmon web panel — vanilla JS, SSE-driven. Data comes only from /api/*.

const GROUPS = [
  { key: "working", label: "Working", match: (s) => s.status === "working" || s.status === "stale" },
  { key: "waiting_input", label: "Waiting for input", match: (s) => s.status === "waiting_input" },
  { key: "idle", label: "Idle", match: (s) => s.status === "idle" },
  { key: "ended", label: "Done", match: (s) => s.status === "ended" },
];

const TASK_ICON = { shell: "$", subagent: "◆", workflow: "⚙" };

const el = {
  sessions: document.getElementById("sessions"),
  empty: document.getElementById("empty"),
  conn: document.getElementById("conn"),
  output: document.getElementById("output"),
  outputTitle: document.getElementById("output-title"),
  outputBody: document.getElementById("output-body"),
  outputClose: document.getElementById("output-close"),
};

const expanded = new Set(); // expanded session ids
let openTaskId = null;      // task id whose output is shown
let lastState = { sessions: [] };

function fmtDur(ms) {
  if (ms < 0) ms = 0;
  const s = Math.floor(ms / 1000);
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = s % 60;
  if (h > 0) return h + "h " + String(m).padStart(2, "0") + "m";
  if (m > 0) return m + "m " + String(sec).padStart(2, "0") + "s";
  return sec + "s";
}

function parseTS(v) {
  const t = Date.parse(v);
  return Number.isNaN(t) ? 0 : t;
}

// A timestamp is "zero" when absent or the Go zero value.
function isZeroTS(v) {
  return !v || v.startsWith("0001-01-01");
}

function render(state) {
  lastState = state;
  const sessions = Array.isArray(state.sessions) ? state.sessions : [];
  el.sessions.replaceChildren();

  if (sessions.length === 0) {
    el.empty.hidden = false;
    return;
  }
  el.empty.hidden = true;

  for (const g of GROUPS) {
    const items = sessions.filter(g.match);
    if (items.length === 0) continue;

    const group = document.createElement("section");
    group.className = "group";
    const head = document.createElement("h2");
    head.className = "group__head";
    head.textContent = g.label;
    const count = document.createElement("span");
    count.className = "group__count";
    count.textContent = "(" + items.length + ")";
    head.append(count);
    group.append(head);

    for (const s of items) group.append(renderSession(s));
    el.sessions.append(group);
  }
  updateDurations();
}

function renderSession(s) {
  const card = document.createElement("div");
  card.className = "session";

  const head = document.createElement("button");
  head.className = "session__head";
  head.type = "button";

  const dot = document.createElement("span");
  dot.className = "dot dot--" + s.status;
  head.append(dot);

  const title = document.createElement("span");
  title.className = "session__title";
  title.textContent = s.title || s.id;
  head.append(title);

  if (s.project) {
    const proj = document.createElement("span");
    proj.className = "session__project";
    proj.textContent = s.project;
    head.append(proj);
  }

  if (s.status === "stale") {
    const badge = document.createElement("span");
    badge.className = "badge";
    badge.textContent = "stale";
    head.append(badge);
  }

  const dur = document.createElement("span");
  dur.className = "dur";
  dur.dataset.start = String(parseTS(s.last_activity));
  head.append(dur);

  head.addEventListener("click", () => {
    if (expanded.has(s.id)) expanded.delete(s.id);
    else expanded.add(s.id);
    render(lastState);
  });
  card.append(head);

  if (expanded.has(s.id) && Array.isArray(s.tasks) && s.tasks.length > 0) {
    const list = document.createElement("ul");
    list.className = "tasks";
    for (const t of s.tasks) list.append(renderTask(t));
    card.append(list);
  }
  return card;
}

function renderTask(t) {
  const li = document.createElement("li");
  const btn = document.createElement("button");
  btn.className = "task";
  btn.type = "button";

  const icon = document.createElement("span");
  icon.className = "task__icon";
  icon.textContent = TASK_ICON[t.type] || "•";
  btn.append(icon);

  const title = document.createElement("span");
  title.className = "task__title";
  title.textContent = t.title || t.id;
  btn.append(title);

  const status = document.createElement("span");
  status.className = "task__status st--" + t.status;
  status.textContent = t.status;
  btn.append(status);

  const dur = document.createElement("span");
  dur.className = "dur";
  dur.dataset.start = String(parseTS(t.started_at));
  if (!isZeroTS(t.ended_at)) dur.dataset.end = String(parseTS(t.ended_at));
  btn.append(dur);

  btn.addEventListener("click", () => openOutput(t));
  li.append(btn);
  return li;
}

function updateDurations() {
  const now = Date.now();
  for (const d of document.querySelectorAll(".dur")) {
    const start = Number(d.dataset.start) || 0;
    if (start === 0) { d.textContent = ""; continue; }
    const end = d.dataset.end ? Number(d.dataset.end) : now;
    d.textContent = fmtDur(end - start);
  }
}

function openOutput(t) {
  openTaskId = t.id;
  el.output.hidden = false;
  el.outputTitle.textContent = t.title || t.id;
  loadOutput();
}

async function loadOutput() {
  if (openTaskId === null) return;
  try {
    const resp = await fetch("/api/tasks/" + encodeURIComponent(openTaskId) + "/output?tail=200");
    if (!resp.ok) {
      el.outputBody.textContent = resp.status === 404 ? "(task not found)" : "(no output)";
      return;
    }
    const text = await resp.text();
    el.outputBody.textContent = text.length ? text : "(no output yet)";
    el.outputBody.scrollTop = el.outputBody.scrollHeight;
  } catch (e) {
    el.outputBody.textContent = "(failed to load output)";
  }
}

function closeOutput() {
  openTaskId = null;
  el.output.hidden = true;
}
el.outputClose.addEventListener("click", closeOutput);

function setConn(on) {
  el.conn.textContent = on ? "live" : "offline";
  el.conn.className = "conn " + (on ? "conn--on" : "conn--off");
}

function connect() {
  const es = new EventSource("/api/events");
  es.addEventListener("open", () => setConn(true));
  es.addEventListener("error", () => setConn(false));
  es.addEventListener("state", (ev) => {
    try {
      render(JSON.parse(ev.data));
      if (openTaskId !== null) loadOutput();
    } catch (e) { /* ignore malformed frame */ }
  });
}

// Initial snapshot, then live updates.
fetch("/api/state").then((r) => r.json()).then(render).catch(() => {});
connect();
setInterval(updateDurations, 1000);
```

- [ ] **1.4** Harici kaynak olmadığını doğrula (CSP / "yalnız /api/*" kriterinin statik yönü). PowerShell'de çalıştır:

```powershell
Select-String -Path web\index.html, web\app.js, web\style.css -Pattern 'https?://|//cdn|@import\s+url'
```

Beklenen: **çıktı yok** (hiç eşleşme yok). Tüm başvurular kök-göreli aynı origin: `/style.css`, `/app.js`, `/api/...`. Not: `data:,` favicon inline'dır, ağ isteği doğurmaz.

- [ ] **1.5** Commit et:

```powershell
git add web/index.html web/style.css web/app.js
git commit -m @'
feat(web): add embedded serve panel assets (html, css, vanilla-js SSE client)

Status-grouped session list, expandable task rows, task output drawer with
live tail, and prefers-color-scheme dark/light theming. No external
resources; data flows only through /api/* on the same origin.

Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>
'@
```

---

### Task 2: Gömme + kök rota bağlama (S4 seam)

`web` paketini `go:embed` ile kur, `internal/api` sunucusunun kök rotasını (`GET /`) panele bağla ve S4 (`httptest`/gerçek localhost) testiyle "sunucu paneli sunuyor" davranışını doğrula. Bu, issue 007'nin tek otomatik testidir (spec §9: panel davranışı S4 API testleriyle doğrulanır).

**Files:**
- Create: `web/embed.go`
- Modify: `internal/api/server.go`
- Test: `internal/api/embed_test.go`

**Steps:**

- [ ] **2.1** Önce başarısız testi yaz. `internal/api/embed_test.go` (tam içerik):

```go
package api_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/BahtiyarB/ccmon/internal/api"
	"github.com/BahtiyarB/ccmon/internal/store"
)

// S4: `ccmon serve` serves the embedded panel at the site root and exposes
// its static assets on the same origin.
func TestServeEmbeddedPanel(t *testing.T) {
	t.Setenv("CCMON_DIR", t.TempDir())
	st := store.New(t.TempDir())
	srv := api.NewServer(st, nil)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	port, err := srv.Run(ctx, 0)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", port)

	cases := []struct {
		path        string
		wantBodySub string // substring expected in body ("" = skip body check)
		wantCTSub   string // substring expected in Content-Type
	}{
		{"/", `id="app"`, "text/html"},
		{"/app.js", "", "javascript"},
		{"/style.css", "", "css"},
	}
	for _, tc := range cases {
		resp, err := http.Get(base + tc.path)
		if err != nil {
			t.Fatalf("GET %s: %v", tc.path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s: status = %d, want 200", tc.path, resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, tc.wantCTSub) {
			t.Errorf("GET %s: Content-Type = %q, want substring %q", tc.path, ct, tc.wantCTSub)
		}
		if tc.wantBodySub != "" && !strings.Contains(string(body), tc.wantBodySub) {
			t.Errorf("GET %s: body missing %q", tc.path, tc.wantBodySub)
		}
	}
}
```

- [ ] **2.2** Testi çalıştır, RED gör. PowerShell:

```powershell
go test ./internal/api/ -run TestServeEmbeddedPanel -v
```

Beklenen çıktı (kök rota henüz bağlı değil, `ServeMux` 404 döner):

```
=== RUN   TestServeEmbeddedPanel
    embed_test.go:44: GET /: status = 404, want 200
    embed_test.go:47: GET /: Content-Type = "text/plain; charset=utf-8", want substring "text/html"
    embed_test.go:50: GET /: body missing `id="app"`
    embed_test.go:44: GET /app.js: status = 404, want 200
    embed_test.go:44: GET /style.css: status = 404, want 200
--- FAIL: TestServeEmbeddedPanel (0.0Xs)
FAIL
```

- [ ] **2.3** `web/embed.go` dosyasını oluştur (tam içerik). MIME tipleri `init()` içinde açıkça kaydedilir; aksi halde Windows kayıt defteri `.js` için `text/plain` bildirebilir:

```go
// Package web bundles the ccmon serve web panel as embedded static assets.
package web

import (
	"embed"
	"mime"
	"net/http"
)

//go:embed index.html app.js style.css
var assets embed.FS

func init() {
	// Force correct MIME types regardless of the host OS registry
	// (Windows can otherwise report text/plain for .js / .css).
	mime.AddExtensionType(".html", "text/html; charset=utf-8")
	mime.AddExtensionType(".js", "text/javascript; charset=utf-8")
	mime.AddExtensionType(".css", "text/css; charset=utf-8")
}

// Handler returns an http.Handler that serves the embedded panel assets.
// A request for "/" serves index.html; "/app.js" and "/style.css" serve
// their respective files.
func Handler() http.Handler {
	return http.FileServer(http.FS(assets))
}
```

- [ ] **2.4** `internal/api/server.go`'yu değiştir. Import bloğuna `web` paketini ekle:

```go
"github.com/BahtiyarB/ccmon/web"
```

`*http.ServeMux`'ın kurulduğu ve `/api/state` gibi rotaların kaydedildiği yerde, tüm `/api/*` kayıtlarından SONRA kök panel rotasını ekle:

```go
// Embedded web panel (issue 007). Registered last so /api/* patterns,
// which are more specific, always win.
mux.Handle("/", web.Handler())
```

(Mimari varsayımı: 006 sunucusu kök rotayı henüz kaydetmez; yalnızca `/api/*` rotaları kayıtlıdır. Eğer server.go zaten bir `/` rotası kaydediyorsa, o kaydın gövdesini `web.Handler()` kullanacak biçimde güncelle — çift kayıt `ServeMux` panic'ine yol açar.)

- [ ] **2.5** Testi tekrar çalıştır, GREEN gör. PowerShell:

```powershell
go test ./internal/api/ -run TestServeEmbeddedPanel -v
```

Beklenen çıktı:

```
=== RUN   TestServeEmbeddedPanel
--- PASS: TestServeEmbeddedPanel (0.0Xs)
PASS
ok  	github.com/BahtiyarB/ccmon/internal/api	0.0Xs
```

- [ ] **2.6** Tüm testler + statik denetimler yeşil mi doğrula. PowerShell:

```powershell
go build ./... ; if ($?) { go vet ./... } ; if ($?) { go test ./... }
```

Beklenen: derleme hatasız, `vet` temiz, tüm paketlerde `ok`/`PASS`.

- [ ] **2.7** Commit et:

```powershell
git add web/embed.go internal/api/server.go internal/api/embed_test.go
git commit -m @'
feat(api): serve embedded web panel at root via go:embed

Add web package that embeds index.html/app.js/style.css and exposes
Handler(); wire it to GET / in the serve mux after the /api/* routes.
S4 test asserts the root and static assets are served with correct
status and content types.

Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>
'@
```

---

### Task 3: Elle görsel ve işlevsel doğrulama (fixture spool + tarayıcı)

Kabul kriterlerinin insan doğrulaması gereken kısımlarını gerçek `ccmon serve` üzerinde koştur: doğru gruplama, SSE canlı güncelleme, görev çıktısı canlı akışı, koyu/açık tema okunaklılığı ve panelin yalnız `/api/*` veri uçlarını kullandığı (ağ sekmesi). Ekran görüntüleriyle belgele.

**Files:**
- Create: `docs/screenshots/panel-light.png`
- Create: `docs/screenshots/panel-dark.png`

**Steps:**

- [ ] **3.1** Binary'yi derle. PowerShell:

```powershell
go build -o ccmon.exe ./cmd/ccmon
```

- [ ] **3.2** Dört durum grubunu (working + stale, waiting_input, idle, ended) kapsayan fixture spool'u ve bir çıktı dosyasını üret. PowerShell (zaman damgaları "şimdi"ye göreli hesaplanır; böylece engine eşikleri — IdleAfter 5 dk, StaleAfter 10 dk — beklenen grupları verir):

```powershell
$root = Join-Path $env:TEMP "ccmon-demo"
$events = Join-Path $root "events"
$tasks  = Join-Path $root "tasks"
New-Item -ItemType Directory -Force $events | Out-Null
New-Item -ItemType Directory -Force $tasks  | Out-Null

$outFile = Join-Path $tasks "a1.output"
Set-Content -Encoding utf8 $outFile "==> go build ./...`nbuilding internal/engine`nbuilding internal/api`nok`n(waiting for next line...)"
$outJson = ($outFile -replace '\\', '\\')

function iso([int]$sec) { (Get-Date).ToUniversalTime().AddSeconds($sec).ToString("yyyy-MM-ddTHH:mm:ssZ") }
$day = (Get-Date).ToUniversalTime().ToString("yyyy-MM-dd")
$file = Join-Path $events "$day.jsonl"

$lines = @(
  '{"v":1,"ts":"'+(iso -30)+'","harness":"claude-code","session_id":"A","project":"demo-alpha","kind":"prompt_submitted","raw":{"prompt":"Refactor the auth module"}}'
  '{"v":1,"ts":"'+(iso -20)+'","harness":"claude-code","session_id":"A","project":"demo-alpha","kind":"task_started","task":{"id":"a1","type":"shell","title":"go build ./...","output_ref":"'+$outJson+'"}}'
  '{"v":1,"ts":"'+(iso -180)+'","harness":"claude-code","session_id":"B","project":"demo-beta","kind":"prompt_submitted","raw":{"prompt":"Write tests for the store package"}}'
  '{"v":1,"ts":"'+(iso -120)+'","harness":"claude-code","session_id":"B","project":"demo-beta","kind":"turn_ended","raw":{}}'
  '{"v":1,"ts":"'+(iso -1200)+'","harness":"claude-code","session_id":"C","project":"demo-gamma","kind":"prompt_submitted","raw":{"prompt":"Investigate the flaky CI job"}}'
  '{"v":1,"ts":"'+(iso -1140)+'","harness":"claude-code","session_id":"C","project":"demo-gamma","kind":"turn_ended","raw":{}}'
  '{"v":1,"ts":"'+(iso -900)+'","harness":"claude-code","session_id":"D","project":"demo-delta","kind":"prompt_submitted","raw":{"prompt":"Draft the release notes"}}'
  '{"v":1,"ts":"'+(iso -60)+'","harness":"claude-code","session_id":"D","project":"demo-delta","kind":"session_ended","raw":{}}'
  '{"v":1,"ts":"'+(iso -900)+'","harness":"claude-code","session_id":"E","project":"demo-epsilon","kind":"prompt_submitted","raw":{"prompt":"Long migration that crashed"}}'
  '{"v":1,"ts":"'+(iso -880)+'","harness":"claude-code","session_id":"E","project":"demo-epsilon","kind":"task_started","task":{"id":"e1","type":"subagent","title":"schema migration","output_ref":""}}'
)
Set-Content -Encoding utf8 $file ($lines -join "`n")
Write-Host "Fixture written to $file"
```

Beklenen gruplama: **Working** → A (shell görevi `running`) + E (stale rozeti, açık görev `stopped`); **Waiting for input** → B; **Idle** → C; **Done** → D.

- [ ] **3.3** Sunucuyu fixture dizinine yönlendirip başlat. PowerShell (ayrı bir pencerede ya da arka planda):

```powershell
$env:CCMON_DIR = Join-Path $env:TEMP "ccmon-demo"
.\ccmon.exe serve --port 8787
```

- [ ] **3.4** Tarayıcıda `http://127.0.0.1:8787/` aç. **Kabul Kriteri 1**'i doğrula: dört grup başlığı doğru oturumlarla görünür; A ve E "Working" altında, E'de kırmızı `stale` rozeti; proje adları, başlıklar ve canlı süre sayaçları görünür.

- [ ] **3.5** **Kabul Kriteri 2 (SSE)**'yi doğrula: yeni bir olay ekle ve sayfayı YENİLEMEDEN listenin güncellendiğini gör (≤1 sn). PowerShell:

```powershell
$root = Join-Path $env:TEMP "ccmon-demo"
$day  = (Get-Date).ToUniversalTime().ToString("yyyy-MM-dd")
$file = Join-Path $root "events\$day.jsonl"
$now  = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
Add-Content -Encoding utf8 $file ('{"v":1,"ts":"'+$now+'","harness":"claude-code","session_id":"F","project":"demo-zeta","kind":"prompt_submitted","raw":{"prompt":"Brand new session appeared live"}}')
```

Panelde "Working" grubunda yeni `demo-zeta` oturumunun anında belirdiğini doğrula. Sağ üstteki durum rozeti `live` (yeşil) olmalı.

- [ ] **3.6** **Kabul Kriteri 3 (çıktı)**'yı doğrula: A oturumunu genişlet, `go build ./...` görevine tıkla; sağ çekmecede son satırların göründüğünü gör. Çıktı dosyasına satır ekleyip canlı tail'i doğrula:

```powershell
$outFile = Join-Path $env:TEMP "ccmon-demo\tasks\a1.output"
Add-Content -Encoding utf8 $outFile "==> appended live line at $(Get-Date -Format HH:mm:ss)"
```

Bir sonraki SSE `state` olayında (veya en geç ~5 sn içinde) çekmecenin yeni satırı gösterip en alta kaydırdığını doğrula.

- [ ] **3.7** **Kabul Kriteri 5 (yalnız /api/*)**'i doğrula: DevTools → Network sekmesini aç, sayfayı yenile. Yalnız şu istekler görünmeli: `/` (belge), `/style.css`, `/app.js` (panelin kendi statik varlıkları) ve veri için `/api/state`, `/api/events`, `/api/tasks/a1/output?tail=200`. Harici (CDN/başka origin) istek OLMAMALI. Favicon isteği görünmemeli (`data:,` inline).

- [ ] **3.8** **Kabul Kriteri 4 (tema)**'yı doğrula ve ekran görüntüsü al. DevTools → Rendering → "Emulate CSS prefers-color-scheme" ile açık ve koyu temayı sırayla uygula (ya da OS temasını değiştir). Her ikisinde de metin/rozet/renk kontrastının okunaklı olduğunu doğrula. `docs/screenshots/` altına kaydet:
  - `docs/screenshots/panel-light.png`
  - `docs/screenshots/panel-dark.png`

- [ ] **3.9** Sunucuyu durdur (serve penceresinde `Ctrl+C`) ve ekran görüntülerini commit et:

```powershell
git add docs/screenshots/panel-light.png docs/screenshots/panel-dark.png
git commit -m @'
docs(web): document panel dark/light verification with screenshots

Manual S4 + visual verification of the embedded serve panel: status
grouping, live SSE updates, task output tail, and prefers-color-scheme
theming, captured in light and dark modes.

Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>
'@
```

---

## Kabul Kriterleri Eşlemesi

| # | Kabul Kriteri (issue 007) | Karşılayan görev |
|---|---|---|
| 1 | `ccmon serve` → tarayıcıda panel açılır, fixture spool'daki oturum/görevler doğru gruplarda görünür | Görev 1 (grup render'ı), Görev 2 (kök rota/gömme sunumu), Görev 3.1–3.4 (elle doğrulama) |
| 2 | Yeni olay eklenince sayfa yenilenmeden liste güncellenir (SSE) | Görev 1 (`EventSource("/api/events")` + `state` render), Görev 3.5 (elle doğrulama) |
| 3 | Görev tıklanınca çıktı görünür ve canlı akar | Görev 1 (çıktı çekmecesi + `/api/tasks/{id}/output?tail=200` + SSE'de yeniden yükleme), Görev 3.6 (elle doğrulama) |
| 4 | Koyu/açık tema ikisinde de okunaklı (ekran görüntüsüyle belgelenir) | Görev 1 (`prefers-color-scheme` + CSS değişkenleri), Görev 3.8 (ekran görüntüleri) |
| 5 | Panel yalnız `/api/*` uçlarını kullanır (ağ sekmesiyle doğrulanır) | Görev 1 (yalnız kök-göreli aynı origin başvurular), Görev 1.4 (harici kaynak taraması), Görev 2 (aynı origin gömme sunumu), Görev 3.7 (ağ sekmesi doğrulaması) |
