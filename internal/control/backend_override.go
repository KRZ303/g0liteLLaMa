package control

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"g0litellama/internal/runtimeconfig"
	"g0litellama/internal/store"
)

const (
	BackendOverrideEnable  = "enable"
	BackendOverrideDisable = "disable"
	BackendOverrideClear   = "clear"
)

type BackendOverrideRequest struct {
	Runtime  string             `json:"runtime"`
	Backend  string             `json:"backend"`
	Action   string             `json:"action"`
	Revision uint64             `json:"revision"`
	Source   store.ActionSource `json:"-"`
}

type BackendOverrideResult struct {
	Runtime       string              `json:"runtime"`
	Backend       string              `json:"backend"`
	Override      string              `json:"override"`
	Revision      uint64              `json:"revision"`
	StateRevision store.StateRevision `json:"stateRevision,omitempty"`
}

type BackendOverrides interface {
	Apply(context.Context, BackendOverrideRequest) (BackendOverrideResult, error)
}

type BackendOverrideErrorKind string

const (
	BackendOverrideInvalid  BackendOverrideErrorKind = "invalid"
	BackendOverrideConflict BackendOverrideErrorKind = "conflict"
	BackendOverrideFailure  BackendOverrideErrorKind = "failure"
)

type BackendOverrideError struct {
	Kind BackendOverrideErrorKind
	Err  error
}

func (e *BackendOverrideError) Error() string { return e.Err.Error() }
func (e *BackendOverrideError) Unwrap() error { return e.Err }

type backendOverrides struct {
	path string
	bus  *store.CommandBus
}

func NewBackendOverrides(path string, bus ...*store.CommandBus) BackendOverrides {
	service := &backendOverrides{path: path}
	if len(bus) > 0 {
		service.bus = bus[0]
	}
	return service
}

func (s *backendOverrides) Apply(ctx context.Context, request BackendOverrideRequest) (BackendOverrideResult, error) {
	if err := ctx.Err(); err != nil {
		return BackendOverrideResult{}, err
	}
	runtimeName := strings.ToLower(strings.TrimSpace(request.Runtime))
	backend := runtimeconfig.CanonicalBackend(request.Backend)
	action := strings.ToLower(strings.TrimSpace(request.Action))
	if !runtimeconfig.KnownBackend(runtimeName, backend) {
		return BackendOverrideResult{}, &BackendOverrideError{Kind: BackendOverrideInvalid, Err: fmt.Errorf("unknown runtime/backend %s/%s", runtimeName, backend)}
	}
	var enabled *bool
	switch action {
	case BackendOverrideEnable:
		value := true
		enabled = &value
	case BackendOverrideDisable:
		value := false
		enabled = &value
	case BackendOverrideClear:
	default:
		return BackendOverrideResult{}, &BackendOverrideError{Kind: BackendOverrideInvalid, Err: fmt.Errorf("action must be enable, disable, or clear")}
	}
	revision, err := runtimeconfig.SetBackendOverride(s.path, runtimeName, backend, enabled, request.Revision)
	if err != nil {
		kind := BackendOverrideFailure
		if errors.Is(err, runtimeconfig.ErrRevisionConflict) {
			kind = BackendOverrideConflict
		}
		return BackendOverrideResult{}, &BackendOverrideError{Kind: kind, Err: err}
	}
	override := "default"
	if enabled != nil && *enabled {
		override = "enabled"
	} else if enabled != nil {
		override = "disabled"
	}
	result := BackendOverrideResult{Runtime: runtimeName, Backend: backend, Override: override, Revision: revision}
	if s.bus != nil {
		source := request.Source
		if source == "" {
			source = store.SourceAPI
		}
		dispatchCtx := context.Background()
		if ctx != nil {
			dispatchCtx = context.WithoutCancel(ctx)
		}
		state, dispatchErr := s.bus.Dispatch(dispatchCtx, store.ActionEnvelope{
			Type: store.ActionTypeBackendOverride, Source: source,
			Payload: store.MustPayload(store.BackendOverridePayload{Runtime: runtimeName, Backend: backend, Override: override, ConfigRevision: revision}),
		})
		if dispatchErr != nil {
			// The config mutation is already committed. A retry would correctly
			// conflict with its new revision, so do not report it as failed.
			return result, nil
		}
		result.StateRevision = state.Revision
	}
	return result, nil
}
