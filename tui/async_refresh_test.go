package tui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"g0litellama/pkg/apiclient"
	"g0litellama/tui/clientstate"
)

// stallCore is a core that can be told to accept connections and then never
// answer them, reproducing the "blackholed sidecar" failure mode.
type stallCore struct {
	mu      sync.Mutex
	stalled bool
	counts  map[string]int
	release chan struct{}
	server  *httptest.Server
}

func newStallCore(t *testing.T) *stallCore {
	t.Helper()
	core := &stallCore{
		counts:  map[string]int{},
		release: make(chan struct{}),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", core.handle)
	core.server = httptest.NewServer(mux)
	t.Cleanup(func() {
		core.releaseAll()
		core.server.Close()
	})
	return core
}

func (c *stallCore) handle(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	c.counts[r.URL.Path]++
	stalled := c.stalled
	release := c.release
	c.mu.Unlock()

	if stalled {
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
	}

	switch r.URL.Path {
	case "/g0litellama/v1/state":
		writeJSON(w, map[string]any{"revision": float64(1)})
	default:
		writeJSON(w, map[string]any{})
	}
}

func (c *stallCore) stall(on bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stalled = on
}

func (c *stallCore) releaseAll() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stalled = false
	select {
	case <-c.release:
	default:
		close(c.release)
	}
}

func (c *stallCore) hits(path string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.counts[path]
}

func (c *stallCore) total() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	sum := 0
	for _, n := range c.counts {
		sum += n
	}
	return sum
}

func newStallModel(t *testing.T, core *stallCore) Model {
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

// Update must never perform network I/O: a blackholed core would otherwise
// freeze keyboard, mouse, redraw and quit.
func TestUpdateTickPerformsNoIO(t *testing.T) {
	core := newStallCore(t)
	model := newStallModel(t, core)
	core.stall(true)

	before := core.total()
	start := time.Now()
	next, cmd := model.Update(tickMsg(time.Now()))
	elapsed := time.Since(start)

	if elapsed > 250*time.Millisecond {
		t.Fatalf("Update(tickMsg) blocked for %v; it must not perform I/O", elapsed)
	}
	if cmd == nil {
		t.Fatalf("Update(tickMsg) returned no command; refresh work must be scheduled as a tea.Cmd")
	}
	if got := core.total(); got != before {
		t.Fatalf("Update(tickMsg) issued %d HTTP requests; want 0", got-before)
	}
	if _, ok := next.(Model); !ok {
		t.Fatalf("Update returned %T, want Model", next)
	}
	// The frame still renders while the core is unresponsive.
	if view := next.(Model).View().Content; view == "" {
		t.Fatalf("View() rendered nothing while the core was stalled")
	}
}

// runCmdTree executes a command (expanding tea.Batch) on background
// goroutines, mimicking the Bubble Tea runtime.
func runCmdTree(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, sub := range batch {
				runCmdTree(sub)
			}
		}
	}()
}

// A tick arriving while a refresh is outstanding must be dropped, not queued.
func TestTickRefreshIsSingleFlight(t *testing.T) {
	core := newStallCore(t)
	model := newStallModel(t, core)
	model.setActiveTab("chat") // keep the on-demand setup fetches out of the way
	core.stall(true)

	before := core.hits("/g0litellama/v1/state")

	next, cmd := model.Update(tickMsg(time.Now()))
	runCmdTree(cmd)
	first := next.(Model)
	if !first.refreshInFlight {
		t.Fatalf("first tick did not mark a refresh in flight")
	}

	// Wait for the stalled snapshot request to actually reach the core.
	deadline := time.Now().Add(2 * time.Second)
	for core.hits("/g0litellama/v1/state") == before && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}

	second, cmd2 := first.Update(tickMsg(time.Now()))
	runCmdTree(cmd2)
	if !second.(Model).refreshInFlight {
		t.Fatalf("second tick cleared the in-flight marker")
	}
	time.Sleep(150 * time.Millisecond)

	if got := core.hits("/g0litellama/v1/state") - before; got != 1 {
		t.Fatalf("two ticks with one refresh outstanding issued %d snapshot fetches; want 1", got)
	}
}

