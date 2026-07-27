package proxy

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

type RunnerRoute string

type runnerTargetContextKey struct{}

type runnerTargetMetadata struct {
	stream bool
	route  RunnerRoute
}

const (
	RunnerRouteChat       RunnerRoute = "chat"
	RunnerRouteEmbeddings RunnerRoute = "embeddings"
	RunnerRouteRerank     RunnerRoute = "rerank"
)

func (route RunnerRoute) path() (string, error) {
	switch route {
	case RunnerRouteChat:
		return "/v1/chat/completions", nil
	case RunnerRouteEmbeddings:
		return "/v1/embeddings", nil
	case RunnerRouteRerank:
		return "/v1/rerank", nil
	default:
		return "", fmt.Errorf("unsupported runner route %q", route)
	}
}

// ServeRunnerTarget proxies one request to a fixed inference path on a
// server-selected target. The incoming URL can select neither path nor host.
func (p *Proxy) ServeRunnerTarget(w http.ResponseWriter, r *http.Request, target string, route RunnerRoute, stream bool) error {
	targetURL, err := ValidateTarget(target)
	if err != nil {
		return err
	}
	path, err := route.path()
	if err != nil {
		return err
	}
	ctx := context.WithValue(r.Context(), targetContextKey{}, targetURL)
	ctx = context.WithValue(ctx, runnerTargetContextKey{}, runnerTargetMetadata{stream: stream, route: route})
	request := r.Clone(ctx)
	request.URL = cloneRequestURL(r.URL)
	request.Header = r.Header.Clone()
	request.Header.Del("Cookie")
	request.Header.Del("Authorization")
	request.Header.Del("Proxy-Authorization")
	request.URL.Path = path
	request.URL.RawPath = ""
	request.URL.RawQuery = ""
	request.RequestURI = ""
	p.reverse.ServeHTTP(w, request)
	return nil
}

// IsRunnerTargeted reports whether ctx belongs to a fixed concrete-runner
// request. Observers use it to retain aggregates without creating a duplicate
// chat session.
func IsRunnerTargeted(ctx context.Context) bool {
	_, ok := ctx.Value(runnerTargetContextKey{}).(runnerTargetMetadata)
	return ok
}

func runnerTargetStream(ctx context.Context) bool {
	metadata, ok := ctx.Value(runnerTargetContextKey{}).(runnerTargetMetadata)
	return ok && metadata.stream
}

func runnerTargetRoute(ctx context.Context) RunnerRoute {
	metadata, _ := ctx.Value(runnerTargetContextKey{}).(runnerTargetMetadata)
	return metadata.route
}

func cloneRequestURL(source *url.URL) *url.URL {
	if source == nil {
		return &url.URL{}
	}
	copy := *source
	return &copy
}
