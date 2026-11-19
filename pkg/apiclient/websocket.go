package apiclient

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	randv2 "math/rand/v2"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	wsPath          = "/g0litellama/v1/ws"
	wsMaxFrameBytes = 16 << 20

	defaultMinReconnect = 250 * time.Millisecond
	defaultMaxReconnect = 10 * time.Second
	// Forgive prior reconnect attempts after this long without traffic.
	healthyStreamThreshold = 5 * time.Second

	// wsHandshakeTimeout bounds the upgrade write and header reads on the raw
	// connection. It does not apply to the established stream.
	wsHandshakeTimeout = 10 * time.Second

	// wsAcceptGUID is the RFC 6455 magic value combined with the client key
	// to derive the expected Sec-WebSocket-Accept response header.
	wsAcceptGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

	wsOpContinuation byte = 0x0
	wsOpText         byte = 0x1
	wsOpClose        byte = 0x8
	wsOpPing         byte = 0x9
	wsOpPong         byte = 0xa
)

// LogHandler receives log entries from the WebSocket.
type LogHandler func(entry LogEntry)

// StatusHandler receives status snapshots from the WebSocket.
type StatusHandler func(status StatusSnapshot)

// WSErrorHandler receives error messages from the WebSocket.
type WSErrorHandler func(message string)

// WSStateHandler receives connection state transitions.
type WSStateHandler func(state WSConnectionState)

// WebSocketOptions configures the WebSocket subscription.
type WebSocketOptions struct {
	// BaseOrigin is the HTTP origin, e.g. "http://127.0.0.1:9379".
	BaseOrigin string
	// CookieJar supplies session cookies for each upgrade request.
	CookieJar http.CookieJar
	// OnLog handles log entries (can be nil).
	OnLog LogHandler
	// OnStatus handles status snapshots (can be nil).
	OnStatus StatusHandler
	// OnError handles error messages (can be nil).
	OnError WSErrorHandler
	// OnState handles connection state transitions (can be nil).
	OnState WSStateHandler
	// MinReconnectMs is the minimum reconnect delay; defaults to 250ms.
	MinReconnectMs time.Duration
	// MaxReconnectMs is the maximum reconnect delay; defaults to 10s.
	MaxReconnectMs time.Duration
	// MaxMessageBytes caps received message bytes; defaults to DefaultMaxWebSocketMessageBytes.
	MaxMessageBytes int
}

// WebSocketSubscription represents an active WebSocket subscription.
type WebSocketSubscription struct {
	done     chan struct{}
	doneOnce sync.Once
	cancel   context.CancelFunc
}

// Done returns a channel that closes when the subscription stops.
func (s *WebSocketSubscription) Done() <-chan struct{} {
	return s.done
}

// Stop stops the subscription by canceling its context.
// The subscription goroutine will eventually exit and close the Done channel.
func (s *WebSocketSubscription) Stop() {
	s.cancel()
}

// SubscribeLogsAndStatus starts a WebSocket subscription for logs and status.
// It returns an error if the base origin is missing or invalid.
func SubscribeLogsAndStatus(opts WebSocketOptions) (*WebSocketSubscription, error) {
	if _, err := parseBaseOrigin(opts.BaseOrigin); err != nil {
		return nil, fmt.Errorf("apiclient: %w", err)
	}
	minReconnect := opts.MinReconnectMs
	if minReconnect <= 0 {
		minReconnect = defaultMinReconnect
	}
	maxReconnect := opts.MaxReconnectMs
	if maxReconnect <= 0 {
		maxReconnect = defaultMaxReconnect
	}
	maxMsg := opts.MaxMessageBytes
	if maxMsg <= 0 {
		maxMsg = DefaultMaxWebSocketMessageBytes
	}
	onLog := opts.OnLog
	if onLog == nil {
		onLog = func(_ LogEntry) {}
	}
	onStatus := opts.OnStatus
	if onStatus == nil {
		onStatus = func(_ StatusSnapshot) {}
	}
	onError := opts.OnError
	if onError == nil {
		onError = func(_ string) {}
	}
	onState := opts.OnState
	if onState == nil {
		onState = func(_ WSConnectionState) {}
	}

	ctx, cancel := context.WithCancel(context.Background())
	sub := &WebSocketSubscription{
		done:   make(chan struct{}),
		cancel: cancel,
	}

	go func() {
		defer func() {
			onState(WSStopped)
			sub.doneOnce.Do(func() { close(sub.done) })
		}()
		runWebSocket(ctx, opts.BaseOrigin, opts.CookieJar, minReconnect, maxReconnect, maxMsg, onLog, onStatus, onError, onState)
	}()

	return sub, nil
}

