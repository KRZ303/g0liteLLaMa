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
	RunnerInferenceDecision   RunnerInferenceKind = "decision"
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
		if err := runnerInferenceAvailability(runner, kind); err != nil {
			return RunnerSnapshot{}, err
		}
		return runner, nil
	}
	return RunnerSnapshot{}, fmt.Errorf("%w: %q", ErrRunnerNotFound, id)
}

// DecisionRunnerAvailable applies the same eligibility rules as exact-runner inference.
func DecisionRunnerAvailable(runner RunnerSnapshot) bool {
	return runnerInferenceAvailability(runner, RunnerInferenceDecision) == nil
}

func runnerInferenceAvailability(runner RunnerSnapshot, kind RunnerInferenceKind) error {
	if !runner.Launch {
		return fmt.Errorf("%w: %q", ErrRunnerExternal, runner.ID)
	}
	if runner.State != "running" {
		return fmt.Errorf("%w: %q", ErrRunnerStopped, runner.ID)
	}
	if (runner.Health != "healthy" && runner.Health != "degraded") || strings.TrimSpace(runner.Upstream) == "" {
		return fmt.Errorf("%w: %q", ErrRunnerUnready, runner.ID)
	}
	if !runnerSupportsInference(runner, kind) {
		return fmt.Errorf("%w: %q cannot serve %s", ErrRunnerIncompatible, runner.ID, kind)
	}
	if kind == RunnerInferenceDecision && runner.Capabilities["decisions"] != "true" {
		return fmt.Errorf("%w: %q", ErrRunnerUnready, runner.ID)
	}
	return nil
}

func runnerSupportsInference(runner RunnerSnapshot, kind RunnerInferenceKind) bool {
	switch kind {
	case RunnerInferenceChat:
		return runner.Role == "main"
	case RunnerInferenceEmbeddings:
		return runner.Role == "embedding"
	case RunnerInferenceRerank:
		return runner.Role == "reranking" || runner.Role == "main"
	case RunnerInferenceDecision:
		return runner.Role == "decision" && runner.Runtime == "llamacpp"
	default:
		return false
	}
}
