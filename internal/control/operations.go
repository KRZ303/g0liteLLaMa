package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"

	"g0litellama/internal/backendprobe"
	"g0litellama/internal/benchmark"
	"g0litellama/internal/catalog"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/store"
)

type OperationsOptions struct {
	Context          context.Context
	CommandBus       *store.CommandBus
	RunnerController RunnerController
	ModelCatalog     *catalog.Catalog
	RuntimeInstaller RuntimeInstaller
	BackendProber    BackendProber
	Maintenance      MaintenanceService
	Benchmark        *benchmark.Service
}

type operationsService struct {
	commandBus       *store.CommandBus
	runners          RunnerController
	modelCatalog     *catalog.Catalog
	runtimeInstaller RuntimeInstaller
	backendProber    BackendProber
	maintenance      MaintenanceService
	benchmark        *benchmark.Service

	ctx    context.Context
	cancel context.CancelFunc

	mu                sync.Mutex
	closed            bool
	cancels           map[store.TaskID]context.CancelFunc
	taskPaths         map[store.TaskID]store.StatePath
	activeStatePaths  map[store.StatePath]store.TaskID
	benchmarkTaskID   store.TaskID
	benchmarkRunnerID string
	wg                sync.WaitGroup
}

var _ Operations = (*operationsService)(nil)

func NewOperations(options OperationsOptions) Operations {
	parent := options.Context
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	return &operationsService{
		commandBus:       options.CommandBus,
		runners:          options.RunnerController,
		modelCatalog:     options.ModelCatalog,
		runtimeInstaller: options.RuntimeInstaller,
		backendProber:    options.BackendProber,
		maintenance:      options.Maintenance,
		benchmark:        options.Benchmark,
		ctx:              ctx,
		cancel:           cancel,
		cancels:          make(map[store.TaskID]context.CancelFunc),
		taskPaths:        make(map[store.TaskID]store.StatePath),
		activeStatePaths: make(map[store.StatePath]store.TaskID),
	}
}

func (s *operationsService) StartRunner(ctx context.Context, envelope store.ActionEnvelope) (Operation, error) {
	if s.runners == nil {
		return Operation{}, errors.New("runner controller is not configured")
	}
	if envelope.Type != store.ActionTypeRunnerStart {
		return Operation{}, fmt.Errorf("runner action must be %q", store.ActionTypeRunnerStart)
	}
	var payload store.RunnerStartPayload
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
		return Operation{}, fmt.Errorf("decode runner start payload: %w", err)
	}
	if strings.TrimSpace(payload.RunnerID) == "" {
		return Operation{}, errors.New("runnerId is required")
	}
	if envelope.ID == "" {
		return Operation{}, errors.New("runner action id is required")
	}
	if envelope.Source == "" {
		envelope.Source = store.SourceAPI
	}
	taskID := store.TaskID(envelope.ID)
	return s.start(ctx, taskID, envelope.ID, envelope, func(taskCtx context.Context) OperationResult {
		runner, err := s.runners.StartRunner(taskCtx, payload.RunnerID)
		return OperationResult{Runner: runner, Err: err}
	}, taskTerminal{
		completeSummary: "runner " + payload.RunnerID + " started",
		completeMessage: "runner started",
		failureMessage:  "runner start failed",
		cancelMessage:   "runner start cancelled",
	})
}

