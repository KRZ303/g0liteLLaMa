package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"g0litellama/internal/control"
)

type MultimodalAttachmentRequest struct {
	Name       string `json:"name"`
	MimeType   string `json:"mimeType,omitempty"`
	DataBase64 string `json:"dataBase64"`
}

type MultimodalGenerateRequest struct {
	RunnerID                        string                        `json:"runnerId"`
	Prompt                          string                        `json:"prompt"`
	ModelID                         string                        `json:"modelId,omitempty"`
	Backend                         string                        `json:"backend,omitempty"`
	VisionBackend                   string                        `json:"visionBackend,omitempty"`
	AudioBackend                    string                        `json:"audioBackend,omitempty"`
	MaxNumTokens                    int                           `json:"maxNumTokens,omitempty"`
	TopK                            int                           `json:"topK,omitempty"`
	TopP                            *float64                      `json:"topP,omitempty"`
	Temperature                     *float64                      `json:"temperature,omitempty"`
	Seed                            int64                         `json:"seed,omitempty"`
	Preset                          string                        `json:"preset,omitempty"`
	NoTemplate                      bool                          `json:"noTemplate,omitempty"`
	FilterChannelContentFromKVCache bool                          `json:"filterChannelContentFromKvCache,omitempty"`
	EnableSpeculativeDecoding       string                        `json:"enableSpeculativeDecoding,omitempty"`
	Cache                           string                        `json:"cache,omitempty"`
	Verbose                         bool                          `json:"verbose,omitempty"`
	FromHuggingFaceRepo             string                        `json:"fromHuggingFaceRepo,omitempty"`
	HuggingFaceToken                string                        `json:"huggingfaceToken,omitempty"`
	Attachments                     []MultimodalAttachmentRequest `json:"attachments"`
}

type MultimodalRunRequest struct {
	Prompt                          string
	ModelID                         string
	Backend                         string
	VisionBackend                   string
	AudioBackend                    string
	MaxNumTokens                    int
	TopK                            int
	TopP                            *float64
	Temperature                     *float64
	Seed                            int64
	Preset                          string
	NoTemplate                      bool
	FilterChannelContentFromKVCache bool
	EnableSpeculativeDecoding       string
	Cache                           string
	Verbose                         bool
	FromHuggingFaceRepo             string
	HuggingFaceToken                string
	AttachmentPaths                 []string
}

type MultimodalRunResponse struct {
	Text   string `json:"text"`
	Detail string `json:"detail,omitempty"`
}

type MultimodalRunner func(
	context.Context,
	MultimodalRunRequest,
) (MultimodalRunResponse, error)

type multimodalHTTPError struct {
	status  int
	message string
}

func (e multimodalHTTPError) Error() string {
	return e.message
}

func (s *Server) handleMultimodal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		WriteActionAPIError(w, ErrActionMethodNotAllowed)
		return
	}

	var request MultimodalGenerateRequest
	body := http.MaxBytesReader(w, r.Body, maxMultimodalRequestBytes)
	if err := json.NewDecoder(body).Decode(&request); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			WriteActionAPIError(w, actionAPIError(http.StatusRequestEntityTooLarge, "request body too large"))
			return
		}
		WriteActionAPIError(w, actionAPIError(http.StatusBadRequest, "decode multimodal request"))
		return
	}

	response, err := s.runMultimodalGenerate(r, request)
	if err != nil {
		status, message := multimodalErrorResponse(err)
		WriteActionAPIError(w, actionAPIError(status, message))
		return
	}

	w.Header().Set("content-type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		WriteActionAPIError(w, actionAPIError(http.StatusInternalServerError, "encode multimodal response"))
	}
}

