package tui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
)

// nestWFState builds a single session holding one workflow with two bound
// subagent children (a1, a2) plus one unbound subagent (loose). A stopped
// workflow carries no output_ref (the early-ended case) so the directory must
// be inherited from its children.
func nestWFState(t *testing.T, wfStatus, childStatus engine.TaskState) engine.State {
	t.Helper()
	base := t.TempDir()
	wfDir := filepath.Join(base, "workflows", "wf_abc")
	agent := func(a string) string { return filepath.Join(wfDir, "agent-"+a+".jsonl") }
	loose := filepath.Join(base, "loose", "agent-x.jsonl")
	start := time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)
	end := start.Add(time.Minute)
	endedAt := func(s engine.TaskState) time.Time {
		if s == engine.TaskRunning {
			return time.Time{}
		}
		return end
	}
	wfRef := wfDir
	if wfStatus == engine.TaskStopped {
		wfRef = ""
	}
	tasks := []engine.Task{
		{ID: "wf-1", Type: event.TaskWorkflow, Title: "kart-testi-fresh", Status: wfStatus, StartedAt: start, EndedAt: endedAt(wfStatus), OutputRef: wfRef},
		{ID: "a1", Type: event.TaskSubagent, Title: "researcher", Status: childStatus, StartedAt: start, EndedAt: endedAt(childStatus), OutputRef: agent("a1")},
		{ID: "a2", Type: event.TaskSubagent, Title: "writer", Status: childStatus, StartedAt: start, EndedAt: endedAt(childStatus), OutputRef: agent("a2")},
		{ID: "loose", Type: event.TaskSubagent, Title: "loose one", Status: childStatus, StartedAt: start, EndedAt: endedAt(childStatus), OutputRef: loose},
	}
	return engine.State{Sessions: []engine.Session{{ID: "s0", Title: "sess", Tasks: tasks}}}
}

func entryByID(entries []taskEntry, id string) (taskEntry, bool) {
	for _, e := range entries {
		if e.task.ID == id {
			return e, true
		}
	}
	return taskEntry{}, false
}

func TestRunningEntriesExcludeBoundChildren(t *testing.T) {
	entries := runningEntries(nestWFState(t, engine.TaskRunning, engine.TaskRunning))
	if len(entries) != 2 {
		var ids []string
		for _, e := range entries {
			ids = append(ids, e.task.ID)
		}
		t.Fatalf("runningEntries = %v, want [wf-1 loose] (children folded)", ids)
	}
	wf, ok := entryByID(entries, "wf-1")
	if !ok {
		t.Fatal("wf-1 missing from top-level")
	}
	if len(wf.children) != 2 || wf.children[0].ID != "a1" || wf.children[1].ID != "a2" {
		t.Fatalf("wf children = %+v, want [a1 a2]", wf.children)
	}
	if wf.effectiveRef == "" {
		t.Fatal("effectiveRef empty, want the workflow directory")
	}
	if _, ok := entryByID(entries, "loose"); !ok {
		t.Error("unbound subagent 'loose' should stay top-level")
	}
}

func TestFinishedWorkflowInheritsDirAndChildrenDone(t *testing.T) {
	entries := finishedEntries(nestWFState(t, engine.TaskStopped, engine.TaskCompleted))
	wf, ok := entryByID(entries, "wf-1")
	if !ok {
		t.Fatal("wf-1 missing from finished top-level")
	}
	if wf.effectiveRef == "" {
		t.Fatal("effectiveRef empty, want inherited wf_<id> directory")
	}
	if !wf.childrenDone {
		t.Fatal("childrenDone = false, want true (both children completed)")
	}
	if wf.task.Status != engine.TaskStopped {
		t.Fatalf("wf status = %q, want stopped (engine status preserved)", wf.task.Status)
	}
	if line := taskEntryLine(wf); !strings.Contains(line, "(çocuklar tamam)") {
		t.Errorf("entry line = %q, want a (çocuklar tamam) suffix", line)
	}
}

