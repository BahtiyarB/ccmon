package api

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
)

// getNestedState fetches and decodes /api/state as the nested (workflow-folded)
// shape the web panel consumes.
func getNestedState(t *testing.T, ts *httptest.Server) nestedState {
	t.Helper()
	body, code := getBody(t, ts.URL+"/api/state")
	if code != 200 {
		t.Fatalf("state status = %d, want 200", code)
	}
	var st nestedState
	if err := json.Unmarshal([]byte(body), &st); err != nil {
		t.Fatalf("decode state %q: %v", body, err)
	}
	return st
}

func findNestedTask(sess nestedSession, id string) (nestedTask, bool) {
	for _, tk := range sess.Tasks {
		if tk.ID == id {
			return tk, true
		}
	}
	return nestedTask{}, false
}

// TestStateEndpointNestsWorkflowChildren: one workflow with two bound subagents
// plus one unbound subagent collapses to two top-level cards (workflow +
// unbound), the workflow carrying its two children.
func TestStateEndpointNestsWorkflowChildren(t *testing.T) {
	base := t.TempDir()
	wfDir := filepath.Join(base, "wf_abc")
	agent := func(a string) string { return filepath.Join(wfDir, "agent-"+a+".jsonl") }
	loose := filepath.Join(base, "loose", "agent-x.jsonl")

	b := testNow.Add(-time.Minute)
	started := func(id string, typ event.TaskType, ref string) event.Event {
		return event.Event{V: 1, TS: b, Harness: "claude-code", SessionID: "sess-1",
			Kind: event.KindTaskStarted, Task: &event.TaskRef{ID: id, Type: typ, OutputRef: ref}}
	}
	ended := func(id string, typ event.TaskType, ref string) event.Event {
		return event.Event{V: 1, TS: b.Add(time.Second), Harness: "claude-code", SessionID: "sess-1",
			Kind: event.KindTaskEnded, Task: &event.TaskRef{ID: id, Type: typ, Status: event.StatusCompleted, OutputRef: ref}}
	}
	s := newTestServer(t,
		event.Event{V: 1, TS: b, Harness: "claude-code", SessionID: "sess-1", Kind: event.KindSessionStarted},
		started("wf-1", event.TaskWorkflow, ""), ended("wf-1", event.TaskWorkflow, wfDir),
		started("a1", event.TaskSubagent, agent("a1")), ended("a1", event.TaskSubagent, agent("a1")),
		started("a2", event.TaskSubagent, agent("a2")), ended("a2", event.TaskSubagent, agent("a2")),
		started("loose", event.TaskSubagent, loose), ended("loose", event.TaskSubagent, loose),
	)
	s.now = func() time.Time { return testNow }
	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	st := getNestedState(t, ts)
	if len(st.Sessions) != 1 {
		t.Fatalf("sessions = %d, want 1", len(st.Sessions))
	}
	sess := st.Sessions[0]
	if len(sess.Tasks) != 2 {
		var got []string
		for _, tk := range sess.Tasks {
			got = append(got, tk.ID)
		}
		t.Fatalf("top-level tasks = %v, want 2 (wf-1 + loose)", got)
	}
	wf, ok := findNestedTask(sess, "wf-1")
	if !ok {
		t.Fatal("wf-1 not top-level")
	}
	if len(wf.Children) != 2 || wf.Children[0].ID != "a1" || wf.Children[1].ID != "a2" {
		t.Fatalf("wf-1 children = %+v, want [a1 a2]", wf.Children)
	}
	if _, ok := findNestedTask(sess, "loose"); !ok {
		t.Error("unbound subagent 'loose' should stay top-level")
	}
	if _, ok := findNestedTask(sess, "a1"); ok {
		t.Error("bound child a1 should not be top-level")
	}
}

