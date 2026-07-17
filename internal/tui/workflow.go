package tui

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// wfSummary is a finished workflow's aggregate counts (agent files that parsed
// plus their total output tokens); ok is false for a ref that is not a usable
// workflow transcript directory.
type wfSummary struct {
	agents int
	tokens int
	ok     bool
}

type wfCacheEntry struct {
	mtime time.Time
	sum   wfSummary
}

// The View re-renders on every keypress/tick, so the per-directory summary is
// memoized by directory mtime (bumped when agent files are added/removed) to
// keep rendering cheap for large workflow runs. The api meta endpoint keeps
// its own richer cache; the TUI only needs agents + total tokens.
var (
	wfMu    sync.Mutex
	wfCache = map[string]wfCacheEntry{}
)

// workflowSuffix returns "N agents · X tokens" for a finished workflow whose
// (effective) transcript directory is dir, or "" when dir is empty, not a
// directory, or holds no parseable agent-<id>.jsonl files. The caller passes
// the binding's effective ref so an early-ended workflow that inherited its
// directory from its children still gets a summary.
func workflowSuffix(dir string) string {
	if dir == "" {
		return ""
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return ""
	}
	mtime := info.ModTime()

	wfMu.Lock()
	cached, ok := wfCache[dir]
	wfMu.Unlock()
	sum := cached.sum
	if !ok || !cached.mtime.Equal(mtime) {
		sum = readWorkflowSummary(dir)
		wfMu.Lock()
		wfCache[dir] = wfCacheEntry{mtime: mtime, sum: sum}
		wfMu.Unlock()
	}
	if !sum.ok {
		return ""
	}
	return fmt.Sprintf("%d agents · %s tokens", sum.agents, fmtTokens(sum.tokens))
}

// readWorkflowSummary counts agent-<id>.jsonl files with at least one valid
// line and sums their usage.output_tokens (the sibling agent-<id>.meta.json
// and journal.jsonl are not agents and are skipped, as is a corrupt file).
func readWorkflowSummary(dir string) wfSummary {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return wfSummary{}
	}
	agents, tokens := 0, 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		n := e.Name()
		if !strings.HasPrefix(n, "agent-") || !strings.HasSuffix(n, ".jsonl") {
			continue
		}
		tk, ok := readAgentTokens(filepath.Join(dir, n))
		if !ok {
			continue
		}
		agents++
		tokens += tk
	}
	if agents == 0 {
		return wfSummary{}
	}
	return wfSummary{agents: agents, tokens: tokens, ok: true}
}

func readAgentTokens(path string) (int, bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()

	valid, tokens := 0, 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var rec struct {
			Message struct {
				Usage *struct {
					OutputTokens int `json:"output_tokens"`
				} `json:"usage"`
			} `json:"message"`
		}
		if err := json.Unmarshal(line, &rec); err != nil {
			continue
		}
		valid++
		if rec.Message.Usage != nil {
			tokens += rec.Message.Usage.OutputTokens
		}
	}
	if valid == 0 {
		return 0, false
	}
	return tokens, true
}

// fmtTokens renders a token count compactly (e.g. 2200 -> "2.2k"), mirroring
// the web panel's fmtTokens.
func fmtTokens(n int) string {
	if n >= 1000 {
		s := strconv.FormatFloat(float64(n)/1000, 'f', 1, 64)
		s = strings.TrimSuffix(s, ".0")
		return s + "k"
	}
	return strconv.Itoa(n)
}
