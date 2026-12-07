package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/store"
	storesqlite "g0litellama/internal/store/sqlite"
	"g0litellama/internal/supervisor"
)

func newActionTestServer(t *testing.T) http.Handler {
	t.Helper()

	bus := store.NewCommandBus(store.AppState{})
	s := New(Options{CommandBus: bus})
	return s.Handler()
}

func newActionTestServerWithState(t *testing.T, state store.AppState) http.Handler {
	t.Helper()

	bus := store.NewCommandBus(state)
	s := New(Options{CommandBus: bus})
	return s.Handler()
}

func newActionTestServerWithBus(t *testing.T, bus *store.CommandBus) http.Handler {
	t.Helper()

	return New(Options{CommandBus: bus}).Handler()
}

func TestActionDispatchValid(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	payload := store.MustPayload(store.SelectTabPayload{TabID: "dashboard"})
	env := store.ActionEnvelope{
		Type:    store.ActionTypeSelectTab,
		Source:  store.SourceAPI,
		Payload: payload,
	}
	body, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var resp struct {
		ActionID string `json:"actionId"`
		Revision uint64 `json:"revision"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.ActionID == "" {
		t.Fatal("actionId is empty")
	}
	if len(resp.ActionID) != 32 {
		t.Fatalf("actionId length = %d, want 32", len(resp.ActionID))
	}
	if _, err := hex.DecodeString(resp.ActionID); err != nil {
		t.Fatalf("actionId is not hex: %v", err)
	}
	if resp.Revision == 0 {
		t.Fatal("revision is 0")
	}
}

func TestActionDispatchRejectsOversizedJSON(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	body := `{"type":"ui:select-tab","payload":{"tab_id":"` + strings.Repeat("x", 1<<20) + `"}}`
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusRequestEntityTooLarge, rec.Body.String())
	}
	var errResp ActionAPIError
	if err := json.NewDecoder(rec.Body).Decode(&errResp); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if errResp.Code != ErrCodeBadRequest {
		t.Fatalf("code = %q, want %q", errResp.Code, ErrCodeBadRequest)
	}
}

func TestDecodeNativeRequestJSONRejectsOversizedBody(t *testing.T) {
	t.Parallel()

	body := `{"value":"` + strings.Repeat("x", maxNativeRequestBytes) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/test", strings.NewReader(body))
	rec := httptest.NewRecorder()

	var out struct {
		Value string `json:"value"`
	}
	err := decodeNativeRequestJSON(rec, req, &out)
	if !errors.Is(err, errNativeRequestTooLarge) {
		t.Fatalf("err = %v, want %v", err, errNativeRequestTooLarge)
	}
}

func TestActionDispatchRejectsProjectionRefresh(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	env := store.ActionEnvelope{
		Type: store.ActionTypeProjectionRefresh,
		Payload: store.MustPayload(store.ProjectionRefreshPayload{
			Runtime: &store.RuntimeState{State: "fake"},
		}),
	}
	body, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	var errResp ActionAPIError
	if err := json.NewDecoder(rec.Body).Decode(&errResp); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if errResp.Code != ErrCodeUnsupported {
		t.Fatalf("code = %q, want %q", errResp.Code, ErrCodeUnsupported)
	}
}

func TestActionDispatchRejectsInvalidPublicActionsBeforeMutation(t *testing.T) {
	events := &actionTestEventLog{}
	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(events))
	handler := newActionTestServerWithBus(t, bus)

	for _, tc := range []struct {
		name string
		body string
		code string
	}{
		{name: "empty", body: `{}`, code: ErrCodeBadRequest},
		{name: "unknown type", body: `{"type":"future:action","payload":{}}`, code: ErrCodeBadRequest},
		{name: "internal projection", body: `{"type":"projection:refresh","payload":{}}`, code: ErrCodeUnsupported},
		{name: "invalid source", body: `{"type":"ui:select-tab","source":"other","payload":{"tab_id":"chat"}}`, code: ErrCodeBadRequest},
		{name: "non object payload", body: `{"type":"ui:select-tab","payload":[]}`, code: ErrCodeBadRequest},
		{name: "unknown payload field", body: `{"type":"ui:select-tab","payload":{"tab_id":"chat","extra":true}}`, code: ErrCodeBadRequest},
		{name: "unsupported tab", body: `{"type":"ui:select-tab","payload":{"tab_id":"other"}}`, code: ErrCodeBadRequest},
		{name: "missing chat id", body: `{"type":"chat:select-session","payload":{}}`, code: ErrCodeBadRequest},
		{name: "invalid wizard enum", body: `{"type":"wizard:state","payload":{"runtime":"other"}}`, code: ErrCodeBadRequest},
		{name: "invalid wizard profile enum", body: `{"type":"wizard:state","payload":{"profile":{"runtime":"other"}}}`, code: ErrCodeBadRequest},
		{name: "invalid proxy bound", body: `{"type":"proxy:response-end","payload":{"correlationId":"c","statusCode":99}}`, code: ErrCodeBadRequest},
		{name: "missing runner id", body: `{"type":"runner:start","payload":{}}`, code: ErrCodeBadRequest},
		{name: "missing task id", body: `{"type":"task:cancel","payload":{}}`, code: ErrCodeBadRequest},
		{name: "task progress bound", body: `{"type":"task:progress","payload":{"taskId":"task-1","progress":{"percent":101}}}`, code: ErrCodeBadRequest},
		{name: "task progress completed bound", body: `{"type":"task:progress","payload":{"taskId":"task-1","progress":{"percent":50,"completed":7,"total":6}}}`, code: ErrCodeBadRequest},
		{name: "chat update index", body: `{"type":"chat:update-session","payload":{"id":"session-1","expectedRevision":1,"messages":[],"assistantIndex":0}}`, code: ErrCodeBadRequest},
		{name: "chat top k bound", body: `{"type":"chat:update-session","payload":{"id":"session-1","expectedRevision":1,"topK":0}}`, code: ErrCodeBadRequest},
		{name: "chat seed bound", body: `{"type":"chat:update-session","payload":{"id":"session-1","expectedRevision":1,"seed":-1}}`, code: ErrCodeBadRequest},
		{name: "chat reasoning effort enum", body: `{"type":"chat:update-session","payload":{"id":"session-1","expectedRevision":1,"reasoningEffort":"extreme"}}`, code: ErrCodeBadRequest},
		{name: "invalid registry restart policy", body: `{"type":"runners:registry-set","payload":{"registry":{"version":1,"runners":[{"id":"runner-1","runtime":"litert","role":"main","backend":"cpu","restartPolicy":"always"}]}}}`, code: ErrCodeBadRequest},
		{name: "server-owned runner origin", body: `{"type":"runners:registry-set","payload":{"registry":{"version":1,"runners":[{"id":"main-litert","runtime":"litert","role":"main","backend":"cpu","port":9381,"runnerOrigin":"boot-default"}]}}}`, code: ErrCodeBadRequest},
		{name: "registry port zero", body: `{"type":"runners:registry-set","payload":{"registry":{"version":1,"runners":[{"id":"runner-1","runtime":"litert","role":"main","backend":"cpu","port":0}]}}}`, code: ErrCodeBadRequest},
		{name: "registry negative port", body: `{"type":"runners:registry-set","payload":{"registry":{"version":1,"runners":[{"id":"runner-1","runtime":"litert","role":"main","backend":"cpu","port":-1}]}}}`, code: ErrCodeBadRequest},
		{name: "registry oversized port", body: `{"type":"runners:registry-set","payload":{"registry":{"version":1,"runners":[{"id":"runner-1","runtime":"litert","role":"main","backend":"cpu","port":65536}]}}}`, code: ErrCodeBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
			var response ActionAPIError
			if err := json.NewDecoder(rec.Body).Decode(&response); err != nil {
				t.Fatalf("decode error: %v", err)
			}
			if response.Code != tc.code {
				t.Fatalf("code = %q, want %q", response.Code, tc.code)
			}
			if state := bus.State(); state.Revision != 0 {
				t.Fatalf("revision = %d, want 0", state.Revision)
			}
			if entries := bus.Log(); len(entries) != 0 {
				t.Fatalf("action log = %#v, want empty", entries)
			}
			events.mu.Lock()
			count := len(events.events)
			events.mu.Unlock()
			if count != 0 {
				t.Fatalf("event log entries = %d, want 0", count)
			}
		})
	}
}

