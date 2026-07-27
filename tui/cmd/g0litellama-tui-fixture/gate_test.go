package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGateServesNormallyUntilPaused(t *testing.T) {
	gate := newCoreGate()
	server := httptest.NewServer(gate.wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("live"))
	})))
	defer server.Close()

	body, status := getBody(t, server.URL+"/g0litellama/v1/health")
	if status != http.StatusOK || body != "live" {
		t.Fatalf("unpaused request = %d %q, want 200 %q", status, body, "live")
	}
}

func TestPausedGateRefusesRequestsAndResumeRestoresThem(t *testing.T) {
	gate := newCoreGate()
	server := httptest.NewServer(gate.wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("live"))
	})))
	defer server.Close()

	if _, status := getBody(t, server.URL+fixtureControlPrefix+"pause?delayMs=0"); status != http.StatusOK {
		t.Fatalf("pause control = %d, want 200", status)
	}

	body, status := getBody(t, server.URL+"/g0litellama/v1/health")
	if status != http.StatusServiceUnavailable {
		t.Fatalf("paused request = %d, want 503", status)
	}
	if !strings.Contains(body, "paused") {
		t.Fatalf("paused body = %q, want it to mention paused", body)
	}

	if _, status := getBody(t, server.URL+fixtureControlPrefix+"resume"); status != http.StatusOK {
		t.Fatalf("resume control = %d, want 200", status)
	}
	if body, status := getBody(t, server.URL+"/g0litellama/v1/health"); status != http.StatusOK || body != "live" {
		t.Fatalf("resumed request = %d %q, want 200 %q", status, body, "live")
	}
}

// Pausing must end streams that are already open, otherwise an established SSE
// subscription would never notice the core stopped responding.
func TestPauseCancelsInFlightRequests(t *testing.T) {
	gate := newCoreGate()
	entered := make(chan struct{})
	cancelled := make(chan struct{})
	server := httptest.NewServer(gate.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-r.Context().Done()
		close(cancelled)
	})))
	defer server.Close()

	go func() {
		resp, err := http.Get(server.URL + "/g0litellama/v1/events")
		if err == nil {
			resp.Body.Close()
		}
	}()

	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("stream handler never started")
	}

	gate.pause(0)

	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("pause did not cancel the in-flight request")
	}
}

func TestControlRoutesAnswerWhilePaused(t *testing.T) {
	gate := newCoreGate()
	server := httptest.NewServer(gate.wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	defer server.Close()

	gate.pause(0)
	body, status := getBody(t, server.URL+fixtureControlPrefix+"status")
	if status != http.StatusOK || !strings.Contains(body, "paused") {
		t.Fatalf("status control while paused = %d %q, want 200 paused", status, body)
	}
	gate.resume()
	if body, status := getBody(t, server.URL+fixtureControlPrefix+"status"); status != http.StatusOK || !strings.Contains(body, "running") {
		t.Fatalf("status control after resume = %d %q, want 200 running", status, body)
	}
}

func TestChatFailureForPromptSelectsInjectedError(t *testing.T) {
	if _, ok := chatFailureForPrompt(`{"messages":[{"content":"hello"}]}`); ok {
		t.Fatal("ordinary prompt should not inject a failure")
	}
	failure, ok := chatFailureForPrompt(`{"messages":[{"content":"` + chatFailPrompt + `"}]}`)
	if !ok || !strings.Contains(failure, chatFailToken) {
		t.Fatalf("injected failure = %q %v, want %s", failure, ok, chatFailToken)
	}
}

func TestPublishCoreReadinessFileWritesRecord(t *testing.T) {
	if err := publishCoreReadinessFile("", "http://127.0.0.1:1"); err != nil {
		t.Fatalf("empty path should be a no-op: %v", err)
	}

	path := filepath.Join(t.TempDir(), "ready.json")
	if err := publishCoreReadinessFile(path, "http://127.0.0.1:9999"); err != nil {
		t.Fatalf("publish readiness file: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read readiness file: %v", err)
	}
	var record coreReadiness
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(raw))), &record); err != nil {
		t.Fatalf("parse readiness file %q: %v", raw, err)
	}
	if record.ProtocolVersion != coreReadinessProtocolVersion {
		t.Fatalf("protocol version = %d, want %d", record.ProtocolVersion, coreReadinessProtocolVersion)
	}
	if record.PID != os.Getpid() {
		t.Fatalf("pid = %d, want %d", record.PID, os.Getpid())
	}
	if record.BaseURL != "http://127.0.0.1:9999" {
		t.Fatalf("base URL = %q", record.BaseURL)
	}
}

func getBody(t *testing.T, url string) (string, int) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return strings.TrimSpace(string(body)), resp.StatusCode
}
