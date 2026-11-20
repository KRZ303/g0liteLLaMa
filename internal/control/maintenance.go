package control

import (
	"context"
	"fmt"
	"os"
	"strings"

	"g0litellama/internal/catalog"
	"g0litellama/internal/store"
)

type MaintenanceErrorKind string

const (
	MaintenanceUnavailable MaintenanceErrorKind = "unavailable"
	MaintenanceInvalid     MaintenanceErrorKind = "invalid"
	MaintenanceConflict    MaintenanceErrorKind = "conflict"
	MaintenanceFailure     MaintenanceErrorKind = "failure"
)

// MaintenanceError reports an application failure without choosing a transport
// response status.
type MaintenanceError struct {
	Kind    MaintenanceErrorKind
	Message string
	Err     error
}

func (e *MaintenanceError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return "maintenance operation failed"
}

func (e *MaintenanceError) Unwrap() error { return e.Err }

type MaintenanceOptions struct {
	CommandBus          *store.CommandBus
	BackendConfigPath   string
	ModelCatalog        *catalog.Catalog
	RunnerController    RunnerController
	ResetRunnerRegistry func(reset func() error) error
}

type maintenanceService struct {
	commandBus          *store.CommandBus
	backendConfigPath   string
	modelCatalog        *catalog.Catalog
	runners             RunnerController
	resetRunnerRegistry func(reset func() error) error
}

var _ MaintenanceService = maintenanceService{}

func NewMaintenanceService(options MaintenanceOptions) MaintenanceService {
	return maintenanceService{
		commandBus:          options.CommandBus,
		backendConfigPath:   options.BackendConfigPath,
		modelCatalog:        options.ModelCatalog,
		runners:             options.RunnerController,
		resetRunnerRegistry: options.ResetRunnerRegistry,
	}
}

func (s maintenanceService) Reset(ctx context.Context) error {
	if s.commandBus == nil {
		return maintenanceError(MaintenanceUnavailable, "command bus not available", nil)
	}
	reset := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.commandBus.Reset(context.WithoutCancel(ctx)); err != nil {
			return maintenanceError(MaintenanceFailure, "", err)
		}
		return nil
	}
	if s.resetRunnerRegistry != nil {
		if err := s.resetRunnerRegistry(reset); err != nil {
			return err
		}
	} else {
		if err := s.EnsureNoActiveManagedRunners(); err != nil {
			return err
		}
		if err := reset(); err != nil {
			return err
		}
	}
	if strings.TrimSpace(s.backendConfigPath) == "" {
		return nil
	}
	if err := os.Remove(s.backendConfigPath); err != nil && !os.IsNotExist(err) {
		return maintenanceError(MaintenanceFailure, "", err)
	}
	return nil
}

func (s maintenanceService) EnsureNoActiveManagedRunners() error {
	if s.runners == nil {
		return nil
	}
	for _, runner := range s.runners.Snapshot().Runners {
		if runner.Launch && activeRunnerState(runner.State) {
			return maintenanceError(
				MaintenanceConflict,
				fmt.Sprintf("managed runner %s is %s; stop it before destructive maintenance", runner.ID, runner.State),
				nil,
			)
		}
	}
	return nil
}

func (s maintenanceService) DeleteModels(ctx context.Context, ids []string) ([]catalog.Entry, error) {
	if s.modelCatalog == nil {
		return nil, maintenanceError(MaintenanceUnavailable, "model catalog is not configured", nil)
	}
	if len(ids) == 0 {
		return nil, maintenanceError(MaintenanceInvalid, "model ids are required", nil)
	}
	if err := s.EnsureNoActiveManagedRunners(); err != nil {
		return nil, err
	}
	trimmed := make([]string, 0, len(ids))
	for _, rawID := range ids {
		id := strings.TrimSpace(rawID)
		if id == "" {
			return nil, maintenanceError(MaintenanceInvalid, "model id is required", nil)
		}
		trimmed = append(trimmed, id)
	}
	if _, err := s.modelCatalog.ValidateDeletes(ctx, trimmed); err != nil {
		return nil, maintenanceError(MaintenanceInvalid, "", err)
	}
	deleted := make([]catalog.Entry, 0, len(trimmed))
	for _, id := range trimmed {
		entry, err := s.modelCatalog.Delete(ctx, id)
		if err != nil {
			return nil, maintenanceError(MaintenanceInvalid, "", err)
		}
		deleted = append(deleted, entry)
	}
	return deleted, nil
}

func maintenanceError(kind MaintenanceErrorKind, message string, err error) *MaintenanceError {
	return &MaintenanceError{Kind: kind, Message: message, Err: err}
}

func activeRunnerState(state string) bool {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "running", "starting", "restarting":
		return true
	default:
		return false
	}
}
