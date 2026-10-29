package tui

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"g0litellama/pkg/apiclient"
	"g0litellama/tui/apidata"
	"g0litellama/tui/clientstate"
)

const refreshInterval = time.Second
const defaultChatEndpoint = "http://127.0.0.1:9379/v1/chat/completions"

// Connection banner states.
const (
	connectionConnecting   = "connecting"
	connectionConnected    = "connected"
	connectionReconnecting = "reconnecting"
	connectionLost         = "lost"
)

// connectionFailureThreshold is the number of consecutive failed background
// fetches after which the banner escalates from reconnecting to lost.
const connectionFailureThreshold = 3

// connectionNoticePrefix marks the notice raised by failed background fetches
// so a later success can clear it without eating unrelated notices.
const connectionNoticePrefix = "core unreachable: "

type ModelOptions struct {
	Context              context.Context
	ChatEndpoint         string
	ManagedScreen        bool
	Now                  func() time.Time
	StreamFlushScheduler func(time.Duration, string, uint64) tea.Cmd
	APIClient            *apiclient.Client
	Mirror               *clientstate.Mirror
	ConnectionBaseURL    string
	ConnectionIsSidecar  bool
	// Events delivers messages produced outside the Bubble Tea runtime: mirror
	// state changes, connection-state transitions, and child-process exits.
	Events <-chan tea.Msg
}

type Model struct {
	ctx                   context.Context
	chatEndpoint          string
	now                   func() time.Time
	streamFlushScheduler  func(time.Duration, string, uint64) tea.Cmd
	launchPlanCache       *wizardPlanCache
	launchDiscovery       apidata.Discovery
	launchDiscoveryLoaded bool
	launchDiscoveryError  string
	launchModels          []apidata.CatalogEntry

	mirror    *clientstate.Mirror
	apiClient *apiclient.Client

	connectionBaseURL   string
	connectionIsSidecar bool
	connectionState     string // "connecting", "connected", "reconnecting", "lost"
	connectionFailures  int
	// dataError holds the last API-level error from a background fetch. The
	// core answered, so it is not a connection failure.
	dataError string
	// fatalErr is set when the owned core child dies. Run returns it so the
	// binary can print diagnostics after the alt-screen tears down.
	fatalErr error

	// events carries messages from outside the Bubble Tea runtime.
	events <-chan tea.Msg

	// pendingCmds collects background commands produced by helpers that have
	// no tea.Cmd return path. Update drains them on the way out so no user
	// action performs its network call on the event loop.
	pendingCmds []tea.Cmd

	// localTab holds a tab the user just selected locally. It wins over the
	// mirrored Settings.ActiveTab until the server snapshot converges, so an
	// in-flight refresh carrying the pre-mutation tab cannot revert it.
	localTab string

	// chatPersistChain serializes chat-session persistence round trips in the
	// order they were queued. Each one reads the canonical session before
	// patching it, so they must neither interleave nor reorder once they run
	// off the event loop.
	chatPersistChain *chatPersistChain

	// mirrorDirty marks mirror events waiting for a coalesced reprojection and
	// mirrorCoalesceScheduled marks the timer that will perform it. The mirror
	// listener fires per log line; without coalescing every line costs a full
	// deep clone plus a complete reprojection.
	mirrorDirty             bool
	mirrorCoalesceScheduled bool
	// mirrorProjections counts full reprojections, for the coalescing test.
	mirrorProjections int

	// Background fetches are single-flighted: a cycle arriving while the same
	// fetch is outstanding is dropped, never queued.
	refreshInFlight bool
	// refreshPending marks a mutation-driven refresh that arrived while one was
	// already outstanding. Ticks never set it: a tick mid-refresh is dropped.
	refreshPending     bool
	setupDataInFlight  bool
	launchDataInFlight bool
	setupDataStale     bool
	launchDataStale    bool

	active      int
	activeApp   string
	width       int
	height      int
	snapshot    apidata.RunnerSnapshotResponse
	runtime     apidata.RuntimeStatus
	logEntries  []apidata.LogEntry
	models      []apidata.CatalogEntry
	notice      string
	contextMenu *contextActionMenu
	chatWorkspace
	launchWorkspace
	setupWorkspace
	runnersWorkspace
	dashboardWorkspace
	benchmarkWorkspace
	managedScreen bool
	submodels     []tuiSubmodel
	scrollOffset  int

	llamaRuntimeVariants     []llamaRuntimeVariant
	applicationHome          apidata.ApplicationHome
	backendStatus            apidata.BackendStatus
	hardwareInventory        apidata.HardwareInventory
	backendReadiness         apidata.BackendReadinessReport
	apiHostConfig            *apiHostConfigurationResponse // server host-config evidence
	runtimeInstallCandidates []apidata.RuntimeInstallCandidate
	zombiePrompt             []zombieRunner
	killZombieRunner         zombieRunnerKiller
	globalMenuOpen           bool
	globalPaletteMenuOpen    bool
	commandPalette           commandPaletteState
	paletteID                string
	wizardProfiles           []apidata.WizardState
	pressedAction            string
	pressedPayload           string
}