// The banner must follow the connection lifecycle instead of being pinned to
// "connected" for the life of the process.
func TestConnectionStateMsgDrivesBanner(t *testing.T) {
	core := newStallCore(t)
	model := newStallModel(t, core)
	model.width = 200
	model.height = 40

	bannerState := func(m Model) string {
		view := m.View().Content
		for _, state := range []string{connectionReconnecting, connectionLost, connectionConnected, connectionConnecting} {
			if lineNumberContainingText(view, "[sidecar] "+state) >= 0 || lineNumberContainingText(view, "[connect] "+state) >= 0 {
				return state
			}
		}
		return ""
	}

	if got := bannerState(model); got != connectionConnected {
		t.Fatalf("initial banner = %q, want %q", got, connectionConnected)
	}

	next, _ := model.Update(connectionStateMsg{state: connectionReconnecting})
	model = next.(Model)
	if got := bannerState(model); got != connectionReconnecting {
		t.Fatalf("banner after reconnecting message = %q, want %q", got, connectionReconnecting)
	}

	next, _ = model.Update(connectionStateMsg{state: connectionLost})
	model = next.(Model)
	if got := bannerState(model); got != connectionLost {
		t.Fatalf("banner after lost message = %q, want %q", got, connectionLost)
	}

	// An attached target that comes back recovers to connected.
	next, _ = model.Update(connectionStateMsg{state: connectionConnected})
	model = next.(Model)
	if got := bannerState(model); got != connectionConnected {
		t.Fatalf("banner after recovery = %q, want %q", got, connectionConnected)
	}
}

// Repeated background-fetch failures escalate the banner without killing the
// TUI, so an attached core can come back.
func TestFailedRefreshEscalatesBanner(t *testing.T) {
	core := newStallCore(t)
	model := newStallModel(t, core)

	failure := refreshMsg{err: errors.New("connection refused")}
	next, _ := model.Update(failure)
	model = next.(Model)
	if model.connectionState != connectionReconnecting {
		t.Fatalf("state after one failure = %q, want %q", model.connectionState, connectionReconnecting)
	}
	for i := 0; i < connectionFailureThreshold; i++ {
		next, _ = model.Update(failure)
		model = next.(Model)
	}
	if model.connectionState != connectionLost {
		t.Fatalf("state after repeated failures = %q, want %q", model.connectionState, connectionLost)
	}

	next, _ = model.Update(refreshMsg{state: clientstate.StateSnapshot{}})
	model = next.(Model)
	if model.connectionState != connectionConnected {
		t.Fatalf("state after recovery = %q, want %q", model.connectionState, connectionConnected)
	}
	if strings.Contains(model.notice, "core unreachable") {
		t.Fatalf("stale unreachable notice survived recovery: %q", model.notice)
	}
}

// An API-level error means the core answered: it is recorded as a data error
// and must not raise the connection banner or the header notice. Escalating it
// would pin a permanent notice on every core whose optional endpoints 503.
func TestAPIErrorDoesNotEscalateConnectionBanner(t *testing.T) {
	core := newStallCore(t)
	model := newStallModel(t, core)

	apiErr := &apiclient.APIError{StatusCode: 503, Code: "unavailable", Message: "host configuration is not configured"}
	next, _ := model.Update(setupDataMsg{data: setupData{err: fmt.Errorf("host configuration: %w", apiErr)}})
	model = next.(Model)

	if model.connectionState == connectionReconnecting || model.connectionState == connectionLost {
		t.Fatalf("api error escalated the banner to %q", model.connectionState)
	}
	if strings.Contains(model.notice, "core unreachable") {
		t.Fatalf("api error wrote an unreachable notice: %q", model.notice)
	}
	if model.dataError == "" {
		t.Fatalf("api error was discarded instead of recorded")
	}
}

// Owned-child death is terminal and carries diagnostics; an attached target
// dropping is not.
func TestSidecarExitOwnedTerminatesAttachDoesNot(t *testing.T) {
	core := newStallCore(t)

	owned := newStallModel(t, core)
	owned.connectionIsSidecar = true
	next, cmd := owned.Update(sidecarExitMsg{err: errors.New("exit status 2"), diagnostics: "panic: bad model path"})
	ownedNext := next.(Model)
	if ownedNext.fatalErr == nil {
		t.Fatalf("owned sidecar exit did not record a fatal error")
	}
	if !strings.Contains(ownedNext.fatalErr.Error(), "exit status 2") ||
		!strings.Contains(ownedNext.fatalErr.Error(), "panic: bad model path") {
		t.Fatalf("fatal error missing diagnostics: %v", ownedNext.fatalErr)
	}
	if cmd == nil {
		t.Fatalf("owned sidecar exit did not quit the program")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("owned sidecar exit command = %T, want tea.QuitMsg", cmd())
	}

	attached := newStallModel(t, core)
	attached.connectionIsSidecar = false
	next, cmd = attached.Update(sidecarExitMsg{err: errors.New("exit status 2")})
	attachedNext := next.(Model)
	if attachedNext.fatalErr != nil {
		t.Fatalf("attach mode treated a remote exit as fatal: %v", attachedNext.fatalErr)
	}
	if cmd != nil {
		if _, ok := cmd().(tea.QuitMsg); ok {
			t.Fatalf("attach mode quit the TUI on remote exit")
		}
	}
	if attachedNext.connectionState != connectionLost {
		t.Fatalf("attach mode banner = %q, want %q", attachedNext.connectionState, connectionLost)
	}
}

