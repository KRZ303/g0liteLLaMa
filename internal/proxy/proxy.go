package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"g0litellama/internal/proxyroute"
)

var ErrInvalidUpstreamTarget = errors.New("invalid upstream target")

var (
	ErrRunnerTargetRedirect          = errors.New("targeted runner redirect rejected")
	ErrRunnerTargetResponseTooLarge  = errors.New("targeted runner response too large")
	ErrRunnerTargetMalformedResponse = errors.New("targeted runner response is not valid JSON")
	ErrRunnerTargetUnavailable       = errors.New("targeted runner upstream unavailable")
	ErrRunnerTargetUpstreamStatus    = errors.New("targeted runner upstream returned non-success status")
)

const (
	maxRunnerTargetResponseBytes = 1 << 20
	defaultResponseHeaderTimeout = 30 * time.Second
)

type TargetResolver func(*http.Request) (string, bool)

// Target binds managed model identity to the same selection as its upstream.
type Target struct {
	Upstream string
	Runtime  string
	ModelID  string
	Managed  bool
}

type RunnerTargetResolver func(*http.Request) (Target, bool)
type targetContextKey struct{}

type runnerTargetRoundTripper struct {
	global   http.RoundTripper
	targeted http.RoundTripper
}

func (transport *runnerTargetRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	if IsRunnerTargeted(request.Context()) {
		return transport.targeted.RoundTrip(request)
	}
	return transport.global.RoundTrip(request)
}

type Proxy struct {
	target   *url.URL
	resolver RunnerTargetResolver
	reverse  *httputil.ReverseProxy
	mu       sync.RWMutex
	lastErr  string
}

func New(target string) (*Proxy, error) {
	targetURL, err := ValidateTarget(target)
	if err != nil {
		return nil, err
	}

	proxy := &Proxy{
		target: targetURL,
	}
	reverse := httputil.NewSingleHostReverseProxy(targetURL)
	baseTransport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		baseTransport = &http.Transport{}
	}
	targetedTransport := baseTransport.Clone()
	// Bound the wait for upstream headers without imposing a deadline on a
	// streaming response body after those headers arrive. Global /v1 requests
	// retain the default transport's unbounded response-header wait.
	targetedTransport.ResponseHeaderTimeout = defaultResponseHeaderTimeout
	reverse.Transport = &runnerTargetRoundTripper{
		global:   http.DefaultTransport,
		targeted: targetedTransport,
	}
	reverse.Director = func(req *http.Request) {
		// Client credentials authenticate the caller to this workbench; they
		// must not travel to a runner or external upstream. This matches the
		// concrete-runner path in runner_target.go.
		req.Header.Del("Authorization")
		req.Header.Del("Cookie")
		req.Header.Del("Proxy-Authorization")
		nextTarget, _ := req.Context().Value(targetContextKey{}).(*url.URL)
		if nextTarget == nil {
			nextTarget = targetURL
		}
		req.URL.Scheme = nextTarget.Scheme
		req.URL.Host = nextTarget.Host
		req.URL.User = nil
		req.URL.Path, req.URL.RawPath = proxyroute.JoinURLPath(nextTarget, req.URL)
		req.Host = nextTarget.Host
	}
	reverse.ErrorHandler = func(w http.ResponseWriter, request *http.Request, err error) {
		if IsRunnerTargeted(request.Context()) {
			proxy.recordError(ErrRunnerTargetUnavailable)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			body := `{"error":"runner upstream unavailable","code":"runner_upstream_error"}`
			if isDecisionGatewayTarget(request.Context()) {
				body = `{"error":{"message":"runner upstream unavailable","type":"api_error","param":null,"code":"runner_upstream_error"}}`
			}
			_, _ = io.WriteString(w, body+"\n")
			return
		}
		proxy.recordError(err)
		http.Error(w, "upstream litert-lm server unavailable", http.StatusBadGateway)
	}
	reverse.ModifyResponse = func(response *http.Response) error {
		for name := range response.Header {
			if strings.HasPrefix(strings.ToLower(name), "access-control-") {
				delete(response.Header, name)
			}
		}
		if IsRunnerTargeted(response.Request.Context()) {
			route := runnerTargetRoute(response.Request.Context())
			if response.StatusCode >= http.StatusMultipleChoices && response.StatusCode < http.StatusBadRequest {
				return ErrRunnerTargetRedirect
			}
			if route == RunnerRouteDecision && response.StatusCode == http.StatusBadRequest {
				setDecisionRejection(response)
			} else if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
				return ErrRunnerTargetUpstreamStatus
			} else if !runnerTargetStream(response.Request.Context()) {
				if err := validateRunnerTargetResponse(response, route); err != nil {
					return err
				}
			}
		}
		proxy.clearError()
		return nil
	}
	proxy.reverse = reverse

	return proxy, nil
}

