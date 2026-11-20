package store

import "time"

const RunnerRegistryVersion = 1

// RunnerDefinition is durable runner intent and its first healthy check.
type RunnerDefinition struct {
	ID             string          `json:"id"`
	RunnerOrigin   string          `json:"runnerOrigin,omitempty"`
	SourcePath     string          `json:"sourcePath,omitempty"`
	Autostart      bool            `json:"autostart,omitempty"`
	Projector      string          `json:"projector,omitempty"`
	Runtime        string          `json:"runtime"`
	Role           string          `json:"role"`
	Backend        string          `json:"backend"`
	Device         string          `json:"device,omitempty"`
	Executable     string          `json:"executable,omitempty"`
	ModelPath      string          `json:"modelPath,omitempty"`
	ModelID        string          `json:"modelId,omitempty"`
	Host           string          `json:"host,omitempty"`
	Port           int             `json:"port,omitempty"`
	Launch         bool            `json:"launch"`
	FirstHealthyAt time.Time       `json:"firstHealthyAt,omitzero"`
	Upstream       string          `json:"upstream,omitempty"`
	Command        []string        `json:"command,omitempty"`
	Verbose        bool            `json:"verbose,omitempty"`
	RestartPolicy  string          `json:"restartPolicy,omitempty"`
	LiteRT         *LiteRTSettings `json:"litert,omitempty"`
}

type LiteRTSettings struct {
	Backend               string   `json:"backend"`
	MaxNumTokens          int      `json:"maxNumTokens"`
	Cache                 string   `json:"cache"`
	CachePath             string   `json:"cachePath"`
	CPUThreadCount        int      `json:"cpuThreadCount"`
	GPUDecodeStepsPerSync int      `json:"gpuDecodeStepsPerSync"`
	SpeculativeDecoding   bool     `json:"speculativeDecoding"`
	ActivationDataType    string   `json:"activationDataType"`
	VisionBackend         string   `json:"visionBackend"`
	AudioBackend          string   `json:"audioBackend"`
	Thinking              bool     `json:"thinking"`
	ThinkingBudget        int      `json:"thinkingBudget"`
	UpstreamDefaults      []string `json:"upstreamDefaults"`
}

// RunnerRegistry is the versioned durable runner configuration. Routes record
// explicit role selections; missing routes intentionally remain unselected.
type RunnerRegistry struct {
	Version                  int                `json:"version"`
	Runners                  []RunnerDefinition `json:"runners,omitempty"`
	Routes                   map[string]string  `json:"routes,omitempty"`
	ServiceRoutesInitialized bool               `json:"serviceRoutesInitialized,omitempty"`
}

type RunnerRegistrySetPayload struct {
	Registry RunnerRegistry `json:"registry"`
}

func cloneRunnerRegistry(registry RunnerRegistry) RunnerRegistry {
	registry.Runners = append([]RunnerDefinition(nil), registry.Runners...)
	for i := range registry.Runners {
		registry.Runners[i].Command = append([]string(nil), registry.Runners[i].Command...)
		registry.Runners[i].LiteRT = cloneLiteRTSettings(registry.Runners[i].LiteRT)
	}
	registry.Routes = cloneStringMap(registry.Routes)
	return registry
}

func cloneLiteRTSettings(settings *LiteRTSettings) *LiteRTSettings {
	if settings == nil {
		return nil
	}
	clone := *settings
	clone.UpstreamDefaults = append([]string(nil), settings.UpstreamDefaults...)
	return &clone
}
