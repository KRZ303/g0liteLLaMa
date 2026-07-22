package tui

import (
	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/runtimeinstaller"
	"g0litellama/internal/store"
	"time"
)

type tickMsg time.Time

type runnerActionMsg struct {
	action string
	id     string
	taskID store.TaskID
	op     control.Operation
	err    error
}

type runnerCreateMsg struct {
	label  string
	runner control.RunnerSnapshot
	taskID store.TaskID
	op     control.Operation
	err    error
}

type modelDownloadMsg struct {
	id         string
	ids        []string
	entry      catalog.Entry
	entries    []catalog.Entry
	taskIDs    map[string]store.TaskID
	operations []control.Operation
	managed    bool
	err        error
}

type runtimeInstallMsg struct {
	action    string
	key       string
	candidate runtimeinstaller.Candidate
	taskID    store.TaskID
	op        control.Operation
	err       error
}

type backendProbeMsg struct {
	markFailed bool
	taskID     store.TaskID
	op         control.Operation
	err        error
}

type setupMaintenanceMsg struct {
	action  string
	payload string
	taskID  store.TaskID
	op      control.Operation
	err     error
}

type chatCompletionMsg struct {
	sessionID string
	requestID uint64
	prompt    string
	response  string
	err       error
}

type chatStreamStartMsg struct {
	sessionID string
	requestID uint64
	chunks    <-chan chatStreamChunkMsg
}

type chatStreamChunkMsg struct {
	sessionID string
	requestID uint64
	content   string
	thinking  string
	err       error
	done      bool
	chunks    <-chan chatStreamChunkMsg
}

type chatStreamFlushMsg struct {
	sessionID string
	requestID uint64
}

type runnerUpdateMsg struct {
	field  string
	value  string
	runner control.RunnerSnapshot
	err    error
}

type dashboardRouteMsg struct {
	role   string
	runner control.RunnerSnapshot
	err    error
}

type runnerEdit struct {
	runner  control.RunnerSnapshot
	field   string
	label   string
	current string
	value   string
	numeric bool
	secret  bool
}

type setupEdit struct {
	field   string
	label   string
	current string
	value   string
	numeric bool
	secret  bool
}

type optionModal struct {
	option  wizardCLIOption
	input   TextAreaField
	popover Popover
}

type wizardCommandEdit struct {
	input TextAreaField
}

// wizardContextMenu is the right-click context menu shown for wizard CLI
// option rows.
type wizardContextMenu struct {
	option  wizardCLIOption
	popover Popover
}

type contextActionMenu struct {
	kind    string
	payload string
	popover Popover
}

type setupConfirmation struct {
	action  string
	payload string
	title   string
	body    []string
	confirm string
	typed   string
}

type buttonHit struct {
	action  string
	row     int
	start   int
	end     int
	payload string
}

type actionButtonState struct {
	Disabled bool
	Selected bool
	Pressed  bool
	Focused  bool
	MaxWidth int
}

type chatMessage struct {
	role    string
	content string
}

type runnerPreset struct {
	id      string
	role    string
	backend string
	exe     string
	modelID string
	port    int
}

type llamaRuntimeVariant struct {
	Name        string
	Backend     string
	Executable  string
	Devices     []llamaDevice
	DeviceError string
}

type llamaDevice struct {
	ID          string
	Target      string
	Description string
}

type setupBackendRow struct {
	Runtime      string
	RuntimeLabel string
	Backend      string
}

type tab struct {
	id    string
	label string
}
