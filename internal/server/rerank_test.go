package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/control"
	"g0litellama/internal/proxy"
	"g0litellama/internal/supervisor"
)

func TestMainModelRerankAdaptsChatCompletion(t *testing.T) {
	t.Parallel()

	var chatBody struct {
		Model    string `json:"model"`
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
		Temperature         float64 `json:"temperature"`
		MaxCompletionTokens int     `json:"max_completion_tokens"`
		Stream              bool    `json:"stream"`
		Thinking            *bool   `json:"thinking"`
		ChatTemplateKwargs  struct {
			EnableThinking *bool `json:"enable_thinking"`
		} `json:"chat_template_kwargs"`
	}
	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %q, want /v1/chat/completions", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&chatBody); err != nil {
			t.Errorf("decode chat request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, "{\"choices\":[{\"message\":{\"content\":\"```json\\n[2,0,1]\\n```\"}}],\"usage\":{\"total_tokens\":17}}")
	}))
	t.Cleanup(main.Close)

	handler := rerankTestHandler(t, main.URL, "")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/rerank", strings.NewReader(`{"model":"main-one","query":"panda","top_n":2,"documents":["bear","fish","giant panda"]}`)))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if chatBody.Model != "gemma-main" || chatBody.Temperature != 0 || chatBody.MaxCompletionTokens < 16384 || chatBody.Stream {
		t.Fatalf("chat request = %#v", chatBody)
	}
	if chatBody.Thinking == nil || *chatBody.Thinking || chatBody.ChatTemplateKwargs.EnableThinking == nil || *chatBody.ChatTemplateKwargs.EnableThinking {
		t.Fatalf("chat rerank did not explicitly disable thinking: %#v", chatBody)
	}
	if len(chatBody.Messages) != 2 || !strings.Contains(chatBody.Messages[1].Content, `"query":"panda"`) {
		t.Fatalf("prompt = %#v", chatBody.Messages)
	}
	var response rerankResponse
	if err := json.NewDecoder(rec.Body).Decode(&response); err != nil {
		t.Fatalf("decode rerank response: %v", err)
	}
	if response.Model != "gemma-main" || len(response.Results) != 2 || response.Results[0].Index != 2 || response.Results[1].Index != 0 {
		t.Fatalf("response = %#v", response)
	}
	if response.Results[0].RelevanceScore != 1 || response.Results[1].RelevanceScore != 2.0/3.0 {
		t.Fatalf("scores = %#v", response.Results)
	}
}

func TestMainModelRerankIsFallbackOnlyWhenModelOmitted(t *testing.T) {
	t.Parallel()

	dedicated := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"results":[{"index":1,"relevance_score":0.9}]}`)
	}))
	t.Cleanup(dedicated.Close)
	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("main model should not be called while a dedicated reranker is routed")
	}))
	t.Cleanup(main.Close)

	handler := rerankTestHandler(t, main.URL, dedicated.URL)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/rerank", strings.NewReader(`{"query":"q","documents":["a","b"]}`)))

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"index":1`) {
		t.Fatalf("dedicated response = %d %s", rec.Code, rec.Body.String())
	}
}

func TestMainModelRerankRejectsInvalidRanking(t *testing.T) {
	t.Parallel()

	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"[0,0]"}}]}`)
	}))
	t.Cleanup(main.Close)
	handler := rerankTestHandler(t, main.URL, "")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/rerank", strings.NewReader(`{"query":"q","documents":["a","b"]}`)))

	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "each document index exactly once") {
		t.Fatalf("response = %d %s", rec.Code, rec.Body.String())
	}
}

func TestMainModelRerankCompletesPartialRanking(t *testing.T) {
	t.Parallel()

	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"[2]"}}]}`)
	}))
	t.Cleanup(main.Close)
	handler := rerankTestHandler(t, main.URL, "")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/rerank", strings.NewReader(`{"query":"q","documents":["a","b","c"]}`)))

	if rec.Code != http.StatusOK {
		t.Fatalf("response = %d %s", rec.Code, rec.Body.String())
	}
	var response rerankResponse
	if err := json.NewDecoder(rec.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	if len(response.Results) != 3 || response.Results[0].Index != 2 || response.Results[1].Index != 0 || response.Results[2].Index != 1 {
		t.Fatalf("completed ranking = %#v, want 2,0,1", response.Results)
	}
}

func TestMainModelRerankBoundsUpstreamResponse(t *testing.T) {
	t.Parallel()
	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"[0]"}}],"padding":"`)
		_, _ = io.WriteString(w, strings.Repeat("x", maxRerankUpstreamResponseBytes+1))
		_, _ = io.WriteString(w, `"}`)
	}))
	t.Cleanup(main.Close)
	handler := rerankTestHandler(t, main.URL, "")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/v1/rerank", strings.NewReader(`{"query":"q","documents":["d"]}`)))
	if recorder.Code != http.StatusBadGateway || !strings.Contains(recorder.Body.String(), "response too large") {
		t.Fatalf("global rerank response bound = %d: %s", recorder.Code, recorder.Body.String())
	}
}

