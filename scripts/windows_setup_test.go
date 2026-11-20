package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSetupScriptsOnlyInstallGoAndBuild(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	configure := readScript(t, filepath.Join(root, "configure.ps1"))
	if !strings.Contains(configure, "LITERT_TEST_COMMAND_TIMEOUT_SECONDS") ||
		!strings.Contains(configure, "WaitForExit($TimeoutSeconds * 1000)") ||
		!strings.Contains(configure, "-EncodedCommand") ||
		!strings.Contains(configure, "taskkill.exe /PID $Process.Id /T /F") ||
		strings.Count(configure, "Invoke-ExternalCommand -Executable $Executable") < 3 {
		t.Fatal("configure.ps1 does not bound every LiteRT command")
	}
	install := readScript(t, filepath.Join(root, "install.ps1"))
	shellInstall := readScript(t, filepath.Join(root, "install.sh"))
	for name, script := range map[string]string{"install.ps1": install, "install.sh": shellInstall} {
		if !strings.Contains(script, "desktop-build") || !strings.Contains(strings.ToLower(script), "go") {
			t.Fatalf("%s must install Go and build release artifacts", name)
		}
		for _, forbidden := range []string{"huggingface", "nextcloud", "litert-runtimes", "llama-runtimes", "configure.", "go test", "curl", "uv tool"} {
			if strings.Contains(strings.ToLower(script), forbidden) {
				t.Fatalf("%s still contains non-build installer work %q", name, forbidden)
			}
		}
	}
	setup := strings.Index(shellInstall, "./launch-g0litellama.sh setup")
	start := strings.Index(shellInstall, "./launch-g0litellama.sh -launch-runtime=false")
	if setup < 0 || start <= setup || !strings.Contains(shellInstall, "http://127.0.0.1:9379/") {
		t.Fatal("install.sh must print Linux setup, start, and the default browser address in order")
	}
	if !strings.Contains(install, `.\launch-g0litellama.ps1`) {
		t.Fatal("install.ps1 must print the Windows launcher")
	}
}

func TestLaunchersForwardApplicationHomeEnvironment(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"launch-g0litellama.sh", "launch-g0litellama.ps1"} {
		if script := readScript(t, filepath.Join(root, name)); !strings.Contains(script, "G0LITELLAMA_HOME") {
			t.Fatalf("%s does not forward G0LITELLAMA_HOME", name)
		}
	}
}

func TestShellLauncherSelectsPlatformMode(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("the POSIX launcher requires a Unix host for the fake executables")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	for name, content := range map[string]string{
		"uname": "#!/bin/sh\nif [ \"$1\" = -m ]; then echo arm64; else echo \"$FAKE_PLATFORM\"; fi\n",
		"core":  "#!/bin/sh\nprintf 'home: <%s>\\n' \"$G0LITELLAMA_HOME\"\nprintf 'arg: <%s>\\n' \"$@\"\n",
	} {
		if err := os.WriteFile(filepath.Join(tmp, name), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name     string
		platform string
		args     []string
		mode     string
	}{
		{name: "Linux default", platform: "Linux", mode: "--headless"},
		{name: "Linux setup", platform: "Linux", mode: "--headless", args: []string{"setup"}},
		{name: "Linux paths", platform: "Linux", mode: "--headless", args: []string{"paths", "--models", "/model store"}},
		{name: "Linux check", platform: "Linux", mode: "--headless", args: []string{"check"}},
		{name: "Linux desktop denied", platform: "Linux", args: []string{"--desktop"}},
		{name: "macOS default", platform: "Darwin", mode: "--desktop"},
		{name: "macOS headless", platform: "Darwin", args: []string{"--headless"}, mode: "--headless"},
		{name: "Windows default", platform: "MINGW64_NT", mode: "--desktop"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{filepath.Join(root, "launch-g0litellama.sh"), "-addr", "127.0.0.1:9381"}, tc.args...)
			cmd := exec.Command("bash", args...)
			cmd.Env = append(os.Environ(),
				"FAKE_PLATFORM="+tc.platform,
				"PATH="+tmp+string(os.PathListSeparator)+os.Getenv("PATH"),
				"G0LITELLAMA_BIN="+filepath.Join(tmp, "core"),
				"G0LITELLAMA_HOME="+filepath.Join(tmp, "app home"),
				"G0LITELLAMA_HEADLESS=",
				"G0LITELLAMA_LAUNCH_RUNTIME=false",
				"LOCALAPPDATA=",
				"ProgramFiles=",
			)
			output, err := cmd.CombinedOutput()
			if tc.mode == "" {
				if err == nil || !strings.Contains(string(output), "headless core") || !strings.Contains(string(output), "http://127.0.0.1:9379/") {
					t.Fatalf("desktop request error = %v, output = %q", err, output)
				}
				return
			}
			if err != nil {
				t.Fatalf("launcher failed: %v\n%s", err, output)
			}
			for _, want := range []string{
				"arg: <" + tc.mode + ">",
				"home: <" + filepath.Join(tmp, "app home") + ">",
				"arg: <-launch-runtime=false>",
				"arg: <127.0.0.1:9381>",
			} {
				if !strings.Contains(string(output), want) {
					t.Errorf("launcher output = %q, want %q", output, want)
				}
			}
			if len(tc.args) > 0 {
				want := "arg: <" + strings.Join(tc.args, ">\narg: <") + ">\n"
				if !strings.HasSuffix(string(output), want) {
					t.Errorf("launcher did not preserve command arguments in order: %q, want suffix %q", output, want)
				}
			}
		})
	}
}

