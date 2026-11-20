package appboot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/account"
	"g0litellama/internal/server"
	"g0litellama/internal/serviceconfig"
	"g0litellama/internal/store"
	"g0litellama/internal/supervisor"
)

const (
	serviceAPI          = "/g0litellama/v1"
	serviceFixtureValue = "G0LITELLAMA_SERVICE_TEST_VALUE"
)

func TestHeadlessServiceBootsExactRunnersAndKeepsSelectedRoute(t *testing.T) {
	root := isolatedBootRoot(t)
	t.Setenv(serviceFixtureValue, "parent")
	fixture := newServiceBootFixture(t, 3)
	qwen, gemma, experimental := fixture.config.Runners[0], fixture.config.Runners[1], fixture.config.Runners[2]
	qwen.ModelID, qwen.Autostart = "qwen3-embedding-q8-mungert", true
	qwen.Args = []string{"--embedding", "--pooling", "last", "-c", "8448", "-b", "512", "--fixture-label", " two words ", ""}
	qwen.Env = map[string]string{serviceFixtureValue: " first only "}
	gemma.ModelID, gemma.Args = "embeddinggemma2-gguf", []string{"--embedding", "--pooling", "mean"}
	experimental.ModelPath, experimental.Autostart = "missing.gguf", true
	fixture.config.Runners = []serviceconfig.Runner{qwen, gemma, experimental}
	fixture.config.Routes = map[supervisor.Role]string{supervisor.RoleEmbedding: qwen.ID}
	fixture.write(t)

	core, stop := bootServiceFixture(t, root, fixture.path)
	snapshot := core.waitReady(t, qwen.ID)
	if len(snapshot.Runners) != 3 || snapshot.SelectedRoutes["embedding"] != qwen.ID || snapshot.Routes["embedding"] != qwen.ID {
		t.Fatalf("fresh registry = %#v", snapshot)
	}
	core.assertEmbeddingStatus(t, "available", qwen.ID, qwen.ID)
	if runner := snapshot.runner(gemma.ID); runner.State != "created" || runner.PID != 0 {
		t.Fatalf("manual runner started automatically: %#v", runner)
	}
	if runner := snapshot.runner(experimental.ID); runner.State != "unavailable" || !strings.Contains(runner.LastError, "missing.gguf") {
		t.Fatalf("missing artifact was not retained with a diagnostic: %#v", runner)
	}
	globalPath := "/v1/embeddings"
	keyOnly := *core
	keyOnly.client = &http.Client{Timeout: 3 * time.Second}
	defer keyOnly.client.CloseIdleConnections()
	reply := keyOnly.embed(t, globalPath, core.inferenceKey)
	checkServiceChild(t, reply, qwen, fixture.directory, qwen.Env[serviceFixtureValue])
	if reply.PID != snapshot.runner(qwen.ID).PID {
		t.Fatalf("routed process PID = %d, want %d", reply.PID, snapshot.runner(qwen.ID).PID)
	}
	keyOnly.call(t, http.MethodGet, serviceAPI+"/runners", nil, core.inferenceKey, http.StatusUnauthorized)

	core.call(t, http.MethodPost, serviceAPI+"/runners/"+gemma.ID+"/start", nil, "", http.StatusOK)
	core.waitReady(t, gemma.ID)
	reply = core.embed(t, serviceAPI+"/runners/"+gemma.ID+"/embeddings", "")
	checkServiceChild(t, reply, gemma, fixture.directory, "parent")
	if global := keyOnly.embed(t, globalPath, core.inferenceKey); global.Model != qwen.ModelID {
		t.Fatalf("starting a sibling changed the global route: %#v", global)
	}
	core.call(t, http.MethodPost, serviceAPI+"/runners/"+qwen.ID+"/restart", nil, "", http.StatusOK)
	core.waitReady(t, qwen.ID)
	restarted := keyOnly.embed(t, globalPath, core.inferenceKey)
	checkServiceChild(t, restarted, qwen, fixture.directory, qwen.Env[serviceFixtureValue])
	if restarted.PID == snapshot.runner(qwen.ID).PID {
		t.Fatalf("explicit restart kept the original child PID %d", restarted.PID)
	}

	embeddingRole := map[string]string{"role": "embedding"}
	core.call(t, http.MethodPost, serviceAPI+"/runners/"+experimental.ID+"/route", embeddingRole, "", http.StatusOK)
	core.assertEmbeddingStatus(t, "unavailable", experimental.ID, "")
	keyOnly.call(t, http.MethodGet, serviceAPI+"/health", nil, "", http.StatusOK)
	keyOnly.call(t, http.MethodPost, globalPath, map[string]string{"input": "plain text"}, core.inferenceKey, http.StatusNotImplemented)

	core.call(t, http.MethodPost, serviceAPI+"/runners/"+gemma.ID+"/route", embeddingRole, "", http.StatusOK)
	if reply := keyOnly.embed(t, globalPath, core.inferenceKey); reply.Model != gemma.ModelID {
		t.Fatalf("explicit route did not reach the second runner: %#v", reply)
	}
	stop()

	for range 2 {
		core, stop = bootServiceFixture(t, root, fixture.path)
		keyOnly.origin = core.origin
		snapshot = core.waitReady(t, qwen.ID)
		if len(snapshot.Runners) != 3 || snapshot.SelectedRoutes["embedding"] != gemma.ID ||
			snapshot.Routes["embedding"] != "" || snapshot.runner(gemma.ID).State != "created" {
			t.Fatalf("persisted selection or autostart changed on reboot: %#v", snapshot)
		}
		core.assertEmbeddingStatus(t, "unavailable", gemma.ID, "")
		keyOnly.call(t, http.MethodPost, globalPath, map[string]string{"input": "plain text"}, core.inferenceKey, http.StatusNotImplemented)
		checkServiceChild(t, core.embed(t, serviceAPI+"/runners/"+qwen.ID+"/embeddings", ""), qwen, fixture.directory, qwen.Env[serviceFixtureValue])
		stop()
	}
}

