package api

import (
	"encoding/json"
	"io"
	"net/http"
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
	store *store.Store
	extra []source.Source
	now   func() time.Time

	mu          sync.Mutex
	extraEvents []event.Event
}

// NewServer builds a server over the given store and optional extra sources.
func NewServer(st *store.Store, extra []source.Source) *Server {
	return &Server{
		store: st,
		extra: extra,
		now:   time.Now,
	}
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/state", s.handleState)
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