type wizardModel struct {
	runtime          string
	backend          string
	role             string
	variantSelection int
	modelSelection   int
	gpuSelection     int
	offloadMode      string
	optionPage       int
	advancedOpen     bool
	optionOverrides  map[string]string
	commandExtras    []wizardCommandExtra
	removedDefaults  map[string]bool
	commandEdit      *wizardCommandEdit
	ctxMenu          *wizardContextMenu
	ctxArgv          string
	dropdown         string
	optionModal      *optionModal
	busyPorts        map[int]bool
}

type chatModel struct {
	sessionRevision  uint64
	draft            string
	pendingDraft     string
	messages         []chatMessage
	busy             bool
	status           string
	tokensPerSecond  float64
	streamStarted    time.Time
	assistantIndex   int
	cancel           context.CancelFunc
	requestSeq       uint64
	activeRequestID  uint64
	canceledRequest  map[uint64]bool
	requestControls  map[string]chatRequestControl
	settingsDropdown string
	settingsIndex    int
	dropdownIndex    int
	popupRow         int
	popupColumn      int
	customField      string
	customValue      string
	commandPopup     bool
	inputFocused     bool
	targetRole       string
	runnerID         string
	targetDropdown   bool
	systemField      TextAreaField
	systemEditing    bool
	thinking         bool
	reasoningEffort  string
	showThinking     bool
	thinkingText     string
	settingsOpen     bool
	temperature      string
	topP             string
	topK             string
	seed             string
	maxTokens        string
	stream           bool
	scrollBox        ScrollBox
	streamBuffers    map[string]*chatStreamBuffer
}

type chatWorkspace struct {
	state        chatModel
	chatSnapshot chatSnapshot
	// pendingActiveSessionID pins the session chosen locally until the mirror
	// snapshot reports it as active, so an in-flight refresh cannot revert it.
	pendingActiveSessionID string
	// messageLinesCache holds the wrapped transcript for the last rendered
	// content and width; model copies share it.
	messageLinesCache *chatMessageLineCache
}

type launchWorkspace struct {
	state wizardModel
}

type setupWorkspace struct {
	setupSelection     int
	setupRuntimeErrors map[string]string
	setupSourceURL     string
	setupConfirm       *setupConfirmation
	setupEdit          *setupEdit
	setupPendingHome   string
	setupPendingModel  string
}

type runnersWorkspace struct {
	edit             *runnerEdit
	selectedRunnerID string
	runnerLogBox     ScrollBox
	runnerTaskSeq    uint64
	// pendingRunnerSelection holds a selection requested before the mirror
	// snapshot contained the runner.
	pendingRunnerSelection string
}

type dashboardWorkspace struct {
	dashboardModelDropdown  string
	dashboardRunnerDropdown string
}

// dashboardRouteRole and its commands are root-mediated workspace interactions.
// Runners can request a route selection without reaching into Dashboard state.
func (m Model) dashboardRouteRole() string {
	return m.dashboardWorkspace.dashboardRunnerDropdown
}

func (m Model) openDashboardRoute(role string) Model {
	m.dashboardWorkspace.dashboardRunnerDropdown = role
	m.dashboardWorkspace.dashboardModelDropdown = ""
	return m
}

func (m Model) closeDashboardRoute() Model {
	m.dashboardWorkspace.dashboardRunnerDropdown = ""
	return m
}

type chatRequestControl struct {
	requestID uint64
	cancel    context.CancelFunc
}

type chatStreamBuffer struct {
	pendingContent       string
	pendingThinking      string
	unpersistedContent   string
	unpersistedThinking  string
	terminalStatus       string
	terminalError        string
	lastUIFlush          time.Time
	lastPersistenceFlush time.Time
	uiFlushScheduled     bool
	persistenceScheduled bool
	pendingPersistence   bool
}