func (s *operationsService) RunnerAction(ctx context.Context, request OperationRequest, action string, runnerID string) (Operation, error) {
	if s.runners == nil {
		return Operation{}, errors.New("runner controller is not configured")
	}
	if strings.TrimSpace(runnerID) == "" {
		return Operation{}, errors.New("runner id is required")
	}
	action = strings.TrimSpace(action)
	if action != "start" && action != "stop" && action != "restart" && action != "close" {
		return Operation{}, fmt.Errorf("unknown runner action %q", action)
	}
	request, err := normalizeOperationRequest(request)
	if err != nil {
		return Operation{}, err
	}
	return s.runnerOperation(ctx, request, action, runnerID, func(taskCtx context.Context) OperationResult {
		if action == "stop" || action == "restart" || action == "close" {
			s.cancelBenchmarkForRunner(runnerID)
		}
		var (
			runner RunnerSnapshot
			err    error
		)
		switch action {
		case "start":
			runner, err = s.runners.StartRunner(taskCtx, runnerID)
		case "stop":
			runner, err = s.runners.StopRunner(taskCtx, runnerID)
		case "restart":
			runner, err = s.runners.RestartRunner(taskCtx, runnerID)
		case "close":
			runner, err = s.runners.CloseRunner(taskCtx, runnerID)
		}
		return OperationResult{Runner: runner, Err: err}
	})
}

func (s *operationsService) StartBenchmark(ctx context.Context, request OperationRequest, runnerID, role string, embedding benchmark.EmbeddingOptions) (Operation, error) {
	if s.runners == nil || s.benchmark == nil {
		return Operation{}, errors.New("benchmark service is not configured")
	}
	request, err := normalizeOperationRequest(request)
	if err != nil {
		return Operation{}, err
	}
	kind := RunnerInferenceRerank
	if role == "embedding" {
		kind = RunnerInferenceEmbeddings
	} else if role != "main" && role != "reranking" {
		return Operation{}, fmt.Errorf("unsupported benchmark role %q", role)
	}
	runner, err := ResolveRunnerInference(s.runners.Snapshot(), runnerID, kind)
	if err != nil {
		return Operation{}, err
	}
	if role != "reranking" && runner.Role != role {
		return Operation{}, fmt.Errorf("%w: runner %q has role %q", ErrRunnerIncompatible, runnerID, runner.Role)
	}
	if _, err := embedding.Resolve(role, runner.ModelID); err != nil {
		return Operation{}, err
	}
	taskID := store.TaskID(request.ID)
	s.mu.Lock()
	if s.benchmarkTaskID != "" {
		s.mu.Unlock()
		return Operation{}, ErrBenchmarkActive
	}
	s.benchmarkTaskID, s.benchmarkRunnerID = taskID, runnerID
	s.mu.Unlock()
	op, err := s.start(ctx, taskID, request.ID, taskCreateEnvelope(request, store.TaskKindBenchmark, "benchmarks.current", "benchmark "+runnerID, "benchmark accepted"), func(taskCtx context.Context) OperationResult {
		report, runErr := s.benchmark.Run(taskCtx, string(taskID), benchmark.Request{
			Runner:    benchmark.Runner{ID: runner.ID, Runtime: runner.Runtime, Role: runner.Role, ModelID: runner.ModelID, Upstream: runner.Upstream},
			Role:      role,
			Embedding: embedding,
		}, func(progress benchmark.Progress) {
			percent := 0.0
			if progress.Total > 0 {
				percent = float64(progress.Completed) * 100 / float64(progress.Total)
			}
			s.dispatchProgress(taskID, store.TaskProgressPayload{TaskID: taskID, Progress: store.TaskProgress{
				Percent: percent, Completed: progress.Completed, Total: progress.Total, Message: progress.Message,
			}, Message: progress.Message})
		})
		return OperationResult{Benchmark: report, Err: runErr}
	}, taskTerminal{
		progressMessage: "benchmark running",
		completeSummary: "benchmark completed for " + runnerID,
		completeMessage: "benchmark completed",
		failureMessage:  "benchmark failed",
		cancelMessage:   "benchmark cancelled",
	})
	if err != nil {
		s.clearBenchmark(taskID)
	}
	return op, err
}

func (s *operationsService) cancelBenchmarkForRunner(runnerID string) {
	s.mu.Lock()
	taskID := s.benchmarkTaskID
	match := taskID != "" && s.benchmarkRunnerID == runnerID
	s.mu.Unlock()
	if match {
		_, _ = s.Cancel(context.Background(), TaskCancellation{TaskID: taskID, Source: store.SourceTask, Message: "runner stopped during benchmark"})
	}
}

