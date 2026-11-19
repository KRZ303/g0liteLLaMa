//go:build darwin || windows

package main

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestReadinessWaitAcceptsLateTarget(t *testing.T) {
	t.Parallel()
	ready := make(chan string)
	result := make(chan string, 1)
	go func() {
		target, ok := waitForTarget(context.Background(), ready)
		if !ok {
			result <- "cancelled"
			return
		}
		result <- target
	}()
	// Readiness has no deadline: model verification can outlast the old 30s
	// startup limit. Keep the delayed producer independent of the consumer.
	select {
	case <-result:
		t.Fatal("readiness completed before the core reported a target")
	case <-time.After(50 * time.Millisecond):
	}
	ready <- "http://127.0.0.1:12345/"
	if target := <-result; target != "http://127.0.0.1:12345/" {
		t.Fatalf("late target = %q", target)
	}
}

func TestReadinessWaitCancelsBeforeOrAfterTarget(t *testing.T) {
	t.Parallel()
	for _, buffered := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		ready := make(chan string, 1)
		if buffered {
			ready <- "http://127.0.0.1:12345/"
		}
		cancel()
		if _, ok := waitForTarget(ctx, ready); ok {
			t.Fatal("cancelled startup accepted a target")
		}
	}
}

func TestReadinessFailureIsDelivered(t *testing.T) {
	t.Parallel()
	s := newShell()
	defer s.cancel()
	s.signalTarget("")
	if target, ok := waitForTarget(s.ctx, s.targetReady); !ok || target != "" {
		t.Fatalf("startup failure = %q, %v", target, ok)
	}
}

func TestConcurrentQuitWaitsForCoreAndQuitsOnce(t *testing.T) {
	t.Parallel()
	s := newShell()
	defer s.cancel()
	var calls atomic.Int32
	s.quitApp = func() {
		if !s.coreStopped.Load() {
			t.Error("application quit before core shutdown completed")
		}
		calls.Add(1)
	}
	var group sync.WaitGroup
	for range 8 {
		group.Go(s.requestQuit)
	}
	<-s.ctx.Done()
	if calls.Load() != 0 {
		t.Fatal("application quit while the core was still running")
	}
	s.finishCore()
	group.Wait()
	if calls.Load() != 1 {
		t.Fatalf("application quit calls = %d", calls.Load())
	}
}

func TestCoreShutdownIsBoundedAndIdempotent(t *testing.T) {
	t.Parallel()
	s := newShell()
	defer s.cancel()
	stopped := make(chan struct{})
	go func() {
		s.stopCoreWithin(10 * time.Millisecond)
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("core shutdown exceeded its bound")
	}
	if !s.coreStopped.Load() || s.ctx.Err() == nil {
		t.Fatal("bounded shutdown did not cancel and complete")
	}
	// A completed shutdown must not wait again on the still-open coreDone.
	s.stopCoreWithin(time.Hour)
	s.finishCore()
	s.finishCore()
}

func TestWindowClosingCancelsUntilExplicitQuit(t *testing.T) {
	s := newShell()
	defer s.cancel()
	event := application.NewWindowEvent()
	s.onWindowClosing(event)
	if !event.IsCancelled() {
		t.Fatal("ordinary window close was not cancelled")
	}
	s.quitting.Store(true)
	event = application.NewWindowEvent()
	s.onWindowClosing(event)
	if event.IsCancelled() {
		t.Fatal("explicit quit could not close the window")
	}
}

func TestInspectorRequiresDevelopmentAndOptIn(t *testing.T) {
	t.Setenv("G0LITELLAMA_DESKTOP_INSPECTOR", "1")
	s := newShell()
	defer s.cancel()
	s.devOrigin = ""
	if s.windowOptions("http://127.0.0.1:12345/").OpenInspectorOnStartup {
		t.Fatal("production window enables the inspector")
	}
	s.devOrigin = devOrigin
	if !s.windowOptions(devOrigin).OpenInspectorOnStartup {
		t.Fatal("development inspector opt-in was ignored")
	}
	t.Setenv("G0LITELLAMA_DESKTOP_INSPECTOR", "0")
	if s.windowOptions(devOrigin).OpenInspectorOnStartup {
		t.Fatal("development inspector enabled without opt-in")
	}
}
