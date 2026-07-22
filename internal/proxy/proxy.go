package proxy

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"g0litellama/internal/proxyroute"
)

var ErrInvalidUpstreamTarget = errors.New("invalid upstream target")

type TargetResolver func(*http.Request) (string, bool)
type targetContextKey struct{}

type Proxy struct {
	target   *url.URL
	resolver TargetResolver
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
	reverse.Director = func(req *http.Request) {
		nextTarget, _ := req.Context().Value(targetContextKey{}).(*url.URL)
		if nextTarget == nil {
			nextTarget = targetURL
		}
		req.URL.Scheme = nextTarget.Scheme
		req.URL.Host = nextTarget.Host
		req.URL.Path, req.URL.RawPath = proxyroute.JoinURLPath(nextTarget, req.URL)
		req.Host = nextTarget.Host
	}
	reverse.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, err error) {
		proxy.recordError(err)
		http.Error(w, "upstream litert-lm server unavailable", http.StatusBadGateway)
	}
	reverse.ModifyResponse = func(*http.Response) error {
		proxy.clearError()
		return nil
	}
	proxy.reverse = reverse

	return proxy, nil
}

func (p *Proxy) SetTargetResolver(resolver TargetResolver) {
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

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	target, err := p.targetForRequest(r)
	if err != nil {
		p.recordError(err)
		http.Error(w, ErrInvalidUpstreamTarget.Error(), http.StatusBadGateway)
		return
	}
	p.reverse.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), targetContextKey{}, target)))
}

func (p *Proxy) LastError() string {
	p.mu.RLock()
	defer p.mu.RUnlock()

	return p.lastErr
}

func (p *Proxy) targetForRequest(r *http.Request) (*url.URL, error) {
	p.mu.RLock()
	resolver := p.resolver
	fallback := *p.target
	p.mu.RUnlock()

	if resolver == nil {
		return &fallback, nil
	}

	target, ok := resolver(r)
	if !ok || target == "" {
		return &fallback, nil
	}

	targetURL, err := ValidateTarget(target)
	if err != nil {
		return nil, err
	}

	return targetURL, nil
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
