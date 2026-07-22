package scripts

import (
	"os"
	"path/filepath"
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
		if !strings.Contains(script, "build-release") || !strings.Contains(strings.ToLower(script), "go") {
			t.Fatalf("%s must install Go and build release artifacts", name)
		}
		for _, forbidden := range []string{"huggingface", "nextcloud", "litert-runtimes", "llama-runtimes", "configure.", "go test", "curl", "uv tool"} {
			if strings.Contains(strings.ToLower(script), forbidden) {
				t.Fatalf("%s still contains non-build installer work %q", name, forbidden)
			}
		}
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

func TestRootBuildAndDebugScriptsUseExistingImplementations(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string][]string{
		"build-release.sh":      {"scripts/build-release.sh", "launch-g0litellama.sh", "Binary folder:"},
		"build-release.ps1":     {"scripts\\build-release.ps1", "launch-g0litellama.ps1", "Binary folder:"},
		"build-debug.sh":        {"go build", "dist/debug", "debug-g0litellama.sh"},
		"build-debug.ps1":       {"go build", "dist\\debug", "debug-g0litellama.ps1"},
		"debug-g0litellama.sh":  {"G0LITELLAMA_BIN", "launch-g0litellama.sh"},
		"debug-g0litellama.ps1": {"g0liteLLaMaBin", "launch-g0litellama.ps1"},
		"g0litellama.sh":        {"build-debug.sh", "debug-g0litellama.sh"},
		"g0litellama.ps1":       {"build-debug.ps1", "debug-g0litellama.ps1"},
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

func readScript(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
