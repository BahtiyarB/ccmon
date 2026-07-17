package engine

import (
	"time"

	"github.com/BahtiyarB/ccmon/internal/event"
)

// Reduce derives State from an event slice at instant now. It is pure and
// deterministic: identical (events, now) always yield an identical State.
func Reduce(events []event.Event, now time.Time) State {
	b := newBuilder()
	for _, e := range events {
		b.apply(e)
	}
	return b.snapshot(now)
}
