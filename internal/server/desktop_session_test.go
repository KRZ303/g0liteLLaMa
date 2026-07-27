package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"g0litellama/internal/proxy"
	"g0litellama/internal/store"
)

func TestDesktopCapabilityIsRandomOneTimeAndHostOnly(t *testing.T) {
	var logs bytes.Buffer
	oldLogOutput := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(oldLogOutput)

	session, capability, err := NewDesktopSession()
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(capability)
	if err != nil || len(decoded) != desktopTokenBytes {
		t.Fatalf("capability entropy = %d bytes, err=%v", len(decoded), err)
	}
	_, other, err := NewDesktopSession()
	if err != nil || capability == other {
		t.Fatalf("second capability duplicated first, err=%v", err)
	}

	handler := http.HandlerFunc(session.handleExchange)
	success := exchangeDesktopCapability(t, handler, capability)
	if success.Code != http.StatusNoContent {
		t.Fatalf("exchange status = %d: %s", success.Code, success.Body.String())
	}
	cookies := success.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %d, want 1", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Name != desktopSessionCookieName || cookie.Domain != "" || cookie.Path != "/" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("session cookie = %#v", cookie)
	}

	replay := exchangeDesktopCapability(t, handler, capability)
	wrong := exchangeDesktopCapability(t, handler, "wrong")
	missingRequest := httptest.NewRequest(http.MethodPost, DesktopSessionPath, nil)
	missing := httptest.NewRecorder()
	handler.ServeHTTP(missing, missingRequest)
	emptyRequest := httptest.NewRequest(http.MethodPost, DesktopSessionPath, strings.NewReader(`{"capability":""}`))
	empty := httptest.NewRecorder()
	handler.ServeHTTP(empty, emptyRequest)
	absentRequest := httptest.NewRequest(http.MethodPost, DesktopSessionPath, strings.NewReader(`{}`))
	absent := httptest.NewRecorder()
	handler.ServeHTTP(absent, absentRequest)
	for name, response := range map[string]*httptest.ResponseRecorder{
		"replayed": replay,
		"missing":  missing,
		"empty":    empty,
		"absent":   absent,
	} {
		if response.Code != wrong.Code || response.Body.String() != wrong.Body.String() {
			t.Fatalf("%s/wrong = %d %q / %d %q", name, response.Code, response.Body.String(), wrong.Code, wrong.Body.String())
		}
	}
	for _, secret := range []string{capability, cookie.Value} {
		if strings.Contains(logs.String(), secret) || strings.Contains(replay.Body.String(), secret) || strings.Contains(wrong.Body.String(), secret) {
			t.Fatal("desktop secret leaked in logs or error response")
		}
	}
}

func TestDesktopCapabilityAuthorizationHeaderAndBodyLimit(t *testing.T) {
	session, capability, err := NewDesktopSession()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, DesktopSessionPath, nil)
	req.Header.Set("Authorization", "Bearer "+capability)
	rec := httptest.NewRecorder()
	session.handleExchange(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("authorization exchange status = %d: %s", rec.Code, rec.Body.String())
	}

	session, _, err = NewDesktopSession()
	if err != nil {
		t.Fatal(err)
	}
	oversized := httptest.NewRequest(http.MethodPost, DesktopSessionPath, strings.NewReader(`{"capability":"`+strings.Repeat("x", desktopBootstrapMaxBytes)+`"}`))
	rec = httptest.NewRecorder()
	session.handleExchange(rec, oversized)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized exchange status = %d, want 400", rec.Code)
	}
}

func TestDesktopCapabilityExpiryRestartAndConcurrentExchange(t *testing.T) {
	now := time.Unix(100, 0)
	expired, capability, err := newDesktopSession(rand.Reader, func() time.Time { return now }, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	rec := exchangeDesktopCapability(t, http.HandlerFunc(expired.handleExchange), capability)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expired status = %d, want 401", rec.Code)
	}

	restarted, _, err := NewDesktopSession()
	if err != nil {
		t.Fatal(err)
	}
	rec = exchangeDesktopCapability(t, http.HandlerFunc(restarted.handleExchange), capability)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("previous-launch capability status = %d, want 401", rec.Code)
	}

	concurrent, capability, err := NewDesktopSession()
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	statuses := make(chan int, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			recorder := exchangeDesktopCapability(t, http.HandlerFunc(concurrent.handleExchange), capability)
			statuses <- recorder.Code
		}()
	}
	close(start)
	wg.Wait()
	close(statuses)
	counts := map[int]int{}
	for status := range statuses {
		counts[status]++
	}
	if counts[http.StatusNoContent] != 1 || counts[http.StatusUnauthorized] != 1 {
		t.Fatalf("concurrent statuses = %#v", counts)
	}
}

