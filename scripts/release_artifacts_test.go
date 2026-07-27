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
	dir       string
	binary    string
	tuiBinary string
	magicSet  [][]byte
}

var releaseArtifacts = []releaseArtifact{
	{
		dir:       "g0litellama-darwin-arm64",
		binary:    "g0litellama",
		tuiBinary: "g0litellama-tui",
		magicSet: [][]byte{
			{0xfe, 0xed, 0xfa, 0xcf},
			{0xcf, 0xfa, 0xed, 0xfe},
		},
	},
	{
		dir:       "g0litellama-darwin-amd64",
		binary:    "g0litellama",
		tuiBinary: "g0litellama-tui",
		magicSet: [][]byte{
			{0xfe, 0xed, 0xfa, 0xcf},
			{0xcf, 0xfa, 0xed, 0xfe},
		},
	},
	{
		dir:       "g0litellama-linux-amd64",
		binary:    "g0litellama",
		tuiBinary: "g0litellama-tui",
		magicSet:  [][]byte{{0x7f, 'E', 'L', 'F'}},
	},
	{
		dir:       "g0litellama-linux-arm64",
		binary:    "g0litellama",
		tuiBinary: "g0litellama-tui",
		magicSet:  [][]byte{{0x7f, 'E', 'L', 'F'}},
	},
	{
		dir:       "g0litellama-windows-amd64",
		binary:    "g0litellama.exe",
		tuiBinary: "g0litellama-tui.exe",
		magicSet:  [][]byte{{'M', 'Z'}},
	},
	{
		dir:       "g0litellama-windows-arm64",
		binary:    "g0litellama.exe",
		tuiBinary: "g0litellama-tui.exe",
		magicSet:  [][]byte{{'M', 'Z'}},
	},
}

func TestBuildReleaseArtifactsHaveExpectedShape(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve g0liteLLaMa root: %v", err)
	}
	out := t.TempDir()
	// Deliberately hand the script a relative output path: it builds from two
	// module directories, and a path it fails to pin would scatter half the
	// binaries under tui/.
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
			assertRegularFile(t, filepath.Join(dir, artifact.tuiBinary))
			assertRegularFile(t, filepath.Join(dir, "README.md"))
			assertMagic(t, filepath.Join(dir, artifact.binary), artifact.magicSet)
			assertMagic(t, filepath.Join(dir, artifact.tuiBinary), artifact.magicSet)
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
		tuiBinary := "g0litellama-tui"
		if runtime.GOOS == "windows" {
			binary += ".exe"
			tuiBinary += ".exe"
		}
		for _, name := range []string{binary, tuiBinary} {
			assertReportsVersion(
				t,
				filepath.Join(hostDir, name),
				stampedVersionProbe,
			)
		}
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

// TestReleaseBinariesReportStampedVersion pins the -X target paths. It builds
// for the host only, so it stays fast and runnable even where the full release
// matrix is skipped.
func TestReleaseBinariesReportStampedVersion(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve g0liteLLaMa root: %v", err)
	}
	tmp := t.TempDir()

	cases := []struct {
		name    string
		dir     string
		pkg     string
		binName string
	}{
		{name: "core", dir: root, pkg: "./cmd/g0litellama", binName: "core"},
		{
			name:    "tui",
			dir:     filepath.Join(root, "tui"),
			pkg:     "./cmd/g0litellama-tui",
			binName: "tui",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			binary := filepath.Join(tmp, tc.binName)
			if runtime.GOOS == "windows" {
				binary += ".exe"
			}
			build := exec.Command(
				"go",
				"build",
				"-ldflags",
				"-X main.version="+stampedVersionProbe,
				"-o",
				binary,
				tc.pkg,
			)
			build.Dir = tc.dir
			if output, err := build.CombinedOutput(); err != nil {
				t.Fatalf("build %s: %v\n%s", tc.pkg, err, output)
			}
			assertReportsVersion(t, binary, stampedVersionProbe)
		})
	}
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

func TestShellReleaseScriptDefaultsTog0liteLLaMaArtifacts(t *testing.T) {
	t.Parallel()

	content, err := os.ReadFile("build-release.sh")
	if err != nil {
		t.Fatalf("read build-release.sh: %v", err)
	}
	if !strings.Contains(string(content), `repo_root/dist`) {
		t.Fatalf("build-release.sh does not default to dist")
	}
	if strings.Contains(string(content), "webassets") || strings.Contains(string(content), "web:build") {
		t.Fatal("thin CLI release unexpectedly embeds desktop web assets")
	}
}

func TestPowerShellReleaseScriptRemainsThin(t *testing.T) {
	t.Parallel()
	content, err := os.ReadFile("build-release.ps1")
	if err != nil {
		t.Fatalf("read build-release.ps1: %v", err)
	}
	if strings.Contains(string(content), "webassets") || strings.Contains(string(content), "web:build") {
		t.Fatal("thin PowerShell CLI release unexpectedly embeds desktop web assets")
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

	fakeGoName := "go"
	fakeGoContent := "#!/usr/bin/env sh\nexit 0\n"
	if runtime.GOOS == "windows" {
		fakeGoName = "go.cmd"
		fakeGoContent = "@echo off\r\nexit /b 0\r\n"
	}
	if err := os.WriteFile(
		filepath.Join(fakeGoDir, fakeGoName),
		[]byte(fakeGoContent),
		0o755,
	); err != nil {
		t.Fatalf("write fake go: %v", err)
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
