package server

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"g0litellama/internal/account"
	"g0litellama/internal/platform"
	"g0litellama/internal/proxy"
	"g0litellama/internal/store"
)

const accountTestUser = "operator"
const accountTestStatusPath = "/g0litellama/v1/status"

func testPassword(t *testing.T) string {
	t.Helper()
	password := make([]byte, 32)
	if _, err := rand.Read(password); err != nil {
		t.Fatal("generate disposable test password")
	}
	return base64.RawURLEncoding.EncodeToString(password)
}

func sendAccountTestRequest(t *testing.T, h http.Handler, method, route string, input any, cookie *http.Cookie, bearer string) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			t.Fatal("encode disposable account request")
		}
		body = bytes.NewReader(data)
	}
	req := httptest.NewRequest(method, route, body)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func testLogin(t *testing.T, handler http.Handler, password string) *http.Cookie {
	t.Helper()
	input := accountCredentials{Username: accountTestUser, Password: password}
	result := sendAccountTestRequest(t, handler, http.MethodPost, accountLoginPath, input, nil, "")
	cookies := result.Result().Cookies()
	if result.Code != http.StatusNoContent || len(cookies) != 1 || result.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("login status %d, expected protected cookie", result.Code)
	}
	cookie := cookies[0]
	if cookie.Name != sessionCookieName || !cookie.HttpOnly || cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.Domain != "" || cookie.Path != "/" {
		t.Fatal("login cookie flag or scope mismatch")
	}
	return cookie
}

func TestAccountLoginThroughHTTPSProxySetsSecureCookie(t *testing.T) {
	accounts := account.NewStore(t.TempDir())
	credentials := accountCredentials{Username: accountTestUser, Password: testPassword(t)}
	if err := accounts.SetPassword(credentials.Username, credentials.Password); err != nil {
		t.Fatal("create disposable account")
	}
	body, err := json.Marshal(credentials)
	if err != nil {
		t.Fatal("encode disposable login")
	}
	s := New(Options{Account: accounts})
	t.Cleanup(s.Close)
	req := httptest.NewRequest(http.MethodPost, "http://workbench.example"+accountLoginPath, bytes.NewReader(body))
	req.Header.Set("Origin", "https://workbench.example")
	response := httptest.NewRecorder()
	s.Handler().ServeHTTP(response, req)
	cookies := response.Result().Cookies()
	if response.Code != http.StatusNoContent || len(cookies) != 1 || !cookies[0].Secure {
		t.Fatalf("HTTPS proxy login status %d, expected Secure cookie", response.Code)
	}
}

func TestEmbeddedUIRejectsDefaultViteSessionOrigins(t *testing.T) {
	accounts := account.NewStore(t.TempDir())
	password := testPassword(t)
	if err := accounts.SetPassword(accountTestUser, password); err != nil {
		t.Fatal("create disposable account")
	}
	const viteOrigin = "http://127.0.0.1:5173"
	assets := fstest.MapFS{"index.html": {Data: []byte("test UI")}}
	for _, test := range []struct {
		allowed []string
		origin  string
		status  int
	}{
		{nil, viteOrigin, http.StatusForbidden},
		{nil, "http://localhost:5173", http.StatusForbidden},
		{nil, "http://127.0.0.1:9379", http.StatusOK},
		{[]string{viteOrigin}, viteOrigin, http.StatusOK},
	} {
		s := New(Options{Account: accounts, UIAssets: assets, AllowedOrigins: test.allowed})
		t.Cleanup(s.Close)
		h := s.Handler()
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9379"+accountTestStatusPath, nil)
		req.AddCookie(testLogin(t, h, password))
		req.Header.Set("Origin", test.origin)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != test.status {
			t.Fatalf("Origin %s with configured origins %v returned %d, want %d", test.origin, test.allowed, rec.Code, test.status)
		}
	}
}

