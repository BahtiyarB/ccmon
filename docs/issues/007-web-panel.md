# 007 — Web paneli

**Etiket:** `ready-for-agent` (görsel kontrol insanla) · **Bağımlılık:** 006 · **Milestone:** M2 · **Gereksinim:** FR4

## Amaç
`ccmon serve`'e gömülü, canlı web paneli.

## Kapsam
- `web/` → `go:embed`; vanilla JS + SSE, framework yok, harici kaynak yok (CSP dostu)
- Görünüm: durum gruplu oturum listesi (Çalışıyor/Girdi bekliyor/Boşta/Bitti + stale rozeti), proje adı, başlık, canlı süre sayacı; oturum genişletme → görev satırları (tip ikonu, başlık, durum, süre); görev tıklama → çıktı görünümü (son 200 satır, canlı tail); koyu/açık tema (`prefers-color-scheme`)
- Panel JS'i seam DEĞİL (spec §9): birim test yazılmaz; davranış S4 API testleri + insan görsel kontrolüyle doğrulanır

## Kabul Kriterleri
- [ ] `ccmon serve` → tarayıcıda panel açılır, fixture spool'daki oturum/görevler doğru gruplarda görünür
- [ ] Yeni olay eklenince sayfa yenilenmeden liste güncellenir (SSE)
- [ ] Görev tıklanınca çıktı görünür ve canlı akar
- [ ] Koyu/açık tema ikisinde de okunaklı (manuel kontrol, ekran görüntüsüyle belgelenir)
- [ ] Panel yalnız `/api/*` uçlarını kullanır (ağ sekmesiyle doğrulanır)
