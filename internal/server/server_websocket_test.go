package server

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/store"
)

type testWebSocket struct {
	conn net.Conn
	r    *bufio.Reader
}

const testWebSocketReadTimeout = 10 * time.Second

func dialTestWebSocket(t *testing.T, rawURL string, path string) *testWebSocket {
	return dialTestWebSocketWithOrigin(t, rawURL, path, "http://127.0.0.1:5173")
}

func dialTestWebSocketWithOrigin(t *testing.T, rawURL string, path string, origin string) *testWebSocket {
	return dialTestWebSocketWithOriginAndCookie(t, rawURL, path, origin, "")
}

func dialTestWebSocketWithOriginAndCookie(t *testing.T, rawURL string, path string, origin string, cookie string) *testWebSocket {
	t.Helper()

	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	conn, err := net.Dial("tcp", parsed.Host)
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
	})

	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		t.Fatalf("random websocket key: %v", err)
	}
	key := base64.StdEncoding.EncodeToString(keyBytes)
	cookieHeader := ""
	if cookie != "" {
		cookieHeader = "Cookie: " + cookie + "\r\n"
	}
	request := fmt.Sprintf(
		"GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\nOrigin: %s\r\n%s\r\n",
		path,
		parsed.Host,
		key,
		origin,
		cookieHeader,
	)
	if _, err := io.WriteString(conn, request); err != nil {
		t.Fatalf("write handshake: %v", err)
	}

	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatalf("read handshake response: %v", err)
	}
	if response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("handshake status = %d, want %d", response.StatusCode, http.StatusSwitchingProtocols)
	}
	if got := response.Header.Get("Sec-WebSocket-Accept"); got != testWebSocketAccept(key) {
		t.Fatalf("accept = %q, want valid RFC6455 accept", got)
	}

	return &testWebSocket{conn: conn, r: reader}
}

func TestWebSocketCORSOriginParity(t *testing.T) {
	t.Parallel()

	handler := New(Options{
		AllowedOrigins: []string{"http://127.0.0.1:5173/"},
		Logs:           NewLogBroadcaster(8),
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)

	allowed := dialTestWebSocketWithOrigin(t, httpServer.URL, "/g0litellama/v1/ws", "http://127.0.0.1:5173")
	defer allowed.Close()

	parsed, err := url.Parse(httpServer.URL)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	conn, err := net.Dial("tcp", parsed.Host)
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		t.Fatalf("random websocket key: %v", err)
	}
	request := fmt.Sprintf(
		"GET /g0litellama/v1/ws HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\nOrigin: https://example.test\r\n\r\n",
		parsed.Host,
		base64.StdEncoding.EncodeToString(keyBytes),
	)
	if _, err := io.WriteString(conn, request); err != nil {
		t.Fatalf("write handshake: %v", err)
	}
	response, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatalf("read handshake response: %v", err)
	}
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("handshake status = %d, want %d", response.StatusCode, http.StatusForbidden)
	}
}

func TestServerCloseTerminatesOpenWebSocket(t *testing.T) {
	srv := New(Options{Logs: NewLogBroadcaster(8)})
	httpServer := httptest.NewServer(srv.Handler())
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")

	srv.Close()
	if err := client.conn.SetReadDeadline(time.Now().Add(250 * time.Millisecond)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	_, err := client.r.ReadByte()
	if err == nil {
		t.Fatal("websocket remained readable after Server.Close")
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		t.Fatal("websocket remained open after Server.Close")
	}
}

func (c *testWebSocket) Close() error {
	return c.conn.Close()
}

func (c *testWebSocket) WriteJSON(t *testing.T, value any) {
	t.Helper()

	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal websocket payload: %v", err)
	}
	if err := c.writeText(payload); err != nil {
		t.Fatalf("write websocket text: %v", err)
	}
}

func (c *testWebSocket) WriteOversizedTextHeader(t *testing.T) {
	t.Helper()

	header := []byte{0x81, 0x80 | 127}
	length := make([]byte, 8)
	binary.BigEndian.PutUint64(length, uint64(maxWebSocketFrameBytes)+1)
	header = append(header, length...)
	header = append(header, []byte{0x11, 0x22, 0x33, 0x44}...)
	if _, err := c.conn.Write(header); err != nil {
		t.Fatalf("write oversized websocket header: %v", err)
	}
}

