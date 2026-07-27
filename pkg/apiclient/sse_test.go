package apiclient_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"g0litellama/internal/server"
	"g0litellama/internal/store"
	storesqlite "g0litellama/internal/store/sqlite"
	"g0litellama/pkg/apiclient"
)

func newTestBusServer(t *testing.T) (*httptest.Server, *store.CommandBus) {
	t.Helper()
	bus := store.NewCommandBus(store.AppState{})
	srv := server.New(server.Options{CommandBus: bus})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() { ts.Close() })
	return ts, bus
}

func newReplayableTestServer(t *testing.T) (*httptest.Server, *store.CommandBus, func()) {
	t.Helper()
	dir, err := os.MkdirTemp("", "apiclient-sse-test")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	cleanup := func() { os.RemoveAll(dir) }

	dbPath := filepath.Join(dir, "test.db")
	bus, sqliteStore := storesqlite.NewCommandBus(dbPath, nil)
	srv := server.New(server.Options{CommandBus: bus})
	ts := httptest.NewServer(srv.Handler())

	cleanupAll := func() {
		ts.Close()
		if sqliteStore != nil {
			sqliteStore.Close()
		}
		bus.Close()
		cleanup()
	}
	return ts, bus, cleanupAll
}

func dispatchSelectTab(t *testing.T, bus *store.CommandBus) int64 {
	t.Helper()
	st, err := bus.Dispatch(context.Background(), store.ActionEnvelope{
		Type:    store.ActionTypeSelectTab,
		Source:  store.SourceAPI,
		Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"}),
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	return int64(st.Revision)
}

func TestSSELiveEventDelivery(t *testing.T) {
	ts, bus := newTestBusServer(t)

	var events []apiclient.CommittedEvent
	var mu sync.Mutex
	connected := make(chan struct{}, 1)
	done := make(chan struct{})

	sub, err := apiclient.SubscribeEvents(apiclient.EventStreamOptions{
		BaseOrigin:     ts.URL,
		After:          0,
		MinReconnectMs: 20 * time.Millisecond,
		MaxReconnectMs: 20 * time.Millisecond,
		OnEvent: func(e apiclient.CommittedEvent) error {
			mu.Lock()
			events = append(events, e)
			n := len(events)
			mu.Unlock()
			if n >= 3 {
				select {
				case done <- struct{}{}:
				default:
				}
			}
			return nil
		},
		OnState: func(s apiclient.EventConnectionState) {
			if s == apiclient.EventConnected {
				select {
				case connected <- struct{}{}:
				default:
				}
			}
		},
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	select {
	case <-connected:
	case <-time.After(3 * time.Second):
		t.Fatal("never connected to event stream")
	}

	for i := 0; i < 5; i++ {
		dispatchSelectTab(t, bus)
	}

	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}

	sub.Stop()
	<-sub.Done()

	mu.Lock()
	defer mu.Unlock()

	if len(events) < 3 {
		t.Fatalf("expected at least 3 events, got %d", len(events))
	}
	for i, e := range events {
		if i > 0 && e.Revision <= events[i-1].Revision {
			t.Errorf("events not sequential: %d <= %d", e.Revision, events[i-1].Revision)
		}
	}
}

func TestSSEReplayFromRevision(t *testing.T) {
	ts, bus, cleanup := newReplayableTestServer(t)
	defer cleanup()

	// Seed four persisted events before subscribing.
	var revs []int64
	for i := 0; i < 4; i++ {
		revs = append(revs, dispatchSelectTab(t, bus))
	}

	// Replay starting after the second event; only events 3 and 4 should arrive.
	after := revs[1]

	var events []apiclient.CommittedEvent
	var mu sync.Mutex
	done := make(chan struct{})

	sub, err := apiclient.SubscribeEvents(apiclient.EventStreamOptions{
		BaseOrigin:     ts.URL,
		After:          after,
		MinReconnectMs: 20 * time.Millisecond,
		MaxReconnectMs: 20 * time.Millisecond,
		OnEvent: func(e apiclient.CommittedEvent) error {
			mu.Lock()
			events = append(events, e)
			n := len(events)
			mu.Unlock()
			if n >= 2 {
				select {
				case done <- struct{}{}:
				default:
				}
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}

	sub.Stop()
	<-sub.Done()

	mu.Lock()
	defer mu.Unlock()

	if len(events) != 2 {
		t.Fatalf("expected exactly 2 replayed events after revision %d, got %d: %v", after, len(events), events)
	}
	for _, e := range events {
		if e.Revision <= after {
			t.Errorf("replayed event revision %d not past requested after %d", e.Revision, after)
		}
	}
	if events[0].Revision != revs[2] || events[1].Revision != revs[3] {
		t.Errorf("expected revisions %d,%d, got %d,%d", revs[2], revs[3], events[0].Revision, events[1].Revision)
	}
	if got := sub.Revision(); got != revs[3] {
		t.Errorf("expected subscription revision %d, got %d", revs[3], got)
	}
}

func TestSSEStateTransitions(t *testing.T) {
	ts, _ := newTestBusServer(t)

	var states []apiclient.EventConnectionState
	var mu sync.Mutex
	connected := make(chan struct{}, 1)

	sub, err := apiclient.SubscribeEvents(apiclient.EventStreamOptions{
		BaseOrigin:     ts.URL,
		After:          0,
		MinReconnectMs: 20 * time.Millisecond,
		MaxReconnectMs: 20 * time.Millisecond,
		OnState: func(s apiclient.EventConnectionState) {
			mu.Lock()
			states = append(states, s)
			mu.Unlock()
			if s == apiclient.EventConnected {
				select {
				case connected <- struct{}{}:
				default:
				}
			}
		},
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	select {
	case <-connected:
	case <-time.After(3 * time.Second):
		t.Fatal("never connected")
	}

	sub.Stop()
	<-sub.Done()

	mu.Lock()
	defer mu.Unlock()

	has := func(s apiclient.EventConnectionState) bool {
		for _, st := range states {
			if st == s {
				return true
			}
		}
		return false
	}

	if !has(apiclient.EventConnecting) {
		t.Error("expected 'connecting' state")
	}
	if !has(apiclient.EventConnected) {
		t.Error("expected 'connected' state")
	}
	if !has(apiclient.EventStopped) {
		t.Error("expected 'stopped' state")
	}
}

func TestSSEStreamMode(t *testing.T) {
	ts, _ := newTestBusServer(t)

	var mode string
	var mu sync.Mutex
	connected := make(chan struct{}, 1)

	sub, err := apiclient.SubscribeEvents(apiclient.EventStreamOptions{
		BaseOrigin:     ts.URL,
		After:          0,
		MinReconnectMs: 20 * time.Millisecond,
		MaxReconnectMs: 20 * time.Millisecond,
		OnMode: func(m string) {
			mu.Lock()
			mode = m
			mu.Unlock()
		},
		OnState: func(s apiclient.EventConnectionState) {
			if s == apiclient.EventConnected {
				select {
				case connected <- struct{}{}:
				default:
				}
			}
		},
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	select {
	case <-connected:
	case <-time.After(3 * time.Second):
		t.Fatal("never connected")
	}

	sub.Stop()
	<-sub.Done()

	mu.Lock()
	defer mu.Unlock()
	if mode == "" {
		t.Error("mode header was never received")
	}
}

func TestSSEHandlerFailureDoesNotAdvanceRevision(t *testing.T) {
	ts, bus, cleanup := newReplayableTestServer(t)
	defer cleanup()

	var events []apiclient.CommittedEvent
	var mu sync.Mutex
	failOnce := true
	var failMu sync.Mutex
	connected := make(chan struct{}, 1)
	done := make(chan struct{})

	sub, err := apiclient.SubscribeEvents(apiclient.EventStreamOptions{
		BaseOrigin:     ts.URL,
		After:          0,
		MinReconnectMs: 20 * time.Millisecond,
		MaxReconnectMs: 20 * time.Millisecond,
		OnEvent: func(e apiclient.CommittedEvent) error {
			failMu.Lock()
			shouldFail := failOnce
			if shouldFail {
				failOnce = false
			}
			failMu.Unlock()

			mu.Lock()
			events = append(events, e)
			mu.Unlock()

			if shouldFail {
				return http.ErrAbortHandler
			}
			select {
			case done <- struct{}{}:
			default:
			}
			return nil
		},
		OnState: func(s apiclient.EventConnectionState) {
			if s == apiclient.EventConnected {
				select {
				case connected <- struct{}{}:
				default:
				}
			}
		},
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	select {
	case <-connected:
	case <-time.After(3 * time.Second):
		t.Fatal("never connected")
	}

	// Dispatch ONE event.
	dispatchSelectTab(t, bus)

	// Wait for successful replay after handler failure.
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}

	sub.Stop()
	<-sub.Done()

	mu.Lock()
	defer mu.Unlock()

	if len(events) < 1 {
		t.Fatal("expected at least 1 event")
	}
	// The first revision should appear at least twice: handler failed, the
	// stream reconnected with the old revision, and the event replayed.
	firstRev := events[0].Revision
	count := 0
	for _, e := range events {
		if e.Revision == firstRev {
			count++
		}
	}
	if count < 2 {
		t.Errorf("expected first revision %d at least twice (handler failure => reconnect => replay), got %d times in %v",
			firstRev, count, events)
	}
}

// A healthy connection is one that makes progress. Response headers alone do
// not qualify: a core can answer 200 and EOF instantly forever, and that shape
// must escalate (see TestSSEBackoffEscalatesWhenStreamNeverMakesProgress).
// Here each connection commits an event before dropping, which is real
// progress, so the reconnect delay must return to the floor every cycle.
func TestSSEReconnectBackoffResetsAfterHealthyConnection(t *testing.T) {
	const cycles = 6
	minReconnect := 30 * time.Millisecond
	maxReconnect := 5 * time.Second

	var mu sync.Mutex
	connectCount := 0
	allDone := make(chan time.Duration, 1)

	start := time.Now()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		connectCount++
		n := connectCount
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, "data: {\"action\":{\"id\":\"a%d\",\"type\":\"test\"},\"revision\":%d}\n\n", n, n)
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		if n >= cycles {
			select {
			case allDone <- time.Since(start):
			default:
			}
		}
		// Return after committing one event: the body ends cleanly, the client
		// sees EOF, and the subscription reconnects from a confirmed revision.
	}))
	defer ts.Close()

	sub, err := apiclient.SubscribeEvents(apiclient.EventStreamOptions{
		BaseOrigin:     ts.URL,
		MinReconnectMs: minReconnect,
		MaxReconnectMs: maxReconnect,
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	var elapsed time.Duration
	select {
	case elapsed = <-allDone:
	case <-time.After(5 * time.Second):
		t.Fatal("did not observe expected reconnect cycles in time")
	}

	sub.Stop()
	<-sub.Done()

	// Without a reset, backoff escalates across every reconnect even though
	// each connection made progress: delays are min, 2*min, 4*min, ... summing
	// to ~31*min by the 6th connect. With the reset, every reconnect after a
	// progressing connection uses the base min delay again (plus jitter),
	// summing to ~5*min. Bound generously above the healthy total but well
	// below the escalating total so this catches the regression without
	// flaking.
	maxHealthyElapsed := time.Duration(cycles) * minReconnect * 3
	if elapsed > maxHealthyElapsed {
		t.Fatalf("reached %d connects in %v; backoff appears to escalate despite healthy connections (bound %v, min=%v)",
			cycles, elapsed, maxHealthyElapsed, minReconnect)
	}
}

func TestSSESubscribeInvalidOrigin(t *testing.T) {
	if _, err := apiclient.SubscribeEvents(apiclient.EventStreamOptions{BaseOrigin: ""}); err == nil {
		t.Error("expected error for empty base origin")
	}
	if _, err := apiclient.SubscribeEvents(apiclient.EventStreamOptions{BaseOrigin: "ftp://x"}); err == nil {
		t.Error("expected error for invalid scheme")
	}
}
