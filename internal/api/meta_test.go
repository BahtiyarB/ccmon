package api

import (
	"encoding/json"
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
