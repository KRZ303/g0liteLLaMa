package control

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"g0litellama/internal/backendprobe"
	"g0litellama/internal/benchmark"
	"g0litellama/internal/catalog"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/store"
)

func TestBenchmarkOperationProgressDuplicateAndRunnerStopCancellation(t *testing.T) {
	started := make(chan struct{})
	service := benchmark.NewService(&http.Client{Transport: controlRoundTripperFunc(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})})
	runners := &benchmarkOperationRunnerController{snapshot: readyBenchmarkRunner("http://runner.invalid")}
	bus := store.NewCommandBus(store.AppState{})
	operations := NewOperations(OperationsOptions{CommandBus: bus, RunnerController: runners, Benchmark: service})
	defer operations.Close()
	op, err := operations.StartBenchmark(context.Background(), OperationRequest{ID: "benchmark-1", Source: store.SourceAPI}, "rank", "reranking", benchmark.EmbeddingOptions{})
	if err != nil {
		t.Fatal(err)
	}
	op.Start()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("benchmark did not start")
	}
	if _, err := operations.StartBenchmark(context.Background(), OperationRequest{ID: "benchmark-2", Source: store.SourceAPI}, "rank", "reranking", benchmark.EmbeddingOptions{}); !errors.Is(err, ErrBenchmarkActive) {
		t.Fatalf("duplicate error = %v", err)
	}
	stop, err := operations.RunnerAction(context.Background(), OperationRequest{ID: "stop-rank", Source: store.SourceAPI}, "stop", "rank")
	if err != nil {
		t.Fatal(err)
	}
	stop.Start()
	if result := <-stop.Done; result.Err != nil {
		t.Fatal(result.Err)
	}
	stop.Finish()
	if result := <-op.Done; !errors.Is(result.Err, context.Canceled) {
		t.Fatalf("benchmark error = %v", result.Err)
	}
	op.Finish()
	task := bus.State().Tasks.Items["benchmark-1"]
	if task.Status != store.TaskCancelled {
		t.Fatalf("benchmark task = %#v", task)
	}
	if runners.stops != 1 {
		t.Fatalf("runner stops = %d", runners.stops)
	}
}

func TestBenchmarkOperationStoresBoundedResultAndCompleteProgress(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		results := make([]map[string]int, benchmark.DocumentCount)
		for i := range results {
			results[i] = map[string]int{"index": i}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	}))
	defer upstream.Close()
	service := benchmark.NewService(nil)
	bus := store.NewCommandBus(store.AppState{})
	operations := NewOperations(OperationsOptions{CommandBus: bus, RunnerController: &benchmarkOperationRunnerController{snapshot: readyBenchmarkRunner(upstream.URL)}, Benchmark: service})
	defer operations.Close()
	op, err := operations.StartBenchmark(context.Background(), OperationRequest{ID: "benchmark-complete", Source: store.SourceAPI}, "rank", "reranking", benchmark.EmbeddingOptions{})
	if err != nil {
		t.Fatal(err)
	}
	op.Start()
	result := <-op.Done
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	op.Finish()
	task := bus.State().Tasks.Items["benchmark-complete"]
	if task.Status != store.TaskCompleted || task.Progress.Completed != benchmark.QueryCount || task.Progress.Total != benchmark.QueryCount || task.Progress.Percent != 100 {
		t.Fatalf("task = %#v", task)
	}
	if len(result.Benchmark.Cases) != benchmark.QueryCount {
		t.Fatalf("cases = %d", len(result.Benchmark.Cases))
	}
	if stored, ok := service.Result("benchmark-complete"); !ok || len(stored.Report.Cases) != benchmark.QueryCount {
		t.Fatalf("stored = %#v, %v", stored, ok)
	}
}

func readyBenchmarkRunner(upstream string) RunnerSnapshotResponse {
	return RunnerSnapshotResponse{Runners: []RunnerSnapshot{{ID: "rank", Role: "reranking", ModelID: "rank-model", Upstream: upstream, Launch: true, State: "running", Health: "healthy"}}}
}

type benchmarkOperationRunnerController struct {
	snapshot RunnerSnapshotResponse
	stops    int
}

type controlRoundTripperFunc func(*http.Request) (*http.Response, error)

