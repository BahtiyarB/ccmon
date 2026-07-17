package tui

import (
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
)

var (
	titleStyle    = lipgloss.NewStyle().Bold(true)
	selectedStyle = lipgloss.NewStyle().Reverse(true)
	dimStyle      = lipgloss.NewStyle().Faint(true)
	statusStyle   = lipgloss.NewStyle().Faint(true)
	columnStyle   = lipgloss.NewStyle().Padding(0, 1)
)

// View renders the model. It never mutates state and is not covered by tests
// (seam S6 is Update only).
func (m Model) View() string {
	var body string
	if m.sessionsHidden {
		title := "sessions hidden"
		if sess, ok := m.currentSession(); ok {
			title = sess.Title
			if title == "" {
				title = sess.ID
			}
		}
		header := titleStyle.Render("ccmon — " + title)
		body = lipgloss.JoinVertical(lipgloss.Left, header, m.renderTasks())
	} else {
		body = lipgloss.JoinHorizontal(lipgloss.Top, m.renderSessions(), m.renderTasks())
	}
	preview := m.renderPreview()
	status := statusStyle.Render(m.statusLine())
	return lipgloss.JoinVertical(lipgloss.Left, body, preview, status)
}

func (m Model) renderSessions() string {
	lines := []string{titleStyle.Render("Sessions")}
	for i, s := range m.state.Sessions {
		label := s.Title
		if label == "" {
			label = s.ID
		}
		line := fmt.Sprintf("%s  %-14s %s", statusGlyph(s.Status), sessionStatusLabel(s.Status), label)
		if i == m.selectedSession {
			line = selectedStyle.Render(line)
		}
		lines = append(lines, line)
	}
	if len(m.state.Sessions) == 0 {
		lines = append(lines, dimStyle.Render("(no sessions — run ccmon doctor)"))
	}
	return columnStyle.Width(32).Render(strings.Join(lines, "\n"))
}

func (m Model) renderTasks() string {
	lines := []string{titleStyle.Render("Tasks")}
	sess, ok := m.currentSession()
	if ok {
		for i, t := range sess.Tasks {
			line := fmt.Sprintf("%s  %-10s %s", typeGlyph(t.Type), taskStatusLabel(t.Status), t.Title)
			if i == m.selectedTask {
				line = selectedStyle.Render(line)
			}
			lines = append(lines, line)
		}
		if len(sess.Tasks) == 0 {
			lines = append(lines, dimStyle.Render("(no tasks)"))
		}
	}
	return columnStyle.Render(strings.Join(lines, "\n"))
}

func (m Model) renderPreview() string {
	task, ok := m.currentTask()
	if !ok || task.OutputRef == "" {
		return dimStyle.Render("(no output — press o to open in editor)")
	}
	lines := readTail(task.OutputRef, 10)
	if len(lines) == 0 {
		return dimStyle.Render("(output empty)")
	}
	return strings.Join(lines, "\n")
}

func (m Model) statusLine() string {
	if m.status != "" {
		return m.status
	}
	return "↑↓ navigate · enter focus · s hide sessions · o open output · q quit"
}

func statusGlyph(s engine.SessionStatus) string {
	switch s {
	case engine.SessionWorking:
		return "▶"
	case engine.SessionWaitingInput:
		return "◔"
	case engine.SessionIdle:
		return "·"
	case engine.SessionStale:
		return "!"
	case engine.SessionEnded:
		return "✓"
	default:
		return "?"
	}
}

// sessionStatusLabel renders Turkish status text matching the web panel
// (web/app.js GROUPS labels + the "durgun" stale badge). Display only — the
// underlying engine.SessionStatus keys are untouched.
func sessionStatusLabel(s engine.SessionStatus) string {
	switch s {
	case engine.SessionWorking:
		return "Çalışıyor"
	case engine.SessionWaitingInput:
		return "Girdi bekliyor"
	case engine.SessionIdle:
		return "Boşta"
	case engine.SessionStale:
		return "Çalışıyor (durgun)"
	case engine.SessionEnded:
		return "Bitti"
	default:
		return string(s)
	}
}

// taskStatusLabel renders Turkish status text matching the web panel
// (web/app.js TASK_STATUS_LABEL). Display only — engine.TaskState keys are
// untouched.
func taskStatusLabel(s engine.TaskState) string {
	switch s {
	case engine.TaskRunning:
		return "çalışıyor"
	case engine.TaskCompleted:
		return "tamamlandı"
	case engine.TaskFailed:
		return "başarısız"
	case engine.TaskStopped:
		return "durduruldu"
	default:
		return string(s)
	}
}

func typeGlyph(t event.TaskType) string {
	switch t {
	case event.TaskShell:
		return "$"
	case event.TaskSubagent:
		return "@"
	case event.TaskWorkflow:
		return "#"
	default:
		return "?"
	}
}

func readTail(path string, n int) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}
