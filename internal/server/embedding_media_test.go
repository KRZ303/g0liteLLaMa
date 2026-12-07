package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"g0litellama/internal/catalog"
	"g0litellama/internal/proxy"
)

const embeddingPNG = "data:image/png;base64,iVBORw0KGgo="

func embeddingJSON(t *testing.T, value any) []byte {
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func embeddingContentBody(t *testing.T, parts ...any) []byte {
	t.Helper()
	return embeddingJSON(t, map[string]any{"input": []any{map[string]any{"content": parts}}})
}

func TestEmbeddingMediaNormalizationPreservesVectorGrouping(t *testing.T) {
	t.Parallel()
	body := []byte(`{"encoding_format":"float","input":[{"content":[{"type":"text","text":"first"},{"type":"image_url","image_url":{"url":"` + embeddingPNG + `"}}]},{"content":[{"type":"text","text":"second"}]}]}`)
	for _, runtime := range []string{"litert", "llamacpp"} {
		t.Run(runtime, func(t *testing.T) {
			modelID := "embeddinggemma2-litert"
			if runtime == "llamacpp" {
				modelID = "embeddinggemma2-gguf"
			}
			got, err := normalizeEmbeddingRequest(body, "application/json; charset=utf-8", proxy.Target{Managed: true, Runtime: runtime, ModelID: modelID})
			if err != nil {
				t.Fatal(err)
			}
			var request map[string]any
			if err := json.Unmarshal(got, &request); err != nil {
				t.Fatal(err)
			}
			input := request["input"].([]any)
			if len(input) != 2 || request["encoding_format"] != "float" || request["model"] != modelID {
				t.Fatalf("normalization lost request fields or vector grouping: %s", got)
			}
			parts := func(item any) []any {
				if runtime == "llamacpp" {
					return item.(map[string]any)["content"].([]any)
				}
				return item.([]any)
			}
			first, second := parts(input[0]), parts(input[1])
			if len(first) != 2 || len(second) != 1 || first[0].(map[string]any)["text"] != "first" || second[0].(map[string]any)["text"] != "second" {
				t.Fatalf("normalization changed part or batch order: %s", got)
			}
			if runtime == "llamacpp" && len(input[0].(map[string]any)) != 1 {
				t.Fatal("llama.cpp canonical wrapper fields were changed")
			}
		})
	}
	for _, body := range []string{`{"input":"plain"}`, `{"input":["first","second"]}`, `{"input":[1,2]}`, `{"input":[[1,2],[3]]}`, `{"input":`, `text body`} {
		got, err := normalizeEmbeddingRequest([]byte(body), "text/plain", proxy.Target{})
		if err != nil || string(got) != body {
			t.Fatalf("legacy request changed: %q => %q, %v", body, got, err)
		}
	}
}

func TestSmallerLiteRTEmbeddingGemmaInputModalities(t *testing.T) {
	t.Parallel()
	text := map[string]any{"type": "text", "text": "bridge"}
	image := map[string]any{"type": "image_url", "image_url": map[string]any{"url": embeddingPNG}}
	audio := map[string]any{"type": "input_audio", "input_audio": map[string]string{"data": "UklGRgAAAABXQVZF", "format": "wav"}}
	video := map[string]any{"type": "input_video", "input_video": map[string]string{"url": "data:video/mp4;base64,AAAADGZ0eXBpc29t"}}
	for _, tc := range []struct {
		name    string
		modelID string
		parts   []any
		reject  bool
	}{
		{"270M text", "embeddinggemma2-270m-litert", []any{text}, false},
		{"270M image", "embeddinggemma2-270m-litert", []any{image}, true},
		{"270M audio", "embeddinggemma2-270m-litert", []any{audio}, true},
		{"270M video", "embeddinggemma2-270m-litert", []any{video}, true},
		{"440M text", "embeddinggemma2-440m-litert", []any{text}, false},
		{"440M text and image", "embeddinggemma2-440m-litert", []any{text, image}, false},
		{"440M audio", "embeddinggemma2-440m-litert", []any{audio}, true},
		{"440M video", "embeddinggemma2-440m-litert", []any{video}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := proxy.Target{Managed: true, Runtime: "litert", ModelID: tc.modelID}
			body, apiErr := normalizeEmbeddingRequest(embeddingContentBody(t, tc.parts...), "application/json", target)
			if tc.reject {
				if apiErr == nil || apiErr.Status != http.StatusBadRequest {
					t.Fatalf("unsupported modality returned %s, %v", body, apiErr)
				}
				return
			}
			want := map[string]any{"model": tc.modelID, "input": []any{tc.parts}}
			var got map[string]any
			if apiErr != nil || json.Unmarshal(body, &got) != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("normalization = %s, %v, want %#v", body, apiErr, want)
			}
		})
	}
}

