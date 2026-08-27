package tui

import (
	"math"
	"strconv"
	"strings"
)

type chatCompletionRequest struct {
	Model               string              `json:"model"`
	Messages            []chatAPIItem       `json:"messages"`
	Stream              bool                `json:"stream"`
	Thinking            *bool               `json:"thinking,omitempty"`
	ReasoningEffort     string              `json:"reasoning_effort,omitempty"`
	ChatTemplateKwargs  *chatTemplateKwargs `json:"chat_template_kwargs,omitempty"`
	Temperature         *float64            `json:"temperature,omitempty"`
	TopP                *float64            `json:"top_p,omitempty"`
	TopK                *int                `json:"top_k,omitempty"`
	Seed                *int                `json:"seed,omitempty"`
	MaxTokens           *int                `json:"max_tokens,omitempty"`
	MaxCompletionTokens *int                `json:"max_completion_tokens,omitempty"`
}

type chatTemplateKwargs struct {
	EnableThinking bool `json:"enable_thinking"`
}

type chatGenerationSettings struct {
	Temperature     *float64
	TopP            *float64
	TopK            *int
	Seed            *int
	MaxTokens       *int
	ReasoningEffort string
}

type chatAPIItem struct {
	Role             string `json:"role"`
	Content          string `json:"content"`
	Reasoning        string `json:"reasoning,omitempty"`
	ReasoningContent string `json:"reasoning_content,omitempty"`
	Thinking         string `json:"thinking,omitempty"`
}

func (item chatAPIItem) thinkingText() string {
	return item.ReasoningContent + item.Reasoning + item.Thinking
}

func buildChatCompletionRequest(
	modelID string,
	systemPrompt string,
	history []chatMessage,
	prompt string,
	stream bool,
	thinking bool,
	runtime string,
	settings chatGenerationSettings,
) chatCompletionRequest {
	payload := chatCompletionRequest{
		Model:       modelID,
		Messages:    chatCompletionMessages(systemPrompt, history, prompt),
		Stream:      stream,
		Temperature: settings.Temperature,
		TopP:        settings.TopP,
		TopK:        settings.TopK,
		Seed:        settings.Seed,
	}
	if strings.EqualFold(runtime, "litert") {
		payload.ReasoningEffort = chatReasoningEffort(settings.ReasoningEffort, thinking)
		payload.MaxCompletionTokens = settings.MaxTokens
		return payload
	}
	payload.Thinking = &thinking
	payload.MaxTokens = settings.MaxTokens
	if strings.EqualFold(runtime, "llamacpp") {
		payload.ChatTemplateKwargs = &chatTemplateKwargs{EnableThinking: thinking}
	}
	return payload
}

func chatReasoningEffort(value string, thinking bool) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "none", "minimal", "low", "medium", "high", "xhigh":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		if thinking {
			return "high"
		}
		return "none"
	}
}

func (m Model) chatGenerationSettings() chatGenerationSettings {
	return chatGenerationSettings{
		Temperature:     optionalFloatSetting(m.chatWorkspace.state.temperature),
		TopP:            optionalFloatSetting(m.chatWorkspace.state.topP),
		TopK:            optionalIntSetting(m.chatWorkspace.state.topK),
		Seed:            optionalNonNegativeIntSetting(m.chatWorkspace.state.seed),
		MaxTokens:       optionalIntSetting(m.chatWorkspace.state.maxTokens),
		ReasoningEffort: m.chatWorkspace.state.reasoningEffort,
	}
}

func optionalFloatSetting(value string) *float64 {
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "default") {
		return nil
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return nil
	}
	return &parsed
}

func optionalIntSetting(value string) *int {
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "default") {
		return nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return nil
	}
	return &parsed
}

func optionalNonNegativeIntSetting(value string) *int {
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "default") {
		return nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 0 {
		return nil
	}
	return &parsed
}

func chatReasoningEffortValue(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "none", "minimal", "low", "medium", "high", "xhigh":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return ""
	}
}

func chatCompletionMessages(systemPrompt string, history []chatMessage, prompt string) []chatAPIItem {
	messages := []chatAPIItem{}
	if strings.TrimSpace(systemPrompt) != "" {
		messages = append(messages, chatAPIItem{
			Role:    "system",
			Content: strings.TrimSpace(systemPrompt),
		})
	}
	hadChatMessage := false
	for _, message := range history {
		role := strings.TrimSpace(message.role)
		if role != "user" && role != "assistant" {
			continue
		}
		if role == "assistant" && message.status != "" && message.status != "final" {
			continue
		}
		content := strings.TrimSpace(message.content)
		if content == "" {
			continue
		}
		messages = append(messages, chatAPIItem{Role: role, Content: content})
		hadChatMessage = true
	}
	if !hadChatMessage && strings.TrimSpace(prompt) != "" {
		messages = append(messages, chatAPIItem{Role: "user", Content: strings.TrimSpace(prompt)})
	}
	return messages
}
