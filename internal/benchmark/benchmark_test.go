package benchmark

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/catalog"
)

func TestPerfectRankingForEveryRole(t *testing.T) {
	t.Parallel()
	server := perfectServer(t)
	defer server.Close()
	for _, test := range []struct {
		name, role, runnerRole string
	}{
		{"main", "main", "main"},
		{"embedding", "embedding", "embedding"},
		{"reranking", "reranking", "reranking"},
	} {
		t.Run(test.name, func(t *testing.T) {
			service := NewService(nil)
			var last Progress
			report, err := service.Run(context.Background(), test.name, Request{Role: test.role, Runner: Runner{
				ID: test.name, Role: test.runnerRole, ModelID: "model", Upstream: server.URL,
			}}, func(progress Progress) { last = progress })
			if err != nil {
				t.Fatal(err)
			}
			assertPerfect(t, report)
			if last.Completed != QueryCount || last.Total != QueryCount {
				t.Fatalf("progress = %#v", last)
			}
			if result, ok := service.Result(test.name); !ok || result.Report.RunnerID != test.name {
				t.Fatalf("result = %#v, %v", result, ok)
			}
		})
	}
}

func TestEmbeddingModesSendExactDocumentsAndQueries(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, modelID, format, family, wantFamily, documentPrefix, queryPrefix string
	}{
		{name: "Qwen plain", modelID: "qwen3-embedding-q8-mungert", format: "plain", wantFamily: "qwen"},
		{name: "Gemma plain", modelID: "embeddinggemma2-gguf", format: "plain", wantFamily: "gemma"},
		{name: "Qwen VL plain", modelID: catalog.Qwen3VLEmbeddingID, format: "plain", wantFamily: "qwen"},
		{name: "Qwen VL retrieval", modelID: catalog.Qwen3VLEmbeddingID, format: "retrieval", wantFamily: "qwen"},
		{name: "unknown defaults to plain", modelID: "local-model", wantFamily: "unknown"},
		{
			name: "Qwen retrieval", modelID: "qwen3-embedding-q8-mungert", format: "retrieval", wantFamily: "qwen",
			queryPrefix: "Instruct: Given a search query, retrieve relevant passages that answer the query\nQuery: ",
		},
		{
			name: "Gemma retrieval", modelID: "embeddinggemma2-gguf", format: "retrieval", wantFamily: "gemma",
			documentPrefix: "title: none | text: ", queryPrefix: "task: search result | query: ",
		},
		{
			name: "explicit family for local model", modelID: "local-model", format: "retrieval", family: "gemma", wantFamily: "gemma",
			documentPrefix: "title: none | text: ", queryPrefix: "task: search result | query: ",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var posted [][]string
			var vector []float64
			if tc.modelID == catalog.Qwen3VLEmbeddingID {
				vector = make([]float64, 2048)
				for i := range vector {
					vector[i] = -0.0034256055027246475
				}
			} else {
				vector = []float64{1}
			}
			client := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				var request struct {
					Input []string
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					return nil, err
				}
				posted = append(posted, request.Input)
				data := make([]map[string]any, len(request.Input))
				for i := range data {
					data[i] = map[string]any{"index": i, "embedding": vector}
				}
				response := httptest.NewRecorder()
				_ = json.NewEncoder(response).Encode(map[string]any{"data": data})
				return response.Result(), nil
			})}
			report, err := NewService(client).Run(t.Context(), tc.name, Request{
				Runner:    Runner{ID: "example", Role: "embedding", ModelID: tc.modelID, Upstream: "http://runner.invalid"},
				Role:      "embedding",
				Embedding: EmbeddingOptions{Format: tc.format, ModelFamily: tc.family},
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			wantFormat := tc.format
			if wantFormat == "" {
				wantFormat = "plain"
			}
			if report.Format != wantFormat || report.ModelFamily != tc.wantFamily {
				t.Fatalf("report format and model family = %q, %q", report.Format, report.ModelFamily)
			}
			documentBatches := 1
			if tc.modelID == catalog.Qwen3VLEmbeddingID {
				documentBatches = 2
			}
			if len(posted) != QueryCount+documentBatches {
				t.Fatalf("request count = %d", len(posted))
			}
			wantDocuments := make([]string, len(documents))
			documentPrefix, queryPrefix, suffix := tc.documentPrefix, tc.queryPrefix, ""
			if tc.modelID == catalog.Qwen3VLEmbeddingID {
				documentPrefix = "<|im_start|>system\nRepresent the user's input.<|im_end|>\n<|im_start|>user\n"
				queryPrefix = documentPrefix
				if tc.format == "retrieval" {
					queryPrefix = "<|im_start|>system\nGiven a search query, retrieve relevant passages that answer the query<|im_end|>\n<|im_start|>user\n"
				}
				suffix = "<|im_end|>\n<|im_start|>assistant\n"
			}
			for i, passage := range documents {
				wantDocuments[i] = documentPrefix + passage.Text + suffix
			}
			if actual := slices.Concat(posted[:documentBatches]...); !slices.Equal(actual, wantDocuments) {
				t.Fatalf("document input = %q, want %q", actual, wantDocuments)
			}
			for i, query := range queries {
				want := []string{queryPrefix + query.Text + suffix}
				if actual := posted[i+documentBatches]; !slices.Equal(actual, want) {
					t.Fatalf("query input = %q, want %q", actual, want)
				}
			}
		})
	}
}

