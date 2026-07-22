package supervisor

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (s *Supervisor) waitForRunnerReady(ctx context.Context, upstream string, done chan error) error {
	if upstream == "" {
		return errors.New("runner upstream is empty")
	}

	startupCtx, cancel := context.WithTimeout(ctx, runnerStartupTimeout)
	defer cancel()

	client := &http.Client{Timeout: 2 * time.Second}
	ticker := time.NewTicker(runnerStartupPollInterval)
	defer ticker.Stop()

	var lastProbeErr error
	for {
		if err, exited := preserveDoneError(done); exited {
			return runnerExitedBeforeServingError(err)
		}

		if err := probeOpenAIModels(startupCtx, client, upstream); err == nil {
			if err, exited := preserveDoneError(done); exited {
				return runnerExitedBeforeServingError(err)
			}
			return nil
		} else {
			lastProbeErr = err
		}

		select {
		case <-startupCtx.Done():
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			if lastProbeErr != nil {
				return fmt.Errorf("runner did not serve %s before startup timeout: %w", upstream, lastProbeErr)
			}
			return fmt.Errorf("runner did not serve %s before startup timeout", upstream)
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
	endpoint := strings.TrimRight(upstream, "/") + "/v1/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("GET %s returned %s", endpoint, resp.Status)
	}
	return nil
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
