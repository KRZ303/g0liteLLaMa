package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"g0litellama/internal/catalog"
	"g0litellama/internal/proxy"
	"g0litellama/internal/store"
)

func TestRESTSettingsPatchDispatchesNativeAction(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{})
	handler := New(Options{CommandBus: bus}).Handler()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPatch, "/g0litellama/v1/settings", bytes.NewReader([]byte(`{"ui":{"activeTab":"models"}}`)))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	resp := decodeRESTMutation(t, rec)
	if resp.ActionID == "" || resp.Revision == 0 {
		t.Fatalf("missing mutation metadata: %#v", resp)
	}
	if got := bus.Log()[0].Action.Type; got != store.ActionTypeSettingsUpdate {
		t.Fatalf("action type = %q, want %q", got, store.ActionTypeSettingsUpdate)
	}
	if got := bus.State().Settings.UI.ActiveTab; got != "models" {
		t.Fatalf("active tab = %q, want models", got)
	}
	native := store.NewCommandBus(store.AppState{})
	if _, err := native.Dispatch(context.Background(), store.ActionEnvelope{
		Type:    store.ActionTypeSettingsUpdate,
		Payload: store.MustPayload(store.SettingsUpdatePayload{UI: &store.UISettingsPatch{ActiveTab: "models"}}),
	}); err != nil {
		t.Fatalf("dispatch native settings action: %v", err)
	}
	if !reflect.DeepEqual(bus.State().Settings, native.State().Settings) {
		t.Fatalf("REST settings state = %#v, native action state = %#v", bus.State().Settings, native.State().Settings)
	}
}

func TestRESTMutationReturnsInternalErrorWhenActionIDGenerationFails(t *testing.T) {
	old := actionIDReader
	actionIDReader = func([]byte) (int, error) { return 0, errors.New("random unavailable") }
	t.Cleanup(func() { actionIDReader = old })

	bus := store.NewCommandBus(store.AppState{})
	handler := New(Options{CommandBus: bus}).Handler()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPatch, "/g0litellama/v1/settings", bytes.NewReader([]byte(`{"ui":{"activeTab":"models"}}`)))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusInternalServerError, rec.Body.String())
	}
	if len(bus.Log()) != 0 {
		t.Fatalf("dispatched %d actions, want 0", len(bus.Log()))
	}
	var errResp ActionAPIError
	if err := json.NewDecoder(rec.Body).Decode(&errResp); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if errResp.Code != ErrCodeInternal {
		t.Fatalf("code = %q, want %q", errResp.Code, ErrCodeInternal)
	}
}

func TestRESTChatSessionRoutesDispatchNativeActions(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{})
	handler := New(Options{CommandBus: bus}).Handler()

	create := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/chat/sessions", bytes.NewReader([]byte(`{"label":"One"}`)))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(create, req)
	if create.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want %d: %s", create.Code, http.StatusCreated, create.Body.String())
	}
	created := decodeRESTMutation(t, create)
	sessionID := created.ActionID

	rename := httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPatch, "/g0litellama/v1/chat/sessions/"+sessionID, bytes.NewReader([]byte(`{"expectedRevision":1,"label":"Two"}`)))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rename, req)
	if rename.Code != http.StatusOK {
		t.Fatalf("rename status = %d, want %d: %s", rename.Code, http.StatusOK, rename.Body.String())
	}

	remove := httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/g0litellama/v1/chat/sessions/"+sessionID, bytes.NewReader([]byte(`{"expectedRevision":2}`)))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(remove, req)
	if remove.Code != http.StatusOK {
		t.Fatalf("delete status = %d, want %d: %s", remove.Code, http.StatusOK, remove.Body.String())
	}

	log := bus.Log()
	want := []store.ActionType{
		store.ActionTypeNewChatSession,
		store.ActionTypeUpdateChatSession,
		store.ActionTypeCloseChatSession,
	}
	if len(log) != len(want) {
		t.Fatalf("actions = %d, want %d", len(log), len(want))
	}
	for i, typ := range want {
		if log[i].Action.Type != typ {
			t.Fatalf("action[%d] = %q, want %q", i, log[i].Action.Type, typ)
		}
	}
	if _, ok := bus.State().Chat.Sessions[sessionID]; ok {
		t.Fatalf("session %q still exists after delete", sessionID)
	}
}

