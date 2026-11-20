package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"g0litellama/internal/benchmark"
	"g0litellama/internal/control"
	"g0litellama/internal/proxy"
	"g0litellama/internal/store"
)

func TestBenchmarkAPILifecycleProgressDuplicateCancelAndReconnect(t *testing.T) {
	var calls atomic.Int32
	secondStarted := make(chan struct{})
	releaseSecond := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := calls.Add(1)
		if call == 2 {
			close(secondStarted)
			select {
			case <-r.Context().Done():
			case <-releaseSecond:
			}
			return
		}
		writeRanking(w)
	}))
	defer upstream.Close()
	handler, bus, _, _ := benchmarkTestServer(t, upstream.URL)
	start := benchmarkStartRequestFor(t, handler, "rank", "reranking")
	if start.Code != http.StatusAccepted {
		t.Fatalf("start = %d: %s", start.Code, start.Body.String())
	}
	var mutation benchmarkMutationResponse
	if err := json.NewDecoder(start.Body).Decode(&mutation); err != nil {
		t.Fatal(err)
	}
	select {
	case <-secondStarted:
	case <-time.After(time.Second):
		t.Fatal("second query did not start")
	}
	waitForBenchmarkTask(t, bus, string(mutation.TaskID), func(task store.Task) bool { return task.Progress.Completed == 1 })
	task := bus.State().Tasks.Items[string(mutation.TaskID)]
	if task.Progress.Total != benchmark.QueryCount || task.Progress.Message != "completed 1 of 12 queries" {
		t.Fatalf("progress = %#v", task.Progress)
	}

	duplicate := benchmarkStartRequestFor(t, handler, "rank", "reranking")
	if duplicate.Code != http.StatusConflict || !strings.Contains(duplicate.Body.String(), "benchmark_active") {
		t.Fatalf("duplicate = %d: %s", duplicate.Code, duplicate.Body.String())
	}

	read := httptest.NewRecorder()
	handler.ServeHTTP(read, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/benchmarks/"+string(mutation.TaskID), nil))
	if read.Code != http.StatusOK || !strings.Contains(read.Body.String(), `"status":"running"`) || strings.Contains(read.Body.String(), `"result"`) {
		t.Fatalf("active read = %d: %s", read.Code, read.Body.String())
	}
	current := httptest.NewRecorder()
	handler.ServeHTTP(current, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/benchmarks", nil))
	if !strings.Contains(current.Body.String(), `"id":"`+string(mutation.TaskID)+`"`) || !strings.Contains(current.Body.String(), `"status":"running"`) {
		t.Fatalf("active reconnect read = %s", current.Body.String())
	}

	cancel := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/tasks/"+string(mutation.TaskID)+"/cancel", bytes.NewReader([]byte(`{"message":"stop"}`)))
	cancel.Header.Set("Content-Type", "application/json")
	cancelRec := httptest.NewRecorder()
	handler.ServeHTTP(cancelRec, cancel)
	if cancelRec.Code != http.StatusOK {
		t.Fatalf("cancel = %d: %s", cancelRec.Code, cancelRec.Body.String())
	}
	close(releaseSecond)
	waitForTaskStatus(t, bus, string(mutation.TaskID), store.TaskCancelled)
	read = httptest.NewRecorder()
	handler.ServeHTTP(read, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/benchmarks/"+string(mutation.TaskID), nil))
	if !strings.Contains(read.Body.String(), `"status":"cancelled"`) || strings.Contains(read.Body.String(), `"result"`) {
		t.Fatalf("cancelled read = %s", read.Body.String())
	}
}

func TestBenchmarkAPICompletedResultBoundsFailureAndServiceRestartLoss(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeRanking(w) }))
	defer upstream.Close()
	handler, bus, _, service := benchmarkTestServer(t, upstream.URL)
	start := benchmarkStartRequestFor(t, handler, "rank", "reranking")
	var mutation benchmarkMutationResponse
	_ = json.NewDecoder(start.Body).Decode(&mutation)
	waitForTaskStatus(t, bus, string(mutation.TaskID), store.TaskCompleted)
	read := httptest.NewRecorder()
	handler.ServeHTTP(read, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/benchmarks/"+string(mutation.TaskID), nil))
	if read.Code != http.StatusOK {
		t.Fatalf("read = %d: %s", read.Code, read.Body.String())
	}
	var response benchmarkReadResponse
	if err := json.NewDecoder(read.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	if response.Result == nil || len(response.Result.Report.Cases) != benchmark.QueryCount || response.Result.Report.ThroughputUnit != "docs/s" {
		t.Fatalf("result = %#v", response.Result)
	}
	if latest, ok := service.Latest(); !ok || latest.TaskID != string(mutation.TaskID) {
		t.Fatalf("latest = %#v, %v", latest, ok)
	}

	restarted := New(Options{CommandBus: bus, Benchmark: benchmark.NewService(nil)}).Handler()
	read = httptest.NewRecorder()
	restarted.ServeHTTP(read, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/benchmarks/"+string(mutation.TaskID), nil))
	if !strings.Contains(read.Body.String(), `"status":"completed"`) || strings.Contains(read.Body.String(), `"result"`) {
		t.Fatalf("restart read = %s", read.Body.String())
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "secret upstream failure", http.StatusBadGateway)
	}))
	defer failing.Close()
	failHandler, failBus, _, _ := benchmarkTestServer(t, failing.URL)
	failStart := benchmarkStartRequestFor(t, failHandler, "rank", "reranking")
	_ = json.NewDecoder(failStart.Body).Decode(&mutation)
	waitForTaskStatus(t, failBus, string(mutation.TaskID), store.TaskFailed)
	if failBus.State().Tasks.Items[string(mutation.TaskID)].Error == "" {
		t.Fatal("failed benchmark omitted task error")
	}
}

