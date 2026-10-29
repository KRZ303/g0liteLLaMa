package appboot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"g0litellama/internal/control"
	"g0litellama/internal/litert"
	"g0litellama/internal/platform"
	"g0litellama/internal/server"
	"g0litellama/internal/store"
	storesqlite "g0litellama/internal/store/sqlite"
)

func TestEmbeddedDesktopBootNeedsNoReadinessWriterAndReportsListening(t *testing.T) {
	root := isolatedBootRoot(t)
	session, token, err := server.NewDesktopSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	listening := make(chan string, 1)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Boot(ctx, Config{
			Mode:               ModeDesktopService,
			Addr:               "127.0.0.1:0",
			AppRoot:            root,
			AllowEphemeralPort: true,
			Upstream:           platform.DefaultUpstreamURL,
			LaunchRuntime:      true, // The CLI default must not require a runtime in desktop mode.
			Embedded:           true,
			DesktopSession:     session,
			NativeHost:         stubNativeHost{path: "/tmp/selected"},
			OnListening: func(baseURL string) {
				listening <- baseURL
			},
		})
	}()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("embedded desktop boot: %v", err)
			}
		case <-time.After(bootStepBudget):
			t.Fatal("embedded desktop boot did not stop")
		}
	}()

	var baseURL string
	select {
	case baseURL = <-listening:
	case <-time.After(bootStepBudget):
		t.Fatal("embedded desktop boot reported no listening origin")
	}
	if !strings.HasPrefix(baseURL, "http://127.0.0.1:") {
		t.Fatalf("listening origin = %q", baseURL)
	}
	parsed, err := url.Parse(baseURL)
	if err != nil {
		t.Fatal(err)
	}
	connection, err := net.DialTimeout("tcp", parsed.Host, time.Second)
	if err != nil {
		t.Fatalf("listening origin did not accept connections: %v", err)
	}
	_ = connection.Close()

	// The injected host must reach the server: the native route only exists
	// when the shell's host is wired through the boot options.
	request, err := http.NewRequest(http.MethodPost, baseURL+"/g0litellama/v1/desktop/native/select-directory", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("native select-directory status = %d", response.StatusCode)
	}
	var selection struct {
		Path *string `json:"path"`
	}
	if err := json.NewDecoder(response.Body).Decode(&selection); err != nil {
		t.Fatal(err)
	}
	if selection.Path == nil || *selection.Path != "/tmp/selected" {
		t.Fatalf("native select-directory path = %v", selection.Path)
	}
	http.DefaultClient.CloseIdleConnections()
}

type stubNativeHost struct {
	path string
}

func (h stubNativeHost) SelectDirectory(context.Context) (string, bool, error) {
	return h.path, true, nil
}

func (h stubNativeHost) Quit(context.Context) error {
	return nil
}

func TestSelectLaunchModeRejectsIncompatibleFlags(t *testing.T) {
	for _, test := range []struct {
		name     string
		headless bool
		desktop  bool
		want     Mode
		wantErr  bool
	}{
		{"default", false, false, ModeHeadless, false},
		{"headless", true, false, ModeHeadless, false},
		{"desktop", false, true, ModeDesktopLauncher, false},
		{"headless and desktop", true, true, "", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := SelectMode(test.headless, test.desktop)
			if got != test.want || (err != nil) != test.wantErr {
				t.Fatalf("mode/error = %q/%v, want %q/error=%t", got, err, test.want, test.wantErr)
			}
		})
	}
}

