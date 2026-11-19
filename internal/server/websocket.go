package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"g0litellama/internal/control"
)

const (
	webSocketIdleReadTimeout          = 60 * time.Second
	desktopWebSocketSubprotocolPrefix = "g0session."
)

func defaultWebSocketKeepaliveConfig() WebSocketKeepaliveConfig {
	return WebSocketKeepaliveConfig{
		PingInterval: 30 * time.Second,
		PongTimeout:  10 * time.Second,
	}
}

type wsClientMessage struct {
	Type       string                       `json:"type"`
	ID         string                       `json:"id,omitempty"`
	Mode       string                       `json:"mode,omitempty"`
	Config     *runtimeControlConfigRequest `json:"config,omitempty"`
	Method     string                       `json:"method,omitempty"`
	Path       string                       `json:"path,omitempty"`
	Headers    map[string]string            `json:"headers,omitempty"`
	BodyBase64 string                       `json:"bodyBase64,omitempty"`
}

func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !isWebSocketUpgrade(r) {
		http.Error(w, "websocket upgrade required", http.StatusBadRequest)
		return
	}

	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" || r.Header.Get("Sec-WebSocket-Version") != "13" {
		http.Error(w, "invalid websocket handshake", http.StatusBadRequest)
		return
	}

	subprotocol, subprotocolRejected := s.webSocketDesktopSubprotocol(r)
	if subprotocolRejected {
		writeUnauthorized(w)
		return
	}

	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "websocket hijacking is not supported", http.StatusInternalServerError)
		return
	}
	conn, rw, err := hijacker.Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	stopClosing := context.AfterFunc(r.Context(), func() { _ = conn.Close() })
	defer stopClosing()
	if !s.registerWebSocket(conn) {
		return
	}
	defer s.unregisterWebSocket(conn)

	response := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + webSocketAccept(key) + "\r\n"
	if subprotocol != "" {
		response += "Sec-WebSocket-Protocol: " + subprotocol + "\r\n"
	}
	response += "\r\n"
	if _, err := io.WriteString(rw, response); err != nil {
		return
	}
	if err := rw.Flush(); err != nil {
		return
	}

	writer := &wsWriter{conn: conn, writeTimeout: s.wsKeepalive.PongTimeout}
	s.serveWebSocket(r.Context(), rw.Reader, writer)
}

// webSocketDesktopSubprotocol returns the desktop subprotocol to echo in the
// handshake response. The second result reports that a desktop subprotocol was
// offered but its token is not authorized, which must be rejected.
func (s *Server) webSocketDesktopSubprotocol(r *http.Request) (string, bool) {
	if s.desktopSession == nil {
		return "", false
	}
	for _, protocol := range offeredWebSocketSubprotocols(r.Header.Values("Sec-WebSocket-Protocol")) {
		token, ok := strings.CutPrefix(protocol, desktopWebSocketSubprotocolPrefix)
		if !ok {
			continue
		}
		if token != "" && s.desktopSession.authorized(token) {
			return protocol, false
		}
		return "", true
	}
	return "", false
}

func offeredWebSocketSubprotocols(values []string) []string {
	var protocols []string
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				protocols = append(protocols, trimmed)
			}
		}
	}
	return protocols
}

func (s *Server) registerWebSocket(conn net.Conn) bool {
	s.webSocketMu.Lock()
	if s.webSocketsClosed {
		s.webSocketMu.Unlock()
		_ = conn.Close()
		return false
	}
	s.webSocketConns[conn] = struct{}{}
	s.webSocketWG.Add(1)
	s.webSocketMu.Unlock()
	return true
}

func (s *Server) unregisterWebSocket(conn net.Conn) {
	s.webSocketMu.Lock()
	delete(s.webSocketConns, conn)
	s.webSocketMu.Unlock()
	s.webSocketWG.Done()
}

