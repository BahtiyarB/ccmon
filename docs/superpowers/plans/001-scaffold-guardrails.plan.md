# Issue 001 — Repo iskeleti + guardrail'ler Implementation Plan

> **For agentic workers:** Execute task-by-task with checkbox tracking. Baseline: all existing tests green before starting.

**Goal:** Derlenebilir, test edilebilir ve korumalı bir Go projesi iskeleti üretmek: `go.mod` (module `github.com/BahtiyarB/ccmon`, Go 1.22+), `cmd/ccmon` alt komut dağıtımı (`install|uninstall|doctor|emit|serve|tui`, v1'de "not implemented"; `--version` çalışır), tüm çekirdek paket dizinleri, MIT lisansı, Go `.gitignore`, lefthook pre-commit kapısı ve git-guardrails Claude Code hook'ları.

**Architecture:** Bu issue yalnız kabuk/iskelet üretir; iş mantığı yoktur. `cmd/ccmon/main.go`, `os.Args[1]`'e göre adlandırılmış `runInstall`/`runUninstall`/`runDoctor`/`runEmit`/`runServe`/`runTui` fonksiyonlarına dağıtan test edilebilir bir `run(args, stdout, stderr) int` fonksiyonu içerir (master §`cmd/ccmon` kilitli sözleşmesi); her alt komut fonksiyonu şimdilik "not implemented" döner. Sonraki issue'lar (002–010) bu dizinlere gerçek paketleri ekler; iskelet yalnız modül yolunu, dağıtım noktasını ve kalite kapılarını sabitler.

### Interfaces

**Consumes (önceki issue'lardan):** Yok — 001 yürütme sırasının ilk issue'sudur (master §"Yürütme Sırası ve Bağımlılıklar": `001 iskelet ─► 002 ...`).

**Produces (sonraki issue'ların dayandığı — master'dan birebir):**

Modül ve sürüm kısıtı (master §"Global Constraints"):
- Go ≥ 1.22; module yolu `github.com/BahtiyarB/ccmon`.

`cmd/ccmon` dağıtım sözleşmesi (master §`cmd/ccmon`, birebir):

```go
// main.go: os.Args[1] switch → runInstall/runUninstall/runDoctor/runEmit/runServe/runTui
// Bayraklar: install/uninstall/doctor: --settings <path> (vars: ~/.claude/settings.json), install: --bin <path> (vars: os.Executable())
//            serve: --port <int> (vars 0=otomatik)
// emit: bayrak yok; stdin→ParseHookInput→store.Append→nudge (serve.json varsa POST /api/nudge, 100ms timeout)→exit 0 (HER KOŞULDA)
// --version: sürüm basar (ldflags ile gömülür, vars "dev")
```

Bu issue yalnız **iskeleti** teslim eder: alt komut dağıtımı + `--version` + `--version` için `version` paket değişkeni (`"dev"`, ldflags ile override). Alt komut bayrakları (`--settings`, `--bin`, `--port`) ve her komutun gövdesi, master'ın Dosya Haritası'na göre sonraki issue'larda doldurulur: `main.go` → "001 (iskelet), 003/005/006/008 (dolum)".

Paket dizin iskeleti (master §"Dosya Haritası"): `internal/event`, `internal/engine`, `internal/store`, `internal/source/claudecode`, `internal/api`, `internal/tui`, `web/`.

**Global kısıtlar (bu issue'da geçerli):** Dış bağımlılık allowlist yalnız bubbletea/lipgloss/fsnotify — bu issue **hiç** dış bağımlılık eklemez (lefthook bir CLI aracıdır, `go.mod`'a girmez). Windows birincil hedef: tüm komutlar PowerShell'de koşar. `emit` her koşulda exit 0 (iskelet stub'ı da bu kurala uyar). Testler yalnız spec §9 seam'lerinde; iskelet artefaktları derleme/araçlarla doğrulanır.

---

### Task 1: Go modülü ve paket iskeleti

Derlenebilir bir modül kurar ve tüm çekirdek paket dizinlerini placeholder `doc.go` dosyalarıyla oluşturur. **Bu görev bir seam testi içermez (spec §9'da 001 için seam yoktur; saf iskelet).** Doğrulama derleme + vet ile yapılır; kalıcı test AC'si Görev 2'de karşılanır.

**Files:**
- Create: `go.mod`
- Create: `internal/event/doc.go`
- Create: `internal/store/doc.go`
- Create: `internal/engine/doc.go`
- Create: `internal/source/claudecode/doc.go`
- Create: `internal/api/doc.go`
- Create: `internal/tui/doc.go`
- Create: `web/.gitkeep`

Adımlar (komutlar worktree kökünden — `D:\AI\Projects\ccmon\.worktrees\feature-v1` — PowerShell'de koşar; dosya yazımı ara dizinleri otomatik oluşturur):

- [ ] Modülü başlat ve Go sürümünü 1.22'ye sabitle:
  ```powershell
  go mod init github.com/BahtiyarB/ccmon
  go mod edit -go=1.22
  ```
  Sonuç `go.mod`:
  ```
  module github.com/BahtiyarB/ccmon

  go 1.22
  ```
- [ ] `internal/event/doc.go` oluştur:
  ```go
  // Package event defines the generic, harness-agnostic event schema and its
  // JSONL encoding. The concrete types are implemented in issue 002.
  package event
  ```
- [ ] `internal/store/doc.go` oluştur:
  ```go
  // Package store implements the append-only event spool and its live tailer.
  // The concrete types are implemented in issue 002.
  package store
  ```
- [ ] `internal/engine/doc.go` oluştur:
  ```go
  // Package engine derives session and task state from an event stream.
  // The concrete reducer is implemented in issue 004.
  package engine
  ```
- [ ] `internal/source/claudecode/doc.go` oluştur:
  ```go
  // Package claudecode adapts Claude Code hook input and transcripts into
  // generic events. The concrete parser is implemented in issue 003.
  package claudecode
  ```
- [ ] `internal/api/doc.go` oluştur:
  ```go
  // Package api serves the local HTTP + SSE surface and the embedded panel.
  // The concrete server is implemented in issue 006.
  package api
  ```
- [ ] `internal/tui/doc.go` oluştur:
  ```go
  // Package tui implements the bubbletea terminal UI.
  // The concrete model is implemented in issue 008.
  package tui
  ```
- [ ] `web/` dizinini izlenebilir tut — `web/.gitkeep` oluştur (boş dosya; gerçek panel varlıkları issue 007'de eklenir).
- [ ] Derleme ve statik denetim doğrulaması:
  ```powershell
  go build ./...
  go vet ./...
  go test ./...
  ```
  Beklenen: `go build` ve `go vet` çıktısız (exit 0); `go test` her paket için `?   github.com/BahtiyarB/ccmon/internal/... [no test files]` satırları, exit 0.
- [ ] Commit:
  ```powershell
  git add go.mod internal web/.gitkeep
  git commit -m "chore: scaffold Go module and package skeleton" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 2: CLI alt komut dağıtımı + `--version` (seam: cmd/ccmon davranışı)

`ccmon --version` sürümü basar ve bilinmeyen alt komut yardım metni + exit 1 döndürür (issue AC #2). Dağıtım, süreç başlatmadan test edilebilmesi için `run(args, stdout, stderr) int` fonksiyonuna ayrılır. `run`, master'ın kilitli `cmd/ccmon` sözleşmesine birebir uyacak şekilde her alt komutu adlandırılmış bir `runInstall`/`runUninstall`/`runDoctor`/`runEmit`/`runServe`/`runTui` fonksiyonuna dağıtır; bu adlandırılmış fonksiyonlar, master'ın Dosya Haritası'nda `main.go`'yu bağımsız dolduran sonraki issue'ların (003/005/006/008) dayandığı seam'lerdir. İskelette her biri "not implemented" döndüren çalışan bir gövde içerir (placeholder değil). Bu test aynı zamanda AC'nin gerektirdiği "en az bir placeholder test"tir.

**Files:**
- Test: `cmd/ccmon/main_test.go`
- Create: `cmd/ccmon/main.go`

Adımlar (strict TDD):

- [ ] **RED — testi yaz.** `cmd/ccmon/main_test.go` oluştur:
  ```go
  package main

  import (
  	"bytes"
  	"strings"
  	"testing"
  )

  func TestRunVersion(t *testing.T) {
  	var stdout, stderr bytes.Buffer
  	code := run([]string{"--version"}, &stdout, &stderr)
  	if code != 0 {
  		t.Fatalf("exit code = %d, want 0", code)
  	}
  	if got := strings.TrimSpace(stdout.String()); got != version {
  		t.Fatalf("stdout = %q, want %q", got, version)
  	}
  }

  func TestRunUnknownSubcommand(t *testing.T) {
  	var stdout, stderr bytes.Buffer
  	code := run([]string{"bogus"}, &stdout, &stderr)
  	if code != 1 {
  		t.Fatalf("exit code = %d, want 1", code)
  	}
  	if !strings.Contains(stderr.String(), "Usage:") {
  		t.Fatalf("stderr = %q, want it to contain usage help", stderr.String())
  	}
  }

  func TestRunNoArgs(t *testing.T) {
  	var stdout, stderr bytes.Buffer
  	code := run(nil, &stdout, &stderr)
  	if code != 1 {
  		t.Fatalf("exit code = %d, want 1", code)
  	}
  	if !strings.Contains(stderr.String(), "Usage:") {
  		t.Fatalf("stderr = %q, want it to contain usage help", stderr.String())
  	}
  }
  ```
- [ ] **Testi koş (RED).**
  ```powershell
  go test ./cmd/ccmon/
  ```
  Beklenen: derleme hatası (fonksiyon/değişken henüz yok):
  ```
  # github.com/BahtiyarB/ccmon/cmd/ccmon [github.com/BahtiyarB/ccmon/cmd/ccmon.test]
  cmd\ccmon\main_test.go:11:10: undefined: run
  cmd\ccmon\main_test.go:15:55: undefined: version
  cmd\ccmon\main_test.go:16:41: undefined: version
  cmd\ccmon\main_test.go:22:10: undefined: run
  cmd\ccmon\main_test.go:33:10: undefined: run
  FAIL	github.com/BahtiyarB/ccmon/cmd/ccmon [build failed]
  FAIL
  ```
- [ ] **GREEN — minimal implementasyon.** `cmd/ccmon/main.go` oluştur:
  ```go
  package main

  import (
  	"fmt"
  	"io"
  	"os"
  )

  // version is the ccmon build version. It defaults to "dev" and is overridden at
  // build time via -ldflags "-X main.version=<tag>".
  var version = "dev"

  func main() {
  	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
  }

  // run dispatches a single subcommand and returns the process exit code. It is
  // split out of main so the dispatch logic is testable without spawning a
  // process. Per the master cmd/ccmon contract the switch routes each subcommand
  // to its own runInstall/runUninstall/runDoctor/runEmit/runServe/runTui
  // function; those bodies and flags are added in issues 003–008.
  func run(args []string, stdout, stderr io.Writer) int {
  	if len(args) == 0 {
  		fmt.Fprint(stderr, usage)
  		return 1
  	}
  	switch args[0] {
  	case "--version", "version":
  		fmt.Fprintln(stdout, version)
  		return 0
  	case "-h", "--help", "help":
  		fmt.Fprint(stdout, usage)
  		return 0
  	case "install":
  		return runInstall(args[1:], stdout, stderr)
  	case "uninstall":
  		return runUninstall(args[1:], stdout, stderr)
  	case "doctor":
  		return runDoctor(args[1:], stdout, stderr)
  	case "emit":
  		return runEmit(args[1:], stdout, stderr)
  	case "serve":
  		return runServe(args[1:], stdout, stderr)
  	case "tui":
  		return runTui(args[1:], stdout, stderr)
  	default:
  		fmt.Fprintf(stderr, "ccmon: unknown subcommand %q\n\n", args[0])
  		fmt.Fprint(stderr, usage)
  		return 1
  	}
  }

  // The runX functions below are the per-subcommand seams named by the master
  // cmd/ccmon contract. In this skeleton each returns "not implemented"; issues
  // 005 (install/uninstall/doctor), 003 (emit), 006 (serve) and 008 (tui) fill
  // in the bodies and parse their own flags (--settings/--bin/--port) over the
  // args slice, without changing the dispatch in run.

  // runInstall installs the Claude Code hooks into settings.json (issue 005).
  func runInstall(args []string, stdout, stderr io.Writer) int {
  	fmt.Fprintln(stderr, "ccmon: install not implemented")
  	return 1
  }

  // runUninstall removes ccmon hooks from settings.json (issue 005).
  func runUninstall(args []string, stdout, stderr io.Writer) int {
  	fmt.Fprintln(stderr, "ccmon: uninstall not implemented")
  	return 1
  }

  // runDoctor diagnoses installation and spool health (issue 005).
  func runDoctor(args []string, stdout, stderr io.Writer) int {
  	fmt.Fprintln(stderr, "ccmon: doctor not implemented")
  	return 1
  }

  // runEmit appends a hook event to the spool (issue 003). It must never fail the
  // calling hook: it returns 0 under all conditions (NFR1).
  func runEmit(args []string, stdout, stderr io.Writer) int {
  	fmt.Fprintln(stderr, "ccmon: emit not implemented")
  	return 0
  }

  // runServe runs the local web panel on 127.0.0.1 (issue 006).
  func runServe(args []string, stdout, stderr io.Writer) int {
  	fmt.Fprintln(stderr, "ccmon: serve not implemented")
  	return 1
  }

  // runTui runs the terminal UI (issue 008).
  func runTui(args []string, stdout, stderr io.Writer) int {
  	fmt.Fprintln(stderr, "ccmon: tui not implemented")
  	return 1
  }

  const usage = `ccmon — Claude Code session & background-task monitor

  Usage:
    ccmon <command> [flags]

  Commands:
    install     Install Claude Code hooks into settings.json
    uninstall   Remove ccmon hooks from settings.json
    doctor      Diagnose installation and spool health
    emit        Append a hook event to the spool (used by hooks)
    serve       Run the local web panel (127.0.0.1)
    tui         Run the terminal UI

  Flags:
    --version   Print version and exit
    -h, --help  Show this help
  `
  ```
- [ ] **Testleri koş (GREEN).**
  ```powershell
  go test ./...
  ```
  Beklenen: `ok  	github.com/BahtiyarB/ccmon/cmd/ccmon` + diğer paketler `[no test files]`, exit 0.
- [ ] **Windows'ta çalıştığını doğrula (AC #4).**
  ```powershell
  go run ./cmd/ccmon --version
  go run ./cmd/ccmon bogus
  ```
  Beklenen: birincisi `dev` basar (exit 0); ikincisi stderr'e `ccmon: unknown subcommand "bogus"` + kullanım metni basar ve exit 1 ile döner.
- [ ] **Format ve vet doğrulaması** (lefthook kapısına hazırlık):
  ```powershell
  gofmt -l .
  go vet ./...
  ```
  Beklenen: `gofmt -l .` çıktısız (tüm dosyalar biçimli); `go vet` çıktısız.
- [ ] Commit:
  ```powershell
  git add cmd/ccmon/main.go cmd/ccmon/main_test.go
  git commit -m "feat: add ccmon CLI subcommand dispatch and --version" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 3: MIT LICENSE + Go `.gitignore`

Depo hijyeni: MIT lisansı ve derleme/araç çıktısını yok sayan Go-standart `.gitignore`. **Seam testi yoktur;** doğrulama dosya varlığı + `git status` ile.

**Files:**
- Create: `LICENSE`
- Modify: `.gitignore`

Adımlar:

- [ ] `LICENSE` oluştur (MIT; telif sahibi git kullanıcısı):
  ```
  MIT License

  Copyright (c) 2026 Bahtiyar Bircan

  Permission is hereby granted, free of charge, to any person obtaining a copy
  of this software and associated documentation files (the "Software"), to deal
  in the Software without restriction, including without limitation the rights
  to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
  copies of the Software, and to permit persons to whom the Software is
  furnished to do so, subject to the following conditions:

  The above copyright notice and this permission notice shall be included in all
  copies or substantial portions of the Software.

  THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
  IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
  FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
  AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
  LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
  OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
  SOFTWARE.
  ```
- [ ] `.gitignore`'u güncelle (mevcut `.worktrees/` satırı korunur, Go-standart girişler eklenir). Yeni içerik:
  ```gitignore
  # Worktrees
  .worktrees/

  # Compiled binaries
  /ccmon
  /ccmon.exe
  *.exe
  *.dll
  *.so
  *.dylib

  # Test binaries and coverage output
  *.test
  *.out
  coverage.txt

  # Go workspace files
  go.work
  go.work.sum

  # Editor / OS noise
  .DS_Store
  ```
- [ ] Doğrula: derleme artefaktının izlenmediğini kontrol et.
  ```powershell
  go build -o ccmon.exe ./cmd/ccmon
  git status --porcelain
  Remove-Item ccmon.exe
  ```
  Beklenen: `git status --porcelain` çıktısında `ccmon.exe` **görünmez** (yalnız `LICENSE` ve `.gitignore` yeni/değişik olarak listelenir).
- [ ] Commit:
  ```powershell
  git add LICENSE .gitignore
  git commit -m "chore: add MIT LICENSE and Go .gitignore" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 4: lefthook pre-commit kalite kapısı

`go vet ./...` + `go test ./...` + `gofmt -l` boş — üç kontrol (issue AC #3). **Doğrulanmış davranış (api-verification-notes §4 + Context7):** lefthook her komutu `sh -c` ile koşar; Windows'ta Git ile gelen `sh.exe` kullanılır, bu yüzden `test -z "$(gofmt -l .)"` POSIX kabuk deyimi taşınabilirdir. **Seam testi yoktur;** doğrulama `lefthook run pre-commit` ile.

**Files:**
- Create: `lefthook.yml`

Adımlar:

- [ ] lefthook aracını kur (bağımsız CLI; `go.mod`'a bağımlılık **eklemez**):
  ```powershell
  go install github.com/evilmartians/lefthook@latest
  lefthook version
  ```
  Beklenen: `lefthook version` bir sürüm numarası basar. (Not: `$env:GOBIN` ya da `$(go env GOPATH)\bin` `PATH`'te olmalı.)
- [ ] `lefthook.yml` oluştur:
  ```yaml
  # lefthook.yml — pre-commit quality gate for ccmon.
  #
  # lefthook runs each command through `sh -c`; on Windows it resolves the
  # Git-bundled sh.exe, so POSIX shell syntax such as $(...) is portable here.
  pre-commit:
    parallel: false
    commands:
      vet:
        run: go vet ./...
      test:
        run: go test ./...
      gofmt:
        run: test -z "$(gofmt -l .)"
        fail_text: "gofmt found unformatted files; run: gofmt -w ."
  ```
- [ ] Git hook'larını bağla (gerçek commit'lerde kapı devreye girsin):
  ```powershell
  lefthook install
  ```
  Beklenen: `sync hooks: ✔️ (pre-commit)` benzeri bir çıktı.
- [ ] **Üç kontrolün koştuğunu doğrula (AC #3):**
  ```powershell
  lefthook run pre-commit
  ```
  Beklenen: `vet`, `test`, `gofmt` işlerinin üçü de listelenir ve `✔️` (başarılı) ile biter; genel sonuç başarılı.
- [ ] Commit:
  ```powershell
  git add lefthook.yml
  git commit -m "chore: add lefthook pre-commit quality gate" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

### Task 5: git-guardrails Claude Code hook'ları

`git push`, `git reset --hard`, `git clean` gibi yıkıcı komutlar insan onayı gerektirir (issue Kapsam maddesi; CLAUDE.md §9). Bu, **Claude Code PreToolUse hook'ları** ile sağlanır ve `git-guardrails-claude-code` skill'i tarafından `.claude/settings.json`'a yazılır — Go kodu yoktur, dolayısıyla seam testi yoktur. Doğrulama üretilen hook yapılandırmasını inceleyerek yapılır.

**Files:**
- Create: `.claude/settings.json` (skill tarafından üretilir)

Adımlar:

- [ ] `git-guardrails-claude-code` skill'ini çalıştır (kullanıcının kurduğu skill). Skill, `.claude/settings.json` içine yıkıcı git komutlarını (`push`, `reset --hard`, `clean`, `branch -D`, vb.) commit yürütülmeden önce **engelleyen** bir PreToolUse hook'u kurar.
- [ ] **Guardrail yapılandırmasını doğrula:** `.claude/settings.json`'ı oku ve `hooks.PreToolUse` altında `git push`, `git reset --hard` ve `git clean` komutlarını yakalayan/engelleyen bir giriş bulunduğunu teyit et.
  ```powershell
  Get-Content .claude/settings.json
  ```
  Beklenen: `PreToolUse` hook girişi mevcut ve en az `git push`, `git reset --hard`, `git clean` desenlerini kapsıyor.
- [ ] **Engellemenin çalıştığını doğrula (yıkıcı olmayan sınama):** Bir Claude Code oturumunda zararsız-ama-eşleşen bir komut denemesi (ör. `git push --dry-run`) hook tarafından insan onayına takılmalı; onay isteği görünmeli, komut otomatik yürütülmemeli.
- [ ] Commit:
  ```powershell
  git add .claude/settings.json
  git commit -m "chore: add git-guardrails Claude Code hooks" -m "Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>"
  ```

---

## Kabul Kriterleri Eşlemesi

| Kabul Kriteri (issue 001) | Görev |
|---|---|
| `go build ./...` ve `go test ./...` temiz geçer (en az bir placeholder test) | Görev 1 (build/vet/test iskeleti) + Görev 2 (placeholder + seam testi `main_test.go`) |
| `ccmon --version` sürüm basar; bilinmeyen alt komut yardım metni + exit 1 | Görev 2 |
| `lefthook run pre-commit` üç kontrolü koşar (`go vet` + `go test` + `gofmt -l` boş) | Görev 4 |
| Windows'ta derlenir ve çalışır (birincil geliştirme ortamı) | Görev 2 (`go run ./cmd/ccmon --version` doğrulaması); tüm görevler PowerShell/Windows'ta koşar |

Ek kapsam maddesi (AC checkbox'ı değil, issue Kapsam'ında): git-guardrails `push`/`reset --hard`/`clean` insan onaylı → **Görev 5**.
