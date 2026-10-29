package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"g0litellama/tui/apidata"
)

func testFakeRunner(id, runtimeName, role, state string) apidata.RunnerSnapshot {
	return apidata.RunnerSnapshot{
		ID: id, Runtime: runtimeName, Role: role, Backend: "cpu",
		State: state, Health: "ok", RestartPolicy: "never", Launch: true,
	}
}

func sized(t *testing.T, m Model) Model {
	t.Helper()
	next, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	return next.(Model)
}

// TestModelBootstrapsThroughHTTPOnly proves NewModel builds its entire view
// from the fake core over HTTP: runners from the mirror snapshot, a chat
// session created via POST /chat/sessions, and zero in-process fallbacks.
func TestModelBootstrapsThroughHTTPOnly(t *testing.T) {
	core := newFakeCore(t)
	core.runners = []apidata.RunnerSnapshot{
		testFakeRunner("LR-M-1", "litert", "main", "running"),
		testFakeRunner("LM-E-2", "llamacpp", "embedding", "running"),
	}
	core.routes = map[string]string{"main": "LR-M-1"}

	model := sized(t, newTestModel(t, core))

	if len(model.snapshot.Runners) != 2 {
		t.Fatalf("runners from mirror = %d, want 2", len(model.snapshot.Runners))
	}
	view := model.View().Content
	if !strings.Contains(view, "LR-M-1") {
		t.Fatalf("dashboard does not render mirror runner:\n%s", view)
	}
	// NewModel had no sessions, so it must create one over HTTP.
	if calls := core.calls("POST /g0litellama/v1/chat/sessions"); len(calls) == 0 {
		t.Fatal("no chat session created through HTTP")
	}
	if model.activeChatSessionID() == "" {
		t.Fatal("active chat session not adopted from server")
	}
}

// TestTabSwitchDispatchesSelectTabAction proves tab selection flows through
// POST /g0litellama/v1/actions with ui:select-tab (no store dispatch exists).
func TestTabSwitchDispatchesSelectTabAction(t *testing.T) {
	core := newFakeCore(t)
	model := sized(t, newTestModel(t, core))

	(&model).setActiveTab("runners")
	model = settleAsync(t, model)

	if calls := core.calls("POST /g0litellama/v1/actions"); len(calls) == 0 {
		t.Fatal("setActiveTab did not dispatch an HTTP action")
	}
	body := core.lastBody("POST /g0litellama/v1/actions")
	if !strings.Contains(body, `"ui:select-tab"`) || !strings.Contains(body, `"runners"`) {
		t.Fatalf("action body = %s, want ui:select-tab with runners", body)
	}
	if model.activeTabID() != "runners" {
		t.Fatalf("activeTabID = %q, want runners", model.activeTabID())
	}
}

// TestChatSessionLifecycleOverHTTP drives create/select/rename/close through
// the session routes and renders the outcome from the server state.
func TestChatSessionLifecycleOverHTTP(t *testing.T) {
	core := newFakeCore(t)
	model := sized(t, newTestModel(t, core))

	first := model.activeChatSessionID()
	(&model).createChatSession()
	model = settleAsync(t, model)
	second := model.activeChatSessionID()
	if second == "" || second == first {
		t.Fatalf("createChatSession: active %q -> %q, want new session", first, second)
	}

	(&model).selectChatSession(first)
	model = settleAsync(t, model)
	if got := model.activeChatSessionID(); got != first {
		t.Fatalf("selectChatSession: active = %q, want %q", got, first)
	}
	if calls := core.calls("POST /g0litellama/v1/chat/sessions/" + first + "/select"); len(calls) == 0 {
		t.Fatal("select did not go through the session select route")
	}

	(&model).closeChatSession(first)
	model = settleAsync(t, model)
	if calls := core.calls("DELETE /g0litellama/v1/chat/sessions/" + first); len(calls) == 0 {
		t.Fatal("close did not go through the session delete route")
	}
}