// TestStateEndpointInheritsDirForEarlyEndedWorkflow: a workflow that never got
// its PostToolUse output_ref (session ended early → engine status stopped)
// inherits its children's wf_<id> directory, exposes children_done, and its
// meta resolves through the inherited directory.
func TestStateEndpointInheritsDirForEarlyEndedWorkflow(t *testing.T) {
	base := t.TempDir()
	wfDir := filepath.Join(base, "wf_xyz")
	if err := os.MkdirAll(wfDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	agent := func(a string, tokens int) string {
		p := filepath.Join(wfDir, "agent-"+a+".jsonl")
		line := `{"type":"assistant","timestamp":"2026-07-17T12:00:00Z","message":{"usage":{"output_tokens":` +
			strconv.Itoa(tokens) + `},"content":[]}}` + "\n"
		if err := os.WriteFile(p, []byte(line), 0o644); err != nil {
			t.Fatalf("write agent: %v", err)
		}
		return p
	}
	a1, a2 := agent("a1", 100), agent("a2", 200)

	b := testNow.Add(-2 * time.Minute)
	s := newTestServer(t,
		event.Event{V: 1, TS: b, Harness: "claude-code", SessionID: "sess-1", Kind: event.KindSessionStarted},
		event.Event{V: 1, TS: b.Add(time.Second), Harness: "claude-code", SessionID: "sess-1",
			Kind: event.KindTaskStarted, Task: &event.TaskRef{ID: "wf-1", Type: event.TaskWorkflow, Title: "kart-testi-fresh"}},
		event.Event{V: 1, TS: b.Add(2 * time.Second), Harness: "claude-code", SessionID: "sess-1",
			Kind: event.KindTaskStarted, Task: &event.TaskRef{ID: "a1", Type: event.TaskSubagent, OutputRef: a1}},
		event.Event{V: 1, TS: b.Add(3 * time.Second), Harness: "claude-code", SessionID: "sess-1",
			Kind: event.KindTaskEnded, Task: &event.TaskRef{ID: "a1", Type: event.TaskSubagent, Status: event.StatusCompleted, OutputRef: a1}},
		event.Event{V: 1, TS: b.Add(4 * time.Second), Harness: "claude-code", SessionID: "sess-1",
			Kind: event.KindTaskStarted, Task: &event.TaskRef{ID: "a2", Type: event.TaskSubagent, OutputRef: a2}},
		event.Event{V: 1, TS: b.Add(5 * time.Second), Harness: "claude-code", SessionID: "sess-1",
			Kind: event.KindTaskEnded, Task: &event.TaskRef{ID: "a2", Type: event.TaskSubagent, Status: event.StatusCompleted, OutputRef: a2}},
		// Session ends without a PostToolUse(Workflow): the running workflow is
		// force-stopped and keeps an empty output_ref.
		event.Event{V: 1, TS: b.Add(6 * time.Second), Harness: "claude-code", SessionID: "sess-1", Kind: event.KindSessionEnded},
	)
	s.now = func() time.Time { return testNow }
	ts := httptest.NewServer(s.routes())
	defer ts.Close()

	st := getNestedState(t, ts)
	sess := st.Sessions[0]
	if len(sess.Tasks) != 1 {
		t.Fatalf("top-level tasks = %d, want 1 (workflow only)", len(sess.Tasks))
	}
	wf := sess.Tasks[0]
	if wf.ID != "wf-1" {
		t.Fatalf("top-level task = %q, want wf-1", wf.ID)
	}
	if wf.Status != "stopped" {
		t.Fatalf("wf status = %q, want stopped (engine status preserved)", wf.Status)
	}
	if wf.OutputRef != wfDir {
		t.Fatalf("wf output_ref = %q, want inherited %q", wf.OutputRef, wfDir)
	}
	if !wf.ChildrenDone {
		t.Fatalf("children_done = false, want true (both children completed)")
	}
	if len(wf.Children) != 2 {
		t.Fatalf("children = %d, want 2", len(wf.Children))
	}

	// Meta resolves through the inherited directory even though the raw workflow
	// task still carries an empty output_ref.
	meta, code := getMeta(t, ts, "wf-1")
	if code != 200 {
		t.Fatalf("meta status = %d, want 200", code)
	}
	if meta.Agents == nil || *meta.Agents != 2 {
		t.Fatalf("agents = %v, want 2 (inherited dir)", meta.Agents)
	}
	if meta.Tokens == nil || *meta.Tokens != 300 {
		t.Errorf("tokens = %v, want 300 (100+200)", meta.Tokens)
	}
}