func (function controlRoundTripperFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

func (c *benchmarkOperationRunnerController) Snapshot() RunnerSnapshotResponse { return c.snapshot }
func (c *benchmarkOperationRunnerController) CreateRunner(context.Context, RunnerSpec) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, nil
}
func (c *benchmarkOperationRunnerController) UpdateRunner(context.Context, string, RunnerPatch) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, nil
}
func (c *benchmarkOperationRunnerController) RouteRunner(context.Context, string, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, nil
}
func (c *benchmarkOperationRunnerController) StartRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, nil
}
func (c *benchmarkOperationRunnerController) StopRunner(context.Context, string) (RunnerSnapshot, error) {
	c.stops++
	return c.snapshot.Runners[0], nil
}
func (c *benchmarkOperationRunnerController) RestartRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, nil
}
func (c *benchmarkOperationRunnerController) CloseRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, nil
}

func TestOperationsCancelOwnsProbeTaskLifecycle(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	prober := &blockingOperationProber{started: make(chan struct{}), cancelled: make(chan struct{})}
	operations := NewOperations(OperationsOptions{CommandBus: bus, BackendProber: prober})
	defer operations.Close()

	op, err := operations.ProbeBackends(context.Background(), OperationRequest{ID: "shared-probe", Source: store.SourceTUI}, backendprobe.Request{})
	if err != nil {
		t.Fatalf("start probe: %v", err)
	}
	if got := bus.State().Tasks.Items[string(op.TaskID)].Status; got != store.TaskRunning {
		t.Fatalf("task status before command = %q, want running", got)
	}
	op.Start()
	select {
	case <-prober.started:
	case <-time.After(time.Second):
		t.Fatal("probe did not start")
	}
	result, err := operations.Cancel(context.Background(), TaskCancellation{TaskID: op.TaskID, Source: store.SourceAPI, Message: "cancel from transport"})
	if err != nil {
		t.Fatalf("cancel probe: %v", err)
	}
	if !result.Managed {
		t.Fatal("cancel did not reach the shared operation")
	}
	select {
	case <-prober.cancelled:
	case <-time.After(time.Second):
		t.Fatal("probe context was not cancelled")
	}
	<-op.Done
	op.Finish()
	if got := bus.State().Tasks.Items[string(op.TaskID)].Status; got != store.TaskCancelled {
		t.Fatalf("task status after cancel = %q, want cancelled", got)
	}
}

func TestOperationDoneReleasesRegistrationBeforePublication(t *testing.T) {
	eventLog := &blockingTaskCancelEventLog{entered: make(chan struct{}), release: make(chan struct{})}
	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(eventLog))
	operations := NewOperations(OperationsOptions{CommandBus: bus})
	var releaseOnce sync.Once
	defer func() {
		releaseOnce.Do(func() { close(eventLog.release) })
		operations.Close()
	}()
	service := operations.(*operationsService)
	requestContext, cancelRequest := context.WithCancel(context.Background())
	started := make(chan struct{})
	op, err := service.startWithRequestCancellation(
		requestContext,
		"done-release",
		"done-release",
		taskCreateEnvelope(OperationRequest{ID: "done-release", Source: store.SourceAPI}, store.TaskKindRunnerStart, "runners.valid-runner.start", "test", "test"),
		func(ctx context.Context) OperationResult {
			close(started)
			<-ctx.Done()
			return OperationResult{Err: ctx.Err()}
		},
		taskTerminal{cancelMessage: "cancelled"},
	)
	if err != nil {
		t.Fatal(err)
	}
	op.Start()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("operation did not start")
	}
	cancelRequest()
	select {
	case result := <-op.Done:
		if !errors.Is(result.Err, context.Canceled) {
			t.Fatalf("operation error = %v, want context canceled", result.Err)
		}
	case <-time.After(time.Second):
		t.Fatal("operation did not finish")
	}
	select {
	case <-eventLog.entered:
	case <-time.After(time.Second):
		t.Fatal("terminal dispatch did not start")
	}
	if operations.Active(op.TaskID) {
		t.Fatalf("operation %q remained active after Done", op.TaskID)
	}
	releaseOnce.Do(func() { close(eventLog.release) })
	op.Finish()
}

