package server

import (
	"bytes"
	"encoding/json"
	"strings"

	"g0litellama/internal/redact"
	"g0litellama/internal/store"
)

const redactedCommandValue = redact.CommandValue

// publicDiagnosticText fails closed when a supervisor/runtime diagnostic
// contains transport or credential material. Internal snapshots retain the
// original text; only renderer-facing copies pass through this boundary.
func publicDiagnosticText(value string) string {
	lower := strings.ToLower(value)
	for _, marker := range []string{
		"://",
		"authorization",
		"bearer ",
		"credential",
		"password",
		"passwd",
		"secret",
		"token=",
		"token:",
		"api-key",
		"api_key",
		"apikey",
		"hf_",
	} {
		if strings.Contains(lower, marker) {
			return redactedCommandValue
		}
	}
	if query := strings.IndexByte(lower, '?'); query >= 0 && strings.Contains(lower[query+1:], "=") {
		return redactedCommandValue
	}
	return value
}

func publicRunnerCommand(command []string) []string {
	safe, _ := redact.CommandArgs(command)
	return safe
}

func publicStoredEvent(event store.StoredEvent) store.StoredEvent {
	event.Payload = publicActionPayload(event.Payload)
	return event
}

func publicStoredAction(action store.StoredAction) store.StoredAction {
	action.Action.Payload = publicActionPayload(action.Action.Payload)
	return action
}

func publicActionPayload(payload json.RawMessage) json.RawMessage {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return json.RawMessage(`{}`)
	}
	sanitized, err := json.Marshal(publicActionValue(value))
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return sanitized
}

func publicActionValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, nested := range typed {
			normalized := strings.ToLower(key)
			if normalized == "upstream" || normalized == "commandline" || normalized == "runnerorigin" || redact.SensitiveCommandKey(key) {
				continue
			}
			if normalized == "command" {
				out[key] = publicCommandValue(nested)
				continue
			}
			if normalized == "lasterror" || normalized == "detail" || normalized == "error" || normalized == "message" || normalized == "summary" {
				if diagnostic, ok := nested.(string); ok {
					out[key] = publicDiagnosticText(diagnostic)
					continue
				}
			}
			out[key] = publicActionValue(nested)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for index, nested := range typed {
			out[index] = publicActionValue(nested)
		}
		return out
	case string:
		return redact.CommandURL(typed)
	default:
		return value
	}
}

func publicTask(task store.Task) store.Task {
	task.Error = publicDiagnosticText(task.Error)
	task.Summary = publicDiagnosticText(task.Summary)
	task.Progress.Message = publicDiagnosticText(task.Progress.Message)
	for index := range task.Events {
		task.Events[index].Message = publicDiagnosticText(task.Events[index].Message)
	}
	return task
}

func publicCommandValue(value any) any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	command := make([]string, 0, len(items))
	for _, item := range items {
		argument, ok := item.(string)
		if !ok {
			continue
		}
		command = append(command, argument)
	}
	return publicRunnerCommand(command)
}
