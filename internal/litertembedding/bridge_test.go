package litertembedding

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestEngineCommandPrependsArtifactLibraryPath(t *testing.T) {
	artifact := t.TempDir()
	libraryDir := filepath.Join(artifact, "lib")
	if err := os.MkdirAll(libraryDir, 0o755); err != nil {
		t.Fatal(err)
	}
	engine := filepath.Join(artifact, "bin", "engine")
	for _, test := range []struct {
		goos        string
		key         string
		existingKey string
		separator   string
	}{
		{goos: "darwin", key: "DYLD_LIBRARY_PATH", existingKey: "DYLD_LIBRARY_PATH", separator: ":"},
		{goos: "linux", key: "LD_LIBRARY_PATH", existingKey: "LD_LIBRARY_PATH", separator: ":"},
		{goos: "windows", key: "PATH", existingKey: "Path", separator: ";"},
	} {
		t.Run(test.goos, func(t *testing.T) {
			t.Setenv(test.key, "global")
			environ := []string{"KEEP=value", test.existingKey + "=existing"}
			before := append([]string(nil), environ...)
			cmd := engineCommand([]string{engine, "--flag"}, test.goos, environ)
			if cmd.Env == nil {
				t.Fatal("child environment is unset")
			}
			want := libraryDir + test.separator + "existing"
			got := ""
			for _, entry := range cmd.Env {
				name, value, found := strings.Cut(entry, "=")
				if found && strings.EqualFold(name, test.key) {
					got = value
				}
			}
			if got != want {
				t.Fatalf("%s = %q, want %q", test.key, got, want)
			}
			if !reflect.DeepEqual(environ, before) {
				t.Fatalf("input environment changed: %#v", environ)
			}
			if got := os.Getenv(test.key); got != "global" {
				t.Fatalf("global %s = %q, want global", test.key, got)
			}
		})
	}
}

func TestEngineCommandLeavesEnvironmentUnsetWithoutArtifactLibrary(t *testing.T) {
	engine := filepath.Join(t.TempDir(), "bin", "engine")
	environ := []string{"KEEP=value"}
	cmd := engineCommand([]string{engine}, "linux", environ)
	if cmd.Env != nil {
		t.Fatalf("child environment = %#v, want inherited environment", cmd.Env)
	}
	if !reflect.DeepEqual(environ, []string{"KEEP=value"}) {
		t.Fatalf("input environment changed: %#v", environ)
	}
}

func assertOpenAIError(t *testing.T, body string, kind string, param any) {
	t.Helper()
	var response struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
			Param   any    `json:"param"`
			Code    string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &response); err != nil {
		t.Fatalf("decode OpenAI error: %v", err)
	}
	if response.Error.Message == "" || response.Error.Type != kind || response.Error.Code != kind || !reflect.DeepEqual(response.Error.Param, param) {
		t.Fatalf("OpenAI error = %#v, want type/code %q and param %#v", response.Error, kind, param)
	}
}

func TestHandlerKeepsOneEngineForStringAndBatchRequests(t *testing.T) {
	t.Setenv("GO_WANT_LITERT_EMBEDDING_HELPER", "1")
	engine, err := Start(context.Background(), []string{os.Args[0], "-test.run=TestLiteRTEmbeddingHelperProcess", "--"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = engine.Close() })

	handler := NewHandler(engine, "fixture-embedding")
	for index, test := range []struct {
		input string
		want  string
	}{
		{`"hello"`, `{"object":"list","data":[{"object":"embedding","embedding":[1,5],"index":0}],"model":"fixture-embedding","usage":{"prompt_tokens":1,"total_tokens":1}}`},
		{`["hello","world"]`, `{"object":"list","data":[{"object":"embedding","embedding":[2,5],"index":0},{"object":"embedding","embedding":[2,5],"index":1}],"model":"fixture-embedding","usage":{"prompt_tokens":2,"total_tokens":2}}`},
	} {
		t.Run(fmt.Sprintf("request-%d", index+1), func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/v1/embeddings", strings.NewReader(`{"model":"fixture-embedding","input":`+test.input+`}`))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", response.Code, response.Body.String())
			}
			var got, want any
			if json.Unmarshal(response.Body.Bytes(), &got) != nil || json.Unmarshal([]byte(test.want), &want) != nil {
				t.Fatal("decode response fixture")
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("body = %s, want %s", response.Body.String(), test.want)
			}
		})
	}
}

