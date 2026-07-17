package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/nest"
	"github.com/BahtiyarB/ccmon/internal/store"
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

// viewMode selects between the v1.1 task-centric default view and the old
// (v1) two-column session/task browser, toggled by the "s" key.
type viewMode int

const (
	viewTaskCentric viewMode = iota
	viewSessions
)

// taskList selects which flat list is active while in viewTaskCentric.
type taskList int

const (
	listRunning taskList = iota
	listFinished
)

// recomputeInterval is how often Run re-derives state so time-derived session
// transitions (idle/stale) surface without any new spool event.
const recomputeInterval = 20 * time.Second

// taskEntry pairs a task with its parent session, so a display title can fall
// back to the session title (and, from there, the task id). A workflow entry
// also carries its folded subagent children plus the binding-derived effective
// transcript directory and children-done flag (see internal/nest).
type taskEntry struct {
	task         engine.Task
	session      engine.Session
	children     []engine.Task
	effectiveRef string
	childrenDone bool
}

// taskGroup is one session's task entries for the grouped task-centric lists.
type taskGroup struct {
	session engine.Session
	entries []taskEntry
}

// groupEntries buckets running (running=true) or finished tasks by session for
// the grouped task-centric view: entries within a group are newest-first
// (StartedAt desc for running, EndedAt desc for finished) and the groups are
// ordered by their freshest task. The view draws a header row per group.
func groupEntries(state engine.State, running bool) []taskGroup {
	bySession := make(map[string]*taskGroup)
	var order []string
	for _, sess := range state.Sessions {
		// Fold workflow-subagent children out of the top-level list; the cursor
		// then indexes only top-level cards (children ride on their workflow).
		b := nest.Session(sess.Tasks)
		for _, t := range b.TopLevel {
			if (t.Status == engine.TaskRunning) != running {
				continue
			}
			g := bySession[sess.ID]
			if g == nil {
				g = &taskGroup{session: sess}
				bySession[sess.ID] = g
				order = append(order, sess.ID)
			}
			e := taskEntry{task: t, session: sess}
			if t.Type == event.TaskWorkflow {
				e.children = b.Children[t.ID]
				e.effectiveRef = b.EffectiveRef[t.ID]
				e.childrenDone = b.ChildrenDone[t.ID]
			}
			g.entries = append(g.entries, e)
		}
	}
	groups := make([]taskGroup, 0, len(order))
	for _, id := range order {
		groups = append(groups, *bySession[id])
	}
	for i := range groups {
		es := groups[i].entries
		sort.SliceStable(es, func(a, b int) bool {
			if running {
				return es[a].task.StartedAt.After(es[b].task.StartedAt)
			}
			return es[a].task.EndedAt.After(es[b].task.EndedAt)
		})
	}
	sort.SliceStable(groups, func(a, b int) bool {
		return groupFreshest(groups[a], running).After(groupFreshest(groups[b], running))
	})
	return groups
}

// groupFreshest is a group's newest task timestamp (StartedAt for running,
// EndedAt for finished) — the key groups are ordered by.
func groupFreshest(g taskGroup, running bool) time.Time {
	var mx time.Time
	for _, e := range g.entries {
		ts := e.task.EndedAt
		if running {
			ts = e.task.StartedAt
		}
		if ts.After(mx) {
			mx = ts
		}
	}
	return mx
}

func flattenGroups(groups []taskGroup) []taskEntry {
	var out []taskEntry
	for _, g := range groups {
		out = append(out, g.entries...)
	}
	return out
}

// runningEntries flattens every running task in grouped display order — the
// cursor indexes this slice, so it matches the rows the view draws (headers
// aside).
func runningEntries(state engine.State) []taskEntry {
	return flattenGroups(groupEntries(state, true))
}

// finishedEntries flattens every non-running task in grouped display order.
func finishedEntries(state engine.State) []taskEntry {
	return flattenGroups(groupEntries(state, false))
}

// Model is the pure bubbletea model for the TUI. Every state transition lives
// in Update; View performs no mutation. This is seam S6.
type Model struct {
	state engine.State

	mode viewMode // default view vs the old (v1) session/task browser
	list taskList // active list while mode == viewTaskCentric

	runningCursor  int
	finishedCursor int

	// expanded holds the workflow task ids whose folded child rows are shown;
	// Enter toggles the selected workflow card (task-centric view).
	expanded map[string]bool

	// Old (v1) session/task browser state — reachable via the "s" key.
	selectedSession int
	selectedTask    int
	focus           focusArea

	width  int
	height int
	status string
}

