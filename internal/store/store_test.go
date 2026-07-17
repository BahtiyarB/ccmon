package store_test

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/store"
)

// mkEvent builds a minimal valid event for store tests.
func mkEvent(ts time.Time, sid string, kind event.Kind) event.Event {
	return event.Event{
		V:         1,
		TS:        ts,
		Harness:   "claude-code",
		SessionID: sid,
		Kind:      kind,
	}
}

func TestAppendReadAllOrdersByDay(t *testing.T) {
	s := store.New(t.TempDir())
	day1 := time.Date(2026, 7, 16, 23, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 7, 17, 1, 0, 0, 0, time.UTC)
	// Append the later day first; ReadAll must still return day1 before day2
	// (filename order), proving chronological ordering across day files.
	if err := s.Append(mkEvent(day2, "s1", event.KindTurnEnded)); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(mkEvent(day1, "s1", event.KindSessionStarted)); err != nil {
		t.Fatal(err)
	}
	events, skipped, err := s.ReadAll()
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if skipped != 0 {
		t.Fatalf("skipped = %d, want 0", skipped)
	}
	if len(events) != 2 {
		t.Fatalf("len(events) = %d, want 2", len(events))
	}
	if events[0].Kind != event.KindSessionStarted || events[1].Kind != event.KindTurnEnded {
		t.Fatalf("ReadAll not ordered by day file: got %q then %q", events[0].Kind, events[1].Kind)
	}
}

func TestConcurrentAppendNoInterleaving(t *testing.T) {
	s := store.New(t.TempDir())
	base := time.Date(2026, 7, 17, 10, 0, 0, 0, time.UTC) // same day => one file => max contention
	const workers, perWorker = 4, 100
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				if err := s.Append(mkEvent(base, fmt.Sprintf("s%d", w), event.KindPromptSubmitted)); err != nil {
					t.Errorf("Append: %v", err)
					return
				}
			}
		}(w)
	}
	wg.Wait()

	events, skipped, err := s.ReadAll()
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if skipped != 0 {
		t.Fatalf("skipped = %d, want 0 (interleaved writes corrupted a line)", skipped)
	}
	if len(events) != workers*perWorker {
		t.Fatalf("len(events) = %d, want %d", len(events), workers*perWorker)
	}
}

func TestPruneRemovesOnlyOldFiles(t *testing.T) {
	dir := t.TempDir()
	s := store.New(dir)
	now := time.Date(2026, 7, 17, 0, 0, 0, 0, time.UTC) // midnight => cutoff is 2026-07-10 00:00
	files := map[string]bool{                           // name -> should still exist after prune
		"2026-07-17.jsonl": true,
		"2026-07-11.jsonl": true,
		"2026-07-10.jsonl": true,  // exactly 7 days old: kept (not strictly older)
		"2026-07-09.jsonl": false, // 8 days old: removed
		"2026-07-01.jsonl": false,
		"not-a-date.jsonl": true, // non-dated name: never touched
	}
	for name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Prune(now, 7*24*time.Hour); err != nil {
		t.Fatalf("Prune: %v", err)
	}
	for name, wantExist := range files {
		_, statErr := os.Stat(filepath.Join(dir, name))
		gotExist := statErr == nil
		if gotExist != wantExist {
			t.Errorf("%s: exists=%v, want exists=%v", name, gotExist, wantExist)
		}
	}
}