func TestDesktopListenAndDevelopmentOriginValidation(t *testing.T) {
	if err := ValidateListenAddr("127.0.0.1:0", false, false); err == nil {
		t.Fatal("legacy mode accepted ephemeral port")
	}
	for _, address := range []string{"127.0.0.1:0", "localhost:0", "[::1]:0"} {
		if err := ValidateListenAddr(address, false, true); err != nil {
			t.Fatalf("desktop address %q: %v", address, err)
		}
	}
	if err := ValidateListenAddr("0.0.0.0:0", false, true); err == nil {
		t.Fatal("desktop mode accepted non-loopback bind")
	}
	for _, origin := range []string{"http://127.0.0.1:5173", "http://localhost:5173", "http://[::1]:5173"} {
		if err := ValidateDesktopDevOrigin(origin); err != nil {
			t.Fatalf("origin %q: %v", origin, err)
		}
	}
	for _, origin := range []string{"*", "http://localhost", "https://localhost:5173", "http://192.0.2.1:5173", "http://localhost:5173/path", "file:///tmp/ui", "http://user@localhost:5173"} {
		if err := ValidateDesktopDevOrigin(origin); err == nil {
			t.Fatalf("invalid origin %q accepted", origin)
		}
	}
	if err := validateDesktopDevOriginHost("http://127.0.0.1:5173", "http://127.0.0.1:49152"); err != nil {
		t.Fatalf("matching service/dev hosts: %v", err)
	}
	if err := validateDesktopDevOriginHost("http://localhost:5173", "http://127.0.0.1:49152"); err == nil {
		t.Fatal("cross-site localhost/127.0.0.1 development origin accepted")
	}
}

func TestDesktopCompanionDiscoveryUsesReleaseAndBundlePaths(t *testing.T) {
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })

	for _, test := range []struct {
		name          string
		executableDir func(string) string
		companionDir  func(string) string
	}{
		{
			name:          "release sibling with spaces and unicode",
			executableDir: func(root string) string { return filepath.Join(root, "G0 Lite Łódź") },
			companionDir:  func(root string) string { return filepath.Join(root, "G0 Lite Łódź") },
		},
		{
			name:          "release desktop directory",
			executableDir: func(root string) string { return filepath.Join(root, "release") },
			companionDir:  func(root string) string { return filepath.Join(root, "release", "desktop") },
		},
		{
			name:          "mac application bundle",
			executableDir: func(root string) string { return filepath.Join(root, "g0liteLLaMa.app", "Contents", "Resources") },
			companionDir:  func(root string) string { return filepath.Join(root, "g0liteLLaMa.app", "Contents", "MacOS") },
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			executable := filepath.Join(test.executableDir(root), "g0litellama")
			companion := filepath.Join(test.companionDir(root), desktopCompanionName(runtime.GOOS))
			writeExecutableFixture(t, executable)
			writeExecutableFixture(t, companion)
			resolvedCompanion, err := filepath.EvalSymlinks(companion)
			if err != nil {
				t.Fatal(err)
			}
			got, err := findDesktopCompanionForOS(executable, runtime.GOOS, func(string) (string, error) {
				return "", exec.ErrNotFound
			})
			if err != nil || got != resolvedCompanion {
				t.Fatalf("companion = %q, err=%v, want %q", got, err, resolvedCompanion)
			}
		})
	}
}

func TestDesktopCompanionDiscoveryFallsBackToPATHAndRejectsMissingOrRecursive(t *testing.T) {
	root := t.TempDir()
	executable := filepath.Join(root, "g0litellama")
	writeExecutableFixture(t, executable)
	pathCompanion := filepath.Join(t.TempDir(), desktopCompanionName(runtime.GOOS))
	writeExecutableFixture(t, pathCompanion)
	got, err := findDesktopCompanionForOS(executable, runtime.GOOS, func(string) (string, error) {
		return pathCompanion, nil
	})
	if err != nil || got != pathCompanion {
		t.Fatalf("PATH companion = %q, err=%v", got, err)
	}

	if err := os.Link(executable, filepath.Join(root, desktopCompanionName(runtime.GOOS))); err != nil {
		t.Fatal(err)
	}
	_, err = findDesktopCompanionForOS(executable, runtime.GOOS, func(string) (string, error) {
		return "", exec.ErrNotFound
	})
	if err == nil || !strings.Contains(err.Error(), "was not found") {
		t.Fatalf("recursive/missing companion error = %v", err)
	}
}

