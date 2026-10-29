package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestNewBoundsOnlyRunnerTargetedResponseHeaderWait(t *testing.T) {
	t.Parallel()

	p, err := New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	transport, ok := p.Transport().(*runnerTargetRoundTripper)
	if !ok {
		t.Fatalf("transport = %T, want *runnerTargetRoundTripper", p.Transport())
	}
	global, ok := transport.global.(*http.Transport)
	if !ok {
		t.Fatalf("global transport = %T, want *http.Transport", transport.global)
	}
	if global.ResponseHeaderTimeout != 0 {
		t.Fatalf("global response header timeout = %s, want unbounded", global.ResponseHeaderTimeout)
	}
	targeted, ok := transport.targeted.(*http.Transport)
	if !ok {
		t.Fatalf("targeted transport = %T, want *http.Transport", transport.targeted)
	}
	if targeted.ResponseHeaderTimeout != defaultResponseHeaderTimeout {
		t.Fatalf("targeted response header timeout = %s, want %s", targeted.ResponseHeaderTimeout, defaultResponseHeaderTimeout)
	}
}

func TestProxyStripsClientCredentials(t *testing.T) {
	t.Parallel()

	var sawAuthorization, sawCookie, sawProxyAuthorization string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuthorization = r.Header.Get("Authorization")
		sawCookie = r.Header.Get("Cookie")
		sawProxyAuthorization = r.Header.Get("Proxy-Authorization")
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	proxy, err := New(upstream.URL)
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("Cookie", "g0litellama_session=secret")
	req.Header.Set("Proxy-Authorization", "Basic secret")
	proxy.ServeHTTP(httptest.NewRecorder(), req)

	if sawAuthorization != "" || sawCookie != "" || sawProxyAuthorization != "" {
		t.Fatalf("upstream saw credentials: authorization=%q cookie=%q proxy=%q", sawAuthorization, sawCookie, sawProxyAuthorization)
	}
}

func TestProxyStripsAbsoluteFormURLCredentials(t *testing.T) {
	t.Parallel()

	var sawAuthorization string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuthorization = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	proxy, err := New(upstream.URL)
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "http://user:secret@upstream.invalid/v1/chat/completions", strings.NewReader("{}"))
	proxy.ServeHTTP(httptest.NewRecorder(), req)

	if sawAuthorization != "" {
		t.Fatalf("upstream saw absolute-form credentials: authorization=%q", sawAuthorization)
	}
}

func TestValidateTargetAcceptsLoopback(t *testing.T) {
	t.Parallel()

	if _, err := ValidateTarget("http://127.0.0.1:8080"); err != nil {
		t.Fatalf("ValidateTarget rejected a plain loopback target: %v", err)
	}
}

func TestProxyForwardsV1Requests(t *testing.T) {
	t.Parallel()

	var sawPath string
	var sawBody string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}

		sawPath = r.URL.Path
		sawBody = string(body)
		w.Header().Set("content-type", "text/event-stream")
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer upstream.Close()

	proxy, err := New(upstream.URL)
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}

	req := httptest.NewRequest(
		http.MethodPost,
		"/v1/chat/completions",
		strings.NewReader(`{"stream":true}`),
	)
	rec := httptest.NewRecorder()

	proxy.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if sawPath != "/v1/chat/completions" {
		t.Fatalf("upstream path = %q", sawPath)
	}
	if sawBody != `{"stream":true}` {
		t.Fatalf("upstream body = %q", sawBody)
	}
	if rec.Body.String() != "data: [DONE]\n\n" {
		t.Fatalf("response body = %q", rec.Body.String())
	}
}

func TestProxyRecordsUpstreamFailure(t *testing.T) {
	t.Parallel()

	proxy, err := New("http://127.0.0.1:1")
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	rec := httptest.NewRecorder()

	proxy.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadGateway)
	}
	if proxy.LastError() == "" {
		t.Fatal("expected last upstream error")
	}
}

