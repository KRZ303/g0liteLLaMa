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

// Official 0.19.2 wheel sources are fixtures because the subprocess validates their pinned hashes.
func decodeLiteRTSourceFixtures() (map[string][]byte, error) {
	encoded := map[string]string{
		"python/litert_lm/engine.py":                               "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",
		"python/litert_lm_cli/config_schema.json":                  "H4sIAAAAAAAA/82WTY/aMBCG7/wKK7tHINCq7XZ7qtpr1d5XK8vYk+Al/pA9QUWI/17b4SMUohY2EnvBZMZ+5/HEk/F6QEh27/kcFMseSTZHtI95/uKNHjXWsXFlLhwrcDT5lDe2u2wY16HECuKqr9Z+M7qQ5da+sslsZi/AsbFZZyw4lOCDZx0swSagYHWFe0NEcVDEpXd5cEotURrt8x9GQLWNkGZuho2Cig7fFjgTO9mZEEmMVb9OSS4JHYIPdr8Jo0saXQ3J35I77L2t+x/4Z9KX7DPGF6DFkbEl49FJXe5lkg90rYLvKeO2zoYkK5tBh+H5aOI9N0qBxvSGhQBBpCZLcD7shEzG0w/jSbafvzksjcIU5w6YoNzUGrvopEYowR3jqZArlQin/dCwWkhD32SiljJOeZtsnIVSvwpJSL+IMAqUcauEZfqiUuw3DXEompAxf9uDhaBCTTKsXWeeAuqsm2MynvREYiy1/TCEBO+y1Cfd4ravygN0ltdZgqsjhUKkAnj4ulOPYD0NR4T6leY3ToAFXlcM5RIavFi+fxEZDT9jB3xqGQlZnxR9q9SNjo+mKOLABLMxQPa8GXZIzIypgKVF7a18B+uAMwTRtE0iPTF6SApW+eahKMbZpiV68efkSxDMg0y+oyTszMTPnWd4LvXiTM5ONtZPxWyj0VktSri2f476aqA85IvF+wsVDBndhr+8MRT2/bv46gs7/RjHwL//8/CqDrG7mf3ruhcP1+H2NtgM/gBuXcaoAAsAAA==",
		"python/litert_lm_cli/config.py":                           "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",
		"python/litert_lm_cli/commands/serve/util.py":              "H4sIAAAAAAAA/+0bXXPbuPFdvwKjPES6oZhc2l6n6rBTn+00mjp2xtZdeuPxUBQJSWwoQgVB27o0/727+CIJkrLSJr1p5/IQS8Bid7HYb0DPyCnb7Xm63gjy6uWr78h8Q8nV2dsLclKKDeOFP3g2eEYu0pjmBU1ImSeUEwFAJ7sohj96xiM/Ul6kLCev/JdkhABDPTUc/xEw7FlJttGe5EyQsqCAIi3IKs0ooY8x3QmS5iRm212WRnlMyUMqNpKMRgJskJ80CrYUEUBHAL+Db6s6HImEZFj+2wixm7548fDw4EeSW5/x9YtMQRYvLman55c35xPgWK75Ic9oURBO/1GmHPa63JNoBwzF0RLYzKIHwjiJ1pzCnGDI8ANPRZqvPVKwlXiIOAUsSVoIni5L0ZCWYQ82XQcAeUU5GZ7ckNnNkHx/cjO78QDH+9n8zdUPc/L+5Pr65HI+O78hV9fk9OrybDafXV3Ct9fk5PIn8tfZ5ZlHKMgKyNDHHUf+gckU5UgTFNoNpQ0GVkwxVOxonK7SGPaVr8toTcma3VOew3bIjvJtWuBpFsBeAliydJuKSMiR1qb8wWA4HN5sIhRazDglpUgzkAwtJLltlEdrxHuRCno9n1y8JQXl9ziSpSsa72OQuw8oBoMVZ1sShqtSlJyGIW6EcQFMgNoo8homZllGYzniR8vYAJ5GWYan5ZGZoDwSjA/0TMxyQR9Fli7NCGqHj4xQC1Sw+AMVioLY75BDPXOS7wcWFajEB/sNNkq5CLOtWma/hgBGLPHtluUHALYsodlA8P10QMgz8m7/bjbVkJNsO1mWaYZCX4LsQVZS+DvOBDOnkQo494ecgJZ/gLP0AYtDTKPweZmLdEt9udyQzwBgS0WURCIKd8tXA22TMzl9zjnjirHvo59pNq3Th0PXWKSVKNHB9APjHwpghxLOmLAMHUd+MIizCFRZKczF2xt5SqPaiflv5vN3aniMrIH2nJaFAAo4QRQQERzkoTW6ALOjuagpIc1BK2ldBweA6URo6ywQL6mJUMFPpYtsYUnzQqDn8tD+LhmOrKSzS3OwhChLf0Z7RITyrMM0UYjSBJgCQwRutSeT8yQuOYeZbE8yFiVgWOBucFaRQyoD5eSQlkK8hM3SXOMFa0zQI5lRdLrSpSESjbyGrIZmGz2GebkNBYN1hcIGY+m23BIYX2pO5Sya1Spdl2j5xrNo5Jq9ThL3KTqX8AiGEamCBkwxS6S3beCKyiRlx6KSwL2YwJ/cSy8TSk0ED6BPu5ohOIO+gVZI1YHRRxqXCNJ5NjWrZzmoZiGxKezVUccYpNCHViBtxVII6zChXBd+oHuNUEZm+EpEucsqn9+B/glmKRx3gqLqU34z32sGGnmfMVQEnjKLilS3gXiaUkNKFfrjjcPdU6eIKsSfp8sVcrXOWkmnRlZUPkvLKyJy2WEaEDHZA01CBklgivZ+ogYg3bi+IXpUgyYJZhjhKtqmGejajQyXZpioYTKi/tonJ6/D2eX5HGnpj9+NfeWo0csmdAVxHtUhDEeawYJmK89+RgceatRTpci3kDh5oEPizoBdQ65GC/EmwrjITzFoTKV13tZjxfdRQTEsNKEtkpYEasR8378jARmNEXisIsKGFcIjIQw3uRxoRR9Oh+itEWxa25rfFB8ul/LzjXwkbFFCrBqNfSucJg2va8vjQUWjuRcg4oxUoO3AZkf8c2XN/1SRLKgsWa6sTBVk1AdkdbXC+r1W1D60TuCBg+4DdY3uaBqOHR2/rjM2VMtP7PwZTM8xPvRg6osENVzLAhMXcVoPAz3Y+sKAUmHIWrUKP8lM29PXtMHMHVaLLl9+QEE6fPPRx9Hvfv8NFJ+pE9p7xRkraOMMR4h3TCZ/knDK9DEvRUBZSEFpWVBR1LOk7qDvoRuJ8r0sirRXOaA8WFVidK3IHtQ18C30UfoWXOCR6v/x04uP1EArLJ3JYzBpeq7R0x7aZPY4q/J6ruYh9kkAkGQk448iQDYUMgFeYHUObg/FvWNY6vu1qAMHGmq4rgNTblL6dticBvTXVIyGV3JqOO4Km7AAYCKoHSRSvS+PDB24oQexZDxQcSQqQLQc176OsoLa+PGNjB9uWKqfTVHtYjQ8iWOIDBNwF4KzbCLj90Qz6yE2c6w1gnNeKnoUyh+zaVRR/fHL0VfLx72rf4z4HtlsSLfNqxGOGf9Mdt5SsWEJin/4l/O5R95d3cD/V+9kO2XYy50el5bcifeNUpChV4dEELDtCYYBTzfS0p+1Zf9topWcJpP3qdjYpeNG/K+r6djobsJCzbKjulib7/YZRMwp9pewFA/S/B4y7WSSR9uaucrdGcMYvXr5spY8ODQHSBK0GjQgrBL3UCckKkyM9Gocmjr1utrYN55T9WJe1axXW0HC6yxEW/mAN5AScNMW7TWuKRTy9N60S6oOgG4O6IoF22V2cwVJBTblVikHL6O9jWwLXKQrip0L8ha7WXQLiJBOsxzS8RHccUTWGVuCCe1JEbMd+PcaAyB+VvIYm5VCOn883pTTGMMB+C76iF1H4ER3S7DXAstlQ43lOnzIZofeim5uEbb8OyDBNHtCZmZTOr+Y5fcgx4IswPsDNA/DBUn2oBxpLNksdxp1xDmkMpmuu+RJKHGkUEBsZU8sX1EIXtjbMRJCinNsG+a1whbYl/1ExeXzguwi1XYwpTJuDI0KJaZ1MgXVVTQZt4IA9lJkH5EtTPRaoCwWOoC4ySzsreQIzkqYMBWzFJKgUDhhsyxjbFeocgWrCrIAfrV2L2DLuRTLMoMkvRir1hBfa79jFN42B+yJNE3A1sO1o3E7QNy4A13Y1kpfbBTna6e7c7VD0UVZbaGpALGDy2G9rsGex7vyuUeer9WfHP6Mu3s8HTibIBa1FASYVslNSMA9FKr527IEVzFxbZQWprf2Os3oJROvWZknqstIZvUmmG5nwl+xAedHVZoDx69UTmVHW/AGEtx/K//HPqPOQDnVijoyIpeuVDcjtr7EBL5OccORszZPo9VQIiYfDZJPcvkKIYYSIRp0dg+x0hyE4QgUHpJEPTrSfz2tACCUYIvut5nD9iyutSBMxKihMUMi4uix1QwWKUXwsRaa3E6rf5Ft3+rv/vx1eDGbn4c/zm4gxITnl6dXZ+fXBvMn8yGLljQLhoppGb1wD40k+hffwskPZ7Mrs4Pwzfu+TUiu7R7sMTq6b3aj50PV9AyZNBqzq+YaOGNINZpjQ01GtecOI1U5OeKQ0EO7LoRAEaJ7DvStgt8YLmko9V8NIoWR/Ijr8cqnzCL0VmFCVTOoQpMzvtUBvgNuVD+vJ3nuwiC3IDWlo5QOMQU4SswVkS48wwM0sI1jTv9A3a78B/Az6mPUZItYo/WAmJYbZPWmXDKepydgtWs4gK3yT73KeCASBDaKWBhM3zWctcOg5Zu6wF19D/pMoWux670Cx591rXG8RdB0H50rOk806DwBuX5sKgQug1Wf3FVhIa/0fBpvWCVyNVaIfUbrdQBkJpBaTmzOWGt+qygzrQUKz4btoYOCfHQPBoDdsPyx5xg+jRsFB+BbB8M9xYqkNqH0VP3/jMyvzq6mZPnid9/+5uXvv3v52z9AxnZT7tT1Y5mJFG8KwOSad0OFzGCgJoB0UCPizuZHD5s03uibbV7uZDYEWSyTt9IgRcBW6LxDH0JH72Rcn3cP6amORZ9NNXoVjgG1pqrY1VrkhgMXoBXAXQA3Orbmu/2V6Te11bOunKvhrEMZ7c0U6qPeN+ZRn6AGRnWJ91FufbKVl1tLWb9fw2A0TG8ncBXZU9UoJF94SZCuIbLQ22WUTCCwl1g4TXB7d51xM+jReEOzKemg+dU29OvSDhrfDIgNmkEjfNrrh44ApuNRoILUAYjQZqB1v9G1wFT+lvEONQi6Bs0CmmOpHy4hx91sI/4hwF6JmSzBxrB+WJYrSIOLECqZKAuh5sT6guUWtlIA39aG0h77zUr7zi6zqoWllmF1xKI+E+sPQH0214o6PbbnhprDJtgTX3RQMTHkiVaJ01v/Wk0TtxvSbNsf2xZxr3SPbJD8fxTHxxW3zn3Ir1Xur1Xu/06V+8uUn33Fj+MajyuD2jeNTxVErcvGY0ujvpvG4+qcnkvG7orn6YrFEdaXqV1cf/8fVjGfXZo8uU1VLvRWCK4GtbPrLnU5ANSfpvcrwwHQztz/yaS+JkM3v3cP7KhMf1AJvi/hb0a1r5/5/xdy+e4stq0xbj7bqTHtzLZLZ/pz3APa05e79muR6z7chPTP1YNnX3+U77Apr+eqMaeRsHlqoyBvpHL4kEQO9D0VaqStmh4EsKIAigWCF+I2SWOhXlUBujv9/GoH4WInTDrbBFEQgrHMoMBRnfWqySLa7jLFOoSvOl83auZUTjTWiE2af6jKtfqiuZ7qWAXA+CwH9pq4BV8dw2kFdqahHGQySzfP029rD3XM4/VbR1J65Z3qeNzd3elM/qeUZgleNeoXJOAGcvqAL0rkqSak8YAIo1IE8sJsHAih5shM9QqUBtYTVB9PPxPN8G1FsctS/VjF3vzprPp5QczZ4q0svjBcuIe+IKMFCCIvMuTFDt9OJ9/eLTzAhL9WwGQenylmkAXzFJ+pYuotMy1gd6GUow+TQoT8wbax2uUoAlQXw515+YreVre1kMDYxwS8g2Mkivhsd9w8b1Yi3EYi3mh8i+53LwspYZC00K+1E/N+FbZ7n7KykBwAgtHi9hscC102PAkaqr3rL1GBVVqUi7vFWG1ZJvWqheA+BeIUX4IeKMrqT+RtDTbSWvSwoTkWefISe9Gs2Ba6jVd/DKwrvPYluEbs97iEd/K8G7xbnaKPcVbKA6i/VkfBPTctaCWeQzqmeTUOZt7C1K0y/bqmEWp/ZCtNdEzqRTxgAd8qsyv8ocxoEb7j7HE/h4mFlYdthTqey+LTE03d87s9l11kZrpWHfRcFkMNqkf/pUYpp6N06kS/L1+M8Bg9qfqVqo4XqEucKlNZoEKJxmuJunuS+KTNN5EsQJtjxhO1dk1zdJtoXwbAnlvBqjfuEhu+QoujnCxBR5N7FL382RaYXZfFKWOzaMNtsb5bVOW3MnBtM4E1nhXsyhzsyLz5atrMuHELVH8gZ9M+lx1TIqKi2Y5kQ10sSFMhvApj34mbrKhWVjX2Vqu/TAYGp1IHOeIRYt/KvreCQSWXga2DPquuGTZinSpxN+DFRugMtSZX8/jrwnYpk9F85J7F+JPt7tihjgIHfxSY99Q3SJkEx4hwoG4Mv9D28Sd8ZNSo9TBOfl1ByFqjWw6gcX2aNu3QxP5LIi1QUxyqFLadu+I/w2rQZ2PayoKGrWHVIRhE+zQOcSLEjAjkF8hnmhVU0yaDbhNtGWnQY7QHzTZ4wqRByE7z/vMF3vvgF7+i75epTeWbO9N6k6zCslv5wbxdbPr1UcPTTkknEudprkP+9iUSaeBBWvpHlITsMVKRrsiEdqZ+4Hgu/+CDtS+ropUZK3V96gJTNmUb5n8EK+mqSyQdgC7XfS+2mz7lUJxs071r+gLHntrW4oD3mcQTZuF6mqbkv8Zp/QtphSd9MT8AAA==",
		"python/litert_lm/embedding_engine.py":                     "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",
		"python/litert_lm_cli/commands/serve/openai_embeddings.py": "H4sIAAAAAAAA/+Uaa3PbNvI7f8Ue88FkS1O2m1fVqjNK4l48deyM7bTTcT0cSoQkphTJEqBlnc///XYBkAD1cpLe3LRz8UxIAot9YZ+AnsDrolxW6XQm4Ojg6DlczRicv3l3CsNazIqKh84T5wmcpmOWc5ZAnSesAoFAwzIe40PPBPAzq3ha5HAUHoBHAK6ecv3vEMOyqGEeLyEvBNScIYqUwyTNGLC7MSsFpDmMi3mZpXE+ZrBIxUyS0UiQDfhVoyhGIkboGOFL/JrYcBALybD8NxOi7Pd6i8UijCW3YVFNe5mC5L3Tk9fHZ5fH+8ixXPMhzxjnULE/6rRCWUdLiEtkaByPkM0sXkBRQTytGM6JghheVKlI82kAvJiIRVwxxJKkXFTpqBYdbTXsodA2AOorzsEdXsLJpQuvhpcnlwHi+OXk6u35hyv4ZXhxMTy7Ojm+hPMLeH1+9ubk6uT8DL9+hOHZr/DTydmbABjqCsmwu7Ii/pHJlPTIElLaJWMdBiaFYoiXbJxO0jHKlU/reMpgWtyyKkdxoGTVPOW0mxzZSxBLls5TEQs5siZU6DiV67rnJcuHJ9C7Peyx+YglCaLiwPKkLNJcwAwxZbiQGDhNBbu42j99h0vPCsH60uyKCfKTxhlsxtRwLNlAzWVL4HVZFpXgINidcNK8rPHd4wiOG0Zapr2JqyqWZqIGeEAaEsXvLFdT3A8NQ6hFgSxzR9pnyzxut6YF8zoT6bxIkE+LOS+dow4Rd1wnaRGQ2uAjLXWIta/nLElj4GhZDK2b++gCpGgt6OtZLNAPcdOYUvG4yJELAWWMBPHjFj9owvFYOA0D2JPUorrK9uiD5I4k4T0fYg4LlmX0NFLlqLRbNIRlyZBXtXwvcPb0ItyGy5jIw/jDxSn54RwF4H3HOQzhCgWA40bUvkOeNUbSjXsdHr0ID/DvsP/tNy++Xdm03xzlivtvwX2tpNq/Qi76jWuRXL2PvMhdA5vA3r1+B3BR1yxz++C2aPfl0H6auIEBk1ogsLcofQGLosoSV08/7DnOUQivYjGercgD3rCxj0tlH/5fXsTrdgi64gb2hBFRMC7cdurGUso3IZyQLdj6uEVLHcWcPX8KSSxiQIv466vk3paczJyWtl7SVYwZ7q7DKTXoktx9CdYr8+l3ShtB+vOr84vFwU//nBbD4TAMQ9da/OCsvpF+n27Rb1aMMX7I9FfGYvb/pl8SHGXskew9UfTkihBV/bhGn4VYmWDQ2mGxf1dtmjC+ok9rYk2jJDCt/l4pIML8goQTBf5DBxFCY/KdxzJKLuLbx5X9PIR3Jt1ZGv+osiJF0q9B7l6b3P762rfD532rfhLGDfQTv4dQzgpRTKu4nFF2wHIzFn33wdboyl7s9oudnvGnYo+9ffa7HelfNOlv44Ze0OZx8bfauus/pf2doehQxqKOUm+C/w3pow2kN20oFtyOM6mKOUTRpBZ1xaKI6n4qUeMcuyxVrTuOHlN21HxhEJg171gW12OhcKEgZA56ZpgvGyBkOUtHYaXspMWaYYVZiSibq+XtZzTO0rApI0POKiw+9ZICa944jWiyyB3HSdjEFNKRKCLFqdeO9REtF9eTrIjFjQ/7PxDHZKmogtdUG1MDEIOcN5jglo2FLPTh5Pj4GF48e6pAvjlqcoXqB0LSJEAVL6LREislGGiNhNgy/u5N3O/vM5YbdvyHCYaJr8w3LWa4AbnGG46eP1VR2GuR+mHC5Ihbi8n+S9fXgmdHUU4hOUv/xTzkeF1W61vLPCTfQj5Pj6BZq1oiFLVRgxbeiye4IdhxzrFPIxCOXkk8a6FpPcpL1hDyPyrh8Xru3cFXcCfbtDvqcRGVTzKmEwX+AxyoMKGFvr6Dnpqxl9wYreCXljbCfoazyOy27nNoXHj0X59srtlj+LcxqFDHF62D94SIyyMAq1PycFGADIgARR4L2ejpdT4Nk35MTyRjCuDnXGsDJUyxLeOCTiAkOwGx4XfEpeEtsEihC4uL5ZS/ZcGadJ9MisTTwDQQUQDCjaT3cMqEpyKSLwFwvQUzaDKcDiUWLb1S58Ftq61QplG0Ix0OrFgI9w++hlVQ7ZwCVUANRUmT5lBidG06CfJUVnT9fhsKZyxOGO62bFEGCh79ArEFiOvQbwERmasc0yXbVOv6VnzVGljbjFBW7q/IfT3j2dqPZZ1piFRxyhn8HGc1O66qovK64f9Drk8PWNL2VKBqMfDkSYYOSSmHFtI3KX67YjxXJ2pSIL1yevctRcmTtG74DvGTwrCHzwCwGmBFLQaHB/LwoGK8xMTBPldFzTokEideqxtKbmp/jAyljDfW7upMaO+vXkeP6xf9G+dTGPkR0Xiyn9piunYh3bBjxrrma1fjlgFre7OmFbysw20j3sqqbF8eN6vNjmf4JrPOipE0ahk6jTF+iUETimuF8ca37M0lfX42Eb0ThFKuv9ki08pefIFMu7T5X5NJEtki05rrTzru3klQQhbH960O/lE9SHt5BIfKVCxjc8KkkdBDZZcwivJ4jvXfQ1tXtEWFlWwlFhWYlPXKmEoJN3BMqbEl78qx7dM3TXFy1hDmzeGmqcjUQeUeqQLZpcJE5+SRbEywx6JkzE02prsCi9XN6laeis0ZFb0wYkiwFEvSxGrqNKgCXSqoKmE9DXfz8PXuusWg9W92EyUNatQIFGeZZwHeqQJCnhxLwTtTo6LIfFNhWTRXEvn1I9zebcRyIznfwhbVQJ9E+m4j6h2YZRmzE7VepuoZgtlIw1/z4S9WQxfLFyHZIbC0gE/Spd1tPl43K5wyxhBadKMbCwHN0ViXpAbQ7P5piT8phtmxyxJ+QwRT10VRWXBhmOGevkUyfcJZkTMde97KOQ7vzy+vQJc6nLqiDddRHLzuYUbTEo2KZIn5XdMJlTY0sogmPV3NS0Cs1xoGGhU6upmUxxgRxcuBhFVlgjrv8E1864AqPA1tjsxGTOry6cEB1hbv6FIOA6lBYhMV1VKtV+jSBKMGdrCIJIAImeg03lowBdoGZK/DDRHQl7NmW6lEZLv5nLgn+S0mgURxYuI97jx7WOPb2EFHU+rIx7cF06bII5UwBjvSnGVcRgrPiBHARZ1T5Su//M+SSpnyI1LJEwDiR5f5tmgrc1Q2yra9sYvVtSoPgqehgrah8bey3Ho/8d5+GBlWSJAM3REsTUK4bN1XDfK+6Ulc2JPs0A2kYmcv1Mdeq7pozx94Rw1muBHcAkTPIrGNd3XTqoFsciOa5kratGFMb77Dvyzy85rLYiKmOCfYlFUrhX3Dk7Xm+0FzNPKZNACjXCovaLfQkvY0TXNmRSZUoWX1atpbc/2BfraWJbFsCVtFKfQmmZKoPSM+V5ONZbWuNzAb2o65fmNzuBmESN7dx1kkr935wPbyDfNqud8Jak17SdwpKeh8ER3R9n0ZF7xumAgasQb6qXRLoSGidIz4rlWylGkykJTI3Vhez1kVC9a2trw1oVs2xnU0HrbUTcWyy4zXQbDwxlacjtnslnuXT2/w7Ma/N5jXiIkFYzkcytLyviH2EMAUObs3Kx46p9a+9W6ZvJF+9ezyum9Q3fiOUcdaKBy0AcxIrOYw1JjtpJ3ecDBMzOtlLLPPKTajkMePCqDd8zAuMRkmXucerhh9ZGPRuYtYvYdL2B3Op51RA9zfxEED+6A18gSuzt+c92HUe/b86Nm3L5+9PIR9eF+UdYamBmWFRi20H0A8HtdkgdkSCvpVVOuMx9IDNEJ2h/GDcf2blnGBiQ0wM8UypapjfZrRx8Rh606RrnWs6xijA1KTfQOj7xlbFVpTzR1Op3iw5msuDy5Wb8s6ouL0ijW7ohAmInSm9R3cg9PJfupkj0ec2tUBXFU1W8+OjSt7RwcH/vq0wuF1brMo367dZ3XXmqXc684s6GgrpN+JMeO/XrcUS+p5GRFWr90VSlgJMjA48uFrcH9DgqG+U2hvEAiTVdwcywcd8stahgyjXGaYUPr0izP6CdtgVBVxss8awP1xXE9noqtEVXan+YRVdJurQw8LVnbXbl2c/wBIN7hlRSgAAA==",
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
