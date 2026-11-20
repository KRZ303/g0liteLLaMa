package appboot

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/store"
)

func TestServiceBootRejectsPortConflictWithRetainedRunnerBeforeBind(t *testing.T) {
	root := isolatedBootRoot(t)
	fixture := newServiceBootFixture(t, 1)
	occupied, err := net.Listen("tcp", fixture.config.Listen.Address)
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	fixture.write(t)

	bus, closeBus, err := newSharedCommandBus(root)
	if err != nil {
		t.Fatal(err)
	}
	runner := fixture.config.Runners[0]
	err = persistRunnerRegistry(bus)(t.Context(), store.RunnerRegistry{
		Version: store.RunnerRegistryVersion,
		Runners: []store.RunnerDefinition{{ID: "ordinary", Runtime: "llamacpp", Role: "embedding", Backend: "cpu", Port: runner.Port, Launch: true}},
	})
	closeErr := closeBus.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("persist fixture: %v; close: %v", err, closeErr)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	err = Boot(ctx, Config{AppRoot: root, ServiceFile: fixture.path})
	if err == nil || !strings.Contains(err.Error(), "conflicts with runner") ||
		!strings.Contains(err.Error(), runner.ID) || !strings.Contains(err.Error(), "ordinary") {
		t.Fatalf("expected merged port conflict before bind, got %v", err)
	}
}

func TestServiceRejectsEndpointConflictsDuringEdits(t *testing.T) {
	root := isolatedBootRoot(t)
	fixture := newServiceBootFixture(t, 2)
	declaration := fixture.config.Runners[0]
	other := fixture.config.Runners[1]
	fixture.config.Runners = fixture.config.Runners[:1]
	host, portText, err := net.SplitHostPort(fixture.config.Listen.Address)
	if err != nil {
		t.Fatal(err)
	}
	fixture.config.Listen.Address = net.JoinHostPort(host, "0"+portText)
	fixture.write(t)
	before, err := os.ReadFile(fixture.path)
	if err != nil {
		t.Fatal(err)
	}

	core, stop := bootServiceFixture(t, root, fixture.path)
	defer stop()
	core.call(t, http.MethodPost, serviceAPI+"/runners", map[string]any{
		"id": "ordinary", "runtime": "llamacpp", "role": "embedding", "backend": "cpu", "host": "localhost", "port": other.Port, "launch": true,
	}, "", http.StatusCreated)
	_, port := serviceListenerEndpoint(fixture.config.Listen.Address)
	core.call(t, http.MethodPost, serviceAPI+"/runners", map[string]any{
		"id": "overlap", "runtime": "llamacpp", "role": "embedding", "backend": "cpu", "host": "localhost", "port": port, "launch": true,
	}, "", http.StatusBadRequest)

	path := serviceAPI + "/runners/" + declaration.ID + "/file-definition"
	var unlock struct{ Revision string }
	body := core.call(t, http.MethodPost, path, nil, "", http.StatusOK)
	if err := json.Unmarshal(body, &unlock); err != nil {
		t.Fatal(err)
	}
	declaration.Port = other.Port
	core.call(t, http.MethodPut, path, map[string]any{"revision": unlock.Revision, "definition": declaration}, "", http.StatusBadRequest)
	after, err := os.ReadFile(fixture.path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("invalid save changed the file: %v", err)
	}
}

func TestServiceSeedsPastLegacyTabAndPersistsAnExplicitEmptyList(t *testing.T) {
	root := isolatedBootRoot(t)
	fixture := newServiceBootFixture(t, 0)
	fixture.config.Settings = json.RawMessage(`{"ui":{"activeTab":"chat"},"chatDefaults":{"stream":false},"wizardDefaults":{"customArgs":["--x"],"removedDefaults":["--y"]},"wizardProfiles":[]}`)
	fixture.write(t)
	bus, closeBus, err := newSharedCommandBus(root)
	if err != nil {
		t.Fatal(err)
	}
	_, err = bus.Dispatch(t.Context(), store.ActionEnvelope{
		Type: store.ActionTypeSelectTab, Source: store.SourceAPI, Payload: store.MustPayload(store.SelectTabPayload{TabID: "models"}),
	})
	closeErr := closeBus.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("persist legacy tab: %v; close: %v", err, closeErr)
	}

	core, stop := bootServiceFixture(t, root, fixture.path)
	var settings store.SettingsState
	body := core.call(t, http.MethodGet, serviceAPI+"/settings", nil, "", http.StatusOK)
	if err := json.Unmarshal(body, &settings); err != nil {
		t.Fatal(err)
	}
	if settings.UI.ActiveTab != "models" || settings.ChatDefaults.Stream || len(settings.WizardDefaults.CustomArgs) != 1 ||
		len(settings.WizardDefaults.RemovedDefaults) != 1 || settings.WizardProfiles == nil || len(settings.WizardProfiles) != 0 {
		t.Fatalf("seed precedence = %s", body)
	}
	core.call(t, http.MethodPatch, serviceAPI+"/settings", map[string]any{
		"wizardDefaults": map[string]any{"customArgs": []string{}, "removedDefaults": []string{}},
		"wizardProfiles": []store.WizardState{},
	}, "", http.StatusOK)
	stop()

	core, stop = bootServiceFixture(t, root, fixture.path)
	defer stop()
	body = core.call(t, http.MethodGet, serviceAPI+"/settings", nil, "", http.StatusOK)
	settings = store.SettingsState{}
	if err := json.Unmarshal(body, &settings); err != nil {
		t.Fatal(err)
	}
	if settings.WizardDefaults.CustomArgs == nil || len(settings.WizardDefaults.CustomArgs) != 0 ||
		settings.WizardDefaults.RemovedDefaults == nil || len(settings.WizardDefaults.RemovedDefaults) != 0 ||
		settings.WizardProfiles == nil || len(settings.WizardProfiles) != 0 {
		t.Fatalf("empty lists were lost after restart: %s", body)
	}
}

func TestServiceFileCanResolveRelativeArtifactPaths(t *testing.T) {
	fixture := newServiceBootFixture(t, 1)
	runner := fixture.config.Runners[0]
	resolver := serviceArtifacts{}
	resolver.file.Path = fixture.path
	definition := resolver.runner(t.Context(), runner)
	if definition.ModelPath != filepath.Join(fixture.directory, runner.ModelPath) ||
		definition.Executable != filepath.Join(fixture.directory, runner.Executable) {
		t.Fatalf("relative paths resolved outside configuration directory")
	}
}
