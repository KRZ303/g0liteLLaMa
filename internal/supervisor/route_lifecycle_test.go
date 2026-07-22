package supervisor

import "testing"

func TestApplyRouteForRecordLockedOwnsRouteableState(t *testing.T) {
	supervisor := New(Config{DisableDefaultLiteRT: true})
	record := &runnerRecord{
		snapshot: RunnerSnapshot{
			ID:       "main-one",
			Role:     RoleMain,
			State:    StateCreated,
			Upstream: "http://127.0.0.1:9491",
		},
	}

	supervisor.mu.Lock()
	supervisor.runners[record.snapshot.ID] = record
	supervisor.applyRouteForRecordLocked(record)
	if got := supervisor.routes[RoleMain]; got != "" {
		supervisor.mu.Unlock()
		t.Fatalf("created route = %q, want none", got)
	}

	record.snapshot.State = StateRunning
	supervisor.applyRouteForRecordLocked(record)
	if got := supervisor.routes[RoleMain]; got != record.snapshot.ID {
		supervisor.mu.Unlock()
		t.Fatalf("running route = %q, want %q", got, record.snapshot.ID)
	}

	replacement := &runnerRecord{snapshot: RunnerSnapshot{ID: "main-two", Role: RoleMain, State: StateExternal}}
	supervisor.runners[replacement.snapshot.ID] = replacement
	supervisor.replaceRouteForRecordLocked(replacement)
	supervisor.applyRouteForRecordLocked(record)
	if got := supervisor.routes[RoleMain]; got != replacement.snapshot.ID {
		supervisor.mu.Unlock()
		t.Fatalf("automatic route = %q, want explicit replacement %q", got, replacement.snapshot.ID)
	}

	record.snapshot.State = StateStopped
	supervisor.applyRouteForRecordLocked(record)
	if got := supervisor.routes[RoleMain]; got != replacement.snapshot.ID {
		supervisor.mu.Unlock()
		t.Fatalf("stopped unrouted record route = %q, want replacement %q", got, replacement.snapshot.ID)
	}

	supervisor.applyRouteForRecordLocked(replacement)
	replacement.snapshot.State = StateStopped
	supervisor.applyRouteForRecordLocked(replacement)
	if got := supervisor.routes[RoleMain]; got != "" {
		supervisor.mu.Unlock()
		t.Fatalf("stopped owned route = %q, want removed", got)
	}
	supervisor.mu.Unlock()
}

func TestRemoveRecordLockedLeavesReplacementRoute(t *testing.T) {
	supervisor := New(Config{DisableDefaultLiteRT: true})
	first := &runnerRecord{snapshot: RunnerSnapshot{ID: "first", Role: RoleEmbedding, State: StateExternal}}
	second := &runnerRecord{snapshot: RunnerSnapshot{ID: "second", Role: RoleEmbedding, State: StateExternal}}

	supervisor.mu.Lock()
	supervisor.runners[first.snapshot.ID] = first
	supervisor.runners[second.snapshot.ID] = second
	supervisor.routes[RoleEmbedding] = second.snapshot.ID
	supervisor.removeRecordLocked(first.snapshot.ID)
	if got := supervisor.routes[RoleEmbedding]; got != second.snapshot.ID {
		supervisor.mu.Unlock()
		t.Fatalf("route after removing unrouted record = %q, want %q", got, second.snapshot.ID)
	}
	supervisor.removeRecordLocked(second.snapshot.ID)
	if got := supervisor.routes[RoleEmbedding]; got != "" {
		supervisor.mu.Unlock()
		t.Fatalf("route after removing routed record = %q, want removed", got)
	}
	supervisor.mu.Unlock()
}

func TestApplyRouteForRecordLockedRemovesOwnedStoppedAndExitedRoutes(t *testing.T) {
	for _, state := range []State{StateStopped, StateExited} {
		t.Run(string(state), func(t *testing.T) {
			supervisor := New(Config{DisableDefaultLiteRT: true})
			record := &runnerRecord{snapshot: RunnerSnapshot{ID: "main-one", Role: RoleMain, State: StateRunning}}
			next := &runnerRecord{snapshot: RunnerSnapshot{ID: "main-two", Role: RoleMain, State: StateRunning}}

			supervisor.mu.Lock()
			supervisor.runners[record.snapshot.ID] = record
			supervisor.routes[RoleMain] = record.snapshot.ID
			record.snapshot.State = state
			supervisor.applyRouteForRecordLocked(record)
			if got := supervisor.routes[RoleMain]; got != "" {
				supervisor.mu.Unlock()
				t.Fatalf("route after %s = %q, want removed", state, got)
			}

			supervisor.runners[next.snapshot.ID] = next
			supervisor.applyRouteForRecordLocked(next)
			if got := supervisor.routes[RoleMain]; got != next.snapshot.ID {
				supervisor.mu.Unlock()
				t.Fatalf("next route after stale removal = %q, want %q", got, next.snapshot.ID)
			}
			supervisor.mu.Unlock()
		})
	}
}
