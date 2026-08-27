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
	modelFile := filepath.Join(tmp, "gemma-4-E2B-it.litertlm")
	if err := os.WriteFile(modelFile, []byte("fake model"), 0o644); err != nil {
		t.Fatalf("write fake model: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, bash, filepath.Join(root, "scripts", "real-runtime-smoke.sh"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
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
	cmd.Env = append(os.Environ(),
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

func installManagedLiteRTSmokeFixture(t *testing.T, root, appRoot string) runtimeinstaller.ManagedLiteRT {
	t.Helper()
	contractData, err := os.ReadFile(filepath.Join(root, "internal", "runtimeinstaller", "litert-v015-gpu-decode-compat.json"))
	if err != nil {
		t.Fatalf("read LiteRT compatibility contract: %v", err)
	}
	var contract struct {
		SchemaVersion  int    `json:"schemaVersion"`
		PackageVersion string `json:"packageVersion"`
		UpstreamCommit string `json:"upstreamCommit"`
		Patches        []struct {
			SourcePath          string `json:"sourcePath"`
			InstalledModulePath string `json:"installedModulePath"`
		} `json:"patches"`
	}
	if err := json.Unmarshal(contractData, &contract); err != nil {
		t.Fatalf("parse LiteRT compatibility contract: %v", err)
	}
	sources, err := decodeLiteRTSourceFixtures()
	if err != nil {
		t.Fatalf("decode LiteRT compatibility fixtures: %v", err)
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
			components := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' 'litert-lm-api=%s' 'litert-lm-builder=%s'\n", contract.PackageVersion, contract.PackageVersion)
			if err := os.WriteFile(python, []byte(components), 0o755); err != nil {
				return err
			}
			for _, patch := range contract.Patches {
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

func decodeLiteRTSourceFixtures() (map[string][]byte, error) {
	encoded := map[string]string{
		"python/litert_lm/engine.py":                  liteRTEngineSourceGzip,
		"python/litert_lm_cli/config_schema.json":     liteRTConfigSchemaSourceGzip,
		"python/litert_lm_cli/config.py":              liteRTConfigSourceGzip,
		"python/litert_lm_cli/commands/serve_util.py": liteRTServeUtilSourceGzip,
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

const liteRTEngineSourceGzip = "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"

const liteRTConfigSchemaSourceGzip = "H4sIAAAAAAAAA82Wy27bMBBF9/4KQcnStuQWbYPsgq4LdF8UBEWOZMbiA+TIqBH43zuk/EQtpHGFOhvTuEPOHF1pSL5Msiy/D2IJmuePWb5EdI9F8RysmfXq3PqmkJ7XOCu/FL12l0/jOlTYQlz15NxXa2rV7PSNS7KtnkFgrzlvHXhUECjyQgppEmretXgQIoqHOi69KyiojEJlTSi+WQntrkKauZ32GXQMhNMEF2onnUuZkvH2+58kbylNxSf734QxlBp9Byl+ku747Kd5/wL/gn1Jr7hYgZFn4kmagF6Z5pAmxcB0mmI/cuG6fJrlTT8YGn6eTbwXVmswmN6wlCAzZbI1+EBPkpXzxad5mR/mb49LY2KGSw9cMmE7g0N0yiA04M/xNHmlE+FiHBreSWXZuzRqreKU98kmOLX6VUhShVWE0aCt3yQsOxaV5r8Y1WFoybFw2w8LQVNPcuz8oE+EWg1zlPNyJBLrmBuHgQzeuzQm3eq2ryoADLbXRYKrK1EjMgmCdncWEFxg9ImwsDHixgY4EF3LUa2hx4vtO0BUWdsCNyMZgktlVv+9Gqs62cC1J89srKNHkOE8nvxMcuRsV/7tW2rtPn6IG2ntFp/jSPyHPw//tLfu7zSvXZTibeZ475lsJ78B9n/tVDoKAAA="
const liteRTConfigSourceGzip = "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"
const liteRTServeUtilSourceGzip = "H4sIAAAAAAAAA8VYbY/buBH+7l9BKB9iH2wlvd5dURcq4OxuukY362DtJD0cDlpaom02kqiS1O760vz3zvBFlmRpmwMKNEDWNjmcN87LM3xBbnjCCsVSUhUpk0QfGFmUNIEPtzMlH5lUXBTk+/A1GSNB4LaCyV9GL8hRVCSnR1IITSrFgAVXZMczRthTwkpNeEESkZcZp0XCyCPXByPGMQmBxc+OhdhqCtQU6Ev4tWvSEapHL4DW/DtoXc5fvXp8fAyp0TYUcv8qs5Tq1c3y4up2fTUDjc2ZD0XGlCKS/aviEmzdHgktQaGEbkHNjD4SIQndSwZ7WqDCj5JrXuynRImdfqSSAZeUKy35ttItb3n1wOgmAfiLFiRYrMlyHZA3i/VyPQUen5ab69WHDfm0uLtb3G6WV2uyuiMXq9vL5Wa5uoVfb8ni9mfy9+Xt5ZQw8BWIYU+lRP1BSY5+ZCk6bc1YS4GdsAqpkiV8xxOwq9hXdM/IXjwwWYA5pGQy5wpvU4F6KXDJeM411WblzKhwNAqCYH2g6LRESEYqzTPwDFNGXE4Luke+N1yzu83s5h1RTD7gSsZ3LDkm4PcQWIxGOylyEse7SleSxTEaIqQGJSBsrPjRyK3h5YbIh0m/pETymemaIoGr+1z/AoWY1HGWWyH1z3hb8QwtatGd1rvkwNWTQrzmoniGIBcpy0ajUZJRuBhr/s27tVF63DAgvN5s3tvlyXxECPjiolIa2OIGsURES5p8dvejIIhYoRsuZQX4mDU9OgJOC+1iTSFf0lDT0s/JxlxkhwsvlMY8nGI03Qpc2ZnU5QXcK834bxhdyNCYGPPUMuIpKAVhBdq6vDT7JKmkhJ3sSDJBUwgTSB7cteJQysimLMqyjLdgLCscX4itFPPLr2IJMQmKTBzzBrMGm5w+xUWVx1rAOWW5wRrPq5zA+tZpanbhQosd31cYxz5PHHOnXq+IB46pEn+DwsjUUgOnRKSmdrR40Srl4ltZGeJBTonmDyZn4pRqGutj6W77tENwh+DOiam9MPbEkgpJeu+GZpl4ZGksJAd/gFcXdgFK1N2auFVHmqZYleIdzXl2nJO1yVG/TOwyGbNwH5LF23h5e7VBO9zXnyahTQeM5ZTtoDZgBMbx2OmkWLab1t8xTWLHek50VWbsFyi2Uwg3/asnu4P6zpS+hsqWMXmBqTk3PvilmZFvqGKYfG3qmsmZBxrCwjD8lURkPEHiic27g1B6SmJYbmtpNiG3gnmAOYFk84ZpYdt9eNz4L/T+MbSqgoownoS1c9oypn0mT0YnGW1bQEhn5UR6Xj7qlfDKlo5/23oRmY/TyVOdAB8NEdVxf+L6xgX9ENtOesNFD5F20/SbZXRy8tvP9Wbg6fii3r+E7Q1mYZuTbxyYVe0rHP/3UPWNBHdtG5F2HwqKIYDyRk0iWgHkwKAyS4XQBu4fqFUpECeFjfQDa2NHN0YbJ2T2V6OrDVobLybIwX5HGO6ZHgcrsxVM+uoHHAAaCq3KMHV2TUnQoQumkFSTkU0oqmLAGnj2Lc0UqxPpO5NI3fxs5pQ6WTEOFkkCKTK7EIWWIpuZQjZzyk6R28QdbQjcyMrKY9BtvdHgVP/1fyffHp8Mnv5I5RHVbHn3XFfvHL/+O9V5x/RBpOj+4G9Xmyl5v1rD39V7g0WDQe3cOv7r53ttAySYNimRBBruDPNhShYViJb8N2p70T9mLshZOvsEsLc+OmkVwmaYTnzspiJ2KndCl5AXpDxmUDrmCM4R7Ue8eACUk84Kmjcy2ljnE2P8/evXjSrakTlCkRDVEAHxCTTFrjLb6jkendrWvAMPrWHfTTsgCxtMGx6dldNpL+45K4zTkfFAt367qnHHADeyB0DwCIIagNNhUYcTcdaojVOEa5xodlxClXHVxqDQGwClmueMvMNRgOXACOW0oafrHzAhUbLPxBZS6EgUzHiAKxoKgPtFJROc9DTOdCleL8xrCaJLqF0wBgHuB01kVRiZpQQW0kwjonCYzmBrZ0qCAfcEmm//CUwQb8zI0htl4m4Ovx/Aj4rcx3B14LA4vifpEYIDhkNUsyodayol1PTMoV9zE9YdHFBajuCdFzsGiBIMqD2EEjc4cxVOHDoG1DfDmNXypSIltSjXIzM0DJMKPeZikkPoWplC1o4A9Tiqj8xQ/yeECPfoi3vXQLpdHWyrJJILGBws+vNO0gzQqHgsAMeLUlnchvCK3IO+LrrvweTCuGWbAVpREzuJyL2rOz7gayxa30g7BeoppHE13YFD+nLgcGtjAMEpu9h3holVia6jWeOgh9U4/ko478Doy6SsXk7Jy739KOBj0j9S9PBsk9SsjSMgtSrpWwLaoOzkfJYJ3cDEs5QrP8q95Rm7FfqtgIH8SkoBHl02Z64S7MK5vqT6AMUPohcHOLh+G3LY1cEWqAaGPHxn/uIsG1sXS+YCdexdbkqpGwTz0HCCWme1kajZuU7jXWAYky+eyVdzfIcUgWGICZ09QK/0F+E1goBXzK+O3efUBQA4Jcqx/LZh3cDhxgTjO0aDjV/SVGLFtjuI1lT0pdGaui8D4WaHd2bsw24Vflyuob3EV7cXq8uruxDqQFWL++q/ZHTLsiiwapv+hVa0MOb/1YjFh8vlytsQX3963gyjd21FfZWd+Pf2uP3YztmxMInj7WqfgXsGuNFeC5yYxLw8Ps/UeMnwMNRBfS6GZhFjiY7c+03YWq5YbHLALqKEsfmK5/HNrMooVqw4ZXbq/jbbTtr08fB29Q0MMfb33ymjj89zMnBYHTXDo386scUB9BkPKeqhINSIIRL/kAKQ3Y9LvqwMdCPsb1gyTmMG0J7ApTvlywuJorpF1DSIzR1dnWLRWeHpI+8GcjQU432Hu6Up6hSrvjOdQhC1K0Pvid4bjXpvwJyfePgvTSca8rudGswjasiSgzi53K4pfcxYE+QD7ADcOKsBIWaHu0LbQuaNLjCte3LQYUG+dC8GiLs998vANXydtKYJ4LePgiPDcaOxYePU/n1BNqvL1ZxsX/34hz++/tNPr3/4M8CxdVXaF9wq07zMTDNuvzMqA08A8APWc4xkx/jx44EnB/fmL6vSQB2AqMK814MXgZtyoGLgEkIP2FxBO/2dPHes/RbRSZCzrVPbOTvUreNdgrPu2yXoNraz/f56ZN8/+sKvGXy7YNkTbPUrJsabsxtB0FcYYDEckiO1ozL+r/3VHYTqttTg4CPImRN1A7Vuyy23RQOx6qnbPozaP+sHx6Yfo9YvT1L3sajV0fw2K3CyjfsaUNS3WEvuuaGob7EjaAvY8ZBT+TnCNwi/WQGgQVy+rXYAL1UMEwLNYpjlELeLoqY93U1Yz1xj04QHI96Vrb6Ib3SEs5jvaQND0T9c+4fS4azgD6RFt8o/nx0Dpd3Vc+eH/wDhcGUxth0AAA=="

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