func NewModel(options ModelOptions) Model {
	ctx := options.Context
	if ctx == nil {
		ctx = context.Background()
	}
	chatEndpoint := strings.TrimSpace(options.ChatEndpoint)
	if chatEndpoint == "" {
		chatEndpoint = defaultChatEndpoint
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	flushScheduler := options.StreamFlushScheduler
	if flushScheduler == nil {
		flushScheduler = defaultChatStreamFlushScheduler
	}
	model := Model{
		ctx:                  ctx,
		chatEndpoint:         chatEndpoint,
		now:                  now,
		streamFlushScheduler: flushScheduler,
		launchPlanCache:      &wizardPlanCache{},
		chatPersistChain:     &chatPersistChain{},
		chatWorkspace: chatWorkspace{state: chatModel{
			targetRole:      "main",
			status:          "idle",
			assistantIndex:  -1,
			scrollBox:       ScrollBox{Pinned: true},
			temperature:     "default",
			topP:            "default",
			topK:            "default",
			seed:            "default",
			maxTokens:       "default",
			streamBuffers:   map[string]*chatStreamBuffer{},
			requestControls: map[string]chatRequestControl{},
		}, messageLinesCache: &chatMessageLineCache{}},
		runnersWorkspace:   runnersWorkspace{runnerLogBox: ScrollBox{Pinned: true}},
		benchmarkWorkspace: benchmarkWorkspace{role: "main", runnerIDs: map[string]string{}},
		active:             0,
		activeApp:          appDashboard,
		managedScreen:      options.ManagedScreen,
		submodels:          defaultTUISubmodels(),
		launchWorkspace: launchWorkspace{state: wizardModel{
			runtime:         "litert",
			backend:         "cpu",
			role:            "main",
			offloadMode:     apidata.OffloadFit,
			optionOverrides: map[string]string{},
			removedDefaults: map[string]bool{},
			busyPorts:       map[int]bool{},
		}},
		hardwareInventory: defaultHardwareInventory(),
		setupWorkspace: setupWorkspace{
			setupRuntimeErrors: map[string]string{},
		},
		paletteID:           "win98",
		mirror:              options.Mirror,
		apiClient:           options.APIClient,
		connectionBaseURL:   options.ConnectionBaseURL,
		connectionIsSidecar: options.ConnectionIsSidecar,
		connectionState:     resolveInitialConnectionState(options),
		events:              options.Events,
	}
	// Restricted-port recovery flows through the HTTP recovery routes.
	if model.apiClient != nil {
		model.zombiePrompt = model.apiRecoveryFinder()(ctx)
		for _, zombie := range model.zombiePrompt {
			if zombie.Port > 0 {
				model.launchWorkspace.state.busyPorts[zombie.Port] = true
			}
		}
		model.killZombieRunner = model.apiRecoveryKiller()
	}
	model.refresh()
	model.ensureActiveChatSession()
	model.loadActiveChatSession()
	model.normalizeWizardSelection()
	return model
}

func hardwareInventoryConfigured(inv apidata.HardwareInventory) bool {
	return inv.OS != "" || inv.Architecture != "" || inv.CPU.Model != "" || inv.CPU.LogicalCores != 0 || len(inv.GPUs) > 0 || len(inv.Accelerators) > 0
}

// resolveInitialConnectionState returns the initial connection state for the
// connection-status banner. When no connection URL is configured no state
// banner is shown.
func resolveInitialConnectionState(opts ModelOptions) string {
	if opts.ConnectionBaseURL == "" {
		return ""
	}
	return "connected"
}

func defaultHardwareInventory() apidata.HardwareInventory {
	return apidata.HardwareInventory{
		OS:           runtime.GOOS,
		Architecture: runtime.GOARCH,
		CPU:          apidata.CPUInfo{LogicalCores: runtime.NumCPU()},
	}
}

// Run starts the Bubble Tea TUI. The caller (the g0litellama-tui binary)
// connects the TUI to a core over HTTP: it passes the API client and state
// mirror via RunOption. The TUI drives all interactions through HTTP.
func Run(opts ...RunOption) error {
	ro := runOptions{context: context.Background()}
	for _, o := range opts {
		o(&ro)
	}
	mo := ModelOptions{
		Context:              ro.context,
		ChatEndpoint:         ro.chatEndpoint,
		Now:                  ro.now,
		ManagedScreen:        true,
		StreamFlushScheduler: ro.streamFlushScheduler,
		APIClient:            ro.apiClient,
		Mirror:               ro.mirror,
		ConnectionBaseURL:    ro.connectionBaseURL,
		ConnectionIsSidecar:  ro.connectionIsSidecar,
		Events:               ro.events,
	}
	program := tea.NewProgram(NewModel(mo), tea.WithContext(ro.context))
	final, err := program.Run()
	// A dead owned child is terminal, and it is checked before program.Run's own
	// error: a child exit racing context cancellation would otherwise surface as
	// context.Canceled and lose the diagnostics. Returning it here means those
	// diagnostics print after the alt-screen has torn down, where they are
	// visible.
	if model, ok := final.(Model); ok && model.fatalErr != nil {
		return model.fatalErr
	}
	return err
}

// RunOption configures optional Run behaviour.
type RunOption func(*runOptions)

type runOptions struct {
	context              context.Context
	chatEndpoint         string
	now                  func() time.Time
	apiClient            *apiclient.Client
	mirror               *clientstate.Mirror
	streamFlushScheduler func(time.Duration, string, uint64) tea.Cmd
	connectionBaseURL    string
	connectionIsSidecar  bool
	events               <-chan tea.Msg
}

// WithAPIClient configures the HTTP API client for the TUI. Runner actions,
// state, and logs flow through the API.
func WithAPIClient(client *apiclient.Client) RunOption {
	return func(o *runOptions) { o.apiClient = client }
}

// WithMirror configures the clientstate mirror for the TUI. The model reads
// all runner/dashboard state from the mirror.
func WithMirror(mirror *clientstate.Mirror) RunOption {
	return func(o *runOptions) { o.mirror = mirror }
}

// WithChatEndpoint sets the chat completions endpoint.
func WithChatEndpoint(endpoint string) RunOption {
	return func(o *runOptions) { o.chatEndpoint = endpoint }
}

// WithNow sets the time source for tests.
func WithNow(now func() time.Time) RunOption {
	return func(o *runOptions) { o.now = now }
}

// WithStreamFlushScheduler sets the chat stream flush scheduler.
func WithStreamFlushScheduler(s func(time.Duration, string, uint64) tea.Cmd) RunOption {
	return func(o *runOptions) { o.streamFlushScheduler = s }
}

// WithContext sets the base context for the TUI program.
func WithContext(ctx context.Context) RunOption {
	return func(o *runOptions) { o.context = ctx }
}

// WithConnectionState configures the TUI connection banner. baseURL is the
// sidecar or --connect target. isSidecar is true when the TUI spawned the
// core child (and will kill it on exit).
func WithConnectionState(baseURL string, isSidecar bool) RunOption {
	return func(o *runOptions) {
		o.connectionBaseURL = baseURL
		o.connectionIsSidecar = isSidecar
	}
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{tick()}
	if m.events != nil {
		cmds = append(cmds, m.waitForExternalEvent())
	}
	return tea.Batch(cmds...)
}

// WithEvents supplies the channel the binary uses to push messages produced
// outside the Bubble Tea runtime (mirror updates, connection-state changes,
// child-process exits) into the event loop.
func WithEvents(events <-chan tea.Msg) RunOption {
	return func(o *runOptions) { o.events = events }
}

// waitForExternalEvent drains one message from the external event channel.
// Each delivery re-arms the read, so the channel is drained for the life of
// the program without blocking Update.
func (m Model) waitForExternalEvent() tea.Cmd {
	events := m.events
	if events == nil {
		return nil
	}
	return func() tea.Msg {
		msg, ok := <-events
		if !ok {
			return nil
		}
		return externalEventMsg{payload: msg}
	}
}

// Update is the single funnel for the event loop. It delegates to update and
// then drains the background commands queued by helpers that have no tea.Cmd
// return path, so every network call a user action needs runs off the loop no
// matter which of update's many early returns produced the model.
func (m Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(message)
	model, ok := next.(Model)
	if !ok {
		return next, cmd
	}
	queued := (&model).takeQueuedCmds()
	if len(queued) == 0 {
		return model, cmd
	}
	return model, tea.Batch(append([]tea.Cmd{cmd}, queued...)...)
}

func (m Model) update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch message.(type) {
	case tea.MouseClickMsg, tea.MouseReleaseMsg, tea.MouseMotionMsg:
	default:
		m.pressedAction = ""
		m.pressedPayload = ""
	}
	for _, submodel := range m.submodels {
		if submodel == nil {
			continue
		}
		if next, cmd, handled := submodel.Update(m, message); handled {
			return next, cmd
		}
	}
	var refreshCmds []tea.Cmd
	switch msg := message.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.clampScrollOffset()
	case tea.PasteMsg:
		return m.updatePaste(msg)
	case tea.KeyPressMsg:
		if len(m.zombiePrompt) > 0 {
			return m.updateZombiePromptKey(msg)
		}
		if m.setupWorkspace.setupConfirm != nil {
			return m.updateSetupConfirmKey(msg)
		}
		if m.commandPalette.Open {
			return m.updateCommandPaletteKey(msg)
		}
		if m.launchWorkspace.state.ctxMenu != nil {
			if msg.Key().Code == tea.KeyEsc {
				m.launchWorkspace.state.ctxMenu = nil
				return m, nil
			}
			return m, nil
		}
		if m.contextMenu != nil {
			if msg.Key().Code == tea.KeyEsc {
				m.contextMenu = nil
				return m, nil
			}
			return m, nil
		}
		if m.launchWorkspace.state.optionModal != nil {
			return m.updateOptionModalKey(msg)
		}
		if m.launchWorkspace.state.commandEdit != nil {
			return m.updateWizardCommandEditKey(msg)
		}
		if m.setupWorkspace.setupEdit != nil {
			return m.updateSetupEditKey(msg)
		}
		if m.runnersWorkspace.edit != nil {
			return m.updateEditKey(msg)
		}
		if msg.String() == "ctrl+k" {
			return m.openCommandPalette(), nil
		}
		return m.updateKey(msg)
	case tea.MouseClickMsg:
		if len(m.zombiePrompt) > 0 {
			if hit, ok := m.buttonHitAt(msg.X, msg.Y); ok {
				next, cmd, _ := m.pressAndHandleButtonHit(hit)
				return next, cmd
			}
			return m, nil
		}
		if m.setupWorkspace.setupConfirm != nil {
			if hit, ok := m.buttonHitAt(msg.X, msg.Y); ok {
				next, cmd, _ := m.pressAndHandleButtonHit(hit)
				return next, cmd
			}
			return m, nil
		}
		if m.commandPalette.Open {
			return m.updateCommandPaletteMouse(msg)
		}
		if m.launchWorkspace.state.ctxMenu != nil {
			return m.updateMouse(msg)
		}
		if m.contextMenu != nil {
			return m.updateMouse(msg)
		}
		if m.launchWorkspace.state.optionModal != nil {
			return m.updateOptionModalMouse(msg)
		}
		if m.launchWorkspace.state.commandEdit != nil {
			return m.updateWizardCommandEditMouse(msg)
		}
		if m.setupWorkspace.setupEdit != nil {
			return m.updateSetupEditMouse(msg)
		}
		return m.updateMouse(msg)
	case tea.MouseReleaseMsg:
		m.pressedAction = ""
		m.pressedPayload = ""
		return m, nil
	case tea.MouseWheelMsg:
		return m.updateMouseWheel(msg)
	case tickMsg:
		m.clampScrollOffset()
		cmds := (&m).dataCmds(false)
		cmds = append(cmds, tick())
		return m, tea.Batch(cmds...)
	case refreshMsg:
		m.refreshInFlight = false
		if msg.err != nil {
			(&m).noteConnectionFailure(msg.err)
		} else {
			(&m).noteConnectionHealthy()
			(&m).applyMirrorState(msg.state)
		}
		m.clampScrollOffset()
		if m.refreshPending {
			m.refreshPending = false
			refreshCmds = (&m).dataCmds(false)
		}
	case setupDataMsg:
		m.setupDataInFlight = false
		if msg.data.err != nil {
			(&m).noteConnectionFailure(msg.data.err)
		} else {
			m.dataError = ""
		}
		(&m).applySetupData(msg.data)
		m.clampScrollOffset()
	case launchDiscoveryMsg:
		m.launchDataInFlight = false
		if msg.err != nil {
			(&m).noteConnectionFailure(msg.err)
		}
		(&m).applyLaunchDiscovery(msg.discovery, msg.err)
	case mirrorUpdateMsg:
		// The listener fires per mirrored change (one per log line on a chatty
		// runner). Mark the model dirty and let a single timer perform one
		// deep clone plus one reprojection for the whole burst.
		if m.mirror != nil {
			m.mirrorDirty = true
			if !m.mirrorCoalesceScheduled {
				m.mirrorCoalesceScheduled = true
				refreshCmds = append(refreshCmds, scheduleMirrorCoalesce())
			}
		}
	case mirrorCoalesceMsg:
		m.mirrorCoalesceScheduled = false
		if m.mirror != nil && m.mirrorDirty {
			m.mirrorDirty = false
			(&m).applyMirrorState(m.mirror.State())
			m.clampScrollOffset()
		}
	case tabSelectMsg:
		if msg.err != nil {
			(&m).noteDataError("select tab", msg.err)
		}
	case apiActionMsg:
		if msg.err != nil {
			(&m).noteDataError(msg.label, msg.err)
			m.notice = msg.label + " failed: " + msg.err.Error()
			break
		}
		if msg.notice != "" {
			m.notice = msg.notice
		}
		if msg.invalidates {
			refreshCmds = (&m).invalidateData()
		}
	case hostConfigSaveMsg:
		if msg.err != nil {
			(&m).noteDataError("save "+msg.field, msg.err)
			m.notice = "save " + msg.field + " failed: " + msg.err.Error()
			break
		}
		switch msg.field {
		case hostConfigFieldHome:
			m.setupWorkspace.setupPendingHome = msg.resolved
		case hostConfigFieldModel:
			m.setupWorkspace.setupPendingModel = msg.resolved
		}
		refreshCmds = (&m).invalidateData()
	case chatPersistMsg:
		(&m).applyChatPersistResult(msg)
	case chatSessionOpMsg:
		refreshCmds = append(refreshCmds, (&m).applyChatSessionOpResult(msg)...)
	case zombieKillMsg:
		for _, port := range msg.killedPorts {
			delete(m.launchWorkspace.state.busyPorts, port)
		}
		for _, port := range msg.failedPorts {
			m.launchWorkspace.state.busyPorts[port] = true
		}
		switch {
		case msg.failed > 0:
			m.notice = fmt.Sprintf("zombie runner cleanup failed for %d process(es); wizard will skip busy ports", msg.failed)
		case msg.killed > 0:
			m.notice = fmt.Sprintf("killed %d zombie runner process(es)", msg.killed)
		default:
			m.notice = "no killable zombie runners; wizard will skip busy ports"
		}
	case connectionStateMsg:
		(&m).setConnectionState(msg.state)
	case sidecarExitMsg:
		return m.handleSidecarExit(msg)
	case externalEventMsg:
		next, cmd := m.Update(msg.payload)
		return next, tea.Batch(cmd, m.waitForExternalEvent())
	case runnerActionMsg:
		refreshCmds = (&m).invalidateData()
		if m.runnerTaskCancelled(msg.taskID) {
			m.notice = "cancelled runner " + msg.id
		} else {
			m.notice = m.actionNotice(msg)
		}
	case runnerCreateMsg:
		refreshCmds = (&m).invalidateData()
		if m.mirror != nil {
			// The create command already refreshed the mirror; reproject from
			// memory so the new row is selectable immediately.
			(&m).applyMirrorState(m.mirror.State())
		}
		if msg.err == nil {
			m.selectOverviewRunner(msg.runner.ID)
			m.setActiveTab("runners")
		}
		if m.runnerTaskCancelled(msg.taskID) {
			m.notice = "cancelled runner " + msg.runner.ID
		} else {
			m.notice = m.runnerCreateNotice(msg)
		}
	case modelDownloadMsg:
		refreshCmds = (&m).invalidateData()
		if m.activeTabID() != string(WorkspaceInstall) {
			m.setActiveTab(string(WorkspaceInstall))
		}
		m.notice = m.modelDownloadNotice(msg)
	case runtimeInstallMsg:
		m.setupWorkspace.setupRuntimeErrors = cloneStringMap(m.setupWorkspace.setupRuntimeErrors)
		if msg.err == nil {
			delete(m.setupWorkspace.setupRuntimeErrors, msg.key)
		} else if m.setupTaskCancelled(msg.taskID) {
			delete(m.setupWorkspace.setupRuntimeErrors, msg.key)
		} else {
			m.setupWorkspace.setupRuntimeErrors[msg.key] = msg.err.Error()
		}
		refreshCmds = (&m).invalidateData()
		if m.activeTabID() != string(WorkspaceInstall) {
			m.setActiveTab(string(WorkspaceInstall))
		}
		if m.setupTaskCancelled(msg.taskID) {
			m.notice = "cancelled runtime " + msg.key
		} else {
			m.notice = m.runtimeInstallNotice(msg)
		}
	case backendProbeMsg:
		refreshCmds = (&m).invalidateData()
		if m.setupTaskCancelled(msg.taskID) {
			m.notice = "cancelled backend probes"
		} else {
			m.notice = m.backendProbeNotice(msg)
		}
	case setupMaintenanceMsg:
		refreshCmds = (&m).invalidateData()
		if msg.action == "runtime-delete" || msg.action == "model-delete" {
			m.setActiveTab(string(WorkspaceInstall))
		}
		if m.setupTaskCancelled(msg.taskID) {
			m.notice = "cancelled " + msg.action
		} else {
			m.notice = m.setupMaintenanceNotice(msg)
		}
	case runnerUpdateMsg:
		refreshCmds = (&m).invalidateData()
		m.selectOverviewRunner(msg.runner.ID)
		m.setActiveTab("runners")
		m.notice = m.runnerUpdateNotice(msg)
	case dashboardRouteMsg:
		refreshCmds = (&m).invalidateData()
		m.setActiveTab("dashboard")
		m = m.closeDashboardRoute()
		if msg.err != nil {
			m.notice = fmt.Sprintf("%s route update failed: %v", msg.role, msg.err)
			break
		}
		m.notice = fmt.Sprintf("%s route -> %s", msg.role, msg.runner.ID)
	case benchmarkStartedMsg:
		m.benchmarkWorkspace.taskID = msg.taskID
		m.benchmarkWorkspace.runnerIDs[m.benchmarkWorkspace.role] = msg.runnerID
		m.benchmarkWorkspace.err = ""
		return m, m.pollBenchmarkHTTP(msg.taskID)
	case benchmarkResultMsg:
		refreshCmds = (&m).invalidateData()
		if msg.err != nil {
			if task, ok := m.benchmarkTask(); ok && task.Status == clientstate.TaskCancelled {
				m.benchmarkWorkspace.err = ""
				m.notice = "benchmark cancelled"
			} else {
				m.benchmarkWorkspace.err = msg.err.Error()
				m.notice = "benchmark failed"
			}
			break
		}
		m.benchmarkWorkspace.report = msg.report
		m.benchmarkWorkspace.err = ""
		m.notice = "benchmark complete"
	}

	return m, tea.Batch(refreshCmds...)
}