func (s *Server) serveWebSocket(ctx context.Context, reader *bufio.Reader, writer *wsWriter) {
	connCtx, cancelConnection := context.WithCancel(ctx)
	defer cancelConnection()

	var stopLogs func()
	stopStatus := s.startStatusSubscription(connCtx, writer)
	apiRequests := newWSAPIRequests(
		func() { _ = writer.conn.SetReadDeadline(time.Time{}) },
		func() { _ = writer.conn.SetReadDeadline(time.Now().Add(webSocketIdleReadTimeout)) },
	)
	keepalive := startWebSocketKeepalive(connCtx, writer, s.wsKeepalive, cancelConnection)
	defer func() {
		apiRequests.cancelAll()
		if stopLogs != nil {
			stopLogs()
		}
		if stopStatus != nil {
			stopStatus()
		}
		apiRequests.wait()
	}()

	for {
		if apiRequests.hasActive() {
			_ = writer.conn.SetReadDeadline(time.Time{})
		} else {
			_ = writer.conn.SetReadDeadline(time.Now().Add(webSocketIdleReadTimeout))
		}
		frame, err := readClientFrame(reader)
		if err != nil {
			if errors.Is(err, errWebSocketFrameTooLarge) {
				_ = writer.sendError(errWebSocketFrameTooLarge.Error())
			}
			return
		}
		switch frame.opcode {
		case webSocketOpcodeClose:
			_ = writer.sendClose(nil)
			return
		case webSocketOpcodePing:
			_ = writer.sendPong(frame.payload)
			continue
		case webSocketOpcodePong:
			keepalive.observePong(frame.payload)
			continue
		case webSocketOpcodeText:
		default:
			_ = writer.sendError("unsupported websocket frame")
			continue
		}
		if session := requestLogin(connCtx); session != nil {
			record, err := s.account.Load()
			if err != nil || session.ctx.Err() != nil || connCtx.Err() != nil || record.SessionVersion() != session.version {
				return
			}
		}

		var message wsClientMessage
		if err := json.Unmarshal(frame.payload, &message); err != nil {
			_ = writer.sendJSON(map[string]string{
				"type":    "error",
				"message": "decode websocket message",
			})
			continue
		}

		switch message.Type {
		case "status.get":
			_ = writer.sendStatus(s.statusResponse(connCtx))
		case "runtime.start":
			s.startWebSocketRuntimeControl(connCtx, apiRequests, writer, message, "start")
		case "runtime.stop":
			s.handleWebSocketRuntimeStop(connCtx, writer)
		case "runtime.restart":
			s.startWebSocketRuntimeControl(connCtx, apiRequests, writer, message, "restart")
		case "logs.subscribe":
			if stopLogs != nil {
				stopLogs()
			}
			stopLogs = s.startLogSubscription(writer)
		case "api.request":
			s.startWebSocketAPIRequest(connCtx, apiRequests, writer, message)
		case "api.cancel":
			apiRequests.cancel(message.ID)
		default:
			_ = writer.sendError("unknown message type")
		}
	}
}

type webSocketKeepalive struct {
	mu       sync.Mutex
	expected []byte
	pongCh   chan struct{}
}

func startWebSocketKeepalive(
	ctx context.Context,
	writer *wsWriter,
	config WebSocketKeepaliveConfig,
	cancelConnection context.CancelFunc,
) *webSocketKeepalive {
	keepalive := &webSocketKeepalive{pongCh: make(chan struct{}, 1)}
	go func() {
		defer recoverServerGoroutine("websocket keepalive", nil)
		ticker := time.NewTicker(config.PingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case sentAt := <-ticker.C:
				payload := []byte(sentAt.Format(time.RFC3339Nano))
				keepalive.expectPong(payload)
				if err := writer.sendPingWithTimeout(payload, config.PongTimeout); err != nil {
					cancelConnection()
					_ = writer.conn.Close()
					return
				}
				if waitForWebSocketPong(ctx, keepalive.pongCh, config.PongTimeout) {
					continue
				}
				if ctx.Err() != nil {
					return
				}
				cancelConnection()
				_ = writer.conn.Close()
				return
			}
		}
	}()
	return keepalive
}

func waitForWebSocketPong(ctx context.Context, pongCh <-chan struct{}, timeout time.Duration) bool {
	timer := time.NewTimer(timeout)
	defer stopWebSocketKeepaliveTimer(timer)
	select {
	case <-ctx.Done():
		return false
	case <-pongCh:
		return true
	case <-timer.C:
		return false
	}
}

