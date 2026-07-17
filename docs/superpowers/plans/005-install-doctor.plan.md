# Issue 005 — install / uninstall / doctor Implementation Plan

> **For agentic workers:** Execute task-by-task with checkbox tracking. Baseline: all existing tests green before starting.

**Goal:** `~/.claude/settings.json` içindeki Claude Code hook girişlerini güvenli (yedekli), idempotent ve seçici (ccmon dışı girişlere dokunmadan) yöneten `Install`/`Uninstall` fonksiyonlarını, kurulum sağlığını raporlayan `Doctor` denetimini ve bunları `ccmon install|uninstall|doctor` alt komutlarına bağlayan CLI kablolamasını yazmak.

**Architecture:** Tüm settings düzenleme mantığı `internal/source/claudecode/install.go` içinde saf, dosya-yolu-enjekte-edilebilir fonksiyonlar olarak durur; settings JSON'u `map[string]json.RawMessage` (üst düzey) + `map[string][]json.RawMessage` (hook olayı → matcher grupları) olarak ayrıştırılır, böylece bilmediğimiz üst düzey anahtarlar ve yabancı hook girişleri kayıpsız korunur. `cmd/ccmon/main.go` yalnız bayrak ayrıştırıp bu fonksiyonları çağıran ince bir kablolama katmanıdır; iş mantığı test edilen fonksiyonlarda olduğu için CLI katmanı ayrı test edilmez, derleme + `go vet` ile doğrulanır.

**Interfaces:**

Consumes (önceki issue'lardan — master'dan birebir):

```go
// internal/store (issue 002)
func New(dir string) *store.Store
func (s *store.Store) ReadAll() (events []event.Event, skipped int, err error)

// internal/paths (issue 002)
func EventsDir() (string, error) // DataDir()/events
func ServeFile() (string, error) // DataDir()/serve.json
```

Produces (sonraki issue'lar ve CLI buna dayanır — master'dan birebir):

```go
// internal/source/claudecode
type InstallResult struct {
	Changed    bool
	BackupPath string // ilk değişiklikte "<settings>.bak"
}

func Install(settingsPath, binPath string) (InstallResult, error)   // idempotent; ccmon dışı girişlere dokunmaz; bozuk JSON → değişiklik yapmadan hata
func Uninstall(settingsPath string) (InstallResult, error)          // "bizim" giriş: args[0]=="emit" && basename(command)∈{ccmon,ccmon.exe}
func HooksUpToDate(settingsPath, binPath string) (bool, error)
```

Bu issue'ya özgü, master'da kilitli olmayan yeni tipler (`Doctor`, `DoctorInput`, `Check`) — yalnız bu paket ve `cmd/ccmon` tüketir; imzaları aşağıda Task 4'te tanımlanır.

**Kurulum sözleşmesi (spec §5.1 + api-verification-notes §1.6):** Her yönetilen hook olayı için tek bir ccmon girişi; komut = mutlak `binPath`, `args=["emit"]`, `async=true`, `timeout=5`. Matcher yalnız `PreToolUse`/`PostToolUse`/`PostToolUseFailure` olaylarında `"Bash"`; diğer 9 olayda matcher yok. Yönetilen 12 olay: `SessionStart`, `SessionEnd`, `UserPromptSubmit`, `Stop`, `SubagentStart`, `SubagentStop`, `TaskCreated`, `TaskCompleted`, `Notification`, `PreToolUse`, `PostToolUse`, `PostToolUseFailure`.

**Baseline (başlamadan önce):** Issue 001-003 tamamlanmış; `go test ./...` yeşil; `internal/source/claudecode/hook.go` ve `internal/store` mevcut. Bunu doğrula:

```powershell
go test ./...
```

Beklenen: tüm paketler `ok`. Bu issue `internal/source/claudecode/install.go` (+ `install_test.go`, `testdata/settings/`) dosyalarını ekler ve `cmd/ccmon/main.go`'yu doldurur.

---

### Task 1: Install — yedekli, idempotent, seçici hook kurulumu

**Files:**
- Create: `internal/source/claudecode/install.go`
- Test: `internal/source/claudecode/install_test.go`
- Create (fixtures): `internal/source/claudecode/testdata/settings/empty.json`, `no-hooks.json`, `other-hooks.json`, `old-ccmon.json`, `corrupt.json`
- Create (golden): `internal/source/claudecode/testdata/settings/empty.golden.json`, `no-hooks.golden.json`, `other-hooks.golden.json`, `old-ccmon.golden.json`

Adımlar:

