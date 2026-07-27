package apiclient

import (
	"bufio"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"
)

// deadListener accepts TCP connections and never answers, simulating a core
// that is up enough to complete a TCP handshake but makes no progress.
type deadListener struct {
	net.Listener
	accepted chan struct{}

	mu    sync.Mutex
	conns []net.Conn
}

func newDeadListener(t *testing.T) *deadListener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	dl := &deadListener{Listener: ln, accepted: make(chan struct{}, 16)}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			dl.mu.Lock()
			dl.conns = append(dl.conns, c)
			dl.mu.Unlock()
			select {
			case dl.accepted <- struct{}{}:
			default:
			}
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		dl.mu.Lock()
		for _, c := range dl.conns {
			c.Close()
		}
		dl.mu.Unlock()
	})
	return dl
}

func (l *deadListener) origin() string {
	return "http://" + l.Addr().String()
}

func gapsBetween(times []time.Time) []time.Duration {
	gaps := make([]time.Duration, 0, len(times))
	for i := 1; i < len(times); i++ {
		gaps = append(gaps, times[i].Sub(times[i-1]))
	}
	return gaps
}

// A core that answers 200 and immediately EOFs is not healthy: headers alone
// prove nothing. The reconnect delay must escalate instead of pinning at the
// floor forever.
func TestSSEBackoffEscalatesWhenStreamNeverMakesProgress(t *testing.T) {
	const cycles = 6
	minReconnect := 25 * time.Millisecond

	var mu sync.Mutex
	var connects []time.Time
	done := make(chan struct{})

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		connects = append(connects, time.Now())
		n := len(connects)
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		// Return immediately: 200 headers, then EOF, forever.
		if n == cycles {
			close(done)
		}
	}))
	defer ts.Close()

	sub, err := SubscribeEvents(EventStreamOptions{
		BaseOrigin:     ts.URL,
		MinReconnectMs: minReconnect,
		MaxReconnectMs: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("did not observe the expected reconnect cycles")
	}
	sub.Stop()
	<-sub.Done()

	mu.Lock()
	defer mu.Unlock()
	gaps := gapsBetween(connects[:cycles])
	t.Logf("gaps between connects: %v", gaps)

	// Jitter makes exact delays unpredictable, so assert growth, not values.
	// Un-escalated the last gap would sit at ~1x min; escalated it is ~16x.
	last := gaps[len(gaps)-1]
	if last < 4*minReconnect {
		t.Fatalf("backoff pinned near the floor: last gap %v, want >= %v (gaps %v)", last, 4*minReconnect, gaps)
	}
	if last <= gaps[0] {
		t.Fatalf("backoff did not grow: first gap %v, last gap %v (gaps %v)", gaps[0], last, gaps)
	}
}

