package apiclient

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const (
	eventsPath          = "/g0litellama/v1/events/stream"
	defaultMinReconnect = 250 * time.Millisecond
	defaultMaxReconnect = 10 * time.Second
)

// DefaultResponseHeaderTimeout bounds how long a streaming request waits for
// response headers. The stream body itself stays unbounded; only the handshake
// is deadlined, so a core that accepts the connection and never answers is
// detected instead of parking the caller forever.
const DefaultResponseHeaderTimeout = 10 * time.Second

// healthyStreamThreshold is how long a stream must stay open, absent any
// committed progress, before the reconnect attempt counter is forgiven.
// Response headers alone do not prove a working stream.
const healthyStreamThreshold = 5 * time.Second

// newStreamingHTTPClient builds a client for long-lived streaming responses.
// It has no whole-response Timeout on purpose: that deadline would tear the
// stream down mid-flight. It does bound the wait for response headers.
func newStreamingHTTPClient(headerTimeout time.Duration) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = headerTimeout
	return &http.Client{Transport: transport}
}

// defaultStreamingHTTPClient serves long-lived streaming responses (SSE).
var defaultStreamingHTTPClient = newStreamingHTTPClient(DefaultResponseHeaderTimeout)

// streamingHTTPClient picks the client used for a long-lived stream. The
// default deliberately carries no Timeout; unary requests use the bounded
// client instead.
func streamingHTTPClient(hc *http.Client) *http.Client {
	if hc == nil {
		return defaultStreamingHTTPClient
	}
	return hc
}

// EventHandler is called for each committed event. If it returns an error,
// the revision is NOT advanced and the stream reconnects with the last
// confirmed revision.
type EventHandler func(event CommittedEvent) error

// GapHandler is called when a gap is detected.
type GapHandler func(gap EventGap) error

// StateHandler is called on connection state transitions.
type StateHandler func(state EventConnectionState)

// ModeHandler is called with the event stream mode header value.
type ModeHandler func(mode string)

// ErrorHandler is called when a connect or stream attempt fails. The
// subscription keeps reconnecting; the hook exists so callers can surface the
// failure instead of it being swallowed silently.
type ErrorHandler func(err error)

// EventStreamOptions configures the SSE event stream subscription.
type EventStreamOptions struct {
	// BaseOrigin is the HTTP origin, e.g. "http://127.0.0.1:9379".
	BaseOrigin string
	// After is the initial revision to replay from. 0 replays all.
	After int64
	// HTTPClient is an optional *http.Client; defaults to an untimed streaming
	// client. It must never carry a whole-response timeout: SSE responses are
	// long-lived by design.
	HTTPClient *http.Client
	// OnEvent handles committed events. If it returns an error, revision is not advanced.
	OnEvent EventHandler
	// OnGap handles gap events (can be nil).
	OnGap GapHandler
	// OnState handles connection state transitions (can be nil).
	OnState StateHandler
	// OnMode handles the stream mode header (can be nil).
	OnMode ModeHandler
	// OnError handles connect and stream failures (can be nil).
	OnError ErrorHandler
	// MinReconnectMs is the minimum reconnect delay; defaults to 250ms.
	MinReconnectMs time.Duration
	// MaxReconnectMs is the maximum reconnect delay; defaults to 10s.
	MaxReconnectMs time.Duration
	// MaxLineBytes caps individual SSE lines; defaults to DefaultMaxSSELineBytes.
	MaxLineBytes int
	// MaxEventBytes caps total SSE event data; defaults to DefaultMaxSSEEventBytes.
	MaxEventBytes int
}

// EventStreamSubscription represents an active SSE subscription.
type EventStreamSubscription struct {
	done     chan struct{}
	doneOnce sync.Once

	mu         sync.Mutex
	revision   int64
	cancelFunc context.CancelFunc
}

// Done returns a channel that closes when the subscription stops.
func (s *EventStreamSubscription) Done() <-chan struct{} {
	return s.done
}

// Revision returns the last confirmed revision.
func (s *EventStreamSubscription) Revision() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.revision
}

// Stop stops the subscription by canceling its context.
// The subscription goroutine will eventually exit and close the Done channel.
func (s *EventStreamSubscription) Stop() {
	if s.cancelFunc != nil {
		s.cancelFunc()
	}
}