// dataCmds returns the background fetches due this cycle. Fetches never run on
// the Bubble Tea event loop, and each family is single-flighted: a cycle
// arriving while that fetch is outstanding is dropped, not queued.
func (m *Model) dataCmds(forced bool) []tea.Cmd {
	var cmds []tea.Cmd
	if m.mirror != nil {
		switch {
		case !m.refreshInFlight:
			m.refreshInFlight = true
			cmds = append(cmds, m.mirrorRefreshCmd())
		case forced:
			// A server mutation needs state newer than the outstanding fetch;
			// replay once it lands.
			m.refreshPending = true
		}
	}
	if m.apiClient != nil && !m.setupDataInFlight && (m.setupDataStale || m.setupDataPageActive()) {
		m.setupDataInFlight = true
		m.setupDataStale = false
		cmds = append(cmds, m.setupDataCmd())
	}
	if m.apiClient != nil && !m.launchDataInFlight && (m.launchDataStale || m.launchDataPageActive()) {
		m.launchDataInFlight = true
		m.launchDataStale = false
		cmds = append(cmds, m.launchDiscoveryCmd())
	}
	return cmds
}

// invalidateData marks the HTTP-backed projections stale and returns the
// fetches for this cycle. Server-mutating actions use it instead of blocking
// Update on a round trip.
func (m *Model) invalidateData() []tea.Cmd {
	m.setupDataStale = true
	m.launchDataStale = true
	return m.dataCmds(true)
}

