package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWebSocketAPIRequestRunsMultimodal(t *testing.T) {
	t.Parallel()

	var captured MultimodalRunRequest
	handler := New(Options{
		MultimodalRunner: func(
			_ context.Context,
			request MultimodalRunRequest,
		) (MultimodalRunResponse, error) {
			captured = request
			if len(request.AttachmentPaths) != 1 {
				t.Errorf("attachment paths = %d, want 1", len(request.AttachmentPaths))
			}
			return MultimodalRunResponse{Text: "image summary"}, nil
		},
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	requestBody := `{"prompt":"Describe","modelId":"gemma4-e2b","backend":"gpu","huggingfaceToken":"hf_secret","attachments":[{"name":"sample.txt","dataBase64":"aGVsbG8="}]}`
	client.WriteJSON(t, map[string]any{
		"type":       "api.request",
		"id":         "request-1",
		"method":     "POST",
		"path":       "/g0litellama/v1/multimodal",
		"headers":    map[string]string{"content-type": "application/json"},
		"bodyBase64": base64.StdEncoding.EncodeToString([]byte(requestBody)),
	})

	var start struct {
		Type   string `json:"type"`
		ID     string `json:"id"`
		Status int    `json:"status"`
	}
	client.ReadJSON(t, &start)
	if start.Type != "api.response.start" || start.Status != http.StatusOK {
		t.Fatalf("start envelope = %#v", start)
	}
	var chunk struct {
		Type       string `json:"type"`
		ID         string `json:"id"`
		DataBase64 string `json:"dataBase64"`
	}
	client.ReadJSON(t, &chunk)
	if chunk.Type != "api.response.chunk" || chunk.ID != "request-1" {
		t.Fatalf("chunk envelope = %#v", chunk)
	}
	body, err := base64.StdEncoding.DecodeString(chunk.DataBase64)
	if err != nil {
		t.Fatalf("decode chunk: %v", err)
	}
	var response MultimodalRunResponse
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Text != "image summary" {
		t.Fatalf("response text = %q", response.Text)
	}
	var end struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	}
	client.ReadJSON(t, &end)
	if end.Type != "api.response.end" || end.ID != "request-1" {
		t.Fatalf("end envelope = %#v", end)
	}
	if captured.Prompt != "Describe" || captured.ModelID != "gemma4-e2b" || captured.Backend != "gpu" {
		t.Fatalf("captured request = %#v", captured)
	}
	if captured.HuggingFaceToken != "hf_secret" {
		t.Fatalf("hugging face token = %q", captured.HuggingFaceToken)
	}
}

func TestServerCloseWaitsForWebSocketAPIRequest(t *testing.T) {
	started := make(chan struct{})
	cancelled := make(chan struct{})
	release := make(chan struct{})
	srv := New(Options{
		MultimodalRunner: func(ctx context.Context, _ MultimodalRunRequest) (MultimodalRunResponse, error) {
			close(started)
			<-ctx.Done()
			close(cancelled)
			<-release
			return MultimodalRunResponse{}, ctx.Err()
		},
	})
	httpServer := httptest.NewServer(srv.Handler())
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")

	client.WriteJSON(t, map[string]any{
		"type":       "api.request",
		"id":         "request-1",
		"method":     "POST",
		"path":       "/g0litellama/v1/multimodal",
		"bodyBase64": base64.StdEncoding.EncodeToString([]byte(`{"prompt":"wait"}`)),
	})
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("websocket API request did not start")
	}

	closeDone := make(chan struct{})
	go func() {
		srv.Close()
		close(closeDone)
	}()
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("websocket API request was not cancelled")
	}
	select {
	case <-closeDone:
		t.Fatal("Server.Close returned before websocket API request exited")
	default:
	}
	close(release)
	select {
	case <-closeDone:
	case <-time.After(time.Second):
		t.Fatal("Server.Close did not return after websocket API request exited")
	}
}

