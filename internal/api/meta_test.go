package api

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
)

// subagentTranscriptFixture is a minimal-but-realistic subagent transcript:
// two assistant turns, the first with one tool_use block, both carrying a
// usage.output_tokens field.
const subagentTranscriptFixture = `{"type":"user","sessionId":"sess-1","message":{"role":"user","content":"go"}}
{"type":"assistant","sessionId":"sess-1","message":{"role":"assistant","content":[{"type":"text","text":"On it"},{"type":"tool_use","id":"tu1","name":"Read","input":{}}],"usage":{"input_tokens":10,"output_tokens":100}}}
{"type":"assistant","sessionId":"sess-1","message":{"role":"assistant","content":[{"type":"text","text":"Done"}],"usage":{"input_tokens":5,"output_tokens":200}}}
`

// newMetaTestServer wires a Server with one subagent task whose OutputRef
// points at outputPath (may or may not exist yet).
func newMetaTestServer(t *testing.T, outputPath string) *Server {
	t.Helper()
	base := testNow.Add(-time.Minute)
	s := newTestServer(t,
		event.Event{V: 1, TS: base, Harness: "claude-code", SessionID: "sess-1", Kind: event.KindSessionStarted},
		event.Event{V: 1, TS: base.Add(time.Second), Harness: "claude-code", SessionID: "sess-1",
			Kind: event.KindTaskStarted,
			Task: &event.TaskRef{ID: "agent-1", Type: event.TaskSubagent, Title: "researcher", OutputRef: outputPath}},
	)
	s.now = func() time.Time { return testNow }
	return s
}

func getMeta(t *testing.T, ts *httptest.Server, id string) (taskMeta, int) {
	t.Helper()
	body, code := getBody(t, ts.URL+"/api/tasks/"+id+"/meta")
	var m taskMeta
	if body != "" {
		if err := json.Unmarshal([]byte(body), &m); err != nil {
			t.Fatalf("decode meta body %q: %v", body, err)
		}
	}
	return m, code
}

func TestTaskMetaEndpointCountsUsageAndToolUses(t *testing.T) {
	outFile := filepath.Join(t.TempDir(), "agent-1.jsonl")
	if err := os.WriteFile(outFile, []byte(subagentTranscriptFixture), 0o644); err != nil {
		t.Fatalf("write transcript: %v", err)
	}
	s := newMetaTestServer(t, outFile)
	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	meta, code := getMeta(t, ts, "agent-1")
	if code != 200 {
		t.Fatalf("status = %d, want 200", code)
	}
	if meta.Tokens == nil || *meta.Tokens != 300 {
		t.Errorf("tokens = %v, want 300", meta.Tokens)
	}
	if meta.ToolUses == nil || *meta.ToolUses != 1 {
		t.Errorf("tool_uses = %v, want 1", meta.ToolUses)
	}
	// Subagent regression: a single-file transcript never carries the
	// directory-only agents/agent_rows fields.
	if meta.Agents != nil || meta.AgentRows != nil {
		t.Errorf("subagent meta = %+v, want no agents/agent_rows", meta)
	}
}

func TestTaskMetaEndpointFileNameAndLastActivity(t *testing.T) {
	// A subagent transcript with a first user prompt (→ name) and timestamped
	// lines (→ last_activity_unix, the max timestamp).
	content := `{"type":"user","timestamp":"2026-07-17T12:00:00Z","message":{"role":"user","content":"Research the topic thoroughly"}}
{"type":"assistant","timestamp":"2026-07-17T12:00:30Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"t","name":"Read","input":{}}],"usage":{"output_tokens":50}}}
{"type":"assistant","timestamp":"2026-07-17T12:01:10Z","message":{"role":"assistant","content":[{"type":"text","text":"done"}],"usage":{"output_tokens":70}}}
`
	outFile := filepath.Join(t.TempDir(), "agent-1.jsonl")
	if err := os.WriteFile(outFile, []byte(content), 0o644); err != nil {
		t.Fatalf("write transcript: %v", err)
	}
	s := newMetaTestServer(t, outFile)
	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	meta, code := getMeta(t, ts, "agent-1")
	if code != 200 {
		t.Fatalf("status = %d, want 200", code)
	}
	if meta.Name == nil || *meta.Name != "Research the topic thoroughly" {
		t.Errorf("name = %v, want %q (first user prompt)", meta.Name, "Research the topic thoroughly")
	}
	wantUnix := time.Date(2026, 7, 17, 12, 1, 10, 0, time.UTC).Unix()
	if meta.LastActivityUnix == nil || *meta.LastActivityUnix != wantUnix {
		t.Errorf("last_activity_unix = %v, want %d (max timestamp)", meta.LastActivityUnix, wantUnix)
	}
	if meta.Tokens == nil || *meta.Tokens != 120 {
		t.Errorf("tokens = %v, want 120", meta.Tokens)
	}
}