func TestActionDispatchRecordsReplacementRunnerDefinitionsAsUserOwned(t *testing.T) {
	t.Parallel()
	events := &actionTestEventLog{}
	bus := store.NewCommandBus(store.AppState{RunnerRegistry: store.RunnerRegistry{
		Version: store.RunnerRegistryVersion,
		Runners: []store.RunnerDefinition{{
			ID: "main-litert", RunnerOrigin: "boot-default", Runtime: "litert", Role: "main", Backend: "cpu", Port: 9381, Launch: true,
		}},
	}}, store.WithEventLog(events))
	handler := newActionTestServerWithBus(t, bus)
	body := `{"type":"runners:registry-set","source":"system","payload":{"registry":{"version":1,"runners":[{"id":"main-litert","runtime":"litert","role":"main","backend":"cpu","port":9381,"launch":true}],"routes":{"main":"main-litert"}}}}`
	request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("replace registry = %d: %s", response.Code, response.Body.String())
	}
	saved := bus.State().RunnerRegistry
	if len(saved.Runners) != 1 || saved.Runners[0].RunnerOrigin != "user" || saved.Routes["main"] != "main-litert" {
		t.Fatalf("replacement did not save explicit user intent: %+v", saved)
	}
	stored, err := bus.EventsSince(0)
	if err != nil || len(stored) != 1 || !strings.Contains(string(stored[0].Payload), `"runnerOrigin":"user"`) {
		t.Fatalf("replacement event omitted user provenance: %+v, %v", stored, err)
	}
}

func TestActionDispatchRejectsNarrowAssistantIndexAgainstCanonicalMessages(t *testing.T) {
	t.Parallel()
	initial := store.AppState{Chat: store.ChatState{Version: store.ChatStateVersion, ActiveSessionID: "session-1", Sessions: map[string]store.ChatSession{
		"session-1": {ID: "session-1", Revision: 3, TargetRole: "main", Stream: true, Status: "idle", AssistantIndex: -1, Messages: []store.ChatMessage{{Role: "user", Content: "keep", Status: store.ChatMessageStatusFinal}}},
	}}}
	bus := store.NewCommandBus(initial)
	handler := newActionTestServerWithBus(t, bus)
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", strings.NewReader(`{"type":"chat:update-session","payload":{"id":"session-1","expectedRevision":3,"assistantIndex":999}}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	var response ActionAPIError
	if err := json.NewDecoder(rec.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	if response.Code != ErrCodeBadRequest || !strings.Contains(response.Message, "assistantIndex") {
		t.Fatalf("response = %#v", response)
	}
	state := bus.State()
	if state.Revision != 0 || state.Chat.Sessions["session-1"].Revision != 3 || len(state.Chat.Sessions["session-1"].Messages) != 1 {
		t.Fatalf("invalid narrow update mutated state: %#v", state.Chat)
	}
}

func TestActionChatReasoningEffortEnablesThinking(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{Chat: store.ChatState{Version: store.ChatStateVersion, ActiveSessionID: "session-1", Sessions: map[string]store.ChatSession{
		"session-1": {ID: "session-1", Revision: 1, TargetRole: "main", ReasoningEffort: "none", AssistantIndex: -1},
	}}})
	handler := newActionTestServerWithBus(t, bus)
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", strings.NewReader(`{"type":"chat:update-session","payload":{"id":"session-1","expectedRevision":1,"thinking":false,"reasoningEffort":"xhigh"}}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	session := bus.State().Chat.Sessions["session-1"]
	if session.ReasoningEffort != "xhigh" || !session.Thinking {
		t.Fatalf("session = %#v", session)
	}
}

func TestActionDispatchMapsStaleChatRevisionToConflict(t *testing.T) {
	t.Parallel()
	initial := store.AppState{Chat: store.ChatState{Version: store.ChatStateVersion, ActiveSessionID: "session-1", Sessions: map[string]store.ChatSession{
		"session-1": {ID: "session-1", Revision: 4, TargetRole: "main", Stream: true, Status: "idle", AssistantIndex: -1},
	}}}
	bus := store.NewCommandBus(initial)
	handler := newActionTestServerWithBus(t, bus)
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", strings.NewReader(`{"type":"chat:update-session","payload":{"id":"session-1","expectedRevision":3,"draft":"stale"}}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusConflict, rec.Body.String())
	}
	var response ActionAPIError
	if err := json.NewDecoder(rec.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	if response.Code != "revision_conflict" {
		t.Fatalf("code = %q, want revision_conflict", response.Code)
	}
	state := bus.State()
	if state.Revision != 0 || state.Chat.Sessions["session-1"].Revision != 4 || state.Chat.Sessions["session-1"].Draft != "" {
		t.Fatalf("stale action mutated state: %#v", state.Chat)
	}
}

func TestValidatePublicActionAllowsDocumentedPayloads(t *testing.T) {
	tests := []store.ActionEnvelope{
		{Type: store.ActionTypeNewChatSession, Payload: json.RawMessage(`{}`)},
		{Type: store.ActionTypeSelectChatSession, Payload: json.RawMessage(`{"id":"session-1"}`)},
		{Type: store.ActionTypeRenameChatSession, Payload: json.RawMessage(`{"id":"session-1","label":"Chat","expectedRevision":1}`)},
		{Type: store.ActionTypeCloseChatSession, Payload: json.RawMessage(`{"id":"session-1","expectedRevision":1}`)},
		{Type: store.ActionTypeUpdateChatSession, Payload: json.RawMessage(`{"id":"session-1","expectedRevision":1,"messages":[{"role":"user","content":"Hello"}],"assistantIndex":-1,"status":"idle"}`)},
		{Type: store.ActionTypeSelectTab, Payload: json.RawMessage(`{"tab_id":"chat"}`)},
		{Type: store.ActionTypeWizard, Payload: json.RawMessage(`{"runtime":"litert","backend":"cpu","role":"main","optionOverrides":{"ctx-size":"4096"}}`)},
		{Type: store.ActionTypeSettingsUpdate, Payload: json.RawMessage(`{"chatDefaults":{"targetRole":"main","stream":true}}`)},
		{Type: store.ActionTypeProxyRequestStart, Payload: json.RawMessage(`{"method":"POST","path":"/v1/chat/completions","role":"main"}`)},
		{Type: store.ActionTypeProxyResponseChunk, Payload: json.RawMessage(`{"correlationId":"c","dataBytes":0,"index":0}`)},
		{Type: store.ActionTypeProxyResponseEnd, Payload: json.RawMessage(`{"correlationId":"c","statusCode":200,"totalBytes":0,"chunkCount":0}`)},
		{Type: store.ActionTypeProxyResponseError, Payload: json.RawMessage(`{"correlationId":"c","error":"upstream failed"}`)},
		{Type: store.ActionTypeRunnerStart, Payload: json.RawMessage(`{"runnerId":"runner-1"}`)},
		{Type: store.ActionTypeTaskCreate, Payload: json.RawMessage(`{"kind":"runnerStart","statePath":"runners.runner-1.start"}`)},
		{Type: store.ActionTypeTaskProgress, Payload: json.RawMessage(`{"taskId":"task-1","progress":{"percent":50}}`)},
		{Type: store.ActionTypeTaskComplete, Payload: json.RawMessage(`{"taskId":"task-1"}`)},
		{Type: store.ActionTypeTaskFail, Payload: json.RawMessage(`{"taskId":"task-1","error":"failed"}`)},
		{Type: store.ActionTypeTaskCancel, Payload: json.RawMessage(`{"taskId":"task-1"}`)},
		{Type: store.ActionTypeRunnerRegistrySet, Payload: store.MustPayload(store.RunnerRegistrySetPayload{Registry: store.RunnerRegistry{
			Version: store.RunnerRegistryVersion,
			Runners: []store.RunnerDefinition{{ID: "runner-1", Runtime: "litert", Role: "main", Backend: "cpu", Port: 1}},
			Routes:  map[string]string{"main": "runner-1"},
		}})},
	}

	for _, env := range tests {
		if err := validatePublicAction(store.ActionEnvelope{Type: env.Type, Source: store.SourceAPI, Payload: env.Payload}); err != nil {
			t.Fatalf("validate %q: %v", env.Type, err)
		}
	}
}