func TestOpenAIProxyRejectsPathsOutsideNamespace(t *testing.T) {
	var upstreamRequests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamRequests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)
	destination, err := proxy.New(upstream.URL)
	if err != nil {
		t.Fatal("create disposable upstream")
	}
	accounts := account.NewStore(t.TempDir())
	password := testPassword(t)
	if err := accounts.SetPassword(accountTestUser, password); err != nil {
		t.Fatal("create disposable account")
	}
	record, err := accounts.Load()
	if err != nil {
		t.Fatal("read disposable account")
	}
	s := New(Options{Account: accounts, Proxy: destination})
	t.Cleanup(s.Close)
	h := s.Handler()
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	cookie := testLogin(t, h, password)
	ws := dialTestWebSocketWithOriginAndCookie(t, server.URL, "/g0litellama/v1/ws", server.URL, cookie.String())
	defer ws.Close()
	for _, requestPath := range []string{"/v1/..%2fprops", "/v1/%2e%2e/slots"} {
		if rec := sendAccountTestRequest(t, h, http.MethodGet, requestPath, nil, nil, record.APIKey); rec.Code != http.StatusBadRequest {
			t.Errorf("HTTP proxy path %s returned %d, want 400", requestPath, rec.Code)
		}
		ws.WriteJSON(t, map[string]any{"id": requestPath, "type": "api.request", "path": requestPath})
		if status := readAPIResponse(t, ws, requestPath).status; status != http.StatusBadRequest {
			t.Errorf("WebSocket proxy path %s returned %d, want 400", requestPath, status)
		}
	}
	if upstreamRequests.Load() != 0 {
		t.Fatal("out-of-scope proxy request reached the upstream")
	}
}

func TestAccountCredentialRoutesAndKeyRotation(t *testing.T) {
	var upstreamRequests atomic.Int32
	var upstreamCredential atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamRequests.Add(1)
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			upstreamCredential.Store(true)
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)
	destination, err := proxy.New(upstream.URL)
	if err != nil {
		t.Fatal("create disposable upstream")
	}
	root := t.TempDir()
	accounts := account.NewStore(root)
	password := testPassword(t)
	if err := accounts.SetPassword(accountTestUser, password); err != nil {
		t.Fatal("create disposable account")
	}
	record, err := accounts.Load()
	if err != nil {
		t.Fatal("read disposable account")
	}
	s := New(Options{Account: accounts, Proxy: destination, ServeUI: true})
	t.Cleanup(s.Close)
	h := s.Handler()
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, healthPath, http.StatusOK},
		{http.MethodGet, accountPath, http.StatusUnauthorized},
		{http.MethodPost, DesktopSessionPath, http.StatusNotFound},
		{http.MethodGet, accountTestStatusPath, http.StatusUnauthorized},
		{http.MethodGet, "/g0litellama/v1/events/stream", http.StatusUnauthorized},
		{http.MethodGet, "/g0litellama/v1/ws", http.StatusUnauthorized},
		{http.MethodPost, "/v1/chat/completions", http.StatusUnauthorized},
	} {
		result := sendAccountTestRequest(t, h, tc.method, tc.path, nil, nil, "")
		if result.Code != tc.status {
			t.Fatalf("%s %s status %d, want %d", tc.method, tc.path, result.Code, tc.status)
		}
	}
	if upstreamRequests.Load() != 0 {
		t.Fatal("unauthorized request reached the upstream")
	}
	if rec := sendAccountTestRequest(t, h, http.MethodGet, accountTestStatusPath, nil, nil, record.APIKey); rec.Code != http.StatusUnauthorized {
		t.Fatalf("API key control request status %d, want 401", rec.Code)
	}
	wrong := accountCredentials{Username: accountTestUser, Password: testPassword(t)}
	if rec := sendAccountTestRequest(t, h, http.MethodPost, accountLoginPath, wrong, nil, ""); rec.Code != http.StatusUnauthorized || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("wrong-password login status %d, want 401 without a cookie", rec.Code)
	}
	cookie := testLogin(t, h, password)
	for _, client := range []struct {
		cookie *http.Cookie
		bearer string
	}{{cookie: cookie}, {bearer: record.APIKey}} {
		if rec := sendAccountTestRequest(t, h, http.MethodPost, "/v1/chat/completions", nil, client.cookie, client.bearer); rec.Code != http.StatusOK {
			t.Fatalf("authenticated proxy request status %d", rec.Code)
		}
	}
	if upstreamRequests.Load() != 2 || upstreamCredential.Load() {
		t.Fatal("runner did not receive both requests without secrets")
	}
	rotation := sendAccountTestRequest(t, h, http.MethodPost, accountAPIKeyPath, nil, cookie, "")
	var key struct {
		APIKey string `json:"apiKey"`
	}
	if rotation.Code != http.StatusOK || rotation.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(rotation.Body.Bytes(), &key) != nil || key.APIKey == "" || key.APIKey == record.APIKey {
		t.Fatalf("API key rotation status %d, expected a new non-cacheable key", rotation.Code)
	}
	assertProxyKey := func(value string, status int) {
		t.Helper()
		if rec := sendAccountTestRequest(t, h, http.MethodPost, "/v1/chat/completions", nil, nil, value); rec.Code != status {
			t.Fatalf("API key request status %d, want %d", rec.Code, status)
		}
	}
	assertProxyKey(record.APIKey, http.StatusUnauthorized)
	assertProxyKey(key.APIKey, http.StatusOK)
	nextKey, err := account.NewStore(root).RotateAPIKey()
	if err != nil {
		t.Fatal("rotate disposable API key")
	}
	assertProxyKey(key.APIKey, http.StatusUnauthorized)
	assertProxyKey(nextKey, http.StatusOK)
}

