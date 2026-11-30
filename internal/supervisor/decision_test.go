package supervisor

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const decisionModelList = `{"data":[{"id":"julia-1-gguf","architecture":{"input_modalities":["text","image"],"output_modalities":["text","decisions"]}}]}`

func TestDecisionCapabilitiesRequireExactModelAndNativeDecisionOutput(t *testing.T) {
	want := map[string]string{"decisions": "true", "input:text": "true", "input:image": "true", "output:text": "true"}
	got, err := decisionCapabilities(strings.NewReader(decisionModelList), "julia-1-gguf")
	if err != nil || !maps.Equal(got, want) {
		t.Fatalf("decision capabilities = %v, %v; want %v", got, err, want)
	}
	for _, body := range []string{
		strings.Replace(decisionModelList, "julia-1-gguf", "another-model", 1),
		strings.Replace(decisionModelList, `,"decisions"`, "", 1),
		"not a model list",
	} {
		got, err := decisionCapabilities(strings.NewReader(body), "julia-1-gguf")
		if got != nil || !errors.Is(err, errDecisionCapability) {
			t.Fatalf("incompatible model list returned %v, %v", got, err)
		}
	}
}

func TestDecisionHealthChecksCapabilitiesAndPreservesPinnedRoute(t *testing.T) {
	var modelList atomic.Value
	modelList.Store(decisionModelList)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, modelList.Load().(string))
	}))
	t.Cleanup(upstream.Close)

	s := New(Config{DisableDefaultLiteRT: true, HealthInterval: time.Hour, HealthFailureThreshold: 2})
	t.Cleanup(s.Close)
	id, err := s.CreateRunner(RunnerSpec{Runtime: RuntimeLlamaCPP, Role: RoleDecision, ModelID: "julia-1-gguf", Launch: true})
	if err != nil {
		t.Fatal(err)
	}
	if id != "LM-D-1" {
		t.Fatalf("default runner ID = %q", id)
	}
	mainID := createExternalHealthRunnerAtPort(t, s, "main", 9482)
	if _, err := s.RouteRunner(RoleDecision, id); err != nil {
		t.Fatal(err)
	}
	record := s.runners[id]
	capabilities, err := s.waitForRunnerReady(context.Background(), upstream.URL, make(chan error, 1), "julia-1-gguf")
	if err != nil {
		t.Fatal(err)
	}
	s.updateRecord(record, func(snapshot *RunnerSnapshot) {
		snapshot.State = StateRunning
		snapshot.Upstream = upstream.URL
		snapshot.Capabilities = capabilities
	})
	if routes := s.Snapshot().Routes; routes[RoleDecision] != id || routes[RoleMain] != mainID {
		t.Fatalf("routes when ready = %v", routes)
	}
	modelList.Store(strings.Replace(decisionModelList, "julia-1-gguf", "another-model", 1))
	s.checkRunnerHealth(context.Background(), record)
	if snapshot := s.Snapshot(); snapshot.Routes[RoleDecision] != "" || snapshot.SelectedRoutes[RoleDecision] != id || snapshot.Routes[RoleMain] != mainID {
		t.Fatalf("incompatible model changed route selection: %#v", snapshot)
	}
	modelList.Store(decisionModelList)
	s.checkRunnerHealth(context.Background(), record)
	if routes := s.Snapshot().Routes; routes[RoleDecision] != id || routes[RoleMain] != mainID {
		t.Fatalf("routes after capability recovery = %v", routes)
	}
}
