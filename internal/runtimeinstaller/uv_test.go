package runtimeinstaller

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type uvTestTransport func(*http.Request) (*http.Response, error)

func (transport uvTestTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestManagedUVLookupOrder(t *testing.T) {
	root := t.TempDir()
	const assetName = "uv-aarch64-apple-darwin.tar.gz"
	const member = "uv-aarch64-apple-darwin/uv"
	payload := tarGzArchive(t, map[string]string{member: "test uv executable"})
	asset := Archive{URL: managedUVRelease + assetName, SHA256: sha256Hex(payload), Archive: "tar.gz"}
	var requests int
	var pathUV, invoked string
	stop := errors.New("stop after checking the selected uv executable")
	installer := New(Config{
		Root: root, GOOS: "darwin", GOARCH: "arm64",
		LookupPath: func(string) (string, error) {
			if pathUV == "" {
				return "", os.ErrNotExist
			}
			return pathUV, nil
		},
		RunCommand: func(_ context.Context, path string, _ []string, _ []string) error {
			invoked = path
			return stop
		},
		HTTPClient: &http.Client{Transport: uvTestTransport(func(req *http.Request) (*http.Response, error) {
			requests++
			if req.URL.String() != asset.URL {
				t.Fatalf("unexpected uv download URL: %s", req.URL.Host)
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(payload))}, nil
		})},
	})
	if got := installer.UVState(); got != "first-install" || requests != 0 {
		t.Fatalf("initial uv state and requests = %s/%d, want first-install/0", got, requests)
	}
	managed, err := installer.installManagedUV(t.Context(), asset, filepath.FromSlash(member))
	if err != nil {
		t.Fatal(err)
	}
	if managed != filepath.Join(root, "uv", managedUVVersion, "uv") || installer.UVState() != "managed" {
		t.Fatal("verified uv was not published to its managed version folder")
	}
	if got := readFile(t, managed); got != "test uv executable" {
		t.Fatal("published executable differs from the verified asset")
	}
	pathUV = filepath.Join(root, "external", "uv")
	if installer.UVState() != "path" {
		t.Fatal("expected PATH uv to take priority over the managed copy")
	}
	if _, err := installer.Install(t.Context(), "litert-macos-arm64"); !errors.Is(err, stop) || invoked != pathUV {
		t.Fatal("LiteRT install did not select PATH uv")
	}
	pathUV = ""
	if _, err := installer.Install(t.Context(), "litert-macos-arm64"); !errors.Is(err, stop) || invoked != managed || requests != 1 {
		t.Fatal("LiteRT install did not reuse the existing managed uv")
	}
}

func TestManagedUVFailureLeavesNoFiles(t *testing.T) {
	for _, spec := range []struct {
		name      string
		transport uvTestTransport
		want      string
	}{
		{
			name: "checksum mismatch",
			transport: func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("unexpected asset"))}, nil
			},
			want: "checksum mismatch",
		},
		{
			name: "network denied",
			transport: func(*http.Request) (*http.Response, error) {
				return nil, errors.New("network unreachable")
			},
			want: "network unreachable",
		},
		{
			name: "untrusted redirect",
			transport: func(*http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusFound,
					Header:     http.Header{"Location": []string{"https://example.invalid/package"}},
					Body:       http.NoBody,
				}, nil
			},
			want: "redirected outside",
		},
	} {
		t.Run(spec.name, func(t *testing.T) {
			root := t.TempDir()
			installer := New(Config{
				Root: root, GOOS: "darwin", GOARCH: "arm64",
				LookupPath: func(string) (string, error) { return "", os.ErrNotExist },
				RunCommand: func(context.Context, string, []string, []string) error {
					t.Fatal("an unverified uv executable was selected")
					return nil
				},
				HTTPClient: &http.Client{Transport: spec.transport},
			})
			_, err := installer.Install(t.Context(), "litert-macos-arm64")
			if err == nil || !strings.Contains(err.Error(), spec.want) || !strings.Contains(err.Error(), "Install uv manually") ||
				strings.Contains(err.Error(), "://") {
				t.Fatal("failure did not report the cause and a renderer-safe manual installation instruction")
			}
			if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
				t.Fatal("failed managed uv install left files behind")
			}
		})
	}
}

func TestSupportedLiteRTLinuxLibc(t *testing.T) {
	for version, want := range map[string]bool{
		"glibc 2.26": false,
		"glibc 2.27": true,
		"glibc 2.42": true,
		"musl 1.2.5": false,
		"":           false,
	} {
		if got := supportsLiteRTLibc(version); got != want {
			t.Errorf("compatible libc %q = %t, want %t", version, got, want)
		}
	}
}
