package supervisor

import "testing"

func TestOpenAIV1RoleRoutingCompatibility(t *testing.T) {
	s := New(Config{DisableDefaultLiteRT: true})
	for _, spec := range []RunnerSpec{
		{
			ID:       "main",
			Runtime:  RuntimeLlamaCPP,
			Role:     RoleMain,
			Backend:  BackendCPU,
			ModelID:  "main-model",
			Host:     "127.0.0.1",
			Port:     9491,
			Launch:   false,
			Upstream: "http://127.0.0.1:9491",
		},
		{
			ID:       "embedding",
			Runtime:  RuntimeLlamaCPP,
			Role:     RoleEmbedding,
			Backend:  BackendCPU,
			ModelID:  "embedding-model",
			Host:     "127.0.0.1",
			Port:     9492,
			Launch:   false,
			Upstream: "http://127.0.0.1:9492",
		},
		{
			ID:       "reranking",
			Runtime:  RuntimeLlamaCPP,
			Role:     RoleReranking,
			Backend:  BackendCPU,
			ModelID:  "rerank-model",
			Host:     "127.0.0.1",
			Port:     9493,
			Launch:   false,
			Upstream: "http://127.0.0.1:9493",
		},
	} {
		if _, err := s.CreateRunner(spec); err != nil {
			t.Fatalf("create %s runner: %v", spec.Role, err)
		}
	}

	tests := map[string]string{
		"/v1/chat/completions": "http://127.0.0.1:9491",
		"/v1/completions":      "http://127.0.0.1:9491",
		"/v1/responses":        "http://127.0.0.1:9491",
		"/v1/models":           "http://127.0.0.1:9491",
		"/v1/embeddings":       "http://127.0.0.1:9492",
		"/v1/rerank":           "http://127.0.0.1:9493",
	}
	for path, want := range tests {
		got, ok := s.UpstreamForPath(path)
		if !ok || got != want {
			t.Fatalf("upstream for %s = %q/%v, want %q/true", path, got, ok, want)
		}
	}
}
