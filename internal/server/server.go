package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"g0litellama/internal/accesspolicy"
	"g0litellama/internal/account"
	"g0litellama/internal/backendreadiness"
	"g0litellama/internal/benchmark"
	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/hardware"
	"g0litellama/internal/launch"
	"g0litellama/internal/launchrecovery"
	"g0litellama/internal/platform"
	"g0litellama/internal/proxy"
	"g0litellama/internal/proxyroute"
	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/store"
)

const (
	// Native JSON/admin requests are small control messages, not model traffic.
	maxNativeRequestBytes        = 1 << 20
	maxMultimodalRequestBytes    = 10 << 20
	maxMultimodalAttachmentBytes = 7 << 20
)

type BackendStatus struct {
	Backend string `json:"backend"`
	State   string `json:"state"`
	Detail  string `json:"detail,omitempty"`
}

type serviceRouteStatus struct {
	Selected string `json:"selected,omitempty"`
	Active   string `json:"active,omitempty"`
}

type StatusResponse struct {
	ServiceRoutes    map[string]serviceRouteStatus `json:"serviceRoutes,omitempty"`
	State            string                        `json:"state"`
	Backends         []BackendStatus               `json:"backends"`
	Detail           string                        `json:"detail,omitempty"`
	Persistence      string                        `json:"persistence"`
	PersistenceError string                        `json:"persistenceError,omitempty"`
	Runtime          *runtimeStatusResponse        `json:"runtime,omitempty"`
	Capabilities     Capabilities                  `json:"capabilities"`
}

type BackendReporter func(context.Context) ([]BackendStatus, error)

type HardwareCollector interface {
	Inventory(context.Context) (hardware.Inventory, error)
}

type WebSocketKeepaliveConfig struct {
	PingInterval time.Duration
	PongTimeout  time.Duration
}

type Options struct {
	FileRunners        *FileRunnerSource
	Proxy              *proxy.Proxy
	AllowedOrigins     []string
	AccessPolicy       *accesspolicy.Policy
	RuntimeReporter    func() control.RuntimeStatus
	RuntimeController  control.RuntimeController
	RunnerController   control.RunnerController
	Logs               *LogBroadcaster
	StatusEvents       *StatusBroadcaster
	BackendReporter    BackendReporter
	BackendConfigPath  string
	HardwareCollector  HardwareCollector
	MultimodalRunner   MultimodalRunner
	ModelCatalog       *catalog.Catalog
	RuntimeInstaller   control.RuntimeInstaller
	Operations         control.Operations
	CommandBus         *store.CommandBus
	Maintenance        control.MaintenanceService
	WebSocketKeepalive *WebSocketKeepaliveConfig
	Account            *account.Store
	DesktopSession     *DesktopSession
	NativeHost         NativeHost
	ServeUI            bool
	UIAssets           fs.FS
	AllowDevScripts    bool
	LaunchService      *launch.Service
	LaunchRecovery     *launchrecovery.Manager
	Benchmark          *benchmark.Service
	HostConfiguration  *platform.HostConfigurationService
	BackendOverrides   control.BackendOverrides
	ListenerAddr       string

	// FirstRunSetup enables only desktop setup routes until the workspace is ready.
	FirstRunSetup func(username, password string, storage platform.HostConfigurationUpdate) error
}

type Server struct {
	fileRunners        *FileRunnerSource
	proxy              *proxy.Proxy
	allowedOrigins     map[string]struct{}
	accessPolicy       *accesspolicy.Policy
	runtimeReporter    func() control.RuntimeStatus
	runtimeController  control.RuntimeController
	runnerController   control.RunnerController
	logs               *LogBroadcaster
	statusEvents       *StatusBroadcaster
	backendReporter    BackendReporter
	backendConfigPath  string
	backendStatusMu    sync.Mutex
	backendStatusCache []BackendStatus
	backendStatusAt    time.Time
	backendStatusBusy  bool
	hardwareCollector  HardwareCollector
	multimodalRunner   MultimodalRunner
	modelCatalog       *catalog.Catalog
	runtimeInstaller   control.RuntimeInstaller
	operations         control.Operations
	commandBus         *store.CommandBus
	maintenance        control.MaintenanceService
	wsKeepalive        WebSocketKeepaliveConfig
	lifecycleCtx       context.Context
	lifecycleCancel    context.CancelFunc
	closeOnce          sync.Once
	webSocketMu        sync.Mutex
	webSocketConns     map[net.Conn]struct{}
	webSocketWG        sync.WaitGroup
	webSocketsClosed   bool
	account            *account.Store
	loginMu            sync.Mutex
	logins             map[[sha256.Size]byte]*loginSession
	desktopSession     *DesktopSession
	firstRunSetup      func(username, password string, storage platform.HostConfigurationUpdate) error
	nativeHost         NativeHost
	serveUI            bool
	uiAssets           fs.FS
	allowDevScripts    bool
	launchService      *launch.Service
	launchRecovery     *launchrecovery.Manager
	benchmark          *benchmark.Service
	hostConfiguration  *platform.HostConfigurationService
	backendOverrides   control.BackendOverrides
	listenerAddr       string
}