func TestDesktopCompanionDiscoveryResolvesExecutableSymlinkBeforeRelativeLookup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executable symlink fixture is not portable on Windows")
	}
	root := t.TempDir()
	realExecutable := filepath.Join(root, "real bundle", "g0litellama")
	realCompanion := filepath.Join(filepath.Dir(realExecutable), desktopCompanionName(runtime.GOOS))
	writeExecutableFixture(t, realExecutable)
	writeExecutableFixture(t, realCompanion)

	linkDir := filepath.Join(root, "launcher")
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkedExecutable := filepath.Join(linkDir, "g0litellama")
	if err := os.Symlink(realExecutable, linkedExecutable); err != nil {
		t.Fatal(err)
	}
	writeExecutableFixture(t, filepath.Join(linkDir, desktopCompanionName(runtime.GOOS)))
	pathCompanion := filepath.Join(root, "path", desktopCompanionName(runtime.GOOS))
	writeExecutableFixture(t, pathCompanion)
	resolvedCompanion, err := filepath.EvalSymlinks(realCompanion)
	if err != nil {
		t.Fatal(err)
	}

	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	got, err := findDesktopCompanionForOS(linkedExecutable, runtime.GOOS, func(string) (string, error) {
		return pathCompanion, nil
	})
	if err != nil || got != resolvedCompanion {
		t.Fatalf("symlink-relative companion = %q, err=%v, want %q", got, err, resolvedCompanion)
	}
}

func TestDesktopLauncherStartsOnlyTheCompanion(t *testing.T) {
	companion := filepath.Join(t.TempDir(), desktopCompanionName(runtime.GOOS))
	started := false
	err := launchDesktopCompanionWith("ignored", func(string) (string, error) {
		return companion, nil
	}, func(command *exec.Cmd) error {
		started = true
		if command.Path != companion || len(command.Args) != 1 || command.Args[0] != companion {
			t.Fatalf("companion command = %#v", command.Args)
		}
		return nil
	})
	if err != nil || !started {
		t.Fatalf("launcher error/started = %v/%t", err, started)
	}
}