func TestRESTChatPatchAndTUIRevisionConflictPreserveCanonicalSession(t *testing.T) {
	t.Parallel()
	temperature := 0.5
	topP := 0.9
	topK, seed := 32, 5
	maxTokens := 128
	bus := store.NewCommandBus(store.AppState{Chat: store.ChatState{Version: store.ChatStateVersion, ActiveSessionID: "s", Sessions: map[string]store.ChatSession{
		"s": {ID: "s", Revision: 1, Label: "chat", RunnerID: "runner", TargetRole: "main", Stream: true, Thinking: true, ReasoningEffort: "medium", ShowThinking: true, Temperature: &temperature, TopP: &topP, TopK: &topK, Seed: &seed, MaxTokens: &maxTokens, SystemPrompt: "keep", Draft: "keep", Messages: []store.ChatMessage{{Role: "user", Content: "hello", Status: store.ChatMessageStatusFinal}}, AssistantIndex: -1},
	}}})
	handler := New(Options{CommandBus: bus}).Handler()

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPatch, "/g0litellama/v1/chat/sessions/s", strings.NewReader(`{"expectedRevision":1,"draft":"browser"}`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("patch status = %d: %s", recorder.Code, recorder.Body.String())
	}
	patched := decodeRESTMutation(t, recorder).Session
	if patched.Revision != 2 || patched.Draft != "browser" || patched.SystemPrompt != "keep" || patched.ReasoningEffort != "medium" || len(patched.Messages) != 1 {
		t.Fatalf("narrow patch erased canonical fields: %#v", patched)
	}

	stale := uint64(1)
	_, err := bus.Dispatch(context.Background(), store.ActionEnvelope{Type: store.ActionTypeUpdateChatSession, Source: store.SourceTUI, Payload: store.MustPayload(store.UpdateChatSessionPayload{ID: "s", ExpectedRevision: &stale, Messages: nil})})
	if !errors.Is(err, store.ErrChatRevisionConflict) {
		t.Fatalf("stale action error = %v", err)
	}
	if got := bus.State().Chat.Sessions["s"]; len(got.Messages) != 1 || got.Draft != "browser" {
		t.Fatalf("stale action changed state: %#v", got)
	}

	recorder = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPatch, "/g0litellama/v1/chat/sessions/s", strings.NewReader(`{"expectedRevision":1,"label":"stale"}`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("stale patch status = %d: %s", recorder.Code, recorder.Body.String())
	}
	var apiError ActionAPIError
	if err := json.Unmarshal(recorder.Body.Bytes(), &apiError); err != nil || apiError.Code != "revision_conflict" {
		t.Fatalf("stale error = %#v, decode=%v", apiError, err)
	}

	recorder = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPatch, "/g0litellama/v1/chat/sessions/s", strings.NewReader(`{"expectedRevision":2,"draft":"","systemPrompt":"","runnerId":"","messages":[],"stream":false,"thinking":false,"reasoningEffort":"none","showThinking":false,"scrollOffset":0,"assistantIndex":-1,"temperature":null,"topP":null,"topK":null,"seed":null,"maxTokens":null}`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("clear patch status = %d: %s", recorder.Code, recorder.Body.String())
	}
	cleared := decodeRESTMutation(t, recorder).Session
	if cleared.Draft != "" || cleared.SystemPrompt != "" || cleared.RunnerID != "" || len(cleared.Messages) != 0 || cleared.Stream || cleared.Thinking || cleared.ReasoningEffort != "none" || cleared.ShowThinking || cleared.Temperature != nil || cleared.TopP != nil || cleared.TopK != nil || cleared.Seed != nil || cleared.MaxTokens != nil || cleared.AssistantIndex != -1 {
		t.Fatalf("explicit clear was not preserved: %#v", cleared)
	}
}

