package tui

import (
	"encoding/json"
	"testing"
)

func TestBuildChatCompletionRequestUsesLiteRT015Fields(t *testing.T) {
	temperature, topP := 0.2, 0.8
	topK, seed, maxTokens := 15, 7, 256
	payload := buildChatCompletionRequest("gemma", "", nil, "hello", false, true, "litert", chatGenerationSettings{
		Temperature:     &temperature,
		TopP:            &topP,
		TopK:            &topK,
		Seed:            &seed,
		MaxTokens:       &maxTokens,
		ReasoningEffort: "minimal",
	})
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got["reasoning_effort"] != "minimal" || got["max_completion_tokens"] != float64(256) || got["top_k"] != float64(15) || got["seed"] != float64(7) {
		t.Fatalf("LiteRT request = %s", body)
	}
	for _, field := range []string{"thinking", "max_tokens", "chat_template_kwargs"} {
		if _, ok := got[field]; ok {
			t.Fatalf("LiteRT request retained %q: %s", field, body)
		}
	}
}

func TestBuildChatCompletionRequestPreservesLlamaCPPFields(t *testing.T) {
	maxTokens := 256
	payload := buildChatCompletionRequest("qwen", "", nil, "hello", false, true, "llamacpp", chatGenerationSettings{MaxTokens: &maxTokens})
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got["thinking"] != true || got["max_tokens"] != float64(256) {
		t.Fatalf("llama.cpp request = %s", body)
	}
	if _, ok := got["chat_template_kwargs"]; !ok {
		t.Fatalf("llama.cpp request omitted chat_template_kwargs: %s", body)
	}
	for _, field := range []string{"reasoning_effort", "max_completion_tokens"} {
		if _, ok := got[field]; ok {
			t.Fatalf("llama.cpp request added %q: %s", field, body)
		}
	}
}
