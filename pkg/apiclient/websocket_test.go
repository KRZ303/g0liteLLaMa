package apiclient_test

import (
	"net"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"g0litellama/internal/server"
	"g0litellama/internal/store"
	"g0litellama/pkg/apiclient"
)

// trackedListener records accepted connections so a test can force-close the
// hijacked WebSocket connection. httptest.Server.Close does not close hijacked
// connections, so closing the server alone never triggers a client reconnect.
type trackedListener struct {
	net.Listener
	mu    sync.Mutex
	conns []net.Conn
}

func (l *trackedListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	l.conns = append(l.conns, c)
	l.mu.Unlock()
	return c, nil
}

func (l *trackedListener) closeConns() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range l.conns {
		c.Close()
	}
	l.conns = nil
}

func newWSBusServer(t *testing.T) (*httptest.Server, *store.CommandBus) {
	t.Helper()
	bus := store.NewCommandBus(store.AppState{})
	srv := server.New(server.Options{CommandBus: bus})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
	})
	return ts, bus
}

func newTrackedWSServer(t *testing.T) (*httptest.Server, *trackedListener) {
	t.Helper()
	bus := store.NewCommandBus(store.AppState{})
	srv := server.New(server.Options{CommandBus: bus})
	ts := httptest.NewUnstartedServer(srv.Handler())
	tl := &trackedListener{Listener: ts.Listener}
	ts.Listener = tl
	ts.Start()
	t.Cleanup(func() {
		ts.Close()
	})
	return ts, tl
}

