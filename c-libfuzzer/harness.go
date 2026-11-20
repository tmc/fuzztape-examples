package main

/*
#include "c/parser.h"
*/
import "C"

import (
	"encoding/hex"
	"unsafe"

	"github.com/tmc/fuzztape"
)

const (
	// maxBuffer accommodates the largest valid packet: 4-byte header +
	// 255-byte payload + 1-byte checksum = 260 bytes.
	maxBuffer = 260
	maxOps    = 32
)

type parserState struct {
	buf []byte
}

func (s *parserState) append(b []byte) {
	if len(b) > maxBuffer-len(s.buf) {
		b = b[:maxBuffer-len(s.buf)]
	}
	s.buf = append(s.buf, b...)
}

// reference decodes a packet the way c/parser.c's header comment says one
// is laid out. It is not a transcription of c/parser.c: the format
// documented there is the specification, and the C and this both answer
// to it, so a disagreement means one of them has stopped implementing
// the format rather than that a copy has fallen behind.
//
// A second decoder is the price of an oracle for the paths that reject.
// A generator can only produce inputs it believes are valid, so it can
// never observe a rejection that has gone missing; knowing that an
// input should be rejected is the reference under another name.
func reference(b []byte) int {
	if len(b) < 5 || b[0] != 'F' {
		return 0
	}
	version, length, flags := b[1], b[2], b[3]
	if version != 1 && version != 2 {
		return 0
	}
	if int(length)+5 != len(b) {
		return 0
	}
	var sum byte
	for _, x := range b[4 : 4+int(length)] {
		sum += x
		if flags&1 != 0 {
			if x == 0 {
				return 0
			}
		} else if x == 0xff {
			return 0
		}
		if version == 2 && x&0xf0 == 0xa0 {
			sum ^= 0x5a
		}
	}
	if sum != b[len(b)-1] {
		return 0
	}
	if flags&2 != 0 {
		return 2
	}
	return 1
}

func parse(b []byte) int {
	var p *C.uint8_t
	if len(b) != 0 {
		p = (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(b)))
	}
	return int(C.parser_parse(p, C.size_t(len(b))))
}

// checkParse parses b with the C parser, fails t if the result differs
// from the reference's, and returns it.
//
// The failure is reported here, with its own format string, rather than
// through a shared "%s": shrinking keeps a failure only while its format
// and call site stay the same, so distinct failures need distinct
// reports.
func checkParse(t *fuzztape.T, b []byte) int {
	got, want := parse(b), reference(b)
	if got != want {
		t.Fatalf("parser_parse(%x) = %d, reference says %d", b, got, want)
	}
	return got
}

// checkPacket parses a generated packet, which the generator knows to be
// valid: the result must be 2 if flag bit 1 is set and 1 otherwise.
func checkPacket(t *fuzztape.T, p packet) {
	b := p.bytes()
	want := 1
	if p.flags&2 != 0 {
		want = 2
	}
	if got := checkParse(t, b); got != want {
		t.Fatalf("parser_parse(%x) = %d, generator says %d", b, got, want)
	}
}

type packet struct {
	version byte
	flags   byte
	payload []byte
}

func (p packet) bytes() []byte {
	b := make([]byte, 5+len(p.payload))
	b[0] = 'F'
	b[1] = p.version
	b[2] = byte(len(p.payload))
	b[3] = p.flags
	copy(b[4:], p.payload)
	b[len(b)-1] = checksum(b)
	return b
}

// checksum returns the trailing byte of an otherwise assembled packet.
func checksum(b []byte) byte {
	var sum byte
	for _, x := range b[4 : len(b)-1] {
		sum += x
		if b[1] == 2 && x&0xf0 == 0xa0 {
			sum ^= 0x5a
		}
	}
	return sum
}

var (
	genFlags = fuzztape.OneOf(
		func(t *fuzztape.Tape) byte { return byte(fuzztape.IntRange(0, 3)(t)) },
		func(t *fuzztape.Tape) byte { return t.Byte() },
	)
	genPayloadLen = fuzztape.OneOf(
		fuzztape.IntRange(0, 32),
		fuzztape.IntRange(128, 255),
	)
)

// genPacket draws a valid packet: version 1 or 2, small or near-255
// payload lengths, and payload bytes kept clear of the value the flags
// forbid.
func genPacket(t *fuzztape.Tape) packet {
	version := fuzztape.Weighted([]byte{1, 2}, []int{1, 1})(t)
	flags := genFlags(t)
	length := genPayloadLen(t)
	payload := make([]byte, length)
	for i := range payload {
		b := t.Byte()
		if flags&1 != 0 && b == 0 {
			b = 1
		} else if flags&1 == 0 && b == 0xff {
			b = 0xfe
		}
		if version == 2 && t.Bool() {
			b = (b & 0x0f) | 0xa0
		}
		payload[i] = b
	}
	return packet{version: version, flags: flags, payload: payload}
}

