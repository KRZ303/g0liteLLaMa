package control

import (
	"errors"
	"reflect"
	"testing"
)

func TestResolveRunnerInferenceAcceptanceMatrix(t *testing.T) {
	t.Parallel()

	ready := func(id, role string) RunnerSnapshot {
		return RunnerSnapshot{ID: id, Role: role, Launch: true, State: "running", Health: "healthy", Upstream: "http://127.0.0.1:9000"}
	}
	tests := []struct {
		name    string
		runner  RunnerSnapshot
		id      string
		kind    RunnerInferenceKind
		wantErr error
	}{
		{name: "chat main", runner: ready("main", "main"), id: "main", kind: RunnerInferenceChat},
		{name: "embedding", runner: ready("embed", "embedding"), id: "embed", kind: RunnerInferenceEmbeddings},
		{name: "dedicated rerank", runner: ready("rank", "reranking"), id: "rank", kind: RunnerInferenceRerank},
		{name: "main rerank adapter", runner: ready("main", "main"), id: "main", kind: RunnerInferenceRerank},
		{name: "role mismatch", runner: ready("embed", "embedding"), id: "embed", kind: RunnerInferenceChat, wantErr: ErrRunnerIncompatible},
		{name: "stopped", runner: func() RunnerSnapshot { r := ready("main", "main"); r.State = "stopped"; return r }(), id: "main", kind: RunnerInferenceChat, wantErr: ErrRunnerStopped},
		{name: "external", runner: func() RunnerSnapshot { r := ready("main", "main"); r.Launch = false; return r }(), id: "main", kind: RunnerInferenceChat, wantErr: ErrRunnerExternal},
		{name: "transient health failure", runner: func() RunnerSnapshot { r := ready("main", "main"); r.Health = "degraded"; return r }(), id: "main", kind: RunnerInferenceChat},
		{name: "failed health", runner: func() RunnerSnapshot { r := ready("main", "main"); r.Health = "failed"; return r }(), id: "main", kind: RunnerInferenceChat, wantErr: ErrRunnerUnready},
		{name: "missing upstream", runner: func() RunnerSnapshot { r := ready("main", "main"); r.Upstream = ""; return r }(), id: "main", kind: RunnerInferenceChat, wantErr: ErrRunnerUnready},
		{name: "missing", runner: ready("other", "main"), id: "missing", kind: RunnerInferenceChat, wantErr: ErrRunnerNotFound},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			routes := map[string]string{"main": "selected"}
			snapshot := RunnerSnapshotResponse{Runners: []RunnerSnapshot{test.runner}, Routes: routes}
			got, err := ResolveRunnerInference(snapshot, test.id, test.kind)
			if test.wantErr != nil {
				if !errors.Is(err, test.wantErr) {
					t.Fatalf("error = %v, want %v", err, test.wantErr)
				}
			} else if err != nil || got.ID != test.id {
				t.Fatalf("runner = %#v, error = %v", got, err)
			}
			if !reflect.DeepEqual(routes, map[string]string{"main": "selected"}) {
				t.Fatalf("resolver mutated routes: %#v", routes)
			}
		})
	}
}
