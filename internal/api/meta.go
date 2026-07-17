package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"
)

// taskMeta is the JSON body for GET /api/tasks/{id}/meta. Fields are null
// whenever they cannot be derived (missing/non-jsonl output_ref, unreadable
// or corrupt file) — the endpoint never surfaces an error for a bad transcript.
type taskMeta struct {
	Tokens   *int `json:"tokens"`
	ToolUses *int `json:"tool_uses"`
}

// metaCacheEntry pairs a computed taskMeta with the file mtime it was derived
// from, so a later request against an unchanged file skips re-parsing.
type metaCacheEntry struct {
	mtime time.Time
	meta  taskMeta
}

// transcriptMetaLine is the subset of a transcript JSONL record needed to
// derive usage/tool_use counts. Unknown fields are ignored.
type transcriptMetaLine struct {
	Message struct {
		Usage *struct {
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

func (s *Server) handleTaskMeta(w http.ResponseWriter, r *http.Request) {
	task, found := findTask(s.computeState(s.now()), r.PathValue("id"))
	if !found {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.taskMeta(task.OutputRef))
}

// taskMeta resolves the meta for outputRef, serving from the in-memory cache
// when the file's mtime has not changed since the cached computation.
func (s *Server) taskMeta(outputRef string) taskMeta {
	if outputRef == "" || !strings.HasSuffix(outputRef, ".jsonl") {
		return taskMeta{}
	}
	info, err := os.Stat(outputRef)
	if err != nil {
		return taskMeta{}
	}
	mtime := info.ModTime()

	s.metaMu.Lock()
	if cached, ok := s.metaCache[outputRef]; ok && cached.mtime.Equal(mtime) {
		s.metaMu.Unlock()
		return cached.meta
	}
	s.metaMu.Unlock()

	meta := computeTaskMeta(outputRef)

	s.metaMu.Lock()
	s.metaCache[outputRef] = metaCacheEntry{mtime: mtime, meta: meta}
	s.metaMu.Unlock()
	return meta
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
	}
	if validLines == 0 {
		return taskMeta{}
	}
	return taskMeta{Tokens: &tokens, ToolUses: &toolUses}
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
