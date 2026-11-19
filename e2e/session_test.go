package e2e

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"testing"
	"time"

	"g0litellama/internal/proxy"
	"g0litellama/internal/server"
	"g0litellama/pkg/apiclient"
)

func TestRuntimeHarnessSignsInForHTTPAndWebSocket(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("core forwarded authentication to the runner")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[]}`)
	}))
	defer upstream.Close()
	p, err := proxy.New(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	store, password, err := createRuntimeAccount(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	core := server.New(server.Options{Account: store, Proxy: p})
	defer core.Close()
	api := httptest.NewServer(core.Handler())
	defer api.Close()
	client, err := loginRuntimeAccount(t.Context(), api.URL, password, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	payload := map[string]any{"input": "test"}
	if _, _, err := postJSONWithReceipt(t.Context(), client, api.URL+"/v1/embeddings", payload); err != nil {
		t.Fatal(err)
	}
	opened := make(chan struct{}, 1)
	subscription, err := apiclient.SubscribeLogsAndStatus(apiclient.WebSocketOptions{
		BaseOrigin: api.URL,
		CookieJar:  client.Jar,
		OnState: func(state apiclient.WSConnectionState) {
			if state == apiclient.WSOpen {
				select {
				case opened <- struct{}{}:
				default:
				}
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { subscription.Stop(); <-subscription.Done() }()
	select {
	case <-opened:
	case <-time.After(5 * time.Second):
		t.Fatal("authenticated WebSocket upgrade did not complete")
	}
	t.Run("Bun tunnel", func(t *testing.T) {
		if _, err := exec.LookPath("bun"); err != nil {
			t.Skip("Bun is required for the runtime WebSocket tunnel")
		}
		var exchanges []multimodalEmbeddingExchange
		multimodalEmbeddingWS(t, t.Context(), client, api.URL, "/v1/embeddings", payload, &exchanges)
	})
}
