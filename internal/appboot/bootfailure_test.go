package appboot

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"g0litellama/internal/account"
	"g0litellama/internal/platform"
	"g0litellama/internal/supervisor"
)

// bootStepBudget bounds every wait in this file. Boot steps that fail must fail
// fast; steps that succeed must reach readiness well inside the parent's
// readiness budget.
const bootStepBudget = 20 * time.Second

// captureBootLogs redirects the standard logger for the duration of the test so
// the "logged and continued" half of the boot-step contract is observable.
func captureBootLogs(t *testing.T) *lockedBuffer {
	t.Helper()
	captured := &lockedBuffer{}
	previous := log.Writer()
	log.SetOutput(captured)
	t.Cleanup(func() { log.SetOutput(previous) })
	return captured
}

// isolatedBootRoot gives one test its own application home and database so a
// boot failure in one test cannot be masked by another test's state.
func isolatedBootRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	t.Setenv("G0LITELLAMA_DB_PATH", filepath.Join(root, "g0litellama.db"))
	createBootAccount(t, root)
	return root
}

func createBootAccount(t *testing.T, root string) {
	t.Helper()
	if err := account.NewStore(root).Create("operator", rand.Text()); err != nil {
		t.Fatalf("create disposable account: %v", err)
	}
}

func localTestAddress(t *testing.T) string {
	t.Helper()
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(reserveEphemeralPort(t)))
}

func waitForBootText(read func() string, want string, timeout time.Duration) (string, bool) {
	deadline := time.Now().Add(timeout)
	for {
		text := read()
		if strings.Contains(text, want) {
			return text, true
		}
		if time.Now().After(deadline) {
			return text, false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestBootStepFailuresAreFatalBeforeAnyReadinessRecord pins the fatal half of
// the boot-step contract: every step that fails before the server listens
// aborts the boot with a message naming the step, and nothing is ever written
// to the readiness pipe a parent process is parsing.
func TestBootStepFailuresAreFatalBeforeAnyReadinessRecord(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve occupied port: %v", err)
	}
	defer occupied.Close()
	occupiedAddr := occupied.Addr().String()

	notADirectory := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(notADirectory, []byte("x"), 0o600); err != nil {
		t.Fatalf("write file fixture: %v", err)
	}

	for _, testCase := range []struct {
		name    string
		mutate  func(cfg *Config)
		wantErr []string
	}{
		{
			name:    "listen address validation",
			mutate:  func(cfg *Config) { cfg.Addr = "127.0.0.1:0"; cfg.AllowEphemeralPort = false },
			wantErr: []string{"invalid listen address", "port must be 1-65535"},
		},
		{
			name:    "unsafe bind rejection",
			mutate:  func(cfg *Config) { cfg.Addr = "10.0.0.1:8080" },
			wantErr: []string{"unsafe listen address", "-allow-unsafe-bind"},
		},
		{
			name:    "application artifacts",
			mutate:  func(cfg *Config) { cfg.AppRoot = notADirectory },
			wantErr: []string{"resolve application artifacts", "is not a directory"},
		},
		{
			name:    "listener bind",
			mutate:  func(cfg *Config) { cfg.Addr = occupiedAddr; cfg.AllowEphemeralPort = false },
			wantErr: []string{"listen on " + occupiedAddr, "address already in use"},
		},
		{
			name:    "readiness writer",
			mutate:  func(cfg *Config) { cfg.ReadinessWriter = nil },
			wantErr: []string{"write readiness", "readiness writer is not configured"},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			root := isolatedBootRoot(t)
			readiness := &lockedBuffer{}
			cfg := Config{
				Mode:               ModeHeadless,
				Addr:               "127.0.0.1:0",
				AppRoot:            root,
				AllowEphemeralPort: true,
				LaunchRuntime:      false,
				EmitReadiness:      true,
				ReadinessWriter:    readiness,
			}
			testCase.mutate(&cfg)
			cfg.RuntimeExe = filepath.Join(root, "external-litert-lm")

			ctx, cancel := context.WithTimeout(context.Background(), bootStepBudget)
			defer cancel()
			err := Boot(ctx, cfg)
			if err == nil {
				t.Fatal("boot step failure was not fatal")
			}
			for _, want := range testCase.wantErr {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("boot error = %v, want it to mention %q", err, want)
				}
			}
			if readiness.String() != "" {
				t.Fatalf("readiness record written despite a fatal boot step: %q", readiness.String())
			}
		})
	}
}

