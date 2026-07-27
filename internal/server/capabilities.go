package server

import (
	"context"
	"time"

	"g0litellama/internal/platform"
)

const backendStatusCacheTTL = 5 * time.Second

type Capabilities struct {
	Multimodal CapabilityStatus `json:"multimodal"`
}

type CapabilityStatus struct {
	State         string   `json:"state"`
	Endpoint      string   `json:"endpoint,omitempty"`
	Detail        string   `json:"detail,omitempty"`
	ImageBackends []string `json:"imageBackends,omitempty"`
	AudioBackends []string `json:"audioBackends,omitempty"`
}

func (s *Server) capabilities(runtimeState string) Capabilities {
	state := "unavailable"
	detail := "Multimodal runner is not configured."
	if s.multimodalRunner != nil {
		state = "available"
		detail = "Use LiteRT-LM CLI attachments for native image and audio prompts."
	}
	if isUnavailableRuntimeState(runtimeState) {
		state = "unavailable"
		detail = "LiteRT-LM runtime is not available."
	}

	return Capabilities{
		Multimodal: CapabilityStatus{
			State:         state,
			Endpoint:      "/g0litellama/v1/multimodal",
			Detail:        detail,
			ImageBackends: []string{"cpu", "gpu"},
			AudioBackends: []string{"cpu", "gpu"},
		},
	}
}

func (s *Server) backendStatuses(ctx context.Context, runtimeState string) []BackendStatus {
	if s.backendReporter != nil && !isUnavailableRuntimeState(runtimeState) {
		if statuses, ok := s.cachedBackendStatuses(ctx); ok {
			return statuses
		}
	}

	evidence := platform.BackendEvidenceForRuntime(runtimeState)
	statuses := make([]BackendStatus, 0, len(evidence))

	for _, item := range evidence {
		statuses = append(statuses, BackendStatus{
			Backend: item.Backend,
			State:   item.State,
			Detail:  item.Detail,
		})
	}

	return statuses
}

func (s *Server) cachedBackendStatuses(ctx context.Context) ([]BackendStatus, bool) {
	now := time.Now()

	s.backendStatusMu.Lock()
	if len(s.backendStatusCache) > 0 {
		statuses := cloneBackendStatuses(s.backendStatusCache)
		stale := now.Sub(s.backendStatusAt) >= backendStatusCacheTTL
		if stale && !s.backendStatusBusy {
			s.backendStatusBusy = true
			go s.refreshBackendStatuses(s.lifecycleCtx)
		}
		s.backendStatusMu.Unlock()
		return statuses, true
	}
	if s.backendStatusBusy {
		s.backendStatusMu.Unlock()
		return nil, false
	}
	s.backendStatusBusy = true
	s.backendStatusMu.Unlock()

	return s.refreshBackendStatuses(ctx)
}

func (s *Server) refreshBackendStatuses(ctx context.Context) ([]BackendStatus, bool) {
	statuses, err := s.backendReporter(ctx)

	s.backendStatusMu.Lock()
	defer s.backendStatusMu.Unlock()
	defer func() {
		s.backendStatusBusy = false
	}()

	if err != nil || len(statuses) == 0 {
		return cloneBackendStatuses(s.backendStatusCache), len(s.backendStatusCache) > 0
	}

	s.backendStatusCache = cloneBackendStatuses(statuses)
	s.backendStatusAt = time.Now()
	return cloneBackendStatuses(s.backendStatusCache), true
}

func cloneBackendStatuses(statuses []BackendStatus) []BackendStatus {
	if len(statuses) == 0 {
		return nil
	}
	cloned := make([]BackendStatus, len(statuses))
	copy(cloned, statuses)
	return cloned
}

// runtimeAvailability maps a runner lifecycle state to the availability value
// reported by /g0litellama/v1/status. Readiness is an explicit allowlist so an
// unrecognised or not-yet-ready state reports the core as unavailable instead
// of silently claiming it is ready.
//
// The states are spelled out rather than taken from internal/supervisor because
// that package's own tests import this one, so importing it here would be a
// cycle. runtime_state_test.go pins these strings to the supervisor constants.
func runtimeAvailability(state string) string {
	switch state {
	case "running", "external":
		return "available"
	case "starting":
		return "starting"
	case "":
		// No runtime is reporting at all; keep the process-level default.
		return "available"
	default:
		return "unavailable"
	}
}

func isUnavailableRuntimeState(state string) bool {
	return runtimeAvailability(state) == "unavailable"
}
