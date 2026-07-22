package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"g0litellama/internal/backendreadiness"
	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/hardware"
	"g0litellama/internal/platform"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/store"
)

const refreshInterval = time.Second
const defaultChatEndpoint = "http://127.0.0.1:9379/v1/chat/completions"

type ModelOptions struct {
	RuntimeController    control.RuntimeController
	RunnerController     control.RunnerController
	RuntimeInstaller     control.RuntimeInstaller
	LiteRTExecutable     func() string
	BackendProber        control.BackendProber
	Operations           control.Operations
	Maintenance          control.MaintenanceService
	Logs                 control.LogSource
	Catalog              *catalog.Catalog
	Context              context.Context
	ChatEndpoint         string
	ManagedScreen        bool
	LlamaRuntimeRoot     string
	BackendConfigPath    string
	ApplicationHome      platform.ApplicationHome
	SaveApplicationHome  func(string) (string, error)
	SaveModelPath        func(string) (string, error)
	HardwareInventory    hardware.Inventory
	BackendReadiness     backendreadiness.Report
	CommandBus           *store.CommandBus
	Now                  func() time.Time
	StreamFlushScheduler func(time.Duration, string, uint64) tea.Cmd
	PortBusy             portBusyFunc
	ZombieRunnerFinder   zombieRunnerFinder
	ZombieRunnerKiller   zombieRunnerKiller
}

type Model struct {
	runtimeController    control.RuntimeController
	runnerController     control.RunnerController
	runtimeInstaller     control.RuntimeInstaller
	liteRTExecutable     func() string
	backendProber        control.BackendProber
	operations           control.Operations
	maintenance          control.MaintenanceService
	logs                 control.LogSource
	catalog              *catalog.Catalog
	ctx                  context.Context
	chatEndpoint         string
	now                  func() time.Time
	streamFlushScheduler func(time.Duration, string, uint64) tea.Cmd

	active      int
	activeApp   string
	width       int
	height      int
	snapshot    control.RunnerSnapshotResponse
	runtime     control.RuntimeStatus
	logEntries  []control.LogEntry
	models      []catalog.Entry
	notice      string
	contextMenu *contextActionMenu
	chatWorkspace
	launchWorkspace
	setupWorkspace
	runnersWorkspace
	dashboardWorkspace
	benchmarkWorkspace
	managedScreen bool
	store         *store.CommandBus
	submodels     []tuiSubmodel
	scrollOffset  int

	llamaRuntimeRoot         string
	llamaRuntimeVariants     []llamaRuntimeVariant
	llamaRuntimeCache        llamaRuntimeVariantCache
	backendConfigPath        string
	applicationHome          platform.ApplicationHome
	saveApplicationHome      func(string) (string, error)
	saveModelPath            func(string) (string, error)
	backendStatus            runtimeconfig.Status
	backendStatusCache       backendStatusCache
	hardwareInventory        hardware.Inventory
	backendReadiness         backendreadiness.Report
	runtimeInstallCandidates []runtimeinstaller.Candidate
	isPortBusy               portBusyFunc
	zombiePrompt             []zombieRunner
	killZombieRunner         zombieRunnerKiller
	globalMenuOpen           bool
	globalPaletteMenuOpen    bool
	commandPalette           commandPaletteState
	paletteID                string
	wizardProfiles           []store.WizardState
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
	showThinking     bool
	thinkingText     string
	settingsOpen     bool
	temperature      string
	topP             string
	maxTokens        string
	stream           bool
	scrollBox        ScrollBox
	streamBuffers    map[string]*chatStreamBuffer
}

type chatWorkspace struct {
	state chatModel
}

type launchWorkspace struct {
	state wizardModel
}

type setupWorkspace struct {
	setupSelection int
	taskCancels    map[store.TaskID]context.CancelFunc
	// ponytail: legacy fallback only; Setup long operations should project through store.Tasks.
	setupRuntimeTasks  map[string]bool
	setupRuntimeErrors map[string]string
	// ponytail: legacy fallback only; Setup model downloads should project through store.Tasks.
	setupModelTasks map[string]bool
	// ponytail: legacy fallback only; Setup backend probes should project through store.Tasks.
	setupProbeTasks   map[string]bool
	setupSourceURL    string
	setupConfirm      *setupConfirmation
	setupEdit         *setupEdit
	setupPendingHome  string
	setupPendingModel string
}

