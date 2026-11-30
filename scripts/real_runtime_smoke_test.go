package scripts

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"g0litellama/internal/platform"
	"g0litellama/internal/runtimeinstaller"
)

func TestMissingWSLDistroOutputIsSkippable(t *testing.T) {
	output := []byte(`Windows Subsystem for Linux has no installed distributions.
You can resolve this by installing a distribution with the instructions below:
`)
	if !missingWSLDistroOutput(output) {
		t.Fatal("missing WSL distro output was not recognized")
	}
}

func TestWindowsBashProbeFailureWithoutCapturedOutputIsSkippable(t *testing.T) {
	if reason := windowsBashSkipReason(errors.New("exit status 1"), nil); reason == "" {
		t.Fatal("Windows bash probe failure should be skippable even without captured output")
	}
}

func TestRealRuntimeSmokeCoversTextAndMultimodal(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("real-runtime-smoke.sh requires Unix process groups; Windows uses native lifecycle coverage")
	}

	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is required to run real-runtime-smoke.sh")
	}
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("bun is required by real-runtime-smoke.sh and the fake runtime")
	}

	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve g0liteLLaMa root: %v", err)
	}

	tmp := t.TempDir()
	appRoot := filepath.Join(tmp, "app")
	managedRuntime := installManagedLiteRTSmokeFixture(t, root, appRoot)
	existingAccount := filepath.Join(appRoot, "account.json")
	const sentinel = "leave the runtime source application's account alone"
	if err := os.WriteFile(existingAccount, []byte(sentinel), 0o600); err != nil {
		t.Fatal(err)
	}
	modelFile := filepath.Join(tmp, "gemma-4-E2B-it.litertlm")
	if err := os.WriteFile(modelFile, []byte("fake model"), 0o644); err != nil {
		t.Fatalf("write fake model: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, bash, filepath.Join(root, "scripts", "real-runtime-smoke.sh"))
	cmd.Dir = root
	cmd.Env = append(realRuntimeSmokeEnvironment(t, tmp),
		"LITERT_LM_BIN="+managedRuntime.Executable,
		"LITERT_HOME="+filepath.Join(tmp, "litert-home"),
		"G0LITELLAMA_HOME="+appRoot,
		"MODEL_FILE="+modelFile,
		"READY_TIMEOUT_SECONDS=20",
		"CHAT_TIMEOUT_SECONDS=20",
	)

	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("real-runtime-smoke.sh timed out:\n%s", output)
	}
	if err != nil {
		t.Fatalf("real-runtime-smoke.sh failed: %v\n%s", err, output)
	}

	text := string(output)
	if !strings.Contains(text, "Assistant: OK.") {
		t.Fatalf("text chat smoke output missing assistant response:\n%s", text)
	}
	if !strings.Contains(text, "Multimodal assistant: fake multimodal response") {
		t.Fatalf("multimodal smoke output missing assistant response:\n%s", text)
	}
	if !strings.Contains(text, "Managed backend probe completed: litert/cpu") || !strings.Contains(text, "Multimodal capability: unknown (text-only probe)") {
		t.Fatalf("smoke output missing probe-backed capability evidence:\n%s", text)
	}
	data, err := os.ReadFile(existingAccount)
	if err != nil || string(data) != sentinel {
		t.Fatal("smoke changed the runtime source application's account")
	}
}

func TestRealRuntimeSmokeCleansUpAfterReadinessTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signal and process cleanup assertion is unix-specific")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is required")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve root: %v", err)
	}
	appPort, runtimePort := smokePorts(t)
	sentinel := exec.Command("sleep", "30")
	if err := sentinel.Start(); err != nil {
		t.Fatalf("start sentinel: %v", err)
	}
	t.Cleanup(func() {
		_ = sentinel.Process.Kill()
		_ = sentinel.Wait()
	})

	output, err := newRealRuntimeSmokeCommand(t, bash, root, "hang", appPort, runtimePort, "1").CombinedOutput()
	if err == nil {
		t.Fatalf("readiness timeout smoke unexpectedly passed:\n%s", output)
	}
	if !strings.Contains(string(output), "did not become available") {
		t.Fatalf("timeout output missing readiness failure:\n%s", output)
	}
	assertSmokePortsReleased(t, appPort, runtimePort)
	if err := sentinel.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("cleanup killed unrelated sentinel: %v", err)
	}
}

