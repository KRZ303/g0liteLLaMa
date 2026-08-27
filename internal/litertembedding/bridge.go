// Package litertembedding bridges OpenAI-compatible HTTP requests to one
// persistent LiteRT-LM embedding engine over JSONL.
package litertembedding

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxRequestBytes        = 1 << 20
	maxInputCount          = 128
	maxInputBytes          = 32 << 10
	maxAggregateInputBytes = 512 << 10
	maxTokenUsage          = maxRequestBytes
	maxVectorCount         = 128
	maxVectorDimension     = 8192
	maxVectorValues        = 300000
	maxNativeResponseBytes = 16 << 20
	maxHTTPResponseBytes   = 8 << 20
	maxEngineErrorBytes    = maxHTTPResponseBytes - 1024
)

type requestLimitError struct{ message string }

func (e *requestLimitError) Error() string { return e.message }

type Process struct {
	command  []string
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	stdout   *bufio.Reader
	waitDone chan error
	mu       sync.Mutex
	nextID   uint64
	ready    atomic.Bool
	closed   atomic.Bool
}

type engineRequest struct {
	ID        string   `json:"id"`
	Inputs    []string `json:"inputs"`
	Normalize bool     `json:"normalize"`
}

type engineResponse struct {
	ID         string       `json:"id"`
	Embeddings [][]float64  `json:"embeddings"`
	Usage      usage        `json:"usage"`
	Error      *engineError `json:"error,omitempty"`
}

type rawEngineResponse struct {
	ID         string          `json:"id"`
	Embeddings json.RawMessage `json:"embeddings"`
	Usage      usage           `json:"usage"`
	Error      *engineError    `json:"error,omitempty"`
}

type engineError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type usage struct {
	PromptTokens int `json:"prompt_tokens"`
	TotalTokens  int `json:"total_tokens"`
}

func Start(ctx context.Context, command []string) (*Process, error) {
	if len(command) == 0 || strings.TrimSpace(command[0]) == "" {
		return nil, errors.New("embedding engine command is empty")
	}
	process := &Process{command: append([]string(nil), command...)}
	process.mu.Lock()
	err := process.startLocked(ctx)
	process.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return process, nil
}

func (p *Process) startLocked(ctx context.Context) error {
	if p.closed.Load() {
		return errors.New("embedding engine is closed")
	}
	if p.ready.Load() {
		return nil
	}
	if p.cmd != nil {
		_ = p.stopLocked()
	}
	cmd := engineCommand(p.command, runtime.GOOS, os.Environ())
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start embedding engine: %w", err)
	}
	p.cmd = cmd
	p.stdin = stdin
	p.stdout = bufio.NewReaderSize(stdout, maxNativeResponseBytes+1)
	p.waitDone = make(chan error, 1)
	go p.wait(cmd, p.waitDone)
	line, err := p.readLineLocked(ctx)
	if err != nil {
		_ = p.stopLocked()
		return fmt.Errorf("wait for embedding engine readiness: %w", err)
	}
	var ready struct {
		Ready bool         `json:"ready"`
		Error *engineError `json:"error,omitempty"`
	}
	if json.Unmarshal(line, &ready) != nil || !ready.Ready {
		_ = p.stopLocked()
		if ready.Error != nil && ready.Error.Message != "" {
			return fmt.Errorf("embedding engine unavailable: %s", ready.Error.Message)
		}
		return errors.New("embedding engine returned invalid readiness")
	}
	p.ready.Store(true)
	select {
	case waitErr := <-p.waitDone:
		p.ready.Store(false)
		p.clearLocked()
		if waitErr != nil {
			return fmt.Errorf("embedding engine exited after readiness: %w", waitErr)
		}
		return errors.New("embedding engine exited after readiness")
	default:
	}
	return nil
}

func engineCommand(command []string, goos string, environ []string) *exec.Cmd {
	cmd := exec.Command(command[0], command[1:]...)
	libraryDir := filepath.Join(filepath.Dir(filepath.Dir(command[0])), "lib")
	info, err := os.Stat(libraryDir)
	if err != nil || !info.IsDir() {
		return cmd
	}

	key, separator := "", ":"
	switch goos {
	case "darwin":
		key = "DYLD_LIBRARY_PATH"
	case "linux":
		key = "LD_LIBRARY_PATH"
	case "windows":
		key, separator = "PATH", ";"
	default:
		return cmd
	}

	cmd.Env = append([]string(nil), environ...)
	for index, entry := range cmd.Env {
		name, value, found := strings.Cut(entry, "=")
		if !found || name != key && (goos != "windows" || !strings.EqualFold(name, key)) {
			continue
		}
		if value != "" {
			value = separator + value
		}
		cmd.Env[index] = name + "=" + libraryDir + value
		return cmd
	}
	cmd.Env = append(cmd.Env, key+"="+libraryDir)
	return cmd
}

