package server

import (
	"bytes"
	"encoding/json"
	"net/url"
	"strings"

	"g0litellama/internal/store"
)

const redactedCommandValue = "[REDACTED]"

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

// publicRunnerCommand preserves useful process evidence while removing
// credentials from values that can reach renderer-facing responses.
func publicRunnerCommand(command []string) []string {
	if len(command) == 0 {
		return nil
	}
	out := append([]string(nil), command...)
	redactNext := false
	for index, argument := range out {
		if redactNext {
			out[index] = redactedCommandValue
			redactNext = false
			continue
		}
		name, value, hasValue := strings.Cut(argument, "=")
		if hasValue {
			if sensitivePublicKey(name) {
				out[index] = name + "=" + redactedCommandValue
			} else {
				out[index] = name + "=" + publicCommandArgument(value)
			}
			continue
		}
		sanitized := publicCommandArgument(argument)
		if sanitized != argument {
			out[index] = sanitized
			continue
		}
		if sensitivePublicKey(argument) {
			redactNext = true
		}
	}
	return out
}

func publicCommandArgument(value string) string {
	lower := strings.ToLower(value)
	if strings.Contains(lower, "://") {
		return redactedCommandValue
	}
	if bearer := strings.Index(lower, "bearer "); bearer >= 0 {
		return value[:bearer+len("bearer ")] + redactedCommandValue
	}
	for _, header := range []string{"proxy-authorization", "authorization", "x-api-key", "api-key", "cookie"} {
		if start := strings.Index(lower, header); start >= 0 {
			tail := value[start+len(header):]
			if separator := strings.IndexAny(tail, ":="); separator >= 0 {
				end := start + len(header) + separator + 1
				return strings.TrimSpace(value[:end]) + " " + redactedCommandValue
			}
		}
	}
	return publicCommandURL(value)
}

func publicCommandURL(value string) string {
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return value
	}
	return redactedCommandValue
}

func sensitivePublicKey(key string) bool {
	normalized := strings.ToLower(strings.TrimLeft(strings.TrimSpace(key), "-"))
	normalized = strings.NewReplacer("_", "-", ".", "-").Replace(normalized)
	switch normalized {
	case "authorization", "bearer", "cookie", "credential", "credentials", "password", "passwd", "secret", "token", "api-key", "apikey", "access-key", "secret-key", "client-secret", "huggingface-token", "hugging-face-token", "hf-token", "huggingfacetoken":
		return true
	}
	for _, suffix := range []string{"-password", "-passwd", "-secret", "-token", "-api-key", "-access-key", "-secret-key"} {
		if strings.HasSuffix(normalized, suffix) {
			return true
		}
	}
	for _, suffix := range []string{"password", "passwd", "secret", "token", "apikey", "accesskey", "secretkey"} {
		if strings.HasSuffix(normalized, suffix) {
			return true
		}
	}
	return false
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
			if normalized == "upstream" || normalized == "commandline" || sensitivePublicKey(key) {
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
		return publicCommandURL(typed)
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
