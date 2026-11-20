package scripts

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
)

type releaseArtifact struct {
	dir      string
	binary   string
	magicSet [][]byte
}

var releaseArtifacts = []releaseArtifact{
	{
		dir:    "g0litellama-darwin-arm64",
		binary: "g0litellama",
		magicSet: [][]byte{
			{0xfe, 0xed, 0xfa, 0xcf},
			{0xcf, 0xfa, 0xed, 0xfe},
		},
	},
	{
		dir:    "g0litellama-darwin-amd64",
		binary: "g0litellama",
		magicSet: [][]byte{
			{0xfe, 0xed, 0xfa, 0xcf},
			{0xcf, 0xfa, 0xed, 0xfe},
		},
	},
	{
		dir:      "g0litellama-linux-amd64",
		binary:   "g0litellama",
		magicSet: [][]byte{{0x7f, 'E', 'L', 'F'}},
	},
	{
		dir:      "g0litellama-linux-arm64",
		binary:   "g0litellama",
		magicSet: [][]byte{{0x7f, 'E', 'L', 'F'}},
	},
	{
		dir:      "g0litellama-windows-amd64",
		binary:   "g0litellama.exe",
		magicSet: [][]byte{{'M', 'Z'}},
	},
	{
		dir:      "g0litellama-windows-arm64",
		binary:   "g0litellama.exe",
		magicSet: [][]byte{{'M', 'Z'}},
	},
}

func TestBuildReleaseArtifactsHaveExpectedShape(t *testing.T) {
	t.Parallel()

	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("Bun is required to build the embedded web UI")
	}

	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve g0liteLLaMa root: %v", err)
	}
	out := t.TempDir()
	// A relative output path must resolve from the caller's directory.
	arg := out
	if rel, relErr := filepath.Rel(root, out); relErr == nil {
		arg = rel
	}
	cmd, err := releaseBuildCommand(root, arg, runtime.GOOS, exec.LookPath)
	if err != nil {
		t.Skip(err)
	}
	cmd.Dir = root

	cmd.Env = append(os.Environ(), "G0LITELLAMA_VERSION="+stampedVersionProbe)

	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build-release.sh failed: %v\n%s", err, output)
	}

	// The release matrix is a contract, not a lower bound: a target that
	// silently disappears leaves users of that platform with a clean run and
	// no binary, which is the failure this test exists to catch.
	assertExactArtifactSet(t, out)

	for _, artifact := range releaseArtifacts {
		artifact := artifact
		t.Run(artifact.dir, func(t *testing.T) {
			dir := filepath.Join(out, artifact.dir)
			assertRegularFile(t, filepath.Join(dir, artifact.binary))
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 2 || entries[0].Name() != "README.md" || entries[1].Name() != artifact.binary {
				t.Fatalf("unexpected files in %s: %v", dir, entries)
			}
			assertRegularFile(t, filepath.Join(dir, "README.md"))
			assertMagic(t, filepath.Join(dir, artifact.binary), artifact.magicSet)
		})
	}

	t.Run("host artifact reports the stamped version", func(t *testing.T) {
		hostDir := filepath.Join(
			out,
			fmt.Sprintf("g0litellama-%s-%s", runtime.GOOS, runtime.GOARCH),
		)
		if _, err := os.Stat(hostDir); err != nil {
			t.Skipf("no release artifact for host %s/%s", runtime.GOOS, runtime.GOARCH)
		}
		binary := "g0litellama"
		if runtime.GOOS == "windows" {
			binary += ".exe"
		}
		assertReportsVersion(t, filepath.Join(hostDir, binary), stampedVersionProbe)
	})
}

// stampedVersionProbe is a value git describe can never produce, so seeing it
// come back out of a built binary proves the release script's -ldflags -X
// stamping reached that binary.
const stampedVersionProbe = "0.0.0-test-stamp"

func assertExactArtifactSet(t *testing.T, out string) {
	t.Helper()

	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatalf("read release output dir: %v", err)
	}
	got := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			got = append(got, entry.Name())
		}
	}
	want := make([]string, 0, len(releaseArtifacts))
	for _, artifact := range releaseArtifacts {
		want = append(want, artifact.dir)
	}
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("release target set = %v, want exactly %v", got, want)
	}
}

func assertReportsVersion(t *testing.T, binary string, want string) {
	t.Helper()

	output, err := exec.Command(binary, "-version").CombinedOutput()
	if err != nil {
		t.Fatalf("%s -version failed: %v\n%s", binary, err, output)
	}
	if !strings.Contains(string(output), want) {
		t.Fatalf("%s -version = %q, want it to contain %q", binary, output, want)
	}
}