// TestRunningWorkflowElapsedFreezesWhenChildrenDone: a workflow card that the
// engine still reports as running (the async Workflow tool call has no
// further completion signal) but whose bound children have all finished must
// display a frozen elapsed (last child EndedAt - card StartedAt) rather than
// a live-ticking one, since the workflow itself is not actually progressing.
func TestRunningWorkflowElapsedFreezesWhenChildrenDone(t *testing.T) {
	base := t.TempDir()
	wfDir := filepath.Join(base, "workflows", "wf_abc")
	agent := func(a string) string { return filepath.Join(wfDir, "agent-"+a+".jsonl") }
	start := time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)
	a1End := start.Add(30 * time.Second)
	a2End := start.Add(2 * time.Minute) // the later of the two children

	tasks := []engine.Task{
		{ID: "wf-1", Type: event.TaskWorkflow, Title: "kart-testi-fresh", Status: engine.TaskRunning, StartedAt: start, OutputRef: wfDir},
		{ID: "a1", Type: event.TaskSubagent, Title: "researcher", Status: engine.TaskCompleted, StartedAt: start, EndedAt: a1End, OutputRef: agent("a1")},
		{ID: "a2", Type: event.TaskSubagent, Title: "writer", Status: engine.TaskCompleted, StartedAt: start, EndedAt: a2End, OutputRef: agent("a2")},
	}
	state := engine.State{Sessions: []engine.Session{{ID: "s0", Title: "sess", Tasks: tasks}}}

	entries := runningEntries(state)
	wf, ok := entryByID(entries, "wf-1")
	if !ok {
		t.Fatal("wf-1 missing from running top-level")
	}
	if !wf.childrenDone {
		t.Fatal("childrenDone = false, want true (both children completed)")
	}
	if wf.task.Status != engine.TaskRunning {
		t.Fatalf("wf status = %q, want running (engine status untouched)", wf.task.Status)
	}

	got := taskEntryElapsed(wf)
	want := fmtElapsed(a2End.Sub(start), true) // frozen at the LATER child's EndedAt
	if got != want {
		t.Errorf("taskEntryElapsed = %q, want %q (frozen at last child EndedAt, not live)", got, want)
	}
}

// TestRunningWorkflowLineNotesChildrenDone: a workflow the engine still reports
// running but whose bound children have all finished gets the "(çocuklar tamam)"
// note on its entry line, while one with a still-running child does not.
func TestRunningWorkflowLineNotesChildrenDone(t *testing.T) {
	done := runningEntries(nestWFState(t, engine.TaskRunning, engine.TaskCompleted))
	wf, ok := entryByID(done, "wf-1")
	if !ok {
		t.Fatal("wf-1 missing from running top-level")
	}
	if !wf.childrenDone {
		t.Fatal("childrenDone = false, want true (children completed)")
	}
	if line := taskEntryLine(wf); !strings.Contains(line, "(çocuklar tamam)") {
		t.Errorf("entry line = %q, want a (çocuklar tamam) note", line)
	}

	live := runningEntries(nestWFState(t, engine.TaskRunning, engine.TaskRunning))
	wfLive, ok := entryByID(live, "wf-1")
	if !ok {
		t.Fatal("wf-1 missing from running top-level")
	}
	if wfLive.childrenDone {
		t.Fatal("childrenDone = true, want false (a child still running)")
	}
	if line := taskEntryLine(wfLive); strings.Contains(line, "(çocuklar tamam)") {
		t.Errorf("entry line = %q, want NO (çocuklar tamam) note while a child runs", line)
	}
}

func TestEnterTogglesWorkflowExpansion(t *testing.T) {
	m := modelWithState(nestWFState(t, engine.TaskRunning, engine.TaskRunning))
	task, ok := m.currentTask()
	if !ok || task.ID != "wf-1" {
		t.Fatalf("current task = %q (ok=%v), want wf-1", task.ID, ok)
	}
	m, cmd := press(t, m, "enter")
	if cmd != nil {
		t.Fatalf("enter cmd = %v, want nil", cmd)
	}
	if !m.expanded["wf-1"] {
		t.Fatal("enter did not expand wf-1")
	}
	m, _ = press(t, m, "enter")
	if m.expanded["wf-1"] {
		t.Fatal("second enter did not collapse wf-1")
	}
}

func TestEnterOnNonWorkflowLeavesExpansionUntouched(t *testing.T) {
	m := modelWithState(nestWFState(t, engine.TaskRunning, engine.TaskRunning))
	m, _ = press(t, m, "down") // cursor -> loose (unbound subagent)
	task, _ := m.currentTask()
	if task.ID != "loose" {
		t.Fatalf("cursor task = %q, want loose", task.ID)
	}
	m, _ = press(t, m, "enter")
	if len(m.expanded) != 0 {
		t.Fatalf("expanded = %v, want empty (enter on a non-workflow is inert)", m.expanded)
	}
}