// TestChatStreamPersistencePatchesSession proves stream deltas and terminals
// persist via PATCH on the session route with revision bookkeeping.
func TestChatStreamPersistencePatchesSession(t *testing.T) {
	core := newFakeCore(t)
	model := sized(t, newTestModel(t, core))
	sessionID := model.activeChatSessionID()

	if ok := (&model).persistChatStreamDelta(sessionID, "hello", ""); !ok {
		t.Fatalf("persistChatStreamDelta failed: session %q notice %q sessions %d", sessionID, model.notice, len(model.chatWorkspace.chatSnapshot.sessions))
	}
	model = settleAsync(t, model)
	if ok := (&model).persistChatStreamTerminal(sessionID, "final", ""); !ok {
		t.Fatal("persistChatStreamTerminal failed")
	}
	model = settleAsync(t, model)
	patches := core.calls("PATCH /g0litellama/v1/chat/sessions/" + sessionID)
	if len(patches) < 2 {
		t.Fatalf("session PATCH calls = %d, want >= 2", len(patches))
	}
}

// TestWizardPlanComesFromServerAndLaunchPostsPlanID proves the wizard renders
// the server plan verbatim and submits the plan identity to /launches.
func TestWizardPlanComesFromServerAndLaunchPostsPlanID(t *testing.T) {
	core := newFakeCore(t)
	core.discovery = apidata.Discovery{
		Runtimes: []apidata.LaunchRuntime{
			{ID: "litert", Label: "LiteRT", Installed: true, Ready: true, SupportedRoles: []string{"main"}, Backends: []string{"cpu"}},
		},
		Models: []apidata.CatalogEntry{{ID: "gemma4-litert", Runtime: "litert", Role: "main", State: apidata.StatePresent}},
		DefaultSelection: apidata.Selection{
			Runtime: "litert", Backend: "cpu", Role: "main", ModelID: "gemma4-litert", OffloadMode: apidata.OffloadFit,
		},
	}
	core.plan = map[string]any{
		"id": "plan-1",
		"spec": map[string]any{
			"id": "LR-M-1", "runtime": "litert", "backend": "cpu", "role": "main",
			"modelId": "gemma4-litert", "host": "127.0.0.1", "port": 9482,
		},
		"argv":           []string{"litert-lm", "serve"},
		"displayCommand": "SERVER-OWNED-PREVIEW litert-lm serve",
	}

	model := sized(t, newTestModel(t, core))
	plan, err := model.wizardRunnerPlan()
	if err != nil {
		t.Fatalf("wizardRunnerPlan: %v", err)
	}
	if plan.ID != "plan-1" {
		t.Fatalf("plan.ID = %q, want plan-1 (from server)", plan.ID)
	}
	if plan.DisplayCommand != "SERVER-OWNED-PREVIEW litert-lm serve" {
		t.Fatalf("display command not rendered verbatim from server: %q", plan.DisplayCommand)
	}
	if calls := core.calls("POST /g0litellama/v1/launch/plans"); len(calls) == 0 {
		t.Fatal("plan did not come from the launch plans route")
	}

	next, cmd := model.startWizardRunnerTask()
	model = next
	if cmd == nil {
		t.Fatal("startWizardRunnerTask returned no command")
	}
	if msg := cmd(); msg == nil {
		t.Fatal("launch command returned nil message")
	}
	launches := core.calls("POST /g0litellama/v1/launches")
	if len(launches) == 0 {
		t.Fatal("wizard launch did not POST to /launches")
	}
	if body := core.lastBody("POST /g0litellama/v1/launches"); !strings.Contains(body, "plan-1") {
		t.Fatalf("launch body = %s, want plan identity plan-1", body)
	}
}

// TestWizardProfileSaveRoundTripsThroughProfileRoutes proves profile
// mutations go through the launch profile routes.
func TestWizardProfileSaveRoundTripsThroughProfileRoutes(t *testing.T) {
	core := newFakeCore(t)
	model := sized(t, newTestModel(t, core))

	(&model).dispatchWizardProfile(apidata.WizardState{Runtime: "litert", Backend: "cpu", Role: "main"}, false)
	if calls := core.calls("POST /g0litellama/v1/launch/profiles"); len(calls) == 0 {
		t.Fatal("profile save did not go through the profile route")
	}
	(&model).dispatchWizardProfile(apidata.WizardState{Runtime: "litert", Backend: "cpu", Role: "main"}, true)
	if calls := core.calls("POST /g0litellama/v1/launch/profiles/reset"); len(calls) == 0 {
		t.Fatal("profile reset did not go through the profile reset route")
	}
}

