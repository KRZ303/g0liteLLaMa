package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/account"
	"g0litellama/internal/catalog"
	"g0litellama/internal/proxy"
	"g0litellama/internal/store"
)

const decisionTestPayload = `"state":{"ticket":"I was charged twice","id":9007199254740993},"questions":{"billing":{"type":"noul","instructions":"Is this a billing issue?"}}`
const decisionTestResult = `{"answers":{"billing":{"type":"noul","noul":0.9}},"usage":{"input_tokens":12,"output_tokens":0}}`

func assertOptionalJuliaModel(t *testing.T, models []catalog.Entry) {
	t.Helper()
	for _, model := range models {
		if model.ID == "julia-1-gguf" {
			if model.Role != "decision" || model.Required {
				t.Fatalf("Julia catalog entry = %+v, want optional Decision model", model)
			}
			return
		}
	}
	t.Fatal("Julia model is missing from the catalog")
}

func TestDecisionEndpointsSelectAndDiscoverRunners(t *testing.T) {
	received := make(chan string, 8)
	primary := decisionTestUpstream(t, received, "primary")
	second := decisionTestUpstream(t, received, "alternate")
	selected := decisionTestRunner("decision-1", "julia", primary.URL)
	alternate := decisionTestRunner("decision-2", "other", second.URL)
	alternate.Capabilities["input:image"] = "true"
	stopped := decisionTestRunner("decision-stopped", "offline", second.URL)
	stopped.State = "stopped"
	noCapability := decisionTestRunner("decision-broken", "broken", second.URL)
	noCapability.Capabilities = nil
	chat := decisionTestRunner("chat-1", "chat", primary.URL)
	chat.Role = "main"

	routes := map[string]string{"main": chat.ID, "decision": selected.ID}
	server := newDecisionTestServer(t, RunnerSnapshotResponse{
		Runners: []RunnerSnapshot{chat, selected, alternate, stopped, noCapability}, Routes: routes,
	})
	handler := server.Handler()
	for _, test := range []struct {
		name   string
		path   string
		model  string
		status int
		code   string
	}{
		{name: "default", path: "/v1/systemone", status: 200},
		{name: "explicit alternate", path: "/v1/systemone", model: "other", status: 200},
		{name: "unknown", path: "/v1/systemone", model: "chat", status: 404, code: "model_not_found"},
		{name: "exact lookup", path: "/v1/systemone", model: "Other", status: 404, code: "model_not_found"},
		{name: "stopped", path: "/v1/systemone", model: "offline", status: 503, code: "runner_unavailable"},
		{name: "missing capability", path: "/v1/systemone", model: "broken", status: 503, code: "runner_unavailable"},
		{name: "exact alternate", path: "/g0litellama/v1/runners/decision-2/systemone", model: "other", status: 200},
		{name: "native mismatch", path: "/g0litellama/v1/runners/decision-2/systemone", model: "julia", status: 409, code: "model_mismatch"},
		{name: "native missing runner", path: "/g0litellama/v1/runners/missing/systemone", status: 404, code: "runner_not_found"},
		{name: "native chat role", path: "/g0litellama/v1/runners/chat-1/systemone", status: 409, code: "runner_incompatible"},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := sendDecisionTestRequest(handler, test.path, decisionTestBody(test.model))
			if result.Code != test.status || (test.code != "" && !strings.Contains(result.Body.String(), `"code":"`+test.code+`"`)) {
				t.Fatalf("response = %d %s; want %d %q", result.Code, result.Body.String(), test.status, test.code)
			}
			if result.Code == http.StatusOK && result.Body.String() != decisionTestResult {
				t.Fatalf("decision response changed: %s", result.Body.String())
			}
		})
	}
	want := []string{
		"primary:" + decisionTestBody(""),
		"alternate:" + decisionTestBody("other"),
		"alternate:" + decisionTestBody("other"),
	}
	if len(received) != len(want) {
		t.Fatalf("received %d upstream requests; want %d", len(received), len(want))
	}
	for _, expected := range want {
		if actual := <-received; actual != expected {
			t.Fatalf("request = %q; want %q", actual, expected)
		}
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	var models openAIModelsResponse
	if err := json.Unmarshal(response.Body.Bytes(), &models); err != nil || len(models.Data) != 3 {
		t.Fatalf("model list = %d %s", response.Code, response.Body.String())
	}
	if models.Data[0].ID != "chat" || models.Data[0].Architecture != nil {
		t.Fatalf("legacy record changed: %+v", models.Data[0])
	}
	if record := models.Data[2]; record.ID != "other" || record.Architecture == nil || strings.Join(record.Architecture.InputModalities, ",") != "text,image" ||
		strings.Join(record.Architecture.OutputModalities, ",") != "decisions" {
		t.Fatalf("decision record = %+v", record)
	}
	if routes["main"] != chat.ID || routes["decision"] != selected.ID {
		t.Fatalf("route selection changed: %#v", routes)
	}
}

