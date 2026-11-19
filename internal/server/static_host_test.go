package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"g0litellama/internal/proxy"
)

func TestStaticSPAHostRoutesCacheCSPAndCompression(t *testing.T) {
	modified := time.Unix(1_700_000_000, 0)
	assets := fstest.MapFS{
		"index.html":              {Data: []byte("<!doctype html><main>desktop</main>"), ModTime: modified},
		"assets/app.abc123.js":    {Data: []byte("console.log('plain')"), ModTime: modified},
		"assets/app.abc123.js.gz": {Data: []byte("compressed-js"), ModTime: modified},
		"assets/theme.abc123.css": {Data: []byte("body{color:black}"), ModTime: modified},
		"favicon.svg":             {Data: []byte("<svg></svg>"), ModTime: modified},
	}
	handler := New(Options{ServeUI: true, UIAssets: assets}).Handler()

	for _, route := range []string{"/", "/settings/runners"} {
		req := httptest.NewRequest(http.MethodGet, route, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "desktop") || rec.Header().Get("Cache-Control") != "no-cache" || rec.Header().Get("Content-Security-Policy") != desktopCSP {
			t.Fatalf("SPA %s = %d headers=%#v body=%q", route, rec.Code, rec.Header(), rec.Body.String())
		}
	}
	req := httptest.NewRequest(http.MethodHead, "/settings/runners", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 || rec.Header().Get("Cache-Control") != "no-cache" || rec.Header().Get("Content-Security-Policy") != desktopCSP {
		t.Fatalf("HEAD history fallback = %d headers=%#v body=%q", rec.Code, rec.Header(), rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/assets/app.abc123.js", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") || rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("asset = %d headers=%#v", rec.Code, rec.Header())
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("asset ETag missing")
	}
	req = httptest.NewRequest(http.MethodGet, "/assets/app.abc123.js", nil)
	req.Header.Set("If-None-Match", etag)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Fatalf("conditional asset = %d %q", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/assets/app.abc123.js", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "gzip" || rec.Body.String() != "compressed-js" || !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("compressed asset = %d headers=%#v body=%q", rec.Code, rec.Header(), rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodHead, "/favicon.svg", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 || !strings.Contains(rec.Header().Get("Content-Type"), "image/svg") {
		t.Fatalf("HEAD asset = %d headers=%#v body=%q", rec.Code, rec.Header(), rec.Body.String())
	}
}

func TestStaticSPAHostDevelopmentCSPAllowsMCPHelper(t *testing.T) {
	handler := New(Options{
		ServeUI:         true,
		UIAssets:        fstest.MapFS{"index.html": {Data: []byte("desktop")}},
		AllowDevScripts: true,
	}).Handler()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if got := rec.Header().Get("Content-Security-Policy"); got != desktopDevCSP {
		t.Fatalf("development CSP = %q, want %q", got, desktopDevCSP)
	}
}

func TestStaticSPAHostPreservesErrorsAndRejectsTraversal(t *testing.T) {
	assets := fstest.MapFS{"index.html": {Data: []byte("INDEX")}}
	upstream := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(upstream.Close)
	upstreamProxy, err := proxy.New(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	handler := New(Options{Proxy: upstreamProxy, ServeUI: true, UIAssets: assets}).Handler()
	for _, request := range []struct {
		method string
		path   string
		status int
	}{
		{http.MethodGet, "/assets", http.StatusNotFound},
		{http.MethodGet, "/assets/", http.StatusNotFound},
		{http.MethodGet, "/assets/missing.js", http.StatusNotFound},
		{http.MethodGet, "/missing.css", http.StatusNotFound},
		{http.MethodGet, "/v1/missing", http.StatusNotFound},
		{http.MethodGet, "/g0litellama/v1/missing", http.StatusNotFound},
		{http.MethodPost, "/settings", http.StatusMethodNotAllowed},
	} {
		req := httptest.NewRequest(request.method, request.path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != request.status || strings.Contains(rec.Body.String(), "INDEX") {
			t.Fatalf("%s %s = %d %q", request.method, request.path, rec.Code, rec.Body.String())
		}
	}

	for _, target := range []string{
		"http://example.test/%2e%2e/secret",
		"http://example.test/assets%5c..%5csecret",
		`http://example.test/assets\..\secret`,
	} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		rec := httptest.NewRecorder()
		spaHandler{assets: assets}.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "INDEX") {
			t.Fatalf("traversal %q = %d %q", target, rec.Code, rec.Body.String())
		}
	}
}

func TestStaticSPAHostMissingAssetsDoesNotBreakAPI(t *testing.T) {
	handler := New(Options{ServeUI: true}).Handler()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "web UI is not embedded") {
		t.Fatalf("missing UI = %d %q", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/g0litellama/v1/health", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("health with missing UI = %d %q", rec.Code, rec.Body.String())
	}
}