func (s *operationsService) clearBenchmark(taskID store.TaskID) {
	s.mu.Lock()
	if s.benchmarkTaskID == taskID {
		s.benchmarkTaskID, s.benchmarkRunnerID = "", ""
	}
	s.mu.Unlock()
}

func (s *operationsService) CreateRunner(ctx context.Context, request OperationRequest, spec RunnerSpec) (Operation, error) {
	if strings.TrimSpace(spec.ID) == "" {
		return Operation{}, errors.New("runner id is required")
	}
	request, err := normalizeOperationRequest(request)
	if err != nil {
		return Operation{}, err
	}
	return s.runnerOperation(ctx, request, "create", spec.ID, func(taskCtx context.Context) OperationResult {
		runner, err := s.runners.CreateRunner(taskCtx, spec)
		return OperationResult{Runner: runner, Err: err}
	})
}

func (s *operationsService) UpdateRunner(ctx context.Context, request OperationRequest, runnerID string, patch RunnerPatch) (Operation, error) {
	if strings.TrimSpace(runnerID) == "" {
		return Operation{}, errors.New("runner id is required")
	}
	request, err := normalizeOperationRequest(request)
	if err != nil {
		return Operation{}, err
	}
	return s.runnerOperation(ctx, request, "update", runnerID, func(taskCtx context.Context) OperationResult {
		runner, err := s.runners.UpdateRunner(taskCtx, runnerID, patch)
		return OperationResult{Runner: runner, Err: err}
	})
}

func (s *operationsService) RouteRunner(ctx context.Context, request OperationRequest, role string, runnerID string) (Operation, error) {
	if strings.TrimSpace(runnerID) == "" {
		return Operation{}, errors.New("runner id is required")
	}
	request, err := normalizeOperationRequest(request)
	if err != nil {
		return Operation{}, err
	}
	return s.runnerOperation(ctx, request, "route", runnerID, func(taskCtx context.Context) OperationResult {
		runner, err := s.runners.RouteRunner(taskCtx, role, runnerID)
		return OperationResult{Runner: runner, Err: err}
	})
}

func (s *operationsService) runnerOperation(ctx context.Context, request OperationRequest, action string, runnerID string, run func(context.Context) OperationResult) (Operation, error) {
	if s.runners == nil {
		return Operation{}, errors.New("runner controller is not configured")
	}
	taskID := store.TaskID(request.ID)
	return s.startWithRequestCancellation(ctx, taskID, request.ID, taskCreateEnvelope(request, store.TaskKindRunnerStart, "runners."+runnerID+".start", action+" runner "+runnerID, "runner "+action+" accepted"), run, taskTerminal{
		completeSummary: "runner " + runnerID + " " + completedRunnerAction(action),
		completeMessage: "runner " + action + " completed",
		failureMessage:  "runner " + action + " failed",
		cancelMessage:   "runner " + action + " cancelled",
	})
}

func completedRunnerAction(action string) string {
	switch action {
	case "start":
		return "started"
	case "stop":
		return "stopped"
	case "restart":
		return "restarted"
	case "close":
		return "closed"
	case "create":
		return "created"
	case "update":
		return "updated"
	case "route":
		return "routed"
	default:
		return action + " completed"
	}
}

func (s *operationsService) CreateAndStartRunner(ctx context.Context, request OperationRequest, spec RunnerSpec) (Operation, error) {
	if s.runners == nil {
		return Operation{}, errors.New("runner controller is not configured")
	}
	if strings.TrimSpace(spec.ID) == "" {
		return Operation{}, errors.New("runner id is required")
	}
	request, err := normalizeOperationRequest(request)
	if err != nil {
		return Operation{}, err
	}
	taskID := store.TaskID(request.ID)
	return s.start(ctx, taskID, request.ID, taskCreateEnvelope(request, store.TaskKindRunnerStart, "runners."+spec.ID+".start", "start runner "+spec.ID, "runner launch accepted"), func(taskCtx context.Context) OperationResult {
		runner, err := s.runners.CreateRunner(taskCtx, spec)
		if err == nil {
			runner, err = s.runners.StartRunner(taskCtx, runner.ID)
		}
		return OperationResult{Runner: runner, Err: err}
	}, taskTerminal{
		completeSummary: "runner " + spec.ID + " started",
		completeMessage: "runner started",
		failureMessage:  "runner start failed",
		cancelMessage:   "runner start cancelled",
	})
}