// SubscribeEvents starts an SSE subscription to /g0litellama/v1/events/stream.
// It replays from the given after revision, delivers committed events and gaps,
// advances revision only after the handler succeeds, and reconnects with
// bounded backoff on errors.
func SubscribeEvents(opts EventStreamOptions) (*EventStreamSubscription, error) {
	if _, err := parseBaseOrigin(opts.BaseOrigin); err != nil {
		return nil, fmt.Errorf("apiclient: %w", err)
	}
	hc := streamingHTTPClient(opts.HTTPClient)
	minReconnect := opts.MinReconnectMs
	if minReconnect <= 0 {
		minReconnect = defaultMinReconnect
	}
	maxReconnect := opts.MaxReconnectMs
	if maxReconnect <= 0 {
		maxReconnect = defaultMaxReconnect
	}
	maxLine := opts.MaxLineBytes
	if maxLine <= 0 {
		maxLine = DefaultMaxSSELineBytes
	}
	maxEvent := opts.MaxEventBytes
	if maxEvent <= 0 {
		maxEvent = DefaultMaxSSEEventBytes
	}
	onEvent := opts.OnEvent
	if onEvent == nil {
		onEvent = func(_ CommittedEvent) error { return nil }
	}
	onGap := opts.OnGap
	if onGap == nil {
		onGap = func(_ EventGap) error { return nil }
	}
	onState := opts.OnState
	if onState == nil {
		onState = func(_ EventConnectionState) {}
	}
	onMode := opts.OnMode
	if onMode == nil {
		onMode = func(_ string) {}
	}
	onError := opts.OnError
	if onError == nil {
		onError = func(_ error) {}
	}

	ctx, cancel := context.WithCancel(context.Background())
	sub := &EventStreamSubscription{
		done:       make(chan struct{}),
		cancelFunc: cancel,
		revision:   opts.After,
	}

	go func() {
		defer func() {
			onState(EventStopped)
			sub.doneOnce.Do(func() { close(sub.done) })
		}()
		runEventStream(ctx, hc, opts.BaseOrigin, sub, minReconnect, maxReconnect, maxLine, maxEvent, onEvent, onGap, onState, onMode, onError)
	}()

	return sub, nil
}

func runEventStream(
	ctx context.Context,
	hc *http.Client,
	baseOrigin string,
	sub *EventStreamSubscription,
	minReconnect, maxReconnect time.Duration,
	maxLineBytes, maxEventBytes int,
	onEvent EventHandler,
	onGap GapHandler,
	onState StateHandler,
	onMode ModeHandler,
	onError ErrorHandler,
) {
	attempt := 0

	for {
		if ctx.Err() != nil {
			onState(EventStopped)
			return
		}

		if attempt == 0 {
			onState(EventConnecting)
		} else {
			onState(EventReconnecting)
		}

		// Response headers alone prove nothing: a core can answer 200 and
		// immediately EOF forever. Record when the stream opened and what
		// revision it started from, and forgive prior failures only if the
		// connection committed progress or stayed open past the threshold.
		revisionBefore := sub.Revision()
		var connectedAt time.Time
		wrappedOnState := func(s EventConnectionState) {
			if s == EventConnected {
				connectedAt = time.Now()
			}
			onState(s)
		}
		err := connectEventStream(ctx, hc, baseOrigin, sub, maxLineBytes, maxEventBytes, onEvent, onGap, wrappedOnState, onMode)
		if err != nil && ctx.Err() == nil {
			onError(fmt.Errorf("event stream: %w", err))
		}

		committedProgress := sub.Revision() > revisionBefore
		if !connectedAt.IsZero() && (committedProgress || time.Since(connectedAt) >= healthyStreamThreshold) {
			attempt = 0
		}

		if ctx.Err() != nil {
			onState(EventStopped)
			return
		}

		onState(EventReconnecting)
		delay := backoffDuration(attempt, minReconnect, maxReconnect)
		attempt++

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			onState(EventStopped)
			return
		case <-timer.C:
		}
	}
}

func connectEventStream(
	ctx context.Context,
	hc *http.Client,
	baseOrigin string,
	sub *EventStreamSubscription,
	maxLineBytes, maxEventBytes int,
	onEvent EventHandler,
	onGap GapHandler,
	onState StateHandler,
	onMode ModeHandler,
) error {
	base, err := parseBaseOrigin(baseOrigin)
	if err != nil {
		return err
	}

	streamURL := base.JoinPath(eventsPath)
	q := streamURL.Query()
	q.Set("after", strconv.FormatInt(sub.Revision(), 10))
	streamURL.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, streamURL.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")

	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if !isSuccess(resp.StatusCode) {
		body, _ := readBounded(resp, DefaultMaxResponseBytes)
		return decodeAPIError(resp.StatusCode, body)
	}

	onMode(resp.Header.Get("X-G0LiteLLaMa-Event-Stream-Mode"))
	onState(EventConnected)

	return parseSSEStream(ctx, resp.Body, sub, maxLineBytes, maxEventBytes, onEvent, onGap)
}