func (p *Process) wait(cmd *exec.Cmd, done chan<- error) {
	err := cmd.Wait()
	p.ready.Store(false)
	done <- err
	p.mu.Lock()
	if p.cmd == cmd {
		p.clearLocked()
	}
	p.mu.Unlock()
}

func (p *Process) Embed(ctx context.Context, inputs []string) (engineResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(inputs) == 0 {
		return engineResponse{}, errors.New("embedding input is empty")
	}
	if err := p.startLocked(ctx); err != nil {
		return engineResponse{}, err
	}
	p.nextID++
	id := fmt.Sprintf("%d", p.nextID)
	payload, err := json.Marshal(engineRequest{ID: id, Inputs: inputs, Normalize: true})
	if err != nil {
		return engineResponse{}, err
	}
	payload = append(payload, '\n')
	if len(payload) > maxRequestBytes+1 {
		return engineResponse{}, fmt.Errorf("native request exceeds %d bytes", maxRequestBytes)
	}
	if _, err := p.stdin.Write(payload); err != nil {
		_ = p.stopLocked()
		return engineResponse{}, fmt.Errorf("write embedding request: %w", err)
	}
	line, err := p.readLineLocked(ctx)
	if err != nil {
		_ = p.stopLocked()
		return engineResponse{}, fmt.Errorf("read embedding response: %w", err)
	}
	var rawResponse rawEngineResponse
	if err := json.Unmarshal(line, &rawResponse); err != nil {
		_ = p.stopLocked()
		return engineResponse{}, fmt.Errorf("decode embedding response: %w", err)
	}
	if rawResponse.ID != id {
		_ = p.stopLocked()
		return engineResponse{}, fmt.Errorf("embedding response id %q does not match request %q", rawResponse.ID, id)
	}
	if rawResponse.Error != nil {
		if len(rawResponse.Error.Type) > maxEngineErrorBytes || len(rawResponse.Error.Message) > maxEngineErrorBytes-len(rawResponse.Error.Type) {
			return engineResponse{}, fmt.Errorf("embedding engine error exceeds %d bytes", maxEngineErrorBytes)
		}
		return engineResponse{}, fmt.Errorf("embedding engine %s: %s", rawResponse.Error.Type, rawResponse.Error.Message)
	}
	if err := validateUsage(rawResponse.Usage); err != nil {
		_ = p.stopLocked()
		return engineResponse{}, err
	}
	vectors, err := decodeVectors(rawResponse.Embeddings, len(inputs))
	if err != nil {
		_ = p.stopLocked()
		return engineResponse{}, err
	}
	response := engineResponse{ID: rawResponse.ID, Embeddings: vectors, Usage: rawResponse.Usage}
	response.Usage.TotalTokens = response.Usage.PromptTokens
	return response, nil
}

func validateUsage(value usage) error {
	if value.PromptTokens < 0 || value.PromptTokens > maxTokenUsage {
		return fmt.Errorf("embedding usage prompt_tokens must be between 0 and %d", maxTokenUsage)
	}
	if value.TotalTokens < 0 || value.TotalTokens > maxTokenUsage {
		return fmt.Errorf("embedding usage total_tokens must be between 0 and %d", maxTokenUsage)
	}
	return nil
}

func (p *Process) readLineLocked(ctx context.Context) ([]byte, error) {
	type result struct {
		line []byte
		err  error
	}
	done := make(chan result, 1)
	go func(reader *bufio.Reader) {
		line, err := reader.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) || len(line) > maxNativeResponseBytes+1 {
			line = nil
			err = fmt.Errorf("native response exceeds %d bytes", maxNativeResponseBytes)
		}
		done <- result{line: line, err: err}
	}(p.stdout)
	select {
	case <-ctx.Done():
		_ = p.stopLocked()
		return nil, ctx.Err()
	case result := <-done:
		return result.line, result.err
	}
}

func (p *Process) Ready() bool {
	return p.ready.Load() && !p.closed.Load()
}