func (s *operationsService) DownloadModel(ctx context.Context, request OperationRequest, download catalog.DownloadRequest) (Operation, error) {
	if s.modelCatalog == nil {
		return Operation{}, errors.New("model catalog is not configured")
	}
	if strings.TrimSpace(download.ID) == "" {
		return Operation{}, errors.New("model id is required")
	}
	if err := catalog.ValidateDownloadSource(download.Source); err != nil {
		return Operation{}, err
	}
	request, err := normalizeOperationRequest(request)
	if err != nil {
		return Operation{}, err
	}
	taskID := store.TaskID(request.ID)
	return s.start(ctx, taskID, request.ID, taskCreateEnvelope(request, store.TaskKindModelDownload, "models."+download.ID+".download", "download model "+download.ID, "model download accepted"), func(taskCtx context.Context) OperationResult {
		entry, err := s.modelCatalog.Download(taskCtx, download.ID, catalog.WithDownloadSource(download.Source), catalog.WithDownloadProgress(func(completed, total int64) {
			percent := float64(0)
			if total > 0 {
				percent = float64(completed) * 100 / float64(total)
			}
			s.dispatchProgress(taskID, store.TaskProgressPayload{TaskID: taskID, Progress: store.TaskProgress{
				Percent: percent, Message: "model download running",
			}, Message: "model download running"})
		}))
		return OperationResult{Model: entry, Err: err}
	}, taskTerminal{
		progressMessage: "model download running",
		completeSummary: "downloaded model " + download.ID,
		completeMessage: "model download completed",
		failureMessage:  "model download failed",
		cancelMessage:   "model download cancelled",
	})
}

func (s *operationsService) InstallRuntime(ctx context.Context, request OperationRequest, key string) (Operation, error) {
	if s.runtimeInstaller == nil {
		return Operation{}, errors.New("runtime installer is not configured")
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return Operation{}, errors.New("runtime key is required")
	}
	request, err := normalizeOperationRequest(request)
	if err != nil {
		return Operation{}, err
	}
	taskID := store.TaskID(request.ID)
	return s.start(ctx, taskID, request.ID, taskCreateEnvelope(request, store.TaskKindRuntimeInstall, "runtimeInstalls."+key, "runtimeInstall "+key, "runtime install accepted"), func(taskCtx context.Context) OperationResult {
		if installer, ok := s.runtimeInstaller.(interface {
			InstallWithProgress(context.Context, string, func(runtimeinstaller.InstallProgress)) (runtimeinstaller.Candidate, error)
		}); ok {
			candidate, err := installer.InstallWithProgress(taskCtx, key, func(progress runtimeinstaller.InstallProgress) {
				s.dispatchProgress(taskID, store.TaskProgressPayload{TaskID: taskID, Progress: store.TaskProgress{
					Percent: progress.Percent, Indeterminate: progress.Indeterminate, Message: progress.Message,
				}})
			})
			return OperationResult{Candidate: candidate, Err: err}
		}
		candidate, err := s.runtimeInstaller.Install(taskCtx, key)
		return OperationResult{Candidate: candidate, Err: err}
	}, taskTerminal{
		completeSummary: string(store.TaskKindRuntimeInstall) + " " + key + " completed",
		completeMessage: "runtime task completed",
		failureMessage:  "runtime task failed",
		cancelMessage:   "runtime task cancelled",
	})
}

