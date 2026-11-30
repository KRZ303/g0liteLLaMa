package serviceconfig

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPublishedServiceConfiguration(t *testing.T) {
	file, err := Open("../../docs/examples/headless-service.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(file.Config.Runners) != 5 || file.Config.Routes["embedding"] != "qwen-vulkan" {
		t.Fatalf("sample runners or embedding route changed")
	}
	for _, runner := range file.Config.Runners {
		if runner.Autostart != (runner.ID == "qwen-vulkan") {
			t.Fatalf("sample autostart for %q is %v", runner.ID, runner.Autostart)
		}
	}
}

func TestServiceConfigurationRejectsMalformedFields(t *testing.T) {
	const valid = `{"listen":{"address":"127.0.0.1:9379","allowedClients":["127.0.0.1"]},"runners":[{"id":"one","runtime":"llamacpp","role":"embedding","backend":"cpu","port":9481,"modelPath":"test.gguf","args":["-a"," value ",""],"env":{"VALUE":" ok "}}],"routes":{"embedding":"one"}}`
	for _, tc := range []struct {
		old, next string
		field     string
	}{
		{`"role":"embedding"`, `"role":"invalid"`, "runners[0].role"},
		{`"embedding":"one"`, `"embedding":"missing"`, "routes.embedding"},
		{`"port":9481`, `"port":9379`, "runners[0].port"},
		{`"127.0.0.1"]`, `"127.0.0.1"],"allowedClients":["0.0.0.0/0"]`, "malformed JSON"},
		{`"127.0.0.1"]`, `"127.0.0.1"],"trustedOperators":["192.0.2.3"]`, "listen.trustedOperators[0]"},
		{`"-a"," value ",""`, `"-a",null`, "/runners/0/args/1"},
		{`"VALUE":" ok "`, `"VALUE":null`, "/runners/0/env/VALUE"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			_, err := parse([]byte(strings.Replace(valid, tc.old, tc.next, 1)))
			if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("expected invalid %s, got %v", tc.field, err)
			}
		})
	}
}

func TestServiceConfigurationSupportsManagedDecisionRunners(t *testing.T) {
	const valid = `{"listen":{"address":"127.0.0.1:9379","allowedClients":[]},"runners":[{"id":"LM-D-1","runtime":"llamacpp","role":"decision","backend":"cpu","port":9486,"modelPath":"decision.gguf","projector":"vision.gguf"}],"routes":{"decision":"LM-D-1"}}`
	config, err := parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	if config.Routes["decision"] != "LM-D-1" || config.Runners[0].Projector != "vision.gguf" {
		t.Fatalf("decision definition = %#v", config)
	}
	if _, err := parse([]byte(strings.Replace(valid, "llamacpp", "litert", 1))); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "llamacpp for decision") {
		t.Fatalf("LiteRT decision configuration error = %v", err)
	}
}

func TestServiceRunnerEditRevisionAndUnrelatedBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	const prefix = `{"listen":{"address":"127.0.0.1:9379","allowedClients":[]},"runners":[`
	const first = `{"id":"one","runtime":"llamacpp","role":"embedding","backend":"cpu","port":9481,"modelPath":"one.gguf"}`
	const other = `, {"id":"two","runtime":"llamacpp","role":"embedding","backend":"cpu","port":9482,"modelPath":"two.gguf"} ], "settings": { "wizardProfiles": [] }}`
	if err := os.WriteFile(path, []byte(prefix+first+other), 0640); err != nil {
		t.Fatal(err)
	}
	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	definition, revision, err := file.ReadRunner("one")
	if err != nil || string(definition) != first {
		t.Fatalf("read runner = %s, %v", definition, err)
	}
	otherDefinition, _, err := file.ReadRunner("two")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := file.PrepareRunner("two", revision, otherDefinition); !errors.Is(err, ErrConflict) {
		t.Fatalf("runner one revision edited runner two: %v", err)
	}
	replacement := []byte(strings.Replace(first, "one.gguf", "updated.gguf", 1))
	_, _, write, err := file.PrepareRunner("one", revision, replacement)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		if err := write(); err == nil || !strings.Contains(err.Error(), "unavailable on this platform") {
			t.Fatalf("save should require atomic exchange: %v", err)
		}
		result, _, err := readFile(path)
		if err != nil || string(result) != prefix+first+other {
			t.Fatalf("unsupported save changed the original: %s, %v", result, err)
		}
		return
	}
	if err := write(); err != nil {
		t.Fatal(err)
	}
	result, mode, err := readFile(path)
	if err != nil || mode.Perm() != 0640 || !strings.HasSuffix(string(result), other) {
		t.Fatalf("service save lost unrelated bytes or permissions: mode=%o, err=%v", mode, err)
	}
}