func TestRealRuntimeSmokeCleansUpAfterInterrupt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signal and process cleanup assertion is unix-specific")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is required")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve root: %v", err)
	}
	appPort, runtimePort := smokePorts(t)
	cmd := newRealRuntimeSmokeCommand(t, bash, root, "", appPort, runtimePort, "20")
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		t.Fatalf("start smoke script: %v", err)
	}
	if !waitForSmokePort(appPort, 25*time.Second) {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("smoke app did not start before interrupt:\n%s", output.String())
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatalf("interrupt smoke script: %v", err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatalf("interrupted smoke unexpectedly passed:\n%s", output.String())
	}
	assertSmokePortsReleased(t, appPort, runtimePort)
}

func newRealRuntimeSmokeCommand(t *testing.T, bash, root, mode string, appPort, runtimePort int, readyTimeout string) *exec.Cmd {
	t.Helper()
	tmp := t.TempDir()
	fakeRuntime := filepath.Join(tmp, "litert-lm")
	if err := os.WriteFile(fakeRuntime, []byte(fakeLiteRTLM("fake")), 0o755); err != nil {
		t.Fatalf("write fake runtime: %v", err)
	}
	modelFile := filepath.Join(tmp, "gemma-4-E2B-it.litertlm")
	if err := os.WriteFile(modelFile, []byte("fake model"), 0o644); err != nil {
		t.Fatalf("write fake model: %v", err)
	}
	cmd := exec.Command(bash, filepath.Join(root, "scripts", "real-runtime-smoke.sh"))
	cmd.Dir = root
	cmd.Env = append(realRuntimeSmokeEnvironment(t, tmp),
		"G0LITELLAMA_HOME="+filepath.Join(tmp, "app"),
		"LITERT_LM_BIN="+fakeRuntime,
		"LITERT_HOME="+filepath.Join(tmp, "litert-home"),
		"MODEL_FILE="+modelFile,
		"READY_TIMEOUT_SECONDS="+readyTimeout,
		"CHAT_TIMEOUT_SECONDS=20",
		"G0LITELLAMA_PORT="+strconv.Itoa(appPort),
		"RUNTIME_PORT="+strconv.Itoa(runtimePort),
		"FAKE_LITERT_MODE="+mode,
	)
	return cmd
}

func realRuntimeSmokeEnvironment(t *testing.T, root string) []string {
	t.Helper()
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0755); err != nil {
		t.Fatal(err)
	}
	output, err := exec.Command("go", "env", "-json", "GOCACHE", "GOMODCACHE", "GOPATH").Output()
	if err != nil {
		t.Fatalf("resolve existing Go caches: %v", err)
	}
	var paths map[string]string
	if err := json.Unmarshal(output, &paths); err != nil {
		t.Fatal(err)
	}
	// Bootstrap model configuration follows HOME even with an explicit application root.
	env := append(os.Environ(), "HOME="+home)
	for _, name := range []string{"GOCACHE", "GOMODCACHE", "GOPATH"} {
		env = append(env, name+"="+paths[name])
	}
	return env
}

