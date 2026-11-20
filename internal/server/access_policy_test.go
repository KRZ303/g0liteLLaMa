package server

import (
	"context"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"g0litellama/internal/accesspolicy"
	"g0litellama/internal/account"
	"g0litellama/internal/proxy"
)

func TestServiceAccessAdmissionAndTrustedSession(t *testing.T) {
	const listener = "192.0.2.10:9379"
	const origin = "http://" + listener
	const operator = "192.0.2.21:43500"
	const secondOperator = "192.0.2.22:43500"
	const inferenceClient = "192.0.2.23:43500"
	const unlisted = "192.0.2.24:43500"
	const webSocketPath = "/g0litellama/v1/ws"
	const eventStreamPath = "/g0litellama/v1/events/stream"
	const inferencePath = "/v1/embeddings"

	policy, err := accesspolicy.Parse(
		[]string{"192.0.2.21", "192.0.2.22", "192.0.2.23"},
		[]string{"192.0.2.21", "192.0.2.22"},
	)
	if err != nil {
		t.Fatal(err)
	}
	accounts := account.NewStore(t.TempDir())
	if err := accounts.SetPassword(accountTestUser, testPassword(t)); err != nil {
		t.Fatal(err)
	}
	record, err := accounts.Load()
	if err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != inferencePath || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("fixture inference received an unexpected path or credentials")
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)
	destination, err := proxy.New(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	s := New(Options{
		AccessPolicy: policy,
		Account:      accounts,
		Proxy:        destination,
		UIAssets:     fstest.MapFS{"index.html": {Data: []byte("test UI")}},
	})
	t.Cleanup(s.Close)
	handler := s.Handler()

	newRequest := func(method, path, peer string) *http.Request {
		request := httptest.NewRequest(method, origin+path, nil)
		request.RemoteAddr = peer
		request.Header.Set("Origin", origin)
		local := &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 9379}
		return request.WithContext(context.WithValue(request.Context(), http.LocalAddrContextKey, local))
	}
	serve := func(request *http.Request) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	for _, target := range []struct{ method, path string }{
		{http.MethodGet, "/"},
		{http.MethodGet, healthPath},
		{http.MethodGet, accountTestStatusPath},
		{http.MethodGet, eventStreamPath},
		{http.MethodGet, webSocketPath},
		{http.MethodPost, inferencePath},
		{http.MethodOptions, inferencePath},
	} {
		request := newRequest(target.method, target.path, unlisted)
		request.Header.Set("Forwarded", "for=192.0.2.21")
		request.Header.Set("X-Forwarded-For", "192.0.2.21")
		request.Header.Set("X-Real-IP", "192.0.2.21")
		request.Header.Set("Authorization", "Bearer "+record.APIKey)
		if target.path == webSocketPath {
			request.Header.Set("Upgrade", "websocket")
			request.Header.Set("Connection", "Upgrade")
		}
		if response := serve(request); response.Code != http.StatusForbidden {
			t.Errorf("unlisted %s %s = %d, want 403", target.method, target.path, response.Code)
		}
	}

	for _, peer := range []string{operator, secondOperator} {
		response := serve(newRequest(http.MethodGet, accountPath, peer))
		if response.Code != http.StatusUnauthorized || !strings.Contains(response.Body.String(), `"code":"trusted_login_required"`) {
			t.Fatalf("trusted peer account hint status = %d: %s", response.Code, response.Body)
		}
	}
	issued := serve(newRequest(http.MethodPost, accountTrustedLoginPath, operator))
	cookies := issued.Result().Cookies()
	if issued.Code != http.StatusNoContent || len(cookies) != 1 || issued.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("trusted peer login status = %d, want 204 and one protected cookie", issued.Code)
	}
	cookie := cookies[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Domain != "" || cookie.Secure {
		t.Fatal("trusted login cookie flags or scope do not describe direct HTTP")
	}
	validSession := newRequest(http.MethodGet, accountTestStatusPath, "192.0.2.21:43501")
	validSession.AddCookie(cookie)
	if response := serve(validSession); response.Code != http.StatusOK {
		t.Fatalf("trusted session control read status = %d, want 200", response.Code)
	}

	for _, peer := range []string{inferenceClient, secondOperator} {
		for _, route := range []string{accountTestStatusPath, eventStreamPath, webSocketPath} {
			request := newRequest(http.MethodGet, route, peer)
			request.AddCookie(cookie)
			request.Header.Set("X-Forwarded-For", "192.0.2.21")
			if response := serve(request); response.Code != http.StatusUnauthorized {
				t.Errorf("trusted session replay %s = %d, want 401", route, response.Code)
			}
		}
	}
	request := newRequest(http.MethodPost, accountTrustedLoginPath, inferenceClient)
	request.Header.Set("X-Forwarded-For", "192.0.2.21")
	if response := serve(request); response.Code != http.StatusUnauthorized || len(response.Result().Cookies()) != 0 {
		t.Fatalf("untrusted allowlisted peer login status = %d, want 401 without a cookie", response.Code)
	}
	for _, target := range []struct {
		method, path string
		expected     int
	}{
		{http.MethodPost, inferencePath, http.StatusOK},
		{http.MethodGet, accountTestStatusPath, http.StatusUnauthorized},
		{http.MethodGet, eventStreamPath, http.StatusUnauthorized},
		{http.MethodGet, webSocketPath, http.StatusUnauthorized},
	} {
		request := newRequest(target.method, target.path, inferenceClient)
		request.Header.Set("Authorization", "Bearer "+record.APIKey)
		if response := serve(request); response.Code != target.expected {
			t.Errorf("inference key %s %s = %d, want %d", target.method, target.path, response.Code, target.expected)
		}
	}

	const foreignOrigin = "http://foreign.example:9379"
	foreign := newRequest(http.MethodPost, accountTrustedLoginPath, operator)
	foreign.Header.Set("Origin", foreignOrigin)
	if response := serve(foreign); response.Code != http.StatusForbidden {
		t.Fatalf("foreign origin login status = %d, want 403", response.Code)
	}
	mismatchedHost := newRequest(http.MethodPost, accountTrustedLoginPath, operator)
	mismatchedHost.Host = "foreign.example:9379"
	mismatchedHost.Header.Set("Origin", foreignOrigin)
	if response := serve(mismatchedHost); response.Code != http.StatusUnauthorized {
		t.Fatalf("non-local Host login status = %d, want 401", response.Code)
	}
}