func TestHeadlessServiceAdoptsEditsAndRemovesDeclaredRunner(t *testing.T) {
	root := isolatedBootRoot(t)
	fixture := newServiceBootFixture(t, 1)
	declared := fixture.config.Runners[0]
	declared.ModelID, declared.RestartPolicy = "declared-model", supervisor.RestartOnFailure
	declared.Projector = "projector.gguf"
	writeServiceFixtureFile(t, filepath.Join(fixture.directory, declared.Projector), []byte("fixture projector"), 0600)
	fixture.config.Runners = []serviceconfig.Runner{}
	fixture.write(t)

	core, stop := bootServiceFixture(t, root, fixture.path)
	for _, id := range []string{declared.ID, "unrelated"} {
		core.call(t, http.MethodPost, serviceAPI+"/runners", map[string]any{
			"id": id, "role": "embedding", "runtime": "llamacpp", "backend": "cpu",
			"modelId": "ordinary-model", "launch": false, "upstream": "http://127.0.0.1:1",
		}, "", http.StatusCreated)
	}
	stop()
	fixture.config.Runners = []serviceconfig.Runner{declared}
	fixture.config.Routes = map[supervisor.Role]string{supervisor.RoleEmbedding: declared.ID}
	fixture.config.Settings = json.RawMessage(`{"chatDefaults":{"targetRole":"embedding","stream":false},"wizardProfiles":[]}`)
	fixture.write(t)

	for range 2 {
		core, stop = bootServiceFixture(t, root, fixture.path)
		assertServiceAdoption(t, core.snapshot(t), fixture.path, declared)
		stop()
	}

	core, stop = bootServiceFixture(t, root, fixture.path)
	fileRoute := serviceAPI + "/runners/" + declared.ID + "/file-definition"
	var locked server.FileRunnerDefinition
	decodeServiceFixture(t, core.call(t, http.MethodGet, fileRoute, nil, "", http.StatusOK), &locked)
	if locked.Path != fixture.path || locked.Revision != "" || len(locked.Definition) == 0 {
		t.Fatalf("locked read = %#v", locked)
	}
	proposed := declared
	proposed.ModelID = "saved-model"
	core.call(t, http.MethodPut, fileRoute, map[string]any{"definition": proposed}, "", http.StatusBadRequest)
	if body := core.call(t, http.MethodPatch, serviceAPI+"/runners/"+declared.ID, map[string]string{"modelId": "bypass"}, "", http.StatusBadRequest); !bytes.Contains(body, []byte("locked")) {
		t.Fatalf("ordinary patch did not explain the lock: %s", body)
	}
	core.call(t, http.MethodPost, serviceAPI+"/actions", store.ActionEnvelope{
		Type: store.ActionTypeRunnerRegistrySet,
		Payload: store.MustPayload(store.RunnerRegistrySetPayload{Registry: store.RunnerRegistry{
			Version: store.RunnerRegistryVersion,
		}}),
	}, "", http.StatusConflict)

	initial, err := os.ReadFile(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	unlock := func() string {
		t.Helper()
		var edit server.FileRunnerDefinition
		decodeServiceFixture(t, core.call(t, http.MethodPost, fileRoute, nil, "", http.StatusOK), &edit)
		if len(edit.Revision) != 64 {
			t.Fatalf("unlock response did not include a revision: %#v", edit)
		}
		return edit.Revision
	}
	save := func(revision string, status int) []byte {
		t.Helper()
		return core.call(t, http.MethodPut, fileRoute, map[string]any{"revision": revision, "definition": proposed}, "", status)
	}
	staleRevision := unlock()
	assertServiceFixtureBytes(t, fixture.path, initial)
	externallyEdited := append(bytes.Clone(initial), '\n')
	writeServiceFixtureFile(t, fixture.path, externallyEdited, 0640)
	if body := save(staleRevision, http.StatusConflict); !bytes.Contains(body, []byte("service_file_conflict")) {
		t.Fatalf("stale save response = %s", body)
	}
	assertServiceFixtureBytes(t, fixture.path, externallyEdited)
	assertServiceAdoption(t, core.snapshot(t), fixture.path, declared)

	if err := os.Chmod(fixture.path, 0440); err != nil {
		t.Fatal(err)
	}
	if body := save(unlock(), http.StatusInternalServerError); !bytes.Contains(body, []byte("read-only")) {
		t.Fatalf("read-only save response = %s", body)
	}
	assertServiceFixtureBytes(t, fixture.path, externallyEdited)
	assertServiceAdoption(t, core.snapshot(t), fixture.path, declared)
	if err := os.Chmod(fixture.path, 0640); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	revision := unlock()
	save(revision, http.StatusOK)
	save(revision, http.StatusConflict)
	after, err := os.Stat(fixture.path)
	if err != nil {
		t.Fatal(err)
	}
	if after.Mode().Perm() != 0640 || os.SameFile(before, after) {
		t.Fatalf("save did not atomically replace the file with its permissions: %v", after.Mode())
	}
	expectedFile := bytes.Replace(externallyEdited, []byte(declared.ModelID), []byte(proposed.ModelID), 1)
	assertServiceFixtureBytes(t, fixture.path, expectedFile)
	assertServiceAdoption(t, core.snapshot(t), fixture.path, proposed)

	unchanged := unlock()
	save(unchanged, http.StatusOK)
	assertServiceFixtureBytes(t, fixture.path, expectedFile)
	if body := save(unchanged, http.StatusConflict); !bytes.Contains(body, []byte("service_file_locked")) {
		t.Fatalf("replayed byte-identical save response = %s", body)
	}

	assertServiceSettingsRole(t, core, "embedding")
	core.call(t, http.MethodPatch, serviceAPI+"/settings", map[string]any{"chatDefaults": map[string]string{"targetRole": "reranking"}}, "", http.StatusOK)
	stop()

	core, stop = bootServiceFixture(t, root, fixture.path)
	assertServiceAdoption(t, core.snapshot(t), fixture.path, proposed)
	assertServiceSettingsRole(t, core, "reranking")
	stop()

	freshRoot := t.TempDir()
	createBootAccount(t, freshRoot)
	t.Setenv("G0LITELLAMA_DB_PATH", filepath.Join(freshRoot, "g0litellama.db"))
	core, stop = bootServiceFixture(t, freshRoot, fixture.path)
	if snapshot := core.snapshot(t); len(snapshot.Runners) != 1 || snapshot.runner(declared.ID).ModelID != proposed.ModelID {
		t.Fatalf("fresh database did not read the saved file definition: %#v", snapshot)
	}
	assertServiceSettingsRole(t, core, "embedding")
	stop()

	t.Setenv("G0LITELLAMA_DB_PATH", filepath.Join(root, "g0litellama.db"))
	fixture.config.Runners = []serviceconfig.Runner{}
	fixture.config.Routes = nil
	fixture.write(t)
	core, stop = bootServiceFixture(t, root, fixture.path)
	snapshot := core.snapshot(t)
	if len(snapshot.Runners) != 1 || snapshot.runner("unrelated").ID == "" ||
		snapshot.runner(declared.ID).ID != "" || snapshot.SelectedRoutes["embedding"] != "" {
		t.Fatalf("removal did not clear only the declared runner and its selection: %#v", snapshot)
	}
	assertServiceSettingsRole(t, core, "reranking")
	stop()
	for _, path := range []string{declared.Executable, declared.ModelPath, declared.Projector} {
		if _, err := os.Stat(filepath.Join(fixture.directory, path)); err != nil {
			t.Fatalf("removal changed artifact %s: %v", path, err)
		}
	}
}

type serviceBootFixture struct {
	directory string
	path      string
	config    serviceconfig.Config
}

func newServiceBootFixture(t *testing.T, count int) serviceBootFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fixture runtime uses a POSIX shell launcher")
	}
	directory, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	executable := "fixture-llama"
	script := "#!/bin/sh\nG0LITELLAMA_SERVICE_CHILD=1 exec " + shellQuote(os.Args[0]) + " -test.run=^TestHeadlessServiceFixtureChild$ -- \"$@\"\n"
	writeServiceFixtureFile(t, filepath.Join(directory, executable), []byte(script), 0700)
	model := "model with spaces.gguf"
	writeServiceFixtureFile(t, filepath.Join(directory, model), []byte("fixture model"), 0600)

	addresses := make([]*net.TCPAddr, count+1)
	for i := range addresses {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		addresses[i] = listener.Addr().(*net.TCPAddr)
	}
	config := serviceconfig.Config{
		Listen: serviceconfig.Listener{
			Address: addresses[0].String(), AllowedClients: []string{"127.0.0.1"},
			TrustedOperators: []string{"127.0.0.1"},
		},
		Runners: make([]serviceconfig.Runner, count),
	}
	for i := range config.Runners {
		config.Runners[i] = serviceconfig.Runner{
			ID: "fixture-" + strconv.Itoa(i+1), Runtime: supervisor.RuntimeLlamaCPP, Role: supervisor.RoleEmbedding,
			Backend: supervisor.BackendCPU, Executable: executable, ModelPath: model, Port: addresses[i+1].Port,
		}
	}
	return serviceBootFixture{directory: directory, path: filepath.Join(directory, "config.json"), config: config}
}