func setDecisionRejection(response *http.Response) {
	if response.Body != nil {
		_ = response.Body.Close()
	}
	body := `{"error":"runner rejected the decision request","code":"bad_request"}`
	if isDecisionGatewayTarget(response.Request.Context()) {
		body = `{"error":{"message":"runner rejected the decision request","type":"invalid_request_error","param":null,"code":"bad_request"}}`
	}
	response.Body = io.NopCloser(strings.NewReader(body))
	response.ContentLength = int64(len(body))
	response.Header.Set("Content-Type", "application/json")
	response.Header.Set("Content-Length", strconv.Itoa(len(body)))
	response.Header.Del("Content-Encoding")
}

func validateRunnerTargetResponse(response *http.Response, route RunnerRoute) error {
	if response.Body == nil {
		return ErrRunnerTargetMalformedResponse
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxRunnerTargetResponseBytes+1))
	if err != nil {
		return fmt.Errorf("read targeted runner response: %w", err)
	}
	if len(body) > maxRunnerTargetResponseBytes {
		return ErrRunnerTargetResponseTooLarge
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') || !json.Valid(trimmed) {
		return ErrRunnerTargetMalformedResponse
	}
	if route == RunnerRouteRerank && !validRunnerRerankResponse(trimmed) {
		return ErrRunnerTargetMalformedResponse
	}
	if route == RunnerRouteDecision {
		var decision struct {
			Answers map[string]json.RawMessage `json:"answers"`
		}
		if json.Unmarshal(trimmed, &decision) != nil || len(decision.Answers) == 0 {
			return ErrRunnerTargetMalformedResponse
		}
	}
	response.Body = io.NopCloser(bytes.NewReader(body))
	response.ContentLength = int64(len(body))
	response.Header.Set("Content-Length", fmt.Sprintf("%d", len(body)))
	return nil
}