func TestDecisionDefaultDoesNotFallBackAndDuplicateModelIsNotDiscovered(t *testing.T) {
	first := decisionTestRunner("first", "duplicate", "http://127.0.0.1:1")
	second := decisionTestRunner("second", "duplicate", "http://127.0.0.1:2")
	server := newDecisionTestServer(t, RunnerSnapshotResponse{
		Runners: []RunnerSnapshot{first, second}, Routes: map[string]string{"main": first.ID},
	})
	handler := server.Handler()
	for _, test := range []struct {
		model  string
		status int
		code   string
	}{
		{model: "duplicate", status: 409, code: "model_ambiguous"},
		{status: 503, code: "runner_unavailable"},
	} {
		response := sendDecisionTestRequest(handler, "/v1/systemone", decisionTestBody(test.model))
		if response.Code != test.status || !strings.Contains(response.Body.String(), `"code":"`+test.code+`"`) {
			t.Fatalf("response = %d %s", response.Code, response.Body.String())
		}
	}
	// A legacy model row with the same ID keeps its existing shape.
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	var models openAIModelsResponse
	if err := json.Unmarshal(response.Body.Bytes(), &models); err != nil || len(models.Data) != 1 || models.Data[0].Architecture != nil {
		t.Fatalf("model list = %d %s", response.Code, response.Body.String())
	}
}

func TestDecisionAuthAndWebSocketUseSameRunnerRules(t *testing.T) {
	upstream := decisionTestUpstream(t, make(chan string, 8), "primary")
	runner := decisionTestRunner("decision-1", "julia", upstream.URL)
	upstreamProxy, err := proxy.New(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	accounts := account.NewStore(t.TempDir())
	password := testPassword(t)
	if err := accounts.SetPassword(accountTestUser, password); err != nil {
		t.Fatal(err)
	}
	record, err := accounts.Load()
	if err != nil {
		t.Fatal(err)
	}
	server := New(Options{Account: accounts, Proxy: upstreamProxy, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{
		Runners: []RunnerSnapshot{runner}, Routes: map[string]string{"decision": runner.ID},
	}}})
	t.Cleanup(server.Close)
	handler := server.Handler()
	cookie := testLogin(t, handler, password)
	var got []int
	for _, test := range []struct {
		path   string
		key    string
		cookie *http.Cookie
	}{
		{path: "/v1/systemone"},
		{path: "/v1/systemone", key: record.APIKey},
		{path: "/g0litellama/v1/runners/decision-1/systemone", key: record.APIKey},
		{path: "/g0litellama/v1/runners/decision-1/systemone", cookie: cookie},
	} {
		req := httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(decisionTestBody("")))
		req.Header.Set("Content-Type", "application/json")
		if test.key != "" {
			req.Header.Set("Authorization", "Bearer "+test.key)
		}
		if test.cookie != nil {
			req.AddCookie(test.cookie)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		got = append(got, rec.Code)
	}
	if len(got) != 4 || got[0] != 401 || got[1] != 200 || got[2] != 401 || got[3] != 200 {
		t.Fatalf("auth statuses = %v", got)
	}
	httpServer := httptest.NewServer(handler)
	defer httpServer.Close()
	client := dialTestWebSocketWithOriginAndCookie(t, httpServer.URL, "/g0litellama/v1/ws", "", cookie.Name+"="+cookie.Value)
	defer client.Close()
	for index, test := range []struct {
		path   string
		model  string
		status int
	}{
		{path: "/v1/systemone", model: "missing", status: 404},
		{path: "/v1/systemone/", model: "missing", status: 404},
		{path: "/v1/systemone", model: "julia", status: 200},
		{path: "/g0litellama/v1/runners/decision-1/systemone", model: "julia", status: 200},
	} {
		id := fmt.Sprintf("decision-%d", index)
		client.WriteJSON(t, map[string]any{
			"type": "api.request", "id": id, "method": "POST", "path": test.path,
			"headers":    map[string]string{"content-type": "application/json"},
			"bodyBase64": base64.StdEncoding.EncodeToString([]byte(decisionTestBody(test.model))),
		})
		response := readAPIResponse(t, client, id)
		if response.status != test.status {
			t.Fatalf("WS %s: response = %d %s", test.path, response.status, response.body)
		}
	}
}

