package control

import (
	"errors"
	"fmt"
	"strings"
)

type RunnerInferenceKind string

const (
	RunnerInferenceChat       RunnerInferenceKind = "chat"
	RunnerInferenceEmbeddings RunnerInferenceKind = "embeddings"
	RunnerInferenceRerank     RunnerInferenceKind = "rerank"
)

var (
	ErrRunnerExternal     = errors.New("external runner is not eligible for targeted inference")
	ErrRunnerStopped      = errors.New("runner is not running")
	ErrRunnerUnready      = errors.New("runner is not ready")
	ErrRunnerIncompatible = errors.New("runner role is incompatible with inference operation")
)

// ResolveRunnerInference resolves an exact registered runner without changing
// any role route. A transient health failure remains eligible until the
// supervisor's failure threshold changes the runner state.
func ResolveRunnerInference(snapshot RunnerSnapshotResponse, id string, kind RunnerInferenceKind) (RunnerSnapshot, error) {
	id = strings.TrimSpace(id)
	for _, runner := range snapshot.Runners {
		if runner.ID != id {
			continue
		}
		if !runner.Launch {
			return RunnerSnapshot{}, fmt.Errorf("%w: %q", ErrRunnerExternal, id)
		}
		if runner.State != "running" {
			return RunnerSnapshot{}, fmt.Errorf("%w: %q", ErrRunnerStopped, id)
		}
		if (runner.Health != "healthy" && runner.Health != "degraded") || strings.TrimSpace(runner.Upstream) == "" {
			return RunnerSnapshot{}, fmt.Errorf("%w: %q", ErrRunnerUnready, id)
		}
		if !runnerSupportsInference(runner.Role, kind) {
			return RunnerSnapshot{}, fmt.Errorf("%w: %q cannot serve %s", ErrRunnerIncompatible, id, kind)
		}
		return runner, nil
	}
	return RunnerSnapshot{}, fmt.Errorf("%w: %q", ErrRunnerNotFound, id)
}

func runnerSupportsInference(role string, kind RunnerInferenceKind) bool {
	switch kind {
	case RunnerInferenceChat:
		return role == "main"
	case RunnerInferenceEmbeddings:
		return role == "embedding"
	case RunnerInferenceRerank:
		return role == "reranking" || role == "main"
	default:
		return false
	}
}