func (s *operationsService) DeleteRuntime(ctx context.Context, request OperationRequest, key string) (Operation, error) {
	if s.runtimeInstaller == nil {
		return Operation{}, errors.New("runtime installer is not configured")
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return Operation{}, errors.New("runtime key is required")
	}
	request, err := normalizeOperationRequest(request)
	if err != nil {
		return Operation{}, err
	}
	if s.maintenance != nil {
		if err := s.maintenance.EnsureNoActiveManagedRunners(); err != nil {
			return Operation{}, err
		}
	}
	taskID := store.TaskID(request.ID)
	return s.start(ctx, taskID, request.ID, taskCreateEnvelope(request, store.TaskKindRuntimeDelete, "runtimeInstalls."+key, "runtimeDelete "+key, "runtime delete accepted"), func(taskCtx context.Context) OperationResult {
		return OperationResult{Err: s.runtimeInstaller.Delete(taskCtx, key)}
	}, taskTerminal{
		completeSummary: string(store.TaskKindRuntimeDelete) + " " + key + " completed",
		completeMessage: "runtime task completed",
		failureMessage:  "runtime task failed",
		cancelMessage:   "runtime task cancelled",
	})
}

func (s *operationsService) ProbeBackends(ctx context.Context, request OperationRequest, probeRequest backendprobe.Request) (Operation, error) {
	if s.backendProber == nil {
		return Operation{}, errors.New("backend prober is not configured")
	}
	request, err := normalizeOperationRequest(request)
	if err != nil {
		return Operation{}, err
	}
	taskID := store.TaskID(request.ID)
	return s.start(ctx, taskID, request.ID, taskCreateEnvelope(request, store.TaskKindBackendProbe, "backendProbes", "backend probe", "backend probe accepted"), func(taskCtx context.Context) OperationResult {
		return OperationResult{Err: s.backendProber.Run(taskCtx, probeRequest)}
	}, taskTerminal{
		progressMessage: "backend probe running",
		completeSummary: "backend probe completed",
		completeMessage: "backend probe completed",
		failureMessage:  "backend probe failed",
		cancelMessage:   "backend probe cancelled",
	})
}

func (s *operationsService) Cancel(ctx context.Context, cancellation TaskCancellation) (TaskCancellationResult, error) {
	if s.commandBus == nil {
		return TaskCancellationResult{}, errors.New("command bus not available")
	}
	if cancellation.TaskID == "" {
		return TaskCancellationResult{}, errors.New("task id is required")
	}
	if cancellation.Source == "" {
		cancellation.Source = store.SourceAPI
	}
	state, err := s.commandBus.Dispatch(ctx, store.ActionEnvelope{
		Type:    store.ActionTypeTaskCancel,
		Source:  cancellation.Source,
		Payload: store.MustPayload(store.TaskCancelPayload{TaskID: cancellation.TaskID, Message: cancellation.Message}),
	})
	if err != nil {
		return TaskCancellationResult{}, err
	}
	s.mu.Lock()
	cancel := s.cancels[cancellation.TaskID]
	delete(s.cancels, cancellation.TaskID)
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return TaskCancellationResult{TaskID: cancellation.TaskID, Revision: state.Revision, Managed: cancel != nil}, nil
}

func (s *operationsService) Active(taskID store.TaskID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.cancels[taskID]
	return ok
}

func (s *operationsService) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	cancels := make([]context.CancelFunc, 0, len(s.cancels))
	for _, cancel := range s.cancels {
		cancels = append(cancels, cancel)
	}
	s.mu.Unlock()
	s.cancel()
	for _, cancel := range cancels {
		cancel()
	}
	s.wg.Wait()
}

type taskTerminal struct {
	progressMessage string
	completeSummary string
	completeMessage string
	failureMessage  string
	cancelMessage   string
}

func (s *operationsService) start(ctx context.Context, taskID store.TaskID, actionID store.ActionID, create store.ActionEnvelope, run func(context.Context) OperationResult, terminal taskTerminal) (Operation, error) {
	return s.startWithContext(ctx, false, taskID, actionID, create, run, terminal)
}