func TestDesktopCompanionStartsWithoutWaiting(t *testing.T) {
	if os.Getenv("G0LITELLAMA_TEST_DESKTOP_COMPANION_READY") != "" {
		if err := os.WriteFile(os.Getenv("G0LITELLAMA_TEST_DESKTOP_COMPANION_READY"), []byte("ready"), 0o600); err != nil {
			os.Exit(1)
		}
		return
	}

	companion := desktopCompanionTestBinary(t)
	ready := filepath.Join(t.TempDir(), "ready")
	command := exec.Command(companion, "-test.run=^TestDesktopCompanionStartsWithoutWaiting$")
	command.Env = append(os.Environ(), "G0LITELLAMA_TEST_DESKTOP_COMPANION_READY="+ready)
	if err := startDesktopCompanion(command); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if data, err := os.ReadFile(ready); err == nil && string(data) == "ready" {
			waitForReleasedDesktopTestProcess(t, companion)
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("released desktop companion did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitForReleasedDesktopTestProcess(t *testing.T, executable string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		return
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		if err := os.Remove(executable); err == nil || os.IsNotExist(err) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("released desktop companion still owns %s", executable)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDesktopReadinessIsOneBoundedRecord(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var output strings.Builder
	if err := writeReadinessRecord(&output, listener); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(output.String(), "\n"), "\n")
	if len(lines) != 1 || len(lines[0]) > 512 {
		t.Fatalf("readiness lines/length = %d/%d", len(lines), len(lines[0]))
	}
	var readiness desktopReadiness
	if err := json.Unmarshal([]byte(lines[0]), &readiness); err != nil {
		t.Fatal(err)
	}
	if readiness.ProtocolVersion != desktopProtocolVersion || readiness.PID != os.Getpid() || readiness.BaseURL != desktopBaseURL(listener) || readiness.Capability != "" {
		t.Fatalf("readiness = %#v", readiness)
	}
}

func TestDesktopServiceModeRequiresAnInjectedSession(t *testing.T) {
	root := isolatedBootRoot(t)
	artifacts := desktopTestArtifacts(t, root)
	var address string
	err := runApplication(context.Background(), "127.0.0.1:0", func(ctx context.Context, listener net.Listener) error {
		address = listener.Addr().String()
		return runConfiguredApplication(ctx, listener, applicationOptions{
			mode:      ModeDesktopService,
			artifacts: artifacts,
			upstream:  platform.DefaultUpstreamURL,
		})
	})
	if err == nil || !strings.Contains(err.Error(), "requires a desktop session") {
		t.Fatalf("desktop service without a session = %v", err)
	}
	assertListenerClosed(t, address)
}

func TestEmbeddedDesktopServiceRestoresStateAndClosesOnParentCancel(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	dbPath := filepath.Join(root, "g0litellama.db")
	t.Setenv("G0LITELLAMA_DB_PATH", dbPath)
	t.Setenv("LLAMA_RUNTIME_ROOT", "")
	t.Setenv("RUNTIME_BACKEND_CONFIG", "")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	model := filepath.Join(root, "model.gguf")
	if err := os.WriteFile(model, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	persistDesktopFixture(t, root, executable, model)
	artifacts, err := newApplicationArtifacts(root, executable)
	if err != nil {
		t.Fatal(err)
	}
	var capturedLogs lockedBuffer
	previousLogOutput := log.Writer()
	log.SetOutput(&capturedLogs)
	defer log.SetOutput(previousLogOutput)
	session, token, err := server.NewDesktopSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	listening := make(chan string, 1)

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		result <- runApplication(ctx, "127.0.0.1:0", func(ctx context.Context, listener net.Listener) error {
			return runConfiguredApplication(ctx, listener, applicationOptions{
				mode:           ModeDesktopService,
				artifacts:      artifacts,
				upstream:       platform.DefaultUpstreamURL,
				launchRuntime:  false,
				runtimeHost:    litert.DefaultRuntimeHost,
				runtimePort:    litert.DefaultRuntimePort,
				modelFile:      artifacts.defaultModelFile,
				modelID:        litert.DefaultModelID,
				embedded:       true,
				desktopSession: session,
				onListening: func(baseURL string) {
					listening <- baseURL
				},
			})
		})
	}()

	var baseURL string
	select {
	case baseURL = <-listening:
	case <-time.After(bootStepBudget):
		cancel()
		<-result
		t.Fatalf("embedded desktop service reported no listening origin; logs=%q", capturedLogs.String())
	}
	getDesktopHealth(t, baseURL, token)
	state := getDesktopState(t, baseURL, token)
	if len(state.Chat.Sessions) != 1 || len(state.Settings.WizardProfiles) != 1 || len(state.RunnerRegistry.Runners) != 2 {
		t.Fatalf("restored state = chats:%d profiles:%d runners:%d", len(state.Chat.Sessions), len(state.Settings.WizardProfiles), len(state.RunnerRegistry.Runners))
	}
	runners := getDesktopRunners(t, baseURL, token)
	states := map[string]string{}
	for _, runner := range runners.Runners {
		states[runner.ID] = runner.State
	}
	if states["managed"] != "created" || states["external"] != "external" {
		t.Fatalf("restored runner states = %#v", states)
	}
	http.DefaultClient.CloseIdleConnections()

	cancel()
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("desktop service: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("desktop service did not stop")
	}
	if strings.Contains(capturedLogs.String(), token) {
		t.Fatalf("desktop secret leaked to logs: %q", capturedLogs.String())
	}
	assertDesktopSecretsAbsentFromSQLite(t, dbPath, token)

	parsed, err := url.Parse(baseURL)
	if err != nil {
		t.Fatal(err)
	}
	connection, err := net.DialTimeout("tcp", parsed.Host, 100*time.Millisecond)
	if err == nil {
		_ = connection.Close()
		t.Fatal("desktop listener remained open")
	}
	if err := os.Remove(dbPath); err != nil {
		t.Fatalf("SQLite handle remained open: %v", err)
	}
}

func TestDesktopServicePersistenceFailuresAreFatalBeforeReadiness(t *testing.T) {
	for _, failure := range []string{"open", "replay"} {
		t.Run(failure, func(t *testing.T) {
			root := t.TempDir()
			dbPath := filepath.Join(root, "state.db")
			if failure == "open" {
				if err := os.Mkdir(dbPath, 0o700); err != nil {
					t.Fatal(err)
				}
			} else {
				db, err := storesqlite.OpenDB(dbPath)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(`INSERT INTO snapshots (revision, state_json, created_at) VALUES (1, '{', 'now')`); err != nil {
					t.Fatal(err)
				}
				if err := db.Close(); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("G0LITELLAMA_DB_PATH", dbPath)
			artifacts := desktopTestArtifacts(t, root)
			var readiness strings.Builder
			var capturedLogs lockedBuffer
			previousLogOutput := log.Writer()
			log.SetOutput(&capturedLogs)
			defer log.SetOutput(previousLogOutput)
			var address string
			err := runApplication(context.Background(), "127.0.0.1:0", func(ctx context.Context, listener net.Listener) error {
				address = listener.Addr().String()
				return runConfiguredApplication(ctx, listener, applicationOptions{
					mode:            ModeDesktopService,
					artifacts:       artifacts,
					upstream:        platform.DefaultUpstreamURL,
					launchRuntime:   false,
					emitReadiness:   true,
					readinessWriter: &readiness,
					desktopSession:  newDesktopTestSession(t),
				})
			})
			if err == nil || !strings.Contains(err.Error(), "open desktop persistence") {
				t.Fatalf("desktop persistence error = %v", err)
			}
			if readiness.Len() != 0 || capturedLogs.String() != "" {
				t.Fatalf("failure emitted readiness/logs: readiness=%q logs=%q", readiness.String(), capturedLogs.String())
			}
			assertListenerClosed(t, address)
			if failure == "replay" {
				if err := os.Remove(dbPath); err != nil {
					t.Fatalf("SQLite handle remained open: %v", err)
				}
			}
		})
	}
}

func TestDesktopServiceReadinessFailureClosesResources(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "state.db")
	t.Setenv("G0LITELLAMA_DB_PATH", dbPath)
	artifacts := desktopTestArtifacts(t, root)
	var capturedLogs lockedBuffer
	previousLogOutput := log.Writer()
	log.SetOutput(&capturedLogs)
	defer log.SetOutput(previousLogOutput)
	var address string
	wantErr := errors.New("readiness writer failed")
	err := runApplication(context.Background(), "127.0.0.1:0", func(ctx context.Context, listener net.Listener) error {
		address = listener.Addr().String()
		return runConfiguredApplication(ctx, listener, applicationOptions{
			mode:            ModeDesktopService,
			artifacts:       artifacts,
			upstream:        platform.DefaultUpstreamURL,
			launchRuntime:   false,
			emitReadiness:   true,
			readinessWriter: errorWriter{err: wantErr},
			desktopSession:  newDesktopTestSession(t),
		})
	})
	if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), "write desktop readiness") {
		t.Fatalf("readiness failure = %v", err)
	}
	if capturedLogs.String() != "" {
		t.Fatalf("ordinary log preceded failed readiness: %q", capturedLogs.String())
	}
	assertListenerClosed(t, address)
	if err := os.Remove(dbPath); err != nil {
		t.Fatalf("SQLite handle remained open: %v", err)
	}
}

