package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"g0litellama/pkg/apiclient"
	"g0litellama/tui/apidata"
	"g0litellama/tui/clientstate"
)

// updateBudget is the longest an Update call may take. A blocking round trip
// against a blackholed core takes the client timeout, which is orders of
// magnitude above this.
const updateBudget = 250 * time.Millisecond

// seededStallModel builds a model wired to a fully seeded fake core, then
// blackholes the core. Everything after this point must be async.
func seededStallModel(t *testing.T) (Model, *fakeCore) {
	t.Helper()
	core := newFakeCore(t)
	core.tasks = []clientstate.Task{{
		ID:        "task-runner-1",
		StatePath: runnerTaskStatePath("LR-M-1"),
		Status:    clientstate.TaskRunning,
		UpdatedAt: "2026-07-26T00:00:00Z",
	}}
	model := sized(t, newTestModel(t, core))
	core.stall()
	return model, core
}

// TestUserActionsPerformNoBlockingIO is the table-driven proof for every call
// site spec 093 lists: each user action must hand its network call to a
// tea.Cmd and return from Update immediately, even against a core that never
// answers.
func TestUserActionsPerformNoBlockingIO(t *testing.T) {
	cases := []struct {
		name string
		// run performs the action and returns the resulting model.
		run func(t *testing.T, m Model) Model
	}{
		{
			name: "shell.go setActiveTab",
			run: func(t *testing.T, m Model) Model {
				(&m).setActiveTab("runners")
				return m
			},
		},
		{
			name: "setActiveTab through Update",
			run: func(t *testing.T, m Model) Model {
				next, _ := m.Update(runnerUpdateMsg{field: "role", value: "main"})
				return next.(Model)
			},
		},
		{
			name: "task_projection.go cancelRunnerTask",
			run: func(t *testing.T, m Model) Model {
				next, _ := m.cancelRunnerTask("LR-M-1")
				return next
			},
		},
		{
			name: "task_projection.go cancelSetupTask",
			run: func(t *testing.T, m Model) Model {
				return m.cancelSetupTask("task-runner-1", "cancel requested")
			},
		},
		{
			name: "chat_sessions.go saveChatSession",
			run: func(t *testing.T, m Model) Model {
				(&m).saveChatSession(m.activeChatSessionID())
				return m
			},
		},
		{
			name: "chat_sessions.go persistChatCompletion",
			run: func(t *testing.T, m Model) Model {
				(&m).persistChatCompletion(chatCompletionMsg{
					sessionID: m.activeChatSessionID(),
					response:  "hello",
				})
				return m
			},
		},
		{
			name: "chat_sessions.go persistChatStreamDelta",
			run: func(t *testing.T, m Model) Model {
				(&m).persistChatStreamDelta(m.activeChatSessionID(), "chunk", "")
				return m
			},
		},
		{
			name: "chat_sessions.go persistChatStreamTerminal",
			run: func(t *testing.T, m Model) Model {
				(&m).persistChatStreamTerminal(m.activeChatSessionID(), "final", "")
				return m
			},
		},
		{
			name: "chat_sessions.go createChatSession",
			run: func(t *testing.T, m Model) Model {
				(&m).createChatSession()
				return m
			},
		},
		{
			name: "chat_sessions.go selectChatSession",
			run: func(t *testing.T, m Model) Model {
				(&m).selectChatSession("session-other")
				return m
			},
		},
		{
			name: "chat_sessions.go closeChatSession",
			run: func(t *testing.T, m Model) Model {
				(&m).closeChatSession(m.activeChatSessionID())
				return m
			},
		},
		{
			name: "page_chat.go runChatCommand rename",
			run: func(t *testing.T, m Model) Model {
				next, _ := m.runChatCommand("/rename renamed")
				return next
			},
		},
		{
			name: "page_install.go saveInstallHome",
			run: func(t *testing.T, m Model) Model {
				return m.saveInstallHome("/tmp/new-home")
			},
		},
		{
			name: "page_install.go saveInstallModel",
			run: func(t *testing.T, m Model) Model {
				return m.saveInstallModel("/tmp/new-models")
			},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			model, core := seededStallModel(t)
			before := core.requestCount()

			done := make(chan Model, 1)
			start := time.Now()
			go func() { done <- testCase.run(t, model) }()

			var next Model
			select {
			case next = <-done:
			case <-time.After(5 * time.Second):
				t.Fatalf("%s never returned against a stalled core", testCase.name)
			}
			if elapsed := time.Since(start); elapsed > updateBudget {
				t.Fatalf("%s blocked for %v; it must hand the request to a tea.Cmd", testCase.name, elapsed)
			}
			if got := core.requestCount() - before; got != 0 {
				t.Fatalf("%s issued %d requests on the event loop; want 0", testCase.name, got)
			}
			// The frame still renders while the core is unresponsive.
			if strings.TrimSpace(next.View().Content) == "" {
				t.Fatalf("%s rendered nothing while the core was stalled", testCase.name)
			}
		})
	}
}

