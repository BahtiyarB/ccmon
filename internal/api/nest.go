package api

import (
	"time"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/nest"
)

// nestedState is the workflow-folded view of engine.State served to the web
// panel: subagent tasks that belong to a workflow are removed from their
// session's top-level task list and carried on the parent workflow task
// instead. It is a presentation reshaping only — the engine's derivation is
// untouched (the nesting is computed by internal/nest).
type nestedState struct {
	Sessions    []nestedSession `json:"sessions"`
	GeneratedAt time.Time       `json:"generated_at"`
}

// nestedSession embeds engine.Session but overrides Tasks with the folded
// nestedTask list (the shallower field wins in encoding/json, so the embedded
// Tasks is suppressed).
type nestedSession struct {
	engine.Session
	Tasks []nestedTask `json:"tasks"`
}

// nestedTask embeds engine.Task (keeping every existing field and JSON name)
// and adds workflow-only, additive fields: the folded subagent children and a
// "(çocuklar tamam)" flag. For a workflow whose PostToolUse hook never fired,
// the embedded OutputRef is rewritten to the directory inherited from its
// children so the agent breakdown resolves.
type nestedTask struct {
	engine.Task
	Children     []engine.Task `json:"children,omitempty"`
	ChildrenDone bool          `json:"children_done,omitempty"`
}

// nestState folds each session's tasks, moving bound subagents under their
// workflow parent and setting the workflow's effective output_ref.
func nestState(st engine.State) nestedState {
	out := nestedState{
		GeneratedAt: st.GeneratedAt,
		Sessions:    make([]nestedSession, 0, len(st.Sessions)),
	}
	for _, sess := range st.Sessions {
		b := nest.Session(sess.Tasks)
		ns := nestedSession{Session: sess, Tasks: make([]nestedTask, 0, len(b.TopLevel))}
		for _, t := range b.TopLevel {
			nt := nestedTask{Task: t}
			if t.Type == event.TaskWorkflow {
				nt.Children = b.Children[t.ID]
				nt.ChildrenDone = b.ChildrenDone[t.ID]
				if ref, ok := b.EffectiveRef[t.ID]; ok {
					nt.Task.OutputRef = ref
				}
			}
			ns.Tasks = append(ns.Tasks, nt)
		}
		out.Sessions = append(out.Sessions, ns)
	}
	return out
}
