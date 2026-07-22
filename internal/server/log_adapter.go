package server

import "g0litellama/internal/control"

type logSourceAdapter struct{ broadcaster *LogBroadcaster }

// AdaptLogSource exposes the local log projection without leaking WebSocket
// response types into other application consumers.
func AdaptLogSource(broadcaster *LogBroadcaster) control.LogSource {
	if broadcaster == nil {
		return nil
	}
	return logSourceAdapter{broadcaster: broadcaster}
}

func (source logSourceAdapter) Snapshot() []control.LogEntry {
	entries := source.broadcaster.Snapshot()
	if len(entries) == 0 {
		return nil
	}
	out := make([]control.LogEntry, len(entries))
	for index, entry := range entries {
		out[index] = control.LogEntry{
			Seq:    entry.Seq,
			Source: entry.Source,
			Stream: entry.Stream,
			Line:   entry.Line,
		}
	}
	return out
}
