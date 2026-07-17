# 003 — `ccmon emit` + Claude hook parser

**Etiket:** `ready-for-agent` · **Bağımlılık:** 002 · **Milestone:** M1 · **Gereksinim:** NFR1, FR1/FR2 (üretici uç) · **Seam:** S2, S5

## Amaç
Hook stdin'ini jenerik olaya çevirip spool'a düşüren, asla bozmayan emit hattı.

## Kapsam
- `internal/source/claudecode.ParseHookInput(stdin []byte, env Env) (Event, bool)`: spec §5.1 eşleme tablosu (SessionStart/End, UserPromptSubmit, Stop, SubagentStart/Stop, TaskCreated/Completed, PreToolUse/PostToolUse/PostToolUseFailure matcher Bash, Notification); tanınmayan olay → (zero, false), hata değil
- `cmd emit`: stdin oku → parse → `store.Append` → `~/.ccmon/serve.json` varsa `POST /api/nudge` (100 ms timeout, hata yutulur) → **her koşulda exit 0**, toplam ~200 ms bütçe
- Golden fixture'lar: Adım 2.5'te v2.1.201'den alınan GERÇEK hook yükleri `testdata/hooks/*.json`

## Kabul Kriterleri
- [ ] S2: her fixture beklenen jenerik olaya eşlenir (golden test); `run_in_background` işareti ve `task.status` (completed/failed) doğru
- [ ] S5: derlenmiş binary'ye stdin fixture verilince spool'da doğru satır oluşur (`os/exec`)
- [ ] Bozuk/boş stdin, yazılamayan spool dizini, ulaşılamayan nudge → hepsinde exit 0, stderr'e tek satır sessiz log
- [ ] serve.json varken sahte HTTP sunucusuna nudge düşer; yokken istek atılmaz
- [ ] emit koşu süresi fixture'larda < 200 ms (Windows)
