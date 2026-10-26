package supervisor

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

func resolveRunnerRuntimeDir(configured string) string {
	if configured != "" {
		return filepath.Clean(configured)
	}
	return filepath.Join(os.TempDir(), "g0litellama", "runners")
}

func (s *Supervisor) writeLiteRTRunnerConfig(snapshot RunnerSnapshot) (string, error) {
	settings := snapshot.LiteRT
	if settings == nil {
		return "", nil
	}
	path := settings.ConfigPath
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create LiteRT runner runtime directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", fmt.Errorf("secure LiteRT runner runtime directory: %w", err)
	}
	model := map[string]any{"backend": settings.Backend}
	defaults := make(map[string]bool, len(settings.UpstreamDefaults))
	for _, field := range settings.UpstreamDefaults {
		defaults[field] = true
	}
	if !defaults["maxNumTokens"] {
		model["max_num_tokens"] = settings.MaxNumTokens
	}
	if !defaults["cache"] {
		model["cache"] = settings.Cache
	}
	if !defaults["cpuThreadCount"] {
		model["cpu_thread_count"] = settings.CPUThreadCount
	}
	if !defaults["speculativeDecoding"] {
		model["speculative_decoding"] = settings.SpeculativeDecoding
	}
	if !defaults["activationDataType"] {
		model["activation_data_type"] = settings.ActivationDataType
	}
	if !defaults["visionBackend"] {
		model["vision_backend"] = settings.VisionBackend
	}
	if !defaults["audioBackend"] {
		model["audio_backend"] = settings.AudioBackend
	}
	if !defaults["thinking"] {
		model["thinking"] = settings.Thinking
	}
	if !defaults["thinkingBudget"] {
		model["thinking_budget"] = settings.ThinkingBudget
	}
	data, err := json.Marshal(map[string]any{"models": map[string]any{snapshot.ModelID: model}})
	if err != nil {
		return "", fmt.Errorf("encode LiteRT runner config: %w", err)
	}
	temporary, err := os.CreateTemp(dir, ".config-*")
	if err != nil {
		return "", fmt.Errorf("create LiteRT runner config: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return "", fmt.Errorf("secure LiteRT runner config: %w", err)
	}
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return "", fmt.Errorf("write LiteRT runner config: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return "", fmt.Errorf("close LiteRT runner config: %w", err)
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		if removeErr := os.Remove(path); removeErr != nil && !os.IsNotExist(removeErr) {
			return "", fmt.Errorf("replace LiteRT runner config: %w", err)
		}
		if err := os.Rename(temporaryPath, path); err != nil {
			return "", fmt.Errorf("replace LiteRT runner config: %w", err)
		}
	}
	return path, nil
}

func removeLiteRTRuntimeDir(settings *LiteRTSettings) error {
	if settings == nil || settings.ConfigPath == "" {
		return nil
	}
	dir := filepath.Dir(settings.ConfigPath)
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("remove LiteRT runner runtime directory: %w", err)
	}
	return nil
}

func cloneLiteRTSettings(settings *LiteRTSettings) *LiteRTSettings {
	if settings == nil {
		return nil
	}
	clone := *settings
	clone.UpstreamDefaults = append([]string(nil), settings.UpstreamDefaults...)
	return &clone
}
