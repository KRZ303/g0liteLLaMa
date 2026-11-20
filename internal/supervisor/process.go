package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"time"
)

var (
	interruptStartedProcess = interruptManagedProcess
	killStartedProcess      = killManagedProcess
	stopGracePeriod         = runnerStopGracePeriod
	stopPostKillWait        = postKillWaitForOS(runtime.GOOS)
)

func postKillWaitForOS(goos string) time.Duration {
	if goos == "windows" {
		return 10 * time.Second
	}
	return time.Second
}

func startManagedProcess(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	// Some Windows hosts deny job assignment for child processes; keep direct
	// process kill as the fallback instead of failing runner startup.
	_ = attachManagedProcess(cmd)
	return nil
}

func (s *Supervisor) handleStartupFailure(
	record *runnerRecord,
	startSeq uint64,
	done chan error,
	startupErr error,
) {
	if _, exited := preserveDoneError(done); exited {
		return
	}
	cmd, processDone, ok := s.startedProcess(record, startSeq)
	if !ok {
		return
	}
	if err := stopStartedProcess(context.Background(), cmd, processDone); err != nil {
		startupErr = fmt.Errorf("%w; stop runner: %v", startupErr, err)
	}
	s.markStartUnavailable(record, startSeq, startupErr)
}

func (s *Supervisor) startedProcess(record *runnerRecord, startSeq uint64) (*exec.Cmd, chan error, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.startStoppedLocked(record, startSeq) {
		return nil, nil, false
	}
	return record.cmd, record.done, true
}

func (s *Supervisor) stopRecord(ctx context.Context, record *runnerRecord) error {
	s.stopHealthMonitor(record)
	s.mu.Lock()
	cmd := record.cmd
	done := record.done
	cancelStart := record.startCancel
	if cmd == nil || cmd.Process == nil {
		// An explicit stop must suppress a pending auto-restart even when the
		// child already exited during the backoff window.
		record.stopped = true
		if record.launch {
			switch record.snapshot.State {
			case StateRunning, StateStarting, StateUnavailable, StateExited:
				record.snapshot.State = StateStopped
				record.snapshot.Detail = "Runner process was stopped."
				record.snapshot.LastError = ""
				record.healthUnavailable = false
				s.applyRouteForRecordLocked(record)
			}
		} else if record.snapshot.State == StateRunning || record.snapshot.State == StateStarting {
			record.snapshot.State = StateStopped
			record.snapshot.Detail = "Runner process was stopped."
			s.applyRouteForRecordLocked(record)
		}
		s.mu.Unlock()
		if cancelStart != nil {
			cancelStart()
		}
		s.publishStatusChange()
		return nil
	}
	record.stopped = true
	s.mu.Unlock()
	if cancelStart != nil {
		cancelStart()
	}

	return stopStartedProcess(ctx, cmd, done)
}

func stopStartedProcess(ctx context.Context, cmd *exec.Cmd, done chan error) error {
	if cmd == nil || cmd.Process == nil || done == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	interruptStartedProcess(cmd)

	if runtime.GOOS != "windows" {
		timer := time.NewTimer(stopGracePeriod)
		select {
		case err := <-done:
			timer.Stop()
			done <- err
			return nil
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
		killStartedProcess(cmd)
	}

	postKillWait := stopPostKillWait
	timer := time.NewTimer(postKillWait)
	defer timer.Stop()
	select {
	case err := <-done:
		done <- err
		return nil
	case <-timer.C:
	case <-ctx.Done():
		return errors.New("runner process did not exit after kill")
	}

	// The child outlived the kill. Keep escalating and reaping in the background
	// so the record converges once the process finally exits, instead of leaving
	// record.stopped latched and every later lifecycle op reporting "is stopping".
	go reapStubbornProcess(cmd, done, killStartedProcess, postKillWait)
	return errors.New("runner process did not exit after kill")
}

const maxReapAttempts = 30

func reapStubbornProcess(cmd *exec.Cmd, done chan error, kill func(*exec.Cmd), retry time.Duration) {
	ticker := time.NewTicker(retry)
	defer ticker.Stop()
	for attempt := 0; attempt < maxReapAttempts; attempt++ {
		select {
		case err := <-done:
			done <- err
			return
		case <-ticker.C:
			kill(cmd)
		}
	}
}

func (s *Supervisor) wait(ctx context.Context, id string, cmd *exec.Cmd, done chan<- error) {
	var err error
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("runner wait panic: %v", value)
			s.finishWait(ctx, id, cmd, err)
		}
		releaseManagedProcess(cmd)
		done <- err
	}()
	err = cmd.Wait()
	flushRunnerOutput(cmd)
	s.finishWait(ctx, id, cmd, err)
}

func (s *Supervisor) finishWait(ctx context.Context, id string, cmd *exec.Cmd, err error) {
	s.mu.Lock()
	record := s.runners[id]
	if record == nil || record.cmd != cmd {
		s.mu.Unlock()
		return
	}

	record.cmd = nil
	record.done = nil
	record.healthySince = time.Time{}
	record.snapshot.PID = 0
	restart := false
	stopHealth := record.healthCancel
	record.healthCancel = nil
	if record.stopped || errors.Is(ctx.Err(), context.Canceled) {
		record.snapshot.State = StateStopped
		record.snapshot.Detail = "Runner process was stopped."
	} else if err != nil {
		record.snapshot.State = StateExited
		record.snapshot.Detail = fmt.Sprintf("Runner process exited: %v", err)
		record.snapshot.LastError = err.Error()
		restart = s.restartEnabledLocked(record)
		if restart {
			record.snapshot.State = StateUnavailable
			record.healthUnavailable = true
		}
	} else {
		record.snapshot.State = StateExited
		record.snapshot.Detail = "Runner process exited cleanly."
	}
	s.applyRouteForRecordLocked(record)
	s.mu.Unlock()
	s.publishStatusChange()
	if stopHealth != nil {
		stopHealth()
	}
	if restart {
		s.scheduleRestart(record, err)
	}
}

func killUnpublishedProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	// The group kill runs while the leader is still alive; only bookkeeping is
	// left for after the reap.
	killManagedProcess(cmd)
	_ = cmd.Wait()
	flushRunnerOutput(cmd)
	releaseManagedProcess(cmd)
}

func flushRunnerOutput(cmd *exec.Cmd) {
	for _, stream := range []io.Writer{cmd.Stdout, cmd.Stderr} {
		if flusher, ok := stream.(interface{ Flush() }); ok {
			flusher.Flush()
		}
	}
}