func TestGemmaEmbeddingRetrievalUsesSourceTitle(t *testing.T) {
	passage := document{Text: "The source text.", Title: "The source title"}
	if got := passage.embeddingText(EmbeddingOptions{Format: "retrieval", ModelFamily: "gemma"}); got != "title: The source title | text: The source text." {
		t.Fatalf("document input = %q", got)
	}
	if got := passage.embeddingText(EmbeddingOptions{Format: "plain", ModelFamily: "gemma"}); got != passage.Text {
		t.Fatalf("plain document input = %q", got)
	}
}

func TestBenchmarkRankingQuotedIndexesAndCompleteness(t *testing.T) {
	var content string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}}}})
	}))
	defer upstream.Close()
	service := NewService(nil)
	runner := Runner{ID: "main", Role: "main", ModelID: "model", Upstream: upstream.URL}
	for _, format := range []string{"integer", "quoted", "mixed"} {
		tokens := make([]any, DocumentCount)
		for index := range tokens {
			if format == "integer" || (format == "mixed" && index%2 == 0) {
				tokens[index] = index
			} else {
				tokens[index] = fmt.Sprint(index)
			}
		}
		encoded, _ := json.Marshal(tokens)
		content = string(encoded)
		got, err := service.requestMainRerank(context.Background(), runner, "query", documentTexts(EmbeddingOptions{}))
		if err != nil || len(got) != DocumentCount || got[0] != 0 || got[DocumentCount-1] != DocumentCount-1 {
			t.Fatalf("%s ranking = %v, %v", format, got, err)
		}
	}
	for _, invalid := range []string{`[0]`, `[0,0]`, `["1.5"]`, `[-1]`} {
		content = invalid
		if _, err := service.requestMainRerank(context.Background(), runner, "query", documentTexts(EmbeddingOptions{})); err == nil {
			t.Fatalf("benchmark accepted %s", invalid)
		}
	}
}

