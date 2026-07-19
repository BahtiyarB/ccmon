package store

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/fsnotify/fsnotify"

	"github.com/BahtiyarB/ccmon/internal/event"
)

// Tailer replays the existing spool and then streams newly appended events
// discovered via fsnotify. A trailing partial line (no newline yet) is held back
// until its newline arrives.
type Tailer struct {
	events  chan event.Event
	skipped int64
	dir     string
	offsets map[string]int64 // day file -> bytes already consumed (run goroutine only)
}

// Events returns the live event channel; it is closed when ctx is cancelled.
func (t *Tailer) Events() <-chan event.Event { return t.events }

// Skipped returns the number of corrupt lines skipped so far, plus any drainFile
// read errors (open/seek/read failures on a day file), so a spool that cannot be
// read is visible through the same counter rather than failing silently.
func (t *Tailer) Skipped() int64 { return atomic.LoadInt64(&t.skipped) }

// Tail replays existing events then watches Dir for new ones. The watcher runs
// until ctx is cancelled, at which point the Events channel is closed.
func (s *Store) Tail(ctx context.Context) (*Tailer, error) {
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("create events dir: %w", err)
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, fmt.Errorf("create watcher: %w", err)
	}
	if err := w.Add(s.Dir); err != nil {
		w.Close()
		return nil, fmt.Errorf("watch events dir: %w", err)
	}
	t := &Tailer{
		events:  make(chan event.Event, 256),
		dir:     s.Dir,
		offsets: make(map[string]int64),
	}
	go t.run(ctx, w)
	return t, nil
}

func (t *Tailer) run(ctx context.Context, w *fsnotify.Watcher) {
	defer close(t.events)
	defer w.Close()

	t.replayAll(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-w.Events:
			if !ok {
				return
			}
			if !ev.Has(fsnotify.Create) && !ev.Has(fsnotify.Write) {
				continue
			}
			if !strings.HasSuffix(ev.Name, ".jsonl") {
				continue
			}
			if !t.drainFile(ctx, ev.Name) {
				return
			}
		case _, ok := <-w.Errors:
			if !ok {
				return
			}
			// ignore watcher errors; the watcher keeps working
		}
	}
}

func (t *Tailer) replayAll(ctx context.Context) {
	entries, err := os.ReadDir(t.dir)
	if err != nil {
		return
	}
	names := make([]string, 0, len(entries))
	for _, en := range entries {
		if en.IsDir() || !strings.HasSuffix(en.Name(), ".jsonl") {
			continue
		}
		names = append(names, en.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		if !t.drainFile(ctx, filepath.Join(t.dir, name)) {
			return
		}
	}
}

// drainFile reads complete lines appended to path since the last read and emits
// them. Returns false only if ctx was cancelled mid-send.
//
// Torn-line semantics: a trailing partial line (bytes after the last newline) is
// left unread and HELD BACK, so it is re-read once its newline arrives — unlike
// the snapshot ReadAll, which skips a torn trailing line. An open/seek/read
// failure on the file is counted in Skipped for visibility (see Skipped) rather
// than dropped silently.
func (t *Tailer) drainFile(ctx context.Context, path string) bool {
	name := filepath.Base(path)
	f, err := os.Open(path)
	if err != nil {
		atomic.AddInt64(&t.skipped, 1)
		return true
	}
	defer f.Close()
	off := t.offsets[name]
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		atomic.AddInt64(&t.skipped, 1)
		return true
	}
	data, err := io.ReadAll(f)
	if err != nil {
		atomic.AddInt64(&t.skipped, 1)
		return true
	}
	lastNL := bytes.LastIndexByte(data, '\n')
	if lastNL < 0 {
		return true // no complete line yet; keep offset, wait for newline
	}
	t.offsets[name] = off + int64(lastNL) + 1
	for _, line := range bytes.Split(data[:lastNL], []byte{'\n'}) {
		line = bytes.TrimRight(line, "\r")
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		ev, uerr := event.Unmarshal(line)
		if uerr != nil {
			atomic.AddInt64(&t.skipped, 1)
			continue
		}
		select {
		case <-ctx.Done():
			return false
		case t.events <- ev:
		}
	}
	return true
}