func New(options Options) *Server {
	allowedOrigins := options.AllowedOrigins
	if len(allowedOrigins) == 0 && options.AccessPolicy == nil && options.DesktopSession == nil && options.UIAssets == nil {
		allowedOrigins = []string{
			"http://127.0.0.1:5173",
			"http://localhost:5173",
		}
	}

	originSet := make(map[string]struct{}, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		if normalized := normalizeOrigin(origin); normalized != "" {
			originSet[normalized] = struct{}{}
		}
	}
	logs := options.Logs
	if logs == nil {
		logs = NewLogBroadcaster(256)
	}
	statusEvents := options.StatusEvents
	if statusEvents == nil {
		statusEvents = NewStatusBroadcaster()
	}
	hardwareCollector := options.HardwareCollector
	switch {
	case hardwareCollector != nil:
		hardwareCollector = hardware.NewCache(hardwareCollector.Inventory)
	case options.LaunchService != nil:
		hardwareCollector = options.LaunchService
	default:
		hardwareCollector = hardware.NewCache(hardware.NewCollector().Inventory)
	}
	wsKeepalive := defaultWebSocketKeepaliveConfig()
	if options.WebSocketKeepalive != nil {
		wsKeepalive = *options.WebSocketKeepalive
		if wsKeepalive.PingInterval <= 0 {
			wsKeepalive.PingInterval = defaultWebSocketKeepaliveConfig().PingInterval
		}
		if wsKeepalive.PongTimeout <= 0 {
			wsKeepalive.PongTimeout = defaultWebSocketKeepaliveConfig().PongTimeout
		}
	}
	lifecycleCtx, lifecycleCancel := context.WithCancel(context.Background())
	operationBus := options.CommandBus
	if operationBus == nil {
		operationBus = store.NewCommandBus(store.AppState{})
	}

	s := &Server{
		fileRunners:       options.FileRunners,
		proxy:             options.Proxy,
		allowedOrigins:    originSet,
		accessPolicy:      options.AccessPolicy,
		runtimeReporter:   options.RuntimeReporter,
		runtimeController: options.RuntimeController,
		runnerController:  options.RunnerController,
		logs:              logs,
		statusEvents:      statusEvents,
		backendReporter:   options.BackendReporter,
		backendConfigPath: options.BackendConfigPath,
		hardwareCollector: hardwareCollector,
		multimodalRunner:  options.MultimodalRunner,
		modelCatalog:      options.ModelCatalog,
		runtimeInstaller:  options.RuntimeInstaller,
		operations:        options.Operations,
		commandBus:        options.CommandBus,
		maintenance:       options.Maintenance,
		wsKeepalive:       wsKeepalive,
		lifecycleCtx:      lifecycleCtx,
		lifecycleCancel:   lifecycleCancel,
		webSocketConns:    make(map[net.Conn]struct{}),
		account:           options.Account,
		desktopSession:    options.DesktopSession,
		firstRunSetup:     options.FirstRunSetup,
		nativeHost:        options.NativeHost,
		serveUI:           options.ServeUI || options.UIAssets != nil,
		uiAssets:          options.UIAssets,
		allowDevScripts:   options.AllowDevScripts,
		launchService:     options.LaunchService,
		launchRecovery:    options.LaunchRecovery,
		benchmark:         options.Benchmark,
		hostConfiguration: options.HostConfiguration,
		backendOverrides:  options.BackendOverrides,
		listenerAddr:      strings.TrimSpace(options.ListenerAddr),
	}
	if s.account != nil {
		s.logins = make(map[[sha256.Size]byte]*loginSession)
		go s.watchLoginSessions()
	}
	if s.operations == nil {
		s.operations = control.NewOperations(control.OperationsOptions{
			Context:          lifecycleCtx,
			CommandBus:       operationBus,
			RunnerController: options.RunnerController,
			ModelCatalog:     options.ModelCatalog,
			RuntimeInstaller: options.RuntimeInstaller,
			Maintenance:      options.Maintenance,
			Benchmark:        options.Benchmark,
		})
	}
	s.wireProxyObservation()
	return s
}

