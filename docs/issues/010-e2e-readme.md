# 010 — Uçtan uca duman testi + README

**Etiket:** `ready-for-agent` (duman testi insan gözüyle teyit) · **Bağımlılık:** 005, 006, 007, 008, 009 · **Milestone:** M4 · **Gereksinim:** PRD başarı ölçütleri

## Amaç
Gerçek Claude Code oturumuyla sistemin bütününü doğrulamak ve kullanımı belgelemek.

## Kapsam
- Duman senaryosu (belgelenmiş adımlar): `ccmon install` → `ccmon doctor` hepsi ✓ → `ccmon serve` + tarayıcı → ayrı terminalde gerçek `claude` oturumu aç, subagent + arka plan shell çalıştır → panelde ≤2 sn görünürlük → oturumu kapat → `ended` geçişi → `ccmon tui` ile aynısı
- README.md: ne/neden, kurulum (binary + install), üç komutluk hızlı başlangıç, ekran görüntüleri, mimari özeti (spec'e link), bilinen sınırlar (Ctrl+B boşluğu, transcript kırılganlığı), uninstall
- PRD başarı ölçütü 1-2 ölçümü ve sonucun README'ye not edilmesi

## Kabul Kriterleri
- [ ] Duman senaryosu adım adım koşuldu, her adım çıktısı kaydedildi (docs/smoke-2026-MM-DD.md)
- [ ] Gecikme ölçümleri hedef içinde (≤2 sn dürtme / ≤5 sn fsnotify)
- [ ] README ile sıfırdan kurulum, dokümana bakan biri tarafından tamamlanabilir durumda
- [ ] Tüm testler + `go vet` + lefthook yeşil