// TestUpstreamProxyFailureIsFatalAndReleasesStartupResources pins the boot step
// between persistence and the API server: an unusable upstream aborts the boot
// and every resource acquired before it is released.
func TestUpstreamProxyFailureIsFatalAndReleasesStartupResources(t *testing.T) {
	root := isolatedBootRoot(t)
	dbPath := os.Getenv("G0LITELLAMA_DB_PATH")
	artifacts := desktopTestArtifacts(t, root)
	readiness := &lockedBuffer{}

	address := localTestAddress(t)
	err := runConfiguredApplication(context.Background(), address, applicationOptions{
		mode:            ModeHeadless,
		artifacts:       artifacts,
		upstream:        "http://127.0.0.1:99999",
		launchRuntime:   false,
		emitReadiness:   true,
		readinessWriter: readiness,
	})
	if err == nil || !strings.Contains(err.Error(), "create upstream proxy") {
		t.Fatalf("upstream proxy failure = %v", err)
	}
	if readiness.String() != "" {
		t.Fatalf("readiness record written despite a fatal boot step: %q", readiness.String())
	}
	assertListenerClosed(t, address)
	if _, statErr := os.Stat(dbPath); statErr == nil {
		if removeErr := os.Remove(dbPath); removeErr != nil {
			t.Fatalf("SQLite handle remained open: %v", removeErr)
		}
	}
}

func TestHeadlessWithoutAccountFailsBeforeRuntimeOrDatabase(t *testing.T) {
	root := t.TempDir()
	t.Setenv("G0LITELLAMA_DB_PATH", filepath.Join(root, "state.db"))
	address := localTestAddress(t)
	readiness := &lockedBuffer{}
	err := Boot(context.Background(), Config{
		Addr: address, AppRoot: root, LaunchRuntime: true,
		EmitReadiness: true, ReadinessWriter: readiness,
	})
	if err == nil || !strings.Contains(err.Error(), "g0litellama set-password") {
		t.Fatalf("boot without an account error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "state.db.lock")); !os.IsNotExist(err) {
		t.Fatal("boot without an account attempted to open the database")
	}
	if readiness.String() != "" {
		t.Fatal("boot without an account wrote readiness")
	}
	assertListenerClosed(t, address)
}

func TestHeadlessPersistenceFailureIsFatal(t *testing.T) {
	root := isolatedBootRoot(t)
	dbPath := os.Getenv("G0LITELLAMA_DB_PATH")
	if err := os.WriteFile(dbPath, []byte("invalid SQLite database"), 0o600); err != nil {
		t.Fatal(err)
	}
	address := localTestAddress(t)
	readiness := &lockedBuffer{}
	err := Boot(context.Background(), Config{
		Addr: address, AppRoot: root, EmitReadiness: true, ReadinessWriter: readiness,
	})
	if err == nil || !strings.Contains(err.Error(), "open headless persistence") || !strings.Contains(err.Error(), filepath.Base(dbPath)) {
		t.Fatalf("boot error = %v, want database open failure", err)
	}
	if readiness.String() != "" {
		t.Fatal("boot wrote readiness after a database open failure")
	}
	assertListenerClosed(t, address)
}

func TestDatabaseLockUsesResolvedPathBeforeListen(t *testing.T) {
	root := isolatedBootRoot(t)
	dbPath := os.Getenv("G0LITELLAMA_DB_PATH")
	_, closer, err := newSharedCommandBus(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closer.Close() })
	resolved, err := filepath.EvalSymlinks(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	alias := filepath.Join(t.TempDir(), "alias.db")
	if err := os.Symlink(dbPath, alias); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("creating a symlink is unavailable: %v", err)
		}
		t.Fatal(err)
	}
	t.Setenv("G0LITELLAMA_DB_PATH", alias)
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	for _, mode := range []Mode{ModeHeadless, ModeDesktopService} {
		cfg := Config{Mode: mode, Addr: occupied.Addr().String(), AppRoot: root, Upstream: platform.DefaultUpstreamURL}
		if mode == ModeDesktopService {
			cfg.DesktopSession = newDesktopTestSession(t)
		}
		if err := Boot(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), resolved+".lock") {
			t.Fatalf("%s boot error = %v, want the resolved database lock file", mode, err)
		}
	}
	if _, err := os.Stat(alias + ".lock"); !os.IsNotExist(err) {
		t.Fatal("boot locked the alias instead of the resolved database")
	}
}