func TestRuntimeOperationsRejectSharedStatePathUntilCancellationFinishes(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	installer := &blockingStatePathRuntimeInstaller{started: make(chan struct{})}
	operations := NewOperations(OperationsOptions{CommandBus: bus, RuntimeInstaller: installer})
	defer operations.Close()

	install, err := operations.InstallRuntime(context.Background(), OperationRequest{ID: "runtime-install-1", Source: store.SourceAPI}, "macos-arm64")
	if err != nil {
		t.Fatal(err)
	}
	install.Start()
	select {
	case <-installer.started:
	case <-time.After(time.Second):
		t.Fatal("runtime install did not start")
	}
	if _, err := operations.DeleteRuntime(context.Background(), OperationRequest{ID: "runtime-delete-duplicate", Source: store.SourceAPI}, "macos-arm64"); !errors.Is(err, ErrOperationActive) {
		t.Fatalf("duplicate runtime error = %v, want ErrOperationActive", err)
	}
	if len(bus.State().Tasks.Items) != 1 {
		t.Fatalf("duplicate runtime created task: %#v", bus.State().Tasks.Items)
	}
	if _, err := operations.Cancel(context.Background(), TaskCancellation{TaskID: install.TaskID, Source: store.SourceAPI}); err != nil {
		t.Fatal(err)
	}
	<-install.Done
	install.Finish()
	waitForOperationInactive(t, operations, install.TaskID)

	retry, err := operations.DeleteRuntime(context.Background(), OperationRequest{ID: "runtime-delete-retry", Source: store.SourceAPI}, "macos-arm64")
	if err != nil {
		t.Fatalf("runtime retry after cancel: %v", err)
	}
	retry.Start()
	if result := <-retry.Done; result.Err != nil {
		t.Fatal(result.Err)
	}
	retry.Finish()
}

func TestModelOperationsRejectSharedStatePathUntilCompletionFinishes(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var startedOnce sync.Once
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		startedOnce.Do(func() { close(started) })
		<-release
		_, _ = w.Write([]byte("model-data"))
	}))
	t.Cleanup(upstream.Close)
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	modelCatalog := catalog.NewDefault(t.TempDir(), catalog.WithBaseURL(upstream.URL), catalog.WithEntrySHA256("gemma4-gguf", "78af4dc485eb32a809e795bfca78a4f5313401b58d9bc81cc4d1b89445b97333"))
	bus := store.NewCommandBus(store.AppState{})
	operations := NewOperations(OperationsOptions{CommandBus: bus, ModelCatalog: modelCatalog})
	defer operations.Close()

	download, err := operations.DownloadModel(context.Background(), OperationRequest{ID: "model-download-1", Source: store.SourceAPI}, catalog.DownloadRequest{ID: "gemma4-gguf"})
	if err != nil {
		t.Fatal(err)
	}
	download.Start()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("model download did not start")
	}
	if _, err := operations.DownloadModel(context.Background(), OperationRequest{ID: "model-download-duplicate", Source: store.SourceAPI}, catalog.DownloadRequest{ID: "gemma4-gguf"}); !errors.Is(err, ErrOperationActive) {
		t.Fatalf("duplicate model error = %v, want ErrOperationActive", err)
	}
	if len(bus.State().Tasks.Items) != 1 {
		t.Fatalf("duplicate model created task: %#v", bus.State().Tasks.Items)
	}
	close(release)
	if result := <-download.Done; result.Err != nil {
		t.Fatal(result.Err)
	}
	waitForOperationInactive(t, operations, download.TaskID)

	retry, err := operations.DownloadModel(context.Background(), OperationRequest{ID: "model-download-retry", Source: store.SourceAPI}, catalog.DownloadRequest{ID: "gemma4-gguf"})
	if err != nil {
		t.Fatalf("model retry after completion: %v", err)
	}
	download.Finish()
	if _, err := operations.Cancel(context.Background(), TaskCancellation{TaskID: retry.TaskID, Source: store.SourceAPI}); err != nil {
		t.Fatal(err)
	}
	<-retry.Done
	retry.Finish()
}

func TestOperationsCloseDoesNotDependOnConsumerFinish(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	operations := NewOperations(OperationsOptions{CommandBus: bus, RuntimeInstaller: &blockingStatePathRuntimeInstaller{}})
	op, err := operations.DeleteRuntime(context.Background(), OperationRequest{ID: "delete-without-finish", Source: store.SourceAPI}, "macos-arm64")
	if err != nil {
		t.Fatal(err)
	}
	op.Start()
	if result := <-op.Done; result.Err != nil {
		t.Fatal(result.Err)
	}
	closed := make(chan struct{})
	go func() {
		operations.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("Close waited for consumer Finish")
	}
}

