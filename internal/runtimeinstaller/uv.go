package runtimeinstaller

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"g0litellama/internal/platform"
)

const (
	managedUVVersion = "0.13.10"
	managedUVRelease = "https://github.com/astral-sh/uv/releases/download/" + managedUVVersion + "/"
)

// The asset checksums come from the official uv 0.13.10 release.
var managedUVAssets = map[string]struct{ name, checksum string }{
	"darwin/arm64":  {"uv-aarch64-apple-darwin.tar.gz", "e419bf07533bdbf48795fc793601c834dd79db57a8c49ce8e25cfe3a8639958d"},
	"linux/arm64":   {"uv-aarch64-unknown-linux-gnu.tar.gz", "14590f644805a6234ffe071154340669e38137f38e60aa9629690119704107d2"},
	"linux/amd64":   {"uv-x86_64-unknown-linux-gnu.tar.gz", "bf65ac1a0af10f92c522d91ac096c7c0a39657647b155577e7836c2cbbb4526c"},
	"windows/amd64": {"uv-x86_64-pc-windows-msvc.zip", "297b3881fe1adfb922becc2c1613202abb41dc83ea5ff43d472aa087ca1f8683"},
}

// UVState reports how the next LiteRT install will find uv.
func (i *Installer) UVState() string {
	_, state := i.findUV()
	return state
}

func (i *Installer) findUV() (string, string) {
	if path, err := i.lookupPath("uv"); err == nil && path != "" {
		return path, "path"
	}
	if path := i.managedUV(); path != "" {
		return path, "managed"
	}
	return "", "first-install"
}

func (i *Installer) managedUV() string {
	root := filepath.Join(i.root, "uv")
	dir := filepath.Join(root, managedUVVersion)
	for _, folder := range []string{root, dir} {
		if info, err := os.Lstat(folder); err != nil || !info.IsDir() {
			return ""
		}
	}
	path := filepath.Join(dir, executableNameForOS("uv", i.goos))
	if !isUVExecutable(path, i.goos) {
		return ""
	}
	return path
}

func (i *Installer) uvForInstall(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if path, _ := i.findUV(); path != "" {
		return path, nil
	}
	host := i.goos + "/" + i.goarch
	asset, exists := managedUVAssets[host]
	var err error
	if exists {
		archive := Archive{URL: managedUVRelease + asset.name, SHA256: asset.checksum}
		executable := executableNameForOS("uv", i.goos)
		if i.goos == "windows" {
			archive.Archive = "zip"
		} else {
			archive.Archive = "tar.gz"
			executable = filepath.Join(strings.TrimSuffix(asset.name, ".tar.gz"), executable)
		}
		var path string
		path, err = i.installManagedUV(ctx, archive, executable)
		if err == nil {
			return path, nil
		}
	} else {
		err = fmt.Errorf("no pinned uv release for %s", host)
	}
	return "", fmt.Errorf("managed uv installation failed. Install uv manually using Astral's uv installation instructions: %w", err)
}

func (i *Installer) installManagedUV(ctx context.Context, archive Archive, executable string) (string, error) {
	if err := os.MkdirAll(i.root, 0o755); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(i.root, ".uv-install-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	client := *i.httpClient
	client.CheckRedirect = checkUVRedirect
	asset, err := download(ctx, &client, stage, archive, nil)
	if err != nil {
		return "", err
	}
	extracted := filepath.Join(stage, "archive")
	if err := extractArchive(ctx, asset, archive.Archive, extracted); err != nil {
		return "", err
	}
	source := filepath.Join(extracted, executable)
	if !isUVExecutable(source, i.goos) {
		return "", errors.New("verified uv archive has no uv executable")
	}
	publish := filepath.Join(stage, "publish")
	if err := os.Mkdir(publish, 0o755); err != nil {
		return "", err
	}
	name := filepath.Base(source)
	if err := os.Rename(source, filepath.Join(publish, name)); err != nil {
		return "", err
	}
	root := filepath.Join(i.root, "uv")
	if err := os.Mkdir(root, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	if info, err := os.Lstat(root); err != nil || !info.IsDir() {
		return "", errors.New("managed uv folder must be a directory")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	target := filepath.Join(root, managedUVVersion)
	if err := os.Rename(publish, target); err != nil {
		// Another app can publish the same pinned version to a shared runtime folder.
		if existing := i.managedUV(); existing != "" {
			return existing, nil
		}
		return "", err
	}
	return filepath.Join(target, name), nil
}

func isUVExecutable(path, goos string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0 &&
		(goos == "windows" || platform.ExecutableModeOK(info.Mode()))
}

func checkUVRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 || req.URL.Scheme != "https" || req.URL.User != nil ||
		req.URL.Host != "release-assets.githubusercontent.com" {
		return errors.New("uv download redirected outside the GitHub release asset service")
	}
	return nil
}

func (i *Installer) checkLiteRTLinux(ctx context.Context) error {
	if i.goos != "linux" || runtime.GOOS != "linux" {
		return nil
	}
	probe, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	getconf := "/usr/bin/getconf"
	if _, err := os.Stat(getconf); err != nil {
		getconf = "getconf"
	}
	var version bytes.Buffer
	cmd := platform.CommandContext(probe, getconf, "GNU_LIBC_VERSION")
	cmd.Stdout = &version
	if err := platform.RunCapturedCommand(probe, cmd); err == nil && supportsLiteRTLibc(version.String()) {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return errors.New("managed LiteRT-LM on Linux requires glibc 2.27 or newer")
}

func supportsLiteRTLibc(version string) bool {
	fields := strings.Fields(version)
	if len(fields) != 2 || fields[0] != "glibc" {
		return false
	}
	majorText, minorText, _ := strings.Cut(fields[1], ".")
	minorText, _, _ = strings.Cut(minorText, ".")
	major, majorErr := strconv.Atoi(majorText)
	minor, minorErr := strconv.Atoi(minorText)
	return majorErr == nil && minorErr == nil && (major > 2 || (major == 2 && minor >= 27))
}
