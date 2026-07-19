package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/nest"
)

// taskMeta is the JSON body for GET /api/tasks/{id}/meta. tokens/tool_uses are
// null whenever they cannot be derived (missing/non-jsonl output_ref,
// unreadable or corrupt file) — the endpoint never surfaces an error for a bad
// transcript. The agents/agent_rows/truncated fields appear only when
// output_ref is a workflow transcript directory (a subagent's single .jsonl
// file omits them).
type taskMeta struct {
	Tokens *int `json:"tokens"`
	// Name and LastActivityUnix are derived only for a single subagent file
	// output_ref (a directory's per-agent breakdown carries names in
	// agent_rows instead): Name is the first user prompt (sanitized, ≤48
	// runes), LastActivityUnix the max transcript-line timestamp (Unix
	// seconds). Both are null-graceful — nil when the file has no user line /
	// no timestamps.
	Name             *string    `json:"name,omitempty"`
	LastActivityUnix *int64     `json:"last_activity_unix,omitempty"`
	ToolUses         *int       `json:"tool_uses"`
	Agents           *int       `json:"agents,omitempty"`
	AgentRows        []agentRow `json:"agent_rows,omitempty"`
	Truncated        bool       `json:"truncated,omitempty"`
}

// agentRow is one workflow subagent's usage summary inside a workflow
// transcript directory. There are no display names on disk, so Name is derived
// from the agent's first user prompt (falling back to the short id from the
// filename); Seconds is the span between the agent's first and last timestamped
// lines — together the Desktop-style tokens · tools · time triple.
type agentRow struct {
	Name     string `json:"name"`
	Tokens   int    `json:"tokens"`
	ToolUses int    `json:"tool_uses"`
	Seconds  int    `json:"seconds"`
}

// maxAgentRows caps agent_rows; a workflow with more agents still reports the
// correct agents count and totals, but agent_rows is truncated with
// truncated:true so the client can note the elision.
const maxAgentRows = 200

// metaCacheEntry pairs a computed taskMeta with the file mtime it was derived
// from, so a later request against an unchanged file skips re-parsing.
type metaCacheEntry struct {
	mtime time.Time
	meta  taskMeta
}

// transcriptMetaLine is the subset of a transcript JSONL record needed to
// derive usage/tool_use counts and (for workflow agent files) the record type,
// timestamp, and first user prompt. Unknown fields are ignored.
type transcriptMetaLine struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Message   struct {
		Usage *struct {
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

func (s *Server) handleTaskMeta(w http.ResponseWriter, r *http.Request) {
	task, sess, found := findTaskSession(s.computeState(s.now()), r.PathValue("id"))
	if !found {
		http.NotFound(w, r)
		return
	}
	ref := task.OutputRef
	// An early-ended workflow carries no output_ref of its own; its agent
	// breakdown lives in the wf_<id> directory inherited from its children.
	if task.Type == event.TaskWorkflow && ref == "" {
		if eff, ok := nest.Session(sess.Tasks).EffectiveRef[task.ID]; ok {
			ref = eff
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(s.taskMeta(ref))
}

// taskMeta resolves the meta for outputRef, serving from the in-memory cache
// when the path's mtime has not changed since the cached computation. A
// directory output_ref is treated as a workflow transcript dir; a .jsonl file
// as a single subagent transcript; anything else yields empty meta. The cache
// key is the path and the invalidation signal is its mtime — for a directory
// that is the dir mtime (bumped when agent files are added/removed), which is
// the workflow-run completion signal the endpoint cares about.
func (s *Server) taskMeta(outputRef string) taskMeta {
	if outputRef == "" {
		return taskMeta{}
	}
	info, err := os.Stat(outputRef)
	if err != nil {
		return taskMeta{}
	}
	if !info.IsDir() && !strings.HasSuffix(outputRef, ".jsonl") {
		return taskMeta{}
	}
	mtime := info.ModTime()

	s.metaMu.Lock()
	if cached, ok := s.metaCache[outputRef]; ok && cached.mtime.Equal(mtime) {
		s.metaMu.Unlock()
		return cached.meta
	}
	s.metaMu.Unlock()

	var meta taskMeta
	if info.IsDir() {
		meta = computeDirMeta(outputRef)
	} else {
		meta = computeTaskMeta(outputRef)
	}

	s.metaMu.Lock()
	s.metaCache[outputRef] = metaCacheEntry{mtime: mtime, meta: meta}
	s.metaMu.Unlock()
	return meta
}

// computeDirMeta summarizes a workflow transcript directory. Agents are its
// agent-<id>.jsonl files (the sibling agent-<id>.meta.json and journal.jsonl
// carry no usage and are skipped); a corrupt/empty agent file is skipped and
// not counted. tokens/tool_uses are the grand totals across all agents;
// agent_rows carries the per-agent breakdown (capped at maxAgentRows). Empty
// meta (both null) is returned when the directory holds no usable agent file.
func computeDirMeta(dir string) taskMeta {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return taskMeta{}
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		n := e.Name()
		if strings.HasPrefix(n, "agent-") && strings.HasSuffix(n, ".jsonl") {
			names = append(names, n)
		}
	}
	sort.Strings(names)

	tokens, toolUses, agents := 0, 0, 0
	rows := make([]agentRow, 0, len(names))
	for _, n := range names {
		row, ok := parseAgentFile(filepath.Join(dir, n), agentShortID(n))
		if !ok {
			continue
		}
		agents++
		tokens += row.Tokens
		toolUses += row.ToolUses
		if len(rows) < maxAgentRows {
			rows = append(rows, row)
		}
	}
	if agents == 0 {
		return taskMeta{}
	}
	meta := taskMeta{Tokens: &tokens, ToolUses: &toolUses, Agents: &agents, AgentRows: rows}
	if agents > len(rows) {
		meta.Truncated = true
	}
	return meta
}

// parseAgentFile streams one agent-<id>.jsonl transcript, summing
// usage.output_tokens and tool_use blocks, deriving the row name from the
// first user prompt, and measuring the span between the first and last
// timestamped lines. ok=false when no line parses (corrupt/empty).
func parseAgentFile(path, shortID string) (agentRow, bool) {
	f, err := os.Open(path)
	if err != nil {
		return agentRow{}, false
	}
	defer f.Close()

	validLines := 0
	tokens, toolUses := 0, 0
	var firstTS, lastTS time.Time
	haveTS := false
	name := ""

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var rec transcriptMetaLine
		if err := json.Unmarshal(line, &rec); err != nil {
			continue
		}
		validLines++
		if rec.Message.Usage != nil {
			tokens += rec.Message.Usage.OutputTokens
		}
		toolUses += countToolUseBlocks(rec.Message.Content)
		if ts, err := time.Parse(time.RFC3339, rec.Timestamp); err == nil {
			if !haveTS {
				firstTS = ts
				haveTS = true
			}
			lastTS = ts
		}
		if name == "" && rec.Type == "user" {
			if txt := firstUserText(rec.Message.Content); txt != "" {
				name = sanitizeAgentName(txt)
			}
		}
	}
	if validLines == 0 {
		return agentRow{}, false
	}
	if name == "" {
		name = shortID
	}
	seconds := 0
	if haveTS && lastTS.After(firstTS) {
		seconds = int(lastTS.Sub(firstTS).Seconds())
	}
	return agentRow{Name: name, Tokens: tokens, ToolUses: toolUses, Seconds: seconds}, true
}

// agentShortID turns "agent-9f65917d.jsonl" into "9f65917d" for use as a row
// name fallback when the transcript carries no user prompt.
func agentShortID(filename string) string {
	return strings.TrimPrefix(strings.TrimSuffix(filename, ".jsonl"), "agent-")
}

// firstUserText extracts the prompt text from a user record's content, which
// is either a bare string or an array of blocks with "text" fields.
func firstUserText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var blocks []struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &blocks); err == nil {
		for _, b := range blocks {
			if b.Text != "" {
				return b.Text
			}
		}
	}
	return ""
}

