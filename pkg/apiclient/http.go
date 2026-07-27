package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// DefaultRequestTimeout bounds a single unary JSON request. A core that accepts
// the connection and then stops answering must not be able to block a caller
// forever (it would freeze the TUI event loop).
const DefaultRequestTimeout = 10 * time.Second

// defaultHTTPClient is the shared bounded client used for unary JSON requests.
// Streaming transports (SSE, WebSocket) deliberately use their own untimed
// client: see defaultStreamingHTTPClient in sse.go.
var defaultHTTPClient = &http.Client{Timeout: DefaultRequestTimeout}

// Client is a public JSON HTTP client for the g0liteLLaMa native API.
//
// It resolves request paths against a configured base origin, enforces a
// max-response-bytes cap, and decodes standardized API error envelopes
// into typed APIError values.
type Client struct {
	httpClient   *http.Client
	baseURL      *url.URL
	maxRespBytes int
}

// ClientOptions configures the API client.
type ClientOptions struct {
	// BaseOrigin is the HTTP origin, e.g. "http://127.0.0.1:9379".
	BaseOrigin string
	// HTTPClient is an optional *http.Client; defaults to a shared client with
	// DefaultRequestTimeout.
	HTTPClient *http.Client
	// MaxResponseBytes caps response body reads; defaults to DefaultMaxResponseBytes.
	MaxResponseBytes int
}

// NewClient creates a new API client.
func NewClient(opts ClientOptions) (*Client, error) {
	if opts.BaseOrigin == "" {
		return nil, fmt.Errorf("apiclient: base origin is required")
	}
	base, err := parseBaseOrigin(opts.BaseOrigin)
	if err != nil {
		return nil, fmt.Errorf("apiclient: %w", err)
	}
	hc := opts.HTTPClient
	if hc == nil {
		hc = defaultHTTPClient
	}
	maxBytes := opts.MaxResponseBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxResponseBytes
	}
	return &Client{
		httpClient:   hc,
		baseURL:      base,
		maxRespBytes: maxBytes,
	}, nil
}

func parseBaseOrigin(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid base origin %q: %w", raw, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("base origin scheme must be http or https: %q", raw)
	}
	if u.User != nil {
		return nil, fmt.Errorf("base origin must not contain credentials: %q", raw)
	}
	if u.Path != "" && u.Path != "/" {
		return nil, fmt.Errorf("base origin must not contain a path: %q", raw)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("base origin must not contain query or fragment: %q", raw)
	}
	return u, nil
}

// Request sends a JSON request and returns the decoded response body.
// Path is resolved against the configured base origin.
// If body is non-nil it is JSON-encoded as the request body.
func (c *Client) Request(ctx context.Context, method, path string, body any) (*http.Response, []byte, error) {
	reqURL, err := c.resolveURL(path)
	if err != nil {
		return nil, nil, err
	}

	var reqBody io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, nil, fmt.Errorf("apiclient: marshal request: %w", err)
		}
		reqBody = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(ctx, method, reqURL, reqBody)
	if err != nil {
		return nil, nil, fmt.Errorf("apiclient: create request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("apiclient: %w", err)
	}

	respBytes, err := readBounded(resp, c.maxRespBytes)
	if err != nil {
		resp.Body.Close()
		return resp, nil, err
	}
	resp.Body.Close()

	if !isSuccess(resp.StatusCode) {
		return resp, respBytes, decodeAPIError(resp.StatusCode, respBytes)
	}

	return resp, respBytes, nil
}

// RequestJSON sends a JSON request, decodes a successful JSON response into
// the provided result pointer, and returns the raw bytes. On non-2xx status
// it returns the decoded *APIError.
func (c *Client) RequestJSON(ctx context.Context, method, path string, reqBody any, result any) ([]byte, error) {
	_, respBytes, err := c.Request(ctx, method, path, reqBody)
	if err != nil {
		return respBytes, err
	}
	if result == nil {
		return respBytes, nil
	}
	if err := json.Unmarshal(respBytes, result); err != nil {
		return respBytes, fmt.Errorf("apiclient: decode response: %w", err)
	}
	return respBytes, nil
}

// RequestBytes sends a JSON request and returns the raw response bytes.
// On non-2xx it returns a decoded *APIError.
func (c *Client) RequestBytes(ctx context.Context, method, path string, reqBody any) ([]byte, error) {
	_, respBytes, err := c.Request(ctx, method, path, reqBody)
	return respBytes, err
}

// BaseURL returns the configured base URL.
func (c *Client) BaseURL() string {
	return c.baseURL.String()
}

func (c *Client) resolveURL(path string) (string, error) {
	resolved, err := c.baseURL.Parse(path)
	if err != nil {
		return "", fmt.Errorf("apiclient: resolve path %q: %w", path, err)
	}
	if resolved.Host != c.baseURL.Host || resolved.Scheme != c.baseURL.Scheme {
		return "", fmt.Errorf("apiclient: path %q escapes base origin", path)
	}
	return resolved.String(), nil
}

func readBounded(resp *http.Response, maxBytes int) ([]byte, error) {
	if cl := resp.ContentLength; cl > int64(maxBytes) {
		return nil, &APIError{
			StatusCode: resp.StatusCode,
			Message:    fmt.Sprintf("response body exceeds %d bytes", maxBytes),
			Code:       "response_too_large",
		}
	}
	limited := io.LimitReader(resp.Body, int64(maxBytes)+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return data, err
	}
	if len(data) > maxBytes {
		return nil, &APIError{
			StatusCode: resp.StatusCode,
			Message:    fmt.Sprintf("response body exceeds %d bytes", maxBytes),
			Code:       "response_too_large",
		}
	}
	return data, nil
}

func isSuccess(code int) bool {
	return code >= 200 && code < 300
}
