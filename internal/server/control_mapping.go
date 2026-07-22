package server

import (
	"time"

	"g0litellama/internal/control"
)

type runtimeStatusResponse struct {
	State       string `json:"state"`
	Executable  string `json:"executable,omitempty"`
	Version     string `json:"version,omitempty"`
	ModelID     string `json:"modelId,omitempty"`
	ModelFile   string `json:"modelFile,omitempty"`
	Upstream    string `json:"upstream,omitempty"`
	Mode        string `json:"mode,omitempty"`
	LogSequence uint64 `json:"logSequence,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

type runtimeControlConfigRequest struct {
	Upstream         string  `json:"upstream,omitempty"`
	RuntimeExe       string  `json:"runtimeExe,omitempty"`
	RuntimeHost      string  `json:"runtimeHost,omitempty"`
	RuntimePort      *int    `json:"runtimePort,omitempty"`
	ModelFile        string  `json:"modelFile,omitempty"`
	ModelID          string  `json:"modelId,omitempty"`
	HuggingFaceToken *string `json:"huggingfaceToken,omitempty"`
	ImportModel      *bool   `json:"importModel,omitempty"`
	LaunchRuntime    *bool   `json:"launchRuntime,omitempty"`
	RuntimeVerbose   *bool   `json:"runtimeVerbose,omitempty"`
}

type runnerSpecRequest struct {
	ID               string   `json:"id,omitempty"`
	Runtime          string   `json:"runtime,omitempty"`
	Role             string   `json:"role,omitempty"`
	Backend          string   `json:"backend,omitempty"`
	Device           string   `json:"device,omitempty"`
	Executable       string   `json:"executable,omitempty"`
	ModelPath        string   `json:"modelPath,omitempty"`
	ModelID          string   `json:"modelId,omitempty"`
	Host             string   `json:"host,omitempty"`
	Port             int      `json:"port,omitempty"`
	Launch           bool     `json:"launch"`
	Upstream         string   `json:"upstream,omitempty"`
	Command          []string `json:"command,omitempty"`
	CommandLine      string   `json:"commandLine,omitempty"`
	HuggingFaceToken string   `json:"huggingfaceToken,omitempty"`
	Verbose          bool     `json:"verbose,omitempty"`
	RestartPolicy    string   `json:"restartPolicy,omitempty"`
}

type runnerPatchRequest struct {
	Runtime          string   `json:"runtime,omitempty"`
	Role             string   `json:"role,omitempty"`
	Backend          string   `json:"backend,omitempty"`
	Device           *string  `json:"device,omitempty"`
	Executable       string   `json:"executable,omitempty"`
	ModelPath        string   `json:"modelPath,omitempty"`
	ModelID          string   `json:"modelId,omitempty"`
	Host             string   `json:"host,omitempty"`
	Port             *int     `json:"port,omitempty"`
	Launch           *bool    `json:"launch,omitempty"`
	Upstream         string   `json:"upstream,omitempty"`
	Command          []string `json:"command,omitempty"`
	CommandLine      *string  `json:"commandLine,omitempty"`
	HuggingFaceToken *string  `json:"huggingfaceToken,omitempty"`
	Verbose          *bool    `json:"verbose,omitempty"`
	RestartPolicy    string   `json:"restartPolicy,omitempty"`
}

type runnerSnapshotResponse struct {
	ID              string            `json:"id"`
	Runtime         string            `json:"runtime"`
	Role            string            `json:"role"`
	Backend         string            `json:"backend"`
	Device          string            `json:"device,omitempty"`
	Executable      string            `json:"executable,omitempty"`
	Version         string            `json:"version,omitempty"`
	ModelPath       string            `json:"modelPath,omitempty"`
	ModelID         string            `json:"modelId,omitempty"`
	Host            string            `json:"host,omitempty"`
	Port            int               `json:"port,omitempty"`
	Launch          bool              `json:"launch"`
	Verbose         bool              `json:"verbose"`
	State           string            `json:"state"`
	PID             int               `json:"pid,omitempty"`
	Upstream        string            `json:"upstream,omitempty"`
	Command         []string          `json:"command,omitempty"`
	Capabilities    map[string]string `json:"capabilities,omitempty"`
	LastError       string            `json:"lastError,omitempty"`
	LogSequence     uint64            `json:"logSequence,omitempty"`
	Detail          string            `json:"detail,omitempty"`
	Health          string            `json:"health"`
	LastHealthCheck time.Time         `json:"lastHealthCheck,omitempty"`
	HealthFailures  int               `json:"healthFailures,omitempty"`
	RestartPolicy   string            `json:"restartPolicy"`
	RestartAttempts int               `json:"restartAttempts,omitempty"`
}

type runnerSnapshotListResponse struct {
	Runners []runnerSnapshotResponse `json:"runners"`
	Routes  map[string]string        `json:"routes"`
}

func runtimeStatusResponseFromControl(status control.RuntimeStatus) runtimeStatusResponse {
	return runtimeStatusResponse{
		State:       status.State,
		Executable:  status.Executable,
		Version:     status.Version,
		ModelID:     status.ModelID,
		ModelFile:   status.ModelFile,
		Upstream:    status.Upstream,
		Mode:        status.Mode,
		LogSequence: status.LogSequence,
		Detail:      status.Detail,
	}
}

func (request runtimeControlConfigRequest) toControl() control.RuntimeControlConfig {
	return control.RuntimeControlConfig{
		Upstream:         request.Upstream,
		RuntimeExe:       request.RuntimeExe,
		RuntimeHost:      request.RuntimeHost,
		RuntimePort:      request.RuntimePort,
		ModelFile:        request.ModelFile,
		ModelID:          request.ModelID,
		HuggingFaceToken: request.HuggingFaceToken,
		ImportModel:      request.ImportModel,
		LaunchRuntime:    request.LaunchRuntime,
		RuntimeVerbose:   request.RuntimeVerbose,
	}
}

func (request runnerSpecRequest) toControl() control.RunnerSpec {
	return control.RunnerSpec{
		ID:               request.ID,
		Runtime:          request.Runtime,
		Role:             request.Role,
		Backend:          request.Backend,
		Device:           request.Device,
		Executable:       request.Executable,
		ModelPath:        request.ModelPath,
		ModelID:          request.ModelID,
		Host:             request.Host,
		Port:             request.Port,
		Launch:           request.Launch,
		Upstream:         request.Upstream,
		Command:          append([]string(nil), request.Command...),
		CommandLine:      request.CommandLine,
		HuggingFaceToken: request.HuggingFaceToken,
		Verbose:          request.Verbose,
		RestartPolicy:    request.RestartPolicy,
	}
}

func (request runnerPatchRequest) toControl() control.RunnerPatch {
	return control.RunnerPatch{
		Runtime:          request.Runtime,
		Role:             request.Role,
		Backend:          request.Backend,
		Device:           request.Device,
		Executable:       request.Executable,
		ModelPath:        request.ModelPath,
		ModelID:          request.ModelID,
		Host:             request.Host,
		Port:             request.Port,
		Launch:           request.Launch,
		Upstream:         request.Upstream,
		Command:          append([]string(nil), request.Command...),
		CommandLine:      request.CommandLine,
		HuggingFaceToken: request.HuggingFaceToken,
		Verbose:          request.Verbose,
		RestartPolicy:    request.RestartPolicy,
	}
}

func runnerSnapshotResponseFromControl(snapshot control.RunnerSnapshot) runnerSnapshotResponse {
	return runnerSnapshotResponse{
		ID:              snapshot.ID,
		Runtime:         snapshot.Runtime,
		Role:            snapshot.Role,
		Backend:         snapshot.Backend,
		Device:          snapshot.Device,
		Executable:      snapshot.Executable,
		Version:         snapshot.Version,
		ModelPath:       snapshot.ModelPath,
		ModelID:         snapshot.ModelID,
		Host:            snapshot.Host,
		Port:            snapshot.Port,
		Launch:          snapshot.Launch,
		Verbose:         snapshot.Verbose,
		State:           snapshot.State,
		PID:             snapshot.PID,
		Upstream:        snapshot.Upstream,
		Command:         append([]string(nil), snapshot.Command...),
		Capabilities:    cloneStringMap(snapshot.Capabilities),
		LastError:       snapshot.LastError,
		LogSequence:     snapshot.LogSequence,
		Detail:          snapshot.Detail,
		Health:          snapshot.Health,
		LastHealthCheck: snapshot.LastHealthCheck,
		HealthFailures:  snapshot.HealthFailures,
		RestartPolicy:   snapshot.RestartPolicy,
		RestartAttempts: snapshot.RestartAttempts,
	}
}

func runnerSnapshotListResponseFromControl(snapshot control.RunnerSnapshotResponse) runnerSnapshotListResponse {
	runners := make([]runnerSnapshotResponse, len(snapshot.Runners))
	for index, runner := range snapshot.Runners {
		runners[index] = runnerSnapshotResponseFromControl(runner)
	}
	return runnerSnapshotListResponse{Runners: runners, Routes: cloneStringMap(snapshot.Routes)}
}
