// fuzztape-c-libfuzzer is a Go-to-C libFuzzer harness.
//
// Build it with make fuzz. libFuzzer owns the input loop and its coverage
// feedback comes from c/parser.c. fuzztape consumes each libFuzzer input as a
// bounded sequence of typed parser operations, so one input can exercise reset,
// append, and structured packet parse transitions.
package main

/*
#include "c/parser.h"
*/
import "C"

import (
	"fmt"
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

// disagreement runs parser_parse once and returns its result alongside a
// message if the C parser and reference differ, or "" if they agree.
func disagreement(b []byte) (int, string) {
	got := parse(b)
	if want := reference(b); got != want {
		return got, fmt.Sprintf("parser_parse(%x) = %d, reference says %d", b, got, want)
	}
	return got, ""
}

// checkParse parses b once, reports any disagreement through fail, and
// returns the parser's result.
func checkParse(b []byte, fail func(string)) int {
	got, msg := disagreement(b)
	if msg != "" {
		fail(msg)
	}
	return got
}

// checkPacket validates a generated packet against both the reference
// decoder and the generator-known expected return code (1 or 2).
func checkPacket(pkt packet, fail func(string)) {
	b := pkt.bytes()
	want := 1
	if pkt.flags&2 != 0 {
		want = 2
	}
	if got := checkParse(b, fail); got != want {
		fail(fmt.Sprintf("parser_parse(%x) = %d, want %d", b, got, want))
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

var genPacket = func(t *fuzztape.Tape) packet {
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
// magic, the version, the declared length, the checksum, or a payload
// byte set to a value the flags forbid.
//
// Undirected bytes are not a substitute. A packet must be well formed
// as far as the payload loop before that loop can reject anything, and
// arbitrary bytes essentially never get that far, so a rejection that
// has gone missing stays invisible until something aims at it. The
// undirected arm is still there: append_raw and parse_buffered.
func genCorrupt(t *fuzztape.Tape) []byte {
	b := genPacket(t).bytes()
	// A forbidden payload byte needs a payload to put it in; without
	// one the draw would corrupt nothing and spend tape doing it.
	n := 3
	if len(b) > 5 {
		n = 4
	}
	switch fuzztape.IntRange(0, n)(t) {
	case 0:
		b[0] ^= 0x20
	case 1:
		b[1] = t.Byte()
	case 2:
		b[2] = t.Byte()
	case 3:
		b[len(b)-1]++
	case 4:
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

// parserOp defines one operation shared by both parserMachine (go test)
// and FuzzTapeOneInput (libFuzzer). Keeping one op table guarantees that
// identical byte slices decode to identical operations and apply the same
// oracle checks under both engines.
type parserOp struct {
	name  string
	when  func(*parserState) bool
	apply func(t *fuzztape.Tape, s *parserState, fail func(string))
}

// parserOps is the canonical op table. Appending preserves corpus encoding;
// reordering or inserting shifts how saved tapes decode.
var parserOps = []parserOp{
	{
		name: "reset",
		apply: func(t *fuzztape.Tape, s *parserState, fail func(string)) {
			s.buf = s.buf[:0]
		},
	},
	{
		name: "append_raw",
		apply: func(t *fuzztape.Tape, s *parserState, fail func(string)) {
			s.append(t.Bytes(32))
		},
	},
	{
		name: "parse_buffered",
		when: func(s *parserState) bool { return len(s.buf) > 0 },
		apply: func(t *fuzztape.Tape, s *parserState, fail func(string)) {
			checkParse(s.buf, fail)
		},
	},
	{
		name: "parse_packet",
		apply: func(t *fuzztape.Tape, s *parserState, fail func(string)) {
			checkPacket(genPacket(t), fail)
		},
	},
	{
		name: "parse_corrupt",
		apply: func(t *fuzztape.Tape, s *parserState, fail func(string)) {
			checkParse(genCorrupt(t), fail)
		},
	},
}

func machineOps() []fuzztape.Op[*parserState] {
	ops := make([]fuzztape.Op[*parserState], len(parserOps))
	for i, op := range parserOps {
		ops[i] = fuzztape.Op[*parserState]{
			Name: op.name,
			When: op.when,
			Apply: func(t *fuzztape.T, s *parserState) {
				op.apply(t.Tape, s, func(msg string) { t.Fatalf("%s", msg) })
			},
		}
	}
	return ops
}

var parserMachine = fuzztape.Machine[*parserState]{
	Name: "FuzzParser",
	Init: func(t *fuzztape.T) *parserState {
		return new(parserState)
	},
	Ops: machineOps(),
	// No Check. The invariant that stood here — len(s.buf) > maxBuffer —
	// could not fail: append clamps to maxBuffer-len(s.buf), so the
	// bound and the clamp are the same constant and the machine was
	// asserting the harness against itself. The parser is observed by
	// the ops now, which is where an oracle over C belongs. An absent
	// Check is honest; one that cannot fail is the thing this example
	// is about.
	MaxOps: maxOps,
}

// execTape decodes and runs input against parserOps using the exact
// When-filtered op selection of fuzztape.Machine.runOps. If trace is
// non-nil, each applied op name is appended to *trace.
func execTape(input []byte, fail func(string), trace *[]string) {
	t := fuzztape.New(input)
	s := new(parserState)
	var enabled [5]int

	for range maxOps {
		if t.Done() {
			break
		}
		n := 0
		for i := range parserOps {
			if parserOps[i].when == nil || parserOps[i].when(s) {
				enabled[n] = i
				n++
			}
		}
		if n == 0 {
			break
		}
		op := parserOps[enabled[t.IntN(n)]]
		op.apply(t, s, fail)
		if trace != nil {
			*trace = append(*trace, op.name)
		}
	}
}

// FuzzTapeOneInput is the Go half of the libFuzzer entry point. It shares
// parserOps and execTape with parserMachine so a tape found under either
// engine decodes to the same op sequence and runs the same oracle checks.
//
// A disagreement panics, because a crash is what libFuzzer records and
// saves an input for.
//
//export FuzzTapeOneInput
func FuzzTapeOneInput(data *C.uint8_t, size C.size_t) C.int {
	var input []byte
	if size > 0 {
		input = unsafe.Slice((*byte)(unsafe.Pointer(data)), int(size))
	}
	execTape(input, func(msg string) { panic(msg) }, nil)
	return 0
}

// runFuzzTapeOneInput invokes the exported libFuzzer entry point from Go tests.
func runFuzzTapeOneInput(input []byte) {
	var p *C.uint8_t
	if len(input) != 0 {
		p = (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(input)))
	}
	FuzzTapeOneInput(p, C.size_t(len(input)))
}

func main() {}