func decodeVectors(raw json.RawMessage, wantCount int) ([][]float64, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('[') {
		return nil, errors.New("embedding response must contain a vector array")
	}
	count := 0
	dimension := 0
	values := 0
	for decoder.More() {
		count++
		if count > maxVectorCount {
			return nil, fmt.Errorf("embedding vector count exceeds %d", maxVectorCount)
		}
		opening, err = decoder.Token()
		if err != nil || opening != json.Delim('[') {
			return nil, fmt.Errorf("embedding %d must be a vector", count-1)
		}
		vectorDimension := 0
		for decoder.More() {
			var value float64
			if err := decoder.Decode(&value); err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
				return nil, fmt.Errorf("embedding %d value %d is not finite", count-1, vectorDimension)
			}
			vectorDimension++
			if vectorDimension > maxVectorDimension {
				return nil, fmt.Errorf("embedding %d dimension exceeds %d", count-1, maxVectorDimension)
			}
			if values >= maxVectorValues {
				return nil, fmt.Errorf("embedding count/dimension product exceeds %d values", maxVectorValues)
			}
			values++
		}
		if _, err := decoder.Token(); err != nil {
			return nil, fmt.Errorf("decode embedding %d: %w", count-1, err)
		}
		if vectorDimension == 0 {
			return nil, fmt.Errorf("embedding %d is empty", count-1)
		}
		if dimension == 0 {
			dimension = vectorDimension
		} else if vectorDimension != dimension {
			return nil, fmt.Errorf("embedding %d dimension = %d, want %d", count-1, vectorDimension, dimension)
		}
	}
	if _, err := decoder.Token(); err != nil {
		return nil, fmt.Errorf("decode embedding response: %w", err)
	}
	if count != wantCount {
		return nil, fmt.Errorf("embedding response count = %d, want %d", count, wantCount)
	}
	var vectors [][]float64
	if err := json.Unmarshal(raw, &vectors); err != nil {
		return nil, fmt.Errorf("decode embedding vectors: %w", err)
	}
	return vectors, nil
}

func (p *Process) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed.Load() {
		return nil
	}
	p.closed.Store(true)
	return p.stopLocked()
}

func (p *Process) stopLocked() error {
	p.ready.Store(false)
	if p.cmd == nil {
		return nil
	}
	cmd := p.cmd
	if p.stdin != nil {
		_ = p.stdin.Close()
	}
	done := p.waitDone
	var closeErr error
	select {
	case waitErr := <-done:
		if waitErr != nil && !strings.Contains(waitErr.Error(), "signal: killed") {
			closeErr = waitErr
		}
	case <-time.After(2 * time.Second):
		if cmd.Process != nil {
			closeErr = cmd.Process.Kill()
		}
		<-done
	}
	if p.cmd == cmd {
		p.clearLocked()
	}
	return closeErr
}

func (p *Process) clearLocked() {
	p.cmd = nil
	p.stdin = nil
	p.stdout = nil
	p.waitDone = nil
}

type Handler struct {
	engine *Process
	model  string
}

func NewHandler(engine *Process, model string) http.Handler {
	return &Handler{engine: engine, model: model}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/v1/models":
		if r.Method != http.MethodGet {
			h.writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
			return
		}
		if !h.engine.Ready() {
			h.writeError(w, http.StatusServiceUnavailable, "service_unavailable", "embedding engine is not ready")
			return
		}
		h.writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": []any{map[string]any{"id": h.model, "object": "model", "owned_by": "g0litellama"}}})
	case "/v1/embeddings":
		h.handleEmbeddings(w, r)
	default:
		h.writeError(w, http.StatusNotFound, "not_found", "route not found")
	}
}

