package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/BahtiyarB/ccmon/internal/engine"
	"github.com/BahtiyarB/ccmon/internal/event"
	"github.com/BahtiyarB/ccmon/internal/paths"
	"github.com/BahtiyarB/ccmon/internal/source"
	"github.com/BahtiyarB/ccmon/internal/store"
	"github.com/BahtiyarB/ccmon/web"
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
	alive   func(pid int) bool
	tick    time.Duration // runLoop periodic-recompute cadence
	hub     *sseHub
	nudgeCh chan struct{}

	mu          sync.Mutex
	extraEvents []event.Event
	lastKey     []byte

	metaMu    sync.Mutex
	metaCache map[string]metaCacheEntry // keyed by task OutputRef path
}

// NewServer builds a server over the given store and optional extra sources.
func NewServer(st *store.Store, extra []source.Source) *Server {
	return &Server{
		store:     st,
		extra:     extra,
		now:       time.Now,
		alive:     pidAlive,
		tick:      20 * time.Second,
		hub:       newHub(),
		nudgeCh:   make(chan struct{}, 1),
		metaCache: make(map[string]metaCacheEntry),
	}
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("GET /api/events", s.handleEvents)
	mux.HandleFunc("GET /api/tasks/{id}/output", s.handleTaskOutput)
	mux.HandleFunc("GET /api/tasks/{id}/meta", s.handleTaskMeta)
	mux.HandleFunc("POST /api/nudge", s.handleNudge)
	// Embedded web panel (issue 007). Registered last so /api/* patterns,
	// which are more specific, always win.
	mux.Handle("GET /", web.Handler())
	return hostGuard(mux)
}

// hostGuard rejects any request whose Host header is not the loopback interface
// (see allowedHost) with 403 before it reaches the mux. The listener already
// binds 127.0.0.1 only, but a browser tricked into requesting a rebinding
// attacker's domain that resolves to 127.0.0.1 would still connect; refusing a
// foreign Host closes that DNS-rebinding hole, since the API serves local file
// bytes.
func hostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowedHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// allowedHost reports whether host names the loopback interface — 127.0.0.1 or
// localhost, with or without a port. Any other Host is rejected.
func allowedHost(host string) bool {
	h := host
	if hostname, _, err := net.SplitHostPort(host); err == nil {
		h = hostname
	}
	return h == "127.0.0.1" || h == "localhost"
}

// computeState derives the full state on demand from the spool plus any
// accumulated events from extra sources.
//
// The reduce list obeys two invariants:
//  1. spool events precede extra-source events, so hook-derived facts are
//     applied before any synthetic ones.
//  2. extra-source events are dropped entirely for any session the spool
//     already knows. engine.builder.apply sets session base status LAST-WINS,
//     so a transcript's synthetic prompt_submitted (applied last) would
//     otherwise force an ended/waiting session back to "working". The
//     transcript source exists to surface PRE-HOOK sessions only; a hook-known
//     session already has its title from the hook prompt, so nothing is lost.
func (s *Server) computeState(now time.Time) engine.State {
	spool, _, err := s.store.ReadAll()
	if err != nil {
		spool = nil
	}
	events := spool
	s.mu.Lock()
	if len(s.extraEvents) > 0 {
		known := make(map[string]struct{}, len(spool))
		for _, e := range spool {
			known[e.SessionID] = struct{}{}
		}
		for _, e := range s.extraEvents {
			if _, ok := known[e.SessionID]; ok {
				continue // spool is authoritative for this session
			}
			events = append(events, e)
		}
	}
	s.mu.Unlock()
	return engine.Reduce(events, now)
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(nestState(s.computeState(s.now())))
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
	task, _, ok := findTaskSession(st, id)
	return task, ok
}

