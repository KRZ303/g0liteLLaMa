package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"testing"

	"g0litellama/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

// failingObservationEventLog fails every append. Proxy observation actions no
// longer trigger snapshot saves (they are throttled off the hot path), so a
// dispatch failure during proxy observation now originates from the durable
// event-log append instead.
type failingObservationEventLog struct {
	err error
}

func (l failingObservationEventLog) AppendAction(store.ActionEnvelope) error {
	return l.err
}

func (l failingObservationEventLog) AppendEvents([]store.StoredEvent) error {
	return l.err
}

func (l failingObservationEventLog) Since(store.StateRevision) ([]store.StoredEvent, error) {
	return nil, nil
}

func TestProxyObservationLogsDispatchFailureAndPreservesTraffic(t *testing.T) {
	var logs bytes.Buffer
	oldOutput := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(oldOutput)

	wantErr := errors.New("append failed")
	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(failingObservationEventLog{err: wantErr}))
	observer := NewObservingRoundTripper(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusAccepted,
			Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
			Request:    r,
		}, nil
	}), bus)
	req, err := http.NewRequest(http.MethodPost, "http://proxy.local/v1/chat/completions", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}

	resp, err := observer.RoundTrip(req)
	if err != nil {
		t.Fatalf("round trip: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatalf("close response: %v", err)
	}
	if resp.StatusCode != http.StatusAccepted || string(body) != `{"ok":true}` {
		t.Fatalf("response = %d %q, want accepted body", resp.StatusCode, body)
	}
	if got := logs.String(); !strings.Contains(got, "proxy observation dispatch") || !strings.Contains(got, wantErr.Error()) {
		t.Fatalf("logs = %q, want dispatch failure with %q", got, wantErr)
	}
}

func TestProxyObservationDispatchContextIsDetachedFromRequestCancel(t *testing.T) {
	requestCtx, cancel := context.WithCancel(context.Background())
	cancel()

	ctx := proxyObservationDispatchContext(requestCtx)

	select {
	case <-ctx.Done():
		t.Fatal("proxy observation dispatch context followed request cancellation")
	default:
	}
}

func TestProxyObservationDoesNotMutateTraffic(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	requestBody := `{"model":"test","stream":true}`
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		if string(body) != requestBody {
			t.Fatalf("request body = %q, want %q", body, requestBody)
		}
		header := make(http.Header)
		header.Set("Content-Type", "text/event-stream")
		header.Set("X-Upstream-Trace", "trace-1")
		return &http.Response{
			StatusCode: http.StatusAccepted,
			Header:     header,
			Body:       io.NopCloser(strings.NewReader("data: one\n\ndata: [DONE]\n\n")),
			Request:    r,
		}, nil
	})
	observer := NewObservingRoundTripper(transport, bus)
	req, err := http.NewRequest(http.MethodPost, "http://proxy.local/v1/chat/completions", strings.NewReader(requestBody))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}

	resp, err := observer.RoundTrip(req)
	if err != nil {
		t.Fatalf("round trip: %v", err)
	}
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusAccepted)
	}
	if got := resp.Header.Get("X-Upstream-Trace"); got != "trace-1" {
		t.Fatalf("header = %q, want trace-1", got)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatalf("close response body: %v", err)
	}
	if string(data) != "data: one\n\ndata: [DONE]\n\n" {
		t.Fatalf("response body = %q", data)
	}

	seen := map[store.ActionType]bool{}
	for _, entry := range bus.Log() {
		seen[entry.Action.Type] = true
	}
	for _, typ := range []store.ActionType{
		store.ActionTypeProxyRequestStart,
		store.ActionTypeProxyResponseEnd,
	} {
		if !seen[typ] {
			t.Fatalf("missing observed action %q in %#v", typ, bus.Log())
		}
	}
	if seen[store.ActionTypeProxyResponseChunk] {
		t.Fatalf("unexpected response-chunk action in %#v", bus.Log())
	}
	payload := firstResponseEndPayload(t, bus)
	if payload.TotalBytes != len(data) || payload.ChunkCount != 1 {
		t.Fatalf("response-end payload = %#v, want bytes=%d chunks=1", payload, len(data))
	}
}

func TestProxyObservationRolesForOpenAIV1Paths(t *testing.T) {
	tests := map[string]string{
		"/v1/chat/completions": "main",
		"/v1/completions":      "main",
		"/v1/responses":        "main",
		"/v1/models":           "main",
		"/v1/embeddings":       "embedding",
		"/v1/rerank":           "reranking",
	}
	for path, want := range tests {
		bus := store.NewCommandBus(store.AppState{})
		observer := NewObservingRoundTripper(roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("{}")),
				Request:    r,
			}, nil
		}), bus)
		req, err := http.NewRequest(http.MethodPost, "http://proxy.local"+path, nil)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		resp, err := observer.RoundTrip(req)
		if err != nil {
			t.Fatalf("round trip: %v", err)
		}
		_ = resp.Body.Close()

		var got string
		for _, entry := range bus.Log() {
			if entry.Action.Type != store.ActionTypeProxyRequestStart {
				continue
			}
			var payload store.ProxyRequestStartPayload
			if err := json.Unmarshal(entry.Action.Payload, &payload); err != nil {
				t.Fatalf("unmarshal payload: %v", err)
			}
			got = payload.Role
		}
		if got != want {
			t.Fatalf("role for %s = %q, want %q", path, got, want)
		}
	}
}

func TestMarshalObservationPayloadSkipsUnmarshalableValue(t *testing.T) {
	if payload, ok := marshalObservationPayload(func() {}); ok || payload != nil {
		t.Fatalf("marshalObservationPayload() = (%q, %v), want (nil, false)", payload, ok)
	}
}