func (h *Handler) handleEmbeddings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		h.writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method is not allowed")
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		h.writeError(w, http.StatusUnsupportedMediaType, "invalid_request_error", "Content-Type must be application/json")
		return
	}
	var request struct {
		Model          string          `json:"model"`
		Input          json.RawMessage `json:"input"`
		EncodingFormat string          `json:"encoding_format,omitempty"`
		Dimensions     json.RawMessage `json:"dimensions,omitempty"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	if err := decoder.Decode(&request); err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			h.writeError(w, http.StatusRequestEntityTooLarge, "invalid_request_error", fmt.Sprintf("request body exceeds %d bytes", maxRequestBytes))
			return
		}
		h.writeError(w, http.StatusBadRequest, "invalid_request_error", "request body must contain one JSON object")
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			h.writeError(w, http.StatusRequestEntityTooLarge, "invalid_request_error", fmt.Sprintf("request body exceeds %d bytes", maxRequestBytes))
			return
		}
		h.writeError(w, http.StatusBadRequest, "invalid_request_error", "request body must contain one JSON object")
		return
	}
	if request.Model == "" {
		h.writeErrorParam(w, http.StatusBadRequest, "invalid_request_error", "model is required", "model")
		return
	}
	if request.Model != h.model {
		h.writeErrorParam(w, http.StatusBadRequest, "invalid_request_error", fmt.Sprintf("model must be %q", h.model), "model")
		return
	}
	if request.EncodingFormat != "" && request.EncodingFormat != "float" {
		h.writeErrorParam(w, http.StatusBadRequest, "invalid_request_error", "encoding_format must be float", "encoding_format")
		return
	}
	dimensions, err := parseDimensions(request.Dimensions)
	if err != nil {
		h.writeErrorParam(w, http.StatusBadRequest, "invalid_request_error", err.Error(), "dimensions")
		return
	}
	inputs, err := decodeInputs(request.Input)
	if err != nil {
		var limit *requestLimitError
		if errors.As(err, &limit) {
			h.writeErrorParam(w, http.StatusRequestEntityTooLarge, "invalid_request_error", limit.Error(), "input")
			return
		}
		h.writeErrorParam(w, http.StatusBadRequest, "invalid_request_error", err.Error(), "input")
		return
	}
	response, err := h.engine.Embed(r.Context(), inputs)
	if err != nil {
		h.writeError(w, http.StatusBadGateway, "upstream_error", err.Error())
		return
	}
	if dimensions != nil {
		dimension := *dimensions
		nativeDimension := len(response.Embeddings[0])
		if dimension != nativeDimension {
			h.writeErrorParam(w, http.StatusBadRequest, "invalid_request_error", fmt.Sprintf("dimensions must equal native dimension %d", nativeDimension), "dimensions")
			return
		}
	}
	data := make([]map[string]any, len(response.Embeddings))
	for index, vector := range response.Embeddings {
		data[index] = map[string]any{"object": "embedding", "embedding": vector, "index": index}
	}
	h.writeEmbeddingResponse(w, map[string]any{"object": "list", "data": data, "model": h.model, "usage": response.Usage})
}

func parseDimensions(raw json.RawMessage) (*int, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	value, err := strconv.ParseInt(string(raw), 10, 0)
	if err != nil || value <= 0 {
		return nil, errors.New("dimensions must be a positive integer within platform range")
	}
	dimension := int(value)
	return &dimension, nil
}

func decodeInputs(raw json.RawMessage) ([]string, error) {
	var single string
	if json.Unmarshal(raw, &single) == nil {
		if single == "" {
			return nil, errors.New("input string must not be empty")
		}
		if len(single) > maxInputBytes {
			return nil, &requestLimitError{message: fmt.Sprintf("input 0 exceeds %d bytes", maxInputBytes)}
		}
		return []string{single}, nil
	}
	var batch []string
	if json.Unmarshal(raw, &batch) != nil || len(batch) == 0 {
		return nil, errors.New("input must be a string or a non-empty string array")
	}
	if len(batch) > maxInputCount {
		return nil, &requestLimitError{message: fmt.Sprintf("input count exceeds %d", maxInputCount)}
	}
	total := 0
	for index, input := range batch {
		if input == "" {
			return nil, errors.New("input strings must not be empty")
		}
		if len(input) > maxInputBytes {
			return nil, &requestLimitError{message: fmt.Sprintf("input %d exceeds %d bytes", index, maxInputBytes)}
		}
		if total > maxAggregateInputBytes-len(input) {
			return nil, &requestLimitError{message: fmt.Sprintf("aggregate input exceeds %d bytes", maxAggregateInputBytes)}
		}
		total += len(input)
	}
	return batch, nil
}

func (h *Handler) writeEmbeddingResponse(w http.ResponseWriter, value any) {
	payload, err := json.Marshal(value)
	if err != nil {
		h.writeError(w, http.StatusBadGateway, "upstream_error", "encode embedding response")
		return
	}
	if len(payload) > maxHTTPResponseBytes {
		h.writeError(w, http.StatusBadGateway, "upstream_error", fmt.Sprintf("HTTP response exceeds %d bytes", maxHTTPResponseBytes))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}

func (h *Handler) writeError(w http.ResponseWriter, status int, kind, message string) {
	h.writeErrorParam(w, status, kind, message, nil)
}

func (h *Handler) writeErrorParam(w http.ResponseWriter, status int, kind, message string, param any) {
	h.writeJSON(w, status, map[string]any{"error": map[string]any{"message": message, "type": kind, "param": param, "code": kind}})
}

func (h *Handler) writeJSON(w http.ResponseWriter, status int, value any) {
	payload, err := json.Marshal(value)
	if err != nil || len(payload) > maxHTTPResponseBytes {
		status = http.StatusBadGateway
		payload = []byte(`{"error":{"message":"HTTP error response exceeds 8388608 bytes","type":"upstream_error","param":null,"code":"upstream_error"}}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(payload)
}