func TestTaskMetaEndpointFileNoUserOrTimestampYieldsNilNameActivity(t *testing.T) {
	// subagentTranscriptFixture's user line is a bare "go" (→ name "go") but it
	// carries no timestamps, so last_activity_unix stays null (null-graceful).
	outFile := filepath.Join(t.TempDir(), "agent-1.jsonl")
	if err := os.WriteFile(outFile, []byte(subagentTranscriptFixture), 0o644); err != nil {
		t.Fatalf("write transcript: %v", err)
	}
	s := newMetaTestServer(t, outFile)
	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	meta, code := getMeta(t, ts, "agent-1")
	if code != 200 {
		t.Fatalf("status = %d, want 200", code)
	}
	if meta.Name == nil || *meta.Name != "go" {
		t.Errorf("name = %v, want %q", meta.Name, "go")
	}
	if meta.LastActivityUnix != nil {
		t.Errorf("last_activity_unix = %v, want nil (no timestamps)", *meta.LastActivityUnix)
	}
}

func TestTaskMetaEndpointCorruptFileYieldsNulls(t *testing.T) {
	outFile := filepath.Join(t.TempDir(), "agent-1.jsonl")
	if err := os.WriteFile(outFile, []byte("this is not json\nneither is this\n"), 0o644); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}
	s := newMetaTestServer(t, outFile)
	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	meta, code := getMeta(t, ts, "agent-1")
	if code != 200 {
		t.Fatalf("status = %d, want 200", code)
	}
	if meta.Tokens != nil {
		t.Errorf("tokens = %v, want nil", *meta.Tokens)
	}
	if meta.ToolUses != nil {
		t.Errorf("tool_uses = %v, want nil", *meta.ToolUses)
	}
}

func TestTaskMetaEndpointMissingOutputFileYieldsNulls(t *testing.T) {
	// OutputRef points at a file that was never written.
	s := newMetaTestServer(t, filepath.Join(t.TempDir(), "does-not-exist.jsonl"))
	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	meta, code := getMeta(t, ts, "agent-1")
	if code != 200 {
		t.Fatalf("status = %d, want 200", code)
	}
	if meta.Tokens != nil || meta.ToolUses != nil {
		t.Errorf("meta = %+v, want both nil", meta)
	}
}

func TestTaskMetaEndpointNonJSONLOutputRefYieldsNulls(t *testing.T) {
	// A shell task's plain-text output_ref (not .jsonl) is never attempted.
	outFile := filepath.Join(t.TempDir(), "t1.output")
	if err := os.WriteFile(outFile, []byte("plain text output\n"), 0o644); err != nil {
		t.Fatalf("write output: %v", err)
	}
	base := testNow.Add(-time.Minute)
	s := newTestServer(t,
		event.Event{V: 1, TS: base, Harness: "claude-code", SessionID: "sess-1", Kind: event.KindSessionStarted},
		event.Event{V: 1, TS: base.Add(time.Second), Harness: "claude-code", SessionID: "sess-1",
			Kind: event.KindTaskStarted,
			Task: &event.TaskRef{ID: "t1", Type: event.TaskShell, Title: "echo hi", OutputRef: outFile}},
	)
	s.now = func() time.Time { return testNow }
	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	meta, code := getMeta(t, ts, "t1")
	if code != 200 {
		t.Fatalf("status = %d, want 200", code)
	}
	if meta.Tokens != nil || meta.ToolUses != nil {
		t.Errorf("meta = %+v, want both nil for non-.jsonl output_ref", meta)
	}
}

