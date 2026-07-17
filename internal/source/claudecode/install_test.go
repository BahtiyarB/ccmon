package claudecode_test

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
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
