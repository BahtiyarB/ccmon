package tui

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
)

// keyMsg builds the tea.KeyMsg a keypress produces so tests exercise the real
// message type the program feeds to Update.
func keyMsg(key string) tea.KeyMsg {
	switch key {
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	}
}

// press applies one key and returns the concrete next model plus its command.
func press(t *testing.T, m Model, key string) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(keyMsg(key))
	nm, ok := next.(Model)
	if !ok {
		t.Fatalf("Update returned %T, want tui.Model", next)
	}
	return nm, cmd
}

// toS switches m into the old (v1) session-view mode by pressing "s".
func toS(t *testing.T, m Model) Model {
	t.Helper()
	m, _ = press(t, m, "s")
	return m
}

// stateWith builds a state with n sessions, each carrying the given task
// count, every task running. Exercises the old (v1) session/task browser.
func stateWith(sessions int, tasksPer int) engine.State {
	ss := make([]engine.Session, sessions)
	for i := range ss {
		ts := make([]engine.Task, tasksPer)
		for j := range ts {
			ts[j] = engine.Task{
				ID:     fmt.Sprintf("s%d-t%d", i, j),
				Type:   event.TaskShell,
				Title:  fmt.Sprintf("task %d", j),
				Status: engine.TaskRunning,
			}
		}
		ss[i] = engine.Session{
			ID:     fmt.Sprintf("s%d", i),
			Title:  fmt.Sprintf("session %d", i),
			Status: engine.SessionWorking,
			Tasks:  ts,
		}
	}
	return engine.State{Sessions: ss}
}

// runningTasksState builds a single session with n running tasks whose
// StartedAt is ascending by index (task 0 oldest, task n-1 newest), so the
// flattened "Çalışan" list (newest-start-first) orders as n-1, ..., 0.
func runningTasksState(n int) engine.State {
	base := time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)
	ts := make([]engine.Task, n)
	for i := range ts {
		ts[i] = engine.Task{
			ID:        fmt.Sprintf("t%d", i),
			Type:      event.TaskShell,
			Title:     fmt.Sprintf("task %d", i),
			Status:    engine.TaskRunning,
			StartedAt: base.Add(time.Duration(i) * time.Minute),
		}
	}
	return engine.State{Sessions: []engine.Session{{ID: "s0", Title: "s0", Tasks: ts}}}
}

// mixedTasksState builds a single session with nRunning running tasks (ids
// r0..) and nFinished completed tasks (ids f0.., EndedAt ascending by index
// so the flattened "Biten" list orders newest-end-first as f(n-1), ..., f0).
func mixedTasksState(nRunning, nFinished int) engine.State {
	base := time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)
	var ts []engine.Task
	for i := 0; i < nRunning; i++ {
		ts = append(ts, engine.Task{
			ID: fmt.Sprintf("r%d", i), Type: event.TaskShell, Status: engine.TaskRunning,
			StartedAt: base.Add(time.Duration(i) * time.Minute),
		})
	}
	for i := 0; i < nFinished; i++ {
		ts = append(ts, engine.Task{
			ID: fmt.Sprintf("f%d", i), Type: event.TaskShell, Status: engine.TaskCompleted,
			StartedAt: base, EndedAt: base.Add(time.Duration(i) * time.Minute),
		})
	}
	return engine.State{Sessions: []engine.Session{{ID: "s0", Tasks: ts}}}
}

func modelWith(sessions, tasksPer int) Model {
	return modelWithState(stateWith(sessions, tasksPer))
}

func modelWithState(state engine.State) Model {
	m := NewModel()
	next, _ := m.Update(StateMsg{State: state})
	return next.(Model)
}

// --- task-centric (default) view ---

func TestDefaultModeAndListAreTaskCentricRunning(t *testing.T) {
	m := NewModel()
	if m.mode != viewTaskCentric {
		t.Fatalf("mode = %v, want viewTaskCentric", m.mode)
	}
	if m.list != listRunning {
		t.Fatalf("list = %v, want listRunning", m.list)
	}
}

func TestRunningListNavigation(t *testing.T) {
	tests := []struct {
		name string
		keys []string
		want int
	}{
		{"down moves to second", []string{"down"}, 1},
		{"down twice", []string{"down", "down"}, 2},
		{"down clamps at last", []string{"down", "down", "down", "down"}, 2},
		{"up clamps at first", []string{"up"}, 0},
		{"down then up", []string{"down", "down", "up"}, 1},
		{"vim j/k", []string{"j", "j", "k"}, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := modelWithState(runningTasksState(3))
			for _, k := range tc.keys {
				m, _ = press(t, m, k)
			}
			if m.runningCursor != tc.want {
				t.Fatalf("runningCursor = %d, want %d", m.runningCursor, tc.want)
			}
		})
	}
}