func TestDatabasePathRejectsSQLiteQuerySeparator(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows filenames cannot contain a question mark")
	}
	root := t.TempDir()
	base := filepath.Join(root, "state.db")
	t.Setenv("G0LITELLAMA_DB_PATH", base+"?other")
	if _, closer, err := newSharedCommandBus(root); err == nil || !strings.Contains(err.Error(), "SQLite query separator") {
		if closer != nil {
			_ = closer.Close()
		}
		t.Fatalf("open database error = %v, want query separator rejection", err)
	}
	if _, err := os.Stat(base); !os.IsNotExist(err) {
		t.Fatal("SQLite opened a path other than the resolved database")
	}
}

// TestManagedRuntimeStartFailureIsNonFatalOnTheForegroundPath pins the boot
// step the spec calls out by name: the foreground core starts the managed
// runtime before it serves, and a runtime that cannot start is logged, not
// fatal. The API must still come up.
func TestManagedRuntimeStartFailureIsNonFatalOnTheForegroundPath(t *testing.T) {
	root := isolatedBootRoot(t)
	artifacts := desktopTestArtifacts(t, root)
	captured := captureBootLogs(t)

	address := localTestAddress(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- runConfiguredApplication(ctx, address, applicationOptions{
			mode:          ModeHeadless,
			artifacts:     artifacts,
			upstream:      "http://127.0.0.1:" + strconv.Itoa(reserveEphemeralPort(t)),
			launchRuntime: true,
			runtimeExe:    filepath.Join(t.TempDir(), "missing-litert-lm"),
			runtimeHost:   "127.0.0.1",
			runtimePort:   reserveEphemeralPort(t),
		})
	}()

	if logs, ok := waitForBootText(captured.String, "litert-lm runtime is not ready", bootStepBudget); !ok {
		t.Fatalf("runtime start failure was not logged; logs=%q", logs)
	}
	if !waitForBootHealth(address, bootStepBudget) {
		t.Fatal("API never served after a failed managed-runtime start")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("managed-runtime start failure was fatal: %v", err)
		}
	case <-time.After(bootStepBudget):
		t.Fatal("boot did not return after cancellation")
	}
}

// TestManagedRuntimeStartFailureIsNonFatalOnTheReadinessPath is the supervised
// half: readiness lands first, the deferred runtime start fails behind it, and
// the boot survives.
func TestManagedRuntimeStartFailureIsNonFatalOnTheReadinessPath(t *testing.T) {
	root := isolatedBootRoot(t)
	artifacts := desktopTestArtifacts(t, root)
	captured := captureBootLogs(t)
	readiness := &lockedBuffer{}

	address := localTestAddress(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- runConfiguredApplication(ctx, address, applicationOptions{
			mode:            ModeHeadless,
			artifacts:       artifacts,
			upstream:        "http://127.0.0.1:" + strconv.Itoa(reserveEphemeralPort(t)),
			launchRuntime:   true,
			runtimeExe:      filepath.Join(t.TempDir(), "missing-litert-lm"),
			runtimeHost:     "127.0.0.1",
			runtimePort:     reserveEphemeralPort(t),
			emitReadiness:   true,
			readinessWriter: readiness,
		})
	}()

	record, ok := waitForBootText(readiness.String, "\n", bootReadinessBudget)
	if !ok {
		t.Fatalf("no readiness record within %v; got %q", bootReadinessBudget, record)
	}
	var ready desktopReadiness
	if err := json.Unmarshal([]byte(strings.TrimSpace(record)), &ready); err != nil {
		t.Fatalf("readiness record is not valid JSON: %v; record=%q", err, record)
	}
	if logs, ok := waitForBootText(captured.String, "litert-lm runtime is not ready", bootStepBudget); !ok {
		t.Fatalf("deferred runtime start failure was not logged; logs=%q", logs)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("deferred managed-runtime start failure was fatal: %v", err)
		}
	case <-time.After(bootStepBudget):
		t.Fatal("boot did not return after cancellation")
	}
}

