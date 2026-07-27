package apiclient

import (
	"context"
	"strings"
	"testing"
)

// TestParseSSEStreamGap exercises the gap-handling path of parseSSEStream
// directly against a synthetic stream.
//
// Limitation: the real internal/server only emits an SSE "gap" event in
// best-effort mode when a slow subscriber's bounded channel evicts revisions
// (see internal/server/actions.go, where a gap is written when the next
// action's revision exceeds last+1). That backpressure cannot be driven
// deterministically from a contract test without racy timing, so the gap
// wire format is verified here against a synthetic stream that mirrors the
// server's `event: gap` / `data: {"after":N,"revision":M}` framing.
func TestParseSSEStreamGap(t *testing.T) {
	stream := strings.Join([]string{
		"event: gap",
		`data: {"after":6,"revision":9}`,
		"",
		`data: {"action":{"id":"a","type":"viewport.selectTab"},"revision":10}`,
		"",
		"",
	}, "\n")

	sub := &EventStreamSubscription{revision: 6}

	var gaps []EventGap
	var events []CommittedEvent
	onEvent := func(e CommittedEvent) error {
		events = append(events, e)
		return nil
	}
	onGap := func(g EventGap) error {
		gaps = append(gaps, g)
		return nil
	}

	err := parseSSEStream(context.Background(), strings.NewReader(stream), sub,
		DefaultMaxSSELineBytes, DefaultMaxSSEEventBytes, onEvent, onGap)
	if err != nil {
		t.Fatalf("parseSSEStream: %v", err)
	}

	if len(gaps) != 1 {
		t.Fatalf("expected exactly one gap, got %d: %v", len(gaps), gaps)
	}
	if gaps[0].After != 6 || gaps[0].Revision != 9 {
		t.Errorf("gap After/Revision = %d/%d, want 6/9", gaps[0].After, gaps[0].Revision)
	}
	if gaps[0].Kind != "gap" {
		t.Errorf("gap Kind = %q, want \"gap\"", gaps[0].Kind)
	}

	// Revision must advance past the gap so subsequent events are delivered.
	if len(events) != 1 || events[0].Revision != 10 {
		t.Fatalf("expected one post-gap event at revision 10, got %v", events)
	}
	if got := sub.Revision(); got != 10 {
		t.Errorf("subscription revision = %d, want 10", got)
	}
}