func TestWizardCPUThreadsRoundTripThroughProfilesAndPlans(t *testing.T) {
	core := newFakeCore(t)
	core.plan = map[string]any{
		"id": "plan-gpu",
		"spec": map[string]any{
			"id": "LR-M-1", "runtime": "litert", "backend": "gpu", "role": "main",
			"modelId": "gemma4-litert", "host": "127.0.0.1", "port": 9482,
			"litert": map[string]any{"cpuThreadCount": 7, "upstreamDefaults": []string{}},
		},
		"argv": []string{"litert-lm", "serve"}, "displayCommand": "litert-lm serve",
	}
	model := sized(t, newTestModel(t, core))
	model.launchWorkspace.state.backend = "gpu"
	model.launchWorkspace.state.optionOverrides = map[string]string{"cpu-thread-count": "7"}

	(&model).dispatchWizardProfile(model.wizardProfile(), false)
	if body := core.lastBody("POST /g0litellama/v1/launch/profiles"); !strings.Contains(body, `"cpu-thread-count":"7"`) {
		t.Fatalf("profile body = %s", body)
	}
	profile, ok := model.wizardProfileFor("litert", "gpu", "")
	if !ok || profile.OptionOverrides["cpu-thread-count"] != "7" {
		t.Fatalf("canonical profile response = %#v, present %t", profile, ok)
	}
	plan, err := model.wizardRunnerPlan()
	if err != nil {
		t.Fatal(err)
	}
	if body := core.lastBody("POST /g0litellama/v1/launch/plans"); !strings.Contains(body, `"cpu-thread-count":"7"`) {
		t.Fatalf("plan body = %s", body)
	}
	if plan.Spec.Backend != "gpu" || plan.DisplayCommand != "litert-lm serve" {
		t.Fatalf("plan response = %#v", plan)
	}
}

func TestWizardGPUDecodeStepsOmissionKeepsUpstreamDefault(t *testing.T) {
	core := newFakeCore(t)
	core.plan = map[string]any{
		"id": "plan-gpu-default",
		"spec": map[string]any{
			"id": "LR-M-1", "runtime": "litert", "backend": "gpu", "role": "main",
			"modelId": "gemma4-litert", "host": "127.0.0.1", "port": 9482,
			"litert": map[string]any{"gpuDecodeStepsPerSync": 0, "upstreamDefaults": []string{"gpuDecodeStepsPerSync"}},
		},
		"argv": []string{"litert-lm", "serve"}, "displayCommand": "litert-lm serve",
	}
	model := sized(t, newTestModel(t, core))
	model.launchWorkspace.state.backend = "gpu"
	model.launchWorkspace.state.optionOverrides = map[string]string{}

	plan, err := model.wizardRunnerPlan()
	if err != nil {
		t.Fatal(err)
	}
	if body := core.lastBody("POST /g0litellama/v1/launch/plans"); strings.Contains(body, "gpu-decode-steps-per-sync") {
		t.Fatalf("omitted option entered plan request: %s", body)
	}
	if plan.LiteRT == nil || plan.LiteRT.GPUDecodeStepsPerSync != 0 || !containsString(plan.LiteRT.UpstreamDefaults, "gpuDecodeStepsPerSync") {
		t.Fatalf("omitted plan LiteRT response = %#v", plan.LiteRT)
	}
}

// TestSetupActionsGoThroughRoutes proves runtime install, model download,
// backend probe, and backend override all hit their HTTP routes.
func TestSetupActionsGoThroughRoutes(t *testing.T) {
	core := newFakeCore(t)
	core.installs = []apidata.RuntimeInstallCandidate{
		{Key: "llamacpp-cpu", Kind: apidata.KindLlamaCPP, Backend: "cpu", Label: "llama.cpp CPU"},
	}
	core.models = []apidata.CatalogEntry{{ID: "gemma4-litert", State: apidata.StateMissing, Required: true, Runtime: "litert", Role: "main"}}
	model := sized(t, newTestModel(t, core))

	_, cmd, _ := model.startSetupRuntimeAction("install", "llamacpp-cpu")
	if cmd == nil {
		t.Fatal("no runtime install command")
	}
	cmd()
	if calls := core.calls("POST /g0litellama/v1/runtime-installs/llamacpp-cpu/install"); len(calls) == 0 {
		t.Fatal("runtime install did not hit its route")
	}

	_, cmd, _ = model.startSetupModelDownloads([]apidata.DownloadRequest{{ID: "gemma4-litert"}})
	if cmd == nil {
		t.Fatal("no model download command")
	}
	if msg := cmd(); msg != nil {
		next, _ := model.Update(msg)
		model = next.(Model)
	}
	if calls := core.calls("POST /g0litellama/v1/models/download"); len(calls) == 0 {
		t.Fatal("model download did not hit its route")
	}

	_, cmd, _ = model.startSetupBackendProbe(false)
	if cmd == nil {
		t.Fatal("no backend probe command")
	}
	cmd()
	if calls := core.calls("POST /g0litellama/v1/backend-probes"); len(calls) == 0 {
		t.Fatal("backend probe did not hit its route")
	}
}

