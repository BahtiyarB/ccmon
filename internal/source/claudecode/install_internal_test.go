package claudecode

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFileAtomicReplacesAndLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("OLD-CONTENT-should-be-replaced"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := []byte(`{"hooks":{}}` + "\n")
	if err := writeFileAtomic(path, want, 0o644); err != nil {
		t.Fatalf("writeFileAtomic: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("content = %q, want %q", got, want)
	}
	// A leftover temp file would betray a non-atomic write.
	if leftovers, _ := filepath.Glob(filepath.Join(dir, ".ccmon-*.tmp")); len(leftovers) != 0 {
		t.Fatalf("temp files left behind: %v", leftovers)
	}
}

func TestWriteFileAtomicFailureLeavesNoPartialFile(t *testing.T) {
	// A destination whose parent directory does not exist makes the temp-file
	// creation fail; the target must stay absent and no stray temp is produced
	// (the simulated-failure "no partial file" guarantee).
	dir := t.TempDir()
	missing := filepath.Join(dir, "nope", "settings.json")
	if err := writeFileAtomic(missing, []byte("x"), 0o644); err == nil {
		t.Fatal("writeFileAtomic to a missing dir = nil, want error")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("target should not exist after a failed write, stat err = %v", err)
	}
	if leftovers, _ := filepath.Glob(filepath.Join(dir, ".ccmon-*.tmp")); len(leftovers) != 0 {
		t.Fatalf("temp files left behind: %v", leftovers)
	}
}
