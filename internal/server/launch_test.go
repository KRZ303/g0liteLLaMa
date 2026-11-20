package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/hardware"
	"g0litellama/internal/launch"
	"g0litellama/internal/launchrecovery"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/store"
)

func TestLaunchPlanAndLaunchUseExactCachedSpec(t *testing.T) {
	service, selection := launchServiceFixture(t, false)
	runners := &captureLaunchRunner{created: make(chan control.RunnerSpec, 1)}
	bus := store.NewCommandBus(store.AppState{})
	srv := New(Options{LaunchService: service, RunnerController: runners, CommandBus: bus})
	t.Cleanup(srv.Close)
	handler := srv.Handler()

	planRecorder := requestJSON(t, handler, http.MethodPost, "/g0litellama/v1/launch/plans", selection)
	if planRecorder.Code != http.StatusOK {
		t.Fatalf("plan status = %d: %s", planRecorder.Code, planRecorder.Body.String())
	}
	planBody := append([]byte(nil), planRecorder.Body.Bytes()...)
	var planEnvelope struct {
		Plan launchPlanResponse `json:"plan"`
	}
	decodeResponse(t, planRecorder, &planEnvelope)
	plan := planEnvelope.Plan
	if plan.ID == "" || len(plan.Argv) == 0 || plan.Upstream != "http://127.0.0.1:9482" {
		t.Fatalf("plan = %#v", plan)
	}
	if plan.Spec.LiteRT == nil || plan.Spec.LiteRT.Backend != "cpu" || !slices.Contains(plan.Spec.LiteRT.UpstreamDefaults, "maxNumTokens") {
		t.Fatalf("public effective LiteRT settings = %#v", plan.Spec.LiteRT)
	}
	var raw map[string]any
	if err := json.Unmarshal(planBody, &raw); err != nil {
		t.Fatal(err)
	}
	spec := raw["plan"].(map[string]any)["spec"].(map[string]any)
	for _, forbidden := range []string{"executable", "modelPath", "command", "commandLine", "huggingFaceToken", "upstream", "processGroup"} {
		if _, exists := spec[forbidden]; exists {
			t.Fatalf("public spec exposed %s: %#v", forbidden, spec)
		}
	}

	launchRecorder := requestJSON(t, handler, http.MethodPost, "/g0litellama/v1/launches", map[string]string{"planId": plan.ID})
	if launchRecorder.Code != http.StatusAccepted {
		t.Fatalf("launch status = %d: %s", launchRecorder.Code, launchRecorder.Body.String())
	}
	var mutation struct {
		ActionID string `json:"actionId"`
		TaskID   string `json:"taskId"`
		RunnerID string `json:"runnerId"`
		Revision uint64 `json:"revision"`
	}
	decodeResponse(t, launchRecorder, &mutation)
	if mutation.ActionID == "" || mutation.TaskID == "" || mutation.RunnerID != plan.Spec.ID || mutation.Revision == 0 {
		t.Fatalf("mutation = %#v", mutation)
	}
	select {
	case executed := <-runners.created:
		if !reflect.DeepEqual(executed.Command, plan.Argv) || executed.ID != plan.Spec.ID || executed.Port != plan.Spec.Port || executed.Upstream != plan.Upstream {
			t.Fatalf("executed spec = %#v; preview = %#v", executed, plan)
		}
	case <-time.After(time.Second):
		t.Fatal("runner create was not called")
	}

	replay := requestJSON(t, handler, http.MethodPost, "/g0litellama/v1/launches", map[string]string{"planId": plan.ID})
	if replay.Code != http.StatusConflict || !strings.Contains(replay.Body.String(), `"code":"launch_plan_stale"`) || strings.Contains(replay.Body.String(), "not found") {
		t.Fatalf("replay = %d: %s", replay.Code, replay.Body.String())
	}
}