// TestDestructiveActionsSendExactConfirmationStrings proves the maintenance
// routes receive the API.md confirmation strings.
func TestDestructiveActionsSendExactConfirmationStrings(t *testing.T) {
	core := newFakeCore(t)
	model := sized(t, newTestModel(t, core))

	if cmd := model.apiFactoryReset(); cmd != nil {
		cmd()
	}
	if body := core.lastBody("POST /g0litellama/v1/maintenance/reset"); !strings.Contains(body, apidata.MaintenanceResetConfirmation) {
		t.Fatalf("factory reset body = %s, want confirmation %q", body, apidata.MaintenanceResetConfirmation)
	}
	if cmd := model.apiDeleteModel("gemma4-litert"); cmd != nil {
		cmd()
	}
	if body := core.lastBody("POST /g0litellama/v1/models/delete"); !strings.Contains(body, apidata.ModelDeleteConfirmation) {
		t.Fatalf("model delete body = %s, want confirmation %q", body, apidata.ModelDeleteConfirmation)
	}
	if cmd := model.apiDeleteRuntime("llamacpp-cpu"); cmd != nil {
		cmd()
	}
	if body := core.lastBody("DELETE /g0litellama/v1/runtime-installs/llamacpp-cpu"); !strings.Contains(body, apidata.RuntimeDeleteConfirmation) {
		t.Fatalf("runtime delete body = %s, want confirmation %q", body, apidata.RuntimeDeleteConfirmation)
	}
}

// TestBackendOverrideTogglesOverHTTP proves override toggles PATCH the
// backend-overrides route with the readiness revision.
func TestBackendOverrideTogglesOverHTTP(t *testing.T) {
	core := newFakeCore(t)
	core.readiness = apidata.BackendReadinessReport{
		Revision: 7,
		Backends: []apidata.BackendReadinessRecord{
			{Runtime: "litert", Backend: "cpu", EffectiveState: apidata.BackendStateAvailable},
		},
	}
	model := sized(t, newTestModel(t, core))

	result, err := model.apiApplyBackendOverride("litert", "cpu", apidata.BackendOverrideDisable)
	if err != nil {
		t.Fatalf("apiApplyBackendOverride: %v", err)
	}
	if result.Override != "disabled" {
		t.Fatalf("override result = %q", result.Override)
	}
	body := core.lastBody("PATCH /g0litellama/v1/backend-overrides")
	if !strings.Contains(body, `"revision":7`) {
		t.Fatalf("override body = %s, want readiness revision 7", body)
	}
}

// TestBackendStatusDerivesFromServerReadiness proves the Setup backend rows
// use server evidence, not filesystem config.
func TestBackendStatusDerivesFromServerReadiness(t *testing.T) {
	core := newFakeCore(t)
	core.readiness = apidata.BackendReadinessReport{
		Revision: 3,
		Backends: []apidata.BackendReadinessRecord{
			{Runtime: "llamacpp", Backend: "cuda13", EffectiveState: apidata.BackendStateMissing, Override: "disabled"},
			{Runtime: "litert", Backend: "cpu", EffectiveState: apidata.BackendStateAvailable},
		},
	}
	model := sized(t, newTestModel(t, core))

	if got := model.backendStatus.Revision(); got != 3 {
		t.Fatalf("backendStatus.Revision = %d, want 3 (server)", got)
	}
	if enabled, ok := model.backendStatus.Override("llamacpp", "cuda13"); !ok || enabled {
		t.Fatalf("Override(llamacpp,cuda13) = %v,%v want disabled override", enabled, ok)
	}
	if !model.backendStatus.Visible("litert", "cpu") {
		t.Fatal("Visible(litert,cpu) = false, want true")
	}
	if model.backendStatus.Visible("llamacpp", "cuda13") {
		t.Fatal("Visible(llamacpp,cuda13) = true, want false (missing)")
	}
}

