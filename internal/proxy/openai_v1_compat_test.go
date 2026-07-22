package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProxyPreservesOpenAICompatibleTraffic(t *testing.T) {
	tests := []struct {
		name        string
		path        string
		status      int
		contentType string
		response    string
	}{
		{"chat streaming", "/v1/chat/completions", http.StatusAccepted, "text/event-stream", "data: {\"delta\":\"hi\"}\n\ndata: [DONE]\n\n"},
		{"completions json", "/v1/completions", http.StatusCreated, "application/json", `{"id":"cmpl","choices":[{"text":"hi"}]}`},
		{"responses json", "/v1/responses", http.StatusOK, "application/json", `{"id":"resp","output":[]}`},
		{"embeddings json", "/v1/embeddings", http.StatusOK, "application/json", `{"object":"list","data":[]}`},
		{"rerank json", "/v1/rerank", http.StatusOK, "application/json", `{"results":[]}`},
		{"models json", "/v1/models", http.StatusOK, "application/json", `{"object":"list","data":[]}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requestBody := `{"model":"test","input":"hello"}`
			var sawPath string
			var sawBody string
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Fatalf("read request body: %v", err)
				}
				sawPath = r.URL.Path
				sawBody = string(body)
				w.Header().Set("Content-Type", tt.contentType)
				w.Header().Set("X-Upstream-Trace", tt.name)
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.response))
			}))
			defer upstream.Close()

			p, err := New(upstream.URL)
			if err != nil {
				t.Fatalf("new proxy: %v", err)
			}
			req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(requestBody))
			rec := httptest.NewRecorder()

			p.ServeHTTP(rec, req)

			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d", rec.Code, tt.status)
			}
			if got := rec.Header().Get("Content-Type"); got != tt.contentType {
				t.Fatalf("content-type = %q, want %q", got, tt.contentType)
			}
			if got := rec.Header().Get("X-Upstream-Trace"); got != tt.name {
				t.Fatalf("upstream header = %q, want %q", got, tt.name)
			}
			if got := rec.Body.String(); got != tt.response {
				t.Fatalf("response body = %q, want %q", got, tt.response)
			}
			if sawPath != tt.path {
				t.Fatalf("upstream path = %q, want %q", sawPath, tt.path)
			}
			if sawBody != requestBody {
				t.Fatalf("upstream body = %q, want %q", sawBody, requestBody)
			}
		})
	}
}

func TestProxyPreservesUpstreamErrorResponses(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "3")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"slow down"}}`))
	}))
	defer upstream.Close()

	p, err := New(upstream.URL)
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil))

	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusTooManyRequests)
	}
	if got := rec.Header().Get("Retry-After"); got != "3" {
		t.Fatalf("retry-after = %q, want 3", got)
	}
	if got := rec.Body.String(); got != `{"error":{"message":"slow down"}}` {
		t.Fatalf("body = %q", got)
	}
}
