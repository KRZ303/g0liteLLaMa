package server

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestDesktopSessionTokenAuthenticatesAPIRequests(t *testing.T) {
	session, token, err := NewDesktopSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	if decoded, err := base64.RawURLEncoding.DecodeString(token); err != nil || len(decoded) != desktopTokenBytes {
		t.Fatalf("token entropy = %d bytes, err=%v", len(decoded), err)
	}
	if _, other, err := NewDesktopSessionToken(); err != nil || other == token {
		t.Fatalf("second token duplicated first, err=%v", err)
	}

	srv := New(Options{DesktopSession: session})
	newRequest := func(authorization string) *http.Request {
		req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/health", nil)
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		return req
	}

	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newRequest("Bearer "+token))
	if rec.Code != http.StatusOK {
		t.Fatalf("bearer health = %d: %s", rec.Code, rec.Body.String())
	}

	cookieRec := httptest.NewRecorder()
	cookieReq := newRequest("")
	cookieReq.AddCookie(&http.Cookie{Name: desktopSessionCookieName, Value: token})
	srv.Handler().ServeHTTP(cookieRec, cookieReq)
	if cookieRec.Code != http.StatusOK {
		t.Fatalf("cookie health = %d: %s", cookieRec.Code, cookieRec.Body.String())
	}

	// A session created with a bearer token has no usable bootstrap capability.
	capabilityRec := exchangeDesktopCapability(t, srv.Handler(), token)
	if capabilityRec.Code != http.StatusUnauthorized {
		t.Fatalf("capability exchange on token session = %d", capabilityRec.Code)
	}

	session.Close()
	closedRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(closedRec, newRequest("Bearer "+token))
	if closedRec.Code != http.StatusUnauthorized {
		t.Fatalf("closed session bearer health = %d, want 401", closedRec.Code)
	}
}

func TestDesktopSessionTokenRejectsInvalidOrAbsentCredentials(t *testing.T) {
	session, token, err := NewDesktopSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Options{DesktopSession: session})
	const unauthorizedBody = "{\"error\":\"unauthorized\",\"code\":\"unauthorized\"}\n"

	for name, authorization := range map[string]string{
		"absent":        "",
		"wrong-token":   "Bearer wrong",
		"wrong-scheme":  "Basic " + token,
		"missing-token": "Bearer",
		"extra-fields":  "Bearer " + token + " extra",
		"empty-token":   "Bearer ",
	} {
		req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/health", nil)
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || rec.Body.String() != unauthorizedBody {
			t.Fatalf("%s = %d %q", name, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), token) {
			t.Fatalf("%s leaked the session token in the 401 body", name)
		}
	}
	if !session.authorized(token) {
		t.Fatal("session token stopped being authorized")
	}
}

func TestDesktopSessionTokenCookieUnaffected(t *testing.T) {
	session, capability, err := NewDesktopSession()
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Options{DesktopSession: session})
	exchange := exchangeDesktopCapability(t, srv.Handler(), capability)
	if exchange.Code != http.StatusNoContent {
		t.Fatalf("capability exchange = %d: %s", exchange.Code, exchange.Body.String())
	}
	cookies := exchange.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %d, want 1", len(cookies))
	}
	cookie := cookies[0]

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/health", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cookie health = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestDesktopTokenHandoffSurvivesDocumentReload(t *testing.T) {
	session, token, err := NewDesktopSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Options{DesktopSession: session})
	request := httptest.NewRequest(http.MethodPost, DesktopSessionPath, nil)
	request.Header.Set("Authorization", "Bearer "+token)
	exchange := httptest.NewRecorder()
	srv.Handler().ServeHTTP(exchange, request)
	if exchange.Code != http.StatusNoContent {
		t.Fatalf("handoff = %d", exchange.Code)
	}
	if exchange.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("handoff must not be cached")
	}
	var sessionCookie, marker *http.Cookie
	for _, cookie := range exchange.Result().Cookies() {
		if cookie.Name == desktopSessionCookieName {
			sessionCookie = cookie
		}
		if cookie.Name == "g0litellama_desktop" {
			marker = cookie
		}
	}
	if sessionCookie == nil || !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteStrictMode || sessionCookie.Path != "/" {
		t.Fatal("missing protected session cookie")
	}
	if marker == nil || marker.Value != "1" || strings.Contains(marker.Value, token) {
		t.Fatal("missing nonsecret desktop marker")
	}
	// A new document has no fragment or bearer header. Only the cookie remains.
	reloaded := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/health", nil)
	reloaded.AddCookie(sessionCookie)
	response := httptest.NewRecorder()
	srv.Handler().ServeHTTP(response, reloaded)
	if response.Code != http.StatusOK {
		t.Fatalf("reloaded health = %d", response.Code)
	}
	session.Close()
	closed := httptest.NewRecorder()
	srv.Handler().ServeHTTP(closed, reloaded)
	if closed.Code != http.StatusUnauthorized {
		t.Fatalf("closed cookie = %d", closed.Code)
	}
}

