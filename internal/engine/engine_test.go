package engine

import (
	"reflect"
	"testing"
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
)

func TestEngineMatchesReduce(t *testing.T) {
	sid := "s1"
	evts := []event.Event{
		ev(at(0), sid, event.KindSessionStarted),
		promptEv(at(1*time.Second), sid, "do work"),
		taskStartEv(at(2*time.Second), sid, "shell-1", event.TaskShell, "go test ./..."),
		taskEndEv(at(3*time.Second), sid, "shell-1", event.StatusCompleted),
		taskStartEv(at(4*time.Second), sid, "sub-1", event.TaskSubagent, "agent"),
		ev(at(5*time.Second), sid, event.KindTurnEnded),
		ev(at(6*time.Second), "s2", event.KindSessionStarted),
		promptEv(at(7*time.Second), "s2", "second session"),
	}
	// Cover working, waiting/idle and stale windows (sub-1 becomes stopped at 11m).
	nows := []time.Time{
		at(7 * time.Second),
		at(7 * time.Second).Add(6 * time.Minute),
		at(7 * time.Second).Add(11 * time.Minute),
	}
	for _, now := range nows {
		g := New()
		for _, e := range evts {
			g.Apply(e)
		}
		if !reflect.DeepEqual(g.State(now), Reduce(evts, now)) {
			t.Errorf("Engine.State(%v) != Reduce(events, now)", now)
		}
	}
}
