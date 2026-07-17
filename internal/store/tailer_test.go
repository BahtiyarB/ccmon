package store_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/store"
)

// mustMarshal marshals e or fails the test.
func mustMarshal(t *testing.T, e event.Event) []byte {
	t.Helper()
	b, err := event.Marshal(e)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	return b
}

// readEvents reads exactly n events from ch or fails on timeout/close.
func readEvents(t *testing.T, ch <-chan event.Event, n int) []event.Event {
	t.Helper()
	out := make([]event.Event, 0, n)
	deadline := time.After(5 * time.Second)
	for len(out) < n {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("channel closed after %d events, want %d", len(out), n)
			}
			out = append(out, ev)
		case <-deadline:
			t.Fatalf("timeout: got %d events, want %d", len(out), n)
		}
	}
	return out
}

func TestTailReplaysThenStreams(t *testing.T) {
	s := store.New(t.TempDir())
	base := time.Date(2026, 7, 17, 9, 0, 0, 0, time.UTC)
	// two events written BEFORE Tail starts -> must be replayed
	if err := s.Append(mkEvent(base, "s1", event.KindSessionStarted)); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(mkEvent(base.Add(time.Second), "s1", event.KindPromptSubmitted)); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tl, err := s.Tail(ctx)
	if err != nil {
		t.Fatalf("Tail: %v", err)
	}

	got := readEvents(t, tl.Events(), 2)
	if got[0].Kind != event.KindSessionStarted || got[1].Kind != event.KindPromptSubmitted {
		t.Fatalf("replay order: got %q then %q", got[0].Kind, got[1].Kind)
	}

	// a third event appended WHILE tailing -> must stream live
	if err := s.Append(mkEvent(base.Add(2*time.Second), "s1", event.KindTurnEnded)); err != nil {
		t.Fatal(err)
	}
	live := readEvents(t, tl.Events(), 1)
	if live[0].Kind != event.KindTurnEnded {
		t.Fatalf("live event: got %q, want %q", live[0].Kind, event.KindTurnEnded)
	}
	if tl.Skipped() != 0 {
		t.Fatalf("Skipped = %d, want 0", tl.Skipped())
	}
}

func TestTailSkipsCorruptLine(t *testing.T) {
	dir := t.TempDir()
	valid1 := mustMarshal(t, mkEvent(time.Date(2026, 7, 17, 9, 0, 0, 0, time.UTC), "s1", event.KindSessionStarted))
	valid2 := mustMarshal(t, mkEvent(time.Date(2026, 7, 17, 9, 0, 1, 0, time.UTC), "s1", event.KindTurnEnded))
	var content []byte
	content = append(content, valid1...)
	content = append(content, '\n')
	content = append(content, []byte("{ this is not valid json\n")...)
	content = append(content, valid2...)
	content = append(content, '\n')
	if err := os.WriteFile(filepath.Join(dir, "2026-07-17.jsonl"), content, 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tl, err := store.New(dir).Tail(ctx)
	if err != nil {
		t.Fatalf("Tail: %v", err)
	}
	got := readEvents(t, tl.Events(), 2)
	if got[0].Kind != event.KindSessionStarted || got[1].Kind != event.KindTurnEnded {
		t.Fatalf("events around corrupt line: got %q then %q", got[0].Kind, got[1].Kind)
	}
	// receiving valid2 happens-after the corrupt line was counted (sequential
	// processing + channel send), so Skipped is guaranteed to be 1 here.
	if tl.Skipped() != 1 {
		t.Fatalf("Skipped = %d, want 1", tl.Skipped())
	}
}

func TestTailWaitsForCompleteLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "2026-07-17.jsonl")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tl, err := store.New(dir).Tail(ctx)
	if err != nil {
		t.Fatalf("Tail: %v", err)
	}

	line := mustMarshal(t, mkEvent(time.Date(2026, 7, 17, 9, 0, 0, 0, time.UTC), "s1", event.KindPromptSubmitted))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	// write the record WITHOUT its newline: Tail must NOT emit yet
	if _, err := f.Write(line); err != nil {
		f.Close()
		t.Fatal(err)
	}
	select {
	case ev := <-tl.Events():
		f.Close()
		t.Fatalf("emitted a partial line: %q", ev.Kind)
	case <-time.After(300 * time.Millisecond):
	}

	// complete the line: the event must now arrive
	if _, err := f.Write([]byte{'\n'}); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()

	got := readEvents(t, tl.Events(), 1)
	if got[0].Kind != event.KindPromptSubmitted {
		t.Fatalf("after completion: got %q, want %q", got[0].Kind, event.KindPromptSubmitted)
	}
}