func stopWebSocketKeepaliveTimer(timer *time.Timer) {
	if timer.Stop() {
		return
	}
	select {
	case <-timer.C:
	default:
	}
}

func (k *webSocketKeepalive) expectPong(payload []byte) {
	k.mu.Lock()
	k.expected = append(k.expected[:0], payload...)
	k.mu.Unlock()
	for {
		select {
		case <-k.pongCh:
		default:
			return
		}
	}
}

func (k *webSocketKeepalive) observePong(payload []byte) {
	k.mu.Lock()
	matched := bytes.Equal(payload, k.expected)
	k.mu.Unlock()
	if !matched {
		return
	}
	select {
	case k.pongCh <- struct{}{}:
	default:
	}
}

func (s *Server) startWebSocketRuntimeControl(
	ctx context.Context,
	apiRequests *wsAPIRequests,
	writer *wsWriter,
	message wsClientMessage,
	action string,
) {
	id := strings.TrimSpace(message.ID)
	if id == "" {
		defer recoverServerGoroutine("runtime control", func(message string) {
			_ = writer.sendError(message)
		})
		s.handleWebSocketRuntimeControl(ctx, writer, message, action)
		return
	}

	requestCtx, cancel := context.WithCancel(ctx)
	if message := apiRequests.add(id, cancel); message != "" {
		cancel()
		_ = writer.sendError(message)
		return
	}

	go func() {
		defer recoverServerGoroutine("runtime control", func(message string) {
			_ = writer.sendError(message)
		})
		defer apiRequests.finish(id)
		defer cancel()
		s.handleWebSocketRuntimeControl(requestCtx, writer, message, action)
	}()
}

func (s *Server) handleWebSocketRuntimeStop(ctx context.Context, writer *wsWriter) {
	defer recoverServerGoroutine("runtime control", func(message string) {
		_ = writer.sendError(message)
	})
	if s.runtimeController == nil {
		_ = writer.sendError("runtime controller is not configured")
		return
	}
	if err := s.runtimeController.Stop(ctx); err != nil {
		_ = writer.sendError(err.Error())
		return
	}
	_ = writer.sendStatus(s.statusResponse(ctx))
}

func (s *Server) handleWebSocketRuntimeControl(
	ctx context.Context,
	writer *wsWriter,
	message wsClientMessage,
	action string,
) {
	var config *control.RuntimeControlConfig
	if message.Config != nil {
		mapped := message.Config.toControl()
		config = &mapped
	}
	if err := s.controlRuntime(ctx, control.RuntimeMode(message.Mode), config, action); err != nil {
		_ = writer.sendError(err.Error())
		return
	}
	_ = writer.sendStatus(s.statusResponse(ctx))
}

func (s *Server) controlRuntime(
	ctx context.Context,
	mode control.RuntimeMode,
	config *control.RuntimeControlConfig,
	action string,
) error {
	if s.runtimeController == nil {
		return errors.New("runtime controller is not configured")
	}
	if !isRuntimeMode(mode) {
		return fmt.Errorf("runtime mode must be %q or %q", control.RuntimeModeRelease, control.RuntimeModeDebug)
	}

	controlConfig := control.RuntimeControlConfig{}
	if config != nil {
		controlConfig = *config
	}
	if controlConfig.RuntimePort != nil && !isValidTCPPort(*controlConfig.RuntimePort) {
		return errors.New("runtime port must be between 1 and 65535")
	}

	switch action {
	case "start":
		return s.runtimeController.Start(ctx, mode, controlConfig)
	case "restart":
		return s.runtimeController.Restart(ctx, mode, controlConfig)
	default:
		return fmt.Errorf("unsupported runtime action %q", action)
	}
}

func isRuntimeMode(mode control.RuntimeMode) bool {
	return mode == control.RuntimeModeRelease || mode == control.RuntimeModeDebug
}

func isValidTCPPort(port int) bool {
	return port >= 1 && port <= 65535
}
