package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"g0litellama/internal/store"
)

func TestRunnerStartActionReturnsTaskIDAndStoresTask(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	controller := &taskActionRunnerController{
		start: RunnerSnapshot{ID: "LM-M-1", State: "running"},
	}
	handler := New(Options{
		CommandBus:       bus,
		RunnerController: controller,
	}).Handler()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(actionBody(t, store.ActionEnvelope{
		Type: store.ActionTypeRunnerStart,
		Payload: store.MustPayload(store.RunnerStartPayload{
			RunnerID: "LM-M-1",
		}),
	})))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var resp struct {
		ActionID string `json:"actionId"`
		TaskID   string `json:"taskId"`
		Revision uint64 `json:"revision"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.ActionID == "" || resp.TaskID == "" {
		t.Fatalf("missing ids in response: %#v", resp)
	}
	waitForTaskStatus(t, bus, resp.TaskID, store.TaskCompleted)
	if controller.started != "LM-M-1" {
		t.Fatalf("started runner = %q, want LM-M-1", controller.started)
	}
	task := bus.State().Tasks.Items[resp.TaskID]
	if task.Kind != store.TaskKindRunnerStart || task.Status != store.TaskCompleted {
		t.Fatalf("task = %#v", task)
	}
}

func TestRunnerStartActionSchedulesAsyncCancellableTask(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	controller := newBlockingRunnerController()
	handler := New(Options{
		CommandBus:       bus,
		RunnerController: controller,
	}).Handler()

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(actionBody(t, store.ActionEnvelope{
			Type: store.ActionTypeRunnerStart,
			Payload: store.MustPayload(store.RunnerStartPayload{
				RunnerID: "LM-M-1",
			}),
		})))
		req.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(rec, req)
		done <- rec
	}()

	var rec *httptest.ResponseRecorder
	select {
	case rec = <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("runner:start action did not return before runner start completed")
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var resp struct {
		TaskID string `json:"taskId"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.TaskID == "" {
		t.Fatal("taskId is empty")
	}
	waitForTaskStatus(t, bus, resp.TaskID, store.TaskRunning)

	cancelRec := httptest.NewRecorder()
	cancelReq := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(actionBody(t, store.ActionEnvelope{
		Type: store.ActionTypeTaskCancel,
		Payload: store.MustPayload(store.TaskCancelPayload{
			TaskID:  store.TaskID(resp.TaskID),
			Message: "cancel",
		}),
	})))
	cancelReq.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(cancelRec, cancelReq)
	if cancelRec.Code != http.StatusOK {
		t.Fatalf("cancel status = %d, want %d: %s", cancelRec.Code, http.StatusOK, cancelRec.Body.String())
	}
	waitForTaskStatus(t, bus, resp.TaskID, store.TaskCancelled)
	controller.waitCancelled(t)
}