- [ ] **1.1 — Fixture dosyalarını oluştur.** Golden karşılaştırması anlamsal (semantic) JSON eşitliğiyle yapılır (bkz. 1.3 `jsonEqual`), bu yüzden fixture'lar okunabilir biçimde yazılabilir. Test edilen binary yolu sabittir: `C:/tools/ccmon.exe` (JSON'da kaçış gerektirmemesi için ileri eğik çizgi; `filepath.Base` Windows'ta her iki ayracı da tanır).

  `testdata/settings/empty.json` — **tamamen boş dosya (0 bayt)**. `Set-Content -Encoding utf8` Windows PowerShell 5.1'de UTF-8 BOM yazacağı (dosya 0 bayt olmayacak) için `New-Item` ile gerçek 0-baytlık dosya oluştur:

  ```powershell
  New-Item -ItemType Directory -Force internal/source/claudecode/testdata/settings | Out-Null
  New-Item -ItemType File -Force internal/source/claudecode/testdata/settings/empty.json | Out-Null
  ```

  `testdata/settings/no-hooks.json`:

  ```json
  {
    "model": "claude-sonnet-4-5",
    "permissions": {
      "allow": ["Bash(git status:*)"]
    }
  }
  ```

  `testdata/settings/other-hooks.json` (ccmon dışı hook'lar — biri yönetilen olayda `PreToolUse/Edit`, biri yönetilmeyen olayda `PreCompact`):

  ```json
  {
    "hooks": {
      "PreToolUse": [
        {
          "matcher": "Edit",
          "hooks": [
            { "type": "command", "command": "/usr/local/bin/audit", "args": ["log"] }
          ]
        }
      ],
      "PreCompact": [
        {
          "hooks": [
            { "type": "command", "command": "/usr/local/bin/audit", "args": ["compact"] }
          ]
        }
      ]
    }
  }
  ```

  `testdata/settings/old-ccmon.json` (eski `binPath` ile önceden kurulmuş 12 olay):

  ```json
  {
    "hooks": {
      "SessionStart":       [ { "hooks": [ { "type": "command", "command": "C:/old/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "SessionEnd":         [ { "hooks": [ { "type": "command", "command": "C:/old/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "UserPromptSubmit":   [ { "hooks": [ { "type": "command", "command": "C:/old/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "Stop":               [ { "hooks": [ { "type": "command", "command": "C:/old/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "SubagentStart":      [ { "hooks": [ { "type": "command", "command": "C:/old/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "SubagentStop":       [ { "hooks": [ { "type": "command", "command": "C:/old/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "TaskCreated":        [ { "hooks": [ { "type": "command", "command": "C:/old/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "TaskCompleted":      [ { "hooks": [ { "type": "command", "command": "C:/old/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "Notification":       [ { "hooks": [ { "type": "command", "command": "C:/old/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "PreToolUse":         [ { "matcher": "Bash", "hooks": [ { "type": "command", "command": "C:/old/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "PostToolUse":        [ { "matcher": "Bash", "hooks": [ { "type": "command", "command": "C:/old/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "PostToolUseFailure": [ { "matcher": "Bash", "hooks": [ { "type": "command", "command": "C:/old/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ]
    }
  }
  ```

  `testdata/settings/corrupt.json` (geçersiz, boş olmayan JSON):

  ```text
  { "hooks": { "Stop": [ this is not valid json
  ```

- [ ] **1.2 — Golden dosyalarını oluştur.** `empty.golden.json` ve `old-ccmon.golden.json` **aynı içeriktir** (12 olay, yeni `C:/tools/ccmon.exe` yolu):

  ```json
  {
    "hooks": {
      "SessionStart":       [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "SessionEnd":         [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "UserPromptSubmit":   [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "Stop":               [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "SubagentStart":      [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "SubagentStop":       [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "TaskCreated":        [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "TaskCompleted":      [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "Notification":       [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "PreToolUse":         [ { "matcher": "Bash", "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "PostToolUse":        [ { "matcher": "Bash", "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "PostToolUseFailure": [ { "matcher": "Bash", "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ]
    }
  }
  ```

  `no-hooks.golden.json` — üst düzey `model` ve `permissions` anahtarları korunur, tam hook bloğu eklenir:

  ```json
  {
    "model": "claude-sonnet-4-5",
    "permissions": {
      "allow": ["Bash(git status:*)"]
    },
    "hooks": {
      "SessionStart":       [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "SessionEnd":         [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "UserPromptSubmit":   [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "Stop":               [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "SubagentStart":      [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "SubagentStop":       [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "TaskCreated":        [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "TaskCompleted":      [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "Notification":       [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "PreToolUse":         [ { "matcher": "Bash", "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "PostToolUse":        [ { "matcher": "Bash", "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "PostToolUseFailure": [ { "matcher": "Bash", "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ]
    }
  }
  ```

  `other-hooks.golden.json` — `PreToolUse` dizisinde **önce** yabancı `Edit` grubu, **sonra** ccmon `Bash` grubu (install yabancı grupları korur, ccmon grubunu sona ekler); yönetilmeyen `PreCompact` aynen korunur; diğer 11 yönetilen olay eklenir:

  ```json
  {
    "hooks": {
      "PreCompact": [
        { "hooks": [ { "type": "command", "command": "/usr/local/bin/audit", "args": ["compact"] } ] }
      ],
      "PreToolUse": [
        { "matcher": "Edit", "hooks": [ { "type": "command", "command": "/usr/local/bin/audit", "args": ["log"] } ] },
        { "matcher": "Bash", "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] }
      ],
      "PostToolUse":        [ { "matcher": "Bash", "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "PostToolUseFailure": [ { "matcher": "Bash", "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "Notification":       [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "SessionStart":       [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "SessionEnd":         [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "UserPromptSubmit":   [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "Stop":               [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "SubagentStart":      [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "SubagentStop":       [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "TaskCreated":        [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ],
      "TaskCompleted":      [ { "hooks": [ { "type": "command", "command": "C:/tools/ccmon.exe", "args": ["emit"], "async": true, "timeout": 5 } ] } ]
    }
  }
  ```

- [ ] **1.3 — Başarısız testi yaz.** `internal/source/claudecode/install_test.go` dosyasını oluştur (harici test paketi `claudecode_test`, yalnız public API'yi test eder):

  ```go
  package claudecode_test

  import (
  	"encoding/json"
  	"os"
  	"path/filepath"
  	"reflect"
  	"testing"

  	"github.com/BahtiyarB/ccmon/internal/source/claudecode"
  )

  const testBin = "C:/tools/ccmon.exe"

  func jsonEqual(t *testing.T, got, want []byte) {
  	t.Helper()
  	var gv, wv interface{}
  	if err := json.Unmarshal(got, &gv); err != nil {
  		t.Fatalf("unmarshal got: %v\n%s", err, got)
  	}
  	if err := json.Unmarshal(want, &wv); err != nil {
  		t.Fatalf("unmarshal want: %v\n%s", err, want)
  	}
  	if !reflect.DeepEqual(gv, wv) {
  		t.Fatalf("JSON mismatch\n got: %s\nwant: %s", got, want)
  	}
  }

  func copyToTemp(t *testing.T, srcName string) string {
  	t.Helper()
  	data, err := os.ReadFile(filepath.Join("testdata", "settings", srcName))
  	if err != nil {
  		t.Fatalf("read fixture %s: %v", srcName, err)
  	}
  	dst := filepath.Join(t.TempDir(), "settings.json")
  	if err := os.WriteFile(dst, data, 0o644); err != nil {
  		t.Fatalf("write temp settings: %v", err)
  	}
  	return dst
  }

  func TestInstallGolden(t *testing.T) {
  	cases := []struct {
  		name   string
  		input  string
  		golden string
  	}{
  		{"empty file", "empty.json", "empty.golden.json"},
  		{"no hooks section", "no-hooks.json", "no-hooks.golden.json"},
  		{"foreign hooks present", "other-hooks.json", "other-hooks.golden.json"},
  		{"old ccmon entries", "old-ccmon.json", "old-ccmon.golden.json"},
  	}
  	for _, tc := range cases {
  		t.Run(tc.name, func(t *testing.T) {
  			path := copyToTemp(t, tc.input)
  			res, err := claudecode.Install(path, testBin)
  			if err != nil {
  				t.Fatalf("Install: %v", err)
  			}
  			if !res.Changed {
  				t.Fatalf("expected Changed=true on first install")
  			}
  			got, err := os.ReadFile(path)
  			if err != nil {
  				t.Fatalf("read result: %v", err)
  			}
  			want, err := os.ReadFile(filepath.Join("testdata", "settings", tc.golden))
  			if err != nil {
  				t.Fatalf("read golden: %v", err)
  			}
  			jsonEqual(t, got, want)
  		})
  	}
  }

  func TestInstallIdempotentWithBackup(t *testing.T) {
  	path := copyToTemp(t, "other-hooks.json")

  	res1, err := claudecode.Install(path, testBin)
  	if err != nil {
  		t.Fatalf("first install: %v", err)
  	}
  	if !res1.Changed {
  		t.Fatalf("first install should change the file")
  	}
  	if res1.BackupPath == "" {
  		t.Fatalf("first install should create a backup")
  	}
  	if _, err := os.Stat(res1.BackupPath); err != nil {
  		t.Fatalf("backup file missing: %v", err)
  	}
  	afterFirst, _ := os.ReadFile(path)

  	res2, err := claudecode.Install(path, testBin)
  	if err != nil {
  		t.Fatalf("second install: %v", err)
  	}
  	if res2.Changed {
  		t.Fatalf("second install must be a no-op")
  	}
  	if res2.BackupPath != "" {
  		t.Fatalf("second install must not create a backup")
  	}
  	afterSecond, _ := os.ReadFile(path)
  	if string(afterFirst) != string(afterSecond) {
  		t.Fatalf("file changed on idempotent re-run")
  	}
  }

  func TestInstallCorruptJSONNoChange(t *testing.T) {
  	path := copyToTemp(t, "corrupt.json")
  	before, _ := os.ReadFile(path)

  	_, err := claudecode.Install(path, testBin)
  	if err == nil {
  		t.Fatalf("expected error on corrupt settings JSON")
  	}
  	after, _ := os.ReadFile(path)
  	if string(before) != string(after) {
  		t.Fatalf("corrupt-input file must not be modified")
  	}
  	if _, statErr := os.Stat(path + ".bak"); !os.IsNotExist(statErr) {
  		t.Fatalf("no backup should be written on error")
  	}
  }
  ```

- [ ] **1.4 — Testi çalıştır, RED gör.**

  ```powershell
  go test ./internal/source/claudecode/...
  ```

  Beklenen (derleme hatası, `Install` henüz tanımsız):

  ```text
  # github.com/BahtiyarB/ccmon/internal/source/claudecode_test [github.com/BahtiyarB/ccmon/internal/source/claudecode.test]
  internal\source\claudecode\install_test.go:XX:YY: undefined: claudecode.Install
  FAIL    github.com/BahtiyarB/ccmon/internal/source/claudecode [build failed]
  ```

- [ ] **1.5 — Minimal implementasyonu yaz.** `internal/source/claudecode/install.go`:

  ```go
  package claudecode

  import (
  	"bytes"
  	"encoding/json"
  	"fmt"
  	"os"
  	"path/filepath"
  )

  // InstallResult reports what an Install call did.
  type InstallResult struct {
  	Changed    bool
  	BackupPath string // set to "<settings>.bak" on the first change only
  }

  // eventSpec is a managed Claude Code hook event. Bash tool events carry the
  // "Bash" matcher; all other events carry no matcher.
  type eventSpec struct {
  	name    string
  	matcher string // "" when the event has no matcher
  }

  // managedEvents lists every hook event ccmon installs, in spec §5.1 order.
  func managedEvents() []eventSpec {
  	return []eventSpec{
  		{"SessionStart", ""},
  		{"SessionEnd", ""},
  		{"UserPromptSubmit", ""},
  		{"Stop", ""},
  		{"SubagentStart", ""},
  		{"SubagentStop", ""},
  		{"TaskCreated", ""},
  		{"TaskCompleted", ""},
  		{"Notification", ""},
  		{"PreToolUse", "Bash"},
  		{"PostToolUse", "Bash"},
  		{"PostToolUseFailure", "Bash"},
  	}
  }

  type hookCmd struct {
  	Type    string   `json:"type"`
  	Command string   `json:"command"`
  	Args    []string `json:"args,omitempty"`
  	Async   bool     `json:"async,omitempty"`
  	Timeout int      `json:"timeout,omitempty"`
  }

  type hookGroup struct {
  	Matcher string    `json:"matcher,omitempty"`
  	Hooks   []hookCmd `json:"hooks"`
  }

  // hookIsOurs reports whether a hook command is one ccmon installed:
  // args[0]=="emit" and the command basename is exactly "ccmon" or "ccmon.exe"
  // (case-sensitive exact match, per the locked master contract
  // basename(command)∈{ccmon,ccmon.exe}).
  func hookIsOurs(h hookCmd) bool {
  	if len(h.Args) == 0 || h.Args[0] != "emit" {
  		return false
  	}
  	base := filepath.Base(h.Command)
  	return base == "ccmon" || base == "ccmon.exe"
  }

  // groupIsOurs reports whether a raw matcher group contains a ccmon hook.
  func groupIsOurs(raw json.RawMessage) bool {
  	var g hookGroup
  	if err := json.Unmarshal(raw, &g); err != nil {
  		return false
  	}
  	for _, h := range g.Hooks {
  		if hookIsOurs(h) {
  			return true
  		}
  	}
  	return false
  }

  // ourGroup builds the ccmon matcher group for one event.
  func ourGroup(spec eventSpec, binPath string) hookGroup {
  	return hookGroup{
  		Matcher: spec.matcher,
  		Hooks: []hookCmd{{
  			Type:    "command",
  			Command: binPath,
  			Args:    []string{"emit"},
  			Async:   true,
  			Timeout: 5,
  		}},
  	}
  }

  // readOrEmpty reads a settings file, treating a missing file as empty content.
  func readOrEmpty(path string) ([]byte, error) {
  	data, err := os.ReadFile(path)
  	if err != nil {
  		if os.IsNotExist(err) {
  			return []byte{}, nil
  		}
  		return nil, fmt.Errorf("read settings: %w", err)
  	}
  	return data, nil
  }

  // utf8BOM is the byte order mark Windows editors and PowerShell often prepend
  // to settings.json; encoding/json rejects it, so it is stripped before parsing.
  var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

  // parseTop parses the top-level settings object, preserving unknown keys as
  // raw JSON. A leading UTF-8 BOM is stripped; empty/whitespace-only input is
  // treated as an empty object.
  func parseTop(data []byte) (map[string]json.RawMessage, error) {
  	data = bytes.TrimPrefix(data, utf8BOM)
  	if len(bytes.TrimSpace(data)) == 0 {
  		return map[string]json.RawMessage{}, nil
  	}
  	var top map[string]json.RawMessage
  	if err := json.Unmarshal(data, &top); err != nil {
  		return nil, fmt.Errorf("invalid settings JSON: %w", err)
  	}
  	if top == nil {
  		top = map[string]json.RawMessage{}
  	}
  	return top, nil
  }

  // parseHooks parses the "hooks" section into event -> raw matcher groups,
  // preserving foreign groups byte-for-byte.
  func parseHooks(top map[string]json.RawMessage) (map[string][]json.RawMessage, error) {
  	hooks := map[string][]json.RawMessage{}
  	raw, ok := top["hooks"]
  	if !ok {
  		return hooks, nil
  	}
  	if err := json.Unmarshal(raw, &hooks); err != nil {
  		return nil, fmt.Errorf("invalid hooks section: %w", err)
  	}
  	if hooks == nil {
  		hooks = map[string][]json.RawMessage{}
  	}
  	return hooks, nil
  }

  // encodeTop re-attaches the hooks section and marshals the settings object.
  // An empty hooks map drops the "hooks" key entirely.
  func encodeTop(top map[string]json.RawMessage, hooks map[string][]json.RawMessage) ([]byte, error) {
  	if len(hooks) == 0 {
  		delete(top, "hooks")
  	} else {
  		rawHooks, err := json.Marshal(hooks)
  		if err != nil {
  			return nil, fmt.Errorf("marshal hooks: %w", err)
  		}
  		top["hooks"] = json.RawMessage(rawHooks)
  	}
  	out, err := json.MarshalIndent(top, "", "  ")
  	if err != nil {
  		return nil, fmt.Errorf("marshal settings: %w", err)
  	}
  	out = append(out, '\n')
  	return out, nil
  }

  // buildInstalled returns the canonical settings content with ccmon hooks
  // installed for binPath. Foreign top-level keys and foreign hook groups are
  // preserved; existing ccmon groups are replaced.
  func buildInstalled(data []byte, binPath string) ([]byte, error) {
  	top, err := parseTop(data)
  	if err != nil {
  		return nil, err
  	}
  	hooks, err := parseHooks(top)
  	if err != nil {
  		return nil, err
  	}
  	for _, spec := range managedEvents() {
  		groups := hooks[spec.name]
  		kept := make([]json.RawMessage, 0, len(groups)+1)
  		for _, g := range groups {
  			if !groupIsOurs(g) {
  				kept = append(kept, g)
  			}
  		}
  		rawGroup, err := json.Marshal(ourGroup(spec, binPath))
  		if err != nil {
  			return nil, fmt.Errorf("marshal hook group: %w", err)
  		}
  		kept = append(kept, json.RawMessage(rawGroup))
  		hooks[spec.name] = kept
  	}
  	return encodeTop(top, hooks)
  }

  // Install installs ccmon hooks into settingsPath for binPath. It is idempotent
  // (no change → Changed=false, no backup), touches no non-ccmon entries, and on
  // invalid JSON returns an error without modifying the file. On the first change
  // to an existing file it writes a "<settings>.bak" backup.
  func Install(settingsPath, binPath string) (InstallResult, error) {
  	orig, err := readOrEmpty(settingsPath)
  	if err != nil {
  		return InstallResult{}, err
  	}
  	next, err := buildInstalled(orig, binPath)
  	if err != nil {
  		return InstallResult{}, err
  	}
  	if bytes.Equal(orig, next) {
  		return InstallResult{Changed: false}, nil
  	}
  	res := InstallResult{Changed: true}
  	origExists := true
  	if _, statErr := os.Stat(settingsPath); os.IsNotExist(statErr) {
  		origExists = false
  	}
  	bakPath := settingsPath + ".bak"
  	if origExists {
  		if _, statErr := os.Stat(bakPath); os.IsNotExist(statErr) {
  			if err := os.WriteFile(bakPath, orig, 0o644); err != nil {
  				return InstallResult{}, fmt.Errorf("write backup: %w", err)
  			}
  			res.BackupPath = bakPath
  		}
  	}
  	if err := os.WriteFile(settingsPath, next, 0o644); err != nil {
  		return InstallResult{}, fmt.Errorf("write settings: %w", err)
  	}
  	return res, nil
  }
  ```

- [ ] **1.6 — Testleri çalıştır, GREEN gör.**

  ```powershell
  go test ./internal/source/claudecode/...
  ```

  Beklenen:

  ```text
  ok      github.com/BahtiyarB/ccmon/internal/source/claudecode
  ```

- [ ] **1.7 — Commit.**

  ```text
  feat(claudecode): add idempotent settings.json hook install with backup

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>
  ```

---

### Task 2: Uninstall — yalnız ccmon girişlerini sök

**Files:**
- Modify: `internal/source/claudecode/install.go`
- Modify: `internal/source/claudecode/install_test.go`

**Bayt-denklik güvencesi (issue Kapsam — "dosyanın kalanı bayt-denk korunur"):** ccmon hook girişleri settings.json'a yalnız `Install` üzerinden girer; `Install` tüm belgeyi kanonik biçimde yazar (`encodeTop`: `MarshalIndent` 2 boşluk girinti, üst düzey ve olay anahtarları sıralı, sonda tek `\n`). `Uninstall` **aynı** `encodeTop` seri hale getiricisini kullanır ve yalnız ccmon gruplarını çıkarır: bilinmeyen üst düzey anahtarlar, yabancı hook olayları ve yabancı matcher grupları (iç anahtar sırası `json.RawMessage` ile korunur) değişmeden yeniden üretilir. ccmon içeren bir dosya zaten kanonik olduğundan, çıktının ccmon-dışı kalanı girdiyle **bayt-bayt** aynıdır; yalnızca boşalan olay anahtarları ve boşalan `hooks` bloğu silinir. Bu güvence, step 2.1'deki `TestUninstallByteEquivalentRemainder` ile bir **bayt** karşılaştırmasıyla doğrulanır (yalnız `jsonEqual` semantic karşılaştırma değil): `install → uninstall → install` bayt-kararlıdır — reinstall'un tekrar birebir aynı baytları üretebilmesi, uninstall'un ccmon-dışı kalanı (yabancı grupların iç anahtar sırası dahil) baytça koruduğunu kanıtlar. Bu kendine yeten kontrol, CRLF olarak checkout edilebilen bir golden dosyasına bağlı olmadığı için Windows'ta da kararlıdır.

Adımlar:

- [ ] **2.1 — Başarısız testleri yaz.** `install_test.go` sonuna ekle. `TestUninstallByteEquivalentRemainder` issue Kapsam'ın "dosyanın kalanı bayt-denk korunur" gereğini **bayt** karşılaştırmasıyla doğrular (yalnız `jsonEqual` semantic değil); `TestUninstallPreservesForeignHooks` semantic round-trip'i; `TestUninstallNoOpWhenAbsent` ccmon içermeyen dosyaya hiç dokunulmadığını doğrular:

  ```go
  func TestUninstallByteEquivalentRemainder(t *testing.T) {
  	// Issue 005 Kapsam: uninstall sonrası "dosyanın kalanı bayt-denk korunur".
  	// Install kanonik biçim yazar; Uninstall aynı encodeTop ile yalnız ccmon
  	// gruplarını çıkarır. install -> uninstall -> install baytça kararlıysa,
  	// uninstall ccmon-dışı kalanı (yabancı üst düzey anahtarlar + yabancı hook
  	// grupları, iç anahtar sırası dahil) bayt-bayt korumuş demektir. Bu bir BAYT
  	// karşılaştırmasıdır ve CRLF olarak checkout edilebilen bir golden dosyasına
  	// bağlı olmadığı için Windows'ta da kararlıdır.
  	path := copyToTemp(t, "other-hooks.json")
  	if _, err := claudecode.Install(path, testBin); err != nil {
  		t.Fatalf("install: %v", err)
  	}
  	installed, err := os.ReadFile(path)
  	if err != nil {
  		t.Fatalf("read installed: %v", err)
  	}
  	res, err := claudecode.Uninstall(path)
  	if err != nil {
  		t.Fatalf("uninstall: %v", err)
  	}
  	if !res.Changed {
  		t.Fatalf("uninstall should change an installed file")
  	}
  	if _, err := claudecode.Install(path, testBin); err != nil {
  		t.Fatalf("reinstall: %v", err)
  	}
  	reinstalled, err := os.ReadFile(path)
  	if err != nil {
  		t.Fatalf("read reinstalled: %v", err)
  	}
  	if string(installed) != string(reinstalled) {
  		t.Fatalf("uninstall must preserve the non-ccmon remainder byte-for-byte; install->uninstall->install is not byte-stable\ninstalled:   %s\nreinstalled: %s", installed, reinstalled)
  	}
  }

  func TestUninstallPreservesForeignHooks(t *testing.T) {
  	path := copyToTemp(t, "other-hooks.json")
  	original, _ := os.ReadFile(path)

  	if _, err := claudecode.Install(path, testBin); err != nil {
  		t.Fatalf("install: %v", err)
  	}
  	res, err := claudecode.Uninstall(path)
  	if err != nil {
  		t.Fatalf("uninstall: %v", err)
  	}
  	if !res.Changed {
  		t.Fatalf("uninstall should change an installed file")
  	}
  	got, _ := os.ReadFile(path)
  	jsonEqual(t, got, original)
  }

  func TestUninstallNoOpWhenAbsent(t *testing.T) {
  	path := copyToTemp(t, "other-hooks.json")
  	before, _ := os.ReadFile(path)

  	res, err := claudecode.Uninstall(path)
  	if err != nil {
  		t.Fatalf("uninstall: %v", err)
  	}
  	if res.Changed {
  		t.Fatalf("uninstall on a file without ccmon hooks must be a no-op")
  	}
  	after, _ := os.ReadFile(path)
  	if string(before) != string(after) {
  		t.Fatalf("no-op uninstall must not rewrite the file")
  	}
  }
  ```

- [ ] **2.2 — Testi çalıştır, RED gör.**

  ```powershell
  go test ./internal/source/claudecode/... -run TestUninstall
  ```

  Beklenen (derleme hatası, `Uninstall` tanımsız):

  ```text
  internal\source\claudecode\install_test.go:XX:YY: undefined: claudecode.Uninstall
  FAIL    github.com/BahtiyarB/ccmon/internal/source/claudecode [build failed]
  ```

- [ ] **2.3 — Minimal implementasyonu yaz.** `install.go` sonuna ekle. `removed` bayrağı sayesinde yalnız gerçekten ccmon girişi sökülünce dosya yeniden yazılır; ccmon girişi yoksa dosyaya hiç dokunulmaz (biçim yeniden düzenlenmez):

  ```go
  // Uninstall removes every ccmon hook group from settingsPath, leaving all
  // non-ccmon entries intact. If no ccmon group is present the file is left
  // untouched and Changed=false.
  func Uninstall(settingsPath string) (InstallResult, error) {
  	orig, err := readOrEmpty(settingsPath)
  	if err != nil {
  		return InstallResult{}, err
  	}
  	top, err := parseTop(orig)
  	if err != nil {
  		return InstallResult{}, err
  	}
  	hooks, err := parseHooks(top)
  	if err != nil {
  		return InstallResult{}, err
  	}
  	removed := false
  	for name, groups := range hooks {
  		kept := make([]json.RawMessage, 0, len(groups))
  		for _, g := range groups {
  			if groupIsOurs(g) {
  				removed = true
  				continue
  			}
  			kept = append(kept, g)
  		}
  		if len(kept) == 0 {
  			delete(hooks, name)
  		} else {
  			hooks[name] = kept
  		}
  	}
  	if !removed {
  		return InstallResult{Changed: false}, nil
  	}
  	next, err := encodeTop(top, hooks)
  	if err != nil {
  		return InstallResult{}, err
  	}
  	if err := os.WriteFile(settingsPath, next, 0o644); err != nil {
  		return InstallResult{}, fmt.Errorf("write settings: %w", err)
  	}
  	return InstallResult{Changed: true}, nil
  }
  ```

- [ ] **2.4 — Testleri çalıştır, GREEN gör.**

  ```powershell
  go test ./internal/source/claudecode/...
  ```

  Beklenen:

  ```text
  ok      github.com/BahtiyarB/ccmon/internal/source/claudecode
  ```

- [ ] **2.5 — Commit.**

  ```text
  feat(claudecode): add hook uninstall preserving foreign entries

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>
  ```

---

### Task 3: HooksUpToDate — settings güncellik denetimi

**Files:**
- Modify: `internal/source/claudecode/install.go`
- Modify: `internal/source/claudecode/install_test.go`

Adımlar:

- [ ] **3.1 — Başarısız testi yaz.** `install_test.go` sonuna ekle:

  ```go
  func TestHooksUpToDate(t *testing.T) {
  	installed := copyToTemp(t, "other-hooks.json")
  	if _, err := claudecode.Install(installed, testBin); err != nil {
  		t.Fatalf("install: %v", err)
  	}

  	ok, err := claudecode.HooksUpToDate(installed, testBin)
  	if err != nil {
  		t.Fatalf("HooksUpToDate: %v", err)
  	}
  	if !ok {
  		t.Fatalf("freshly installed hooks should be up to date")
  	}

  	stale, err := claudecode.HooksUpToDate(installed, "C:/other/ccmon.exe")
  	if err != nil {
  		t.Fatalf("HooksUpToDate stale: %v", err)
  	}
  	if stale {
  		t.Fatalf("hooks pointing to a different binary must be reported out of date")
  	}

  	fresh := copyToTemp(t, "no-hooks.json")
  	ok2, err := claudecode.HooksUpToDate(fresh, testBin)
  	if err != nil {
  		t.Fatalf("HooksUpToDate no-hooks: %v", err)
  	}
  	if ok2 {
  		t.Fatalf("a file without ccmon hooks must not be up to date")
  	}
  }
  ```

- [ ] **3.2 — Testi çalıştır, RED gör.**

  ```powershell
  go test ./internal/source/claudecode/... -run TestHooksUpToDate
  ```

  Beklenen (derleme hatası, `HooksUpToDate` tanımsız):

  ```text
  internal\source\claudecode\install_test.go:XX:YY: undefined: claudecode.HooksUpToDate
  FAIL    github.com/BahtiyarB/ccmon/internal/source/claudecode [build failed]
  ```

- [ ] **3.3 — Minimal implementasyonu yaz.** `install.go` sonuna ekle:

  ```go
  // eventHasCurrentOurs reports whether groups contain a ccmon group with the
  // given matcher whose command equals binPath (i.e. installed and up to date).
  func eventHasCurrentOurs(groups []json.RawMessage, matcher, binPath string) bool {
  	for _, raw := range groups {
  		var g hookGroup
  		if err := json.Unmarshal(raw, &g); err != nil {
  			continue
  		}
  		if g.Matcher != matcher {
  			continue
  		}
  		for _, h := range g.Hooks {
  			if len(h.Args) > 0 && h.Args[0] == "emit" && h.Command == binPath {
  				return true
  			}
  		}
  	}
  	return false
  }

  // HooksUpToDate reports whether settingsPath already contains a current ccmon
  // hook entry (command == binPath) for every managed event. A missing file
  // reports (false, nil); invalid JSON reports an error.
  func HooksUpToDate(settingsPath, binPath string) (bool, error) {
  	data, err := os.ReadFile(settingsPath)
  	if err != nil {
  		if os.IsNotExist(err) {
  			return false, nil
  		}
  		return false, fmt.Errorf("read settings: %w", err)
  	}
  	top, err := parseTop(data)
  	if err != nil {
  		return false, err
  	}
  	hooks, err := parseHooks(top)
  	if err != nil {
  		return false, err
  	}
  	for _, spec := range managedEvents() {
  		if !eventHasCurrentOurs(hooks[spec.name], spec.matcher, binPath) {
  			return false, nil
  		}
  	}
  	return true, nil
  }
  ```

- [ ] **3.4 — Testleri çalıştır, GREEN gör.**

  ```powershell
  go test ./internal/source/claudecode/...
  ```

  Beklenen:

  ```text
  ok      github.com/BahtiyarB/ccmon/internal/source/claudecode
  ```

- [ ] **3.5 — Commit.**

  ```text
  feat(claudecode): add HooksUpToDate settings check

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>
  ```

---

### Task 4: Doctor — sağlık denetimleri

**Files:**
- Modify: `internal/source/claudecode/install.go`
- Modify: `internal/source/claudecode/install_test.go`

`Doctor`, altı denetimi issue Kapsam sırasıyla (`binary`, `hooks installed`, `spool writable`, `claude directory`, `serve running`, `spool integrity`) tamamen enjekte edilen yollar üzerinden çalıştırır; `time.Now()` sızmaz, ağ yalnız 127.0.0.1 dial'ıyla (sabit 200 ms zaman aşımı) sınırlıdır.

Adımlar:

- [ ] **4.1 — Başarısız testi yaz.** `install_test.go` sonuna ekle. Import bloğuna `fmt`, `net`, `strings` ekle (goimports/hook otomatik ekleyecektir):

  ```go
  func TestDoctorAllGreen(t *testing.T) {
  	dir := t.TempDir()

  	claudeDir := filepath.Join(dir, ".claude")
  	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
  		t.Fatal(err)
  	}
  	settingsPath := filepath.Join(claudeDir, "settings.json")
  	if err := os.WriteFile(settingsPath, []byte("{}"), 0o644); err != nil {
  		t.Fatal(err)
  	}
  	binPath := filepath.Join(dir, "ccmon.exe")
  	if err := os.WriteFile(binPath, []byte("binary"), 0o755); err != nil {
  		t.Fatal(err)
  	}
  	if _, err := claudecode.Install(settingsPath, binPath); err != nil {
  		t.Fatalf("install: %v", err)
  	}

  	eventsDir := filepath.Join(dir, "events")
  	if err := os.MkdirAll(eventsDir, 0o755); err != nil {
  		t.Fatal(err)
  	}
  	good := `{"v":1,"ts":"2026-07-17T12:00:00Z","harness":"claude-code","session_id":"s1","kind":"turn_ended"}`
  	lines := good + "\n" + "{ broken not json\n"
  	if err := os.WriteFile(filepath.Join(eventsDir, "2026-07-17.jsonl"), []byte(lines), 0o644); err != nil {
  		t.Fatal(err)
  	}

  	ln, err := net.Listen("tcp", "127.0.0.1:0")
  	if err != nil {
  		t.Fatal(err)
  	}
  	defer ln.Close()
  	port := ln.Addr().(*net.TCPAddr).Port
  	serveFile := filepath.Join(dir, "serve.json")
  	serveJSON := fmt.Sprintf(`{"port":%d,"pid":%d}`, port, os.Getpid())
  	if err := os.WriteFile(serveFile, []byte(serveJSON), 0o644); err != nil {
  		t.Fatal(err)
  	}

  	checks := claudecode.Doctor(claudecode.DoctorInput{
  		BinPath:      binPath,
  		SettingsPath: settingsPath,
  		ClaudeDir:    claudeDir,
  		EventsDir:    eventsDir,
  		ServeFile:    serveFile,
  	})

  	byName := map[string]claudecode.Check{}
  	for _, c := range checks {
  		byName[c.Name] = c
  	}
  	for _, name := range []string{"binary", "hooks installed", "spool writable", "claude directory", "serve running", "spool integrity"} {
  		c, ok := byName[name]
  		if !ok {
  			t.Fatalf("missing check %q", name)
  		}
  		if !c.OK {
  			t.Fatalf("check %q expected OK, got failure: %s", name, c.Detail)
  		}
  	}
  	if got := byName["spool integrity"].Detail; !strings.Contains(got, "1") {
  		t.Fatalf("spool integrity should report 1 corrupt line, got %q", got)
  	}
  }

  func TestDoctorAllRed(t *testing.T) {
  	dir := t.TempDir()

  	// A regular file *at* the events dir path: MkdirAll (spool writable) fails
  	// because a non-directory already exists there, and ReadDir (spool
  	// integrity) fails with a non-IsNotExist error, so both spool checks go red.
  	blocker := filepath.Join(dir, "blocker")
  	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
  		t.Fatal(err)
  	}

  	checks := claudecode.Doctor(claudecode.DoctorInput{
  		BinPath:      filepath.Join(dir, "missing.exe"),
  		SettingsPath: filepath.Join(dir, "settings.json"), // does not exist
  		ClaudeDir:    filepath.Join(dir, "nope"),          // does not exist
  		EventsDir:    blocker,                             // a file, not a dir
  		ServeFile:    filepath.Join(dir, "serve.json"),    // does not exist
  	})

  	byName := map[string]claudecode.Check{}
  	for _, c := range checks {
  		byName[c.Name] = c
  	}
  	for _, name := range []string{"binary", "hooks installed", "spool writable", "claude directory", "serve running", "spool integrity"} {
  		c, ok := byName[name]
  		if !ok {
  			t.Fatalf("missing check %q", name)
  		}
  		if c.OK {
  			t.Fatalf("check %q expected failure, got OK", name)
  		}
  	}
  }
  ```

- [ ] **4.2 — Testi çalıştır, RED gör.**

  ```powershell
  go test ./internal/source/claudecode/... -run TestDoctor
  ```

  Beklenen (derleme hatası, `Doctor`/`DoctorInput`/`Check` tanımsız):

  ```text
  internal\source\claudecode\install_test.go:XX:YY: undefined: claudecode.Doctor
  internal\source\claudecode\install_test.go:XX:YY: undefined: claudecode.DoctorInput
  internal\source\claudecode\install_test.go:XX:YY: undefined: claudecode.Check
  FAIL    github.com/BahtiyarB/ccmon/internal/source/claudecode [build failed]
  ```

- [ ] **4.3 — Minimal implementasyonu yaz.** `install.go` import bloğunu genişlet (`net`, `strconv`, `time` ekle) ve dosya sonuna Doctor kodunu ekle. Store paketini de import et:

  Güncel import bloğu:

  ```go
  import (
  	"bytes"
  	"encoding/json"
  	"fmt"
  	"net"
  	"os"
  	"path/filepath"
  	"strconv"
  	"time"

  	"github.com/BahtiyarB/ccmon/internal/store"
  )
  ```

  Doctor kodu:

  ```go
  // Check is a single doctor health check result.
  type Check struct {
  	Name   string
  	OK     bool
  	Detail string
  }

  // DoctorInput carries every path Doctor needs; all are injected so Doctor is
  // testable without touching the real home directory or the network stack
  // beyond a localhost dial.
  type DoctorInput struct {
  	BinPath      string // path to the ccmon binary to verify
  	SettingsPath string // ~/.claude/settings.json
  	ClaudeDir    string // ~/.claude
  	EventsDir    string // spool events directory
  	ServeFile    string // serve.json path
  }

  // Doctor runs every install health check and returns them in Issue 005 Kapsam
  // report order: binary, hooks installed, spool writable, claude directory,
  // serve running, spool integrity. spoolWritableCheck runs before
  // spoolIntegrityCheck so the events dir exists when integrity reads it.
  func Doctor(in DoctorInput) []Check {
  	return []Check{
  		binaryCheck(in.BinPath),
  		hooksCheck(in.SettingsPath, in.BinPath),
  		spoolWritableCheck(in.EventsDir),
  		claudeDirCheck(in.ClaudeDir),
  		serveCheck(in.ServeFile),
  		spoolIntegrityCheck(in.EventsDir),
  	}
  }

  func claudeDirCheck(dir string) Check {
  	info, err := os.Stat(dir)
  	if err != nil || !info.IsDir() {
  		return Check{Name: "claude directory", OK: false, Detail: dir + " not found"}
  	}
  	return Check{Name: "claude directory", OK: true, Detail: dir}
  }

  func binaryCheck(binPath string) Check {
  	info, err := os.Stat(binPath)
  	if err != nil {
  		return Check{Name: "binary", OK: false, Detail: fmt.Sprintf("%s: %v", binPath, err)}
  	}
  	if info.IsDir() {
  		return Check{Name: "binary", OK: false, Detail: binPath + " is a directory"}
  	}
  	return Check{Name: "binary", OK: true, Detail: binPath}
  }

  func hooksCheck(settingsPath, binPath string) Check {
  	ok, err := HooksUpToDate(settingsPath, binPath)
  	if err != nil {
  		return Check{Name: "hooks installed", OK: false, Detail: err.Error()}
  	}
  	if !ok {
  		return Check{Name: "hooks installed", OK: false, Detail: "run: ccmon install"}
  	}
  	return Check{Name: "hooks installed", OK: true, Detail: settingsPath}
  }

  func spoolWritableCheck(eventsDir string) Check {
  	if err := os.MkdirAll(eventsDir, 0o755); err != nil {
  		return Check{Name: "spool writable", OK: false, Detail: err.Error()}
  	}
  	probe := filepath.Join(eventsDir, ".ccmon-doctor-probe")
  	if err := os.WriteFile(probe, []byte("x"), 0o644); err != nil {
  		return Check{Name: "spool writable", OK: false, Detail: err.Error()}
  	}
  	_ = os.Remove(probe)
  	return Check{Name: "spool writable", OK: true, Detail: eventsDir}
  }

  func spoolIntegrityCheck(eventsDir string) Check {
  	_, skipped, err := store.New(eventsDir).ReadAll()
  	if err != nil {
  		return Check{Name: "spool integrity", OK: false, Detail: err.Error()}
  	}
  	return Check{Name: "spool integrity", OK: true, Detail: fmt.Sprintf("%d corrupt line(s) skipped", skipped)}
  }

  func serveCheck(serveFile string) Check {
  	data, err := os.ReadFile(serveFile)
  	if err != nil {
  		return Check{Name: "serve running", OK: false, Detail: "no serve.json (serve not running)"}
  	}
  	var info struct {
  		Port int `json:"port"`
  		PID  int `json:"pid"`
  	}
  	if err := json.Unmarshal(data, &info); err != nil || info.Port <= 0 {
  		return Check{Name: "serve running", OK: false, Detail: "invalid serve.json"}
  	}
  	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(info.Port))
  	conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
  	if err != nil {
  		return Check{Name: "serve running", OK: false, Detail: fmt.Sprintf("serve.json present but port %d not reachable", info.Port)}
  	}
  	_ = conn.Close()
  	return Check{Name: "serve running", OK: true, Detail: fmt.Sprintf("listening on 127.0.0.1:%d", info.Port)}
  }
  ```

- [ ] **4.4 — Testleri çalıştır, GREEN gör.**

  ```powershell
  go test ./internal/source/claudecode/...
  ```

  Beklenen:

  ```text
  ok      github.com/BahtiyarB/ccmon/internal/source/claudecode
  ```

- [ ] **4.5 — Commit.**

  ```text
  feat(claudecode): add doctor health checks

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>
  ```

---

### Task 5: CLI kablolama — install / uninstall / doctor alt komutları

**Files:**
- Modify: `cmd/ccmon/main.go`

Bu görev yalnız kablolamadır; iş mantığı Task 1-4'te test edilmiştir ve S1-S7 seam'lerinde CLI dağıtımı yoktur, bu yüzden yeni seam testi yazılmaz. Doğrulama derleme + `go vet` + tüm mevcut testlerin yeşil kalmasıdır. Issue 001 iskeleti `main.go` içinde `os.Args[1]` switch'ini ve `runInstall`/`runUninstall`/`runDoctor` saplama fonksiyonlarını oluşturmuştu; bu görev saplama gövdelerini gerçek implementasyonla değiştirir ve switch'in bunları `os.Exit(runInstall(os.Args[2:]))` biçiminde çağırdığını doğrular.

Adımlar:

- [ ] **5.1 — Yardımcı ve komut fonksiyonlarını yaz.** `cmd/ccmon/main.go` içine ekle (import bloğunda `flag`, `fmt`, `os`, `path/filepath`, `github.com/BahtiyarB/ccmon/internal/paths`, `github.com/BahtiyarB/ccmon/internal/source/claudecode` bulunmalı):

  ```go
  func defaultSettingsPath() (string, error) {
  	home, err := os.UserHomeDir()
  	if err != nil {
  		return "", fmt.Errorf("resolve home directory: %w", err)
  	}
  	return filepath.Join(home, ".claude", "settings.json"), nil
  }

  func resolveSettings(flagVal string) (string, error) {
  	if flagVal != "" {
  		return flagVal, nil
  	}
  	return defaultSettingsPath()
  }

  func runInstall(args []string) int {
  	fs := flag.NewFlagSet("install", flag.ContinueOnError)
  	settings := fs.String("settings", "", "path to Claude Code settings.json (default: ~/.claude/settings.json)")
  	bin := fs.String("bin", "", "absolute path to the ccmon binary (default: this executable)")
  	if err := fs.Parse(args); err != nil {
  		return 2
  	}
  	settingsPath, err := resolveSettings(*settings)
  	if err != nil {
  		fmt.Fprintln(os.Stderr, "ccmon:", err)
  		return 1
  	}
  	binPath := *bin
  	if binPath == "" {
  		binPath, err = os.Executable()
  		if err != nil {
  			fmt.Fprintln(os.Stderr, "ccmon:", err)
  			return 1
  		}
  	}
  	res, err := claudecode.Install(settingsPath, binPath)
  	if err != nil {
  		fmt.Fprintln(os.Stderr, "ccmon: install failed:", err)
  		return 1
  	}
  	if res.Changed {
  		fmt.Printf("hooks installed in %s\n", settingsPath)
  		if res.BackupPath != "" {
  			fmt.Printf("backup written to %s\n", res.BackupPath)
  		}
  	} else {
  		fmt.Printf("hooks already up to date in %s\n", settingsPath)
  	}
  	return 0
  }

  func runUninstall(args []string) int {
  	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
  	settings := fs.String("settings", "", "path to Claude Code settings.json (default: ~/.claude/settings.json)")
  	if err := fs.Parse(args); err != nil {
  		return 2
  	}
  	settingsPath, err := resolveSettings(*settings)
  	if err != nil {
  		fmt.Fprintln(os.Stderr, "ccmon:", err)
  		return 1
  	}
  	res, err := claudecode.Uninstall(settingsPath)
  	if err != nil {
  		fmt.Fprintln(os.Stderr, "ccmon: uninstall failed:", err)
  		return 1
  	}
  	if res.Changed {
  		fmt.Printf("ccmon hooks removed from %s\n", settingsPath)
  	} else {
  		fmt.Printf("no ccmon hooks found in %s\n", settingsPath)
  	}
  	return 0
  }

  func runDoctor(args []string) int {
  	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
  	settings := fs.String("settings", "", "path to Claude Code settings.json (default: ~/.claude/settings.json)")
  	if err := fs.Parse(args); err != nil {
  		return 2
  	}
  	settingsPath, err := resolveSettings(*settings)
  	if err != nil {
  		fmt.Fprintln(os.Stderr, "ccmon:", err)
  		return 1
  	}
  	binPath, err := os.Executable()
  	if err != nil {
  		fmt.Fprintln(os.Stderr, "ccmon:", err)
  		return 1
  	}
  	eventsDir, err := paths.EventsDir()
  	if err != nil {
  		fmt.Fprintln(os.Stderr, "ccmon:", err)
  		return 1
  	}
  	serveFile, err := paths.ServeFile()
  	if err != nil {
  		fmt.Fprintln(os.Stderr, "ccmon:", err)
  		return 1
  	}
  	checks := claudecode.Doctor(claudecode.DoctorInput{
  		BinPath:      binPath,
  		SettingsPath: settingsPath,
  		ClaudeDir:    filepath.Dir(settingsPath),
  		EventsDir:    eventsDir,
  		ServeFile:    serveFile,
  	})
  	allOK := true
  	for _, c := range checks {
  		mark := "✓" // check mark
  		if !c.OK {
  			mark = "✗" // ballot X
  			allOK = false
  		}
  		fmt.Printf("%s %s - %s\n", mark, c.Name, c.Detail)
  	}
  	if !allOK {
  		return 1
  	}
  	return 0
  }
  ```

  Not: Issue 001 iskeletinde switch aşağıdaki gibi olmalıdır (yoksa ekle):

  ```go
  case "install":
  	os.Exit(runInstall(os.Args[2:]))
  case "uninstall":
  	os.Exit(runUninstall(os.Args[2:]))
  case "doctor":
  	os.Exit(runDoctor(os.Args[2:]))
  ```

- [ ] **5.2 — Derleme + vet ile doğrula.**

  ```powershell
  go build ./... ; if ($?) { go vet ./... }
  ```

  Beklenen: her iki komut da çıktı üretmeden başarı (exit 0).

- [ ] **5.3 — Tüm test paketini çalıştır, yeşil olduğunu doğrula.**

  ```powershell
  go test ./...
  ```

  Beklenen: tüm paketler `ok` (`internal/source/claudecode` dahil).

- [ ] **5.4 — Commit.**

  ```text
  feat(cmd): wire install/uninstall/doctor subcommands

  Co-Authored-By: Claude Fable 5 <noreply@anthropic.com>
  ```

---

## Kabul Kriterleri Eşlemesi

| # | Issue 005 Kabul Kriteri | Karşılayan Task |
|---|---|---|
| 1 | Temp settings.json fixture'larında dört senaryo (boş dosya / hooks alanı yok / başka hook'lar var / eski ccmon girişi) install sonrası beklenen golden JSON | Task 1 (`TestInstallGolden`, 4 fixture + golden) |
| 2 | install ikinci kez koşunca dosya değişmez; `.bak` ilk koşuda alınır | Task 1 (`TestInstallIdempotentWithBackup`) |
| 3 | uninstall sonrası ccmon dışı hook'lar birebir durur; dosyanın kalanı bayt-denk korunur | Task 2 (`TestUninstallByteEquivalentRemainder` — install→uninstall→install BAYT-kararlılığı; `TestUninstallPreservesForeignHooks` — round-trip semantic eşitlik; `TestUninstallNoOpWhenAbsent`) |
| 4 | Bozuk JSON'lu settings → install değişiklik yapmaz, açıklayıcı hata basar (exit ≠ 0) | Task 1 (`TestInstallCorruptJSONNoChange`) + Task 5 (`runInstall` hata → exit 1) |
| 5 | doctor her denetim için doğru ✓/✗ üretir (senaryolu testler): binary yolu, hook güncelliği, spool yazılabilirliği + bozuk-satır sayacı, `~/.claude`, serve durumu | Task 4 (`TestDoctorAllGreen`, `TestDoctorAllRed`; altı denetim) + Task 3 (`HooksUpToDate` — hook güncellik denetiminin çekirdeği) |
