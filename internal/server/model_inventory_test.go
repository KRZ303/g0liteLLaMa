package server

import (
	"context"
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
	if len(inventory.Inventory) != 2 || len(inventory.Suggestions) != 12 || len(inventory.Models) != 13 {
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
