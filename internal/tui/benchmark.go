package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"g0litellama/internal/control"
	"g0litellama/internal/proxyroute"
)

const syntheticBenchmarkName = "Synthetic retrieval v1"

var syntheticBenchmarkDocuments = []string{
	"Paris is the capital city of France.",
	"Paris, Texas is a city in Lamar County in the United States.",
	"Berlin is Germany's capital and largest city.",
	"Mars is called the Red Planet because iron minerals in its soil oxidize.",
	"Jupiter is the largest planet and has a storm called the Great Red Spot.",
	"Photosynthesis lets plants convert light energy into chemical energy.",
	"Cellular respiration releases energy from glucose inside cells.",
	"Go is a compiled programming language designed at Google.",
	"Go is also an ancient board game played with black and white stones.",
	"Pure water freezes at 0 degrees Celsius at standard pressure.",
	"Pure water boils at 100 degrees Celsius at sea level.",
	"Python lists are mutable ordered collections written with square brackets.",
	"Pythons are nonvenomous constricting snakes found in Africa, Asia, and Australia.",
	"Apollo 11 landed the first humans on the Moon in July 1969.",
	"Moon phases result from the changing view of the Moon's sunlit half.",
	"Alexander Fleming discovered penicillin in 1928.",
	"Frederick Banting and Charles Best helped discover insulin in 1921.",
	"Mount Everest has the highest elevation above sea level.",
	"Mauna Kea is taller than Everest when measured from its underwater base.",
	"The Pacific Ocean is the largest and deepest ocean on Earth.",
	"The Atlantic Ocean separates the Americas from Europe and Africa.",
	"HTTP status 404 means that the requested resource was not found.",
	"HTTP status 500 reports an internal server error.",
	"Light in vacuum travels at approximately 299,792 kilometers per second.",
}

var syntheticBenchmarkQueries = []benchmarkQuery{
	{Text: "What is the capital of France?", Relevant: 0},
	{Text: "Which city is Germany's capital?", Relevant: 2},
	{Text: "Why is Mars known as the red planet?", Relevant: 3},
	{Text: "How do plants turn sunlight into stored energy?", Relevant: 5},
	{Text: "Which programming language was designed at Google?", Relevant: 7},
	{Text: "At what Celsius temperature does water freeze?", Relevant: 9},
	{Text: "Are Python list values mutable?", Relevant: 11},
	{Text: "When did people first land on the Moon?", Relevant: 13},
	{Text: "Who discovered penicillin and when?", Relevant: 15},
	{Text: "Which mountain is highest above sea level?", Relevant: 17},
	{Text: "What is Earth's largest ocean?", Relevant: 19},
	{Text: "What does an HTTP 404 response mean?", Relevant: 21},
}

type benchmarkQuery struct {
	Text     string
	Relevant int
}

type benchmarkCaseResult struct {
	Query string
	Rank  int
}

type benchmarkReport struct {
	RunnerID   string
	Role       string
	Duration   time.Duration
	Throughput float64
	P50        time.Duration
	P95        time.Duration
	Hit1       float64
	Recall3    float64
	MRR        float64
	NDCG10     float64
	Cases      []benchmarkCaseResult
}

type benchmarkWorkspace struct {
	role      string
	runnerIDs map[string]string
	busy      bool
	report    benchmarkReport
	err       string
}

type benchmarkResultMsg struct {
	report benchmarkReport
	err    error
}

func (m Model) benchmarkRunners() []control.RunnerSnapshot {
	runners := make([]control.RunnerSnapshot, 0)
	for _, runner := range m.snapshot.Runners {
		if runner.Role == m.benchmarkWorkspace.role || (m.benchmarkWorkspace.role == "reranking" && runner.Role == "main") {
			runners = append(runners, runner)
		}
	}
	return runners
}

func (m Model) selectedBenchmarkRunner() (control.RunnerSnapshot, bool) {
	runners := m.benchmarkRunners()
	selected := m.benchmarkWorkspace.runnerIDs[m.benchmarkWorkspace.role]
	for _, runner := range runners {
		if runner.ID == selected {
			return runner, true
		}
	}
	if len(runners) == 0 {
		return control.RunnerSnapshot{}, false
	}
	return runners[0], true
}

func (m *Model) setBenchmarkRole(role string) {
	if role == "main" || role == "embedding" || role == "reranking" {
		m.benchmarkWorkspace.role = role
		m.benchmarkWorkspace.err = ""
	}
}

func (m *Model) cycleBenchmarkRunner(delta int) {
	runners := m.benchmarkRunners()
	if len(runners) == 0 {
		return
	}
	selected, _ := m.selectedBenchmarkRunner()
	index := 0
	for i := range runners {
		if runners[i].ID == selected.ID {
			index = i
			break
		}
	}
	index = (index + delta) % len(runners)
	if index < 0 {
		index += len(runners)
	}
	m.benchmarkWorkspace.runnerIDs[m.benchmarkWorkspace.role] = runners[index].ID
}

