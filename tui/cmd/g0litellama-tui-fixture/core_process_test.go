package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteCoreReadinessRoundTrips(t *testing.T) {
	var buf bytes.Buffer
	if err := writeCoreReadiness(&buf, "http://127.0.0.1:1234"); err != nil {
		t.Fatalf("write readiness: %v", err)
	}
	if !strings.HasSuffix(buf.String(), "\n") {
		t.Fatalf("readiness record must be one terminated line, got %q", buf.String())
	}
	baseURL, err := readCoreReadiness(&buf)
	if err != nil {
		t.Fatalf("read readiness: %v", err)
	}
	if baseURL != "http://127.0.0.1:1234" {
		t.Fatalf("base URL = %q, want http://127.0.0.1:1234", baseURL)
	}
}

func TestReadCoreReadinessRejectsUnsupportedProtocol(t *testing.T) {
	payload, err := json.Marshal(map[string]any{"protocolVersion": 99, "baseURL": "http://127.0.0.1:1"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if _, err := readCoreReadiness(strings.NewReader(string(payload) + "\n")); err == nil {
		t.Fatal("expected unsupported protocol version error")
	}
}

func TestReadCoreReadinessRejectsEmptyStream(t *testing.T) {
	if _, err := readCoreReadiness(strings.NewReader("")); err == nil {
		t.Fatal("expected error when the core exits before readiness")
	}
}

func TestCoreArgsRunHeadlessOnLoopback(t *testing.T) {
	args := strings.Join(coreArgs(), " ")
	if !strings.Contains(args, "-headless") {
		t.Fatalf("core argv must run the headless core, got %q", args)
	}
	if !strings.Contains(args, "127.0.0.1:0") {
		t.Fatalf("core argv must bind an ephemeral loopback port, got %q", args)
	}
}

func TestShutdownOnNilCoreIsNoop(t *testing.T) {
	var core *coreProcess
	core.shutdown(0)
}

func TestChatUpstreamRoutesOnRequestPath(t *testing.T) {
	server := httptest.NewServer(newChatUpstream(mainRouteToken))
	defer server.Close()

	resp, err := http.Post(server.URL+"/v1/chat/completions", "application/json", strings.NewReader(`{"messages":[]}`))
	if err != nil {
		t.Fatalf("post chat: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("chat status = %d, want 200", resp.StatusCode)
	}
	body := readAll(t, resp)
	if !strings.Contains(body, mainRouteToken) {
		t.Fatalf("chat body must identify the route, got %q", body)
	}

	other, err := http.Post(server.URL+"/g0litellama/v1/runners/LR-M-1/chat/completions", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("post unrouted path: %v", err)
	}
	defer other.Body.Close()
	if other.StatusCode != http.StatusNotFound {
		t.Fatalf("unrouted path status = %d, want 404", other.StatusCode)
	}
	if body := readAll(t, other); !strings.Contains(body, unroutedPathToken) {
		t.Fatalf("unrouted path body = %q, want %s", body, unroutedPathToken)
	}
}

func TestChatUpstreamsIdentifyDistinctRoutes(t *testing.T) {
	mainServer := httptest.NewServer(newChatUpstream(mainRouteToken))
	defer mainServer.Close()
	runnerServer := httptest.NewServer(newChatUpstream(runnerRouteToken("LR-M-1")))
	defer runnerServer.Close()

	mainBody := postChat(t, mainServer.URL)
	runnerBody := postChat(t, runnerServer.URL)
	if !strings.Contains(mainBody, mainRouteToken) || strings.Contains(mainBody, runnerRouteToken("LR-M-1")) {
		t.Fatalf("main upstream body = %q", mainBody)
	}
	if !strings.Contains(runnerBody, runnerRouteToken("LR-M-1")) || strings.Contains(runnerBody, mainRouteToken) {
		t.Fatalf("runner upstream body = %q", runnerBody)
	}
}

func TestChatUpstreamRegistryGivesEachRunnerItsOwnRoute(t *testing.T) {
	registry := &chatUpstreamRegistry{}
	defer registry.Close()

	first := registry.For("LR-M-1")
	second := registry.For("LR-M-2")
	if first == second {
		t.Fatalf("distinct runners must get distinct upstreams, both = %q", first)
	}
	if again := registry.For("LR-M-1"); again != first {
		t.Fatalf("upstream for LR-M-1 = %q, want stable %q", again, first)
	}

	firstBody := postChat(t, first)
	secondBody := postChat(t, second)
	if !strings.Contains(firstBody, runnerRouteToken("LR-M-1")) || strings.Contains(firstBody, runnerRouteToken("LR-M-2")) {
		t.Fatalf("LR-M-1 upstream body = %q", firstBody)
	}
	if !strings.Contains(secondBody, runnerRouteToken("LR-M-2")) {
		t.Fatalf("LR-M-2 upstream body = %q", secondBody)
	}
}

func TestChatUpstreamStreamsWhenRequested(t *testing.T) {
	server := httptest.NewServer(newChatUpstream(runnerRouteToken("LR-M-1")))
	defer server.Close()

	resp, err := http.Post(server.URL+"/v1/chat/completions", "application/json", strings.NewReader(`{"stream":true,"messages":[]}`))
	if err != nil {
		t.Fatalf("post chat: %v", err)
	}
	defer resp.Body.Close()
	body := readAll(t, resp)
	if !strings.Contains(body, "data: ") || !strings.Contains(body, "[DONE]") {
		t.Fatalf("streaming body = %q", body)
	}
	if !strings.Contains(body, runnerRouteToken("LR-M-1")) {
		t.Fatalf("streaming body must identify the route, got %q", body)
	}
}

func postChat(t *testing.T, baseURL string) string {
	t.Helper()
	resp, err := http.Post(baseURL+"/v1/chat/completions", "application/json", strings.NewReader(`{"messages":[]}`))
	if err != nil {
		t.Fatalf("post chat: %v", err)
	}
	defer resp.Body.Close()
	return readAll(t, resp)
}

func readAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(resp.Body); err != nil {
		t.Fatalf("read body: %v", err)
	}
	return buf.String()
}