func TestSourceLauncherRebuildsMissingOrStaleWebAssets(t *testing.T) {
	t.Parallel()

	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("the fake executables require macOS or Linux")
	}
	launcher := readScript(t, "../launch-g0litellama.sh")
	for _, tc := range []struct {
		name, index, want string
	}{
		{"missing", "", "bun install --frozen-lockfile\nbun run web:build\ngo run -tags webassets ./cmd/g0litellama --headless\n"},
		{"stale", `<meta name="g0litellama-ui" content="svelte" />`, "bun install --frozen-lockfile\nbun run web:build\ngo run -tags webassets ./cmd/g0litellama --headless\n"},
		{"current", `<meta name="g0litellama-ui" content="react" />`, "go run -tags webassets ./cmd/g0litellama --headless\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for name, content := range map[string]string{
				"launch.sh": launcher,
				"bun":       "#!/bin/sh\nprintf 'bun %s\\n' \"$*\"\n",
				"go":        "#!/bin/sh\nprintf 'go %s\\n' \"$*\"\n",
			} {
				if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if tc.index != "" {
				dir := filepath.Join(root, "web", "dist")
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(tc.index), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command("bash", filepath.Join(root, "launch.sh"), "--headless")
			cmd.Env = append(os.Environ(), "PATH="+root+string(os.PathListSeparator)+os.Getenv("PATH"),
				"G0LITELLAMA_BIN="+filepath.Join(root, "missing-core"), "G0LITELLAMA_ADDR=", "G0LITELLAMA_UPSTREAM=",
				"LITERT_LM_BIN=", "G0LITELLAMA_RUNTIME_HOST=", "G0LITELLAMA_RUNTIME_PORT=", "MODEL_FILE=", "MODEL_ID=",
				"G0LITELLAMA_LAUNCH_RUNTIME=", "G0LITELLAMA_IMPORT_MODEL=", "G0LITELLAMA_RUNTIME_VERBOSE=")
			got, err := cmd.CombinedOutput()
			if err != nil || string(got) != tc.want {
				t.Fatalf("launcher result = %v, output = %q, want %q", err, got, tc.want)
			}
		})
	}
}