func runWebSocket(
	ctx context.Context,
	baseOrigin string,
	jar http.CookieJar,
	minReconnect, maxReconnect time.Duration,
	maxMsgBytes int,
	onLog LogHandler,
	onStatus StatusHandler,
	onError WSErrorHandler,
	onState WSStateHandler,
) {
	attempt := 0
	for {
		if ctx.Err() != nil {
			onState(WSStopped)
			return
		}

		if attempt == 0 {
			onState(WSConnecting)
		} else {
			onState(WSReconnecting)
		}

		conn, err := dialWebSocket(ctx, baseOrigin, jar)
		if err != nil {
			onError(fmt.Sprintf("websocket connect: %v", err))
		} else {
			onState(WSOpen)
			// Subscribe to status and logs
			_ = wsSendJSON(conn, map[string]string{"type": "status.get"})
			_ = wsSendJSON(conn, map[string]string{"type": "logs.subscribe"})
			openedAt := time.Now()
			// wsReadLoop blocks in a raw frame read that context cancellation
			// alone cannot interrupt, so close the connection when ctx is done.
			readDone := make(chan struct{})
			go func() {
				select {
				case <-ctx.Done():
					conn.conn.Close()
				case <-readDone:
				}
			}()
			received, err := wsReadLoop(ctx, conn.conn, conn.br, maxMsgBytes, onLog, onStatus, onError)
			close(readDone)
			conn.conn.Close()
			if err != nil && ctx.Err() == nil {
				onError(fmt.Sprintf("websocket stream: %v", err))
			}
			// The upgrade alone proves nothing: a core can accept the upgrade
			// and immediately drop the connection forever. Forgive prior
			// failures only after real traffic or a sustained connection.
			if received > 0 || time.Since(openedAt) >= healthyStreamThreshold {
				attempt = 0
			}
		}

		if ctx.Err() != nil {
			onState(WSStopped)
			return
		}

		onState(WSReconnecting)
		delay := backoffDuration(attempt, minReconnect, maxReconnect)
		attempt++

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			onState(WSStopped)
			return
		case <-timer.C:
		}
	}
}

// backoffJitterFraction is the symmetric jitter applied to each backoff delay.
// It is small enough that consecutive doubling steps stay strictly ordered
// (1.2x of one step is below 0.8x of the next), so callers can still assert
// escalation without flaking.
const backoffJitterFraction = 0.2

