package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
