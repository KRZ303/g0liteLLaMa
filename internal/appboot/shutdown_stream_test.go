package appboot

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"

	"g0litellama/internal/platform"
	"g0litellama/internal/server"
)

func TestEmbeddedDesktopCancellationEndsActiveEventStream(t *testing.T) {
	root := isolatedBootRoot(t)
	session, token, err := server.NewDesktopSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	listening := make(chan string, 1)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Boot(ctx, Config{
			Mode:               ModeDesktopService,
			Addr:               "127.0.0.1:0",
			AppRoot:            root,
			AllowEphemeralPort: true,
			Upstream:           platform.DefaultUpstreamURL,
			Embedded:           true,
			DesktopSession:     session,
			OnListening:        func(baseURL string) { listening <- baseURL },
		})
	}()
	stopped := false
	var response *http.Response
	defer func() {
		cancel()
		if response != nil {
			_ = response.Body.Close()
		}
		if !stopped {
			select {
			case <-done:
			case <-time.After(bootStepBudget):
				t.Error("embedded desktop boot did not stop during cleanup")
			}
		}
	}()

	var baseURL string
	select {
	case baseURL = <-listening:
	case <-time.After(bootStepBudget):
		t.Fatal("embedded desktop boot reported no listening origin")
	}
	request, err := http.NewRequest(http.MethodGet, baseURL+"/g0litellama/v1/events/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Transport: &http.Transport{ResponseHeaderTimeout: 2 * time.Second}}
	defer client.CloseIdleConnections()
	response, err = client.Do(request)
	if err != nil {
		t.Fatalf("open authenticated event stream: %v", err)
	}
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("event stream response = %d %v", response.StatusCode, response.Header)
	}

	started := time.Now()
	cancel()
	select {
	case err := <-done:
		stopped = true
		if err != nil {
			t.Fatalf("embedded desktop shutdown with active stream: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("active event stream blocked embedded desktop shutdown")
	}
	if _, err := io.Copy(io.Discard, response.Body); err != nil {
		t.Fatalf("event stream did not end cleanly without client cancellation: %v", err)
	}
	parsed, err := url.Parse(baseURL)
	if err != nil {
		t.Fatal(err)
	}
	assertListenerClosed(t, parsed.Host)
	t.Logf("active-stream shutdown completed in %s", time.Since(started))
}