// TestCancelledBootReleasesEverythingItAcquired boots the shared sequence for
// real, cancels it partway, and proves nothing outlives the boot: no listener,
// no SQLite handle, and no goroutines above the pre-boot baseline.
func TestCancelledBootReleasesEverythingItAcquired(t *testing.T) {
	root := isolatedBootRoot(t)
	dbPath := os.Getenv("G0LITELLAMA_DB_PATH")

	// One warm-up boot first: package-level singletons and lazily started
	// runtime goroutines must not be counted as a leak of the measured boot.
	runCancellableBoot(t, root)
	settleGoroutines(0, time.Second)

	before := runtime.NumGoroutine()
	address := runCancellableBoot(t, root)

	assertListenerClosed(t, address)
	if _, err := os.Stat(dbPath); err == nil {
		if err := os.Remove(dbPath); err != nil {
			t.Fatalf("cancelled boot left the SQLite handle open: %v", err)
		}
	}
	if got, ok := settleGoroutines(before, 10*time.Second); !ok {
		t.Fatalf("goroutines after cancelled boot = %d, want at most %d", got, before)
	}
}

// runCancellableBoot runs one complete Boot, waits for readiness, cancels, and
// waits for Boot to return. It reports the address the boot was serving on.
func runCancellableBoot(t *testing.T, root string) string {
	t.Helper()
	readiness := &lockedBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Boot(ctx, Config{
			Mode:               ModeHeadless,
			Addr:               "127.0.0.1:0",
			AppRoot:            root,
			AllowEphemeralPort: true,
			LaunchRuntime:      false,
			Upstream:           "http://127.0.0.1:" + strconv.Itoa(reserveEphemeralPort(t)),
			EmitReadiness:      true,
			ReadinessWriter:    readiness,
			RuntimeExe:         filepath.Join(root, "external-litert-lm"),
		})
	}()

	record, ok := waitForBootText(readiness.String, "\n", bootReadinessBudget)
	if !ok {
		cancel()
		<-done
		t.Fatalf("no readiness record within %v; got %q", bootReadinessBudget, record)
	}
	var ready desktopReadiness
	if err := json.Unmarshal([]byte(strings.TrimSpace(record)), &ready); err != nil {
		cancel()
		<-done
		t.Fatalf("readiness record is not valid JSON: %v", err)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("cancelled boot returned an error: %v", err)
		}
	case <-time.After(bootStepBudget):
		t.Fatal("cancelled boot did not return")
	}
	return strings.TrimPrefix(ready.BaseURL, "http://")
}