// A core that accepts the connection and never writes response headers must
// not park the subscription: the wait is bounded and the state transitions.
func TestSSEGivesUpWhenServerNeverWritesResponseHeaders(t *testing.T) {
	dl := newDeadListener(t)

	errs := make(chan error, 8)
	reconnecting := make(chan struct{}, 1)

	sub, err := SubscribeEvents(EventStreamOptions{
		BaseOrigin:     dl.origin(),
		HTTPClient:     newStreamingHTTPClient(250 * time.Millisecond),
		MinReconnectMs: 20 * time.Millisecond,
		MaxReconnectMs: 20 * time.Millisecond,
		OnError: func(err error) {
			select {
			case errs <- err:
			default:
			}
		},
		OnState: func(s EventConnectionState) {
			if s == EventReconnecting {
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
	defer func() {
		sub.Stop()
		<-sub.Done()
	}()

	select {
	case err := <-errs:
		if !strings.Contains(err.Error(), "timeout") {
			t.Logf("gave up with: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("SSE client never gave up waiting for response headers")
	}
	select {
	case <-reconnecting:
	case <-time.After(5 * time.Second):
		t.Fatal("no reconnecting transition after a stalled header wait")
	}
}

// A connect failure must reach the error hook rather than being swallowed.
func TestSSEConnectErrorReachesErrorHook(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	origin := "http://" + ln.Addr().String()
	ln.Close() // nothing is listening: every connect attempt fails.

	errs := make(chan error, 8)
	sub, err := SubscribeEvents(EventStreamOptions{
		BaseOrigin:     origin,
		MinReconnectMs: 20 * time.Millisecond,
		MaxReconnectMs: 20 * time.Millisecond,
		OnError: func(err error) {
			select {
			case errs <- err:
			default:
			}
		},
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	defer func() {
		sub.Stop()
		<-sub.Done()
	}()

	select {
	case err := <-errs:
		if err == nil {
			t.Fatal("error hook received a nil error")
		}
		if !strings.Contains(err.Error(), "event stream") {
			t.Fatalf("unexpected error text: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("connect error never reached the error hook")
	}
}

// Stop() must interrupt a WebSocket handshake against a server that accepts
// the TCP connection and then sends nothing.
func TestWSStopInterruptsStalledHandshake(t *testing.T) {
	dl := newDeadListener(t)

	sub, err := SubscribeLogsAndStatus(WebSocketOptions{BaseOrigin: dl.origin()})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	select {
	case <-dl.accepted:
	case <-time.After(3 * time.Second):
		t.Fatal("server never accepted the connection")
	}

	sub.Stop()
	select {
	case <-sub.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("Stop() did not interrupt a stalled WebSocket handshake")
	}
}

// A WebSocket connect failure must reach the error hook.
func TestWSConnectErrorReachesErrorHook(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	origin := "http://" + ln.Addr().String()
	ln.Close()

	msgs := make(chan string, 8)
	sub, err := SubscribeLogsAndStatus(WebSocketOptions{
		BaseOrigin:     origin,
		MinReconnectMs: 20 * time.Millisecond,
		MaxReconnectMs: 20 * time.Millisecond,
		OnError: func(m string) {
			select {
			case msgs <- m:
			default:
			}
		},
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	defer func() {
		sub.Stop()
		<-sub.Done()
	}()

	select {
	case m := <-msgs:
		if !strings.Contains(m, "websocket connect") {
			t.Fatalf("unexpected error text: %q", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("connect error never reached the error hook")
	}
}

// A WebSocket peer that completes the upgrade and immediately drops is not
// healthy either: the upgrade alone must not reset the attempt counter.
func TestWSBackoffEscalatesWhenUpgradeMakesNoProgress(t *testing.T) {
	const cycles = 5
	minReconnect := 25 * time.Millisecond

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	var mu sync.Mutex
	var connects []time.Time
	done := make(chan struct{})

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			connects = append(connects, time.Now())
			n := len(connects)
			mu.Unlock()

			go func(c net.Conn, n int) {
				defer c.Close()
				br := bufio.NewReader(c)
				tp := textproto.NewReader(br)
				if _, err := tp.ReadLine(); err != nil {
					return
				}
				header, err := tp.ReadMIMEHeader()
				if err != nil {
					return
				}
				accept := computeWSAccept(header.Get("Sec-WebSocket-Key"))
				fmt.Fprintf(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", accept)
				// Upgrade completed; now drop without ever sending a frame.
				if n == cycles {
					close(done)
				}
			}(conn, n)
		}
	}()

	sub, err := SubscribeLogsAndStatus(WebSocketOptions{
		BaseOrigin:     "http://" + ln.Addr().String(),
		MinReconnectMs: minReconnect,
		MaxReconnectMs: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("did not observe the expected reconnect cycles")
	}
	sub.Stop()
	<-sub.Done()

	mu.Lock()
	defer mu.Unlock()
	gaps := gapsBetween(connects[:cycles])
	t.Logf("gaps between connects: %v", gaps)
	last := gaps[len(gaps)-1]
	if last < 3*minReconnect {
		t.Fatalf("backoff pinned near the floor: last gap %v, want >= %v (gaps %v)", last, 3*minReconnect, gaps)
	}
}

func TestBackoffDurationEscalatesWithinBounds(t *testing.T) {
	min := 100 * time.Millisecond
	max := 10 * time.Second

	var prev time.Duration
	for attempt := 0; attempt < 6; attempt++ {
		got := backoffDuration(attempt, min, max)
		want := min << uint(attempt)
		lo := time.Duration(float64(want) * (1 - backoffJitterFraction))
		if lo < min {
			lo = min
		}
		hi := time.Duration(float64(want) * (1 + backoffJitterFraction))
		if got < lo || got > hi {
			t.Fatalf("attempt %d: backoff %v outside [%v, %v]", attempt, got, lo, hi)
		}
		if attempt > 0 && got <= prev {
			t.Fatalf("attempt %d: backoff %v did not grow past %v", attempt, got, prev)
		}
		prev = got
	}
}

func TestBackoffDurationAppliesJitter(t *testing.T) {
	min := 100 * time.Millisecond
	max := 10 * time.Second
	seen := make(map[time.Duration]struct{})
	for i := 0; i < 50; i++ {
		seen[backoffDuration(3, min, max)] = struct{}{}
	}
	if len(seen) < 2 {
		t.Fatalf("backoff produced a single value across 50 calls; jitter is missing")
	}
}

func TestBackoffDurationClampsAndSurvivesOverflow(t *testing.T) {
	max := 10 * time.Second
	if got := backoffDuration(1000, 250*time.Millisecond, max); got <= 0 || got > max {
		t.Fatalf("huge attempt produced %v, want (0, %v]", got, max)
	}
	huge := time.Duration(math.MaxInt64) / 2
	if got := backoffDuration(62, huge, huge); got <= 0 || got > huge {
		t.Fatalf("overflow-prone inputs produced %v, want (0, %v]", got, huge)
	}
	if got := backoffDuration(-3, 250*time.Millisecond, max); got <= 0 || got > max {
		t.Fatalf("negative attempt produced %v, want (0, %v]", got, max)
	}
	if got := backoffDuration(5, 2*time.Second, time.Second); got > 2*time.Second {
		t.Fatalf("max below min produced %v, want <= %v", got, 2*time.Second)
	}
}

func TestStreamingClientBoundsResponseHeaderWait(t *testing.T) {
	hc := streamingHTTPClient(nil)
	if hc.Timeout != 0 {
		t.Fatalf("streaming client timeout = %v, want 0 (no whole-response deadline)", hc.Timeout)
	}
	tr, ok := hc.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("streaming client transport = %T, want *http.Transport", hc.Transport)
	}
	if tr.ResponseHeaderTimeout <= 0 {
		t.Fatalf("ResponseHeaderTimeout = %v, want > 0", tr.ResponseHeaderTimeout)
	}
	if tr == http.DefaultTransport {
		t.Fatal("streaming client mutates the shared default transport")
	}
}