// setupDataPageActive reports whether the visible page renders setup
// projections. Off those pages the projections are only fetched when a server
// mutation invalidated them.
func (m Model) setupDataPageActive() bool {
	switch m.activeTabID() {
	case string(WorkspaceSetup), string(WorkspaceInstall), string(WorkspaceLaunch), string(WorkspaceDashboard):
		return true
	default:
		return false
	}
}

// launchDataPageActive reports whether the visible page renders launch
// discovery.
func (m Model) launchDataPageActive() bool {
	switch m.activeTabID() {
	case string(WorkspaceLaunch), string(WorkspaceInstall), string(WorkspaceSetup):
		return true
	default:
		return false
	}
}

func (m Model) mirrorRefreshCmd() tea.Cmd {
	ctx, mirror := m.ctx, m.mirror
	return func() tea.Msg {
		err := mirror.Refresh(ctx)
		return refreshMsg{state: mirror.State(), err: err}
	}
}

func (m Model) setupDataCmd() tea.Cmd {
	ctx, client := m.ctx, m.apiClient
	return func() tea.Msg {
		return setupDataMsg{data: fetchSetupData(ctx, client)}
	}
}

func (m Model) launchDiscoveryCmd() tea.Cmd {
	ctx, client := m.ctx, m.apiClient
	return func() tea.Msg {
		discovery, err := fetchLaunchDiscovery(ctx, client)
		return launchDiscoveryMsg{discovery: discovery, err: err}
	}
}

