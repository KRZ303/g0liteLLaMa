package proxyroute

import (
	"net/url"
	"strings"
)

const (
	RoleMain      = "main"
	RoleEmbedding = "embedding"
	RoleReranking = "reranking"
	RoleDecision  = "decision"
	DecisionPath  = "/v1/systemone"
)

func RoleForPath(path string) string {
	switch {
	case path == "/v1/embeddings" || strings.HasPrefix(path, "/v1/embeddings/"):
		return RoleEmbedding
	case path == "/v1/rerank" || strings.HasPrefix(path, "/v1/rerank/"):
		return RoleReranking
	case path == DecisionPath:
		return RoleDecision
	default:
		return RoleMain
	}
}

func JoinURLPath(a, b *url.URL) (string, string) {
	if a.RawPath == "" && b.RawPath == "" {
		return joinPath(a.Path, b.Path), ""
	}
	return joinPath(a.Path, b.Path), joinPath(a.EscapedPath(), b.EscapedPath())
}

func joinPath(a, b string) string {
	aslash := strings.HasSuffix(a, "/")
	bslash := strings.HasPrefix(b, "/")
	switch {
	case aslash && bslash:
		return a + b[1:]
	case !aslash && !bslash:
		return a + "/" + b
	}
	return a + b
}
