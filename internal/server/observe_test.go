package server

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/proxy"
	"g0litellama/internal/store"
)

// waitForActionType polls the command bus log until an action of the given
// type appears or the timeout elapses.
func waitForActionType(t *testing.T, bus *store.CommandBus, typ store.ActionType, timeout time.Duration) {
	t.Helper()
	deadline := time.After(timeout)
	for {
		for _, a := range bus.Log() {
			if a.Action.Type == typ {
				return
			}
		}
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for action %q", typ)
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// proxyTestHarness creates an upstream test server, a proxy pointing at it, a
// command bus, and the full server handler. The caller must close the upstream.
func proxyTestHarness(t *testing.T, upstream http.Handler) (*httptest.Server, http.Handler, *store.CommandBus) {
	t.Helper()
	upstreamSrv := httptest.NewServer(upstream)

	p, err := proxy.New(upstreamSrv.URL)
	if err != nil {
		t.Fatalf("create proxy: %v", err)
	}

	bus := store.NewCommandBus(store.AppState{})
	s := New(Options{Proxy: p, CommandBus: bus})
	return upstreamSrv, s.Handler(), bus
}

func TestObservingRoundTripperDispatchesActions(t *testing.T) {
	t.Parallel()
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"model":"test","choices":[{"text":"hello"}]}`))
	})
	upstreamSrv, handler, bus := proxyTestHarness(t, upstream)
	defer upstreamSrv.Close()

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"test"}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("proxy status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}

	// Poll until response-end arrives (async dispatch).
	deadline := time.After(3 * time.Second)
	var foundStart, foundEnd bool
	for {
		for _, a := range bus.Log() {
			if a.Action.Type == store.ActionTypeProxyRequestStart {
				foundStart = true
			}
			if a.Action.Type == store.ActionTypeProxyResponseEnd {
				foundEnd = true
			}
		}
		if foundStart && foundEnd {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for request-start and response-end; have start=%v end=%v",
				foundStart, foundEnd)
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func TestTargetedObservationRedactsTransportErrorBeforePersistence(t *testing.T) {
	t.Parallel()
	const rawError = "dial https://renderer-user:renderer-secret@runner.invalid/private?token=query-secret"
	upstreamProxy, err := proxy.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	upstreamProxy.SetTransport(roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New(rawError)
	}))
	bus := store.NewCommandBus(store.AppState{})
	runner := RunnerSnapshot{
		ID:       "runner",
		Role:     "embedding",
		Launch:   true,
		State:    "running",
		Health:   "healthy",
		Upstream: "https://renderer-user:renderer-secret@runner.invalid/private?token=query-secret",
	}
	handler := New(Options{
		Proxy:            upstreamProxy,
		CommandBus:       bus,
		RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}},
	}).Handler()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/runner/embeddings", strings.NewReader(`{"input":"x"}`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadGateway {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}

	found := false
	for _, entry := range bus.Log() {
		if entry.Action.Type != store.ActionTypeProxyResponseError {
			continue
		}
		found = true
		if strings.Contains(string(entry.Action.Payload), "renderer-secret") || strings.Contains(string(entry.Action.Payload), "query-secret") || strings.Contains(string(entry.Action.Payload), "renderer-user") {
			t.Fatalf("stored targeted observation leaked raw transport error: %s", entry.Action.Payload)
		}
		if !strings.Contains(string(entry.Action.Payload), proxy.ErrRunnerTargetUnavailable.Error()) {
			t.Fatalf("stored targeted observation = %s", entry.Action.Payload)
		}
	}
	if !found {
		t.Fatal("targeted proxy error observation missing")
	}

	status := httptest.NewRecorder()
	handler.ServeHTTP(status, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil))
	for _, body := range []string{recorder.Body.String(), status.Body.String()} {
		for _, leaked := range []string{"renderer-user", "renderer-secret", "query-secret", "/private"} {
			if strings.Contains(body, leaked) {
				t.Fatalf("targeted response/status leaked %q: %s", leaked, body)
			}
		}
	}
}

func TestObservingRoundTripperPreservesResponse(t *testing.T) {
	t.Parallel()
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"result":"ok"}`))
	})
	upstreamSrv, handler, _ := proxyTestHarness(t, upstream)
	defer upstreamSrv.Close()

	req := httptest.NewRequest(http.MethodGet, "/v1/chat/completions", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if strings.TrimSpace(rec.Body.String()) != `{"result":"ok"}` {
		t.Fatalf("body = %q, want %q", rec.Body.String(), `{"result":"ok"}`)
	}
}