// TestReleaseBinaryReportsStampedVersion also runs on hosts without Bun.
func TestReleaseBinaryReportsStampedVersion(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve g0liteLLaMa root: %v", err)
	}
	binary := filepath.Join(t.TempDir(), "core")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command("go", "build", "-ldflags", "-X main.version="+stampedVersionProbe, "-o", binary, "./cmd/g0litellama")
	build.Dir = root
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build core: %v\n%s", err, output)
	}
	assertReportsVersion(t, binary, stampedVersionProbe)
}

// TestInstallScriptFailsOnUnsupportedPlatform proves install.sh refuses up
// front instead of running to a clean exit with no binary to show for it.
func TestInstallScriptFailsOnUnsupportedPlatform(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("install.sh is the POSIX installer")
	}
	bashPath, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is required to execute install.sh")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve g0liteLLaMa root: %v", err)
	}

	for _, tc := range []struct {
		name string
		os   string
		arch string
	}{
		{name: "unsupported os", os: "SunOS", arch: "amd64"},
		{name: "unsupported arch", os: "Linux", arch: "riscv64"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tmp := t.TempDir()
			fakeBin := filepath.Join(tmp, "bin")
			if err := os.MkdirAll(fakeBin, 0o755); err != nil {
				t.Fatalf("create fake bin dir: %v", err)
			}
			fakeUname := fmt.Sprintf(
				"#!/usr/bin/env sh\ncase \"$1\" in\n-m) printf '%s\\n' ;;\n*) printf '%s\\n' ;;\nesac\n",
				tc.arch,
				tc.os,
			)
			if err := os.WriteFile(
				filepath.Join(fakeBin, "uname"),
				[]byte(fakeUname),
				0o755,
			); err != nil {
				t.Fatalf("write fake uname: %v", err)
			}

			cmd := exec.Command(bashPath, filepath.Join(root, "install.sh"))
			cmd.Dir = root
			cmd.Env = append(
				os.Environ(),
				fmt.Sprintf(
					"PATH=%s%c%s",
					fakeBin,
					os.PathListSeparator,
					os.Getenv("PATH"),
				),
			)
			output, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf(
					"install.sh exited 0 on %s/%s with no artifact:\n%s",
					tc.os,
					tc.arch,
					output,
				)
			}
			if !strings.Contains(string(output), "no release artifact") {
				t.Fatalf("install.sh output = %q, want an explicit refusal", output)
			}
		})
	}
}

func TestReleaseScriptsBuildAssetsBeforeCore(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"build-release.sh", "build-release.ps1", "build-desktop.sh", "build-desktop.ps1"} {
		content := readScript(t, name)
		core := strings.Index(content, "go build -tags webassets")
		build := []string{`if [[ "${G0LITELLAMA_UI:-}" == next ]]; then`, "bun run ui:build", "else", "bun run web:build"}
		if strings.HasSuffix(name, ".ps1") {
			build = []string{`if ($env:G0LITELLAMA_UI -ceq "next") { "ui:build" } else { "web:build" }`, "bun run $UiBuild"}
		}
		previous := -1
		for _, fragment := range build {
			next := strings.Index(content[previous+1:], fragment)
			if next < 0 || previous+1+next >= core {
				t.Errorf("%s must select and build the web UI before embedding it in the core; missing %q", name, fragment)
				break
			}
			previous += 1 + next
		}
	}
}

type pathLookup func(name string) (string, error)

func releaseBuildCommand(
	root string,
	out string,
	goos string,
	lookPath pathLookup,
) (*exec.Cmd, error) {
	if goos == "windows" {
		shellPath, err := findPowerShell(lookPath)
		if err != nil {
			return nil, err
		}
		return exec.Command(
			shellPath,
			"-NoProfile",
			"-ExecutionPolicy",
			"Bypass",
			"-File",
			filepath.Join(root, "scripts", "build-release.ps1"),
			"-OutDir",
			out,
		), nil
	}

	bashPath, err := lookPath("bash")
	if err != nil {
		return nil, err
	}

	return exec.Command(
		bashPath,
		filepath.Join(root, "scripts", "build-release.sh"),
		out,
	), nil
}

func findPowerShell(lookPath pathLookup) (string, error) {
	for _, candidate := range []string{"pwsh", "powershell"} {
		shellPath, err := lookPath(candidate)
		if err == nil {
			return shellPath, nil
		}
	}

	return "", exec.ErrNotFound
}