func TestLaunchUsesDownloadedModelWithChecksumMismatch(t *testing.T) {
	t.Setenv("HF_TOKEN", "")
	t.Setenv("HUGGING_FACE_HUB_TOKEN", "")
	root := t.TempDir()
	executable := filepath.Join(root, "litert-lm")
	if err := os.WriteFile(executable, []byte("fixture"), 0o755); err != nil {
		t.Fatal(err)
	}
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("complete fixture with a different digest"))
	}))
	t.Cleanup(source.Close)
	models := catalog.NewDefault(root, catalog.WithBaseURL(source.URL))
	model, err := models.Download(t.Context(), "gemma4-litert")
	if err != nil || model.Verification != catalog.VerificationMismatch {
		t.Fatalf("download = %#v, %v", model, err)
	}
	service := launch.NewService(launch.Config{
		Models:            models.Entries,
		LiteRTExecutable:  func() string { return executable },
		LlamaRuntimeRoot:  root,
		BackendConfigPath: filepath.Join(root, "backends.json"),
		PortBusy:          func(string, int) bool { return false },
		HardwareInventory: func(context.Context) (hardware.Inventory, error) {
			return hardware.Inventory{}, nil
		},
	})
	runners := &captureLaunchRunner{created: make(chan control.RunnerSpec, 1)}
	srv := New(Options{LaunchService: service, RunnerController: runners, CommandBus: store.NewCommandBus(store.AppState{})})
	t.Cleanup(srv.Close)
	handler := srv.Handler()
	discovery := requestJSON(t, handler, http.MethodGet, "/g0litellama/v1/launch/discovery", nil)
	if discovery.Code != http.StatusOK || !strings.Contains(discovery.Body.String(), `"verification":"mismatch"`) {
		t.Fatalf("discovery = %d: %s", discovery.Code, discovery.Body.String())
	}
	request := launch.Selection{Runtime: launch.RuntimeLiteRT, Backend: "cpu", Role: launch.RoleMain, ModelID: model.ID, PortAuto: true}
	preview := requestJSON(t, handler, http.MethodPost, "/g0litellama/v1/launch/plans", request)
	if preview.Code != http.StatusOK {
		t.Fatalf("plan = %d: %s", preview.Code, preview.Body.String())
	}
	var result struct {
		Plan launchPlanResponse `json:"plan"`
	}
	decodeResponse(t, preview, &result)
	launched := requestJSON(t, handler, http.MethodPost, "/g0litellama/v1/launches", map[string]string{"planId": result.Plan.ID})
	if launched.Code != http.StatusAccepted {
		t.Fatalf("launch = %d: %s", launched.Code, launched.Body.String())
	}
	select {
	case runner := <-runners.created:
		if runner.ModelPath != model.TargetPath || runner.ModelID != model.ID {
			t.Fatalf("runner = %#v, want downloaded model %q", runner, model.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("runner create was not called")
	}
}

func TestLaunchErrorsDoNotExposeUnexpectedDiagnostics(t *testing.T) {
	secret := "internal failure at /private/runtime?token=secret"
	service := launch.NewService(launch.Config{
		RuntimeCandidates: func(context.Context) ([]runtimeinstaller.Candidate, error) { return nil, errors.New(secret) },
	})
	handler := New(Options{LaunchService: service}).Handler()
	recorder := requestJSON(t, handler, http.MethodGet, "/g0litellama/v1/launch/discovery", nil)
	if recorder.Code != http.StatusInternalServerError || strings.Contains(recorder.Body.String(), secret) || !strings.Contains(recorder.Body.String(), `"code":"internal_error"`) {
		t.Fatalf("discovery error = %d: %s", recorder.Code, recorder.Body.String())
	}

	apiErr := recoveryAPIError(errors.New(secret)).(*ActionAPIError)
	if apiErr.Status != http.StatusInternalServerError || strings.Contains(apiErr.Message, secret) {
		t.Fatalf("recovery error leaked diagnostics: %#v", apiErr)
	}
}

func TestLaunchValidationErrorsAreTypedBadRequests(t *testing.T) {
	service := launch.NewService(launch.Config{})
	_, err := service.PlanWith(launch.PlanInput{Selection: launch.Selection{Runtime: "arbitrary", Backend: "cpu", Role: launch.RoleMain}})
	if err == nil || !errors.Is(err, launch.ErrInvalid) {
		t.Fatalf("plan error = %v, want typed validation error", err)
	}
	apiErr := launchAPIError(err).(*ActionAPIError)
	if apiErr.Status != http.StatusBadRequest || apiErr.Code != "launch_invalid" || !strings.Contains(apiErr.Message, "unsupported runtime") {
		t.Fatalf("launch API error = %#v", apiErr)
	}
}

func TestPublicLaunchPlanAllowsOnlyGeneratedLoopbackUpstream(t *testing.T) {
	plan := launch.Plan{
		Spec: control.RunnerSpec{
			ID: "runner", Host: "127.0.0.1", Port: 9482,
			Upstream: "https://user:secret@outside.invalid/path", CommandLine: "secret", HuggingFaceToken: "secret",
		},
		Upstream: "https://user:secret@outside.invalid/path",
	}
	if response := publicLaunchPlan(plan); response.Upstream != "" {
		t.Fatalf("unsafe upstream exposed: %#v", response)
	}
	plan.Upstream = "http://127.0.0.1:9482"
	if response := publicLaunchPlan(plan); response.Upstream != plan.Upstream {
		t.Fatalf("safe upstream = %q", response.Upstream)
	}
}

func TestLaunchBlockedCustomPortAttachesRecoverableServerCandidate(t *testing.T) {
	service, selection := launchServiceFixture(t, true)
	selection.Port = 9517
	selection.PortAuto = false
	evidence := launchrecovery.Evidence{Port: 9517, PID: 51, Command: "/opt/g0/llama-server --port 9517", ProcessGroup: 51, Busy: true}
	strategy := &serverRecoveryStrategy{inspections: []launchrecovery.Evidence{evidence, evidence, {Port: 9517}}}
	recovery := launchrecovery.New(launchrecovery.Options{Ports: []int{9482}, AllowedExecutables: []string{"/opt/g0/llama-server"}, Strategy: strategy, Grace: time.Nanosecond})
	handler := New(Options{LaunchService: service, LaunchRecovery: recovery}).Handler()

	recorder := requestJSON(t, handler, http.MethodPost, "/g0litellama/v1/launch/plans", selection)
	if recorder.Code != http.StatusOK {
		t.Fatalf("plan status = %d: %s", recorder.Code, recorder.Body.String())
	}
	var envelope struct {
		Plan launchPlanResponse `json:"plan"`
	}
	decodeResponse(t, recorder, &envelope)
	if envelope.Plan.BlockedPort != 9517 || envelope.Plan.Recovery == nil || envelope.Plan.Recovery.Port != 9517 || envelope.Plan.Recovery.ConfirmationID == "" {
		t.Fatalf("blocked plan = %#v", envelope.Plan)
	}
	if got := strategy.ports; !reflect.DeepEqual(got, []int{9517}) {
		t.Fatalf("planned recovery inspected ports = %#v", got)
	}

	result := requestJSON(t, handler, http.MethodPost, "/g0litellama/v1/launch/recovery/"+envelope.Plan.Recovery.ConfirmationID, nil)
	if result.Code != http.StatusOK || !strings.Contains(result.Body.String(), `"released":true`) {
		t.Fatalf("recovery = %d: %s", result.Code, result.Body.String())
	}
	if got := strategy.ports; !reflect.DeepEqual(got, []int{9517, 9517, 9517}) {
		t.Fatalf("recovery inspected ports = %#v", got)
	}
}

func TestLaunchAutoFallbackAttachesRecoveryForUnmanagedPort(t *testing.T) {
	service, selection := launchServiceFixtureWithBusy(t, func(_ string, port int) bool { return port == 9482 })
	evidence := launchrecovery.Evidence{Port: 9482, PID: 41, Command: "/opt/g0/llama-server --port 9482", ProcessGroup: 41, Busy: true}
	strategy := &serverRecoveryStrategy{inspections: []launchrecovery.Evidence{evidence}}
	recovery := launchrecovery.New(launchrecovery.Options{Ports: []int{9482}, AllowedExecutables: []string{"/opt/g0/llama-server"}, Strategy: strategy})
	handler := New(Options{LaunchService: service, LaunchRecovery: recovery}).Handler()

	recorder := requestJSON(t, handler, http.MethodPost, "/g0litellama/v1/launch/plans", selection)
	var envelope struct {
		Plan launchPlanResponse `json:"plan"`
	}
	decodeResponse(t, recorder, &envelope)
	if envelope.Plan.ID == "" || envelope.Plan.Spec.Port != 9483 || envelope.Plan.BlockedPort != 9482 || len(envelope.Plan.Blockers) != 0 || envelope.Plan.Recovery == nil {
		t.Fatalf("fallback plan = %#v", envelope.Plan)
	}
}

func TestLaunchAutoFallbackSkipsRecoveryForManagedRunnerPort(t *testing.T) {
	service, selection := launchServiceFixtureWithBusy(t, func(_ string, port int) bool { return port == 9482 })
	evidence := launchrecovery.Evidence{Port: 9482, PID: 41, Command: "/opt/g0/llama-server --port 9482", ProcessGroup: 41, Busy: true}
	strategy := &serverRecoveryStrategy{inspections: []launchrecovery.Evidence{evidence}}
	recovery := launchrecovery.New(launchrecovery.Options{Ports: []int{9482}, AllowedExecutables: []string{"/opt/g0/llama-server"}, Strategy: strategy})
	controller := staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{{ID: "LM-M-1", Port: 9482, Launch: true, State: "running"}}}}
	handler := New(Options{LaunchService: service, LaunchRecovery: recovery, RunnerController: controller}).Handler()

	recorder := requestJSON(t, handler, http.MethodPost, "/g0litellama/v1/launch/plans", selection)
	var envelope struct {
		Plan launchPlanResponse `json:"plan"`
	}
	decodeResponse(t, recorder, &envelope)
	if envelope.Plan.ID == "" || envelope.Plan.Spec.Port != 9483 || envelope.Plan.BlockedPort != 9482 || len(envelope.Plan.Blockers) != 0 || envelope.Plan.Recovery != nil {
		t.Fatalf("managed fallback plan = %#v", envelope.Plan)
	}
	if len(strategy.ports) != 0 {
		t.Fatalf("managed runner port inspected for recovery: %#v", strategy.ports)
	}
}