type runnersWorkspace struct {
	edit             *runnerEdit
	selectedRunnerID string
	runnerLogBox     ScrollBox
	runnerTaskSeq    uint64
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
	bus := options.CommandBus
	if bus == nil {
		bus = store.NewCommandBus(store.AppState{})
	}
	settings := store.EffectiveSettings(bus.State())
	portBusy := options.PortBusy
	if portBusy == nil {
		portBusy = func(string, int) bool { return false }
	}
	zombieKiller := options.ZombieRunnerKiller
	if zombieKiller == nil {
		zombieKiller = killZombieRunner
	}
	backendConfigPath := resolveBackendConfigPath(options.BackendConfigPath)
	applicationHome := options.ApplicationHome
	if applicationHome.Path == "" {
		if userHome, err := os.UserHomeDir(); err == nil {
			applicationHome.DefaultPath = filepath.Join(userHome, ".g0liteLLaMa")
			applicationHome.Path = applicationHome.DefaultPath
			applicationHome.ConfigPath = filepath.Join(applicationHome.DefaultPath, "config.json")
			applicationHome.Source = "default"
		}
		if cwd, err := os.Getwd(); err == nil {
			applicationHome.AppPath = cwd
		}
	}
	if applicationHome.AdjacentPath == "" && applicationHome.AppPath != "" {
		applicationHome.AdjacentPath = filepath.Join(filepath.Dir(applicationHome.AppPath), ".g0liteLLaMa")
	}
	if applicationHome.ModelPath == "" && applicationHome.Path != "" {
		applicationHome.ModelPath = filepath.Join(applicationHome.Path, "models")
		applicationHome.ModelSource = "application home"
	}
	saveApplicationHome := options.SaveApplicationHome
	if saveApplicationHome == nil {
		saveApplicationHome = platform.SaveApplicationHome
	}
	saveModelPath := options.SaveModelPath
	if saveModelPath == nil {
		saveModelPath = platform.SaveModelPath
	}
	hardwareInventory := options.HardwareInventory
	backendReadiness := options.BackendReadiness
	if len(backendReadiness.Backends) == 0 {
		hardwareInventory, backendReadiness = loadHardwareReadiness(ctx, backendConfigPath)
	} else if !hardwareInventoryConfigured(hardwareInventory) {
		hardwareInventory = defaultHardwareInventory()
	}
	model := Model{
		runtimeController:    options.RuntimeController,
		runnerController:     options.RunnerController,
		runtimeInstaller:     options.RuntimeInstaller,
		liteRTExecutable:     options.LiteRTExecutable,
		backendProber:        options.BackendProber,
		maintenance:          options.Maintenance,
		logs:                 options.Logs,
		catalog:              options.Catalog,
		ctx:                  ctx,
		chatEndpoint:         chatEndpoint,
		now:                  now,
		streamFlushScheduler: flushScheduler,
		chatWorkspace: chatWorkspace{state: chatModel{
			targetRole:      strOrDefault(settings.ChatDefaults.TargetRole, "main"),
			status:          "idle",
			assistantIndex:  -1,
			scrollBox:       ScrollBox{Pinned: true},
			temperature:     "default",
			topP:            "default",
			maxTokens:       "default",
			thinking:        settings.ChatDefaults.Thinking,
			stream:          settings.ChatDefaults.Stream,
			streamBuffers:   map[string]*chatStreamBuffer{},
			requestControls: map[string]chatRequestControl{},
		}},
		runnersWorkspace:   runnersWorkspace{runnerLogBox: ScrollBox{Pinned: true}},
		benchmarkWorkspace: benchmarkWorkspace{role: "main", runnerIDs: map[string]string{}},
		active:             0,
		activeApp:          appDashboard,
		store:              bus,
		managedScreen:      options.ManagedScreen,
		submodels:          defaultTUISubmodels(),
		launchWorkspace: launchWorkspace{state: wizardModel{
			runtime:         strOrDefault(settings.WizardDefaults.Runtime, "litert"),
			backend:         strOrDefault(settings.WizardDefaults.Backend, "cpu"),
			role:            strOrDefault(settings.WizardDefaults.Role, "main"),
			offloadMode:     "fit-to-memory",
			optionOverrides: mapOrDefault(settings.WizardDefaults.OptionOverrides),
			removedDefaults: map[string]bool{},
			busyPorts:       map[int]bool{},
		}},
		llamaRuntimeRoot:    options.LlamaRuntimeRoot,
		backendConfigPath:   backendConfigPath,
		applicationHome:     applicationHome,
		saveApplicationHome: saveApplicationHome,
		saveModelPath:       saveModelPath,
		hardwareInventory:   hardwareInventory,
		backendReadiness:    backendReadiness,
		setupWorkspace: setupWorkspace{
			taskCancels:        map[store.TaskID]context.CancelFunc{},
			setupRuntimeTasks:  map[string]bool{},
			setupRuntimeErrors: map[string]string{},
			setupModelTasks:    map[string]bool{},
			setupProbeTasks:    map[string]bool{},
		},
		isPortBusy:       portBusy,
		killZombieRunner: zombieKiller,
		paletteID:        "win98",
		wizardProfiles:   settings.WizardProfiles,
	}
	model.operations = options.Operations
	if model.operations == nil {
		model.operations = control.NewOperations(control.OperationsOptions{
			Context:          ctx,
			CommandBus:       bus,
			RunnerController: options.RunnerController,
			ModelCatalog:     options.Catalog,
			RuntimeInstaller: options.RuntimeInstaller,
			BackendProber:    options.BackendProber,
			Maintenance:      options.Maintenance,
		})
	}
	if options.ZombieRunnerFinder != nil {
		model.zombiePrompt = options.ZombieRunnerFinder(ctx)
		for _, zombie := range model.zombiePrompt {
			if zombie.Port > 0 {
				model.launchWorkspace.state.busyPorts[zombie.Port] = true
			}
		}
	}
	model.refresh()
	model.ensureActiveChatSession()
	model.loadActiveChatSession()
	model.normalizeWizardSelection()
	model.applyWizardProfile(settings.WizardDefaults)
	return model
}