// genCorrupt draws a valid packet and breaks one field of it: the
// magic, the checksum, the version, the declared length, or a payload
// byte set to a value the flags forbid.
//
// Undirected bytes are not a substitute. A packet must be well formed
// as far as the payload loop before that loop can reject anything, and
// arbitrary bytes essentially never get that far, so a rejection that
// has gone missing stays invisible until something aims at it. The
// undirected arm is still there: append_raw and parse_buffered.
//
// The field is drawn before the packet. Shrinking a failing tape mostly
// shortens the payload, and a choice drawn after the payload would be
// read from different bytes each time the payload shrank, so the
// shrinker would keep turning the failure into a different corruption.
func genCorrupt(t *fuzztape.Tape) []byte {
	field := fuzztape.IntRange(0, 4)(t)
	b := genPacket(t).bytes()
	switch field {
	case 0:
		b[0] ^= 0x20
	case 1:
		b[len(b)-1]++
	case 2:
		b[1] = t.Byte()
	case 3:
		b[2] = t.Byte()
	case 4:
		if len(b) == 5 {
			// No payload to put a forbidden byte in; the draw
			// leaves the packet valid.
			break
		}
		i := 4 + fuzztape.IntRange(0, len(b)-6)(t)
		if b[3]&1 != 0 {
			b[i] = 0
		} else {
			b[i] = 0xff
		}
		// Repair the checksum. Left broken, the checksum rejects the
		// packet before the payload loop reaches the forbidden byte,
		// and a missing rejection hides behind a later one.
		b[len(b)-1] = checksum(b)
	}
	return b
}

// hexArg renders a byte slice argument for the op's Record.
func hexArg(b []byte) string { return hex.EncodeToString(b) }

// packetArg renders a generated packet as the bytes it parses as.
func packetArg(p packet) string { return hex.EncodeToString(p.bytes()) }

// parserMachine is the one decoder for both engines: go test runs it
// through Machine.Run and Machine.Fuzz, and libFuzzer through
// FuzzTapeOneInput, which calls Machine.Exec. A tape found by either
// therefore names the same op sequence under both.
//
// The order of Ops is part of the corpus encoding: appending an op keeps
// saved tapes decoding as they did, and reordering or inserting does not.
var parserMachine = fuzztape.Machine[*parserState]{
	Name: "FuzzParser",
	Init: func(t *fuzztape.T) *parserState {
		return new(parserState)
	},
	Ops: []fuzztape.Op[*parserState]{
		{Name: "reset", Apply: func(t *fuzztape.T, s *parserState) {
			s.buf = s.buf[:0]
		}},
		fuzztape.NewRecordedOp("append_raw", func(t *fuzztape.Tape) []byte { return t.Bytes(32) }, hexArg,
			func(t *fuzztape.T, s *parserState, b []byte) {
				s.append(b)
			}),
		{Name: "parse_buffered", When: func(s *parserState) bool { return len(s.buf) > 0 },
			Apply: func(t *fuzztape.T, s *parserState) {
				checkParse(t, s.buf)
			}},
		fuzztape.NewRecordedOp("parse_packet", genPacket, packetArg,
			func(t *fuzztape.T, s *parserState, p packet) {
				checkPacket(t, p)
			}),
		fuzztape.NewRecordedOp("parse_corrupt", genCorrupt, hexArg,
			func(t *fuzztape.T, s *parserState, b []byte) {
				checkParse(t, b)
			}),
	},
	// No Check: the oracle over C is in the ops, and parserState has no
	// invariant to assert. A bound on len(s.buf) could not fail, because
	// append clamps to the same bound.
	MaxOps: maxOps,
}

// FuzzTapeOneInput is the Go half of the libFuzzer entry point. It runs
// the input through parserMachine.Exec, so libFuzzer and go test share
// one decoder and one set of oracle checks.
//
// Exec reports a failure in its Result instead of crashing; a failure
// panics here, because a crash is what libFuzzer records and saves an
// input for.
//
//export FuzzTapeOneInput
func FuzzTapeOneInput(data *C.uint8_t, size C.size_t) C.int {
	var input []byte
	if size > 0 {
		input = unsafe.Slice((*byte)(unsafe.Pointer(data)), int(size))
	}
	if f := parserMachine.Exec(input).Failure; f != nil {
		panic(f.Message)
	}
	return 0
}

// callFuzzTapeOneInput calls FuzzTapeOneInput as c/fuzz_driver.c does. It
// is for tests, which cannot use cgo types.
func callFuzzTapeOneInput(input []byte) {
	var p *C.uint8_t
	if len(input) != 0 {
		p = (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(input)))
	}
	FuzzTapeOneInput(p, C.size_t(len(input)))
}

func main() {}