func persistDesktopFixture(t *testing.T, root string, executable string, model string) {
	t.Helper()
	bus, closer := newSharedCommandBus(root)
	if closer == nil {
		t.Fatal("desktop fixture persistence unavailable")
	}
	ctx := context.Background()
	profiles := []store.WizardState{{Runtime: "llamacpp", Backend: "cpu", Role: "main"}}
	for _, action := range []store.ActionEnvelope{
		{
			Type:    store.ActionTypeNewChatSession,
			Source:  store.SourceTUI,
			Payload: store.MustPayload(store.NewChatSessionPayload{Label: "restored chat"}),
		},
		{
			Type:    store.ActionTypeSettingsUpdate,
			Source:  store.SourceTUI,
			Payload: store.MustPayload(store.SettingsUpdatePayload{WizardProfiles: &profiles}),
		},
		{
			Type:   store.ActionTypeRunnerRegistrySet,
			Source: store.SourceSystem,
			Payload: store.MustPayload(store.RunnerRegistrySetPayload{Registry: store.RunnerRegistry{
				Version: store.RunnerRegistryVersion,
				Runners: []store.RunnerDefinition{
					{ID: "managed", Runtime: "llamacpp", Role: "main", Backend: "cpu", Executable: executable, ModelPath: model, Host: "127.0.0.1", Port: 19491, Launch: true},
					{ID: "external", Runtime: "llamacpp", Role: "embedding", Backend: "cpu", Host: "127.0.0.1", Port: 19492, Launch: false, Upstream: "http://127.0.0.1:19492"},
				},
			}}),
		},
	} {
		if _, err := bus.Dispatch(ctx, action); err != nil {
			t.Fatal(err)
		}
	}
	if err := closer.Close(); err != nil {
		t.Fatal(err)
	}
}