func (s *Server) Close() {
	s.closeOnce.Do(func() {
		if s.desktopSession != nil {
			s.desktopSession.Close()
		}
		s.lifecycleCancel()
		if s.operations != nil {
			s.operations.Close()
		}

		s.webSocketMu.Lock()
		s.webSocketsClosed = true
		connections := make([]net.Conn, 0, len(s.webSocketConns))
		for conn := range s.webSocketConns {
			connections = append(connections, conn)
		}
		s.webSocketMu.Unlock()
		for _, conn := range connections {
			_ = conn.Close()
		}
		s.webSocketWG.Wait()
	})
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	if s.desktopSession != nil {
		mux.HandleFunc(DesktopSessionPath, s.desktopSession.handleExchange)
	}
	if s.serveUI {
		mux.Handle("/", spaHandler{assets: s.uiAssets, allowDevScripts: s.allowDevScripts})
	}
	if s.firstRunSetup != nil {
		mux.HandleFunc(healthPath, s.handleHealth)
		mux.HandleFunc(accountPath, s.handleAccount)
		mux.HandleFunc(hostConfigurationPath, s.handleFirstRunHostConfiguration)
		s.registerDesktopNativeRoutes(mux)
	} else {
		s.registerNativeRoutes(mux)
		if s.account != nil {
			mux.HandleFunc(accountPath, s.handleAccount)
			mux.HandleFunc(accountLoginPath, s.handleAccountLogin)
			mux.HandleFunc(accountTrustedLoginPath, s.handleAccountTrustedLogin)
			mux.HandleFunc(accountLogoutPath, s.handleAccountLogout)
			mux.HandleFunc(accountPasswordPath, s.handleAccountPassword)
			mux.HandleFunc(accountAPIKeyPath, s.handleAccountAPIKey)
		}
		mux.HandleFunc("/v1/", s.handleProxy)
		mux.HandleFunc("/v1", s.handleProxy)
	}

	return s.admitPeer(s.withCORS(s.authenticate(mux)))
}

func (s *Server) handleHardware(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodGet) {
		return
	}
	inventory, err := s.hardwareCollector.Inventory(r.Context())
	if err != nil {
		WriteActionAPIError(w, err)
		return
	}
	WriteActionJSON(w, inventory)
}

func (s *Server) handleBackendReadiness(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodGet) {
		return
	}
	inventory, err := s.hardwareCollector.Inventory(r.Context())
	if err != nil {
		WriteActionAPIError(w, err)
		return
	}
	status, err := runtimeconfig.Load(s.backendConfigPath)
	if err != nil {
		WriteActionAPIError(w, err)
		return
	}
	WriteActionJSON(w, backendreadiness.Evaluate(inventory, status))
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		WriteActionAPIError(w, ErrActionMethodNotAllowed)
		return
	}
	if s.modelCatalog != nil {
		inventory := s.modelCatalog.Inventory()
		if s.commandBus != nil {
			inventory = hideDismissedSuggestions(inventory, s.commandBus.DismissedModelSuggestions())
		}
		WriteActionJSON(w, inventory)
		return
	}
	if s.commandBus != nil {
		if err := s.refreshStateProjections(r.Context()); err != nil {
			WriteActionAPIError(w, fmt.Errorf("refresh state projections: %w", &ActionAPIError{Status: http.StatusInternalServerError, Message: err.Error(), Code: ErrCodeInternal}))
			return
		}
		state := s.commandBus.State()
		inventory := hideDismissedSuggestions(catalog.ModelInventory{
			Models:               state.Models.Models,
			Suggestions:          append([]catalog.Entry{}, state.Models.Models...),
			DefaultSetupModelIDs: catalog.DefaultSetupModelIDs(),
		}, state.DismissedModelSuggestions)
		WriteActionJSON(w, struct {
			Models               []catalog.Entry `json:"models"`
			Suggestions          []catalog.Entry `json:"suggestions"`
			DefaultSetupModelIDs []string        `json:"defaultSetupModelIDs"`
		}{
			Models:               inventory.Models,
			Suggestions:          inventory.Suggestions,
			DefaultSetupModelIDs: inventory.DefaultSetupModelIDs,
		})
		return
	}
	WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "model catalog is not configured"))
}