func installManagedLiteRTSmokeFixture(t *testing.T, root, appRoot string) runtimeinstaller.ManagedLiteRT {
	t.Helper()
	contractData, err := os.ReadFile(filepath.Join(root, "internal", "runtimeinstaller", "litert-integrity.json"))
	if err != nil {
		t.Fatalf("read LiteRT compatibility contract: %v", err)
	}
	var contract struct {
		SchemaVersion  int    `json:"schemaVersion"`
		PackageVersion string `json:"packageVersion"`
		UpstreamCommit string `json:"upstreamCommit"`
		Modules        []struct {
			SourcePath          string `json:"sourcePath"`
			InstalledModulePath string `json:"installedModulePath"`
		} `json:"modules"`
	}
	if err := json.Unmarshal(contractData, &contract); err != nil {
		t.Fatalf("parse LiteRT compatibility contract: %v", err)
	}
	sources, err := decodeLiteRTSourceFixtures()
	if err != nil {
		t.Fatalf("decode official LiteRT source fixtures: %v", err)
	}

	installer := runtimeinstaller.New(runtimeinstaller.Config{
		Root: appRoot,
		LookupPath: func(name string) (string, error) {
			if name != "uv" {
				return "", exec.ErrNotFound
			}
			return name, nil
		},
		RunCommand: func(_ context.Context, _ string, _ []string, env []string) error {
			toolDir, binDir := envValue(env, "UV_TOOL_DIR"), envValue(env, "UV_TOOL_BIN_DIR")
			if toolDir == "" || binDir == "" {
				return errors.New("managed LiteRT install directories are missing")
			}
			python := filepath.Join(toolDir, "litert-lm", "bin", "python")
			moduleRoot := filepath.Join(toolDir, "litert-lm", "lib", "python3.13", "site-packages")
			for _, path := range []string{binDir, filepath.Dir(python), moduleRoot} {
				if err := os.MkdirAll(path, 0o755); err != nil {
					return err
				}
			}
			if err := os.WriteFile(filepath.Join(binDir, "litert-lm"), []byte(fakeLiteRTLM(contract.PackageVersion)), 0o755); err != nil {
				return err
			}
			components := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' 'litert-lm-api=%s' 'litert-lm-builder=%s' 'ai-edge-litert=2.2.0' 'sentencepiece=0.2.2'\n", contract.PackageVersion, contract.PackageVersion)
			if err := os.WriteFile(python, []byte(components), 0o755); err != nil {
				return err
			}
			for _, patch := range contract.Modules {
				module := filepath.Join(moduleRoot, filepath.FromSlash(patch.InstalledModulePath))
				if err := os.MkdirAll(filepath.Dir(module), 0o755); err != nil {
					return err
				}
				source, ok := sources[patch.SourcePath]
				if !ok {
					return fmt.Errorf("missing LiteRT source fixture %s", patch.SourcePath)
				}
				if err := os.WriteFile(module, source, 0o644); err != nil {
					return err
				}
			}
			return nil
		},
	})
	candidates, err := installer.List(context.Background())
	if err != nil {
		t.Fatalf("list managed LiteRT candidates: %v", err)
	}
	for _, candidate := range candidates {
		if candidate.Kind != runtimeinstaller.KindLiteRT {
			continue
		}
		if _, err := installer.Install(context.Background(), candidate.Key); err != nil {
			t.Fatalf("install managed LiteRT fixture: %v", err)
		}
		managed, err := installer.SelectedLiteRT(context.Background())
		if err != nil {
			t.Fatalf("resolve managed LiteRT fixture: %v", err)
		}
		return managed
	}
	t.Fatal("no managed LiteRT candidate is available for this platform")
	return runtimeinstaller.ManagedLiteRT{}
}

// Official 0.20.0 wheel sources are fixtures because the subprocess validates their pinned hashes.
func decodeLiteRTSourceFixtures() (map[string][]byte, error) {
	encoded := map[string]string{
		"python/litert_lm/engine.py":                               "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",
		"python/litert_lm_cli/config_schema.json":                  "H4sIAAAAAAAA/81WTU8bMRC951dYCwcqhWyg6hecqvZWUHvqBSHLWc9uTHZty55FIJT/3rGdhA1k1YauBJc4+8bz5nk8HvthxFh26Is5NCI7Y9kc0Z7l+Y03+jihE+OqXDpR4vH0U56wg2wc/FBhDcHrq7XfjC5VtcLvbYTN7AYKTJh1xoJDBZ4sD4QQJqEUbY0bIEhxUAbXg5yMSitURvv80kioVxHizOU4MTTB4LsEO2JHXEgZyUT967mSfUJT8NH6N8roo0bXQrR36B7X3uX9B/k70hfxmSgWoOUW2KHx6JSuNjTRBrptyHaVFbbNxiyr0qBpuN6aeFiYpgGNcYelBMmUZrfgPK2ETScnHybTbDN/+egaiDnOHQjJC9Nq7FOnNEIFblteQ7lqosKTYdSIVirD32SiblWY8ja1FYKO+oskSeUXQUwDjXH3UZYZSlUj7jjF4WgoY36QwpLgC6dsOJ/B91LchWmMoszAMVOyFIuVxjGcA/vxm8XcsKOAXFxcstSF3jH6bFbeinYCkyerQVc4Z0dBe8R5QsaREigMNRBdrWkm2b6pOmehPYhKIFmFZ08D7YyzTXM67cs4QkOdR2Dreqshpaov28Q8zN6jsdwOo2G1TaEWhlS3eN1O5wF6m8hOBS+ORO2GSyiokLhHsJ5TiXB/r4tXToCFoq0FqltI8kKTeqLIaPgZ7vmrDsjYw7PW1mlo1Bjo05RlGIQUNgTIrpfjHoqZMTWI6NRdynewDopwSNPjgCnPjKYuIGqfPspyki07pHs3zXMizIkmX6tkYsfEL701PFd6sSNnzxY2zIlZReOzVlbw0lfC8VDPhILyJcItwKVAwVfh97/+Svv+NGx9aU8+hpH0b/58/q97cP3+/NujNhTX4xt1tBz9Ace2UiXmCwAA",
		"python/litert_lm_cli/config.py":                           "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",
		"python/litert_lm_cli/commands/serve/util.py":              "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",
		"python/litert_lm/embedding_engine.py":                     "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",
		"python/litert_lm_cli/commands/serve/openai_embeddings.py": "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",
	}
	decoded := make(map[string][]byte, len(encoded))
	for path, value := range encoded {
		compressed, err := base64.StdEncoding.DecodeString(value)
		if err != nil {
			return nil, err
		}
		reader, err := gzip.NewReader(bytes.NewReader(compressed))
		if err != nil {
			return nil, err
		}
		contents, readErr := io.ReadAll(reader)
		closeErr := reader.Close()
		if readErr != nil || closeErr != nil {
			return nil, errors.Join(readErr, closeErr)
		}
		decoded[path] = contents
	}
	return decoded, nil
}