// agentTagRe strips tag-like tokens from a derived agent name (mirrors the web
// panel's sanitizeTitle so system-generated prompts don't leak markup).
var agentTagRe = regexp.MustCompile(`<[^>]*>?`)

// sanitizeAgentName cleans a derived agent name for display and clamps it to 48
// runes (a compact Desktop-style row label).
func sanitizeAgentName(s string) string {
	s = agentTagRe.ReplaceAllString(s, " ")
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > 48 {
		return string(r[:48])
	}
	return s
}

// computeTaskMeta parses a subagent transcript file, summing message.usage
// output_tokens and counting tool_use content blocks. The file is streamed
// line-by-line (not read fully into memory) so multi-MB subagent transcripts
// don't balloon resident memory. Individual malformed lines are skipped
// (mirrors the tolerance in internal/source/claudecode.parseTranscriptFile);
// if no line parses at all, the file is treated as corrupt/non-jsonl and both
// fields stay nil. If the scanner errors out partway (e.g. bufio.ErrTooLong
// on an oversized line), the counts accumulated from lines read so far are
// returned rather than discarded — partial data beats nulls.
func computeTaskMeta(path string) taskMeta {
	f, err := os.Open(path)
	if err != nil {
		return taskMeta{}
	}
	defer f.Close()

	validLines := 0
	tokens := 0
	toolUses := 0
	name := ""
	var lastTS time.Time
	haveTS := false

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var rec transcriptMetaLine
		if err := json.Unmarshal(line, &rec); err != nil {
			continue // tolerate a single corrupt/partial line; keep scanning
		}
		validLines++
		if rec.Message.Usage != nil {
			tokens += rec.Message.Usage.OutputTokens
		}
		toolUses += countToolUseBlocks(rec.Message.Content)
		if ts, err := time.Parse(time.RFC3339, rec.Timestamp); err == nil {
			if !haveTS || ts.After(lastTS) {
				lastTS = ts
			}
			haveTS = true
		}
		if name == "" && rec.Type == "user" {
			if txt := firstUserText(rec.Message.Content); txt != "" {
				name = sanitizeAgentName(txt)
			}
		}
	}
	if validLines == 0 {
		return taskMeta{}
	}
	meta := taskMeta{Tokens: &tokens, ToolUses: &toolUses}
	if name != "" {
		meta.Name = &name
	}
	if haveTS {
		u := lastTS.Unix()
		meta.LastActivityUnix = &u
	}
	return meta
}

// countToolUseBlocks counts content blocks of type "tool_use" in a message's
// content array. A string content (no blocks) yields 0.
func countToolUseBlocks(raw json.RawMessage) int {
	if len(raw) == 0 {
		return 0
	}
	var blocks []struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return 0
	}
	n := 0
	for _, b := range blocks {
		if b.Type == "tool_use" {
			n++
		}
	}
	return n
}