func TestObservingRoundTripperReturnsRandomIDError(t *testing.T) {
	tests := []struct {
		name string
		read func([]byte) (int, error)
		want string
	}{
		{
			name: "read error",
			read: func([]byte) (int, error) { return 0, errors.New("random unavailable") },
			want: "random unavailable",
		},
		{
			name: "short read",
			read: func([]byte) (int, error) { return 8, nil },
			want: "read 8 random bytes, want 16",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			original := correlationIDReader
			correlationIDReader = tt.read
			t.Cleanup(func() { correlationIDReader = original })

			called := false
			observer := NewObservingRoundTripper(roundTripFunc(func(*http.Request) (*http.Response, error) {
				called = true
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(""))}, nil
			}), store.NewCommandBus(store.AppState{}))
			req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)

			resp, err := observer.RoundTrip(req)

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
			if resp != nil {
				t.Fatalf("response = %#v, want nil", resp)
			}
			if called {
				t.Fatal("inner round trip called after ID generation failed")
			}
		})
	}
}

func TestObservingCreatesAPIChatSession(t *testing.T) {
	t.Parallel()
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"choices":[]}`))
	})
	upstreamSrv, handler, bus := proxyTestHarness(t, upstream)
	defer upstreamSrv.Close()

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"test"}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("proxy status = %d", rec.Code)
	}

	waitForActionType(t, bus, store.ActionTypeProxyRequestStart, 3*time.Second)
	waitForActionType(t, bus, store.ActionTypeProxyResponseEnd, 3*time.Second)

	state := bus.State()
	if len(state.Chat.Sessions) != 1 {
		t.Fatalf("chat sessions = %d, want 1", len(state.Chat.Sessions))
	}
	for id, sess := range state.Chat.Sessions {
		if sess.Source != store.SourceOpenAI {
			t.Fatalf("session %q source = %q, want %q", id, sess.Source, store.SourceOpenAI)
		}
		if sess.ID != id {
			t.Fatalf("session map key = %q, want %q", id, sess.ID)
		}
	}
}

func TestObservingRequestStartOmitsPromptBody(t *testing.T) {
	t.Parallel()
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"choices":[]}`))
	})
	upstreamSrv, handler, bus := proxyTestHarness(t, upstream)
	defer upstreamSrv.Close()

	secret := "SECRET_PROMPT_SHOULD_NOT_PERSIST_" + strings.Repeat("x", 2048)
	model := "secret-model-should-not-persist"
	requestBody := `{"model":"` + model + `","messages":[{"role":"user","content":"` + secret + `"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(requestBody))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("proxy status = %d", rec.Code)
	}

	waitForActionType(t, bus, store.ActionTypeProxyRequestStart, 3*time.Second)
	var payload store.ProxyRequestStartPayload
	var rawPayload []byte
	for _, entry := range bus.Log() {
		if entry.Action.Type != store.ActionTypeProxyRequestStart {
			continue
		}
		rawPayload = entry.Action.Payload
		if err := json.Unmarshal(entry.Action.Payload, &payload); err != nil {
			t.Fatalf("decode request-start payload: %v", err)
		}
		break
	}
	if payload.Method != http.MethodPost || payload.Path != "/v1/chat/completions" || payload.Role != "main" {
		t.Fatalf("request-start payload = %#v", payload)
	}
	raw := string(rawPayload)
	for _, needle := range []string{
		secret,
		model,
		"messages",
		base64.StdEncoding.EncodeToString([]byte(secret)),
		base64.StdEncoding.EncodeToString([]byte(requestBody)),
	} {
		if strings.Contains(raw, needle) {
			t.Fatalf("request-start payload persisted request body fragment %q in %s", needle, raw)
		}
	}
}

func TestObservingDoesNotChangeActiveSession(t *testing.T) {
	t.Parallel()
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{}`))
	})
	upstreamSrv, handler, bus := proxyTestHarness(t, upstream)
	defer upstreamSrv.Close()

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"test"}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("proxy status = %d", rec.Code)
	}

	waitForActionType(t, bus, store.ActionTypeProxyResponseEnd, 3*time.Second)

	state := bus.State()
	if state.Chat.ActiveSessionID == "" {
		t.Fatal("first canonical API session did not become active")
	}
	if len(state.Chat.Sessions) != 1 {
		t.Fatalf("chat sessions = %d, want 1", len(state.Chat.Sessions))
	}
	for _, sess := range state.Chat.Sessions {
		if sess.Source != store.SourceOpenAI {
			t.Fatalf("session source = %q, want %q", sess.Source, store.SourceOpenAI)
		}
	}
}