func TestLaunchDiscoveryProfilesAndStrictBodies(t *testing.T) {
	service, selection := launchServiceFixture(t, false)
	handler := New(Options{LaunchService: service}).Handler()

	discovery := requestJSON(t, handler, http.MethodGet, "/g0litellama/v1/launch/discovery", nil)
	if discovery.Code != http.StatusOK || !strings.Contains(discovery.Body.String(), `"discovery"`) {
		t.Fatalf("discovery = %d: %s", discovery.Code, discovery.Body.String())
	}
	profile := launch.ProfileFromSelection(selection)
	saved := requestJSON(t, handler, http.MethodPost, "/g0litellama/v1/launch/profiles", profile)
	if saved.Code != http.StatusOK || !strings.Contains(saved.Body.String(), `"profile"`) {
		t.Fatalf("save profile = %d: %s", saved.Code, saved.Body.String())
	}
	listed := requestJSON(t, handler, http.MethodGet, "/g0litellama/v1/launch/profiles", nil)
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), `"profiles"`) {
		t.Fatalf("list profiles = %d: %s", listed.Code, listed.Body.String())
	}
	reset := requestJSON(t, handler, http.MethodPost, "/g0litellama/v1/launch/profiles/reset", launch.KeyForProfile(profile))
	if reset.Code != http.StatusNoContent {
		t.Fatalf("reset profile = %d: %s", reset.Code, reset.Body.String())
	}
	unknown := requestJSON(t, handler, http.MethodPost, "/g0litellama/v1/launches", map[string]any{"planId": "opaque", "port": 9482})
	if unknown.Code != http.StatusBadRequest {
		t.Fatalf("unknown launch field = %d: %s", unknown.Code, unknown.Body.String())
	}
}

