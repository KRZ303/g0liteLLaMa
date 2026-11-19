package runtimeinstaller

import (
	"slices"
	"strconv"

	"g0litellama/internal/backendreadiness"
	"g0litellama/internal/hardware"
	"g0litellama/internal/runtimeconfig"
)

// RecommendCandidates marks at most one host candidate per runtime.
func RecommendCandidates(candidates []Candidate, inventory hardware.Inventory) []Candidate {
	candidates = slices.Clone(candidates)
	detected := make(map[string]backendreadiness.Record)
	for _, record := range backendreadiness.Evaluate(inventory, runtimeconfig.Status{}).Backends {
		if record.Runtime == string(KindLlamaCPP) {
			detected[record.Backend] = record
		}
	}
	cudaMajor, _ := strconv.Atoi(detected["cuda"].Metadata["cudaDriverSupportedMajor"])
	priorities := []string{"metal", "cuda13", "cuda12", "gpu", "vulkan", "cpu"}
	liteRTRecommended := false
	llamaIndex, llamaPriority := -1, len(priorities)
	for index := range candidates {
		candidate := &candidates[index]
		candidate.Recommended = false
		if candidate.Kind == KindLiteRT {
			candidate.Recommended = !liteRTRecommended
			liteRTRecommended = true
			continue
		}
		if candidate.Kind != KindLlamaCPP || candidate.UnavailableReason != "" {
			continue
		}
		priority := slices.Index(priorities, candidate.Backend)
		if priority < 0 || priority >= llamaPriority {
			continue
		}
		backend := candidate.Backend
		switch backend {
		case "cuda13":
			if cudaMajor < 13 {
				continue
			}
			backend = "cuda"
		case "cuda12":
			if cudaMajor < 12 {
				continue
			}
			backend = "cuda"
		}
		state := detected[backend].DetectedState
		if state == backendreadiness.StateAvailable || state == backendreadiness.StateLikely {
			llamaIndex, llamaPriority = index, priority
		}
	}
	if llamaIndex >= 0 {
		candidates[llamaIndex].Recommended = true
	}
	return candidates
}
