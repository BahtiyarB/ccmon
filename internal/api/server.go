package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/source"
	"github.com/BahtiyarB/ccmon/internal/store"
)

// ServeInfo is the JSON content of ~/.ccmon/serve.json.
type ServeInfo struct {
	Port int `json:"port"`
	PID  int `json:"pid"`
}

// Server serves the derived state over a loopback-only HTTP API.
type Server struct {
	store   *store.Store
	extra   []source.Source
	now     func() time.Time
	hub     *sseHub
	nudgeCh chan struct{}

	mu          sync.Mutex
	extraEvents []event.Event
	lastKey     []byte
}

// NewServer builds a server over the given store and optional extra sources.
func NewServer(st *store.Store, extra []source.Source) *Server {
	return &Server{
		store:   st,
		extra:   extra,
		now:     time.Now,
		hub:     newHub(),
		nudgeCh: make(chan struct{}, 1),
	}
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("GET /api/events", s.handleEvents)
	mux.HandleFunc("GET /api/tasks/{id}/output", s.handleTaskOutput)
	mux.HandleFunc("POST /api/nudge", s.handleNudge)
	mux.HandleFunc("GET /", s.handleRoot)
	return mux
}

// computeState derives the full state on demand from the spool plus any
// accumulated events from extra sources.
func (s *Server) computeState(now time.Time) engine.State {
	events, _, err := s.store.ReadAll()
	if err != nil {
		events = nil
	}
	s.mu.Lock()
	if len(s.extraEvents) > 0 {
		events = append(events, s.extraEvents...)
	}
	s.mu.Unlock()
	return engine.Reduce(events, now)
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.computeState(s.now()))
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "ccmon serve is running. The web panel is served here (issue 007).\n")
}

func (s *Server) handleTaskOutput(w http.ResponseWriter, r *http.Request) {
	task, found := findTask(s.computeState(s.now()), r.PathValue("id"))
	if !found {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if task.OutputRef == "" {
		return
	}
	data, err := os.ReadFile(task.OutputRef)
	if err != nil {
		return // missing or unreadable output file -> 200 empty
	}
	_, _ = w.Write(lastLines(data, parseTail(r.URL.Query().Get("tail"))))
}

func findTask(st engine.State, id string) (engine.Task, bool) {
	for _, sess := range st.Sessions {
		for _, task := range sess.Tasks {
			if task.ID == id {
				return task, true
			}
		}
	}
	return engine.Task{}, false
}

const defaultTail = 200

func parseTail(raw string) int {
	if raw == "" {
		return defaultTail
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return defaultTail
	}
	return n
}

func lastLines(data []byte, n int) []byte {
	trimmed := bytes.TrimRight(data, "\n")
	if len(trimmed) == 0 {
		return nil
	}
	lines := bytes.Split(trimmed, []byte("\n"))
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return bytes.Join(lines, []byte("\n"))
}

func (s *Server) handleNudge(w http.ResponseWriter, r *http.Request) {
	select {
	case s.nudgeCh <- struct{}{}:
	default: // a re-read is already pending
	}
	w.WriteHeader(http.StatusNoContent)
}

// recompute derives the current state and broadcasts it only if the session
// set changed (GeneratedAt is excluded so idle recomputes do not spam clients).
func (s *Server) recompute() {
	st := s.computeState(s.now())
	full, err := json.Marshal(st)
	if err != nil {
		return
	}
	key, err := json.Marshal(st.Sessions)
	if err != nil {
		return
	}
	s.mu.Lock()
	changed := !bytes.Equal(key, s.lastKey)
	s.lastKey = key
	s.mu.Unlock()
	if changed {
		s.hub.broadcast(full)
	}
}

// runLoop keeps the broadcast state fresh from the spool tail, nudges, and any
// extra sources until ctx is cancelled.
func (s *Server) runLoop(ctx context.Context) {
	tailer, err := s.store.Tail(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ccmon: tail failed: %v\n", err)
		return
	}
	extraCh := s.fanInExtra(ctx)
	s.recompute()
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-tailer.Events():
			if !ok {
				return
			}
			s.recompute()
		case <-s.nudgeCh:
			s.recompute()
		case e, ok := <-extraCh:
			if !ok {
				extraCh = nil
				continue
			}
			s.mu.Lock()
			s.extraEvents = append(s.extraEvents, e)
			s.mu.Unlock()
			s.recompute()
		}
	}
}

// fanInExtra merges every extra source's channel into one; returns nil when
// there are no extra sources (a nil channel is never selected).
func (s *Server) fanInExtra(ctx context.Context) <-chan event.Event {
	if len(s.extra) == 0 {
		return nil
	}
	out := make(chan event.Event)
	for _, src := range s.extra {
		ch, err := src.Events(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ccmon: source failed: %v\n", err)
			continue
		}
		go func(c <-chan event.Event) {
			for {
				select {
				case <-ctx.Done():
					return
				case e, ok := <-c:
					if !ok {
						return
					}
					select {
					case out <- e:
					case <-ctx.Done():
						return
					}
				}
			}
		}(ch)
	}
	return out
}