func (s *Server) handleRunners(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && s.commandBus != nil {
		s.handleGetStateRunners(w, r)
		return
	}
	if !requireJSONContentType(w, r, http.MethodGet, http.MethodPost) {
		return
	}
	body, err := readNativeRequestBody(w, r)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errNativeRequestTooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		WriteActionAPIError(w, actionAPIError(status, "read runner request"))
		return
	}

	writeRawAPIResponse(
		w,
		s.runnerAPIResponse(r.Context(), r.Method, r.URL.Path, body),
	)
}

func (s *Server) handleRunnerAction(w http.ResponseWriter, r *http.Request) {
	if !requireJSONContentType(w, r,
		http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodDelete,
	) {
		return
	}
	body, err := readNativeRequestBody(w, r)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errNativeRequestTooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		WriteActionAPIError(w, actionAPIError(status, "read runner request"))
		return
	}

	writeRawAPIResponse(
		w,
		s.runnerAPIResponse(r.Context(), r.Method, r.URL.Path, body),
	)
}

// requireJSONContentType applies the same lenient media-type rule as the
// REST shim: an absent header is accepted, a present non-JSON header is not.
// Unsupported methods are passed through so the route handler can return 405
// instead of 415.
func requireJSONContentType(w http.ResponseWriter, r *http.Request, allowed ...string) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	methodAllowed := len(allowed) == 0
	for _, method := range allowed {
		if r.Method == method {
			methodAllowed = true
			break
		}
	}
	if !methodAllowed {
		return true
	}
	contentType := r.Header.Get("Content-Type")
	if contentType == "" {
		return true
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil || !strings.EqualFold(mediaType, "application/json") {
		WriteActionAPIError(w, ErrActionUnsupportedMedia)
		return false
	}
	return true
}

type rawAPIResponse struct {
	status      int
	contentType string
	body        []byte
}

type openAIModelsResponse struct {
	Object string              `json:"object"`
	Data   []openAIModelRecord `json:"data"`
}

type openAIModelRecord struct {
	ID           string                   `json:"id"`
	Object       string                   `json:"object"`
	Created      int64                    `json:"created"`
	OwnedBy      string                   `json:"owned_by"`
	Architecture *openAIModelArchitecture `json:"architecture,omitempty"`
}

type openAIModelArchitecture struct {
	InputModalities  []string `json:"input_modalities"`
	OutputModalities []string `json:"output_modalities"`
}

type openAIErrorResponse struct {
	Error openAIError `json:"error"`
}

type openAIError struct {
	Message string  `json:"message"`
	Type    string  `json:"type"`
	Param   *string `json:"param"`
	Code    string  `json:"code"`
}

func (s *Server) runnerAPIResponse(
	ctx context.Context,
	method string,
	path string,
	body []byte,
) rawAPIResponse {
	if s.runnerController == nil {
		return actionAPIErrorResponse(
			http.StatusServiceUnavailable,
			"runner controller is not configured",
		)
	}

	switch {
	case path == "/g0litellama/v1/runners":
		return s.runnerCollectionAPIResponse(ctx, method, body)
	case strings.HasPrefix(path, "/g0litellama/v1/runners/"):
		return s.runnerResourceAPIResponse(ctx, method, path, body)
	default:
		return actionAPIErrorResponse(http.StatusNotFound, "not found")
	}
}