func TestRunningEntriesOrderedNewestStartFirst(t *testing.T) {
	entries := runningEntries(runningTasksState(3))
	want := []string{"t2", "t1", "t0"}
	if len(entries) != len(want) {
		t.Fatalf("entries = %d, want %d", len(entries), len(want))
	}
	for i, w := range want {
		if entries[i].task.ID != w {
			t.Fatalf("entries[%d].ID = %q, want %q", i, entries[i].task.ID, w)
		}
	}
}

// multiSessionRunning builds two sessions of running tasks: sA has one task
// (started +1m), sB has two (started +5m and +3m). sB is the fresher group.
func multiSessionRunning() engine.State {
	base := time.Date(2026, 7, 17, 12, 0, 0, 0, time.UTC)
	sA := engine.Session{ID: "sA", Title: "alpha", Project: "D:/proj/alpha", Tasks: []engine.Task{
		{ID: "a0", Type: event.TaskShell, Status: engine.TaskRunning, StartedAt: base.Add(1 * time.Minute)},
	}}
	sB := engine.Session{ID: "sB", Title: "beta", Project: "D:/proj/beta", Tasks: []engine.Task{
		{ID: "b0", Type: event.TaskShell, Status: engine.TaskRunning, StartedAt: base.Add(5 * time.Minute)},
		{ID: "b1", Type: event.TaskShell, Status: engine.TaskRunning, StartedAt: base.Add(3 * time.Minute)},
	}}
	return engine.State{Sessions: []engine.Session{sA, sB}}
}

func TestTaskCentricGroupsBySessionOrderedByFreshest(t *testing.T) {
	st := multiSessionRunning()
	groups := groupEntries(st, true)
	if len(groups) != 2 {
		t.Fatalf("groups = %d, want 2", len(groups))
	}
	// sB is fresher (newest start +5m) so it leads; within it b0 before b1.
	if groups[0].session.ID != "sB" || groups[1].session.ID != "sA" {
		t.Fatalf("group order = %s,%s, want sB,sA", groups[0].session.ID, groups[1].session.ID)
	}
	var got []string
	for _, e := range runningEntries(st) {
		got = append(got, e.task.ID)
	}
	want := []string{"b0", "b1", "a0"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("runningEntries = %v, want %v (grouped, freshest group first)", got, want)
	}
}

// TestTaskCentricNavigationSpansGroupsSkippingHeaders confirms the cursor
// indexes only task rows: two downs cross the group boundary (b0 -> b1 -> a0)
// with no stop on a header row.
func TestTaskCentricNavigationSpansGroupsSkippingHeaders(t *testing.T) {
	m := modelWithState(multiSessionRunning())
	m, _ = press(t, m, "down")
	m, _ = press(t, m, "down")
	task, ok := m.currentTask()
	if !ok {
		t.Fatal("currentTask ok=false after two downs")
	}
	if task.ID != "a0" {
		t.Fatalf("currentTask = %q, want a0 (cursor spanned the group boundary)", task.ID)
	}
}

func TestFinishedEntriesOrderedNewestEndFirst(t *testing.T) {
	entries := finishedEntries(mixedTasksState(0, 3))
	want := []string{"f2", "f1", "f0"}
	if len(entries) != len(want) {
		t.Fatalf("entries = %d, want %d", len(entries), len(want))
	}
	for i, w := range want {
		if entries[i].task.ID != w {
			t.Fatalf("entries[%d].ID = %q, want %q", i, entries[i].task.ID, w)
		}
	}
}

func TestTabTogglesListsAndPreservesEachCursor(t *testing.T) {
	m := modelWithState(mixedTasksState(3, 3))
	if m.list != listRunning {
		t.Fatalf("initial list = %v, want listRunning", m.list)
	}

	m, _ = press(t, m, "down") // runningCursor -> 1
	m, _ = press(t, m, "tab")
	if m.list != listFinished {
		t.Fatalf("list = %v, want listFinished after tab", m.list)
	}
	if m.runningCursor != 1 {
		t.Fatalf("runningCursor = %d, want 1 preserved across tab", m.runningCursor)
	}

	m, _ = press(t, m, "down") // finishedCursor -> 1
	m, _ = press(t, m, "tab")
	if m.list != listRunning {
		t.Fatalf("list = %v, want listRunning after second tab", m.list)
	}
	if m.runningCursor != 1 {
		t.Fatalf("runningCursor = %d, want 1 unchanged by the finished-list move", m.runningCursor)
	}

	m, _ = press(t, m, "tab")
	if m.finishedCursor != 1 {
		t.Fatalf("finishedCursor = %d, want 1 preserved across the round trip", m.finishedCursor)
	}
}

