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
		"device":"GPU.0","commandLine":"serve --port 9999","restartPolicy":"on-failure",
		"litert":{"backend":"gpu","gpuDecodeStepsPerSync":7,"upstreamDefaults":["cache"]}
	}`), &request); err != nil {
		t.Fatalf("decode runner request: %v", err)
	}
	mapped := request.toControl()
	if mapped.ModelPath != "/models/main.gguf" || mapped.Device != "GPU.0" || mapped.CommandLine != "serve --port 9999" || mapped.RestartPolicy != "on-failure" {
		t.Fatalf("mapped runner request = %#v", mapped)
	}
	if mapped.LiteRT == nil || mapped.LiteRT.Backend != "gpu" || mapped.LiteRT.GPUDecodeStepsPerSync != 7 || !reflect.DeepEqual(mapped.LiteRT.UpstreamDefaults, []string{"cache"}) {
		t.Fatalf("mapped LiteRT settings = %#v", mapped.LiteRT)
	}

	checkedAt := time.Date(2026, time.July, 10, 5, 5, 0, 0, time.UTC)
	diagnostic := "probe failed: GET https://probe-user:diagnostic-secret@127.0.0.1:9999/v1/models?token=query-secret"
	runnerSnapshot := control.RunnerSnapshot{
		ID:        "runner-1",
		ModelPath: "/models/main.gguf",
		ModelID:   "main",
		Device:    "GPU.0",
		Command: []string{
			"serve",
			"--endpoint=https://user:secret@127.0.0.1:9999/private?token=secret",
			"--api-key",
			"command-secret",
			"HF_TOKEN=env-secret",
			"--header=Authorization: Bearer header-secret",
		},
		LastHealthCheck: checkedAt,
		FirstHealthyAt:  checkedAt,
		RestartPolicy:   "on-failure",
		Upstream:        "http://user:secret@127.0.0.1:9999/private?token=secret",
		LastError:       diagnostic,
		Detail:          diagnostic,
		LiteRT:          &control.LiteRTSettings{Backend: "cpu", UpstreamDefaults: []string{"cache"}},
	}
	body, err := json.Marshal(runnerSnapshotListResponseFromControl(control.RunnerSnapshotResponse{
		Runners: []control.RunnerSnapshot{runnerSnapshot},
		Routes:  map[string]string{"main": "runner-1"},
	}))
	if err != nil {
		t.Fatalf("encode runner response: %v", err)
	}
	text := string(body)
	for _, field := range []string{"modelPath", "modelId", "device", "lastHealthCheck", "firstHealthyAt", "restartPolicy", "litert"} {
		if !strings.Contains(text, `"`+field+`"`) {
			t.Fatalf("response missing wire field %q: %s", field, text)
		}
	}
	if strings.Contains(text, `"ModelPath"`) || strings.Contains(text, `"LastHealthCheck"`) {
		t.Fatalf("response leaked control field names: %s", text)
	}
	if strings.Contains(text, `"upstream"`) || strings.Contains(text, "secret") {
		t.Fatalf("response leaked runner upstream: %s", text)
	}
	for _, safe := range []string{"serve", "--endpoint=" + redactedCommandValue, "--api-key", redactedCommandValue, "HF_TOKEN=" + redactedCommandValue, "--header=Authorization: Bearer " + redactedCommandValue} {
		if !strings.Contains(text, safe) {
			t.Fatalf("response lost safe command evidence %q: %s", safe, text)
		}
	}
	if strings.Contains(text, "http://") || strings.Contains(text, "https://") {
		t.Fatalf("response leaked command endpoint: %s", text)
	}
	for _, field := range []string{`"lastError":"` + redactedCommandValue + `"`, `"detail":"` + redactedCommandValue + `"`} {
		if !strings.Contains(text, field) {
			t.Fatalf("response missing redacted diagnostic %q: %s", field, text)
		}
	}
	if runnerSnapshot.LastError != diagnostic || runnerSnapshot.Detail != diagnostic {
		t.Fatalf("public mapping mutated internal runner snapshot: %#v", runnerSnapshot)
	}

	runtimeStatus := control.RuntimeStatus{State: "running", Upstream: "http://user:secret@127.0.0.1:9999/private?token=secret", Detail: diagnostic}
	runtimeBody, err := json.Marshal(runtimeStatusResponseFromControl(runtimeStatus))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(runtimeBody), `"upstream"`) || strings.Contains(string(runtimeBody), "secret") || strings.Contains(string(runtimeBody), "http://") || strings.Contains(string(runtimeBody), "https://") {
		t.Fatalf("response leaked runtime upstream: %s", runtimeBody)
	}
	if !strings.Contains(string(runtimeBody), `"detail":"`+redactedCommandValue+`"`) {
		t.Fatalf("runtime response missing redacted diagnostic: %s", runtimeBody)
	}
	if runtimeStatus.Detail != diagnostic {
		t.Fatalf("public mapping mutated internal runtime status: %#v", runtimeStatus)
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

func TestPublicActionPayloadPreservesLargeIntegers(t *testing.T) {
	t.Parallel()
	got := string(publicActionPayload(json.RawMessage(`{"bytes":9007199254740993}`)))
	if got != `{"bytes":9007199254740993}` {
		t.Fatalf("public payload = %s", got)
	}
}

func TestPublicRunnerCommandRedactsAuthorizationForms(t *testing.T) {
	t.Parallel()
	command := []string{
		"runner",
		"--header=Authorization: Bearer inline-secret",
		"--header",
		"Authorization: Bearer next-secret",
		"-H",
		"Authorization: Basic basic-secret",
		"Bearer bare-secret",
		"--header=X-Upstream: https://url-user:url-secret@runner.invalid/v1?token=url-query-secret",
		"--model",
		"safe.gguf",
	}
	want := []string{
		"runner",
		"--header=Authorization: Bearer " + redactedCommandValue,
		"--header",
		"Authorization: Bearer " + redactedCommandValue,
		"-H",
		"Authorization: " + redactedCommandValue,
		"Bearer " + redactedCommandValue,
		"--header=" + redactedCommandValue,
		"--model",
		"safe.gguf",
	}
	if got := publicRunnerCommand(command); !reflect.DeepEqual(got, want) {
		t.Fatalf("public command = %#v, want %#v", got, want)
	}
	if !reflect.DeepEqual(command, []string{"runner", "--header=Authorization: Bearer inline-secret", "--header", "Authorization: Bearer next-secret", "-H", "Authorization: Basic basic-secret", "Bearer bare-secret", "--header=X-Upstream: https://url-user:url-secret@runner.invalid/v1?token=url-query-secret", "--model", "safe.gguf"}) {
		t.Fatalf("public redaction mutated internal command: %#v", command)
	}
}