func (s *Server) runMultimodalGenerate(
	httpRequest *http.Request,
	request MultimodalGenerateRequest,
) (MultimodalRunResponse, error) {
	if len(request.Attachments) > maxMultimodalAttachments {
		return MultimodalRunResponse{}, multimodalHTTPError{
			status:  http.StatusBadRequest,
			message: fmt.Sprintf("too many attachments: at most %d are supported", maxMultimodalAttachments),
		}
	}
	runnerID := strings.TrimSpace(request.RunnerID)
	if runnerID != "" {
		if s.runnerController == nil {
			if s.multimodalRunner == nil {
				return MultimodalRunResponse{}, multimodalHTTPError{
					status:  http.StatusServiceUnavailable,
					message: "runner controller is not configured",
				}
			}
		} else {
			runner, err := s.resolveRunnerInference(httpRequest, s.runnerController.Snapshot(), runnerID, control.RunnerInferenceChat)
			if err != nil {
				if !errors.Is(err, control.ErrRunnerNotFound) || s.multimodalRunner == nil {
					status := http.StatusServiceUnavailable
					switch {
					case errors.Is(err, control.ErrRunnerNotFound):
						status = http.StatusNotFound
					case errors.Is(err, control.ErrRunnerExternal), errors.Is(err, control.ErrRunnerIncompatible), errors.Is(err, errRunnerSelfRoute):
						status = http.StatusConflict
					}
					return MultimodalRunResponse{}, multimodalHTTPError{status: status, message: err.Error()}
				}
			} else {
				if !strings.EqualFold(runner.Runtime, "litert") {
					return MultimodalRunResponse{}, multimodalHTTPError{status: http.StatusConflict, message: "runner is not a LiteRT main runner"}
				}
				return runSelectedLiteRTMultimodal(httpRequest.Context(), runner, request)
			}
		}
	}
	if s.multimodalRunner == nil {
		return MultimodalRunResponse{}, multimodalHTTPError{
			status:  http.StatusBadRequest,
			message: "runnerId is required when no legacy multimodal runner is configured",
		}
	}
	if strings.TrimSpace(request.Prompt) == "" {
		return MultimodalRunResponse{}, multimodalHTTPError{
			status:  http.StatusBadRequest,
			message: "prompt is required",
		}
	}

	attachmentDir, err := os.MkdirTemp("", "g0litellama-attachments-*")
	if err != nil {
		return MultimodalRunResponse{}, multimodalHTTPError{
			status:  http.StatusInternalServerError,
			message: "create attachment workspace",
		}
	}
	defer os.RemoveAll(attachmentDir)

	attachmentPaths, err := writeMultimodalAttachments(
		attachmentDir,
		request.Attachments,
	)
	if err != nil {
		return MultimodalRunResponse{}, multimodalHTTPError{
			status:  http.StatusBadRequest,
			message: err.Error(),
		}
	}

	response, err := s.multimodalRunner(httpRequest.Context(), MultimodalRunRequest{
		Prompt:                          request.Prompt,
		ModelID:                         request.ModelID,
		Backend:                         request.Backend,
		VisionBackend:                   request.VisionBackend,
		AudioBackend:                    request.AudioBackend,
		MaxNumTokens:                    request.MaxNumTokens,
		TopK:                            request.TopK,
		TopP:                            request.TopP,
		Temperature:                     request.Temperature,
		Seed:                            request.Seed,
		Preset:                          request.Preset,
		NoTemplate:                      request.NoTemplate,
		FilterChannelContentFromKVCache: request.FilterChannelContentFromKVCache,
		EnableSpeculativeDecoding:       request.EnableSpeculativeDecoding,
		Cache:                           request.Cache,
		Verbose:                         request.Verbose,
		FromHuggingFaceRepo:             request.FromHuggingFaceRepo,
		HuggingFaceToken:                request.HuggingFaceToken,
		AttachmentPaths:                 attachmentPaths,
	})
	if err != nil {
		return MultimodalRunResponse{}, multimodalHTTPError{
			status:  http.StatusBadGateway,
			message: "run multimodal prompt",
		}
	}

	return response, nil
}

