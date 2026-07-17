package tui

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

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
	if m.mode == viewSessions {
		body = lipgloss.JoinHorizontal(lipgloss.Top, m.renderSessions(), m.renderTasks())
	} else {
		body = m.renderTaskCentric()
	}
	preview := m.renderPreview()
	status := statusStyle.Render(m.statusLine())
	return lipgloss.JoinVertical(lipgloss.Left, body, preview, status)
}

// renderTaskCentric renders the v1.1 default view: a single flat column of
// task cards (title, type, elapsed) for whichever list ("Çalışan"/"Biten")
// is currently active.
func (m Model) renderTaskCentric() string {
	title := "Çalışan"
	items := runningEntries(m.state)
	cursor := m.runningCursor
	if m.list == listFinished {
		title = "Biten"
		items = finishedEntries(m.state)
		cursor = m.finishedCursor
	}

	lines := []string{titleStyle.Render(fmt.Sprintf("%s (%d)", title, len(items)))}
	for i, e := range items {
		line := fmt.Sprintf("%s  %-9s %-8s %s", typeGlyph(e.task.Type), taskTypeLabel(e.task.Type), taskElapsed(e.task), taskEntryTitle(e))
		if i == cursor {
			line = selectedStyle.Render(line)
		}
		lines = append(lines, line)
	}
	if len(items) == 0 {
		lines = append(lines, dimStyle.Render("(no tasks)"))
	}
	return columnStyle.Render(strings.Join(lines, "\n"))
}

// taskEntryTitle falls back task title -> session title -> task id, matching
// the web panel's card title rule.
func taskEntryTitle(e taskEntry) string {
	if t := sanitizeTitle(e.task.Title); t != "" {
		return t
	}
	if t := sanitizeTitle(e.session.Title); t != "" {
		return t
	}
	return e.task.ID
}

// ">?" also catches unclosed fragments left by 60-rune title truncation.
var tagPattern = regexp.MustCompile(`<[^>]*>?`)

// sanitizeTitle strips tag-like tokens from system-generated prompt titles
// ("<task-notification>…") for display only; underlying data is untouched.
// Mirrors the web panel's sanitizeTitle.
func sanitizeTitle(s string) string {
	s = tagPattern.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(s), " ")
}

// taskElapsed renders a running task's live elapsed time or a finished task's
// frozen duration. Calling time.Now() here (rather than in Update) is fine —
// View is explicitly not part of the tested S6 seam.
func taskElapsed(t engine.Task) string {
	switch {
	case t.Status == engine.TaskRunning:
		return fmtElapsed(time.Since(t.StartedAt))
	case !t.EndedAt.IsZero():
		return fmtElapsed(t.EndedAt.Sub(t.StartedAt))
	default:
		return ""
	}
}

func fmtElapsed(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Seconds())
	h := s / 3600
	m := (s % 3600) / 60
	sec := s % 60
	if h > 0 {
		return fmt.Sprintf("%dh%02dm", h, m)
	}
	if m > 0 {
		return fmt.Sprintf("%dm%02ds", m, sec)
	}
	return fmt.Sprintf("%ds", sec)
}

// taskTypeLabel renders the English type tags used by the reference layout
// (matches web/app.js TYPE_LABEL) — the one place the TUI departs from
// Turkish, mirroring the web panel's v1.1 spec decision.
func taskTypeLabel(t event.TaskType) string {
	switch t {
	case event.TaskShell:
		return "Bash"
	case event.TaskSubagent:
		return "Subagent"
	case event.TaskWorkflow:
		return "Workflow"
	default:
		return string(t)
	}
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
	if m.mode == viewSessions {
		return "↑↓ navigate · enter focus · s task view · o open output · q quit"
	}
	return "↑↓ navigate · tab biten/çalışan · s oturumlar · o open output · q quit"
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
