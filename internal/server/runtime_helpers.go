package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"g0litellama/internal/litert"
	"g0litellama/internal/platform"
)

type LiteRTMultimodalConfig struct {
	RuntimeExe       string
	ModelFile        string
	ModelID          string
	HuggingFaceToken string
	ImportModel      bool
}

func RunLiteRTMultimodal(
	ctx context.Context,
	config LiteRTMultimodalConfig,
	request MultimodalRunRequest,
) (MultimodalRunResponse, error) {
	exe, err := findRuntimeExecutable(config.RuntimeExe)
	if err != nil {
		return MultimodalRunResponse{}, err
	}

	runModelID := config.ModelID
	if request.ModelID != "" {
		runModelID = request.ModelID
	}
	huggingFaceToken := strings.TrimSpace(request.HuggingFaceToken)
	if huggingFaceToken == "" {
		huggingFaceToken = strings.TrimSpace(config.HuggingFaceToken)
	}
	if config.ImportModel {
		if err := litert.EnsureModelImportedWithHuggingFaceToken(ctx, exe, config.ModelFile, runModelID, huggingFaceToken); err != nil {
			return MultimodalRunResponse{}, err
		}
	}

	text, err := litert.RunOnce(ctx, exe, litert.RunRequest{
		ModelID:                         runModelID,
		Backend:                         request.Backend,
		VisionBackend:                   request.VisionBackend,
		AudioBackend:                    request.AudioBackend,
		Prompt:                          request.Prompt,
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
		HuggingFaceToken:                huggingFaceToken,
		AttachmentPaths:                 request.AttachmentPaths,
	})
	if err != nil {
		return MultimodalRunResponse{}, err
	}

	return MultimodalRunResponse{Text: text}, nil
}

func findRuntimeExecutable(runtimeExe string) (string, error) {
	if runtimeExe != "" {
		return litert.FindExecutable(runtimeExe)
	}

	return litert.FindExecutable()
}

type modelsResponse struct {
	Data []modelRecord `json:"data"`
}

type modelRecord struct {
	ID string `json:"id"`
}

func ReportBackends(
	ctx context.Context,
	upstream string,
	modelID string,
) ([]BackendStatus, error) {
	modelIDs, err := fetchModelIDs(ctx, upstream)
	if err != nil {
		return nil, err
	}

	evidence := platform.BackendEvidenceFromModelIDs(modelID, modelIDs)
	statuses := make([]BackendStatus, 0, len(evidence))
	for _, item := range evidence {
		statuses = append(statuses, BackendStatus{
			Backend: item.Backend,
			State:   item.State,
			Detail:  item.Detail,
		})
	}

	return statuses, nil
}

func fetchModelIDs(ctx context.Context, upstream string) ([]string, error) {
	modelsURL, err := modelsEndpoint(upstream)
	if err != nil {
		return nil, err
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, modelsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create models request: %w", err)
	}

	client := &http.Client{Timeout: 2 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("fetch models: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("fetch models: status %d", response.StatusCode)
	}

	var body modelsResponse
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("decode models response: %w", err)
	}

	modelIDs := make([]string, 0, len(body.Data))
	for _, item := range body.Data {
		if item.ID != "" {
			modelIDs = append(modelIDs, item.ID)
		}
	}

	return modelIDs, nil
}

func modelsEndpoint(upstream string) (string, error) {
	parsed, err := url.Parse(upstream)
	if err != nil {
		return "", fmt.Errorf("parse upstream url: %w", err)
	}

	path := strings.TrimRight(parsed.Path, "/")
	if path == "" {
		path = "/v1"
	}
	if !strings.HasSuffix(path, "/v1") {
		path += "/v1"
	}
	parsed.Path = path + "/models"
	parsed.RawQuery = ""
	parsed.Fragment = ""

	return parsed.String(), nil
}
