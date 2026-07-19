package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BahtiyarB/ccmon/internal/source/claudecode"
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

// TestRunDoctorServeDownStillExitsZero verifies that a healthy install whose
// `ccmon serve` is simply not running exits 0 — the serve-running line is
// informational (printed as `i`, never `✗`) and does not gate the exit code.
func TestRunDoctorServeDownStillExitsZero(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CCMON_DIR", dir) // events dir + serve.json live here; serve.json absent

	claudeDir := filepath.Join(dir, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(claudeDir, "settings.json")
	if err := os.WriteFile(settingsPath, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	// runDoctor verifies hooks against os.Executable(); install pointing there.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := claudecode.Install(settingsPath, exe); err != nil {
		t.Fatalf("install: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := run([]string{"doctor", "--settings", settingsPath}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (serve down must not gate)\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "i serve running") {
		t.Fatalf("want an 'i serve running' info line, got:\n%s", out)
	}
	if strings.Contains(out, "✗ serve running") {
		t.Fatalf("serve running must not be marked ✗ when down:\n%s", out)
	}
}

// TestRunInstallAbsolutizesRelativeBin covers the master contract that the
// installed hook command is always the ABSOLUTE binPath: a relative --bin
// value must be resolved to an absolute path before it is written into
// settings.json.
func TestRunInstallAbsolutizesRelativeBin(t *testing.T) {
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(settingsPath, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	relBin := filepath.Join("relbin", "ccmon-test.exe")
	wantAbs, err := filepath.Abs(relBin)
	if err != nil {
		t.Fatalf("filepath.Abs: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := run([]string{"install", "--settings", settingsPath, "--bin", relBin}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%s", code, stderr.String())
	}

	data, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("read settings: %v", err)
	}
	var settings struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatalf("unmarshal settings: %v", err)
	}
	groups := settings.Hooks["SessionStart"]
	if len(groups) == 0 || len(groups[0].Hooks) == 0 {
		t.Fatalf("missing SessionStart hook in settings: %s", data)
	}
	got := groups[0].Hooks[0].Command
	if !filepath.IsAbs(got) {
		t.Fatalf("stored command %q is not absolute", got)
	}
	if got != wantAbs {
		t.Fatalf("stored command = %q, want %q", got, wantAbs)
	}
}