func parseSSEStream(
	ctx context.Context,
	body io.Reader,
	sub *EventStreamSubscription,
	maxLineBytes, maxEventBytes int,
	onEvent EventHandler,
	onGap GapHandler,
) error {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(nil, maxLineBytes)

	var (
		eventField string
		dataLines  []string
		eventBytes int
	)

	for scanner.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		line := scanner.Text()
		if len(line) > maxLineBytes {
			return fmt.Errorf("sse line exceeds %d bytes", maxLineBytes)
		}

		if line == "" {
			// Dispatch event
			if len(dataLines) > 0 {
				data := joinLines(dataLines)
				if eventField == "gap" {
					gap, err := parseGapEvent(data)
					if err != nil {
						return fmt.Errorf("sse gap parse: %w", err)
					}
					if err := onGap(gap); err != nil {
						return fmt.Errorf("sse gap handler: %w", err)
					}
					// Advance revision past gap
					sub.mu.Lock()
					sub.revision = gap.Revision
					sub.mu.Unlock()
				} else {
					event, err := parseCommittedEvent(data)
					if err != nil {
						return fmt.Errorf("sse event parse: %w", err)
					}
					if event.Revision <= sub.Revision() {
						// Already seen
					} else if err := onEvent(event); err != nil {
						// Handler failed; do not advance revision, reconnect with old revision
						return nil
					} else {
						sub.mu.Lock()
						sub.revision = event.Revision
						sub.mu.Unlock()
					}
				}
			}
			eventField = ""
			dataLines = nil
			eventBytes = 0
			continue
		}

		// Comment lines (starting with :)
		if line[0] == ':' {
			continue
		}

		field, value := splitSSEField(line)
		eventBytes += len(line) + 1 // +1 for newline
		if eventBytes > maxEventBytes {
			return fmt.Errorf("sse event exceeds %d bytes", maxEventBytes)
		}

		switch field {
		case "event":
			eventField = value
		case "data":
			dataLines = append(dataLines, value)
		}
	}

	if err := scanner.Err(); err != nil {
		return err
	}

	return nil
}

func splitSSEField(line string) (field, value string) {
	for i := 0; i < len(line); i++ {
		if line[i] == ':' {
			field = line[:i]
			if i+1 < len(line) && line[i+1] == ' ' {
				value = line[i+2:]
			} else {
				value = line[i+1:]
			}
			return field, value
		}
	}
	return line, ""
}

func joinLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	result := lines[0]
	for i := 1; i < len(lines); i++ {
		result += "\n" + lines[i]
	}
	return result
}

func parseGapEvent(data string) (EventGap, error) {
	var gap EventGap
	if err := json.Unmarshal([]byte(data), &gap); err != nil {
		return EventGap{}, err
	}
	gap.Kind = "gap"
	return gap, nil
}

func parseCommittedEvent(data string) (CommittedEvent, error) {
	var raw struct {
		Action   json.RawMessage `json:"action"`
		Revision int64           `json:"revision"`
	}
	if err := json.Unmarshal([]byte(data), &raw); err != nil {
		return CommittedEvent{}, err
	}
	var action EventAction
	if err := json.Unmarshal(raw.Action, &action); err != nil {
		return CommittedEvent{}, err
	}
	return CommittedEvent{
		Kind:     "event",
		Action:   action,
		Revision: raw.Revision,
	}, nil
}

// backoffJitterFraction is the symmetric jitter applied to each backoff delay.
// It is small enough that consecutive doubling steps stay strictly ordered
// (1.2x of one step is below 0.8x of the next), so callers can still assert
// escalation without flaking.
const backoffJitterFraction = 0.2

// backoffDuration returns the delay before reconnect attempt n. Doubling is
// done by repeated halving comparison rather than exponentiation so it cannot
// overflow time.Duration, and the result carries jitter to avoid lockstep
// reconnect storms.
func backoffDuration(attempt int, min, max time.Duration) time.Duration {
	if min <= 0 {
		min = defaultMinReconnect
	}
	if max <= 0 {
		max = defaultMaxReconnect
	}
	if max < min {
		max = min
	}
	if attempt < 0 {
		attempt = 0
	}

	d := min
	for i := 0; i < attempt; i++ {
		if d > max/2 {
			d = max
			break
		}
		d *= 2
	}
	if d > max {
		d = max
	}

	jitter := 1 + backoffJitterFraction*(2*rand.Float64()-1)
	jittered := time.Duration(float64(d) * jitter)
	if jittered < min {
		jittered = min
	}
	if jittered > max {
		jittered = max
	}
	return jittered
}
