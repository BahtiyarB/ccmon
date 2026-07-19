// Package nest groups workflow-subagent tasks under their parent Workflow task
// for presentation. It is a pure helper over already-derived engine state: the
// engine's event reduction is never touched. Both the HTTP API (which feeds the
// web panel) and the TUI call Session, so the two surfaces nest identically.
//
// Field facts it relies on (2026-07-17 live test): a workflow-subagent's
// output_ref is "...\workflows\wf_<id>\agent-<aid>.jsonl", so the agent file's
// parent directory is the workflow run directory — the deterministic parent
// key. The parent Workflow task's output_ref (when the PostToolUse hook fired)
// is that same wf_<id> directory; when the hook did not fire (e.g. a -p session
// ending early) the workflow task has an empty output_ref and engine status
// "stopped", and the directory is inherited from its children instead.
package nest

import (
	"path/filepath"
	"runtime"
	"strings"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
)

// Binding is the nesting of one session's tasks.
type Binding struct {
	// TopLevel holds the tasks that remain as top-level cards — workflows,
	// unbound subagents, shell and todo tasks — in the input order.
	TopLevel []engine.Task
	// Children maps a workflow task ID to its folded subagent children, in the
	// input order.
	Children map[string][]engine.Task
	// EffectiveRef maps a workflow task ID to the transcript directory its agent
	// breakdown is read from: its own output_ref, or the wf_<id> directory
	// inherited from its children when its own output_ref is empty.
	EffectiveRef map[string]string
	// ChildrenDone maps a workflow task ID to true when it has children and none
	// of them is still running. It drives the "(çocuklar tamam)" display suffix
	// on an engine-"stopped" workflow; the engine status itself is never rewritten.
	ChildrenDone map[string]bool
}

// Session computes the Binding for one session's tasks. A subagent folds into a
// workflow when the parent directory of its output_ref equals that workflow's
// output_ref, or — for the output_ref-less (early-ended) workflow — when its
// output_ref sits in a wf_<id> directory and the session has exactly one
// workflow. Directory comparison is filepath-cleaned and, on Windows,
// case-insensitive (transcript paths are Windows-style). Subagents that match
// nothing stay top-level.
func Session(tasks []engine.Task) Binding {
	b := Binding{
		Children:     map[string][]engine.Task{},
		EffectiveRef: map[string]string{},
		ChildrenDone: map[string]bool{},
	}

	var workflows []engine.Task
	byRef := map[string]string{} // normalized workflow output_ref -> workflow ID
	for _, t := range tasks {
		if t.Type == event.TaskWorkflow {
			workflows = append(workflows, t)
			if t.OutputRef != "" {
				byRef[normDir(t.OutputRef)] = t.ID
			}
		}
	}

	bound := map[string]string{} // subagent ID -> parent workflow ID
	for _, t := range tasks {
		if t.Type != event.TaskSubagent || t.OutputRef == "" {
			continue
		}
		parent := filepath.Dir(t.OutputRef)
		if wid, ok := byRef[normDir(parent)]; ok {
			bound[t.ID] = wid
			continue
		}
		// The output_ref-less workflow leaves no ref to match directly; bind its
		// wf_<id> children when it is the session's only workflow.
		if len(workflows) == 1 && isWorkflowDir(parent) {
			bound[t.ID] = workflows[0].ID
		}
	}

	for _, t := range tasks {
		if pid, ok := bound[t.ID]; ok {
			b.Children[pid] = append(b.Children[pid], t)
			continue
		}
		b.TopLevel = append(b.TopLevel, t)
	}

	for _, w := range workflows {
		kids := b.Children[w.ID]
		ref := w.OutputRef
		if ref == "" && len(kids) > 0 {
			ref = filepath.Dir(kids[0].OutputRef) // the shared wf_<id> directory
		}
		if ref != "" {
			b.EffectiveRef[w.ID] = ref
		}
		if len(kids) > 0 {
			done := true
			for _, k := range kids {
				if k.Status == engine.TaskRunning {
					done = false
					break
				}
			}
			b.ChildrenDone[w.ID] = done
		}
	}
	return b
}

// foldPath lowercases s on Windows, where transcript paths are
// case-insensitive, and leaves it unchanged on case-sensitive filesystems.
// normDir and isWorkflowDir share it so a path's case sensitivity is judged the
// same way whether comparing two full directories or testing the wf_<id>
// segment — a directory that does not match as a parent must not spuriously
// match as a workflow dir, and vice versa.
func foldPath(s string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(s)
	}
	return s
}

// normDir cleans a directory path and folds its case (Windows only) so
// transcript paths that differ only in case still compare equal.
func normDir(p string) string {
	return foldPath(filepath.Clean(p))
}

// isWorkflowDir reports whether dir's final segment is a workflow run directory
// (wf_<id>). The segment is case-folded exactly as normDir folds full paths
// (Windows only), so the "wf_" test uses the same case sensitivity that binds a
// child to its parent directory.
func isWorkflowDir(dir string) bool {
	return strings.HasPrefix(foldPath(filepath.Base(dir)), "wf_")
}