func hardwareInventoryConfigured(inv hardware.Inventory) bool {
	return inv.OS != "" || inv.Architecture != "" || inv.CPU.Model != "" || inv.CPU.LogicalCores != 0 || len(inv.GPUs) > 0 || len(inv.Accelerators) > 0
}

func defaultHardwareInventory() hardware.Inventory {
	return hardware.Inventory{
		OS:           runtime.GOOS,
		Architecture: runtime.GOARCH,
		CPU:          hardware.CPUInfo{LogicalCores: runtime.NumCPU()},
	}
}

func Run(
	ctx context.Context,
	runtimeController control.RuntimeController,
	runnerController control.RunnerController,
	logs control.LogSource,
	modelCatalog *catalog.Catalog,
	opts ...RunOption,
) error {
	ro := runOptions{}
	for _, o := range opts {
		o(&ro)
	}
	program := tea.NewProgram(
		NewModel(ModelOptions{
			RuntimeController:  runtimeController,
			RunnerController:   runnerController,
			RuntimeInstaller:   ro.runtimeInstaller,
			LiteRTExecutable:   ro.liteRTExecutable,
			BackendProber:      ro.backendProber,
			Operations:         ro.operations,
			Maintenance:        ro.maintenance,
			Logs:               logs,
			Catalog:            modelCatalog,
			Context:            ctx,
			ManagedScreen:      true,
			CommandBus:         ro.commandBus,
			LlamaRuntimeRoot:   ro.llamaRuntimeRoot,
			BackendConfigPath:  ro.backendConfigPath,
			ApplicationHome:    ro.applicationHome,
			PortBusy:           defaultPortBusy,
			ZombieRunnerFinder: defaultZombieRunnerFinder,
			ZombieRunnerKiller: killZombieRunner,
		}),
		tea.WithContext(ctx),
	)
	_, err := program.Run()
	return err
}

// RunOption configures optional Run behaviour.
type RunOption func(*runOptions)

type runOptions struct {
	commandBus        *store.CommandBus
	runtimeInstaller  control.RuntimeInstaller
	liteRTExecutable  func() string
	backendProber     control.BackendProber
	operations        control.Operations
	maintenance       control.MaintenanceService
	llamaRuntimeRoot  string
	backendConfigPath string
	applicationHome   platform.ApplicationHome
}

// WithCommandBus passes the application-owned command bus to the TUI.
func WithCommandBus(bus *store.CommandBus) RunOption {
	return func(o *runOptions) {
		o.commandBus = bus
	}
}

