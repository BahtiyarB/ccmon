// Package store implements ccmon's append-only JSONL event spool: one file per
// UTC day, cross-process-safe appends, corruption-tolerant reads, live tailing
// (tailer.go) and retention pruning.
package store

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
)

// Store is a spool rooted at Dir (the …/events directory).
type Store struct{ Dir string }

// New returns a Store rooted at dir.
func New(dir string) *Store { return &Store{Dir: dir} }

// Append writes e as a single JSONL line to the day file named after e.TS (UTC),
// e.g. "2026-07-17.jsonl". The line plus its terminating newline are written in
// one Write on an O_APPEND handle, which is atomic across processes on Windows
// (FILE_APPEND_DATA) and POSIX for small records.
func (s *Store) Append(e event.Event) error {
	line, err := event.Marshal(e)
	if err != nil {
		return fmt.Errorf("marshal event: %w", err)
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return fmt.Errorf("create events dir: %w", err)
	}
	name := e.TS.UTC().Format("2006-01-02") + ".jsonl"
	f, err := os.OpenFile(filepath.Join(s.Dir, name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open spool file: %w", err)
	}
	defer f.Close()
	rec := make([]byte, 0, len(line)+1)
	rec = append(rec, line...)
	rec = append(rec, '\n')
	if _, err := f.Write(rec); err != nil {
		return fmt.Errorf("append event: %w", err)
	}
	return nil
}

// ReadAll reads every day file in filename (chronological) order and returns the
// decoded events. Corrupt (unparseable) non-empty lines are skipped and counted
// in skipped rather than failing the whole read.
//
// Torn-line semantics: ReadAll is a point-in-time snapshot, so a trailing
// partial line (a record still being appended, no terminating newline yet) is
// treated like any other unparseable line — it is SKIPPED and counted. This
// differs from the live Tailer, which HOLDS BACK a trailing partial line until
// its newline arrives (see tailer.go drainFile).
func (s *Store) ReadAll() (events []event.Event, skipped int, err error) {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, 0, nil
		}
		return nil, 0, fmt.Errorf("read events dir: %w", err)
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
		data, rerr := os.ReadFile(filepath.Join(s.Dir, name))
		if rerr != nil {
			return events, skipped, fmt.Errorf("read spool file %s: %w", name, rerr)
		}
		for _, line := range bytes.Split(data, []byte{'\n'}) {
			line = bytes.TrimRight(line, "\r")
			if len(bytes.TrimSpace(line)) == 0 {
				continue
			}
			ev, uerr := event.Unmarshal(line)
			if uerr != nil {
				skipped++
				continue
			}
			events = append(events, ev)
		}
	}
	return events, skipped, nil
}

// Prune removes day files whose date is strictly older than now-olderThan.
// Files whose name is not a YYYY-MM-DD date are left untouched. Day files are
// named from e.TS.UTC(), so now is normalized to UTC before deriving the cutoff
// to keep the comparison in the same calendar the filenames use.
func (s *Store) Prune(now time.Time, olderThan time.Duration) error {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read events dir: %w", err)
	}
	cutoff := now.UTC().Add(-olderThan)
	for _, en := range entries {
		if en.IsDir() || !strings.HasSuffix(en.Name(), ".jsonl") {
			continue
		}
		day, perr := time.Parse("2006-01-02", strings.TrimSuffix(en.Name(), ".jsonl"))
		if perr != nil {
			continue // not a dated spool file; leave it alone
		}
		if day.Before(cutoff) {
			if rerr := os.Remove(filepath.Join(s.Dir, en.Name())); rerr != nil {
				return fmt.Errorf("remove stale spool file %s: %w", en.Name(), rerr)
			}
		}
	}
	return nil
}