func TestRESTChatReasoningEffortNoneDisablesThinking(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{Chat: store.ChatState{Version: store.ChatStateVersion, ActiveSessionID: "s", Sessions: map[string]store.ChatSession{
		"s": {ID: "s", Revision: 1, TargetRole: "main", Thinking: true, ReasoningEffort: "high", AssistantIndex: -1},
	}}})
	handler := New(Options{CommandBus: bus}).Handler()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPatch, "/g0litellama/v1/chat/sessions/s", strings.NewReader(`{"expectedRevision":1,"reasoningEffort":"none"}`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	session := decodeRESTMutation(t, recorder).Session
	if session.ReasoningEffort != "none" || session.Thinking {
		t.Fatalf("session = %#v", session)
	}
}

func TestRESTChatReturnsCanonicalReasoningState(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{Chat: store.ChatState{Version: store.ChatStateVersion, ActiveSessionID: "s", Sessions: map[string]store.ChatSession{
		"s": {ID: "s", Revision: 1, TargetRole: "main", AssistantIndex: -1},
	}}})
	handler := New(Options{CommandBus: bus}).Handler()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPatch, "/g0litellama/v1/chat/sessions/s", strings.NewReader(`{"expectedRevision":1,"thinking":false,"reasoningEffort":"high"}`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)

	session := decodeRESTMutation(t, recorder).Session
	if recorder.Code != http.StatusOK || session.ReasoningEffort != "high" || !session.Thinking {
		t.Fatalf("response = %d, session = %#v", recorder.Code, session)
	}
}

func TestRESTChatRuntimeSwitchPreservesExplicitThinking(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{Chat: store.ChatState{Version: store.ChatStateVersion, ActiveSessionID: "s", Sessions: map[string]store.ChatSession{
		"s": {ID: "s", Revision: 1, RunnerID: "litert-main", TargetRole: "main", Thinking: true, ReasoningEffort: "high", AssistantIndex: -1},
	}}})
	handler := New(Options{CommandBus: bus}).Handler()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPatch, "/g0litellama/v1/chat/sessions/s", strings.NewReader(`{"expectedRevision":1,"runnerId":"llamacpp-main","thinking":false,"reasoningEffort":""}`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	session := decodeRESTMutation(t, recorder).Session
	if session.RunnerID != "llamacpp-main" || session.Thinking || session.ReasoningEffort != "" {
		t.Fatalf("session = %#v", session)
	}
}

func TestRESTTaskCancelDispatchesNativeAction(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{
		Tasks: store.TaskState{Items: map[string]store.Task{
			"task-1": {ID: "task-1", Kind: store.TaskKindRunnerStart, Status: store.TaskRunning},
		}},
	})
	handler := New(Options{CommandBus: bus}).Handler()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/tasks/task-1/cancel", bytes.NewReader([]byte(`{"message":"stop"}`)))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	resp := decodeRESTMutation(t, rec)
	if resp.TaskID != "task-1" || resp.Revision == 0 {
		t.Fatalf("task mutation metadata = %#v", resp)
	}
	if got := bus.Log()[0].Action.Type; got != store.ActionTypeTaskCancel {
		t.Fatalf("action type = %q, want %q", got, store.ActionTypeTaskCancel)
	}
	if got := bus.State().Tasks.Items["task-1"].Status; got != store.TaskCancelled {
		t.Fatalf("task status = %q, want %q", got, store.TaskCancelled)
	}
	native := store.NewCommandBus(store.AppState{
		Tasks: store.TaskState{Items: map[string]store.Task{
			"task-1": {ID: "task-1", Kind: store.TaskKindRunnerStart, Status: store.TaskRunning},
		}},
	})
	if _, err := native.Dispatch(context.Background(), store.ActionEnvelope{
		Type:    store.ActionTypeTaskCancel,
		Payload: store.MustPayload(store.TaskCancelPayload{TaskID: "task-1", Message: "stop"}),
	}); err != nil {
		t.Fatalf("dispatch native task action: %v", err)
	}
	restTasks := bus.State().Tasks
	nativeTasks := native.State().Tasks
	restTask := restTasks.Items["task-1"]
	nativeTask := nativeTasks.Items["task-1"]
	restTask.UpdatedAt = nativeTask.UpdatedAt
	for i := range restTask.Events {
		if i < len(nativeTask.Events) {
			restTask.Events[i].At = nativeTask.Events[i].At
		}
	}
	restTasks.Items["task-1"] = restTask
	if !reflect.DeepEqual(restTasks, nativeTasks) {
		t.Fatalf("REST task state = %#v, native action state = %#v", bus.State().Tasks, native.State().Tasks)
	}
}