// setConnectionState assigns the connection banner state. The banner is only
// shown when a connection URL is configured.
func (m *Model) setConnectionState(state string) {
	if m.connectionBaseURL == "" {
		return
	}
	if state == connectionConnected {
		m.connectionFailures = 0
		m.clearConnectionNotice()
	}
	m.connectionState = state
}

// noteConnectionFailure escalates the banner as consecutive background fetches
// fail at the transport level. It never terminates the TUI: an attached target
// may come back.
//
// A core that answers with an API error envelope is reachable; that error
// belongs to the feature that asked for it (see dataError), not to the
// connection banner.
func (m *Model) noteConnectionFailure(err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) {
		m.dataError = err.Error()
		return
	}
	m.connectionFailures++
	if m.connectionFailures >= connectionFailureThreshold {
		m.setConnectionState(connectionLost)
	} else {
		m.setConnectionState(connectionReconnecting)
	}
	m.notice = connectionNoticePrefix + err.Error()
}

// noteConnectionHealthy records a successful background fetch.
func (m *Model) noteConnectionHealthy() {
	m.connectionFailures = 0
	m.clearConnectionNotice()
	if m.connectionBaseURL != "" && m.connectionState != connectionConnected {
		m.connectionState = connectionConnected
	}
}

func (m *Model) clearConnectionNotice() {
	if strings.HasPrefix(m.notice, connectionNoticePrefix) {
		m.notice = ""
	}
}

