package server

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/control"
)

func TestRunnerControlMappingsKeepTransportWireShape(t *testing.T) {
	t.Parallel()

	var request runnerSpecRequest
	if err := json.Unmarshal([]byte(`{
		"id":"runner-1","modelPath":"/models/main.gguf","modelId":"main",
		"device":"GPU.0","commandLine":"serve --port 9999","restartPolicy":"on-failure"
	}`), &request); err != nil {
		t.Fatalf("decode runner request: %v", err)
	}
	mapped := request.toControl()
	if mapped.ModelPath != "/models/main.gguf" || mapped.Device != "GPU.0" || mapped.CommandLine != "serve --port 9999" || mapped.RestartPolicy != "on-failure" {
		t.Fatalf("mapped runner request = %#v", mapped)
	}

	checkedAt := time.Date(2026, time.July, 10, 5, 5, 0, 0, time.UTC)
	body, err := json.Marshal(runnerSnapshotListResponseFromControl(control.RunnerSnapshotResponse{
		Runners: []control.RunnerSnapshot{{
			ID:              "runner-1",
			ModelPath:       "/models/main.gguf",
			ModelID:         "main",
			Device:          "GPU.0",
			Command:         []string{"serve", "--port", "9999"},
			LastHealthCheck: checkedAt,
			RestartPolicy:   "on-failure",
		}},
		Routes: map[string]string{"main": "runner-1"},
	}))
	if err != nil {
		t.Fatalf("encode runner response: %v", err)
	}
	text := string(body)
	for _, field := range []string{"modelPath", "modelId", "device", "lastHealthCheck", "restartPolicy"} {
		if !strings.Contains(text, `"`+field+`"`) {
			t.Fatalf("response missing wire field %q: %s", field, text)
		}
	}
	if strings.Contains(text, `"ModelPath"`) || strings.Contains(text, `"LastHealthCheck"`) {
		t.Fatalf("response leaked control field names: %s", text)
	}
}

func TestRuntimeControlRequestMapsAllFields(t *testing.T) {
	t.Parallel()

	port := 9999
	launch := true
	request := runtimeControlConfigRequest{
		Upstream:      "http://127.0.0.1:9999",
		RuntimeExe:    "/bin/litert-lm",
		RuntimeHost:   "127.0.0.1",
		RuntimePort:   &port,
		ModelFile:     "/models/main.litertlm",
		ModelID:       "main",
		LaunchRuntime: &launch,
	}
	want := control.RuntimeControlConfig{
		Upstream:      request.Upstream,
		RuntimeExe:    request.RuntimeExe,
		RuntimeHost:   request.RuntimeHost,
		RuntimePort:   request.RuntimePort,
		ModelFile:     request.ModelFile,
		ModelID:       request.ModelID,
		LaunchRuntime: request.LaunchRuntime,
	}
	if got := request.toControl(); !reflect.DeepEqual(got, want) {
		t.Fatalf("runtime control mapping = %#v, want %#v", got, want)
	}
}