func TestProxyUsesTargetResolverPerRequest(t *testing.T) {
	t.Parallel()

	var saw []string
	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		saw = append(saw, "main:"+r.URL.Path)
		_, _ = w.Write([]byte("main"))
	}))
	defer main.Close()
	embedding := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		saw = append(saw, "embedding:"+r.URL.Path)
		_, _ = w.Write([]byte("embedding"))
	}))
	defer embedding.Close()

	proxy, err := New(main.URL)
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	proxy.SetTargetResolver(func(r *http.Request) (string, bool) {
		if r.URL.Path == "/v1/embeddings" {
			return embedding.URL, true
		}
		return "", false
	})

	req := httptest.NewRequest(http.MethodPost, "/v1/embeddings", nil)
	rec := httptest.NewRecorder()
	proxy.ServeHTTP(rec, req)

	if rec.Body.String() != "embedding" {
		t.Fatalf("response = %q, want embedding", rec.Body.String())
	}
	if len(saw) != 1 || saw[0] != "embedding:/v1/embeddings" {
		t.Fatalf("requests = %#v, want only embedding upstream", saw)
	}
	if got := proxy.TargetForPath("/v1/embeddings"); got != embedding.URL {
		t.Fatalf("target for embeddings = %q, want embedding URL", got)
	}
	if got := proxy.TargetForPath("/v1/chat/completions"); got != main.URL {
		t.Fatalf("target for chat = %q, want main URL", got)
	}
}

func TestProxyResolverInvalidTargetFailsClosed(t *testing.T) {
	fallbackHits := 0
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackHits++
		_, _ = w.Write([]byte("fallback"))
	}))
	defer fallback.Close()

	proxy, err := New(fallback.URL)
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	proxy.SetTargetResolver(func(*http.Request) (string, bool) {
		return "http://[::1", true
	})

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	rec := httptest.NewRecorder()
	proxy.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadGateway)
	}
	if fallbackHits != 0 {
		t.Fatalf("fallback hits = %d, want 0", fallbackHits)
	}
	if !strings.Contains(proxy.LastError(), "invalid upstream target") {
		t.Fatalf("last error = %q, want invalid upstream target", proxy.LastError())
	}
}

func TestProxyPreservesTargetPathPrefix(t *testing.T) {
	tests := []struct {
		name            string
		prefix          string
		path            string
		query           string
		wantPath        string
		wantEscapedPath string
		wantRequestURI  string
		wantQuery       string
	}{
		{name: "empty prefix", path: "/v1/chat/completions", wantPath: "/v1/chat/completions"},
		{name: "empty prefix trailing slash", path: "/v1/models/", wantPath: "/v1/models/"},
		{name: "single prefix segment", prefix: "/base", path: "/v1/chat/completions", wantPath: "/base/v1/chat/completions"},
		{name: "prefixed incoming trailing slash", prefix: "/base", path: "/v1/models/", wantPath: "/base/v1/models/"},
		{name: "multi segment prefix", prefix: "/api/openai/", path: "/v1/chat/completions", wantPath: "/api/openai/v1/chat/completions"},
		{name: "query parameters", prefix: "/base", path: "/v1/models", query: "limit=20&after=model-1", wantPath: "/base/v1/models", wantQuery: "limit=20&after=model-1"},
		{name: "escaped path", prefix: "/base", path: "/v1/files/a%2Fb", wantPath: "/base/v1/files/a/b", wantEscapedPath: "/base/v1/files/a%2Fb", wantRequestURI: "/base/v1/files/a%2Fb"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var sawPath string
			var sawEscapedPath string
			var sawRequestURI string
			var sawQuery string
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sawPath = r.URL.Path
				sawEscapedPath = r.URL.EscapedPath()
				sawRequestURI = r.RequestURI
				sawQuery = r.URL.RawQuery
				w.WriteHeader(http.StatusNoContent)
			}))
			defer upstream.Close()

			p, err := New(upstream.URL + tt.prefix)
			if err != nil {
				t.Fatalf("new proxy: %v", err)
			}
			target := tt.path
			if tt.query != "" {
				target += "?" + tt.query
			}
			req := httptest.NewRequest(http.MethodGet, target, nil)
			if tt.wantEscapedPath != "" {
				req.URL = &url.URL{Scheme: "http", Host: "example.com", Path: "/v1/files/a/b", RawPath: tt.path}
			}
			rec := httptest.NewRecorder()

			p.ServeHTTP(rec, req)

			if rec.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
			}
			if sawPath != tt.wantPath {
				t.Fatalf("upstream path = %q, want %q", sawPath, tt.wantPath)
			}
			wantEscapedPath := tt.wantEscapedPath
			if wantEscapedPath == "" {
				wantEscapedPath = tt.wantPath
			}
			if sawEscapedPath != wantEscapedPath {
				t.Fatalf("upstream escaped path = %q, want %q", sawEscapedPath, wantEscapedPath)
			}
			if tt.wantRequestURI != "" && sawRequestURI != tt.wantRequestURI {
				t.Fatalf("upstream request URI = %q, want %q", sawRequestURI, tt.wantRequestURI)
			}
			if sawQuery != tt.wantQuery {
				t.Fatalf("upstream query = %q, want %q", sawQuery, tt.wantQuery)
			}
		})
	}
}
