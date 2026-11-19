package supervisor

import "testing"

func TestRoutedRunnerForPathFreezesModelAndUpstreamTogether(t *testing.T) {
	t.Parallel()
	s := New(Config{DefaultLiteRT: LiteRTConfig{Launch: false, ModelID: "embeddinggemma2-litert", Upstream: "http://127.0.0.1:9481"}})
	defer s.Close()
	s.mu.Lock()
	record := s.runners[DefaultMainRunnerID]
	record.snapshot.Command = []string{"old-command"}
	record.snapshot.Capabilities = map[string]string{"embedding": "supported"}
	s.mu.Unlock()
	first, ok := s.RoutedRunnerForPath("/v1/chat/completions")
	if !ok || first.ModelID != "embeddinggemma2-litert" || first.Runtime != RuntimeLiteRT || first.Upstream != "http://127.0.0.1:9481" {
		t.Fatalf("initial route = %#v, available=%v", first, ok)
	}
	s.mu.Lock()
	record.snapshot.ModelID = "embeddinggemma2-gguf"
	record.snapshot.Runtime = RuntimeLlamaCPP
	record.snapshot.Upstream = "http://127.0.0.1:9482"
	s.mu.Unlock()
	second, ok := s.RoutedRunnerForPath("/v1/chat/completions")
	if !ok || second.ModelID != "embeddinggemma2-gguf" || second.Runtime != RuntimeLlamaCPP || second.Upstream != "http://127.0.0.1:9482" {
		t.Fatalf("replacement route = %#v, available=%v", second, ok)
	}
	if first.ModelID != "embeddinggemma2-litert" || first.Runtime != RuntimeLiteRT || first.Upstream != "http://127.0.0.1:9481" {
		t.Fatalf("earlier frozen route changed: %#v", first)
	}
	first.Command[0] = "changed"
	first.Capabilities["embedding"] = "changed"
	third, _ := s.RoutedRunnerForPath("/v1/chat/completions")
	if third.Command[0] != "old-command" || third.Capabilities["embedding"] != "supported" {
		t.Fatal("returned route aliases live runner metadata")
	}
}
