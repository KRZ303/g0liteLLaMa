package redact

import (
	"strings"
	"testing"
)

func TestSecretsRedactsFocusedCases(t *testing.T) {
	got := Secrets("alpha token token alphabeta", "", " token ", "alpha", "alphabeta")
	if strings.Contains(got, "token") || strings.Contains(got, "alpha") {
		t.Fatalf("redacted text leaked secret: %q", got)
	}
	if got != "[redacted] [redacted] [redacted] [redacted]beta" {
		t.Fatalf("redacted text = %q", got)
	}
}

func TestFromEnvRedactsConfiguredSecrets(t *testing.T) {
	t.Setenv("HF_TOKEN", "hf-secret")
	t.Setenv("HUGGING_FACE_HUB_TOKEN", "hub-secret")

	got := FromEnv("hf-secret and hub-secret")
	if strings.Contains(got, "hf-secret") || strings.Contains(got, "hub-secret") {
		t.Fatalf("redacted env text leaked secret: %q", got)
	}
}
