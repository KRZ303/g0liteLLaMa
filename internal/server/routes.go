package server

import "net/http"

type nativeRouteSpec struct {
	path    string
	handler func(*Server, http.ResponseWriter, *http.Request)
}

func nativeRouteSpecs() []nativeRouteSpec {
	return []nativeRouteSpec{
		{"/g0litellama/v1/health", (*Server).handleHealth},
		{"/g0litellama/v1/host-configuration", (*Server).handleHostConfiguration},
		{"/g0litellama/v1/status", (*Server).handleStatus},
		{"/g0litellama/v1/hardware", (*Server).handleHardware},
		{"/g0litellama/v1/backend-readiness", (*Server).handleBackendReadiness},
		{"/g0litellama/v1/backend-overrides", (*Server).handleBackendOverride},
		{"/g0litellama/v1/backend-probes", (*Server).handleBackendProbe},
		{"/g0litellama/v1/benchmarks/{id}", (*Server).handleBenchmarkResult},
		{"/g0litellama/v1/benchmarks", (*Server).handleBenchmarks},
		{"/g0litellama/v1/launch/discovery", (*Server).handleLaunchDiscovery},
		{"/g0litellama/v1/launch/plans", (*Server).handleLaunchPlans},
		{"/g0litellama/v1/launch/profiles/reset", (*Server).handleLaunchProfileReset},
		{"/g0litellama/v1/launch/profiles", (*Server).handleLaunchProfiles},
		{"/g0litellama/v1/launch/recovery/{confirmationId}", (*Server).handleLaunchRecover},
		{"/g0litellama/v1/launch/recovery", (*Server).handleLaunchRecoveryCandidates},
		{"/g0litellama/v1/launches", (*Server).handleLaunch},
		{"/g0litellama/v1/ws", (*Server).handleWebSocket},
		{"/g0litellama/v1/multimodal", (*Server).handleMultimodal},
		{"/g0litellama/v1/models/download", (*Server).handleModelDownload},
		{"/g0litellama/v1/models/huggingface/resolve", (*Server).handleHuggingFaceResolve},
		{"/g0litellama/v1/models/huggingface/download", (*Server).handleHuggingFaceDownload},
		{"/g0litellama/v1/models/delete", (*Server).handleModelDelete},
		{"/g0litellama/v1/models/dismiss", (*Server).handleModelSuggestionDismiss},
		{"/g0litellama/v1/models", (*Server).handleModels},
		{"/g0litellama/v1/maintenance/reset", (*Server).handleMaintenanceReset},
		{"/g0litellama/v1/runtime-installs/{key}/install", (*Server).handleRuntimeInstall},
		{"/g0litellama/v1/runtime-installs/{key}/select", (*Server).handleRuntimeSelect},
		{"/g0litellama/v1/runtime-installs/{key}", (*Server).handleRuntimeInstallResource},
		{"/g0litellama/v1/runtime-installs", (*Server).handleRuntimeInstalls},
		{"/g0litellama/v1/runners/{id}/file-definition", (*Server).handleFileRunner},
		{"/g0litellama/v1/runners/{id}/chat/completions", (*Server).handleRunnerChat},
		{"/g0litellama/v1/runners/{id}/embeddings", (*Server).handleRunnerEmbeddings},
		{"/g0litellama/v1/runners/{id}/rerank", (*Server).handleRunnerRerank},
		{"/g0litellama/v1/runners/{id}/systemone", (*Server).handleRunnerDecision},
		{"/g0litellama/v1/runners/{id}/start", (*Server).handleRESTRunnerStart},
		{"/g0litellama/v1/runners/", (*Server).handleRunnerAction},
		{"/g0litellama/v1/runners", (*Server).handleRunners},
		{"/g0litellama/v1/events/stream", (*Server).handleEventStream},
		{"/g0litellama/v1/events", (*Server).handleGetEvents},
		{"/g0litellama/v1/actions", (*Server).handleActionDispatch},
		{"/g0litellama/v1/chat/sessions/{id}/select", (*Server).handleRESTChatSessionSelect},
		{"/g0litellama/v1/chat/sessions/{id}", (*Server).handleRESTChatSession},
		{"/g0litellama/v1/chat/sessions", (*Server).handleRESTChatSessions},
		{"/g0litellama/v1/state/chat/sessions/{id}", (*Server).handleGetChatSession},
		{"/g0litellama/v1/state/runners", (*Server).handleGetStateRunners},
		{"/g0litellama/v1/state/models", (*Server).handleGetStateModels},
		{"/g0litellama/v1/state", (*Server).handleGetState},
		{"/g0litellama/v1/tasks/{id}/cancel", (*Server).handleRESTTaskCancel},
		{"/g0litellama/v1/tasks/{id}", (*Server).handleGetTask},
		{"/g0litellama/v1/settings", (*Server).handleGetSettings},
	}
}

func (s *Server) registerNativeRoutes(mux *http.ServeMux) {
	for _, route := range nativeRouteSpecs() {
		route := route
		mux.HandleFunc(route.path, func(w http.ResponseWriter, r *http.Request) {
			route.handler(s, w, r)
		})
	}
	s.registerDesktopNativeRoutes(mux)
}

// registerDesktopNativeRoutes adds the shell-only routes. A page hosted by the
// desktop shell loads from the core origin and cannot use shell IPC, so the
// native commands are ordinary core routes.
func (s *Server) registerDesktopNativeRoutes(mux *http.ServeMux) {
	if s.nativeHost == nil {
		return
	}
	mux.HandleFunc(nativeSelectDirectoryPath, func(w http.ResponseWriter, r *http.Request) {
		s.handleNativeSelectDirectory(w, r)
	})
	mux.HandleFunc(nativeQuitPath, func(w http.ResponseWriter, r *http.Request) {
		s.handleNativeQuit(w, r)
	})
}
