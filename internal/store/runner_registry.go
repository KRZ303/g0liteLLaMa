package store

const RunnerRegistryVersion = 1

// RunnerDefinition is durable runner intent. It deliberately excludes process,
// lifecycle, log, capability, and error fields from RunnerSnapshot.
type RunnerDefinition struct {
	ID            string   `json:"id"`
	Runtime       string   `json:"runtime"`
	Role          string   `json:"role"`
	Backend       string   `json:"backend"`
	Device        string   `json:"device,omitempty"`
	Executable    string   `json:"executable,omitempty"`
	ModelPath     string   `json:"modelPath,omitempty"`
	ModelID       string   `json:"modelId,omitempty"`
	Host          string   `json:"host,omitempty"`
	Port          int      `json:"port,omitempty"`
	Launch        bool     `json:"launch"`
	Upstream      string   `json:"upstream,omitempty"`
	Command       []string `json:"command,omitempty"`
	Verbose       bool     `json:"verbose,omitempty"`
	RestartPolicy string   `json:"restartPolicy,omitempty"`
}

// RunnerRegistry is the versioned durable runner configuration. Routes record
// explicit role selections; missing routes intentionally remain unselected.
type RunnerRegistry struct {
	Version int                `json:"version"`
	Runners []RunnerDefinition `json:"runners,omitempty"`
	Routes  map[string]string  `json:"routes,omitempty"`
}

type RunnerRegistrySetPayload struct {
	Registry RunnerRegistry `json:"registry"`
}

func cloneRunnerRegistry(registry RunnerRegistry) RunnerRegistry {
	registry.Runners = append([]RunnerDefinition(nil), registry.Runners...)
	for i := range registry.Runners {
		registry.Runners[i].Command = append([]string(nil), registry.Runners[i].Command...)
	}
	registry.Routes = cloneStringMap(registry.Routes)
	return registry
}