func (fixture serviceBootFixture) write(t *testing.T) {
	t.Helper()
	data, err := json.MarshalIndent(fixture.config, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeServiceFixtureFile(t, fixture.path, data, 0640)
}

func writeServiceFixtureFile(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func assertServiceFixtureBytes(t *testing.T, path string, want []byte) {
	t.Helper()
	actual, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(actual, want) {
		t.Fatalf("service file changed unexpectedly:\n%s\nwant:\n%s", actual, want)
	}
}

type serviceFixtureClient struct {
	origin       string
	inferenceKey string
	client       *http.Client
}

func bootServiceFixture(t *testing.T, root, path string) (*serviceFixtureClient, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	reader, writer := io.Pipe()
	done := make(chan struct{})
	var bootErr error
	go func() {
		defer close(done)
		bootErr = Boot(ctx, Config{AppRoot: root, ServiceFile: path, LaunchRuntime: true, EmitReadiness: true, ReadinessWriter: writer})
		_ = writer.CloseWithError(bootErr)
	}()
	stop := func() {
		t.Helper()
		cancel()
		_ = reader.Close()
		select {
		case <-done:
			if bootErr != nil {
				t.Errorf("stop service: %v", bootErr)
			}
		case <-time.After(bootStepBudget):
			t.Error("service did not stop after cancellation")
		}
	}
	t.Cleanup(stop)
	type readinessResult struct {
		record desktopReadiness
		err    error
	}
	report := make(chan readinessResult, 1)
	go func() {
		var result readinessResult
		result.err = json.NewDecoder(reader).Decode(&result.record)
		report <- result
	}()
	var ready desktopReadiness
	select {
	case result := <-report:
		if result.err != nil || result.record.BaseURL == "" {
			t.Fatalf("service readiness = %#v, %v", result.record, result.err)
		}
		ready = result.record
	case <-time.After(bootStepBudget):
		t.Fatal("service readiness timed out")
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := account.NewStore(root).Load()
	if err != nil {
		t.Fatal(err)
	}
	client := &serviceFixtureClient{
		origin: ready.BaseURL, inferenceKey: credentials.APIKey,
		client: &http.Client{Jar: jar, Timeout: 3 * time.Second},
	}
	t.Cleanup(client.client.CloseIdleConnections)
	client.call(t, http.MethodPost, serviceAPI+"/account/trusted-login", nil, "", http.StatusNoContent)
	return client, stop
}

func (client *serviceFixtureClient) call(t *testing.T, method, path string, payload any, key string, expected int) []byte {
	t.Helper()
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(t.Context(), method, client.origin+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	response, err := client.client.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != expected {
		t.Fatalf("%s %s = %d, want %d: %s", method, path, response.StatusCode, expected, data)
	}
	return data
}

type serviceFixtureSnapshot store.RunnersState

func (snapshot serviceFixtureSnapshot) runner(id string) store.RunnerSnapshot {
	for _, runner := range snapshot.Runners {
		if runner.ID == id {
			return runner
		}
	}
	return store.RunnerSnapshot{}
}

func (client *serviceFixtureClient) snapshot(t *testing.T) serviceFixtureSnapshot {
	t.Helper()
	var snapshot serviceFixtureSnapshot
	decodeServiceFixture(t, client.call(t, http.MethodGet, serviceAPI+"/runners", nil, "", http.StatusOK), &snapshot)
	return snapshot
}

func (client *serviceFixtureClient) assertEmbeddingStatus(t *testing.T, state, selected, active string) {
	t.Helper()
	var status server.StatusResponse
	decodeServiceFixture(t, client.call(t, http.MethodGet, serviceAPI+"/status", nil, "", http.StatusOK), &status)
	if route := status.ServiceRoutes["embedding"]; status.State != state || route.Selected != selected || route.Active != active ||
		!strings.Contains(status.Detail, "Headless service is listening") {
		t.Fatalf("service status = %#v, want state %q, selected %q, active %q", status, state, selected, active)
	}
}

func (client *serviceFixtureClient) waitReady(t *testing.T, id string) serviceFixtureSnapshot {
	t.Helper()
	deadline := time.Now().Add(bootStepBudget)
	for {
		snapshot := client.snapshot(t)
		if runner := snapshot.runner(id); runner.State == "running" && runner.Health == "healthy" {
			return snapshot
		}
		if time.Now().After(deadline) {
			t.Fatalf("runner %q did not become healthy: %#v", id, snapshot)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func assertServiceAdoption(t *testing.T, snapshot serviceFixtureSnapshot, path string, declared serviceconfig.Runner) {
	t.Helper()
	runner := snapshot.runner(declared.ID)
	ordinary := snapshot.runner("unrelated")
	if len(snapshot.Runners) != 2 || runner.SourcePath != path || runner.ModelID != declared.ModelID ||
		runner.Autostart != declared.Autostart || runner.RestartPolicy != string(declared.RestartPolicy) ||
		runner.State != "created" || snapshot.SelectedRoutes["embedding"] != declared.ID ||
		ordinary.ModelID != "ordinary-model" || ordinary.SourcePath != "" {
		t.Fatalf("adopted registry = %#v", snapshot)
	}
}

func assertServiceSettingsRole(t *testing.T, client *serviceFixtureClient, role string) {
	t.Helper()
	var settings store.SettingsState
	decodeServiceFixture(t, client.call(t, http.MethodGet, serviceAPI+"/settings", nil, "", http.StatusOK), &settings)
	if settings.ChatDefaults.TargetRole != role || settings.ChatDefaults.Stream || settings.WizardProfiles == nil || len(settings.WizardProfiles) != 0 {
		t.Fatalf("service settings = %#v, want role %q, stream off, empty profiles", settings, role)
	}
}

type serviceFixtureEmbedding struct {
	Data        []map[string]any `json:"data"`
	Model       string
	Environment string
	Arguments   []string
	PID         int
}

func (client *serviceFixtureClient) embed(t *testing.T, path, key string) serviceFixtureEmbedding {
	t.Helper()
	var reply serviceFixtureEmbedding
	decodeServiceFixture(t, client.call(t, http.MethodPost, path, map[string]string{"input": "plain text"}, key, http.StatusOK), &reply)
	return reply
}

func checkServiceChild(t *testing.T, reply serviceFixtureEmbedding, runner serviceconfig.Runner, directory, environment string) {
	t.Helper()
	expected := append([]string{
		"-m", filepath.Join(directory, runner.ModelPath), "--alias", runner.ModelID,
		"--host", "127.0.0.1", "--port", strconv.Itoa(runner.Port),
	}, runner.Args...)
	if len(reply.Data) != 1 || reply.Data[0]["embedding"] == nil || reply.Model != runner.ModelID || reply.PID <= 0 || reply.Environment != environment || !slices.Equal(reply.Arguments, expected) {
		t.Fatalf("child process = %#v, want model %q, environment %q, arguments %q", reply, runner.ModelID, environment, expected)
	}
}

func decodeServiceFixture(t *testing.T, data []byte, result any) {
	t.Helper()
	if err := json.Unmarshal(data, result); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}
}

func TestHeadlessServiceFixtureChild(t *testing.T) {
	if os.Getenv("G0LITELLAMA_SERVICE_CHILD") != "1" {
		return
	}
	args := helperArgs()
	if len(args) == 1 && args[0] == "--version" {
		fmt.Fprintln(os.Stdout, "llama service fixture version")
		return
	}
	host, port := helperHostPort(args)
	if host == "" || port == "" {
		t.Fatal("missing runtime host or port")
	}
	alias := slices.Index(args, "--alias")
	if alias < 0 || alias+1 >= len(args) {
		t.Fatal("missing runtime alias")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"object":"list","data":[]}`)
	})
	mux.HandleFunc("/v1/embeddings", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(serviceFixtureEmbedding{
			Data:  []map[string]any{{"index": 0, "embedding": []float64{1, 0}}},
			Model: args[alias+1], Environment: os.Getenv(serviceFixtureValue), Arguments: args, PID: os.Getpid(),
		})
	})
	t.Fatal(http.ListenAndServe(net.JoinHostPort(host, port), mux))
}
