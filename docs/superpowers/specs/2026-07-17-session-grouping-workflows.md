# ccmon v1.2 — Oturum Gruplaması + Gerçek Workflow Kartları

*Tarih: 2026-07-17 · Kullanıcı geri bildirimi: (1) çalışan görevler oturum bazında gruplanmalı; (2) bir workflow'un ajanları ayrı kartlar yerine Desktop'taki gibi TEK workflow kartında toplanmalı (referans ekran görüntüsü: "deep-research-tiered / Workflow 14m 03s / 104 agents 2.2M tokens / Phases + ajan satırları Tokens-Tools-Time").*

## Saha bulguları (tasarımın dayandığı veriler)

1. **Workflow ajanları hook üretmiyor.** 104-ajanlık gerçek koşu spool'a yalnız Agent-tool
   subagent'larını yazdı. Workflow İÇİ canlı ajan akışı hook yüzeyinden görünmez.
2. **`PreToolUse/PostToolUse` payload'ında `tool_name` var** — matcher'a `Workflow` eklenirse
   koşu başı/sonu tek olay çifti olarak yakalanır. `tool_input.script` içinde
   `name: '<workflow-adı>'` (meta bloğu) regex ile çekilebilir; `tool_input.name` varsa o öncelikli.
3. **`PostToolUse(Workflow).tool_response` metninde `Transcript dir: <yol>` satırı var** —
   o dizindeki `agent-*.jsonl` / journal dosyalarından biten koşunun ajan sayısı ve
   token toplamları türetilebilir (mevcut meta parser'ın genelleştirilmiş hali).
4. `TaskCreated/Completed` olayları GÖREV LİSTESİ (todo) öğeleri — "Workflow" tip etiketi yanlış.

## Değişiklikler

### A. Olay/tip modeli
- `event.TaskType`'a **`todo`** eklenir. `TaskCreated/Completed` → `type: todo`
  (görüntü etiketi: `Görev`). Eski spool kayıtlarındaki `workflow`-tipli todo'lar migrate
  EDİLMEZ (tarihsel kayıt; bilinen sınır olarak nota geçer).
- `PreToolUse/PostToolUse/PostToolUseFailure` matcher'ı `Bash` → `Bash|Workflow` olur
  (install şablonu güncellenir; `ccmon install` idempotent güncelleme yapar — README'ye
  "güncellemeden sonra `ccmon install`'u yeniden çalıştırın" notu).
- Parser: `tool_name=="Workflow"` → `type: workflow`, id=toolTaskID, title=tool_input.name
  veya script içinden `name:\s*'([^']+)'` regex'i, fallback "workflow";
  `task_ended`'de `raw.tool_response`'tan `Transcript dir: (.+)` yakalanır ve olayın
  `task.output_ref`'ine yazılır (workflow çıktı köprüsü).

### B. Web paneli — oturum gruplaması
- **ÇALIŞAN** ve **BİTEN** bölümleri oturum başlıklarıyla gruplanır:
  `▾ <oturum başlığı (sanitize)> · <proje adı>` altında o oturumun görev satırları.
  Oturum grupları: en taze görevi olan üstte. Görev satırları mevcut kart anatomisiyle
  ama daha kompakt (Desktop ajan satırı hissi): başlık · tip · süre · (subagent/workflow
  için) tokens · tools.
- **Workflow kartı**: type=workflow görevler tek kart; çalışırken: ad + `Workflow` + canlı
  süre; bitince ek satır: `N agents · X tokens` (aşağıdaki meta genişletmesinden) ve
  genişletilebilir ajan dökümü: her ajan dosyası için `agent-kısaltma · tokens · tools`
  (Time yok — ajan jsonl'lerinde güvenilir süre alanı yoksa gösterilmez; sahte veri yok).
- Todo tipli görevler görev listesi öğesidir: kompakt satır, `Görev` etiketi.

### C. Meta genişletmesi (S4)
- `GET /api/tasks/{id}/meta` yanıtına workflow desteği: output_ref bir DİZİN ise
  (workflow transcript dir) → `{"tokens": <toplam>, "tool_uses": <toplam>, "agents": N,
  "agent_rows": [{"name": "<dosya-adı-kökü>", "tokens": T, "tool_uses": U}, ...]}`.
  Dosya başına mevcut streaming jsonl parser kullanılır; bozuk dosya atlanır; mtime-önbelleği
  dizin mtime'ına bakar. `agent_rows` en fazla 200 satır (üstü kırpılır + `truncated: true`).
- Subagent davranışı değişmez (agents/agent_rows alanları yalnız dizinde döner).

### D. TUI
- Görev listeleri oturum başlık satırlarıyla gruplanır (başlık satırı seçilemez, atlanır).
  Workflow satırı bitmişse `N agents · X tokens` eki. Mevcut tuşlar/mod geçişleri korunur.

### E. Kapsam dışı / bilinen sınırlar
- ÇALIŞAN workflow için canlı ajan dökümü/Phases (hook yüzeyinde veri yok — Desktop'ın
  kapalı altyapısı; koşu bitince döküm gelir).
- Tarihsel `workflow`-tipli todo kayıtlarının migrasyonu.
- Durdurma (□) v2'de.

## Test dokunuşları
- S2: yeni fixture'lar — PreToolUse(Workflow) (script name'li + name'siz), PostToolUse(Workflow)
  (tool_response'ta Transcript dir), TaskCreated→todo golden güncellemesi.
- S4: dizin-meta (fixture workflow dizini: 3 agent jsonl + 1 bozuk) → agents=3, toplamlar,
  agent_rows; mtime önbelleği; subagent regresyonu.
- S6: gruplu listede gezinme başlık satırlarını atlar; grup içi clamp; mevcut testler taşınır.
- Panel JS seam değil: S4 + kontrolör görsel doğrulaması.

---

## v1.2.1 Addendum — Ajan İç İçe Yerleştirme (canlı testten çıkan bulgular)

Canlı test bulguları (2026-07-17, kart-testi-fresh koşusu):
1. Workflow ajanları `SubagentStart/Stop` ÜRETİYOR (`agent_type: "workflow-subagent"`) ve
   `agent_transcript_path` → `...\workflows\wf_<id>\agent-<aid>.jsonl`. Yani ajanın üst
   dizini, workflow kartının transcript dizinidir — deterministik ebeveyn anahtarı.
2. `-p`/erken biten oturumlarda `PostToolUse(Workflow)` düşmeyebilir → kart output_ref'siz
   ve `durduruldu` kalır.

### Değişiklikler (engine'e DOKUNMADAN — sunum katmanında)
- **İç içe yerleştirme:** state sunumunda (api tarafında sessions→gruplar üretilirken ya da
  web/tui render'ında — implementer en az-değişiklikli katmanı seçer ve raporlar) bir görev
  şu koşulu sağlıyorsa TOP-LEVEL listeden çıkar ve ebeveyn workflow kartının `agent_rows`'una
  girer: `type==subagent` VE `output_ref`'inin üst dizini, aynı oturumdaki bir workflow
  görevinin `output_ref`'ine eşit VEYA `...\workflows\wf_*` kalıbında olup o oturumda
  TEK workflow görevi varsa ona bağlanır.
- **Dizin mirası:** workflow görevi output_ref'sizse ve o oturumda üst dizini `wf_*` olan
  workflow-subagent çocuklar varsa, kartın etkin output_ref'i o `wf_*` dizinidir
  (dir-meta bununla çalışır). Görüntüde durum `durduruldu` + tüm çocuklar `tamamlandı` ise
  durum çipi yanına `(çocuklar tamam)` eki — engine statüsü DEĞİŞMEZ, sahte "tamamlandı" yok.
- **Canlı ajan satırları:** ÇALIŞAN workflow kartında bağlanmış çocuklar canlı satır olarak
  gösterilir (ad=çocuk başlığı/agent_type, süre canlı, tokens çocuk /meta'sından) —
  Desktop'ın Phases-benzeri canlı görünümünün hook-tabanlı karşılığı.
- TUI aynı iç içe modeli uygular (çocuklar karta katlanır; Enter kartı açar/kapar).

### Testler
- S4: sunum uçlarında (api/state'i tüketen taraf neredeyse orada) nesting senaryosu —
  1 workflow + 2 bağlı subagent → top-level'da tek kart, çocuklar agent_rows'ta;
  output_ref'siz workflow + çocuklar → miras dizin; bağsız subagent top-level kalır.
- S6: TUI katlama/gezinme.
