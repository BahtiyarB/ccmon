package tui

import (
	"os"
	"os/exec"
	"runtime"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/BahtiyarB/ccmon/internal/engine"
)

// StateMsg carries a freshly derived engine.State into the model. The runner
// goroutine sends it through Program.Send whenever new spool events arrive.
type StateMsg struct {
	State engine.State
}

type focusArea int

const (
	focusSessions focusArea = iota
	focusTasks
)

// Model is the pure bubbletea model for the TUI. Every state transition lives
// in Update; View performs no mutation. This is seam S6.
type Model struct {
	state           engine.State
	selectedSession int
	selectedTask    int
	sessionsHidden  bool
	focus           focusArea
	width           int
	height          int
	status          string
}

// NewModel returns an empty model ready to receive StateMsg updates.
func NewModel() Model {
	return Model{focus: focusSessions}
}

// Init implements tea.Model. The model is driven entirely by externally sent
// messages, so no initial command is required.
func (m Model) Init() tea.Cmd {
	return nil
}

// Update implements tea.Model and is the S6 seam under test.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case StateMsg:
		m.state = msg.State
		m = m.clampSelection()
		return m, nil
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "up", "k":
		m.status = ""
		return m.moveSelection(-1), nil
	case "down", "j":
		m.status = ""
		return m.moveSelection(1), nil
	case "enter":
		m.status = ""
		if !m.sessionsHidden {
			if m.focus == focusSessions {
				m.focus = focusTasks
			} else {
				m.focus = focusSessions
			}
		}
		return m, nil
	case "s":
		m.status = ""
		m.sessionsHidden = !m.sessionsHidden
		if m.sessionsHidden {
			m.focus = focusTasks
		} else {
			m.focus = focusSessions
		}
		return m, nil
	case "o":
		return m.openSelectedOutput()
	}
	return m, nil
}

func (m Model) openSelectedOutput() (tea.Model, tea.Cmd) {
	task, ok := m.currentTask()
	if !ok || task.OutputRef == "" {
		m.status = "no output available for the selected task"
		return m, nil
	}
	m.status = ""
	return m, openOutput(task.OutputRef)
}

// openOutput returns a command that opens path in the user's editor. It honours
// $EDITOR and otherwise defers to the OS default application. The command is
// fire-and-forget: a failed launch is swallowed so the TUI never crashes.
func openOutput(path string) tea.Cmd {
	return func() tea.Msg {
		var cmd *exec.Cmd
		switch {
		case os.Getenv("EDITOR") != "":
			cmd = exec.Command(os.Getenv("EDITOR"), path)
		case runtime.GOOS == "windows":
			cmd = exec.Command("cmd", "/c", "start", "", path)
		default:
			cmd = exec.Command("xdg-open", path)
		}
		_ = cmd.Start()
		return nil
	}
}

// moveSelection moves the cursor within the focused column, clamping to the
// valid range. Selecting a different session resets the task cursor.
func (m Model) moveSelection(delta int) Model {
	if m.focus == focusSessions && !m.sessionsHidden {
		n := len(m.state.Sessions)
		if n == 0 {
			return m
		}
		m.selectedSession = clamp(m.selectedSession+delta, 0, n-1)
		m.selectedTask = 0
		return m
	}
	sess, ok := m.currentSession()
	if !ok || len(sess.Tasks) == 0 {
		return m
	}
	m.selectedTask = clamp(m.selectedTask+delta, 0, len(sess.Tasks)-1)
	return m
}

// clampSelection keeps the cursors valid after the session list changes.
func (m Model) clampSelection() Model {
	n := len(m.state.Sessions)
	if n == 0 {
		m.selectedSession = 0
		m.selectedTask = 0
		return m
	}
	m.selectedSession = clamp(m.selectedSession, 0, n-1)
	tasks := len(m.state.Sessions[m.selectedSession].Tasks)
	if tasks == 0 {
		m.selectedTask = 0
	} else {
		m.selectedTask = clamp(m.selectedTask, 0, tasks-1)
	}
	return m
}

func (m Model) currentSession() (engine.Session, bool) {
	if m.selectedSession < 0 || m.selectedSession >= len(m.state.Sessions) {
		return engine.Session{}, false
	}
	return m.state.Sessions[m.selectedSession], true
}

func (m Model) currentTask() (engine.Task, bool) {
	sess, ok := m.currentSession()
	if !ok || m.selectedTask < 0 || m.selectedTask >= len(sess.Tasks) {
		return engine.Task{}, false
	}
	return sess.Tasks[m.selectedTask], true
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