func TestDesktopTokenHandoffRejectsUntrustedOriginsAndCredentials(t *testing.T) {
	session, token, err := NewDesktopSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Options{DesktopSession: session})
	for _, test := range []struct {
		origin, authorization string
		status                int
	}{
		{"", "", http.StatusUnauthorized},
		{"", "Bearer wrong", http.StatusUnauthorized},
		{"https://untrusted.example", "Bearer " + token, http.StatusForbidden},
	} {
		request := httptest.NewRequest(http.MethodPost, DesktopSessionPath, nil)
		request.Header.Set("Authorization", test.authorization)
		request.Header.Set("Origin", test.origin)
		response := httptest.NewRecorder()
		srv.Handler().ServeHTTP(response, request)
		if response.Code != test.status || len(response.Result().Cookies()) != 0 {
			t.Fatalf("handoff status/cookies = %d/%d", response.Code, len(response.Result().Cookies()))
		}
	}
}

func TestDesktopWebSocketSubprotocolEcho(t *testing.T) {
	session, token, err := NewDesktopSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Options{DesktopSession: session, AllowedOrigins: []string{"http://127.0.0.1:5173"}})
	httpServer := httptest.NewServer(srv.Handler())
	t.Cleanup(httpServer.Close)

	for name, request := range map[string]struct {
		authorization string
		cookie        string
		offered       []string
	}{
		"cookie-and-protocol": {
			cookie:  desktopSessionCookieName + "=" + token,
			offered: []string{"chat", desktopWebSocketSubprotocolPrefix + token, "other"},
		},
		"bearer-and-protocol": {
			authorization: "Bearer " + token,
			offered:       []string{desktopWebSocketSubprotocolPrefix + token},
		},
		// Browsers cannot set headers on a WebSocket, so the subprotocol alone
		// must authenticate the upgrade.
		"protocol-only": {
			offered: []string{"chat", desktopWebSocketSubprotocolPrefix + token},
		},
	} {
		result := handshakeDesktopWebSocket(t, httpServer.URL, "http://127.0.0.1:5173", request.authorization, request.cookie, request.offered...)
		if result.status != http.StatusSwitchingProtocols {
			t.Fatalf("%s handshake = %d: %s", name, result.status, result.body)
		}
		if want := desktopWebSocketSubprotocolPrefix + token; result.subprotocol != want {
			t.Fatalf("%s echoed subprotocol = %q, want %q", name, result.subprotocol, want)
		}
	}

	// A cookie-authenticated upgrade that offers no desktop subprotocol stays
	// compatible with the previous handshake response.
	result := handshakeDesktopWebSocket(t, httpServer.URL, "http://127.0.0.1:5173", "", desktopSessionCookieName+"="+token)
	if result.status != http.StatusSwitchingProtocols {
		t.Fatalf("plain handshake = %d: %s", result.status, result.body)
	}
	if result.subprotocol != "" {
		t.Fatalf("plain handshake echoed subprotocol %q", result.subprotocol)
	}
}