func TestBenchmarkRoutesRequireDesktopSessionAndAllowedOrigin(t *testing.T) {
	session, _, err := NewDesktopSession()
	if err != nil {
		t.Fatal(err)
	}
	handler := New(Options{DesktopSession: session, AllowedOrigins: []string{"http://127.0.0.1:5173"}, Benchmark: benchmark.NewService(nil)}).Handler()
	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/benchmarks", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("session status = %d", unauthorized.Code)
	}
	badOriginReq := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/benchmarks", nil)
	badOriginReq.Header.Set("Origin", "https://evil.example")
	badOrigin := httptest.NewRecorder()
	handler.ServeHTTP(badOrigin, badOriginReq)
	if badOrigin.Code == http.StatusOK {
		t.Fatalf("disallowed origin status = %d", badOrigin.Code)
	}
}

func TestBenchmarkStartValidatesRoleAndRunnerReadiness(t *testing.T) {
	handler, _, _, _ := benchmarkTestServer(t, "http://127.0.0.1:1")
	for _, test := range []struct {
		name     string
		runnerID string
		role     string
		status   int
		code     string
	}{
		{name: "unsupported role", runnerID: "rank", role: "chat", status: http.StatusBadRequest, code: ErrCodeBadRequest},
		{name: "missing runner", runnerID: "missing", role: "reranking", status: http.StatusNotFound, code: "runner_not_found"},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := benchmarkStartRequestFor(t, handler, test.runnerID, test.role)
			if response.Code != test.status || !strings.Contains(response.Body.String(), `"code":"`+test.code+`"`) {
				t.Fatalf("response = %d: %s", response.Code, response.Body.String())
			}
		})
	}
}