// backoffDuration returns the delay before reconnect attempt n. Doubling is
// done by repeated halving comparison rather than exponentiation so it cannot
// overflow time.Duration, and the result carries jitter to avoid lockstep
// reconnect storms.
func backoffDuration(attempt int, min, max time.Duration) time.Duration {
	if min <= 0 {
		min = defaultMinReconnect
	}
	if max <= 0 {
		max = defaultMaxReconnect
	}
	if max < min {
		max = min
	}
	if attempt < 0 {
		attempt = 0
	}

	d := min
	for i := 0; i < attempt; i++ {
		if d > max/2 {
			d = max
			break
		}
		d *= 2
	}
	if d > max {
		d = max
	}

	jitter := 1 + backoffJitterFraction*(2*randv2.Float64()-1)
	jittered := time.Duration(float64(d) * jitter)
	if jittered < min {
		jittered = min
	}
	if jittered > max {
		jittered = max
	}
	return jittered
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

func dialWebSocket(ctx context.Context, baseOrigin string, jar http.CookieJar) (*wsConn, error) {
	base, err := parseBaseOrigin(baseOrigin)
	if err != nil {
		return nil, err
	}
	if base.Scheme != "http" {
		// The dialer opens a plain TCP connection, so it cannot speak TLS.
		// Reject https rather than silently talking cleartext to a TLS port.
		return nil, fmt.Errorf("%s origins not yet supported for websocket", base.Scheme)
	}

	host := base.Host
	if base.Port() == "" {
		host += ":80"
	}

	dialer := net.Dialer{}
	conn, err := dialer.DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, fmt.Errorf("tcp dial: %w", err)
	}

	// The handshake writes and reads on the raw connection, which honours
	// neither the context nor any timeout by itself. Bound it with a deadline
	// and close the connection if the caller cancels, so Stop() can interrupt
	// a server that accepts TCP and then says nothing.
	if err := conn.SetDeadline(time.Now().Add(wsHandshakeTimeout)); err != nil {
		conn.Close()
		return nil, fmt.Errorf("set handshake deadline: %w", err)
	}
	handshakeDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			conn.Close()
		case <-handshakeDone:
		}
	}()
	defer close(handshakeDone)

	// Generate WebSocket key
	rawKey := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, rawKey); err != nil {
		conn.Close()
		return nil, fmt.Errorf("generate key: %w", err)
	}
	wsKey := base64.StdEncoding.EncodeToString(rawKey)

	// Write HTTP upgrade request against the canonical path.
	req := &http.Request{
		Method: http.MethodGet,
		URL:    base.ResolveReference(&url.URL{Path: wsPath}),
		Header: make(http.Header),
	}
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Sec-WebSocket-Key", wsKey)
	req.Header.Set("Sec-WebSocket-Version", "13")
	if jar != nil {
		for _, cookie := range jar.Cookies(req.URL) {
			req.AddCookie(cookie)
		}
	}
	if err := req.Write(conn); err != nil {
		conn.Close()
		return nil, fmt.Errorf("write upgrade: %w", err)
	}

	// Read HTTP response using textproto. The buffered reader is reused
	// for subsequent WebSocket frames.
	br := bufio.NewReader(conn)
	tp := textproto.NewReader(br)
	statusLine, err := tp.ReadLine()
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("read status line: %w", err)
	}

	if !strings.HasPrefix(statusLine, "HTTP/1.1 101") {
		conn.Close()
		return nil, fmt.Errorf("unexpected status: %s", statusLine)
	}

	// Read headers and validate the handshake accept token.
	header, err := tp.ReadMIMEHeader()
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("read headers: %w", err)
	}
	wantAccept := computeWSAccept(wsKey)
	if got := header.Get("Sec-WebSocket-Accept"); got != wantAccept {
		conn.Close()
		return nil, fmt.Errorf("invalid Sec-WebSocket-Accept: got %q, want %q", got, wantAccept)
	}

	// The handshake is done; the stream itself is long-lived, so drop the
	// deadline rather than letting it kill an idle-but-healthy connection.
	if err := conn.SetDeadline(time.Time{}); err != nil {
		conn.Close()
		return nil, fmt.Errorf("clear handshake deadline: %w", err)
	}

	return &wsConn{conn: conn, br: br}, nil
}

