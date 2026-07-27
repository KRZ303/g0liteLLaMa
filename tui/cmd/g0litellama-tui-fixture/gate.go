package main

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Failure injection for the rendered degraded-path specs. The gate wraps the
// fixture core's handler so a spec can make the core stop responding without
// killing the process, then bring it back at the same address. This is test
// scaffolding: it lives only in the fixture core, never in a shipped binary.

// fixtureControlPrefix is the fixture-only control namespace. Control routes
// answer even while the core is paused, otherwise a spec could never resume it.
const fixtureControlPrefix = "/fixture/control/"

// defaultPausedDelay is how long a paused core sits on a request before
// refusing it. Refusing instantly makes the client's reconnect ladder race
// through `reconnecting` too fast for a rendered assertion to catch it; a
// stalled request is also the more faithful "stops responding" failure.
const defaultPausedDelay = 1500 * time.Millisecond

// coreGate pauses and resumes the fixture core. Pausing cancels every in-flight
// request (which ends the SSE event stream the connection banner follows) and
// stalls then refuses new ones until the spec resumes.
type coreGate struct {
	mu       sync.Mutex
	paused   bool
	delay    time.Duration
	nextID   int64
	inflight map[int64]context.CancelFunc
}

func newCoreGate() *coreGate {
	return &coreGate{delay: defaultPausedDelay, inflight: map[int64]context.CancelFunc{}}
}

// wrap returns the handler the fixture core actually serves.
func (g *coreGate) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, fixtureControlPrefix) {
			g.serveControl(w, r)
			return
		}
		g.serveGated(w, r, next)
	})
}

func (g *coreGate) serveControl(w http.ResponseWriter, r *http.Request) {
	switch strings.TrimPrefix(r.URL.Path, fixtureControlPrefix) {
	case "pause":
		g.pause(pausedDelayFromQuery(r.URL.Query(), defaultPausedDelay))
		writeControlOK(w, "paused")
	case "resume":
		g.resume()
		writeControlOK(w, "resumed")
	case "status":
		if g.isPaused() {
			writeControlOK(w, "paused")
			return
		}
		writeControlOK(w, "running")
	default:
		http.Error(w, "unknown fixture control", http.StatusNotFound)
	}
}

// serveGated stalls and refuses requests while paused, and otherwise serves
// them under a context the gate can cancel. Only the request context is
// replaced, so handlers that hijack the connection (the WebSocket route) keep
// working.
func (g *coreGate) serveGated(w http.ResponseWriter, r *http.Request, next http.Handler) {
	ctx, release, ok := g.begin(r.Context())
	if !ok {
		timer := time.NewTimer(g.pausedDelay())
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-r.Context().Done():
			return
		}
		http.Error(w, "fixture core paused", http.StatusServiceUnavailable)
		return
	}
	defer release()
	next.ServeHTTP(w, r.WithContext(ctx))
}

// begin registers a cancelable request context, unless the core is paused.
// Registering under the same lock that flips `paused` keeps a request from
// slipping past a concurrent pause uncancelled.
func (g *coreGate) begin(parent context.Context) (context.Context, func(), bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.paused {
		return nil, nil, false
	}
	ctx, cancel := context.WithCancel(parent)
	id := g.nextID
	g.nextID++
	g.inflight[id] = cancel
	return ctx, func() {
		g.mu.Lock()
		delete(g.inflight, id)
		g.mu.Unlock()
		cancel()
	}, true
}

func (g *coreGate) pause(delay time.Duration) {
	g.mu.Lock()
	g.paused = true
	if delay > 0 {
		g.delay = delay
	}
	cancels := make([]context.CancelFunc, 0, len(g.inflight))
	for _, cancel := range g.inflight {
		cancels = append(cancels, cancel)
	}
	g.inflight = map[int64]context.CancelFunc{}
	g.mu.Unlock()

	for _, cancel := range cancels {
		cancel()
	}
}

func (g *coreGate) resume() {
	g.mu.Lock()
	g.paused = false
	g.mu.Unlock()
}

func (g *coreGate) isPaused() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.paused
}

func (g *coreGate) pausedDelay() time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.delay <= 0 {
		return defaultPausedDelay
	}
	return g.delay
}

func pausedDelayFromQuery(query url.Values, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(query.Get("delayMs"))
	if raw == "" {
		return fallback
	}
	ms, err := strconv.Atoi(raw)
	if err != nil || ms < 0 {
		return fallback
	}
	return time.Duration(ms) * time.Millisecond
}

func writeControlOK(w http.ResponseWriter, state string) {
	w.Header().Set("content-type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"state":"` + state + `"}`))
}