// handleSidecarExit reacts to the supervised core child exiting. Owning the
// child makes its death terminal; an attached (--connect) target is never
// killed or blamed, it just drops to a lost banner.
func (m Model) handleSidecarExit(msg sidecarExitMsg) (tea.Model, tea.Cmd) {
	if !m.connectionIsSidecar {
		m.setConnectionState(connectionLost)
		m.notice = "core connection lost: " + sidecarExitSummary(msg)
		return m, nil
	}
	m.connectionState = connectionLost
	m.fatalErr = fmt.Errorf("core process exited: %s", sidecarExitSummary(msg))
	return m, tea.Quit
}

func sidecarExitSummary(msg sidecarExitMsg) string {
	summary := "process exited"
	if msg.err != nil {
		summary = msg.err.Error()
	}
	if diagnostics := strings.TrimSpace(msg.diagnostics); diagnostics != "" {
		summary += "\n" + diagnostics
	}
	return summary
}

// refresh performs a synchronous projection refresh. It is only used at
// construction time, before the Bubble Tea program starts; the running program
// refreshes through dataCmds so Update never performs I/O.
func (m *Model) refresh() {
	if m.mirror == nil {
		return
	}
	if err := m.mirror.Refresh(m.ctx); err != nil {
		m.noteConnectionFailure(err)
	} else {
		m.noteConnectionHealthy()
	}
	m.applyMirrorState(m.mirror.State())
	if m.apiClient != nil {
		m.applySetupData(fetchSetupData(m.ctx, m.apiClient))
		discovery, err := fetchLaunchDiscovery(m.ctx, m.apiClient)
		m.applyLaunchDiscovery(discovery, err)
	}
}

