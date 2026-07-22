package server

import "g0litellama/internal/control"

type RuntimeMode = control.RuntimeMode
type RuntimeStatus = control.RuntimeStatus
type RuntimeController = control.RuntimeController
type RunnerSpec = control.RunnerSpec
type RunnerPatch = control.RunnerPatch
type RunnerSnapshot = control.RunnerSnapshot
type RunnerSnapshotResponse = control.RunnerSnapshotResponse
type RunnerController = control.RunnerController
type RuntimeInstaller = control.RuntimeInstaller
type RuntimeControlConfig = control.RuntimeControlConfig

const (
	RuntimeModeRelease           = control.RuntimeModeRelease
	RuntimeModeDebug             = control.RuntimeModeDebug
	MaintenanceResetConfirmation = control.MaintenanceResetConfirmation
	ModelDeleteConfirmation      = control.ModelDeleteConfirmation
	RuntimeDeleteConfirmation    = control.RuntimeDeleteConfirmation
)

var ErrRunnerNotFound = control.ErrRunnerNotFound