func WithRuntimeInstaller(installer control.RuntimeInstaller) RunOption {
	return func(o *runOptions) {
		o.runtimeInstaller = installer
	}
}

// WithLiteRTExecutable keeps wizard commands on the effective rooted runtime.
func WithLiteRTExecutable(resolve func() string) RunOption {
	return func(o *runOptions) {
		o.liteRTExecutable = resolve
	}
}

func WithBackendProber(prober control.BackendProber) RunOption {
	return func(o *runOptions) {
		o.backendProber = prober
	}
}

// WithOperations passes the application-owned long-operation service to the TUI.
func WithOperations(operations control.Operations) RunOption {
	return func(o *runOptions) {
		o.operations = operations
	}
}

func WithMaintenanceService(service control.MaintenanceService) RunOption {
	return func(o *runOptions) {
		o.maintenance = service
	}
}

// WithRuntimeDiscoveryPaths keeps TUI discovery on the application artifact root.
func WithRuntimeDiscoveryPaths(llamaRuntimeRoot string, backendConfigPath string) RunOption {
	return func(o *runOptions) {
		o.llamaRuntimeRoot = llamaRuntimeRoot
		o.backendConfigPath = backendConfigPath
	}
}

func WithApplicationHome(home platform.ApplicationHome) RunOption {
	return func(o *runOptions) {
		o.applicationHome = home
	}
}

func (m Model) Init() tea.Cmd {
	return tick()
}

func (m Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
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
		m.refresh()
		m.clampScrollOffset()
		return m, tick()
	case runnerActionMsg:
		msg.op.Finish()
		m.refresh()
		if m.runnerTaskCancelled(msg.taskID) {
			m.notice = "cancelled runner " + msg.id
		} else {
			m.notice = m.actionNotice(msg)
		}
	case runnerCreateMsg:
		msg.op.Finish()
		m.refresh()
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
		for _, operation := range msg.operations {
			operation.Finish()
		}
		m.setupWorkspace.setupModelTasks = cloneBoolMap(m.setupWorkspace.setupModelTasks)
		for _, id := range msg.ids {
			delete(m.setupWorkspace.setupModelTasks, id)
		}
		if !msg.managed {
			downloaded := map[string]bool{}
			for _, entry := range msg.entries {
				downloaded[entry.ID] = true
				m = m.finishSetupTask(msg.taskIDs[entry.ID], "downloaded model "+entry.ID, "model download", nil)
			}
			if msg.err != nil {
				for _, id := range msg.ids {
					if downloaded[id] {
						continue
					}
					m = m.finishSetupTask(msg.taskIDs[id], "", "model download", msg.err)
				}
			}
		}
		m.refresh()
		if m.activeTabID() != string(WorkspaceInstall) {
			m.setActiveTab(string(WorkspaceInstall))
		}
		if anySetupTaskCancelled(m, msg.taskIDs) {
			m.notice = "cancelled model download"
		} else {
			m.notice = m.modelDownloadNotice(msg)
		}
	case runtimeInstallMsg:
		msg.op.Finish()
		m.setupWorkspace.setupRuntimeTasks = cloneBoolMap(m.setupWorkspace.setupRuntimeTasks)
		delete(m.setupWorkspace.setupRuntimeTasks, msg.key)
		m.setupWorkspace.setupRuntimeErrors = cloneStringMap(m.setupWorkspace.setupRuntimeErrors)
		if msg.err == nil {
			delete(m.setupWorkspace.setupRuntimeErrors, msg.key)
			m.invalidateLlamaRuntimeVariantsCache()
		} else {
			if m.setupTaskCancelled(msg.taskID) {
				delete(m.setupWorkspace.setupRuntimeErrors, msg.key)
			} else {
				m.setupWorkspace.setupRuntimeErrors[msg.key] = msg.err.Error()
			}
		}
		m.refresh()
		if m.activeTabID() != string(WorkspaceInstall) {
			m.setActiveTab(string(WorkspaceInstall))
		}
		if m.setupTaskCancelled(msg.taskID) {
			m.notice = "cancelled runtime " + msg.key
		} else {
			m.notice = m.runtimeInstallNotice(msg)
		}
	case backendProbeMsg:
		msg.op.Finish()
		m.setupWorkspace.setupProbeTasks = cloneBoolMap(m.setupWorkspace.setupProbeTasks)
		delete(m.setupWorkspace.setupProbeTasks, setupBackendProbeKey)
		m.refresh()
		if m.setupTaskCancelled(msg.taskID) {
			m.notice = "cancelled backend probes"
		} else {
			m.notice = m.backendProbeNotice(msg)
		}
	case setupMaintenanceMsg:
		msg.op.Finish()
		if msg.taskID == "" {
			m = m.finishSetupTask(msg.taskID, msg.action+" complete", "maintenance task", msg.err)
		}
		if msg.err == nil && msg.action == "runtime-delete" {
			m.invalidateLlamaRuntimeVariantsCache()
		}
		m.refresh()
		if msg.action == "runtime-delete" || msg.action == "model-delete" {
			m.setActiveTab(string(WorkspaceInstall))
		}
		if m.setupTaskCancelled(msg.taskID) {
			m.notice = "cancelled " + msg.action
		} else {
			m.notice = m.setupMaintenanceNotice(msg)
		}
	case runnerUpdateMsg:
		m.refresh()
		m.selectOverviewRunner(msg.runner.ID)
		m.setActiveTab("runners")
		m.notice = m.runnerUpdateNotice(msg)
	case dashboardRouteMsg:
		m.refresh()
		m.setActiveTab("dashboard")
		m = m.closeDashboardRoute()
		if msg.err != nil {
			m.notice = fmt.Sprintf("%s route update failed: %v", msg.role, msg.err)
			break
		}
		m.notice = fmt.Sprintf("%s route -> %s", msg.role, msg.runner.ID)
	case benchmarkResultMsg:
		m.benchmarkWorkspace.busy = false
		if msg.err != nil {
			m.benchmarkWorkspace.err = msg.err.Error()
			m.notice = "benchmark failed"
			break
		}
		m.benchmarkWorkspace.report = msg.report
		m.benchmarkWorkspace.err = ""
		m.notice = "benchmark complete"
	}

	return m, nil
}