func TestLaunchRecoveryEndpointAcceptsOnlyOpaquePathIdentity(t *testing.T) {
	evidence := launchrecovery.Evidence{Port: 9482, PID: 41, Command: "/opt/g0/llama-server --port 9482", ProcessGroup: 41, Busy: true}
	strategy := &serverRecoveryStrategy{inspections: []launchrecovery.Evidence{evidence}}
	recovery := launchrecovery.New(launchrecovery.Options{Ports: []int{9482}, AllowedExecutables: []string{"/opt/g0/llama-server"}, Strategy: strategy, Grace: time.Nanosecond})
	handler := New(Options{LaunchRecovery: recovery}).Handler()

	candidates := requestJSON(t, handler, http.MethodGet, "/g0litellama/v1/launch/recovery", nil)
	var envelope struct {
		Candidates []launchrecovery.Candidate `json:"candidates"`
	}
	decodeResponse(t, candidates, &envelope)
	if len(envelope.Candidates) != 1 || envelope.Candidates[0].ConfirmationID == "" {
		t.Fatalf("candidates = %#v", envelope.Candidates)
	}
	bad := requestJSON(t, handler, http.MethodPost, "/g0litellama/v1/launch/recovery/"+envelope.Candidates[0].ConfirmationID, map[string]any{"pid": 41, "port": 9482})
	if bad.Code != http.StatusBadRequest || len(strategy.terminations) != 0 {
		t.Fatalf("body recovery = %d %s; terminations=%#v", bad.Code, bad.Body.String(), strategy.terminations)
	}
	missing := requestJSON(t, handler, http.MethodPost, "/g0litellama/v1/launch/recovery/not-issued", nil)
	if missing.Code != http.StatusNotFound || !strings.Contains(missing.Body.String(), `"code":"recovery_confirmation_not_found"`) {
		t.Fatalf("unknown confirmation = %d: %s", missing.Code, missing.Body.String())
	}
}

func launchServiceFixture(t *testing.T, busy bool) (*launch.Service, launch.Selection) {
	return launchServiceFixtureWithBusy(t, func(string, int) bool { return busy })
}

