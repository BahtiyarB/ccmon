# 001 — Repo iskeleti + guardrail'ler

**Etiket:** `ready-for-agent` · **Bağımlılık:** yok · **Milestone:** M1 · **Gereksinim:** NFR4, NFR6 (altyapı) · **Pipeline notu:** tdd-workflow Adım 8'in "proje başında bir kez" ayağı bu issue'da yapılır.

## Amaç
Derlenebilir, test edilebilir, korumalı bir Go projesi iskeleti.

## Kapsam
- `go.mod` (module `github.com/BahtiyarB/ccmon`), Go 1.22+
- `cmd/ccmon/main.go`: alt komut iskeleti (`install|uninstall|doctor|emit|serve|tui`) — v1'de her biri "not implemented" döner; `--version` çalışır
- Paket dizinleri: `internal/event`, `internal/engine`, `internal/store`, `internal/source/claudecode`, `internal/api`, `internal/tui`, `web/`
- `.gitignore` (Go standart), `LICENSE` (MIT)
- lefthook pre-commit: `go vet ./...` + `go test ./...` + `gofmt -l` boş
- git-guardrails: `push`, `reset --hard`, `clean` insan onaylı (Claude Code hook'ları — kullanıcının `git-guardrails-claude-code` skill'i ile)

## Kabul Kriterleri
- [ ] `go build ./...` ve `go test ./...` temiz geçer (en az bir placeholder test)
- [ ] `ccmon --version` sürüm basar; bilinmeyen alt komut yardım metni + exit 1
- [ ] `lefthook run pre-commit` üç kontrolü koşar
- [ ] Windows'ta derlenir ve çalışır (birincil geliştirme ortamı)