func TestDesktopAccountSetupRequiresHandoff(t *testing.T) {
	accounts := account.NewStore(t.TempDir())
	desktop, token, err := NewDesktopSessionToken()
	if err != nil {
		t.Fatal("create disposable desktop session")
	}
	s := New(Options{Account: accounts, DesktopSession: desktop})
	t.Cleanup(s.Close)
	h := s.Handler()
	credentials := accountCredentials{Username: accountTestUser, Password: testPassword(t)}
	if rec := sendAccountTestRequest(t, h, http.MethodPost, accountPath, credentials, nil, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous account creation status %d", rec.Code)
	}
	if rec := sendAccountTestRequest(t, h, http.MethodGet, accountPath, nil, nil, token); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"configured":false}` {
		t.Fatalf("unconfigured desktop account metadata status %d or unexpected payload", rec.Code)
	}
	if rec := sendAccountTestRequest(t, h, http.MethodGet, accountTestStatusPath, nil, nil, token); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unconfigured desktop workspace status %d", rec.Code)
	}
	short := accountCredentials{Username: credentials.Username, Password: credentials.Password[:7]}
	if rec := sendAccountTestRequest(t, h, http.MethodPost, accountPath, short, nil, token); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "at least 8 characters") {
		t.Fatalf("short-password account creation status %d or missing validation message", rec.Code)
	}
	if rec := sendAccountTestRequest(t, h, http.MethodPost, accountPath, credentials, nil, token); rec.Code != http.StatusNoContent {
		t.Fatalf("desktop account creation status %d", rec.Code)
	}
	if rec := sendAccountTestRequest(t, h, http.MethodGet, accountTestStatusPath, nil, nil, token); rec.Code != http.StatusOK {
		t.Fatalf("configured desktop workspace status %d", rec.Code)
	}
	if rec := sendAccountTestRequest(t, h, http.MethodPost, accountPath, credentials, nil, token); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate desktop account creation status %d", rec.Code)
	}
	storage := t.TempDir()
	input := accountCreationRequest{accountCredentials: credentials, Storage: &platform.HostConfigurationUpdate{ApplicationHome: &storage}}
	if rec := sendAccountTestRequest(t, h, http.MethodPost, accountPath, input, nil, token); rec.Code != http.StatusConflict {
		t.Fatalf("configured desktop accepted first-run storage: %d", rec.Code)
	}
	cookie := testLogin(t, h, credentials.Password)
	if rec := sendAccountTestRequest(t, h, http.MethodPost, accountPath, credentials, cookie, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("login-session account creation status %d", rec.Code)
	}
}

func TestFirstRunDesktopSessionOnlyServesSetup(t *testing.T) {
	userHome := t.TempDir()
	t.Setenv("HOME", userHome)
	t.Setenv("USERPROFILE", userHome)
	appHome := filepath.Join(userHome, ".g0liteLLaMa")
	configuration := platform.NewHostConfigurationService(platform.HostConfigurationOptions{
		Current: platform.ApplicationHome{Path: appHome, DefaultPath: appHome, ConfigPath: filepath.Join(appHome, "config.json")},
	})
	accounts := account.NewStore(appHome)
	desktop, token, err := NewDesktopSessionToken()
	if err != nil {
		t.Fatal("create disposable desktop session")
	}
	s := New(Options{
		Account: accounts, DesktopSession: desktop, HostConfiguration: configuration,
		NativeHost: &fakeNativeHost{path: userHome, found: true},
		UIAssets:   fstest.MapFS{"index.html": {Data: []byte("first-run setup")}},
		FirstRunSetup: func(username, password string, storage platform.HostConfigurationUpdate) error {
			t.Error("authorization check unexpectedly invoked account setup")
			return account.ErrInvalidInput
		},
	})
	t.Cleanup(s.Close)
	h := s.Handler()
	// Use a cookie to exercise the same handoff as the webview.
	handoff := sendAccountTestRequest(t, h, http.MethodPost, DesktopSessionPath, nil, nil, token)
	cookies := handoff.Result().Cookies()
	if handoff.Code != http.StatusNoContent || len(cookies) != 1 {
		t.Fatal("desktop handoff did not issue its cookie")
	}
	cookie := cookies[0]
	credentials := accountCredentials{Username: accountTestUser, Password: testPassword(t)}
	if err := accounts.Create(credentials.Username, credentials.Password); err != nil {
		t.Fatal("create an account through another entry point while setup is open")
	}
	record, err := accounts.Load()
	if err != nil {
		t.Fatal("read externally created account")
	}
	for _, tc := range []struct {
		method, route string
		cookie        *http.Cookie
		bearer        string
		want          int
	}{
		{http.MethodGet, "/", nil, "", http.StatusOK},
		{http.MethodGet, healthPath, nil, "", http.StatusOK},
		{http.MethodGet, accountPath, cookie, "", http.StatusOK},
		{http.MethodGet, hostConfigurationPath, cookie, "", http.StatusOK},
		{http.MethodPost, nativeSelectDirectoryPath, cookie, "", http.StatusOK},
		{http.MethodPost, nativeQuitPath, cookie, "", http.StatusAccepted},
		{http.MethodGet, hostConfigurationPath, nil, "", http.StatusUnauthorized},
		{http.MethodPost, nativeSelectDirectoryPath, nil, record.APIKey, http.StatusUnauthorized},
		{http.MethodPost, nativeQuitPath, nil, "", http.StatusUnauthorized},
		{http.MethodPost, accountPath, nil, "", http.StatusUnauthorized},
		{http.MethodPost, accountLoginPath, nil, "", http.StatusUnauthorized},
		{http.MethodPatch, hostConfigurationPath, cookie, "", http.StatusMethodNotAllowed},
		{http.MethodGet, accountTestStatusPath, cookie, "", http.StatusNotFound},
		{http.MethodGet, "/g0litellama/v1/ws", cookie, "", http.StatusNotFound},
		{http.MethodGet, "/v1/models", cookie, "", http.StatusNotFound},
		{http.MethodGet, "/v1/models", nil, record.APIKey, http.StatusUnauthorized},
	} {
		rec := sendAccountTestRequest(t, h, tc.method, tc.route, nil, tc.cookie, tc.bearer)
		if rec.Code != tc.want {
			t.Errorf("%s %s status = %d, want %d", tc.method, tc.route, rec.Code, tc.want)
		}
		if tc.route == accountPath && tc.method == http.MethodGet && strings.TrimSpace(rec.Body.String()) != `{"configured":false}` {
			t.Error("first-run handler advertised an account before the workspace was ready")
		}
	}
	hostile := httptest.NewRequest(http.MethodPost, accountPath, nil)
	hostile.AddCookie(cookie)
	hostile.Header.Set("Origin", "http://127.0.0.1:5173")
	rejected := httptest.NewRecorder()
	h.ServeHTTP(rejected, hostile)
	if rejected.Code != http.StatusForbidden {
		t.Fatalf("undeclared Vite origin status = %d, want 403", rejected.Code)
	}
}

func TestFirstRunAccountRequestPassesOptionalStorageAndReturnsSafeErrors(t *testing.T) {
	desktop, token, err := NewDesktopSessionToken()
	if err != nil {
		t.Fatal("create disposable desktop session")
	}
	credentials := accountCredentials{Username: accountTestUser, Password: testPassword(t)}
	chosenHome := filepath.Join(t.TempDir(), ".g0litellama")
	var setupErr error
	var lastStorage platform.HostConfigurationUpdate
	var setupCalls int
	s := New(Options{DesktopSession: desktop, FirstRunSetup: func(username, password string, storage platform.HostConfigurationUpdate) error {
		setupCalls++
		lastStorage = storage
		if username != credentials.Username || password != credentials.Password {
			t.Error("account setup did not receive the supplied test credentials")
		}
		return setupErr
	}})
	t.Cleanup(s.Close)
	h := s.Handler()
	for _, tc := range []struct {
		setupErr error
		status   int
		code     string
		message  string
	}{
		{fmt.Errorf("%w: application home parent must be writable", platform.ErrInvalidHostConfiguration), http.StatusBadRequest, "invalid_storage_path", "application home parent must be writable"},
		{account.ErrAccountExists, http.StatusConflict, "conflict", "account already exists"},
		{fmt.Errorf("private account store failure"), http.StatusInternalServerError, "internal_error", "account operation failed"},
		{nil, http.StatusNoContent, "", ""},
	} {
		setupErr = tc.setupErr
		input := accountCreationRequest{accountCredentials: credentials, Storage: &platform.HostConfigurationUpdate{ApplicationHome: &chosenHome}}
		rec := sendAccountTestRequest(t, h, http.MethodPost, accountPath, input, nil, token)
		if rec.Code != tc.status || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("setup status = %d, want %d with no-store", rec.Code, tc.status)
		}
		if lastStorage.ApplicationHome == nil || *lastStorage.ApplicationHome != chosenHome || lastStorage.ModelFolder != nil {
			t.Fatal("setup did not receive only the supplied storage field")
		}
		if tc.code != "" {
			var apiError ActionAPIError
			if err := json.Unmarshal(rec.Body.Bytes(), &apiError); err != nil || apiError.Code != tc.code || !strings.Contains(apiError.Message, tc.message) {
				t.Fatalf("setup error code = %q, want %q with expected message", apiError.Code, tc.code)
			}
		}
	}
	if rec := sendAccountTestRequest(t, h, http.MethodPost, accountPath, credentials, nil, token); rec.Code != http.StatusNoContent || lastStorage != (platform.HostConfigurationUpdate{}) {
		t.Fatalf("setup without storage status = %d, want 204 and no overrides", rec.Code)
	}
	if setupCalls != 5 {
		t.Fatalf("setup calls = %d, want 5", setupCalls)
	}
}

func TestLoginSessionsRevokedAcrossTransports(t *testing.T) {
	root := t.TempDir()
	accounts := account.NewStore(root)
	password := testPassword(t)
	if err := accounts.SetPassword(accountTestUser, password); err != nil {
		t.Fatal("create disposable account")
	}
	s := New(Options{Account: accounts, CommandBus: store.NewCommandBus(store.AppState{})})
	server := httptest.NewServer(s.Handler())
	t.Cleanup(server.Close)
	t.Cleanup(s.Close)
	h := s.Handler()
	for _, changeThroughUI := range []bool{true, false} {
		first := testLogin(t, h, password)
		second := testLogin(t, h, password)
		third := testLogin(t, h, password)
		logout := sendAccountTestRequest(t, h, http.MethodPost, accountLogoutPath, nil, third, "")
		if logout.Code != http.StatusNoContent || len(logout.Result().Cookies()) != 1 || logout.Result().Cookies()[0].MaxAge != -1 {
			t.Fatalf("logout status %d, expected cookie expiration", logout.Code)
		}
		if rec := sendAccountTestRequest(t, h, http.MethodGet, accountTestStatusPath, nil, third, ""); rec.Code != http.StatusUnauthorized {
			t.Fatalf("signed-out session status %d, want 401", rec.Code)
		}

		stream := openLoginTestEventStream(t, server.URL, first)
		ws := dialTestWebSocketWithOriginAndCookie(t, server.URL, "/g0litellama/v1/ws", server.URL, second.String())
		for route, status := range map[string]int{accountTestStatusPath: http.StatusOK, accountAPIKeyPath: http.StatusNotImplemented} {
			ws.WriteJSON(t, map[string]any{"id": "request", "type": "api.request", "path": route})
			if got := readAPIResponse(t, ws, "request").status; got != status {
				t.Fatalf("tunnel status %d, want %d", got, status)
			}
		}
		nextPassword := testPassword(t)
		if changeThroughUI {
			input := map[string]string{"currentPassword": password, "newPassword": nextPassword}
			if rec := sendAccountTestRequest(t, h, http.MethodPatch, accountPasswordPath, input, first, ""); rec.Code != http.StatusNoContent {
				t.Fatalf("password change status %d", rec.Code)
			}
		} else if err := account.NewStore(root).SetPassword(accountTestUser, nextPassword); err != nil {
			t.Fatal("change password through a separate account store")
		}
		password = nextPassword
		for _, cookie := range []*http.Cookie{first, second} {
			if rec := sendAccountTestRequest(t, h, http.MethodGet, accountTestStatusPath, nil, cookie, ""); rec.Code != http.StatusUnauthorized {
				t.Fatalf("password-revoked session status %d, want 401", rec.Code)
			}
		}
		// Bound closure after revocation, independently of password hashing time.
		deadline := time.AfterFunc(4*time.Second, func() { _ = stream.Body.Close() })
		_, readErr := io.Copy(io.Discard, stream.Body)
		closedInTime := deadline.Stop()
		if !closedInTime || readErr != nil {
			t.Fatalf("password-revoked event stream did not close in time: %v", readErr)
		}
		_ = stream.Body.Close()
		if err := ws.conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
			t.Fatal("set disposable WebSocket deadline")
		}
		if _, err := io.Copy(io.Discard, ws.r); err != nil {
			if timeout, ok := err.(net.Error); !ok || timeout.Timeout() {
				t.Fatal("password-revoked WebSocket did not close")
			}
		}
		ws.Close()
	}
}

func openLoginTestEventStream(t *testing.T, addr string, cookie *http.Cookie) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, addr+"/g0litellama/v1/events/stream", nil)
	if err != nil {
		t.Fatal("create event stream request")
	}
	req.AddCookie(cookie)
	transport := &http.Transport{ResponseHeaderTimeout: 4 * time.Second}
	t.Cleanup(transport.CloseIdleConnections)
	client := &http.Client{Transport: transport}
	response, err := client.Do(req)
	if err != nil {
		t.Fatal("start authenticated event stream")
	}
	t.Cleanup(func() { _ = response.Body.Close() })
	if response.StatusCode != http.StatusOK {
		t.Fatalf("authenticated event stream status %d", response.StatusCode)
	}
	return response
}
