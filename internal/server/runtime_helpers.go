package server

import (
	"context"
	"fmt"
	"strings"

	"g0litellama/internal/litert"
	"g0litellama/internal/platform"
	"g0litellama/internal/runtimeconfig"
)

type LiteRTMultimodalConfig struct {
	RuntimeExe       string
	ModelFile        string
	ModelID          string
	HuggingFaceToken string
	ImportModel      bool
	CacheDir         litert.CacheDir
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
		if err := config.CacheDir.EnsureModelImported(ctx, exe, config.ModelFile, runModelID, huggingFaceToken); err != nil {
			return MultimodalRunResponse{}, err
		}
	}

	text, err := litert.RunOnce(ctx, exe, litert.RunRequest{
		CacheDir:                        config.CacheDir,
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
	if strings.TrimSpace(runtimeExe) == "" {
		return "", fmt.Errorf("selected managed LiteRT executable is unavailable")
	}
	return litert.FindExecutable(runtimeExe)
}

func ReportBackends(status runtimeconfig.Status) []BackendStatus {
	evidence := platform.BackendEvidenceFromProbes(status)
	statuses := make([]BackendStatus, 0, len(evidence))
	for _, item := range evidence {
		statuses = append(statuses, BackendStatus{
			Backend: item.Backend,
			State:   item.State,
			Detail:  item.Detail,
		})
	}

	return statuses
}
