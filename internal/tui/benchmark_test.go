package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/control"
)

func TestSyntheticEmbeddingBenchmarkUsesRetrievalPromptsAndMetrics(t *testing.T) {
	t.Parallel()

	queryRelevant := map[string]int{}
	for _, query := range syntheticBenchmarkQueries {
		queryRelevant[query.Text] = query.Relevant
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		data := make([]map[string]any, len(request.Input))
		for index, input := range request.Input {
			vectorIndex := -1
			switch {
			case strings.HasPrefix(input, "title: none | text: "):
				document := strings.TrimPrefix(input, "title: none | text: ")
				for i, candidate := range syntheticBenchmarkDocuments {
					if candidate == document {
						vectorIndex = i
						break
					}
				}
			case strings.HasPrefix(input, "task: search result | query: "):
				vectorIndex = queryRelevant[strings.TrimPrefix(input, "task: search result | query: ")]
			default:
				t.Errorf("input lacks retrieval prompt: %q", input)
			}
			vector := make([]float64, len(syntheticBenchmarkDocuments))
			if vectorIndex >= 0 {
				vector[vectorIndex] = 1
			}
			data[index] = map[string]any{"index": index, "embedding": vector}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	t.Cleanup(server.Close)

	report, err := runEmbeddingBenchmark(context.Background(), control.RunnerSnapshot{
		ID: "embed-one", Role: "embedding", ModelID: "embeddinggemma", Upstream: server.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	assertPerfectBenchmark(t, report)
}

func TestSyntheticRerankBenchmarkMeasuresEveryQuery(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Model string `json:"model"`
			Query string `json:"query"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		if request.Model != "main-one" {
			t.Errorf("model = %q, want runner id main-one", request.Model)
		}
		relevant := -1
		for _, query := range syntheticBenchmarkQueries {
			if query.Text == request.Query {
				relevant = query.Relevant
				break
			}
		}
		results := []map[string]any{{"index": relevant, "relevance_score": 1}}
		for index := range syntheticBenchmarkDocuments {
			if index != relevant {
				results = append(results, map[string]any{"index": index, "relevance_score": 0})
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	}))
	t.Cleanup(server.Close)

	report, err := runRerankBenchmark(context.Background(), server.URL, control.RunnerSnapshot{
		ID: "main-one", Role: "main", ModelID: "gemma-main", Upstream: "http://unused.example",
	})
	if err != nil {
		t.Fatal(err)
	}
	assertPerfectBenchmark(t, report)
}

func TestBenchmarkPageRoleButtonsAreMouseCompatible(t *testing.T) {
	t.Parallel()

	model := workspaceContractModelWithRunners(t, "", []control.RunnerSnapshot{
		testRunner("main-one", "litert", "main", "running"),
		testRunner("embed-one", "llamacpp", "embedding", "running"),
	})
	model.width = 120
	model.height = 34
	model.setActiveTab("benchmark")
	var embeddingHit buttonHit
	for _, hit := range model.benchmarkPage().Hits() {
		if hit.action == "benchmark-role" && hit.payload == "embedding" {
			embeddingHit = hit
			break
		}
	}
	if embeddingHit.end == 0 {
		t.Fatal("embedding role mouse hit is missing")
	}
	next, cmd := model.Update(leftClick((embeddingHit.start+embeddingHit.end)/2, embeddingHit.row))
	if cmd != nil {
		t.Fatal("role click returned command")
	}
	if got := next.(Model).benchmarkWorkspace.role; got != "embedding" {
		t.Fatalf("role = %q, want embedding", got)
	}
}

func TestBenchmarkRerankingIncludesMainModelAdapters(t *testing.T) {
	t.Parallel()

	model := workspaceContractModelWithRunners(t, "", []control.RunnerSnapshot{
		testRunner("main-one", "litert", "main", "running"),
		testRunner("rerank-one", "llamacpp", "reranking", "running"),
		testRunner("embed-one", "llamacpp", "embedding", "running"),
	})
	model.benchmarkWorkspace.role = "reranking"
	runners := model.benchmarkRunners()
	if len(runners) != 2 || runners[0].ID != "main-one" || runners[1].ID != "rerank-one" {
		t.Fatalf("reranking candidates = %#v, want main adapter and dedicated reranker", runners)
	}
}

func assertPerfectBenchmark(t *testing.T, report benchmarkReport) {
	t.Helper()
	if len(report.Cases) != len(syntheticBenchmarkQueries) {
		t.Fatalf("cases = %d, want %d", len(report.Cases), len(syntheticBenchmarkQueries))
	}
	if report.Hit1 != 1 || report.Recall3 != 1 || report.MRR != 1 || report.NDCG10 != 1 {
		t.Fatalf("metrics = hit %.3f recall %.3f mrr %.3f ndcg %.3f", report.Hit1, report.Recall3, report.MRR, report.NDCG10)
	}
	if report.Duration <= 0 || report.Throughput <= 0 {
		t.Fatalf("performance = duration %s throughput %.2f", report.Duration, report.Throughput)
	}
	for index, result := range report.Cases {
		if result.Rank != 1 {
			t.Fatalf("case %d rank = %d, want 1", index, result.Rank)
		}
	}
}

func TestBenchmarkMetricRanks(t *testing.T) {
	t.Parallel()
	rankings := make([][]int, len(syntheticBenchmarkQueries))
	for i, query := range syntheticBenchmarkQueries {
		rankings[i] = []int{(query.Relevant + 1) % len(syntheticBenchmarkDocuments), query.Relevant}
	}
	report := buildBenchmarkReport(control.RunnerSnapshot{ID: "r", Role: "reranking"}, time.Second, 10, []time.Duration{time.Millisecond}, rankings)
	if report.Hit1 != 0 || report.Recall3 != 1 || report.MRR != 0.5 {
		t.Fatalf("rank-two metrics = hit %.3f recall %.3f mrr %.3f", report.Hit1, report.Recall3, report.MRR)
	}
	wantNDCG := 1 / math.Log2(3)
	if fmt.Sprintf("%.6f", report.NDCG10) != fmt.Sprintf("%.6f", wantNDCG) {
		t.Fatalf("ndcg = %.6f, want %.6f", report.NDCG10, wantNDCG)
	}
}