func TestPowerShellSourceLauncherRebuildsMissingOrStaleWebAssets(t *testing.T) {
	t.Parallel()

	powershell, err := exec.LookPath("pwsh")
	if err != nil {
		powershell, err = exec.LookPath("powershell")
		if err != nil {
			t.Skip("PowerShell is unavailable")
		}
	}
	launcher := readScript(t, "../launch-g0litellama.ps1")
	const fixture = `
function bun {
  [Console]::WriteLine("bun $args")
  $global:LASTEXITCODE = 0
}
function go {
  [Console]::WriteLine("go $args")
  $global:LASTEXITCODE = 0
}
& (Join-Path $PSScriptRoot "launch.ps1") -Headless
exit $LASTEXITCODE
`
	for _, tc := range []struct {
		name, index string
		rebuild     bool
	}{
		{name: "missing", rebuild: true},
		{name: "stale", index: `<meta name="g0litellama-ui" content="svelte" />`, rebuild: true},
		{name: "current", index: `<meta name="g0litellama-ui" content="react" />`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for name, content := range map[string]string{"launch.ps1": launcher, "fixture.ps1": fixture} {
				if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if tc.index != "" {
				dir := filepath.Join(root, "web", "dist")
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(tc.index), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command(powershell, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", filepath.Join(root, "fixture.ps1"))
			cmd.Env = append(os.Environ(), "G0LITELLAMA_BIN="+filepath.Join(root, "missing-core"), "G0LITELLAMA_ADDR=", "G0LITELLAMA_UPSTREAM=",
				"LITERT_LM_BIN=", "G0LITELLAMA_RUNTIME_HOST=", "G0LITELLAMA_RUNTIME_PORT=", "MODEL_FILE=", "MODEL_ID=",
				"G0LITELLAMA_LAUNCH_RUNTIME=", "G0LITELLAMA_IMPORT_MODEL=", "G0LITELLAMA_RUNTIME_VERBOSE=")
			want := "go run -tags webassets ./cmd/g0litellama --headless\n"
			if tc.rebuild {
				want = "bun install --frozen-lockfile\nbun run web:build\n" + want
			}
			got, err := cmd.CombinedOutput()
			if err != nil || strings.ReplaceAll(string(got), "\r\n", "\n") != want {
				t.Fatalf("launcher result = %v, output = %q, want %q", err, got, want)
			}
		})
	}
}

func TestFreshCheckoutDocumentsLiteRTLibcBoundary(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	readme := readScript(t, filepath.Join(root, "README.md"))
	for _, fragment := range []string{"glibc 2.27", "musl"} {
		if !strings.Contains(readme, fragment) {
			t.Errorf("README.md does not contain %q", fragment)
		}
	}
}

func TestRootBuildAndDebugScriptsUseExistingImplementations(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string][]string{
		"build-release.sh":      {"scripts/build-release.sh", "launch-g0litellama.sh", "Binary folder:", "g0litellama-linux-amd64", "g0litellama-linux-arm64"},
		"build-release.ps1":     {"scripts\\build-release.ps1", "launch-g0litellama.ps1", "Binary folder:"},
		"build-debug.sh":        {"go build", "dist/debug", "debug-g0litellama.sh"},
		"build-debug.ps1":       {"go build", "dist\\debug", "debug-g0litellama.ps1"},
		"debug-g0litellama.sh":  {"G0LITELLAMA_BIN", "launch-g0litellama.sh"},
		"debug-g0litellama.ps1": {"g0liteLLaMaBin", "launch-g0litellama.ps1"},
		"g0litellama.sh":        {"build-debug.sh", "debug-g0litellama.sh"},
		"g0litellama.ps1":       {"build-debug.ps1", "debug-g0litellama.ps1"},
		"desktop.sh":            {`bun run web:dev`, "G0LITELLAMA_DESKTOP_DEV=1", "go build -trimpath"},
		"desktop-build.sh":      {"scripts/build-desktop.sh"},
		"desktop-install.sh":    {"desktop-build.sh", "/Applications/g0liteLLaMa.app", "ditto"},
		"desktop-release.sh":    {"desktop-install.sh", "open"},
		"desktop.ps1":           {`-ArgumentList "run", "web:dev"`, "G0LITELLAMA_DESKTOP_DEV", "go build -trimpath"},
		"desktop-build.ps1":     {"scripts\\build-desktop.ps1"},
		"desktop-install.ps1":   {"desktop-build.ps1", "LOCALAPPDATA", "Copy-Item"},
		"desktop-release.ps1":   {"desktop-install.ps1", "LOCALAPPDATA", "Start-Process"},
	}
	for name, fragments := range checks {
		script := readScript(t, filepath.Join(root, name))
		for _, fragment := range fragments {
			if !strings.Contains(script, fragment) {
				t.Fatalf("%s does not contain %q", name, fragment)
			}
		}
	}
}

func TestLiteRTDefaultsUseCatalogModelID(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string]string{
		"internal/litert/litert.go":     `DefaultModelID        = "gemma4-litert"`,
		"configure.sh":                  `${LITERT_TEST_MODEL_ID:-gemma4-litert}`,
		"configure.ps1":                 `else { "gemma4-litert" }`,
		"scripts/real-runtime-smoke.sh": `${MODEL_ID:-gemma4-litert}`,
	}
	for name, fragment := range checks {
		if content := readScript(t, filepath.Join(root, name)); !strings.Contains(content, fragment) {
			t.Errorf("%s does not use catalog model ID %q", name, "gemma4-litert")
		}
	}
}

func readScript(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