func TestWSStatusAndLogDelivery(t *testing.T) {
	ts, _ := newWSBusServer(t)

	var statuses []apiclient.StatusSnapshot
	var logs []apiclient.LogEntry
	var errors []string
	var states []apiclient.WSConnectionState
	var mu sync.Mutex
	open := make(chan struct{}, 1)
	gotStatus := make(chan struct{}, 1)

	sub, err := apiclient.SubscribeLogsAndStatus(apiclient.WebSocketOptions{
		BaseOrigin: ts.URL,
		OnStatus: func(s apiclient.StatusSnapshot) {
			mu.Lock()
			statuses = append(statuses, s)
			mu.Unlock()
			select {
			case gotStatus <- struct{}{}:
			default:
			}
		},
		OnLog: func(e apiclient.LogEntry) {
			mu.Lock()
			logs = append(logs, e)
			mu.Unlock()
		},
		OnError: func(m string) {
			mu.Lock()
			errors = append(errors, m)
			mu.Unlock()
		},
		OnState: func(s apiclient.WSConnectionState) {
			mu.Lock()
			states = append(states, s)
			mu.Unlock()
			if s == apiclient.WSOpen {
				select {
				case open <- struct{}{}:
				default:
				}
			}
		},
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	// Wait for open state.
	select {
	case <-open:
	case <-time.After(3 * time.Second):
		mu.Lock()
		t.Fatalf("never connected to WebSocket; errors: %v, states: %v", errors, states)
		mu.Unlock()
	}

	// Wait for the status.get response instead of sleeping.
	select {
	case <-gotStatus:
	case <-time.After(3 * time.Second):
		t.Fatal("never received a status snapshot")
	}

	sub.Stop()
	<-sub.Done()

	mu.Lock()
	defer mu.Unlock()

	hasState := func(s apiclient.WSConnectionState) bool {
		for _, st := range states {
			if st == s {
				return true
			}
		}
		return false
	}
	if !hasState(apiclient.WSConnecting) {
		t.Error("expected 'connecting' state")
	}
	if !hasState(apiclient.WSOpen) {
		t.Error("expected 'open' state")
	}
	if !hasState(apiclient.WSStopped) {
		t.Error("expected 'stopped' state")
	}

	if len(statuses) == 0 {
		t.Error("expected at least one status snapshot")
	}
}

func TestWSConnectionStateTransitions(t *testing.T) {
	ts, _ := newWSBusServer(t)

	var states []apiclient.WSConnectionState
	var mu sync.Mutex
	open := make(chan struct{}, 1)

	sub, err := apiclient.SubscribeLogsAndStatus(apiclient.WebSocketOptions{
		BaseOrigin:     ts.URL,
		MinReconnectMs: 20 * time.Millisecond,
		MaxReconnectMs: 20 * time.Millisecond,
		OnState: func(s apiclient.WSConnectionState) {
			mu.Lock()
			states = append(states, s)
			mu.Unlock()
			if s == apiclient.WSOpen {
				select {
				case open <- struct{}{}:
				default:
				}
			}
		},
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	select {
	case <-open:
	case <-time.After(3 * time.Second):
		mu.Lock()
		t.Fatalf("never connected; states: %v", states)
		mu.Unlock()
	}

	sub.Stop()
	<-sub.Done()

	mu.Lock()
	defer mu.Unlock()

	found := make(map[apiclient.WSConnectionState]bool)
	for _, s := range states {
		found[s] = true
	}

	if !found[apiclient.WSConnecting] {
		t.Error("missing 'connecting' state")
	}
	if !found[apiclient.WSOpen] {
		t.Error("missing 'open' state")
	}
	if !found[apiclient.WSStopped] {
		t.Error("missing 'stopped' state")
	}
}

func TestWSMessageCap(t *testing.T) {
	ts, _ := newWSBusServer(t)

	var errors []string
	var mu sync.Mutex
	done := make(chan struct{}, 1)

	sub, err := apiclient.SubscribeLogsAndStatus(apiclient.WebSocketOptions{
		BaseOrigin:      ts.URL,
		MaxMessageBytes: 16, // Tiny cap to test rejection
		MinReconnectMs:  20 * time.Millisecond,
		MaxReconnectMs:  20 * time.Millisecond,
		OnError: func(m string) {
			mu.Lock()
			errors = append(errors, m)
			mu.Unlock()
			select {
			case done <- struct{}{}:
			default:
			}
		},
		OnState: func(_ apiclient.WSConnectionState) {},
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

	// The status response exceeds the 16-byte cap, so we expect an oversize error.
	if len(errors) == 0 {
		t.Error("expected at least one error with 16-byte cap")
	}
}

func TestWSReconnect(t *testing.T) {
	ts, tl := newTrackedWSServer(t)

	var mu sync.Mutex
	var states []apiclient.WSConnectionState
	open := make(chan struct{}, 5)
	reconnecting := make(chan struct{}, 1)

	sub, err := apiclient.SubscribeLogsAndStatus(apiclient.WebSocketOptions{
		BaseOrigin:     ts.URL,
		MinReconnectMs: 20 * time.Millisecond,
		MaxReconnectMs: 20 * time.Millisecond,
		OnState: func(s apiclient.WSConnectionState) {
			mu.Lock()
			states = append(states, s)
			mu.Unlock()
			switch s {
			case apiclient.WSOpen:
				select {
				case open <- struct{}{}:
				default:
				}
			case apiclient.WSReconnecting:
				select {
				case reconnecting <- struct{}{}:
				default:
				}
			}
		},
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	// Wait for the first open.
	select {
	case <-open:
	case <-time.After(3 * time.Second):
		mu.Lock()
		t.Fatalf("never connected initially; states: %v", states)
		mu.Unlock()
	}

	// Force-close the hijacked connection so the client sees EOF and reconnects.
	tl.closeConns()

	// Verify the client reports the reconnecting transition.
	select {
	case <-reconnecting:
	case <-time.After(3 * time.Second):
		mu.Lock()
		t.Fatalf("expected 'reconnecting' state after connection close; states: %v", states)
		mu.Unlock()
	}

	sub.Stop()
	<-sub.Done()
}

func TestWSSubscribeInvalidOrigin(t *testing.T) {
	if _, err := apiclient.SubscribeLogsAndStatus(apiclient.WebSocketOptions{BaseOrigin: ""}); err == nil {
		t.Error("expected error for empty base origin")
	}
	if _, err := apiclient.SubscribeLogsAndStatus(apiclient.WebSocketOptions{BaseOrigin: "ftp://x"}); err == nil {
		t.Error("expected error for invalid scheme")
	}
}