func TestServiceTrustedSessionThroughLiveWebSocket(t *testing.T) {
	policy, err := accesspolicy.Parse([]string{"127.0.0.1"}, []string{"127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	accounts := account.NewStore(t.TempDir())
	if err := accounts.SetPassword(accountTestUser, testPassword(t)); err != nil {
		t.Fatal(err)
	}
	s := New(Options{AccessPolicy: policy, Account: accounts})
	t.Cleanup(s.Close)
	server := httptest.NewServer(s.Handler())
	t.Cleanup(server.Close)

	request, err := http.NewRequest(http.MethodPost, server.URL+accountTrustedLoginPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Origin", server.URL)
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	cookies := response.Cookies()
	if response.StatusCode != http.StatusNoContent || len(cookies) != 1 {
		t.Fatalf("login status = %d, want 204 and a cookie", response.StatusCode)
	}
	client := dialTestWebSocketWithOriginAndCookie(t, server.URL, "/g0litellama/v1/ws", server.URL, cookies[0].String())
	defer client.Close()
	client.WriteJSON(t, map[string]any{
		"type":       "api.request",
		"id":         "control",
		"method":     "POST",
		"path":       "/g0litellama/v1/actions",
		"headers":    map[string]string{"Content-Type": "application/json"},
		"bodyBase64": base64.StdEncoding.EncodeToString([]byte(`{"type":"ui:select-tab","payload":{"tab_id":"models"}}`)),
	})
	readWebSocketAPIResponse(t, client, "control")
}