// A tab switch is reachable from key and mouse handlers alike, so a blocking
// action-bus POST froze the whole TUI on a blackholed core.
func TestSetActiveTabIssuesNoSynchronousRequest(t *testing.T) {
	model, core := seededStallModel(t)
	before := core.requestCount()

	done := make(chan struct{})
	start := time.Now()
	go func() {
		(&model).setActiveTab("runners")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("setActiveTab never returned against a stalled core")
	}
	if elapsed := time.Since(start); elapsed > updateBudget {
		t.Fatalf("setActiveTab blocked for %v", elapsed)
	}
	if got := core.requestCount() - before; got != 0 {
		t.Fatalf("setActiveTab issued %d synchronous requests; want 0", got)
	}
	if model.activeTabID() != "runners" {
		t.Fatalf("activeTabID = %q, want runners", model.activeTabID())
	}
	if len(model.pendingCmds) != 1 {
		t.Fatalf("setActiveTab queued %d commands; want 1", len(model.pendingCmds))
	}
}

// A refresh issued before the user switched tab still carries the old
// Settings.ActiveTab. Applying it used to revert the switch.
func TestStaleRefreshDoesNotRevertNewerTabSelection(t *testing.T) {
	core := newFakeCore(t)
	core.settings["activeTab"] = "dashboard"
	model := sized(t, newTestModel(t, core))
	model = refreshModel(t, model)
	if model.activeTabID() != "dashboard" {
		t.Fatalf("setup: activeTabID = %q, want dashboard", model.activeTabID())
	}

	// Snapshot taken before the user acts: this is what an in-flight refresh
	// would be carrying.
	stale := model.mirror.State()

	(&model).setActiveTab("runners")
	if model.activeTabID() != "runners" {
		t.Fatalf("local selection did not take effect: %q", model.activeTabID())
	}

	next, _ := model.Update(refreshMsg{state: stale})
	model = next.(Model)

	if got := model.activeTabID(); got != "runners" {
		t.Fatalf("stale refresh reverted the tab to %q; want runners", got)
	}
}

// Once the server snapshot agrees, the local override is released so remote
// tab changes are honoured again.
func TestActiveTabRestoreResumesAfterServerConverges(t *testing.T) {
	core := newFakeCore(t)
	core.settings["activeTab"] = "dashboard"
	model := sized(t, newTestModel(t, core))

	(&model).setActiveTab("runners")
	model = settleAsync(t, model)
	model = refreshModel(t, model)
	if model.localTab != "" {
		t.Fatalf("local tab override survived convergence: %q", model.localTab)
	}
	if got := model.activeTabID(); got != "runners" {
		t.Fatalf("converged activeTabID = %q, want runners", got)
	}

	// A remote change is now applied again.
	core.mu.Lock()
	core.settings["activeTab"] = "setup"
	core.mu.Unlock()
	model = refreshModel(t, model)
	if got := model.activeTabID(); got != "setup" {
		t.Fatalf("remote tab change ignored: activeTabID = %q, want setup", got)
	}
}

// dataError and launchDiscoveryError used to be written and read by no view,
// so every API-level failure was silently swallowed.
func TestFailedFetchRendersVisibleError(t *testing.T) {
	core := newFakeCore(t)
	model := sized(t, newTestModel(t, core))

	if strings.Contains(model.View().Content, dataErrorPrefix) {
		t.Fatal("a healthy model rendered the API error row")
	}

	apiErr := &apiclient.APIError{StatusCode: 503, Code: "unavailable", Message: "host configuration is not configured"}
	next, _ := model.Update(setupDataMsg{data: setupData{err: apiErr}})
	model = next.(Model)

	view := model.View().Content
	if !strings.Contains(view, dataErrorPrefix) {
		t.Fatalf("failed fetch produced no visible error row:\n%s", view)
	}
	if !strings.Contains(view, "host configuration is not configured") {
		t.Fatalf("error row omitted the failure text:\n%s", view)
	}
	// F3 semantics are untouched: an API error is not a connection failure.
	if model.connectionState == connectionReconnecting || model.connectionState == connectionLost {
		t.Fatalf("api error escalated the banner to %q", model.connectionState)
	}
}