// applyMirrorState projects a mirror snapshot into the model. It performs no
// I/O and is safe to call from Update.
func (m *Model) applyMirrorState(state clientstate.StateSnapshot) {
	m.mirrorProjections++

	// Runners
	if len(state.Runners) > 0 || len(m.snapshot.Runners) == 0 {
		runners := make([]apidata.RunnerSnapshot, len(state.Runners))
		for i, r := range state.Runners {
			runners[i] = apidata.RunnerSnapshot{
				ID:              r.ID,
				Runtime:         r.Runtime,
				Role:            r.Role,
				Backend:         r.Backend,
				Device:          r.Device,
				Executable:      r.Executable,
				Version:         r.Version,
				ModelPath:       r.ModelPath,
				ModelID:         r.ModelID,
				Host:            r.Host,
				Port:            r.Port,
				Launch:          r.Launch,
				Verbose:         r.Verbose,
				State:           r.State,
				PID:             r.PID,
				Upstream:        r.Upstream,
				Command:         r.Command,
				Capabilities:    r.Capabilities,
				LastError:       r.LastError,
				LogSequence:     r.LogSequence,
				Detail:          r.Detail,
				Health:          r.Health,
				HealthFailures:  r.HealthFailures,
				RestartPolicy:   r.RestartPolicy,
				RestartAttempts: r.RestartAttempts,
			}
		}
		routes := make(map[string]string, len(state.Routes))
		for _, route := range state.Routes {
			routes[route.Role] = route.RunnerID
		}
		if !sameWizardPlanRunnerEnvironment(m.snapshot.Runners, runners) {
			m.invalidateWizardPlan()
		}
		m.snapshot = apidata.RunnerSnapshotResponse{Runners: runners, Routes: routes}
		if pending := m.runnersWorkspace.pendingRunnerSelection; pending != "" {
			m.selectOverviewRunner(pending)
		}
	}

	// Runtime
	if state.Runtime.State != "" || m.runtime.State == "" {
		m.runtime = apidata.RuntimeStatus{
			State:      state.Runtime.State,
			Executable: state.Runtime.Executable,
			Version:    state.Runtime.Version,
			ModelID:    state.Runtime.ModelID,
			ModelFile:  state.Runtime.ModelFile,
			Upstream:   state.Runtime.Upstream,
			Mode:       state.Runtime.Mode,
			Detail:     state.Runtime.Detail,
		}
	}

	// Log entries arrive via the WS subscription pushed through Mirror.PushLog,
	// and a mirror projection is the authoritative list. An explicitly empty
	// projection therefore clears stale entries.
	m.logEntries = mirrorLogsToControl(state.LogEntries)
	m.syncRunnerLogBox()

	// Chat sessions are projected once per snapshot so session lookups are pure
	// reads.
	m.applyChatSnapshot(state)

	m.clampSetupSelection()
	m.normalizeWizardSelection()

	// Restore the persisted active tab from server settings.
	if activeTab := state.Settings.ActiveTab; activeTab != "" && len(m.tabs()) > 0 && m.acceptsStoredActiveTab(activeTab) {
		normalizedTab, selectedRunner := normalizeStoredWorkspaceTab(activeTab)
		if selectedRunner != "" {
			m.selectOverviewRunner(selectedRunner)
		}
		tabIndex := -1
		for i, t := range m.tabs() {
			if t.id == normalizedTab {
				tabIndex = i
				break
			}
		}
		if tabIndex >= 0 {
			m.active = tabIndex
			m.activeApp = appForTab(normalizedTab)
		} else {
			m.active = 0
			m.activeApp = appDashboard
		}
	}
	if m.active >= len(m.tabs()) {
		m.active = 0
		m.activeApp = appDashboard
	}
}

// mirrorLogsToControl converts clientstate log entries to apidata.LogEntry.
func mirrorLogsToControl(entries []clientstate.LogEntry) []apidata.LogEntry {
	if len(entries) == 0 {
		return nil
	}
	out := make([]apidata.LogEntry, len(entries))
	for i, e := range entries {
		out[i] = apidata.LogEntry{
			Seq:    uint64(e.Seq),
			Source: e.Source,
			Stream: e.Stream,
			Line:   e.Line,
		}
	}
	return out
}

func normalizeStoredWorkspaceTab(tabID string) (string, string) {
	if strings.HasPrefix(tabID, "runner:") {
		return string(WorkspaceRunners), strings.TrimPrefix(tabID, "runner:")
	}
	switch tabID {
	case string(WorkspaceInstall), string(WorkspaceDashboard), string(WorkspaceChat), string(WorkspaceRunners), string(WorkspaceLaunch), string(WorkspaceSetup), string(WorkspaceBenchmark):
		return tabID, ""
	default:
		return string(WorkspaceDashboard), ""
	}
}

func tick() tea.Cmd {
	return tea.Tick(refreshInterval, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}