func (s *Server) runnerCollectionAPIResponse(
	ctx context.Context,
	method string,
	body []byte,
) rawAPIResponse {
	switch method {
	case http.MethodGet:
		return jsonAPIResponse(http.StatusOK, runnerSnapshotListResponseFromControl(s.runnerController.Snapshot()))
	case http.MethodPost:
		var spec runnerSpecRequest
		if err := json.Unmarshal(body, &spec); err != nil {
			return actionAPIErrorResponse(http.StatusBadRequest, "decode runner request")
		}
		runner, err := s.runRunnerOperation(ctx, func(request control.OperationRequest) (control.Operation, error) {
			return s.operations.CreateRunner(ctx, request, spec.toControl())
		})
		if err != nil {
			if errors.Is(err, errRunnerOperationPanicked) {
				return actionAPIErrorResponse(http.StatusInternalServerError, err.Error())
			}
			return actionAPIErrorResponse(http.StatusBadRequest, err.Error())
		}
		return jsonAPIResponse(
			http.StatusCreated,
			struct {
				Runner runnerSnapshotResponse `json:"runner"`
			}{
				Runner: runnerSnapshotResponseFromControl(runner),
			},
		)
	default:
		return actionAPIErrorResponse(http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) runnerResourceAPIResponse(
	ctx context.Context,
	method string,
	path string,
	body []byte,
) rawAPIResponse {
	if method == http.MethodPatch {
		id, ok := parseRunnerResourcePath(path)
		if !ok {
			return actionAPIErrorResponse(http.StatusNotFound, "not found")
		}
		var patch runnerPatchRequest
		if err := json.Unmarshal(body, &patch); err != nil {
			return actionAPIErrorResponse(http.StatusBadRequest, "decode runner patch")
		}
		runner, err := s.runRunnerOperation(ctx, func(request control.OperationRequest) (control.Operation, error) {
			return s.operations.UpdateRunner(ctx, request, id, patch.toControl())
		})
		if err != nil {
			if errors.Is(err, control.ErrRunnerNotFound) {
				return actionAPIErrorResponse(http.StatusNotFound, err.Error())
			}
			if errors.Is(err, errRunnerOperationPanicked) {
				return actionAPIErrorResponse(http.StatusInternalServerError, err.Error())
			}
			return actionAPIErrorResponse(http.StatusBadRequest, err.Error())
		}
		return jsonAPIResponse(
			http.StatusOK,
			struct {
				Runner runnerSnapshotResponse `json:"runner"`
			}{
				Runner: runnerSnapshotResponseFromControl(runner),
			},
		)
	}

	if method != http.MethodPost {
		return actionAPIErrorResponse(http.StatusMethodNotAllowed, "method not allowed")
	}

	id, action, ok := parseRunnerActionPath(path)
	if !ok {
		return actionAPIErrorResponse(http.StatusNotFound, "not found")
	}

	var (
		runner control.RunnerSnapshot
		err    error
	)
	switch action {
	case "start", "stop", "restart", "close":
		runner, err = s.runRunnerOperation(ctx, func(request control.OperationRequest) (control.Operation, error) {
			return s.operations.RunnerAction(ctx, request, action, id)
		})
	case "route":
		var request struct {
			Role string `json:"role"`
		}
		if err := json.Unmarshal(body, &request); err != nil {
			return actionAPIErrorResponse(http.StatusBadRequest, "decode runner route request")
		}
		runner, err = s.runRunnerOperation(ctx, func(operationRequest control.OperationRequest) (control.Operation, error) {
			return s.operations.RouteRunner(ctx, operationRequest, request.Role, id)
		})
	default:
		return actionAPIErrorResponse(http.StatusNotFound, "not found")
	}
	if err != nil {
		if errors.Is(err, control.ErrRunnerNotFound) {
			return actionAPIErrorResponse(http.StatusNotFound, err.Error())
		}
		if errors.Is(err, errRunnerOperationPanicked) {
			return actionAPIErrorResponse(http.StatusInternalServerError, err.Error())
		}
		if action == "route" {
			return actionAPIErrorResponse(http.StatusBadRequest, err.Error())
		}
		return actionAPIErrorResponse(http.StatusBadGateway, err.Error())
	}

	return jsonAPIResponse(
		http.StatusOK,
		struct {
			Runner runnerSnapshotResponse `json:"runner"`
		}{
			Runner: runnerSnapshotResponseFromControl(runner),
		},
	)
}

func parseRunnerResourcePath(path string) (string, bool) {
	trimmed := strings.TrimPrefix(path, "/g0litellama/v1/runners/")
	if trimmed == "" || strings.Contains(trimmed, "/") {
		return "", false
	}

	id, err := url.PathUnescape(trimmed)
	if err != nil || strings.TrimSpace(id) == "" {
		return "", false
	}
	return id, true
}

func parseRunnerActionPath(path string) (string, string, bool) {
	trimmed := strings.TrimPrefix(path, "/g0litellama/v1/runners/")
	parts := strings.Split(trimmed, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}

	id, err := url.PathUnescape(parts[0])
	if err != nil || strings.TrimSpace(id) == "" {
		return "", "", false
	}
	return id, parts[1], true
}

func jsonAPIResponse(status int, value any) rawAPIResponse {
	body, err := json.Marshal(value)
	if err != nil {
		return textAPIResponse(http.StatusInternalServerError, "encode response\n")
	}
	return rawAPIResponse{
		status:      status,
		contentType: "application/json",
		body:        append(body, '\n'),
	}
}

func textAPIResponse(status int, body string) rawAPIResponse {
	return rawAPIResponse{
		status:      status,
		contentType: "text/plain; charset=utf-8",
		body:        []byte(body),
	}
}

func openAIErrorAPIResponse(status int, message string) rawAPIResponse {
	return jsonAPIResponse(status, openAIErrorResponse{
		Error: openAIError{
			Message: message,
			Type:    openAIErrorType(status),
			Code:    actionAPIErrorCode(status),
		},
	})
}

func openAIErrorType(status int) string {
	if status == http.StatusUnauthorized {
		return "authentication_error"
	}
	if status >= 500 {
		return "api_error"
	}
	return "invalid_request_error"
}

var errRunnerOperationPanicked = errors.New("runner operation panicked")

func (s *Server) runRunnerOperation(ctx context.Context, start func(control.OperationRequest) (control.Operation, error)) (control.RunnerSnapshot, error) {
	if s.operations == nil {
		return control.RunnerSnapshot{}, errors.New("operations are not configured")
	}
	actionID, err := generateID()
	if err != nil {
		return control.RunnerSnapshot{}, fmt.Errorf("generate action id: %w", err)
	}
	op, err := start(control.OperationRequest{ID: actionID, Source: store.SourceAPI})
	if err != nil {
		return control.RunnerSnapshot{}, err
	}
	op.Start()
	var result control.OperationResult
	select {
	case result = <-op.Done:
	case <-ctx.Done():
		go func() {
			<-op.Done
			op.Finish()
		}()
		return control.RunnerSnapshot{}, ctx.Err()
	}
	op.Finish()
	var panicErr *control.OperationPanicError
	if errors.As(result.Err, &panicErr) {
		// Operation panics are captured so they can be reported as results;
		// re-panicking here would drop the HTTP connection (and the WebSocket
		// tunnel carrying it) instead of returning a structured error.
		return control.RunnerSnapshot{}, errRunnerOperationPanicked
	}
	return result.Runner, result.Err
}

func (s *Server) openAIModelsAPIResponse(method string) rawAPIResponse {
	if method != http.MethodGet {
		return openAIErrorAPIResponse(http.StatusMethodNotAllowed, "method not allowed")
	}
	if s.runnerController == nil {
		return openAIErrorAPIResponse(http.StatusBadGateway, "runner controller is not configured")
	}

	snapshot := s.runnerController.Snapshot()
	runnersByID := map[string]control.RunnerSnapshot{}
	for _, runner := range snapshot.Runners {
		runnersByID[runner.ID] = runner
	}
	seen := map[string]bool{}
	models := []openAIModelRecord{}
	for _, role := range []string{"main", "embedding", "reranking"} {
		runner := runnersByID[snapshot.Routes[role]]
		modelID := strings.TrimSpace(runner.ModelID)
		if modelID == "" {
			modelID = strings.TrimSpace(runner.ID)
		}
		if modelID == "" || seen[modelID] {
			continue
		}
		seen[modelID] = true
		models = append(models, openAIModelRecord{
			ID:      modelID,
			Object:  "model",
			OwnedBy: "g0litellama",
		})
	}
	models = appendDecisionModels(models, snapshot.Runners)
	return jsonAPIResponse(http.StatusOK, openAIModelsResponse{
		Object: "list",
		Data:   models,
	})
}

func writeRawAPIResponse(w http.ResponseWriter, response rawAPIResponse) {
	w.Header().Set("content-type", response.contentType)
	w.WriteHeader(response.status)
	if len(response.body) == 0 {
		return
	}
	_, _ = w.Write(response.body)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodGet) {
		return
	}
	WriteActionJSON(w, map[string]bool{"ok": true})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodGet) {
		return
	}
	w.Header().Set("content-type", "application/json")
	response := s.statusResponse(r.Context())
	if err := json.NewEncoder(w).Encode(response); err != nil {
		WriteActionAPIError(w, actionAPIError(http.StatusInternalServerError, "encode status response"))
	}
}

