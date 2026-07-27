package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync/atomic"

	"g0litellama/internal/proxy"
	"g0litellama/internal/proxyroute"
	"g0litellama/internal/store"
)

var correlationIDReader = rand.Reader.Read

// ObservingRoundTripper wraps an http.RoundTripper and dispatches proxy
// observation actions into a store.CommandBus for every proxied request and
// response. Dispatch is synchronous so replay order matches proxy stream order.
type ObservingRoundTripper struct {
	inner      http.RoundTripper
	commandBus *store.CommandBus
}

// NewObservingRoundTripper returns a RoundTripper that observes all requests
// and responses passing through inner. When commandBus is nil the observer
// is a no-op pass-through.
func NewObservingRoundTripper(inner http.RoundTripper, commandBus *store.CommandBus) *ObservingRoundTripper {
	return &ObservingRoundTripper{inner: inner, commandBus: commandBus}
}

func (s *Server) wireProxyObservation() {
	if s.commandBus == nil || s.proxy == nil {
		return
	}
	transport := s.proxy.Transport()
	if transport == nil {
		transport = http.DefaultTransport
	}
	if _, ok := transport.(*ObservingRoundTripper); ok {
		return
	}
	s.proxy.SetTransport(NewObservingRoundTripper(transport, s.commandBus))
}

// RoundTrip dispatches a request-start observation, forwards the request to
// the inner transport, and wraps the response body to capture streaming chunks.
func (o *ObservingRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	if o.commandBus == nil || o.inner == nil {
		if o.inner != nil {
			return o.inner.RoundTrip(r)
		}
		return http.DefaultTransport.RoundTrip(r)
	}

	cid, err := newCorrelationID()
	if err != nil {
		return nil, err
	}
	role := proxyroute.RoleForPath(r.URL.Path)

	o.dispatchRequestStart(r, cid, role)

	resp, err := o.inner.RoundTrip(r)
	if err != nil {
		observedError := err
		if proxy.IsRunnerTargeted(r.Context()) {
			observedError = proxy.ErrRunnerTargetUnavailable
		}
		o.dispatchError(cid, observedError)
		return resp, err
	}

	// Wrap the response body to capture chunks as they stream through.
	if resp.Body != nil {
		resp.Body = &observingBody{
			body:          resp.Body,
			commandBus:    o.commandBus,
			correlationID: cid,
			statusCode:    resp.StatusCode,
			contentType:   resp.Header.Get("Content-Type"),
		}
	}
	return resp, nil
}

func (o *ObservingRoundTripper) dispatchRequestStart(r *http.Request, cid store.ActionID, role string) {
	payload := store.ProxyRequestStartPayload{
		Method:   r.Method,
		Path:     r.URL.Path,
		Role:     role,
		Targeted: proxy.IsRunnerTargeted(r.Context()),
	}
	rawPayload, ok := marshalObservationPayload(payload)
	if !ok {
		return
	}
	env := store.ActionEnvelope{
		Type:          store.ActionTypeProxyRequestStart,
		Source:        store.SourceOpenAI,
		CorrelationID: cid,
		Payload:       rawPayload,
	}
	dispatchProxyObservation(o.commandBus, r.Context(), env)
}

func (o *ObservingRoundTripper) dispatchError(cid store.ActionID, err error) {
	payload := store.ProxyResponseErrorPayload{
		CorrelationID: string(cid),
		Error:         err.Error(),
	}
	rawPayload, ok := marshalObservationPayload(payload)
	if !ok {
		return
	}
	env := store.ActionEnvelope{
		Type:          store.ActionTypeProxyResponseError,
		Source:        store.SourceOpenAI,
		CorrelationID: cid,
		Payload:       rawPayload,
	}
	dispatchProxyObservation(o.commandBus, context.Background(), env)
}

// observingBody wraps an io.ReadCloser and records response aggregate counters.
// Close dispatches the terminal response-end observation once.
type observingBody struct {
	body          io.ReadCloser
	commandBus    *store.CommandBus
	correlationID store.ActionID
	statusCode    int
	contentType   string
	totalBytes    atomic.Int64
	chunkCount    atomic.Int64
	closed        atomic.Bool
}

func (o *observingBody) Read(p []byte) (int, error) {
	n, err := o.body.Read(p)
	if n > 0 {
		o.totalBytes.Add(int64(n))
		o.chunkCount.Add(1)
	}
	return n, err
}

func (o *observingBody) Close() error {
	err := o.body.Close()
	if o.closed.CompareAndSwap(false, true) {
		payload := store.ProxyResponseEndPayload{
			CorrelationID: string(o.correlationID),
			StatusCode:    o.statusCode,
			ContentType:   o.contentType,
			TotalBytes:    int(o.totalBytes.Load()),
			ChunkCount:    int(o.chunkCount.Load()),
		}
		rawPayload, ok := marshalObservationPayload(payload)
		if !ok {
			return err
		}
		env := store.ActionEnvelope{
			Type:          store.ActionTypeProxyResponseEnd,
			Source:        store.SourceOpenAI,
			CorrelationID: o.correlationID,
			Payload:       rawPayload,
		}
		dispatchProxyObservation(o.commandBus, context.Background(), env)
	}
	return err
}

func dispatchProxyObservation(commandBus *store.CommandBus, requestCtx context.Context, env store.ActionEnvelope) {
	if commandBus == nil {
		return
	}
	if _, err := commandBus.Dispatch(proxyObservationDispatchContext(requestCtx), env); err != nil {
		log.Printf("proxy observation dispatch %s failed: %v", env.Type, err)
	}
}

// proxyObservationDispatchContext intentionally detaches persistence from the
// proxied request lifetime. A canceled client must not erase observation order
// for traffic that already reached the proxy or response body close path.
func proxyObservationDispatchContext(context.Context) context.Context {
	return context.Background()
}

func newCorrelationID() (store.ActionID, error) {
	b := make([]byte, 16)
	n, err := correlationIDReader(b)
	if err != nil {
		return "", err
	}
	if n != len(b) {
		return "", fmt.Errorf("read %d random bytes, want %d", n, len(b))
	}
	return store.ActionID(hex.EncodeToString(b)), nil
}

func marshalObservationPayload(v any) (json.RawMessage, bool) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, false
	}
	return data, true
}
