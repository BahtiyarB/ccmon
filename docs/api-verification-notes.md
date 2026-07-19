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
Legend (2026-07-19 doküman denetimi düzeltmesi — alan başına üç kategori): **[D]** parser
(`hookInput` struct'ı) tarafından decode edilir → `Event.Task`/routing'de kullanılır ·
**[R→]** struct'ta YOK, decode edilmez; downstream kod `Event.Raw`'dan doğrudan okur (örn.
`prompt`, engine'in `promptText` ile oturum başlığı türetmesinde) · **[R]** struct'ta YOK,
yalnızca `Event.Raw`'da kayıtlı durur — şu an hiçbir downstream tüketicisi yok (kayıp yok,
ama okunmuyor).

| Olay | Alanlar |
|---|---|
| `SessionStart` | `source` [R] (`startup\|resume\|clear\|compact`), `model` [R], ops. `session_title` [R] |
| `UserPromptSubmit` | `prompt` [R→] |
| `Stop` | `last_assistant_message` [R], ops. `agent_id` [D] |
| `SubagentStart` | `agent_id` [D], `agent_type` [D], `transcript_path` [D] — DÜZELTME (2026-07-19 canlı disk doğrulaması): gerçek SubagentStart yükü `agent_transcript_path` **TAŞIMAZ**; regular (workflow-subagent olmayan) ajanın `output_ref`'i oturum `transcript_path`'inden türetilir: `<transcript_path'ten .jsonl atılmış>\subagents\agent-<agent_id>.jsonl` (diskte doğrulandı, bkz. hook.go `subagentStartRef`). `agent_type=="workflow-subagent"` dosyası türetilemez bir `wf_<id>` dizinindedir → Start'ta boş bırakılır, Stop doldurur |
| `SubagentStop` | `agent_id` [D], `agent_type` [D], `agent_transcript_path` [D] (+`last_assistant_message` [R]) — Stop açık `agent_transcript_path` taşır; türetmeye tercih edilir (mevcut kural korunur) |
| `TaskCreated`/`TaskCompleted` | `task_id` [D], `task_subject` [D], `task_description` [R] — DÜZELTME (2026-07-17 canlı yakalama): resmî doküman `task_title` diyordu, GERÇEK yükler `task_subject` taşıyor; parser subject→title fallback'lı okur ([D], `task_title` de). Bu olaylar oturum GÖREV LİSTESİ (todo) öğeleridir |
| `PreToolUse`/`PostToolUse` | `tool_name` [D], `tool_input` [D] (+Post'ta `tool_response` [D]). Bash `tool_input` = `{command, description}`; `description` [D] insan-okur özet olup kart başlığı olur (Desktop kartını birebir bununla adlandırır — 2026-07-19 alan doğrulaması), yoksa command'ın ilk 60 rune'una düşülür (bkz. hook.go `bashTitle`). Workflow tool da yakalanır (matcher `Bash\|Workflow`; obje yanıttan `transcriptDir` ve `workflowName` okunur, `async_launched` kartı açık tutar — DÜZELTME (2026-07-19 canlı yakalama): scriptPath'li çağrılarda Post'un `tool_input`'u Pre'de olmayan çözümlenmiş bir `script` alanıyla zenginleşiyor; id hash'i artık `tool_input.scriptPath` varsa yalnız onu kullanır, bkz. hook.go `workflowHashInput`) |
| `PostToolUseFailure` | `tool_name` [D], `tool_input` [D], `tool_error` [R] — `tool_error` şu an decode edilmez, Raw'da saklanır |
| `Notification` | `type` [R] (`agent_needs_input`, `agent_completed`, `permission_prompt`, `idle_prompt`, …), `message` [R] |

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