func TestObservingNonChatPathDoesNotCreateSession(t *testing.T) {
	t.Parallel()
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`[[0.1,0.2,0.3]]`))
	})
	upstreamSrv, handler, bus := proxyTestHarness(t, upstream)
	defer upstreamSrv.Close()

	req := httptest.NewRequest(http.MethodPost, "/v1/embeddings", strings.NewReader(`{"input":"test"}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("proxy status = %d", rec.Code)
	}

	waitForActionType(t, bus, store.ActionTypeProxyResponseEnd, 3*time.Second)

	state := bus.State()
	if len(state.Chat.Sessions) != 0 {
		t.Fatalf("chat sessions = %d, want 0 (embeddings should not create a session)", len(state.Chat.Sessions))
	}
}

func TestObservingStreamingAggregatesResponseEnd(t *testing.T) {
	t.Parallel()
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("response writer does not support flush")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		flusher.Flush()

		for i := 0; i < 3; i++ {
			w.Write([]byte("data: {\"chunk\":" + string(rune('0'+i)) + "}\n\n"))
			flusher.Flush()
		}
	})
	upstreamSrv, handler, bus := proxyTestHarness(t, upstream)
	defer upstreamSrv.Close()

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"test","stream":true}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("proxy status = %d", rec.Code)
	}

	waitForActionType(t, bus, store.ActionTypeProxyResponseEnd, 3*time.Second)
	chunks := 0
	for _, a := range bus.Log() {
		if a.Action.Type == store.ActionTypeProxyResponseChunk {
			chunks++
		}
	}
	if chunks != 0 {
		t.Fatalf("response-chunk actions = %d, want 0", chunks)
	}
	payload := firstResponseEndPayload(t, bus)
	if payload.StatusCode != http.StatusOK || payload.ContentType != "text/event-stream" {
		t.Fatalf("response-end payload = %#v", payload)
	}
	if payload.TotalBytes != rec.Body.Len() {
		t.Fatalf("totalBytes = %d, want response body len %d", payload.TotalBytes, rec.Body.Len())
	}
	if payload.ChunkCount < 1 || payload.ChunkCount > 4 {
		t.Fatalf("chunkCount = %d, want aggregate read count without per-read dispatch", payload.ChunkCount)
	}
}

func TestObservingBodyAggregatesBeforeReturning(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	body := &observingBody{
		body:          &scriptedReadCloser{chunks: [][]byte{[]byte("one"), []byte("two")}},
		commandBus:    bus,
		correlationID: "cid-1",
		statusCode:    http.StatusOK,
		contentType:   "text/event-stream",
	}

	buf := make([]byte, 8)
	for {
		_, err := body.Read(buf)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
	}
	if err := body.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	log := bus.Log()
	if len(log) != 1 {
		t.Fatalf("log length = %d, want one aggregate response-end", len(log))
	}
	if got := log[0].Action.Type; got != store.ActionTypeProxyResponseEnd {
		t.Fatalf("log[0] type = %q, want %q", got, store.ActionTypeProxyResponseEnd)
	}
	payload := firstResponseEndPayload(t, bus)
	if payload.TotalBytes != len("onetwo") || payload.ChunkCount != 2 {
		t.Fatalf("response-end aggregate = %#v", payload)
	}
}

func TestObservingBodyOmitsResponseData(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	secret := strings.Repeat("sensitive-token-", 200)
	body := &observingBody{
		body:          &scriptedReadCloser{chunks: [][]byte{[]byte(secret)}},
		commandBus:    bus,
		correlationID: "cid-1",
		statusCode:    http.StatusOK,
		contentType:   "text/event-stream",
	}

	buf := make([]byte, len(secret))
	if _, err := body.Read(buf); err != nil {
		t.Fatalf("Read: %v", err)
	}
	if err := body.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	for _, entry := range bus.Log() {
		if strings.Contains(string(entry.Action.Payload), secret) {
			t.Fatalf("stored observation contains secret response")
		}
		if entry.Action.Type == store.ActionTypeProxyResponseChunk {
			t.Fatalf("unexpected response-chunk action: %#v", entry.Action)
		}
	}
	payload := firstResponseEndPayload(t, bus)
	if payload.TotalBytes != len(secret) || payload.ChunkCount != 1 {
		t.Fatalf("response-end aggregate = %#v", payload)
	}
}

func firstResponseEndPayload(t *testing.T, bus *store.CommandBus) store.ProxyResponseEndPayload {
	t.Helper()
	for _, entry := range bus.Log() {
		if entry.Action.Type != store.ActionTypeProxyResponseEnd {
			continue
		}
		var payload store.ProxyResponseEndPayload
		if err := json.Unmarshal(entry.Action.Payload, &payload); err != nil {
			t.Fatalf("decode response-end payload: %v", err)
		}
		return payload
	}
	t.Fatal("response-end action not found")
	return store.ProxyResponseEndPayload{}
}

func TestObservingActionCorrelationIDs(t *testing.T) {
	t.Parallel()
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"ok":true}`))
	})
	upstreamSrv, handler, bus := proxyTestHarness(t, upstream)
	defer upstreamSrv.Close()

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"test"}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("proxy status = %d", rec.Code)
	}

	deadline := time.After(3 * time.Second)
	var cid store.ActionID
	for {
		log := bus.Log()
		var foundStart, foundEnd bool
		for _, a := range log {
			if a.Action.Type == store.ActionTypeProxyRequestStart {
				foundStart = true
				cid = a.Action.CorrelationID
			}
			if a.Action.Type == store.ActionTypeProxyResponseEnd {
				foundEnd = true
			}
		}
		if foundStart && foundEnd {
			for _, a := range log {
				if a.Action.CorrelationID != cid {
					t.Fatalf("action %q correlation ID = %q, want %q", a.Action.Type, a.Action.CorrelationID, cid)
				}
			}
			break
		}
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for start+end; log has %d entries", len(log))
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}

	if cid == "" {
		t.Fatal("request-start has empty correlation ID")
	}
}