func TestTaskMetaEndpointOversizedLineYieldsPartialCounts(t *testing.T) {
	// First line carries real usage/tool_use data and parses fine. The second
	// line exceeds the scanner's 8 MB per-line buffer, so bufio.Scanner fails
	// with bufio.ErrTooLong partway through the file. computeTaskMeta must
	// return the counts accumulated before the failure, not nil.
	goodLine := `{"type":"assistant","sessionId":"sess-1","message":{"role":"assistant","content":[{"type":"tool_use","id":"tu1","name":"Read","input":{}}],"usage":{"output_tokens":100}}}`
	oversized := `{"type":"assistant","sessionId":"sess-1","message":{"role":"assistant","content":"` + strings.Repeat("x", 9*1024*1024) + `"}}`

	outFile := filepath.Join(t.TempDir(), "agent-1.jsonl")
	content := goodLine + "\n" + oversized + "\n"
	if err := os.WriteFile(outFile, []byte(content), 0o644); err != nil {
		t.Fatalf("write transcript: %v", err)
	}
	s := newMetaTestServer(t, outFile)
	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	meta, code := getMeta(t, ts, "agent-1")
	if code != 200 {
		t.Fatalf("status = %d, want 200", code)
	}
	if meta.Tokens == nil || *meta.Tokens != 100 {
		t.Errorf("tokens = %v, want 100 (partial count from the line before the oversized one)", meta.Tokens)
	}
	if meta.ToolUses == nil || *meta.ToolUses != 1 {
		t.Errorf("tool_uses = %v, want 1 (partial count from the line before the oversized one)", meta.ToolUses)
	}
}

func TestTaskMetaEndpointUnknownIDIs404(t *testing.T) {
	s := newMetaTestServer(t, "")
	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	_, code := getBody(t, ts.URL+"/api/tasks/does-not-exist/meta")
	if code != 404 {
		t.Errorf("status = %d, want 404", code)
	}
}

func TestTaskMetaEndpointCachesUntilMtimeChanges(t *testing.T) {
	outFile := filepath.Join(t.TempDir(), "agent-1.jsonl")
	firstMtime := time.Date(2026, 7, 17, 10, 0, 0, 0, time.UTC)
	if err := os.WriteFile(outFile, []byte(subagentTranscriptFixture), 0o644); err != nil {
		t.Fatalf("write transcript: %v", err)
	}
	if err := os.Chtimes(outFile, firstMtime, firstMtime); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	s := newMetaTestServer(t, outFile)
	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	meta1, _ := getMeta(t, ts, "agent-1")
	if meta1.Tokens == nil || *meta1.Tokens != 300 {
		t.Fatalf("first read tokens = %v, want 300", meta1.Tokens)
	}

	// Overwrite with different content but keep the same mtime: the cache
	// must still serve the stale (first) result.
	changed := `{"type":"assistant","sessionId":"sess-1","message":{"role":"assistant","content":[],"usage":{"output_tokens":999}}}` + "\n"
	if err := os.WriteFile(outFile, []byte(changed), 0o644); err != nil {
		t.Fatalf("rewrite transcript: %v", err)
	}
	if err := os.Chtimes(outFile, firstMtime, firstMtime); err != nil {
		t.Fatalf("chtimes (restore): %v", err)
	}
	meta2, _ := getMeta(t, ts, "agent-1")
	if meta2.Tokens == nil || *meta2.Tokens != 300 {
		t.Fatalf("cached read tokens = %v, want 300 (stale cache hit)", meta2.Tokens)
	}

	// Bump the mtime: the cache must invalidate and re-derive.
	newMtime := firstMtime.Add(time.Second)
	if err := os.Chtimes(outFile, newMtime, newMtime); err != nil {
		t.Fatalf("chtimes (bump): %v", err)
	}
	meta3, _ := getMeta(t, ts, "agent-1")
	if meta3.Tokens == nil || *meta3.Tokens != 999 {
		t.Fatalf("post-invalidation tokens = %v, want 999", meta3.Tokens)
	}
}

