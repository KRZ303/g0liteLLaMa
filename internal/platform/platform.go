package platform

import (
	"fmt"
	"strings"

	"g0litellama/internal/runtimeconfig"
)

const (
	DefaultListenAddr  = "127.0.0.1:9379"
	DefaultUpstreamURL = "http://127.0.0.1:9381"
)

type BackendEvidence struct {
	Backend string
	State   string
	Detail  string
}

func BackendEvidenceForRuntime(runtimeState string) []BackendEvidence {
	litertBackendState := "unknown"
	litertBackendDetail := "No live LiteRT-LM model probe evidence is available. Run a backend probe with a model."

	switch runtimeState {
	case "unavailable", "exited", "stopped", "created":
		litertBackendState = "unavailable"
		litertBackendDetail = "LiteRT-LM runtime is not available."
	}

	return []BackendEvidence{
		{Backend: "cpu", State: litertBackendState, Detail: litertBackendDetail},
		{Backend: "gpu", State: litertBackendState, Detail: litertBackendDetail},
		{Backend: "npu", State: litertBackendState, Detail: litertBackendDetail},
		{Backend: "cuda", State: "not-a-litert-backend", Detail: "CUDA is probe-only for this g0liteLLaMa."},
	}
}

func BackendEvidenceFromProbes(status runtimeconfig.Status) []BackendEvidence {
	return []BackendEvidence{
		backendEvidenceFromProbe(status, "cpu"),
		backendEvidenceFromProbe(status, "gpu"),
		backendEvidenceFromProbe(status, "npu"),
		{Backend: "cuda", State: "not-a-litert-backend", Detail: "CUDA is probe-only for this g0liteLLaMa."},
	}
}

func backendEvidenceFromProbe(status runtimeconfig.Status, backend string) BackendEvidence {
	result, ok := status.Result("litert", backend)
	if !ok {
		return BackendEvidence{
			Backend: backend,
			State:   "unknown",
			Detail:  "No live LiteRT-LM model probe evidence is available. Run a " + backend + " probe with a model.",
		}
	}
	if evidence, authoritative := status.AuthoritativeResult("litert", backend); authoritative {
		result = evidence
	}
	missing := make([]string, 0, 2)
	if strings.TrimSpace(result.Model) == "" {
		missing = append(missing, "model")
	}
	if strings.TrimSpace(result.Tested) == "" {
		missing = append(missing, "test time")
	}
	if _, authoritative := status.AuthoritativeResult("litert", backend); authoritative && len(missing) == 0 {
		return BackendEvidence{
			Backend: backend,
			State:   "available",
			Detail:  fmt.Sprintf("LiteRT-LM %s passed a live model probe for %s at %s.", backend, result.Model, result.Tested),
		}
	}
	if len(missing) > 0 {
		return BackendEvidence{
			Backend: backend,
			State:   "unavailable",
			Detail:  fmt.Sprintf("LiteRT-LM %s probe is incomplete: missing %s. Run a live model probe.", backend, strings.Join(missing, " and ")),
		}
	}

	detail := strings.TrimSpace(result.Output)
	if detail == "" {
		detail = "the probe did not report a diagnostic"
	}
	return BackendEvidence{
		Backend: backend,
		State:   "unavailable",
		Detail:  fmt.Sprintf("LiteRT-LM %s live model probe failed: %s. Rerun the probe after correcting the failure.", backend, detail),
	}
}