func TestEmbeddingMediaRejectsInvalidContent(t *testing.T) {
	t.Parallel()
	image := map[string]any{"type": "image_url", "image_url": map[string]string{"url": embeddingPNG}}
	audio := func(data, format string) any {
		return map[string]any{"type": "input_audio", "input_audio": map[string]string{"data": data, "format": format}}
	}
	video := map[string]any{"type": "input_video", "input_video": map[string]string{"url": "data:video/mp4;base64,AAAADGZ0eXBpc29t"}}
	valid := embeddingContentBody(t, image)
	for _, tc := range []struct {
		name string
		body []byte
	}{
		{"unknown wrapper field", []byte(`{"input":[{"content":[{"type":"text","text":"x"}],"url":"https://invalid"}]}`)},
		{"missing wrapper", []byte(`{"input":[{"type":"text","text":"x"}]}`)},
		{"nested parts instead of wrapper", []byte(`{"input":[[{"type":"text","text":"x"}]]}`)},
		{"single wrapper", []byte(`{"input":{"content":[{"type":"text","text":"x"}]}}`)},
		{"empty content", []byte(`{"input":[{"content":[]}]}`)},
		{"mixed batch", []byte(`{"input":[{"content":[{"type":"text","text":"x"}]},"text"]}`)},
		{"empty text", embeddingContentBody(t, map[string]string{"type": "text", "text": ""})},
		{"blank text", embeddingContentBody(t, map[string]string{"type": "text", "text": " \n"})},
		{"mismatched model", bytes.Replace(valid, []byte(`{"input"`), []byte(`{"model":"other","input"`), 1)},
		{"backend override", bytes.Replace(valid, []byte(`{"input"`), []byte(`{"model":"embeddinggemma2-litert,gpu","input"`), 1)},
		{"unknown part", embeddingContentBody(t, map[string]string{"type": "file", "text": "x"})},
		{"multiple values", embeddingContentBody(t, map[string]any{"type": "text", "text": "x", "image_url": map[string]string{"url": embeddingPNG}})},
		{"remote image", embeddingContentBody(t, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "https://example.invalid/image.png"}})},
		{"file image", embeddingContentBody(t, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "file:///tmp/image.png"}})},
		{"WebP image", embeddingContentBody(t, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/webp;base64,UklGRgAAAABXRUJQ"}})},
		{"malformed base64", embeddingContentBody(t, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/png;base64,%%%"}})},
		{"empty base64", embeddingContentBody(t, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/png;base64,"}})},
		{"base64 whitespace", embeddingContentBody(t, map[string]any{"type": "image_url", "image_url": map[string]string{"url": embeddingPNG + "\n"}})},
		{"noncanonical padding bits", embeddingContentBody(t, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/jpeg;base64,/9j="}})},
		{"wrong magic", embeddingContentBody(t, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/jpeg;base64,iVBORw0KGgo="}})},
		{"wrong audio format", embeddingContentBody(t, audio("UklGRgAAAABXQVZF", "mp3"))},
		{"invalid audio magic", embeddingContentBody(t, audio("iVBORw0KGgo=", "wav"))},
		{"audio URL", embeddingContentBody(t, audio("https://example.invalid/audio.wav", "wav"))},
		{"LiteRT video", embeddingContentBody(t, video)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := normalizeEmbeddingRequest(tc.body, "application/json", proxy.Target{Managed: true, Runtime: "litert", ModelID: "embeddinggemma2-litert"})
			if err == nil || err.Status != http.StatusBadRequest || err.Code != ErrCodeBadRequest {
				t.Fatalf("error = %#v, want 400 bad_request", err)
			}
		})
	}
	for _, target := range []proxy.Target{
		{},
		{Managed: false, Runtime: "litert", ModelID: "embeddinggemma2-litert"},
		{Managed: true, Runtime: "litert", ModelID: "embeddinggemma-litert"},
		{Managed: true, Runtime: "llamacpp", ModelID: "embeddinggemma2-litert"},
	} {
		if _, err := normalizeEmbeddingRequest(valid, "application/json", target); err == nil || err.Status != http.StatusBadRequest {
			t.Fatalf("unsupported target %#v accepted: %v", target, err)
		}
	}
	llama := proxy.Target{Managed: true, Runtime: "llamacpp", ModelID: "embeddinggemma2-gguf"}
	if _, err := normalizeEmbeddingRequest(embeddingContentBody(t, video, audio("UklGRgAAAABXQVZF", "wav")), "application/json", llama); err != nil {
		t.Fatalf("llama video/audio rejected: %v", err)
	}
	badDimensions := bytes.Replace(valid, []byte(`{"input"`), []byte(`{"dimensions":256,"input"`), 1)
	if _, err := normalizeEmbeddingRequest(badDimensions, "application/json", llama); err == nil || err.Status != http.StatusBadRequest {
		t.Fatalf("ignored llama dimensions accepted: %v", err)
	}
}

func TestEmbeddingMediaLimits(t *testing.T) {
	target := proxy.Target{Managed: true, Runtime: "litert", ModelID: "embeddinggemma2-litert"}
	parts := make([]any, 17)
	for i := range parts {
		parts[i] = map[string]string{"type": "text", "text": "x"}
	}
	batch := make([]any, 17)
	for i := range batch {
		batch[i] = map[string]any{"content": parts[:1]}
	}
	for _, body := range [][]byte{embeddingContentBody(t, parts...), embeddingJSON(t, map[string]any{"input": batch})} {
		if _, err := normalizeEmbeddingRequest(body, "application/json", target); err == nil || err.Status != http.StatusRequestEntityTooLarge {
			t.Fatalf("structural limit error = %v, want 413", err)
		}
	}
	data := make([]byte, maxEmbeddingMediaBytes/2+1)
	copy(data, []byte("\x89PNG\r\n\x1a\n"))
	image := map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)}}
	if _, err := normalizeEmbeddingRequest(embeddingContentBody(t, image, image), "application/json", target); err == nil || err.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("aggregate decoded limit error = %v, want 413", err)
	}
}

func TestEmbeddingMediaHTTPAndWebSocketParity(t *testing.T) {
	for _, model := range []struct{ runtime, id string }{
		{"litert", "embeddinggemma2-litert"},
		{"llamacpp", "embeddinggemma2-gguf"},
		{"llamacpp", catalog.Qwen3VLEmbeddingID},
	} {
		runtime, modelID := model.runtime, model.id
		for _, mode := range []string{"global-http", "native-http", "global-ws", "native-ws"} {
			t.Run(modelID+"/"+mode, func(t *testing.T) {
				seen := make(chan []byte, 1)
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					body, _ := io.ReadAll(r.Body)
					seen <- body
					for _, header := range []string{"Authorization", "Proxy-Authorization", "Cookie"} {
						if r.Header.Get(header) != "" {
							t.Errorf("credential %s leaked", header)
						}
					}
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, `{"data":[{"index":0,"embedding":[1]}]}`)
				}))
				defer upstream.Close()
				p, err := proxy.New(upstream.URL)
				if err != nil {
					t.Fatal(err)
				}
				var resolutions atomic.Int32
				p.SetRunnerTargetResolver(func(*http.Request) (proxy.Target, bool) {
					resolutions.Add(1)
					return proxy.Target{Upstream: upstream.URL, Runtime: runtime, ModelID: modelID, Managed: true}, true
				})
				runner := RunnerSnapshot{ID: "runner", Runtime: runtime, ModelID: modelID, Role: "embedding", Launch: true, State: "running", Health: "healthy", Upstream: upstream.URL}
				srv := New(Options{Proxy: p, RunnerController: staticRunnerController{snapshot: RunnerSnapshotResponse{Runners: []RunnerSnapshot{runner}}}})
				defer srv.Close()
				httpServer := httptest.NewServer(srv.Handler())
				defer httpServer.Close()
				body := embeddingContentBody(t, map[string]any{"type": "image_url", "image_url": map[string]string{"url": embeddingPNG}})
				if status, response := requestEmbeddingForTest(t, httpServer, mode, body, "application/json"); status != http.StatusOK {
					t.Fatalf("status = %d: %s", status, response)
				}
				want, normalizeErr := normalizeEmbeddingRequest(body, "application/json", proxy.Target{Runtime: runtime, ModelID: modelID, Managed: true})
				if normalizeErr != nil {
					t.Fatal(normalizeErr)
				}
				if got := <-seen; !bytes.Equal(got, want) {
					t.Fatalf("upstream body = %s, want %s", got, want)
				}
				if strings.HasPrefix(mode, "global") && resolutions.Load() != 1 {
					t.Fatalf("route resolved %d times, want once", resolutions.Load())
				}
				if status, _ := requestEmbeddingForTest(t, httpServer, mode, body, "text/plain"); status != http.StatusUnsupportedMediaType {
					t.Fatalf("canonical content type status = %d, want 415", status)
				}
			})
		}
	}
}