func TestTabIsNoOpInSessionView(t *testing.T) {
	m := toS(t, modelWithState(mixedTasksState(2, 2)))
	before := m
	m, cmd := press(t, m, "tab")
	if cmd != nil {
		t.Fatalf("tab cmd = %v, want nil in session view", cmd)
	}
	if m.list != before.list {
		t.Fatalf("tab changed list in session view: %v -> %v", before.list, m.list)
	}
	if m.mode != viewSessions {
		t.Fatalf("tab changed mode: %v", m.mode)
	}
}

func TestEnterIsNoOpInTaskCentricView(t *testing.T) {
	m := modelWithState(mixedTasksState(2, 0))
	m, _ = press(t, m, "down")
	before := m
	m, cmd := press(t, m, "enter")
	if cmd != nil {
		t.Fatalf("enter cmd = %v, want nil in task-centric view", cmd)
	}
	if m.runningCursor != before.runningCursor || m.list != before.list || m.mode != before.mode {
		t.Fatalf("enter mutated task-centric state: got %+v, want unchanged from %+v", m, before)
	}
}

func TestSTogglesModeAndPreservesTaskCentricCursor(t *testing.T) {
	m := modelWithState(mixedTasksState(3, 0))
	m, _ = press(t, m, "down") // runningCursor -> 1
	m, _ = press(t, m, "s")
	if m.mode != viewSessions {
		t.Fatalf("mode = %v, want viewSessions after s", m.mode)
	}
	m, _ = press(t, m, "s")
	if m.mode != viewTaskCentric {
		t.Fatalf("mode = %v, want viewTaskCentric after second s", m.mode)
	}
	if m.runningCursor != 1 {
		t.Fatalf("runningCursor = %d, want 1 preserved across the s round trip", m.runningCursor)
	}
}

func TestStateMsgClampsRunningCursor(t *testing.T) {
	m := modelWithState(runningTasksState(3))
	m, _ = press(t, m, "down")
	m, _ = press(t, m, "down") // runningCursor -> 2
	next, cmd := m.Update(StateMsg{State: runningTasksState(1)})
	m = next.(Model)
	if cmd != nil {
		t.Fatalf("StateMsg cmd = %v, want nil", cmd)
	}
	if m.runningCursor != 0 {
		t.Fatalf("runningCursor = %d, want 0 after clamp", m.runningCursor)
	}
}

func TestStateMsgPreservesInRangeRunningCursor(t *testing.T) {
	m := modelWithState(runningTasksState(3))
	m, _ = press(t, m, "down") // runningCursor -> 1
	next, _ := m.Update(StateMsg{State: runningTasksState(3)})
	m = next.(Model)
	if m.runningCursor != 1 {
		t.Fatalf("runningCursor = %d, want 1 preserved", m.runningCursor)
	}
}

func TestOpenOutput(t *testing.T) {
	withRef := NewModel()
	withRef.state = engine.State{Sessions: []engine.Session{{
		ID:    "s0",
		Tasks: []engine.Task{{ID: "t0", Status: engine.TaskRunning, OutputRef: "C:\\out\\t0.output"}},
	}}}
	m, cmd := press(t, withRef, "o")
	if cmd == nil {
		t.Fatalf("open cmd = nil, want non-nil when output_ref present")
	}
	if m.status != "" {
		t.Fatalf("status = %q, want empty when output_ref present", m.status)
	}

	noRef := NewModel()
	noRef.state = engine.State{Sessions: []engine.Session{{
		ID:    "s0",
		Tasks: []engine.Task{{ID: "t0", Status: engine.TaskRunning}},
	}}}
	m2, cmd2 := press(t, noRef, "o")
	if cmd2 != nil {
		t.Fatalf("open cmd = non-nil, want nil when output_ref missing")
	}
	if m2.status == "" {
		t.Fatalf("status empty, want a warning when output_ref missing")
	}
}

func TestOpenOutputInSessionView(t *testing.T) {
	m := NewModel()
	m.state = engine.State{Sessions: []engine.Session{{
		ID:    "s0",
		Tasks: []engine.Task{{ID: "t0", OutputRef: "C:\\out\\t0.output"}},
	}}}
	m = toS(t, m)
	_, cmd := press(t, m, "o")
	if cmd == nil {
		t.Fatalf("open cmd = nil, want non-nil when output_ref present in session view")
	}
}

// --- old (v1) session-view, reachable via "s" ---

