# 009 — Transcript okuyucu (ikincil kaynak)

**Etiket:** `ready-for-agent` · **Bağımlılık:** 004 · **Milestone:** M3 · **Gereksinim:** FR7 · **Seam:** S7

## Amaç
Hook öncesi başlamış oturumların keşfi + başlık zenginleştirmesi.

## Kapsam
- `internal/source/claudecode`: `~/.claude/projects/*/*.jsonl` tarayıcısı → sentetik `session_started` (keşif) + başlık/model zenginleştirme olayları; mtime → son aktivite tahmini
- Engine'de kaynak birleşimi: hook olayı ile transcript olayı aynı `session_id`'ye düşerse hook verisi kazanır (zenginleştirme yalnız boş alanları doldurur)
- Kırılganlık sınırı: parse hatası → o dosya atlanır + sayaç; hook tabanlı izleme etkilenmez
- v1 sınırı: görev türetme YOK (yalnız keşif + başlık) — genişletme kapsam dışı

## Kabul Kriterleri
- [ ] S7 golden: gerçek transcript fixture'larından beklenen sentetik olaylar
- [ ] Hook'lu oturumda transcript zenginleştirmesi mevcut alanları EZMEZ
- [ ] Bozuk/yarım JSONL dosyası tüm taramayı düşürmez
- [ ] Hook kurulmadan başlatılan gerçek bir oturum panelde keşfedilir (entegrasyon senaryosu)
