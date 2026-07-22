package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type MultimodalAttachmentRequest struct {
	Name       string `json:"name"`
	MimeType   string `json:"mimeType,omitempty"`
	DataBase64 string `json:"dataBase64"`
}

type MultimodalGenerateRequest struct {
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

	response, err := s.runMultimodalGenerate(r.Context(), request)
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
	ctx context.Context,
	request MultimodalGenerateRequest,
) (MultimodalRunResponse, error) {
	if s.multimodalRunner == nil {
		return MultimodalRunResponse{}, multimodalHTTPError{
			status:  http.StatusServiceUnavailable,
			message: "multimodal runner is not configured",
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

	response, err := s.multimodalRunner(ctx, MultimodalRunRequest{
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

func multimodalErrorResponse(err error) (int, string) {
	var responseError multimodalHTTPError
	if errors.As(err, &responseError) {
		return responseError.status, responseError.message
	}

	return http.StatusInternalServerError, "run multimodal prompt"
}

func writeMultimodalAttachments(
	dir string,
	attachments []MultimodalAttachmentRequest,
) ([]string, error) {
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