func settleGoroutines(target int, timeout time.Duration) (int, bool) {
	deadline := time.Now().Add(timeout)
	for {
		count := runtime.NumGoroutine()
		if count <= target {
			return count, true
		}
		if time.Now().After(deadline) {
			return count, false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestApplicationLifecycleCloseJoinsTheDeferredRunnerStart pins the bounded
// join: Close must let the deferred runner start observe the cancelled context
// and unwind while the supervisor is still alive, rather than tearing the
// supervisor down underneath it.
func TestApplicationLifecycleCloseJoinsTheDeferredRunnerStart(t *testing.T) {
	runCtx, cancel := context.WithCancel(context.Background())
	runtimeSupervisor := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	managedID, err := runtimeSupervisor.CreateRunner(supervisor.RunnerSpec{
		ID:      "deferred-start-runner",
		Runtime: supervisor.RuntimeLiteRT,
		Role:    supervisor.RoleMain,
		Host:    "127.0.0.1",
		Port:    reserveEphemeralPort(t),
		Launch:  true,
		Command: []string{"litert-lm", "serve"},
	})
	if err != nil {
		t.Fatalf("create managed runner: %v", err)
	}

	var (
		finished       atomic.Bool
		supervisorLive atomic.Bool
	)
	runnerStartDone := make(chan struct{})
	go func() {
		defer close(runnerStartDone)
		<-runCtx.Done()
		// Widen the window Close must not lose: a racing Close would tear the
		// supervisor down while this deferred start is still unwinding.
		time.Sleep(200 * time.Millisecond)
		_, present := runtimeSupervisor.Runner(managedID)
		supervisorLive.Store(present)
		finished.Store(true)
	}()

	lifecycle := applicationLifecycle{
		cancel:            cancel,
		runtimeSupervisor: runtimeSupervisor,
		runnerStartDone:   runnerStartDone,
		shutdownTimeout:   5 * time.Second,
		commandBusCloser: closeFunc(func() error {
			if !finished.Load() {
				t.Error("persistence closed before the deferred runner start joined")
			}
			return nil
		}),
	}
	if err := lifecycle.Close(); err != nil {
		t.Fatalf("lifecycle Close: %v", err)
	}
	if !finished.Load() {
		t.Fatal("Close returned without joining the deferred runner start")
	}
	if !supervisorLive.Load() {
		t.Fatal("Close tore the supervisor down underneath the deferred runner start")
	}
	if _, ok := runtimeSupervisor.Runner(managedID); ok {
		t.Fatal("Close left a managed runner open")
	}
}

// TestApplicationLifecycleCloseBoundsTheDeferredRunnerStartJoin is the other
// side of the same invariant: the join is bounded by the shutdown timeout, so a
// wedged runner start cannot hold shutdown open, and managed runners still get
// closed afterwards.
func TestApplicationLifecycleCloseBoundsTheDeferredRunnerStartJoin(t *testing.T) {
	_, cancel := context.WithCancel(context.Background())
	defer cancel()

	runtimeSupervisor := supervisor.New(supervisor.Config{DisableDefaultLiteRT: true})
	managedID, err := runtimeSupervisor.CreateRunner(supervisor.RunnerSpec{
		ID:      "wedged-start-runner",
		Runtime: supervisor.RuntimeLiteRT,
		Role:    supervisor.RoleMain,
		Host:    "127.0.0.1",
		Port:    reserveEphemeralPort(t),
		Launch:  true,
		Command: []string{"litert-lm", "serve"},
	})
	if err != nil {
		t.Fatalf("create managed runner: %v", err)
	}

	const bound = 250 * time.Millisecond
	lifecycle := applicationLifecycle{
		cancel:            cancel,
		runtimeSupervisor: runtimeSupervisor,
		runnerStartDone:   make(chan struct{}), // never closed: a wedged start
		shutdownTimeout:   bound,
	}
	started := time.Now()
	if err := lifecycle.Close(); err != nil {
		t.Fatalf("lifecycle Close: %v", err)
	}
	elapsed := time.Since(started)
	if elapsed < bound {
		t.Fatalf("Close waited %v, want at least the %v join bound", elapsed, bound)
	}
	if elapsed > bootStepBudget {
		t.Fatalf("Close waited %v, want the join bounded by %v", elapsed, bound)
	}
	if _, ok := runtimeSupervisor.Runner(managedID); ok {
		t.Fatal("bounded Close left a managed runner open")
	}
}

func waitForBootHealth(address string, timeout time.Duration) bool {
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		response, err := client.Get("http://" + address + "/g0litellama/v1/health")
		if err == nil {
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return true
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}
