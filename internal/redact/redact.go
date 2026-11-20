package redact

import (
	"encoding/base64"
	"net/url"
	"os"
	"strings"
)

// EnvironmentSecrets collects credentials a helper might echo in its output.
func EnvironmentSecrets(env []string) []string {
	var secrets []string
	for _, entry := range env {
		name, value, _ := strings.Cut(entry, "=")
		name = strings.ToUpper(name)
		for _, suffix := range []string{"TOKEN", "PASSWORD", "API_KEY", "SECRET", "SECRET_KEY", "PRIVATE_KEY", "ACCESS_KEY", "ACCESS_KEY_ID"} {
			if name == suffix || strings.HasSuffix(name, "_"+suffix) {
				secrets = append(secrets, value)
				if strings.Contains(value, "\n") {
					secrets = append(secrets, strings.Split(value, "\n")...)
				}
				break
			}
		}
		if !strings.Contains(value, "://") {
			continue
		}
		for _, field := range strings.Fields(value) {
			scheme := strings.Index(field, "://")
			if scheme < 0 {
				continue
			}
			authority := field[scheme+3:]
			if end := strings.IndexAny(authority, "/?#"); end >= 0 {
				authority = authority[:end]
			}
			if at := strings.LastIndexByte(authority, '@'); at > 0 {
				rawUserInfo := authority[:at]
				user, password, _ := strings.Cut(rawUserInfo, ":")
				secrets = append(secrets, rawUserInfo, user, password)
			}
			// uv accepts an index name before the URL, for example private=https://….
			if prefix := strings.LastIndexByte(field[:scheme], '='); prefix >= 0 {
				field = field[prefix+1:]
			}
			u, err := url.Parse(field)
			if err == nil && u.User != nil {
				password, _ := u.User.Password()
				secrets = append(secrets, u.User.String(), u.User.Username(), password)
			}
		}
	}
	return secrets
}

const (
	redaction            = "[redacted]"
	minHighEntropyLength = 32
)

func FromEnv(text string) string {
	return Secrets(
		text,
		os.Getenv("HF_TOKEN"),
		os.Getenv("HUGGING_FACE_HUB_TOKEN"),
	)
}

func Secrets(text string, secrets ...string) string {
	for _, secret := range secrets {
		secret = strings.TrimSpace(secret)
		if secret == "" {
			continue
		}
		text = strings.ReplaceAll(text, secret, redaction)
		// HTTP basic authentication sends base64("<user>:<password>"), so a
		// share token must be redacted in that form too.
		if encoded := base64.StdEncoding.EncodeToString([]byte(secret + ":")); encoded != secret {
			text = strings.ReplaceAll(text, encoded, redaction)
		}
	}

	return redactHighEntropy(text)
}

// redactHighEntropy removes long tokens that mix lower case, upper case, and
// digits. Single-class runs such as hex digests, words, and paths stay intact.
func redactHighEntropy(text string) string {
	var builder strings.Builder
	builder.Grow(len(text))
	start := -1
	for index := 0; index <= len(text); index++ {
		if index < len(text) && isTokenByte(text[index]) {
			if start < 0 {
				start = index
			}
			continue
		}
		if start >= 0 {
			token := text[start:index]
			if isHighEntropyToken(token) {
				builder.WriteString(redaction)
			} else {
				builder.WriteString(token)
			}
			start = -1
		}
		if index < len(text) {
			builder.WriteByte(text[index])
		}
	}
	return builder.String()
}

func isTokenByte(value byte) bool {
	switch {
	case value >= 'a' && value <= 'z', value >= 'A' && value <= 'Z', value >= '0' && value <= '9':
		return true
	case value == '+', value == '=', value == '-', value == '_':
		return true
	default:
		return false
	}
}

func isHighEntropyToken(token string) bool {
	if len(token) < minHighEntropyLength {
		return false
	}
	var lower, upper, digit bool
	for index := 0; index < len(token); index++ {
		value := token[index]
		switch {
		case value >= 'a' && value <= 'z':
			lower = true
		case value >= 'A' && value <= 'Z':
			upper = true
		case value >= '0' && value <= '9':
			digit = true
		}
	}
	return lower && upper && digit
}
