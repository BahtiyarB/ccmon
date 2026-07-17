# ccmon — Tasarım Dokümanı

*Tarih: 2026-07-17 · Durum: Onaylandı (brainstorming tamamlandı) · Sonraki adım: tdd-workflow Adım 2 (PRD & Issues)*

## 1. Amaç ve Arka Plan

Claude Desktop'ın "Tasks" paneli benzeri bir arka-plan-görev izleme yüzeyini, **IDE'den ve harness'tan bağımsız, jenerik bir araç** olarak inşa etmek. Desktop'ın iç altyapısı (ccd_session, Claude Browser/Preview MCP'leri) üçüncü taraflara kapalı; bu araç aynı bilgiyi **Claude Code CLI'nin resmî genişleme noktalarından** (hook'lar) ve diskteki durumdan türetir. Araştırma raporu: `D:\AI\Projects\Tmp\claude-code-vscode-background-tasks-arastirma.md`.

**Başarı ölçütü:** VS Code (veya herhangi bir IDE/terminal) içinde çalışan Claude Code oturumlarının ve içlerindeki arka plan görevlerinin (shell, subagent, workflow) canlı durumu; web paneli ve TUI üzerinden, hiçbir Claude Code oturumunu yavaşlatmadan/bozmadan izlenebilsin.

## 2. Gereksinim Kararları

| Karar | Seçim |
|---|---|
| Kapsam | Claude Code önce; **adapter mimarisi baştan** (çekirdek harness-agnostik) |
| Arayüz | **Web paneli + TUI birlikte** (ikisi de aynı çekirdeğin istemcisi) |
| İzleme kapsamı | **Makinedeki tüm oturumlar + içlerindeki görevler** (bg shell, subagent, workflow) |
| Eylemler | **v1 salt-okunur** + görev çıktısı görüntüleme; durdurma kapsam dışı |
| Stack | **Go** — tek statik binary, bubbletea TUI, go:embed web paneli |
| Mimari | **C — hibrit:** dosya-spool çekirdek + serve açıkken anlık dürtme |
| Ad / konum | **ccmon** — `D:\AI\Projects\ccmon`, bağımsız repo |
| Veri kaynağı kısıtı | Yalnız CLI özellikleri (hook'lar + disk); **Agent SDK kullanılmaz** |

## 3. Mimari

```
Claude Code CLI (herhangi bir terminal/IDE içinde)
  │ settings.json hook'ları: her olayda → "ccmon emit" (stdin'e hook JSON'ı)
  ▼
ccmon emit ──► ~/.ccmon/events/YYYY-MM-DD.jsonl   (append-only spool, jenerik şema)
  │              ▲                    ▲
  │ (dürtme)     │ fsnotify+tail      │ fsnotify+tail
  ▼              │                    │
ccmon serve ◄────┘              ccmon tui  (bağımsız — serve gerekmez)
  │ 127.0.0.1:port
  ├─ gömülü web paneli (go:embed)
  └─ HTTP API + SSE (canlı akış)
```

İlkeler:

- **Dayanıklılık:** Hook'lar her zaman dosyaya yazar; hiçbir bileşen ayakta olmasa da olay kaybolmaz.
- **Anlıklık:** `serve` açıkken `emit` localhost'a 100 ms zaman aşımlı, hatası yutulan bir dürtme atar; SSE istemcilere yayar. Dürtme ulaşmasa bile fsnotify ~anlık yakalar.
- **Bağımsız TUI:** `ccmon tui` state-engine kütüphanesini doğrudan kullanır; sunucu gerektirmez.
- **Adapter sınırı:** Çekirdek (`event`, `engine`, `store`, `api`, `tui`) Claude Code'u tanımaz; Claude bilgisi yalnız `source/claudecode` paketindedir.

Paket yapısı:

```
cmd/ccmon/            # main + alt komut kablolama
internal/event/       # jenerik olay şeması, JSONL encode/decode
internal/engine/      # saf reducer: []Event → State; canlılık kuralları
internal/store/       # spool append/tail/retention
internal/source/      # Source arayüzü
internal/source/claudecode/  # hook stdin parser + transcript okuyucu + install/uninstall
internal/api/         # HTTP + SSE handler'ları
internal/tui/         # bubbletea modeli
web/                  # gömülü panel (vanilla JS + SSE)
```

## 4. Veri Modeli

### 4.1 Olay şeması (spool satırı)

```json
{"v":1, "ts":"2026-07-17T12:00:00Z", "harness":"claude-code",
 "session_id":"abc", "project":"D:\\AI\\Projects\\X",
 "kind":"task_started",
 "task":{"id":"t1","type":"subagent","title":"docs deep-dive","output_ref":"C:\\...\\t1.output"},
 "raw":{}}
```

`task_ended` olayında `task.status` alanı bitiş nedenini taşır: `completed` | `failed` | `stopped`.

- `kind` enum: `session_started`, `session_ended`, `prompt_submitted`, `turn_ended`, `task_started`, `task_progress`, `task_ended`, `notification`.
  - `task_progress` v1 kaynaklarınca üretilmez; şemada rezervedir (gelecekte transcript adapter'ı üretebilir).
- `task` alanı yalnız `task_*` olaylarında dolu. `task.type`: `shell` | `subagent` | `workflow`.
- `raw`: harness'a özgü ham yük (kayıpsızlık; çekirdek yorumlamaz).
- Şema evrimi `v` alanıyla yönetilir; okuyucular bilinmeyen alanları yok sayar.

### 4.2 Türetilmiş durum (engine çıktısı)

- **Session:** `id`, `harness`, `project`, `title`, `status`, `last_activity`, görev listesi.
- **Task:** `id`, `session_id`, `type`, `title`, `status` (`running`|`completed`|`failed`|`stopped`), `started_at`, `ended_at`, `output_ref`.

### 4.3 Oturum durum makinesi ve canlılık

| Durum | Tanım |
|---|---|
| `working` | Son olay `prompt_submitted` veya görev/araç aktivitesi; tur sürüyor |
| `waiting_input` | `turn_ended` geldi veya `notification(agent_needs_input)` — kullanıcı bekleniyor |
| `idle` | `waiting_input` durumunda **5 dk'dan uzun** süredir yanıt yok |
| `stale` | `working` durumundayken **10 dk** hiç olay yok (çökme/kopma varsayımı) |
| `ended` | `session_ended` geldi |

Eşikler v1'de sabittir (yapılandırma kapsam dışı). `task_ended` hiç gelmeyen görev, oturumu `stale`/`ended` olduğunda `stopped` işaretlenir.

## 5. Claude Code Adapter'ı

### 5.1 Hook eşlemesi (birincil kaynak)

`ccmon install`'un `~/.claude/settings.json`'a eklediği girişler; hook komutu her olayda aynıdır: **mutlak yollu `ccmon emit`** (shell script yok — çapraz platform).

| Claude hook olayı | Jenerik olay | Not |
|---|---|---|
| `SessionStart` / `SessionEnd` | `session_started` / `session_ended` | Oturum kimliği + proje dizini |
| `UserPromptSubmit` | `prompt_submitted` | Oturum başlığı ilk prompt'tan türetilir (≤60 karakter) |
| `Stop` | `turn_ended` | → `waiting_input` |
| `SubagentStart` / `SubagentStop` | `task_started` / `task_ended` (type=`subagent`) | `agent_id`, `agent_transcript_path` → `output_ref` |
| `TaskCreated` / `TaskCompleted` | `task_started` / `task_ended` (type=`workflow`) | **Adım 2.5'te v2.1.201'de varlığı doğrulanacak** |
| `PreToolUse` / `PostToolUse` (matcher `Bash`) | `task_started` / `task_ended(status=completed)` (type=`shell`) | `tool_input.run_in_background` arka plan işareti |
| `PostToolUseFailure` (matcher `Bash`) | `task_ended(status=failed)` (type=`shell`) | Başarısız shell görevleri |
| `Notification` | `notification` | `agent_needs_input` → `waiting_input` |

Bilinen boşluk: `Ctrl+B` ile arka plana almanın anlık hook'u yok; `PostToolUse`'u gelmeyen `PreToolUse(Bash)` "çalışan shell" olarak kalır (doğru davranış).

### 5.2 Transcript okuyucu (ikincil kaynak)

`~/.claude/projects/*/*.jsonl` izlenir; amaç: (a) hook kurulumundan önce başlamış oturumların keşfi, (b) başlık/model zenginleştirmesi. v1'de bu kadarla sınırlı. Şema resmî sözleşme değildir; parser kırılırsa yalnız zenginleştirme kaybolur, hook tabanlı izleme etkilenmez.

### 5.3 Görev çıktısı

`output_ref` dosyası `GET /api/tasks/{id}/output?tail=N` ile ve TUI önizleme panelinde okunur. Dosya yoksa boş-ama-hatasız yanıt.

### 5.4 install / uninstall davranışı

- `install`: `settings.json`'ın `.bak` yedeğini alır; ccmon girişlerini ekler/günceller; **başka hook girişlerine dokunmaz**; idempotent.
- `uninstall`: yalnız ccmon'un eklediği girişleri söker.

## 6. CLI Sözleşmeleri

```
ccmon install          # hook'ları kur (yedek + idempotent)
ccmon uninstall        # yalnız ccmon girişlerini sök
ccmon doctor           # ✓/✗: binary yolu, hook'lar, spool yazılabilirliği, ~/.claude, serve durumu
ccmon emit             # (hook'lar çağırır) stdin→spool + dürtme; insan kullanımı için değil
ccmon serve [--port 0] # 127.0.0.1; port 0 = otomatik; açılışta serve.json yazar, kapanışta siler
ccmon tui              # bağımsız TUI
```

- **Spool:** `~/.ccmon/events/YYYY-MM-DD.jsonl`; küçük tek satır append'ler (Windows `FILE_APPEND_DATA` semantiğiyle süreçler arası güvenli); 7 günden eski dosyalar `serve`/`tui` açılışında silinir.
- **Dürtme:** `~/.ccmon/serve.json` (`port`, `pid`) varsa `POST /api/nudge`, 100 ms zaman aşımı, hata yutulur.
- **Güvenlik:** yalnız 127.0.0.1; auth yok (kapsam dışı listesinde token).
- **Dağıtım:** `go install` / GitHub Releases tek binary; kurulum = binary + `ccmon install`.

## 7. Web Paneli ve TUI (v1)

**Web paneli** (vanilla JS + SSE, framework yok):
- Durum gruplu oturum listesi: Çalışıyor / Girdi bekliyor / Boşta / Bitti (+ stale rozeti); proje, başlık, canlı süre sayacı
- Oturum genişletme → görevler: tip ikonu (shell/subagent/workflow), başlık, durum, süre
- Görev tıklama → çıktı görünümü (son N satır, canlı tail)
- SSE canlı güncelleme; koyu/açık tema (`prefers-color-scheme`)

**TUI** (bubbletea): sol sütun oturumlar, sağ sütun seçili oturumun görevleri, alt panel çıktı önizlemesi; `↑↓` gezinme, `Enter` detay, `o` çıktıyı editörde aç, `s` **oturum sütununu gizle/göster** (gizliyken görev+çıktı alanı genişler; seçili oturum başlıkta gösterilir), `q` çıkış; fsnotify ile canlı.

## 8. Hata Yönetimi

- **`emit` Claude Code'u asla bozamaz:** tüm hatalar yutulur, her koşulda exit 0, toplam bütçe ~200 ms; bozuk stdin → olay atlanır.
- **Okuyucular dayanıklı:** bozuk spool satırı atlanır + sayaç (`doctor` raporlar); yarım satır newline'a kadar bekletilir; eksik olay dizileri stale kuralıyla kapatılır.
- `~/.claude` yok / hook'lar kurulu değil → araç boş listeyle çalışır, `doctor`'a yönlendiren uyarı gösterir.

## 9. Test Stratejisi — Önceden Anlaşılmış Seam'ler

Testler yalnız şu seam'lerde yazılır (tdd skill kuralı); iç yapılar test edilmez:

| # | Seam (public arayüz) | Test biçimi |
|---|---|---|
| S1 | `engine.Reduce(events) → State` | Tablo testleri: olay dizisi → beklenen durum (en yoğun test) |
| S2 | `claudecode.ParseHookInput(stdin, env) → Event` | Golden fixture'lar: gerçek hook JSON yükleri |
| S3 | `store.Append` + `store.Tail` | Temp dizin entegrasyonu; eşzamanlı append dâhil |
| S4 | HTTP API (`/api/state`, SSE, `/tasks/{id}/output`) | `httptest` entegrasyonu |
| S5 | `ccmon emit` uçtan uca | Derlenmiş binary + stdin fixture → spool doğrulama (`os/exec`) |
| S6 | TUI `Update(msg) → Model` | Saf model geçiş testleri (terminal otomasyonu yok) |
| S7 | Transcript adapter: fixture JSONL → olaylar | Golden fixture'lar |

Doğrulama komutları: `go test ./...`, `go vet ./...`, derleme = tip kontrolü. Pre-commit: lefthook (tdd-workflow Adım 8).

## 10. Kapsam Dışı (v1)

1. Görev durdurma/müdahale (kill) — v2 adayı
2. Claude dışı harness adapter'ları (arayüz hazır, implementasyon yok)
3. Auth/token, uzak erişim (yalnız localhost)
4. Kalıcı tarihçe, token/maliyet analitiği
5. IDE webview eklentileri (VS Code/JetBrains embed)
6. Yapılandırma sistemi (eşikler/retention sabit)
7. Dürtme dışı push optimizasyonları

## 11. Riskler ve Adım 2.5'te Doğrulanacaklar

| Risk | Etki | Plan |
|---|---|---|
| `TaskCreated`/`TaskCompleted` hook'ları v2.1.201'de yok/farklı olabilir | Workflow görevleri izlenemez | Adım 2.5'te resmî hook listesi + yerelde canlı deneme; yoksa transcript'ten türetme değerlendirilir |
| Hook stdin şemaları sürümle değişebilir | Parser kırılır | Golden fixture'lar gerçek yüklerden alınır; `raw` alanı kayıpsızlık sağlar |
| Transcript JSONL şeması resmî değil | Zenginleştirme kırılır | Çekirdek hook'lara dayanır; transcript yalnız zenginleştirme |
| Windows'ta eşzamanlı append/izleme nüansları | Olay kaybı/yarım okuma | S3 ve S5 testleri Windows'ta koşar (geliştirme ortamı Windows) |
| bubbletea/fsnotify API'leri | Yanlış API'ye test | Adım 2.5'te Context7 ile bubbletea, fsnotify, (gerekirse) chi/stdlib http doğrulaması |
