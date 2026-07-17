# 004 — State engine (reducer)

**Etiket:** `ready-for-agent` · **Bağımlılık:** 002 · **Milestone:** M1 · **Gereksinim:** FR1, FR2 · **Seam:** S1

## Amaç
Olay dizisinden oturum/görev durumunu türeten saf çekirdek.

## Kapsam
- `internal/engine.Reduce(events []event.Event, now time.Time) State`: saf fonksiyon (zaman parametre — test edilebilirlik)
- Oturum durum makinesi spec §4.3: `working`/`waiting_input`/`idle`(waiting>5dk)/`stale`(working+10dk olaysız)/`ended`
- Görev yaşam döngüsü: `task_started`→`running`; `task_ended`→status'a göre; oturum `stale`/`ended` olurken açık görevler → `stopped`
- Oturum başlığı: ilk `prompt_submitted`ten ≤60 karakter; sıralama: durum grubu → son aktivite
- Artımlı sarmalayıcı: `Engine.Apply(Event)` (Tail akışına bağlanır; iç yapı test edilmez, davranış Reduce ile aynı olmalı)

## Kabul Kriterleri
- [ ] S1 tablo testleri: her durum geçişi için en az bir senaryo (boş → started → prompt → task start/end → stop → ended; stale/idle eşik sınırları dahil: 4:59 vs 5:01, 9:59 vs 10:01)
- [ ] `task_ended`i gelmeyen görev, oturum stale olunca `stopped`
- [ ] Bilinmeyen `kind`/`harness` olayları durumu bozmaz (yok sayılır)
- [ ] Aynı olay listesi + aynı `now` → deterministik aynı State (map sıralaması dahil)
