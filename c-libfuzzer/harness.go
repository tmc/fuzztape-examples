// fuzztape-c-libfuzzer is a Go-to-C libFuzzer harness.
//
// Build it with make fuzz. libFuzzer owns the input loop and its coverage
// feedback comes from c/parser.c. fuzztape consumes each libFuzzer input as a
// bounded sequence of parser operations, so one input can exercise reset,
// append, and parse transitions.
package main

/*
#cgo CFLAGS: -I${SRCDIR}/c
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

func parse(b []byte) {
	var p *C.uint8_t
	if len(b) != 0 {
		p = (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(b)))
	}
	C.parser_parse(p, C.size_t(len(b)))
}

// FuzzTapeOneInput is the Go half of the libFuzzer entry point. Its input is
// decoded by a fuzztape.Tape rather than passed straight through: a single
// libFuzzer mutation can change both the parser bytes and the sequence of
// state transitions that supplies them.
//
//export FuzzTapeOneInput
func FuzzTapeOneInput(data *C.uint8_t, size C.size_t) C.int {
	input := unsafe.Slice((*byte)(unsafe.Pointer(data)), int(size))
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
			parse(s.buf)
		case 3:
			parse(t.Bytes(128))
		}
	}
	return 0
}

func main() {}