func TestRunnerStartActionUsesServerLifecycleContext(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	controller := newBlockingRunnerController()
	srv := New(Options{
		CommandBus:       bus,
		RunnerController: controller,
	})
	handler := srv.Handler()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(actionBody(t, store.ActionEnvelope{
		Type: store.ActionTypeRunnerStart,
		Payload: store.MustPayload(store.RunnerStartPayload{
			RunnerID: "LM-M-1",
		}),
	})))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var resp struct {
		TaskID string `json:"taskId"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	waitForTaskStatus(t, bus, resp.TaskID, store.TaskRunning)
	select {
	case <-controller.startedCh:
	case <-time.After(time.Second):
		t.Fatal("runner start did not begin")
	}

	srv.Close()
	controller.waitCancelled(t)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if !srv.operations.Active(store.TaskID(resp.TaskID)) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("task cancel for %s remained registered after server close", resp.TaskID)
}

func TestServerCloseWaitsForRunnerStartTaskToExit(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	controller := newCloseBlockingRunnerController()
	srv := New(Options{
		CommandBus:       bus,
		RunnerController: controller,
	})
	handler := srv.Handler()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(actionBody(t, store.ActionEnvelope{
		Type: store.ActionTypeRunnerStart,
		Payload: store.MustPayload(store.RunnerStartPayload{
			RunnerID: "LM-M-1",
		}),
	})))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	select {
	case <-controller.startedCh:
	case <-time.After(time.Second):
		t.Fatal("runner start did not begin")
	}

	closeDone := make(chan struct{})
	go func() {
		srv.Close()
		close(closeDone)
	}()
	controller.waitCancelled(t)
	select {
	case <-closeDone:
		t.Fatal("Server.Close returned before the runner start task exited")
	default:
	}

	close(controller.releaseCh)
	select {
	case <-closeDone:
	case <-time.After(time.Second):
		t.Fatal("Server.Close did not return after the runner start task exited")
	}
}

func TestServerDoesNotStartTaskAfterClose(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	controller := newBlockingRunnerController()
	srv := New(Options{
		CommandBus:       bus,
		RunnerController: controller,
	})
	srv.Close()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(actionBody(t, store.ActionEnvelope{
		Type: store.ActionTypeRunnerStart,
		Payload: store.MustPayload(store.RunnerStartPayload{
			RunnerID: "LM-M-1",
		}),
	})))
	req.Header.Set("Content-Type", "application/json")
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusServiceUnavailable, rec.Body.String())
	}
	if got := bus.State().Revision; got != 0 {
		t.Fatalf("revision = %d, want 0 after rejected task", got)
	}

	select {
	case <-controller.startedCh:
		t.Fatal("runner start task began after Server.Close")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestRunnerStartTaskRecoversPanicAndFailsTask(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	srv := New(Options{
		CommandBus:       bus,
		RunnerController: panicStartRunnerController{},
	})
	handler := srv.Handler()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(actionBody(t, store.ActionEnvelope{
		Type: store.ActionTypeRunnerStart,
		Payload: store.MustPayload(store.RunnerStartPayload{
			RunnerID: "LM-M-1",
		}),
	})))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var resp struct {
		TaskID string `json:"taskId"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	waitForTaskStatus(t, bus, resp.TaskID, store.TaskFailed)
	task := bus.State().Tasks.Items[resp.TaskID]
	if !strings.Contains(task.Error, "runner start panic") {
		t.Fatalf("task error = %q, want panic text", task.Error)
	}
	if srv.operations.Active(store.TaskID(resp.TaskID)) {
		t.Fatalf("task cancel for %s remained registered after panic", resp.TaskID)
	}
}