func TestQwenVLEmbeddingsFrameTextAndCanonicalMedia(t *testing.T) {
	target := proxy.Target{Runtime: "llamacpp", ModelID: catalog.Qwen3VLEmbeddingID, Managed: true}
	const prefix = "<|im_start|>system\nRepresent the user's input.<|im_end|>\n<|im_start|>user\n"
	const suffix = "<|im_end|>\n<|im_start|>assistant\n"
	body := embeddingJSON(t, map[string]any{"input": []string{"first", "second"}, "dimensions": 2048})
	got, apiErr := normalizeEmbeddingRequest(body, "application/json", target)
	var text struct{ Input []string }
	if apiErr != nil || json.Unmarshal(got, &text) != nil || !reflect.DeepEqual(text.Input, []string{prefix + "first" + suffix, prefix + "second" + suffix}) {
		t.Fatalf("framed text = %s, error %v", got, apiErr)
	}
	video := map[string]any{"type": "input_video", "input_video": map[string]string{"url": "data:video/mp4;base64,AAAADGZ0eXBpc29t"}}
	got, apiErr = normalizeEmbeddingRequest(embeddingContentBody(t, video), "application/json", target)
	var media struct{ Input []embeddingMediaInput }
	if apiErr != nil || json.Unmarshal(got, &media) != nil || len(media.Input) != 1 || len(media.Input[0].Content) != 3 {
		t.Fatalf("framed media = %s, error %v", got, apiErr)
	}
	parts := media.Input[0].Content
	if parts[0].Text == nil || *parts[0].Text != prefix || parts[1].Type != "input_video" || parts[2].Text == nil || *parts[2].Text != suffix {
		t.Fatalf("unexpected part order = %s", got)
	}
	for _, body := range []string{
		`{"input":"text","dimensions":768}`,
		`{"input":[{"content":[{"type":"input_audio","input_audio":{"format":"wav","data":"UklGRgAAAABXQVZF"}}]}]}`,
		`{"content":[{"content":[{"type":"image_url","image_url":{"url":"https://example.invalid/image.png"}}]}]}`,
	} {
		if _, apiErr := normalizeEmbeddingRequest([]byte(body), "application/json", target); apiErr == nil || apiErr.Status != http.StatusBadRequest {
			t.Fatalf("unsupported Qwen request accepted: %s (%v)", body, apiErr)
		}
	}
}

