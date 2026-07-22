package server

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	webSocketGUID          = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	maxWebSocketFrameBytes = 16 << 20

	webSocketOpcodeText  byte = 0x1
	webSocketOpcodeClose byte = 0x8
	webSocketOpcodePing  byte = 0x9
	webSocketOpcodePong  byte = 0xa
)

var errWebSocketFrameTooLarge = errors.New("websocket frame is too large")

type webSocketFrame struct {
	opcode  byte
	payload []byte
}

type wsWriter struct {
	mu           sync.Mutex
	conn         net.Conn
	writeTimeout time.Duration
}

func isWebSocketUpgrade(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket") &&
		headerContainsToken(r.Header.Get("Connection"), "upgrade")
}

func headerContainsToken(header string, token string) bool {
	for _, part := range strings.Split(header, ",") {
		if strings.EqualFold(strings.TrimSpace(part), token) {
			return true
		}
	}
	return false
}

func webSocketAccept(key string) string {
	sum := sha1.Sum([]byte(key + webSocketGUID))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func readClientFrame(reader *bufio.Reader) (webSocketFrame, error) {
	first, err := reader.ReadByte()
	if err != nil {
		return webSocketFrame{}, err
	}
	second, err := reader.ReadByte()
	if err != nil {
		return webSocketFrame{}, err
	}

	fin := first&0x80 != 0
	opcode := first & 0x0f
	if first&0x70 != 0 {
		return webSocketFrame{}, fmt.Errorf("unsupported websocket rsv bits: 0x%x", first&0x70)
	}
	if !fin {
		return webSocketFrame{}, fmt.Errorf("unsupported websocket fragmented frame opcode %d", opcode)
	}
	switch opcode {
	case webSocketOpcodeText, webSocketOpcodeClose, webSocketOpcodePing, webSocketOpcodePong:
	default:
		return webSocketFrame{}, fmt.Errorf("unsupported websocket frame opcode %d", opcode)
	}
	if second&0x80 == 0 {
		return webSocketFrame{}, errors.New("client websocket frames must be masked")
	}

	length := uint64(second & 0x7f)
	switch length {
	case 126:
		lengthBytes := make([]byte, 2)
		if _, err := io.ReadFull(reader, lengthBytes); err != nil {
			return webSocketFrame{}, err
		}
		length = uint64(binary.BigEndian.Uint16(lengthBytes))
	case 127:
		lengthBytes := make([]byte, 8)
		if _, err := io.ReadFull(reader, lengthBytes); err != nil {
			return webSocketFrame{}, err
		}
		length = binary.BigEndian.Uint64(lengthBytes)
	}
	if opcode != webSocketOpcodeText && length > 125 {
		return webSocketFrame{}, fmt.Errorf("websocket control frame too large: %d", length)
	}
	if length > maxWebSocketFrameBytes {
		return webSocketFrame{}, fmt.Errorf("%w: %d", errWebSocketFrameTooLarge, length)
	}

	mask := make([]byte, 4)
	if _, err := io.ReadFull(reader, mask); err != nil {
		return webSocketFrame{}, err
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(reader, payload); err != nil {
		return webSocketFrame{}, err
	}
	for i := range payload {
		payload[i] ^= mask[i%len(mask)]
	}

	return webSocketFrame{opcode: opcode, payload: payload}, nil
}

func (w *wsWriter) sendStatus(status StatusResponse) error {
	return w.sendJSON(struct {
		Type   string         `json:"type"`
		Status StatusResponse `json:"status"`
	}{
		Type:   "status",
		Status: status,
	})
}

func (w *wsWriter) sendLog(entry LogEntry) error {
	return w.sendJSON(struct {
		Type  string   `json:"type"`
		Entry LogEntry `json:"entry"`
	}{
		Type:  "log",
		Entry: entry,
	})
}

func (w *wsWriter) sendError(message string) error {
	return w.sendJSON(map[string]string{
		"type":    "error",
		"message": message,
	})
}

func (w *wsWriter) sendAPIError(id string, message string) error {
	return w.sendJSON(map[string]string{
		"type":    "api.error",
		"id":      id,
		"message": message,
	})
}

func (w *wsWriter) sendAPITextResponse(id string, status int, body string) error {
	return w.sendAPIResponse(
		id,
		status,
		map[string]string{"content-type": "text/plain; charset=utf-8"},
		[]byte(body),
	)
}

func (w *wsWriter) sendAPIResponse(
	id string,
	status int,
	headers map[string]string,
	body []byte,
) error {
	if err := w.sendAPIResponseStart(id, status, headers); err != nil {
		return err
	}
	if len(body) > 0 {
		if err := w.sendAPIResponseChunk(id, body); err != nil {
			return err
		}
	}
	return w.sendAPIResponseEnd(id)
}

func (w *wsWriter) sendAPIResponseStart(
	id string,
	status int,
	headers map[string]string,
) error {
	return w.sendJSON(struct {
		Type    string            `json:"type"`
		ID      string            `json:"id"`
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers,omitempty"`
	}{
		Type:    "api.response.start",
		ID:      id,
		Status:  status,
		Headers: headers,
	})
}

func (w *wsWriter) sendAPIResponseChunk(id string, body []byte) error {
	return w.sendJSON(struct {
		Type       string `json:"type"`
		ID         string `json:"id"`
		DataBase64 string `json:"dataBase64"`
	}{
		Type:       "api.response.chunk",
		ID:         id,
		DataBase64: base64.StdEncoding.EncodeToString(body),
	})
}

func (w *wsWriter) sendAPIResponseEnd(id string) error {
	return w.sendJSON(struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	}{
		Type: "api.response.end",
		ID:   id,
	})
}

func (w *wsWriter) sendPing(payload []byte) error {
	return w.writeControl(webSocketOpcodePing, payload)
}

func (w *wsWriter) sendPingWithTimeout(payload []byte, timeout time.Duration) error {
	return w.writeControlWithTimeout(webSocketOpcodePing, payload, timeout)
}

func (w *wsWriter) sendPong(payload []byte) error {
	return w.writeControl(webSocketOpcodePong, payload)
}

func (w *wsWriter) sendClose(payload []byte) error {
	return w.writeControl(webSocketOpcodeClose, payload)
}

func (w *wsWriter) sendJSON(value any) error {
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return w.writeText(payload)
}

func (w *wsWriter) writeControl(opcode byte, payload []byte) error {
	return w.writeControlWithTimeout(opcode, payload, 0)
}

func (w *wsWriter) writeControlWithTimeout(opcode byte, payload []byte, timeout time.Duration) error {
	if len(payload) > 125 {
		return fmt.Errorf("websocket control payload too large: %d", len(payload))
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if timeout <= 0 {
		timeout = w.writeTimeout
	}
	if timeout > 0 {
		if err := w.conn.SetWriteDeadline(time.Now().Add(timeout)); err != nil {
			return err
		}
		defer func() { _ = w.conn.SetWriteDeadline(time.Time{}) }()
	}
	frame := []byte{0x80 | opcode, byte(len(payload))}
	frame = append(frame, payload...)
	_, err := w.conn.Write(frame)
	return err
}

func (w *wsWriter) writeText(payload []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.writeTimeout > 0 {
		if err := w.conn.SetWriteDeadline(time.Now().Add(w.writeTimeout)); err != nil {
			return err
		}
		defer func() { _ = w.conn.SetWriteDeadline(time.Time{}) }()
	}

	frame := []byte{0x81}
	switch {
	case len(payload) < 126:
		frame = append(frame, byte(len(payload)))
	case len(payload) <= 0xffff:
		frame = append(frame, 126, byte(len(payload)>>8), byte(len(payload)))
	default:
		frame = append(frame, 127)
		length := make([]byte, 8)
		binary.BigEndian.PutUint64(length, uint64(len(payload)))
		frame = append(frame, length...)
	}
	frame = append(frame, payload...)
	_, err := w.conn.Write(frame)
	return err
}
