package redact

import (
	"reflect"
	"strings"
	"testing"
)

func TestCommandArgsRedactURLsAndHeadersBeforeAssignments(t *testing.T) {
	command := []string{
		"https://fixture-user:fixture-password@example.invalid/path?token=fixture-query",
		"Authorization: Digest nonce=fixture-digest",
		"--endpoint=https://example.invalid/path?token=fixture-query",
		"--api-key=fixture-api-key",
		"--model",
		"/safe/model.gguf",
	}
	safe, secrets := CommandArgs(command)
	want := []string{
		CommandValue,
		"Authorization: " + CommandValue,
		"--endpoint=" + CommandValue,
		"--api-key=" + CommandValue,
		"--model",
		"/safe/model.gguf",
	}
	if !reflect.DeepEqual(safe, want) || len(secrets) != 4 || secrets[1] != "Digest nonce=fixture-digest" {
		t.Fatalf("unexpected sanitized arguments: %q", safe)
	}
}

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

func TestSecretsRedactsLongMixedClassTokens(t *testing.T) {
	const token = "A1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q7r8"
	got := Secrets("Authorization: Bearer "+token, "missing")
	if strings.Contains(got, token) || !strings.Contains(got, "[redacted]") {
		t.Fatalf("high entropy token leaked: %q", got)
	}
}

func TestSecretsLeavesProsePathsAndDigestsIntact(t *testing.T) {
	const digest = "181938105e0eefd105961417e8da75903eacda102c4fce9ce90f50b97139a63c"
	const path = "/Users/example/Dev/g0liteLLaMa/internal/runtimeinstaller/installer.go"
	const prose = "The runtime installer retried the command before clearing evidence."
	got := Secrets(digest+" "+path+" "+prose, "missing")
	for _, want := range []string{digest, path, prose} {
		if !strings.Contains(got, want) {
			t.Fatalf("redaction changed ordinary text: %q", got)
		}
	}
}

func TestSecretsRedactsBasicAuthEncodedSecret(t *testing.T) {
	const token = "share-token"
	const encoded = "c2hhcmUtdG9rZW46"
	if got := Secrets("Basic "+encoded, token); strings.Contains(got, encoded) {
		t.Fatalf("base64 basic credential leaked: %q", got)
	}
}

func TestSecretsLeavesShortTokensIntact(t *testing.T) {
	const token = "Ab1Cd2Ef3Gh4Ij5K"
	if got := Secrets(token, "missing"); got != token {
		t.Fatalf("short token = %q, want unchanged", got)
	}
}
