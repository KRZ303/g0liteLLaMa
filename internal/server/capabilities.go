package server

import (
	"context"
	"net"
	"strconv"
	"strings"
	"time"

	"g0litellama/internal/control"
	"g0litellama/internal/platform"
	"g0litellama/internal/proxy"
	"g0litellama/internal/runtimeconfig"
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

func (s *Server) capabilities(_ string, _ []BackendStatus) Capabilities {
	state := "unavailable"
	detail := "No eligible multimodal runner has live backend evidence."
	imageEligible, audioEligible := map[string]bool{}, map[string]bool{}
	matchingEvidence := false
	evidence, err := runtimeconfig.Load(s.backendConfigPath)
	if err == nil && s.runnerController != nil {
		snapshot := s.runnerController.Snapshot()
		for _, candidate := range snapshot.Runners {
			runner, err := control.ResolveRunnerInference(snapshot, candidate.ID, control.RunnerInferenceChat)
			if err != nil || !strings.EqualFold(runner.Runtime, "litert") {
				continue
			}
			if !managedRunnerTarget(runner) {
				continue
			}
			imageBackend, audioBackend := runner.Backend, runner.Backend
			if runner.LiteRT != nil {
				if runner.LiteRT.VisionBackend != "" {
					imageBackend = runner.LiteRT.VisionBackend
				}
				if runner.LiteRT.AudioBackend != "" {
					audioBackend = runner.LiteRT.AudioBackend
				}
			}
			imageBackend = strings.ToLower(strings.TrimSpace(imageBackend))
			audioBackend = strings.ToLower(strings.TrimSpace(audioBackend))
			if result, ok := runnerBackendEvidence(runner, imageBackend, evidence); ok {
				matchingEvidence = true
				imageEligible[imageBackend] = imageEligible[imageBackend] || supportsModality(result, "image")
			}
			if result, ok := runnerBackendEvidence(runner, audioBackend, evidence); ok {
				matchingEvidence = true
				audioEligible[audioBackend] = audioEligible[audioBackend] || supportsModality(result, "audio")
			}
		}
	}
	imageBackends := eligibleBackendNames(imageEligible)
	audioBackends := eligibleBackendNames(audioEligible)
	if len(imageBackends) > 0 || len(audioBackends) > 0 {
		state = "available"
		detail = "A multimodal runner has modality-specific live backend evidence."
	} else if matchingEvidence {
		state = "unknown"
		detail = "The runner has live text inference evidence but no attachment inference evidence."
	}
	return Capabilities{
		Multimodal: CapabilityStatus{
			State:         state,
			Endpoint:      "/g0litellama/v1/multimodal",
			Detail:        detail,
			ImageBackends: imageBackends,
			AudioBackends: audioBackends,
		},
	}
}

func managedRunnerTarget(runner control.RunnerSnapshot) bool {
	target, err := proxy.ValidateTarget(runner.Upstream)
	if err != nil || target.Scheme != "http" || target.User != nil || target.Path != "" || target.RawQuery != "" || target.Fragment != "" {
		return false
	}
	want := net.JoinHostPort(strings.TrimSpace(runner.Host), strconv.Itoa(runner.Port))
	return runner.Port > 0 && strings.EqualFold(target.Host, want)
}

func runnerBackendEvidence(runner control.RunnerSnapshot, backend string, status runtimeconfig.Status) (runtimeconfig.BackendResult, bool) {
	result, ok := status.AuthoritativeResult("litert", backend)
	ok = ok && exactRunnerIdentity(runner.ModelPath, result.Model) &&
		exactRunnerIdentity(runner.ModelID, result.ModelID) &&
		exactRunnerIdentity(runner.Executable, result.RuntimeExecutable)
	return result, ok
}

func supportsModality(result runtimeconfig.BackendResult, want string) bool {
	for _, modality := range result.Modalities {
		if modality == want {
			return true
		}
	}
	return false
}

func exactRunnerIdentity(runnerValue, evidenceValue string) bool {
	runnerValue = strings.TrimSpace(runnerValue)
	return runnerValue != "" && runnerValue == strings.TrimSpace(evidenceValue)
}

func eligibleBackendNames(eligible map[string]bool) []string {
	var names []string
	for _, backend := range []string{"cpu", "gpu", "npu"} {
		if eligible[backend] {
			names = append(names, backend)
		}
	}
	return names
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
