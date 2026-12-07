package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBuildAllScriptsOnlyInstallGoAndBuild(t *testing.T) {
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
	powershellBuild := readScript(t, filepath.Join(root, "build-all.ps1"))
	shellBuild := readScript(t, filepath.Join(root, "build-all.sh"))
	for name, script := range map[string]string{"build-all.ps1": powershellBuild, "build-all.sh": shellBuild} {
		core := strings.Index(script, "scripts/build-release.")
		desktop := strings.Index(script, "build-release-desktop.")
		if core < 0 || desktop <= core || !strings.Contains(strings.ToLower(script), "go") {
			t.Fatalf("%s must check for Go and build the core before the desktop app", name)
		}
		for _, forbidden := range []string{"huggingface", "nextcloud", "litert-runtimes", "llama-runtimes", "configure.", "go test", "curl", "uv tool"} {
			if strings.Contains(strings.ToLower(script), forbidden) {
				t.Fatalf("%s contains non-build work %q", name, forbidden)
			}
		}
	}
}

func TestCoreRunScriptsBuildIfNeededAndForwardArguments(t *testing.T) {
	t.Parallel()

	fixture := t.TempDir()
	binary := "g0litellama"
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	const coreFixture = `package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Printf("home: <%s>\n", os.Getenv("G0LITELLAMA_HOME"))
	for _, arg := range os.Args[1:] {
		fmt.Printf("arg: <%s>\n", arg)
	}
}
`
	if err := os.WriteFile(filepath.Join(fixture, "main.go"), []byte(coreFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	fixtureCore := filepath.Join(fixture, binary)
	if out, err := exec.Command("go", "build", "-o", fixtureCore, filepath.Join(fixture, "main.go")).CombinedOutput(); err != nil {
		t.Fatalf("build fixture core: %v\n%s", err, out)
	}

	for _, tc := range []struct {
		name, builder string
	}{
		{"sh", `#!/bin/sh
set -eu
printf 'build\n'
mkdir -p "$(dirname "$TEST_CORE_DESTINATION")"
cp "$TEST_CORE_FIXTURE" "$TEST_CORE_DESTINATION"
`},
		{"ps1", `
$ErrorActionPreference = "Stop"
[Console]::WriteLine("build")
New-Item -ItemType Directory -Force (Split-Path -Parent $env:TEST_CORE_DESTINATION) | Out-Null
Copy-Item $env:TEST_CORE_FIXTURE $env:TEST_CORE_DESTINATION
exit 0
`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var shell string
			var shellArgs []string
			var err error
			if tc.name == "ps1" {
				shell, err = findPowerShell(exec.LookPath)
				shellArgs = []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File"}
			} else {
				if runtime.GOOS == "windows" {
					t.Skip("the Bash fixture requires a Unix host")
				}
				shell, err = exec.LookPath("bash")
			}
			if err != nil {
				t.Skipf("no shell for .%s: %v", tc.name, err)
			}

			for _, variant := range []struct {
				runner, builder, directory string
			}{
				{"run", "build-debug", "debug"},
				{"run-release", "build-release", "g0litellama-" + runtime.GOOS + "-" + runtime.GOARCH},
			} {
				t.Run(variant.runner, func(t *testing.T) {
					root := t.TempDir()
					runner := variant.runner + "." + tc.name
					helper := filepath.Join("scripts", "run-core."+tc.name)
					if err := os.Mkdir(filepath.Join(root, "scripts"), 0o755); err != nil {
						t.Fatal(err)
					}
					for name, content := range map[string]string{
						runner:                          readScript(t, filepath.Join("..", runner)),
						helper:                          readScript(t, filepath.Join("..", helper)),
						variant.builder + "." + tc.name: tc.builder,
					} {
						if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o755); err != nil {
							t.Fatal(err)
						}
					}
					appHome := filepath.Join(root, "app home")
					for _, launch := range []struct {
						build bool
						args  []string
					}{
						{build: true, args: []string{"setup"}},
						{args: []string{"-addr", "127.0.0.1:9381", "paths", "--models", filepath.Join(root, "model store")}},
					} {
						cmdArgs := append(append([]string(nil), shellArgs...), filepath.Join(root, runner))
						cmd := exec.Command(shell, append(cmdArgs, launch.args...)...)
						cmd.Env = append(os.Environ(),
							"TEST_CORE_FIXTURE="+fixtureCore,
							"TEST_CORE_DESTINATION="+filepath.Join(root, "dist", variant.directory, binary),
							"G0LITELLAMA_HOME="+appHome,
							"G0LITELLAMA_ADDR=127.0.0.1:9380", "G0LITELLAMA_UPSTREAM=", "LITERT_LM_BIN=",
							"G0LITELLAMA_RUNTIME_HOST=", "G0LITELLAMA_RUNTIME_PORT=", "MODEL_FILE=", "MODEL_ID=",
							"G0LITELLAMA_LAUNCH_RUNTIME=false", "G0LITELLAMA_IMPORT_MODEL=", "G0LITELLAMA_RUNTIME_VERBOSE=",
						)
						want := "home: <" + appHome + ">\n"
						if launch.build {
							want = "build\n" + want
						}
						for _, arg := range append([]string{"--headless", "-addr", "127.0.0.1:9380", "-launch-runtime=false"}, launch.args...) {
							want += "arg: <" + arg + ">\n"
						}
						out, err := cmd.CombinedOutput()
						if got := strings.ReplaceAll(string(out), "\r\n", "\n"); err != nil || got != want {
							t.Fatalf("run %v: %v\noutput = %q\nwant   = %q", launch.args, err, got, want)
						}
					}
				})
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
		"build-release.sh":            {"scripts/build-release.sh", "g0litellama-linux-amd64", "g0litellama-linux-arm64"},
		"build-release.ps1":           {"build-release.ps1", "g0litellama"},
		"build-debug.sh":              {"go build", "dist/debug", "run.sh"},
		"build-debug.ps1":             {"go build", "dist\\debug", "run.ps1"},
		"build-debug-desktop.sh":      {"go build", "desktop/wails", "g0litellama-desktop"},
		"build-debug-desktop.ps1":     {"go build", "g0litellama-desktop.exe"},
		"run-desktop.sh":              {"build-debug-desktop.sh", "bun run web:dev", "G0LITELLAMA_DESKTOP_DEV=1"},
		"run-desktop.ps1":             {"build-debug-desktop.ps1", "web:dev", "G0LITELLAMA_DESKTOP_DEV"},
		"build-release-desktop.sh":    {"scripts/build-desktop.sh"},
		"build-release-desktop.ps1":   {"build-desktop.ps1"},
		"run-release-desktop.sh":      {"build-release-desktop.sh", "g0liteLLaMa.app", "open"},
		"run-release-desktop.ps1":     {"build-release-desktop.ps1", "g0litellama-desktop.exe", "Start-Process"},
		"install-desktop.sh":          {"build-release-desktop.sh", "/Applications/g0liteLLaMa.app", "ditto"},
		"install-desktop.ps1":         {"build-release-desktop.ps1", "LOCALAPPDATA", "Copy-Item"},
		"install-and-run-desktop.sh":  {"install-desktop.sh", "open"},
		"install-and-run-desktop.ps1": {"install-desktop.ps1", "LOCALAPPDATA", "Start-Process"},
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
