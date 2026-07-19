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

// renderTaskCentric renders the v1.2 default view: task rows grouped under a
// per-session header ("▾ <title> · <project leaf>") for whichever list
// ("Çalışan"/"Biten") is active. Header rows are labels — the cursor indexes
// only task rows, so it visually skips headers.
func (m Model) renderTaskCentric() string {
	title := "Çalışan"
	running := true
	cursor := m.runningCursor
	if m.list == listFinished {
		title = "Biten"
		running = false
		cursor = m.finishedCursor
	}

	groups := groupEntries(m.state, running)
	total := 0
	for _, g := range groups {
		total += len(g.entries)
	}

	lines := []string{titleStyle.Render(fmt.Sprintf("%s (%d)", title, total))}
	flat := 0
	for _, g := range groups {
		lines = append(lines, dimStyle.Render(groupHeader(g.session)))
		for _, e := range g.entries {
			line := fmt.Sprintf("%s  %-9s %-8s %s", typeGlyph(e.task.Type), taskTypeLabel(e.task.Type), taskEntryElapsed(e), taskEntryLine(e))
			if flat == cursor {
				line = selectedStyle.Render(line)
			}
			lines = append(lines, line)
			flat++
			// An expanded workflow card unfolds its bound children as dim,
			// non-selectable rows (the cursor skips them, like group headers).
			if e.task.Type == event.TaskWorkflow && m.expanded[e.task.ID] {
				for _, child := range e.children {
					lines = append(lines, dimStyle.Render(childRow(child)))
				}
			}
		}
	}
	if total == 0 {
		lines = append(lines, dimStyle.Render("(no tasks)"))
	}
	return columnStyle.Render(strings.Join(lines, "\n"))
}

// groupHeader renders a session group's header row: "▾ <sanitized title ≤48> ·
// <project leaf>". A session with no usable title never surfaces a bare id as
// its label — it falls back to the project leaf plus a short id
// (sessionFallbackLabel).
func groupHeader(s engine.Session) string {
	if title := clipRunes(sanitizeTitle(s.Title), 48); title != "" {
		if leaf := projectLeaf(s.Project); leaf != "" {
			return "▾ " + title + " · " + leaf
		}
		return "▾ " + title
	}
	return "▾ " + sessionFallbackLabel(s)
}

// sessionPrimaryLabel is a session's compact display label: its sanitized title
// (clamped to 48 runes) when present, else the project-leaf + short-id fallback.
func sessionPrimaryLabel(s engine.Session) string {
	if title := clipRunes(sanitizeTitle(s.Title), 48); title != "" {
		return title
	}
	return sessionFallbackLabel(s)
}

// sessionFallbackLabel labels a title-less session as "<project leaf> <short
// id>" (or "session <short id>" when there is no project) so a bare 17-char
// session id is never shown as the primary label.
func sessionFallbackLabel(s engine.Session) string {
	leaf := projectLeaf(s.Project)
	if leaf == "" {
		leaf = "session"
	}
	return leaf + " " + shortID(s.ID)
}

// shortID returns the first 8 runes of a session id (a compact, non-ambiguous
// stand-in for the full ~17-char id).
func shortID(id string) string {
	r := []rune(id)
	if len(r) > 8 {
		return string(r[:8])
	}
	return id
}

// clipRunes returns the first n runes of s.
func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// projectLeaf returns the final path segment of a project path (its folder
// name), matching the web panel's projectFolder.
func projectLeaf(project string) string {
	if project == "" {
		return ""
	}
	trimmed := strings.TrimRight(project, `/\`)
	if i := strings.LastIndexAny(trimmed, `/\`); i >= 0 {
		return trimmed[i+1:]
	}
	return trimmed
}

// taskEntryLine is the display text after the type/elapsed columns: the entry
// title, with a finished workflow's "N agents · X tokens" suffix and a
// "(çocuklar tamam)" note whenever the card's bound children have all finished
// but the engine status is not a clean completion — whether it left the
// workflow "stopped" (early-ended -p session) or still "running" (async
// Workflow tool call with no completion signal). A genuinely-running child
// (childrenDone false) omits the note; the engine status is never rewritten.
func taskEntryLine(e taskEntry) string {
	title := taskEntryTitle(e)
	if e.task.Type != event.TaskWorkflow {
		return title
	}
	if e.task.Status != engine.TaskRunning {
		if s := workflowSuffix(e.effectiveRef); s != "" {
			title += " · " + s
		}
	}
	if e.childrenDone && (e.task.Status == engine.TaskStopped || e.task.Status == engine.TaskRunning) {
		title += " (çocuklar tamam)"
	}
	return title
}

// childRow renders one folded workflow child beneath its (expanded) card: the
// child title (or its type) and a live/frozen elapsed time.
func childRow(t engine.Task) string {
	name := sanitizeTitle(t.Title)
	if name == "" {
		name = taskTypeLabel(t.Type)
	}
	if el := taskElapsed(t); el != "" {
		return "    ◦ " + name + "  " + el
	}
	return "    ◦ " + name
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
		return fmtElapsed(time.Since(t.StartedAt), false)
	case !t.EndedAt.IsZero():
		return fmtElapsed(t.EndedAt.Sub(t.StartedAt), true)
	default:
		return ""
	}
}

// taskEntryElapsed renders a task row's elapsed/duration column. A running
// workflow card whose bound children are all done (nest.Binding.ChildrenDone)
// freezes its displayed elapsed at (last child EndedAt - card StartedAt)
// instead of live-ticking: the async Workflow tool call itself has no further
// completion signal, so a live timer would keep climbing even though nothing
// is still running. The engine status ("running") is never rewritten — only
// this display value.
func taskEntryElapsed(e taskEntry) string {
	if e.task.Type == event.TaskWorkflow && e.task.Status == engine.TaskRunning && e.childrenDone {
		if end := lastChildEnd(e.children); !end.IsZero() {
			return fmtElapsed(end.Sub(e.task.StartedAt), true) // frozen, not live-ticking
		}
	}
	return taskElapsed(e.task)
}

// lastChildEnd returns the latest EndedAt among children, or the zero Time if
// none have ended.
func lastChildEnd(children []engine.Task) time.Time {
	var mx time.Time
	for _, c := range children {
		if c.EndedAt.After(mx) {
			mx = c.EndedAt
		}
	}
	return mx
}

// fmtElapsed formats a duration as "Xh0Ym", "XmY0s", or "Xs". finished must be
// true for a finished or frozen duration that will never advance further —
// only then does a sub-second value render as "<1s". A live-ticking running
// duration (finished=false) renders sub-second as "0s", matching a real-time
// clock that starts at zero and counts up, rather than looking already frozen.
func fmtElapsed(d time.Duration, finished bool) string {
	if d < 0 {
		d = 0
	}
	if finished && d < time.Second {
		return "<1s"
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
	case event.TaskTodo:
		return "Görev"
	default:
		return string(t)
	}
}

func (m Model) renderSessions() string {
	lines := []string{titleStyle.Render("Sessions")}
	for i, s := range m.state.Sessions {
		label := sessionPrimaryLabel(s)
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
	case event.TaskTodo:
		return "*"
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