func envValue(env []string, name string) string {
	prefix := name + "="
	for _, value := range env {
		if strings.HasPrefix(value, prefix) {
			return strings.TrimPrefix(value, prefix)
		}
	}
	return ""
}

func smokePorts(t *testing.T) (int, int) {
	t.Helper()
	reserve := func() int {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("reserve port: %v", err)
		}
		defer listener.Close()
		return listener.Addr().(*net.TCPAddr).Port
	}
	return reserve(), reserve()
}

func waitForSmokePort(port int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func assertSmokePortsReleased(t *testing.T, ports ...int) {
	t.Helper()
	for _, port := range ports {
		listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			t.Fatalf("smoke listener still active on %d: %v", port, err)
		}
		_ = listener.Close()
	}
}

func missingWSLDistroOutput(output []byte) bool {
	return strings.Contains(string(output), "Windows Subsystem for Linux has no installed distributions")
}

func windowsBashSkipReason(err error, output []byte) string {
	if err == nil {
		return ""
	}
	if missingWSLDistroOutput(output) {
		return "bash is backed by WSL, but no WSL distribution is installed"
	}
	return "bash is installed but not usable on Windows"
}

func fakeLiteRTLM(version string) string {
	return `#!/usr/bin/env bun
const http = require("http");
const fs = require("fs");
const os = require("os");
const path = require("path");

const args = process.argv.slice(2);
const registry = process.env.LITERT_LM_DIR || path.join(os.homedir(), ".litert-lm", "models");

if (args[0] === "--version") {
  console.log("litert-lm, version ` + version + `");
  process.exit(0);
}

if (args[0] === "list") {
  console.log("Listing models in: " + registry);
  console.log("ID              SIZE");
  if (fs.existsSync(path.join(registry, "gemma4-litert", "model.litertlm"))) {
    console.log("gemma4-litert   2.4 GB");
  }
  process.exit(0);
}

if (args[0] === "import") {
  const destination = path.join(registry, args[2].replaceAll("/", "--"), "model.litertlm");
  fs.mkdirSync(path.dirname(destination), { recursive: true });
  fs.copyFileSync(args[1], destination);
  process.exit(0);
}

if (args[0] === "delete") {
  fs.rmSync(path.join(registry, args[1].replaceAll("/", "--")), { recursive: true, force: true });
  process.exit(0);
}

if (args[0] === "run") {
  const isProbe = args.some((arg) => arg.includes("G0LITELLAMA_PROBE_OK"));
  const hasAttachment = args.some((arg) => arg.startsWith("--attachment="));
  console.log(isProbe ? "G0LITELLAMA_PROBE_OK" : hasAttachment ? "fake multimodal response" : "OK.");
  process.exit(0);
}

if (args[0] === "serve") {
	if (process.env.FAKE_LITERT_MODE === "hang") {
	  setInterval(() => {}, 1000);
	  return;
	}
  let host = "127.0.0.1";
  let port = 9381;
  for (let index = 1; index < args.length; index += 1) {
    if (args[index] === "--host") {
      host = args[index + 1];
      index += 1;
    } else if (args[index] === "--port") {
      port = Number(args[index + 1]);
      index += 1;
    }
  }

  const server = http.createServer((req, res) => {
    if (req.method === "GET" && req.url === "/v1/models") {
      res.writeHead(200, { "content-type": "application/json" });
      res.end(JSON.stringify({
        object: "list",
        data: [
          { id: "gemma4-litert", object: "model" },
          { id: "gemma4-litert,gpu", object: "model" }
        ]
      }));
      return;
    }

    if (req.method === "POST" && req.url === "/v1/chat/completions") {
      let body = "";
      req.on("data", (chunk) => { body += chunk; });
      req.on("end", () => {
        const request = JSON.parse(body);
        const multimodal = (request.messages || []).some((message) =>
          Array.isArray(message.content) && message.content.some((part) =>
            part?.type === "image_url" || part?.type === "input_audio"));
        res.writeHead(200, { "content-type": "application/json" });
        res.end(JSON.stringify({
          choices: [{ message: { role: "assistant", content: multimodal ? "fake multimodal response" : "OK." } }]
        }));
      });
      return;
    }

    res.writeHead(404, { "content-type": "text/plain" });
    res.end("not found");
  });

  server.listen(port, host);
  const shutdown = () => server.close(() => process.exit(0));
  process.on("SIGTERM", shutdown);
  process.on("SIGINT", shutdown);
  return;
}

console.error("unsupported fake litert-lm args: " + args.join(" "));
process.exit(2);
`
}