func (c *testWebSocket) WriteControl(t *testing.T, opcode byte, payload []byte) {
	t.Helper()
	if len(payload) > 125 {
		t.Fatalf("control payload = %d bytes, want <= 125", len(payload))
	}
	frame := []byte{0x80 | opcode, 0x80 | byte(len(payload))}
	mask := [4]byte{0x11, 0x22, 0x33, 0x44}
	frame = append(frame, mask[:]...)
	for i, b := range payload {
		frame = append(frame, b^mask[i%len(mask)])
	}
	if _, err := c.conn.Write(frame); err != nil {
		t.Fatalf("write websocket control: %v", err)
	}
}

func (c *testWebSocket) ReadJSON(t *testing.T, value any) {
	t.Helper()

	payload, err := c.readText(testWebSocketReadTimeout)
	if err != nil {
		t.Fatalf("read websocket text: %v", err)
	}
	if err := json.Unmarshal(payload, value); err != nil {
		t.Fatalf("decode websocket json %q: %v", payload, err)
	}
}

type testWebSocketFrame struct {
	opcode  byte
	payload []byte
}

func (c *testWebSocket) ReadFrame(t *testing.T, timeout time.Duration) testWebSocketFrame {
	t.Helper()
	if err := c.conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	first, err := c.r.ReadByte()
	if err != nil {
		t.Fatalf("read websocket frame byte: %v", err)
	}
	second, err := c.r.ReadByte()
	if err != nil {
		t.Fatalf("read websocket frame length: %v", err)
	}
	length := uint64(second & 0x7f)
	switch length {
	case 126:
		lengthBytes := make([]byte, 2)
		if _, err := io.ReadFull(c.r, lengthBytes); err != nil {
			t.Fatalf("read websocket frame length16: %v", err)
		}
		length = uint64(binary.BigEndian.Uint16(lengthBytes))
	case 127:
		lengthBytes := make([]byte, 8)
		if _, err := io.ReadFull(c.r, lengthBytes); err != nil {
			t.Fatalf("read websocket frame length64: %v", err)
		}
		length = binary.BigEndian.Uint64(lengthBytes)
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(c.r, payload); err != nil {
		t.Fatalf("read websocket frame payload: %v", err)
	}
	return testWebSocketFrame{opcode: first & 0x0f, payload: payload}
}

func (c *testWebSocket) ReadTextRespondingToPings(t *testing.T, timeout time.Duration) []byte {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		frame := c.ReadFrame(t, time.Until(deadline))
		switch frame.opcode {
		case webSocketOpcodeText:
			return frame.payload
		case webSocketOpcodePing:
			c.WriteControl(t, webSocketOpcodePong, frame.payload)
		default:
			t.Fatalf("opcode = %d, want text or ping", frame.opcode)
		}
	}
}

