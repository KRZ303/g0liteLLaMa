package tui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	tea "charm.land/bubbletea/v2"
	"g0litellama/tui/apidata"
)

const maxChatResponseBodyBytes = 1 << 20

func (m Model) chatCompletionCmd(ctx context.Context, sessionID string, requestID uint64, history []chatMessage, prompt string, runner apidata.RunnerSnapshot) tea.Cmd {
	endpoint := m.chatEndpoint
	var endpointErr error
	if strings.TrimSpace(m.chatWorkspace.state.runnerID) != "" && runner.ID == m.chatWorkspace.state.runnerID {
		endpoint, endpointErr = targetedRunnerEndpoint(m.chatEndpoint, runner.ID, "/chat/completions")
	}
	modelID := fallback(runner.ModelID, runner.ID)
	systemPrompt := strings.TrimSpace(m.chatWorkspace.state.systemField.Value())
	stream := m.chatWorkspace.state.stream
	thinking := m.chatWorkspace.state.thinking
	templateThinkingControl := llamaCppChatTemplateThinkingControl(runner)
	settings := m.chatGenerationSettings()

	return func() tea.Msg {
		if endpointErr != nil {
			return chatCompletionMsg{sessionID: sessionID, requestID: requestID, prompt: prompt, err: endpointErr}
		}
		if stream {
			chunks := make(chan chatStreamChunkMsg, 16)
			go streamChatCompletion(ctx, sessionID, requestID, endpoint, modelID, systemPrompt, history, prompt, thinking, templateThinkingControl, settings, chunks)
			return chatStreamStartMsg{sessionID: sessionID, requestID: requestID, chunks: chunks}
		}
		response, err := postChatCompletion(ctx, endpoint, modelID, systemPrompt, history, prompt, thinking, templateThinkingControl, settings)
		return chatCompletionMsg{
			sessionID: sessionID,
			requestID: requestID,
			prompt:    prompt,
			response:  response,
			err:       err,
		}
	}
}

func targetedRunnerEndpoint(base, runnerID, suffix string) (string, error) {
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("invalid native chat endpoint")
	}
	prefix := "/g0litellama/v1/runners/"
	parsed.Path = prefix + runnerID + suffix
	parsed.RawPath = prefix + url.PathEscape(runnerID) + suffix
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func llamaCppChatTemplateThinkingControl(runner apidata.RunnerSnapshot) bool {
	return strings.EqualFold(runner.Runtime, "llamacpp")
}

func waitForChatStreamChunk(sessionID string, requestID uint64, chunks <-chan chatStreamChunkMsg) tea.Cmd {
	return func() tea.Msg {
		chunk, ok := <-chunks
		if !ok {
			return chatStreamChunkMsg{sessionID: sessionID, requestID: requestID, done: true}
		}
		chunk.sessionID = fallback(chunk.sessionID, sessionID)
		if chunk.requestID == 0 {
			chunk.requestID = requestID
		}
		chunk.chunks = chunks
		return chunk
	}
}

type chatCompletionResponse struct {
	Choices []struct {
		Message chatAPIItem `json:"message"`
	} `json:"choices"`
}

type chatStreamResponse struct {
	Choices []struct {
		Delta chatAPIItem `json:"delta"`
	} `json:"choices"`
}

func streamChatCompletion(
	ctx context.Context,
	sessionID string,
	requestID uint64,
	endpoint string,
	modelID string,
	systemPrompt string,
	history []chatMessage,
	prompt string,
	thinking bool,
	templateThinkingControl bool,
	settings chatGenerationSettings,
	chunks chan<- chatStreamChunkMsg,
) {
	defer close(chunks)
	payload := buildChatCompletionRequest(modelID, systemPrompt, history, prompt, true, thinking, templateThinkingControl, settings)
	body, err := json.Marshal(payload)
	if err != nil {
		chunks <- chatStreamChunkMsg{sessionID: sessionID, requestID: requestID, err: fmt.Errorf("encode chat request: %w", err)}
		return
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		chunks <- chatStreamChunkMsg{sessionID: sessionID, requestID: requestID, err: fmt.Errorf("create chat request: %w", err)}
		return
	}
	request.Header.Set("content-type", "application/json")

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		chunks <- chatStreamChunkMsg{sessionID: sessionID, requestID: requestID, err: fmt.Errorf("send chat request: %w", err)}
		return
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		responseBody, readErr := readChatResponseBody(response.Body)
		if readErr != nil {
			chunks <- chatStreamChunkMsg{sessionID: sessionID, requestID: requestID, err: fmt.Errorf("read chat response: %w", readErr)}
			return
		}
		chunks <- chatStreamChunkMsg{sessionID: sessionID, requestID: requestID, err: fmt.Errorf("chat response %d: %s", response.StatusCode, strings.TrimSpace(string(responseBody)))}
		return
	}

	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			chunks <- chatStreamChunkMsg{sessionID: sessionID, requestID: requestID, done: true}
			return
		}
		var decoded chatStreamResponse
		if err := json.Unmarshal([]byte(data), &decoded); err != nil {
			chunks <- chatStreamChunkMsg{sessionID: sessionID, requestID: requestID, err: fmt.Errorf("decode chat stream: %w", err)}
			return
		}
		for _, choice := range decoded.Choices {
			if thinking := choice.Delta.thinkingText(); thinking != "" {
				chunks <- chatStreamChunkMsg{sessionID: sessionID, requestID: requestID, thinking: thinking}
			}
			if choice.Delta.Content != "" {
				chunks <- chatStreamChunkMsg{sessionID: sessionID, requestID: requestID, content: choice.Delta.Content}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		chunks <- chatStreamChunkMsg{sessionID: sessionID, requestID: requestID, err: fmt.Errorf("read chat stream: %w", err)}
		return
	}
	chunks <- chatStreamChunkMsg{sessionID: sessionID, requestID: requestID, err: io.ErrUnexpectedEOF, interrupted: true}
}

func postChatCompletion(
	ctx context.Context,
	endpoint string,
	modelID string,
	systemPrompt string,
	history []chatMessage,
	prompt string,
	thinking bool,
	templateThinkingControl bool,
	settings chatGenerationSettings,
) (string, error) {
	payload := buildChatCompletionRequest(modelID, systemPrompt, history, prompt, false, thinking, templateThinkingControl, settings)
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode chat request: %w", err)
	}

	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		endpoint,
		bytes.NewReader(body),
	)
	if err != nil {
		return "", fmt.Errorf("create chat request: %w", err)
	}
	request.Header.Set("content-type", "application/json")

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("send chat request: %w", err)
	}
	defer response.Body.Close()

	responseBody, err := readChatResponseBody(response.Body)
	if err != nil {
		return "", fmt.Errorf("read chat response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("chat response %d: %s", response.StatusCode, strings.TrimSpace(string(responseBody)))
	}

	var decoded chatCompletionResponse
	if err := json.Unmarshal(responseBody, &decoded); err != nil {
		return "", fmt.Errorf("decode chat response: %w", err)
	}
	if len(decoded.Choices) == 0 {
		return "", fmt.Errorf("chat response had no choices")
	}
	content := strings.TrimSpace(decoded.Choices[0].Message.Content)
	if content == "" {
		return "", fmt.Errorf("chat response was empty")
	}
	return content, nil
}

func readChatResponseBody(body io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, maxChatResponseBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxChatResponseBodyBytes {
		return nil, fmt.Errorf("chat response body too large (max %d bytes)", maxChatResponseBodyBytes)
	}
	return data, nil
}