func TestRealRuntimeSmokeCommandIsolatesBootstrapHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the smoke script uses Unix process groups")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	fixtureRoot := t.TempDir()
	inheritedHome := filepath.Join(fixtureRoot, "inherited-home")
	outsideModels := filepath.Join(fixtureRoot, "outside-models")
	bootstrap := filepath.Join(inheritedHome, ".g0liteLLaMa", "config.json")
	if err := os.MkdirAll(filepath.Dir(bootstrap), 0755); err != nil {
		t.Fatal(err)
	}
	config, err := json.Marshal(map[string]string{"modelPath": outsideModels})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bootstrap, config, 0600); err != nil {
		t.Fatal(err)
	}
	appRoot := filepath.Join(fixtureRoot, "app")
	probe := func(name string, env []string) map[string]string {
		t.Helper()
		receipt := filepath.Join(fixtureRoot, name+".json")
		cmd := exec.Command(os.Args[0], "-test.run=^TestRealRuntimeSmokeHomeHelper$")
		cmd.Env = append(env, "G0LITELLAMA_HOME="+appRoot, "G0_SMOKE_TEST_HOME_RECEIPT="+receipt)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("home probe: %v: %s", err, output)
		}
		data, err := os.ReadFile(receipt)
		if err != nil {
			t.Fatal(err)
		}
		var result map[string]string
		if err := json.Unmarshal(data, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	inherited := probe("inherited", append(os.Environ(), "HOME="+inheritedHome))
	if inherited["modelRoot"] != outsideModels {
		t.Fatalf("bootstrap reproduction = %v", inherited)
	}
	t.Log("An explicit application root still inherits the bootstrap model folder outside that root.")
	cmd := newRealRuntimeSmokeCommand(t, "bash", root, "", 0, 0, "20")
	currentHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if envValue(cmd.Environ(), "HOME") == currentHome {
		t.Fatal("smoke fixture inherits the operator home and its bootstrap model folder")
	}
	isolated := probe("isolated", cmd.Env)
	if isolated["modelRoot"] != filepath.Join(appRoot, "models") {
		t.Fatalf("isolated model root = %v", isolated)
	}
	t.Log("The isolated smoke fixture uses only its application model folder.")
	inheritedGo := exec.Command("go", "env", "GOCACHE", "GOMODCACHE", "GOPATH")
	inheritedCache, err := inheritedGo.Output()
	if err != nil {
		t.Fatal(err)
	}
	isolatedGo := exec.Command("go", "env", "GOCACHE", "GOMODCACHE", "GOPATH")
	isolatedGo.Env = cmd.Env
	isolatedCache, err := isolatedGo.Output()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(inheritedCache, isolatedCache) {
		t.Fatal("isolating the smoke home changed Go build or module caches")
	}
}

func TestRealRuntimeSmokeHomeHelper(t *testing.T) {
	receipt := os.Getenv("G0_SMOKE_TEST_HOME_RECEIPT")
	if receipt == "" {
		return
	}
	home, err := platform.ResolveApplicationHome(os.Getenv("G0LITELLAMA_HOME"), os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]string{"appRoot": home.Path, "modelRoot": home.ModelPath, "bootstrap": home.ConfigPath})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(receipt, data, 0600); err != nil {
		t.Fatal(err)
	}
}