func TestWebSocketRejectsOversizedFrameWithError(t *testing.T) {
	t.Parallel()

	handler := New(Options{
		RuntimeController: &fakeRuntimeController{},
		Logs:              NewLogBroadcaster(8),
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteOversizedTextHeader(t)
	var envelope struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}
	client.ReadJSON(t, &envelope)
	if envelope.Type != "error" || envelope.Message != "websocket frame is too large" {
		t.Fatalf("envelope = %#v, want deterministic oversized-frame error", envelope)
	}
}

func TestWebSocketRespondsToClientPingWithPong(t *testing.T) {
	t.Parallel()

	handler := New(Options{
		Logs: NewLogBroadcaster(8),
		WebSocketKeepalive: &WebSocketKeepaliveConfig{
			PingInterval: time.Hour,
			PongTimeout:  time.Hour,
		},
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteControl(t, webSocketOpcodePing, []byte("hello"))
	frame := client.ReadFrame(t, time.Second)
	if frame.opcode != webSocketOpcodePong || string(frame.payload) != "hello" {
		t.Fatalf("frame = opcode %d payload %q, want pong hello", frame.opcode, frame.payload)
	}
}

func TestWebSocketRespondsToClientCloseWithClose(t *testing.T) {
	t.Parallel()

	handler := New(Options{
		Logs: NewLogBroadcaster(8),
		WebSocketKeepalive: &WebSocketKeepaliveConfig{
			PingInterval: time.Hour,
			PongTimeout:  time.Hour,
		},
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteControl(t, webSocketOpcodeClose, nil)
	frame := client.ReadFrame(t, time.Second)
	if frame.opcode != webSocketOpcodeClose {
		t.Fatalf("opcode = %d, want close", frame.opcode)
	}
}

func TestWebSocketKeepalivePingPongKeepsConnectionAlive(t *testing.T) {
	t.Parallel()

	handler := New(Options{
		RuntimeController: &fakeRuntimeController{status: RuntimeStatus{State: "running", Mode: "release"}},
		Logs:              NewLogBroadcaster(8),
		WebSocketKeepalive: &WebSocketKeepaliveConfig{
			PingInterval: 10 * time.Millisecond,
			PongTimeout:  500 * time.Millisecond,
		},
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	frame := client.ReadFrame(t, time.Second)
	if frame.opcode != webSocketOpcodePing {
		t.Fatalf("opcode = %d, want ping", frame.opcode)
	}
	client.WriteControl(t, webSocketOpcodePong, frame.payload)
	client.WriteJSON(t, map[string]string{"type": "status.get"})

	payload := client.ReadTextRespondingToPings(t, time.Second)
	var envelope struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		t.Fatalf("decode status payload %q: %v", payload, err)
	}
	if envelope.Type != "status" {
		t.Fatalf("message type = %q, want status", envelope.Type)
	}
}

func TestWebSocketKeepaliveIgnoresStalePongPayload(t *testing.T) {
	t.Parallel()

	controller := newBlockingRunnerController()
	handler := New(Options{
		RunnerController: controller,
		WebSocketKeepalive: &WebSocketKeepaliveConfig{
			PingInterval: 10 * time.Millisecond,
			PongTimeout:  20 * time.Millisecond,
		},
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteControl(t, webSocketOpcodePong, []byte("stale"))
	client.WriteJSON(t, map[string]any{
		"type":   "api.request",
		"id":     "start-runner",
		"method": "POST",
		"path":   "/g0litellama/v1/runners/LM-M-1/start",
	})
	select {
	case <-controller.startedCh:
	case <-time.After(time.Second):
		t.Fatal("runner start did not begin")
	}
	controller.waitCancelled(t)
}

func TestWebSocketKeepaliveMissCancelsActiveAPIRequest(t *testing.T) {
	t.Parallel()

	controller := newBlockingRunnerController()
	handler := New(Options{
		RunnerController: controller,
		WebSocketKeepalive: &WebSocketKeepaliveConfig{
			PingInterval: 10 * time.Millisecond,
			PongTimeout:  20 * time.Millisecond,
		},
	}).Handler()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := dialTestWebSocket(t, httpServer.URL, "/g0litellama/v1/ws")
	defer client.Close()

	client.WriteJSON(t, map[string]any{
		"type":   "api.request",
		"id":     "start-runner",
		"method": "POST",
		"path":   "/g0litellama/v1/runners/LM-M-1/start",
	})
	select {
	case <-controller.startedCh:
	case <-time.After(time.Second):
		t.Fatal("runner start did not begin")
	}
	controller.waitCancelled(t)
}

func TestReadClientFrameRejectsRSVBits(t *testing.T) {
	t.Parallel()

	frame := maskedClientFrame(0x80|0x40|webSocketOpcodeText, []byte("{}"))
	_, err := readClientFrame(bufio.NewReader(bytes.NewReader(frame)))
	if err == nil || !strings.Contains(err.Error(), "unsupported websocket rsv bits") {
		t.Fatalf("err = %v, want rsv rejection", err)
	}
}

func readWebSocketAPIResponse(t *testing.T, client *testWebSocket, id string) {
	t.Helper()

	for {
		var envelope struct {
			Type string `json:"type"`
			ID   string `json:"id"`
		}
		client.ReadJSON(t, &envelope)
		if envelope.ID != id {
			t.Fatalf("api envelope id = %q, want %q", envelope.ID, id)
		}
		if envelope.Type == "api.response.end" {
			return
		}
		if envelope.Type != "api.response.start" && envelope.Type != "api.response.chunk" {
			t.Fatalf("api envelope type = %q, want start/chunk/end", envelope.Type)
		}
	}
}

func webSocketProxyLogHasType(bus *store.CommandBus, typ store.ActionType) bool {
	for _, entry := range bus.Log() {
		if entry.Action.Type == typ {
			return true
		}
	}
	return false
}

func (c *testWebSocket) writeText(payload []byte) error {
	header := []byte{0x80 | webSocketOpcodeText}
	switch {
	case len(payload) < 126:
		header = append(header, 0x80|byte(len(payload)))
	case len(payload) <= 0xffff:
		header = append(header, 0x80|126, byte(len(payload)>>8), byte(len(payload)))
	default:
		header = append(header, 0x80|127)
		length := make([]byte, 8)
		binary.BigEndian.PutUint64(length, uint64(len(payload)))
		header = append(header, length...)
	}

	mask := [4]byte{0x11, 0x22, 0x33, 0x44}
	header = append(header, mask[:]...)
	masked := make([]byte, len(payload))
	for i, b := range payload {
		masked[i] = b ^ mask[i%len(mask)]
	}
	if _, err := c.conn.Write(header); err != nil {
		return err
	}
	_, err := c.conn.Write(masked)
	return err
}

func maskedClientFrame(first byte, payload []byte) []byte {
	frame := []byte{first}
	switch {
	case len(payload) < 126:
		frame = append(frame, 0x80|byte(len(payload)))
	case len(payload) <= 0xffff:
		frame = append(frame, 0x80|126, byte(len(payload)>>8), byte(len(payload)))
	default:
		frame = append(frame, 0x80|127)
		length := make([]byte, 8)
		binary.BigEndian.PutUint64(length, uint64(len(payload)))
		frame = append(frame, length...)
	}
	mask := [4]byte{0x11, 0x22, 0x33, 0x44}
	frame = append(frame, mask[:]...)
	for i, b := range payload {
		frame = append(frame, b^mask[i%len(mask)])
	}
	return frame
}

func (c *testWebSocket) readText(timeout time.Duration) ([]byte, error) {
	if err := c.conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return nil, err
	}
	first, err := c.r.ReadByte()
	if err != nil {
		return nil, err
	}
	second, err := c.r.ReadByte()
	if err != nil {
		return nil, err
	}
	opcode := first & 0x0f
	if opcode != 1 {
		return nil, fmt.Errorf("opcode %d, want text", opcode)
	}
	length := uint64(second & 0x7f)
	switch length {
	case 126:
		lengthBytes := make([]byte, 2)
		if _, err := io.ReadFull(c.r, lengthBytes); err != nil {
			return nil, err
		}
		length = uint64(binary.BigEndian.Uint16(lengthBytes))
	case 127:
		lengthBytes := make([]byte, 8)
		if _, err := io.ReadFull(c.r, lengthBytes); err != nil {
			return nil, err
		}
		length = binary.BigEndian.Uint64(lengthBytes)
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(c.r, payload); err != nil {
		return nil, err
	}
	return payload, nil
}

func testWebSocketAccept(key string) string {
	const magic = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	sum := sha1.Sum([]byte(key + magic))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func readStatusMessage(t *testing.T, client *testWebSocket) StatusResponse {
	t.Helper()

	var envelope struct {
		Type   string         `json:"type"`
		Status StatusResponse `json:"status"`
	}
	client.ReadJSON(t, &envelope)
	if envelope.Type != "status" {
		t.Fatalf("message type = %q, want status", envelope.Type)
	}
	return envelope.Status
}

func readLogMessage(t *testing.T, client *testWebSocket) LogEntry {
	t.Helper()

	var envelope struct {
		Type  string   `json:"type"`
		Entry LogEntry `json:"entry"`
	}
	client.ReadJSON(t, &envelope)
	if envelope.Type != "log" {
		t.Fatalf("message type = %q, want log", envelope.Type)
	}
	return envelope.Entry
}

type apiResponse struct {
	status  int
	headers map[string]string
	body    []byte
}

func readAPIResponse(t *testing.T, client *testWebSocket, id string) apiResponse {
	t.Helper()

	var start struct {
		Type    string            `json:"type"`
		ID      string            `json:"id"`
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
	}
	client.ReadJSON(t, &start)
	if start.Type != "api.response.start" || start.ID != id {
		t.Fatalf("api start envelope = %#v, want id %q", start, id)
	}

	var body []byte
	for {
		var envelope struct {
			Type       string `json:"type"`
			ID         string `json:"id"`
			DataBase64 string `json:"dataBase64"`
		}
		client.ReadJSON(t, &envelope)
		if envelope.ID != id {
			t.Fatalf("api envelope id = %q, want %q", envelope.ID, id)
		}
		switch envelope.Type {
		case "api.response.chunk":
			chunk, err := base64.StdEncoding.DecodeString(envelope.DataBase64)
			if err != nil {
				t.Fatalf("decode api chunk: %v", err)
			}
			body = append(body, chunk...)
		case "api.response.end":
			return apiResponse{status: start.Status, headers: start.Headers, body: body}
		default:
			t.Fatalf("api envelope type = %q, want chunk/end", envelope.Type)
		}
	}
}
