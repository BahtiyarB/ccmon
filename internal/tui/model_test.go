package tui

import (
	"fmt"
	"testing"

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

// stateWith builds a state with n sessions, each carrying the given task count.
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

func modelWith(sessions, tasksPer int) Model {
	m := NewModel()
	next, _ := m.Update(StateMsg{State: stateWith(sessions, tasksPer)})
	return next.(Model)
}

func TestSessionNavigation(t *testing.T) {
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
			m := modelWith(3, 0)
			for _, k := range tc.keys {
				m, _ = press(t, m, k)
			}
			if m.selectedSession != tc.want {
				t.Fatalf("selectedSession = %d, want %d", m.selectedSession, tc.want)
			}
		})
	}
}

func TestSessionsBeforeFocusDoesNotMoveTasks(t *testing.T) {
	m := modelWith(2, 3)
	m, _ = press(t, m, "down")
	if m.selectedSession != 1 {
		t.Fatalf("selectedSession = %d, want 1", m.selectedSession)
	}
	if m.selectedTask != 0 {
		t.Fatalf("selectedTask = %d, want 0", m.selectedTask)
	}
}

func TestStateMsgUpdatesListAndClampsSelection(t *testing.T) {
	m := modelWith(3, 1)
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

func TestStateMsgPreservesInRangeSelection(t *testing.T) {
	m := modelWith(3, 1)
	m, _ = press(t, m, "down")
	next, _ := m.Update(StateMsg{State: stateWith(3, 2)})
	m = next.(Model)
	if m.selectedSession != 1 {
		t.Fatalf("selectedSession = %d, want 1 preserved", m.selectedSession)
	}
}

func TestTaskNavigationWhenFocused(t *testing.T) {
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
			m := modelWith(2, 3)
			for _, k := range tc.keys {
				m, _ = press(t, m, k)
			}
			if m.selectedTask != tc.want {
				t.Fatalf("selectedTask = %d, want %d", m.selectedTask, tc.want)
			}
		})
	}
}

func TestChangingSessionResetsTaskCursor(t *testing.T) {
	m := modelWith(2, 3)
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

func TestToggleSessionsColumn(t *testing.T) {
	m := modelWith(3, 2)
	m, _ = press(t, m, "down")
	m, _ = press(t, m, "s")
	if !m.sessionsHidden {
		t.Fatalf("sessionsHidden = false, want true after s")
	}
	if m.selectedSession != 1 {
		t.Fatalf("selectedSession = %d, want 1 preserved while hidden", m.selectedSession)
	}
	if m.focus != focusTasks {
		t.Fatalf("focus = %v, want focusTasks while hidden", m.focus)
	}
	m, _ = press(t, m, "down")
	if m.selectedTask != 1 {
		t.Fatalf("selectedTask = %d, want 1 while hidden", m.selectedTask)
	}
	if m.selectedSession != 1 {
		t.Fatalf("selectedSession = %d, want 1 unchanged while hidden", m.selectedSession)
	}
	m, _ = press(t, m, "s")
	if m.sessionsHidden {
		t.Fatalf("sessionsHidden = true, want false after second s")
	}
	if m.selectedSession != 1 {
		t.Fatalf("selectedSession = %d, want 1 after unhide", m.selectedSession)
	}
	if m.focus != focusSessions {
		t.Fatalf("focus = %v, want focusSessions after unhide", m.focus)
	}
}

func TestOpenOutput(t *testing.T) {
	withRef := NewModel()
	withRef.state = engine.State{Sessions: []engine.Session{{
		ID:    "s0",
		Tasks: []engine.Task{{ID: "t0", OutputRef: "C:\\out\\t0.output"}},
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
		Tasks: []engine.Task{{ID: "t0"}},
	}}}
	m2, cmd2 := press(t, noRef, "o")
	if cmd2 != nil {
		t.Fatalf("open cmd = non-nil, want nil when output_ref missing")
	}
	if m2.status == "" {
		t.Fatalf("status empty, want a warning when output_ref missing")
	}
}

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
	for _, k := range []string{"down", "up", "enter", "s", "o"} {
		var cmd tea.Cmd
		m, cmd = press(t, m, k)
		_ = cmd
	}
	if m.selectedSession != 0 || m.selectedTask != 0 {
		t.Fatalf("cursors = (%d,%d), want (0,0) on empty state", m.selectedSession, m.selectedTask)
	}
}
