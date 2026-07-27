// Package apiclient provides a public Go client for the g0liteLLaMa native API.
//
// It exposes three transports mirroring the web client (web/src/lib/api/):
// HTTP request/response, replayable SSE for committed events, and WebSocket
// for logs/status. The package imports only stdlib and public packages;
// importing g0litellama/internal/... from production code is forbidden.
package apiclient

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// DefaultMaxResponseBytes is the default JSON response byte cap (1 MiB).
const DefaultMaxResponseBytes = 1 << 20

// DefaultMaxWebSocketMessageBytes is the default WebSocket message byte cap.
const DefaultMaxWebSocketMessageBytes = 1 << 20

// DefaultMaxSSELineBytes is the default SSE line byte cap.
const DefaultMaxSSELineBytes = 64 << 10

// DefaultMaxSSEEventBytes is the default SSE event byte cap.
const DefaultMaxSSEEventBytes = 256 << 10

// APIError is a structured error from the native API.
type APIError struct {
	StatusCode int
	Message    string
	Code       string
	Body       any
}

func (e *APIError) Error() string {
	return fmt.Sprintf("api error %d: %s (code=%s)", e.StatusCode, e.Message, e.Code)
}

// decodeAPIError decodes the standard native API error envelope: {"error":"...","code":"..."}
// and the nested OpenAI-compatible form: {"error":{"message":"...","type":"...","param":...,"code":"..."}}
func decodeAPIError(status int, body []byte) *APIError {
	parsed := parseJSONAny(body)
	obj, ok := parsed.(map[string]any)
	if !ok {
		return &APIError{
			StatusCode: status,
			Message:    string(body),
			Body:       string(body),
		}
	}

	// Native form: {"error":"...","code":"..."}
	if msg, ok := stringField(obj, "error"); ok {
		code, _ := stringField(obj, "code")
		return &APIError{
			StatusCode: status,
			Message:    msg,
			Code:       code,
			Body:       obj,
		}
	}

	// OpenAI form: {"error":{"message":"...","type":"...","param":...,"code":"..."}}
	if inner, ok := obj["error"].(map[string]any); ok {
		msg, _ := stringField(inner, "message")
		if msg == "" {
			msg = http.StatusText(status)
		}
		code, _ := stringField(inner, "code")
		return &APIError{
			StatusCode: status,
			Message:    msg,
			Code:       code,
			Body:       parsed,
		}
	}

	return &APIError{
		StatusCode: status,
		Message:    http.StatusText(status),
		Body:       parsed,
	}
}

func stringField(obj map[string]any, key string) (string, bool) {
	if v, ok := obj[key]; ok {
		if s, ok := v.(string); ok {
			return s, true
		}
	}
	return "", false
}

func parseJSONAny(data []byte) any {
	if len(data) == 0 {
		return nil
	}
	var result any
	if err := json.Unmarshal(data, &result); err != nil {
		return nil
	}
	return result
}

func parseJSONObject(data []byte) (map[string]any, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("empty body")
	}
	var result map[string]any
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	return result, nil
}

// EventAction is a committed action from the SSE event stream.
type EventAction struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Source  string `json:"source,omitempty"`
	Payload any    `json:"payload,omitempty"`
	Time    string `json:"time,omitempty"`
}

// CommittedEvent is an SSE-delivered committed action with revision.
type CommittedEvent struct {
	Kind     string      // "event"
	Action   EventAction `json:"action"`
	Revision int64       `json:"revision"`
}

// EventGap is an SSE gap event indicating missed revisions.
type EventGap struct {
	Kind     string // "gap"
	After    int64  `json:"after"`
	Revision int64  `json:"revision"`
}

// InvalidationCause is either a CommittedEvent or EventGap.
type InvalidationCause interface {
	invalidationCause()
}

func (CommittedEvent) invalidationCause() {}
func (EventGap) invalidationCause()       {}

// EventConnectionState tracks SSE connection lifecycle.
type EventConnectionState string

const (
	EventConnecting   EventConnectionState = "connecting"
	EventConnected    EventConnectionState = "connected"
	EventReconnecting EventConnectionState = "reconnecting"
	EventStopped      EventConnectionState = "stopped"
)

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
