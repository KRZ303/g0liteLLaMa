package supervisor

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

var errSupervisorClosed = errors.New("supervisor is shutting down")

func configuredDuration(value time.Duration, fallback time.Duration) time.Duration {
	if value > 0 {
		return value
	}
	return fallback
}

func configuredCount(value int, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

func waitForRestart(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Close stops all health monitors. Managed runner processes remain owned by
// CloseRunner so callers can preserve their existing shutdown ordering.
func (s *Supervisor) Close() {
	s.mu.Lock()
	s.closed = true
	for _, record := range s.runners {
		if record.healthCancel != nil {
			record.healthCancel()
			record.healthCancel = nil
		}
	}
	s.mu.Unlock()
	s.healthCancel()
}

func (s *Supervisor) probeRunnerHealth(ctx context.Context, upstream string) error {
	client := &http.Client{Timeout: s.healthTimeout}
	return probeOpenAIModels(ctx, client, upstream)
}

func (s *Supervisor) startHealthMonitor(record *runnerRecord) {
	if record == nil || s.healthInterval <= 0 {
		return
	}
	s.mu.Lock()
	if !s.isHealthMonitorEligibleLocked(record) || record.healthCancel != nil {
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(s.healthContext)
	record.healthCancel = cancel
	s.mu.Unlock()

	go func() {
		ticker := time.NewTicker(s.healthInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.checkRunnerHealth(ctx, record)
			}
		}
	}()
}

func (s *Supervisor) startRouteableHealthMonitors() {
	s.mu.RLock()
	records := make([]*runnerRecord, 0, len(s.runners))
	for _, record := range s.runners {
		if s.isHealthMonitorEligibleLocked(record) {
			records = append(records, record)
		}
	}
	s.mu.RUnlock()
	for _, record := range records {
		s.startHealthMonitor(record)
	}
}

func (s *Supervisor) stopHealthMonitor(record *runnerRecord) {
	if record == nil {
		return
	}
	s.mu.Lock()
	cancel := record.healthCancel
	record.healthCancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Supervisor) isHealthMonitorEligibleLocked(record *runnerRecord) bool {
	if record.stopped || s.runners[record.snapshot.ID] != record || record.snapshot.Upstream == "" {
		return false
	}
	return isRouteable(record.snapshot.State) || record.healthUnavailable
}

func (s *Supervisor) markStartHealthy(record *runnerRecord, startSeq uint64, detail string, capabilities map[string]string) bool {
	if !s.updateStartingRecord(record, startSeq, func(next *RunnerSnapshot) {
		next.State = StateRunning
		next.Detail = detail
		next.LastError = ""
		next.Health = HealthHealthy
		next.LastHealthCheck = s.now().UTC()
		next.HealthFailures = 0
		if capabilities != nil {
			next.Capabilities = capabilities
		}
		if next.FirstHealthyAt.IsZero() {
			next.FirstHealthyAt = next.LastHealthCheck
			record.firstHealthPending = s.persistFirstHealthy != nil
		}
	}) {
		return false
	}
	s.saveFirstHealthy(record)
	return true
}

func (s *Supervisor) saveFirstHealthy(record *runnerRecord) {
	s.mu.RLock()
	id := record.snapshot.ID
	pending := record.firstHealthPending
	s.mu.RUnlock()
	if !pending {
		return
	}
	unlock := s.LockRunnerRegistry()
	defer unlock()
	s.mu.RLock()
	current := s.runners[id] == record && record.firstHealthPending
	s.mu.RUnlock()
	if !current {
		return
	}
	if err := s.persistFirstHealthy(s.RunnerRegistry()); err != nil {
		if writer := s.writer(id, "stderr", s.stderrTee); writer != nil {
			fmt.Fprintf(writer, "Save the first healthy check: %v\n", err)
		}
		return
	}
	s.mu.Lock()
	record.firstHealthPending = false
	s.mu.Unlock()
}

func (s *Supervisor) checkRunnerHealth(parent context.Context, record *runnerRecord) {
	if record == nil {
		return
	}
	s.mu.RLock()
	if !s.isHealthMonitorEligibleLocked(record) {
		s.mu.RUnlock()
		return
	}
	upstream := record.snapshot.Upstream
	modelID := decisionModelID(record.snapshot)
	startSeq := record.startSeq
	s.mu.RUnlock()

	ctx, cancel := context.WithTimeout(parent, s.healthTimeout)
	var capabilities map[string]string
	var err error
	if modelID == "" {
		err = s.healthProbe(ctx, upstream)
	} else {
		client := &http.Client{Timeout: s.healthTimeout}
		capabilities, err = probeRunnerModels(ctx, client, upstream, modelID)
	}
	cancel()

	var restart bool
	var restartErr error
	s.mu.Lock()
	if parent.Err() != nil || !s.isHealthMonitorEligibleLocked(record) || record.startSeq != startSeq {
		s.mu.Unlock()
		return
	}
	record.snapshot.LastHealthCheck = s.now().UTC()
	if err == nil {
		wasDegraded := record.snapshot.Health == HealthDegraded
		record.snapshot.Health = HealthHealthy
		record.snapshot.HealthFailures = 0
		s.creditSustainedHealthLocked(record)
		if capabilities != nil {
			record.snapshot.Capabilities = capabilities
			if wasDegraded {
				record.snapshot.LastError = ""
				record.snapshot.Detail = "Runner health recovered."
			}
		}
		recovered := record.healthUnavailable
		if record.healthUnavailable {
			record.healthUnavailable = false
			if record.launch && record.cmd != nil {
				record.snapshot.State = StateRunning
			} else {
				record.snapshot.State = StateExternal
			}
			record.snapshot.LastError = ""
			record.snapshot.Detail = "Runner health recovered."
		}
		if recovered || capabilities != nil {
			s.applyRouteForRecordLocked(record)
		}
		s.mu.Unlock()
		s.saveFirstHealthy(record)
		s.publishStatusChange()
		return
	}

	record.snapshot.HealthFailures++
	record.healthySince = time.Time{}
	record.snapshot.LastError = err.Error()
	record.snapshot.Detail = fmt.Sprintf("Runner health probe failed: %v", err)
	record.snapshot.Health = HealthDegraded
	// An incompatible model response revokes the route immediately. Network
	// failures still use the standard health threshold.
	if errors.Is(err, errDecisionCapability) {
		record.snapshot.Capabilities = nil
		s.applyRouteForRecordLocked(record)
	}
	if record.snapshot.HealthFailures >= s.healthFailures {
		record.snapshot.Health = HealthFailed
		record.snapshot.State = StateUnavailable
		record.healthUnavailable = true
		s.applyRouteForRecordLocked(record)
		restart = s.restartEnabledLocked(record)
		restartErr = err
	}
	s.mu.Unlock()
	s.publishStatusChange()
	if restart {
		s.stopHealthMonitor(record)
		s.scheduleRestart(record, restartErr)
	}
}

// creditSustainedHealthLocked hands the restart budget back once a runner has
// been continuously healthy for as long as the failure threshold would need of
// continuous ill health to declare it failed. Resetting on the first successful
// probe would let a flapping runner restart forever; never resetting retires
// auto-restart for good after restartMaxAttempts crashes, however far apart.
// Caller must hold s.mu.
func (s *Supervisor) creditSustainedHealthLocked(record *runnerRecord) {
	checkedAt := record.snapshot.LastHealthCheck
	if record.healthySince.IsZero() {
		record.healthySince = checkedAt
		return
	}
	if record.snapshot.RestartAttempts == 0 {
		return
	}
	if checkedAt.Sub(record.healthySince) >= s.restartResetInterval() {
		record.snapshot.RestartAttempts = 0
	}
}

func (s *Supervisor) restartResetInterval() time.Duration {
	return s.healthInterval * time.Duration(s.healthFailures)
}

func (s *Supervisor) restartEnabledLocked(record *runnerRecord) bool {
	return record.launch && record.snapshot.RestartPolicy == RestartOnFailure && !record.stopped
}

func (s *Supervisor) scheduleRestart(record *runnerRecord, cause error) {
	if record == nil {
		return
	}
	s.mu.Lock()
	if s.closed ||
		s.runners[record.snapshot.ID] != record ||
		!s.restartEnabledLocked(record) ||
		record.restartPending {
		s.mu.Unlock()
		return
	}
	if record.snapshot.RestartAttempts >= s.restartMaxAttempts {
		record.snapshot.State = StateUnavailable
		record.snapshot.Detail = fmt.Sprintf("Runner restart attempts exhausted after %d failures: %v", record.snapshot.RestartAttempts, cause)
		record.snapshot.LastError = cause.Error()
		s.applyRouteForRecordLocked(record)
		s.mu.Unlock()
		s.publishStatusChange()
		return
	}
	record.snapshot.RestartAttempts++
	record.healthySince = time.Time{}
	attempt := record.snapshot.RestartAttempts
	record.restartPending = true
	generation := record.stopGeneration
	ctx := s.healthContext
	s.mu.Unlock()
	s.publishStatusChange()

	go func() {
		delay := restartDelay(s.restartBackoff, attempt)
		err := s.restartWait(ctx, delay)
		if err == nil {
			// A user stop during the backoff window must win over the
			// scheduled restart, and Close must not revive the runner.
			s.mu.RLock()
			enabled := !s.closed && s.runners[record.snapshot.ID] == record && s.restartEnabledLocked(record)
			s.mu.RUnlock()
			if enabled {
				err = s.restartScheduledRunner(ctx, record.snapshot.ID, record, generation)
			}
		}

		s.mu.Lock()
		if s.runners[record.snapshot.ID] != record {
			s.mu.Unlock()
			return
		}
		record.restartPending = false
		stopped := record.stopped
		if err != nil && !stopped {
			record.snapshot.State = StateUnavailable
			record.snapshot.LastError = err.Error()
			record.snapshot.Detail = fmt.Sprintf("Runner restart attempt %d failed: %v", attempt, err)
			record.healthUnavailable = true
			s.applyRouteForRecordLocked(record)
		}
		s.mu.Unlock()
		s.publishStatusChange()
		if err != nil {
			s.scheduleRestart(record, err)
			return
		}
		if !stopped {
			s.startHealthMonitor(record)
		}
	}()
}

func restartDelay(base time.Duration, attempt int) time.Duration {
	if attempt <= 1 {
		return base
	}
	delay := base
	for index := 1; index < attempt && delay < maxRestartBackoff; index++ {
		delay *= 2
	}
	if delay > maxRestartBackoff {
		return maxRestartBackoff
	}
	return delay
}
