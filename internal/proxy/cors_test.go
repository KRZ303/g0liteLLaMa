package proxy_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"g0litellama/internal/proxy"
	"g0litellama/internal/server"
)

func TestProxyKeepsOnlyCoreCORSHeaders(t *testing.T) {
	t.Parallel()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Expose-Headers", "X-Request-Id")
		w.Header().Set("X-Request-Id", "upstream")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)

	upstreamProxy, err := proxy.New(upstream.URL)
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	const origin = "http://127.0.0.1:5173"
	core := server.New(server.Options{Proxy: upstreamProxy, AllowedOrigins: []string{origin}})
	t.Cleanup(core.Close)

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Header.Set("Origin", origin)
	rec := httptest.NewRecorder()
	core.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if origins := rec.Header().Values("Access-Control-Allow-Origin"); len(origins) != 1 || origins[0] != origin {
		t.Fatalf("allowed origins = %q, want only %q", origins, origin)
	}
	if values := rec.Header().Values("Access-Control-Expose-Headers"); len(values) != 0 {
		t.Fatalf("upstream CORS headers reached the client: %q", values)
	}
	if got := rec.Header().Get("X-Request-Id"); got != "upstream" {
		t.Fatalf("request ID = %q, want upstream", got)
	}
}