func TestSessionViewNavigation(t *testing.T) {
	tests := []struct {
		name string
		keys []string
		want int
	}{
		{"down moves to second", []string{"down"}, 1},
		{"down twice", []string{"down", "down"}, 2},
		{"down clamps at last", []string{"down", "down", "down", "down"}, 2},
		{"up clamps at first", []string{"up"}, 0},
		{"down then up", []string{"down", "down", "up"}, 1},
		{"vim j/k", []string{"j", "j", "k"}, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := toS(t, modelWith(3, 0))
			for _, k := range tc.keys {
				m, _ = press(t, m, k)
			}
			if m.selectedSession != tc.want {
				t.Fatalf("selectedSession = %d, want %d", m.selectedSession, tc.want)
			}
		})
	}
}

func TestSessionViewSessionsBeforeFocusDoesNotMoveTasks(t *testing.T) {
	m := toS(t, modelWith(2, 3))
	m, _ = press(t, m, "down")
	if m.selectedSession != 1 {
		t.Fatalf("selectedSession = %d, want 1", m.selectedSession)
	}
	if m.selectedTask != 0 {
		t.Fatalf("selectedTask = %d, want 0", m.selectedTask)
	}
}

func TestSessionViewEnterTogglesFocus(t *testing.T) {
	m := toS(t, modelWith(3, 2))
	if m.focus != focusSessions {
		t.Fatalf("initial focus = %v, want focusSessions", m.focus)
	}
	m, _ = press(t, m, "enter")
	if m.focus != focusTasks {
		t.Fatalf("focus = %v, want focusTasks after enter", m.focus)
	}
	m, _ = press(t, m, "enter")
	if m.focus != focusSessions {
		t.Fatalf("focus = %v, want focusSessions after second enter", m.focus)
	}
}

func TestSessionViewTaskNavigationWhenFocused(t *testing.T) {
	tests := []struct {
		name string
		keys []string
		want int
	}{
		{"enter then down", []string{"enter", "down"}, 1},
		{"down clamps at last task", []string{"enter", "down", "down", "down"}, 2},
		{"up clamps at first task", []string{"enter", "up"}, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := toS(t, modelWith(2, 3))
			for _, k := range tc.keys {
				m, _ = press(t, m, k)
			}
			if m.selectedTask != tc.want {
				t.Fatalf("selectedTask = %d, want %d", m.selectedTask, tc.want)
			}
		})
	}
}

func TestSessionViewChangingSessionResetsTaskCursor(t *testing.T) {
	m := toS(t, modelWith(2, 3))
	m, _ = press(t, m, "enter")
	m, _ = press(t, m, "down")
	if m.selectedTask != 1 {
		t.Fatalf("setup: selectedTask = %d, want 1", m.selectedTask)
	}
	m, _ = press(t, m, "enter")
	m, _ = press(t, m, "down")
	if m.selectedTask != 0 {
		t.Fatalf("selectedTask = %d, want 0 after session change", m.selectedTask)
	}
}

func TestStateMsgClampsSessionViewSelection(t *testing.T) {
	m := toS(t, modelWith(3, 1))
	m, _ = press(t, m, "down")
	m, _ = press(t, m, "down")
	next, cmd := m.Update(StateMsg{State: stateWith(1, 1)})
	m = next.(Model)
	if cmd != nil {
		t.Fatalf("StateMsg cmd = %v, want nil", cmd)
	}
	if len(m.state.Sessions) != 1 {
		t.Fatalf("session count = %d, want 1", len(m.state.Sessions))
	}
	if m.selectedSession != 0 {
		t.Fatalf("selectedSession = %d, want 0 after clamp", m.selectedSession)
	}
}

func TestStateMsgPreservesInRangeSessionViewSelection(t *testing.T) {
	m := toS(t, modelWith(3, 1))
	m, _ = press(t, m, "down")
	next, _ := m.Update(StateMsg{State: stateWith(3, 2)})
	m = next.(Model)
	if m.selectedSession != 1 {
		t.Fatalf("selectedSession = %d, want 1 preserved", m.selectedSession)
	}
}

// --- global keys ---

func TestQuit(t *testing.T) {
	m := modelWith(1, 0)
	_, cmd := press(t, m, "q")
	if cmd == nil {
		t.Fatalf("quit cmd = nil, want tea.Quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("quit cmd produced %T, want tea.QuitMsg", cmd())
	}
}

func TestKeysOnEmptyStateAreSafe(t *testing.T) {
	m := NewModel()
	for _, k := range []string{"down", "up", "enter", "tab", "s", "o"} {
		var cmd tea.Cmd
		m, cmd = press(t, m, k)
		_ = cmd
	}
	if m.selectedSession != 0 || m.selectedTask != 0 {
		t.Fatalf("session-view cursors = (%d,%d), want (0,0) on empty state", m.selectedSession, m.selectedTask)
	}
	if m.runningCursor != 0 || m.finishedCursor != 0 {
		t.Fatalf("task-centric cursors = (%d,%d), want (0,0) on empty state", m.runningCursor, m.finishedCursor)
	}
}
