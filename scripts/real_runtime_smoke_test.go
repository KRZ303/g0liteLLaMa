package scripts

import (
	"bytes"
	"context"
	"errors"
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

	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is required to run real-runtime-smoke.sh")
	}
	if runtime.GOOS == "windows" {
		cmd := exec.Command(bash, "-lc", "printf ok")
		output, err := cmd.CombinedOutput()
		if reason := windowsBashSkipReason(err, output); reason != "" {
			t.Skip(reason)
		}
	}
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("bun is required by real-runtime-smoke.sh and the fake runtime")
	}

	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve g0liteLLaMa root: %v", err)
	}

	tmp := t.TempDir()
	fakeRuntime := filepath.Join(tmp, "litert-lm")
	if err := os.WriteFile(fakeRuntime, []byte(fakeLiteRTLM()), 0o755); err != nil {
		t.Fatalf("write fake runtime: %v", err)
	}
	modelFile := filepath.Join(tmp, "gemma-4-E2B-it.litertlm")
	if err := os.WriteFile(modelFile, []byte("fake model"), 0o644); err != nil {
		t.Fatalf("write fake model: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, bash, filepath.Join(root, "scripts", "real-runtime-smoke.sh"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"LITERT_LM_BIN="+fakeRuntime,
		"LITERT_HOME="+filepath.Join(tmp, "litert-home"),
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
	if err := os.WriteFile(fakeRuntime, []byte(fakeLiteRTLM()), 0o755); err != nil {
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

func fakeLiteRTLM() string {
	return `#!/usr/bin/env bun
const http = require("http");

const args = process.argv.slice(2);

if (args[0] === "--version") {
  console.log("litert-lm, version fake");
  process.exit(0);
}

if (args[0] === "list") {
  console.log("ID              SIZE");
  console.log("gemma4-e2b      2.4 GB");
  process.exit(0);
}

if (args[0] === "import") {
  process.exit(0);
}

if (args[0] === "run") {
  const hasAttachment = args.some((arg) => arg.startsWith("--attachment="));
  console.log(hasAttachment ? "fake multimodal response" : "OK.");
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
          { id: "gemma4-e2b", object: "model" },
          { id: "gemma4-e2b,gpu", object: "model" }
        ]
      }));
      return;
    }

    if (req.method === "POST" && req.url === "/v1/chat/completions") {
      req.resume();
      res.writeHead(200, { "content-type": "application/json" });
      res.end(JSON.stringify({
        choices: [{ message: { role: "assistant", content: "OK." } }]
      }));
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
