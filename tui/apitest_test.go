package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"g0litellama/pkg/apiclient"
	"g0litellama/tui/apidata"
	"g0litellama/tui/clientstate"
)

// fakeCore is an httptest-backed fake g0litellama core implementing the API.md
// routes the TUI consumes. Tests drive the TUI exclusively through it — no
// in-process controllers or bus fixtures exist anymore (spec 088).
type fakeCore struct {
	t  *testing.T
	mu sync.Mutex

	runners  []apidata.RunnerSnapshot
	routes   map[string]string
	tasks    []clientstate.Task
	models   []apidata.CatalogEntry
	runtime  apidata.RuntimeStatus
	settings map[string]any

	chatSessions map[string]map[string]any
	chatActiveID string
	chatSeq      int

	discovery apidata.Discovery
	plan      map[string]any
	hardware  apidata.HardwareInventory
	readiness apidata.BackendReadinessReport
	installs  []apidata.RuntimeInstallCandidate
	recovery  []apidata.RecoveryCandidate

	// requests records "METHOD path" for every API call.
	requests []string
	// bodies records the last request body per "METHOD path".
	bodies map[string]string

	// stalled blackholes every request until release is closed.
	stalled bool
	release chan struct{}

	server *httptest.Server
}

func newFakeCore(t *testing.T) *fakeCore {
	t.Helper()
	f := &fakeCore{
		t:            t,
		routes:       map[string]string{},
		settings:     map[string]any{},
		chatSessions: map[string]map[string]any{},
		hardware: apidata.HardwareInventory{
			OS: "darwin", Architecture: "arm64",
			CPU: apidata.CPUInfo{Model: "Test CPU", LogicalCores: 8},
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/g0litellama/v1/", f.handle)
	f.server = httptest.NewServer(mux)
	t.Cleanup(func() {
		f.releaseAll()
		f.server.Close()
	})
	return f
}

func (f *fakeCore) record(r *http.Request) {
	key := r.Method + " " + r.URL.Path
	f.requests = append(f.requests, key)
	if r.Body != nil {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		if f.bodies == nil {
			f.bodies = map[string]string{}
		}
		f.bodies[key] = string(body)
	}
}

func (f *fakeCore) lastBody(key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bodies[key]
}

func (f *fakeCore) calls(prefix string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, req := range f.requests {
		if strings.HasPrefix(req, prefix) {
			out = append(out, req)
		}
	}
	return out
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (f *fakeCore) stateSnapshot() map[string]any {
	runnersJSON := make([]any, 0, len(f.runners))
	for _, r := range f.runners {
		b, _ := json.Marshal(r)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		runnersJSON = append(runnersJSON, m)
	}
	tasksJSON := map[string]any{}
	for _, task := range f.tasks {
		b, _ := json.Marshal(task)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		tasksJSON[task.ID] = m
	}
	modelsJSON := make([]any, 0, len(f.models))
	for _, entry := range f.models {
		modelsJSON = append(modelsJSON, map[string]any{"id": entry.ID, "status": string(entry.State)})
	}
	sessions := map[string]any{}
	for id, session := range f.chatSessions {
		sessions[id] = session
	}
	return map[string]any{
		"revision": float64(1),
		"runners":  map[string]any{"runners": runnersJSON, "routes": f.routes},
		"tasks":    map[string]any{"items": tasksJSON},
		"models":   map[string]any{"models": modelsJSON},
		"runtime":  map[string]any{"state": f.runtime.State, "modelId": f.runtime.ModelID},
		// The core nests UI settings under settings.ui; decodeSettings only
		// reads activeTab from there.
		"settings": map[string]any{"ui": f.settings},
		"chat":     map[string]any{"sessions": sessions, "activeSessionId": f.chatActiveID},
	}
}

func (f *fakeCore) newChatSession(label string, thinking bool) map[string]any {
	f.chatSeq++
	id := fmt.Sprintf("session-%d", f.chatSeq)
	session := map[string]any{
		"id": id, "revision": float64(1), "label": label, "source": "tui",
		"targetRole": "main", "stream": true, "thinking": thinking,
		"createdAt": fmt.Sprintf("2026-07-24T00:00:%02dZ", f.chatSeq),
		"updatedAt": fmt.Sprintf("2026-07-24T00:00:%02dZ", f.chatSeq),
	}
	f.chatSessions[id] = session
	f.chatActiveID = id
	return session
}

// stall makes every subsequent request hang until the test releases it,
// reproducing a blackholed core. Requests are recorded before hanging so tests
// can still observe that a call was attempted.
func (f *fakeCore) stall() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.release == nil {
		f.release = make(chan struct{})
	}
	f.stalled = true
}

func (f *fakeCore) releaseAll() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stalled = false
	if f.release != nil {
		select {
		case <-f.release:
		default:
			close(f.release)
		}
		f.release = nil
	}
}

func (f *fakeCore) requestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func (f *fakeCore) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.record(r)
	stalled, release := f.stalled, f.release
	f.mu.Unlock()
	if stalled {
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/g0litellama/v1")
	switch {
	case path == "/health":
		w.WriteHeader(http.StatusOK)
	case path == "/state":
		writeJSON(w, f.stateSnapshot())
	case path == "/hardware":
		writeJSON(w, f.hardware)
	case path == "/backend-readiness":
		writeJSON(w, f.readiness)
	case path == "/runtime-installs" && r.Method == http.MethodGet:
		writeJSON(w, map[string]any{"candidates": f.installs})
	case strings.HasPrefix(path, "/runtime-installs/") && r.Method == http.MethodPost:
		writeJSON(w, map[string]any{"actionId": "a1", "taskId": "t1"})
	case strings.HasPrefix(path, "/runtime-installs/") && r.Method == http.MethodDelete:
		writeJSON(w, map[string]any{"ok": true})
	case path == "/models" && r.Method == http.MethodGet:
		writeJSON(w, map[string]any{"models": f.models})
	case path == "/models/download":
		writeJSON(w, map[string]any{"actionId": "a2", "taskId": "t2"})
	case path == "/models/delete":
		writeJSON(w, map[string]any{"models": f.models})
	case path == "/maintenance/reset":
		writeJSON(w, map[string]any{"cleared": []string{"state"}})
	case path == "/backend-probes":
		writeJSON(w, map[string]any{"actionId": "a3", "taskId": "t3"})
	case path == "/backend-overrides":
		writeJSON(w, map[string]any{"override": "disabled", "revision": 2})
	case path == "/host-configuration" && r.Method == http.MethodGet:
		writeJSON(w, map[string]any{
			"applicationHome": map[string]any{"current": "/tmp/apphome", "source": "default"},
			"modelFolder":     map[string]any{"current": "/tmp/apphome/models", "source": "application home"},
			"backendConfig":   map[string]any{"path": "/tmp/apphome/runtime-config/backends.json", "source": "application home"},
		})
	case path == "/host-configuration" && r.Method == http.MethodPatch:
		writeJSON(w, map[string]any{"ok": true})
	case path == "/launch/discovery":
		writeJSON(w, map[string]any{"discovery": f.discovery})
	case path == "/launch/plans":
		writeJSON(w, map[string]any{"plan": f.plan})
	case path == "/launches":
		writeJSON(w, map[string]any{"runnerId": "LR-M-1"})
	case path == "/launch/profiles" && r.Method == http.MethodPost:
		var profile map[string]any
		_ = json.NewDecoder(r.Body).Decode(&profile)
		writeJSON(w, map[string]any{"profile": profile})
	case path == "/launch/profiles/reset":
		w.WriteHeader(http.StatusNoContent)
	case path == "/launch/recovery" && r.Method == http.MethodGet:
		writeJSON(w, map[string]any{"candidates": f.recovery})
	case strings.HasPrefix(path, "/launch/recovery/"):
		writeJSON(w, map[string]any{"released": true})
	case path == "/chat/sessions" && r.Method == http.MethodGet:
		sessions := map[string]any{}
		for id, session := range f.chatSessions {
			sessions[id] = session
		}
		writeJSON(w, map[string]any{"sessions": sessions, "activeSessionId": f.chatActiveID})
	case path == "/chat/sessions" && r.Method == http.MethodPost:
		var body struct {
			Label    string `json:"label"`
			Thinking bool   `json:"thinking"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		session := f.newChatSession(body.Label, body.Thinking)
		writeJSON(w, map[string]any{"session": session})
	case strings.HasPrefix(path, "/chat/sessions/") && r.Method == http.MethodGet:
		id := strings.TrimPrefix(path, "/chat/sessions/")
		session, ok := f.chatSessions[id]
		if !ok {
			http.Error(w, `{"error":{"code":"not_found"}}`, http.StatusNotFound)
			return
		}
		writeJSON(w, session)
	case strings.HasSuffix(path, "/select") && strings.HasPrefix(path, "/chat/sessions/"):
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/chat/sessions/"), "/select")
		if _, ok := f.chatSessions[id]; !ok {
			http.Error(w, `{"error":{"code":"not_found"}}`, http.StatusNotFound)
			return
		}
		f.chatActiveID = id
		writeJSON(w, map[string]any{"ok": true})
	case strings.HasPrefix(path, "/chat/sessions/") && r.Method == http.MethodPatch:
		id := strings.TrimPrefix(path, "/chat/sessions/")
		session, ok := f.chatSessions[id]
		if !ok {
			http.Error(w, `{"error":{"code":"not_found"}}`, http.StatusNotFound)
			return
		}
		var patch map[string]any
		_ = json.NewDecoder(r.Body).Decode(&patch)
		for key, value := range patch {
			if key == "expectedRevision" {
				continue
			}
			session[key] = value
		}
		session["revision"] = session["revision"].(float64) + 1
		writeJSON(w, map[string]any{"session": session})
	case strings.HasPrefix(path, "/chat/sessions/") && r.Method == http.MethodDelete:
		id := strings.TrimPrefix(path, "/chat/sessions/")
		delete(f.chatSessions, id)
		if f.chatActiveID == id {
			f.chatActiveID = ""
			for other := range f.chatSessions {
				f.chatActiveID = other
				break
			}
		}
		writeJSON(w, map[string]any{"ok": true})
	case path == "/actions":
		var envelope struct {
			Type    string         `json:"type"`
			Payload map[string]any `json:"payload"`
		}
		_ = json.NewDecoder(r.Body).Decode(&envelope)
		if envelope.Type == "ui:select-tab" {
			if tab, ok := envelope.Payload["tab_id"].(string); ok {
				f.settings["activeTab"] = tab
			}
		}
		writeJSON(w, map[string]any{"actionId": "a9", "revision": 2})
	case path == "/runners" && r.Method == http.MethodPost:
		var spec map[string]any
		_ = json.NewDecoder(r.Body).Decode(&spec)
		id, _ := spec["id"].(string)
		writeJSON(w, map[string]any{"runner": map[string]any{"id": id, "state": "running", "health": "ok", "restartPolicy": "never"}})
	case strings.HasPrefix(path, "/runners/") && strings.HasSuffix(path, "/route"):
		writeJSON(w, map[string]any{"runner": map[string]any{"id": strings.Split(path, "/")[2], "state": "running", "health": "ok", "restartPolicy": "never"}})
	case strings.HasPrefix(path, "/runners/") && r.Method == http.MethodPatch:
		writeJSON(w, map[string]any{"runner": map[string]any{"id": strings.Split(path, "/")[2], "state": "running", "health": "ok", "restartPolicy": "never"}})
	case strings.HasPrefix(path, "/runners/") && r.Method == http.MethodPost:
		writeJSON(w, map[string]any{"runner": map[string]any{"id": strings.Split(path, "/")[2], "state": "running", "health": "ok", "restartPolicy": "never"}})
	case path == "/benchmarks" && r.Method == http.MethodPost:
		writeJSON(w, map[string]any{"taskId": "bench-1", "actionId": "a4"})
	case strings.HasPrefix(path, "/benchmarks/"):
		writeJSON(w, map[string]any{
			"task":   map[string]any{"id": strings.TrimPrefix(path, "/benchmarks/"), "status": "completed"},
			"result": map[string]any{"runnerId": "LM-E-1", "role": "embedding", "throughput": 12.5, "throughputUnit": "docs/s"},
		})
	case strings.HasSuffix(path, "/cancel") && strings.HasPrefix(path, "/tasks/"):
		writeJSON(w, map[string]any{"ok": true})
	default:
		http.Error(w, `{"error":{"code":"not_found","message":"`+path+`"}}`, http.StatusNotFound)
	}
}

// newTestModel builds a Model connected to the fake core over real HTTP:
// apiclient + clientstate mirror, exactly like the shipped binary wires them.
func newTestModel(t *testing.T, core *fakeCore) Model {
	t.Helper()
	client, err := apiclient.NewClient(apiclient.ClientOptions{BaseOrigin: core.server.URL})
	if err != nil {
		t.Fatalf("create api client: %v", err)
	}
	mirror, err := clientstate.NewMirror(context.Background(), clientstate.MirrorOptions{BaseOrigin: core.server.URL})
	if err != nil {
		t.Fatalf("create mirror: %v", err)
	}
	return NewModel(ModelOptions{
		APIClient:         client,
		Mirror:            mirror,
		ChatEndpoint:      core.server.URL + "/v1/chat/completions",
		ConnectionBaseURL: core.server.URL,
	})
}

// settleAsync runs the background commands a user action queued and folds the
// resulting messages back in, standing in for the Bubble Tea runtime. Actions
// no longer perform their network call inside Update, so tests that assert on
// server effects must settle first.
func settleAsync(t *testing.T, model Model) Model {
	t.Helper()
	for round := 0; round < 8; round++ {
		queued := (&model).takeQueuedCmds()
		if len(queued) == 0 {
			return model
		}
		for _, cmd := range queued {
			msg := cmd()
			if msg == nil {
				continue
			}
			next, _ := model.update(msg)
			model = next.(Model)
		}
	}
	t.Fatal("queued background commands never settled")
	return model
}

// refreshModel re-fetches mirror + HTTP data, like a tick.
func refreshModel(t *testing.T, m Model) Model {
	t.Helper()
	(&m).refresh()
	return m
}