type scriptedReadCloser struct {
	chunks [][]byte
	index  int
}

func (r *scriptedReadCloser) Read(p []byte) (int, error) {
	if r.index >= len(r.chunks) {
		return 0, io.EOF
	}
	chunk := r.chunks[r.index]
	r.index++
	return copy(p, chunk), nil
}

func (r *scriptedReadCloser) Close() error {
	return nil
}

func TestObservingWithNoCommandBus(t *testing.T) {
	t.Parallel()
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"pass":"through"}`))
	})
	upstreamSrv := httptest.NewServer(upstream)
	defer upstreamSrv.Close()

	p, err := proxy.New(upstreamSrv.URL)
	if err != nil {
		t.Fatalf("create proxy: %v", err)
	}
	s := New(Options{Proxy: p})
	handler := s.Handler()

	req := httptest.NewRequest(http.MethodGet, "/v1/chat/completions", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if strings.TrimSpace(rec.Body.String()) != `{"pass":"through"}` {
		t.Fatalf("body = %q, want %q", rec.Body.String(), `{"pass":"through"}`)
	}
}

func TestObservingWiresDefaultProxyTransportDuringNew(t *testing.T) {
	t.Parallel()

	p, err := proxy.New("http://127.0.0.1:19999")
	if err != nil {
		t.Fatalf("create proxy: %v", err)
	}
	initial := p.Transport()
	if initial == nil {
		t.Fatal("initial proxy transport is nil")
	}

	New(Options{Proxy: p, CommandBus: store.NewCommandBus(store.AppState{})})

	observer, ok := p.Transport().(*ObservingRoundTripper)
	if !ok {
		t.Fatalf("proxy transport = %T, want ObservingRoundTripper", p.Transport())
	}
	if observer.inner != initial {
		t.Fatalf("observer inner = %#v, want initial transport %#v", observer.inner, initial)
	}
}

func TestHandlerDoesNotMutateObservedProxyTransport(t *testing.T) {
	t.Parallel()

	p, err := proxy.New("http://127.0.0.1:19999")
	if err != nil {
		t.Fatalf("create proxy: %v", err)
	}
	custom := &sentinelRoundTripper{}
	p.SetTransport(custom)

	s := New(Options{Proxy: p, CommandBus: store.NewCommandBus(store.AppState{})})
	handler := s.Handler()
	transport := p.Transport()
	observer, ok := transport.(*ObservingRoundTripper)
	if !ok {
		t.Fatalf("proxy transport = %T, want ObservingRoundTripper", transport)
	}
	if observer.inner != custom {
		t.Fatalf("observer inner = %#v, want custom transport", observer.inner)
	}

	for i := 0; i < 3; i++ {
		_ = s.Handler()
		if p.Transport() != transport {
			t.Fatalf("handler call %d changed proxy transport from %#v to %#v", i+1, transport, p.Transport())
		}
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if strings.TrimSpace(rec.Body.String()) != `{"sentinel":true}` {
		t.Fatalf("body = %q, want sentinel response", rec.Body.String())
	}
	if custom.calls != 1 {
		t.Fatalf("custom transport calls = %d, want 1", custom.calls)
	}
}

type sentinelRoundTripper struct {
	calls int
}

func (s *sentinelRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	s.calls++
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(`{"sentinel":true}`)),
		Request:    r,
	}, nil
}

func TestObservingWithProxyNoTarget(t *testing.T) {
	t.Parallel()
	p, err := proxy.New("http://127.0.0.1:19999")
	if err != nil {
		t.Fatalf("create proxy: %v", err)
	}
	bus := store.NewCommandBus(store.AppState{})
	s := New(Options{Proxy: p, CommandBus: bus})
	handler := s.Handler()

	req := httptest.NewRequest(http.MethodGet, "/v1/chat/completions", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadGateway, rec.Body.String())
	}

	deadline := time.After(3 * time.Second)
	var foundStart, foundErr bool
	for {
		for _, a := range bus.Log() {
			if a.Action.Type == store.ActionTypeProxyRequestStart {
				foundStart = true
			}
			if a.Action.Type == store.ActionTypeProxyResponseError {
				foundErr = true
			}
		}
		if foundStart && foundErr {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for start+error; have start=%v error=%v",
				foundStart, foundErr)
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func TestReduceProxyRequestStartChatCreatesSession(t *testing.T) {
	t.Parallel()
	state := store.AppState{}

	payload := store.MustPayload(store.ProxyRequestStartPayload{
		Method: "POST",
		Path:   "/v1/chat/completions",
		Role:   "main",
	})
	action := store.ActionEnvelope{
		Type:          store.ActionTypeProxyRequestStart,
		Source:        store.SourceOpenAI,
		CorrelationID: "test-cid-1",
		Payload:       payload,
	}

	newState := store.RootReduce(state, action)

	if len(newState.Chat.Sessions) != 1 {
		t.Fatalf("sessions = %d, want 1", len(newState.Chat.Sessions))
	}
	sess, ok := newState.Chat.Sessions["test-cid-1"]
	if !ok {
		t.Fatal("session not found by correlation ID")
	}
	if sess.Source != store.SourceOpenAI {
		t.Fatalf("session source = %q, want %q", sess.Source, store.SourceOpenAI)
	}
	if newState.Chat.ActiveSessionID != "test-cid-1" {
		t.Fatalf("ActiveSessionID = %q, want canonical session", newState.Chat.ActiveSessionID)
	}
}

func TestReduceProxyRequestStartNonChatNoSession(t *testing.T) {
	t.Parallel()
	state := store.AppState{}

	payload := store.MustPayload(store.ProxyRequestStartPayload{
		Method: "POST",
		Path:   "/v1/embeddings",
		Role:   "embedding",
	})
	action := store.ActionEnvelope{
		Type:          store.ActionTypeProxyRequestStart,
		Source:        store.SourceOpenAI,
		CorrelationID: "test-cid-2",
		Payload:       payload,
	}

	newState := store.RootReduce(state, action)

	if len(newState.Chat.Sessions) != 0 {
		t.Fatalf("sessions = %d, want 0", len(newState.Chat.Sessions))
	}
}

func TestReduceProxyRequestStartBadPayloadNoCrash(t *testing.T) {
	t.Parallel()
	state := store.AppState{}

	action := store.ActionEnvelope{
		Type:          store.ActionTypeProxyRequestStart,
		Source:        store.SourceOpenAI,
		CorrelationID: "test-cid-3",
		Payload:       json.RawMessage(`{invalid`),
	}

	newState := store.RootReduce(state, action)
	if newState.Revision != 1 {
		t.Fatalf("revision = %d, want 1", newState.Revision)
	}
}
