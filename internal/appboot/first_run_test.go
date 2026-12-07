package appboot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"testing"
	"time"

	"g0litellama/internal/catalog"
	"g0litellama/internal/platform"
	"g0litellama/internal/server"
)

func TestEmbeddedDesktopFirstRunAppliesSelectedStorage(t *testing.T) {
	userHome := t.TempDir()
	isolateFirstRunEnvironment(t, userHome)
	origin, client := startFirstRunDesktop(t)
	initial := readFirstRunStorage(t, origin, client)
	requireFileAbsent(t, initial.Database.Path)
	requireFileAbsent(t, filepath.Join(initial.ApplicationHome.Current, "account.json"))

	destination := filepath.Join(userHome, "external", ".g0litellama")
	if err := os.MkdirAll(destination, 0o700); err != nil {
		t.Fatal(err)
	}
	models := filepath.Join(userHome, "models")
	runtimes := filepath.Join(userHome, "runtimes")
	liteRTCache := filepath.Join(userHome, "lite-cache")
	llamaCache := filepath.Join(userHome, "llama-cache")
	storage := platform.HostConfigurationUpdate{
		ApplicationHome: &destination, ModelFolder: &models, RuntimeFolder: &runtimes,
		LiteRTCacheFolder: &liteRTCache, LlamaCacheFolder: &llamaCache,
	}
	input := struct {
		Username string                           `json:"username"`
		Password string                           `json:"password"`
		Storage  platform.HostConfigurationUpdate `json:"storage"`
	}{"operator", "test-password", storage}

	// A target with an existing account stays intact and the form can retry.
	occupied := filepath.Join(userHome, "occupied")
	createBootAccount(t, occupied)
	input.Storage.ApplicationHome = &occupied
	sendFirstRunRequest(t, client, origin, http.MethodPost, "/account", input, http.StatusConflict, nil)
	requireFileAbsent(t, filepath.Join(occupied, "g0litellama.db"))
	input.Storage.ApplicationHome = &destination

	// A workspace startup failure must leave the account absent and preserve
	// the bootstrap listener, session, and storage choices for a retry.
	dbPath := filepath.Join(destination, "g0litellama.db")
	if err := os.Mkdir(dbPath, 0o700); err != nil {
		t.Fatal(err)
	}
	sendFirstRunRequest(t, client, origin, http.MethodPost, "/account", input, http.StatusInternalServerError, nil)
	requireFileAbsent(t, filepath.Join(destination, "account.json"))
	if got := readFirstRunStorage(t, origin, client); got.ApplicationHome != initial.ApplicationHome {
		t.Fatalf("failed setup changed the bootstrap application home to %+v", got.ApplicationHome)
	}
	if err := os.Remove(dbPath); err != nil {
		t.Fatal(err)
	}

	sendFirstRunRequest(t, client, origin, http.MethodPost, "/account", input, http.StatusNoContent, nil)
	var reported struct {
		Configured bool
		Username   string
	}
	sendFirstRunRequest(t, client, origin, http.MethodGet, "/account", nil, http.StatusOK, &reported)
	if !reported.Configured || reported.Username != input.Username {
		t.Fatalf("workspace account = %+v", reported)
	}
	sendFirstRunRequest(t, client, origin, http.MethodGet, "/state", nil, http.StatusOK, nil)
	var inventory catalog.ModelInventory
	sendFirstRunRequest(t, client, origin, http.MethodGet, "/models", nil, http.StatusOK, &inventory)
	if inventory.ModelFolder != models {
		t.Fatalf("workspace model catalog folder = %q, want %q", inventory.ModelFolder, models)
	}
	configured := readFirstRunStorage(t, origin, client)
	requireActiveFirstRunStorage(t, configured.ApplicationHome, destination)
	requireActiveFirstRunStorage(t, configured.ModelFolder, models)
	requireActiveFirstRunStorage(t, configured.RuntimeFolder, runtimes)
	requireActiveFirstRunStorage(t, configured.LiteRTCacheFolder, liteRTCache)
	requireActiveFirstRunStorage(t, configured.LlamaCacheFolder, llamaCache)
	if configured.Database.Path != dbPath || configured.RuntimeFolderFollowsApplicationHome {
		t.Fatalf("workspace derived paths = %+v", configured)
	}
	if info, err := os.Stat(dbPath); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("workspace database = %v, %v", info, err)
	}
	requireFileAbsent(t, initial.Database.Path)
	requireFileAbsent(t, filepath.Join(initial.ApplicationHome.Current, "account.json"))

	reloaded, err := platform.ResolveApplicationHome("", os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Path != destination || reloaded.ModelPath != models || reloaded.RuntimePath != runtimes ||
		reloaded.LiteRTCachePath != liteRTCache || reloaded.LlamaCachePath != llamaCache {
		t.Fatalf("next-start storage = %+v", reloaded)
	}
}

