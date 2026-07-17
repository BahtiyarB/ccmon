# 002 — Olay şeması + spool store

**Etiket:** `ready-for-agent` · **Bağımlılık:** 001 · **Milestone:** M1 · **Gereksinim:** NFR2, NFR5 · **Seam:** S3 (+ S1'in girdi tipi)

## Amaç
Jenerik olay tipi ve dayanıklı append-only spool.

## Kapsam
- `internal/event`: `Event` struct (spec §4.1: `v`, `ts`, `harness`, `session_id`, `project`, `kind`, `task{id,type,title,status,output_ref}`, `raw`); `kind` ve `task.type`/`task.status` enum sabitleri; JSONL Marshal/Unmarshal (bilinmeyen alanlar korunur/yok sayılır)
- `internal/store`: `Append(dir, Event)` (günlük dosya `YYYY-MM-DD.jsonl`, O_APPEND küçük tek satır); `Tail(ctx, dir) (<-chan Event, error)` (mevcutları oku + fsnotify ile canlı izle; yarım satırı newline'a kadar bekle); `Prune(dir, olderThan 7d)`
- Bozuk satır: atla + sayaç (doctor için erişilebilir)

## Kabul Kriterleri
- [ ] S3 gidiş-dönüş: yazılan olaylar Tail'den aynı sırayla ve kayıpsız okunur (temp dizin)
- [ ] Eşzamanlı append (≥4 goroutine × ≥100 olay, ayrı process simülasyonu dahil): satır karışması yok, toplam sayı doğru
- [ ] Bozuk satır içeren dosyada Tail kalan olayları verir, sayaç artar
- [ ] `Prune` yalnız 7 günden eski dosyaları siler
- [ ] Testler Windows'ta geçer
