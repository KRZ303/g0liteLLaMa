package main

import (
	"context"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// A superseded update may be dropped when the program is not draining: the next
// mirror change or tick carries the same truth.
func TestSendDropsSupersededUpdateWhenBufferIsFull(t *testing.T) {
	t.Parallel()

	events := make(chan tea.Msg, 1)
	send, _ := newEventSenders(context.Background(), events)

	send("first")
	send("second")

	if got := <-events; got != "first" {
		t.Fatalf("buffered message = %v, want first", got)
	}
	select {
	case got := <-events:
		t.Fatalf("full buffer queued a superseded update: %v", got)
	default:
	}
}

// The owned core's exit has no successor. Dropping it strands the TUI on a
// frozen screen with no diagnostics, so it must survive a full buffer.
func TestSendTerminalSurvivesFullBuffer(t *testing.T) {
	t.Parallel()

	events := make(chan tea.Msg, 1)
	_, sendTerminal := newEventSenders(context.Background(), events)

	events <- "occupying the buffer"

	delivered := make(chan struct{})
	go func() {
		sendTerminal("core exited")
		close(delivered)
	}()

	// Give the sender time to reach the full buffer. Without this the receive
	// below can free a slot first, and a dropping implementation would pass.
	select {
	case <-delivered:
		t.Fatal("sendTerminal returned while the buffer was full; the message was dropped")
	case <-time.After(200 * time.Millisecond):
	}

	if got := <-events; got != "occupying the buffer" {
		t.Fatalf("buffered message = %v, want the occupying message", got)
	}
	select {
	case got := <-events:
		if got != "core exited" {
			t.Fatalf("terminal message = %v, want core exited", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("terminal message was dropped by a full buffer")
	}
	select {
	case <-delivered:
	case <-time.After(2 * time.Second):
		t.Fatal("sendTerminal did not return after delivery")
	}
}

// A blocked terminal send must not outlive the session context.
func TestSendTerminalUnblocksOnContextCancel(t *testing.T) {
	t.Parallel()

	events := make(chan tea.Msg, 1)
	ctx, cancel := context.WithCancel(context.Background())
	_, sendTerminal := newEventSenders(ctx, events)

	events <- "occupying the buffer"

	returned := make(chan struct{})
	go func() {
		sendTerminal("core exited")
		close(returned)
	}()

	cancel()
	select {
	case <-returned:
	case <-time.After(2 * time.Second):
		t.Fatal("sendTerminal ignored context cancellation")
	}
}