func TestDesktopWebSocketSubprotocolRejectsWrongToken(t *testing.T) {
	session, token, err := NewDesktopSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Options{DesktopSession: session, AllowedOrigins: []string{"http://127.0.0.1:5173"}})
	httpServer := httptest.NewServer(srv.Handler())
	t.Cleanup(httpServer.Close)

	for name, request := range map[string]struct {
		authorization string
		cookie        string
	}{
		"wrong-protocol-token-with-cookie": {
			cookie: desktopSessionCookieName + "=" + token,
		},
		"wrong-protocol-token-without-cookie": {},
	} {
		wrong := desktopWebSocketSubprotocolPrefix + "wrong"
		result := handshakeDesktopWebSocket(t, httpServer.URL, "http://127.0.0.1:5173", request.authorization, request.cookie, "chat", wrong)
		if result.status != http.StatusUnauthorized {
			t.Fatalf("%s handshake = %d, want 401", name, result.status)
		}
		if result.subprotocol != "" {
			t.Fatalf("%s echoed subprotocol %q", name, result.subprotocol)
		}
		if result.body != "{\"error\":\"unauthorized\",\"code\":\"unauthorized\"}\n" {
			t.Fatalf("%s unauthorized body = %q", name, result.body)
		}
		if strings.Contains(result.body, token) || strings.Contains(result.body, wrong) {
			t.Fatalf("%s leaked a token in the 401 body", name)
		}
	}
}

func TestDesktopWebSocketWithoutCredentialsIsRejected(t *testing.T) {
	session, _, err := NewDesktopSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Options{DesktopSession: session, AllowedOrigins: []string{"http://127.0.0.1:5173"}})
	httpServer := httptest.NewServer(srv.Handler())
	t.Cleanup(httpServer.Close)

	result := handshakeDesktopWebSocket(t, httpServer.URL, "http://127.0.0.1:5173", "", "")
	if result.status != http.StatusUnauthorized {
		t.Fatalf("credential-less handshake = %d, want 401", result.status)
	}
	if result.subprotocol != "" {
		t.Fatalf("credential-less handshake echoed subprotocol %q", result.subprotocol)
	}
}

type desktopWebSocketHandshake struct {
	status      int
	subprotocol string
	body        string
}

func handshakeDesktopWebSocket(
	t *testing.T,
	rawURL string,
	origin string,
	authorization string,
	cookie string,
	protocols ...string,
) desktopWebSocketHandshake {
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

	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		t.Fatal(err)
	}
	var request strings.Builder
	fmt.Fprintf(&request, "GET /g0litellama/v1/ws HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n", parsed.Host)
	fmt.Fprintf(&request, "Sec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n", base64.StdEncoding.EncodeToString(keyBytes))
	fmt.Fprintf(&request, "Origin: %s\r\n", origin)
	if authorization != "" {
		fmt.Fprintf(&request, "Authorization: %s\r\n", authorization)
	}
	if cookie != "" {
		fmt.Fprintf(&request, "Cookie: %s\r\n", cookie)
	}
	if len(protocols) > 0 {
		fmt.Fprintf(&request, "Sec-WebSocket-Protocol: %s\r\n", strings.Join(protocols, ", "))
	}
	request.WriteString("\r\n")
	if _, err := io.WriteString(conn, request.String()); err != nil {
		t.Fatal(err)
	}

	response, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatal(err)
	}
	result := desktopWebSocketHandshake{
		status:      response.StatusCode,
		subprotocol: response.Header.Get("Sec-WebSocket-Protocol"),
	}
	if response.StatusCode != http.StatusSwitchingProtocols {
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		result.body = string(body)
	}
	_ = response.Body.Close()
	return result
}
