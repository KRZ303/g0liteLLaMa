package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRunnerTargetResolverFreezesIdentityAndClearsItForLegacyResolver(t *testing.T) {
	t.Parallel()
	p, err := New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	p.SetRunnerTargetResolver(func(*http.Request) (Target, bool) {
		calls++
		if calls == 1 {
			return Target{Upstream: "http://127.0.0.1:9481", Runtime: "litert", ModelID: "embeddinggemma2-litert", Managed: true}, true
		}
		return Target{Upstream: "http://127.0.0.1:9482", Runtime: "llamacpp", ModelID: "embeddinggemma2-gguf", Managed: true}, true
	})
	request := httptest.NewRequest(http.MethodPost, "/v1/embeddings", nil)
	url, target, available, err := p.ResolveRunnerTarget(request)
	if err != nil || !available || calls != 1 || url.String() != target.Upstream || target.ModelID != "embeddinggemma2-litert" || !target.Managed {
		t.Fatalf("frozen target = %#v, calls=%d, error=%v", target, calls, err)
	}
	p.SetTargetResolver(func(*http.Request) (string, bool) { return "http://127.0.0.1:9483", true })
	url, target, available, err = p.ResolveRunnerTarget(request)
	if err != nil || !available || url.String() != "http://127.0.0.1:9483" || target.Managed || target.Runtime != "" || target.ModelID != "" {
		t.Fatalf("legacy resolver retained managed identity: %#v, %v", target, err)
	}
}
