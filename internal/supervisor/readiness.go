package supervisor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

var errDecisionCapability = errors.New("decision runner did not advertise its required model capability")

func decisionModelID(snapshot RunnerSnapshot) string {
	if snapshot.Role != RoleDecision {
		return ""
	}
	return llamaRunnerModelID(snapshot)
}

func (s *Supervisor) waitForRunnerReady(ctx context.Context, upstream string, done chan error, modelID string) (map[string]string, error) {
	if upstream == "" {
		return nil, errors.New("runner upstream is empty")
	}

	startupCtx, cancel := context.WithTimeout(ctx, runnerStartupTimeout)
	defer cancel()

	client := &http.Client{Timeout: 2 * time.Second}
	ticker := time.NewTicker(runnerStartupPollInterval)
	defer ticker.Stop()

	var lastProbeErr error
	for {
		if err, exited := preserveDoneError(done); exited {
			return nil, runnerExitedBeforeServingError(err)
		}

		if capabilities, err := probeRunnerModels(startupCtx, client, upstream, modelID); err == nil {
			if err, exited := preserveDoneError(done); exited {
				return nil, runnerExitedBeforeServingError(err)
			}
			return capabilities, nil
		} else {
			lastProbeErr = err
		}

		select {
		case <-startupCtx.Done():
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			if lastProbeErr != nil {
				return nil, fmt.Errorf("runner did not serve %s before startup timeout: %w", upstream, lastProbeErr)
			}
			return nil, fmt.Errorf("runner did not serve %s before startup timeout", upstream)
		case <-ticker.C:
		}
	}
}

func runnerExitedBeforeServingError(err error) error {
	if err != nil {
		return fmt.Errorf("runner process exited before serving: %w", err)
	}
	return errors.New("runner process exited before serving")
}

func probeOpenAIModels(ctx context.Context, client *http.Client, upstream string) error {
	_, err := probeRunnerModels(ctx, client, upstream, "")
	return err
}

func probeRunnerModels(ctx context.Context, client *http.Client, upstream, modelID string) (map[string]string, error) {
	endpoint := strings.TrimRight(upstream, "/") + "/v1/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if modelID != "" {
		probeClient := *client
		probeClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &probeClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if modelID != "" && resp.StatusCode >= 300 && resp.StatusCode < 400 {
			return nil, fmt.Errorf("%w: model list redirected", errDecisionCapability)
		}
		return nil, fmt.Errorf("GET %s returned %s", endpoint, resp.Status)
	}
	if modelID == "" {
		return nil, nil
	}
	return decisionCapabilities(resp.Body, modelID)
}

func decisionCapabilities(reader io.Reader, modelID string) (map[string]string, error) {
	const maxModelResponseBytes = 1 << 20
	body, err := io.ReadAll(io.LimitReader(reader, maxModelResponseBytes+1))
	if err != nil {
		return nil, err
	}
	var models struct {
		Data []struct {
			ID           string `json:"id"`
			Architecture struct {
				Inputs  []string `json:"input_modalities"`
				Outputs []string `json:"output_modalities"`
			} `json:"architecture"`
		} `json:"data"`
	}
	if len(body) > maxModelResponseBytes || json.Unmarshal(body, &models) != nil {
		return nil, fmt.Errorf("%w: invalid model list", errDecisionCapability)
	}
	for _, model := range models.Data {
		if model.ID != modelID || !slices.Contains(model.Architecture.Outputs, "decisions") {
			continue
		}
		capabilities := map[string]string{"decisions": "true"}
		for _, input := range []string{"text", "image", "audio", "video"} {
			if slices.Contains(model.Architecture.Inputs, input) {
				capabilities["input:"+input] = "true"
			}
		}
		if slices.Contains(model.Architecture.Outputs, "text") {
			capabilities["output:text"] = "true"
		}
		return capabilities, nil
	}
	return nil, fmt.Errorf("%w: model %q must list decisions in output_modalities", errDecisionCapability, modelID)
}

func preserveDoneError(done chan error) (error, bool) {
	select {
	case err := <-done:
		done <- err
		return err, true
	default:
		return nil, false
	}
}
