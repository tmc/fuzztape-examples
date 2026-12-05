package framedstream

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math/rand/v2"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/faults"
)

type packetKind byte

const (
	packetPing packetKind = iota + 1
	packetText
	packetBinary
)

type packet struct {
	kind    packetKind
	payload []byte
}

func (p packet) encode() []byte {
	out := make([]byte, 1+len(p.payload))
	out[0] = byte(p.kind)
	copy(out[1:], p.payload)
	return out
}

func decodePacket(raw []byte) (packet, error) {
	if len(raw) == 0 {
		return packet{}, errors.New("empty packet")
	}
	return packet{kind: packetKind(raw[0]), payload: raw[1:]}, nil
}

// genPacket composes typed packet variants with fuzztape.OneOf and fuzztape.Map.
var genPacket = fuzztape.OneOf(
	fuzztape.Const(packet{kind: packetPing}),
	fuzztape.Map(fuzztape.StringASCII(24), func(s string) packet {
		return packet{kind: packetText, payload: []byte(s)}
	}),
	fuzztape.Map(fuzztape.SliceOf(fuzztape.Uint8(), 24), func(b []byte) packet {
		return packet{kind: packetBinary, payload: b}
	}),
)

// genPacketBatch generates a slice of structured packets with fuzztape.SliceOf.
var genPacketBatch = fuzztape.SliceOf(genPacket, 8)

// TestPacketBatchRoundTrip exercises fuzztape.OneOf and fuzztape.SliceOf to
// generate structured packet batches and verifies round-trip framing across
// short writes.
func TestPacketBatchRoundTrip(t *testing.T) {
	rng := rand.NewChaCha8([32]byte{7})
	var totalPackets int
	for range 200 {
		buf := make([]byte, 128)
		rng.Read(buf)
		tape := fuzztape.New(buf)
		batch := genPacketBatch(tape)
		totalPackets += len(batch)

		var wire bytes.Buffer
		rw := &faults.ReadWriter{RW: &wire}
		w := writer{dst: rw}
		for _, pkt := range batch {
			if err := w.append(pkt.encode()); err != nil {
				t.Fatalf("append(%v): %v", pkt, err)
			}
		}
		if len(batch) > 0 {
			// Force one short write so every non-empty batch exercises retry.
			rw.ShortWrite(1, io.ErrClosedPipe)
			if err := w.flush(); !errors.Is(err, io.ErrClosedPipe) {
				t.Fatalf("short flush = %v, want %v", err, io.ErrClosedPipe)
			}
		}
		if err := w.flush(); err != nil {
			t.Fatalf("retry flush: %v", err)
		}

		r := reader{src: &wire}
		for i, want := range batch {
			raw, err := r.read()
			if err != nil {
				t.Fatalf("read packet %d: %v", i, err)
			}
			got, err := decodePacket(raw)
			if err != nil {
				t.Fatalf("decode packet %d: %v", i, err)
			}
			if got.kind != want.kind || !bytes.Equal(got.payload, want.payload) {
				t.Fatalf("packet %d = %+v, want %+v", i, got, want)
			}
		}
		if _, err := r.read(); !errors.Is(err, io.EOF) {
			t.Fatalf("trailing read = %v, want io.EOF (remaining=%d)", err, wire.Len())
		}
		_ = binary.BigEndian // keep wire framing self-documenting
	}
	if totalPackets < 100 {
		t.Fatalf("generated only %d packets across 200 tapes, want >= 100", totalPackets)
	}
}