func runSelectedLiteRTMultimodal(ctx context.Context, runner control.RunnerSnapshot, request MultimodalGenerateRequest) (MultimodalRunResponse, error) {
	if strings.TrimSpace(request.Prompt) == "" {
		return MultimodalRunResponse{}, multimodalHTTPError{status: http.StatusBadRequest, message: "prompt is required"}
	}
	content := []map[string]any{{"type": "text", "text": request.Prompt}}
	for index, attachment := range request.Attachments {
		decoded, err := decodeAttachmentData(attachment.DataBase64)
		if err != nil {
			return MultimodalRunResponse{}, multimodalHTTPError{status: http.StatusBadRequest, message: fmt.Sprintf("decode attachment %d: %v", index+1, err)}
		}
		if len(decoded) > maxMultimodalAttachmentBytes {
			return MultimodalRunResponse{}, multimodalHTTPError{status: http.StatusBadRequest, message: fmt.Sprintf("attachment %d is too large", index+1)}
		}
		mimeType := strings.TrimSpace(attachment.MimeType)
		if mimeType == "" {
			mimeType = mime.TypeByExtension(filepath.Ext(attachment.Name))
		}
		if strings.HasPrefix(mimeType, "audio/") {
			content = append(content, map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": base64.StdEncoding.EncodeToString(decoded), "format": strings.TrimPrefix(mimeType, "audio/")}})
			continue
		}
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		content = append(content, map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(decoded)}})
	}
	model := strings.TrimSpace(runner.ModelID)
	if model == "" {
		model = runner.ID
	}
	body := map[string]any{
		"model":    model,
		"messages": []map[string]any{{"role": "user", "content": content}},
		"stream":   false,
	}
	if request.MaxNumTokens > 0 {
		body["max_completion_tokens"] = request.MaxNumTokens
	}
	if request.TopK > 0 {
		body["top_k"] = request.TopK
	}
	if request.TopP != nil {
		body["top_p"] = request.TopP
	}
	if request.Temperature != nil {
		body["temperature"] = request.Temperature
	}
	if request.Seed != 0 {
		body["seed"] = request.Seed
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return MultimodalRunResponse{}, multimodalHTTPError{status: http.StatusInternalServerError, message: "encode multimodal request"}
	}
	target, err := rerankTargetURL(runner.Upstream)
	if err != nil {
		return MultimodalRunResponse{}, multimodalHTTPError{status: http.StatusServiceUnavailable, message: "runner upstream is invalid"}
	}
	upstreamRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(encoded))
	if err != nil {
		return MultimodalRunResponse{}, multimodalHTTPError{status: http.StatusBadGateway, message: "run multimodal prompt"}
	}
	upstreamRequest.Header.Set("Content-Type", "application/json")
	response, err := runnerInferenceHTTPClient.Do(upstreamRequest)
	if err != nil {
		return MultimodalRunResponse{}, multimodalHTTPError{status: http.StatusBadGateway, message: "run multimodal prompt"}
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, maxRerankUpstreamResponseBytes+1))
	if err != nil || len(responseBody) > maxRerankUpstreamResponseBytes || response.StatusCode < 200 || response.StatusCode >= 300 {
		return MultimodalRunResponse{}, multimodalHTTPError{status: http.StatusBadGateway, message: "run multimodal prompt"}
	}
	var completion chatRerankResponse
	if json.Unmarshal(responseBody, &completion) != nil || len(completion.Choices) == 0 {
		return MultimodalRunResponse{}, multimodalHTTPError{status: http.StatusBadGateway, message: "decode multimodal response"}
	}
	return MultimodalRunResponse{Text: completion.Choices[0].Message.Content}, nil
}

func multimodalErrorResponse(err error) (int, string) {
	var responseError multimodalHTTPError
	if errors.As(err, &responseError) {
		return responseError.status, responseError.message
	}

	return http.StatusInternalServerError, "run multimodal prompt"
}

const maxMultimodalAttachments = 16

func writeMultimodalAttachments(
	dir string,
	attachments []MultimodalAttachmentRequest,
) ([]string, error) {
	if len(attachments) > maxMultimodalAttachments {
		return nil, fmt.Errorf("too many attachments: at most %d are supported", maxMultimodalAttachments)
	}
	paths := make([]string, 0, len(attachments))
	for index, attachment := range attachments {
		decoded, err := decodeAttachmentData(attachment.DataBase64)
		if err != nil {
			return nil, fmt.Errorf("decode attachment %d: %w", index+1, err)
		}
		if len(decoded) > maxMultimodalAttachmentBytes {
			return nil, fmt.Errorf("attachment %d is too large", index+1)
		}

		path := filepath.Join(
			dir,
			fmt.Sprintf("%02d-%s", index+1, safeAttachmentName(attachment.Name)),
		)
		if err := os.WriteFile(path, decoded, 0o600); err != nil {
			return nil, fmt.Errorf("write attachment %d: %w", index+1, err)
		}

		paths = append(paths, path)
	}

	return paths, nil
}

func decodeAttachmentData(value string) ([]byte, error) {
	payload := value
	if comma := strings.Index(payload, ","); comma >= 0 {
		prefix := payload[:comma]
		if strings.HasPrefix(prefix, "data:") {
			payload = payload[comma+1:]
		}
	}

	decoded, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return nil, err
	}

	return decoded, nil
}

func safeAttachmentName(name string) string {
	normalized := strings.ReplaceAll(name, "\\", "/")
	base := filepath.Base(normalized)
	if base == "." || base == "/" || base == "" {
		return "attachment.bin"
	}

	return base
}