func TestTaskCancelActionReturnsTaskIDAndCancelsTask(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{
		Tasks: store.TaskState{
			Items: map[string]store.Task{
				"task-1": {
					ID:     "task-1",
					Kind:   store.TaskKindRunnerStart,
					Status: store.TaskRunning,
				},
			},
		},
	})
	handler := New(Options{CommandBus: bus}).Handler()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(actionBody(t, store.ActionEnvelope{
		Type: store.ActionTypeTaskCancel,
		Payload: store.MustPayload(store.TaskCancelPayload{
			TaskID:  "task-1",
			Message: "stop",
		}),
	})))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var resp struct {
		TaskID string `json:"taskId"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.TaskID != "task-1" {
		t.Fatalf("taskId = %q, want task-1", resp.TaskID)
	}
	if got := bus.State().Tasks.Items["task-1"].Status; got != store.TaskCancelled {
		t.Fatalf("task status = %q, want cancelled", got)
	}
}

func TestGetTaskUsesLowerCamelJSON(t *testing.T) {
	handler := newActionTestServerWithState(t, store.AppState{
		Tasks: store.TaskState{
			Items: map[string]store.Task{
				"task-1": {
					ID:        "task-1",
					Kind:      store.TaskKindRunnerStart,
					Status:    store.TaskRunning,
					StatePath: "runners.LM-M-1.start",
					Progress:  store.TaskProgress{Percent: 10},
				},
			},
		},
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/tasks/task-1", nil)
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var body map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode task: %v", err)
	}
	if _, ok := body["statePath"]; !ok {
		t.Fatalf("statePath missing from response: %#v", body)
	}
	if _, ok := body["StatePath"]; ok {
		t.Fatalf("unexpected StatePath response key: %#v", body)
	}
}

func actionBody(t *testing.T, env store.ActionEnvelope) []byte {
	t.Helper()
	body, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal action: %v", err)
	}
	return body
}

type taskActionRunnerController struct {
	started string
	start   RunnerSnapshot
}

func (c *taskActionRunnerController) Snapshot() RunnerSnapshotResponse {
	return RunnerSnapshotResponse{}
}

func (c *taskActionRunnerController) CreateRunner(context.Context, RunnerSpec) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (c *taskActionRunnerController) UpdateRunner(context.Context, string, RunnerPatch) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (c *taskActionRunnerController) RouteRunner(context.Context, string, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (c *taskActionRunnerController) StartRunner(_ context.Context, id string) (RunnerSnapshot, error) {
	c.started = id
	return c.start, nil
}

func (c *taskActionRunnerController) StopRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (c *taskActionRunnerController) RestartRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (c *taskActionRunnerController) CloseRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

type blockingRunnerController struct {
	startedCh chan struct{}
	cancelCh  chan struct{}
	releaseCh chan struct{}
	once      sync.Once
}

func newBlockingRunnerController() *blockingRunnerController {
	return &blockingRunnerController{
		startedCh: make(chan struct{}),
		cancelCh:  make(chan struct{}),
	}
}

func newCloseBlockingRunnerController() *blockingRunnerController {
	controller := newBlockingRunnerController()
	controller.releaseCh = make(chan struct{})
	return controller
}

func (c *blockingRunnerController) cancelled() bool {
	select {
	case <-c.cancelCh:
		return true
	default:
		return false
	}
}

func (c *blockingRunnerController) waitCancelled(t *testing.T) {
	t.Helper()
	select {
	case <-c.cancelCh:
	case <-time.After(time.Second):
		t.Fatal("runner start context was not cancelled")
	}
}

func (c *blockingRunnerController) Snapshot() RunnerSnapshotResponse { return RunnerSnapshotResponse{} }

func (c *blockingRunnerController) CreateRunner(context.Context, RunnerSpec) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (c *blockingRunnerController) UpdateRunner(context.Context, string, RunnerPatch) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (c *blockingRunnerController) RouteRunner(context.Context, string, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (c *blockingRunnerController) StartRunner(ctx context.Context, id string) (RunnerSnapshot, error) {
	return c.block(ctx)
}

func (c *blockingRunnerController) block(ctx context.Context) (RunnerSnapshot, error) {
	c.once.Do(func() { close(c.startedCh) })
	<-ctx.Done()
	close(c.cancelCh)
	if c.releaseCh != nil {
		<-c.releaseCh
	}
	return RunnerSnapshot{}, ctx.Err()
}

func (c *blockingRunnerController) StopRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (c *blockingRunnerController) RestartRunner(ctx context.Context, id string) (RunnerSnapshot, error) {
	return c.block(ctx)
}

func (c *blockingRunnerController) CloseRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

type panicStartRunnerController struct{}

func (panicStartRunnerController) Snapshot() RunnerSnapshotResponse { return RunnerSnapshotResponse{} }

func (panicStartRunnerController) CreateRunner(context.Context, RunnerSpec) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (panicStartRunnerController) UpdateRunner(context.Context, string, RunnerPatch) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (panicStartRunnerController) RouteRunner(context.Context, string, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (panicStartRunnerController) StartRunner(context.Context, string) (RunnerSnapshot, error) {
	panic("runner start panic")
}

func (panicStartRunnerController) StopRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (panicStartRunnerController) RestartRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (panicStartRunnerController) CloseRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func waitForTaskStatus(t *testing.T, bus *store.CommandBus, taskID string, want store.TaskStatus) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if got := bus.State().Tasks.Items[taskID].Status; got == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("task %s status = %q, want %q", taskID, bus.State().Tasks.Items[taskID].Status, want)
}