func requestEmbeddingForTest(t *testing.T, server *httptest.Server, mode string, body []byte, contentType string) (int, []byte) {
	t.Helper()
	path := "/v1/embeddings"
	if strings.HasPrefix(mode, "native") {
		path = "/g0litellama/v1/runners/runner/embeddings"
	}
	if strings.HasSuffix(mode, "ws") {
		client := dialTestWebSocket(t, server.URL, "/g0litellama/v1/ws")
		defer client.Close()
		client.WriteJSON(t, map[string]any{"type": "api.request", "id": "embedding", "method": "POST", "path": path,
			"headers":    map[string]string{"content-type": contentType, "authorization": "Bearer private", "proxy-authorization": "Basic private", "cookie": "private"},
			"bodyBase64": base64.StdEncoding.EncodeToString(body)})
		response := readAPIResponse(t, client, "embedding")
		return response.status, response.body
	}
	request, err := http.NewRequest(http.MethodPost, server.URL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Authorization", "Bearer private")
	request.Header.Set("Proxy-Authorization", "Basic private")
	request.Header.Set("Cookie", "private")
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, data
}

func TestEmbeddingGlobalRouteFreezesModelIdentity(t *testing.T) {
	for _, mode := range []string{"global-http", "global-ws"} {
		t.Run(mode, func(t *testing.T) {
			seen := make(chan []byte, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				seen <- body
				_, _ = io.WriteString(w, `{}`)
			}))
			defer upstream.Close()
			p, err := proxy.New(upstream.URL)
			if err != nil {
				t.Fatal(err)
			}
			var resolutions atomic.Int32
			p.SetRunnerTargetResolver(func(*http.Request) (proxy.Target, bool) {
				if resolutions.Add(1) == 1 {
					return proxy.Target{Upstream: upstream.URL, Runtime: "litert", ModelID: "embeddinggemma2-litert", Managed: true}, true
				}
				return proxy.Target{Upstream: "http://127.0.0.1:1", Runtime: "llamacpp", ModelID: "embeddinggemma2-gguf", Managed: true}, true
			})
			srv := New(Options{Proxy: p})
			defer srv.Close()
			httpServer := httptest.NewServer(srv.Handler())
			defer httpServer.Close()
			body := embeddingContentBody(t, map[string]string{"type": "text", "text": "first"})
			if status, response := requestEmbeddingForTest(t, httpServer, mode, body, "application/json"); status != http.StatusOK {
				t.Fatalf("status = %d: %s", status, response)
			}
			var actual map[string]any
			_ = json.Unmarshal(<-seen, &actual)
			want := map[string]any{"model": "embeddinggemma2-litert", "input": []any{[]any{map[string]any{"type": "text", "text": "first"}}}}
			if resolutions.Load() != 1 || !reflect.DeepEqual(actual, want) {
				t.Fatalf("route resolved %d times; body = %#v", resolutions.Load(), actual)
			}
		})
	}
}

