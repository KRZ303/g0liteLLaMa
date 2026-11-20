package appboot

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"g0litellama/internal/store"
	"g0litellama/internal/supervisor"
	"g0litellama/internal/supervisoradapter"
)

func TestServiceMigratesCompatibilityRunnerWithoutDroppingUserIntent(t *testing.T) {
	for _, test := range []struct {
		name         string
		origin       string
		command      []string
		wantConflict bool
	}{
		{name: "unmarked-legacy"},
		{name: "marked-legacy", origin: supervisor.RunnerOriginBootDefault},
		{name: "marked-user", origin: supervisor.RunnerOriginUser, wantConflict: true},
		{name: "unmarked-custom-runner", command: []string{"custom-litert"}, wantConflict: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := isolatedBootRoot(t)
			fixture := newServiceBootFixture(t, 2)
			embedding := fixture.config.Runners[0]
			embedding.Autostart = true
			alternatePort := fixture.config.Runners[1].Port
			fixture.config.Runners = fixture.config.Runners[:1]
			fixture.config.Runners[0] = embedding
			fixture.write(t)

			// Serialize the real boot default with an absent model, as an older
			// headless process could when another runner saved the registry.
			missingModel := filepath.Join(root, "missing.litertlm")
			legacy := supervisor.New(supervisor.Config{DefaultLiteRT: supervisor.LiteRTConfig{
				Launch: true, Host: "127.0.0.1", Port: embedding.Port, ModelFile: missingModel,
			}})
			t.Cleanup(legacy.Close)
			userID, err := legacy.CreateRunner(supervisor.RunnerSpec{
				ID: "user-runner", Runtime: supervisor.RuntimeLlamaCPP, Role: supervisor.RoleReranking,
				Upstream: "http://127.0.0.1:1", ModelID: "user-model",
			})
			if err != nil {
				t.Fatal(err)
			}
			bus, closeBus, err := newSharedCommandBus(root)
			if err != nil {
				t.Fatal(err)
			}
			persist := supervisoradapter.RegistryPersistence(func(ctx context.Context, value store.RunnerRegistry) error {
				for i := range value.Runners {
					value.Runners[i].RunnerOrigin = ""
					if value.Runners[i].ID == supervisor.DefaultMainRunnerID {
						value.Runners[i].RunnerOrigin = test.origin
						value.Runners[i].Command = test.command
					}
				}
				return persistRunnerRegistry(bus)(ctx, value)
			})
			err = persist.Save(t.Context(), legacy.RunnerRegistry())
			if closeErr := closeBus.Close(); err != nil || closeErr != nil {
				t.Fatalf("persist legacy registry: %v; close: %v", err, closeErr)
			}

			if test.wantConflict {
				ctx, cancel := context.WithTimeout(t.Context(), bootStepBudget)
				defer cancel()
				if err := Boot(ctx, Config{AppRoot: root, ServiceFile: fixture.path}); err == nil ||
					!strings.Contains(err.Error(), `conflicts with runner "main-litert"`) {
					t.Fatalf("startup displaced the registered user runner: %v", err)
				}
				return
			}

			for i := range 2 {
				core, stop := bootServiceFixture(t, root, fixture.path)
				snapshot := core.waitReady(t, embedding.ID)
				if runner := snapshot.runner(userID); runner.ModelID != "user-model" || snapshot.SelectedRoutes["reranking"] != userID {
					t.Fatalf("user runner or its route changed: %+v", snapshot)
				}
				runner := snapshot.runner(supervisor.DefaultMainRunnerID)
				if test.origin == supervisor.RunnerOriginBootDefault {
					if runner.ID != "" {
						t.Fatalf("boot default retained: %+v", runner)
					}
				} else {
					if runner.State != "unavailable" || !strings.Contains(runner.LastError, "the service uses this runner's port") ||
						runner.ModelPath != missingModel || runner.Port != embedding.Port {
						t.Fatalf("unmarked definition was not retained for recovery: %+v", runner)
					}
					if i == 1 {
						path := serviceAPI + "/runners/" + runner.ID
						core.call(t, http.MethodPatch, path, map[string]int{"port": alternatePort}, "", http.StatusOK)
					}
				}
				stop()
			}
			if test.origin == "" {
				core, stop := bootServiceFixture(t, root, fixture.path)
				defer stop()
				runner := core.waitReady(t, embedding.ID).runner(supervisor.DefaultMainRunnerID)
				if runner.Port != alternatePort || runner.ModelPath != missingModel || strings.Contains(runner.LastError, "the service uses this runner's port") {
					t.Fatalf("moving the retained runner did not persist: %+v", runner)
				}
			}
		})
	}
}