func TestEmbeddingBenchmarkValidatesOptionsAndLeavesPublicInputUntouched(t *testing.T) {
	const plain = "User-supplied text."
	const formatted = "task: search result | query: Already formatted text."
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Input json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			http.Error(w, "invalid input", http.StatusBadRequest)
			return
		}
		var inputs []string
		if err := json.Unmarshal(payload.Input, &inputs); err != nil {
			_, _ = w.Write(payload.Input)
			return
		}
		data := make([]map[string]any, len(inputs))
		for i := range inputs {
			data[i] = map[string]any{"index": i, "embedding": []float64{1}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer upstream.Close()
	bus := store.NewCommandBus(store.AppState{})
	service := benchmark.NewService(nil)
	runners := staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{
		{ID: "embedding", Role: "embedding", Runtime: "llamacpp", ModelID: "local-model", Upstream: upstream.URL, Launch: true, State: "running", Health: "healthy"},
		{ID: "rank", Role: "reranking", ModelID: "rank-model", Upstream: upstream.URL, Launch: true, State: "running", Health: "healthy"},
	}}}
	operations := control.NewOperations(control.OperationsOptions{CommandBus: bus, RunnerController: runners, Benchmark: service})
	defer operations.Close()
	openAIProxy, err := proxy.New(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	openAIProxy.SetRunnerTargetResolver(func(*http.Request) (proxy.Target, bool) {
		return proxy.Target{Upstream: upstream.URL, Runtime: "llamacpp", ModelID: "embeddinggemma2-gguf", Managed: true}, true
	})
	server := New(Options{Proxy: openAIProxy, CommandBus: bus, RunnerController: runners, Operations: operations, Benchmark: service})
	defer server.Close()
	handler := server.Handler()

	for _, tc := range []struct {
		runnerID, role, format, family, message string
	}{
		{"embedding", "embedding", "retrieval", "", "select modelFamily"},
		{"embedding", "embedding", "arbitrary", "", "format must be plain or retrieval"},
		{"embedding", "embedding", "retrieval", "arbitrary", "modelFamily must be qwen or gemma"},
		{"rank", "reranking", "plain", "", "apply only to the embedding role"},
	} {
		response := postBenchmarkStart(t, handler, benchmarkStartRequest{
			RunnerID: tc.runnerID, Role: tc.role, EmbeddingOptions: benchmark.EmbeddingOptions{Format: tc.format, ModelFamily: tc.family},
		})
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), tc.message) {
			t.Fatalf("invalid benchmark start = %d: %s", response.Code, response.Body.String())
		}
	}
	if len(bus.State().Tasks.Items) != 0 {
		t.Fatal("invalid options created a benchmark task")
	}

	start := postBenchmarkStart(t, handler, benchmarkStartRequest{
		RunnerID: "embedding", Role: "embedding", EmbeddingOptions: benchmark.EmbeddingOptions{Format: "retrieval", ModelFamily: "gemma"},
	})
	var accepted benchmarkMutationResponse
	if start.Code != http.StatusAccepted || json.Unmarshal(start.Body.Bytes(), &accepted) != nil {
		t.Fatalf("benchmark start = %d: %s", start.Code, start.Body.String())
	}
	waitForTaskStatus(t, bus, string(accepted.TaskID), store.TaskCompleted)
	read := httptest.NewRecorder()
	handler.ServeHTTP(read, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/benchmarks/"+string(accepted.TaskID), nil))
	var response benchmarkReadResponse
	if read.Code != http.StatusOK || json.Unmarshal(read.Body.Bytes(), &response) != nil ||
		response.Result == nil || response.Result.Report.Format != "retrieval" || response.Result.Report.ModelFamily != "gemma" {
		t.Fatalf("benchmark result = %d: %s", read.Code, read.Body.String())
	}

	for _, input := range []string{plain, formatted} {
		body, _ := json.Marshal(map[string]any{"model": "embeddinggemma2-gguf", "input": input})
		request := httptest.NewRequest(http.MethodPost, "/v1/embeddings", bytes.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		var actual string
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &actual) != nil || actual != input {
			t.Fatalf("public input changed: %d: %s", response.Code, response.Body.String())
		}
	}
}

func TestBenchmarkResultRejectsNonBenchmarkTask(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{Tasks: store.TaskState{Items: map[string]store.Task{
		"other": {ID: "other", Kind: store.TaskKindRunnerStart, Status: store.TaskCompleted},
	}}})
	handler := New(Options{CommandBus: bus, Benchmark: benchmark.NewService(nil)}).Handler()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/benchmarks/other", nil))
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), `"code":"`+ErrCodeNotFound+`"`) {
		t.Fatalf("response = %d: %s", response.Code, response.Body.String())
	}
}

func benchmarkTestServer(t *testing.T, upstream string) (http.Handler, *store.CommandBus, control.Operations, *benchmark.Service) {
	t.Helper()
	bus := store.NewCommandBus(store.AppState{})
	service := benchmark.NewService(nil)
	runners := staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{{ID: "rank", Role: "reranking", ModelID: "rank-model", Upstream: upstream, Launch: true, State: "running", Health: "healthy"}}}}
	operations := control.NewOperations(control.OperationsOptions{CommandBus: bus, RunnerController: runners, Benchmark: service})
	t.Cleanup(operations.Close)
	return New(Options{CommandBus: bus, RunnerController: runners, Operations: operations, Benchmark: service}).Handler(), bus, operations, service
}

func benchmarkStartRequestFor(t *testing.T, handler http.Handler, runnerID, role string) *httptest.ResponseRecorder {
	t.Helper()
	return postBenchmarkStart(t, handler, benchmarkStartRequest{RunnerID: runnerID, Role: role})
}

func postBenchmarkStart(t *testing.T, handler http.Handler, request benchmarkStartRequest) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/benchmarks", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func writeRanking(w http.ResponseWriter) {
	results := make([]map[string]int, benchmark.DocumentCount)
	for index := range results {
		results[index] = map[string]int{"index": index}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
}

func waitForBenchmarkTask(t *testing.T, bus *store.CommandBus, id string, done func(store.Task) bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if task, ok := bus.State().Tasks.Items[id]; ok && done(task) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("task %s did not reach expected state: %#v", id, bus.State().Tasks.Items[id])
}
