# ccmon v1.1 — Görev-Odaklı Arayüz (Claude Desktop "Background tasks" referansı)

*Tarih: 2026-07-17 · Durum: Kullanıcı talebi — referans: Claude Desktop Background tasks paneli ekran görüntüsü. Kullanıcı geri bildirimi: v1'in oturum-ağacı görünümü "kullanılamaz, hiçbir şey belli değil"; birebir Desktop düzeni istendi.*

## Referans düzen (ekran görüntüsünden)

```
Background tasks                                   [genişlet] [kapat]
Running
┌──────────────────────────────────────────────────────────────┐
│ Run ccmon serve against real ~/.ccmon spool on port 8378  □ │   ← görev başlığı + (durdurma v1.1'de YOK)
│ Bash   19m 49s                                               │   ← tip + canlı geçen süre
└──────────────────────────────────────────────────────────────┘
┌──────────────────────────────────────────────────────────────┐
│ Final whole-branch review                                 □ │
│ Agent   12s                                                  │
│ 37.7k tokens   3 tool uses   Read   View transcript          │   ← subagent meta satırı
└──────────────────────────────────────────────────────────────┘
Finished 140  >                                          Clear
```

## v1.1 tasarım kararları

1. **Birincil görünüm görev-odaklıdır** (oturum değil): tüm oturumlardaki görevler tek listede.
   - **Çalışan** bölümü: `running` görev kartları, en yeni başlangıç üstte.
   - **Biten (N) >** katlanmış bölüm: `completed/failed/stopped` görevler, en yeni bitiş üstte,
     durum çipiyle; başlıkta sayı; tıklayınca açılır. **Temizle** düğmesi istemci-tarafı gizler
     (sessionStorage'da "temizlenme anı"; sonrası bitenler yine görünür — veri silinmez).
2. **Kart içeriği:** satır 1: görev başlığı (boşsa oturum başlığı, o da boşsa görev id).
   Satır 2: tip etiketi (`Bash` | `Subagent` | `Workflow`) + canlı geçen süre (bitenlerde donmuş süre + durum çipi).
   Satır 3 (bağlam): proje klasör adı (son dizin) — soluk, küçük.
   Satır 4 (yalnız output_ref'li görevler): **"Çıktıyı gör"** → mevcut çıktı çekmecesi.
   Subagent meta (tokens/tool uses): output_ref transcript'inden türetilebilirse
   `X tokens · Y tool uses` gösterilir (yeni uç: `GET /api/tasks/{id}/meta`, aşağıda);
   türetilemezse satır gösterilmez (zarif bozulma — sahte veri yok).
3. **Oturumlar ikincil bölüme iner:** en altta **"Oturumlar (N) >"** katlanmış bölüm; içeriği
   v1'in durum-gruplu listesi (Çalışıyor/Girdi bekliyor/Boşta/Bitti + durgun). Varsayılan kapalı.
   Böylece FR1 (girdi bekleyen oturum sinyali) kaybolmaz ama ana görünümü kirletmez.
   Girdi bekleyen oturum varsa bölüm başlığında dikkat rozeti: "Oturumlar (N) · 2 girdi bekliyor".
4. **Dil:** Türkçe kalır (v1 spec kararı): "Çalışan", "Biten (N)", "Temizle", "Çıktıyı gör",
   "Transcript'i gör". Düzen birebir referanstaki gibi; metin dili değişmez.
5. **TUI aynı hiyerarşiye geçer:** sol sütun = çalışan görev kartları (tip + süre),
   `Tab` = Biten listesine geç, `s` = Oturumlar görünümüne geç/dön (eski görünüm),
   alt panel çıktı önizlemesi aynı. Mevcut tuşlar korunur (`↑↓`, `Enter`, `o`, `q`).
6. **Durdurma düğmesi eklenmez** (v1 salt-okunur kapsam kararı geçerli; □ referans düzende var
   ama out-of-scope listesinde — v2).

## Yeni API ucu

`GET /api/tasks/{id}/meta` → `{"tokens": <int|null>, "tool_uses": <int|null>}`
- Yalnız `output_ref`'i `.jsonl` olan görevlerde dener: transcript satırlarındaki `message.usage`
  alanlarını toplar (output_tokens toplamı), `tool_use` bloklarını sayar.
- Parse edilemeyen/eksik: alan `null`; asla hata sızdırmaz (200 + null'lar). mtime-anahtarlı
  küçük bellek önbelleği (sunucu ömrü). Panel yalnız non-null alanları gösterir.

## Test dokunuşları (seam disiplini korunur)

- S4: `/api/tasks/{id}/meta` — fixture transcript'le tokens/tool_uses; bozuk dosyada null'lar.
- S6: TUI model geçişleri — görev-listesi gezinme, `Tab` biten/çalışan geçişi, `s` oturum görünümü
  geçişi (seçim korunur), StateMsg ile canlı güncelleme. Mevcut testler yeni modele taşınır.
- Panel JS seam değil (v1 kararı): S4 embed testi + kontrolör görsel doğrulaması (referans
  ekran görüntüsüyle yan yana).

## Kapsam dışı (bu iterasyonda)

Durdurma (□), token metası için transcript-dışı kaynaklar, oturum sidebar'ı (Desktop'taki gibi
ayrı yüzey), İngilizce yerelleştirme seçeneği.