func (m Model) startBenchmark() (Model, tea.Cmd) {
	if m.benchmarkWorkspace.busy {
		return m, nil
	}
	runner, ok := m.selectedBenchmarkRunner()
	if !ok {
		m.benchmarkWorkspace.err = "no runner for " + m.benchmarkWorkspace.role
		return m, nil
	}
	m.benchmarkWorkspace.runnerIDs[m.benchmarkWorkspace.role] = runner.ID
	m.benchmarkWorkspace.busy = true
	m.benchmarkWorkspace.err = ""
	baseURL := m.benchmarkBaseURL()
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 10*time.Minute)
		defer cancel()
		report, err := runSyntheticBenchmark(ctx, baseURL, runner)
		return benchmarkResultMsg{report: report, err: err}
	}
}

func (m Model) benchmarkBaseURL() string {
	parsed, err := url.Parse(m.chatEndpoint)
	if err != nil {
		return "http://127.0.0.1:9379"
	}
	parsed.Path = strings.TrimSuffix(strings.TrimRight(parsed.Path, "/"), "/v1/chat/completions")
	parsed.RawPath = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return strings.TrimRight(parsed.String(), "/")
}

func runSyntheticBenchmark(ctx context.Context, baseURL string, runner control.RunnerSnapshot) (benchmarkReport, error) {
	if runner.Role == "embedding" {
		return runEmbeddingBenchmark(ctx, runner)
	}
	return runRerankBenchmark(ctx, baseURL, runner)
}

func runEmbeddingBenchmark(ctx context.Context, runner control.RunnerSnapshot) (benchmarkReport, error) {
	endpoint, err := benchmarkEndpoint(runner.Upstream, "/v1/embeddings")
	if err != nil {
		return benchmarkReport{}, err
	}
	started := time.Now()
	docInputs := make([]string, len(syntheticBenchmarkDocuments))
	for i, document := range syntheticBenchmarkDocuments {
		docInputs[i] = "title: none | text: " + document
	}
	docRequestStarted := time.Now()
	docVectors, err := requestEmbeddings(ctx, endpoint, benchmarkModelID(runner), docInputs)
	if err != nil {
		return benchmarkReport{}, err
	}
	latencies := make([]time.Duration, 0, len(syntheticBenchmarkQueries)+1)
	latencies = append(latencies, time.Since(docRequestStarted))
	rankings := make([][]int, 0, len(syntheticBenchmarkQueries))
	for _, query := range syntheticBenchmarkQueries {
		requestStarted := time.Now()
		vectors, err := requestEmbeddings(ctx, endpoint, benchmarkModelID(runner), []string{"task: search result | query: " + query.Text})
		latencies = append(latencies, time.Since(requestStarted))
		if err != nil {
			return benchmarkReport{}, err
		}
		if len(vectors) != 1 {
			return benchmarkReport{}, fmt.Errorf("embedding runner returned %d query vectors, want 1", len(vectors))
		}
		rankings = append(rankings, rankByCosine(vectors[0], docVectors))
	}
	duration := time.Since(started)
	return buildBenchmarkReport(runner, duration, float64(len(docInputs)+len(syntheticBenchmarkQueries))/duration.Seconds(), latencies, rankings), nil
}

func runRerankBenchmark(ctx context.Context, baseURL string, runner control.RunnerSnapshot) (benchmarkReport, error) {
	endpoint := strings.TrimRight(baseURL, "/") + "/v1/rerank"
	model := runner.ID
	if runner.Role == "reranking" {
		var err error
		endpoint, err = benchmarkEndpoint(runner.Upstream, "/v1/rerank")
		if err != nil {
			return benchmarkReport{}, err
		}
		model = benchmarkModelID(runner)
	}
	started := time.Now()
	latencies := make([]time.Duration, 0, len(syntheticBenchmarkQueries))
	rankings := make([][]int, 0, len(syntheticBenchmarkQueries))
	for _, query := range syntheticBenchmarkQueries {
		requestStarted := time.Now()
		ranking, err := requestRerank(ctx, endpoint, model, query.Text, syntheticBenchmarkDocuments)
		latencies = append(latencies, time.Since(requestStarted))
		if err != nil {
			return benchmarkReport{}, err
		}
		rankings = append(rankings, ranking)
	}
	duration := time.Since(started)
	documents := len(syntheticBenchmarkDocuments) * len(syntheticBenchmarkQueries)
	return buildBenchmarkReport(runner, duration, float64(documents)/duration.Seconds(), latencies, rankings), nil
}

