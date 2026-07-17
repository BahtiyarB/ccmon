# 005 — install / uninstall / doctor

**Etiket:** `ready-for-agent` · **Bağımlılık:** 003 · **Milestone:** M2 · **Gereksinim:** FR6

## Amaç
Hook kurulumunu güvenli, yedekli ve idempotent yapmak; kurulum sağlığını raporlamak.

## Kapsam
- Settings yolu enjekte edilebilir (test için); varsayılan `~/.claude/settings.json`
- `install`: `.bak` yedeği → spec §5.1'deki hook girişlerini ekle/güncelle (komut: mutlak `ccmon` yolu + `emit`); **ccmon dışı hook girişlerine dokunma**; tekrar koşmak değişiklik üretmez (idempotent)
- `uninstall`: yalnız ccmon komutunu içeren girişleri sök; dosyanın kalanı bayt-denk korunur
- `doctor`: ✓/✗ listesi — binary yolu çalıştırılabilir mi, hook'lar kurulu ve güncel mi, spool dizini yazılabilir mi, `~/.claude` bulundu mu, serve çalışıyor mu (serve.json + port canlı mı), spool bozuk-satır sayacı

## Kabul Kriterleri
- [ ] Temp settings.json fixture'larında: boş dosya / hiç hooks alanı yok / başka hook'lar var / ccmon eski sürüm girişi var — dört senaryoda da install sonrası beklenen JSON (golden)
- [ ] install ikinci kez koşunca dosya değişmez; `.bak` ilk koşuda alınır
- [ ] uninstall sonrası ccmon dışı hook'lar birebir durur
- [ ] Bozuk JSON'lu settings → install değişiklik YAPMAZ, açıklayıcı hata basar (exit ≠ 0)
- [ ] doctor her denetim için doğru ✓/✗ üretir (senaryolu testler)