func (s *Server) statusResponse(ctx context.Context) StatusResponse {
	state := "available"
	detail := "g0liteLLaMa ready. Backend probing is pending."
	var runtimeStatus *runtimeStatusResponse
	runtimeState := ""
	var serviceRoutes map[string]serviceRouteStatus

	if s.fileRunners != nil && s.runnerController != nil {
		snapshot := s.runnerController.Snapshot()
		serviceRoutes = make(map[string]serviceRouteStatus, 4)
		for _, role := range []string{"main", "embedding", "reranking", proxyroute.RoleDecision} {
			serviceRoutes[role] = serviceRouteStatus{Selected: snapshot.SelectedRoutes[role], Active: snapshot.Routes[role]}
		}
		if len(snapshot.Routes) == 0 {
			state = "unavailable"
			detail = "Headless service is listening. No inference role is ready."
		} else {
			detail = "Headless service is listening. Active inference routes are ready."
		}
	} else if nextStatus, ok := s.runtimeStatus(); ok {
		responseStatus := runtimeStatusResponseFromControl(nextStatus)
		runtimeStatus = &responseStatus
		runtimeState = nextStatus.State
		if nextStatus.Detail != "" {
			detail = nextStatus.Detail
		}
		state = runtimeAvailability(nextStatus.State)
	}

	if s.proxy != nil {
		if lastErr := s.proxy.LastError(); lastErr != "" {
			detail = strings.TrimSpace(detail + " last upstream error: " + lastErr)
		}
	}

	persistence := "memory"
	persistenceError := ""
	if s.commandBus != nil && s.commandBus.HasEventLog() {
		persistence = "sqlite"
		if err := s.commandBus.PersistenceError(); err != nil {
			persistenceError = err.Error()
		}
	}
	backends := s.backendStatuses(ctx, runtimeState)
	for index := range backends {
		backends[index].Detail = publicDiagnosticText(backends[index].Detail)
	}

	return StatusResponse{
		State:            state,
		Backends:         backends,
		Detail:           publicDiagnosticText(detail),
		Persistence:      persistence,
		PersistenceError: persistenceError,
		Runtime:          runtimeStatus,
		Capabilities:     s.capabilities(runtimeState, backends),
		ServiceRoutes:    serviceRoutes,
	}
}