func TestEmbeddingHTTPBodyLimitIsSeparateFromNativeControls(t *testing.T) {
	p, err := proxy.New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Options{Proxy: p})
	defer srv.Close()
	request := httptest.NewRequest(http.MethodPost, "/v1/embeddings", strings.NewReader(strings.Repeat("x", maxEmbeddingRequestBytes+1)))
	recorder := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("embedding body limit status = %d: %s", recorder.Code, recorder.Body)
	}
	if maxNativeRequestBytes != 1<<20 || maxWebSocketFrameBytes != 16<<20 {
		t.Fatal("embedding request limit changed an unrelated transport limit")
	}
}

func TestEmbeddingGlobalStandaloneTextPassthrough(t *testing.T) {
	for _, body := range []string{`{"input":"plain"}`, `{"input":["first","second"]}`, `{"input":[[1,2],[3]]}`} {
		t.Run(fmt.Sprint(len(body)), func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got, _ := io.ReadAll(r.Body)
				if string(got) != body {
					t.Errorf("text/token body changed: %s", got)
				}
				_, _ = io.WriteString(w, `{}`)
			}))
			defer upstream.Close()
			p, err := proxy.New(upstream.URL)
			if err != nil {
				t.Fatal(err)
			}
			srv := New(Options{Proxy: p})
			defer srv.Close()
			httpServer := httptest.NewServer(srv.Handler())
			defer httpServer.Close()
			for _, mode := range []string{"global-http", "global-ws"} {
				if status, response := requestEmbeddingForTest(t, httpServer, mode, []byte(body), "text/plain"); status != http.StatusOK {
					t.Fatalf("%s status = %d: %s", mode, status, response)
				}
			}
			canonical := embeddingContentBody(t, map[string]string{"type": "text", "text": "canonical"})
			for _, mode := range []string{"global-http", "global-ws"} {
				if status, _ := requestEmbeddingForTest(t, httpServer, mode, canonical, "application/json"); status != http.StatusBadRequest {
					t.Fatalf("unmanaged canonical %s status = %d, want 400", mode, status)
				}
			}
		})
	}
}

