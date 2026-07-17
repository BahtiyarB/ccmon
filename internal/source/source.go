// Package source defines the harness-agnostic event source boundary. Adapters
// (e.g. internal/source/claudecode) implement Source; the core never imports them.
package source

import (
	"context"

	"github.com/BahtiyarB/ccmon/internal/event"
)

// Source produces a stream of events until ctx is cancelled, at which point the
// returned channel is closed.
type Source interface {
	Events(ctx context.Context) (<-chan event.Event, error)
}
