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
// synthetic events on the returned channel. The channel closes when scanning
// finishes or ctx is cancelled.
func (t *TranscriptSource) Events(ctx context.Context) (<-chan event.Event, error) {
	matches, err := filepath.Glob(filepath.Join(t.ProjectsDir, "*", "*.jsonl"))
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
		sessionID string
		project   string
		model     string
		startTS   time.Time
		haveStart bool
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
			return nil, fmt.Errorf("transcript %s: %w", path, err)
		}
		if sessionID == "" && rec.SessionID != "" {
			sessionID = rec.SessionID
		}
		if project == "" && rec.CWD != "" {
			project = rec.CWD
		}
		if ts, ok := parseTS(rec.Timestamp); ok && !haveStart {
			startTS = ts
			haveStart = true
		}
		if rec.Type == "assistant" && model == "" {
			model = rec.Message.Model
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
	return []event.Event{{
		V:         1,
		TS:        startTS,
		Harness:   Harness,
		SessionID: sessionID,
		Project:   project,
		Kind:      event.KindSessionStarted,
		Raw:       sessRaw,
	}}, nil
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