func TestDecisionUpstreamErrorsAreBoundedAndStructured(t *testing.T) {
	for _, test := range []struct {
		name     string
		upstream int
		body     string
		want     int
		code     string
	}{
		{name: "request rejected", upstream: 400, body: "local diagnostic", want: 400, code: "bad_request"},
		{name: "redirect", upstream: 307, want: 502, code: "runner_upstream_error"},
		{name: "failure", upstream: 500, body: "local diagnostic", want: 502, code: "runner_upstream_error"},
		{name: "invalid shape", upstream: 200, body: `{"error":"local diagnostic"}`, want: 502, code: "runner_upstream_error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if test.upstream == 307 {
					w.Header().Set("Location", "http://unreachable.invalid/")
				}
				w.WriteHeader(test.upstream)
				_, _ = io.WriteString(w, test.body)
			}))
			defer upstream.Close()
			runner := decisionTestRunner("decision", "julia", upstream.URL)
			server := newDecisionTestServer(t, RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}, Routes: map[string]string{"decision": runner.ID}})
			h := server.Handler()

			result := sendDecisionTestRequest(h, "/v1/systemone", decisionTestBody(""))
			var public openAIErrorResponse
			if err := json.Unmarshal(result.Body.Bytes(), &public); err != nil || result.Code != test.want || public.Error.Code != test.code ||
				strings.Contains(result.Body.String(), "local diagnostic") || result.Header().Get("Location") != "" {
				t.Fatalf("public error = %d %s", result.Code, result.Body.String())
			}
			result = sendDecisionTestRequest(h, "/g0litellama/v1/runners/decision/systemone", decisionTestBody(""))
			var exact ActionAPIError
			if err := json.Unmarshal(result.Body.Bytes(), &exact); err != nil || result.Code != test.want || exact.Code != test.code {
				t.Fatalf("concrete error = %d %s", result.Code, result.Body.String())
			}
		})
	}
}

func TestDecisionCancellationReachesUpstream(t *testing.T) {
	started, cancelled := make(chan struct{}), make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		<-r.Context().Done()
		close(cancelled)
	}))
	defer upstream.Close()
	runner := decisionTestRunner("decision", "julia", upstream.URL)
	server := newDecisionTestServer(t, RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}, Routes: map[string]string{"decision": runner.ID}})
	h := server.Handler()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := httptest.NewRequest(http.MethodPost, "/v1/systemone", strings.NewReader(decisionTestBody(""))).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	done := make(chan struct{})
	go func() {
		h.ServeHTTP(httptest.NewRecorder(), req)
		close(done)
	}()
	for _, event := range []<-chan struct{}{started, cancelled, done} {
		select {
		case <-event:
		case <-time.After(3 * time.Second):
			t.Fatal("decision request did not start or cancel")
		}
		cancel()
	}
}

