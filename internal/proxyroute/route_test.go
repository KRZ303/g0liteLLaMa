package proxyroute

import (
	"net/url"
	"testing"
)

func TestRoleForPath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		path string
		want string
	}{
		{"/v1/chat/completions", "main"},
		{"/v1/completions", "main"},
		{"/v1/responses", "main"},
		{"/v1/models", "main"},
		{"/v1/embeddings", "embedding"},
		{"/v1/embeddings/foo", "embedding"},
		{"/v1/rerank", "reranking"},
		{"/v1/rerank/bar", "reranking"},
		{"/v1/systemone", "decision"},
		{"/v1/embeddingsx", "main"},
		{"/v1/rerankx", "main"},
	}
	for _, tt := range tests {
		if got := RoleForPath(tt.path); got != tt.want {
			t.Errorf("RoleForPath(%q) = %q, want %q", tt.path, got, tt.want)
		}
	}
}

func TestJoinURLPath(t *testing.T) {
	t.Parallel()
	base := &url.URL{Path: "/base"}
	request := &url.URL{Path: "/v1/files/a/b", RawPath: "/v1/files/a%2Fb"}

	path, rawPath := JoinURLPath(base, request)

	if path != "/base/v1/files/a/b" {
		t.Fatalf("path = %q, want /base/v1/files/a/b", path)
	}
	if rawPath != "/base/v1/files/a%2Fb" {
		t.Fatalf("rawPath = %q, want /base/v1/files/a%%2Fb", rawPath)
	}
}
