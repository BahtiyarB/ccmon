# ccmon — PRD (Product Requirements Document)

*Tarih: 2026-07-17 · Kaynak: onaylı tasarım dokümanı (`docs/superpowers/specs/2026-07-17-ccmon-design.md`) · Issue'lar: `docs/issues/`*

## Problem

Claude Code, Desktop uygulaması dışındaki yüzeylerde (VS Code, CLI, herhangi bir IDE terminali) arka plan işlerini (background shell, subagent, workflow) görsel olarak izleme imkânı sunmuyor. Desktop'ın Tasks paneli kapalı iç altyapıyla çalışıyor; mevcut topluluk eklentileri denendi ve yetersiz bulundu.

## Çözüm

`ccmon`: Claude Code'un resmî hook mekanizması + diskteki durumdan beslenen, IDE'den ve harness'tan bağımsız, tek-binary Go aracı. Dosya-spool çekirdek + web paneli + TUI.

## Kullanıcılar

- **Birincil:** Claude Code'u CLI/IDE terminalinden kullanan ve çoklu oturum/arka plan işi yürüten geliştirici (proje sahibi).
- **İkincil:** Başka ajan CLI'ları (Codex vb.) kullanan geliştiriciler — v1'de yalnız adapter arayüzü hazırlanır.

## Fonksiyonel Gereksinimler

| ID | Gereksinim |
|---|---|
| FR1 | Makinedeki tüm Claude Code oturumları listelenir; durum: `working` / `waiting_input` / `idle` / `stale` / `ended`, proje, başlık, son aktivite |
| FR2 | Oturum içi görevler canlı listelenir: tip (`shell`/`subagent`/`workflow`), başlık, durum, süre |
| FR3 | Görev çıktısı görüntülenir (son N satır, canlı tail) |
| FR4 | Web paneli: durum gruplu oturumlar, görev detayı, SSE canlı güncelleme, koyu/açık tema |
| FR5 | TUI: sunucusuz çalışır; oturum sütunu `s` ile gizlenir/gösterilir; çıktı önizleme |
| FR6 | `install`/`uninstall` hook yönetimi (yedekli, idempotent); `doctor` sağlık denetimi |
| FR7 | Hook kurulumundan önce başlamış oturumlar transcript'lerden keşfedilir; başlık zenginleştirilir |

## Fonksiyonel Olmayan Gereksinimler

| ID | Gereksinim |
|---|---|
| NFR1 | `emit` Claude Code'u asla bozmaz: her koşulda exit 0, ~200 ms bütçe |
| NFR2 | Hiçbir bileşen ayakta değilken bile olay kaybolmaz (append-only spool) |
| NFR3 | Salt-okunur; yalnız 127.0.0.1 |
| NFR4 | Tek statik binary; Windows birincil, macOS/Linux desteklenir |
| NFR5 | Çekirdek harness-agnostik; Claude bilgisi yalnız `source/claudecode` içinde |
| NFR6 | Testler yalnız anlaşılmış seam'lerde (S1-S7, spec §9) |

## Kapsam Dışı

Spec §10: durdurma/müdahale, diğer harness implementasyonları, auth/uzak erişim, tarihçe/analitik, IDE webview eklentileri, yapılandırma sistemi, dürtme dışı push optimizasyonları.

## Milestone'lar

| M | İçerik | Issue'lar | Görülebilir çıktı |
|---|---|---|---|
| M1 | Çekirdek boru hattı | 001-004 | Fixture olaylardan doğru State türetimi; gerçek hook stdin'i spool'a düşer |
| M2 | Kurulum + web paneli | 005-007 | `ccmon install` + `ccmon serve` → tarayıcıda canlı panel |
| M3 | TUI + zenginleştirme | 008-009 | Sunucusuz TUI; eski oturum keşfi |
| M4 | Sertleştirme + belgeler | 010 | Gerçek oturumla uçtan uca duman testi, README |

## Başarı Ölçütleri

1. VS Code terminalinde koşan bir Claude Code oturumunun subagent/bg-shell görevleri, panelde olaydan sonra ≤2 sn içinde görünür (dürtme yolu) / ≤5 sn (fsnotify yolu).
2. `emit` hattı hiçbir oturumda gözlemlenebilir gecikme/hata üretmez.
3. Tüm testler (`go test ./...`) ve `go vet` yeşil; her issue kendi kabul kriterleriyle kapanır.