// countingBodyReader reports how many bytes the server actually pulled from the
// request body, so an oversized post can be shown to be rejected without being
// buffered in full.
type countingBodyReader struct {
	remaining int
	read      int
}

func (c *countingBodyReader) Read(p []byte) (int, error) {
	if c.remaining <= 0 {
		return 0, io.EOF
	}
	n := len(p)
	if n > c.remaining {
		n = c.remaining
	}
	for i := range n {
		p[i] = 'x'
	}
	c.remaining -= n
	c.read += n
	return n, nil
}

func TestMainModelRerankRejectsOversizedRequestBody(t *testing.T) {
	t.Parallel()

	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("upstream must not be called for an oversized rerank body")
	}))
	t.Cleanup(main.Close)

	const oversize = 4 * maxNativeRequestBytes
	body := &countingBodyReader{remaining: oversize}
	handler := rerankTestHandler(t, main.URL, "")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/v1/rerank", body))

	if body.read > maxNativeRequestBytes+4096 {
		t.Fatalf("server buffered %d bytes of a %d byte body, want at most %d", body.read, oversize, maxNativeRequestBytes+4096)
	}
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized rerank status = %d, want 413: %s", recorder.Code, recorder.Body.String())
	}
}

func TestMainModelRerankUsesTimeoutBoundedUpstreamClient(t *testing.T) {
	t.Parallel()

	if runnerInferenceHTTPClient.Timeout <= 0 {
		t.Fatalf("runner inference client timeout = %v, want a positive timeout", runnerInferenceHTTPClient.Timeout)
	}

	// http.DefaultClient follows redirects; the bounded runner inference client
	// does not. A redirecting upstream therefore proves which client the
	// main-model rerank path used.
	redirected := false
	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/followed" {
			redirected = true
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"[0]"}}]}`)
			return
		}
		http.Redirect(w, r, "/followed", http.StatusFound)
	}))
	t.Cleanup(main.Close)

	handler := rerankTestHandler(t, main.URL, "")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/v1/rerank", strings.NewReader(`{"query":"q","documents":["d"]}`)))

	if redirected {
		t.Fatal("main-model rerank followed an upstream redirect, so it did not use the bounded runner inference client")
	}
	if recorder.Code != http.StatusBadGateway {
		t.Fatalf("redirecting upstream status = %d, want 502: %s", recorder.Code, recorder.Body.String())
	}
}

func TestMainModelRerankUpstreamTimesOut(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	hanging := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	// Cleanups run last-registered-first: release the handler before closing
	// the server, which waits for in-flight requests.
	t.Cleanup(hanging.Close)
	t.Cleanup(func() { close(release) })

	runner := control.RunnerSnapshot{ID: "main-one", Role: "main", ModelID: "gemma-main", Upstream: hanging.URL}
	request := rerankRequest{Query: "q", Documents: []string{"a"}}
	client := &http.Client{Timeout: 50 * time.Millisecond}

	done := make(chan error, 1)
	go func() {
		_, err := runChatRerankWithLimits(httptest.NewRequest(http.MethodPost, "/v1/rerank", nil), runner, request, client, maxRerankUpstreamResponseBytes)
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "main model rerank request") {
			t.Fatalf("timed out rerank error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("main-model rerank upstream call did not time out")
	}
}

func rerankTestHandler(t *testing.T, mainURL string, rerankURL string) http.Handler {
	t.Helper()
	fallback, err := proxy.New(mainURL)
	if err != nil {
		t.Fatal(err)
	}
	runtimeSupervisor := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	t.Cleanup(runtimeSupervisor.Close)
	for _, spec := range []supervisor.RunnerSpec{
		{ID: "main-one", Runtime: supervisor.RuntimeLiteRT, Role: supervisor.RoleMain, Backend: supervisor.BackendCPU, ModelID: "gemma-main", Host: "127.0.0.1", Port: 9491, Upstream: mainURL},
		{ID: "rerank-one", Runtime: supervisor.RuntimeLlamaCPP, Role: supervisor.RoleReranking, Backend: supervisor.BackendCPU, ModelID: "qwen-rerank", Host: "127.0.0.1", Port: 9492, Upstream: rerankURL},
	} {
		if spec.Upstream == "" {
			continue
		}
		if _, err := runtimeSupervisor.CreateRunner(spec); err != nil {
			t.Fatalf("create %s: %v", spec.ID, err)
		}
	}
	fallback.SetTargetResolver(func(r *http.Request) (string, bool) {
		return runtimeSupervisor.UpstreamForPath(r.URL.Path)
	})
	return New(Options{Proxy: fallback, RunnerController: testRunnerController{supervisor: runtimeSupervisor}}).Handler()
}
