package server

import (
	"bytes"
	"io"
	"strings"
	"sync"

	"g0litellama/internal/redact"
)

const (
	ActivityLogCapacity = 2_000
	// JSON escaping can expand a line up to six times. Clients cap frames at 1 MiB.
	maxLogLineBytes = 128 << 10
	omittedLogLine  = "[oversized log line omitted]"
)

type LogEntry struct {
	Seq    uint64 `json:"seq"`
	Source string `json:"source"`
	Stream string `json:"stream"`
	Line   string `json:"line"`
}

type LogBroadcaster struct {
	mu          sync.Mutex
	capacity    int
	nextSeq     uint64
	ring        []LogEntry
	subscribers map[chan LogEntry]struct{}
}

func NewLogBroadcaster(capacity int) *LogBroadcaster {
	if capacity <= 0 {
		capacity = 1
	}

	return &LogBroadcaster{
		capacity:    capacity,
		subscribers: make(map[chan LogEntry]struct{}),
	}
}

func (b *LogBroadcaster) Publish(source string, stream string, line string) LogEntry {
	return b.publish(source, stream, line, nil)
}

func (b *LogBroadcaster) publish(source, stream, line string, secrets []string) LogEntry {
	line = strings.TrimSuffix(line, "\r")
	if len(line) > maxLogLineBytes {
		line = omittedLogLine
	} else if secrets == nil {
		line = redact.FromEnv(line)
	} else {
		line = redact.Secrets(line, secrets...)
	}
	if len(line) > maxLogLineBytes {
		line = omittedLogLine
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	b.nextSeq++
	entry := LogEntry{
		Seq:    b.nextSeq,
		Source: source,
		Stream: stream,
		Line:   line,
	}
	if len(b.ring) == b.capacity {
		copy(b.ring, b.ring[1:])
		b.ring[len(b.ring)-1] = entry
	} else {
		b.ring = append(b.ring, entry)
	}
	for subscriber := range b.subscribers {
		select {
		case subscriber <- entry:
		default:
			// Preserve the latest output and exits when a subscriber falls behind.
			select {
			case <-subscriber:
			default:
			}
			subscriber <- entry
		}
	}

	return entry
}

func (b *LogBroadcaster) Subscribe() ([]LogEntry, <-chan LogEntry, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()

	snapshot := append([]LogEntry(nil), b.ring...)
	ch := make(chan LogEntry, max(32, b.capacity))
	b.subscribers[ch] = struct{}{}
	unsubscribe := func() {
		b.mu.Lock()
		defer b.mu.Unlock()

		if _, ok := b.subscribers[ch]; ok {
			delete(b.subscribers, ch)
			close(ch)
		}
	}

	return snapshot, ch, unsubscribe
}

func (b *LogBroadcaster) Snapshot() []LogEntry {
	b.mu.Lock()
	defer b.mu.Unlock()

	return append([]LogEntry(nil), b.ring...)
}

func (b *LogBroadcaster) LatestSeq() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.nextSeq
}

func (b *LogBroadcaster) ClearSource(source string) {
	b.mu.Lock()
	defer b.mu.Unlock()

	kept := b.ring[:0]
	for _, entry := range b.ring {
		if entry.Source != source {
			kept = append(kept, entry)
		}
	}
	b.ring = kept
}

func (b *LogBroadcaster) Writer(source string, stream string, tee io.Writer, secrets ...string) io.Writer {
	return &logWriter{
		broadcaster: b,
		source:      source,
		stream:      stream,
		tee:         tee,
		secrets:     secrets,
	}
}

// CommandWriter redacts credentials passed to this helper in addition to high-entropy text.
func (b *LogBroadcaster) CommandWriter(source, stream string, secrets []string) io.Writer {
	return &logWriter{broadcaster: b, source: source, stream: stream, secrets: secrets}
}

type logWriter struct {
	mu          sync.Mutex
	broadcaster *LogBroadcaster
	source      string
	stream      string
	tee         io.Writer
	buffer      bytes.Buffer
	secrets     []string
	oversized   bool
}

func (w *logWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	n := len(p)
	return n, w.append(p)
}

func (w *logWriter) append(p []byte) error {
	var firstErr error
	for len(p) > 0 {
		index := bytes.IndexByte(p, '\n')
		if index < 0 {
			w.appendChunk(p)
			return firstErr
		}

		w.appendChunk(p[:index])
		if err := w.emit(); err != nil && firstErr == nil {
			firstErr = err
		}
		p = p[index+1:]
	}

	return firstErr
}

func (w *logWriter) appendChunk(p []byte) {
	if w.oversized {
		return
	}
	if len(p) > maxLogLineBytes-w.buffer.Len() {
		w.oversized = true
		w.buffer.Reset()
		return
	}
	_, _ = w.buffer.Write(p)
}

func (w *logWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.oversized || w.buffer.Len() > 0 {
		_ = w.emit()
	}
}

func (w *logWriter) emit() error {
	line := w.buffer.String()
	if w.oversized {
		line = omittedLogLine
	}
	w.oversized = false
	w.buffer.Reset()
	entry := w.broadcaster.publish(w.source, w.stream, line, w.secrets)
	if w.tee != nil {
		_, err := io.WriteString(w.tee, entry.Line+"\n")
		return err
	}
	return nil
}