func TestLiteRTMainBenchmarkUsesChatCompletionPath(t *testing.T) {
	t.Parallel()

	var first map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("benchmark path = %q", r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode benchmark request: %v", err)
		}
		if first == nil {
			first = body
		}
		ranking := make([]int, DocumentCount)
		for index := range ranking {
			ranking[index] = index
		}
		encodedRanking, _ := json.Marshal(ranking)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": string(encodedRanking)}}}})
	}))
	defer upstream.Close()

	service := NewService(nil)
	_, err := service.Run(context.Background(), "litert-main", Request{Role: "reranking", Runner: Runner{
		ID: "main", Runtime: "litert", Role: "main", ModelID: "gemma", Upstream: upstream.URL,
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first["reasoning_effort"] != "none" || first["max_completion_tokens"] == nil {
		t.Fatalf("LiteRT benchmark request = %#v", first)
	}
	for _, field := range []string{"thinking", "max_tokens", "chat_template_kwargs"} {
		if _, ok := first[field]; ok {
			t.Fatalf("LiteRT benchmark retained %q: %#v", field, first)
		}
	}
}

func TestMetricFormulasTiesMissesLatencyAndUnits(t *testing.T) {
	t.Parallel()
	rankings := make([][]int, len(queries))
	for i, query := range queries {
		switch i {
		case 0:
			rankings[i] = []int{query.Relevant}
		case 1:
			rankings[i] = []int{(query.Relevant + 1) % len(documents), query.Relevant}
		case 2:
			rankings[i] = []int{}
		default:
			rankings[i] = []int{query.Relevant}
		}
	}
	latencies := []time.Duration{5 * time.Millisecond, time.Millisecond, 9 * time.Millisecond, 2 * time.Millisecond}
	report := buildReport(Runner{ID: "r"}, "reranking", 2*time.Second, 144, "docs/s", latencies, rankings)
	if len(report.Cases) != QueryCount || report.Cases[2].Rank != 0 {
		t.Fatalf("cases = %#v", report.Cases)
	}
	if report.Throughput != 144 || report.ThroughputUnit != "docs/s" || report.DurationMS != 2000 {
		t.Fatalf("performance = %#v", report)
	}
	if report.P50MS != 2 || report.P95MS != 9 {
		t.Fatalf("latencies = %.1f/%.1f", report.P50MS, report.P95MS)
	}
	wantMRR := (10.0 + .5) / 12
	if math.Abs(report.MRR-wantMRR) > 1e-9 {
		t.Fatalf("MRR = %.9f, want %.9f", report.MRR, wantMRR)
	}
	if report.Hit1 != 10.0/12 || report.Recall3 != 11.0/12 {
		t.Fatalf("hit/recall = %.4f/%.4f", report.Hit1, report.Recall3)
	}

	tied := rankByCosine([]float64{1, 0}, [][]float64{{1, 0}, {1, 0}, {0, 1}})
	if fmt.Sprint(tied) != "[0 1 2]" {
		t.Fatalf("stable tie = %v", tied)
	}
}

func TestServiceRetainsCompletedResultsByTaskUntilRestart(t *testing.T) {
	t.Parallel()
	server := perfectServer(t)
	defer server.Close()
	service := NewService(nil)
	request := Request{Role: "reranking", Runner: Runner{ID: "rank", Role: "reranking", ModelID: "model", Upstream: server.URL}}
	for _, taskID := range []string{"task-a", "task-b"} {
		if _, err := service.Run(context.Background(), taskID, request, nil); err != nil {
			t.Fatalf("run %s: %v", taskID, err)
		}
	}
	for _, taskID := range []string{"task-a", "task-b"} {
		if result, ok := service.Result(taskID); !ok || result.TaskID != taskID {
			t.Fatalf("result %s = %#v, %v", taskID, result, ok)
		}
	}
	if latest, ok := service.Latest(); !ok || latest.TaskID != "task-b" {
		t.Fatalf("latest = %#v, %v", latest, ok)
	}
	restarted := NewService(nil)
	if _, ok := restarted.Result("task-a"); ok {
		t.Fatal("restarted service retained task-a")
	}
	if _, ok := restarted.Latest(); ok {
		t.Fatal("restarted service retained latest result")
	}
}

func TestServiceRestartLosesResultAndCancellationStopsRequest(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	client := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	service := NewService(client)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := service.Run(ctx, "cancel", Request{Role: "reranking", Runner: Runner{ID: "r", Role: "reranking", Upstream: "http://runner.invalid"}}, nil)
		done <- err
	}()
	<-started
	cancel()
	if err := <-done; err == nil {
		t.Fatal("cancelled benchmark returned nil error")
	}
	if _, ok := service.Latest(); ok {
		t.Fatal("cancelled benchmark stored a result")
	}
	if _, ok := NewService(nil).Latest(); ok {
		t.Fatal("new service retained old result")
	}
}

func perfectServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/embeddings":
			var request struct {
				Input []string `json:"input"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
				return
			}
			data := make([]map[string]any, len(request.Input))
			for index, input := range request.Input {
				relevant := inputRelevant(input)
				vector := make([]float64, len(documents))
				if relevant >= 0 {
					vector[relevant] = 1
				}
				data[index] = map[string]any{"index": index, "embedding": vector}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		case "/v1/rerank":
			var request struct {
				Query string `json:"query"`
			}
			_ = json.NewDecoder(r.Body).Decode(&request)
			_ = json.NewEncoder(w).Encode(map[string]any{"results": rankedResults(queryRelevant(request.Query))})
		case "/v1/chat/completions":
			var request struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&request)
			relevant := -1
			for _, query := range queries {
				if strings.Contains(request.Messages[len(request.Messages)-1].Content, query.Text) {
					relevant = query.Relevant
					break
				}
			}
			indexes := make([]int, 0, len(documents))
			indexes = append(indexes, relevant)
			for i := range documents {
				if i != relevant {
					indexes = append(indexes, i)
				}
			}
			content, _ := json.Marshal(indexes)
			response := map[string]any{"choices": []map[string]any{{"message": map[string]any{"content": string(content)}}}}
			_ = json.NewEncoder(w).Encode(response)
		default:
			http.NotFound(w, r)
		}
	}))
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (function roundTripperFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

func inputRelevant(input string) int {
	for i, document := range documents {
		if strings.Contains(input, document.Text) {
			return i
		}
	}
	for _, query := range queries {
		if strings.Contains(input, query.Text) {
			return query.Relevant
		}
	}
	return -1
}

func queryRelevant(text string) int {
	for _, query := range queries {
		if query.Text == text {
			return query.Relevant
		}
	}
	return -1
}

func rankedResults(relevant int) []map[string]any {
	results := []map[string]any{{"index": relevant}}
	for i := range documents {
		if i != relevant {
			results = append(results, map[string]any{"index": i})
		}
	}
	return results
}

func assertPerfect(t *testing.T, report Report) {
	t.Helper()
	if len(report.Cases) != QueryCount || report.Hit1 != 1 || report.Recall3 != 1 || report.MRR != 1 || report.NDCG10 != 1 {
		t.Fatalf("report = %#v", report)
	}
	if report.DurationMS <= 0 || report.P50MS < 0 || report.P95MS < 0 || report.P50MS > report.P95MS || report.Throughput <= 0 {
		t.Fatalf("performance = %#v", report)
	}
	for _, result := range report.Cases {
		if result.Rank != 1 {
			t.Fatalf("case = %#v", result)
		}
	}
}