func TestRESTRunnerStartDispatchesNativeAction(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	controller := &taskActionRunnerController{start: RunnerSnapshot{ID: "LM-M-1", State: "running"}}
	handler := New(Options{CommandBus: bus, RunnerController: controller}).Handler()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/runners/LM-M-1/start", nil)
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	resp := decodeRESTMutation(t, rec)
	if resp.ActionID == "" || resp.TaskID == "" || resp.Revision == 0 {
		t.Fatalf("missing runner start metadata: %#v", resp)
	}
	waitForTaskStatus(t, bus, resp.TaskID, store.TaskCompleted)
	if got := bus.Log()[0].Action.Type; got != store.ActionTypeRunnerStart {
		t.Fatalf("action type = %q, want %q", got, store.ActionTypeRunnerStart)
	}
	if controller.started != "LM-M-1" {
		t.Fatalf("started runner = %q, want LM-M-1", controller.started)
	}
}

func TestRESTReadsUseStateProjections(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{})
	handler := New(Options{
		CommandBus: bus,
		RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{
			Runners: []RunnerSnapshot{{ID: "main-llama", Runtime: "llamacpp", Role: "main", Backend: "cpu", State: "running"}},
			Routes:  map[string]string{"main": "main-llama"},
		}},
		ModelCatalog: catalog.NewDefault(t.TempDir()),
	}).Handler()

	assertSameJSON(t, handler, "/g0litellama/v1/runners", "/g0litellama/v1/state/runners")
	var restModels, projectedModels store.ModelsState
	if err := json.Unmarshal(getJSONBody(t, handler, "/g0litellama/v1/models"), &restModels); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(getJSONBody(t, handler, "/g0litellama/v1/state/models"), &projectedModels); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(restModels, projectedModels) {
		t.Fatal("the model route and the state projection returned different entries")
	}
}

func TestRESTShimDoesNotChangeOpenAIV1Proxy(t *testing.T) {
	t.Parallel()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("upstream path = %q, want /v1/chat/completions", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(upstream.Close)
	upstreamProxy, err := proxy.New(upstream.URL)
	if err != nil {
		t.Fatalf("new proxy: %v", err)
	}
	handler := New(Options{CommandBus: store.NewCommandBus(store.AppState{}), Proxy: upstreamProxy}).Handler()

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader([]byte(`{"model":"m"}`))))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusAccepted, rec.Body.String())
	}
	if rec.Body.String() != `{"ok":true}` {
		t.Fatalf("body = %q, want upstream body", rec.Body.String())
	}
}

type restMutationResponse struct {
	ActionID string            `json:"actionId"`
	TaskID   string            `json:"taskId"`
	Revision uint64            `json:"revision"`
	Session  store.ChatSession `json:"session"`
}

func decodeRESTMutation(t *testing.T, rec *httptest.ResponseRecorder) restMutationResponse {
	t.Helper()
	var resp restMutationResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode mutation response: %v; body=%s", err, rec.Body.String())
	}
	return resp
}

func assertSameJSON(t *testing.T, handler http.Handler, a, b string) {
	t.Helper()
	bodyA := getJSONBody(t, handler, a)
	bodyB := getJSONBody(t, handler, b)
	if !bytes.Equal(bodyA, bodyB) {
		t.Fatalf("%s = %s, want same JSON as %s = %s", a, bodyA, b, bodyB)
	}
}

func getJSONBody(t *testing.T, handler http.Handler, path string) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%s status = %d, want %d: %s", path, rec.Code, http.StatusOK, rec.Body.String())
	}
	return rec.Body.Bytes()
}
