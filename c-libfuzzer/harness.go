// fuzztape-c-libfuzzer is a Go-to-C libFuzzer harness.
//
// Build it with make fuzz. libFuzzer owns the input loop and its coverage
// feedback comes from parser.c. fuzztape consumes each libFuzzer input as a
// bounded sequence of typed parser operations, so one input can exercise reset,
// append, and structured packet parse transitions.
package main

/*
#include "parser.h"
*/
import "C"

import (
	"unsafe"

	"github.com/tmc/fuzztape"
)

const maxBuffer = 256

type parserState struct {
	buf []byte
}

func (s *parserState) append(b []byte) {
	if len(b) > maxBuffer-len(s.buf) {
		b = b[:maxBuffer-len(s.buf)]
	}
	s.buf = append(s.buf, b...)
}

func parse(b []byte) int {
	var p *C.uint8_t
	if len(b) != 0 {
		p = (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(b)))
	}
	return int(C.parser_parse(p, C.size_t(len(b))))
}

type packet struct {
	version byte
	flags   byte
	payload []byte
}

func (p packet) bytes() []byte {
	length := byte(len(p.payload))
	b := make([]byte, 5+len(p.payload))
	b[0] = 'F'
	b[1] = p.version
	b[2] = length
	b[3] = p.flags
	copy(b[4:], p.payload)

	var sum byte
	for _, x := range p.payload {
		sum += x
		if p.version == 2 && (x&0xf0) == 0xa0 {
			sum ^= 0x5a
		}
	}
	b[len(b)-1] = sum
	return b
}

var genPacket = func(t *fuzztape.Tape) packet {
	version := fuzztape.Weighted([]byte{1, 2}, []int{1, 1})(t)
	flags := byte(fuzztape.IntRange(0, 3)(t))
	length := fuzztape.IntRange(0, 32)(t)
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

var parserMachine = fuzztape.Machine[*parserState]{
	Name: "FuzzParser",
	Init: func(t *fuzztape.T) *parserState {
		return new(parserState)
	},
	Ops: []fuzztape.Op[*parserState]{
		{
			Name: "reset",
			Apply: func(t *fuzztape.T, s *parserState) {
				s.buf = s.buf[:0]
			},
		},
		{
			Name: "append_raw",
			Apply: func(t *fuzztape.T, s *parserState) {
				s.append(t.Bytes(32))
			},
		},
		{
			Name: "parse_buffered",
			When: func(s *parserState) bool { return len(s.buf) > 0 },
			Apply: func(t *fuzztape.T, s *parserState) {
				parse(s.buf)
			},
		},
		fuzztape.NewOp("parse_packet", genPacket, func(t *fuzztape.T, s *parserState, pkt packet) {
			parse(pkt.bytes())
		}),
	},
	Check: func(t *fuzztape.T, s *parserState) {
		if len(s.buf) > maxBuffer {
			t.Fatalf("buffer exceeded maxBuffer: %d > %d", len(s.buf), maxBuffer)
		}
	},
	MaxOps: 32,
}

// FuzzTapeOneInput is the Go half of the libFuzzer entry point. Its input is
// decoded by a fuzztape.Tape rather than passed straight through: a single
// libFuzzer mutation can change both the parser bytes and the sequence of
// state transitions that supplies them.
//
//export FuzzTapeOneInput
func FuzzTapeOneInput(data *C.uint8_t, size C.size_t) C.int {
	var input []byte
	if size > 0 {
		input = unsafe.Slice((*byte)(unsafe.Pointer(data)), int(size))
	}
	t := fuzztape.New(input)
	s := new(parserState)

	for range 32 {
		if t.Done() {
			break
		}
		switch t.IntN(4) {
		case 0:
			s.buf = s.buf[:0]
		case 1:
			s.append(t.Bytes(32))
		case 2:
			if len(s.buf) > 0 {
				parse(s.buf)
			}
		case 3:
			pkt := genPacket(t)
			parse(pkt.bytes())
		}
	}
	return 0
}

func main() {}
