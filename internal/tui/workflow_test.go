package tui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorkflowSuffix(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	// Two parseable agents (1200 + 800 tokens), one corrupt agent (skipped),
	// and non-agent siblings that must be ignored.
	write("agent-a.jsonl", `{"message":{"usage":{"output_tokens":1200}}}`+"\n")
	write("agent-b.jsonl", `{"message":{"usage":{"output_tokens":800}}}`+"\n")
	write("agent-bad.jsonl", "not json\n")
	write("agent-a.meta.json", `{"agentType":"x"}`+"\n")
	write("journal.jsonl", `{"x":1}`+"\n")

	got := workflowSuffix(dir)
	want := "2 agents · 2k tokens"
	if got != want {
		t.Fatalf("workflowSuffix = %q, want %q", got, want)
	}

	// A missing/empty ref yields no suffix (not a directory).
	if s := workflowSuffix(""); s != "" {
		t.Fatalf("empty ref suffix = %q, want empty", s)
	}
}