func benchmarkEndpoint(raw, path string) (string, error) {
	target, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return "", fmt.Errorf("invalid runner upstream %q", raw)
	}
	addition := &url.URL{Path: path}
	target.Path, target.RawPath = proxyroute.JoinURLPath(target, addition)
	return target.String(), nil
}

func benchmarkModelID(runner control.RunnerSnapshot) string {
	if model := strings.TrimSpace(runner.ModelID); model != "" {
		return model
	}
	return runner.ID
}

func requestEmbeddings(ctx context.Context, endpoint, model string, input []string) ([][]float64, error) {
	var response struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}
	if err := postBenchmarkJSON(ctx, endpoint, map[string]any{"model": model, "input": input}, &response); err != nil {
		return nil, err
	}
	vectors := make([][]float64, len(input))
	for _, item := range response.Data {
		if item.Index < 0 || item.Index >= len(vectors) || len(item.Embedding) == 0 {
			return nil, fmt.Errorf("embedding runner returned invalid vector index %d", item.Index)
		}
		vectors[item.Index] = item.Embedding
	}
	for i, vector := range vectors {
		if len(vector) == 0 {
			return nil, fmt.Errorf("embedding runner omitted vector %d", i)
		}
	}
	return vectors, nil
}

func requestRerank(ctx context.Context, endpoint, model, query string, documents []string) ([]int, error) {
	var response struct {
		Results []rerankResult `json:"results"`
	}
	request := map[string]any{"model": model, "query": query, "documents": documents, "top_n": len(documents)}
	if err := postBenchmarkJSON(ctx, endpoint, request, &response); err != nil {
		return nil, err
	}
	ranking := make([]int, len(response.Results))
	seen := make([]bool, len(documents))
	for i, result := range response.Results {
		if result.Index < 0 || result.Index >= len(documents) || seen[result.Index] {
			return nil, fmt.Errorf("rerank runner returned invalid document index %d", result.Index)
		}
		seen[result.Index] = true
		ranking[i] = result.Index
	}
	if len(ranking) != len(documents) {
		return nil, fmt.Errorf("rerank runner returned %d documents, want %d", len(ranking), len(documents))
	}
	return ranking, nil
}

type rerankResult struct {
	Index int `json:"index"`
}

func postBenchmarkJSON(ctx context.Context, endpoint string, request any, response any) error {
	body, err := json.Marshal(request)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return fmt.Errorf("%s returned %s: %s", endpoint, res.Status, strings.TrimSpace(string(message)))
	}
	if err := json.NewDecoder(res.Body).Decode(response); err != nil {
		return fmt.Errorf("decode %s response: %w", endpoint, err)
	}
	return nil
}

func rankByCosine(query []float64, documents [][]float64) []int {
	ranking := make([]int, len(documents))
	for i := range ranking {
		ranking[i] = i
	}
	sort.SliceStable(ranking, func(i, j int) bool {
		return cosine(query, documents[ranking[i]]) > cosine(query, documents[ranking[j]])
	})
	return ranking
}

func cosine(a, b []float64) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return -1
	}
	var dot, normA, normB float64
	for i := range a {
		dot += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}
	if normA == 0 || normB == 0 {
		return -1
	}
	return dot / math.Sqrt(normA*normB)
}

func buildBenchmarkReport(runner control.RunnerSnapshot, duration time.Duration, throughput float64, latencies []time.Duration, rankings [][]int) benchmarkReport {
	report := benchmarkReport{RunnerID: runner.ID, Role: runner.Role, Duration: duration, Throughput: throughput}
	report.P50, report.P95 = benchmarkPercentiles(latencies)
	for i, query := range syntheticBenchmarkQueries {
		rank := rankingPosition(rankings[i], query.Relevant)
		report.Cases = append(report.Cases, benchmarkCaseResult{Query: query.Text, Rank: rank})
		if rank == 1 {
			report.Hit1++
		}
		if rank > 0 && rank <= 3 {
			report.Recall3++
		}
		if rank > 0 {
			report.MRR += 1 / float64(rank)
			if rank <= 10 {
				report.NDCG10 += 1 / math.Log2(float64(rank)+1)
			}
		}
	}
	count := float64(len(syntheticBenchmarkQueries))
	report.Hit1 /= count
	report.Recall3 /= count
	report.MRR /= count
	report.NDCG10 /= count
	return report
}

func rankingPosition(ranking []int, relevant int) int {
	for i, index := range ranking {
		if index == relevant {
			return i + 1
		}
	}
	return 0
}

func benchmarkPercentiles(values []time.Duration) (time.Duration, time.Duration) {
	if len(values) == 0 {
		return 0, 0
	}
	sorted := append([]time.Duration(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	percentile := func(p float64) time.Duration {
		index := int(math.Ceil(p*float64(len(sorted)))) - 1
		return sorted[max(0, min(index, len(sorted)-1))]
	}
	return percentile(0.50), percentile(0.95)
}
