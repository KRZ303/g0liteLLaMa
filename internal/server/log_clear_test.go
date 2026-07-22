package server

import "testing"

func TestLogBroadcasterClearSourceKeepsOtherSources(t *testing.T) {
	logs := NewLogBroadcaster(8)
	logs.Publish("runner:one", "stdout", "old one")
	logs.Publish("runner:two", "stdout", "keep two")

	logs.ClearSource("runner:one")
	got := logs.Snapshot()
	if len(got) != 1 || got[0].Source != "runner:two" || got[0].Line != "keep two" {
		t.Fatalf("snapshot after clear = %#v", got)
	}
}