func TestWebSocketMultimodalAPIRequestUsesDirectHTTPLimits(t *testing.T) {
	var calls int
	srv := New(Options{
		MultimodalRunner: func(
			_ context.Context,
			request MultimodalRunRequest,
		) (MultimodalRunResponse, error) {
			calls++
			if len(request.AttachmentPaths) != 1 {
				t.Fatalf("attachment paths = %#v, want one", request.AttachmentPaths)
			}
			return MultimodalRunResponse{Text: "ok"}, nil
		},
	})
	requestPath, err := parseWebSocketAPIPath("/g0litellama/v1/multimodal")
	if err != nil {
		t.Fatalf("parse path: %v", err)
	}

	body := []byte(multimodalTestBody(maxMultimodalAttachmentBytes))
	if len(body) > maxMultimodalRequestBytes {
		t.Fatalf("test body = %d bytes, cap = %d", len(body), maxMultimodalRequestBytes)
	}
	response := srv.nativeWebSocketAPIResponse(
		context.Background(),
		http.MethodPost,
		requestPath,
		map[string]string{"content-type": "application/json"},
		body,
	)
	if response.status != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", response.status, http.StatusOK, string(response.body))
	}
	if calls != 1 {
		t.Fatalf("runner calls = %d, want 1", calls)
	}

	response = srv.nativeWebSocketAPIResponse(
		context.Background(),
		http.MethodPost,
		requestPath,
		map[string]string{"content-type": "application/json"},
		[]byte(multimodalTestBody(maxMultimodalAttachmentBytes+1)),
	)
	if response.status != http.StatusBadRequest {
		t.Fatalf("oversized attachment status = %d, want %d", response.status, http.StatusBadRequest)
	}

	oversizedBody := []byte(`{"prompt":"` + strings.Repeat("x", maxMultimodalRequestBytes) + `"}`)
	response = srv.nativeWebSocketAPIResponse(
		context.Background(),
		http.MethodPost,
		requestPath,
		map[string]string{"content-type": "application/json"},
		oversizedBody,
	)
	if response.status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status = %d, want %d: %s", response.status, http.StatusRequestEntityTooLarge, string(response.body))
	}
	if strings.Contains(string(response.body), "decode multimodal request") {
		t.Fatalf("body = %q, want MaxBytesError-specific response", response.body)
	}
}

func TestWebSocketAPIRequestReportsMultimodalSizeErrors(t *testing.T) {
	handler := New(Options{
		MultimodalRunner: func(
			context.Context,
			MultimodalRunRequest,
		) (MultimodalRunResponse, error) {
			t.Fatal("runner should not be called")
			return MultimodalRunResponse{}, nil
		},
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	for _, tc := range []struct {
		id         string
		body       string
		wantStatus int
		wantBody   string
	}{
		{
			id:         "oversized-attachment",
			body:       multimodalTestBody(maxMultimodalAttachmentBytes + 1),
			wantStatus: http.StatusBadRequest,
			wantBody:   "attachment 1 is too large",
		},
		{
			id:         "oversized-body",
			body:       `{"prompt":"` + strings.Repeat("x", maxMultimodalRequestBytes) + `"}`,
			wantStatus: http.StatusRequestEntityTooLarge,
			wantBody:   "request body too large",
		},
	} {
		client.WriteJSON(t, map[string]any{
			"type":       "api.request",
			"id":         tc.id,
			"method":     http.MethodPost,
			"path":       "/g0litellama/v1/multimodal",
			"headers":    map[string]string{"content-type": "application/json"},
			"bodyBase64": base64.StdEncoding.EncodeToString([]byte(tc.body)),
		})
		response := readAPIResponse(t, client, tc.id)
		if response.status != tc.wantStatus {
			t.Fatalf("%s status = %d, want %d: %s", tc.id, response.status, tc.wantStatus, string(response.body))
		}
		if !strings.Contains(string(response.body), tc.wantBody) {
			t.Fatalf("%s body = %q, want %q", tc.id, response.body, tc.wantBody)
		}
	}
}

func TestWebSocketAPICancelCancelsActiveRequest(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	cancelled := make(chan struct{})
	handler := New(Options{
		MultimodalRunner: func(
			ctx context.Context,
			_ MultimodalRunRequest,
		) (MultimodalRunResponse, error) {
			close(started)
			<-ctx.Done()
			close(cancelled)
			return MultimodalRunResponse{}, ctx.Err()
		},
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	requestBody := `{"prompt":"Describe the audio","attachments":[{"name":"sample.wav","mimeType":"audio/wav","dataBase64":"YXVkaW8="}]}`
	client.WriteJSON(t, map[string]any{
		"type":       "api.request",
		"id":         "request-1",
		"method":     "POST",
		"path":       "/g0litellama/v1/multimodal",
		"bodyBase64": base64.StdEncoding.EncodeToString([]byte(requestBody)),
	})
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("multimodal runner did not start")
	}

	client.WriteJSON(t, map[string]string{"type": "api.cancel", "id": "request-1"})

	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("multimodal runner context was not cancelled")
	}
	var envelope struct {
		Type    string `json:"type"`
		ID      string `json:"id"`
		Message string `json:"message"`
	}
	client.ReadJSON(t, &envelope)
	if envelope.Type != "api.error" || envelope.ID != "request-1" {
		t.Fatalf("cancel error envelope = %#v", envelope)
	}
}