func (s *operationsService) startWithRequestCancellation(ctx context.Context, taskID store.TaskID, actionID store.ActionID, create store.ActionEnvelope, run func(context.Context) OperationResult, terminal taskTerminal) (Operation, error) {
	return s.startWithContext(ctx, true, taskID, actionID, create, run, terminal)
}

func (s *operationsService) startWithContext(ctx context.Context, cancelOnRequestDone bool, taskID store.TaskID, actionID store.ActionID, create store.ActionEnvelope, run func(context.Context) OperationResult, terminal taskTerminal) (Operation, error) {
	if s.commandBus == nil {
		return Operation{}, errors.New("command bus not available")
	}
	if taskID == "" || actionID == "" {
		return Operation{}, errors.New("operation id is required")
	}
	taskCtx, cancel := context.WithCancel(s.ctx)
	stopRequestCancel := func() bool { return false }
	if cancelOnRequestDone && ctx != nil {
		stopRequestCancel = context.AfterFunc(ctx, cancel)
	}
	if err := s.register(taskID, taskStatePath(create), cancel); err != nil {
		stopRequestCancel()
		return Operation{}, err
	}
	state, err := s.commandBus.Dispatch(ctx, create)
	if err != nil {
		s.unregister(taskID)
		s.wg.Done()
		stopRequestCancel()
		cancel()
		return Operation{}, err
	}
	if terminal.progressMessage != "" {
		s.dispatchProgress(taskID, store.TaskProgressPayload{
			TaskID:   taskID,
			Progress: store.TaskProgress{Message: terminal.progressMessage},
			Message:  terminal.progressMessage,
		})
	}
	done := make(chan OperationResult, 1)
	begin := make(chan struct{})
	entered := make(chan struct{})
	completed := make(chan struct{})
	var beginOnce sync.Once
	var finishOnce sync.Once
	var result OperationResult
	finish := func() {
		<-completed
		finishOnce.Do(func() { s.finish(taskID, result.Err, terminal) })
	}
	go func() {
		defer s.wg.Done()
		defer stopRequestCancel()
		select {
		case <-begin:
			close(entered)
			result = runSafely(run, taskCtx)
		case <-taskCtx.Done():
			close(entered)
			result.Err = taskCtx.Err()
		}
		close(completed)
		s.unregister(taskID)
		done <- result
		close(done)
		if errors.Is(result.Err, context.Canceled) {
			finish()
		}
	}()
	return Operation{
		ActionID: actionID,
		TaskID:   taskID,
		Revision: state.Revision,
		Done:     done,
		start: func() {
			beginOnce.Do(func() { close(begin) })
			<-entered
		},
		finish: finish,
	}, nil
}

func (s *operationsService) finish(taskID store.TaskID, err error, terminal taskTerminal) {
	defer s.clearBenchmark(taskID)
	if s.status(taskID) == store.TaskCancelled {
		return
	}
	if errors.Is(err, context.Canceled) {
		if dispatchErr := s.dispatch(store.ActionTypeTaskCancel, store.TaskCancelPayload{TaskID: taskID, Message: terminal.cancelMessage}); dispatchErr != nil {
			s.forceTaskFailed(taskID, dispatchErr)
		}
		return
	}
	if err != nil {
		if dispatchErr := s.dispatch(store.ActionTypeTaskFail, store.TaskFailPayload{TaskID: taskID, Error: err.Error(), Message: terminal.failureMessage}); dispatchErr != nil {
			log.Printf("control: task %s failure dispatch failed: %v", taskID, dispatchErr)
		}
		return
	}
	if dispatchErr := s.dispatch(store.ActionTypeTaskComplete, store.TaskCompletePayload{TaskID: taskID, Summary: terminal.completeSummary, Message: terminal.completeMessage}); dispatchErr != nil {
		s.forceTaskFailed(taskID, dispatchErr)
	}
}