// computeWSAccept derives the expected Sec-WebSocket-Accept value from the
// client key per RFC 6455: base64(SHA1(key + GUID)).
func computeWSAccept(key string) string {
	h := sha1.New()
	io.WriteString(h, key+wsAcceptGUID)
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func wsReadLoop(
	ctx context.Context,
	conn net.Conn,
	br *bufio.Reader,
	maxMsgBytes int,
	onLog LogHandler,
	onStatus StatusHandler,
	onError WSErrorHandler,
) (received int, err error) {

	for {
		if ctx.Err() != nil {
			return received, ctx.Err()
		}

		frame, err := wsReadFrame(br)
		if err != nil {
			if err == io.EOF {
				return received, nil
			}
			return received, err
		}

		switch frame.opcode {
		case wsOpContinuation:
			return received, fmt.Errorf("fragmented frames not supported")
		case wsOpText:
			if !frame.fin {
				return received, fmt.Errorf("fragmented frames not supported")
			}
			if len(frame.payload) > maxMsgBytes {
				onError(fmt.Sprintf("websocket message exceeds %d bytes", maxMsgBytes))
				continue
			}
			received++
			handleWSMessage(frame.payload, onLog, onStatus, onError)
		case wsOpClose:
			return received, nil
		case wsOpPing:
			_ = wsWriteFrame(conn, wsOpPong, frame.payload)
		case wsOpPong:
			// no-op
		}
	}
}

func handleWSMessage(data []byte, onLog LogHandler, onStatus StatusHandler, onError WSErrorHandler) {
	var msg struct {
		Type    string          `json:"type"`
		Message string          `json:"message,omitempty"`
		Status  json.RawMessage `json:"status,omitempty"`
		Entry   json.RawMessage `json:"entry,omitempty"`
	}
	if err := json.Unmarshal(data, &msg); err != nil {
		onError(fmt.Sprintf("decode websocket message: %v", err))
		return
	}

	switch msg.Type {
	case "status":
		var status StatusSnapshot
		if err := json.Unmarshal(msg.Status, &status); err != nil {
			onError(fmt.Sprintf("decode status: %v", err))
			return
		}
		onStatus(status)
	case "log":
		var entry LogEntry
		if err := json.Unmarshal(msg.Entry, &entry); err != nil {
			onError(fmt.Sprintf("decode log entry: %v", err))
			return
		}
		onLog(entry)
	case "error", "api.error":
		onError(msg.Message)
	default:
		onError(fmt.Sprintf("unsupported message type: %s", msg.Type))
	}
}

func wsSendJSON(conn *wsConn, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return wsWriteFrame(conn.conn, wsOpText, data)
}

type wsFrame struct {
	fin     bool
	opcode  byte
	payload []byte
}

type wsConn struct {
	conn net.Conn
	br   *bufio.Reader
}

func wsReadFrame(r *bufio.Reader) (wsFrame, error) {
	first, err := r.ReadByte()
	if err != nil {
		return wsFrame{}, err
	}
	second, err := r.ReadByte()
	if err != nil {
		return wsFrame{}, err
	}

	fin := first&0x80 != 0
	opcode := first & 0x0f
	masked := second&0x80 != 0
	length := uint64(second & 0x7f)

	switch {
	case length == 126:
		var ext uint16
		if err := binary.Read(r, binary.BigEndian, &ext); err != nil {
			return wsFrame{}, err
		}
		length = uint64(ext)
	case length == 127:
		if err := binary.Read(r, binary.BigEndian, &length); err != nil {
			return wsFrame{}, err
		}
	}

	if length > uint64(wsMaxFrameBytes) {
		return wsFrame{}, fmt.Errorf("websocket frame too large: %d", length)
	}

	payload := make([]byte, length)
	if length > 0 {
		if _, err := io.ReadFull(r, payload); err != nil {
			return wsFrame{}, err
		}
	}

	// Server frames must not be masked
	if masked {
		return wsFrame{}, fmt.Errorf("server frames must not be masked")
	}

	return wsFrame{fin: fin, opcode: opcode, payload: payload}, nil
}

func wsWriteFrame(conn net.Conn, opcode byte, payload []byte) error {
	var buf []byte

	// First byte: FIN + opcode
	buf = append(buf, 0x80|opcode)

	// Second byte: MASK + length
	length := len(payload)
	switch {
	case length <= 125:
		buf = append(buf, byte(0x80|length))
	case length <= 65535:
		buf = append(buf, 0x80|126)
		buf = binary.BigEndian.AppendUint16(buf, uint16(length))
	default:
		buf = append(buf, 0x80|127)
		buf = binary.BigEndian.AppendUint64(buf, uint64(length))
	}

	// Masking key (client MUST mask)
	mask := [4]byte{}
	if _, err := io.ReadFull(rand.Reader, mask[:]); err != nil {
		return err
	}
	buf = append(buf, mask[:]...)

	// Masked payload
	for i, b := range payload {
		buf = append(buf, b^mask[i%4])
	}

	_, err := conn.Write(buf)
	return err
}
