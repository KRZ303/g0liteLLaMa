package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"g0litellama/internal/platform"
	"g0litellama/internal/supervisor"
)

// allRuntimeStates is every state a runner can report, so availability mapping
// is asserted exhaustively instead of only for the states that happen to be
// listed in isUnavailableRuntimeState.
var allRuntimeStates = []supervisor.State{
	supervisor.StateCreated,
	supervisor.StateExternal,
	supervisor.StateStarting,
	supervisor.StateRunning,
	supervisor.StateStopped,
	supervisor.StateExited,
	supervisor.StateUnavailable,
}

func statusForRuntimeState(t *testing.T, state string) StatusResponse {
	t.Helper()

	handler := New(Options{
		RuntimeReporter: func() RuntimeStatus {
			return RuntimeStatus{State: state, Detail: "fixture"}
		},
	}).Handler()

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status code = %d, want 200: %s", recorder.Code, recorder.Body.String())
	}
	var body StatusResponse
	if err := json.NewDecoder(recorder.Body).Decode(&body); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	return body
}

func TestStatusStatePerRuntimeState(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		runtimeState supervisor.State
		want         string
	}{
		{supervisor.StateCreated, "unavailable"},
		{supervisor.StateExternal, "available"},
		{supervisor.StateStarting, "starting"},
		{supervisor.StateRunning, "available"},
		{supervisor.StateStopped, "unavailable"},
		{supervisor.StateExited, "unavailable"},
		{supervisor.StateUnavailable, "unavailable"},
	} {
		t.Run(string(testCase.runtimeState), func(t *testing.T) {
			t.Parallel()

			body := statusForRuntimeState(t, string(testCase.runtimeState))
			if body.State != testCase.want {
				t.Fatalf("runtime state %q reported status state %q, want %q", testCase.runtimeState, body.State, testCase.want)
			}
		})
	}
}

func TestStatusStateWithoutRuntimeReporterStaysAvailable(t *testing.T) {
	t.Parallel()

	handler := New(Options{}).Handler()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/status", nil))

	var body StatusResponse
	if err := json.NewDecoder(recorder.Body).Decode(&body); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if body.State != "available" {
		t.Fatalf("status state without a runtime reporter = %q, want available", body.State)
	}
}

func TestRuntimeAvailabilityAgreesWithBackendEvidence(t *testing.T) {
	t.Parallel()

	for _, state := range allRuntimeStates {
		t.Run(string(state), func(t *testing.T) {
			t.Parallel()

			serverUnavailable := isUnavailableRuntimeState(string(state))
			for _, evidence := range platform.BackendEvidenceForRuntime(string(state)) {
				if evidence.Backend == "cuda" {
					continue
				}
				evidenceUnavailable := evidence.State == "unavailable"
				if evidenceUnavailable != serverUnavailable {
					t.Fatalf("state %q: server unavailable = %t, platform %s evidence = %q", state, serverUnavailable, evidence.Backend, evidence.State)
				}
			}
		})
	}
}

func TestCapabilitiesAgreeWithReportedAvailability(t *testing.T) {
	t.Parallel()

	for _, state := range allRuntimeStates {
		t.Run(string(state), func(t *testing.T) {
			t.Parallel()

			body := statusForRuntimeState(t, string(state))
			wantCapability := "available"
			if body.State == "unavailable" {
				wantCapability = "unavailable"
			}
			if body.Capabilities.Multimodal.State == "available" && wantCapability != "available" {
				t.Fatalf("state %q: multimodal capability = %q, want %q", state, body.Capabilities.Multimodal.State, wantCapability)
			}
		})
	}
}