// newWorkflowMetaTestServer wires a Server with one workflow task whose
// output_ref is the directory dir (arrives on task_ended, the workflow bridge).
func newWorkflowMetaTestServer(t *testing.T, dir string) *Server {
	t.Helper()
	base := testNow.Add(-time.Minute)
	s := newTestServer(t,
		event.Event{V: 1, TS: base, Harness: "claude-code", SessionID: "sess-1", Kind: event.KindSessionStarted},
		event.Event{V: 1, TS: base.Add(time.Second), Harness: "claude-code", SessionID: "sess-1",
			Kind: event.KindTaskStarted,
			Task: &event.TaskRef{ID: "wf-1", Type: event.TaskWorkflow, Title: "deep-research-tiered"}},
		event.Event{V: 1, TS: base.Add(2 * time.Second), Harness: "claude-code", SessionID: "sess-1",
			Kind: event.KindTaskEnded,
			Task: &event.TaskRef{ID: "wf-1", Type: event.TaskWorkflow, Status: event.StatusCompleted, OutputRef: dir}},
	)
	s.now = func() time.Time { return testNow }
	return s
}

func TestTaskMetaEndpointWorkflowDirectory(t *testing.T) {
	dir, err := filepath.Abs(filepath.Join("testdata", "workflow"))
	if err != nil {
		t.Fatalf("abs: %v", err)
	}
	s := newWorkflowMetaTestServer(t, dir)
	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	meta, code := getMeta(t, ts, "wf-1")
	if code != 200 {
		t.Fatalf("status = %d, want 200", code)
	}
	// agents counts agent-*.jsonl files only (the .meta.json and journal.jsonl
	// are excluded; the corrupt agent file is skipped).
	if meta.Agents == nil || *meta.Agents != 3 {
		t.Fatalf("agents = %v, want 3", meta.Agents)
	}
	if meta.Tokens == nil || *meta.Tokens != 650 {
		t.Errorf("tokens = %v, want 650 (150+200+300)", meta.Tokens)
	}
	if meta.ToolUses == nil || *meta.ToolUses != 3 {
		t.Errorf("tool_uses = %v, want 3 (1+2+0)", meta.ToolUses)
	}
	if meta.Truncated {
		t.Errorf("truncated = true, want false")
	}
	want := []agentRow{
		{Name: "Research the topic thoroughly", Tokens: 150, ToolUses: 1, Seconds: 30},
		{Name: "Summarize findings", Tokens: 200, ToolUses: 2, Seconds: 20},
		{Name: "Write the report", Tokens: 300, ToolUses: 0, Seconds: 5},
	}
	if len(meta.AgentRows) != len(want) {
		t.Fatalf("agent_rows = %d, want %d", len(meta.AgentRows), len(want))
	}
	for i, w := range want {
		if meta.AgentRows[i] != w {
			t.Errorf("agent_rows[%d] = %+v, want %+v", i, meta.AgentRows[i], w)
		}
	}
}

func TestTaskMetaEndpointWorkflowTruncatesAgentRows(t *testing.T) {
	dir := t.TempDir()
	total := maxAgentRows + 5
	for i := 0; i < total; i++ {
		line := `{"type":"assistant","timestamp":"2026-07-17T12:00:00Z","message":{"role":"assistant","content":[],"usage":{"output_tokens":1}}}` + "\n"
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("agent-%03d.jsonl", i)), []byte(line), 0o644); err != nil {
			t.Fatalf("write agent %d: %v", i, err)
		}
	}
	s := newWorkflowMetaTestServer(t, dir)
	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	meta, code := getMeta(t, ts, "wf-1")
	if code != 200 {
		t.Fatalf("status = %d, want 200", code)
	}
	if meta.Agents == nil || *meta.Agents != total {
		t.Fatalf("agents = %v, want %d (all counted)", meta.Agents, total)
	}
	if len(meta.AgentRows) != maxAgentRows {
		t.Errorf("agent_rows = %d, want %d (capped)", len(meta.AgentRows), maxAgentRows)
	}
	if !meta.Truncated {
		t.Errorf("truncated = false, want true")
	}
	if meta.Tokens == nil || *meta.Tokens != total {
		t.Errorf("tokens = %v, want %d (totals span all agents, not just rows)", meta.Tokens, total)
	}
}

func TestTaskMetaEndpointWorkflowDirNoAgentsYieldsNulls(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "journal.jsonl"), []byte(`{"x":1}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agent-1.meta.json"), []byte(`{"agentType":"x"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newWorkflowMetaTestServer(t, dir)
	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	meta, code := getMeta(t, ts, "wf-1")
	if code != 200 {
		t.Fatalf("status = %d, want 200", code)
	}
	if meta.Agents != nil || meta.Tokens != nil || meta.ToolUses != nil {
		t.Errorf("meta = %+v, want all nil for a dir with no agent files", meta)
	}
}
