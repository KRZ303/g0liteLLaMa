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

func isUnavailableRuntimeState(state string) bool {
	return state == "unavailable" || state == "exited"
}