func TestDesktopSessionProtectsEveryAPITransportAndInvalidatesOnClose(t *testing.T) {
	var upstreamHits atomic.Int32
	streamStarted := make(chan struct{})
	streamRelease := make(chan struct{})
	var releaseStream sync.Once
	defer releaseStream.Do(func() { close(streamRelease) })
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		if r.URL.Query().Get("incremental") == "1" {
			_, _ = io.WriteString(w, "data: first\n\n")
			w.(http.Flusher).Flush()
			close(streamStarted)
			select {
			case <-streamRelease:
			case <-r.Context().Done():
				return
			}
			_, _ = io.WriteString(w, "data: second\n\n")
			return
		}
		_, _ = io.WriteString(w, "data: ok\n\n")
	}))
	t.Cleanup(upstream.Close)
	upstreamProxy, err := proxy.New(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	session, capability, err := NewDesktopSession()
	if err != nil {
		t.Fatal(err)
	}
	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(&actionTestEventLog{}))
	srv := New(Options{
		Proxy:          upstreamProxy,
		CommandBus:     bus,
		DesktopSession: session,
		AllowedOrigins: []string{"http://127.0.0.1:5173"},
	})
	httpServer := httptest.NewServer(srv.Handler())
	t.Cleanup(httpServer.Close)

	for _, request := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/g0litellama/v1/health"},
		{http.MethodGet, "/g0litellama/v1/events/stream"},
		{http.MethodPost, "/v1/chat/completions"},
		{http.MethodGet, "/g0litellama/v1/ws"},
	} {
		req := httptest.NewRequest(request.method, request.path, nil)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || rec.Body.String() != "{\"error\":\"unauthorized\",\"code\":\"unauthorized\"}\n" {
			t.Fatalf("%s %s = %d %q", request.method, request.path, rec.Code, rec.Body.String())
		}
	}
	if upstreamHits.Load() != 0 || bus.State().Revision != 0 {
		t.Fatalf("unauthorized side effects: upstream=%d revision=%d", upstreamHits.Load(), bus.State().Revision)
	}

	exchange := exchangeDesktopCapability(t, srv.Handler(), capability)
	cookie := exchange.Result().Cookies()[0]
	requestWithCookie := func(method string, path string) *http.Request {
		req, requestErr := http.NewRequest(method, httpServer.URL+path, nil)
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		req.AddCookie(cookie)
		return req
	}
	response, err := http.DefaultClient.Do(requestWithCookie(http.MethodGet, "/g0litellama/v1/health"))
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("authorized health = %d", response.StatusCode)
	}

	for _, action := range []store.ActionEnvelope{
		{ID: "desktop-first", Type: store.ActionTypeSelectTab, Source: store.SourceAPI, Payload: store.MustPayload(store.SelectTabPayload{TabID: "dashboard"})},
		{ID: "desktop-second", Type: store.ActionTypeSelectTab, Source: store.SourceAPI, Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"})},
	} {
		if _, err := bus.Dispatch(context.Background(), action); err != nil {
			t.Fatalf("dispatch %s: %v", action.ID, err)
		}
	}
	for _, replay := range []struct {
		path string
		id   string
		rev  string
	}{
		{"/g0litellama/v1/events/stream?after=0", `"id":"desktop-first"`, `"revision":1`},
		{"/g0litellama/v1/events/stream?after=1", `"id":"desktop-second"`, `"revision":2`},
	} {
		response, err = http.DefaultClient.Do(requestWithCookie(http.MethodGet, replay.path))
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "text/event-stream" || response.Header.Get("X-G0LiteLLaMa-Event-Stream-Mode") != "replayable" {
			t.Fatalf("authorized SSE %s = %d headers=%#v", replay.path, response.StatusCode, response.Header)
		}
		data := readSSEData(t, response.Body)
		_ = response.Body.Close()
		if !strings.Contains(data, replay.id) || !strings.Contains(data, replay.rev) {
			t.Fatalf("authorized SSE %s payload = %s", replay.path, data)
		}
	}
	response, err = http.DefaultClient.Do(requestWithCookie(http.MethodPost, "/v1/chat/completions"))
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || upstreamHits.Load() != 1 {
		t.Fatalf("authorized proxy = %d, upstream=%d", response.StatusCode, upstreamHits.Load())
	}

	streamCtx, cancelStream := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelStream()
	streamRequest, err := http.NewRequestWithContext(streamCtx, http.MethodPost, httpServer.URL+"/v1/chat/completions?incremental=1", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	streamRequest.AddCookie(cookie)
	response, err = http.DefaultClient.Do(streamRequest)
	if err != nil {
		t.Fatalf("start authenticated stream: %v", err)
	}
	defer response.Body.Close()
	select {
	case <-streamStarted:
	case <-streamCtx.Done():
		t.Fatal("upstream did not flush first streaming chunk")
	}
	streamReader := bufio.NewReader(response.Body)
	first, err := streamReader.ReadString('\n')
	if err != nil || first != "data: first\n" {
		t.Fatalf("first streaming chunk = %q, err=%v", first, err)
	}
	releaseStream.Do(func() { close(streamRelease) })
	rest, err := io.ReadAll(streamReader)
	if err != nil || !strings.Contains(string(rest), "data: second") || upstreamHits.Load() != 2 {
		t.Fatalf("remaining stream = %q, err=%v upstream=%d", rest, err, upstreamHits.Load())
	}

	client := dialTestWebSocketWithOriginAndCookie(t, httpServer.URL, "/g0litellama/v1/ws", "http://127.0.0.1:5173", cookie.String())
	client.WriteJSON(t, map[string]any{
		"type":   "api.request",
		"id":     "desktop-health",
		"method": http.MethodGet,
		"path":   "/g0litellama/v1/health",
	})
	if got := readAPIResponse(t, client, "desktop-health").status; got != http.StatusOK {
		t.Fatalf("authenticated websocket tunnel status = %d", got)
	}

	srv.Close()
	if err := client.conn.SetReadDeadline(time.Now().Add(250 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	_, err = client.r.ReadByte()
	if err == nil {
		t.Fatal("authenticated websocket remained open after Server.Close")
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		t.Fatal("authenticated websocket was not invalidated by Server.Close")
	}
	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/health", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("post-close session status = %d, want 401", rec.Code)
	}
	if status := webSocketHandshakeStatus(t, httpServer.URL, "http://127.0.0.1:5173", cookie.String()); status != http.StatusUnauthorized {
		t.Fatalf("post-close websocket session status = %d, want 401", status)
	}
}

func TestHostileOriginRejectedBeforeBodiesHandlersAndProxy(t *testing.T) {
	var upstreamHits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)
	upstreamProxy, err := proxy.New(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	bus := store.NewCommandBus(store.AppState{})
	handler := New(Options{Proxy: upstreamProxy, CommandBus: bus}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)

	for _, request := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/g0litellama/v1/health", ""},
		{http.MethodPost, "/g0litellama/v1/actions", "type=x"},
		{http.MethodPost, "/g0litellama/v1/actions", `{"type":"chat:new-session","payload":{}}`},
		{http.MethodOptions, "/g0litellama/v1/actions", ""},
		{http.MethodGet, "/g0litellama/v1/events/stream", ""},
		{http.MethodPost, "/v1/chat/completions", `{}`},
	} {
		body := &countingReader{reader: strings.NewReader(request.body)}
		req := httptest.NewRequest(request.method, request.path, body)
		req.Header.Set("Origin", "https://hostile.example")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || body.reads != 0 {
			t.Fatalf("%s %s = %d reads=%d", request.method, request.path, rec.Code, body.reads)
		}
	}
	if status := webSocketHandshakeStatus(t, httpServer.URL, "https://hostile.example", ""); status != http.StatusForbidden {
		t.Fatalf("hostile websocket status = %d, want 403", status)
	}
	if upstreamHits.Load() != 0 || bus.State().Revision != 0 {
		t.Fatalf("hostile origin side effects: upstream=%d revision=%d", upstreamHits.Load(), bus.State().Revision)
	}
}

func TestDesktopCORSAllowsOnlyExactCredentialedOrigin(t *testing.T) {
	session, _, err := NewDesktopSession()
	if err != nil {
		t.Fatal(err)
	}
	handler := New(Options{DesktopSession: session, AllowedOrigins: []string{"http://127.0.0.1:5173"}}).Handler()
	req := httptest.NewRequest(http.MethodOptions, "/g0litellama/v1/health", nil)
	req.Header.Set("Origin", "http://127.0.0.1:5173")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Credentials") != "true" || !strings.Contains(rec.Header().Get("Access-Control-Allow-Headers"), "authorization") {
		t.Fatalf("desktop CORS = %d %#v", rec.Code, rec.Header())
	}
	req = httptest.NewRequest(http.MethodGet, "/g0litellama/v1/health", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	rec = httptest.NewRecorder()
	New(Options{DesktopSession: session}).Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("implicit desktop Vite origin = %d, want 403", rec.Code)
	}
}

func exchangeDesktopCapability(t *testing.T, handler http.Handler, capability string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, DesktopSessionPath, strings.NewReader(fmt.Sprintf(`{"capability":%q}`, capability)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func webSocketHandshakeStatus(t *testing.T, rawURL string, origin string, cookie string) int {
	t.Helper()
	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.Dial("tcp", parsed.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	cookieHeader := ""
	if cookie != "" {
		cookieHeader = "Cookie: " + cookie + "\r\n"
	}
	request := fmt.Sprintf(
		"GET /g0litellama/v1/ws HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\nOrigin: %s\r\n%s\r\n",
		parsed.Host,
		origin,
		cookieHeader,
	)
	if _, err := io.WriteString(conn, request); err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	return response.StatusCode
}

type countingReader struct {
	reader io.Reader
	reads  int
}

func (r *countingReader) Read(p []byte) (int, error) {
	r.reads++
	return r.reader.Read(p)
}
