package claudecode

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/source"
)

// Compile-time check: *TranscriptSource satisfies source.Source.
var _ source.Source = (*TranscriptSource)(nil)

// TranscriptSource reads Claude Code transcript JSONL files as a secondary,
// best-effort source: it discovers sessions and enriches titles/models.
// Synthetic events it produces are never written back to the spool.
type TranscriptSource struct {
	ProjectsDir string // default resolved to ~/.claude/projects in Events

	skipped int64 // atomic: transcript files skipped due to parse/read errors
}

// Skipped reports how many transcript files were skipped during the last scan.
func (t *TranscriptSource) Skipped() int64 {
	return atomic.LoadInt64(&t.skipped)
}

// transcriptLine is the subset of a transcript JSONL record ccmon reads.
// Unknown fields are ignored.
type transcriptLine struct {
	Type      string        `json:"type"`
	SessionID string        `json:"sessionId"`
	CWD       string        `json:"cwd"`
	Timestamp string        `json:"timestamp"`
	Message   transcriptMsg `json:"message"`
}

type transcriptMsg struct {
	Model   string          `json:"model"`
	Content json.RawMessage `json:"content"`
}

// Events implements source.Source: it scans <ProjectsDir>/*/*.jsonl and emits
// synthetic events on the returned channel. When ProjectsDir is empty it
// defaults to ~/.claude/projects. The channel closes when scanning finishes
// or ctx is cancelled.
func (t *TranscriptSource) Events(ctx context.Context) (<-chan event.Event, error) {
	dir := t.ProjectsDir
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("resolve home dir: %w", err)
		}
		dir = filepath.Join(home, ".claude", "projects")
	}
	matches, err := filepath.Glob(filepath.Join(dir, "*", "*.jsonl"))
	if err != nil {
		return nil, fmt.Errorf("glob transcripts: %w", err)
	}
	sort.Strings(matches)

	out := make(chan event.Event)
	go func() {
		defer close(out)
		for _, path := range matches {
			evs, perr := parseTranscriptFile(path)
			if perr != nil {
				atomic.AddInt64(&t.skipped, 1)
				continue
			}
			for _, e := range evs {
				select {
				case out <- e:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out, nil
}

// parseTranscriptFile reads one transcript file and returns its synthetic
// events. It returns an error when no session can be identified.
func parseTranscriptFile(path string) ([]event.Event, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read transcript %s: %w", path, err)
	}

	var (
		sessionID   string
		project     string
		model       string
		firstPrompt string
		startTS     time.Time
		lastTS      time.Time
		haveStart   bool
	)

	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024) // tolerate large tool_result lines
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var rec transcriptLine
		if err := json.Unmarshal(line, &rec); err != nil {
			continue // tolerate a single corrupt/partial line; keep scanning
		}
		if sessionID == "" && rec.SessionID != "" {
			sessionID = rec.SessionID
		}
		if project == "" && rec.CWD != "" {
			project = rec.CWD
		}
		if ts, ok := parseTS(rec.Timestamp); ok {
			if !haveStart {
				startTS = ts
				haveStart = true
			}
			lastTS = ts
		}
		if rec.Type == "assistant" && model == "" {
			model = rec.Message.Model
		}
		if rec.Type == "user" && firstPrompt == "" {
			if txt := userText(rec.Message.Content); txt != "" {
				firstPrompt = txt
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("scan transcript %s: %w", path, err)
	}
	if sessionID == "" || !haveStart {
		return nil, fmt.Errorf("transcript %s: no identifiable session", path)
	}

	sessRaw, err := json.Marshal(map[string]string{"source": "transcript", "model": model})
	if err != nil {
		return nil, fmt.Errorf("marshal session raw: %w", err)
	}
	evs := []event.Event{{
		V:         1,
		TS:        startTS,
		Harness:   Harness,
		SessionID: sessionID,
		Project:   project,
		Kind:      event.KindSessionStarted,
		Raw:       sessRaw,
	}}
	if firstPrompt != "" {
		promptRaw, err := json.Marshal(map[string]string{"prompt": firstPrompt})
		if err != nil {
			return nil, fmt.Errorf("marshal prompt raw: %w", err)
		}
		evs = append(evs, event.Event{
			V:         1,
			TS:        lastTS, // recency -> drives engine LastActivity
			Harness:   Harness,
			SessionID: sessionID,
			Project:   project,
			Kind:      event.KindPromptSubmitted,
			Raw:       promptRaw,
		})
	}
	return evs, nil
}

// userText extracts plain text from a transcript user message's content,
// which may be a JSON string or an array of content blocks. Tool-result
// arrays (no "text" block) yield an empty string.
func userText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &blocks); err == nil {
		var b strings.Builder
		for _, blk := range blocks {
			if blk.Type == "text" && blk.Text != "" {
				if b.Len() > 0 {
					b.WriteByte(' ')
				}
				b.WriteString(blk.Text)
			}
		}
		return strings.TrimSpace(b.String())
	}
	return ""
}

// parseTS parses an RFC3339 transcript timestamp into UTC.
func parseTS(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	ts, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, false
	}
	return ts.UTC(), true
}
