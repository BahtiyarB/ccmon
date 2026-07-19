# Adım 2.5 — Kütüphane/API Doğrulama Notları (Context7 + resmî docs)

*Tarih: 2026-07-17 · Kaynaklar: Context7 (`/websites/pkg_go_dev_github_com_charmbracelet_bubbletea`, `/fsnotify/fsnotify`), https://code.claude.com/docs/en/hooks · Yerel sürüm: Claude Code 2.1.201*

## 1. Claude Code Hook'ları — TAMAMEN DOĞRULANDI ✓

Spec §5.1'deki 12 hook'un hepsi mevcut: `SessionStart`, `SessionEnd`, `UserPromptSubmit`, `Stop`,
`SubagentStart`, `SubagentStop`, `TaskCreated`, `TaskCompleted`, `PreToolUse`, `PostToolUse`,
`PostToolUseFailure`, `Notification`. Hook'lar JSON'u **stdin** ile alır. Exit 0 = başarı.

### Stdin ortak alanları
`session_id`, `transcript_path`, `cwd`, `hook_event_name`, ops. `prompt_id`, `permission_mode`,
ops. `agent_id` / `agent_type` (araç olayı bir subagent içinden geliyorsa).

### Olay-özel alanlar (parser için birebir adlar)
| Olay | Alanlar |
|---|---|
| `SessionStart` | `source` (`startup\|resume\|clear\|compact`), `model`, ops. `session_title` |
| `UserPromptSubmit` | `prompt` |
| `Stop` | `last_assistant_message`, ops. `agent_id` |
| `SubagentStart`/`SubagentStop` | `agent_id`, `agent_type`, `agent_transcript_path` (+Stop'ta `last_assistant_message`) |
| `TaskCreated`/`TaskCompleted` | `task_id`, `task_subject`, `task_description` — DÜZELTME (2026-07-17 canlı yakalama): resmî doküman `task_title` diyordu, GERÇEK yükler `task_subject` taşıyor; parser subject→title fallback'lı okur. Bu olaylar oturum GÖREV LİSTESİ (todo) öğeleridir |
| `PreToolUse`/`PostToolUse` | `tool_name`, `tool_input` (+Post'ta `tool_response`). Workflow tool da yakalanır (matcher `Bash\|Workflow`; obje yanıttan `transcriptDir` okunur, `async_launched` kartı açık tutar) |
| `PostToolUseFailure` | `tool_name`, `tool_input`, `tool_error` — `tool_error` şu an decode edilmez, Raw'da saklanır |
| `Notification` | `type` (`agent_needs_input`, `agent_completed`, `permission_prompt`, `idle_prompt`, …), `message` |

### Tasarımı etkileyen keşifler → uygulanacak düzeltmeler
1. **`"async": true` desteği var** (command hook alanı). ccmon hook girişleri `async: true` +
   `timeout` küçük kurulur → Claude Code emit'i hiç beklemez; NFR1 garanti güçlenir. (install şablonuna eklendi)
2. **`Stop` subagent'larda da tetiklenir** (`agent_id` dolu gelir). Adapter yalnız `agent_id`
   BOŞ olan `Stop`'u `turn_ended`e eşler; `agent_id` dolu Stop yok sayılır (SubagentStop zaten var).
3. **Araç olayları subagent içinden `agent_id` ile gelir** → shell görevi subagent içindeyse
   `raw`da saklanır; görev yine oturuma bağlanır (v1'de görev-görev hiyerarşisi yok, kapsam dışı).
4. **`PreToolUse` yükünde `tool_use_id` görünmüyor** → Pre/Post eşleştirmesi için sentetik görev
   kimliği gerekir: `hash(session_id, agent_id, prompt_id, tool_name, tool_input)`; aynı turda
   birebir aynı komut ikinci kez gelirse sayaç eklenir. **Issue 003'te GERÇEK yüklerle teyit
   edilecek** (belgede alan eksik olabilir); gerçek yükte id varsa sentetik yol atılır.
5. `SessionStart.source=resume|clear|compact` → `session_started(raw.source)`; engine `clear`ı
   yeni oturum gibi ele alır (aynı session_id gelirse durum sıfırlanmaz, yalnız aktivite güncellenir — S1'de senaryo var).
6. Matcher biçimi: `"Bash"` birebir; settings girişi `{"matcher":"Bash","hooks":[{"type":"command","command":"<abs>\\ccmon.exe","args":["emit"],"async":true,"timeout":5}]}`.

## 2. bubbletea (v1 API — pkg.go.dev güncel) ✓

- `tea.Model` arayüzü: `Init() Cmd`, `Update(Msg) (Model, Cmd)`, `View() string`
- `tea.KeyMsg` → `msg.String()` ("q", "up", "enter", "s", …)
- `tea.WindowSizeMsg` program başında ve boyut değişiminde otomatik gelir
- **`Program.Send(msg)`**: dış goroutine'den (fsnotify/engine) modele mesaj enjeksiyonu — canlı
  güncelleme mimarimizin taşıyıcısı; program bitmişse no-op (güvenli)
- Not: bubbles **v2.0.0** yayında; v1/v2 karışımı yapılmayacak — **bubbletea v1.x + uyumlu bubbles/lipgloss sürümlerine sabitlenir** (go.mod'da pin; issue 008 planında sürümler yazılır)

## 3. fsnotify ✓

- `NewWatcher()`, `watcher.Events` / `watcher.Errors` kanalları, `watcher.Add(dir)`
- **Dizin izle, dosya izleme** (atomik yazmalar dosya izlemeyi koparır) — spool *dizinini* izleyip
  dosya adına filtreleme yapılır (tasarımla uyumlu)
- Dizin izleme **özyinesiz**; sonradan oluşan dosyalar da kapsanır (günlük dosya rotasyonu güvenli)
- `AddWith(dir, fsnotify.WithOps(Create|Write))` ile gürültü filtresi mevcut
- **Windows notu:** izlenen yol silinince watch otomatik kalkmaz; her iki eğik çizgi de kabul

## 4. Kalan doğrulamalar (ilgili issue planında yapılacak)

- lefthook YAML biçimi → issue 001 planında Context7/README ile
- Gerçek hook stdin yükleri (fixture yakalama: geçici hook + `claude -p` koşusu) → issue 003 planının ilk adımı
- Transcript JSONL satır tipleri → issue 009 planında gerçek dosyalardan örneklenir