// A failed user action is visible too, not just a failed background fetch.
func TestFailedActionRendersVisibleError(t *testing.T) {
	core := newFakeCore(t)
	model := sized(t, newTestModel(t, core))

	next, _ := model.Update(tabSelectMsg{tab: "runners", err: errors.New("action bus rejected the envelope")})
	model = next.(Model)

	view := model.View().Content
	if !strings.Contains(view, "action bus rejected the envelope") {
		t.Fatalf("failed action produced no visible error:\n%s", view)
	}
}

// launchDiscoveryError has the same problem: written, never rendered.
func TestLaunchDiscoveryErrorIsVisible(t *testing.T) {
	core := newFakeCore(t)
	model := sized(t, newTestModel(t, core))
	model.launchDiscoveryError = "launch discovery unavailable"

	if view := model.View().Content; !strings.Contains(view, "launch discovery unavailable") {
		t.Fatalf("launch discovery error is not rendered:\n%s", view)
	}
}

// The mirror listener fires per log line. Without coalescing every line cost a
// full deep clone plus a complete reprojection.
func TestMirrorEventsCoalesceIntoOneReprojection(t *testing.T) {
	core := newFakeCore(t)
	model := sized(t, newTestModel(t, core))
	model.mirrorProjections = 0

	const events = 25
	var cmds []tea.Cmd
	for i := 0; i < events; i++ {
		next, cmd := model.Update(mirrorUpdateMsg{changed: []clientstate.StateFamily{clientstate.FamilyLogs}})
		model = next.(Model)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
	}

	if model.mirrorProjections != 0 {
		t.Fatalf("%d mirror events reprojected %d times before the coalescing window closed; want 0",
			events, model.mirrorProjections)
	}
	if len(cmds) != 1 {
		t.Fatalf("%d mirror events armed %d coalescing timers; want 1", events, len(cmds))
	}

	next, _ := model.Update(mirrorCoalesceMsg{})
	model = next.(Model)
	if model.mirrorProjections != 1 {
		t.Fatalf("%d mirror events produced %d reprojections; want 1", events, model.mirrorProjections)
	}
	if model.mirrorDirty {
		t.Fatal("coalescing window closed without clearing the dirty marker")
	}
}

// Ctrl-C must interrupt in-flight action requests, so commands run on the
// model context and never on context.Background().
func TestActionCommandsUseModelContext(t *testing.T) {
	core := newFakeCore(t)
	ctx, cancel := context.WithCancel(context.Background())
	client, err := apiclient.NewClient(apiclient.ClientOptions{BaseOrigin: core.server.URL})
	if err != nil {
		t.Fatalf("create api client: %v", err)
	}
	model := NewModel(ModelOptions{Context: ctx, APIClient: client, ConnectionBaseURL: core.server.URL})
	core.stall()

	cmd := model.cancelTaskCmd("cancel task", "task-1", "stop")
	if cmd == nil {
		t.Fatal("cancelTaskCmd returned no command")
	}

	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	cancel()

	select {
	case msg := <-done:
		action, ok := msg.(apiActionMsg)
		if !ok {
			t.Fatalf("cancel result = %T, want apiActionMsg", msg)
		}
		if action.err == nil {
			t.Fatal("cancelling the model context did not interrupt the request")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancelling the model context did not interrupt the request")
	}
}

// Confirming the zombie prompt used to kill processes and POST recovery
// confirmations inside Update, freezing the TUI on a blackholed core.
func TestZombieKillRunsOffEventLoop(t *testing.T) {
	core := newFakeCore(t)
	core.recovery = []apidata.RecoveryCandidate{
		{ConfirmationID: "c-1", Port: 9482, PID: 4242, Command: "litert-lm serve", Killable: true},
	}
	model := sized(t, newTestModel(t, core))
	if len(model.zombiePrompt) != 1 {
		t.Fatalf("zombiePrompt = %+v, want one candidate", model.zombiePrompt)
	}
	core.stall()
	before := core.requestCount()

	start := time.Now()
	next, cmd, handled := model.confirmZombieKill()
	elapsed := time.Since(start)

	if !handled {
		t.Fatal("confirmZombieKill reported the prompt unhandled")
	}
	if elapsed > updateBudget {
		t.Fatalf("confirmZombieKill blocked for %v; it must hand the kill to a tea.Cmd", elapsed)
	}
	if got := core.requestCount() - before; got != 0 {
		t.Fatalf("confirmZombieKill issued %d requests on the event loop; want 0", got)
	}
	if cmd == nil {
		t.Fatal("confirmZombieKill returned no command")
	}
	if len(next.zombiePrompt) != 0 {
		t.Fatal("modal stayed open after confirming")
	}
}