func TestActionDispatchNoSourceDefaultsToAPI(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	payload := store.MustPayload(store.SelectTabPayload{TabID: "dashboard"})
	env := store.ActionEnvelope{
		Type:    store.ActionTypeSelectTab,
		Payload: payload,
	}
	body, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
}

func TestActionDispatchReturnsInternalErrorWhenActionIDGenerationFails(t *testing.T) {
	old := actionIDReader
	actionIDReader = func([]byte) (int, error) { return 0, errors.New("random unavailable") }
	t.Cleanup(func() { actionIDReader = old })

	bus := store.NewCommandBus(store.AppState{})
	handler := newActionTestServerWithBus(t, bus)
	body, err := json.Marshal(store.ActionEnvelope{
		Type:    store.ActionTypeSelectTab,
		Payload: store.MustPayload(store.SelectTabPayload{TabID: "dashboard"}),
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusInternalServerError, rec.Body.String())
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

func TestActionDispatchMethodNotAllowed(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/actions", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusMethodNotAllowed)
	}
}

func TestActionDispatchBadContentType(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnsupportedMediaType)
	}
}

func TestActionDispatchInvalidBody(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader([]byte(`{invalid`)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestGetStateReturnsFullState(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/state", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	var state store.AppState
	if err := json.NewDecoder(rec.Body).Decode(&state); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	if state.Revision != 0 {
		t.Fatalf("revision = %d, want 0", state.Revision)
	}
}

func TestGetStateAfterAction(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	payload := store.MustPayload(store.SelectTabPayload{TabID: "chat"})
	env := store.ActionEnvelope{
		Type:    store.ActionTypeSelectTab,
		Source:  store.SourceAPI,
		Payload: payload,
	}
	body, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("dispatch: status=%d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/g0litellama/v1/state", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	var state store.AppState
	if err := json.NewDecoder(rec.Body).Decode(&state); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if state.UI.ActiveTab != "chat" {
		t.Fatalf("activeTab = %q, want %q", state.UI.ActiveTab, "chat")
	}
}

func TestGetSettingsReturnsPersistedProjection(t *testing.T) {
	t.Parallel()
	handler := newActionTestServerWithState(t, store.AppState{
		Settings: store.SettingsState{
			Version: store.SettingsVersion,
			ChatDefaults: store.ChatSettingsState{
				TargetRole: "reranking",
				Stream:     false,
				Thinking:   true,
			},
			WizardDefaults: store.WizardState{
				Runtime:         "llamacpp",
				Backend:         "metal",
				Role:            "embedding",
				OptionOverrides: map[string]string{"ctx-size": "4096"},
			},
			UI: store.UISettingsState{ActiveTab: "chat"},
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/settings", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var settings store.SettingsState
	if err := json.NewDecoder(rec.Body).Decode(&settings); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	if settings.Version != store.SettingsVersion {
		t.Fatalf("version = %d, want %d", settings.Version, store.SettingsVersion)
	}
	if settings.ChatDefaults.TargetRole != "reranking" || settings.ChatDefaults.Stream || !settings.ChatDefaults.Thinking {
		t.Fatalf("chat defaults = %#v", settings.ChatDefaults)
	}
	if settings.WizardDefaults.Runtime != "llamacpp" || settings.WizardDefaults.OptionOverrides["ctx-size"] != "4096" {
		t.Fatalf("wizard defaults = %#v", settings.WizardDefaults)
	}
	if settings.UI.ActiveTab != "chat" {
		t.Fatalf("active tab = %q, want chat", settings.UI.ActiveTab)
	}
}

func TestGetSettingsReturnsDefaultSchema(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/settings", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var settings store.SettingsState
	if err := json.NewDecoder(rec.Body).Decode(&settings); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	if settings.Version != store.SettingsVersion {
		t.Fatalf("version = %d, want %d", settings.Version, store.SettingsVersion)
	}
	if settings.ChatDefaults.TargetRole != "main" || !settings.ChatDefaults.Stream || settings.ChatDefaults.Thinking {
		t.Fatalf("chat defaults = %#v", settings.ChatDefaults)
	}
	if settings.WizardDefaults.Runtime != "litert" || settings.WizardDefaults.Backend != "cpu" || settings.WizardDefaults.Role != "main" {
		t.Fatalf("wizard defaults = %#v", settings.WizardDefaults)
	}
	if settings.WizardDefaults.OptionOverrides == nil {
		t.Fatalf("optionOverrides = nil, want empty object")
	}
	if settings.UI.ActiveTab != "chat" {
		t.Fatalf("active tab = %q, want chat", settings.UI.ActiveTab)
	}
}

func TestSettingsUpdateActionUpdatesSettings(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	stream := false
	env := store.ActionEnvelope{
		Type: store.ActionTypeSettingsUpdate,
		Payload: store.MustPayload(store.SettingsUpdatePayload{
			ChatDefaults: &store.ChatSettingsPatch{
				TargetRole: "embedding",
				Stream:     &stream,
			},
			WizardDefaults: &store.WizardSettingsPatch{
				Runtime: "llamacpp",
				Backend: "metal",
				Role:    "reranking",
				OptionOverrides: map[string]string{
					"ctx-size": "8192",
				},
			},
			UI: &store.UISettingsPatch{ActiveTab: "wizard"},
		}),
	}
	body, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/g0litellama/v1/settings", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var settings store.SettingsState
	if err := json.NewDecoder(rec.Body).Decode(&settings); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	if settings.ChatDefaults.TargetRole != "embedding" || settings.ChatDefaults.Stream {
		t.Fatalf("chat defaults = %#v", settings.ChatDefaults)
	}
	if settings.WizardDefaults.Role != "reranking" || settings.WizardDefaults.OptionOverrides["ctx-size"] != "8192" {
		t.Fatalf("wizard defaults = %#v", settings.WizardDefaults)
	}
	if settings.UI.ActiveTab != "wizard" {
		t.Fatalf("active tab = %q, want wizard", settings.UI.ActiveTab)
	}
}

func TestSettingsUpdateActionRejectsInvalidPayload(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	env := store.ActionEnvelope{
		Type:    store.ActionTypeSettingsUpdate,
		Payload: json.RawMessage(`{"chatDefaults":{"targetRole":"bad-role"}}`),
	}
	body, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	var errResp ActionAPIError
	if err := json.NewDecoder(rec.Body).Decode(&errResp); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if errResp.Code != ErrCodeBadRequest {
		t.Fatalf("code = %q, want %q", errResp.Code, ErrCodeBadRequest)
	}
}

func TestSettingsUpdateActionRejectsInvalidBackendAndTab(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	for _, tc := range []struct {
		name string
		raw  json.RawMessage
	}{
		{name: "backend", raw: json.RawMessage(`{"wizardDefaults":{"backend":"bogus"}}`)},
		{name: "tab", raw: json.RawMessage(`{"ui":{"activeTab":"bogus"}}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := store.ActionEnvelope{
				Type:    store.ActionTypeSettingsUpdate,
				Payload: tc.raw,
			}
			body, err := json.Marshal(env)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
			var errResp ActionAPIError
			if err := json.NewDecoder(rec.Body).Decode(&errResp); err != nil {
				t.Fatalf("decode error: %v", err)
			}
			if errResp.Code != ErrCodeBadRequest {
				t.Fatalf("code = %q, want %q", errResp.Code, ErrCodeBadRequest)
			}
		})
	}
}

func TestSettingsUpdateAcceptsWorkspaceTabs(t *testing.T) {
	t.Parallel()
	for _, tab := range []string{"install", "benchmark"} {
		handler := newActionTestServer(t)
		req := httptest.NewRequest(http.MethodPatch, "/g0litellama/v1/settings", bytes.NewReader([]byte(`{"ui":{"activeTab":"`+tab+`"}}`)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("tab %s status = %d; body=%s", tab, rec.Code, rec.Body.String())
		}
	}
}

func TestSettingsUpdateActionAcceptsRunnerBackends(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	for _, backend := range []string{
		string(supervisor.BackendCPU),
		string(supervisor.BackendGPU),
		string(supervisor.BackendNPU),
		string(supervisor.BackendMetal),
		string(supervisor.BackendVulkan),
		string(supervisor.BackendCUDA),
		string(supervisor.BackendCUDA12),
		string(supervisor.BackendCUDA13),
		string(supervisor.BackendOpenVINO),
		string(supervisor.BackendSYCL),
	} {
		t.Run(backend, func(t *testing.T) {
			env := store.ActionEnvelope{
				Type:    store.ActionTypeSettingsUpdate,
				Payload: json.RawMessage(`{"wizardDefaults":{"backend":"` + backend + `"}}`),
			}
			body, err := json.Marshal(env)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d; backend=%s body=%s", rec.Code, http.StatusOK, backend, rec.Body.String())
			}
		})
	}
}

func TestGetStateRunnersProjectsControllerSnapshot(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{})
	handler := New(Options{
		CommandBus: bus,
		RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{
			Runners: []RunnerSnapshot{{
				ID:              "main-llama",
				Runtime:         "llamacpp",
				Role:            "main",
				Backend:         "cpu",
				Device:          "GPU.0",
				State:           "running",
				Upstream:        "http://127.0.0.1:9482",
				Health:          "healthy",
				LastHealthCheck: time.Date(2026, time.July, 10, 5, 5, 0, 0, time.UTC),
				HealthFailures:  2,
				RestartPolicy:   "on-failure",
				RestartAttempts: 1,
			}},
			Routes: map[string]string{"main": "main-llama"},
		}},
	}).Handler()

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/state/runners", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if strings.Contains(rec.Body.String(), `"upstream"`) || strings.Contains(rec.Body.String(), "http://127.0.0.1:9482") {
		t.Fatalf("runner state leaked upstream: %s", rec.Body.String())
	}

	var runners store.RunnersState
	if err := json.NewDecoder(rec.Body).Decode(&runners); err != nil {
		t.Fatalf("decode runners: %v", err)
	}
	if len(runners.Runners) != 1 || runners.Runners[0].ID != "main-llama" {
		t.Fatalf("runners = %#v, want main-llama projection", runners.Runners)
	}
	if runners.Routes["main"] != "main-llama" {
		t.Fatalf("routes = %#v, want main -> main-llama", runners.Routes)
	}
	if got := bus.State().Runners.Runners[0].ID; got != "main-llama" {
		t.Fatalf("bus runner = %q, want projection dispatched through store", got)
	}
	projected := bus.State().Runners.Runners[0]
	if projected.Device != "GPU.0" ||
		projected.Health != "healthy" || projected.HealthFailures != 2 ||
		projected.RestartPolicy != "on-failure" || projected.RestartAttempts != 1 ||
		projected.LastHealthCheck.IsZero() {
		t.Fatalf("projected health/restart evidence = %#v", projected)
	}
}

func TestGetStateModelsProjectsCatalogEntries(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{})
	handler := New(Options{
		CommandBus:   bus,
		ModelCatalog: catalog.NewDefault(t.TempDir()),
	}).Handler()

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/state/models", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	var models store.ModelsState
	if err := json.NewDecoder(rec.Body).Decode(&models); err != nil {
		t.Fatalf("decode models: %v", err)
	}
	if len(models.Models) == 0 || models.Models[0].ID == "" {
		t.Fatalf("models = %#v, want catalog entries", models.Models)
	}
	if got := bus.State().Models.Models[0].ID; got == "" {
		t.Fatalf("bus model missing, want projection dispatched through store")
	}
}

func TestGetStateProjectsRunnersModelsRuntime(t *testing.T) {
	t.Parallel()
	registryCommand := []string{"runner", "--endpoint=https://user:registry-secret@registry.invalid/private?token=registry-secret", "HF_TOKEN=registry-token"}
	runnerCommand := []string{"runner", "--endpoint=https://user:runner-secret@runner.invalid/private?token=runner-secret", "--api-key", "runner-token"}
	runnerDiagnostic := "probe failed: GET https://probe-user:probe-diagnostic-secret@runner.invalid/v1/models?token=probe-query-secret"
	runtimeDiagnostic := "runtime failed at https://runtime-user:runtime-diagnostic-secret@runtime.invalid/start?token=runtime-query-secret"
	initialState := store.AppState{
		RunnerRegistry: store.RunnerRegistry{Version: store.RunnerRegistryVersion, Runners: []store.RunnerDefinition{{ID: "registered", Runtime: "litert", Role: "main", Backend: "cpu", Launch: false, Upstream: "http://registry-secret.invalid/private", Command: registryCommand}}},
		Tasks: store.TaskState{Items: map[string]store.Task{"runner-task": {
			ID:       "runner-task",
			Summary:  runnerDiagnostic,
			Error:    runnerDiagnostic,
			Progress: store.TaskProgress{Message: runtimeDiagnostic},
			Events:   []store.TaskEvent{{Message: runnerDiagnostic}},
		}}},
	}
	bus := store.NewCommandBus(initialState)
	handler := New(Options{
		CommandBus: bus,
		RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{
			Runners: []RunnerSnapshot{{
				ID:        "main-llama",
				Runtime:   "llamacpp",
				Role:      "main",
				Backend:   "cpu",
				State:     "running",
				Upstream:  "http://runner-secret.invalid/private",
				Command:   runnerCommand,
				LastError: runnerDiagnostic,
				Detail:    runnerDiagnostic,
			}},
			Routes: map[string]string{"main": "main-llama"},
		}},
		ModelCatalog: catalog.NewDefault(t.TempDir()),
		RuntimeReporter: func() RuntimeStatus {
			return RuntimeStatus{
				State:    "running",
				ModelID:  "qwen35-08b-gguf",
				Upstream: "http://127.0.0.1:9482",
				Detail:   runtimeDiagnostic,
			}
		},
	}).Handler()

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/state", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	for _, leaked := range []string{`"upstream"`, "registry-secret", "runner-secret", "registry-token", "runner-token", "probe-diagnostic-secret", "probe-query-secret", "runtime-diagnostic-secret", "runtime-query-secret", "user:", "http://", "https://"} {
		if strings.Contains(rec.Body.String(), leaked) {
			t.Fatalf("full state leaked %q: %s", leaked, rec.Body.String())
		}
	}

	var state store.AppState
	if err := json.NewDecoder(rec.Body).Decode(&state); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	if state.Runtime.State != "running" || state.Runtime.ModelID != "qwen35-08b-gguf" {
		t.Fatalf("runtime = %#v, want current status projection", state.Runtime)
	}
	if state.Runtime.Upstream != "" || state.Runners.Runners[0].Upstream != "" || state.RunnerRegistry.Runners[0].Upstream != "" {
		t.Fatalf("decoded public state retained upstream: %#v", state)
	}
	if state.Runtime.Detail != redactedCommandValue || state.Runners.Runners[0].LastError != redactedCommandValue || state.Runners.Runners[0].Detail != redactedCommandValue {
		t.Fatalf("decoded public state retained diagnostic transport data: %#v", state)
	}
	publicTask := state.Tasks.Items["runner-task"]
	if publicTask.Error != redactedCommandValue || publicTask.Summary != redactedCommandValue || publicTask.Progress.Message != redactedCommandValue || publicTask.Events[0].Message != redactedCommandValue {
		t.Fatalf("decoded public state retained task diagnostic transport data: %#v", publicTask)
	}
	if got := state.Runners.Runners[0].Command; !reflect.DeepEqual(got, []string{"runner", "--endpoint=" + redactedCommandValue, "--api-key", redactedCommandValue}) {
		t.Fatalf("public runner command = %#v", got)
	}
	if got := state.RunnerRegistry.Runners[0].Command; !reflect.DeepEqual(got, []string{"runner", "--endpoint=" + redactedCommandValue, "HF_TOKEN=" + redactedCommandValue}) {
		t.Fatalf("public registry command = %#v", got)
	}
	if len(state.Runners.Runners) != 1 || state.Runners.Runners[0].ID != "main-llama" {
		t.Fatalf("state runners = %#v, want main-llama projection", state.Runners.Runners)
	}
	if len(state.Models.Models) == 0 || state.Models.Models[0].ID == "" {
		t.Fatalf("state models = %#v, want catalog projection", state.Models.Models)
	}
	if got := bus.State().Runtime.State; got != "running" {
		t.Fatalf("bus runtime = %q, want projection dispatched through store", got)
	}
	if got := bus.State().Runtime.Detail; got != runtimeDiagnostic {
		t.Fatalf("public redaction mutated internal runtime detail = %q", got)
	}
	if got := bus.State().Runners.Runners[0]; got.LastError != runnerDiagnostic || got.Detail != runnerDiagnostic {
		t.Fatalf("public redaction mutated internal runner diagnostics = %#v", got)
	}
	if got := bus.State().Tasks.Items["runner-task"]; got.Error != runnerDiagnostic || got.Summary != runnerDiagnostic || got.Progress.Message != runtimeDiagnostic || got.Events[0].Message != runnerDiagnostic {
		t.Fatalf("public redaction mutated internal task diagnostics = %#v", got)
	}
	if got := bus.State().RunnerRegistry.Runners[0].Upstream; got != "http://registry-secret.invalid/private" {
		t.Fatalf("public redaction mutated internal registry upstream = %q", got)
	}
	if got := bus.State().RunnerRegistry.Runners[0].Command; !reflect.DeepEqual(got, registryCommand) {
		t.Fatalf("public redaction mutated internal registry command = %#v", got)
	}
}

func TestGetChatSession(t *testing.T) {
	t.Parallel()
	handler := newActionTestServerWithState(t, store.AppState{
		Chat: store.ChatState{
			Sessions: map[string]store.ChatSession{
				"abc123": {
					ID:     "abc123",
					Source: store.SourceTUI,
				},
			},
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/state/chat/sessions/abc123", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var session store.ChatSession
	if err := json.NewDecoder(rec.Body).Decode(&session); err != nil {
		t.Fatalf("decode session: %v", err)
	}
	if session.ID != "abc123" {
		t.Fatalf("session ID = %q, want abc123", session.ID)
	}
}

func TestGetChatSessionNotFound(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/state/chat/sessions/missing", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestGetTask(t *testing.T) {
	t.Parallel()
	diagnostic := "runner start failed at https://task-user:task-diagnostic-secret@runner.invalid/start?token=task-query-secret"
	bus := store.NewCommandBus(store.AppState{
		Tasks: store.TaskState{
			Items: map[string]store.Task{
				"abc123": {
					ID:       "abc123",
					Kind:     store.TaskKind("download"),
					Status:   store.TaskRunning,
					Summary:  diagnostic,
					Error:    diagnostic,
					Progress: store.TaskProgress{Message: diagnostic},
					Events:   []store.TaskEvent{{Message: diagnostic}},
				},
			},
		},
	})
	handler := newActionTestServerWithBus(t, bus)

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/tasks/abc123", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var task store.Task
	if err := json.NewDecoder(rec.Body).Decode(&task); err != nil {
		t.Fatalf("decode task: %v", err)
	}
	if task.ID != "abc123" {
		t.Fatalf("task ID = %q, want abc123", task.ID)
	}
	if task.Error != redactedCommandValue || task.Summary != redactedCommandValue || task.Progress.Message != redactedCommandValue || len(task.Events) != 1 || task.Events[0].Message != redactedCommandValue {
		t.Fatalf("public task retained diagnostic transport data: %#v", task)
	}
	if strings.Contains(rec.Body.String(), "http://") || strings.Contains(rec.Body.String(), "https://") || strings.Contains(rec.Body.String(), "task-diagnostic-secret") || strings.Contains(rec.Body.String(), "task-query-secret") {
		t.Fatalf("public task leaked diagnostic: %s", rec.Body.String())
	}
	internal := bus.State().Tasks.Items["abc123"]
	if internal.Error != diagnostic || internal.Summary != diagnostic || internal.Progress.Message != diagnostic || internal.Events[0].Message != diagnostic {
		t.Fatalf("public task redaction mutated internal state: %#v", internal)
	}
}

func TestGetTaskNotFound(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/tasks/abc123", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestGetTaskMissingID(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/tasks/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// Without an id segment the route won't match; expect 404 from default
	// mux behaviour.
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 404 or 400", rec.Code)
	}
}

func TestGetSettings(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/settings", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	var body map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["version"] != float64(store.SettingsVersion) {
		t.Fatalf("settings version = %#v, want %d", body["version"], store.SettingsVersion)
	}
	for _, key := range []string{"chatDefaults", "wizardDefaults", "wizardProfiles", "ui"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("settings body missing %q: %#v", key, body)
		}
	}
}

func TestGetEventsNoAfter(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/events", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var events []store.StoredEvent
	if err := json.NewDecoder(rec.Body).Decode(&events); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if events == nil || len(events) != 0 {
		t.Fatalf("events = %#v, want empty JSON array", events)
	}
}

func TestGetEventsInvalidAfter(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/events?after=abc", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestGetEventsRedactsRunnerSecretsWithoutMutatingLog(t *testing.T) {
	t.Parallel()
	events := &actionTestEventLog{}
	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(events))
	if _, err := bus.Dispatch(context.Background(), sensitiveRegistryAction("get-events-secret")); err != nil {
		t.Fatal(err)
	}
	if _, err := bus.Dispatch(context.Background(), sensitiveProjectionAction("get-projection-secret")); err != nil {
		t.Fatal(err)
	}
	taskDiagnostic := "runner start failed at https://task-user:task-diagnostic-secret@runner.invalid/start?token=task-query-secret"
	if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{
		ID:     "get-task-secret",
		Type:   store.ActionTypeTaskFail,
		Source: store.SourceTask,
		Payload: store.MustPayload(store.TaskFailPayload{
			TaskID:  "runner-task",
			Error:   taskDiagnostic,
			Message: taskDiagnostic,
		}),
	}); err != nil {
		t.Fatal(err)
	}
	handler := newActionTestServerWithBus(t, bus)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/events", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	assertPublicRunnerEvidenceSanitized(t, recorder.Body.String())
	stateRecorder := httptest.NewRecorder()
	handler.ServeHTTP(stateRecorder, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/state", nil))
	if stateRecorder.Code != http.StatusOK || strings.Contains(stateRecorder.Body.String(), `"runnerOrigin"`) {
		t.Fatalf("public state exposed runner provenance or failed: %d %s", stateRecorder.Code, stateRecorder.Body.String())
	}
	internal, err := bus.EventsSince(0)
	if err != nil || len(internal) != 3 {
		t.Fatalf("internal events = %#v err=%v", internal, err)
	}
	internalPayloads := string(internal[0].Payload) + string(internal[1].Payload) + string(internal[2].Payload)
	for _, retained := range []string{"upstream-secret", "command-secret", "query-secret", "flag-secret", "env-secret", "probe-diagnostic-secret", "runtime-diagnostic-secret", "task-diagnostic-secret", "task-query-secret", `"runnerOrigin":"user"`} {
		if !strings.Contains(internalPayloads, retained) {
			t.Fatalf("internal event lost %q: %s", retained, internalPayloads)
		}
	}
}

func TestEventStreamReplayRedactsRunnerSecrets(t *testing.T) {
	t.Parallel()
	events := &actionTestEventLog{}
	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(events))
	if _, err := bus.Dispatch(context.Background(), sensitiveRegistryAction("replay-secret")); err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(newActionTestServerWithBus(t, bus))
	t.Cleanup(httpServer.Close)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, httpServer.URL+"/g0litellama/v1/events/stream?after=0", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := (&http.Client{Timeout: time.Second}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	assertPublicRunnerEvidenceSanitized(t, readSSEData(t, response.Body))
}

func TestEventStreamLiveRedactsRunnerSecrets(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{})
	httpServer := httptest.NewServer(newActionTestServerWithBus(t, bus))
	t.Cleanup(httpServer.Close)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, httpServer.URL+"/g0litellama/v1/events/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := (&http.Client{Timeout: time.Second}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if _, err := bus.Dispatch(context.Background(), sensitiveProjectionAction("live-secret")); err != nil {
		t.Fatal(err)
	}
	assertPublicRunnerEvidenceSanitized(t, readSSEData(t, response.Body))
}

func sensitiveProjectionAction(id store.ActionID) store.ActionEnvelope {
	return store.ActionEnvelope{
		ID:     id,
		Type:   store.ActionTypeProjectionRefresh,
		Source: store.SourceSystem,
		Payload: store.MustPayload(store.ProjectionRefreshPayload{
			Runners: &store.RunnersState{Runners: []store.RunnerSnapshot{{
				ID:        "runner",
				Runtime:   "litert",
				Role:      "main",
				Backend:   "cpu",
				Upstream:  "https://user:upstream-secret@runner.invalid/private?token=query-secret",
				Command:   []string{"runner", "--endpoint=https://user:command-secret@runner.invalid/private?token=query-secret", "--api-key", "flag-secret", "HF_TOKEN=env-secret"},
				LastError: "probe failed: GET https://probe-user:probe-diagnostic-secret@runner.invalid/v1/models?token=probe-query-secret",
				Detail:    "probe failed: GET https://probe-user:probe-diagnostic-secret@runner.invalid/v1/models?token=probe-query-secret",
			}}},
			Runtime: &store.RuntimeState{
				State:    "unavailable",
				Upstream: "https://runtime-user:upstream-secret@runtime.invalid/private?token=query-secret",
				Detail:   "runtime failed at https://runtime-user:runtime-diagnostic-secret@runtime.invalid/start?token=runtime-query-secret",
			},
		}),
	}
}

func sensitiveRegistryAction(id store.ActionID) store.ActionEnvelope {
	return store.ActionEnvelope{
		ID:     id,
		Type:   store.ActionTypeRunnerRegistrySet,
		Source: store.SourceSystem,
		Payload: store.MustPayload(store.RunnerRegistrySetPayload{Registry: store.RunnerRegistry{
			Version: store.RunnerRegistryVersion,
			Runners: []store.RunnerDefinition{{
				ID:           "runner",
				RunnerOrigin: "user",
				Runtime:      "litert",
				Role:         "main",
				Backend:      "cpu",
				Port:         9491,
				Upstream:     "https://user:upstream-secret@runner.invalid/private?token=query-secret",
				Command: []string{
					"runner",
					"--endpoint=https://user:command-secret@runner.invalid/private?token=query-secret",
					"--api-key",
					"flag-secret",
					"HF_TOKEN=env-secret",
				},
			}},
		}}),
	}
}

func assertPublicRunnerEvidenceSanitized(t *testing.T, body string) {
	t.Helper()
	for _, leaked := range []string{`"upstream"`, `"runnerOrigin"`, "upstream-secret", "command-secret", "query-secret", "flag-secret", "env-secret", "probe-diagnostic-secret", "probe-query-secret", "runtime-diagnostic-secret", "runtime-query-secret", "task-diagnostic-secret", "task-query-secret", "user:", "http://", "https://"} {
		if strings.Contains(body, leaked) {
			t.Fatalf("public payload leaked %q: %s", leaked, body)
		}
	}
	for _, safe := range []string{"runner", "--endpoint=" + redactedCommandValue, "--api-key", redactedCommandValue, "HF_TOKEN=" + redactedCommandValue} {
		if !strings.Contains(body, safe) {
			t.Fatalf("public payload lost safe command evidence %q: %s", safe, body)
		}
	}
}

func TestEventStreamReplaysEventsAfterRevision(t *testing.T) {
	t.Parallel()
	events := &actionTestEventLog{}
	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(events))
	if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{ID: "old", Type: store.ActionTypeSelectTab, Source: store.SourceAPI, Payload: store.MustPayload(store.SelectTabPayload{TabID: "dashboard"})}); err != nil {
		t.Fatalf("dispatch old: %v", err)
	}
	if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{ID: "new", Type: store.ActionTypeSelectTab, Source: store.SourceAPI, Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"})}); err != nil {
		t.Fatalf("dispatch new: %v", err)
	}
	httpServer := httptest.NewServer(newActionTestServerWithBus(t, bus))
	t.Cleanup(httpServer.Close)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, httpServer.URL+"/g0litellama/v1/events/stream?after=1", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	client := http.Client{Timeout: time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("stream request: %v", err)
	}
	defer resp.Body.Close()

	data := readSSEData(t, resp.Body)
	if !strings.Contains(data, `"id":"new"`) ||
		!strings.Contains(data, `"source":"api"`) ||
		!strings.Contains(data, `"revision":2`) {
		t.Fatalf("replay data = %s, want action new source api revision 2", data)
	}
}

func TestEventStreamDeliversLiveEvents(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(&actionTestEventLog{}))
	httpServer := httptest.NewServer(newActionTestServerWithBus(t, bus))
	t.Cleanup(httpServer.Close)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, httpServer.URL+"/g0litellama/v1/events/stream", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	client := http.Client{Timeout: time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("stream request: %v", err)
	}
	defer resp.Body.Close()

	if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{ID: "live", Type: store.ActionTypeSelectTab, Source: store.SourceAPI, Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"})}); err != nil {
		t.Fatalf("dispatch live: %v", err)
	}
	data := readSSEData(t, resp.Body)
	if !strings.Contains(data, `"id":"live"`) || !strings.Contains(data, `"revision":1`) {
		t.Fatalf("live data = %s, want action live revision 1", data)
	}
}

func TestEventStreamDeliversSQLiteBufferedLiveEvents(t *testing.T) {
	t.Parallel()
	eventLog, err := storesqlite.New(t.TempDir() + "/events.db")
	if err != nil {
		t.Fatalf("new sqlite event log: %v", err)
	}
	t.Cleanup(func() {
		if err := eventLog.Close(); err != nil {
			t.Fatalf("close sqlite event log: %v", err)
		}
	})
	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(eventLog))
	httpServer := httptest.NewServer(newActionTestServerWithBus(t, bus))
	t.Cleanup(httpServer.Close)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, httpServer.URL+"/g0litellama/v1/events/stream", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	client := http.Client{Timeout: time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("stream request: %v", err)
	}
	defer resp.Body.Close()

	if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{ID: "sqlite-live", Type: store.ActionTypeSelectTab, Source: store.SourceAPI, Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"})}); err != nil {
		t.Fatalf("dispatch live: %v", err)
	}
	data := readSSEData(t, resp.Body)
	if !strings.Contains(data, `"id":"sqlite-live"`) || !strings.Contains(data, `"revision":1`) {
		t.Fatalf("live data = %s, want sqlite-live revision 1", data)
	}
}

func TestEventStreamNoLogDeclaresBestEffort(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/events/stream", nil).WithContext(ctx)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if got := rec.Header().Get("X-G0LiteLLaMa-Event-Stream-Mode"); got != "best-effort" {
		t.Fatalf("stream mode header = %q, want best-effort", got)
	}
}

func TestEventStreamBestEffortIgnoresAfterForLiveEvents(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{})
	httpServer := httptest.NewServer(newActionTestServerWithBus(t, bus))
	t.Cleanup(httpServer.Close)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, httpServer.URL+"/g0litellama/v1/events/stream?after=100", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	client := http.Client{Timeout: time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("stream request: %v", err)
	}
	defer resp.Body.Close()

	if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{ID: "best-effort-live", Type: store.ActionTypeSelectTab, Source: store.SourceAPI, Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"})}); err != nil {
		t.Fatalf("dispatch live: %v", err)
	}
	data := readSSEData(t, resp.Body)
	if !strings.Contains(data, `"id":"best-effort-live"`) || !strings.Contains(data, `"revision":1`) {
		t.Fatalf("best-effort data = %s, want live revision 1 despite after=100", data)
	}
}

func TestEventStreamBestEffortStartsAfterCurrentNoLogRevision(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{})
	for _, id := range []store.ActionID{"old-1", "old-2"} {
		if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{ID: id, Type: store.ActionTypeSelectTab, Source: store.SourceAPI, Payload: store.MustPayload(store.SelectTabPayload{TabID: "dashboard"})}); err != nil {
			t.Fatalf("dispatch %s: %v", id, err)
		}
	}
	httpServer := httptest.NewServer(newActionTestServerWithBus(t, bus))
	t.Cleanup(httpServer.Close)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, httpServer.URL+"/g0litellama/v1/events/stream?after=100", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	client := http.Client{Timeout: time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("stream request: %v", err)
	}
	defer resp.Body.Close()

	if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{ID: "best-effort-next", Type: store.ActionTypeSelectTab, Source: store.SourceAPI, Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"})}); err != nil {
		t.Fatalf("dispatch live: %v", err)
	}
	data := readSSEData(t, resp.Body)
	if !strings.Contains(data, `"id":"best-effort-next"`) || !strings.Contains(data, `"revision":3`) {
		t.Fatalf("best-effort data = %s, want live revision 3 without stale gap", data)
	}
}

func TestEventStreamBestEffortReportsGapAfterLiveMiss(t *testing.T) {
	t.Parallel()
	bus := store.NewCommandBus(store.AppState{})
	server := New(Options{CommandBus: bus})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/events/stream", nil).WithContext(ctx)
	rec := newBlockingSSERecorder()
	done := make(chan struct{})
	go func() {
		server.handleEventStream(rec, req)
		close(done)
	}()
	rec.waitFlushed(t)

	if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{ID: "gap-1", Type: store.ActionTypeSelectTab, Source: store.SourceAPI, Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"})}); err != nil {
		t.Fatalf("dispatch first: %v", err)
	}
	rec.waitFirstWrite(t)
	for i := 2; i <= 80; i++ {
		if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{ID: store.ActionID(fmt.Sprintf("gap-%d", i)), Type: store.ActionTypeSelectTab, Source: store.SourceAPI, Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"})}); err != nil {
			t.Fatalf("dispatch %d: %v", i, err)
		}
	}
	rec.unblock()
	if !rec.waitContains(`"id":"gap-1"`, time.Second) {
		t.Fatalf("stream output did not drain buffered live events: %s", rec.body())
	}
	if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{ID: "gap-after-drop", Type: store.ActionTypeSelectTab, Source: store.SourceAPI, Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"})}); err != nil {
		t.Fatalf("dispatch after drop: %v", err)
	}
	if !rec.waitContains("event: gap", time.Second) || !rec.waitContains(`"after":`, time.Second) || !rec.waitContains(`"revision":81`, time.Second) {
		t.Fatalf("stream output missing best-effort gap after live miss: %s", rec.body())
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("stream did not stop after gap")
	}
}

func TestEventStreamReplayableCatchesUpAfterSubscriberOverflow(t *testing.T) {
	t.Parallel()
	events := &actionTestEventLog{}
	bus := store.NewCommandBus(store.AppState{}, store.WithEventLog(events))
	server := New(Options{CommandBus: bus})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/events/stream", nil).WithContext(ctx)
	rec := newBlockingSSERecorder()
	done := make(chan struct{})
	go func() {
		server.handleEventStream(rec, req)
		close(done)
	}()
	rec.waitFlushed(t)

	if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{ID: "overflow-1", Type: store.ActionTypeSelectTab, Source: store.SourceAPI, Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"})}); err != nil {
		t.Fatalf("dispatch first: %v", err)
	}
	rec.waitFirstWrite(t)
	for i := 2; i <= 80; i++ {
		if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{ID: store.ActionID(fmt.Sprintf("overflow-%d", i)), Type: store.ActionTypeSelectTab, Source: store.SourceAPI, Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"})}); err != nil {
			t.Fatalf("dispatch %d: %v", i, err)
		}
	}
	rec.unblock()

	if !rec.waitContains(`"revision":80`, time.Second) {
		t.Fatalf("stream output missed persisted tail after overflow: %s", rec.body())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("stream did not stop after context cancel")
	}
}

func TestActionDispatchIncrementsRevision(t *testing.T) {
	t.Parallel()
	handler := newActionTestServer(t)

	// Dispatch two actions and verify revision increments.
	for i := 0; i < 2; i++ {
		payload := store.MustPayload(store.SelectTabPayload{TabID: "dashboard"})
		env := store.ActionEnvelope{
			Type:    store.ActionTypeSelectTab,
			Source:  store.SourceAPI,
			Payload: payload,
		}
		body, _ := json.Marshal(env)
		req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("dispatch %d: status=%d", i, rec.Code)
		}
	}

	// Verify state revision reflects both actions.
	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/state", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	var state store.AppState
	if err := json.NewDecoder(rec.Body).Decode(&state); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if state.Revision != 2 {
		t.Fatalf("revision = %d, want 2", state.Revision)
	}
}

type blockingSSERecorder struct {
	header    http.Header
	first     chan struct{}
	flushed   chan struct{}
	unblocked chan struct{}
	once      sync.Once
	mu        sync.Mutex
	buf       strings.Builder
}

func newBlockingSSERecorder() *blockingSSERecorder {
	return &blockingSSERecorder{
		header:    http.Header{},
		first:     make(chan struct{}),
		flushed:   make(chan struct{}),
		unblocked: make(chan struct{}),
	}
}

func (r *blockingSSERecorder) Header() http.Header { return r.header }

func (r *blockingSSERecorder) WriteHeader(int) {}

func (r *blockingSSERecorder) Write(p []byte) (int, error) {
	r.once.Do(func() {
		close(r.first)
		<-r.unblocked
	})
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.Write(p)
}

func (r *blockingSSERecorder) Flush() {
	select {
	case <-r.flushed:
	default:
		close(r.flushed)
	}
}

func (r *blockingSSERecorder) unblock() { close(r.unblocked) }

func (r *blockingSSERecorder) body() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.String()
}

func (r *blockingSSERecorder) waitContains(needle string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if strings.Contains(r.body(), needle) {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func (r *blockingSSERecorder) waitFirstWrite(t *testing.T) {
	t.Helper()
	select {
	case <-r.first:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for first SSE write")
	}
}

func (r *blockingSSERecorder) waitFlushed(t *testing.T) {
	t.Helper()
	select {
	case <-r.flushed:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for stream flush")
	}
}

type actionTestEventLog struct {
	mu     sync.Mutex
	events []store.StoredEvent
}

func (l *actionTestEventLog) AppendAction(store.ActionEnvelope) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return nil
}

func (l *actionTestEventLog) AppendEvents(events []store.StoredEvent) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, events...)
	return nil
}

func (l *actionTestEventLog) Since(after store.StateRevision) ([]store.StoredEvent, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]store.StoredEvent, 0, len(l.events))
	for _, event := range l.events {
		if event.Revision > after {
			out = append(out, event)
		}
	}
	return out, nil
}

func readSSEData(t *testing.T, r io.Reader) string {
	t.Helper()
	lines := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(r)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "data: ") {
				lines <- strings.TrimPrefix(line, "data: ")
				return
			}
		}
		lines <- ""
	}()
	select {
	case line := <-lines:
		return line
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for SSE data")
		return ""
	}
}

func TestActionAPIErrorResponse(t *testing.T) {
	t.Parallel()

	// Verify structured error response format.
	handler := newActionTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/g0litellama/v1/actions", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", rec.Header().Get("Content-Type"))
	}

	var errResp ActionAPIError
	if err := json.NewDecoder(rec.Body).Decode(&errResp); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if errResp.Message == "" {
		t.Fatal("error message is empty")
	}
	if errResp.Code == "" {
		t.Fatal("error code is empty")
	}
}

func TestMaintenanceResetRequiresConfirmationAndClearsStateAndBackendConfig(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "runtime-config", "backends.json")
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		t.Fatalf("create config dir: %v", err)
	}
	if err := os.WriteFile(configPath, []byte(`{"version":1}`), 0o644); err != nil {
		t.Fatalf("write backend config: %v", err)
	}
	bus := store.NewCommandBus(store.AppState{
		Chat: store.ChatState{
			ActiveSessionID: "chat-1",
			Sessions: map[string]store.ChatSession{
				"chat-1": {ID: "chat-1", Source: store.SourceTUI},
			},
		},
		Settings: store.EffectiveSettings(store.AppState{}),
		Tasks: store.TaskState{Items: map[string]store.Task{
			"task-1": {ID: "task-1", Status: store.TaskRunning},
		}},
		UI: store.UIState{ActiveTab: "setup"},
	})
	if _, err := bus.Dispatch(context.Background(), store.ActionEnvelope{
		Type:    store.ActionTypeSelectTab,
		Source:  store.SourceAPI,
		Payload: store.MustPayload(store.SelectTabPayload{TabID: "chat"}),
	}); err != nil {
		t.Fatalf("dispatch setup action: %v", err)
	}
	handler := New(Options{
		CommandBus:        bus,
		BackendConfigPath: configPath,
		RunnerController:  staticRunnerController{},
		Maintenance: control.NewMaintenanceService(control.MaintenanceOptions{
			CommandBus:        bus,
			BackendConfigPath: configPath,
			RunnerController:  staticRunnerController{},
		}),
	}).Handler()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/maintenance/reset", strings.NewReader(`{"confirm":"wrong"}`))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad confirm status = %d, want %d: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	body := fmt.Sprintf(`{"confirm":%q}`, MaintenanceResetConfirmation)
	req = httptest.NewRequest(http.MethodPost, "/g0litellama/v1/maintenance/reset", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("reset status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if _, err := os.Stat(configPath); !os.IsNotExist(err) {
		t.Fatalf("backend config still exists or stat error: %v", err)
	}
	if state := bus.State(); state.Revision != 0 || len(state.Chat.Sessions) != 0 || len(state.Tasks.Items) != 0 || state.Settings.Version != 0 {
		t.Fatalf("state after reset = %#v", state)
	}
	if len(bus.Log()) != 0 {
		t.Fatalf("log length after reset = %d, want 0", len(bus.Log()))
	}
}

func TestMaintenanceResetBlocksActiveManagedRunners(t *testing.T) {
	bus := store.NewCommandBus(store.AppState{})
	runners := staticRunnerController{snapshot: RunnerSnapshotResponse{
		Runners: []RunnerSnapshot{{ID: "main", Launch: true, State: "running"}},
	}}
	handler := New(Options{
		CommandBus:       bus,
		RunnerController: runners,
		Maintenance: control.NewMaintenanceService(control.MaintenanceOptions{
			CommandBus:       bus,
			RunnerController: runners,
		}),
	}).Handler()

	rec := httptest.NewRecorder()
	body := fmt.Sprintf(`{"confirm":%q}`, MaintenanceResetConfirmation)
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/maintenance/reset", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
}

func managedModelFixture(t *testing.T, root string) (*catalog.Catalog, catalog.Entry) {
	t.Helper()
	const body = "model"
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(source.Close)
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	models := catalog.NewDefault(root, catalog.WithBaseURL(source.URL), catalog.WithEntrySHA256("gemma4-litert", digest))
	entry, err := models.Download(t.Context(), "gemma4-litert")
	if err != nil {
		t.Fatal(err)
	}
	return models, entry
}

func TestModelDeleteRouteRequiresConfirmationAndDeletesCatalogTargets(t *testing.T) {
	root := t.TempDir()
	modelCatalog, entry := managedModelFixture(t, root)
	readme := filepath.Join(root, "README.md")
	if err := os.WriteFile(readme, []byte("placeholder"), 0o644); err != nil {
		t.Fatalf("write readme: %v", err)
	}
	handler := New(Options{
		ModelCatalog:     modelCatalog,
		RunnerController: staticRunnerController{},
		Maintenance: control.NewMaintenanceService(control.MaintenanceOptions{
			ModelCatalog:     modelCatalog,
			RunnerController: staticRunnerController{},
		}),
	}).Handler()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/models/delete", strings.NewReader(`{"confirm":"wrong","ids":["gemma4-litert"]}`))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad confirm status = %d, want %d: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	body := fmt.Sprintf(`{"confirm":%q,"ids":["gemma4-litert"]}`, ModelDeleteConfirmation)
	req = httptest.NewRequest(http.MethodPost, "/g0litellama/v1/models/delete", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if _, err := os.Stat(entry.TargetPath); !os.IsNotExist(err) {
		t.Fatalf("model target still exists or stat error: %v", err)
	}
	if _, err := os.Stat(readme); err != nil {
		t.Fatalf("readme was not preserved: %v", err)
	}
}

func TestModelDeleteRouteValidatesAllIDsBeforeDeletingAnyTarget(t *testing.T) {
	root := t.TempDir()
	modelCatalog, entry := managedModelFixture(t, root)
	handler := New(Options{
		ModelCatalog:     modelCatalog,
		RunnerController: staticRunnerController{},
		Maintenance: control.NewMaintenanceService(control.MaintenanceOptions{
			ModelCatalog:     modelCatalog,
			RunnerController: staticRunnerController{},
		}),
	}).Handler()

	rec := httptest.NewRecorder()
	body := fmt.Sprintf(`{"confirm":%q,"ids":["gemma4-litert","missing-model"]}`, ModelDeleteConfirmation)
	req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/models/delete", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("delete status = %d, want %d: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	if _, err := os.Stat(entry.TargetPath); err != nil {
		t.Fatalf("valid model was deleted after later invalid id: %v", err)
	}
}

type staticRunnerController struct {
	snapshot RunnerSnapshotResponse
}

func (c staticRunnerController) Snapshot() RunnerSnapshotResponse {
	return c.snapshot
}

func (c staticRunnerController) CreateRunner(context.Context, RunnerSpec) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (c staticRunnerController) UpdateRunner(context.Context, string, RunnerPatch) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (c staticRunnerController) RouteRunner(context.Context, string, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (c staticRunnerController) StartRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (c staticRunnerController) StopRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (c staticRunnerController) RestartRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func (c staticRunnerController) CloseRunner(context.Context, string) (RunnerSnapshot, error) {
	return RunnerSnapshot{}, ErrRunnerNotFound
}

func catalogEntryByID(t *testing.T, modelCatalog *catalog.Catalog, id string) catalog.Entry {
	t.Helper()
	for _, entry := range modelCatalog.Entries() {
		if entry.ID == id {
			return entry
		}
	}
	t.Fatalf("catalog entry %q missing", id)
	return catalog.Entry{}
}
