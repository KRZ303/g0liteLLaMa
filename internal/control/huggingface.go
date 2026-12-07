package control

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"g0litellama/internal/catalog"
	"g0litellama/internal/redact"
	"g0litellama/internal/store"
)

func (s *operationsService) DownloadHuggingFace(ctx context.Context, request OperationRequest, download catalog.HuggingFaceDownloadRequest) (Operation, error) {
	if s.modelCatalog == nil {
		return Operation{}, errors.New("model catalog is not configured")
	}
	destination, err := download.Destination()
	if err != nil {
		return Operation{}, err
	}
	request, err = normalizeOperationRequest(request)
	if err != nil {
		return Operation{}, err
	}
	taskID := store.TaskID(request.ID)
	digest := sha256.Sum256([]byte(strings.ToLower(destination)))
	statePath := fmt.Sprintf("models.hf-%x.download", digest[:12])
	repo := redact.FromEnv(download.Repo)
	return s.start(ctx, taskID, request.ID, taskCreateEnvelope(request, store.TaskKindModelDownload, statePath, "Download "+repo, "model download accepted"), func(taskCtx context.Context) OperationResult {
		err := s.modelCatalog.DownloadHuggingFace(taskCtx, download, func(file string, completed, total int64) {
			percent := 0.0
			if total > 0 {
				percent = min(99, float64(completed)*100/float64(total))
			}
			message := redact.FromEnv(fmt.Sprintf("%s · %d / %d bytes", file, completed, total))
			s.dispatchProgress(taskID, store.TaskProgressPayload{
				TaskID:   taskID,
				Progress: store.TaskProgress{Percent: percent, Message: message},
				Message:  message,
			})
		})
		return OperationResult{Err: err}
	}, taskTerminal{
		progressMessage: "Checking repository files",
		completeSummary: "Downloaded " + repo,
		completeMessage: "model download completed",
		failureMessage:  "model download failed",
		cancelMessage:   "model download cancelled",
	})
}