func validRunnerRerankResponse(body []byte) bool {
	var response struct {
		Model   *string `json:"model"`
		Results *[]struct {
			Index          *int     `json:"index"`
			RelevanceScore *float64 `json:"relevance_score"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &response); err != nil || response.Model == nil || response.Results == nil {
		return false
	}
	for _, result := range *response.Results {
		if result.Index == nil || *result.Index < 0 || result.RelevanceScore == nil {
			return false
		}
	}
	return true
}

func (p *Proxy) SetTargetResolver(resolver TargetResolver) {
	if resolver == nil {
		p.SetRunnerTargetResolver(nil)
		return
	}
	p.SetRunnerTargetResolver(func(r *http.Request) (Target, bool) {
		upstream, ok := resolver(r)
		return Target{Upstream: upstream}, ok
	})
}

func (p *Proxy) SetRunnerTargetResolver(resolver RunnerTargetResolver) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.resolver = resolver
	p.lastErr = ""
}

// SetTransport replaces the underlying reverse proxy's transport. Use this to
// wire custom round trippers (e.g. for observation) without replacing the
// entire Proxy.
func (p *Proxy) SetTransport(transport http.RoundTripper) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// Callers layer observation by replacing the whole transport and reading
	// it back via Transport(); preserve that contract.
	p.reverse.Transport = transport
}

func (p *Proxy) Transport() http.RoundTripper {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.reverse.Transport
}

func (p *Proxy) TargetForPath(path string) string {
	target, err := p.TargetForPathURL(path)
	if err != nil {
		return ""
	}
	return target.String()
}

func (p *Proxy) TargetForPathURL(path string) (*url.URL, error) {
	return p.targetForRequest(&http.Request{URL: &url.URL{Path: path}})
}

func (p *Proxy) HasTargetForPath(path string) bool {
	p.mu.RLock()
	resolver := p.resolver
	hasFallback := p.target != nil
	p.mu.RUnlock()

	if resolver == nil {
		return hasFallback
	}
	_, ok := resolver(&http.Request{URL: &url.URL{Path: path}})
	return ok
}

// ResolveTarget resolves one request's selected route for validation and forwarding.
func (p *Proxy) ResolveTarget(r *http.Request) (*url.URL, bool, error) {
	target, _, available, err := p.ResolveRunnerTarget(r)
	return target, available, err
}

// ResolveRunnerTarget freezes model identity and URL in one resolver call.
func (p *Proxy) ResolveRunnerTarget(r *http.Request) (*url.URL, Target, bool, error) {
	p.mu.RLock()
	resolver := p.resolver
	fallback := *p.target
	p.mu.RUnlock()
	if resolver == nil {
		return &fallback, Target{Upstream: fallback.String()}, true, nil
	}
	selected, ok := resolver(r)
	if !ok {
		return nil, Target{}, false, nil
	}
	if selected.Upstream == "" {
		return nil, selected, true, ErrInvalidUpstreamTarget
	}
	target, err := ValidateTarget(selected.Upstream)
	return target, selected, true, err
}

// ServeResolvedTarget forwards with a target already selected by ResolveTarget.
func (p *Proxy) ServeResolvedTarget(w http.ResponseWriter, r *http.Request, target *url.URL) {
	p.reverse.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), targetContextKey{}, target)))
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	target, err := p.targetForRequest(r)
	if err != nil {
		p.recordError(err)
		http.Error(w, ErrInvalidUpstreamTarget.Error(), http.StatusBadGateway)
		return
	}
	p.ServeResolvedTarget(w, r, target)
}

func (p *Proxy) LastError() string {
	p.mu.RLock()
	defer p.mu.RUnlock()

	return p.lastErr
}

func (p *Proxy) targetForRequest(r *http.Request) (*url.URL, error) {
	target, available, err := p.ResolveTarget(r)
	if !available {
		fallback := *p.target
		return &fallback, nil
	}
	return target, err
}

func ValidateTarget(target string) (*url.URL, error) {
	raw := strings.TrimSpace(target)
	targetURL, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%w %q: %v", ErrInvalidUpstreamTarget, raw, err)
	}
	if targetURL.Scheme == "" {
		return nil, fmt.Errorf("%w %q: missing scheme", ErrInvalidUpstreamTarget, raw)
	}
	if targetURL.Hostname() == "" {
		return nil, fmt.Errorf("%w %q: missing host", ErrInvalidUpstreamTarget, raw)
	}
	if port := targetURL.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf("%w %q: invalid port", ErrInvalidUpstreamTarget, raw)
		}
	}
	switch targetURL.Scheme {
	case "http", "https":
	default:
		return nil, fmt.Errorf("%w %q: unsupported scheme %q", ErrInvalidUpstreamTarget, raw, targetURL.Scheme)
	}
	return targetURL, nil
}

func (p *Proxy) recordError(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.lastErr = err.Error()
}

func (p *Proxy) clearError() {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.lastErr = ""
}