func TestReleaseBuildCommandUsesPowerShellOnWindows(t *testing.T) {
	t.Parallel()

	root := filepath.Clean(`C:\repo\g0liteLLaMa`)
	out := filepath.Clean(`C:\tmp\release`)
	cmd, err := releaseBuildCommand(root, out, "windows", func(name string) (string, error) {
		if name == "pwsh" {
			return filepath.Join(`C:\Program Files\PowerShell\7`, "pwsh.exe"), nil
		}

		return "", exec.ErrNotFound
	})
	if err != nil {
		t.Fatalf("releaseBuildCommand returned error: %v", err)
	}

	wantArgs := []string{
		"-NoProfile",
		"-ExecutionPolicy",
		"Bypass",
		"-File",
		filepath.Join(root, "scripts", "build-release.ps1"),
		"-OutDir",
		out,
	}
	if cmd.Path != filepath.Join(`C:\Program Files\PowerShell\7`, "pwsh.exe") {
		t.Fatalf("cmd.Path = %q", cmd.Path)
	}
	if !reflect.DeepEqual(cmd.Args[1:], wantArgs) {
		t.Fatalf("cmd.Args[1:] = %#v, want %#v", cmd.Args[1:], wantArgs)
	}
}

func TestPowerShellReleaseScriptRestoresGoEnvironmentWhenRun(t *testing.T) {
	t.Parallel()

	shellPath, err := findPowerShell(exec.LookPath)
	if err != nil {
		t.Skip("PowerShell is required to execute build-release.ps1")
	}

	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve g0liteLLaMa root: %v", err)
	}

	tmp := t.TempDir()
	fakeGoDir := filepath.Join(tmp, "bin")
	if err := os.MkdirAll(fakeGoDir, 0o755); err != nil {
		t.Fatalf("create fake go dir: %v", err)
	}

	for _, name := range []string{"go", "bun"} {
		content := "#!/usr/bin/env sh\nexit 0\n"
		if runtime.GOOS == "windows" {
			name += ".cmd"
			content = "@echo off\r\nexit /b 0\r\n"
		}
		if err := os.WriteFile(filepath.Join(fakeGoDir, name), []byte(content), 0o755); err != nil {
			t.Fatalf("write fake %s: %v", name, err)
		}
	}

	out := filepath.Join(tmp, "dist")
	envLog := filepath.Join(tmp, "go-env.txt")
	wrapper := filepath.Join(tmp, "restore-check.ps1")
	wrapperContent := fmt.Sprintf(`
$ErrorActionPreference = "Stop"
$env:CGO_ENABLED = "original-cgo"
$env:GOOS = "original-os"
$env:GOARCH = "original-arch"
. %s -OutDir %s
Set-Content -NoNewline -Path %s -Value "$env:CGO_ENABLED|$env:GOOS|$env:GOARCH"
`,
		powershellQuote(filepath.Join(root, "scripts", "build-release.ps1")),
		powershellQuote(out),
		powershellQuote(envLog),
	)
	if err := os.WriteFile(wrapper, []byte(wrapperContent), 0o644); err != nil {
		t.Fatalf("write PowerShell wrapper: %v", err)
	}

	cmd := exec.Command(
		shellPath,
		"-NoProfile",
		"-ExecutionPolicy",
		"Bypass",
		"-File",
		wrapper,
	)
	cmd.Dir = root
	cmd.Env = append(
		os.Environ(),
		fmt.Sprintf(
			"PATH=%s%c%s",
			fakeGoDir,
			os.PathListSeparator,
			os.Getenv("PATH"),
		),
	)

	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build-release.ps1 wrapper failed: %v\n%s", err, output)
	}

	content, err := os.ReadFile(envLog)
	if err != nil {
		t.Fatalf("read env log: %v", err)
	}
	if string(content) != "original-cgo|original-os|original-arch" {
		t.Fatalf("restored env = %q", content)
	}
}

func powershellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func TestPowerShellReleaseScriptRestoresGoEnvironment(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve g0liteLLaMa root: %v", err)
	}

	content, err := os.ReadFile(filepath.Join(root, "scripts", "build-release.ps1"))
	if err != nil {
		t.Fatalf("read build-release.ps1: %v", err)
	}
	text := string(content)

	for _, snippet := range []string{
		"$PreviousGoEnv",
		"Restore-GoEnv",
		"Set-GoEnv",
	} {
		if !bytes.Contains([]byte(text), []byte(snippet)) {
			t.Fatalf("build-release.ps1 does not contain %q", snippet)
		}
	}
}

func assertRegularFile(t *testing.T, path string) {
	t.Helper()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if info.IsDir() {
		t.Fatalf("%s is a directory", path)
	}
	if info.Size() == 0 {
		t.Fatalf("%s is empty", path)
	}
}

func assertMagic(t *testing.T, path string, candidates [][]byte) {
	t.Helper()

	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer file.Close()

	buf := make([]byte, 4)
	n, err := file.Read(buf)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	for _, candidate := range candidates {
		if n >= len(candidate) && bytes.Equal(buf[:len(candidate)], candidate) {
			return
		}
	}

	t.Fatalf("%s magic bytes = % x, want one of % x", path, buf[:n], candidates)
}
