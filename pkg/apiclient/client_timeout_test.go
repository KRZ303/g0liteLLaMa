package apiclient

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Unary JSON requests must be bounded: a core that accepts a connection and
// never answers otherwise freezes every caller (including the TUI event loop).
func TestNewClientDefaultsToBoundedHTTPClient(t *testing.T) {
	client, err := NewClient(ClientOptions{BaseOrigin: "http://127.0.0.1:9379"})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	if client.httpClient == http.DefaultClient {
		t.Fatalf("client uses http.DefaultClient, which has no timeout")
	}
	if client.httpClient.Timeout <= 0 {
		t.Fatalf("default client timeout = %v, want non-zero", client.httpClient.Timeout)
	}
}

func TestNewClientKeepsExplicitHTTPClient(t *testing.T) {
	custom := &http.Client{}
	client, err := NewClient(ClientOptions{BaseOrigin: "http://127.0.0.1:9379", HTTPClient: custom})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	if client.httpClient != custom {
		t.Fatalf("explicit HTTPClient was replaced")
	}
}

// Long-lived streams must not inherit the unary timeout: a whole-response
// deadline would tear down SSE/WebSocket subscriptions mid-stream.
func TestStreamingClientHasNoWholeResponseTimeout(t *testing.T) {
	if got := streamingHTTPClient(nil); got.Timeout != 0 {
		t.Fatalf("streaming client timeout = %v, want 0", got.Timeout)
	}
	if defaultHTTPClient.Timeout <= 0 {
		t.Fatalf("unary client timeout = %v, want non-zero", defaultHTTPClient.Timeout)
	}
	if streamingHTTPClient(nil) == defaultHTTPClient {
		t.Fatalf("streaming stream must not reuse the bounded unary client")
	}
	custom := &http.Client{}
	if streamingHTTPClient(custom) != custom {
		t.Fatalf("explicit streaming HTTPClient was replaced")
	}
}

// A whole-response timeout truncates an event stream. This is what the
// streaming client must never inherit.
func TestWholeResponseTimeoutTruncatesEventStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		time.Sleep(400 * time.Millisecond)
		_, _ = fmt.Fprint(w, "data: second\n\n")
	}))
	defer srv.Close()

	read := func(hc *http.Client) (string, error) {
		req, err := http.NewRequest(http.MethodGet, srv.URL, nil)
		if err != nil {
			return "", err
		}
		resp, err := hc.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		return string(body), err
	}

	if _, err := read(&http.Client{Timeout: 100 * time.Millisecond}); err == nil {
		t.Fatalf("timed client read the whole stream; expected it to be cut off")
	}
	body, err := read(streamingHTTPClient(nil))
	if err != nil {
		t.Fatalf("streaming client failed on a slow stream: %v", err)
	}
	if !strings.Contains(body, "second") {
		t.Fatalf("streaming client lost the delayed event: %q", body)
	}
}