func TestEmbeddingGGUFDimensionsApplyToTextAndTokens(t *testing.T) {
	for _, input := range []any{"plain", []int{1, 2}, [][]int{{1, 2}, {3}}} {
		for _, dimensions := range []any{256, 768, "768", nil} {
			body := embeddingJSON(t, map[string]any{"input": input, "dimensions": dimensions})
			for _, target := range []proxy.Target{
				{Managed: true, Runtime: "llamacpp", ModelID: "embeddinggemma2-gguf"},
				{Managed: true, Runtime: "llamacpp", ModelID: "qwen3-embedding-iq4-mungert"},
				{Managed: true, Runtime: "litert", ModelID: "embeddinggemma2-litert"},
			} {
				got, err := normalizeEmbeddingRequest(body, "application/json", target)
				wantError := target.ModelID == "embeddinggemma2-gguf" && dimensions != 768
				if wantError {
					if err == nil || err.Status != http.StatusBadRequest {
						t.Fatalf("GGUF dimensions %v accepted: %v", dimensions, err)
					}
				} else if err != nil || !bytes.Equal(got, body) {
					t.Fatalf("text/token contract changed for %#v: %s, %v", target, got, err)
				}
			}
		}
	}
}

func TestEmbeddingMediaCountsUTF8TextWithDecodedMedia(t *testing.T) {
	target := proxy.Target{Managed: true, Runtime: "litert", ModelID: "embeddinggemma2-litert"}
	text := strings.Repeat("é", maxEmbeddingMediaBytes/2-4)
	image := map[string]any{"type": "image_url", "image_url": map[string]string{"url": embeddingPNG}}
	body := embeddingContentBody(t, map[string]string{"type": "text", "text": text}, image)
	if _, err := normalizeEmbeddingRequest(body, "application/json", target); err != nil {
		t.Fatalf("exact 20 MiB text/media boundary rejected: %v", err)
	}
	body = embeddingContentBody(t, image, map[string]string{"type": "text", "text": text + "é"})
	if _, err := normalizeEmbeddingRequest(body, "application/json", target); err == nil || err.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("UTF-8 text/media aggregate overflow accepted: %v", err)
	}
}