func (m *Model) refresh() {
	if m.runtimeController != nil {
		m.runtime = m.runtimeController.Status()
	}
	if m.runnerController != nil {
		m.snapshot = m.runnerController.Snapshot()
	}
	if m.logs != nil {
		m.logEntries = m.logs.Snapshot()
	}
	m.syncRunnerLogBox()
	if m.catalog != nil {
		m.models = m.catalog.Entries()
	}
	if m.runtimeInstaller != nil {
		if candidates, err := m.runtimeInstaller.List(m.ctx); err == nil {
			m.runtimeInstallCandidates = candidates
		}
	}
	m.backendStatus = m.loadCachedBackendStatus()
	m.llamaRuntimeVariants = m.filterLlamaRuntimeVariants(
		m.discoverCachedLlamaRuntimeVariants(),
	)
	m.clampSetupSelection()
	m.normalizeWizardSelection()
	if m.store != nil {
		s := m.store.State()
		if s.UI.ActiveTab != "" && len(m.tabs()) > 0 {
			activeTab, selectedRunner := normalizeStoredWorkspaceTab(s.UI.ActiveTab)
			if selectedRunner != "" {
				m.selectOverviewRunner(selectedRunner)
			}
			if activeTab != s.UI.ActiveTab {
				if !m.dispatchStoreAction(store.ActionEnvelope{
					Type:    store.ActionTypeSelectTab,
					Source:  store.SourceSystem,
					Payload: store.MustPayload(store.SelectTabPayload{TabID: activeTab}),
				}, "migrate stored tab failed") {
					return
				}
			}
			tabIndex := -1
			for i, t := range m.tabs() {
				if t.id == activeTab {
					tabIndex = i
					break
				}
			}
			if tabIndex >= 0 {
				m.active = tabIndex
				m.activeApp = appForTab(s.UI.ActiveTab)
			} else {
				// Stored tab no longer exists; reset to first tab.
				if !m.dispatchStoreAction(store.ActionEnvelope{
					Type:    store.ActionTypeSelectTab,
					Source:  store.SourceSystem,
					Payload: store.MustPayload(store.SelectTabPayload{TabID: string(WorkspaceDashboard)}),
				}, "reset stored tab failed") {
					return
				}
				m.active = 0
				m.activeApp = appDashboard
			}
		}
	}
	if m.active >= len(m.tabs()) {
		m.active = 0
		m.activeApp = appDashboard
	}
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