// NewModel returns an empty model ready to receive StateMsg updates.
func NewModel() Model {
	return Model{focus: focusSessions, expanded: map[string]bool{}}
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
	case "tab":
		m.status = ""
		if m.mode == viewTaskCentric {
			if m.list == listRunning {
				m.list = listFinished
			} else {
				m.list = listRunning
			}
		}
		return m, nil
	case "enter":
		m.status = ""
		if m.mode == viewSessions {
			if m.focus == focusSessions {
				m.focus = focusTasks
			} else {
				m.focus = focusSessions
			}
			return m, nil
		}
		// Task-centric: Enter folds/unfolds the selected workflow card.
		if task, ok := m.currentTask(); ok && task.Type == event.TaskWorkflow {
			if m.expanded[task.ID] {
				delete(m.expanded, task.ID)
			} else {
				m.expanded[task.ID] = true
			}
		}
		return m, nil
	case "s":
		m.status = ""
		if m.mode == viewTaskCentric {
			m.mode = viewSessions
		} else {
			m.mode = viewTaskCentric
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

// moveSelection moves the cursor within the active list/column, clamping to
// the valid range.
func (m Model) moveSelection(delta int) Model {
	if m.mode == viewTaskCentric {
		return m.moveTaskCentricSelection(delta)
	}
	if m.focus == focusSessions {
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

func (m Model) moveTaskCentricSelection(delta int) Model {
	if m.list == listRunning {
		items := runningEntries(m.state)
		if len(items) == 0 {
			return m
		}
		m.runningCursor = clamp(m.runningCursor+delta, 0, len(items)-1)
		return m
	}
	items := finishedEntries(m.state)
	if len(items) == 0 {
		return m
	}
	m.finishedCursor = clamp(m.finishedCursor+delta, 0, len(items)-1)
	return m
}

// clampSelection keeps every cursor (task-centric and old-view) valid after
// the session list changes. Both sets are clamped unconditionally so a
// cursor's position survives switching away from and back to its view.
func (m Model) clampSelection() Model {
	if running := runningEntries(m.state); len(running) == 0 {
		m.runningCursor = 0
	} else {
		m.runningCursor = clamp(m.runningCursor, 0, len(running)-1)
	}
	if finished := finishedEntries(m.state); len(finished) == 0 {
		m.finishedCursor = 0
	} else {
		m.finishedCursor = clamp(m.finishedCursor, 0, len(finished)-1)
	}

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

// currentTask returns the task under the cursor of whichever view/list is
// currently active.
func (m Model) currentTask() (engine.Task, bool) {
	if m.mode == viewTaskCentric {
		var items []taskEntry
		idx := m.runningCursor
		if m.list == listRunning {
			items = runningEntries(m.state)
		} else {
			items = finishedEntries(m.state)
			idx = m.finishedCursor
		}
		if idx < 0 || idx >= len(items) {
			return engine.Task{}, false
		}
		return items[idx].task, true
	}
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

// Run starts the TUI, wiring the store tailer and the state engine to the
// bubbletea program. It blocks until the user quits or ctx is cancelled. Wall
// clock stays in this outer shell (time.Now); the model and engine never call
// it themselves.
func Run(ctx context.Context, st *store.Store) error {
	tailer, err := st.Tail(ctx)
	if err != nil {
		return fmt.Errorf("tail spool: %w", err)
	}
	p := tea.NewProgram(NewModel(), tea.WithContext(ctx))
	go func() {
		eng := engine.New()
		// Periodic recompute so time-derived transitions (idle >5m, stale >10m)
		// surface on quiet sessions even when no new spool events arrive. Both
		// the event and tick paths re-derive through the same eng.State so the
		// engine is only ever touched from this one goroutine.
		ticker := time.NewTicker(recomputeInterval)
		defer ticker.Stop()
		events := tailer.Events()
		for {
			select {
			case e, ok := <-events:
				if !ok {
					return
				}
				eng.Apply(e)
				p.Send(StateMsg{State: eng.State(time.Now())})
			case <-ticker.C:
				p.Send(StateMsg{State: eng.State(time.Now())})
			}
		}
	}()
	if _, err := p.Run(); err != nil && !errors.Is(err, tea.ErrProgramKilled) {
		return fmt.Errorf("run tui: %w", err)
	}
	return nil
}
