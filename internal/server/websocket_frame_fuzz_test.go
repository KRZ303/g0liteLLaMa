package server

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func FuzzReadClientTextFrame(f *testing.F) {
	seeds := [][]byte{
		maskedClientFrame(0x80|webSocketOpcodeText, []byte(`{"type":"status.get"}`)),
		maskedClientFrame(0x80|webSocketOpcodeClose, nil),
		maskedClientFrame(0x80|0x3, []byte("bad")),
		{0x81, 0x00},
		maskedClientFrame(0x80|webSocketOpcodeText, bytes.Repeat([]byte("a"), 126)),
		{0x81, 0x82, 0x11, 0x22, 0x33, 0x44, 'x'},
		{0x01, 0x80, 0x11, 0x22, 0x33, 0x44},
		oversizedMaskedTextFrameHeader(),
	}
	for _, seed := range seeds {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		frame, err := readClientFrame(bufio.NewReader(bytes.NewReader(raw)))
		if err != nil {
			if strings.TrimSpace(err.Error()) == "" {
				t.Fatalf("readClientFrame(%x) returned an empty error", raw)
			}
			return
		}

		switch frame.opcode {
		case webSocketOpcodeText:
			if len(frame.payload) > maxWebSocketFrameBytes {
				t.Fatalf("text payload length = %d, want <= %d", len(frame.payload), maxWebSocketFrameBytes)
			}
		case webSocketOpcodeClose, webSocketOpcodePing, webSocketOpcodePong:
			if len(frame.payload) > 125 {
				t.Fatalf("control payload length = %d, want <= 125", len(frame.payload))
			}
		default:
			t.Fatalf("opcode = %d, want supported websocket opcode", frame.opcode)
		}
	})
}

func oversizedMaskedTextFrameHeader() []byte {
	frame := []byte{0x80 | webSocketOpcodeText, 0x80 | 127}
	length := make([]byte, 8)
	binary.BigEndian.PutUint64(length, uint64(maxWebSocketFrameBytes)+1)
	frame = append(frame, length...)
	frame = append(frame, 0x11, 0x22, 0x33, 0x44)
	return frame
}
