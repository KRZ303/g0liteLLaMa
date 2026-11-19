// Package apiclient subscribes to native API logs and status over WebSocket.
package apiclient

// DefaultMaxWebSocketMessageBytes is the default WebSocket message byte cap.
const DefaultMaxWebSocketMessageBytes = 1 << 20

// LogEntry is a WebSocket log line.
type LogEntry struct {
	Seq    int64  `json:"seq"`
	Source string `json:"source"`
	Stream string `json:"stream"`
	Line   string `json:"line"`
}

// StatusSnapshot is a WebSocket status payload (opaque).
type StatusSnapshot = map[string]any

// WSConnectionState tracks WebSocket connection lifecycle.
type WSConnectionState string

const (
	WSConnecting   WSConnectionState = "connecting"
	WSOpen         WSConnectionState = "open"
	WSReconnecting WSConnectionState = "reconnecting"
	WSStopped      WSConnectionState = "stopped"
)