func TestOperationsOwnRunnerMutations(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	runners := &recordingOperationRunnerController{}
	operations := NewOperations(OperationsOptions{CommandBus: bus, RunnerController: runners})
	defer operations.Close()

	cases := []struct {
		name  string
		start func() (Operation, error)
		want  string
	}{
		{
			name: "create",
			start: func() (Operation, error) {
				return operations.CreateRunner(context.Background(), OperationRequest{ID: "create-runner", Source: store.SourceTUI}, RunnerSpec{ID: "runner-1"})
			},
			want: "create:runner-1",
		},
		{
			name: "update",
			start: func() (Operation, error) {
				return operations.UpdateRunner(context.Background(), OperationRequest{ID: "update-runner", Source: store.SourceTUI}, "runner-1", RunnerPatch{})
			},
			want: "update:runner-1",
		},
		{
			name: "route",
			start: func() (Operation, error) {
				return operations.RouteRunner(context.Background(), OperationRequest{ID: "route-runner", Source: store.SourceTUI}, "main", "runner-1")
			},
			want: "route:main:runner-1",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			op, err := tc.start()
			if err != nil {
				t.Fatalf("start operation: %v", err)
			}
			op.Start()
			if result := <-op.Done; result.Err != nil {
				t.Fatalf("operation result: %v", result.Err)
			}
			op.Finish()
			if got := bus.State().Tasks.Items[string(op.TaskID)].Status; got != store.TaskCompleted {
				t.Fatalf("task status = %q, want completed", got)
			}
		})
	}
	if got, want := runners.calls, []string{"create:runner-1", "update:runner-1", "route:main:runner-1"}; !equalStrings(got, want) {
		t.Fatalf("calls = %#v, want %#v", got, want)
	}
}

type blockingOperationProber struct {
	started   chan struct{}
	cancelled chan struct{}
}

type blockingTaskCancelEventLog struct {
	entered chan struct{}
	release chan struct{}
}

func (l *blockingTaskCancelEventLog) AppendAction(action store.ActionEnvelope) error {
	if action.Type == store.ActionTypeTaskCancel {
		close(l.entered)
		<-l.release
	}
	return nil
}

func (*blockingTaskCancelEventLog) AppendEvents([]store.StoredEvent) error { return nil }

func (*blockingTaskCancelEventLog) Since(store.StateRevision) ([]store.StoredEvent, error) {
	return nil, nil
}

type blockingStatePathRuntimeInstaller struct {
	started chan struct{}
	once    sync.Once
}

func (i *blockingStatePathRuntimeInstaller) UVState() string { return "first-install" }

func (i *blockingStatePathRuntimeInstaller) List(context.Context) ([]runtimeinstaller.Candidate, error) {
	return []runtimeinstaller.Candidate{{Key: "macos-arm64"}}, nil
}

func (i *blockingStatePathRuntimeInstaller) Install(ctx context.Context, key string) (runtimeinstaller.Candidate, error) {
	i.once.Do(func() { close(i.started) })
	<-ctx.Done()
	return runtimeinstaller.Candidate{Key: key}, ctx.Err()
}

func (i *blockingStatePathRuntimeInstaller) Select(context.Context, string) (runtimeinstaller.Candidate, error) {
	return runtimeinstaller.Candidate{}, nil
}

func (i *blockingStatePathRuntimeInstaller) Delete(context.Context, string) error { return nil }

type recordingOperationRunnerController struct {
	calls []string
}

func (c *recordingOperationRunnerController) Snapshot() RunnerSnapshotResponse {
	return RunnerSnapshotResponse{}
}

func (c *recordingOperationRunnerController) CreateRunner(_ context.Context, spec RunnerSpec) (RunnerSnapshot, error) {
	c.calls = append(c.calls, "create:"+spec.ID)
	return RunnerSnapshot{ID: spec.ID}, nil
}

func (c *recordingOperationRunnerController) UpdateRunner(_ context.Context, id string, _ RunnerPatch) (RunnerSnapshot, error) {
	c.calls = append(c.calls, "update:"+id)
	return RunnerSnapshot{ID: id}, nil
}

func (c *recordingOperationRunnerController) RouteRunner(_ context.Context, role string, id string) (RunnerSnapshot, error) {
	c.calls = append(c.calls, "route:"+role+":"+id)
	return RunnerSnapshot{ID: id}, nil
}

func (c *recordingOperationRunnerController) StartRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, nil
}

func (c *recordingOperationRunnerController) StopRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, nil
}

func (c *recordingOperationRunnerController) RestartRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, nil
}

func (c *recordingOperationRunnerController) CloseRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, nil
}

func equalStrings(got []string, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range got {
		if got[index] != want[index] {
			return false
		}
	}
	return true
}

func waitForOperationInactive(t *testing.T, operations Operations, taskID store.TaskID) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for operations.Active(taskID) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if operations.Active(taskID) {
		t.Fatalf("operation %q stayed active", taskID)
	}
}

func (p *blockingOperationProber) Run(ctx context.Context, _ backendprobe.Request) error {
	close(p.started)
	<-ctx.Done()
	close(p.cancelled)
	return ctx.Err()
}
