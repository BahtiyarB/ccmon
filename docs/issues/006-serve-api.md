# 006 — `ccmon serve`: HTTP API + SSE + dürtme

**Etiket:** `ready-for-agent` · **Bağımlılık:** 004 · **Milestone:** M2 · **Gereksinim:** FR1-FR3 (API ucu), NFR3 · **Seam:** S4

## Amaç
Durumu localhost'ta yayınlayan sunucu.

## Kapsam
- Yalnız `127.0.0.1`; `--port 0` → otomatik port; açılışta `~/.ccmon/serve.json` (`port`,`pid`) yaz, düzgün kapanışta sil; açılışta bayat serve.json (ölü pid) temizle; `store.Prune` koş
- Uçlar: `GET /api/state` (tam durum JSON), `GET /api/events` (SSE: durum değişince `state` olayı), `GET /api/tasks/{id}/output?tail=N` (output_ref dosyasından son N satır; dosya yoksa 200 + boş), `POST /api/nudge` (yeniden okuma tetikler, 204)
- Kaynaklar: `store.Tail` + engine; nudge geldiğinde bekleme kesilir (fsnotify zaten çalışır — nudge yalnız gecikmeyi kısaltır)
- Stdlib `net/http` (bağımlılık eklemeden önce gerekçe şart)

## Kabul Kriterleri
- [ ] S4 `httptest`: `/api/state` fixture spool'dan beklenen JSON'u döner
- [ ] SSE: bağlı istemci, spool'a yeni olay eklendiğinde ≤1 sn'de güncel `state` alır; nudge sonrası ≤200 ms
- [ ] `/tasks/{id}/output`: var olan dosyada son N satır; olmayan id → 404; output_ref'siz görev → 200 boş
- [ ] serve.json yaşam döngüsü: açılışta doğru içerik, SIGINT/SIGTERM'de silinir; bayat dosya açılışta temizlenir
- [ ] 127.0.0.1 dışına bağlanmadığı doğrulanır
