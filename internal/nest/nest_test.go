package nest

import (
	"path/filepath"
	"testing"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
)

// wfDir is a workflow run directory under base ("<base>/wf_<id>").
func wfDir(base, id string) string { return filepath.Join(base, "wf_"+id) }

// agentFile is a workflow-subagent transcript path inside a wf_<id> directory.
func agentFile(base, id, agent string) string {
	return filepath.Join(wfDir(base, id), "agent-"+agent+".jsonl")
}

func ids(tasks []engine.Task) []string {
	out := make([]string, len(tasks))
	for i, t := range tasks {
		out[i] = t.ID
	}
	return out
}

func TestSessionDirectMatchNestsChildren(t *testing.T) {
	base := t.TempDir()
	tasks := []engine.Task{
		{ID: "wf-1", Type: event.TaskWorkflow, Status: engine.TaskCompleted, OutputRef: wfDir(base, "abc")},
		{ID: "a1", Type: event.TaskSubagent, Status: engine.TaskCompleted, OutputRef: agentFile(base, "abc", "a1")},
		{ID: "a2", Type: event.TaskSubagent, Status: engine.TaskCompleted, OutputRef: agentFile(base, "abc", "a2")},
	}
	b := Session(tasks)

	if got := ids(b.TopLevel); len(got) != 1 || got[0] != "wf-1" {
		t.Fatalf("TopLevel = %v, want [wf-1]", got)
	}
	if got := ids(b.Children["wf-1"]); len(got) != 2 || got[0] != "a1" || got[1] != "a2" {
		t.Fatalf("Children[wf-1] = %v, want [a1 a2]", got)
	}
	if ref := b.EffectiveRef["wf-1"]; ref != wfDir(base, "abc") {
		t.Fatalf("EffectiveRef[wf-1] = %q, want %q", ref, wfDir(base, "abc"))
	}
	if !b.ChildrenDone["wf-1"] {
		t.Fatalf("ChildrenDone[wf-1] = false, want true (all children completed)")
	}
}

func TestSessionCaseInsensitiveMatchOnWindows(t *testing.T) {
	// Real transcript paths are Windows-style; a workflow output_ref and its
	// child's parent dir can differ only in case and must still bind.
	base := t.TempDir()
	child := agentFile(base, "abc", "a1")
	tasks := []engine.Task{
		{ID: "wf-1", Type: event.TaskWorkflow, Status: engine.TaskRunning, OutputRef: filepath.Dir(filepath.Dir(child)) + string(filepath.Separator) + "WF_abc"},
		{ID: "a1", Type: event.TaskSubagent, Status: engine.TaskRunning, OutputRef: child},
	}
	b := Session(tasks)
	if len(b.Children["wf-1"]) != 1 {
		if filepath.Separator == '\\' { // Windows: case-insensitive bind expected
			t.Fatalf("Children[wf-1] = %v, want [a1] (case-insensitive dir match)", ids(b.Children["wf-1"]))
		}
	}
}

func TestSessionInheritsDirForEmptyOutputRef(t *testing.T) {
	// Early-ended workflow: no output_ref, engine status stopped. Its wf_* child
	// donates the directory (dir inheritance) and, being the only workflow, binds
	// via the wf_* pattern fallback.
	base := t.TempDir()
	tasks := []engine.Task{
		{ID: "wf-1", Type: event.TaskWorkflow, Status: engine.TaskStopped},
		{ID: "a1", Type: event.TaskSubagent, Status: engine.TaskCompleted, OutputRef: agentFile(base, "xyz", "a1")},
	}
	b := Session(tasks)
	if got := ids(b.TopLevel); len(got) != 1 || got[0] != "wf-1" {
		t.Fatalf("TopLevel = %v, want [wf-1]", got)
	}
	if len(b.Children["wf-1"]) != 1 {
		t.Fatalf("Children[wf-1] = %v, want [a1] via wf_* fallback", ids(b.Children["wf-1"]))
	}
	if ref := b.EffectiveRef["wf-1"]; ref != wfDir(base, "xyz") {
		t.Fatalf("EffectiveRef[wf-1] = %q, want inherited %q", ref, wfDir(base, "xyz"))
	}
	if !b.ChildrenDone["wf-1"] {
		t.Fatalf("ChildrenDone[wf-1] = false, want true")
	}
}

func TestSessionUnboundSubagentStaysTopLevel(t *testing.T) {
	base := t.TempDir()
	// A plain subagent whose transcript is not in a wf_* dir.
	loose := filepath.Join(base, "subagents", "agent-loose.jsonl")
	tasks := []engine.Task{
		{ID: "wf-1", Type: event.TaskWorkflow, Status: engine.TaskCompleted, OutputRef: wfDir(base, "abc")},
		{ID: "a1", Type: event.TaskSubagent, Status: engine.TaskCompleted, OutputRef: agentFile(base, "abc", "a1")},
		{ID: "loose", Type: event.TaskSubagent, Status: engine.TaskCompleted, OutputRef: loose},
	}
	b := Session(tasks)
	got := ids(b.TopLevel)
	if len(got) != 2 || got[0] != "wf-1" || got[1] != "loose" {
		t.Fatalf("TopLevel = %v, want [wf-1 loose]", got)
	}
	if len(b.Children["wf-1"]) != 1 {
		t.Fatalf("Children[wf-1] = %v, want [a1]", ids(b.Children["wf-1"]))
	}
}

func TestSessionWFFallbackNeedsSingleWorkflow(t *testing.T) {
	// Two output_ref-less workflows: a wf_* child cannot be disambiguated, so it
	// stays top-level (known limitation).
	base := t.TempDir()
	tasks := []engine.Task{
		{ID: "wf-1", Type: event.TaskWorkflow, Status: engine.TaskStopped},
		{ID: "wf-2", Type: event.TaskWorkflow, Status: engine.TaskStopped},
		{ID: "a1", Type: event.TaskSubagent, Status: engine.TaskCompleted, OutputRef: agentFile(base, "xyz", "a1")},
	}
	b := Session(tasks)
	got := ids(b.TopLevel)
	if len(got) != 3 {
		t.Fatalf("TopLevel = %v, want all 3 (ambiguous child stays top-level)", got)
	}
	if len(b.Children["wf-1"]) != 0 || len(b.Children["wf-2"]) != 0 {
		t.Fatalf("Children = %v/%v, want none bound", ids(b.Children["wf-1"]), ids(b.Children["wf-2"]))
	}
}

func TestSessionChildrenDoneFalseWhileRunning(t *testing.T) {
	base := t.TempDir()
	tasks := []engine.Task{
		{ID: "wf-1", Type: event.TaskWorkflow, Status: engine.TaskRunning, OutputRef: wfDir(base, "abc")},
		{ID: "a1", Type: event.TaskSubagent, Status: engine.TaskCompleted, OutputRef: agentFile(base, "abc", "a1")},
		{ID: "a2", Type: event.TaskSubagent, Status: engine.TaskRunning, OutputRef: agentFile(base, "abc", "a2")},
	}
	b := Session(tasks)
	if b.ChildrenDone["wf-1"] {
		t.Fatalf("ChildrenDone[wf-1] = true, want false (one child still running)")
	}
}