func (s *Server) runtimeStatus() (control.RuntimeStatus, bool) {
	if s.runtimeController != nil {
		status := s.runtimeController.Status()
		if s.logs != nil && status.LogSequence == 0 {
			status.LogSequence = s.logs.LatestSeq()
		}
		return status, true
	}
	if s.runtimeReporter != nil {
		status := s.runtimeReporter()
		if s.logs != nil && status.LogSequence == 0 {
			status.LogSequence = s.logs.LatestSeq()
		}
		return status, true
	}

	return control.RuntimeStatus{}, false
}

func (s *Server) handleProxy(w http.ResponseWriter, r *http.Request) {
	cleanPath := path.Clean(r.URL.Path)
	if !isOpenAIPath(cleanPath) {
		http.Error(w, "invalid OpenAI proxy path", http.StatusBadRequest)
		return
	}
	if cleanPath == proxyroute.DecisionPath {
		s.handleDecision(w, r, false)
		return
	}
	if r.URL.Path == "/v1/models" && (s.runnerController != nil || s.proxy == nil) {
		writeRawAPIResponse(w, s.openAIModelsAPIResponse(r.Method))
		return
	}
	if r.URL.Path == "/v1/rerank" && s.handleMainModelRerank(w, r) {
		return
	}
	if s.proxy == nil {
		http.Error(w, "upstream proxy is not configured", http.StatusBadGateway)
		return
	}
	target, identity, available, err := s.proxy.ResolveRunnerTarget(r)
	if !available {
		http.Error(w, "no routed runner for "+r.URL.Path, http.StatusNotImplemented)
		return
	}
	if err != nil {
		http.Error(w, "invalid upstream target", http.StatusBadGateway)
		return
	}
	if runnerInferenceTargetIsSelf(r, s.listenerAddr, target.String()) {
		http.Error(w, errRunnerSelfRoute.Error(), http.StatusLoopDetected)
		return
	}

	if r.Method == http.MethodPost && r.URL.Path == "/v1/embeddings" {
		body, bodyErr := readEmbeddingRequestBody(w, r)
		if bodyErr == nil {
			body, bodyErr = normalizeEmbeddingRequest(body, r.Header.Get("Content-Type"), identity)
		}
		if bodyErr != nil {
			writeRawAPIResponse(w, openAIErrorAPIResponse(bodyErr.Status, bodyErr.Message))
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
	}
	if r.Method == http.MethodPost && r.URL.Path == "/v1/rerank" && isManagedQwenVLReranker(identity) {
		body, err := readNativeRequestBody(w, r)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, errNativeRequestTooLarge) {
				status = http.StatusRequestEntityTooLarge
			}
			writeRawAPIResponse(w, openAIErrorAPIResponse(status, err.Error()))
			return
		}
		body, bodyErr := normalizeQwenVLRerankRequest(body, r.Header.Get("Content-Type"))
		if bodyErr != nil {
			writeRawAPIResponse(w, openAIErrorAPIResponse(bodyErr.Status, bodyErr.Message))
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
	}
	s.proxy.ServeResolvedTarget(w, r, target)
}

