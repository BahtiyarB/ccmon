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