// findTaskSession is findTask plus the owning session, needed to resolve a
// workflow's inherited (children-donated) transcript directory.
func findTaskSession(st engine.State, id string) (engine.Task, engine.Session, bool) {
	for _, sess := range st.Sessions {
		for _, task := range sess.Tasks {
			if task.ID == id {
				return task, sess, true
			}
		}
	}
	return engine.Task{}, engine.Session{}, false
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
	trimmed := bytes.TrimRight(data, "\r\n")
	if len(trimmed) == 0 {
		return nil
	}
	lines := bytes.Split(trimmed, []byte("\n"))
	for i, line := range lines {
		lines[i] = bytes.TrimSuffix(line, []byte("\r"))
	}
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
	st := nestState(s.computeState(s.now()))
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
	// Periodic recompute so time-derived transitions (idle >5m, stale >10m)
	// surface on quiet sessions with no new events. recompute broadcasts only
	// when the session set changed, so identical ticks cost nothing on the wire.
	ticker := time.NewTicker(s.tick)
	defer ticker.Stop()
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
		case <-ticker.C:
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

func listen(port int) (net.Listener, error) {
	return net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
}

func writeServeInfo(path string, info ServeInfo) error {
	data, err := json.Marshal(info)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func readServeInfo(path string) (ServeInfo, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ServeInfo{}, err
	}
	var info ServeInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return ServeInfo{}, err
	}
	return info, nil
}

// cleanupStaleServe removes a serve.json whose process is gone; if a live
// server owns it, it returns an error. A missing file is fine.
func (s *Server) cleanupStaleServe(path string) error {
	info, err := readServeInfo(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return removeServeFile(path) // corrupt/unreadable -> treat as stale
	}
	if s.alive(info.PID) {
		return fmt.Errorf("ccmon serve already running (pid %d, port %d)", info.PID, info.Port)
	}
	return removeServeFile(path)
}

// removeServeFile deletes path, retrying briefly only on the Windows transient
// sharing-violation / access-denied conditions (e.g. antivirus or indexer
// momentarily holding a handle open on the just-written file — see
// retryableRemoveErr). A missing file is not an error; any other error class is
// returned immediately rather than swallowed behind half a second of retries.
func removeServeFile(path string) error {
	var err error
	for i := 0; i < 20; i++ {
		err = os.Remove(path)
		if err == nil || os.IsNotExist(err) {
			return nil
		}
		if !retryableRemoveErr(err) {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
	return err
}

// Run cleans any stale serve.json, prunes old spool files, binds the loopback
// listener, writes serve.json, serves until ctx is cancelled, then removes
// serve.json. It returns the port it listened on.
func (s *Server) Run(ctx context.Context, port int) (int, error) {
	servePath, err := paths.ServeFile()
	if err != nil {
		return 0, fmt.Errorf("resolve serve file: %w", err)
	}
	if err := s.cleanupStaleServe(servePath); err != nil {
		return 0, err
	}
	if err := s.store.Prune(s.now(), 7*24*time.Hour); err != nil {
		fmt.Fprintf(os.Stderr, "ccmon: prune failed: %v\n", err)
	}
	ln, err := listen(port)
	if err != nil {
		return 0, fmt.Errorf("listen: %w", err)
	}
	actualPort := ln.Addr().(*net.TCPAddr).Port
	if err := writeServeInfo(servePath, ServeInfo{Port: actualPort, PID: os.Getpid()}); err != nil {
		_ = ln.Close()
		return actualPort, fmt.Errorf("write serve file: %w", err)
	}
	fmt.Fprintf(os.Stdout, "ccmon serve listening on http://127.0.0.1:%d\n", actualPort)

	loopCtx, loopCancel := context.WithCancel(ctx)
	go s.runLoop(loopCtx)

	httpSrv := &http.Server{Handler: s.routes()}
	serveErr := make(chan error, 1)
	go func() { serveErr <- httpSrv.Serve(ln) }()

	var runErr error
	select {
	case <-ctx.Done():
	case err := <-serveErr:
		if err != nil && err != http.ErrServerClosed {
			runErr = err
		}
	}

	loopCancel()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	_ = removeServeFile(servePath)
	return actualPort, runErr
}
