package tui

import (
	"testing"

	"g0litellama/tui/apidata"
	"g0litellama/tui/clientstate"
)

// A mirror projection is the authoritative log list. When the projection is
// explicitly empty, entries cached from an earlier snapshot must not survive.
func TestApplyMirrorStateClearsStaleLogEntries(t *testing.T) {
	model := NewModel(ModelOptions{})
	model.logEntries = []apidata.LogEntry{{Seq: 1, Source: "runner:LR-M-1", Stream: "stdout", Line: "old"}}

	model.applyMirrorState(clientstate.StateSnapshot{})

	if len(model.logEntries) != 0 {
		t.Fatalf("stale log entries survived an empty projection: %+v", model.logEntries)
	}
}