// TestBenchmarkStartAndResultOverHTTP proves the benchmark flow: POST to
// /benchmarks, track task identity, poll results.
func TestBenchmarkStartAndResultOverHTTP(t *testing.T) {
	core := newFakeCore(t)
	core.runners = []apidata.RunnerSnapshot{testFakeRunner("LM-E-1", "llamacpp", "embedding", "running")}
	model := sized(t, newTestModel(t, core))
	(&model).setBenchmarkRole("embedding")

	next, cmd := model.startBenchmark()
	model = next
	if cmd == nil {
		t.Fatal("startBenchmark returned no command")
	}
	msg := cmd()
	started, ok := msg.(benchmarkStartedMsg)
	if !ok {
		t.Fatalf("start message = %T (%v), want benchmarkStartedMsg", msg, msg)
	}
	if started.taskID != "bench-1" {
		t.Fatalf("benchmark taskID = %q, want server-issued bench-1", started.taskID)
	}

	pollMsg := model.pollBenchmarkHTTP(started.taskID)()
	result, ok := pollMsg.(benchmarkResultMsg)
	if !ok || result.err != nil {
		t.Fatalf("poll result = %#v", pollMsg)
	}
	if result.report.RunnerID != "LM-E-1" || result.report.Throughput != 12.5 {
		t.Fatalf("report = %+v, want server-provided values", result.report)
	}
}

// TestRunnerActionsGoThroughRunnerRoutes proves start/stop and route updates
// hit the runner routes.
func TestRunnerActionsGoThroughRunnerRoutes(t *testing.T) {
	core := newFakeCore(t)
	core.runners = []apidata.RunnerSnapshot{testFakeRunner("LR-M-1", "litert", "main", "stopped")}
	model := sized(t, newTestModel(t, core))

	_, cmd, handled := model.startRunnerTask("start", "LR-M-1")
	if !handled || cmd == nil {
		t.Fatal("startRunnerTask not handled over HTTP")
	}
	cmd()
	if calls := core.calls("POST /g0litellama/v1/runners/LR-M-1/start"); len(calls) == 0 {
		t.Fatal("runner start did not hit its route")
	}

	routeCmd := model.dashboardRouteCmd("main", core.runners[0])
	if routeCmd == nil {
		t.Fatal("no dashboard route command")
	}
	routeCmd()
	if calls := core.calls("POST /g0litellama/v1/runners/LR-M-1/route"); len(calls) == 0 {
		t.Fatal("route update did not hit its route")
	}
}

// TestRecoveryCandidatesComeFromRecoveryRoute proves the zombie prompt is fed
// by the launch recovery route and recovery confirmation posts back.
func TestRecoveryCandidatesComeFromRecoveryRoute(t *testing.T) {
	core := newFakeCore(t)
	core.recovery = []apidata.RecoveryCandidate{
		{ConfirmationID: "c-1", Port: 9482, PID: 4242, Command: "litert-lm serve", Killable: true},
	}
	model := sized(t, newTestModel(t, core))

	if len(model.zombiePrompt) != 1 || model.zombiePrompt[0].ConfirmationID != "c-1" {
		t.Fatalf("zombiePrompt = %+v, want candidate from recovery route", model.zombiePrompt)
	}
	if model.killZombieRunner == nil {
		t.Fatal("killZombieRunner not wired to recovery route")
	}
	if err := model.killZombieRunner(model.ctx, model.zombiePrompt[0]); err != nil {
		t.Fatalf("recovery kill: %v", err)
	}
	if calls := core.calls("POST /g0litellama/v1/launch/recovery/c-1"); len(calls) == 0 {
		t.Fatal("recovery confirmation did not hit its route")
	}
}

// TestViewRendersEveryWorkspaceWithoutInProcessState renders each workspace
// tab and asserts the model needs nothing beyond the HTTP surface.
func TestViewRendersEveryWorkspaceWithoutInProcessState(t *testing.T) {
	core := newFakeCore(t)
	core.runners = []apidata.RunnerSnapshot{testFakeRunner("LR-M-1", "litert", "main", "running")}
	model := sized(t, newTestModel(t, core))

	for _, tab := range []string{"dashboard", "chat", "runners", "benchmark", "wizard", "setup", "install"} {
		(&model).setActiveTab(tab)
		view := model.View().Content
		if strings.TrimSpace(view) == "" {
			t.Fatalf("workspace %q rendered empty", tab)
		}
	}
}
