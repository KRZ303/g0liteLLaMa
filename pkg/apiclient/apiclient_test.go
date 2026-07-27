package apiclient_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"g0litellama/internal/server"
	"g0litellama/internal/store"
	"g0litellama/pkg/apiclient"
)

func newTestServer(t *testing.T) (*httptest.Server, *store.CommandBus) {
	t.Helper()
	bus := store.NewCommandBus(store.AppState{})
	srv := server.New(server.Options{CommandBus: bus})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, bus
}

func TestClientHealth(t *testing.T) {
	t.Parallel()
	ts, _ := newTestServer(t)
	client, err := apiclient.NewClient(apiclient.ClientOptions{BaseOrigin: ts.URL})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	var result struct {
		OK bool `json:"ok"`
	}
	_, err = client.RequestJSON(context.Background(), http.MethodGet, "/g0litellama/v1/health", nil, &result)
	if err != nil {
		t.Fatalf("request health: %v", err)
	}
	if !result.OK {
		t.Fatalf("expected ok=true, got %v", result)
	}
}

func TestClientErrorEnvelopeDecoding(t *testing.T) {
	t.Parallel()
	ts, _ := newTestServer(t)
	client, err := apiclient.NewClient(apiclient.ClientOptions{BaseOrigin: ts.URL})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	// POST to a GET-only route triggers structured error
	_, err = client.RequestBytes(context.Background(), http.MethodPost, "/g0litellama/v1/health", nil)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	apiErr, ok := err.(*apiclient.APIError)
	if !ok {
		t.Fatalf("expected *apiclient.APIError, got %T: %v", err, err)
	}
	if apiErr.Code != "unsupported" {
		t.Fatalf("expected code 'unsupported', got %q", apiErr.Code)
	}
	if apiErr.Message != "method not allowed" {
		t.Fatalf("expected message 'method not allowed', got %q", apiErr.Message)
	}
}

func TestClientResponseBounded(t *testing.T) {
	t.Parallel()
	ts, _ := newTestServer(t)

	// Test that a tiny cap rejects the response
	client, err := apiclient.NewClient(apiclient.ClientOptions{
		BaseOrigin:       ts.URL,
		MaxResponseBytes: 8,
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	// health response is {"ok":true} = 10 bytes, which exceeds 8
	_, err = client.RequestBytes(context.Background(), http.MethodGet, "/g0litellama/v1/health", nil)
	if err == nil {
		t.Fatal("expected oversized error")
	}
	apiErr, ok := err.(*apiclient.APIError)
	if !ok {
		t.Fatalf("expected *apiclient.APIError, got %T: %v", err, err)
	}
	if apiErr.Code != "response_too_large" {
		t.Fatalf("expected code 'response_too_large', got %q", apiErr.Code)
	}
}

func TestClientBaseOriginValidation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		origin  string
		wantErr bool
	}{
		{"valid http", "http://127.0.0.1:9379", false},
		{"valid https", "https://localhost:49152", false},
		{"missing port", "http://127.0.0.1", false},
		{"with path", "http://127.0.0.1:9379/api", true},
		{"with query", "http://127.0.0.1:9379?foo=bar", true},
		{"with fragment", "http://127.0.0.1:9379#foo", true},
		{"with credentials", "http://user:pass@127.0.0.1:9379", true},
		{"unsupported scheme", "ftp://127.0.0.1:9379", true},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := apiclient.NewClient(apiclient.ClientOptions{BaseOrigin: tc.origin})
			if tc.wantErr && err == nil {
				t.Fatal("expected error")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestClientRequestMethodNotAllowed(t *testing.T) {
	t.Parallel()
	ts, _ := newTestServer(t)
	client, err := apiclient.NewClient(apiclient.ClientOptions{BaseOrigin: ts.URL})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	// State route is GET only
	_, err = client.RequestBytes(context.Background(), http.MethodPost, "/g0litellama/v1/state", nil)
	if err == nil {
		t.Fatal("expected error")
	}
	apiErr, ok := err.(*apiclient.APIError)
	if !ok {
		t.Fatalf("expected *apiclient.APIError, got %T", err)
	}
	if apiErr.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", apiErr.StatusCode)
	}
}

func TestClientRequestJSON(t *testing.T) {
	t.Parallel()
	ts, _ := newTestServer(t)
	client, err := apiclient.NewClient(apiclient.ClientOptions{BaseOrigin: ts.URL})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	var result map[string]any
	_, err = client.RequestJSON(context.Background(), http.MethodGet, "/g0litellama/v1/state", nil, &result)
	if err != nil {
		t.Fatalf("request state: %v", err)
	}
	if result["revision"] == nil {
		t.Fatal("expected revision field in state response")
	}
}