func newDesktopTestSession(t *testing.T) *server.DesktopSession {
	t.Helper()
	session, _, err := server.NewDesktopSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	return session
}

func getDesktopState(t *testing.T, baseURL string, token string) store.AppState {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, baseURL+"/g0litellama/v1/state", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("desktop state = %d", response.StatusCode)
	}
	var state store.AppState
	if err := json.NewDecoder(response.Body).Decode(&state); err != nil {
		t.Fatal(err)
	}
	return state
}

func getDesktopRunners(t *testing.T, baseURL string, token string) control.RunnerSnapshotResponse {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, baseURL+"/g0litellama/v1/runners", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("desktop runners = %d", response.StatusCode)
	}
	var runners control.RunnerSnapshotResponse
	if err := json.NewDecoder(response.Body).Decode(&runners); err != nil {
		t.Fatal(err)
	}
	return runners
}

func getDesktopHealth(t *testing.T, baseURL string, token string) {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, baseURL+"/g0litellama/v1/health", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("desktop health = %d", response.StatusCode)
	}
}

func desktopTestArtifacts(t *testing.T, root string) applicationArtifacts {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	artifacts, err := newApplicationArtifacts(root, executable)
	if err != nil {
		t.Fatal(err)
	}
	return artifacts
}

func assertListenerClosed(t *testing.T, address string) {
	t.Helper()
	connection, err := net.DialTimeout("tcp", address, 100*time.Millisecond)
	if err == nil {
		_ = connection.Close()
		t.Fatalf("desktop listener %s remained open", address)
	}
}

func assertDesktopSecretsAbsentFromSQLite(t *testing.T, dbPath string, secrets ...string) {
	t.Helper()
	for _, path := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range secrets {
			if secret != "" && bytes.Contains(data, []byte(secret)) {
				t.Fatalf("desktop secret persisted in %s", path)
			}
		}
	}
}

type lockedBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

type errorWriter struct {
	err error
}

func (w errorWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func writeExecutableFixture(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("fixture"), 0o700); err != nil {
		t.Fatal(err)
	}
}

func desktopCompanionTestBinary(t *testing.T) string {
	t.Helper()
	source, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), desktopCompanionName(runtime.GOOS))
	if err := os.Link(source, target); err == nil {
		return target
	}
	in, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, info.Mode()); err != nil {
		t.Fatal(err)
	}
	return target
}