func launchServiceFixtureWithBusy(t *testing.T, busy func(string, int) bool) (*launch.Service, launch.Selection) {
	t.Helper()
	root := t.TempDir()
	executable := filepath.Join(root, "litert-lm")
	model := filepath.Join(root, "model.litertlm")
	if err := os.WriteFile(executable, []byte("fixture"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(model, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	profiles := []launch.Profile{}
	config := launch.Config{
		Models: func() []catalog.Entry {
			return []catalog.Entry{{ID: "model", Filename: "model.litertlm", TargetPath: model, Runtime: launch.RuntimeLiteRT, Role: launch.RoleMain, State: catalog.StatePresent}}
		},
		RuntimeCandidates: func(context.Context) ([]runtimeinstaller.Candidate, error) { return nil, nil },
		Runners:           func() control.RunnerSnapshotResponse { return control.RunnerSnapshotResponse{} },
		Profiles:          func() []launch.Profile { return launch.CloneProfiles(profiles) },
		SaveProfile: func(profile launch.Profile) error {
			profiles = launch.UpsertProfile(profiles, profile)
			return nil
		},
		ResetProfile: func(key launch.ProfileKey) error {
			profiles = launch.RemoveProfile(profiles, key)
			return nil
		},
		LiteRTExecutable: func() string { return executable },
		HardwareInventory: func(context.Context) (hardware.Inventory, error) {
			return hardware.Inventory{}, nil
		},
		BackendConfigPath: filepath.Join(root, "backends.json"),
		PortBusy:          busy,
	}
	selection := launch.Selection{
		Runtime: launch.RuntimeLiteRT, Backend: "cpu", Role: launch.RoleMain, ModelID: "model",
		OffloadMode: launch.OffloadFit, OptionOverrides: map[string]string{}, PortAuto: true,
	}
	return launch.NewService(config), selection
}

type serverRecoveryStrategy struct {
	mu           sync.Mutex
	inspections  []launchrecovery.Evidence
	ports        []int
	terminations []bool
}

func (s *serverRecoveryStrategy) Inspect(_ context.Context, port int) (launchrecovery.Evidence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ports = append(s.ports, port)
	if len(s.inspections) == 0 {
		return launchrecovery.Evidence{}, errors.New("unexpected inspection")
	}
	evidence := s.inspections[0]
	s.inspections = s.inspections[1:]
	return evidence, nil
}

func (s *serverRecoveryStrategy) Terminate(_ context.Context, _ launchrecovery.Evidence, force bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.terminations = append(s.terminations, force)
	return nil
}

func (s *serverRecoveryStrategy) ProcessExists(context.Context, launchrecovery.Evidence) (bool, error) {
	return false, nil
}

type captureLaunchRunner struct {
	created chan control.RunnerSpec
}

func (c *captureLaunchRunner) Snapshot() control.RunnerSnapshotResponse {
	return control.RunnerSnapshotResponse{}
}

func (c *captureLaunchRunner) CreateRunner(_ context.Context, spec control.RunnerSpec) (control.RunnerSnapshot, error) {
	c.created <- spec
	return control.RunnerSnapshot{ID: spec.ID}, nil
}

func (c *captureLaunchRunner) StartRunner(_ context.Context, id string) (control.RunnerSnapshot, error) {
	return control.RunnerSnapshot{ID: id, State: "running"}, nil
}

func (c *captureLaunchRunner) UpdateRunner(context.Context, string, control.RunnerPatch) (control.RunnerSnapshot, error) {
	return control.RunnerSnapshot{}, errors.New("unexpected update")
}

func (c *captureLaunchRunner) RouteRunner(context.Context, string, string) (control.RunnerSnapshot, error) {
	return control.RunnerSnapshot{}, errors.New("unexpected route")
}

func (c *captureLaunchRunner) StopRunner(context.Context, string) (control.RunnerSnapshot, error) {
	return control.RunnerSnapshot{}, errors.New("unexpected stop")
}

func (c *captureLaunchRunner) RestartRunner(context.Context, string) (control.RunnerSnapshot, error) {
	return control.RunnerSnapshot{}, errors.New("unexpected restart")
}

func (c *captureLaunchRunner) CloseRunner(context.Context, string) (control.RunnerSnapshot, error) {
	return control.RunnerSnapshot{}, errors.New("unexpected close")
}

func requestJSON(t *testing.T, handler http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	request := httptest.NewRequest(method, path, reader)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func decodeResponse(t *testing.T, recorder *httptest.ResponseRecorder, target any) {
	t.Helper()
	if err := json.NewDecoder(recorder.Body).Decode(target); err != nil {
		t.Fatalf("decode response: %v; body=%s", err, recorder.Body.String())
	}
}
