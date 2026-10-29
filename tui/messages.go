package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"g0litellama/tui/apidata"
	"g0litellama/tui/clientstate"
	"g0litellama/tui/shapes"
)

type tickMsg time.Time

// refreshMsg carries a mirror snapshot fetched off the Bubble Tea event loop.
type refreshMsg struct {
	state clientstate.StateSnapshot
	err   error
}

// setupDataMsg carries the setup projections (hardware, backend readiness,
// runtime install candidates, models, host configuration) fetched off the
// event loop.
type setupDataMsg struct {
	data setupData
}

// launchDiscoveryMsg carries a launch discovery response fetched off the event
// loop.
type launchDiscoveryMsg struct {
	discovery apidata.Discovery
	err       error
}

// mirrorUpdateMsg is delivered when the state mirror reports that a family of
// mirrored state changed, so the model reprojects without waiting for a tick.
type mirrorUpdateMsg struct {
	changed []clientstate.StateFamily
}

// connectionStateMsg drives the connection banner through connecting →
// connected → reconnecting → lost.
type connectionStateMsg struct {
	state string
}

// sidecarExitMsg reports that the supervised core child exited. In owned
// (sidecar) mode this is terminal; in attach mode it never blames the remote.
type sidecarExitMsg struct {
	err         error
	diagnostics string
}

// externalEventMsg wraps a message delivered from outside the Bubble Tea
// runtime (the mirror listener and the child supervisor). Handling it re-arms
// the channel read.
type externalEventMsg struct {
	payload tea.Msg
}

// MirrorUpdateMessage converts a mirror state-change notification into a
// program message. The binary sends it on the channel passed to WithEvents.
func MirrorUpdateMessage(update clientstate.MirrorUpdate) tea.Msg {
	return mirrorUpdateMsg{changed: update.Changed}
}

// ConnectionStateMessage converts a mirror connection-state notification into
// a program message.
func ConnectionStateMessage(state clientstate.ConnectionState) tea.Msg {
	return connectionStateMsg{state: string(state)}
}

// SidecarExitMessage reports the exit of the owned core child, with any
// captured stderr diagnostics.
func SidecarExitMessage(err error, diagnostics string) tea.Msg {
	return sidecarExitMsg{err: err, diagnostics: diagnostics}
}

type runnerActionMsg struct {
	action string
	id     string
	taskID string
	err    error
}

type runnerCreateMsg struct {
	label  string
	runner apidata.RunnerSnapshot
	taskID string
	err    error
}

type modelDownloadMsg struct {
	id      string
	ids     []string
	entry   apidata.CatalogEntry
	entries []apidata.CatalogEntry
	err     error
}

type runtimeInstallMsg struct {
	action    string
	key       string
	candidate apidata.RuntimeInstallCandidate
	taskID    string
	err       error
}

type backendProbeMsg struct {
	markFailed bool
	taskID     string
	err        error
}

type setupMaintenanceMsg struct {
	action  string
	payload string
	taskID  string
	err     error
}

// zombieKillMsg reports the outcome of killing known runner processes off the
// event loop.
type zombieKillMsg struct {
	killed      int
	failed      int
	killedPorts []int
	failedPorts []int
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
	sessionID   string
	requestID   uint64
	content     string
	thinking    string
	err         error
	interrupted bool
	done        bool
	chunks      <-chan chatStreamChunkMsg
}

type chatStreamFlushMsg struct {
	sessionID string
	requestID uint64
}

type runnerUpdateMsg struct {
	field  string
	value  string
	runner apidata.RunnerSnapshot
	err    error
}

type dashboardRouteMsg struct {
	role   string
	runner apidata.RunnerSnapshot
	err    error
}

type runnerEdit struct {
	runner  apidata.RunnerSnapshot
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
	error   string
	anchor  shapes.Rect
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
	status  string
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