// dispatchProgress reports a non-terminal progress update. A failure here does
// not strand the task, so it is logged rather than escalated.
func (s *operationsService) dispatchProgress(taskID store.TaskID, payload store.TaskProgressPayload) {
	if err := s.dispatch(store.ActionTypeTaskProgress, payload); err != nil {
		log.Printf("control: task %s progress dispatch failed: %v", taskID, err)
	}
}

// forceTaskFailed keeps a task from being stranded in `running` after its
// goroutine has exited because the terminal dispatch could not be persisted.
func (s *operationsService) forceTaskFailed(taskID store.TaskID, cause error) {
	if err := s.dispatch(store.ActionTypeTaskFail, store.TaskFailPayload{
		TaskID:  taskID,
		Error:   cause.Error(),
		Message: "task result could not be recorded",
	}); err != nil {
		log.Printf("control: task %s left unresolved, dispatch failed: %v (original: %v)", taskID, err, cause)
	}
}

func (s *operationsService) dispatch(typ store.ActionType, payload any) error {
	if s.commandBus == nil {
		return nil
	}
	_, err := s.commandBus.Dispatch(context.Background(), store.ActionEnvelope{
		Type:    typ,
		Source:  store.SourceTask,
		Payload: store.MustPayload(payload),
	})
	if err != nil {
		return fmt.Errorf("dispatch %s: %w", typ, err)
	}
	return nil
}

func (s *operationsService) status(taskID store.TaskID) store.TaskStatus {
	if s.commandBus == nil {
		return ""
	}
	return s.commandBus.State().Tasks.Items[string(taskID)].Status
}

func (s *operationsService) register(taskID store.TaskID, statePath store.StatePath, cancel context.CancelFunc) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		cancel()
		return errors.New("operations are shutting down")
	}
	if activeTaskID, ok := s.activeStatePaths[statePath]; statePath != "" && ok {
		cancel()
		return &OperationActiveError{StatePath: statePath, TaskID: activeTaskID}
	}
	if _, ok := s.cancels[taskID]; ok {
		cancel()
		return &OperationActiveError{StatePath: s.taskPaths[taskID], TaskID: taskID}
	}
	s.cancels[taskID] = cancel
	s.taskPaths[taskID] = statePath
	if statePath != "" {
		s.activeStatePaths[statePath] = taskID
	}
	s.wg.Add(1)
	return nil
}

func (s *operationsService) unregister(taskID store.TaskID) {
	s.mu.Lock()
	statePath := s.taskPaths[taskID]
	delete(s.cancels, taskID)
	delete(s.taskPaths, taskID)
	if s.activeStatePaths[statePath] == taskID {
		delete(s.activeStatePaths, statePath)
	}
	s.mu.Unlock()
}

func taskStatePath(create store.ActionEnvelope) store.StatePath {
	if create.Type != store.ActionTypeTaskCreate {
		return ""
	}
	var payload store.TaskCreatePayload
	if json.Unmarshal(create.Payload, &payload) != nil {
		return ""
	}
	return payload.StatePath
}

func runSafely(run func(context.Context) OperationResult, ctx context.Context) (result OperationResult) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result.Err = &OperationPanicError{Value: recovered}
		}
	}()
	return run(ctx)
}

func normalizeOperationRequest(request OperationRequest) (OperationRequest, error) {
	if request.ID == "" {
		return OperationRequest{}, errors.New("operation id is required")
	}
	if request.Source == "" {
		request.Source = store.SourceTUI
	}
	return request, nil
}

func taskCreateEnvelope(request OperationRequest, kind store.TaskKind, statePath, summary, message string) store.ActionEnvelope {
	return store.ActionEnvelope{
		ID:     request.ID,
		Type:   store.ActionTypeTaskCreate,
		Source: request.Source,
		Payload: store.MustPayload(store.TaskCreatePayload{
			TaskID:    store.TaskID(request.ID),
			Kind:      kind,
			Status:    store.TaskRunning,
			StatePath: store.StatePath(statePath),
			Summary:   summary,
			Message:   message,
		}),
	}
}