func TestEmbeddedDesktopFirstRunUsesDefaultsWithoutOverrides(t *testing.T) {
	userHome := t.TempDir()
	isolateFirstRunEnvironment(t, userHome)
	origin, client := startFirstRunDesktop(t)
	initial := readFirstRunStorage(t, origin, client)
	destination := filepath.Join(userHome, "first-home")
	input := map[string]any{
		"username": "operator", "password": "test-password",
		"storage": platform.HostConfigurationUpdate{ApplicationHome: &destination},
	}
	sendFirstRunRequest(t, client, origin, http.MethodPost, "/account", input, http.StatusNoContent, nil)
	configured := readFirstRunStorage(t, origin, client)
	requireActiveFirstRunStorage(t, configured.ApplicationHome, destination)
	requireActiveFirstRunStorage(t, configured.ModelFolder, filepath.Join(destination, "models"))
	requireActiveFirstRunStorage(t, configured.RuntimeFolder, destination)
	requireActiveFirstRunStorage(t, configured.LiteRTCacheFolder, initial.LiteRTCacheFolder.Current)
	requireActiveFirstRunStorage(t, configured.LlamaCacheFolder, initial.LlamaCacheFolder.Current)
}

func isolateFirstRunEnvironment(t *testing.T, homePath string) {
	t.Helper()
	t.Setenv("HOME", homePath)
	t.Setenv("USERPROFILE", homePath)
	for _, name := range []string{
		"G0LITELLAMA_HOME", "G0LITELLAMA_DB_PATH", "LLAMA_RUNTIME_ROOT", "RUNTIME_BACKEND_CONFIG",
		"LITERT_LM_DIR", "LLAMA_CACHE", "HF_HUB_CACHE", "HUGGINGFACE_HUB_CACHE", "HF_HOME", "XDG_CACHE_HOME",
	} {
		t.Setenv(name, "")
	}
}

func startFirstRunDesktop(t *testing.T) (string, *http.Client) {
	t.Helper()
	session, token, err := server.NewDesktopSessionToken()
	if err != nil {
		t.Fatal(err)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: bootStepBudget}
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- Boot(ctx, Config{
			Mode: ModeDesktopService, Addr: "127.0.0.1:0", AllowEphemeralPort: true, Embedded: true,
			Upstream: platform.DefaultUpstreamURL, DesktopSession: session,
			NativeHost:  stubNativeHost{path: "/tmp/selected"},
			OnListening: func(origin string) { ready <- origin },
		})
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		client.CloseIdleConnections()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("desktop first run shutdown: %v", err)
			}
		case <-time.After(bootStepBudget):
			t.Error("desktop first run did not stop")
		}
		if len(ready) > 0 {
			t.Error("desktop listener was reported more than once")
		}
	})
	var origin string
	select {
	case origin = <-ready:
	case err := <-done:
		t.Fatalf("desktop first run exited before listening: %v", err)
	case <-time.After(bootStepBudget):
		t.Fatal("desktop first run did not report its origin")
	}
	request, err := http.NewRequest(http.MethodPost, origin+server.DesktopSessionPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("desktop session exchange = %d", response.StatusCode)
	}
	return origin, client
}

func readFirstRunStorage(t *testing.T, origin string, client *http.Client) platform.HostConfiguration {
	t.Helper()
	var result platform.HostConfiguration
	sendFirstRunRequest(t, client, origin, http.MethodGet, "/host-configuration", nil, http.StatusOK, &result)
	return result
}

func sendFirstRunRequest(t *testing.T, client *http.Client, origin, method, path string, input any, wantStatus int, result any) {
	t.Helper()
	var data []byte
	if input != nil {
		var err error
		data, err = json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
	}
	request, err := http.NewRequest(method, origin+"/g0litellama/v1"+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if input != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != wantStatus {
		t.Fatalf("%s %s status = %d, want %d", method, path, response.StatusCode, wantStatus)
	}
	if result != nil {
		if err := json.NewDecoder(response.Body).Decode(result); err != nil {
			t.Fatal(err)
		}
	}
}

func requireFileAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected %q to be absent: %v", path, err)
	}
}

func requireActiveFirstRunStorage(t *testing.T, setting platform.HostPathSetting, path string) {
	t.Helper()
	if setting.Current != path || setting.SavedNextStart != path || setting.RestartRequired {
		t.Fatalf("storage setting = %+v, want active at %q", setting, path)
	}
}
