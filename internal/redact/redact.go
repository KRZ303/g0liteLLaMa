package redact

import (
	"encoding/base64"
	"os"
	"strings"
)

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
