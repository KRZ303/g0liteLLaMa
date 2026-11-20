package redact

import (
	"net/url"
	"strings"
)

const CommandValue = "[REDACTED]"

// CommandArgs returns sanitized arguments and credential values to mask in output.
func CommandArgs(command []string) ([]string, []string) {
	if len(command) == 0 {
		return nil, nil
	}
	out := append([]string(nil), command...)
	var secrets []string
	redactNext := false
	for index, argument := range out {
		name, value, hasValue := strings.Cut(argument, "=")
		key := !strings.ContainsAny(name, " \t\r\n:/?")
		credentialOption := key && strings.HasPrefix(name, "-") && SensitiveCommandKey(name)
		if redactNext && !credentialOption {
			out[index] = CommandValue
			secrets = append(secrets, argument)
			redactNext = false
			continue
		}
		redactNext = false
		if hasValue && key {
			if SensitiveCommandKey(name) {
				out[index] = name + "=" + CommandValue
				secrets = append(secrets, value)
			} else {
				sanitized := commandArgument(value)
				out[index] = name + "=" + sanitized
				if sanitized != value {
					secrets = append(secrets, hiddenArgumentValue(value, sanitized))
				}
			}
			continue
		}
		sanitized := commandArgument(argument)
		if sanitized != argument {
			out[index] = sanitized
			secrets = append(secrets, hiddenArgumentValue(argument, sanitized))
			continue
		}
		if SensitiveCommandKey(argument) {
			redactNext = true
		}
	}
	return out, secrets
}

func hiddenArgumentValue(original, sanitized string) string {
	prefix, _, _ := strings.Cut(sanitized, CommandValue)
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(original), strings.TrimSpace(prefix)))
}

func commandArgument(value string) string {
	lower := strings.ToLower(value)
	if strings.Contains(lower, "://") {
		return CommandValue
	}
	if bearer := strings.Index(lower, "bearer "); bearer >= 0 {
		return value[:bearer+len("bearer ")] + CommandValue
	}
	for _, header := range []string{"proxy-authorization", "authorization", "x-api-key", "api-key", "cookie"} {
		if start := strings.Index(lower, header); start >= 0 {
			tail := value[start+len(header):]
			if separator := strings.IndexAny(tail, ":="); separator >= 0 {
				end := start + len(header) + separator + 1
				return strings.TrimSpace(value[:end]) + " " + CommandValue
			}
		}
	}
	return CommandURL(value)
}

func CommandURL(value string) string {
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return value
	}
	return CommandValue
}

func SensitiveCommandKey(key string) bool {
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
