package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/hardware"
	"g0litellama/internal/launch"
	"g0litellama/internal/store"
	storesqlite "g0litellama/internal/store/sqlite"
)

func TestModelInventoryAndLaunchUseFilesCopiedAfterStartup(t *testing.T) {
	root := t.TempDir()
	models := catalog.NewDefault(root)
	service := launch.NewService(launch.Config{
		Models:            models.Entries,
		LiteRTExecutable:  func() string { return "litert-lm" },
		HardwareInventory: func(context.Context) (hardware.Inventory, error) { return hardware.Inventory{}, nil },
		BackendConfigPath: filepath.Join(t.TempDir(), "backends.json"),
		PortBusy:          func(string, int) bool { return false },
	})
	server := New(Options{ModelCatalog: models, LaunchService: service})
	t.Cleanup(server.Close)
	handler := server.Handler()
	for _, filename := range []string{"copied.LITERTLM", "alternate.safetensors"} {
		if err := os.WriteFile(filepath.Join(root, filename), []byte("model fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/models", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("inventory status = %d: %s", recorder.Code, recorder.Body.String())
	}
	var inventory catalog.ModelInventory
	decodeResponse(t, recorder, &inventory)
	if len(inventory.Inventory) != 2 || len(inventory.Suggestions) != 14 || len(inventory.Models) != 15 {
		t.Fatalf("inventory = %+v", inventory)
	}
	idx := slices.IndexFunc(inventory.Inventory, func(entry catalog.Entry) bool { return entry.Filename == "copied.LITERTLM" })
	if idx == -1 {
		t.Fatal("the copied LiteRT model is missing from inventory")
	}
	model := inventory.Inventory[idx]
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/g0litellama/v1/launch/discovery", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("discovery status = %d: %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Discovery launch.Discovery `json:"discovery"`
	}
	decodeResponse(t, recorder, &response)
	if len(response.Discovery.Models) != 1 || response.Discovery.Models[0].ID != model.ID {
		t.Fatalf("launch discovery models = %+v", response.Discovery.Models)
	}
	planned := requestJSON(t, handler, http.MethodPost, "/g0litellama/v1/launch/plans", launch.Selection{
		Runtime: launch.RuntimeLiteRT, Role: launch.RoleMain, Backend: "cpu", ModelID: model.ID, PortAuto: true,
	})
	if planned.Code != http.StatusOK {
		t.Fatalf("plan status = %d: %s", planned.Code, planned.Body.String())
	}
	var plan struct {
		Plan launchPlanResponse `json:"plan"`
	}
	decodeResponse(t, planned, &plan)
	if plan.Plan.Spec.ModelID != model.ID {
		t.Fatalf("planned model ID = %q, want %q", plan.Plan.Spec.ModelID, model.ID)
	}
}

func TestDismissModelSuggestionSurvivesRestartAndKeepsPresentModel(t *testing.T) {
	t.Parallel()

	const modelsPath = "/g0litellama/v1/models"
	const missingID = "gemma4-litert"
	const presentID = "qwen3-reranker-q4km"
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "state.db")
	models := catalog.NewDefault(root)
	entry := catalogEntryByID(t, models, presentID)
	if err := os.MkdirAll(filepath.Dir(entry.TargetPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(entry.TargetPath, []byte("local model"), 0o600); err != nil {
		t.Fatal(err)
	}
	open := func() (*store.CommandBus, *storesqlite.Store, *Server) {
		t.Helper()
		bus, persistence, err := storesqlite.OpenCommandBus(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		server := New(Options{CommandBus: bus, ModelCatalog: catalog.NewDefault(root)})
		t.Cleanup(func() {
			server.Close()
			if err := persistence.Close(); err != nil {
				t.Error(err)
			}
		})
		return bus, persistence, server
	}
	hasModel := func(entries []catalog.Entry, id string) bool {
		return slices.ContainsFunc(entries, func(entry catalog.Entry) bool { return entry.ID == id })
	}
	assertDismissed := func(handler http.Handler) {
		t.Helper()
		var inventory catalog.ModelInventory
		if err := json.Unmarshal(getJSONBody(t, handler, modelsPath), &inventory); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{missingID, presentID} {
			if hasModel(inventory.Suggestions, id) || slices.Contains(inventory.DefaultSetupModelIDs, id) {
				t.Fatalf("dismissed model %s remains a suggestion or setup default", id)
			}
		}
		if hasModel(inventory.Models, missingID) || !hasModel(inventory.Models, presentID) || !hasModel(inventory.Inventory, presentID) {
			t.Fatalf("dismissal changed the on-disk inventory or exposed the missing model")
		}
		var state store.ModelsState
		if err := json.Unmarshal(getJSONBody(t, handler, "/g0litellama/v1/state/models"), &state); err != nil {
			t.Fatal(err)
		}
		if hasModel(state.Models, missingID) || !hasModel(state.Models, presentID) {
			t.Fatalf("state model projection did not respect dismissal and presence")
		}
	}

	bus, persistence, first := open()
	handler := first.Handler()
	var before catalog.ModelInventory
	if err := json.Unmarshal(getJSONBody(t, handler, modelsPath), &before); err != nil {
		t.Fatal(err)
	}
	if !hasModel(before.Suggestions, missingID) || !slices.Contains(before.DefaultSetupModelIDs, missingID) {
		t.Fatal("fresh app did not offer the default model")
	}
	unknown := requestJSON(t, handler, http.MethodPost, modelsPath+"/dismiss", map[string]string{"id": "unknown"})
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown dismissal = %d, want 404: %s", unknown.Code, unknown.Body.String())
	}
	for _, id := range []string{missingID, presentID, missingID} {
		response := requestJSON(t, handler, http.MethodPost, modelsPath+"/dismiss", map[string]string{"id": id})
		if response.Code != http.StatusNoContent || response.Body.Len() != 0 {
			t.Fatalf("dismiss %s = %d: %s", id, response.Code, response.Body.String())
		}
	}
	if got := bus.State().DismissedModelSuggestions; !slices.Equal(got, []string{missingID, presentID}) {
		t.Fatalf("dismissed suggestions = %q", got)
	}
	assertDismissed(handler)
	first.Close()
	if err := persistence.Close(); err != nil {
		t.Fatal(err)
	}

	_, _, second := open()
	assertDismissed(second.Handler())
	if contents, err := os.ReadFile(entry.TargetPath); err != nil || string(contents) != "local model" {
		t.Fatalf("local artifact after dismissal = %q, %v", contents, err)
	}
}

func TestModelRoutesProtectAnUnclaimedCanonicalFile(t *testing.T) {
	root := t.TempDir()
	models := catalog.NewDefault(root)
	entry := catalogEntryByID(t, models, "gemma4-litert")
	if err := os.MkdirAll(filepath.Dir(entry.TargetPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(entry.TargetPath, []byte("local bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	runners := staticRunnerController{}
	server := New(Options{ModelCatalog: models, RunnerController: runners,
		Maintenance: control.NewMaintenanceService(control.MaintenanceOptions{ModelCatalog: models, RunnerController: runners})})
	t.Cleanup(server.Close)
	handler := server.Handler()
	for _, test := range []struct {
		path, body string
		status     int
	}{
		{"/models/download", `{"id":"gemma4-litert"}`, http.StatusConflict},
		{"/models/delete", `{"confirm":"DELETE MODELS","ids":["gemma4-litert"]}`, http.StatusBadRequest},
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/g0litellama/v1"+test.path, strings.NewReader(test.body))
		request.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(recorder, request)
		if recorder.Code != test.status {
			t.Fatalf("%s status = %d: %s", test.path, recorder.Code, recorder.Body.String())
		}
		if test.path == "/models/delete" && !strings.Contains(recorder.Body.String(), "not an unchanged app download") {
			t.Fatalf("delete did not check ownership: %s", recorder.Body.String())
		}
	}
	if contents, err := os.ReadFile(entry.TargetPath); err != nil || string(contents) != "local bytes" {
		t.Fatalf("copied file = %q, %v", contents, err)
	}
}