func TestProcessRejectsInvalidVectors(t *testing.T) {
	t.Setenv("GO_WANT_LITERT_EMBEDDING_HELPER", "invalid")
	engine, err := Start(context.Background(), []string{os.Args[0], "-test.run=TestLiteRTEmbeddingHelperProcess", "--"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = engine.Close() })

	_, err = engine.Embed(context.Background(), []string{"first", "second"})
	if err == nil || !strings.Contains(err.Error(), "dimension") {
		t.Fatalf("Embed error = %v, want dimension validation", err)
	}
}

func TestHandlerRecoversAfterCanceledEmbeddingRequest(t *testing.T) {
	t.Setenv("GO_WANT_LITERT_EMBEDDING_HELPER", "cancel-restart")
	marker := t.TempDir() + "/request-started"
	t.Setenv("GO_WANT_LITERT_EMBEDDING_MARKER", marker)
	engine, err := Start(context.Background(), []string{os.Args[0], "-test.run=TestLiteRTEmbeddingHelperProcess", "--"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = engine.Close() })

	server := httptest.NewServer(NewHandler(engine, "fixture-embedding"))
	t.Cleanup(server.Close)
	ctx, cancel := context.WithCancel(context.Background())
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/v1/embeddings", strings.NewReader(`{"model":"fixture-embedding","input":"hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	done := make(chan error, 1)
	go func() {
		response, requestErr := server.Client().Do(request)
		if response != nil {
			_ = response.Body.Close()
		}
		done <- requestErr
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fake engine did not receive the canceled request")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err == nil {
		t.Fatal("canceled embedding request unexpectedly succeeded")
	}

	models, err := server.Client().Get(server.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	_ = models.Body.Close()
	if models.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("models status after cancellation = %d, want %d", models.StatusCode, http.StatusServiceUnavailable)
	}

	recovered, err := http.Post(server.URL+"/v1/embeddings", "application/json", strings.NewReader(`{"model":"fixture-embedding","input":"again"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Body.Close()
	if recovered.StatusCode != http.StatusOK {
		t.Fatalf("recovered embedding status = %d, want %d", recovered.StatusCode, http.StatusOK)
	}
	ready, err := server.Client().Get(server.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	_ = ready.Body.Close()
	if ready.StatusCode != http.StatusOK {
		t.Fatalf("models status after recovery = %d, want %d", ready.StatusCode, http.StatusOK)
	}

	if err := engine.Close(); err != nil {
		t.Fatal(err)
	}
	stopped, err := http.Post(server.URL+"/v1/embeddings", "application/json", strings.NewReader(`{"model":"fixture-embedding","input":"stopped"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer stopped.Body.Close()
	if stopped.StatusCode != http.StatusBadGateway {
		t.Fatalf("embedding status after close = %d, want %d", stopped.StatusCode, http.StatusBadGateway)
	}
	models, err = server.Client().Get(server.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	_ = models.Body.Close()
	if models.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("models status after close = %d, want %d", models.StatusCode, http.StatusServiceUnavailable)
	}
}

func TestHandlerBecomesUnreadyWhenEngineExitsBeforeRequest(t *testing.T) {
	t.Setenv("GO_WANT_LITERT_EMBEDDING_HELPER", "crash-before-request")
	crash := t.TempDir() + "/crash"
	t.Setenv("GO_WANT_LITERT_EMBEDDING_MARKER", crash)
	engine, err := Start(context.Background(), []string{os.Args[0], "-test.run=TestLiteRTEmbeddingHelperProcess", "--"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = engine.Close() })

	server := httptest.NewServer(NewHandler(engine, "fixture-embedding"))
	t.Cleanup(server.Close)
	if err := os.WriteFile(crash, []byte("crash"), 0o600); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		response, err := server.Client().Get(server.URL + "/v1/models")
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode == http.StatusServiceUnavailable {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("models status after engine exit = %d, want %d", response.StatusCode, http.StatusServiceUnavailable)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestHandlerSerializesConcurrentRequestsAcrossEngineRestart(t *testing.T) {
	t.Setenv("GO_WANT_LITERT_EMBEDDING_HELPER", "crash-concurrent")
	directory := t.TempDir()
	crash := directory + "/crash"
	t.Setenv("GO_WANT_LITERT_EMBEDDING_MARKER", crash)
	t.Setenv("GO_WANT_LITERT_EMBEDDING_COUNTER", directory+"/launches")
	engine, err := Start(context.Background(), []string{os.Args[0], "-test.run=TestLiteRTEmbeddingHelperProcess", "--"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = engine.Close() })

	server := httptest.NewServer(NewHandler(engine, "fixture-embedding"))
	t.Cleanup(server.Close)
	server.Client().Timeout = 3 * time.Second
	if err := os.WriteFile(crash, []byte("crash"), 0o600); err != nil {
		t.Fatal(err)
	}

	const requestCount = 16
	type result struct {
		status int
		body   []byte
		err    error
	}
	results := make(chan result, requestCount)
	var requests sync.WaitGroup
	for index := 0; index < requestCount; index++ {
		requests.Add(1)
		go func() {
			defer requests.Done()
			response, err := server.Client().Post(server.URL+"/v1/embeddings", "application/json", strings.NewReader(`{"model":"fixture-embedding","input":"hello"}`))
			if err != nil {
				results <- result{err: err}
				return
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			results <- result{status: response.StatusCode, body: body, err: err}
		}()
	}
	requests.Wait()
	close(results)
	successes := 0
	for result := range results {
		if result.err != nil {
			t.Fatalf("concurrent embedding request: %v", result.err)
		}
		if result.status == http.StatusBadGateway {
			continue
		}
		if result.status != http.StatusOK {
			t.Fatalf("concurrent embedding status/body = %d %s", result.status, result.body)
		}
		var response struct {
			Data []struct {
				Embedding []float64 `json:"embedding"`
			} `json:"data"`
		}
		if err := json.Unmarshal(result.body, &response); err != nil {
			t.Fatal(err)
		}
		if len(response.Data) != 1 || len(response.Data[0].Embedding) != 2 || response.Data[0].Embedding[0] != 2 {
			t.Fatalf("successful response used stale engine: %s", result.body)
		}
		successes++
	}
	if successes == 0 {
		t.Fatal("no concurrent request succeeded after engine restart")
	}
}

func TestHandlerEnforcesEmbeddingResourceLimits(t *testing.T) {
	const (
		requestBytes        = 1 << 20
		inputCount          = 128
		inputBytes          = 32 << 10
		aggregateInputBytes = 512 << 10
		vectorDimension     = 8192
		nativeResponseBytes = 16 << 20
		finalResponseBytes  = 8 << 20
	)
	if maxRequestBytes != requestBytes || maxInputCount != inputCount || maxInputBytes != inputBytes ||
		maxAggregateInputBytes != aggregateInputBytes || maxVectorCount != inputCount || maxVectorDimension != vectorDimension ||
		maxNativeResponseBytes != nativeResponseBytes || maxHTTPResponseBytes != finalResponseBytes {
		t.Fatal("embedding resource limits differ from the documented contract")
	}
	post := func(t *testing.T, mode string, payload []byte) (int, string) {
		t.Helper()
		t.Setenv("GO_WANT_LITERT_EMBEDDING_HELPER", mode)
		engine, err := Start(context.Background(), []string{os.Args[0], "-test.run=TestLiteRTEmbeddingHelperProcess", "--"})
		if err != nil {
			t.Fatal(err)
		}
		defer engine.Close()
		server := httptest.NewServer(NewHandler(engine, "fixture-embedding"))
		defer server.Close()
		response, err := http.Post(server.URL+"/v1/embeddings", "application/json", strings.NewReader(string(payload)))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, string(body)
	}
	payload := func(inputs []string) []byte {
		body, err := json.Marshal(map[string]any{"model": "fixture-embedding", "input": inputs})
		if err != nil {
			t.Fatal(err)
		}
		return body
	}

	t.Run("request bytes", func(t *testing.T) {
		body := []byte(`{"model":"fixture-embedding","input":"x","padding":"` + strings.Repeat("x", requestBytes) + `"}`)
		status, response := post(t, "limits", body)
		if status != http.StatusRequestEntityTooLarge || !strings.Contains(response, "request body exceeds 1048576 bytes") {
			t.Fatalf("status/body = %d %s", status, response)
		}
	})

	t.Run("request bytes after JSON object", func(t *testing.T) {
		body := append([]byte(`{"model":"fixture-embedding","input":"x"}`), []byte(strings.Repeat(" ", requestBytes))...)
		status, response := post(t, "limits", body)
		if status != http.StatusRequestEntityTooLarge || !strings.Contains(response, "request body exceeds 1048576 bytes") {
			t.Fatalf("status/body = %d %s", status, response)
		}
	})

	t.Run("input count", func(t *testing.T) {
		inputs := make([]string, inputCount+1)
		for index := range inputs {
			inputs[index] = "x"
		}
		status, response := post(t, "limits", payload(inputs))
		if status != http.StatusRequestEntityTooLarge || !strings.Contains(response, "input count exceeds 128") {
			t.Fatalf("status/body = %d %s", status, response)
		}
	})

	t.Run("each input bytes", func(t *testing.T) {
		status, response := post(t, "limits", payload([]string{strings.Repeat("x", inputBytes+1)}))
		if status != http.StatusRequestEntityTooLarge || !strings.Contains(response, "input 0 exceeds 32768 bytes") {
			t.Fatalf("status/body = %d %s", status, response)
		}
	})

	t.Run("aggregate input bytes", func(t *testing.T) {
		inputs := make([]string, 17)
		for index := range inputs {
			inputs[index] = strings.Repeat("x", aggregateInputBytes/len(inputs)+1)
		}
		status, response := post(t, "limits", payload(inputs))
		if status != http.StatusRequestEntityTooLarge || !strings.Contains(response, "aggregate input exceeds 524288 bytes") {
			t.Fatalf("status/body = %d %s", status, response)
		}
	})

	t.Run("accepted boundaries and 768 dimensions", func(t *testing.T) {
		inputs := make([]string, inputCount)
		for index := range inputs {
			inputs[index] = "x"
		}
		status, response := post(t, "dimension-768", payload(inputs))
		if status != http.StatusOK || !strings.Contains(response, `"embedding":[1,0,0`) {
			t.Fatalf("status/body = %d %.200s", status, response)
		}
		status, response = post(t, "limits", payload([]string{strings.Repeat("x", inputBytes)}))
		if status != http.StatusOK {
			t.Fatalf("exact input byte limit status/body = %d %s", status, response)
		}
		inputs = make([]string, aggregateInputBytes/inputBytes)
		for index := range inputs {
			inputs[index] = strings.Repeat("x", inputBytes)
		}
		status, response = post(t, "limits", payload(inputs))
		if status != http.StatusOK {
			t.Fatalf("exact aggregate input limit status/body = %d %s", status, response)
		}
	})

	t.Run("vector count", func(t *testing.T) {
		status, response := post(t, "too-many-vectors", payload([]string{"x"}))
		if status != http.StatusBadGateway || !strings.Contains(response, "vector count exceeds 128") {
			t.Fatalf("status/body = %d %s", status, response)
		}
	})

	t.Run("vector dimension", func(t *testing.T) {
		status, response := post(t, "too-wide", payload([]string{"x"}))
		if status != http.StatusBadGateway || !strings.Contains(response, "dimension exceeds 8192") {
			t.Fatalf("status/body = %d %s", status, response)
		}
	})

	t.Run("native JSONL response bytes", func(t *testing.T) {
		status, response := post(t, "oversized-line", payload([]string{"x"}))
		if status != http.StatusBadGateway || !strings.Contains(response, "native response exceeds 16777216 bytes") {
			t.Fatalf("status/body = %d %s", status, response)
		}
	})

	t.Run("native error response bytes", func(t *testing.T) {
		status, response := post(t, "oversized-error", payload([]string{"x"}))
		if status != http.StatusBadGateway || len(response) > finalResponseBytes {
			t.Fatalf("status/response bytes = %d %d, want 502 and at most %d", status, len(response), finalResponseBytes)
		}
		assertOpenAIError(t, response, "upstream_error", nil)
	})

	t.Run("negative token usage", func(t *testing.T) {
		status, response := post(t, "negative-usage", payload([]string{"x"}))
		if status != http.StatusBadGateway || !strings.Contains(response, "prompt_tokens must be between 0 and 1048576") {
			t.Fatalf("status/body = %d %s", status, response)
		}
		assertOpenAIError(t, response, "upstream_error", nil)
	})

	t.Run("unbounded token usage", func(t *testing.T) {
		status, response := post(t, "unbounded-usage", payload([]string{"x"}))
		if status != http.StatusBadGateway || !strings.Contains(response, "prompt_tokens must be between 0 and 1048576") {
			t.Fatalf("status/body = %d %s", status, response)
		}
		assertOpenAIError(t, response, "upstream_error", nil)
	})

	t.Run("token usage integer overflow", func(t *testing.T) {
		status, response := post(t, "overflow-usage", payload([]string{"x"}))
		if status != http.StatusBadGateway || !strings.Contains(response, "decode embedding response") {
			t.Fatalf("status/body = %d %s", status, response)
		}
		assertOpenAIError(t, response, "upstream_error", nil)
	})

	t.Run("count dimension product", func(t *testing.T) {
		inputs := make([]string, inputCount)
		for index := range inputs {
			inputs[index] = "x"
		}
		status, response := post(t, "final-too-large", payload(inputs))
		if status != http.StatusBadGateway || !strings.Contains(response, "count/dimension product exceeds 300000 values") {
			t.Fatalf("status/body = %d %.200s", status, response)
		}
		assertOpenAIError(t, response, "upstream_error", nil)
	})

}

func TestHandlerEnforcesModelAndDimensions(t *testing.T) {
	t.Setenv("GO_WANT_LITERT_EMBEDDING_HELPER", "dimensions")
	engine, err := Start(context.Background(), []string{os.Args[0], "-test.run=TestLiteRTEmbeddingHelperProcess", "--"})
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	server := httptest.NewServer(NewHandler(engine, "fixture-embedding"))
	defer server.Close()
	post := func(body string) (int, string) {
		response, err := http.Post(server.URL+"/v1/embeddings", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		payload, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, string(payload)
	}
	status, body := post(`{"model":"fixture-embedding","input":"x","encoding_format":"float","dimensions":2}`)
	if status != http.StatusOK {
		t.Fatalf("exact dimensions status/body = %d %s", status, body)
	}
	var response struct {
		Data []struct {
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
		Model string `json:"model"`
	}
	if err := json.Unmarshal([]byte(body), &response); err != nil {
		t.Fatal(err)
	}
	if response.Model != "fixture-embedding" || len(response.Data) != 1 || !reflect.DeepEqual(response.Data[0].Embedding, []float64{1, 1}) {
		t.Fatalf("response = %#v", response)
	}

	for _, test := range []struct {
		name        string
		body        string
		param       string
		wantMessage string
	}{
		{name: "missing model", body: `{"input":"x"}`, param: "model"},
		{name: "wrong model", body: `{"model":"other","input":"x"}`, param: "model"},
		{name: "zero dimensions", body: `{"model":"fixture-embedding","input":"x","dimensions":0}`, param: "dimensions"},
		{name: "dimensions integer overflow", body: `{"model":"fixture-embedding","input":"x","dimensions":9223372036854775808}`, param: "dimensions"},
		{name: "reduced dimensions", body: `{"model":"fixture-embedding","input":"x","dimensions":1}`, param: "dimensions", wantMessage: "dimensions must equal native dimension 2"},
		{name: "dimensions exceed native vector", body: `{"model":"fixture-embedding","input":"x","dimensions":3}`, param: "dimensions"},
	} {
		t.Run(test.name, func(t *testing.T) {
			status, body := post(test.body)
			if status != http.StatusBadRequest || !strings.Contains(body, `"type":"invalid_request_error"`) ||
				!strings.Contains(body, `"param":"`+test.param+`"`) || !strings.Contains(body, test.wantMessage) {
				t.Fatalf("status/body = %d %s", status, body)
			}
			assertOpenAIError(t, body, "invalid_request_error", test.param)
		})
	}
}

func TestLiteRTEmbeddingHelperProcess(t *testing.T) {
	mode := os.Getenv("GO_WANT_LITERT_EMBEDDING_HELPER")
	if mode == "" {
		return
	}
	generation := 0
	if mode == "crash-concurrent" {
		counter := os.Getenv("GO_WANT_LITERT_EMBEDDING_COUNTER")
		if raw, err := os.ReadFile(counter); err == nil {
			generation, _ = strconv.Atoi(string(raw))
		}
		generation++
		if os.WriteFile(counter, []byte(strconv.Itoa(generation)), 0o600) != nil {
			os.Exit(4)
		}
	}
	encoder := json.NewEncoder(os.Stdout)
	_ = encoder.Encode(map[string]any{"ready": true})
	if mode == "crash-before-request" {
		marker := os.Getenv("GO_WANT_LITERT_EMBEDDING_MARKER")
		for {
			if _, err := os.Stat(marker); err == nil {
				os.Exit(17)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	if mode == "crash-concurrent" && generation == 1 {
		marker := os.Getenv("GO_WANT_LITERT_EMBEDDING_MARKER")
		go func() {
			for {
				if _, err := os.Stat(marker); err == nil {
					os.Exit(18)
				}
				time.Sleep(10 * time.Millisecond)
			}
		}()
	}
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64<<10), maxRequestBytes)
	requestCount := 0
	for scanner.Scan() {
		requestCount++
		var request struct {
			ID     string   `json:"id"`
			Inputs []string `json:"inputs"`
		}
		if json.Unmarshal(scanner.Bytes(), &request) != nil {
			os.Exit(2)
		}
		if mode == "crash-concurrent" && generation == 1 {
			if _, err := os.Stat(os.Getenv("GO_WANT_LITERT_EMBEDDING_MARKER")); err == nil {
				os.Exit(18)
			}
		}
		if mode == "cancel-restart" {
			marker := os.Getenv("GO_WANT_LITERT_EMBEDDING_MARKER")
			if _, err := os.Stat(marker); errors.Is(err, os.ErrNotExist) {
				if os.WriteFile(marker, []byte("started"), 0o600) != nil {
					os.Exit(3)
				}
				for {
					time.Sleep(time.Second)
				}
			}
		}
		if mode == "oversized-line" {
			_, _ = fmt.Fprintln(os.Stdout, strings.Repeat("x", (16<<20)+1))
			continue
		}
		if mode == "oversized-error" {
			_ = encoder.Encode(map[string]any{
				"id":    request.ID,
				"error": map[string]any{"type": "engine_error", "message": strings.Repeat("x", maxHTTPResponseBytes)},
			})
			continue
		}
		if mode == "overflow-usage" {
			_, _ = fmt.Fprintf(os.Stdout, `{"id":%q,"embeddings":[[1]],"usage":{"prompt_tokens":9223372036854775808}}`+"\n", request.ID)
			continue
		}
		vectors := make([][]float64, len(request.Inputs))
		for index, input := range request.Inputs {
			vectors[index] = []float64{float64(requestCount), float64(len(input))}
			if mode == "crash-concurrent" {
				vectors[index][0] = float64(generation)
			}
		}
		if mode == "dimension-768" {
			for index := range vectors {
				vectors[index] = make([]float64, 768)
				vectors[index][0] = 1
			}
		}
		if mode == "too-many-vectors" {
			vectors = make([][]float64, 129)
			for index := range vectors {
				vectors[index] = []float64{1}
			}
		}
		if mode == "too-wide" {
			vectors = [][]float64{make([]float64, 8193)}
		}
		if mode == "final-too-large" {
			for index := range vectors {
				vectors[index] = make([]float64, 8192)
				for offset := range vectors[index] {
					vectors[index][offset] = 0.123456789
				}
			}
		}
		if mode == "invalid" && len(vectors) > 1 {
			vectors[1] = []float64{1}
		}
		promptTokens := len(request.Inputs)
		if mode == "negative-usage" {
			promptTokens = -1
		}
		if mode == "unbounded-usage" {
			promptTokens = maxTokenUsage + 1
		}
		_ = encoder.Encode(map[string]any{
			"id": request.ID, "embeddings": vectors,
			"usage": map[string]int{"prompt_tokens": promptTokens},
		})
	}
	os.Exit(0)
}