// External events (mirror updates, connection state, child exit) arrive over a
// channel and each delivery must re-arm the read.
func TestExternalEventChannelReArms(t *testing.T) {
	core := newStallCore(t)
	events := make(chan tea.Msg, 4)
	model := newStallModel(t, core)
	model.events = events

	events <- ConnectionStateMessage(clientstate.ConnectionReconnecting)
	cmd := model.waitForExternalEvent()
	if cmd == nil {
		t.Fatalf("waitForExternalEvent returned no command")
	}
	wrapped, ok := cmd().(externalEventMsg)
	if !ok {
		t.Fatalf("external event = %T, want externalEventMsg", cmd())
	}

	next, followUp := model.Update(wrapped)
	if next.(Model).connectionState != connectionReconnecting {
		t.Fatalf("external connection state was not applied: %q", next.(Model).connectionState)
	}
	if followUp == nil {
		t.Fatalf("handling an external event did not re-arm the channel read")
	}
}

// A long connection notice must be clipped into the single header row. It used
// to overflow by the separator width and wrap, shifting every panel below it.
func TestLongConnectionNoticeStaysOnOneHeaderRow(t *testing.T) {
	core := newStallCore(t)
	model := newStallModel(t, core)
	next, _ := model.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	model = next.(Model)
	next, _ = model.Update(refreshMsg{err: errors.New("dial tcp 127.0.0.1:9379: connect: connection refused")})
	model = next.(Model)

	header := model.headerView()
	lines := strings.Split(header, "\n")
	if len(lines) != 3 {
		t.Fatalf("header rendered %d lines, want 3 (top border, row, bottom border):\n%s", len(lines), header)
	}
}

// Chat-session lifecycle results and persistence reloads must not fetch inside
// Update; every request they need is carried by the command that produced the
// message.
func TestChatSessionUpdatePerformsNoIO(t *testing.T) {
	seed := chatSnapshot{
		activeSessionID: "session-1",
		sessions: []chatSessionSnapshot{{
			ID: "session-1", Revision: 1, Label: "Chat 1", TargetRole: "main",
			AssistantIndex: -1, ScrollPinned: true,
		}},
	}
	cases := []struct {
		name string
		msg  tea.Msg
	}{
		{
			name: "create result",
			msg: chatSessionOpMsg{op: chatSessionOpCreate, sessionID: "session-2", session: chatSessionSnapshot{
				ID: "session-2", Revision: 1, Label: "Chat 2", TargetRole: "main",
				AssistantIndex: -1, ScrollPinned: true,
			}},
		},
		{
			name: "select result",
			msg:  chatSessionOpMsg{op: chatSessionOpSelect, sessionID: "session-1", session: seed.sessions[0]},
		},
		{
			name: "close result",
			msg:  chatSessionOpMsg{op: chatSessionOpClose, sessionID: "session-1"},
		},
		{
			name: "create error",
			msg:  chatSessionOpMsg{op: chatSessionOpCreate, err: errors.New("revision conflict")},
		},
		{
			name: "persist reload",
			msg:  chatPersistMsg{label: "finalize chat stream", sessionID: "session-1", revision: 2, reloadActive: true},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			core := newStallCore(t)
			model := newStallModel(t, core)
			model.width = 140
			model.height = 40
			model.chatWorkspace.chatSnapshot = seed
			core.stall(true)

			before := core.total()
			start := time.Now()
			next, _ := model.Update(testCase.msg)
			elapsed := time.Since(start)

			if elapsed > 250*time.Millisecond {
				t.Fatalf("Update(%T) blocked for %v; chat session work must run in a tea.Cmd", testCase.msg, elapsed)
			}
			if got := core.total() - before; got != 0 {
				t.Fatalf("Update(%T) issued %d HTTP requests; want 0", testCase.msg, got)
			}
			view := next.(Model).View().Content
			if view == "" {
				t.Fatalf("Update(%T) rendered nothing", testCase.msg)
			}
		})
	}
}