func isOpenAIPath(requestPath string) bool {
	return requestPath == "/v1" || strings.HasPrefix(requestPath, "/v1/")
}

func (s *Server) handleModelDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		WriteActionAPIError(w, ErrActionMethodNotAllowed)
		return
	}
	if s.modelCatalog == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "model catalog is not configured"))
		return
	}

	var request catalog.DownloadRequest
	if err := decodeNativeRequestJSON(w, r, &request); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errNativeRequestTooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		WriteActionAPIError(w, actionAPIError(status, "decode model download request"))
		return
	}
	if strings.TrimSpace(request.ID) == "" {
		WriteActionAPIError(w, actionAPIError(http.StatusBadRequest, "model id is required"))
		return
	}
	if err := catalog.ValidateDownloadSource(request.Source); err != nil {
		WriteActionAPIError(w, actionAPIError(http.StatusBadRequest, err.Error()))
		return
	}
	entry, err := s.modelCatalog.PreflightDownload(request.ID)
	if err != nil {
		status := http.StatusBadRequest
		if entry.State == catalog.StateDownloading || errors.Is(err, catalog.ErrModelDestinationOccupied) {
			status = http.StatusConflict
		}
		WriteActionAPIError(w, actionAPIError(status, err.Error()))
		return
	}

	if s.operations == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "operations are not configured"))
		return
	}
	id, err := generateID()
	if err != nil {
		WriteActionAPIError(w, actionAPIError(http.StatusInternalServerError, "generate action id"))
		return
	}
	op, err := s.operations.DownloadModel(r.Context(), control.OperationRequest{ID: id, Source: store.SourceAPI}, request)
	if err == nil {
		op.Start()
		go finishOperation(op)
		WriteActionJSONStatus(w, http.StatusAccepted, struct {
			ActionID store.ActionID      `json:"actionId"`
			TaskID   store.TaskID        `json:"taskId"`
			Revision store.StateRevision `json:"revision"`
		}{ActionID: op.ActionID, TaskID: op.TaskID, Revision: op.Revision})
		return
	}
	if errors.Is(err, catalog.ErrInvalidDownloadSource) {
		WriteActionAPIError(w, actionAPIError(http.StatusBadRequest, err.Error()))
		return
	}
	WriteActionAPIError(w, operationActionAPIError(err))
}

func (s *Server) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		allowed := s.isAllowedOrigin(origin, r.Host)
		if origin != "" && !allowed {
			http.Error(w, "origin is not allowed", http.StatusForbidden)
			return
		}
		if allowed {
			w.Header().Set("Access-Control-Allow-Origin", normalizeOrigin(origin))
			w.Header().Set("Vary", "Origin")
			if s.account != nil || s.desktopSession != nil {
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Access-Control-Allow-Headers", "authorization,content-type")
			} else {
				w.Header().Set("Access-Control-Allow-Headers", "content-type")
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PUT,PATCH,DELETE,OPTIONS")
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func (s *Server) isAllowedOrigin(origin, host string) bool {
	normalized := normalizeOrigin(origin)
	if normalized == "" {
		return false
	}

	if _, ok := s.allowedOrigins[normalized]; ok {
		return true
	}
	parsed, err := url.Parse(origin)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") &&
		parsed.Host != "" && strings.EqualFold(parsed.Host, host) && parsed.User == nil &&
		parsed.EscapedPath() == "" && parsed.RawQuery == "" && !parsed.ForceQuery && !strings.Contains(origin, "#")
}

func normalizeOrigin(origin string) string {
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	if strings.HasPrefix(origin, "http://") {
		origin = strings.TrimSuffix(origin, ":80")
	}
	return origin
}
