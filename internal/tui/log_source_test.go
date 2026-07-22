package tui

import (
	"sync"

	"g0litellama/internal/control"
)

type testLogSource struct {
	mu       sync.Mutex
	capacity int
	nextSeq  uint64
	entries  []control.LogEntry
}

func newTUILogSource(capacity int) *testLogSource {
	if capacity < 1 {
		capacity = 1
	}
	return &testLogSource{capacity: capacity}
}

func (source *testLogSource) Publish(streamSource string, stream string, line string) control.LogEntry {
	source.mu.Lock()
	defer source.mu.Unlock()
	source.nextSeq++
	entry := control.LogEntry{Seq: source.nextSeq, Source: streamSource, Stream: stream, Line: line}
	if len(source.entries) == source.capacity {
		copy(source.entries, source.entries[1:])
		source.entries[len(source.entries)-1] = entry
	} else {
		source.entries = append(source.entries, entry)
	}
	return entry
}

func (source *testLogSource) Snapshot() []control.LogEntry {
	source.mu.Lock()
	defer source.mu.Unlock()
	return append([]control.LogEntry(nil), source.entries...)
}