func TestDecisionRequestEnvelopeAndBodyLimit(t *testing.T) {
	handler := newDecisionTestServer(t, RunnerSnapshotResponse{}).Handler()
	for _, test := range []struct {
		method      string
		contentType string
		body        string
		status      int
	}{
		{method: "GET", status: 405},
		{method: "POST", contentType: "text/plain", status: 415},
		{method: "POST", contentType: "application/json", body: `null`, status: 400},
		{method: "POST", contentType: "application/json", body: `{"model":null,` + decisionTestPayload + `}`, status: 400},
		{method: "POST", contentType: "application/json", body: `{"stream":true,` + decisionTestPayload + `}`, status: 400},
		{method: "POST", contentType: "application/json", body: strings.Repeat(" ", maxDecisionRequestBytes+1), status: 413},
	} {
		req := httptest.NewRequest(test.method, "/v1/systemone", strings.NewReader(test.body))
		req.Header.Set("Content-Type", test.contentType)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != test.status {
			t.Fatalf("status = %d %s; want %d", rec.Code, rec.Body.String(), test.status)
		}
	}
}

func decisionTestBody(model string) string {
	if model == "" {
		return "{" + decisionTestPayload + "}"
	}
	encoded, _ := json.Marshal(model)
	return `{"model":` + string(encoded) + "," + decisionTestPayload + "}"
}

func sendDecisionTestRequest(handler http.Handler, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func decisionTestRunner(id, model, upstream string) RunnerSnapshot {
	return RunnerSnapshot{ID: id, Runtime: "llamacpp", Role: "decision", ModelID: model, Upstream: upstream, Launch: true,
		State: "running", Health: "healthy", Capabilities: map[string]string{"decisions": "true", "input:text": "true"}}
}

func newDecisionTestServer(t *testing.T, snapshot RunnerSnapshotResponse) *Server {
	t.Helper()
	upstreamProxy, err := proxy.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	server := New(Options{Proxy: upstreamProxy, RunnerController: staticRunnerController{snapshot: snapshot}})
	t.Cleanup(server.Close)
	return server
}

func decisionTestUpstream(t *testing.T, received chan<- string, name string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, header := range []string{"Authorization", "Cookie", "Proxy-Authorization"} {
			if r.Header.Get(header) != "" {
				t.Errorf("gateway leaked upstream credential header %s", header)
			}
		}
		if r.Method != "POST" || r.URL.RequestURI() != "/v1/systemone" {
			t.Errorf("unexpected upstream request %s %s", r.Method, r.URL.RequestURI())
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read upstream request: %v", err)
		}
		received <- name + ":" + string(bytes.TrimSpace(body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, decisionTestResult)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestDecisionRegistryRejectsUnsupportedRunnersBeforeMutation(t *testing.T) {
	for _, definition := range []store.RunnerDefinition{
		{ID: "external", Role: "decision", Runtime: "llamacpp", Backend: "cpu", Port: 9486},
		{ID: "litert", Role: "decision", Runtime: "litert", Backend: "cpu", Port: 9486, Launch: true},
	} {
		t.Run(definition.ID, func(t *testing.T) {
			bus := store.NewCommandBus(store.AppState{})
			server := New(Options{CommandBus: bus})
			t.Cleanup(server.Close)
			body := store.MustPayload(store.ActionEnvelope{Type: store.ActionTypeRunnerRegistrySet, Source: store.SourceAPI,
				Payload: store.MustPayload(store.RunnerRegistrySetPayload{Registry: store.RunnerRegistry{
					Version: store.RunnerRegistryVersion, Runners: []store.RunnerDefinition{definition},
				}}),
			})
			req := httptest.NewRequest(http.MethodPost, "/g0litellama/v1/actions", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			server.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "registry decision runners require managed llama.cpp") {
				t.Fatalf("registry rejection = %d %s", rec.Code, rec.Body.String())
			}
			if bus.State().Revision != 0 {
				t.Fatal("invalid decision registry action changed state")
			}
		})
	}
}
